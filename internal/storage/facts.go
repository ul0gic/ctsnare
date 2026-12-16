// Does:  Writes and reads the facts hits carry: sightings of many hits in one transaction with their prior count, per-hit and top counts, samples, batches and replacement.
// Holds: A stored fact value is always inert text, and a count reads at most link.MaxHits other rows of one fact before it calls the fact common.

package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
	"github.com/ul0gic/ctsnare/internal/link"
)

var _ link.Store = (*DB)(nil)

var ErrKindAnnounces = errors.New("kind announces returns, so only AddFacts writes it")

// Why: An export batches its fact reads, and 1,000 names keep one bound list well inside SQLite's limits.
const maxFactsOfHits = 1000

// Does:  Reports whether a fact may be stored: a non-zero fact whose value CleanText would leave unchanged.
func storableFact(f link.Fact) bool {
	return f.Kind() != "" && domainutil.CleanText(f.Value(), link.MaxValueRunes) == f.Value()
}

func hitRef(ctx context.Context, q querier, domainName string) (id int64, baseDomain string, err error) {
	err = q.QueryRowContext(ctx, `SELECT id, base_domain FROM hits WHERE domain = ?`, domainName).Scan(&id, &baseDomain)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", domain.ErrNotFound
	}
	if err != nil {
		return 0, "", fmt.Errorf("reading hit %s: %w", domainName, err)
	}
	return id, baseDomain, nil
}

