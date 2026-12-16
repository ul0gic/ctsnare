// Does:  Defines the report command: a Markdown or JSON situation report of the hits and campaigns of a window.
// Holds: In Markdown every name and every other string a certificate or page supplied has passed Defang.

package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/alert"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

// Why: The list is for a reader, so it holds the newest HIGH hits; the counts above it cover every hit of the window.
const reportHighHits = 100

var (
	reportSince  string
	reportFormat string
)

var reportCmd = &cobra.Command{
	Use:   "report",
	Short: "Print a situation report of recent hits and campaigns",
	Long: `Print a report of the hits stored within --since (default 24h): counts per
severity, the newest HIGH hits, the campaigns last seen in the window, and the
top suffixes and issuers. Markdown names are defanged ("[.]" for each dot) so
they cannot be clicked; JSON keeps them as stored.

A long window reads every stored hit and can take several seconds.

Examples:
  ctsnare report
  ctsnare report --since 7d > week.md
  ctsnare report --format json | jq '.hits.by_severity'`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runReport,
}

func init() {
	reportCmd.Flags().StringVar(&reportSince, "since", "24h", `report on hits stored within this duration (e.g., "24h", "7d")`)
	reportCmd.Flags().StringVar(&reportFormat, "format", "md", "output format: md or json")

	rootCmd.AddCommand(reportCmd)
}

type reportJSON struct {
	Since       string               `json:"since"`
	GeneratedAt string               `json:"generated_at"`
	Hits        reportCountsJSON     `json:"hits"`
	HighHits    []alert.WireHit      `json:"high_hits"`
	Campaigns   []alert.WireCampaign `json:"campaigns"`
	TopSuffixes []nameCountJSON      `json:"top_suffixes"`
	TopIssuers  []nameCountJSON      `json:"top_issuers"`
}

type reportCountsJSON struct {
	Total      int            `json:"total"`
	BySeverity map[string]int `json:"by_severity"`
}

type nameCountJSON struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type reportData struct {
	since     string
	generated time.Time
	breakdown domain.Breakdown
	high      []domain.Hit
	campaigns []domain.Campaign
}

var reportSeverities = []domain.Severity{domain.SeverityHigh, domain.SeverityMed, domain.SeverityLow}

func runReport(cmd *cobra.Command, _ []string) error {
	since, err := parseSince(reportSince)
	if err != nil {
		return fmt.Errorf("invalid --since value %q: %w", reportSince, err)
	}

	store, err := openDB()
	if err != nil {
		return err
	}
	defer closeStore(store)

	ctx := cmd.Context()
	data := reportData{since: reportSince, generated: time.Now()}
	if data.breakdown, err = store.Breakdown(ctx, since); err != nil {
		return fmt.Errorf("counting hits: %w", err)
	}
	data.high, err = store.QueryHits(ctx, domain.QueryFilter{
		Severity: string(domain.SeverityHigh),
		Since:    since,
		Limit:    reportHighHits,
		SortBy:   "created_at",
		SortDir:  "DESC",
	})
	if err != nil {
		return fmt.Errorf("querying HIGH hits: %w", err)
	}
	if data.campaigns, err = store.ListCampaigns(ctx, domain.CampaignFilter{Since: since}); err != nil {
		return fmt.Errorf("listing campaigns: %w", err)
	}

	if reportFormat == "json" {
		return json.NewEncoder(os.Stdout).Encode(reportAsJSON(data))
	}
	return writeReportMarkdown(os.Stdout, data)
}

func reportAsJSON(d reportData) reportJSON {
	out := reportJSON{
		Since:       d.since,
		GeneratedAt: jsonTime(d.generated),
		Hits:        reportCountsJSON{Total: d.breakdown.Total, BySeverity: make(map[string]int)},
		HighHits:    make([]alert.WireHit, 0, len(d.high)),
		Campaigns:   make([]alert.WireCampaign, 0, len(d.campaigns)),
		TopSuffixes: nameCounts(d.breakdown.TopSuffixes),
		TopIssuers:  nameCounts(d.breakdown.TopIssuers),
	}
	for _, sev := range reportSeverities {
		out.Hits.BySeverity[string(sev)] = d.breakdown.BySeverity[sev]
	}
	for _, h := range d.high {
		out.HighHits = append(out.HighHits, alert.HitObject(h))
	}
	for _, c := range d.campaigns {
		out.Campaigns = append(out.Campaigns, alert.CampaignObject(c))
	}
	return out
}

func nameCounts(in []domain.NameCount) []nameCountJSON {
	out := make([]nameCountJSON, 0, len(in))
	for _, nc := range in {
		out = append(out, nameCountJSON(nc))
	}
	return out
}

func writeReportMarkdown(w io.Writer, d reportData) error {
	ew := &errWriter{w: w}
	b := d.breakdown

	ew.printf("# ctsnare report\n\n")
	ew.printf("Period: last %s, generated %s\n\n", d.since, jsonTime(d.generated))
	ew.printf("Hits: %d (HIGH %d, MED %d, LOW %d)\n\n", b.Total,
		b.BySeverity[domain.SeverityHigh], b.BySeverity[domain.SeverityMed], b.BySeverity[domain.SeverityLow])
	ew.printf("Campaigns: %d\n\n", len(d.campaigns))
	ew.printf("%s\n\n", campaignLead)

	ew.printf("## New HIGH hits\n\n")
	if len(d.high) == 0 {
		ew.printf("None.\n\n")
	} else {
		ew.printf("| Stored | Score | Name | Category | Issuer |\n|---|---|---|---|---|\n")
		for _, h := range d.high {
			ew.printf("| %s | %d | %s | %s | %s |\n", tableTime(h.CreatedAt), h.Score,
				domainutil.Defang(h.Domain), h.Category, domainutil.Defang(h.Issuer))
		}
		if high := b.BySeverity[domain.SeverityHigh]; high > len(d.high) {
			ew.printf("\nThe %d newest of %d.\n", len(d.high), high)
		}
		ew.printf("\n")
	}

	ew.printf("## Campaigns\n\n")
	if len(d.campaigns) == 0 {
		ew.printf("None.\n\n")
	} else {
		ew.printf("| ID | Names | Live | Top score | Issuer | Suffix | Shape | First seen | Last seen |\n|---|---|---|---|---|---|---|---|---|\n")
		for _, c := range d.campaigns {
			ew.printf("| %d | %d | %d | %d | %s | %s | %s | %s | %s |\n", c.ID, c.BaseDomainCount, c.LiveCount, c.MaxScore,
				domainutil.Defang(c.Issuer), domainutil.Defang(c.Suffix), c.Shape,
				tableTime(c.FirstSeen), tableTime(c.LastSeen))
		}
		ew.printf("\n")
	}

	writeNameCounts(ew, "Top suffixes", "Suffix", b.TopSuffixes)
	writeNameCounts(ew, "Top issuers", "Issuer", b.TopIssuers)
	return ew.err
}

func writeNameCounts(ew *errWriter, title, column string, counts []domain.NameCount) {
	ew.printf("## %s\n\n", title)
	if len(counts) == 0 {
		ew.printf("None.\n\n")
		return
	}
	ew.printf("| %s | Hits |\n|---|---|\n", column)
	for _, nc := range counts {
		ew.printf("| %s | %d |\n", domainutil.Defang(nc.Name), nc.Count)
	}
	ew.printf("\n")
}
