// Does:  Holds the network table in memory and answers which network an address sits on.
// Holds: A Table is never changed after Parse returns it, and it keeps no range whose network number is 0.

package netmap

import (
	"cmp"
	"encoding/binary"
	"errors"
	"net/netip"
	"slices"
	"time"
)

const (
	SourceURL            = "https://iptoasn.com/data/ip2asn-combined.tsv.gz"
	FileName             = "ip2asn-combined.tsv.gz"
	MaxTableBytes        = 32 << 20
	MaxTableDecodedBytes = 256 << 20
	MinTableRows         = 100000
	StaleAfter           = 720 * time.Hour
)

var (
	ErrNotInstalled = errors.New("no network table installed")
	ErrUnsafeFile   = errors.New("a link, or writable by group or others")
	ErrTooLarge     = errors.New("too large")
	ErrMalformed    = errors.New("malformed")
	ErrTooFewRows   = errors.New("too few rows")
)

type Network struct {
	Number uint32
	Name   string
}

type uint128 struct {
	hi, lo uint64
}

// Does:  Per family, the routed ranges in ascending order as parallel arrays, so a lookup is one binary search over starts.
type Table struct {
	v4Starts  []uint32
	v4Ends    []uint32
	v4Numbers []uint32
	v6Starts  []uint128
	v6Ends    []uint128
	v6Numbers []uint32
	names     map[uint32]string
	rows      int
	dated     time.Time
}

func (t *Table) Rows() int {
	return t.rows
}

func (t *Table) Dated() time.Time {
	return t.dated
}

func (t *Table) Lookup(addr netip.Addr) (Network, bool) {
	addr = addr.Unmap()
	var number uint32
	var ok bool
	switch {
	case addr.Is4():
		number, ok = find(t.v4Starts, t.v4Ends, t.v4Numbers, v4Key(addr), cmp.Compare[uint32])
	case addr.Is6():
		number, ok = find(t.v6Starts, t.v6Ends, t.v6Numbers, v6Key(addr), compare128)
	}
	if !ok {
		return Network{}, false
	}
	return Network{Number: number, Name: t.names[number]}, true
}

func find[K any](starts, ends []K, numbers []uint32, key K, compare func(a, b K) int) (uint32, bool) {
	i, found := slices.BinarySearchFunc(starts, key, compare)
	if !found {
		i--
	}
	if i < 0 || compare(key, ends[i]) > 0 {
		return 0, false
	}
	return numbers[i], true
}

func v4Key(addr netip.Addr) uint32 {
	b := addr.As4()
	return binary.BigEndian.Uint32(b[:])
}

func v6Key(addr netip.Addr) uint128 {
	b := addr.As16()
	return uint128{hi: binary.BigEndian.Uint64(b[:8]), lo: binary.BigEndian.Uint64(b[8:])}
}

func compare128(a, b uint128) int {
	if c := cmp.Compare(a.hi, b.hi); c != 0 {
		return c
	}
	return cmp.Compare(a.lo, b.lo)
}

// Does:  A refusal whose text is what a command prints after its own prefix, while errors.Is still finds its sentinel.
type refusal struct {
	text string
	kind error
}

func (e refusal) Error() string {
	return e.text
}

func (e refusal) Unwrap() error {
	return e.kind
}
