// Does:  Defines the patterns commands: list learned naming patterns, learn one from a campaign now, and retire one.
// Holds: A pattern is learned and retired only through the pattern engine and the store, so the arming rule has one owner.

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/pattern"
	"github.com/ul0gic/ctsnare/internal/storage"
)

var (
	patternsStatus string
	patternsFormat string
)

var patternsCmd = &cobra.Command{
	Use:   "patterns",
	Short: "List naming patterns learned from campaigns",
	Long: `List the naming patterns learned from campaigns, newest first.

A pattern is armed only when it matched at most 1 in 1000 of the stored
names outside its campaign; an armed pattern labels a new matching hit with
the fact pattern:<id>. A label is a lead, not an attribution.

Examples:
  ctsnare patterns
  ctsnare patterns --status armed --format json
  ctsnare patterns learn 12
  ctsnare patterns retire 3`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runPatternsList,
}

var patternsLearnCmd = &cobra.Command{
	Use:   "learn <campaign id>",
	Short: "Learn a naming pattern from one campaign now",
	Long: `Learn the naming pattern of one campaign's names and test it against
the stored names outside the campaign. The pattern is saved as armed or as
rejected with its reason.

Examples:
  ctsnare patterns learn 12`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runPatternsLearn,
}

var patternsRetireCmd = &cobra.Command{
	Use:   "retire <id>",
	Short: "Retire an armed naming pattern",
	Long: `Retire one armed pattern so it labels no further hit. Labels already
written stay.

Examples:
  ctsnare patterns retire 3`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runPatternsRetire,
}

func init() {
	patternsCmd.Flags().StringVar(&patternsStatus, "status", "", "only patterns of this status: armed, rejected or retired")
	patternsCmd.Flags().StringVar(&patternsFormat, "format", "table", "output format: table or json (JSONL)")

	patternsCmd.AddCommand(patternsLearnCmd)
	patternsCmd.AddCommand(patternsRetireCmd)
	rootCmd.AddCommand(patternsCmd)
}

type wirePattern struct {
	ID            int64        `json:"id"`
	CampaignID    int64        `json:"campaign_id"`
	Status        string       `json:"status"`
	Reason        string       `json:"reason"`
	Trained       int          `json:"trained"`
	Sample        int          `json:"sample"`
	SampleMatches int          `json:"sample_matches"`
	CreatedAt     string       `json:"created_at"`
	RetiredAt     string       `json:"retired_at"`
	Spec          pattern.Spec `json:"spec"`
}

func runPatternsList(cmd *cobra.Command, _ []string) error {
	status := pattern.Status(patternsStatus)
	switch status {
	case "", pattern.StatusArmed, pattern.StatusRejected, pattern.StatusRetired:
	default:
		return fmt.Errorf("invalid --status %q: want armed, rejected or retired", patternsStatus)
	}

	store, err := openDB()
	if err != nil {
		return err
	}
	defer closeStore(store)

	recs, err := store.ListPatterns(cmd.Context(), status)
	if err != nil {
		return fmt.Errorf("listing patterns: %w", err)
	}
	if patternsFormat == "json" {
		return writePatternsJSON(recs)
	}
	if len(recs) == 0 {
		fmt.Fprintln(os.Stderr, "No patterns found matching the given filters.")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	ew := &errWriter{w: tw}
	ew.printf("ID\tCAMPAIGN\tSTATUS\tREASON\tTRAINED\tSAMPLE\tCREATED\n")
	for _, r := range recs {
		ew.printf("%d\t%d\t%s\t%s\t%d\t%d of %d\t%s\n",
			r.ID, r.CampaignID, r.Status, r.Reason, r.Trained, r.SampleMatches, r.Sample, tableTime(r.CreatedAt))
	}
	if ew.err != nil {
		return ew.err
	}
	return tw.Flush()
}

func writePatternsJSON(recs []pattern.Record) error {
	enc := json.NewEncoder(os.Stdout)
	for _, r := range recs {
		if err := enc.Encode(wirePattern{
			ID: r.ID, CampaignID: r.CampaignID, Status: string(r.Status), Reason: r.Reason,
			Trained: r.Trained, Sample: r.Sample, SampleMatches: r.SampleMatches,
			CreatedAt: jsonTime(r.CreatedAt), RetiredAt: jsonTime(r.RetiredAt), Spec: r.Spec,
		}); err != nil {
			return fmt.Errorf("encoding pattern as JSON: %w", err)
		}
	}
	return nil
}

func runPatternsLearn(cmd *cobra.Command, args []string) error {
	id, err := parseID(args[0], "campaign")
	if err != nil {
		return err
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

	ctx := cmd.Context()
	if err = campaignExists(cmd, store, id); err != nil {
		return err
	}

	engine := pattern.NewEngine(store, pattern.Params{
		Settle:       cfg.Patterns.Settle,
		RetireAfter:  cfg.Patterns.RetireAfter,
		AnnounceSize: cfg.Campaigns.AnnounceSize,
	})
	rec, err := engine.Learn(ctx, id, time.Now().UTC())
	if errors.Is(err, pattern.ErrExists) {
		return existingPatternError(cmd, store, id)
	}
	if err != nil {
		return fmt.Errorf("learning pattern of campaign %d: %w", id, err)
	}
	if rec.Status == pattern.StatusArmed {
		fmt.Printf("pattern %d for campaign %d: armed (%d names, %d of %d other names matched)\n",
			rec.ID, id, rec.Trained, rec.SampleMatches, rec.Sample)
		return nil
	}
	fmt.Printf("pattern %d for campaign %d: %s, %s (%d names, %d of %d other names matched)\n",
		rec.ID, id, rec.Status, rec.Reason, rec.Trained, rec.SampleMatches, rec.Sample)
	return nil
}

func existingPatternError(cmd *cobra.Command, store *storage.DB, campaignID int64) error {
	recs, err := store.ListPatterns(cmd.Context(), "")
	if err != nil {
		return fmt.Errorf("listing patterns: %w", err)
	}
	for _, r := range recs {
		if r.CampaignID == campaignID {
			return fmt.Errorf("campaign %d already has pattern %d (%s)", campaignID, r.ID, r.Status)
		}
	}
	return fmt.Errorf("campaign %d already has a pattern", campaignID)
}

func runPatternsRetire(cmd *cobra.Command, args []string) error {
	id, err := parseID(args[0], "pattern")
	if err != nil {
		return err
	}
	store, err := openDB()
	if err != nil {
		return err
	}
	defer closeStore(store)

	err = store.RetirePattern(cmd.Context(), id, "operator", time.Now().UTC())
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("pattern %d not found", id)
	}
	if err != nil {
		return fmt.Errorf("retiring pattern %d: %w", id, err)
	}
	fmt.Printf("pattern %d retired\n", id)
	return nil
}

func campaignExists(cmd *cobra.Command, store *storage.DB, id int64) error {
	_, err := store.GetCampaign(cmd.Context(), id)
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("campaign %d not found", id)
	}
	if err != nil {
		return fmt.Errorf("reading campaign %d: %w", id, err)
	}
	return nil
}

func parseID(s, what string) (int64, error) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid %s id %q: want a positive whole number", what, s)
	}
	return id, nil
}
