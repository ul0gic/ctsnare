// Does:  Declares the log, cursor, campaign, event and scoring types the ingestion, campaign, alert and report paths share.
// Holds: Each storage capability is its own small interface beside Store, so a consumer depends only on the methods it calls.

package domain

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ul0gic/ctsnare/internal/link"
)

var ErrNotFound = errors.New("not found")

var (
	ErrMalformedHead    = errors.New("malformed head")
	ErrMalformedEntries = errors.New("malformed entries")
)

type LogKind string

const (
	LogKindRFC6962 LogKind = "rfc6962"
	LogKindStatic  LogKind = "static"
)

type LogDescriptor struct {
	// Does:  Holds the cursor key: the list's base64 log_id, or the URL of a configured log; it never changes.
	Key string

	Name string

	Operator string

	Kind LogKind

	URL string

	State string

	IntervalStart time.Time

	IntervalEnd time.Time
}

type RawCert struct {
	Index int64

	DER []byte

	LoggedAt time.Time
}

type LogSource interface {
	Head(ctx context.Context) (size int64, err error)

	// Holds: next moves past from only over entries a response delivered, never on the strength of a reported size.
	Entries(ctx context.Context, from, size int64) (certs []RawCert, next int64, err error)
}

// Why: It has no Unwrap method, so under errors.Is a skip never matches an error the poller tests for.
type SkippedError struct {
	From int64

	To int64

	Cause error
}

func (e *SkippedError) Error() string {
	return fmt.Sprintf("entries %d to %d skipped: %v", e.From, e.To, e.Cause)
}

type LogCursor struct {
	Key string

	Name string

	Kind LogKind

	// Does:  Holds the first unprocessed index, set only from an Entries result; zero is no confirmed position.
	NextIndex int64

	TreeSize int64

	Skipped int64

	// Does:  Holds one of the fixed cursor status texts, never remote or library text.
	Status string

	UpdatedAt time.Time
}

// Does:  Holds a campaign row; FirstSeen, LastSeen and the three counts are derived from its members on read and never stored.
type Campaign struct {
	ID int64

	Key string

	Issuer string

	Suffix string

	Shape string

	LiveSince time.Time

	CreatedAt time.Time

	FirstSeen time.Time

	LastSeen time.Time

	BaseDomainCount int

	LiveCount int

	MaxScore int

	// Does:  Holds the newest last_live_at among the members, derived on every read.
	LastLive time.Time
}

const (
	CampaignStaged = "staged"
	CampaignLive   = "live"
	CampaignDark   = "dark"
)

// Does:  Names what was seen: staged when no member was ever live, live when one answered at its latest check, else dark.
func (c Campaign) State() string {
	switch {
	case c.LiveSince.IsZero():
		return CampaignStaged
	case c.LiveCount > 0:
		return CampaignLive
	default:
		return CampaignDark
	}
}

func (c Campaign) TimeToLaunch() time.Duration {
	if c.LiveSince.IsZero() || !c.LiveSince.After(c.FirstSeen) {
		return 0
	}
	return c.LiveSince.Sub(c.FirstSeen)
}

// Does:  Holds one burst to record: CampaignID 0 creates a campaign from Campaign's Key, Issuer, Suffix and Shape, otherwise Domains join that id.
type BurstWrite struct {
	CampaignID int64

	Campaign Campaign

	Domains []string
}

// Does:  Holds what one BurstWrite did: the campaign after the join, base domains before it, hits joined; zero is a create that wrote nothing.
type BurstWritten struct {
	Campaign Campaign

	Before int

	Joined int
}

// Does:  Selects campaigns: zero values mean no filter, Since applies to LastSeen and LiveOnly to LiveCount.
type CampaignFilter struct {
	Since time.Duration

	MinSize int

	LiveOnly bool

	Limit int
}

type HitRef struct {
	Domain string

	BaseDomain string

	Issuer string

	CertNotBefore time.Time

	LoggedAt time.Time

	CreatedAt time.Time

	CampaignID int64
}

type EventType string

const (
	EventHitNew       EventType = "hit_new"
	EventCampaignNew  EventType = "campaign_new"
	EventCampaignLive EventType = "campaign_live"
	EventTest         EventType = "test"
	EventLinkReturn   EventType = "link_return"
)

type Event struct {
	ID string

	Type EventType

	Time time.Time

	Hit *Hit

	Campaign *Campaign

	Link *link.Sighting
}

// Why: Held signals are stored as JSON under these keys, which later versions read back, so a field rename never moves them.
type SignalPoint struct {
	Signal string `json:"signal"`

	Points int `json:"points"`

	Detail string `json:"detail"`
}

// Does:  Holds a rescored sighting: Score excludes held points, and storage derives the severity from the stored sum.
type ScoreUpdate struct {
	Domain string

	Score int

	Keywords []string

	Signals []string

	Category string
}

type NameCount struct {
	Name string

	Count int
}

type Breakdown struct {
	Total int

	BySeverity map[Severity]int

	TopSuffixes []NameCount

	TopIssuers []NameCount
}

type HitRecorder interface {
	RecordHits(ctx context.Context, hits []Hit) (created []bool, err error)
}

type CursorStore interface {
	LoadCursors(ctx context.Context) ([]LogCursor, error)

	SaveCursors(ctx context.Context, cursors []LogCursor) error
}

type CampaignStore interface {
	RecentHitRefs(ctx context.Context, since time.Time) ([]HitRef, error)

	RecordBursts(ctx context.Context, writes []BurstWrite) ([]BurstWritten, error)

	MarkCampaignLive(ctx context.Context, id int64, at time.Time) (c Campaign, first bool, err error)

	ListCampaigns(ctx context.Context, f CampaignFilter) ([]Campaign, error)

	GetCampaign(ctx context.Context, id int64) (Campaign, error)
}

type ReprobeStore interface {
	ReprobeCandidates(ctx context.Context, memberSince, checkedBefore time.Time, limit int) ([]string, error)

	GetHit(ctx context.Context, domainName string) (Hit, error)
}

type FingerprintStore interface {
	UpdateFingerprint(ctx context.Context, domainName, title, faviconSHA256 string) error
}

type RescoreStore interface {
	HitsAfter(ctx context.Context, afterID int64, limit int) (hits []Hit, lastID int64, err error)

	UpdateScores(ctx context.Context, updates []ScoreUpdate) error
}

type ReportStore interface {
	Breakdown(ctx context.Context, since time.Duration) (Breakdown, error)
}

// Does:  Holds what a campaign's members share for a list view: their most common category and the top-scoring member's name.
type CampaignTraits struct {
	ID int64

	Category string

	Sample string
}

type CampaignTraitReader interface {
	// Does:  Reads every campaign's traits in one grouped pass over the members, one entry per campaign.
	CampaignTraits(ctx context.Context) ([]CampaignTraits, error)
}

type CategoryCounter interface {
	// Does:  Counts the hits in each category under every filter field but Category, at most filter.Limit groups, largest first.
	CategoryCounts(ctx context.Context, filter QueryFilter) ([]NameCount, error)
}
