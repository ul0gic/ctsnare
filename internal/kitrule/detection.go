// Does:  Compiles a rule's detection mapping into properties of field tests, refusing every field, modifier, value or pattern outside the supported subset.
// Holds: Work per rule stops at MaxValuesPerRule values however the YAML aliases repeat them, no condition past MaxConditionBytes is parsed, and no pattern is compiled for matching before its program is counted.

package kitrule

import (
	"regexp"
	"regexp/syntax"
	"strings"

	"go.yaml.in/yaml/v3"
)

var fieldNames = map[string]fieldID{
	"hostname": fieldHostname,
	"html":     fieldHTML,
	"title":    fieldTitle,
	"js":       fieldJS,
	"css":      fieldCSS,
}

var modifierNames = map[string]modifier{
	"contains":   modContains,
	"startswith": modStartsWith,
	"endswith":   modEndsWith,
	"re":         modRe,
}

// Why: A saved page holds the bytes of one response, so a rule on what a browser builds or receives later cannot be judged from it.
var browserFields = map[string]bool{"dom": true, "requests": true, "cookies": true}

// Does:  Returns the skip reason when any field key of the detection names a field a saved page cannot fill, else empty.
func fieldsNeedMore(detection *yaml.Node) string {
	visited := map[*yaml.Node]bool{}
	headers := false
	for i := 0; i+1 < len(detection.Content); i += 2 {
		m := resolve(detection.Content[i+1])
		if m.Kind != yaml.MappingNode || visited[m] {
			continue
		}
		visited[m] = true
		for j := 0; j < len(m.Content); j += 2 {
			field, _, _ := strings.Cut(resolve(m.Content[j]).Value, "|")
			if browserFields[field] {
				return reasonNeedsBrowser
			}
			headers = headers || field == "headers"
		}
	}
	if headers {
		return reasonNeedsHeaders
	}
	return ""
}

// Does:  Compiles every property in document order, then the condition over their names.
func compileDetection(detection *yaml.Node) (compiled, string) {
	var c compiled
	var condNode *yaml.Node
	seen := map[string]bool{}
	var names []string
	for i := 0; i+1 < len(detection.Content); i += 2 {
		key, val := resolve(detection.Content[i]), resolve(detection.Content[i+1])
		if key.Kind != yaml.ScalarNode || seen[key.Value] {
			return compiled{}, reasonNotRule
		}
		seen[key.Value] = true
		if key.Value == "condition" {
			condNode = val
			continue
		}
		if !isName(key.Value) {
			return compiled{}, reasonNotRule
		}
		p, reason := c.compileProperty(val)
		if reason != "" {
			return compiled{}, reason
		}
		names = append(names, key.Value)
		c.props = append(c.props, p)
	}
	cnd, ok := conditionOf(condNode, names)
	if !ok {
		return compiled{}, reasonBadCondition
	}
	c.cond = cnd
	return c, ""
}

func conditionOf(n *yaml.Node, names []string) (*cond, bool) {
	if n == nil || !isText(n) || len(n.Value) > MaxConditionBytes {
		return nil, false
	}
	return parseCondition(n.Value, names)
}

func isName(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if !isNameByte(s[i]) {
			return false
		}
	}
	return true
}

func isNameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_'
}

// Does:  Compiles one property's mapping of field keys, counting its values into c.
func (c *compiled) compileProperty(m *yaml.Node) (property, string) {
	if m.Kind != yaml.MappingNode || len(m.Content) == 0 {
		return property{}, reasonNotRule
	}
	seen := map[string]bool{}
	var p property
	for i := 0; i+1 < len(m.Content); i += 2 {
		key := resolve(m.Content[i])
		if key.Kind != yaml.ScalarNode || seen[key.Value] {
			return property{}, reasonNotRule
		}
		seen[key.Value] = true
		t, reason := parseKey(key.Value)
		if reason != "" {
			return property{}, reason
		}
		if reason := c.compileValues(&t, resolve(m.Content[i+1])); reason != "" {
			return property{}, reason
		}
		p.tests = append(p.tests, t)
	}
	return p, ""
}

// Does:  Reads `field`, `field|modifier` or `field|modifier|all` into a test with no values yet.
func parseKey(key string) (test, string) {
	parts := strings.Split(key, "|")
	field, ok := fieldNames[parts[0]]
	if !ok {
		return test{}, reasonUnknownField
	}
	t := test{field: field, mod: modEquals}
	if len(parts) > 3 || len(parts) == 3 && parts[2] != "all" {
		return test{}, reasonUnknownMod
	}
	if len(parts) >= 2 {
		mod, ok := modifierNames[parts[1]]
		if !ok {
			return test{}, reasonUnknownMod
		}
		t.mod = mod
	}
	t.all = len(parts) == 3
	return t, ""
}

// Does:  Fills t with a string or a list of strings, refusing past MaxValuesPerRule before any value is read.
func (c *compiled) compileValues(t *test, v *yaml.Node) string {
	items := []*yaml.Node{v}
	if v.Kind == yaml.SequenceNode {
		items = v.Content
	}
	if len(items) == 0 {
		return reasonNotRule
	}
	if c.allValues+len(items) > MaxValuesPerRule {
		return reasonTooManyVals
	}
	c.allValues += len(items)
	for _, item := range items {
		item = resolve(item)
		if !isText(item) {
			return reasonNotRule
		}
		if t.mod != modRe {
			lit := asciiLower(item.Value)
			t.lits = append(t.lits, lit)
			t.needles = append(t.needles, needle(t.mod, lit))
			c.litValues++
			continue
		}
		re, insts, ok := compilePattern(item.Value)
		if !ok {
			return reasonBadPattern
		}
		t.res = append(t.res, re)
		c.insts += insts
	}
	return ""
}

// Does:  Counts a pattern's program as regexp builds it (parse, simplify, compile) and compiles it only within MaxPatternInsts.
func compilePattern(p string) (*regexp.Regexp, int, bool) {
	if len(p) > MaxPatternBytes {
		return nil, 0, false
	}
	parsed, err := syntax.Parse(p, syntax.Perl)
	if err != nil {
		return nil, 0, false
	}
	prog, err := syntax.Compile(parsed.Simplify())
	if err != nil || len(prog.Inst) > MaxPatternInsts {
		return nil, 0, false
	}
	re, err := regexp.Compile(p)
	if err != nil {
		return nil, 0, false
	}
	return re, len(prog.Inst), true
}

// Does:  Lower-cases ASCII letters only, so byte offsets and every other byte stay as they were.
func asciiLower(s string) string {
	for i := range len(s) {
		if s[i] >= 'A' && s[i] <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				b[j] = lowerByte(b[j])
			}
			return string(b)
		}
	}
	return s
}

func lowerByte(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + 'a' - 'A'
	}
	return b
}
