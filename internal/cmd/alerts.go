// Does:  Defines the alerts test command: sends one test event to every configured sink and prints each sink's outcome.
// Holds: A sink is printed by its name and a failure by its class only, never by its URL, secret or an error's text.

package cmd

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/alert"
)

var errSinkFailed = errors.New("a sink failed")

var alertsCmd = &cobra.Command{
	Use:   "alerts",
	Short: "Alert sink commands",
	Long: `Commands for the alert sinks of the config file ([[alerts.webhook]] and
[[alerts.command]]).

Examples:
  ctsnare alerts test`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return cmd.Help()
	},
}

var alertsTestCmd = &cobra.Command{
	Use:   "test",
	Short: "Send a test event to every configured sink",
	Long: `Send one event of type "test" to every configured sink, one attempt each,
in the order of the config file, and print one line per sink. Exits 1 when
any sink failed or none is configured.

Examples:
  ctsnare alerts test`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runAlertsTest,
}

func init() {
	alertsCmd.AddCommand(alertsTestCmd)
	rootCmd.AddCommand(alertsCmd)
}

func runAlertsTest(cmd *cobra.Command, _ []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	dispatcher, err := alert.New(cfg.Alerts, resolveVersion())
	if err != nil {
		return fmt.Errorf("building alert sinks: %w", err)
	}
	// Why: A test that delivered nothing has not shown that alerts work, so no sink is a failure.
	if !dispatcher.Enabled() {
		return errors.New("no alert sinks configured")
	}

	failed := false
	for _, r := range dispatcher.SendTest(cmd.Context()) {
		if r.Failure == "" {
			fmt.Printf("%s: delivered\n", r.Name)
			continue
		}
		failed = true
		fmt.Printf("%s: failed: %s\n", r.Name, r.Failure)
	}
	if failed {
		// Why: Each failed sink already has its line, so the exit status alone reports it; cobra reads this flag after the run.
		cmd.SilenceErrors = true
		return errSinkFailed
	}
	return nil
}
