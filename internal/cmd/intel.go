// Does:  Defines the intel command: exports a selection of stored hits as a STIX 2.1 bundle or a MISP event.
// Holds: Nothing is written past a refused selection, and an --output file is replaced only by a whole export renamed over it.

package cmd

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/intel"
	"github.com/ul0gic/ctsnare/internal/link"
	"github.com/ul0gic/ctsnare/internal/storage"
)

// Why: The batch read of facts takes at most 1,000 names per call.
const intelBatch = 1000

var (
	intelFormat   string
	intelSince    string
	intelSeverity string
	intelCampaign int64
	intelLimit    int
	intelOrg      string
	intelOutput   string
)

var intelCmd = &cobra.Command{
	Use:   "intel",
	Short: "Export stored hits as threat intelligence (STIX 2.1 or MISP)",
	Long: `Export a selection of stored hits as observations: a STIX 2.1 bundle or
a MISP event, written to stdout or --output. Each name carries a note with
its heuristic score (not a verdict), its signals, where it was seen and what
its probe found. Addresses are written only for names found live. Values
seen in a page are note lines, never objects of their own.

The selection is refused, and nothing is written, when it holds more hits
than --limit.

Examples:
  ctsnare intel --format stix --since 24h --output today.json
  ctsnare intel --format misp --severity HIGH --org "Example CERT"
  ctsnare intel --campaign 12 --format stix`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runIntel,
}

func init() {
	intelCmd.Flags().StringVar(&intelFormat, "format", "stix", "export format: stix or misp")
	intelCmd.Flags().StringVar(&intelSince, "since", "", `only hits stored within this duration (e.g., "24h", "7d")`)
	intelCmd.Flags().StringVar(&intelSeverity, "severity", "", "only hits of this severity: HIGH, MED, or LOW")
	intelCmd.Flags().Int64Var(&intelCampaign, "campaign", 0, "only the members of this campaign id, exported as one group")
	intelCmd.Flags().IntVar(&intelLimit, "limit", intel.DefaultLimit, "most hits one export holds, 1 to "+strconv.Itoa(intel.MaxLimit))
	intelCmd.Flags().StringVar(&intelOrg, "org", "ctsnare", "organisation named as the producer of a MISP event")
	intelCmd.Flags().StringVar(&intelOutput, "output", "", "write to this file path instead of stdout")
	rootCmd.AddCommand(intelCmd)
}

func runIntel(cmd *cobra.Command, _ []string) error {
	opts := intel.Options{Org: intelOrg, Now: time.Now().UTC(), Selection: intelSelection(cmd)}
	since, err := checkIntelFlags(opts)
	if err != nil {
		return err
	}
	store, err := openDB()
	if err != nil {
		return err
	}
	defer closeStore(store)

	group, err := intelGroup(cmd, store)
	if err != nil {
		return err
	}
	hits, err := store.QueryHits(cmd.Context(), domain.QueryFilter{
		Since: since, Severity: intelSeverity, CampaignID: intelCampaign, Limit: intelLimit + 1,
	})
	if err != nil {
		return fmt.Errorf("querying hits: %w", err)
	}
	if len(hits) > intelLimit {
		return fmt.Errorf("selection holds more than %d hits; narrow it with --since, --severity or --campaign, or raise --limit (at most %d)",
			intelLimit, intel.MaxLimit)
	}

	if intelOutput != "" {
		return writeIntelFile(cmd, store, opts, hits, group)
	}
	exported, skipped, err := writeIntel(cmd, store, os.Stdout, opts, hits, group)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "exported %d names, skipped %d that are not hostnames\n", exported, skipped)
	return nil
}

// Does:  Refuses a --limit or --format the export cannot take, before the database is opened, and parses --since.
func checkIntelFlags(opts intel.Options) (time.Duration, error) {
	if intelLimit < 1 || intelLimit > intel.MaxLimit {
		return 0, fmt.Errorf("--limit wants 1 to %d", intel.MaxLimit)
	}
	if _, err := intel.New(intelFormat, io.Discard, opts); errors.Is(err, intel.ErrUnknownFormat) {
		return 0, fmt.Errorf("unknown format %q: want stix or misp", intelFormat)
	}
	since, err := parseSince(intelSince)
	if err != nil {
		return 0, fmt.Errorf("invalid --since value %q: %w", intelSince, err)
	}
	return since, nil
}

func intelGroup(cmd *cobra.Command, store *storage.DB) (*intel.Group, error) {
	if intelCampaign == 0 {
		return nil, nil
	}
	c, err := store.GetCampaign(cmd.Context(), intelCampaign)
	if errors.Is(err, domain.ErrNotFound) {
		return nil, fmt.Errorf("campaign %d not found", intelCampaign)
	}
	if err != nil {
		return nil, fmt.Errorf("reading campaign %d: %w", intelCampaign, err)
	}
	return &intel.Group{CampaignID: c.ID, Issuer: c.Issuer, Suffix: c.Suffix, Shape: c.Shape, Names: c.BaseDomainCount}, nil
}

// Does:  Writes the selection's one line, naming only the flags the user set, or all hits when none is.
func intelSelection(cmd *cobra.Command) string {
	var parts []string
	if intelSince != "" {
		parts = append(parts, "since="+intelSince)
	}
	if intelSeverity != "" {
		parts = append(parts, "severity="+intelSeverity)
	}
	if intelCampaign != 0 {
		parts = append(parts, "campaign="+strconv.FormatInt(intelCampaign, 10))
	}
	if cmd.Flags().Changed("limit") {
		parts = append(parts, "limit="+strconv.Itoa(intelLimit))
	}
	if len(parts) == 0 {
		return "all hits"
	}
	return strings.Join(parts, " ")
}

