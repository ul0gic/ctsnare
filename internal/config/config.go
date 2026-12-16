// Does:  Defines the configuration, its defaults and its sections, and loads, validates and rewrites the config file.
// Holds: Load returns a Config only after every key passed Validate and, on Linux and macOS, the file's mode was checked.

package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/pagestore"
)

type CTLogConfig struct {
	// Does:  Holds the log's base URL, written without a trailing slash.
	URL string `toml:"url"`

	Name string `toml:"name"`

	Type string `toml:"type"`
}

type SkipOverrides struct {
	Additions []string `toml:"additions"`
	Removals  []string `toml:"removals"`
}

type Config struct {
	// Does:  Replaces the published log list when set; empty means the logs come from the list.
	CTLogs []CTLogConfig `toml:"ct_logs"`

	// Does:  Holds the entries asked for in one read of one log.
	BatchSize int `toml:"batch_size"`

	PollInterval time.Duration `toml:"poll_interval"`

	DBPath string `toml:"db_path"`

	// Does:  Holds user profiles; one with extends = "<built-in>" (or the older description "extends:<built-in>") adds to it.
	CustomProfiles map[string]domain.Profile `toml:"custom_profiles"`

	SkipOverrides SkipOverrides `toml:"skip_overrides"`

	TLDTiers TLDTiers `toml:"tld_tiers"`

	// Does:  Starts reading this many entries before the log's head; zero starts at the head.
	Backtrack int64 `toml:"backtrack"`

	MinScore int `toml:"min_score"`

	Logs LogsConfig `toml:"logs"`

	Enrichment EnrichmentConfig `toml:"enrichment"`

	Campaigns CampaignsConfig `toml:"campaigns"`

	Alerts AlertsConfig `toml:"alerts"`

	Links LinksConfig `toml:"links"`

	Patterns PatternsConfig `toml:"patterns"`

	FirstSeen FirstSeenConfig `toml:"firstseen"`

	Kit KitConfig `toml:"kit"`

	Neighborhood NeighborhoodConfig `toml:"neighborhood"`

	Warnings []string `toml:"-"`
}

type LogsConfig struct {
	ListURL string `toml:"list_url"`

	// Does:  Holds the text added to the User-Agent of log reads; it goes to log operators and nowhere else.
	Contact string `toml:"contact"`

	// Does:  Keeps the logs whose operator name contains an entry, case-insensitive; the one entry "all" keeps every log.
	Operators []string `toml:"operators"`

	CatchupMax int64 `toml:"catchup_max"`
}

type EnrichmentConfig struct {
	Disabled bool `toml:"disabled"`

	Fingerprint bool `toml:"fingerprint"`

	Reprobe bool `toml:"reprobe"`

	ReprobeInterval time.Duration `toml:"reprobe_interval"`

	ReprobeDays int `toml:"reprobe_days"`

	AllowPrivate bool `toml:"allow_private"`

	Pages bool `toml:"pages"`

	// Does:  Caps the bytes of saved page files, at least one page read.
	PagesMaxBytes int64 `toml:"pages_max_bytes"`

	CloakCheck bool `toml:"cloak_check"`

	CloakUserAgent string `toml:"cloak_user_agent"`

	Nameservers bool `toml:"nameservers"`
}

// Does:  Holds the User-Agent of the browser-like read the cloak check compares with the tool's read.
const DefaultCloakUserAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Mobile/15E148 Safari/604.1"

type LinksConfig struct {
	// Does:  Holds the quiet period after which a returning fact raises one notice.
	Quiet time.Duration `toml:"quiet"`

	// Does:  Holds kind:value facts the operator declared meaningless; they never raise a notice.
	Ignore []string `toml:"ignore"`
}

type PatternsConfig struct {
	Disabled bool `toml:"disabled"`

	// Does:  Holds how long a campaign must see no new member before its pattern is learned.
	Settle time.Duration `toml:"settle"`

	// Does:  Bounds both the age of a campaign learned from and how long an armed pattern lives without a match.
	RetireAfter time.Duration `toml:"retire_after"`
}

type FirstSeenConfig struct {
	Enabled bool `toml:"enabled"`

	Points int `toml:"points"`

	// Does:  Holds the share of new registrable domains below which the set is armed.
	ArmBelow float64 `toml:"arm_below"`

	ArmWindow time.Duration `toml:"arm_window"`

	SizeMB int `toml:"size_mb"`
}

type KitConfig struct {
	// Does:  Names a folder of .yml and .yaml rule files, or one such file; empty loads no rule.
	Rules string `toml:"rules"`
}

type NeighborhoodConfig struct {
	// Does:  Holds the points a bad neighbourhood raise holds on a hit; 0 raises none.
	Points int `toml:"points"`
}

type CampaignsConfig struct {
	Disabled bool `toml:"disabled"`

	Gap time.Duration `toml:"gap"`

	MinSize int `toml:"min_size"`

	AnnounceSize int `toml:"announce_size"`
}

