// Does:  Defines the rescore command: scores stored hits again under the current rules and reports, or with --apply writes, what changed.
// Holds: Without --apply nothing is written; with it each page of changes is written in one transaction keyed on the name exactly as read.

package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
	"github.com/ul0gic/ctsnare/internal/scoring"
)

const rescorePageSize = 1000

var (
	rescoreSince  string
	rescoreApply  bool
	rescoreFormat string
)

var rescoreCmd = &cobra.Command{
	Use:   "rescore",
	Short: "Score stored hits again under the current rules",
	Long: `Score stored hits again with the current rules and configuration (TLD
tiers, keyword profiles) and report how many would change: scores raised and
lowered, and severity moves. Nothing is written unless --apply is given.

Each hit is scored with the profile it was stored under. Tracker hits, hits
whose profile no longer exists and stored names that are not hostnames are
skipped and counted. A hit that now scores 0 keeps its row, with score 0.

Examples:
  ctsnare rescore
  ctsnare rescore --since 7d
  ctsnare rescore --apply`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runRescore,
}

func init() {
	rescoreCmd.Flags().StringVar(&rescoreSince, "since", "", `only hits stored within this duration (e.g., "24h", "7d"); default all`)
	rescoreCmd.Flags().BoolVar(&rescoreApply, "apply", false, "write the new scores to the database")
	rescoreCmd.Flags().StringVar(&rescoreFormat, "format", "table", "output format: table or json")

	rootCmd.AddCommand(rescoreCmd)
}

type rescoreSkipped struct {
	Tracker        int `json:"tracker"`
	UnknownProfile int `json:"unknown_profile"`
	BadName        int `json:"bad_name"`
}

type severityMove struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Count int    `json:"count"`
}

type rescoreSummary struct {
	Scanned       int            `json:"scanned"`
	Changed       int            `json:"changed"`
	Raised        int            `json:"raised"`
	Lowered       int            `json:"lowered"`
	SeverityMoves []severityMove `json:"severity_moves"`
	Skipped       rescoreSkipped `json:"skipped"`
	Applied       bool           `json:"applied"`
}

// Why: Moves are listed from the lowest severity up; a hit that scores 0 has no severity and ranks below LOW.
var severityOrder = []domain.Severity{"", domain.SeverityLow, domain.SeverityMed, domain.SeverityHigh}

func runRescore(cmd *cobra.Command, _ []string) error {
	since, err := parseSince(rescoreSince)
	if err != nil {
		return fmt.Errorf("invalid --since value %q: %w", rescoreSince, err)
	}
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	config.MergeFlags(cfg, dbPath, 0, 0, 0, 0)
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer closeStore(store)

	r := rescorer{
		cfg:      cfg,
		engine:   buildScorer(cfg),
		profiles: make(map[string]*domain.Profile),
		moves:    make(map[[2]domain.Severity]int),
		summary:  rescoreSummary{Applied: rescoreApply},
	}
	if since > 0 {
		r.cutoff = time.Now().Add(-since)
	}

	if err := r.run(cmd.Context(), store); err != nil {
		return err
	}
	r.summary.SeverityMoves = orderedMoves(r.moves)

	if rescoreFormat == "json" {
		return json.NewEncoder(os.Stdout).Encode(r.summary)
	}
	return writeRescoreSummary(os.Stdout, r.summary)
}

type rescorer struct {
	cfg      *config.Config
	engine   *scoring.Engine
	cutoff   time.Time
	profiles map[string]*domain.Profile
	moves    map[[2]domain.Severity]int
	summary  rescoreSummary
}

func (r *rescorer) run(ctx context.Context, store domain.RescoreStore) error {
	var afterID int64
	for {
		hits, lastID, err := store.HitsAfter(ctx, afterID, rescorePageSize)
		if err != nil {
			return err
		}
		if len(hits) == 0 {
			return nil
		}
		afterID = lastID
		updates := r.page(hits)
		if rescoreApply {
			if err := store.UpdateScores(ctx, updates); err != nil {
				return fmt.Errorf("writing scores: %w", err)
			}
		}
	}
}