func writeIntel(cmd *cobra.Command, store *storage.DB, w io.Writer, opts intel.Options,
	hits []domain.Hit, group *intel.Group,
) (exported, skipped int, err error) {
	enc, err := intel.New(intelFormat, w, opts)
	if err != nil {
		return 0, 0, err
	}
	for start := 0; start < len(hits); start += intelBatch {
		e, s, batchErr := addIntelBatch(cmd, store, enc, hits[start:min(start+intelBatch, len(hits))])
		if batchErr != nil {
			return 0, 0, batchErr
		}
		exported, skipped = exported+e, skipped+s
	}
	err = enc.Close(group, skipped)
	if errors.Is(err, intel.ErrEmpty) {
		return 0, 0, errors.New("nothing to export: the selection holds no exportable name")
	}
	if err != nil {
		return 0, 0, fmt.Errorf("export not written: %s", writeFailure(err))
	}
	return exported, skipped, nil
}

func addIntelBatch(cmd *cobra.Command, store *storage.DB, enc intel.Encoder, batch []domain.Hit) (exported, skipped int, err error) {
	names := make([]string, len(batch))
	for i, h := range batch {
		names[i] = h.Domain
	}
	facts, err := store.FactsOfHits(cmd.Context(), names)
	if err != nil {
		return 0, 0, errors.New("export not written: database read failed")
	}
	for _, h := range batch {
		addErr := enc.Add(observation(h, facts[h.Domain]))
		switch {
		case errors.Is(addErr, intel.ErrNotExportable):
			skipped++
		case addErr != nil:
			return 0, 0, fmt.Errorf("export not written: %s", writeFailure(addErr))
		default:
			exported++
		}
	}
	return exported, skipped, nil
}

func observation(h domain.Hit, facts []link.Fact) intel.Observation {
	signals := make([]string, 0, len(h.Signals)+len(h.Held))
	signals = append(signals, h.Signals...)
	for _, p := range h.Held {
		if p.Detail == "" {
			signals = append(signals, p.Signal)
		} else {
			signals = append(signals, p.Signal+" ("+p.Detail+")")
		}
	}
	out := make([]intel.Fact, len(facts))
	for i, f := range facts {
		out[i] = intel.Fact{Kind: string(f.Kind()), Value: f.Value()}
	}
	return intel.Observation{
		Domain:         strings.TrimPrefix(h.Domain, "*."),
		FirstSeen:      h.CreatedAt,
		LastSeen:       h.UpdatedAt,
		Score:          h.Score,
		Severity:       string(h.Severity),
		Signals:        signals,
		Issuer:         h.Issuer,
		IssuerCN:       h.IssuerCN,
		CTLog:          h.CTLog,
		CertNotBefore:  h.CertNotBefore,
		Probed:         !h.LiveCheckedAt.IsZero(),
		IsLive:         h.IsLive,
		LiveCheckedAt:  h.LiveCheckedAt,
		LastLiveAt:     h.LastLiveAt,
		ResolvedIPs:    h.ResolvedIPs,
		PageTitle:      h.PageTitle,
		CloakReasons:   h.CloakReasons,
		CloakCheckedAt: h.CloakCheckedAt,
		Facts:          out,
	}
}

// Does:  Writes the export to a temporary file beside --output and renames it over the path only once the whole export is written.
func writeIntelFile(cmd *cobra.Command, store *storage.DB, opts intel.Options, hits []domain.Hit, group *intel.Group) error {
	root, err := os.OpenRoot(filepath.Dir(intelOutput))
	if err != nil {
		return fmt.Errorf("export not written: %s", writeFailure(err))
	}
	defer closeRoot(root)
	base := filepath.Base(intelOutput)
	f, tmp, err := createIntelTemp(root, base)
	if err != nil {
		return err
	}

	exported, skipped, err := writeIntel(cmd, store, f, opts, hits, group)
	if err == nil {
		err = finishIntelFile(root, f, tmp, base)
	} else if closeErr := f.Close(); closeErr != nil {
		slog.Debug("closing temporary export", "error", closeErr)
	}
	if err != nil {
		if rmErr := root.Remove(tmp); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "warning: temporary file %s was not removed\n", filepath.Join(filepath.Dir(intelOutput), tmp))
		}
		return err
	}
	fmt.Fprintf(os.Stderr, "exported %d names, skipped %d that are not hostnames\n", exported, skipped)
	return nil
}

// Why: The temporary name is random and created exclusively, so it can never be a file the user already keeps beside --output.
func createIntelTemp(root *os.Root, base string) (*os.File, string, error) {
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return nil, "", fmt.Errorf("export not written: %w", err)
	}
	tmp := "." + base + "." + hex.EncodeToString(rnd[:]) + ".tmp"
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, "", fmt.Errorf("export not written: %s", writeFailure(err))
	}
	return f, tmp, nil
}

func finishIntelFile(root *os.Root, f *os.File, tmp, base string) error {
	if err := f.Sync(); err != nil {
		if closeErr := f.Close(); closeErr != nil {
			slog.Debug("closing temporary export", "error", closeErr)
		}
		return fmt.Errorf("export not written: %s", writeFailure(err))
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("export not written: %s", writeFailure(err))
	}
	if err := root.Rename(tmp, base); err != nil {
		return fmt.Errorf("export not written: %s", writeFailure(err))
	}
	return nil
}

func writeFailure(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "permission denied"
	case errors.Is(err, fs.ErrNotExist):
		return "no such directory"
	case errors.Is(err, syscall.ENOSPC):
		return "no space left"
	}
	return "write failed"
}
