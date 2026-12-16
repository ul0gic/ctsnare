// Does:  Scores a label shaped like machine output (DGA): high entropy, or a long consonant run with a digit.
// Holds: Only labels of entropyMinLen bytes or more are judged, and a domain earns at most dgaPoints.

package scoring

import (
	"math"
	"strings"
)

const dgaPoints = 1

// Why: Entropy alone overlaps real words here ("stackoverflow" is 3.55), so a consonant run with a digit counts too.
const (
	entropyMinLen      = 10
	entropyThreshold   = 3.6
	dgaConsonantRunLen = 4
)

func scoreDGA(domainName string) int {
	registered := registeredPart(strings.ToLower(domainName))
	for label := range strings.SplitSeq(registered, ".") {
		if len(label) < entropyMinLen {
			continue
		}
		if shannonEntropy(label) > entropyThreshold || hasConsonantRunWithDigit(label) {
			return dgaPoints
		}
	}
	return 0
}

func hasConsonantRunWithDigit(label string) bool {
	run := 0
	hasDigit := false
	longRun := false
	for i := 0; i < len(label); i++ {
		c := label[i]
		switch {
		case c >= '0' && c <= '9':
			hasDigit = true
			run = 0
		case isConsonant(c):
			run++
			if run >= dgaConsonantRunLen {
				longRun = true
			}
		default:
			run = 0
		}
	}
	return longRun && hasDigit
}

func isConsonant(c byte) bool {
	if c < 'a' || c > 'z' {
		return false
	}
	switch c {
	case 'a', 'e', 'i', 'o', 'u':
		return false
	default:
		return true
	}
}

func shannonEntropy(s string) float64 {
	if s == "" {
		return 0
	}
	var freq [256]int
	for i := 0; i < len(s); i++ {
		freq[s[i]]++
	}
	n := float64(len(s))
	var entropy float64
	for _, c := range freq {
		if c == 0 {
			continue
		}
		p := float64(c) / n
		entropy -= p * math.Log2(p)
	}
	return entropy
}