func (r *rescorer) page(hits []domain.Hit) []domain.ScoreUpdate {
	var updates []domain.ScoreUpdate
	for _, hit := range hits {
		if !r.cutoff.IsZero() && hit.CreatedAt.Before(r.cutoff) {
			continue
		}
		if u, ok := r.rescore(hit); ok {
			updates = append(updates, u)
		}
	}
	return updates
}

// Does:  Counts one hit in the summary and returns its update when the current rules score it differently.
func (r *rescorer) rescore(hit domain.Hit) (domain.ScoreUpdate, bool) {
	r.summary.Scanned++
	prof, ok := r.scorable(hit)
	if !ok {
		return domain.ScoreUpdate{}, false
	}

	scored := r.engine.Rescore(hit, prof)
	held := hit.HeldPoints()
	// Why: A held signal is no certificate's to recompute, so the rescore is compared with the sighting part alone.
	if scored.Score == hit.Score-held && scored.Category == hit.Category &&
		slices.Equal(scored.MatchedKeywords, hit.Keywords) && slices.Equal(scored.Signals, hit.Signals) {
		return domain.ScoreUpdate{}, false
	}

	r.summary.Changed++
	total := scored.Score + held
	switch {
	case total > hit.Score:
		r.summary.Raised++
	case total < hit.Score:
		r.summary.Lowered++
	}
	if severity := domain.SeverityFor(total); severity != hit.Severity {
		r.moves[[2]domain.Severity{hit.Severity, severity}]++
	}
	return domain.ScoreUpdate{
		Domain:   hit.Domain,
		Score:    scored.Score,
		Keywords: scored.MatchedKeywords,
		Signals:  scored.Signals,
		Category: scored.Category,
	}, true
}

// Does:  Returns the profile to rescore a hit with, or counts the reason it is skipped.
func (r *rescorer) scorable(hit domain.Hit) (*domain.Profile, bool) {
	// Why: The tracker category is the poller's, stored whatever the score, and a rescore would overwrite it.
	if hit.Category == scoring.CategoryTracker {
		r.summary.Skipped.Tracker++
		return nil, false
	}
	prof, ok := r.profile(hit.Profile)
	if !ok {
		r.summary.Skipped.UnknownProfile++
		return nil, false
	}
	// Why: A name cleaned on read no longer matches its row, so an update keyed on it would reach nothing.
	if _, ok := domainutil.NormalizeHostname(hit.Domain); !ok {
		r.summary.Skipped.BadName++
		return nil, false
	}
	return prof, true
}

func (r *rescorer) profile(name string) (*domain.Profile, bool) {
	if prof, ok := r.profiles[name]; ok {
		return prof, prof != nil
	}
	// Why: loadProfile fails only for a name the profile manager does not know, which is remembered as nil.
	prof, err := loadProfile(r.cfg, name)
	if err != nil {
		prof = nil
	}
	r.profiles[name] = prof
	return prof, prof != nil
}

func orderedMoves(counts map[[2]domain.Severity]int) []severityMove {
	moves := make([]severityMove, 0, len(counts))
	for _, from := range severityOrder {
		for _, to := range severityOrder {
			if n := counts[[2]domain.Severity{from, to}]; n > 0 {
				moves = append(moves, severityMove{From: string(from), To: string(to), Count: n})
			}
		}
	}
	return moves
}

func writeRescoreSummary(w io.Writer, s rescoreSummary) error {
	ew := &errWriter{w: w}
	ew.printf("scanned %d, changed %d (raised %d, lowered %d)\n", s.Scanned, s.Changed, s.Raised, s.Lowered)
	for i, m := range s.SeverityMoves {
		sep := ","
		if i == 0 {
			sep = "severity:"
		}
		ew.printf("%s %s->%s %d", sep, severityName(domain.Severity(m.From)), severityName(domain.Severity(m.To)), m.Count)
	}
	if len(s.SeverityMoves) > 0 {
		ew.printf("\n")
	}
	ew.printf("skipped: tracker %d, unknown profile %d, bad name %d\n",
		s.Skipped.Tracker, s.Skipped.UnknownProfile, s.Skipped.BadName)
	if s.Applied {
		ew.printf("written\n")
	} else {
		ew.printf("dry run: nothing written (use --apply)\n")
	}
	return ew.err
}
