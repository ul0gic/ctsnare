// Does:  Defines the kit commands: report the loaded kit rules, rescan saved pages against them, and draft a rule from pages that share strings.
// Holds: A scan replaces only kit labels and only for a hit with a page on disk; a hit judged on no page keeps the labels it has.

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
	"github.com/ul0gic/ctsnare/internal/kitrule"
	"github.com/ul0gic/ctsnare/internal/link"
	"github.com/ul0gic/ctsnare/internal/pagestore"
	"github.com/ul0gic/ctsnare/internal/storage"
)

// Why: A scan reads page rows 500 at a time, so one batch of their hits fits one read of their facts.
const kitScanPage = 500

// Why: At most this many pages each side keeps a draft's memory near 400 MiB at the 1 MiB page cap.
const kitDraftPages = 200

var (
	kitRulesFormat string
	kitDraftCamp   int64
	kitDraftTitle  string
)

var kitCmd = &cobra.Command{
	Use:   "kit",
	Short: "Phishing-kit rules: list them, rescan saved pages, draft a rule",
	Long: `Work with the phishing-kit rules named by [kit] rules: IOK-format YAML
files, one rule each. A rule that matches a saved page labels its hit with
the fact kit:<rule title>.

Examples:
  ctsnare kit rules
  ctsnare kit scan
  ctsnare kit draft a.example b.example > draft.yml`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	},
}

var kitRulesCmd = &cobra.Command{
	Use:   "rules",
	Short: "Show which kit rules load and why others are skipped",
	Long: `Load the rules named by [kit] rules and report how many loaded and each
file skipped with its reason.

Examples:
  ctsnare kit rules
  ctsnare kit rules --format json`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runKitRules,
}

var kitScanCmd = &cobra.Command{
	Use:   "scan",
	Short: "Match every saved page against the current kit rules",
	Long: `Match every saved page against the rules named by [kit] rules and
replace each hit's kit labels with what matched. No request is made. A hit
whose page is no longer on disk keeps the labels it has; they were not
judged by the current rules. Safe beside a running watch.

Examples:
  ctsnare kit scan`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runKitScan,
}

var kitDraftCmd = &cobra.Command{
	Use:   "draft [domain]...",
	Short: "Draft a kit rule from strings the given hits' pages share",
	Long: `Draft one IOK rule from the strings every given hit's saved page holds
and recent other pages lack, and print it as YAML. Review it before use.
Give two or more domains, or --campaign to use its members' pages.

Note: a draft never holds a token, a URL, an address, or an unbroken run of 30 or more letters, digits, - and _ that has both a letter and a digit (keys, hashes, generated class names); add such a string by hand once you know it is not a credential.

Examples:
  ctsnare kit draft a.example b.example > rules/draft.yml
  ctsnare kit draft --campaign 12 --title "acme panel"`,
	Args:         cobra.ArbitraryArgs,
	SilenceUsage: true,
	RunE:         runKitDraft,
}

func init() {
	kitRulesCmd.Flags().StringVar(&kitRulesFormat, "format", "table", "output format: table or json")
	kitDraftCmd.Flags().Int64Var(&kitDraftCamp, "campaign", 0, "draft from the saved pages of this campaign's members")
	kitDraftCmd.Flags().StringVar(&kitDraftTitle, "title", "", `rule title (default "draft <date>")`)

	kitCmd.AddCommand(kitRulesCmd)
	kitCmd.AddCommand(kitScanCmd)
	kitCmd.AddCommand(kitDraftCmd)
	rootCmd.AddCommand(kitCmd)
}

func loadKitRules(cfg *config.Config) (*kitrule.Set, kitrule.LoadReport, error) {
	set, rep, err := kitrule.Load(cfg.Kit.Rules)
	if errors.Is(err, kitrule.ErrIsLink) {
		return nil, rep, fmt.Errorf("kit rules: %s: is a link; name the folder or file itself", cfg.Kit.Rules)
	}
	if err != nil {
		return nil, rep, fmt.Errorf("kit rules: %s: cannot be read", cfg.Kit.Rules)
	}
	return set, rep, nil
}

type wireSkip struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

type wireKitRules struct {
	Dir     string     `json:"dir"`
	Loaded  int        `json:"loaded"`
	Skipped []wireSkip `json:"skipped"`
}

func runKitRules(_ *cobra.Command, _ []string) error {
	cfg, err := loadMergedConfig()
	if err != nil {
		return err
	}
	_, rep, err := loadKitRules(cfg)
	if err != nil {
		return err
	}
	out := wireKitRules{Dir: cfg.Kit.Rules, Loaded: rep.Loaded, Skipped: make([]wireSkip, 0, len(rep.Skipped))}
	var reasons []string
	byReason := map[string]int{}
	for _, s := range rep.Skipped {
		out.Skipped = append(out.Skipped, wireSkip{File: s.File, Reason: s.Reason})
		if byReason[s.Reason] == 0 {
			reasons = append(reasons, s.Reason)
		}
		byReason[s.Reason]++
	}
	if kitRulesFormat == "json" {
		return json.NewEncoder(os.Stdout).Encode(out)
	}
	counts := make([]string, len(reasons))
	for i, r := range reasons {
		counts[i] = fmt.Sprintf("%s: %d", r, byReason[r])
	}
	ew := &errWriter{w: os.Stdout}
	from := out.Dir
	if from == "" {
		from = "nowhere ([kit] rules is not set)"
	}
	ew.printf("loaded %d rules from %s; skipped %d", out.Loaded, from, len(out.Skipped))
	if len(counts) > 0 {
		ew.printf(" (%s)", strings.Join(counts, ", "))
	}
	ew.printf("\n")
	for _, s := range out.Skipped {
		ew.printf("  %s: %s\n", s.File, s.Reason)
	}
	return ew.err
}

