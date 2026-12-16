// Does:  Builds the fields of one response and matches the loaded rules against them.
// Holds: Each value reads at most its field's first MatchWork / Values() bytes, each pattern its first RegexWork / Insts() bytes, so one page and one set give the same titles on every host.

package kitrule

import (
	"bytes"
	"strings"

	"golang.org/x/net/html"
)

type Fields struct {
	Hostname string
	HTML     string
	Titles   []string
	JS       []string
	CSS      []string
}

func FieldsOf(hostname string, body []byte) Fields {
	f := Fields{Hostname: hostname, HTML: string(body)}
	z := html.NewTokenizer(bytes.NewReader(body))
	open := ""
	for {
		tt := z.Next()
		// Why: The tokenizer returns the text of a title, script or style element as the one token after its start tag.
		if open != "" && tt == html.TextToken {
			f.add(open, string(z.Text()))
		}
		open = ""
		switch tt {
		case html.ErrorToken:
			return f
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "title", "script", "style":
				open = string(name)
			}
		}
	}
}

func (f *Fields) add(element, text string) {
	switch element {
	case "title":
		f.Titles = append(f.Titles, strings.TrimSpace(text))
	case "script":
		f.JS = append(f.JS, text)
	default:
		f.CSS = append(f.CSS, text)
	}
}

// Does:  The two cuts of every field: lower-cased for comparisons, as served for patterns.
type view struct {
	lits [fieldCount][]string
	res  [fieldCount][]string
	// Does:  The comparison cut as one string, each element between two sep bytes; empty when an element holds sep.
	joined [fieldCount]string
}

// Why: One search over a field's joined elements costs a byte each, where a call per element cost seconds on 65,536 one-byte titles.
const sep = "\x00"

func (s *Set) Match(f Fields) []string {
	if len(s.rules) == 0 {
		return nil
	}
	v := s.cutFields(f)
	var titles []string
	for i := range s.rules {
		r := &s.rules[i]
		if len(titles) == MaxMatches {
			break
		}
		if !containsString(titles, r.rule.Title) && r.holds(&v) {
			titles = append(titles, r.rule.Title)
		}
	}
	return titles
}

func containsString(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

func (s *Set) cutFields(f Fields) view {
	elems := [fieldCount][]string{
		fieldHostname: {f.Hostname},
		fieldHTML:     {f.HTML},
		fieldTitle:    f.Titles,
		fieldJS:       f.JS,
		fieldCSS:      f.CSS,
	}
	var v view
	for i, e := range elems {
		if s.values > 0 {
			v.lits[i] = cut(e, MatchWork/s.values, true)
			v.joined[i] = join(v.lits[i])
		}
		if s.insts > 0 {
			v.res[i] = cut(e, RegexWork/s.insts, false)
		}
	}
	return v
}

// Does:  Keeps the elements in order until budget bytes are taken, the last one shortened to fit.
func cut(elems []string, budget int, lower bool) []string {
	out := make([]string, 0, len(elems))
	for _, e := range elems {
		if budget == 0 {
			break
		}
		if len(e) > budget {
			e = e[:budget]
		}
		budget -= len(e)
		if lower {
			e = asciiLower(e)
		}
		out = append(out, e)
	}
	return out
}

// Does:  Joins elements as sep, element, sep, element, sep; empty when there are none or one holds sep.
func join(elems []string) string {
	if len(elems) == 0 {
		return ""
	}
	for _, e := range elems {
		if strings.Contains(e, sep) {
			return ""
		}
	}
	return sep + strings.Join(elems, sep) + sep
}

// Does:  Evaluates the rule's condition, judging each property at most once.
func (c *compiled) holds(v *view) bool {
	var state [MaxValuesPerRule]int8
	return c.cond.eval(func(i int) bool {
		if state[i] == 0 {
			state[i] = -1
			if c.props[i].holds(v) {
				state[i] = 1
			}
		}
		return state[i] == 1
	})
}

func (p *property) holds(v *view) bool {
	for i := range p.tests {
		if !p.tests[i].holds(v) {
			return false
		}
	}
	return true
}

// Does:  Without all, true when some value matches some element; with all, when every value matches some element.
func (t *test) holds(v *view) bool {
	n := len(t.lits)
	if t.mod == modRe {
		n = len(t.res)
	}
	for i := range n {
		if t.valueMatches(v, i) != t.all {
			return !t.all
		}
	}
	return t.all
}

func (t *test) valueMatches(v *view, i int) bool {
	if t.mod == modRe {
		for _, e := range v.res[t.field] {
			if t.res[i].MatchString(e) {
				return true
			}
		}
		return false
	}
	val := t.lits[i]
	if j := v.joined[t.field]; j != "" && !strings.Contains(val, sep) {
		return strings.Contains(j, t.needles[i])
	}
	for _, e := range v.lits[t.field] {
		if compare(t.mod, e, val) {
			return true
		}
	}
	return false
}

// Does:  The text whose presence in a joined field means val compares true with some element under mod, when val holds no sep.
func needle(mod modifier, val string) string {
	switch mod {
	case modContains:
		return val
	case modStartsWith:
		return sep + val
	case modEndsWith:
		return val + sep
	default:
		return sep + val + sep
	}
}

func compare(mod modifier, elem, val string) bool {
	switch mod {
	case modContains:
		return strings.Contains(elem, val)
	case modStartsWith:
		return strings.HasPrefix(elem, val)
	case modEndsWith:
		return strings.HasSuffix(elem, val)
	default:
		return elem == val
	}
}
