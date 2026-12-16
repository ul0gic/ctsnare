// Does:  Streams observations as one MISP event of domain and ip-dst attributes, each with its note as a comment.
// Holds: No attribute is actionable (to_ids false) and no type and value pair is written twice in one event.

package intel

import (
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

const (
	mispCategory = "Network activity"

	// Why: MISP core format section 2.2.1.4: info should not pass 256 characters or hold a line break.
	mispInfoRunes = 256
)

type mispAttribute struct {
	UUID         string `json:"uuid"`
	Type         string `json:"type"`
	Category     string `json:"category"`
	ToIDs        bool   `json:"to_ids"`
	Distribution string `json:"distribution"`
	Timestamp    string `json:"timestamp"`
	Value        string `json:"value"`
	Comment      string `json:"comment"`
	Deleted      bool   `json:"deleted"`
}

type mispOrg struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

type mispEventFields struct {
	UUID             string  `json:"uuid"`
	Info             string  `json:"info"`
	Date             string  `json:"date"`
	Timestamp        string  `json:"timestamp"`
	Published        bool    `json:"published"`
	PublishTimestamp string  `json:"publish_timestamp"`
	FirstPublication string  `json:"first_publication"`
	Analysis         string  `json:"analysis"`
	ThreatLevelID    string  `json:"threat_level_id"`
	Distribution     string  `json:"distribution"`
	AttributeCount   string  `json:"attribute_count"`
	Orgc             mispOrg `json:"Orgc"`
}

type mispEncoder struct {
	out *jsonStream

	opts Options

	written map[string]struct{}

	names int

	opened bool
}

func newMISP(w io.Writer, o Options) *mispEncoder {
	return &mispEncoder{out: newStream(w), opts: o, written: make(map[string]struct{})}
}

func (e *mispEncoder) Add(o Observation) error {
	addrs, err := accept(o)
	if err != nil {
		return err
	}
	if !e.opened {
		e.opened = true
		if err := e.out.frame(`{"Event":{"Attribute":[`); err != nil {
			return err
		}
	}
	seen := unix(o.LastSeen)
	if e.first("domain", o.Domain) {
		e.names++
		if err := e.attribute("domain", o.Domain, seen, strings.Join(noteLines(o), "; ")); err != nil {
			return err
		}
	}
	comment := "address the name resolved to when probed"
	if !o.LiveCheckedAt.IsZero() {
		comment += " on " + day(o.LiveCheckedAt)
	}
	for _, a := range addrs {
		if !e.first("ip-dst", a.value) {
			continue
		}
		if err := e.attribute("ip-dst", a.value, seen, comment); err != nil {
			return err
		}
	}
	return nil
}

func (e *mispEncoder) attribute(typ, value, timestamp, comment string) error {
	return e.out.element(mispAttribute{
		UUID: uuid.New().String(), Type: typ, Category: mispCategory, ToIDs: false,
		Distribution: "5", Timestamp: timestamp, Value: value, Comment: comment, Deleted: false,
	})
}

func (e *mispEncoder) first(typ, value string) bool {
	key := typ + " " + value
	if _, ok := e.written[key]; ok {
		return false
	}
	e.written[key] = struct{}{}
	return true
}

func (e *mispEncoder) Close(g *Group, skipped int) error {
	if !e.opened {
		return ErrEmpty
	}
	info := "ctsnare observations: " + strconv.Itoa(e.names) + " names"
	if g != nil {
		info = "names issued together: campaign " + strconv.FormatInt(g.CampaignID, 10) + ", " + strconv.Itoa(e.names) + " names"
	}
	info += "; selection: " + e.opts.Selection + "; skipped " + strconv.Itoa(skipped)
	fields := mispEventFields{
		UUID: uuid.New().String(), Info: domainutil.CleanText(info, mispInfoRunes),
		Date: day(e.opts.Now), Timestamp: unix(e.opts.Now),
		Published: false, PublishTimestamp: "0", FirstPublication: "0",
		Analysis: "0", ThreatLevelID: "4", Distribution: "0",
		AttributeCount: strconv.Itoa(e.out.elements),
		Orgc: mispOrg{
			UUID: uuid.NewSHA1(uuid.NameSpaceURL, []byte("ctsnare-org:"+e.opts.Org)).String(),
			Name: e.opts.Org,
		},
	}
	// Why: The event's own fields follow its attributes because info holds counts known only now; object members are unordered (RFC 8259 section 4).
	if err := e.out.frame("],"); err != nil {
		return err
	}
	if err := e.out.members(fields); err != nil {
		return err
	}
	if err := e.out.frame("}"); err != nil {
		return err
	}
	return e.out.flush()
}

func unix(t time.Time) string {
	return strconv.FormatInt(t.Unix(), 10)
}
