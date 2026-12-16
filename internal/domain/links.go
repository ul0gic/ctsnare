// Does:  Defines the fact sink, the held signals of a hit with their names, and the one severity threshold definition.
// Holds: SeverityFor is the only mapping from a score to a severity; scoring and storage both derive severity from it.

package domain

import (
	"context"

	"github.com/ul0gic/ctsnare/internal/link"
)

// Does:  Attaches the facts of many stored hits during watch in one write; it never blocks on a sink and reports a store error itself.
type FactSink func(ctx context.Context, batch []SightedFacts)

// Does:  Pairs a stored hit, as the alerts see it, with the facts to attach to it.
type SightedFacts struct {
	Hit   Hit
	Facts []link.Fact
}

const SignalFirstSeen = "first-seen"

const (
	HighFrom = 8
	MedFrom  = 5
	LowFrom  = 1
)

func SeverityFor(score int) Severity {
	switch {
	case score >= HighFrom:
		return SeverityHigh
	case score >= MedFrom:
		return SeverityMed
	case score >= LowFrom:
		return SeverityLow
	default:
		return ""
	}
}

func (h Hit) HeldPoints() int {
	sum := 0
	for _, p := range h.Held {
		sum += p.Points
	}
	return sum
}