type AlertsConfig struct {
	MinSeverity string `toml:"min_severity"`

	Events []string `toml:"events"`

	Webhooks []WebhookSink `toml:"webhook"`

	Commands []CommandSink `toml:"command"`
}

type WebhookSink struct {
	// Does:  Names the sink; the only part of it ever logged or printed.
	Name string `toml:"name"`

	URL string `toml:"url"`

	Format string `toml:"format"`

	Secret string `toml:"secret"`
}

type CommandSink struct {
	Name string `toml:"name"`

	// Does:  Holds the program's absolute path and its arguments, run as written with no shell.
	Argv []string `toml:"argv"`
}

const defaultLogListURL = "https://www.gstatic.com/ct/log_list/v3/log_list.json"

func DefaultConfig() *Config {
	return &Config{
		BatchSize:      256,
		PollInterval:   5 * time.Second,
		DBPath:         defaultDBPath(),
		CustomProfiles: make(map[string]domain.Profile),
		SkipOverrides:  SkipOverrides{},
		Logs: LogsConfig{
			ListURL:   defaultLogListURL,
			Operators: []string{"let's encrypt", "google"},
			// Why: It bounds only where a start resumes, never a poll, so a long stop costs at most this many entries of catch-up per log.
			CatchupMax: 250_000,
		},
		Enrichment: EnrichmentConfig{
			ReprobeInterval: 6 * time.Hour,
			ReprobeDays:     7,
			PagesMaxBytes:   pagestore.DefaultMaxStoreBytes,
			CloakUserAgent:  DefaultCloakUserAgent,
		},
		Campaigns: CampaignsConfig{
			Gap: 2 * time.Minute,
			// Why: A wrong campaign of 8 costs a row in a list; announcing only from 20 keeps chance groupings out of alerts.
			MinSize:      8,
			AnnounceSize: 20,
		},
		Alerts: AlertsConfig{
			MinSeverity: string(domain.SeverityHigh),
		},
		Links: LinksConfig{
			// Why: A fact raises at most one notice per quiet period, two a day at 12 hours.
			Quiet: 12 * time.Hour,
		},
		Patterns: PatternsConfig{
			Settle:      time.Hour,
			RetireAfter: 720 * time.Hour,
		},
		FirstSeen: FirstSeenConfig{
			Points:    2,
			ArmBelow:  0.05,
			ArmWindow: 24 * time.Hour,
			SizeMB:    256,
		},
		Neighborhood: NeighborhoodConfig{
			Points: 2,
		},
	}
}

// Does:  Returns the defaults when path is empty or names no file.
func Load(path string) (*Config, error) {
	cfg := DefaultConfig()

	if path == "" {
		return cfg, nil
	}

	data, mode, err := readConfigFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return cfg, nil
		}
		return nil, fmt.Errorf("reading config file %s: %w", path, err)
	}

	if err := toml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parsing config file %s: %w", path, err)
	}

	applyDefaults(cfg)

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := checkFileMode(cfg, path, mode); err != nil {
		return nil, err
	}

	return cfg, nil
}

// Why: One open serves both the mode and the bytes, so the mode checked belongs to the file parsed.
func readConfigFile(path string) ([]byte, fs.FileMode, error) {
	f, err := os.Open(path) //nolint:gosec // path is the user-supplied config file location, not untrusted input
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, 0, err
	}
	return data, info.Mode(), nil
}

func MergeFlags(cfg *Config, dbPath string, batchSize int, pollInterval time.Duration, backtrack int64, minScore int) {
	if dbPath != "" {
		cfg.DBPath = dbPath
	}
	if batchSize > 0 {
		cfg.BatchSize = batchSize
	}
	if pollInterval > 0 {
		cfg.PollInterval = pollInterval
	}
	if backtrack > 0 {
		cfg.Backtrack = backtrack
	}
	if minScore > 0 {
		cfg.MinScore = minScore
	}
}

func DefaultConfigPath() string {
	configDir := os.Getenv("XDG_CONFIG_HOME")
	if configDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return filepath.Join(".", "ctsnare", "config.toml")
		}
		configDir = filepath.Join(home, ".config")
	}
	return filepath.Join(configDir, "ctsnare", "config.toml")
}

// Does:  Reads only the [skip_overrides] section, without the defaults or validation Load applies.
func LoadSkipOverrides(path string) (SkipOverrides, error) {
	if path == "" {
		return SkipOverrides{}, nil
	}

	data, err := os.ReadFile(path) //nolint:gosec // path is the user-supplied config file location, not untrusted input
	if err != nil {
		if os.IsNotExist(err) {
			return SkipOverrides{}, nil
		}
		return SkipOverrides{}, fmt.Errorf("reading config file %s: %w", path, err)
	}

	var partial struct {
		SkipOverrides SkipOverrides `toml:"skip_overrides"`
	}
	if err := toml.Unmarshal(data, &partial); err != nil {
		return SkipOverrides{}, fmt.Errorf("parsing config file %s: %w", path, err)
	}

	return partial.SkipOverrides, nil
}

