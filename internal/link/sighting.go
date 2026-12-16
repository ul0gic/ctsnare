// Does:  Defines what storage takes and reports about facts and the rule that decides when a fact has returned after a quiet period.
// Holds: Returned reads only its arguments, so the same sighting, parameters and time always give the same answer.

package link

import (
	"context"
	"time"
)

// Does:  Names the stored hit a set of facts is attached to.
type FactSet struct {
	Domain string
	Facts  []Fact
}

type Sighting struct {
	Fact      Fact
	PriorHits int
	PriorLast time.Time
}

type Count struct {
	Fact      Fact
	Hits      int
	FirstSeen time.Time
	LastSeen  time.Time
}

type Params struct {
	Quiet  time.Duration
	Ignore []Fact
}

type Store interface {
	// Does:  Writes every set in one transaction and returns each set's new sightings at the set's index.
	AddFacts(ctx context.Context, sets []FactSet, at time.Time) ([][]Sighting, error)
	HitFacts(ctx context.Context, domainName string) ([]Count, error)
	TopFacts(ctx context.Context, kind Kind, minHits int, limit int) ([]Count, error)
}

func NewParams(quiet time.Duration, ignore []string) (Params, error) {
	facts := make([]Fact, 0, len(ignore))
	for _, s := range ignore {
		f, err := Parse(s)
		if err != nil {
			return Params{}, err
		}
		facts = append(facts, f)
	}
	return Params{Quiet: quiet, Ignore: facts}, nil
}

// Holds: A common fact, whose PriorHits is MaxHits, never returns, so nothing printed as common is announced.
func Returned(s Sighting, p Params, now time.Time) bool {
	info, ok := Info(s.Fact.kind)
	if !ok || !info.Announce {
		return false
	}
	if s.PriorHits < 1 || s.PriorHits >= MaxHits {
		return false
	}
	for _, f := range p.Ignore {
		if f == s.Fact {
			return false
		}
	}
	return now.Sub(s.PriorLast) >= p.Quiet
}
