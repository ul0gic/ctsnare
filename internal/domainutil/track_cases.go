// Does:  Holds the match cases that both the Go track matcher and the storage SQL predicate are checked against.
// Holds: Every Target in the table is already normalized, as MatchesTrackTarget requires.

package domainutil

type TrackMatchCase struct {
	Name   string
	Domain string
	Target string
	Want   bool
}

// Why: It lives outside a _test file so the storage package's tests read the same cases.
var TrackMatchCases = []TrackMatchCase{
	{"apex exact", "openai.com", "openai.com", true},
	{"subdomain", "api.openai.com", "openai.com", true},
	{"deep subdomain", "a.b.c.openai.com", "openai.com", true},
	{"case-insensitive domain", "API.OpenAI.Com", "openai.com", true},
	{"sibling non-match", "notopenai.com", "openai.com", false},
	{"suffix trap non-match", "openai.com.evil.com", "openai.com", false},
	{"unrelated", "anthropic.com", "openai.com", false},
	{"prefix-of-target non-match", "openai.co", "openai.com", false},
	{"empty target", "openai.com", "", false},
	{"empty domain", "", "openai.com", false},
}
