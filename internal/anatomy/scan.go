// Does:  Walks the matches of one pattern over a body and tells a free-standing candidate from one inside a longer run.
// Holds: Every search starts past the previous match's start, so a walk always ends.

package anatomy

import (
	"regexp"
	"strings"
)

const (
	digits       = "0123456789"
	letters      = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	hexDigits    = "0123456789abcdefABCDEF"
	alphanumeric = letters + digits
)

// Does:  Calls fn with each match of re in b, submatch offsets absolute, and resumes the search at the offset fn returns.
func scan(b []byte, re *regexp.Regexp, fn func(m []int) (next int)) {
	for pos := 0; pos < len(b); {
		m := re.FindSubmatchIndex(b[pos:])
		if m == nil {
			return
		}
		for i := range m {
			if m[i] >= 0 {
				m[i] += pos
			}
		}
		pos = max(fn(m), m[0]+1)
	}
}

// Does:  Reports whether b[start:end] touches no byte of left before it and no byte of right after it.
func free(b []byte, start, end int, left, right string) bool {
	if start > 0 && strings.IndexByte(left, b[start-1]) >= 0 {
		return false
	}
	return end >= len(b) || strings.IndexByte(right, b[end]) < 0
}

// Does:  Returns the first index at or after i whose byte is not in alphabet.
func runEnd(b []byte, i int, alphabet string) int {
	for i < len(b) && strings.IndexByte(alphabet, b[i]) >= 0 {
		i++
	}
	return i
}

// Does:  Returns the lowest index, not below floor, from which b[index:i] holds only bytes of alphabet.
func runStart(b []byte, i, floor int, alphabet string) int {
	for i > floor && strings.IndexByte(alphabet, b[i-1]) >= 0 {
		i--
	}
	return i
}
