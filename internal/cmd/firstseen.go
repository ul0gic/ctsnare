// Does:  Defines the firstseen command: the state of the first-seen set as its file header records it.
// Holds: The set file is only read, never created or changed, so the command is safe beside a running watch.

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/firstseen"
)

var firstseenFormat string

var firstseenCmd = &cobra.Command{
	Use:   "firstseen",
	Short: "Show the state of the first-seen set",
	Long: `Show whether the first-seen signal is off, cold or armed, with the share
of registrable domains new to the set, the bar it arms below, how many time
slots hold observations, how full the set is, its size, when it was created
and how many times it reset. 'off' means [firstseen] enabled is false or no
set file exists yet. A running watch updates the file each time slot closes.

Examples:
  ctsnare firstseen
  ctsnare firstseen --format json`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runFirstseen,
}

func init() {
	firstseenCmd.Flags().StringVar(&firstseenFormat, "format", "table", "output format: table or json")
	rootCmd.AddCommand(firstseenCmd)
}

type wireFirstseen struct {
	Enabled   bool    `json:"enabled"`
	State     string  `json:"state"`
	NewShare  float64 `json:"new_share"`
	ArmBelow  float64 `json:"arm_below"`
	Observed  int64   `json:"observed"`
	Slots     int     `json:"slots"`
	Fill      float64 `json:"fill"`
	SizeMB    int     `json:"size_mb"`
	CreatedAt string  `json:"created_at"`
	Resets    int     `json:"resets"`
}

func runFirstseen(_ *cobra.Command, _ []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	config.MergeFlags(cfg, dbPath, 0, 0, 0, 0)

	opts := firstseen.Options{
		SizeMB:    cfg.FirstSeen.SizeMB,
		ArmBelow:  cfg.FirstSeen.ArmBelow,
		ArmWindow: cfg.FirstSeen.ArmWindow,
	}
	out := wireFirstseen{Enabled: cfg.FirstSeen.Enabled, State: "off", ArmBelow: opts.ArmBelow}
	var st firstseen.Status
	if cfg.FirstSeen.Enabled {
		path := filepath.Join(filepath.Dir(cfg.DBPath), "firstseen.set")
		st, err = firstseen.ReadStatus(path, opts, time.Now())
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return fmt.Errorf("first-seen set %s is not usable (%w); the signal is off for this run", path, err)
		default:
			out.State, out.NewShare, out.Observed, out.Slots = st.State, st.NewShare, st.Observed, st.Slots
			out.Fill, out.SizeMB, out.CreatedAt, out.Resets = st.Fill, st.SizeMB, jsonTime(st.CreatedAt), st.Resets
		}
	}

	if firstseenFormat == "json" {
		return json.NewEncoder(os.Stdout).Encode(out)
	}
	if out.State == "off" {
		_, err := fmt.Println("first-seen: off")
		return err
	}
	ew := &errWriter{w: os.Stdout}
	ew.printf("%s\n", firstseen.Notice(st, opts))
	ew.printf("fill %.2f%%, size %d MB, created %s, resets %d\n", 100*out.Fill, out.SizeMB, tableTime(st.CreatedAt), out.Resets)
	return ew.err
}
