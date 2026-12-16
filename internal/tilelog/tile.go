// Does:  Builds a data tile's path and frames the tile's entries into unparsed certificates, as C2SP static-ct-api lays them out.
// Holds: Every length prefix is checked against the bytes left before it is used, and a tile frames to exactly its width or fails.

package tilelog

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
)

const (
	x509Entry    = 0
	precertEntry = 1
)

// Why: A tile index is written as 3-digit groups, every group but the last prefixed with x (C2SP static-ct-api).
func tilePath(index, width int64) string {
	path := fmt.Sprintf("%03d", index%1000)
	for index >= 1000 {
		index /= 1000
		path = fmt.Sprintf("x%03d/", index%1000) + path
	}
	if width < domain.TileWidth {
		path += ".p/" + strconv.FormatInt(width, 10)
	}
	return "tile/data/" + path
}

func frameTile(data []byte, first, width int64) ([]domain.RawCert, error) {
	certs := make([]domain.RawCert, 0, width)
	r := tileReader{rest: data}
	for i := range width {
		at := len(data) - len(r.rest)
		der, loggedAt, ok := r.entry()
		if !ok {
			return nil, fmt.Errorf("%w at byte %d", domain.ErrMalformedEntries, at)
		}
		// Why: An entry whose certificate is over the cap is left out; the tile around it still frames.
		if len(der) > domain.MaxCertDERBytes {
			continue
		}
		certs = append(certs, domain.RawCert{Index: first + i, DER: der, LoggedAt: loggedAt})
	}
	if len(r.rest) > 0 {
		return nil, fmt.Errorf("%w at byte %d", domain.ErrMalformedEntries, len(data)-len(r.rest))
	}
	return certs, nil
}

type tileReader struct {
	rest  []byte
	short bool
}

// Holds: Once a read runs past the end, short stays set and every later read returns nothing.
func (r *tileReader) take(n int) []byte {
	if r.short || n > len(r.rest) {
		r.short = true
		return nil
	}
	b := r.rest[:n:n]
	r.rest = r.rest[n:]
	return b
}

func (r *tileReader) opaque(prefixBytes int) []byte {
	n := 0
	for _, c := range r.take(prefixBytes) {
		n = n<<8 | int(c)
	}
	return r.take(n)
}

// Does:  Reads one TileLeaf and returns its certificate: an x509 entry's certificate or a precert's pre_certificate, never its TBS.
func (r *tileReader) entry() (der []byte, loggedAt time.Time, ok bool) {
	head := r.take(10)
	if r.short {
		return nil, time.Time{}, false
	}
	// Why: A TileLeaf is RFC 6962's TimestampedEntry, then a precert's pre_certificate, then chain fingerprints (C2SP static-ct-api).
	switch binary.BigEndian.Uint16(head[8:]) {
	case x509Entry:
		der = r.opaque(3)
		r.opaque(2)
	case precertEntry:
		r.take(32)
		r.opaque(3)
		r.opaque(2)
		der = r.opaque(3)
	default:
		return nil, time.Time{}, false
	}
	r.opaque(2)
	if r.short {
		return nil, time.Time{}, false
	}
	hi, lo := int64(binary.BigEndian.Uint32(head[:4])), int64(binary.BigEndian.Uint32(head[4:8]))
	// Why: 1<<32 ms is 4294967 s plus 296 ms, so the two halves give the exact time of any 64-bit millisecond count.
	return der, time.Unix(hi*4294967, (hi*296+lo)*int64(time.Millisecond)).UTC(), true
}
