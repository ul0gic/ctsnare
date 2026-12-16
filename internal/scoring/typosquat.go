// Does:  Scores registered labels, or their hyphen-separated parts, within a small edit distance of a brand as typosquats.
// Holds: A brand shorter than typoMinLenDist1 bytes, or present as a substring, is never reported as a typosquat.

package scoring

import (
	"slices"
	"strings"

	"github.com/ul0gic/ctsnare/internal/profile"
)

const typosquatPoints = 3

// Why: Short brands allow one edit to limit false positives; longer brands absorb two.
const (
	typoMinLenDist1 = 5
	typoMinLenDist2 = 8
)

// Why: A DNS label is at most 63 octets (RFC 1035 section 2.3.4); a brand within two edits of one fits these rows.
const dlStackBrandLen = 63 + 2

func scoreTyposquat(domainName string, brand []string) (matched []string) {
	if len(brand) == 0 {
		return nil
	}

	lower := strings.ToLower(domainName)
	registered := registeredPart(lower)

	for _, kw := range brand {
		lkw := strings.ToLower(kw)
		if len(lkw) < typoMinLenDist1 {
			continue
		}
		// Why: An exact substring is already scored as a literal keyword hit.
		if strings.Contains(lower, lkw) {
			continue
		}

		maxDist := allowedDistance(len(lkw))
		if maxDist == 0 {
			continue
		}

		if labelNearBrand(registered, lkw, maxDist) {
			matched = append(matched, "~"+kw)
		}
	}
	return matched
}

func allowedDistance(brandLen int) int {
	switch {
	case brandLen >= typoMinLenDist2:
		return 2
	case brandLen >= typoMinLenDist1:
		return 1
	default:
		return 0
	}
}

func labelNearBrand(registered, brand string, maxDist int) bool {
	for label := range strings.SplitSeq(registered, ".") {
		if nearBrand(label, brand, maxDist) {
			return true
		}
		// Why: An ACE label's hyphens are encoding, not word breaks, and the homoglyph check already scores it.
		if strings.HasPrefix(label, acePrefix) {
			continue
		}
		for part := range strings.SplitSeq(label, "-") {
			// Why: Two edits reach ordinary words inside hyphenated names ("macbook" to "facebook"), so a part gets one.
			if part != label && nearBrand(part, brand, min(maxDist, 1)) {
				return true
			}
		}
	}
	return false
}

func nearBrand(s, brand string, maxDist int) bool {
	if s == "" || abs(len(s)-len(brand)) > maxDist {
		return false
	}
	// Why: A piece of a brand, such as "cloud" in "icloud", is far more often an ordinary word than a typo.
	if strings.Contains(brand, s) || slices.Contains(profile.NotTyposquats, s) {
		return false
	}
	return damerauLevenshtein(s, brand, maxDist) <= maxDist
}

// Does:  Returns the optimal-string-alignment distance, cut short at maxDist+1 once a whole row exceeds maxDist.
func damerauLevenshtein(a, b string, maxDist int) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	var stack [3 * (dlStackBrandLen + 1)]int
	buf := stack[:]
	if lb > dlStackBrandLen {
		buf = make([]int, 3*(lb+1))
	}
	prev2 := buf[:lb+1]
	prev := buf[lb+1 : 2*(lb+1)]
	cur := buf[2*(lb+1) : 3*(lb+1)]

	for j := 0; j <= lb; j++ {
		prev[j] = j
	}

	for i := 1; i <= la; i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= lb; j++ {
			best := dlCell(a, b, i, j, prev2, prev, cur)
			cur[j] = best
			if best < rowMin {
				rowMin = best
			}
		}
		if rowMin > maxDist {
			return maxDist + 1
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[lb]
}

func dlCell(a, b string, i, j int, prev2, prev, cur []int) int {
	cost := 1
	if a[i-1] == b[j-1] {
		cost = 0
	}
	best := min3(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
	if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
		if t := prev2[j-2] + 1; t < best {
			best = t
		}
	}
	return best
}

func min3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
