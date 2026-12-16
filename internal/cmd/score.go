// Does:  Defines the score command: scores names offline and prints the points each signal contributed.
// Holds: Opens no database and makes no request; only hostname syntax is scored, with the engine and profile watch uses.

package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

var (
	scoreProfile string
	scoreFormat  string
)

var scoreCmd = &cobra.Command{
	Use:   "score <domain>...",
	Short: "Explain how names score, signal by signal",
	Long: `Score one or more names with the current rules and keyword profile and
print the total, the severity, the category and the points of every signal
that fired. The points sum to the total.

No certificate is involved, so certificate signals (issuer, validity, SAN
count) do not fire here. Nothing is stored and no request is made.

Examples:
  ctsnare score paypal-login-secure.xyz
  ctsnare score --profile crypto metamask-wallet.top binance-support.icu
  ctsnare score --format json paypal-login-secure.xyz | jq '.signals'`,
	Args:         cobra.MinimumNArgs(1),
	SilenceUsage: true,
	RunE:         runScore,
}

func init() {
	scoreCmd.Flags().StringVar(&scoreProfile, "profile", "all", `keyword profile to score with (built-ins: "crypto", "phishing", "ai", "all")`)
	scoreCmd.Flags().StringVar(&scoreFormat, "format", "table", "output format: table or json (JSONL)")

	rootCmd.AddCommand(scoreCmd)
}

type scoreJSON struct {
	Domain   string            `json:"domain"`
	Score    int               `json:"score"`
	Severity domain.Severity   `json:"severity"`
	Category string            `json:"category"`
	Signals  []signalPointJSON `json:"signals"`
}

type signalPointJSON struct {
	Signal string `json:"signal"`
	Points int    `json:"points"`
	Detail string `json:"detail"`
}

func runScore(cmd *cobra.Command, args []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	prof, err := loadProfile(cfg, scoreProfile)
	if err != nil {
		return fmt.Errorf("loading profile: %w", err)
	}
	engine := buildScorer(cfg)

	enc := json.NewEncoder(os.Stdout)
	var rejected error
	printed := 0
	for _, arg := range args {
		name, ok := domainutil.NormalizeHostname(arg)
		if !ok {
			rejected = fmt.Errorf("%s: not a hostname", arg)
			fmt.Fprintln(os.Stderr, "Error: "+rejected.Error())
			continue
		}
		scored, points := engine.Explain(name, prof, domain.CertMeta{})
		var writeErr error
		if scoreFormat == "json" {
			writeErr = enc.Encode(scoreObject(scored, points))
		} else {
			writeErr = writeScore(os.Stdout, scored, points, printed > 0)
		}
		if writeErr != nil {
			return fmt.Errorf("writing score: %w", writeErr)
		}
		printed++
	}
	if rejected != nil {
		// Why: Each rejected name already has its line, in argument order; cobra reads this flag after the run.
		cmd.SilenceErrors = true
	}
	return rejected
}

func scoreObject(scored domain.ScoredDomain, points []domain.SignalPoint) scoreJSON {
	out := scoreJSON{
		Domain:   scored.Domain,
		Score:    scored.Score,
		Severity: scored.Severity,
		Category: scored.Category,
		Signals:  make([]signalPointJSON, 0, len(points)),
	}
	for _, p := range points {
		out.Signals = append(out.Signals, signalPointJSON(p))
	}
	return out
}

func writeScore(w io.Writer, scored domain.ScoredDomain, points []domain.SignalPoint, gap bool) error {
	category := scored.Category
	if category == "" {
		category = "none"
	}
	ew := &errWriter{w: w}
	if gap {
		ew.printf("\n")
	}
	ew.printf("%s: score %d, %s, category %s\n", scored.Domain, scored.Score, severityName(scored.Severity), category)
	if ew.err != nil {
		return ew.err
	}

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	ew = &errWriter{w: tw}
	for _, p := range points {
		ew.printf("  %d\t%s\t%s\n", p.Points, p.Signal, p.Detail)
	}
	if ew.err != nil {
		return ew.err
	}
	return tw.Flush()
}
