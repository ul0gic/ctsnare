// Does:  Finds which of many lower-case strings a page holds, ignoring ASCII case, in one pass over the page (Aho-Corasick).
// Holds: A scan's work is linear in the page plus the trie, however many strings there are or how they overlap.

package kitrule

type edge struct {
	node int
	b    byte
}

// Does:  A trie of the keys with failure links; stamp and hit record the latest scan that reached a node or found a key.
type matcher struct {
	root   [256]int
	next   map[edge]int
	fail   []int
	word   []int
	stamp  []int
	hit    []int
	scanID int
}

// Does:  Builds the trie of keys, which must be distinct, lower-case and at most maxCandidate bytes long.
func newMatcher(keys []string) *matcher {
	m := &matcher{next: map[edge]int{}, fail: []int{0}, word: []int{-1}}
	parent, via := []int{0}, []byte{0}
	var byDepth [maxCandidate + 1][]int
	for i, k := range keys {
		s := 0
		for j := range len(k) {
			t := m.child(s, k[j])
			if t == 0 {
				t = len(m.fail)
				m.fail = append(m.fail, 0)
				m.word = append(m.word, -1)
				parent, via = append(parent, s), append(via, k[j])
				byDepth[j+1] = append(byDepth[j+1], t)
				m.setChild(s, k[j], t)
			}
			s = t
		}
		m.word[s] = i
	}
	// Why: A node's failure link is a shorter node, so links are set in order of depth.
	for d := 2; d <= maxCandidate; d++ {
		for _, v := range byDepth[d] {
			m.fail[v] = m.longestSuffix(m.fail[parent[v]], via[v])
		}
	}
	m.stamp = make([]int, len(m.fail))
	m.hit = make([]int, len(keys))
	return m
}

// Does:  Follows failure links from f until a node has a child on b; that child, or the root when none has.
func (m *matcher) longestSuffix(f int, b byte) int {
	for {
		if t := m.child(f, b); t != 0 {
			return t
		}
		if f == 0 {
			return 0
		}
		f = m.fail[f]
	}
}

func (m *matcher) child(s int, b byte) int {
	if s == 0 {
		return m.root[b]
	}
	return m.next[edge{s, b}]
}

func (m *matcher) setChild(s int, b byte, t int) {
	if s == 0 {
		m.root[b] = t
		return
	}
	m.next[edge{s, b}] = t
}

// Does:  Scans one page; afterwards seen reports the keys it holds.
func (m *matcher) scan(page []byte) {
	m.scanID++
	id := m.scanID
	s := 0
	for _, c := range page {
		s = m.longestSuffix(s, lowerByte(c))
		// Why: A node stamped in this scan already had its whole failure chain stamped, so the walk stops there.
		for t := s; t != 0 && m.stamp[t] != id; t = m.fail[t] {
			m.stamp[t] = id
			if w := m.word[t]; w >= 0 {
				m.hit[w] = id
			}
		}
	}
}

func (m *matcher) seen(key int) bool {
	return m.hit[key] == m.scanID
}
