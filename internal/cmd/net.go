// Does:  Defines the net commands: install the network table from its publisher or a file, report its state, and look up one address.
// Holds: A table is installed only after netmap accepts it, so a refused or failed update leaves the installed table unchanged.

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/fetch"
	"github.com/ul0gic/ctsnare/internal/netmap"
)

var (
	netUpdateFile   string
	netStatusFormat string
)

var netCmd = &cobra.Command{
	Use:   "net",
	Short: "Manage the local network table (address to hosting network)",
	Long: `Manage the local table that maps an address to its hosting network
(its AS number and name), used to label probed hits with the fact asn:AS<n>.
The table lives beside the database and changes only by 'ctsnare net update'.

Examples:
  ctsnare net update
  ctsnare net update --file ip2asn-combined.tsv.gz
  ctsnare net status
  ctsnare net lookup 203.0.113.7`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	},
}

var netUpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Download and install the network table",
	Long: `Download the iptoasn.com combined table with one GET, check it, and
install it beside the database. With --file, install a copy you already have
and make no request. A table that fails its checks is refused and the
installed one is left unchanged.

Examples:
  ctsnare net update
  ctsnare net update --file ./ip2asn-combined.tsv.gz`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runNetUpdate,
}

var netStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show the installed network table, its rows and its age",
	Long: `Show whether a network table is installed, how many rows it holds and
the date its publisher gave it. A table over 30 days old, or with no date, is
reported as stale.

Examples:
  ctsnare net status
  ctsnare net status --format json`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runNetStatus,
}

var netLookupCmd = &cobra.Command{
	Use:   "lookup <address>",
	Short: "Show the hosting network of one address",
	Long: `Look up one IPv4 or IPv6 address in the installed network table.

Examples:
  ctsnare net lookup 203.0.113.7`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runNetLookup,
}

func init() {
	netUpdateCmd.Flags().StringVar(&netUpdateFile, "file", "", "install this table file instead of downloading one")
	netStatusCmd.Flags().StringVar(&netStatusFormat, "format", "table", "output format: table or json")

	netCmd.AddCommand(netUpdateCmd)
	netCmd.AddCommand(netStatusCmd)
	netCmd.AddCommand(netLookupCmd)
	rootCmd.AddCommand(netCmd)
}

func netDir() (string, error) {
	cfg, err := loadConfig()
	if err != nil {
		return "", fmt.Errorf("loading config: %w", err)
	}
	config.MergeFlags(cfg, dbPath, 0, 0, 0, 0)
	return filepath.Dir(cfg.DBPath), nil
}

func runNetUpdate(cmd *cobra.Command, _ []string) error {
	dir, err := netDir()
	if err != nil {
		return err
	}
	var gz []byte
	if netUpdateFile != "" {
		if gz, err = readTableFile(netUpdateFile); err != nil {
			return err
		}
	} else {
		client := fetch.New(fetch.UserAgent(resolveVersion(), ""), 60*time.Second)
		if gz, err = client.Get(cmd.Context(), netmap.SourceURL, netmap.MaxTableBytes); err != nil {
			return fmt.Errorf("network table fetch failed: %s", fetch.Classify(err))
		}
	}

	rows, err := netmap.Install(dir, gz)
	if err != nil {
		if isTableRefusal(err) {
			return fmt.Errorf("network table refused: %w; the installed table is unchanged", err)
		}
		return fmt.Errorf("installing network table: %w; the installed table is unchanged", err)
	}
	fmt.Printf("installed network table %s: %d rows\n", filepath.Join(dir, netmap.FileName), rows)
	return nil
}

