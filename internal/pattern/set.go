// Does:  Holds the armed patterns in memory, indexed by suffix and run classes, and names the ones a registrable domain fits.
// Holds: Match reads one immutable index that Replace swaps in whole, so a match sees the old set or the new one, never a mix.

package pattern

import (
	"cmp"
	"slices"
	"strconv"
	"sync/atomic"

	"github.com/ul0gic/ctsnare/internal/link"
)

type Set struct {
	current atomic.Pointer[index]
}

// Does:  Maps a suffix, then a run-class sequence, to the armed patterns holding that pair, lowest id first.
type index map[string]map[string][]entry

type entry struct {
	id        int64
	fact      link.Fact
	templates []Template
}

func NewSet(armed []Record) *Set {
	s := &Set{}
	s.Replace(armed)
	return s
}

func (s *Set) Replace(armed []Record) {
	s.current.Store(build(armed))
}

func (s *Set) Match(baseDomain string) []link.Fact {
	label, suffix, ok := subject(baseDomain)
	if !ok {
		return nil
	}
	var classBuf [64]byte
	var lengthBuf [64]int
	classes, lengths, ok := appendRuns(classBuf[:0], lengthBuf[:0], label)
	if !ok {
		return nil
	}
	var facts []link.Fact
	for _, e := range (*s.current.Load())[suffix][string(classes)] {
		if !e.fits(lengths) {
			continue
		}
		facts = append(facts, e.fact)
		if len(facts) == link.MaxPerHit {
			break
		}
	}
	return facts
}

func (e entry) fits(lengths []int) bool {
	for _, t := range e.templates {
		if t.fits(lengths) {
			return true
		}
	}
	return false
}

// Holds: A record that is not armed, or whose id is already indexed, adds nothing, so a pattern sits once in a bucket.
func build(records []Record) *index {
	armed := slices.DeleteFunc(slices.Clone(records), func(r Record) bool { return r.Status != StatusArmed })
	slices.SortStableFunc(armed, func(a, b Record) int { return cmp.Compare(a.ID, b.ID) })
	armed = slices.CompactFunc(armed, func(a, b Record) bool { return a.ID == b.ID })
	idx := make(index)
	for _, r := range armed {
		idx.add(r)
	}
	return &idx
}

// Does:  Indexes one armed record under each pair of its suffixes and run-class sequences, after every lower id.
func (idx index) add(r Record) {
	f, ok := link.New(link.KindPattern, strconv.FormatInt(r.ID, 10))
	// Why: New refuses only an unregistered kind or an empty or overlong value, and a decimal id of a registered kind is neither.
	if !ok {
		return
	}
	byClasses := make(map[string][]Template)
	for _, t := range r.Spec.Templates {
		byClasses[t.Classes] = append(byClasses[t.Classes], t)
	}
	for _, suffix := range slices.Compact(slices.Sorted(slices.Values(r.Spec.Suffixes))) {
		if idx[suffix] == nil {
			idx[suffix] = make(map[string][]entry)
		}
		for classes, templates := range byClasses {
			idx[suffix][classes] = append(idx[suffix][classes], entry{id: r.ID, fact: f, templates: templates})
		}
	}
}
