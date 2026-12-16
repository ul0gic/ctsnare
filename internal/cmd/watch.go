// Does:  Defines the watch command: reads its flags into the config, prints the startup notices, and runs the pipeline headless or under the TUI.
// Holds: Every notice reaches stderr before the first poll, and the alert totals are printed only after the pipeline has stopped.

package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domainutil"
	"github.com/ul0gic/ctsnare/internal/pipeline"
	"github.com/ul0gic/ctsnare/internal/poller"
	"github.com/ul0gic/ctsnare/internal/storage"
	"github.com/ul0gic/ctsnare/internal/tui"
)

var (
	watchProfile      string
	watchSession      string
	watchHeadless     bool
	watchBatchSize    int
	watchPollInterval time.Duration
	watchBacktrack    int64
	watchMinScore     int
	watchDomains      []string
	watchNoEnrich     bool
	watchFingerprint  bool
	watchReprobe      bool
	watchContact      string
	watchPages        bool
	watchCloakCheck   bool
)

var watchCmd = &cobra.Command{
	Use:   "watch",
	Short: "Start live CT log monitoring",
	Long: `Start monitoring Certificate Transparency logs in real-time.

Reads the logs of the signed CT log list ([logs] operators chooses which),
or the [[ct_logs]] entries of the config file when there are any. Scores new
certificates against the selected keyword profile, stores hits in the local
database, and resumes each log where the last run on this database stopped.

Each new stored hit is probed (DNS, hosting, HTTP liveness) unless
--no-enrich is given. Bursts of related names are grouped into campaigns
every minute, and alerts go to the sinks of [alerts] when any is configured.

By default, starts the interactive TUI dashboard. Use --headless
for non-interactive mode (polling and storage only, suitable for
servers and background processes).

Domain-tracker mode: pass one or more --domain flags to store EVERY newly
issued certificate for a target apex and all its subdomains, regardless of
score or keywords. In this mode --min-score and keyword-profile gating have no
effect. Pair with --session to tag the run, and --backtrack to catch recent
issuance at startup.

Examples:
  ctsnare watch
  ctsnare watch --profile crypto --session morning-run
  ctsnare watch --headless --poll-interval 10s
  ctsnare watch --headless --no-enrich
  ctsnare watch --fingerprint --reprobe
  ctsnare watch --pages --cloak-check
  ctsnare watch --backtrack 1000
  ctsnare watch --domain openai.com --domain anthropic.com --session brands
  ctsnare watch --domain openai.com --backtrack 50000 --session openai`,
	RunE: runWatch,
}

func init() {
	watchCmd.Flags().StringVar(&watchProfile, "profile", "all", `keyword profile to use for scoring (built-ins: "crypto", "phishing", "ai", "all")`)
	watchCmd.Flags().StringVar(&watchSession, "session", "", "optional tag to group hits from this run (queryable later with --session)")
	watchCmd.Flags().BoolVar(&watchHeadless, "headless", false, "run without the TUI: poll and store only (for servers and background use)")
	watchCmd.Flags().IntVar(&watchBatchSize, "batch-size", 0, "number of CT log entries to fetch per poll (default: 256 from config)")
	watchCmd.Flags().DurationVar(&watchPollInterval, "poll-interval", 0, "wait time between polls per log (default: 5s from config)")
	watchCmd.Flags().Int64Var(&watchBacktrack, "backtrack", 0, "start N entries behind the current log tip, instead of where the last run stopped (default: 0)")
	watchCmd.Flags().IntVar(&watchMinScore, "min-score", 0, fmt.Sprintf("minimum score to store a hit (default: 0, which stores scores of %d and up; the live feed shows every name scoring above 0)", poller.DefaultMinScore))
	watchCmd.Flags().StringArrayVar(&watchDomains, "domain", nil, "track an exact apex + all its subdomains, storing every matching cert (repeatable; enables tracker mode, ignores --min-score)")
	watchCmd.Flags().BoolVar(&watchNoEnrich, "no-enrich", false, "make no DNS query or connection for any hit's name ([enrichment] disabled)")
	watchCmd.Flags().BoolVar(&watchFingerprint, "fingerprint", false, "read the page title and favicon hash of each live hit ([enrichment] fingerprint)")
	watchCmd.Flags().BoolVar(&watchReprobe, "reprobe", false, "re-check dark campaign members until they answer ([enrichment] reprobe)")
	watchCmd.Flags().BoolVar(&watchPages, "pages", false, "save each live hit's page and keep what it holds as facts ([enrichment] pages)")
	watchCmd.Flags().BoolVar(&watchCloakCheck, "cloak-check", false, "read each live hit's page as a browser too and compare it with the tool's read ([enrichment] cloak_check)")
	watchCmd.Flags().StringVar(&watchContact, "contact", "", "contact text added to the User-Agent of log reads only, such as an email address ([logs] contact)")

	rootCmd.AddCommand(watchCmd)
}

