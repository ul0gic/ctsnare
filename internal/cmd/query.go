// Does:  Defines the query command: filters stored hits and prints them as a table, JSON or CSV.
// Holds: A missing database is reported and never created by a query.

package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/link"
	"github.com/ul0gic/ctsnare/internal/storage"
)

var (
	queryKeyword    string
	queryScoreMin   int
	querySince      string
	queryTLD        string
	querySession    string
	querySeverity   string
	queryFormat     string
	queryLimit      int
	queryBookmarked bool
	queryLiveOnly   bool
	queryDomain     string
	querySignals    []string
	queryCategory   string
	queryIssuer     string
	queryProvider   string
	queryBrand      string
	querySharedIP   string
	queryCampaign   int64
	queryFavicon    string
	queryFact       string
	queryCloaked    bool
)

var queryCmd = &cobra.Command{
	Use:   "query",
	Short: "Search and filter stored hits",
	Long: `Search the local database for stored hits matching the given filters.

All flags are optional and combine; an unset flag matches everything.
Results are sorted by score descending by default.

Examples:
  ctsnare query
  ctsnare query --severity HIGH --format json
  ctsnare query --keyword casino --since 12h
  ctsnare query --keyword wallet --severity HIGH --since 24h --format json | jq '.Domain'
  ctsnare query --domain openai.com --session openai
  ctsnare query --signal burner-tld --signal numeric-sld --format csv
  ctsnare query --category hosted-abuse --since 24h
  ctsnare query --issuer "let's encrypt" --severity HIGH
  ctsnare query --provider cloudflare --live-only
  ctsnare query --brand paypal --format json | jq -r '.Domain'
  ctsnare query --shared-ip 203.0.113.7 --format json | jq -r '.Domain'
  ctsnare query --campaign 12
  ctsnare query --favicon <sha256> --format csv
  ctsnare query --fact key:<sha256>
  ctsnare query --cloaked --format json`,
	SilenceUsage: true,
	RunE:         runQuery,
}

func init() {
	queryCmd.Flags().StringVar(&queryKeyword, "keyword", "", "filter by keyword substring match against matched keywords")
	queryCmd.Flags().IntVar(&queryScoreMin, "min-score", 0, "minimum score (HIGH=8+, MED=5-7, LOW=1-4)")
	queryCmd.Flags().StringVar(&querySince, "since", "", `only show hits from within this duration (e.g., "1h", "24h", "7d")`)
	queryCmd.Flags().StringVar(&queryTLD, "tld", "", `filter by TLD suffix (e.g., ".xyz" or "xyz")`)
	queryCmd.Flags().StringVar(&queryDomain, "domain", "", "filter to an exact apex + all its subdomains (e.g., openai.com matches api.openai.com)")
	queryCmd.Flags().StringVar(&querySession, "session", "", "filter by session tag set with 'ctsnare watch --session'")
	queryCmd.Flags().StringVar(&querySeverity, "severity", "", "filter by severity: HIGH, MED, or LOW")
	queryCmd.Flags().StringVar(&queryFormat, "format", "table", "output format: table (default), json (JSONL), or csv")
	queryCmd.Flags().IntVar(&queryLimit, "limit", 50, "maximum number of results to return")
	queryCmd.Flags().BoolVar(&queryBookmarked, "bookmarked", false, "show only bookmarked hits")
	queryCmd.Flags().BoolVar(&queryLiveOnly, "live-only", false, "show only domains that responded to HTTP liveness probe")
	queryCmd.Flags().StringArrayVar(&querySignals, "signal", nil, "filter by heuristic signal key (repeatable, AND; e.g. burner-tld, typosquat, hosted-abuse)")
	queryCmd.Flags().StringVar(&queryCategory, "category", "", "filter by category: a built-in profile name other than all ("+builtinProfileList()+"), hosted-abuse or tracker; older hits may carry crypto or phishing")
	queryCmd.Flags().StringVar(&queryIssuer, "issuer", "", "filter by issuer substring, case-insensitive (matches issuer org or CN)")
	queryCmd.Flags().StringVar(&queryProvider, "provider", "", "filter by hosting provider substring, case-insensitive")
	queryCmd.Flags().StringVar(&queryBrand, "brand", "", "filter by brand name in any match form: exact, ~typosquat, or *homoglyph")
	queryCmd.Flags().StringVar(&querySharedIP, "shared-ip", "", "filter to domains whose resolved IPs include this exact address (pivots into an infrastructure cluster)")

	queryCmd.Flags().Int64Var(&queryCampaign, "campaign", 0, "filter to the members of this campaign id (see 'ctsnare campaigns')")
	queryCmd.Flags().StringVar(&queryFavicon, "favicon", "", "filter to hits whose favicon has this SHA-256 (64 hex characters, as stored by 'watch --fingerprint')")

	queryCmd.Flags().StringVar(&queryFact, "fact", "", "filter to hits carrying this fact, written kind:value (see 'ctsnare links'); common facts included")
	queryCmd.Flags().BoolVar(&queryCloaked, "cloaked", false, "show only hits whose page differed between a browser and this tool when checked")

	rootCmd.AddCommand(queryCmd)
}

