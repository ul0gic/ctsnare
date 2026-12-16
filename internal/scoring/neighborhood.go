// Does:  Judges whether the newest hits carrying one network or nameserver fact make a bad neighbourhood.
// Holds: A registrable domain is high only through a sighting score, never through a held neighbourhood raise, and the judged hit's own domain is never counted.

package scoring

import "github.com/ul0gic/ctsnare/internal/domain"

const (
	NeighborhoodSignal  = "bad-neighborhood"
	NeighborhoodSample  = 500
	NeighborhoodMinHigh = 20
)

// Does:  Reports a sample bad when at least NeighborhoodMinHigh of its registrable domains are high and those are at least half of them.
func NeighborhoodBad(sample []domain.ScoreRef, ownBaseDomain string) bool {
	high := make(map[string]bool, len(sample))
	for _, ref := range sample {
		if ref.BaseDomain == ownBaseDomain {
			continue
		}
		raised := 0
		for _, h := range ref.Held {
			if h.Signal == NeighborhoodSignal {
				raised += h.Points
			}
		}
		high[ref.BaseDomain] = high[ref.BaseDomain] || ref.Score-raised >= domain.HighFrom
	}
	count := 0
	for _, h := range high {
		if h {
			count++
		}
	}
	return count >= NeighborhoodMinHigh && 2*count >= len(high)
}
