// Does:  Sends one sink's queue in order at its pace, retrying a webhook within the attempt limits.
// Holds: Each sink starts at most one attempt per SendInterval, and an event ends counted exactly once: sent, failed or dropped.

package alert

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
)

type sink interface {
	deliver(ctx context.Context, msg message) outcome
}

type sender struct {
	name     string
	sink     sink
	queue    chan message
	disabled atomic.Bool
	next     time.Time
}

func (d *Dispatcher) serve(ctx, sendCtx context.Context, s *sender) {
	for {
		select {
		case msg := <-s.queue:
			d.deliver(sendCtx, s, msg)
		case <-ctx.Done():
			d.drain(sendCtx, s)
			return
		}
	}
}

func (d *Dispatcher) drain(sendCtx context.Context, s *sender) {
	for sendCtx.Err() == nil {
		select {
		case msg := <-s.queue:
			d.deliver(sendCtx, s, msg)
		default:
			return
		}
	}
}

func (d *Dispatcher) deliver(ctx context.Context, s *sender, msg message) {
	for attempt := 0; ; attempt++ {
		if s.disabled.Load() || !s.pace(ctx) {
			d.countUnsent(attempt)
			return
		}
		out := s.sink.deliver(ctx, msg)
		if out.failure == "" {
			d.sent.Add(1)
			return
		}
		if out.disable {
			s.disabled.Store(true)
			slog.Warn("alert sink disabled for this run", "sink", s.name, "failure", out.failure)
		}
		if !out.retry || out.disable || attempt+1 == Attempts {
			d.failed.Add(1)
			slog.Warn("alert not delivered", "sink", s.name, "event", msg.typ, "failure", out.failure)
			return
		}
		s.next = time.Now().Add(max(RetryWaits[attempt], min(out.retryAfter, MaxRetryAfter)))
	}
}

func (d *Dispatcher) countUnsent(attempts int) {
	if attempts == 0 {
		d.dropped.Add(1)
		return
	}
	d.failed.Add(1)
}

func (s *sender) pace(ctx context.Context) bool {
	if wait := time.Until(s.next); wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			return false
		}
	}
	s.next = time.Now().Add(SendInterval)
	return true
}