type kitScanCounts struct {
	scanned, changed, notOnDisk, failed int
}

func runKitScan(cmd *cobra.Command, _ []string) error {
	cfg, err := loadMergedConfig()
	if err != nil {
		return err
	}
	rules, _, err := loadKitRules(cfg)
	if err != nil {
		return err
	}
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer closeStore(store)
	ps, err := openPageStore(cfg)
	if err != nil {
		return err
	}
	defer closePageStore(ps)

	ctx := cmd.Context()
	var n kitScanCounts
	var after int64
	for {
		recs, last, err := store.PagesAfter(ctx, after, kitScanPage)
		if err != nil {
			return fmt.Errorf("reading page rows after %d hits scanned: %w", n.scanned, err)
		}
		if last == 0 {
			break
		}
		if err := scanPageBatch(cmd, store, ps, rules, recs, &n); err != nil {
			return err
		}
		after = last
	}
	fmt.Printf("scanned %d hits, changed %d, not on disk %d (their labels were kept, not judged), failed %d\n",
		n.scanned, n.changed, n.notOnDisk, n.failed)
	if n.failed > 0 {
		return fmt.Errorf("kit labels of %d hits were not written", n.failed)
	}
	return nil
}

// Does:  Matches one batch of page rows, grouped by hit, and replaces the kit labels of each hit whose labels changed.
func scanPageBatch(cmd *cobra.Command, store *storage.DB, ps *pagestore.Store, rules *kitrule.Set,
	recs []domain.PageRecord, n *kitScanCounts,
) error {
	groups := hitGroups(recs)
	names := make([]string, len(groups))
	for i, g := range groups {
		names[i] = g[0].Domain
	}
	stored, err := store.FactsOfHits(cmd.Context(), names)
	if err != nil {
		return fmt.Errorf("reading kit labels after %d hits scanned: %w", n.scanned, err)
	}
	now := time.Now().UTC()
	for _, g := range groups {
		n.scanned++
		scanHit(cmd, store, ps, rules, g, stored[g[0].Domain], now, n)
	}
	return nil
}

// Why: Page rows come ordered by hit, so each hit's rows are one run of the slice.
func hitGroups(recs []domain.PageRecord) [][]domain.PageRecord {
	var groups [][]domain.PageRecord
	for start := 0; start < len(recs); {
		end := start + 1
		for end < len(recs) && recs[end].Domain == recs[start].Domain {
			end++
		}
		groups = append(groups, recs[start:end])
		start = end
	}
	return groups
}

func scanHit(cmd *cobra.Command, store *storage.DB, ps *pagestore.Store, rules *kitrule.Set,
	recs []domain.PageRecord, stored []link.Fact, now time.Time, n *kitScanCounts,
) {
	titles, judged, err := matchHitPages(ps, rules, recs)
	switch {
	case err != nil:
		n.failed++
		return
	case !judged:
		n.notOnDisk++
		return
	}
	facts := kitFacts(titles)
	if sameKitFacts(stored, facts) {
		return
	}
	if err := store.ReplaceFacts(cmd.Context(), recs[0].Domain, link.KindKit, facts, now); err != nil {
		n.failed++
		return
	}
	n.changed++
}

