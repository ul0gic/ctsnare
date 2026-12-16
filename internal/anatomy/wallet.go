// Does:  Finds Bitcoin, Ethereum and TRON addresses in a body, in the order they appear.
// Holds: A Base58 address is kept only when it decodes to 25 bytes whose checksum holds; the others by their exact shape.

package anatomy

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"regexp"
	"slices"
	"strings"
)

const (
	base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"
	bech32Chars    = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	tronVersion    = 0x41
)

var (
	legacyPattern = regexp.MustCompile(`[13][1-9A-HJ-NP-Za-km-z]{25,34}`)
	segwitPattern = regexp.MustCompile(`bc1[qp][02-9ac-hj-np-z]{38,58}`)
	ethPattern    = regexp.MustCompile(`0x[0-9a-fA-F]{40}`)
	tronPattern   = regexp.MustCompile(`T[1-9A-HJ-NP-Za-km-z]{33}`)
)

type located struct {
	at    int
	value string
}

func wallets(body []byte) []string {
	var found []located
	collect := func(re *regexp.Regexp, alphabet string, value func(string) (string, bool)) {
		scan(body, re, func(m []int) int {
			if free(body, m[0], m[1], alphabet, alphabet) {
				if v, ok := value(string(body[m[0]:m[1]])); ok {
					found = append(found, located{at: m[0], value: v})
				}
			}
			// Why: A candidate starting inside a run of its alphabet touches that run, so the search resumes where the run ends.
			return runEnd(body, m[1], alphabet)
		})
	}
	collect(legacyPattern, base58Alphabet, legacyAddress)
	collect(segwitPattern, bech32Chars, segwitAddress)
	collect(ethPattern, hexDigits, ethAddress)
	collect(tronPattern, base58Alphabet, tronAddress)
	slices.SortStableFunc(found, func(a, b located) int { return cmp.Compare(a.at, b.at) })
	values := make([]string, len(found))
	for i, f := range found {
		values[i] = f.value
	}
	return values
}

// Why: Legacy addresses are Base58 with a truncated double-SHA256 checksum (BIP 173, motivation).
func legacyAddress(s string) (string, bool) {
	_, ok := base58Check(s)
	return "btc:" + s, ok
}

// Why: Version 0 witness addresses are always 42 or 62 characters (BIP 173).
func segwitAddress(s string) (string, bool) {
	return "btc:" + s, len(s) == 42 || len(s) == 62
}

func ethAddress(s string) (string, bool) {
	return "eth:0x" + strings.ToLower(s[2:]), true
}

// Why: A TRON address is the byte 0x41 and 20 bytes, through Base58Check (java-tron documentation, account model).
func tronAddress(s string) (string, bool) {
	decoded, ok := base58Check(s)
	return "tron:" + s, ok && decoded[0] == tronVersion
}

// Does:  Decodes s as exactly 25 bytes of Base58 and reports whether the last four are the double-SHA256 checksum of the first 21.
func base58Check(s string) ([25]byte, bool) {
	var out [25]byte
	for i := range len(s) {
		carry := strings.IndexByte(base58Alphabet, s[i])
		for j := len(out) - 1; j >= 0; j-- {
			carry += 58 * int(out[j])
			out[j] = byte(carry & 0xff)
			carry >>= 8
		}
		if carry != 0 {
			return out, false
		}
	}
	// Why: Each leading '1' encodes one leading zero byte, so the decoded length is 25 only when the counts agree.
	zeros := len(s) - len(strings.TrimLeft(s, "1"))
	lead := 0
	for lead < len(out) && out[lead] == 0 {
		lead++
	}
	if lead != zeros {
		return out, false
	}
	first := sha256.Sum256(out[:21])
	second := sha256.Sum256(first[:])
	return out, bytes.Equal(second[:4], out[21:])
}
