// Does:  Defines the stored hit, its severity and the scoring result.
// Holds: A zero value in any enrichment, certificate-time, campaign, fingerprint or cloak field of Hit means none.

package domain

import "time"

type Severity string

const (
	SeverityHigh Severity = "HIGH"

	SeverityMed Severity = "MED"

	SeverityLow Severity = "LOW"
)

type Hit struct {
	Domain string

	Score int

	Severity Severity

	Keywords []string

	// Does:  Names the heuristics that fired, such as typosquat, where Keywords holds the matched terms.
	Signals []string

	// Does:  Holds the bucket of the strongest match, or empty.
	Category string

	Issuer string

	IssuerCN string

	SANDomains []string

	CertNotBefore time.Time

	CTLog string

	Profile string

	// Does:  Holds the --session tag; empty is the default session.
	Session string

	CreatedAt time.Time

	UpdatedAt time.Time

	IsLive bool

	ResolvedIPs []string

	HostingProvider string

	HTTPStatus int

	LiveCheckedAt time.Time

	Bookmarked bool

	BaseDomain string

	CampaignID int64

	CertNotAfter time.Time

	LoggedAt time.Time

	PageTitle string

	FaviconSHA256 string

	// Does:  Holds the signals no later certificate recomputes; on a read Score includes their points, on a write Score excludes them.
	Held []SignalPoint `json:"held"`

	// Does:  Holds the last time a probe found the hit live; zero when never.
	LastLiveAt time.Time `json:"last_live_at"`

	// Does:  Holds empty, same or differs, read from the hit's browser page row.
	Cloak string `json:"cloak"`

	CloakReasons []string `json:"cloak_reasons"`

	CloakCheckedAt time.Time `json:"cloak_checked_at"`
}

type ScoredDomain struct {
	Domain string

	Score int

	Severity Severity

	MatchedKeywords []string

	Signals []string

	Category string
}