func (d *DB) AddFacts(ctx context.Context, sets []link.FactSet, at time.Time) ([][]link.Sighting, error) {
	kept := make([][]link.Fact, len(sets))
	total := 0
	for i, s := range sets {
		kept[i] = storableFacts(s.Facts)
		total += len(kept[i])
	}
	sightings := make([][]link.Sighting, len(sets))
	if total == 0 {
		return sightings, nil
	}
	err := immediate(ctx, d.db, func(conn *sql.Conn) error {
		for i, s := range sets {
			var err error
			if sightings[i], err = addHitFacts(ctx, conn, s.Domain, kept[i], at.Unix()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return sightings, nil
}

func storableFacts(facts []link.Fact) []link.Fact {
	var kept []link.Fact
	for _, f := range facts {
		if storableFact(f) {
			kept = append(kept, f)
		}
	}
	return kept
}

func addHitFacts(ctx context.Context, q querier, domainName string, facts []link.Fact, at int64) ([]link.Sighting, error) {
	if len(facts) == 0 {
		return nil, nil
	}
	id, base, err := hitRef(ctx, q, domainName)
	// Why: A hit deleted since it was stored has nothing to attach to, and must not cost the other hits of the batch their facts.
	if errors.Is(err, domain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return addFacts(ctx, q, id, base, facts, at)
}

func addFacts(ctx context.Context, q querier, id int64, base string, facts []link.Fact, at int64) ([]link.Sighting, error) {
	var sightings []link.Sighting
	for _, f := range facts {
		res, err := q.ExecContext(ctx,
			`INSERT INTO hit_facts (kind, value, hit_id, seen_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			string(f.Kind()), f.Value(), id, at)
		if err != nil {
			return nil, fmt.Errorf("writing fact %s: %w", f.Kind(), err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, fmt.Errorf("writing fact %s: %w", f.Kind(), err)
		}
		if n == 0 {
			continue
		}
		s := link.Sighting{Fact: f}
		if info, ok := link.Info(f.Kind()); ok && info.Announce {
			if s, err = priorSighting(ctx, q, f, id, base); err != nil {
				return nil, err
			}
		}
		if err := capKind(ctx, q, id, f.Kind()); err != nil {
			return nil, err
		}
		sightings = append(sightings, s)
	}
	return sightings, nil
}

// Does:  Counts the other hits carrying a fact from the primary key alone, and reads their registrable domains only below link.MaxHits.
func priorSighting(ctx context.Context, q querier, f link.Fact, id int64, base string) (link.Sighting, error) {
	s := link.Sighting{Fact: f}
	var others int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT 1 FROM hit_facts
		WHERE kind = ? AND value = ? AND hit_id != ? LIMIT ?)`,
		string(f.Kind()), f.Value(), id, link.MaxHits).Scan(&others)
	if err != nil {
		return s, fmt.Errorf("counting fact %s: %w", f.Kind(), err)
	}
	if others >= link.MaxHits {
		s.PriorHits = link.MaxHits
		return s, nil
	}
	var last sql.NullInt64
	err = q.QueryRowContext(ctx, `SELECT COUNT(*), MAX(f.seen_at) FROM hit_facts f JOIN hits h ON h.id = f.hit_id
		WHERE f.kind = ? AND f.value = ? AND f.hit_id != ? AND h.base_domain != ?`,
		string(f.Kind()), f.Value(), id, base).Scan(&s.PriorHits, &last)
	if err != nil {
		return s, fmt.Errorf("reading prior hits of fact %s: %w", f.Kind(), err)
	}
	if last.Valid {
		s.PriorLast = time.Unix(last.Int64, 0).UTC()
	}
	return s, nil
}

// Does:  Deletes the hit's oldest values of a kind past link.MaxPerHit.
func capKind(ctx context.Context, q querier, id int64, kind link.Kind) error {
	_, err := q.ExecContext(ctx, `DELETE FROM hit_facts WHERE hit_id = ?1 AND kind = ?2 AND value IN (
		SELECT value FROM hit_facts WHERE hit_id = ?1 AND kind = ?2 ORDER BY seen_at DESC, value DESC LIMIT -1 OFFSET ?3)`,
		id, string(kind), link.MaxPerHit)
	if err != nil {
		return fmt.Errorf("capping facts of kind %s: %w", kind, err)
	}
	return nil
}

func (d *DB) HitFacts(ctx context.Context, domainName string) ([]link.Count, error) {
	id, _, err := hitRef(ctx, d.db, domainName)
	if err != nil {
		return nil, err
	}
	rows, err := d.db.QueryContext(ctx, `SELECT kind, value FROM hit_facts WHERE hit_id = ? ORDER BY kind, value`, id)
	if err != nil {
		return nil, fmt.Errorf("reading facts of %s: %w", domainName, err)
	}
	facts, err := scanFacts(rows)
	if err != nil {
		return nil, err
	}
	counts := make([]link.Count, 0, len(facts))
	for _, f := range facts {
		c := link.Count{Fact: f}
		var first, last sql.NullInt64
		err := d.db.QueryRowContext(ctx, `SELECT COUNT(*), MIN(seen_at), MAX(seen_at) FROM (
			SELECT seen_at FROM hit_facts WHERE kind = ? AND value = ? LIMIT ?)`,
			string(f.Kind()), f.Value(), link.MaxHits+1).Scan(&c.Hits, &first, &last)
		if err != nil {
			return nil, fmt.Errorf("counting fact %s: %w", f.Kind(), err)
		}
		c.FirstSeen, c.LastSeen = unixTime(first), unixTime(last)
		counts = append(counts, c)
	}
	return counts, nil
}

// Does:  Reads kind and value rows into facts, leaving out a stored row the link model would not build.
func scanFacts(rows *sql.Rows) ([]link.Fact, error) {
	defer rows.Close()
	var facts []link.Fact
	for rows.Next() {
		var kind, value string
		if err := rows.Scan(&kind, &value); err != nil {
			return nil, fmt.Errorf("scanning fact: %w", err)
		}
		if f, ok := link.New(link.Kind(kind), value); ok && storableFact(f) {
			facts = append(facts, f)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating facts: %w", err)
	}
	return facts, nil
}

func unixTime(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.Unix(v.Int64, 0).UTC()
}

func (d *DB) TopFacts(ctx context.Context, kind link.Kind, minHits int, limit int) ([]link.Count, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT value, COUNT(*) AS n, MIN(seen_at), MAX(seen_at) FROM hit_facts
		WHERE kind = ? GROUP BY value HAVING n >= ? ORDER BY n DESC, value LIMIT ?`,
		string(kind), minHits, limit)
	if err != nil {
		return nil, fmt.Errorf("reading top facts of kind %s: %w", kind, err)
	}
	defer rows.Close()
	var counts []link.Count
	for rows.Next() {
		var value string
		var c link.Count
		var first, last sql.NullInt64
		if err := rows.Scan(&value, &c.Hits, &first, &last); err != nil {
			return nil, fmt.Errorf("scanning top fact: %w", err)
		}
		f, ok := link.New(kind, value)
		if !ok || !storableFact(f) {
			continue
		}
		c.Fact = f
		c.FirstSeen, c.LastSeen = unixTime(first), unixTime(last)
		counts = append(counts, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating top facts: %w", err)
	}
	return counts, nil
}

func (d *DB) FactSample(ctx context.Context, fact link.Fact, excludeDomain string, limit int) ([]domain.ScoreRef, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT h.score, h.held_signals, h.base_domain FROM hit_facts f
		JOIN hits h ON h.id = f.hit_id
		WHERE f.kind = ? AND f.value = ? AND h.domain != ? ORDER BY f.hit_id DESC LIMIT ?`,
		string(fact.Kind()), fact.Value(), excludeDomain, limit)
	if err != nil {
		return nil, fmt.Errorf("sampling fact %s: %w", fact.Kind(), err)
	}
	defer rows.Close()
	var refs []domain.ScoreRef
	for rows.Next() {
		var r domain.ScoreRef
		var heldJSON string
		if err := rows.Scan(&r.Score, &heldJSON, &r.BaseDomain); err != nil {
			return nil, fmt.Errorf("scanning fact sample: %w", err)
		}
		if err := json.Unmarshal([]byte(heldJSON), &r.Held); err != nil {
			return nil, fmt.Errorf("unmarshaling held signals: %w", err)
		}
		for i := range r.Held {
			r.Held[i].Detail = domainutil.CleanText(r.Held[i].Detail, domain.MaxTextRunes)
		}
		r.BaseDomain = domainutil.CleanText(r.BaseDomain, domain.MaxNameRunes)
		refs = append(refs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating fact sample: %w", err)
	}
	return refs, nil
}

func (d *DB) FactsOfHits(ctx context.Context, domainNames []string) (map[string][]link.Fact, error) {
	if len(domainNames) > maxFactsOfHits {
		return nil, fmt.Errorf("facts of %d hits asked, at most %d at once", len(domainNames), maxFactsOfHits)
	}
	names, err := json.Marshal(domainNames)
	if err != nil {
		return nil, fmt.Errorf("marshaling names: %w", err)
	}
	rows, err := d.db.QueryContext(ctx, `SELECT h.domain, f.kind, f.value FROM hits h
		JOIN hit_facts f INDEXED BY idx_hit_facts_hit ON f.hit_id = h.id
		WHERE h.domain IN (SELECT value FROM json_each(?)) ORDER BY h.id, f.kind, f.value`, string(names))
	if err != nil {
		return nil, fmt.Errorf("reading facts of hits: %w", err)
	}
	defer rows.Close()
	out := make(map[string][]link.Fact)
	for rows.Next() {
		var name, kind, value string
		if err := rows.Scan(&name, &kind, &value); err != nil {
			return nil, fmt.Errorf("scanning fact of hit: %w", err)
		}
		if f, ok := link.New(link.Kind(kind), value); ok && storableFact(f) {
			out[name] = append(out[name], f)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating facts of hits: %w", err)
	}
	return out, nil
}

func (d *DB) ReplaceFacts(ctx context.Context, domainName string, kind link.Kind, facts []link.Fact, at time.Time) error {
	if info, ok := link.Info(kind); !ok || info.Announce {
		return ErrKindAnnounces
	}
	values := replacementValues(kind, facts)
	valuesJSON, err := json.Marshal(values)
	if err != nil {
		return fmt.Errorf("marshaling facts: %w", err)
	}
	return immediate(ctx, d.db, func(conn *sql.Conn) error {
		id, _, err := hitRef(ctx, conn, domainName)
		if err != nil {
			return err
		}
		if _, err = conn.ExecContext(ctx, `DELETE FROM hit_facts WHERE hit_id = ? AND kind = ?
			AND value NOT IN (SELECT value FROM json_each(?))`, id, string(kind), string(valuesJSON)); err != nil {
			return fmt.Errorf("replacing facts of kind %s: %w", kind, err)
		}
		for _, v := range values {
			if _, err = conn.ExecContext(ctx,
				`INSERT INTO hit_facts (kind, value, hit_id, seen_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
				string(kind), v, id, at.Unix()); err != nil {
				return fmt.Errorf("writing fact %s: %w", kind, err)
			}
		}
		return nil
	})
}

// Does:  Returns the distinct storable values of one kind in the given order, at most link.MaxPerHit of them.
func replacementValues(kind link.Kind, facts []link.Fact) []string {
	values := make([]string, 0, link.MaxPerHit)
	for _, f := range facts {
		if len(values) == link.MaxPerHit {
			break
		}
		if f.Kind() == kind && storableFact(f) && !slices.Contains(values, f.Value()) {
			values = append(values, f.Value())
		}
	}
	return values
}
