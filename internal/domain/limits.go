// Does:  Defines every cap and bound applied to bytes, text and times that arrive from outside the process.
// Holds: Each cap and bound has this one definition; a reader of remote input takes its limit from these names.

package domain

import "time"

const (
	MaxCertDERBytes      = 1 << 19
	MaxLogListBytes      = 4 << 20
	MaxSignatureBytes    = 4 << 10
	MaxCheckpointBytes   = 64 << 10
	MaxTileBytes         = 16 << 20
	MaxEntriesBytes      = 50 << 20
	MaxPageBytes         = 256 << 10
	MaxFaviconBytes      = 512 << 10
	MaxWebhookReplyBytes = 4 << 10
	MaxTextRunes         = 200
	MaxNameRunes         = 253

	// Why: A full data tile holds exactly 256 entries in the C2SP static-ct-api tile layout.
	TileWidth = 256

	EntryTimeSkew = 24 * time.Hour
)

// Why: CT logs are defined by RFC 6962, dated June 2013, so no log entry carries a time before 2013.
var EarliestEntryTime = time.Date(2013, time.January, 1, 0, 0, 0, 0, time.UTC)
