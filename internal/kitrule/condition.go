// Does:  Parses a rule's condition (or, and, not, parentheses, property names, 1 of and all of a glob or them) and evaluates it.
// Holds: A parsed condition names only properties the rule defines, and a quantifier always covers at least one of them.

package kitrule

type condOp int

const (
	opProp condOp = iota
	opAnd
	opOr
	opNot
	opAny
	opAll
)

type cond struct {
	op   condOp
	kids []*cond
	// Does:  The property indexes an opProp, opAny or opAll node reads.
	props []int
}

// Does:  Evaluates the condition, asking prop for each property it reaches; and and or stop at the first deciding operand.
func (c *cond) eval(prop func(int) bool) bool {
	switch c.op {
	case opProp:
		return prop(c.props[0])
	case opNot:
		return !c.kids[0].eval(prop)
	}
	every := c.op == opAnd || c.op == opAll
	for i := range len(c.kids) + len(c.props) {
		if c.operand(i, prop) != every {
			return !every
		}
	}
	return every
}

// Does:  Evaluates operand i of an and, or, 1 of or all of node, which holds either kids or props, never both.
func (c *cond) operand(i int, prop func(int) bool) bool {
	if len(c.kids) > 0 {
		return c.kids[i].eval(prop)
	}
	return prop(c.props[i])
}

type condParser struct {
	toks  []string
	pos   int
	names []string
}

// Does:  Parses text against the rule's property names; false for any token, name or shape outside the grammar.
func parseCondition(text string, names []string) (*cond, bool) {
	toks, ok := tokenize(text)
	if !ok || len(toks) == 0 {
		return nil, false
	}
	p := &condParser{toks: toks, names: names}
	c, ok := p.or()
	if !ok || p.pos != len(p.toks) {
		return nil, false
	}
	return c, true
}

func tokenize(text string) ([]string, bool) {
	var toks []string
	for i := 0; i < len(text); {
		n := tokenLen(text[i:])
		if n == 0 {
			return nil, false
		}
		if !isSpace(text[i]) {
			toks = append(toks, text[i:i+n])
		}
		i += n
	}
	return toks, true
}

// Does:  The length of the token or space that starts s; 0 when s starts with a byte outside the grammar.
func tokenLen(s string) int {
	switch {
	case isSpace(s[0]) || s[0] == '(' || s[0] == ')':
		return 1
	case isWordByte(s[0]):
		n := 1
		for n < len(s) && isWordByte(s[n]) {
			n++
		}
		return n
	}
	return 0
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func isWordByte(b byte) bool {
	return isNameByte(b) || b == '*'
}

func (p *condParser) peek() string {
	if p.pos < len(p.toks) {
		return p.toks[p.pos]
	}
	return ""
}

func (p *condParser) or() (*cond, bool) {
	return p.chain("or", opOr, p.and)
}

func (p *condParser) and() (*cond, bool) {
	return p.chain("and", opAnd, p.not)
}

// Does:  Parses operands joined by word into one node of op, or the single operand when word does not follow it.
func (p *condParser) chain(word string, op condOp, operand func() (*cond, bool)) (*cond, bool) {
	first, ok := operand()
	if !ok {
		return nil, false
	}
	kids := []*cond{first}
	for p.peek() == word {
		p.pos++
		k, ok := operand()
		if !ok {
			return nil, false
		}
		kids = append(kids, k)
	}
	if len(kids) == 1 {
		return first, true
	}
	return &cond{op: op, kids: kids}, true
}

func (p *condParser) not() (*cond, bool) {
	if p.peek() != "not" {
		return p.primary()
	}
	p.pos++
	k, ok := p.not()
	if !ok {
		return nil, false
	}
	return &cond{op: opNot, kids: []*cond{k}}, true
}

func (p *condParser) primary() (*cond, bool) {
	tok := p.peek()
	p.pos++
	switch {
	case tok == "(":
		c, ok := p.or()
		if !ok || p.peek() != ")" {
			return nil, false
		}
		p.pos++
		return c, true
	case (tok == "1" || tok == "all") && p.peek() == "of":
		p.pos++
		return p.quantifier(tok)
	}
	for i, n := range p.names {
		if n == tok {
			return &cond{op: opProp, props: []int{i}}, true
		}
	}
	return nil, false
}

// Does:  Parses the target of `1 of` or `all of`: them, or a glob in which * matches any run of name characters.
func (p *condParser) quantifier(q string) (*cond, bool) {
	target := p.peek()
	p.pos++
	if target == "" || target == "(" || target == ")" {
		return nil, false
	}
	var props []int
	for i, n := range p.names {
		if target == "them" || globMatch(target, n) {
			props = append(props, i)
		}
	}
	// Why: all of an empty selection would hold on every page, so a glob that names no property is refused.
	if len(props) == 0 {
		return nil, false
	}
	op := opAny
	if q == "all" {
		op = opAll
	}
	return &cond{op: op, props: props}, true
}

// Does:  Matches name against a glob of name characters and *, where * matches any run, the empty run included.
// Holds: Time is at most the product of the two lengths, however many stars the glob holds.
func globMatch(glob, name string) bool {
	g, n := 0, 0
	star, from := -1, 0
	for n < len(name) {
		switch {
		case g < len(glob) && glob[g] == '*':
			star, from = g, n
			g++
		case g < len(glob) && glob[g] == name[n]:
			g++
			n++
		case star >= 0:
			from++
			g, n = star+1, from
		default:
			return false
		}
	}
	for g < len(glob) && glob[g] == '*' {
		g++
	}
	return g == len(glob)
}
