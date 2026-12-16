// Does:  Drafts an IOK rule from the strings every page of a cluster holds and no comparison page holds.
// Holds: A candidate for which anatomy.Unshareable is true is never written, and the same input always gives the same bytes.

package kitrule

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/ul0gic/ctsnare/internal/anatomy"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

var (
	ErrTooFewPages   = errors.New("at least two pages are needed")
	ErrNothingShared = errors.New("the pages share no string the comparison pages lack")
)

const (
	minCandidate = 8
	maxCandidate = 100
	draftValues  = 5
)

type draftRule struct {
	Title       string         `yaml:"title"`
	Description string         `yaml:"description"`
	Detection   draftDetection `yaml:"detection"`
	Tags        []string       `yaml:"tags,flow"`
}

type draftDetection struct {
	Shared    map[string][]string `yaml:"shared"`
	Condition string              `yaml:"condition"`
}

func Draft(title string, members [][]byte, others [][]byte, exclude []string, now time.Time) ([]byte, error) {
	if len(members) < 2 {
		return nil, ErrTooFewPages
	}
	cands, keys := candidates(members[0])
	alive := sharedOnly(keys, members[1:], others)
	var kept []string
	for i, ok := range alive {
		if ok && !holdsAny(keys[i], exclude) && !anatomy.Unshareable([]byte(cands[i])) {
			kept = append(kept, cands[i])
		}
	}
	if len(kept) == 0 {
		return nil, ErrNothingShared
	}
	slices.SortFunc(kept, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b))
	})
	kept = kept[:min(len(kept), draftValues)]
	out, err := yaml.Marshal(draftRule{
		Title:       domainutil.CleanText(title, maxTextRunes),
		Description: fmt.Sprintf("drafted by ctsnare from %d pages on %s; review it before use", len(members), now.UTC().Format(time.DateOnly)),
		Detection: draftDetection{
			Shared:    map[string][]string{"html|contains|all": kept},
			Condition: "shared",
		},
		Tags: []string{"kit", "draft"},
	})
	if err != nil {
		return nil, fmt.Errorf("draft: %w", err)
	}
	return out, nil
}

// Does:  Splits page into runs between separators and keeps each run of 8 to 100 printable ASCII bytes once, ignoring ASCII case.
func candidates(page []byte) (cands, keys []string) {
	seen := map[string]bool{}
	start := 0
	for i := 0; i <= len(page); i++ {
		if i < len(page) && !isSeparator(page[i]) {
			continue
		}
		run := page[start:i]
		start = i + 1
		if len(run) < minCandidate || len(run) > maxCandidate || !printable(run) {
			continue
		}
		key := asciiLower(string(run))
		if !seen[key] {
			seen[key] = true
			cands = append(cands, string(run))
			keys = append(keys, key)
		}
	}
	return cands, keys
}

func isSeparator(b byte) bool {
	switch b {
	case '"', '\'', '<', '>', '=', ' ', '\t', '\r', '\n':
		return true
	}
	return false
}

func printable(run []byte) bool {
	for _, b := range run {
		if b < ' ' || b > '~' {
			return false
		}
	}
	return true
}

func holdsAny(key string, exclude []string) bool {
	for _, e := range exclude {
		// Why: An empty entry is part of every string and would exclude every candidate.
		if e != "" && strings.Contains(key, asciiLower(e)) {
			return true
		}
	}
	return false
}

// Does:  Marks which keys every member holds and no other page holds, ignoring ASCII case.
func sharedOnly(keys []string, members, others [][]byte) []bool {
	alive := make([]bool, len(keys))
	if len(keys) == 0 {
		return alive
	}
	for i := range alive {
		alive[i] = true
	}
	m := newMatcher(keys)
	left := len(keys)
	for _, p := range members {
		m.scan(p)
		left = keep(alive, left, func(i int) bool { return m.seen(i) })
	}
	for _, p := range others {
		if left == 0 {
			break
		}
		m.scan(p)
		left = keep(alive, left, func(i int) bool { return !m.seen(i) })
	}
	return alive
}

// Does:  Clears every alive entry for which ok is false and returns how many stay alive.
func keep(alive []bool, left int, ok func(int) bool) int {
	for i := range alive {
		if alive[i] && !ok(i) {
			alive[i] = false
			left--
		}
	}
	return left
}
