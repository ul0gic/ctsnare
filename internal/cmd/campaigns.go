// Does:  Defines the campaigns commands: list stored campaigns with their state, show one with its timeline and member hits, and detect campaigns.
// Holds: Every size printed is the campaign's count of distinct registrable domains, never a count of member hits.

package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/alert"
	"github.com/ul0gic/ctsnare/internal/campaign"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
)

const campaignLead = "A campaign is a lead, not an attribution: names issued together that share an issuer, a top-level label and a shape."

var (
	campaignsSince    string
	campaignsMinSize  int
	campaignsLiveOnly bool
	campaignsLimit    int
	campaignsFormat   string
	campaignsShowFmt  string
	campaignsDetectIn string
)

var campaignsCmd = &cobra.Command{
	Use:   "campaigns",
	Short: "List campaigns: bursts of similar names issued together",
	Long: `List stored campaigns, newest last-seen first.

` + campaignLead + `

NAMES is the number of distinct registrable domains among the members;
LIVE is how many of those answered a probe. 'ctsnare query --campaign <id>'
lists the member hits.

Examples:
  ctsnare campaigns
  ctsnare campaigns --since 24h --min-size 20
  ctsnare campaigns --live-only --format json
  ctsnare campaigns show 12
  ctsnare campaigns detect --since 30d`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runCampaignsList,
}

var campaignsShowCmd = &cobra.Command{
	Use:   "show <id>",
	Short: "Show one campaign and its member hits",
	Long: `Show one campaign and every hit that belongs to it.

Examples:
  ctsnare campaigns show 12
  ctsnare campaigns show 12 --format json`,
	Args:         cobra.ExactArgs(1),
	SilenceUsage: true,
	RunE:         runCampaignsShow,
}

var campaignsDetectCmd = &cobra.Command{
	Use:   "detect",
	Short: "Group stored hits into campaigns now",
	Long: `Run one campaign pass over the hits stored within --since, with the
[campaigns] settings of the config file, and record what it finds. Hits that
already belong to a campaign stay where they are. No alert is sent.

Examples:
  ctsnare campaigns detect
  ctsnare campaigns detect --since 30d`,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runCampaignsDetect,
}

func init() {
	campaignsCmd.Flags().StringVar(&campaignsSince, "since", "", `only campaigns last seen within this duration (e.g., "24h", "7d")`)
	campaignsCmd.Flags().IntVar(&campaignsMinSize, "min-size", 0, "only campaigns with at least this many names (distinct registrable domains)")
	campaignsCmd.Flags().BoolVar(&campaignsLiveOnly, "live-only", false, "only campaigns with a live member")
	campaignsCmd.Flags().IntVar(&campaignsLimit, "limit", 50, "maximum number of campaigns to list")
	campaignsCmd.Flags().StringVar(&campaignsFormat, "format", "table", "output format: table or json (JSONL)")

	campaignsShowCmd.Flags().StringVar(&campaignsShowFmt, "format", "table", "output format: table or json")

	campaignsDetectCmd.Flags().StringVar(&campaignsDetectIn, "since", "6h", `group hits stored within this duration (e.g., "6h", "30d")`)

	campaignsCmd.AddCommand(campaignsShowCmd)
	campaignsCmd.AddCommand(campaignsDetectCmd)
	rootCmd.AddCommand(campaignsCmd)
}

func runCampaignsList(cmd *cobra.Command, _ []string) error {
	since, err := parseSince(campaignsSince)
	if err != nil {
		return fmt.Errorf("invalid --since value %q: %w", campaignsSince, err)
	}

	store, err := openDB()
	if err != nil {
		return err
	}
	defer closeStore(store)

	campaigns, err := store.ListCampaigns(cmd.Context(), domain.CampaignFilter{
		Since:    since,
		MinSize:  campaignsMinSize,
		LiveOnly: campaignsLiveOnly,
		Limit:    campaignsLimit,
	})
	if err != nil {
		return fmt.Errorf("listing campaigns: %w", err)
	}
	if len(campaigns) == 0 {
		fmt.Fprintln(os.Stderr, "No campaigns found matching the given filters.")
		return nil
	}

	if campaignsFormat == "json" {
		enc := json.NewEncoder(os.Stdout)
		for _, c := range campaigns {
			if err := enc.Encode(alert.CampaignObject(c)); err != nil {
				return fmt.Errorf("encoding campaign as JSON: %w", err)
			}
		}
		return nil
	}
	return writeCampaignTable(os.Stdout, campaigns)
}