// Holds: Keys outside [skip_overrides] keep their values, and the file is replaced by rename with its permission bits, never left partly written.
func SaveSkipOverrides(path string, overrides SkipOverrides) error {
	if path == "" {
		return errors.New("config path is empty")
	}

	// Why: The config file can hold webhook secrets, so only the user may enter its directory.
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("creating config directory %s: %w", dir, err)
	}

	rawConfig, perm, err := loadRawConfig(path)
	if err != nil {
		return err
	}

	// Why: An empty slice is written as additions = [], where nil would drop the key.
	additions := overrides.Additions
	if additions == nil {
		additions = []string{}
	}
	removals := overrides.Removals
	if removals == nil {
		removals = []string{}
	}

	rawConfig["skip_overrides"] = map[string]any{
		"additions": additions,
		"removals":  removals,
	}

	var buf bytes.Buffer
	buf.WriteString("# ctsnare configuration\n")
	buf.WriteString("# Manage skip suffixes with: ctsnare skip add/remove/list/reset\n")
	buf.WriteString("#\n")
	buf.WriteString("# The old 'skip_suffixes' key is deprecated and ignored.\n")
	buf.WriteString("# Use [skip_overrides] instead.\n\n")

	encoder := toml.NewEncoder(&buf)
	if err = encoder.Encode(rawConfig); err != nil {
		return fmt.Errorf("encoding config: %w", err)
	}

	return atomicWrite(dir, path, buf.Bytes(), perm)
}

// Does:  Reads the file's keys and its permission bits from one open file; a path with no file gives 0600.
func loadRawConfig(path string) (map[string]any, fs.FileMode, error) {
	f, err := os.Open(path) //nolint:gosec // path is the user-supplied config file location, not untrusted input
	if err != nil {
		if os.IsNotExist(err) {
			return make(map[string]any), 0o600, nil
		}
		return nil, 0, fmt.Errorf("reading config file %s: %w", path, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, fmt.Errorf("reading config file %s: %w", path, err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, 0, fmt.Errorf("reading config file %s: %w", path, err)
	}
	rawConfig := make(map[string]any)
	if err := toml.Unmarshal(data, &rawConfig); err != nil {
		return nil, 0, fmt.Errorf("parsing config file %s: %w", path, err)
	}
	return rawConfig, info.Mode().Perm(), nil
}

// Holds: A process crash mid-write leaves the old file or the new one, never a partial one.
func atomicWrite(dir, path string, data []byte, perm fs.FileMode) error {
	tmpFile, err := os.CreateTemp(dir, "config-*.toml.tmp")
	if err != nil {
		return fmt.Errorf("creating temp file: %w", err)
	}
	tmpPath := tmpFile.Name()

	if _, err := tmpFile.Write(data); err != nil {
		tmpFile.Close()
		os.Remove(tmpPath) //nolint:errcheck // best-effort cleanup of a temp file on an error path
		return fmt.Errorf("writing temp file: %w", err)
	}
	// Why: Load judges the mode on Linux and macOS only; on Windows the mode is just the read-only attribute.
	if runtime.GOOS == "linux" || runtime.GOOS == "darwin" {
		if err := tmpFile.Chmod(perm); err != nil {
			tmpFile.Close()
			os.Remove(tmpPath) //nolint:errcheck // best-effort cleanup of a temp file on an error path
			return fmt.Errorf("setting temp file mode: %w", err)
		}
	}
	if err := tmpFile.Close(); err != nil {
		os.Remove(tmpPath) //nolint:errcheck // best-effort cleanup of a temp file on an error path
		return fmt.Errorf("closing temp file: %w", err)
	}

	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath) //nolint:errcheck // best-effort cleanup of a temp file on an error path
		return fmt.Errorf("renaming temp file to %s: %w", path, err)
	}
	return nil
}

func applyDefaults(cfg *Config) {
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 256
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 5 * time.Second
	}
	if cfg.DBPath == "" {
		cfg.DBPath = defaultDBPath()
	}
	for i := range cfg.Alerts.Webhooks {
		if cfg.Alerts.Webhooks[i].Format == "" {
			cfg.Alerts.Webhooks[i].Format = webhookFormatJSON
		}
	}
	if cfg.CustomProfiles == nil {
		cfg.CustomProfiles = make(map[string]domain.Profile)
	}
	if cfg.SkipOverrides.Additions == nil {
		cfg.SkipOverrides.Additions = []string{}
	}
	if cfg.SkipOverrides.Removals == nil {
		cfg.SkipOverrides.Removals = []string{}
	}
}

func defaultDBPath() string {
	dataDir := os.Getenv("XDG_DATA_HOME")
	if dataDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "ctsnare.db"
		}
		dataDir = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(dataDir, "ctsnare", "ctsnare.db")
}
