// Does:  Defines the hit query filter and the aggregate statistics of stored hits.
// Holds: A zero value in any QueryFilter field means no filter on it, and the set fields combine with AND.

package domain

import "time"

type QueryFilter struct {
	// Does:  Matches a case-insensitive substring of the stored keywords JSON, where % and _ act as LIKE wildcards.
	Keyword string

	ScoreMin int

	Severity string

	Since time.Duration

	TLD string

	Session string

	Limit int

	Offset int

	// Does:  Names a hit column to sort by; an unknown name sorts by created_at.
	SortBy string

	// Does:  Holds ASC or DESC in any case; any other value sorts descending.
	SortDir string

	// Does:  Holds nil for no filter, true for bookmarked hits only, false for the rest only.
	Bookmarked *bool

	LiveOnly bool

	BaseDomain string

	// Does:  Keeps hits holding every listed signal, each matched as a whole quoted JSON element.
	Signals []string

	Category string

	// Does:  Matches a case-insensitive substring of the issuer organization or its CN.
	Issuer string

	// Does:  Matches a case-insensitive substring of the hosting provider.
	Provider string

	// Does:  Matches a brand in any recorded form: exact, typosquat (~name) or confusable (*name).
	Brand string

	// Does:  Matches the normalized name and every subdomain of it, as domainutil.MatchesTrackTarget does.
	Domain string

	// Does:  Matches one whole address among the resolved IPs, never part of a longer one.
	SharedIP string

	CampaignID int64

	FaviconSHA256 string

	// Does:  Keeps only hits carrying this fact, common or not; FactKind and FactValue are set together or both left empty.
	FactKind string

	FactValue string

	// Does:  Keeps only hits whose cloak verdict is neither empty nor same.
	Cloaked bool
}

type DBStats struct {
	TotalHits int

	BySeverity map[Severity]int

	// Does:  Holds keywords by match count, highest first.
	TopKeywords []KeywordCount

	FirstHit time.Time

	LastHit time.Time
}

type KeywordCount struct {
	Keyword string

	Count int
}