func writeCampaignTable(w io.Writer, campaigns []domain.Campaign) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	ew := &errWriter{w: tw}
	ew.printf("ID\tNAMES\tLIVE\tSTATE\tTOP_SCORE\tISSUER\tSUFFIX\tSHAPE\tFIRST_SEEN\tLAST_SEEN\n")
	for _, c := range campaigns {
		ew.printf("%d\t%d\t%d\t%s\t%d\t%s\t%s\t%s\t%s\t%s\n",
			c.ID, c.BaseDomainCount, c.LiveCount, c.State(), c.MaxScore, c.Issuer, c.Suffix, c.Shape,
			tableTime(c.FirstSeen), tableTime(c.LastSeen))
	}
	if ew.err != nil {
		return ew.err
	}
	return tw.Flush()
}

func runCampaignsShow(cmd *cobra.Command, args []string) error {
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id <= 0 {
		return fmt.Errorf("invalid campaign id %q: want a positive whole number", args[0])
	}

	store, err := openDB()
	if err != nil {
		return err
	}
	defer closeStore(store)

	ctx := cmd.Context()
	c, err := store.GetCampaign(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("campaign %d not found", id)
	}
	if err != nil {
		return fmt.Errorf("reading campaign %d: %w", id, err)
	}
	if campaignsShowFmt == "json" {
		return json.NewEncoder(os.Stdout).Encode(campaignTimelineObject(c))
	}
	hits, err := store.QueryHits(ctx, domain.QueryFilter{CampaignID: id, SortBy: "score", SortDir: "DESC"})
	if err != nil {
		return fmt.Errorf("querying members of campaign %d: %w", id, err)
	}

	ew := &errWriter{w: os.Stdout}
	ew.printf("campaign %d: %d names, %d live, top score %d\n", c.ID, c.BaseDomainCount, c.LiveCount, c.MaxScore)
	ew.printf("issuer %s, suffix %s, shape %s\n", c.Issuer, c.Suffix, c.Shape)
	ew.printf("seen %s to %s\n", tableTime(c.FirstSeen), tableTime(c.LastSeen))
	ew.printf("%s\n", timelineLine(c))
	ew.printf("%s\n\n", campaignLead)
	if ew.err != nil {
		return ew.err
	}
	return FormatTable(hits, os.Stdout)
}

type wireCampaignTimeline struct {
	alert.WireCampaign
	State               string `json:"state"`
	LiveSince           string `json:"live_since,omitempty"`
	LastLive            string `json:"last_live,omitempty"`
	TimeToLaunchSeconds *int64 `json:"time_to_launch_seconds,omitempty"`
}

func campaignTimelineObject(c domain.Campaign) wireCampaignTimeline {
	out := wireCampaignTimeline{
		WireCampaign: alert.CampaignObject(c),
		State:        c.State(),
		LiveSince:    jsonTime(c.LiveSince),
		LastLive:     jsonTime(c.LastLive),
	}
	if !c.LiveSince.IsZero() && !c.FirstSeen.IsZero() {
		secs := int64(c.TimeToLaunch() / time.Second)
		out.TimeToLaunchSeconds = &secs
	}
	return out
}

// Does:  Writes the campaign's timeline sentence, leaving out every part whose time is not set.
func timelineLine(c domain.Campaign) string {
	var parts []string
	if !c.FirstSeen.IsZero() {
		parts = append(parts, "issued "+tableTime(c.FirstSeen)+" to "+tableTime(c.LastSeen))
	}
	switch {
	case !c.LiveSince.IsZero() && !c.FirstSeen.IsZero():
		parts = append(parts, fmt.Sprintf("first seen live %s (%s after first issuance)",
			tableTime(c.LiveSince), c.TimeToLaunch().Round(time.Second)))
	case !c.LiveSince.IsZero():
		parts = append(parts, "first seen live "+tableTime(c.LiveSince))
	}
	// Why: The live mark is written just after the probe that earned it, so an earlier last-live time is that same probe.
	if c.LastLive.After(c.LiveSince) {
		parts = append(parts, "last seen live "+tableTime(c.LastLive))
	}
	state := "state " + c.State()
	if c.State() == "dark" {
		state += " (no member answered at its last check)"
	}
	return "timeline: " + strings.Join(append(parts, state), "; ")
}

func runCampaignsDetect(cmd *cobra.Command, _ []string) error {
	since, err := parseSince(campaignsDetectIn)
	if err != nil {
		return fmt.Errorf("invalid --since value %q: %w", campaignsDetectIn, err)
	}

	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	config.MergeFlags(cfg, dbPath, 0, 0, 0, 0)
	store, err := openStore(cfg)
	if err != nil {
		return err
	}
	defer closeStore(store)

	engine := campaign.NewEngine(store, campaign.ParamsFrom(cfg.Campaigns))
	res, passErr := engine.Pass(cmd.Context(), time.Now().Add(-since))
	// Why: A pass that fails part-way has committed what it reports, so the counts are printed before the error.
	fmt.Printf("recorded %d campaigns, %d hits\n", res.Created, res.Joined)
	if passErr != nil {
		return fmt.Errorf("campaign pass: %w", passErr)
	}
	return nil
}

func tableTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02 15:04:05")
}