func runWatch(cmd *cobra.Command, _ []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	config.MergeFlags(cfg, dbPath, watchBatchSize, watchPollInterval, watchBacktrack, watchMinScore)
	if err = applyWatchFlags(cmd, cfg); err != nil {
		return err
	}

	store, err := storage.NewDB(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer closeStore(store)

	prof, err := loadProfile(cfg, watchProfile)
	if err != nil {
		return fmt.Errorf("loading profile: %w", err)
	}

	trackDomains := domainutil.NormalizeTrackTargets(watchDomains)
	if len(trackDomains) > 0 {
		slog.Info("domain-tracker mode enabled",
			"targets", trackDomains,
			"note", "--min-score and keyword gating ignored; storing all matching certs")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pipe, err := pipeline.New(ctx, pipeline.Settings{
		Config:       cfg,
		Store:        store,
		Scorer:       buildScorer(cfg),
		Profile:      prof,
		Version:      resolveVersion(),
		Session:      watchSession,
		TrackDomains: trackDomains,
	}, !watchHeadless)
	if err != nil {
		return err
	}
	for _, notice := range pipe.Notices() {
		fmt.Fprintln(os.Stderr, notice)
	}

	if watchHeadless {
		err = runHeadless(ctx, pipe)
	} else {
		err = runTUI(ctx, store, pipe, prof.Name)
	}
	if stats, ok := pipe.AlertStats(); ok {
		fmt.Fprintf(os.Stderr, "alerts: sent %d, failed %d, dropped %d\n", stats.Sent, stats.Failed, stats.Dropped)
	}
	return err
}

// Does:  Applies the watch flags that override config keys; a --contact value meets the same validation as the key.
func applyWatchFlags(cmd *cobra.Command, cfg *config.Config) error {
	if watchNoEnrich {
		cfg.Enrichment.Disabled = true
	}
	if watchFingerprint {
		cfg.Enrichment.Fingerprint = true
	}
	if watchReprobe {
		cfg.Enrichment.Reprobe = true
	}
	if watchPages {
		cfg.Enrichment.Pages = true
	}
	if watchCloakCheck {
		cfg.Enrichment.CloakCheck = true
	}
	if cmd.Flags().Changed("contact") {
		cfg.Logs.Contact = watchContact
		if err := cfg.Validate(); err != nil {
			return fmt.Errorf("--contact: %w", err)
		}
	}
	return nil
}

func runHeadless(ctx context.Context, pipe *pipeline.Pipeline) error {
	slog.Info("starting headless mode")
	if err := pipe.Start(ctx); err != nil {
		return err
	}
	<-ctx.Done()
	slog.Info("shutdown signal received, stopping pipeline")
	pipe.Stop(ctx)
	slog.Info("headless mode shutdown complete")
	return nil
}

func runTUI(ctx context.Context, store *storage.DB, pipe *pipeline.Pipeline, profileName string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := pipe.Start(ctx); err != nil {
		return err
	}

	feeds := pipe.Feeds()
	tuiStatsChan := make(chan tui.PollStats, 64)
	go bridgePollerStats(ctx, feeds.Stats, tuiStatsChan)

	app := tui.NewApp(store, feeds.Hits, tuiStatsChan, feeds.Results, feeds.Discards, profileName)
	_, err := tea.NewProgram(app).Run()
	cancel()
	pipe.Stop(ctx)
	if err != nil {
		return fmt.Errorf("running TUI: %w", err)
	}
	slog.Info("watch command shutdown complete")
	return nil
}

func bridgePollerStats(
	ctx context.Context,
	in <-chan poller.PollStats,
	out chan<- tui.PollStats,
) {
	defer close(out)

	perLog := make(map[string]poller.PollStats)
	startTime := time.Now()

	for {
		select {
		case <-ctx.Done():
			return
		case stats, ok := <-in:
			if !ok {
				return
			}
			perLog[stats.LogName] = stats
			agg := aggregatePollStats(perLog, time.Since(startTime))

			select {
			case out <- agg:
			default:
			}
		}
	}
}

// Does:  Sums per-log stats and derives certs/sec and hits/min as averages over the whole session.
func aggregatePollStats(perLog map[string]poller.PollStats, elapsed time.Duration) tui.PollStats {
	var totalCerts, totalHits int64
	for _, s := range perLog {
		totalCerts += s.CertsScanned
		totalHits += s.HitsFound
	}

	var certsPerSec, hitsPerMin float64
	if secs := elapsed.Seconds(); secs > 0 {
		certsPerSec = float64(totalCerts) / secs
	}
	if mins := elapsed.Minutes(); mins > 0 {
		hitsPerMin = float64(totalHits) / mins
	}

	return tui.PollStats{
		CertsScanned: totalCerts,
		HitsFound:    totalHits,
		CertsPerSec:  certsPerSec,
		HitsPerMin:   hitsPerMin,
		ActiveLogs:   len(perLog),
	}
}
