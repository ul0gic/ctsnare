// Does:  Defines the db commands (stats, clear, export, path) and opens the database for commands that only read or clear it.
// Holds: openDB never creates a database: a missing file is an error naming its path.

package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/storage"
)

var dbCmd = &cobra.Command{
	Use:   "db",
	Short: "Database management commands",
	Long: `Manage the local SQLite database: view stats, clear data, export, or show the database path.

Examples:
  ctsnare db stats
  ctsnare db clear --confirm
  ctsnare db export --format csv --output hits.csv
  ctsnare db path`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	},
}

var dbStatsCmd = &cobra.Command{
	Use:   "stats",
	Short: "Show database statistics",
	Long:  `Display aggregate statistics about stored hits: total count, by severity, top keywords, and date range.`,
	RunE:  runDBStats,
}

var (
	dbClearConfirm bool
	dbClearSession string
)

var dbClearCmd = &cobra.Command{
	Use:   "clear",
	Short: "Clear stored hits from the database",
	Long: `Delete hits from the database.

Requires --confirm to prevent accidental deletion. Without --session,
all hits are removed and the saved page store is emptied. With --session,
only hits from that session are removed and saved pages stay ('ctsnare page
prune' removes pages by age).

Examples:
  ctsnare db clear --confirm
  ctsnare db clear --session morning-run --confirm`,
	RunE: runDBClear,
}

var (
	dbExportFormat string
	dbExportOutput string
)

var dbExportCmd = &cobra.Command{
	Use:   "export",
	Short: "Export hits to JSONL or CSV",
	Long: `Export all stored hits to a file or stdout in JSONL or CSV format.

JSONL (default) outputs one JSON object per line. CSV includes a header row.
If --output is not specified, output is written to stdout.

Examples:
  ctsnare db export
  ctsnare db export --format csv --output hits.csv
  ctsnare db export --format jsonl | jq '.Domain'`,
	RunE: runDBExport,
}

var dbPathCmd = &cobra.Command{
	Use:   "path",
	Short: "Show the database file path",
	Long:  `Print the path to the SQLite database file.`,
	RunE:  runDBPath,
}

func init() {
	dbClearCmd.Flags().BoolVar(&dbClearConfirm, "confirm", false, "required: confirm deletion to prevent accidents")
	dbClearCmd.Flags().StringVar(&dbClearSession, "session", "", "only clear hits tagged with this session name")

	dbExportCmd.Flags().StringVar(&dbExportFormat, "format", "jsonl", "export format: jsonl (default) or csv")
	dbExportCmd.Flags().StringVar(&dbExportOutput, "output", "", "write to this file path instead of stdout")

	dbCmd.AddCommand(dbStatsCmd)
	dbCmd.AddCommand(dbClearCmd)
	dbCmd.AddCommand(dbExportCmd)
	dbCmd.AddCommand(dbPathCmd)
	rootCmd.AddCommand(dbCmd)
}

func openDB() (*storage.DB, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, fmt.Errorf("loading config: %w", err)
	}
	config.MergeFlags(cfg, dbPath, 0, 0, 0, 0)
	return openStore(cfg)
}

func openStore(cfg *config.Config) (*storage.DB, error) {
	if _, statErr := os.Stat(cfg.DBPath); os.IsNotExist(statErr) {
		return nil, fmt.Errorf("database not found at %s — run 'ctsnare watch' first to start collecting hits", cfg.DBPath)
	}

	store, err := storage.NewDB(cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}
	return store, nil
}

// Why: A close error at exit is not actionable, so it is logged at debug level rather than returned.
func closeStore(store *storage.DB) {
	if err := store.Close(); err != nil {
		slog.Debug("closing database", "error", err)
	}
}

func runDBStats(_ *cobra.Command, _ []string) error {
	store, err := openDB()
	if err != nil {
		return err
	}
	defer closeStore(store)

	stats, err := store.Stats(context.Background())
	if err != nil {
		return fmt.Errorf("getting stats: %w", err)
	}

	return FormatStats(stats, os.Stdout)
}

func runDBClear(_ *cobra.Command, _ []string) error {
	if !dbClearConfirm {
		return errors.New("use --confirm to confirm deletion")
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

	ctx := context.Background()
	_, statErr := os.Lstat(pageDir(cfg))
	pagesExist := statErr == nil

	if dbClearSession != "" {
		if err = store.ClearSession(ctx, dbClearSession); err != nil {
			return fmt.Errorf("clearing session %q: %w", dbClearSession, err)
		}
		fmt.Fprintf(os.Stderr, "Cleared all hits for session %q.\n", dbClearSession)
		if pagesExist {
			fmt.Fprintln(os.Stderr, "saved pages of deleted hits may remain; ctsnare page prune removes pages by age")
		}
		return nil
	}

	if err = store.ClearAll(ctx); err != nil {
		return fmt.Errorf("clearing database: %w", err)
	}
	fmt.Fprintln(os.Stderr, "All hits cleared from database.")
	if !pagesExist {
		return nil
	}
	return clearPages(cfg)
}

func clearPages(cfg *config.Config) error {
	ps, err := openPageStore(cfg)
	if err != nil {
		return err
	}
	defer closePageStore(ps)
	if err := ps.RemoveAll(); err != nil {
		return fmt.Errorf("emptying page store %s: %w", pageDir(cfg), err)
	}
	fmt.Fprintln(os.Stderr, "All saved pages removed.")
	return nil
}

func runDBExport(_ *cobra.Command, _ []string) error {
	store, err := openDB()
	if err != nil {
		return err
	}
	defer closeStore(store)

	var w *os.File
	if dbExportOutput != "" {
		w, err = os.Create(dbExportOutput) //nolint:gosec // dbExportOutput is the user-supplied --output path
		if err != nil {
			return fmt.Errorf("creating output file: %w", err)
		}
		defer w.Close()
	} else {
		w = os.Stdout
	}

	ctx := context.Background()
	filter := domain.QueryFilter{}

	switch dbExportFormat {
	case "csv":
		if err := store.ExportCSV(ctx, w, filter); err != nil {
			return fmt.Errorf("exporting CSV: %w", err)
		}
	default:
		if err := store.ExportJSONL(ctx, w, filter); err != nil {
			return fmt.Errorf("exporting JSONL: %w", err)
		}
	}

	if dbExportOutput != "" {
		fmt.Fprintf(os.Stderr, "Exported to %s (%s format).\n", dbExportOutput, dbExportFormat)
	}
	return nil
}

func runDBPath(_ *cobra.Command, _ []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	config.MergeFlags(cfg, dbPath, 0, 0, 0, 0)

	fmt.Println(cfg.DBPath)
	return nil
}
