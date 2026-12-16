// Does:  Filters events, queues each for every configured sink, and runs one paced sender per sink until shutdown and a bounded drain.
// Holds: Notify never blocks: an event a sink cannot take now is dropped and counted, and a flood of hit events never fills the places kept for campaign events.

package alert

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/fetch"
)

const (
	QueueSize      = 100
	HitQueueShare  = 80
	SendInterval   = time.Second
	MaxRetryAfter  = 30 * time.Second
	RequestTimeout = 15 * time.Second
	HookTimeout    = 10 * time.Second
	HookWaitDelay  = 2 * time.Second
	DrainTimeout   = 5 * time.Second
)

var RetryWaits = [...]time.Duration{2 * time.Second, 8 * time.Second}

const Attempts = len(RetryWaits) + 1

type Stats struct {
	Sent    int64
	Failed  int64
	Dropped int64
}

type SinkResult struct {
	Name    string
	Failure string
}

var severityRank = map[domain.Severity]int{
	domain.SeverityLow:  1,
	domain.SeverityMed:  2,
	domain.SeverityHigh: 3,
}

type Dispatcher struct {
	senders []*sender
	events  []string
	minRank int
	source  string
	test    message

	mu     sync.Mutex
	closed bool

	sent    atomic.Int64
	failed  atomic.Int64
	dropped atomic.Int64
}

func New(cfg config.AlertsConfig, version string) (*Dispatcher, error) {
	source := fetch.UserAgent(version, "")
	d := &Dispatcher{
		events:  cfg.Events,
		minRank: severityRank[domain.Severity(cfg.MinSeverity)],
		source:  source,
	}
	client := newWebhookClient()
	for _, w := range cfg.Webhooks {
		sink, err := newWebhook(w, client, source)
		if err != nil {
			return nil, err
		}
		d.senders = append(d.senders, &sender{name: w.Name, sink: sink, queue: make(chan message, QueueSize)})
	}
	for _, c := range cfg.Commands {
		d.senders = append(d.senders, &sender{name: c.Name, sink: &hook{argv: c.Argv}, queue: make(chan message, QueueSize)})
	}
	test, err := encode(domain.Event{ID: newEventID(), Type: domain.EventTest, Time: time.Now()}, source)
	if err != nil {
		return nil, err
	}
	d.test = test
	return d, nil
}

func (d *Dispatcher) Enabled() bool {
	return len(d.senders) > 0
}

func (d *Dispatcher) Notify(ev domain.Event) {
	if !d.wants(ev) {
		return
	}
	ev.ID = newEventID()
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	msg, err := encode(ev, d.source)
	if err != nil {
		d.dropped.Add(int64(len(d.senders)))
		slog.Warn("alert event not encoded", "event", ev.Type)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, s := range d.senders {
		if !d.offer(s, msg) {
			d.dropped.Add(1)
		}
	}
}

func (d *Dispatcher) wants(ev domain.Event) bool {
	if len(d.events) > 0 && !slices.Contains(d.events, string(ev.Type)) {
		return false
	}
	return ev.Type != domain.EventHitNew || (ev.Hit != nil && severityRank[ev.Hit.Severity] >= d.minRank)
}

// Holds: The channel send never blocks, because only offer sends, under d.mu, and only below the channel's capacity.
func (d *Dispatcher) offer(s *sender, msg message) bool {
	limit := QueueSize
	// Why: Nothing bounds how many facts return at once, so link_return waits in the hits' share and never takes a kept place.
	if msg.typ == domain.EventHitNew || msg.typ == domain.EventLinkReturn {
		limit = HitQueueShare
	}
	if d.closed || s.disabled.Load() || len(s.queue) >= limit {
		return false
	}
	s.queue <- msg
	return true
}

func (d *Dispatcher) Run(ctx context.Context) error {
	sendCtx, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	var wg sync.WaitGroup
	for _, s := range d.senders {
		wg.Go(func() { d.serve(ctx, sendCtx, s) })
	}
	<-ctx.Done()
	drain := time.AfterFunc(DrainTimeout, stop)
	defer drain.Stop()
	wg.Wait()

	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	for _, s := range d.senders {
		d.dropped.Add(int64(len(s.queue)))
	}
	return ctx.Err()
}

func (d *Dispatcher) Stats() Stats {
	return Stats{Sent: d.sent.Load(), Failed: d.failed.Load(), Dropped: d.dropped.Load()}
}

func (d *Dispatcher) SendTest(ctx context.Context) []SinkResult {
	results := make([]SinkResult, 0, len(d.senders))
	for _, s := range d.senders {
		results = append(results, SinkResult{Name: s.name, Failure: s.sink.deliver(ctx, d.test).failure})
	}
	return results
}
