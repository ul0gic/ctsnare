// Does:  Runs one poller per log of the run, each on the source its kind needs, and writes their cursors every 10 s and at stop.
// Holds: Stop returns only after every poller has returned and their cursors were written once more after that.

package poller

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/fetch"
	"github.com/ul0gic/ctsnare/internal/tilelog"
)

// Why: A crash then re-reads at most 10 s of each log, which the domain-keyed upsert absorbs.
const flushInterval = 10 * time.Second

type Store interface {
	domain.HitRecorder
	domain.CursorStore
}

type Manager struct {
	logs   []domain.LogDescriptor
	client *fetch.Client
	store  Store
	s      Settings

	pollers []*Poller
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	flushed chan struct{}
}

func NewManager(logs []domain.LogDescriptor, client *fetch.Client, store Store, s Settings) *Manager {
	return &Manager{logs: logs, client: client, store: store, s: s}
}

func (m *Manager) Start(ctx context.Context, out Outputs) error {
	stored, err := m.store.LoadCursors(ctx)
	if err != nil {
		return fmt.Errorf("loading cursors: %w", err)
	}
	byKey := make(map[string]domain.LogCursor, len(stored))
	for _, c := range stored {
		byKey[c.Key] = c
	}

	ctx, m.cancel = context.WithCancel(ctx)
	for _, desc := range m.logs {
		p := NewPoller(desc, m.source(desc), m.store, m.s, byKey[desc.Key], out)
		m.pollers = append(m.pollers, p)
		m.wg.Go(func() { p.Run(ctx) })
	}
	m.flushed = make(chan struct{})
	go m.flushEvery(ctx)

	slog.Info("started pollers", "count", len(m.pollers))
	return nil
}

func (m *Manager) source(desc domain.LogDescriptor) domain.LogSource {
	if desc.Kind == domain.LogKindStatic {
		return tilelog.NewSource(desc, m.client)
	}
	return newRFC6962Source(desc, m.client, m.s.BatchSize)
}

func (m *Manager) flushEvery(ctx context.Context) {
	defer close(m.flushed)
	ticker := time.NewTicker(flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.save(ctx)
		}
	}
}

// Holds: A poller's cursor is read after its last handled batch, so every hit below its NextIndex was already stored.
func (m *Manager) save(ctx context.Context) {
	now := time.Now().UTC()
	cursors := make([]domain.LogCursor, 0, len(m.pollers))
	for _, p := range m.pollers {
		c := p.Cursor()
		c.UpdatedAt = now
		cursors = append(cursors, c)
	}
	if err := m.store.SaveCursors(ctx, cursors); err != nil {
		slog.Warn("cursors not saved", "error", err)
	}
}

func (m *Manager) Stop(ctx context.Context) {
	if m.cancel == nil {
		return
	}
	m.cancel()
	m.wg.Wait()
	<-m.flushed
	// Why: The caller's context is cancelled by the time it stops the pollers, and the last positions must still be written.
	m.save(context.WithoutCancel(ctx))
	slog.Info("all pollers stopped")
}
