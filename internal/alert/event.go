// Does:  Defines the JSON hit, campaign and link objects and encodes an alert event once as its JSON body and once as a one-line chat text.
// Holds: The chat text carries remote strings only after Defang, never a page title, a fact value or a held detail, and at most 2,000 characters.

package alert

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
	"github.com/ul0gic/ctsnare/internal/link"
)

// Why: Discord's Slack-compatible endpoint takes at most 2,000 characters of content, and Slack publishes no lower limit.
const maxChatRunes = 2000

type message struct {
	id    string
	typ   domain.EventType
	json  []byte
	slack []byte
}

type wireEvent struct {
	ID       string        `json:"id"`
	Type     string        `json:"type"`
	Time     string        `json:"time"`
	Source   string        `json:"source"`
	Hit      *WireHit      `json:"hit,omitempty"`
	Campaign *WireCampaign `json:"campaign,omitempty"`
	Link     *WireLink     `json:"link,omitempty"`
}

type WireLink struct {
	Kind      string `json:"kind"`
	Value     string `json:"value"`
	Label     string `json:"label"`
	PriorHits int    `json:"prior_hits"`
	LastSeen  string `json:"last_seen"`
}

type WireHeld struct {
	Signal string `json:"signal"`
	Points int    `json:"points"`
	Detail string `json:"detail"`
}

type WireHit struct {
	Domain        string          `json:"domain"`
	Score         int             `json:"score"`
	Severity      domain.Severity `json:"severity"`
	Keywords      []string        `json:"keywords"`
	Signals       []string        `json:"signals"`
	Category      string          `json:"category"`
	Issuer        string          `json:"issuer"`
	IssuerCN      string          `json:"issuer_cn"`
	CTLog         string          `json:"ct_log"`
	CertNotBefore string          `json:"cert_not_before"`
	LoggedAt      string          `json:"logged_at"`
	CampaignID    int64           `json:"campaign_id"`
	IsLive        bool            `json:"is_live"`
	ResolvedIPs   []string        `json:"resolved_ips"`
	PageTitle     string          `json:"page_title"`
	FaviconSHA256 string          `json:"favicon_sha256"`
	Held          []WireHeld      `json:"held"`
}

type WireCampaign struct {
	ID              int64  `json:"id"`
	Issuer          string `json:"issuer"`
	Suffix          string `json:"suffix"`
	Shape           string `json:"shape"`
	BaseDomainCount int    `json:"base_domain_count"`
	LiveCount       int    `json:"live_count"`
	MaxScore        int    `json:"max_score"`
	FirstSeen       string `json:"first_seen"`
	LastSeen        string `json:"last_seen"`
}

type chatBody struct {
	Text string `json:"text"`
}

// Why: The id is signed as id.timestamp.body, so it must hold no dot; base32 text has none (Standard Webhooks 1.0.0, signature scheme).
func newEventID() string {
	return rand.Text()
}

func encode(ev domain.Event, source string) (message, error) {
	wire := wireEvent{
		ID:     ev.ID,
		Type:   string(ev.Type),
		Time:   rfc3339(ev.Time),
		Source: source,
	}
	if ev.Hit != nil {
		h := HitObject(*ev.Hit)
		wire.Hit = &h
	}
	if ev.Campaign != nil {
		c := CampaignObject(*ev.Campaign)
		wire.Campaign = &c
	}
	if ev.Link != nil {
		l := linkObject(*ev.Link)
		wire.Link = &l
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return message{}, err
	}
	text, err := json.Marshal(chatBody{Text: chatLine(ev)})
	if err != nil {
		return message{}, err
	}
	return message{id: ev.ID, typ: ev.Type, json: body, slack: text}, nil
}

