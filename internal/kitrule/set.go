// Does:  Declares the kit-rule limits, the loaded rule set and the report of the files a load did not use.
// Holds: A Set is never changed after Load returns it, and its values and pattern instructions stay within MaxSetValues and MaxSetInsts.

package kitrule

import (
	"regexp"
	"slices"
)

const (
	MaxRuleFileBytes = 64 << 10
	// Why: About seven times the 266 rule files of the public IOK set.
	MaxRules         = 2000
	MaxValuesPerRule = 64
	MaxPatternBytes  = 1024
	// Why: Unbounded, 32,600 nested parentheses took up to 210 ms and 65 MB to parse; 1,024 bytes bound terms and depth together.
	MaxConditionBytes = 1024
	// Why: Equal to the most values of one kind a hit keeps, so every title a page yields can be stored.
	MaxMatches = 8
	// Why: About seven times the 612 values of the public IOK set.
	MaxSetValues = 4096
	// Why: Ten times [a-z]{1000}, 111 bytes of pattern, took 10.9 s on 64 KiB with Go 1.27.4, so a pattern is bounded by its program.
	MaxPatternInsts = 256
	MaxSetInsts     = 512
	// Why: Substring search measured about 0.5 GiB a second on adversarial text with Go 1.27.5, so 64 MiB is about an eighth of a second.
	MatchWork = 64 << 20
	// Why: At the measured 16.6 ns per byte per instruction, three body-sized fields cost about 105 ms.
	RegexWork = 2 << 20
)

const (
	reasonUnreadable   = "unreadable"
	reasonTooLarge     = "too large"
	reasonNeedsHeaders = "needs headers"
	reasonNotRule      = "not a rule"
	reasonNeedsBrowser = "needs a browser"
	reasonUnknownField = "unknown field"
	reasonUnknownMod   = "unknown modifier"
	reasonTooManyVals  = "too many values"
	reasonBadPattern   = "bad pattern"
	reasonBadCondition = "bad condition"
	reasonRuleLimit    = "over the rule limit"
	reasonSetTooLarge  = "set too large"
)

type Rule struct {
	Title string
	File  string
	Tags  []string
}

type Skip struct {
	File   string
	Reason string
}

type LoadReport struct {
	Loaded  int
	Skipped []Skip
}

type Set struct {
	rules  []compiled
	values int
	insts  int
}

type compiled struct {
	rule  Rule
	props []property
	cond  *cond
	// Does:  Counts every value of the rule, patterns included, against MaxSetValues.
	allValues int
	litValues int
	insts     int
}

// Does:  One property of a rule's detection: every test must hold for the property to hold.
type property struct {
	tests []test
}

type test struct {
	field fieldID
	mod   modifier
	all   bool
	// Does:  The values of a comparison, lower-cased in ASCII; empty for a pattern test.
	lits []string
	// Does:  For each value, what a search of the joined field looks for (needle).
	needles []string
	res     []*regexp.Regexp
}

type fieldID int

const (
	fieldHostname fieldID = iota
	fieldHTML
	fieldTitle
	fieldJS
	fieldCSS
	fieldCount
)

type modifier int

const (
	modEquals modifier = iota
	modContains
	modStartsWith
	modEndsWith
	modRe
)

func (s *Set) Len() int {
	return len(s.rules)
}

func (s *Set) Rules() []Rule {
	out := make([]Rule, 0, len(s.rules))
	for _, c := range s.rules {
		r := c.rule
		r.Tags = slices.Clone(r.Tags)
		out = append(out, r)
	}
	return out
}

func (s *Set) Values() int {
	return s.values
}

func (s *Set) Insts() int {
	return s.insts
}
