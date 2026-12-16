// Does:  Defines the logs command: the selected log set joined with each log's stored position and status.
// Holds: A missing database is never created here; its logs are shown with zero cursor fields.

package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/fetch"
	"github.com/ul0gic/ctsnare/internal/loglist"
	"github.com/ul0gic/ctsnare/internal/storage"
)

var (
	logsRefresh bool
	logsFormat  string
)

var logsCmd = &cobra.Command{
	Use:   "logs",
	Short: "Show the CT logs a run reads, with each log's position and status",
	Long: `Show the CT logs a run reads: the set selected from Chrome's signed log
list (or the [[ct_logs]] entries of the config file), the list's source and
age, and for each log its stored position, skipped entries and last status.

A start fetches the list when the one held is more than a day old, counted
from the list's own signed time, so starts keep fetching while the newest
published list is over a day old; --refresh fetches it now.

Examples:
  ctsnare logs
  ctsnare logs --refresh
  ctsnare logs --format json | jq '.logs[] | select(.status != "ok")'`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runLogs,
}

func init() {
	logsCmd.Flags().BoolVar(&logsRefresh, "refresh", false, "fetch the log list now instead of at a start when the held one's signed time is more than a day old")
	logsCmd.Flags().StringVar(&logsFormat, "format", "table", "output format: table or json")

	rootCmd.AddCommand(logsCmd)
}

type logsReport struct {
	Source        string     `json:"source"`
	ListTimestamp string     `json:"list_timestamp"`
	Available     int        `json:"available"`
	Warning       string     `json:"warning"`
	Logs          []logEntry `json:"logs"`
}

type logEntry struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Operator  string `json:"operator"`
	Kind      string `json:"kind"`
	State     string `json:"state"`
	NextIndex int64  `json:"next_index"`
	TreeSize  int64  `json:"tree_size"`
	Skipped   int64  `json:"skipped"`
	Status    string `json:"status"`
	UpdatedAt string `json:"updated_at"`
}

func runLogs(cmd *cobra.Command, _ []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	config.MergeFlags(cfg, dbPath, 0, 0, 0, 0)
	store, err := openIfPresent(cfg.DBPath)
	if err != nil {
		return err
	}
	if store != nil {
		defer closeStore(store)
	}

	ctx := cmd.Context()
	client := fetch.New(fetch.UserAgent(resolveVersion(), ""), 30*time.Second)
	res, err := loglist.Load(ctx, cfg, client, filepath.Dir(cfg.DBPath), logsRefresh)
	if err != nil {
		return err
	}
	if res.Warning != "" {
		fmt.Fprintln(os.Stderr, "warning: "+res.Warning)
	}

	report, err := joinCursors(ctx, store, res)
	if err != nil {
		return err
	}

	if logsFormat == "json" {
		return json.NewEncoder(os.Stdout).Encode(report)
	}
	return writeLogsTable(os.Stdout, report, res, cfg.Logs.Operators)
}

// Does:  Pairs each selected log with its stored cursor; a log never polled gets zero cursor fields.
func joinCursors(ctx context.Context, store *storage.DB, res loglist.Result) (logsReport, error) {
	cursors := make(map[string]domain.LogCursor)
	if store != nil {
		stored, err := store.LoadCursors(ctx)
		if err != nil {
			return logsReport{}, fmt.Errorf("loading log cursors: %w", err)
		}
		for _, c := range stored {
			cursors[c.Key] = c
		}
	}

	report := logsReport{
		Source:        res.Source,
		ListTimestamp: jsonTime(res.ListTimestamp),
		Available:     res.Available,
		Warning:       res.Warning,
		Logs:          make([]logEntry, 0, len(res.Logs)),
	}
	for _, d := range res.Logs {
		c := cursors[d.Key]
		report.Logs = append(report.Logs, logEntry{
			Key:       d.Key,
			Name:      d.Name,
			Operator:  d.Operator,
			Kind:      string(d.Kind),
			State:     d.State,
			NextIndex: c.NextIndex,
			TreeSize:  c.TreeSize,
			Skipped:   c.Skipped,
			Status:    c.Status,
			UpdatedAt: jsonTime(c.UpdatedAt),
		})
	}

	return report, nil
}

// Does:  Opens the database when its file exists and returns nil when it does not, so logs never creates one.
func openIfPresent(path string) (*storage.DB, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, nil
	}
	store, err := storage.NewDB(path)
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}
	return store, nil
}

func writeLogsTable(w io.Writer, report logsReport, res loglist.Result, operators []string) error {
	ew := &errWriter{w: w}
	if res.Source == "config" {
		ew.printf("reading %d of %d logs; source config\n", len(report.Logs), report.Available)
	} else {
		days := max(int(time.Since(res.ListTimestamp)/(24*time.Hour)), 0)
		ew.printf("reading %d of %d logs (operators: %s); source %s, list of %s (%d days old)",
			len(report.Logs), report.Available, strings.Join(operators, ", "), res.Source,
			res.ListTimestamp.UTC().Format(time.DateOnly), days)
		if len(report.Logs) < report.Available {
			ew.printf(`; [logs] operators = ["all"] reads all %d`, report.Available)
		}
		ew.printf("\n")
	}
	if ew.err != nil {
		return ew.err
	}

	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	ew = &errWriter{w: tw}
	ew.printf("NAME\tOPERATOR\tKIND\tSTATE\tNEXT_INDEX\tTREE_SIZE\tSKIPPED\tSTATUS\tUPDATED_AT\n")
	for _, l := range report.Logs {
		ew.printf("%s\t%s\t%s\t%s\t%d\t%d\t%d\t%s\t%s\n",
			l.Name, l.Operator, l.Kind, l.State, l.NextIndex, l.TreeSize, l.Skipped, l.Status, l.UpdatedAt)
	}
	if ew.err != nil {
		return ew.err
	}
	return tw.Flush()
}
