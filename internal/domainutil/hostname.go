// Does:  Decides whether a certificate name is hostname syntax and gives its lower-case form.
// Holds: A name longer than the name cap is refused before any byte of it is copied or scanned.

package domainutil

import (
	"strings"

	"github.com/ul0gic/ctsnare/internal/domain"
)

// Why: A DNS label is at most 63 octets (RFC 1035 section 2.3.4).
const maxLabelBytes = 63

func NormalizeHostname(name string) (string, bool) {
	name = strings.TrimSuffix(name, ".")
	if name == "" || len(name) > domain.MaxNameRunes {
		return "", false
	}
	if !validLabels(strings.TrimPrefix(name, "*.")) {
		return "", false
	}
	// Why: Lower-casing after the ASCII check keeps Unicode case mapping (U+212A KELVIN SIGN to k) from minting ASCII names.
	return strings.ToLower(name), true
}

func validLabels(s string) bool {
	labelLen := 0
	for i := range len(s) {
		c := s[i]
		if c == '.' {
			if labelLen == 0 {
				return false
			}
			labelLen = 0
			continue
		}
		if !isHostnameByte(c) {
			return false
		}
		labelLen++
		if labelLen > maxLabelBytes {
			return false
		}
	}
	return labelLen > 0
}

func isHostnameByte(c byte) bool {
	return ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') || ('0' <= c && c <= '9') || c == '-' || c == '_'
}