// Does:  Reads a table file the operator named, through a root on its folder, refusing one over the table size limit.
func readTableFile(path string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	defer closeRoot(root)
	f, err := root.Open(filepath.Base(path))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	defer f.Close()
	gz, err := io.ReadAll(io.LimitReader(f, netmap.MaxTableBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if len(gz) > netmap.MaxTableBytes {
		return nil, fmt.Errorf("network table refused: %w; the installed table is unchanged", netmap.ErrTooLarge)
	}
	return gz, nil
}

func isTableRefusal(err error) bool {
	return errors.Is(err, netmap.ErrTooLarge) || errors.Is(err, netmap.ErrMalformed) || errors.Is(err, netmap.ErrTooFewRows)
}

// Does:  Opens the installed table, turning each refusal into the words the net commands print.
func openNetTable(dir string) (*netmap.Table, error) {
	t, err := netmap.Open(dir)
	path := filepath.Join(dir, netmap.FileName)
	switch {
	case err == nil:
		return t, nil
	case errors.Is(err, netmap.ErrNotInstalled):
		return nil, err
	case errors.Is(err, netmap.ErrUnsafeFile):
		return nil, fmt.Errorf("network table %s: a link, or writable by group or others", path)
	case isTableRefusal(err):
		return nil, fmt.Errorf("network table unusable (%w)", err)
	}
	return nil, fmt.Errorf("reading network table %s: %w", path, err)
}

type wireNetStatus struct {
	Installed bool   `json:"installed"`
	Path      string `json:"path"`
	Rows      int    `json:"rows,omitempty"`
	Dated     string `json:"dated,omitempty"`
	AgeDays   *int   `json:"age_days,omitempty"`
	Stale     bool   `json:"stale"`
}

func runNetStatus(_ *cobra.Command, _ []string) error {
	dir, err := netDir()
	if err != nil {
		return err
	}
	out, err := netStatus(dir)
	if err != nil {
		return err
	}
	if netStatusFormat == "json" {
		return json.NewEncoder(os.Stdout).Encode(out)
	}
	ew := &errWriter{w: os.Stdout}
	if !out.Installed {
		ew.printf("installed: no\npath: %s\n", out.Path)
		return ew.err
	}
	ew.printf("installed: yes\npath: %s\nrows: %d\n", out.Path, out.Rows)
	if out.AgeDays != nil {
		ew.printf("dated: %s (%d days old)\n", out.Dated, *out.AgeDays)
	}
	if ew.err != nil {
		return ew.err
	}
	switch {
	case out.AgeDays == nil:
		fmt.Fprintln(os.Stderr, "warning: network table carries no date, so its age is unknown (ctsnare net update)")
	case out.Stale:
		fmt.Fprintf(os.Stderr, "warning: network table is %d days old (ctsnare net update)\n", *out.AgeDays)
	}
	return nil
}

// Why: The table's age is the date its publisher wrote into it; the file's own time is only when it was installed.
func netStatus(dir string) (wireNetStatus, error) {
	out := wireNetStatus{Path: filepath.Join(dir, netmap.FileName)}
	t, err := openNetTable(dir)
	if errors.Is(err, netmap.ErrNotInstalled) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Installed, out.Rows, out.Stale = true, t.Rows(), true
	if dated := t.Dated(); !dated.IsZero() {
		age := time.Since(dated)
		days := int(age / (24 * time.Hour))
		out.Dated, out.AgeDays, out.Stale = dated.UTC().Format(time.RFC3339), &days, age > netmap.StaleAfter
	}
	return out, nil
}

// Why: A close error on a folder handle at exit is not actionable, so it is logged at debug level as closeStore does.
func closeRoot(r *os.Root) {
	if err := r.Close(); err != nil {
		slog.Debug("closing folder", "error", err)
	}
}

func runNetLookup(_ *cobra.Command, args []string) error {
	addr, err := netip.ParseAddr(args[0])
	if err != nil {
		return fmt.Errorf("invalid address %q", args[0])
	}
	dir, err := netDir()
	if err != nil {
		return err
	}
	t, err := openNetTable(dir)
	if errors.Is(err, netmap.ErrNotInstalled) {
		return errors.New("no network table installed (ctsnare net update)")
	}
	if err != nil {
		return err
	}
	n, ok := t.Lookup(addr)
	if !ok {
		_, err = fmt.Printf("%s: in no routed network of the table\n", addr)
		return err
	}
	_, err = fmt.Printf("AS%d %s\n", n.Number, n.Name)
	return err
}
