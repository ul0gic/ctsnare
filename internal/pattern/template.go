// Does:  Learns a naming pattern from a campaign's registrable domains and tests whether one registrable domain fits it.
// Holds: Equal sets of names in any order learn equal specs: suffixes and templates are sorted and each range is order-free.

package pattern

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"
)

var (
	ErrTooFew    = errors.New("too few names to learn a pattern")
	ErrTooVaried = errors.New("too many templates to learn a pattern")
)

type Template struct {
	Classes string `json:"classes"`
	Min     []int  `json:"min"`
	Max     []int  `json:"max"`
}

// Why: A stored spec, templates included, is read back by later versions, so its JSON keys never follow a field rename.
type Spec struct {
	Suffixes  []string   `json:"suffixes"`
	Templates []Template `json:"templates"`
}

func Learn(baseDomains []string) (Spec, error) {
	spec, _, err := learn(baseDomains)
	return spec, err
}

// Does:  Learns the spec and counts the distinct names it was learned from; a name with no run sequence is left out of both.
func learn(baseDomains []string) (Spec, int, error) {
	seen := make(map[string]bool, len(baseDomains))
	suffixes := make(map[string]bool)
	templates := make(map[string]*Template)
	var classes []byte
	var lengths []int
	trained := 0
	for _, name := range baseDomains {
		if seen[name] {
			continue
		}
		seen[name] = true
		label, suffix, ok := subject(name)
		if !ok {
			continue
		}
		classes, lengths, ok = appendRuns(classes[:0], lengths[:0], label)
		if !ok {
			continue
		}
		trained++
		suffixes[suffix] = true
		t, found := templates[string(classes)]
		if !found {
			templates[string(classes)] = &Template{Classes: string(classes), Min: slices.Clone(lengths), Max: slices.Clone(lengths)}
			continue
		}
		for i, n := range lengths {
			t.Min[i] = min(t.Min[i], n)
			t.Max[i] = max(t.Max[i], n)
		}
	}
	if trained < MinNames {
		return Spec{}, trained, ErrTooFew
	}
	if len(templates) > MaxTemplates {
		return Spec{}, trained, ErrTooVaried
	}
	spec := Spec{Suffixes: slices.Sorted(maps.Keys(suffixes)), Templates: make([]Template, 0, len(templates))}
	for _, t := range templates {
		spec.Templates = append(spec.Templates, *t)
	}
	slices.SortFunc(spec.Templates, func(a, b Template) int { return cmp.Compare(a.Classes, b.Classes) })
	return spec, trained, nil
}

func (s Spec) Match(baseDomain string) bool {
	label, suffix, ok := subject(baseDomain)
	if !ok || !slices.Contains(s.Suffixes, suffix) {
		return false
	}
	var classBuf [64]byte
	var lengthBuf [64]int
	classes, lengths, ok := appendRuns(classBuf[:0], lengthBuf[:0], label)
	if !ok {
		return false
	}
	for _, t := range s.Templates {
		if t.Classes == string(classes) && t.fits(lengths) {
			return true
		}
	}
	return false
}

// Does:  Tells whether each run length lies in its range, for runs whose classes already equal the template's.
func (t Template) fits(lengths []int) bool {
	// Why: A spec read back from storage is data, so a template whose ranges disagree with its classes fits nothing.
	if len(t.Min) != len(lengths) || len(t.Max) != len(lengths) {
		return false
	}
	for i, n := range lengths {
		if n < t.Min[i] || n > t.Max[i] {
			return false
		}
	}
	return true
}

// Does:  Splits a registrable domain into its first label and the rest; false when either part is empty.
func subject(baseDomain string) (label, suffix string, ok bool) {
	label, suffix, found := strings.Cut(baseDomain, ".")
	return label, suffix, found && label != "" && suffix != ""
}

// Does:  Appends one class byte and one byte length per run of the label; false when a byte is not a-z, 0-9 or a hyphen.
func appendRuns(classes []byte, lengths []int, label string) ([]byte, []int, bool) {
	for i := range len(label) {
		var class byte
		switch c := label[i]; {
		case c >= 'a' && c <= 'z':
			class = 'a'
		case c >= '0' && c <= '9':
			class = 'd'
		case c == '-':
			class = 'h'
		default:
			return classes, lengths, false
		}
		if len(classes) > 0 && classes[len(classes)-1] == class {
			lengths[len(lengths)-1]++
			continue
		}
		classes = append(classes, class)
		lengths = append(lengths, 1)
	}
	return classes, lengths, true
}
