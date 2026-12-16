// Does:  Shares one first-seen set among a run's pollers: observes each name's registrable domain and reports the set's failure.
// Holds: The failure line is written at most once per run, whichever poller first reads the failed state.

package poller

import (
	"fmt"
	"os"
	"sync/atomic"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
	"github.com/ul0gic/ctsnare/internal/firstseen"
)

type FirstSeen struct {
	set      *firstseen.Set
	opts     firstseen.Options
	points   int
	reported atomic.Bool
}

func NewFirstSeen(set *firstseen.Set, o firstseen.Options, points int) *FirstSeen {
	return &FirstSeen{set: set, opts: o, points: points}
}

// Does:  Records the name's registrable domain and gives the held signal a scoring name earns, nil when the set does not answer first.
func (f *FirstSeen) observe(name string, now time.Time) []domain.SignalPoint {
	if f == nil || !f.set.Observe(domainutil.BaseDomain(name), now) {
		return nil
	}
	return []domain.SignalPoint{{Signal: domain.SignalFirstSeen, Points: f.points}}
}

func (f *FirstSeen) reportFailure(now time.Time) {
	if f == nil {
		return
	}
	status := f.set.Status(now)
	if status.Failure == "" || !f.reported.CompareAndSwap(false, true) {
		return
	}
	fmt.Fprintln(os.Stderr, "warning: "+firstseen.Notice(status, f.opts))
}
