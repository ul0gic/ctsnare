// Does:  Reads one response's summary and the identifiers its source holds, as a pure function of the bytes given.
// Holds: Facts come only from the hit's own page, at most MaxPerKind distinct values a kind, and no value holds a token's secret part.

package anatomy

import (
	"net/url"
	"strings"

	"github.com/ul0gic/ctsnare/internal/domainutil"
)

const (
	KindTarget = "target"
	KindTGBot  = "tgbot"
	KindTGChat = "tgchat"
	KindEmail  = "email"
	KindWallet = "wallet"
)

const MaxPerKind = 3

// Does:  Hosts whose URLs carry a credential an extraction rule owns, so a form posting to one is never a target.
var CredentialHosts = [...]string{"api.telegram.org"}

// Why: The fact model's value cap and the stored title's rune cap, held here since this package imports neither package that defines them.
const (
	maxValueBytes = 200
	maxTitleRunes = 200
)

type Page struct {
	Host     string
	FinalURL string
	Location string
	Status   int
	Body     []byte
}

type Summary struct {
	Status          int
	FinalHost       string
	FinalBaseDomain string
	Title           string
	PasswordFields  int
}

type Fact struct {
	Kind  string
	Value string
}

func Read(p Page) (s Summary, facts []Fact, dropped int) {
	finalURL := p.FinalURL
	if p.Location != "" {
		finalURL = p.Location
	}
	s.Status = p.Status
	s.FinalHost = urlHost(finalURL)
	s.FinalBaseDomain = domainutil.BaseDomain(s.FinalHost)

	m := readMarkup(p.Body)
	s.Title = domainutil.CleanText(string(withoutSecrets(m.title)), maxTitleRunes)
	s.PasswordFields = m.passwordFields

	// Why: A response from another registrable domain is someone else's page, and its values say nothing about the hit.
	if s.FinalBaseDomain != domainutil.BaseDomain(p.Host) {
		return s, nil, 0
	}
	hostNamed := telegramHost.Match(p.Body)
	targetValues, unnamed := targets(m.actions, p.FinalURL, s.FinalBaseDomain)
	dropped = unnamed
	kinds := []struct {
		kind   string
		values []string
	}{
		{KindTarget, targetValues},
		{KindTGBot, botIDs(p.Body, hostNamed)},
		{KindTGChat, chatIDs(p.Body, hostNamed)},
		{KindEmail, emails(p.Body)},
		{KindWallet, wallets(p.Body)},
	}
	for _, k := range kinds {
		kept, n := keep(k.values)
		dropped += n
		for _, v := range kept {
			facts = append(facts, Fact{Kind: k.kind, Value: v})
		}
	}
	return s, facts, dropped
}

// Does:  Keeps the first MaxPerKind distinct values of one kind and counts the distinct ones not kept for their length or the cap.
func keep(values []string) (kept []string, dropped int) {
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		if seen[v] {
			continue
		}
		seen[v] = true
		if len(v) > maxValueBytes || len(kept) == MaxPerKind {
			dropped++
			continue
		}
		kept = append(kept, v)
	}
	return kept, dropped
}

func urlHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
