// Does:  Scores keyword matches and domain shape: TLD tier, numeric SLD, deceptive prefix, length, hyphens, digits.
// Holds: A keyword of shortKeywordMaxLen bytes or fewer matches only as a whole token, never inside a longer one.

package scoring

import (
	"strings"
	"unicode"

	"github.com/ul0gic/ctsnare/internal/domainutil"
)

// Why: Without the boundary rule, short keywords such as "dhl" match inside random labels and flood the feed.
const shortKeywordMaxLen = 4

func matchKeywords(domain string, keywords []string, _ int) []string {
	lower := strings.ToLower(domain)
	var matched []string
	for _, kw := range keywords {
		if keywordMatches(lower, strings.ToLower(kw)) {
			matched = append(matched, kw)
		}
	}
	return matched
}

func keywordMatches(haystack, kw string) bool {
	if kw == "" {
		return false
	}
	if len(kw) > shortKeywordMaxLen {
		return strings.Contains(haystack, kw)
	}
	return matchesAtBoundary(haystack, kw)
}

func matchesAtBoundary(haystack, kw string) bool {
	from := 0
	for {
		idx := strings.Index(haystack[from:], kw)
		if idx < 0 {
			return false
		}
		start := from + idx
		end := start + len(kw)
		if isBoundary(haystack, start-1) && isBoundary(haystack, end) {
			return true
		}
		from = start + 1
		if from >= len(haystack) {
			return false
		}
	}
}

func isBoundary(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return true
	}
	return s[i] == '.' || s[i] == '-'
}

func (e *Engine) scoreTLDTier(domain string, profileSuspicious []string) (int, string) {
	lower := strings.ToLower(domain)
	if hasAnyTLDSuffix(lower, e.burnerTLDs) {
		return tldBurnerPoints, SignalBurnerTLD
	}
	if hasAnyTLDSuffix(lower, e.cheapTLDs) || hasAnyTLDSuffix(lower, profileSuspicious) {
		return tldCheapPoints, SignalSuspiciousTLD
	}
	return 0, ""
}

const (
	tldBurnerPoints = 6
	tldCheapPoints  = 1
)

func hasAnyTLDSuffix(lower string, tlds []string) bool {
	for _, tld := range tlds {
		if domainutil.MatchesTrackTarget(lower, domainutil.NormalizeTrackTarget(tld)) {
			return true
		}
	}
	return false
}

const numericSLDPoints = 3

func scoreNumericSLD(domain, tier string) int {
	// Why: All-digit SLDs are common and legitimate on neutral TLDs (12306.cn), so only a tiered TLD makes one count.
	if tier != SignalBurnerTLD && tier != SignalSuspiciousTLD {
		return 0
	}
	sld := registeredSLD(domain)
	if len(sld) < 3 {
		return 0
	}
	for i := 0; i < len(sld); i++ {
		if sld[i] < '0' || sld[i] > '9' {
			return 0
		}
	}
	return numericSLDPoints
}

const deceptivePrefixPoints = 2

func scoreDeceptivePrefix(domain string, keywordHit, tieredTLD, brandHit bool) int {
	if !keywordHit && !tieredTLD && !brandHit {
		return 0
	}
	lower := strings.ToLower(domain)
	leading, _, _ := strings.Cut(lower, ".")
	sld := registeredSLD(lower)
	if hasDeceptiveShape(leading) || hasDeceptiveShape(sld) {
		return deceptivePrefixPoints
	}
	return 0
}

func hasDeceptiveShape(label string) bool {
	if label == "" {
		return false
	}
	return strings.HasPrefix(label, "com-") ||
		strings.HasPrefix(label, "www-") ||
		strings.HasSuffix(label, "-com")
}

func scoreDomainLength(domain string) int {
	registered := registeredPart(domain)
	if len(registered) > 30 {
		return 1
	}
	return 0
}

func scoreHyphenDensity(domain string) int {
	hyphens := 0
	for label := range strings.SplitSeq(registeredPart(domain), ".") {
		if len(label) >= len(acePrefix) && strings.EqualFold(label[:len(acePrefix)], acePrefix) {
			label = label[len(acePrefix):]
		}
		hyphens += strings.Count(label, "-")
	}
	if hyphens >= 2 {
		return 1
	}
	return 0
}

func scoreNumberSequences(domain string) int {
	consecutive := 0
	for _, r := range domain {
		if unicode.IsDigit(r) {
			consecutive++
			if consecutive >= 4 {
				return 1
			}
		} else {
			consecutive = 0
		}
	}
	return 0
}

func scoreMultiKeywordBonus(matchCount int) int {
	if matchCount >= 3 {
		return 2
	}
	return 0
}

// Does:  Drops only the last label, so "shop.example.co.uk" gives "shop.example.co".
func registeredPart(domain string) string {
	idx := strings.LastIndex(domain, ".")
	if idx < 0 {
		return domain
	}
	return domain[:idx]
}

func registeredSLD(domain string) string {
	registered := registeredPart(strings.ToLower(domain))
	if idx := strings.LastIndex(registered, "."); idx >= 0 {
		return registered[idx+1:]
	}
	return registered
}
