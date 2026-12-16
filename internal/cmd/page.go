// Does:  Defines the page commands: the saved page store's totals, one hit's page reads with their facts, and pruning pages by age.
// Holds: Page bytes reach the terminal only as cleaned text, one line at a time, and only from a file whose hash still matches its name.

package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
	"github.com/ul0gic/ctsnare/internal/link"
	"github.com/ul0gic/ctsnare/internal/pagestore"
	"github.com/ul0gic/ctsnare/internal/storage"
)

// Why: A page line past this many runes is cut, so one minified script line cannot flood the terminal.
const pageSourceLineRunes = 2000

var (
	pageStatusFormat string
	pageShowFormat   string
	pageShowSource   bool
	pagePruneBefore  string
)

var pageCmd = &cobra.Command{
	Use:   "page",
	Short: "Inspect and prune saved pages",
	Long: `Inspect the pages 'watch' saved when [enrichment] pages is on, and prune
them by age. Saved pages hold attacker-written bytes; they are never run and
are shown only as cleaned text.

Examples:
  ctsnare page status
  ctsnare page show login-paypa1.com
  ctsnare page show login-paypa1.com --source
  ctsnare page prune --before 30d`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	},
}

var pageStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show the page store's files, bytes and cap",
	Long: `Show how many page files the store holds, their size on disk, the cap
set by [enrichment] pages_max_bytes, and whether the store is full.

Examples:
  ctsnare page status
  ctsnare page status --format json`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runPageStatus,
}

var pageShowCmd = &cobra.Command{
	Use:   "show <domain>",
	Short: "Show one hit's page reads, cloak verdict, facts and kits",
	Long: `Show each page read of one stored hit (as this tool and, with the cloak
check on, as a browser), whether its bytes are still on disk, the cloak
verdict, the facts the hit carries and the kit rules its page matched.
With --source, print each page on disk as cleaned text.

Examples:
  ctsnare page show login-paypa1.com
  ctsnare page show login-paypa1.com --source
  ctsnare page show login-paypa1.com --format json`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runPageShow,
}

var pagePruneCmd = &cobra.Command{
	Use:   "prune",
	Short: "Delete saved pages not read again within a duration",
	Long: `Delete every saved page file whose last read is older than --before.
A hit whose page is pruned keeps its row and its facts; 'page show' then
reads 'bytes not on disk'.

Examples:
  ctsnare page prune --before 30d
  ctsnare page prune --before 72h`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runPagePrune,
}

func init() {
	pageStatusCmd.Flags().StringVar(&pageStatusFormat, "format", "table", "output format: table or json")
	pageShowCmd.Flags().StringVar(&pageShowFormat, "format", "table", "output format: table or json")
	pageShowCmd.Flags().BoolVar(&pageShowSource, "source", false, "also print each page on disk as cleaned text")
	pagePruneCmd.Flags().StringVar(&pagePruneBefore, "before", "", `required: delete pages last read longer ago than this (e.g., "72h", "30d")`)

	pageCmd.AddCommand(pageStatusCmd)
	pageCmd.AddCommand(pageShowCmd)
	pageCmd.AddCommand(pagePruneCmd)
	rootCmd.AddCommand(pageCmd)
}

func pageDir(cfg *config.Config) string {
	return filepath.Join(filepath.Dir(cfg.DBPath), pagestore.DirName)
}

func openPageStore(cfg *config.Config) (*pagestore.Store, error) {
	dir := pageDir(cfg)
	ps, err := pagestore.Open(dir, cfg.Enrichment.PagesMaxBytes)
	if errors.Is(err, pagestore.ErrUnsafeDir) {
		return nil, fmt.Errorf("page store %s: a link, or writable by group or others; refusing to use it", dir)
	}
	if err != nil {
		return nil, fmt.Errorf("opening page store %s: %w", dir, err)
	}
	return ps, nil
}

func closePageStore(ps *pagestore.Store) {
	if err := ps.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "warning: closing page store: %v\n", err)
	}
}

func loadMergedConfig() (*config.Config, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	config.MergeFlags(cfg, dbPath, 0, 0, 0, 0)
	return cfg, nil
}