// Does:  Returns the rule titles one hit's own saved pages match; judged is false when none of its pages could be read.
func matchHitPages(ps *pagestore.Store, rules *kitrule.Set, recs []domain.PageRecord) ([]string, bool, error) {
	var titles []string
	judged := false
	for _, r := range recs {
		// Why: A page served after a redirect off the hit's registrable domain is another site's page, not the hit's.
		if r.FinalHost != "" && domainutil.BaseDomain(r.FinalHost) != domainutil.BaseDomain(r.Domain) {
			judged = true
			continue
		}
		body, err := ps.Get(r.SHA256)
		if errors.Is(err, pagestore.ErrNotOnDisk) || errors.Is(err, pagestore.ErrAltered) || errors.Is(err, pagestore.ErrBadName) {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		judged = true
		for _, t := range rules.Match(kitrule.FieldsOf(r.Domain, body)) {
			if !slices.Contains(titles, t) {
				titles = append(titles, t)
			}
		}
	}
	return titles, judged, nil
}

func kitFacts(titles []string) []link.Fact {
	facts := make([]link.Fact, 0, len(titles))
	for _, t := range titles {
		if f, ok := link.New(link.KindKit, t); ok && len(facts) < link.MaxPerHit {
			facts = append(facts, f)
		}
	}
	return facts
}

func sameKitFacts(stored, facts []link.Fact) bool {
	var kits []link.Fact
	for _, f := range stored {
		if f.Kind() == link.KindKit {
			kits = append(kits, f)
		}
	}
	if len(kits) != len(facts) {
		return false
	}
	for _, f := range facts {
		if !slices.Contains(kits, f) {
			return false
		}
	}
	return true
}

func runKitDraft(cmd *cobra.Command, args []string) error {
	if (len(args) == 0) == (kitDraftCamp == 0) {
		return errors.New("give two or more domains, or --campaign")
	}
	cfg, err := loadMergedConfig()
	if err != nil {
		return err
	}
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer closeStore(store)
	ps, err := openPageStore(cfg)
	if err != nil {
		return err
	}
	defer closePageStore(ps)

	names := args
	if kitDraftCamp != 0 {
		if names, err = campaignMemberNames(cmd, store, kitDraftCamp); err != nil {
			return err
		}
	}
	members, memberNames, exclude, err := draftMembers(cmd, store, ps, names)
	if err != nil {
		return err
	}
	others, err := draftOthers(cmd, store, ps, memberNames)
	if err != nil {
		return err
	}

	draft, err := draftRule(members, others, exclude)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(draft)
	return err
}

func draftRule(members, others [][]byte, exclude []string) ([]byte, error) {
	now := time.Now().UTC()
	title := kitDraftTitle
	if title == "" {
		title = "draft " + now.Format(time.DateOnly)
	}
	draft, err := kitrule.Draft(title, members, others, exclude, now)
	switch {
	case errors.Is(err, kitrule.ErrTooFewPages):
		return nil, errors.New("kit draft needs at least two saved pages")
	case errors.Is(err, kitrule.ErrNothingShared):
		return nil, errors.New("the given pages share no string that the comparison pages lack")
	case err != nil:
		return nil, fmt.Errorf("drafting rule: %w", err)
	}
	return draft, nil
}

// Does:  Reads the recent pages of other hits that are still on disk, which a draft's strings must not appear in.
func draftOthers(cmd *cobra.Command, store *storage.DB, ps *pagestore.Store, memberNames []string) ([][]byte, error) {
	hashes, err := store.RecentPageHashes(cmd.Context(), memberNames, kitDraftPages)
	if err != nil {
		return nil, fmt.Errorf("reading comparison pages: %w", err)
	}
	others := make([][]byte, 0, len(hashes))
	for _, h := range hashes {
		if body, getErr := ps.Get(h); getErr == nil {
			others = append(others, body)
		}
	}
	return others, nil
}

// Does:  Reads one saved page per member, with the names a draft leaves out; a named domain with no page on disk is an error, a campaign member is skipped.
func draftMembers(cmd *cobra.Command, store *storage.DB, ps *pagestore.Store, names []string,
) ([][]byte, []string, []string, error) {
	var members [][]byte
	var memberNames, exclude []string
	for _, name := range names {
		hit, err := store.GetHit(cmd.Context(), name)
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil, nil, fmt.Errorf("%s is not a stored hit", name)
		}
		if err != nil {
			return nil, nil, nil, fmt.Errorf("reading %s: %w", name, err)
		}
		body, err := firstPageOnDisk(cmd, store, ps, name)
		switch {
		case err != nil:
			return nil, nil, nil, err
		case body == nil && kitDraftCamp != 0:
			continue
		case body == nil:
			return nil, nil, nil, fmt.Errorf("%s has no saved page on disk", name)
		}
		members = append(members, body)
		memberNames = append(memberNames, name)
		exclude = append(exclude, name, hit.BaseDomain)
		if len(members) == kitDraftPages {
			break
		}
	}
	return members, memberNames, exclude, nil
}

func campaignMemberNames(cmd *cobra.Command, store *storage.DB, id int64) ([]string, error) {
	if err := campaignExists(cmd, store, id); err != nil {
		return nil, err
	}
	hits, err := store.QueryHits(cmd.Context(), domain.QueryFilter{CampaignID: id, SortBy: "created_at", SortDir: "ASC"})
	if err != nil {
		return nil, fmt.Errorf("querying members of campaign %d: %w", id, err)
	}
	names := make([]string, len(hits))
	for i, h := range hits {
		names[i] = h.Domain
	}
	return names, nil
}

// Does:  Returns the bytes of a hit's first page row whose file is on disk and intact, browser read first; nil when none is.
func firstPageOnDisk(cmd *cobra.Command, store *storage.DB, ps *pagestore.Store, name string) ([]byte, error) {
	recs, err := store.PagesOf(cmd.Context(), name)
	if err != nil {
		return nil, fmt.Errorf("reading pages of %s: %w", name, err)
	}
	for _, r := range recs {
		if body, err := ps.Get(r.SHA256); err == nil {
			return body, nil
		}
	}
	return nil, nil
}
