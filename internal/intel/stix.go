// Does:  Streams observations as one STIX 2.1 bundle of observed data, cyber-observables, notes and one grouping.
// Holds: A cyber-observable's id depends only on its type and value, and no id is written twice in one bundle.

package intel

import (
	"io"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// Why: STIX 2.1 section 2.9 names this namespace for cyber-observable ids; it keeps one value's id stable across this tool's exports.
var stixNamespace = uuid.MustParse("00abedb4-aa42-466c-9c01-fed23315a9b7")

var idNameEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

const (
	stixVersion = "2.1"

	// Why: STIX 2.1 section 3.2 requires created and modified to millisecond precision, in UTC with a Z (section 2.16.1).
	stixTime = "2006-01-02T15:04:05.000Z"
)

type stixSCO struct {
	Type           string   `json:"type"`
	SpecVersion    string   `json:"spec_version"`
	ID             string   `json:"id"`
	Value          string   `json:"value"`
	ResolvesToRefs []string `json:"resolves_to_refs,omitempty"`
}

type stixObservedData struct {
	Type           string   `json:"type"`
	SpecVersion    string   `json:"spec_version"`
	ID             string   `json:"id"`
	Created        string   `json:"created"`
	Modified       string   `json:"modified"`
	FirstObserved  string   `json:"first_observed"`
	LastObserved   string   `json:"last_observed"`
	NumberObserved int      `json:"number_observed"`
	ObjectRefs     []string `json:"object_refs"`
}

type stixNote struct {
	Type        string   `json:"type"`
	SpecVersion string   `json:"spec_version"`
	ID          string   `json:"id"`
	Created     string   `json:"created"`
	Modified    string   `json:"modified"`
	Content     string   `json:"content"`
	ObjectRefs  []string `json:"object_refs"`
}

type stixGrouping struct {
	Type        string   `json:"type"`
	SpecVersion string   `json:"spec_version"`
	ID          string   `json:"id"`
	Created     string   `json:"created"`
	Modified    string   `json:"modified"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Context     string   `json:"context"`
	ObjectRefs  []string `json:"object_refs"`
}

type stixEncoder struct {
	out *jsonStream

	opts Options

	created string

	written map[string]struct{}

	observed []string

	names int

	opened bool
}

func newSTIX(w io.Writer, o Options) *stixEncoder {
	return &stixEncoder{
		out:     newStream(w),
		opts:    o,
		created: o.Now.UTC().Format(stixTime),
		written: make(map[string]struct{}),
	}
}

func (e *stixEncoder) Add(o Observation) error {
	addrs, err := accept(o)
	if err != nil {
		return err
	}
	if err := e.open(); err != nil {
		return err
	}
	nameID := scoID("domain-name", o.Domain)
	refs := make([]string, 0, 1+len(addrs))
	refs = append(refs, nameID)
	for _, a := range addrs {
		refs = append(refs, scoID(addrType(a), a.value))
	}
	if e.first(nameID) {
		e.names++
		if err := e.out.element(stixSCO{Type: "domain-name", SpecVersion: stixVersion, ID: nameID, Value: o.Domain, ResolvesToRefs: refs[1:]}); err != nil {
			return err
		}
	}
	for i, a := range addrs {
		if !e.first(refs[1+i]) {
			continue
		}
		if err := e.out.element(stixSCO{Type: addrType(a), SpecVersion: stixVersion, ID: refs[1+i], Value: a.value}); err != nil {
			return err
		}
	}
	return e.observe(o, refs)
}

func (e *stixEncoder) observe(o Observation, refs []string) error {
	last := o.LastSeen
	// Why: STIX 2.1 section 4.14.1 requires last_observed to be no earlier than first_observed.
	if last.Before(o.FirstSeen) {
		last = o.FirstSeen
	}
	obsID := "observed-data--" + uuid.New().String()
	e.observed = append(e.observed, obsID)
	if err := e.out.element(stixObservedData{
		Type: "observed-data", SpecVersion: stixVersion, ID: obsID,
		Created: e.created, Modified: e.created,
		FirstObserved: o.FirstSeen.UTC().Format(stixTime), LastObserved: last.UTC().Format(stixTime),
		NumberObserved: 1, ObjectRefs: refs,
	}); err != nil {
		return err
	}
	return e.out.element(stixNote{
		Type: "note", SpecVersion: stixVersion, ID: "note--" + uuid.New().String(),
		Created: e.created, Modified: e.created,
		Content: strings.Join(noteLines(o), "\n"), ObjectRefs: []string{obsID},
	})
}

func (e *stixEncoder) open() error {
	if e.opened {
		return nil
	}
	e.opened = true
	if err := e.out.frame(`{"type":"bundle","id":`); err != nil {
		return err
	}
	if err := e.out.value("bundle--" + uuid.New().String()); err != nil {
		return err
	}
	return e.out.frame(`,"objects":[`)
}

func (e *stixEncoder) first(id string) bool {
	if _, ok := e.written[id]; ok {
		return false
	}
	e.written[id] = struct{}{}
	return true
}

func (e *stixEncoder) Close(g *Group, skipped int) error {
	if len(e.observed) == 0 {
		return ErrEmpty
	}
	name := "ctsnare selection"
	if g != nil {
		name = "names issued together"
	}
	desc := "selection: " + e.opts.Selection + "; " + strconv.Itoa(e.names) + " names; " +
		strconv.Itoa(skipped) + " stored names skipped as not hostnames; a page may hold more values of a kind than are kept"
	if err := e.out.element(stixGrouping{
		Type: "grouping", SpecVersion: stixVersion, ID: "grouping--" + uuid.New().String(),
		Created: e.created, Modified: e.created,
		Name: name, Description: desc, Context: "unspecified", ObjectRefs: e.observed,
	}); err != nil {
		return err
	}
	if err := e.out.frame("]}"); err != nil {
		return err
	}
	return e.out.flush()
}

func addrType(a address) string {
	if a.v4 {
		return "ipv4-addr"
	}
	return "ipv6-addr"
}

// Does:  Builds the deterministic id over the canonical JSON of the one id-contributing property, value (STIX 2.1 section 2.9).
func scoID(typ, value string) string {
	name := `{"value":"` + idNameEscaper.Replace(value) + `"}`
	return typ + "--" + uuid.NewSHA1(stixNamespace, []byte(name)).String()
}