func HitObject(h domain.Hit) WireHit {
	return WireHit{
		Domain:        h.Domain,
		Score:         h.Score,
		Severity:      h.Severity,
		Keywords:      list(h.Keywords),
		Signals:       list(h.Signals),
		Category:      h.Category,
		Issuer:        h.Issuer,
		IssuerCN:      h.IssuerCN,
		CTLog:         h.CTLog,
		CertNotBefore: rfc3339(h.CertNotBefore),
		LoggedAt:      rfc3339(h.LoggedAt),
		CampaignID:    h.CampaignID,
		IsLive:        h.IsLive,
		ResolvedIPs:   list(h.ResolvedIPs),
		PageTitle:     h.PageTitle,
		FaviconSHA256: h.FaviconSHA256,
		Held:          heldList(h.Held),
	}
}

func heldList(held []domain.SignalPoint) []WireHeld {
	out := make([]WireHeld, len(held))
	for i, p := range held {
		out[i] = WireHeld(p)
	}
	return out
}

func linkObject(s link.Sighting) WireLink {
	info, _ := link.Info(s.Fact.Kind())
	return WireLink{
		Kind:      string(s.Fact.Kind()),
		Value:     s.Fact.Value(),
		Label:     info.Label,
		PriorHits: s.PriorHits,
		LastSeen:  rfc3339(s.PriorLast),
	}
}

// Why: encoding/json writes a nil slice as null, and every list in the output is [] when empty so a consumer iterates without a null check.
func list(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func CampaignObject(c domain.Campaign) WireCampaign {
	return WireCampaign{
		ID:              c.ID,
		Issuer:          c.Issuer,
		Suffix:          c.Suffix,
		Shape:           c.Shape,
		BaseDomainCount: c.BaseDomainCount,
		LiveCount:       c.LiveCount,
		MaxScore:        c.MaxScore,
		FirstSeen:       rfc3339(c.FirstSeen),
		LastSeen:        rfc3339(c.LastSeen),
	}
}

// Why: A zero hit or campaign time goes out as an empty string, because the year 1 would read as a real date.
func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func chatLine(ev domain.Event) string {
	if ev.Type == domain.EventLinkReturn && ev.Hit != nil && ev.Link != nil {
		return cutRunes("ctsnare "+linkReturnLine(*ev.Hit, *ev.Link, ev.Campaign, ev.Time), maxChatRunes)
	}
	parts := []string{"ctsnare " + string(ev.Type)}
	if h := ev.Hit; h != nil {
		parts = append(parts, fmt.Sprintf("%s score %d %s", domainutil.Defang(h.Domain), h.Score, domainutil.Defang(string(h.Severity))))
	}
	if c := ev.Campaign; c != nil {
		parts = append(parts, fmt.Sprintf("campaign %d: %d names, %d live, top score %d, issuer %s, suffix %s, shape %s",
			c.ID, c.BaseDomainCount, c.LiveCount, c.MaxScore,
			domainutil.Defang(c.Issuer), domainutil.Defang(c.Suffix), domainutil.Defang(c.Shape)))
	}
	if ev.Hit == nil && ev.Campaign == nil {
		parts = append(parts, "this sink receives alerts")
	}
	return cutRunes(strings.Join(parts, "; "), maxChatRunes)
}

// Does:  Writes the link_return line with the fact's label and counts, never its value.
func linkReturnLine(h domain.Hit, s link.Sighting, c *domain.Campaign, at time.Time) string {
	days := int(at.Sub(s.PriorLast).Hours() / 24)
	name := domainutil.Defang(h.Domain)
	if s.Fact.Kind() == link.KindPattern && c != nil {
		return fmt.Sprintf("%s %s: naming pattern of campaign %d matched again after %d days", domain.EventLinkReturn, name, c.ID, days)
	}
	info, _ := link.Info(s.Fact.Kind())
	return fmt.Sprintf("%s %s: %s seen again, on %d earlier hits, last %d days ago",
		domain.EventLinkReturn, name, domainutil.Defang(info.Label), s.PriorHits, days)
}

func cutRunes(s string, n int) string {
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}
