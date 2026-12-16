// Does:  Scores A-labels and matches keywords against a domain's decoded, homoglyph-folded form.
// Holds: A keyword counts as a homoglyph match only when absent from the raw domain, so one hit never scores twice.

package scoring

import (
	"strings"

	"golang.org/x/net/idna"
)

// Why: Most IDNs are legitimate, but any A-label can carry a homograph, so it earns points on its own.
const punycodePoints = 2

// Why: RFC 5890 section 2.3.2.5 fixes "xn--" as the ACE prefix that begins every A-label.
const acePrefix = "xn--"

func scorePunycode(domainName string) int {
	lower := strings.ToLower(domainName)
	for label := range strings.SplitSeq(lower, ".") {
		if strings.HasPrefix(label, acePrefix) {
			return punycodePoints
		}
	}
	return 0
}

func confusableForm(domainName string) (folded string, hasPuny bool) {
	lower := strings.ToLower(domainName)
	if !strings.Contains(lower, acePrefix) {
		return lower, false
	}

	// Why: A malformed A-label from an untrusted certificate is still scored, in its raw lower-case form.
	decoded, err := idna.ToUnicode(lower)
	if err != nil {
		decoded = lower
	}

	// Why: x/net/idna's Punycode profile decodes raw, so uppercase code points survive and the fold map is lowercase.
	return foldConfusables(strings.ToLower(decoded)), true
}

type confusableMatch struct {
	keyword string
	points  int
}

func scoreConfusableKeywords(domainName string, brand, generic []string) []confusableMatch {
	folded, hasPuny := confusableForm(domainName)
	if !hasPuny {
		return nil
	}

	rawLower := strings.ToLower(domainName)
	var matches []confusableMatch

	for _, kw := range brand {
		matches = appendConfusableMatch(matches, folded, rawLower, kw, brandKeywordPoints)
	}
	for _, kw := range generic {
		matches = appendConfusableMatch(matches, folded, rawLower, kw, genericKeywordPoints)
	}
	return matches
}

func appendConfusableMatch(matches []confusableMatch, folded, raw, kw string, points int) []confusableMatch {
	lkw := strings.ToLower(kw)
	if strings.Contains(folded, lkw) && !strings.Contains(raw, lkw) {
		matches = append(matches, confusableMatch{keyword: "*" + kw, points: points})
	}
	return matches
}
