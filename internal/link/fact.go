// Does:  Defines a fact a hit carries, builds it from a kind and value or from its kind:value text, and derives the key and cert facts.
// Holds: Only these constructors fill a Fact, so every non-zero Fact has a registered kind and a non-empty value of at most MaxValueRunes runes, 64 lower-case hex for a hash kind.

package link

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"
)

const (
	MaxHits       = 5000
	MaxPerHit     = 8
	MaxValueRunes = 200
)

type Kind string

type KindInfo struct {
	Kind     Kind
	Label    string
	Hash     bool
	Announce bool
}

type Fact struct {
	kind  Kind
	value string
}

func Info(k Kind) (KindInfo, bool) {
	for _, info := range Kinds {
		if info.Kind == k {
			return info, true
		}
	}
	return KindInfo{}, false
}

// Does:  Judges the shape of a value for its kind only; whether the text is inert is decided where facts are stored.
func New(kind Kind, value string) (Fact, bool) {
	info, ok := Info(kind)
	if !ok {
		return Fact{}, false
	}
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > MaxValueRunes {
		return Fact{}, false
	}
	if info.Hash && !isSHA256Hex(value) {
		return Fact{}, false
	}
	return Fact{kind: kind, value: value}, true
}

func Parse(s string) (Fact, error) {
	kind, value, found := strings.Cut(s, ":")
	if found {
		if f, ok := New(Kind(kind), value); ok {
			return f, nil
		}
	}
	names := make([]string, len(Kinds))
	for i, info := range Kinds {
		names[i] = string(info.Kind)
	}
	return Fact{}, fmt.Errorf("fact %q: want kind:value with kind one of %s", s, strings.Join(names, ", "))
}

func (f Fact) Kind() Kind {
	return f.kind
}

func (f Fact) Value() string {
	return f.value
}

func (f Fact) String() string {
	if f.kind == "" {
		return ""
	}
	return string(f.kind) + ":" + f.value
}

func KeyFact(spki []byte) Fact {
	sum := sha256.Sum256(spki)
	return Fact{kind: KindKey, value: hex.EncodeToString(sum[:])}
}

func CertFact(rawIssuer []byte, serial *big.Int) Fact {
	h := sha256.New()
	h.Write(rawIssuer)
	// Why: Bytes is the magnitude with no sign byte, so one serial hashes one way however its DER was encoded.
	if serial != nil {
		h.Write(serial.Bytes())
	}
	return Fact{kind: KindCert, value: hex.EncodeToString(h.Sum(nil))}
}

func isSHA256Hex(s string) bool {
	if len(s) != 2*sha256.Size {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
