// Does:  Decodes a gzip network table line by line into a Table, checking every row as it is read.
// Holds: Decoding stops one byte past MaxTableDecodedBytes whatever the gzip trailer claims, and a table that fails any check yields no Table.

package netmap

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ul0gic/ctsnare/internal/domainutil"
)

const maxNameRunes = 200

const fieldsPerLine = 5

func Parse(gz []byte) (*Table, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, refusal{text: "not a gzip file", kind: ErrMalformed}
	}
	decoded := &io.LimitedReader{R: zr, N: MaxTableDecodedBytes + 1}
	// Why: A line longer than bufio.MaxScanTokenSize stops the scan with an error, which refuses the table as malformed.
	sc := bufio.NewScanner(decoded)
	p := parser{t: &Table{names: make(map[uint32]string), dated: zr.ModTime.UTC()}}
	line := 0
	for sc.Scan() {
		line++
		if decoded.N == 0 {
			return nil, ErrTooLarge
		}
		if !p.add(sc.Text()) {
			return nil, malformedAt(line)
		}
	}
	if decoded.N == 0 {
		return nil, ErrTooLarge
	}
	// Why: A cut stream or a bad checksum is reported only after its lines were read, so the error must refuse the rows already parsed.
	if sc.Err() != nil {
		return nil, malformedAt(max(line, 1))
	}
	if p.t.rows < MinTableRows {
		return nil, refusal{text: fmt.Sprintf("only %d rows", p.t.rows), kind: ErrTooFewRows}
	}
	return p.t, nil
}

func malformedAt(line int) error {
	return refusal{text: fmt.Sprintf("malformed at line %d", line), kind: ErrMalformed}
}

type parser struct {
	t         *Table
	v4Seen    bool
	v4PrevEnd uint32
	v6Seen    bool
	v6PrevEnd uint128
}

// Does:  Checks one line and keeps it when its network number is not 0; false means the line is malformed.
func (p *parser) add(line string) bool {
	r, ok := parseRow(line)
	if !ok {
		return false
	}
	if r.start.Is4() {
		ok = p.addV4(v4Key(r.start), v4Key(r.end), r.number)
	} else {
		ok = p.addV6(v6Key(r.start), v6Key(r.end), r.number)
	}
	if !ok {
		return false
	}
	p.t.rows++
	if _, named := p.t.names[r.number]; r.number != 0 && !named {
		p.t.names[r.number] = strings.Clone(domainutil.CleanText(r.name, maxNameRunes))
	}
	return true
}

type row struct {
	start, end netip.Addr
	number     uint32
	name       string
}

// Does:  Splits a line into its five fields and parses both addresses, of one family and with no zone, and the network number.
func parseRow(line string) (row, bool) {
	f, ok := splitFields(line)
	if !ok {
		return row{}, false
	}
	start, errStart := netip.ParseAddr(f[0])
	end, errEnd := netip.ParseAddr(f[1])
	number, errNumber := strconv.ParseUint(f[2], 10, 32)
	if errStart != nil || errEnd != nil || errNumber != nil || start.Is4() != end.Is4() || start.Zone() != "" || end.Zone() != "" {
		return row{}, false
	}
	return row{start: start, end: end, number: uint32(number), name: f[4]}, true
}

func splitFields(line string) ([fieldsPerLine]string, bool) {
	var f [fieldsPerLine]string
	rest := line
	for i := range fieldsPerLine - 1 {
		var ok bool
		f[i], rest, ok = strings.Cut(rest, "\t")
		if !ok {
			return f, false
		}
	}
	f[fieldsPerLine-1] = rest
	return f, !strings.Contains(rest, "\t")
}

func (p *parser) addV4(start, end, number uint32) bool {
	if start > end || (p.v4Seen && start <= p.v4PrevEnd) {
		return false
	}
	p.v4Seen, p.v4PrevEnd = true, end
	if number != 0 {
		p.t.v4Starts = append(p.t.v4Starts, start)
		p.t.v4Ends = append(p.t.v4Ends, end)
		p.t.v4Numbers = append(p.t.v4Numbers, number)
	}
	return true
}

func (p *parser) addV6(start, end uint128, number uint32) bool {
	if compare128(start, end) > 0 || (p.v6Seen && compare128(start, p.v6PrevEnd) <= 0) {
		return false
	}
	p.v6Seen, p.v6PrevEnd = true, end
	if number != 0 {
		p.t.v6Starts = append(p.t.v6Starts, start)
		p.t.v6Ends = append(p.t.v6Ends, end)
		p.t.v6Numbers = append(p.t.v6Numbers, number)
	}
	return true
}
