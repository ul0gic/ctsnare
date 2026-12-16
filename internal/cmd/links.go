// Does:  Defines the links command: the facts one hit shares with other hits, or the most shared facts of each kind.
// Holds: Every kind printed comes from the link registry, and a fact on more than link.MaxHits hits is printed as common with no hits listed.

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"text/tabwriter"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/link"
	"github.com/ul0gic/ctsnare/internal/storage"
)

const linkLead = "A link is a lead, not an attribution: a shared value can mean one hosting platform, one kit or one default page."

var (
	linksLimit   int
	linksFormat  string
	linksTop     bool
	linksKind    string
	linksMinHits int
)

var linksCmd = &cobra.Command{
	Use:   "links [domain]",
	Short: "Show which stored hits share a fact with a hit",
	Long: `Show every fact a stored hit carries (its certificate key, favicon,
page title, naming pattern and the like), how many hits carry each, and the
other hits that do, newest first. A fact on more than 5000 hits is common:
its count reads 'common' and no hits are listed ('ctsnare query --fact'
still returns them).

With --top, list the most shared values of each kind instead.

` + linkLead + `

Examples:
  ctsnare links login-paypa1.com
  ctsnare links login-paypa1.com --limit 10 --format json
  ctsnare links --top
  ctsnare links --top --kind favicon --min-hits 5`,
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE:         runLinks,
}

func init() {
	linksCmd.Flags().IntVar(&linksLimit, "limit", 50, "most hits listed per fact, or most values listed per kind with --top")
	linksCmd.Flags().StringVar(&linksFormat, "format", "table", "output format: table or json")
	linksCmd.Flags().BoolVar(&linksTop, "top", false, "list the most shared values of each kind instead of one hit's facts")
	linksCmd.Flags().StringVar(&linksKind, "kind", "", "with --top, only this kind of fact")
	linksCmd.Flags().IntVar(&linksMinHits, "min-hits", 2, "with --top, only values carried by at least this many hits")
	rootCmd.AddCommand(linksCmd)
}

type wireFactLinks struct {
	Kind      string   `json:"kind"`
	Value     string   `json:"value"`
	Label     string   `json:"label"`
	Hits      int      `json:"hits"`
	Common    bool     `json:"common"`
	FirstSeen string   `json:"first_seen"`
	LastSeen  string   `json:"last_seen"`
	Names     []string `json:"names"`
}

type wireHitLinks struct {
	Domain string          `json:"domain"`
	Facts  []wireFactLinks `json:"facts"`
}

func runLinks(cmd *cobra.Command, args []string) error {
	if linksLimit < 1 {
		return errors.New("--limit wants a positive whole number")
	}
	if linksTop == (len(args) == 1) {
		return errors.New("give one domain, or --top")
	}
	store, err := openDB()
	if err != nil {
		return err
	}
	defer closeStore(store)

	if linksTop {
		return runLinksTop(cmd, store)
	}
	return runLinksOf(cmd, store, args[0])
}

func runLinksOf(cmd *cobra.Command, store *storage.DB, name string) error {
	ctx := cmd.Context()
	counts, err := store.HitFacts(ctx, name)
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("%s is not a stored hit", name)
	}
	if err != nil {
		return fmt.Errorf("reading facts of %s: %w", name, err)
	}

	out := wireHitLinks{Domain: name, Facts: make([]wireFactLinks, 0, len(counts))}
	for _, c := range counts {
		info, _ := link.Info(c.Fact.Kind())
		f := wireFactLinks{
			Kind:      string(c.Fact.Kind()),
			Value:     c.Fact.Value(),
			Label:     info.Label,
			Hits:      c.Hits,
			Common:    c.Hits > link.MaxHits,
			FirstSeen: jsonTime(c.FirstSeen),
			LastSeen:  jsonTime(c.LastSeen),
			Names:     []string{},
		}
		if !f.Common {
			if f.Names, err = otherNames(cmd, store, c.Fact, name); err != nil {
				return err
			}
		}
		out.Facts = append(out.Facts, f)
	}

	if linksFormat == "json" {
		return json.NewEncoder(os.Stdout).Encode(out)
	}
	return writeHitLinks(os.Stdout, out)
}