type wirePageStatus struct {
	Dir      string `json:"dir"`
	Files    int    `json:"files"`
	Bytes    int64  `json:"bytes"`
	MaxBytes int64  `json:"max_bytes"`
	Full     bool   `json:"full"`
}

func runPageStatus(_ *cobra.Command, _ []string) error {
	cfg, err := loadMergedConfig()
	if err != nil {
		return err
	}
	ps, err := openPageStore(cfg)
	if err != nil {
		return err
	}
	defer closePageStore(ps)
	st, err := ps.Stats()
	if err != nil {
		return fmt.Errorf("reading page store totals: %w", err)
	}
	out := wirePageStatus{Dir: pageDir(cfg), Files: st.Files, Bytes: st.Bytes, MaxBytes: st.MaxBytes, Full: st.Full()}
	if pageStatusFormat == "json" {
		return json.NewEncoder(os.Stdout).Encode(out)
	}
	_, err = fmt.Printf("page store %s: %d files, %d of %d bytes, full %t\n", out.Dir, out.Files, out.Bytes, out.MaxBytes, out.Full)
	return err
}

type wirePage struct {
	Identity       string `json:"identity"`
	FetchedAt      string `json:"fetched_at"`
	Status         int    `json:"status"`
	FinalHost      string `json:"final_host"`
	Title          string `json:"title"`
	PasswordFields int    `json:"password_fields"`
	SHA256         string `json:"sha256"`
	Size           int64  `json:"size"`
	Truncated      bool   `json:"truncated"`
	FactsDropped   int    `json:"facts_dropped"`
	OnDisk         bool   `json:"on_disk"`
	Path           string `json:"path"`
	altered        bool
	body           []byte
}

type wireFact struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Label string `json:"label"`
}

type wirePageShow struct {
	Domain       string     `json:"domain"`
	Pages        []wirePage `json:"pages"`
	Cloak        string     `json:"cloak"`
	CloakReasons []string   `json:"cloak_reasons"`
	Facts        []wireFact `json:"facts"`
	Kits         []string   `json:"kits"`
}

func runPageShow(cmd *cobra.Command, args []string) error {
	name := args[0]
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

	out, err := readPageShow(cmd, store, ps, name)
	if err != nil {
		return err
	}
	if pageShowFormat == "json" {
		return json.NewEncoder(os.Stdout).Encode(out)
	}
	return writePageShow(os.Stdout, out)
}

func readPageShow(cmd *cobra.Command, store *storage.DB, ps *pagestore.Store, name string) (wirePageShow, error) {
	ctx := cmd.Context()
	hit, err := store.GetHit(ctx, name)
	if errors.Is(err, domain.ErrNotFound) {
		return wirePageShow{}, fmt.Errorf("%s is not a stored hit", name)
	}
	if err != nil {
		return wirePageShow{}, fmt.Errorf("reading %s: %w", name, err)
	}
	recs, err := store.PagesOf(ctx, name)
	if err != nil {
		return wirePageShow{}, fmt.Errorf("reading pages of %s: %w", name, err)
	}
	counts, err := store.HitFacts(ctx, name)
	if err != nil {
		return wirePageShow{}, fmt.Errorf("reading facts of %s: %w", name, err)
	}

	out := wirePageShow{
		Domain: name, Pages: make([]wirePage, 0, len(recs)), Cloak: hit.Cloak, CloakReasons: list(hit.CloakReasons),
		Facts: make([]wireFact, 0, len(counts)), Kits: []string{},
	}
	for _, r := range recs {
		p, err := pageRow(ps, r)
		if err != nil {
			return wirePageShow{}, fmt.Errorf("reading saved page of %s: %w", name, err)
		}
		out.Pages = append(out.Pages, p)
	}
	for _, c := range counts {
		info, _ := link.Info(c.Fact.Kind())
		out.Facts = append(out.Facts, wireFact{Kind: string(c.Fact.Kind()), Value: c.Fact.Value(), Label: info.Label})
		if c.Fact.Kind() == link.KindKit {
			out.Kits = append(out.Kits, c.Fact.Value())
		}
	}
	return out, nil
}