func runQuery(cmd *cobra.Command, _ []string) error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}
	config.MergeFlags(cfg, dbPath, 0, 0, 0, 0)

	since, err := parseSince(querySince)
	if err != nil {
		return fmt.Errorf("invalid --since value %q: %w", querySince, err)
	}

	var fact link.Fact
	if queryFact != "" {
		if fact, err = link.Parse(queryFact); err != nil {
			return err
		}
	}

	if _, statErr := os.Stat(cfg.DBPath); os.IsNotExist(statErr) {
		fmt.Fprintln(os.Stderr, "No database found. Run 'ctsnare watch' first to start collecting hits.")
		return nil
	}

	store, err := storage.NewDB(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("opening database: %w", err)
	}
	defer closeStore(store)

	filter := domain.QueryFilter{
		Keyword:  queryKeyword,
		ScoreMin: queryScoreMin,
		Since:    since,
		TLD:      queryTLD,
		Session:  querySession,
		Severity: querySeverity,
		Domain:   queryDomain,
		Signals:  querySignals,
		Category: queryCategory,
		Issuer:   queryIssuer,
		Provider: queryProvider,
		Brand:    queryBrand,
		SharedIP: querySharedIP,
		Limit:    queryLimit,
		SortBy:   "score",
		SortDir:  "DESC",
		LiveOnly: queryLiveOnly,

		CampaignID:    queryCampaign,
		FaviconSHA256: queryFavicon,
		FactKind:      string(fact.Kind()),
		FactValue:     fact.Value(),
		Cloaked:       queryCloaked,
	}
	// Why: An unset --bookmarked means no filter; a false pointer would select only hits that are not bookmarked.
	if cmd.Flags().Changed("bookmarked") {
		filter.Bookmarked = &queryBookmarked
	}

	hits, err := store.QueryHits(context.Background(), filter)
	if err != nil {
		return fmt.Errorf("querying hits: %w", err)
	}

	return WriteQueryOutput(hits, queryFormat)
}

func parseSince(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.ParseFloat(days, 64)
		if err != nil {
			return 0, errors.New(`expected a number before "d"`)
		}
		return time.Duration(n * 24 * float64(time.Hour)), nil
	}
	return time.ParseDuration(s)
}

func WriteQueryOutput(hits []domain.Hit, format string) error {
	if len(hits) == 0 {
		fmt.Fprintln(os.Stderr, "No hits found matching the given filters.")
		return nil
	}

	switch format {
	case "json":
		return FormatJSON(hits, os.Stdout)
	case "csv":
		return FormatCSV(hits, os.Stdout)
	default:
		return FormatTable(hits, os.Stdout)
	}
}