// Why: The hit itself carries the fact, so one more row than the limit is read and the hit is left out.
func otherNames(cmd *cobra.Command, store *storage.DB, fact link.Fact, self string) ([]string, error) {
	hits, err := store.QueryHits(cmd.Context(), domain.QueryFilter{
		FactKind:  string(fact.Kind()),
		FactValue: fact.Value(),
		Limit:     linksLimit + 1,
		SortBy:    "created_at",
		SortDir:   "DESC",
	})
	if err != nil {
		return nil, fmt.Errorf("querying hits carrying %s: %w", fact.String(), err)
	}
	names := make([]string, 0, len(hits))
	for _, h := range hits {
		if h.Domain != self && len(names) < linksLimit {
			names = append(names, h.Domain)
		}
	}
	return names, nil
}

func writeHitLinks(w io.Writer, out wireHitLinks) error {
	ew := &errWriter{w: w}
	ew.printf("%s: %d facts\n", out.Domain, len(out.Facts))
	for _, f := range out.Facts {
		hits := strconv.Itoa(f.Hits) + " hits"
		if f.Common {
			hits = "common"
		}
		ew.printf("\n%s:%s\n  %s, %s, first %s, last %s\n", f.Kind, f.Value, f.Label, hits, f.FirstSeen, f.LastSeen)
		for _, n := range f.Names {
			ew.printf("  %s\n", n)
		}
	}
	ew.printf("\n%s\n", linkLead)
	return ew.err
}

func runLinksTop(cmd *cobra.Command, store *storage.DB) error {
	rows, err := topRows(cmd, store)
	if err != nil {
		return err
	}
	if linksFormat == "json" {
		enc := json.NewEncoder(os.Stdout)
		for _, r := range rows {
			if err := enc.Encode(r); err != nil {
				return fmt.Errorf("encoding fact as JSON: %w", err)
			}
		}
		return nil
	}
	if len(rows) == 0 {
		fmt.Fprintln(os.Stderr, "No shared facts found matching the given filters.")
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	ew := &errWriter{w: tw}
	ew.printf("KIND\tHITS\tLABEL\tFIRST_SEEN\tLAST_SEEN\tVALUE\n")
	for _, r := range rows {
		ew.printf("%s\t%d\t%s\t%s\t%s\t%s\n", r.Kind, r.Hits, r.Label, r.FirstSeen, r.LastSeen, r.Value)
	}
	if ew.err != nil {
		return ew.err
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, linkLead)
	return nil
}

func topRows(cmd *cobra.Command, store *storage.DB) ([]wireFactLinks, error) {
	kinds := link.Kinds
	if linksKind != "" {
		info, ok := link.Info(link.Kind(linksKind))
		if !ok {
			return nil, fmt.Errorf("unknown kind %q", linksKind)
		}
		kinds = []link.KindInfo{info}
	}
	var rows []wireFactLinks
	for _, info := range kinds {
		counts, err := store.TopFacts(cmd.Context(), info.Kind, linksMinHits, linksLimit)
		if err != nil {
			return nil, fmt.Errorf("reading top %s facts: %w", info.Kind, err)
		}
		for _, c := range counts {
			rows = append(rows, wireFactLinks{
				Kind:      string(info.Kind),
				Value:     c.Fact.Value(),
				Label:     info.Label,
				Hits:      c.Hits,
				Common:    c.Hits > link.MaxHits,
				FirstSeen: jsonTime(c.FirstSeen),
				LastSeen:  jsonTime(c.LastSeen),
				Names:     []string{},
			})
		}
	}
	return rows, nil
}