// Does:  Describes one page row with whether its bytes are on disk and intact, reading them once.
func pageRow(ps *pagestore.Store, r domain.PageRecord) (wirePage, error) {
	p := wirePage{
		Identity: r.Identity, FetchedAt: jsonTime(r.FetchedAt), Status: r.Status, FinalHost: r.FinalHost,
		Title: r.Title, PasswordFields: r.PasswordFields, SHA256: r.SHA256, Size: r.Size,
		Truncated: r.Truncated, FactsDropped: r.FactsDropped, Path: ps.Path(r.SHA256),
	}
	body, err := ps.Get(r.SHA256)
	switch {
	case err == nil:
		p.OnDisk, p.body = true, body
	case errors.Is(err, pagestore.ErrAltered):
		p.altered = true
	case errors.Is(err, pagestore.ErrNotOnDisk), errors.Is(err, pagestore.ErrBadName):
	default:
		return wirePage{}, err
	}
	return p, nil
}

// Why: encoding/json writes a nil slice as null, and every list in the output is [] when empty.
func list(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func writePageShow(w io.Writer, out wirePageShow) error {
	ew := &errWriter{w: w}
	ew.printf("%s\n", out.Domain)
	switch {
	case out.Cloak == "":
		ew.printf("cloak: not compared\n")
	case len(out.CloakReasons) > 0:
		ew.printf("cloak: %s (%s)\n", out.Cloak, strings.Join(out.CloakReasons, ", "))
	default:
		ew.printf("cloak: %s\n", out.Cloak)
	}
	if len(out.Pages) == 0 {
		ew.printf("no page read\n")
	}
	for _, p := range out.Pages {
		writePageLines(ew, p)
	}
	ew.printf("\nfacts:\n")
	for _, f := range out.Facts {
		ew.printf("  %s:%s  %s\n", f.Kind, f.Value, f.Label)
	}
	ew.printf("kits: %s\n", strings.Join(out.Kits, ", "))
	if pageShowSource {
		for _, p := range out.Pages {
			writePageSource(ew, p)
		}
	}
	return ew.err
}

func writePageLines(ew *errWriter, p wirePage) {
	truncated := ""
	if p.Truncated {
		truncated = ", truncated"
	}
	ew.printf("\npage %s: fetched %s, status %d, final host %s, %d password fields, %d bytes%s\n",
		p.Identity, p.FetchedAt, p.Status, p.FinalHost, p.PasswordFields, p.Size, truncated)
	ew.printf("  title: %s\n  sha256 %s\n", p.Title, p.SHA256)
	switch {
	case p.OnDisk:
		ew.printf("  %s\n", p.Path)
	case p.altered:
		ew.printf("  file altered since it was saved: %s\n", p.Path)
	default:
		ew.printf("  bytes not on disk\n")
	}
	if p.FactsDropped > 0 {
		ew.printf("  %d values in this page were not kept as facts (too long, not plain text, or past 3 of a kind); the saved page holds them\n",
			p.FactsDropped)
	}
}

func writePageSource(ew *errWriter, p wirePage) {
	if !p.OnDisk {
		return
	}
	ew.printf("\n--- page %s, %s ---\n", p.Identity, p.SHA256)
	for line := range bytes.Lines(p.body) {
		ew.printf("%s\n", domainutil.CleanText(string(line), pageSourceLineRunes))
	}
}

func runPagePrune(_ *cobra.Command, _ []string) error {
	age, err := parseSince(pagePruneBefore)
	if err != nil || age <= 0 {
		return fmt.Errorf("invalid --before value %q: want a positive duration", pagePruneBefore)
	}
	cfg, err := loadMergedConfig()
	if err != nil {
		return err
	}
	ps, err := openPageStore(cfg)
	if err != nil {
		return err
	}
	defer closePageStore(ps)
	files, n, err := ps.Prune(time.Now().Add(-age))
	if err != nil {
		return fmt.Errorf("pruning pages after %d files, %d bytes freed: %w", files, n, err)
	}
	_, err = fmt.Printf("pruned %d page files, %d bytes freed\n", files, n)
	return err
}
