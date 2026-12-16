// Does:  Defines what an export reads (observations, a campaign, options) and picks the STIX or MISP encoder that writes it.
// Holds: An encoder writes nothing for a refused observation, and nothing at all until it accepts one.

package intel

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"time"

	"github.com/ul0gic/ctsnare/internal/domainutil"
)

const (
	DefaultLimit = 10000

	MaxLimit = 50000
)

var ErrUnknownFormat = errors.New("unknown format")

// Why: STIX 2.1 section 2.12 forbids an empty list where a property is required, and a MISP document holds at least one attribute (MISP core format section 2.3).
var ErrEmpty = errors.New("nothing to export")

var ErrNotExportable = errors.New("name is not an exportable hostname")

type Fact struct {
	Kind string

	Value string
}

type Observation struct {
	Domain string

	FirstSeen time.Time

	LastSeen time.Time

	Score int

	Severity string

	Signals []string

	Issuer string

	IssuerCN string

	CTLog string

	CertNotBefore time.Time

	Probed bool

	IsLive bool

	LiveCheckedAt time.Time

	LastLiveAt time.Time

	ResolvedIPs []string

	PageTitle string

	CloakReasons []string

	CloakCheckedAt time.Time

	Facts []Fact
}

type Group struct {
	CampaignID int64

	Issuer string

	Suffix string

	Shape string

	Names int
}

type Options struct {
	Org string

	Now time.Time

	Selection string
}

type Encoder interface {
	Add(o Observation) error

	Close(g *Group, skipped int) error
}

func New(format string, w io.Writer, o Options) (Encoder, error) {
	switch format {
	case "stix":
		return newSTIX(w, o), nil
	case "misp":
		return newMISP(w, o), nil
	}
	return nil, ErrUnknownFormat
}

// Does:  Writes one JSON document piece by piece: constant framing, and every value through encoding/json.
type jsonStream struct {
	w *bufio.Writer

	elements int
}

func newStream(w io.Writer) *jsonStream {
	return &jsonStream{w: bufio.NewWriter(w)}
}

func (s *jsonStream) frame(p string) error {
	_, err := s.w.WriteString(p)
	return err
}

func (s *jsonStream) value(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.w.Write(b)
	return err
}

// Does:  Writes a struct's members and closing brace into an object whose opening brace and earlier members are already written.
func (s *jsonStream) members(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.w.Write(b[1:])
	return err
}

func (s *jsonStream) element(v any) error {
	if s.elements > 0 {
		if err := s.frame(","); err != nil {
			return err
		}
	}
	s.elements++
	return s.value(v)
}

func (s *jsonStream) flush() error {
	return s.w.Flush()
}

type address struct {
	v4 bool

	value string
}

// Does:  Refuses a name that cannot be written, then returns the hit's distinct addresses, or none unless a probe found the name live.
func accept(o Observation) ([]address, error) {
	if _, ok := domainutil.NormalizeHostname(o.Domain); !ok {
		return nil, ErrNotExportable
	}
	// Why: A name of digits and dots would share its id with an address object, and STIX 2.1 section 2.9 forbids one UUID across two types.
	if _, err := netip.ParseAddr(o.Domain); err == nil {
		return nil, ErrNotExportable
	}
	if !o.IsLive {
		return nil, nil
	}
	addrs := make([]address, 0, len(o.ResolvedIPs))
	seen := make(map[string]struct{}, len(o.ResolvedIPs))
	for _, s := range o.ResolvedIPs {
		a, err := netip.ParseAddr(s)
		if err != nil {
			return nil, err
		}
		a = a.Unmap().WithZone("")
		v := a.String()
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		addrs = append(addrs, address{v4: a.Is4(), value: v})
	}
	return addrs, nil
}
