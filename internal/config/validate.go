// Does:  Validates every configuration key and checks who else may read or write a file that defines alert sinks.
// Holds: A validation error names the key, or the sink by its name, and never holds a sink's URL or secret.

package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/netip"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/link"
	"github.com/ul0gic/ctsnare/internal/pagestore"
	"github.com/ul0gic/ctsnare/internal/profile"
)

const (
	webhookFormatJSON  = "json"
	webhookFormatSlack = "slack"
	webhookSecretTag   = "whsec_"
	maxContactBytes    = 200
	maxUserAgentBytes  = 256
)

func (c *Config) Validate() error {
	checks := []func() error{
		c.validateCTLogs,
		c.validateCustomProfiles,
		c.Logs.validate,
		c.Enrichment.validate,
		c.Campaigns.validate,
		c.Alerts.validate,
		c.Links.validate,
		c.Patterns.validate,
		c.FirstSeen.validate,
		c.Neighborhood.validate,
	}
	for _, check := range checks {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

func invalid(key, reason string) error {
	return errors.New(key + ": " + reason)
}

func (c *Config) validateCTLogs() error {
	for i, l := range c.CTLogs {
		switch domain.LogKind(l.Type) {
		case "", domain.LogKindRFC6962, domain.LogKindStatic:
		default:
			return invalid(fmt.Sprintf("ct_logs[%d].type", i+1), `must be "rfc6962" or "static"`)
		}
	}
	return nil
}

func (c *Config) validateCustomProfiles() error {
	builtins := profile.BuiltinNames()
	for _, name := range slices.Sorted(maps.Keys(c.CustomProfiles)) {
		base := c.CustomProfiles[name].Base()
		if base != "" && !slices.Contains(builtins, base) {
			return invalid("custom_profiles."+name+".extends",
				fmt.Sprintf("%q is not a built-in profile; built-ins: %s", base, strings.Join(builtins, ", ")))
		}
	}
	return nil
}

func (l LogsConfig) validate() error {
	if len(l.Contact) > maxContactBytes {
		return invalid("logs.contact", fmt.Sprintf("longer than %d characters", maxContactBytes))
	}
	if !printableASCII(l.Contact) {
		return invalid("logs.contact", "only printable ASCII characters are allowed")
	}
	if l.CatchupMax < 0 {
		return invalid("logs.catchup_max", "must be 0 or more")
	}
	if len(l.Operators) == 0 {
		return invalid("logs.operators", `must name at least one operator, or "all"`)
	}
	for _, op := range l.Operators {
		if strings.TrimSpace(op) == "" {
			return invalid("logs.operators", "holds an empty entry")
		}
	}
	return nil
}

func (e EnrichmentConfig) validate() error {
	if e.ReprobeInterval < time.Minute {
		return invalid("enrichment.reprobe_interval", "must be at least 1m")
	}
	if e.ReprobeDays < 1 {
		return invalid("enrichment.reprobe_days", "must be at least 1")
	}
	if e.PagesMaxBytes < pagestore.MaxPageBytes {
		return invalid("enrichment.pages_max_bytes", fmt.Sprintf("must be at least %d", pagestore.MaxPageBytes))
	}
	if len(e.CloakUserAgent) < 1 || len(e.CloakUserAgent) > maxUserAgentBytes {
		return invalid("enrichment.cloak_user_agent", fmt.Sprintf("must be 1 to %d characters", maxUserAgentBytes))
	}
	if !printableASCII(e.CloakUserAgent) {
		return invalid("enrichment.cloak_user_agent", "only printable ASCII characters are allowed")
	}
	return nil
}

func printableASCII(s string) bool {
	for i := range len(s) {
		if s[i] < ' ' || s[i] > '~' {
			return false
		}
	}
	return true
}

func (l LinksConfig) validate() error {
	if l.Quiet < time.Minute {
		return invalid("links.quiet", "must be at least 1m")
	}
	if _, err := link.NewParams(l.Quiet, l.Ignore); err != nil {
		return invalid("links.ignore", err.Error())
	}
	return nil
}

func (p PatternsConfig) validate() error {
	if p.Settle < time.Minute {
		return invalid("patterns.settle", "must be at least 1m")
	}
	if p.RetireAfter < time.Hour {
		return invalid("patterns.retire_after", "must be at least 1h")
	}
	return nil
}

func (f FirstSeenConfig) validate() error {
	if f.Points < 1 || f.Points > 5 {
		return invalid("firstseen.points", "must be from 1 to 5")
	}
	if f.ArmBelow <= 0 || f.ArmBelow >= 1 {
		return invalid("firstseen.arm_below", "must be above 0 and below 1")
	}
	if f.ArmWindow < 2*time.Minute {
		return invalid("firstseen.arm_window", "must be at least 2m")
	}
	switch f.SizeMB {
	case 256, 512, 1024, 2048:
	default:
		return invalid("firstseen.size_mb", "must be 256, 512, 1024 or 2048")
	}
	return nil
}

func (n NeighborhoodConfig) validate() error {
	if n.Points < 0 || n.Points > 5 {
		return invalid("neighborhood.points", "must be from 0 to 5")
	}
	return nil
}

func (c CampaignsConfig) validate() error {
	if c.Gap < 10*time.Second || c.Gap > time.Hour {
		return invalid("campaigns.gap", "must be from 10s to 1h")
	}
	if c.MinSize < 2 {
		return invalid("campaigns.min_size", "must be at least 2")
	}
	if c.AnnounceSize < c.MinSize {
		return invalid("campaigns.announce_size", "must be at least min_size")
	}
	return nil
}

func (a AlertsConfig) validate() error {
	if err := a.validateFilters(); err != nil {
		return err
	}
	if err := a.validateNames(); err != nil {
		return err
	}
	for _, w := range a.Webhooks {
		if err := w.validate(); err != nil {
			return err
		}
	}
	for _, c := range a.Commands {
		if err := c.validate(); err != nil {
			return err
		}
	}
	return nil
}

func (a AlertsConfig) validateFilters() error {
	switch domain.Severity(a.MinSeverity) {
	case domain.SeverityHigh, domain.SeverityMed, domain.SeverityLow:
	default:
		return invalid("alerts.min_severity", `must be "HIGH", "MED" or "LOW"`)
	}
	for _, ev := range a.Events {
		switch domain.EventType(ev) {
		case domain.EventHitNew, domain.EventCampaignNew, domain.EventCampaignLive, domain.EventLinkReturn:
		default:
			return invalid("alerts.events", fmt.Sprintf(`unknown event %q; known: "hit_new", "campaign_new", "campaign_live", "link_return"`, ev))
		}
	}
	return nil
}

func (a AlertsConfig) validateNames() error {
	seen := make(map[string]bool, len(a.Webhooks)+len(a.Commands))
	check := func(section string, position int, name string) error {
		if name == "" {
			return invalid(fmt.Sprintf("%s[%d].name", section, position+1), "is required")
		}
		if seen[name] {
			return invalid(sinkKey(section, name)+".name", "is used by another sink")
		}
		seen[name] = true
		return nil
	}
	for i, w := range a.Webhooks {
		if err := check("alerts.webhook", i, w.Name); err != nil {
			return err
		}
	}
	for i, c := range a.Commands {
		if err := check("alerts.command", i, c.Name); err != nil {
			return err
		}
	}
	return nil
}

func sinkKey(section, name string) string {
	return fmt.Sprintf("%s[%q]", section, name)
}

func (w WebhookSink) validate() error {
	key := sinkKey("alerts.webhook", w.Name)
	if !webhookURLAllowed(w.URL) {
		return invalid(key+".url", "must be https, or http to localhost or a loopback address")
	}
	switch w.Format {
	case webhookFormatJSON:
		if w.Secret != "" && !validWebhookSecret(w.Secret) {
			return invalid(key+".secret", "must be whsec_ followed by base64")
		}
	case webhookFormatSlack:
		if w.Secret != "" {
			return invalid(key+".secret", "is not used with the slack format")
		}
	default:
		return invalid(key+".format", `must be "json" or "slack"`)
	}
	return nil
}

func webhookURLAllowed(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	// Why: Plain http stays on loopback, where no network hop can read the URL or the secret.
	case "http":
		host := u.Hostname()
		if strings.EqualFold(host, "localhost") {
			return true
		}
		addr, err := netip.ParseAddr(host)
		return err == nil && addr.Unmap().IsLoopback()
	default:
		return false
	}
}

func validWebhookSecret(secret string) bool {
	encoded, ok := strings.CutPrefix(secret, webhookSecretTag)
	if !ok {
		return false
	}
	key, err := base64.StdEncoding.DecodeString(encoded)
	return err == nil && len(key) > 0
}

func (c CommandSink) validate() error {
	key := sinkKey("alerts.command", c.Name)
	if len(c.Argv) == 0 {
		return invalid(key+".argv", "is required")
	}
	if !filepath.IsAbs(c.Argv[0]) {
		return invalid(key+".argv", "the program must be an absolute path")
	}
	return nil
}

func checkFileMode(cfg *Config, path string, mode fs.FileMode) error {
	// Why: On Windows the mode comes only from the read-only attribute and says nothing about other users.
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		return nil
	}
	if len(cfg.Alerts.Webhooks)+len(cfg.Alerts.Commands) == 0 {
		return nil
	}
	if mode.Perm()&0o022 != 0 {
		return errors.New(path + ": writable by other users, alert sinks refused (chmod go-w)")
	}
	if len(cfg.Alerts.Webhooks) > 0 && mode.Perm()&0o044 != 0 {
		cfg.Warnings = append(cfg.Warnings, path+" holds alert credentials and is readable by other users (chmod 600)")
	}
	return nil
}
