// Does:  Defines the page row of one read of a hit and the storage capabilities the page, neighbourhood and export paths use.
// Holds: A PageRecord describes what was served at its read, never whether its bytes are still on disk.

package domain

import (
	"context"
	"time"

	"github.com/ul0gic/ctsnare/internal/link"
)

const (
	IdentityTool    = "tool"
	IdentityBrowser = "browser"
)

type PageRecord struct {
	Domain string

	// Does:  Holds IdentityTool or IdentityBrowser.
	Identity string

	FetchedAt time.Time

	Status int

	FinalHost string

	Title string

	PasswordFields int

	// Does:  Holds the lower-case hex SHA-256 of the bytes read, which names the page file.
	SHA256 string

	// Does:  Holds the number of bytes read, at most the page read cap.
	Size int64

	// Does:  Reports that the body was longer than the bytes read.
	Truncated bool

	FactsDropped int

	// Does:  Holds the cloak verdict as it is, set only on the browser row.
	Cloak string
}

type PageStore interface {
	SavePage(ctx context.Context, rec PageRecord) error

	// Does:  Returns the hit's page rows, browser first.
	PagesOf(ctx context.Context, domainName string) ([]PageRecord, error)

	// Does:  Returns the page rows of the next hits in hit-id order, whole hits only.
	PagesAfter(ctx context.Context, afterHitID int64, limit int) (recs []PageRecord, lastHitID int64, err error)

	RecentPageHashes(ctx context.Context, exclude []string, limit int) ([]string, error)
}

// Does:  Holds the fields of a stored hit the neighbourhood rule reads: its stored total, its held signals and its registrable domain.
type ScoreRef struct {
	Score int

	Held []SignalPoint

	BaseDomain string
}

type LiveReader interface {
	EverLive(ctx context.Context, domainName string) (bool, error)
}

type SignalHolder interface {
	// Does:  Holds one named signal on a stored hit outside a sighting; added is false when the name was already held.
	HoldSignal(ctx context.Context, domainName string, held SignalPoint) (added bool, err error)
}

type FactAccess interface {
	// Does:  Returns the hits with the highest row ids carrying the fact, excluding one name.
	FactSample(ctx context.Context, fact link.Fact, excludeDomain string, limit int) ([]ScoreRef, error)

	// Does:  Returns the facts of up to 1,000 stored hits keyed by name, without counts.
	FactsOfHits(ctx context.Context, domainNames []string) (map[string][]link.Fact, error)

	// Does:  Replaces the hit's facts of one kind that does not announce with the given ones.
	ReplaceFacts(ctx context.Context, domainName string, kind link.Kind, facts []link.Fact, at time.Time) error
}
