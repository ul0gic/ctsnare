// Does:  Pages through stored hits in row-id order and writes rescored values back.
// Holds: UpdateScores writes every update or none, never changes updated_at or a held signal, and stores each score plus its held points.

package storage

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ul0gic/ctsnare/internal/domain"
)

func (d *DB) HitsAfter(ctx context.Context, afterID int64, limit int) (hits []domain.Hit, lastID int64, err error) {
	const query = selectHitSQL + ` WHERE id > ? ORDER BY id LIMIT ?`

	rows, err := d.db.QueryContext(ctx, query, afterID, limit)
	if err != nil {
		return nil, afterID, fmt.Errorf("querying hits after row %d: %w", afterID, err)
	}
	defer rows.Close()

	lastID = afterID
	for rows.Next() {
		hit, id, err := scanHit(rows)
		if err != nil {
			return nil, afterID, err
		}
		hits = append(hits, hit)
		lastID = id
	}
	if err := rows.Err(); err != nil {
		return nil, afterID, fmt.Errorf("iterating hits after row %d: %w", afterID, err)
	}
	return hits, lastID, nil
}

func (d *DB) UpdateScores(ctx context.Context, updates []domain.ScoreUpdate) error {
	if len(updates) == 0 {
		return nil
	}

	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning score transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op

	const query = `UPDATE hits SET score = ?1 + held_points,
		severity = CASE WHEN ?1 + held_points >= ?6 THEN ?7 WHEN ?1 + held_points >= ?8 THEN ?9
			WHEN ?1 + held_points >= ?10 THEN ?11 ELSE '' END,
		keywords = ?2, signals = ?3, category = ?4 WHERE domain = ?5`
	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return fmt.Errorf("preparing score update: %w", err)
	}
	defer stmt.Close() //nolint:errcheck // closing prepared statement in deferred cleanup

	for _, u := range updates {
		keywords, err := json.Marshal(u.Keywords)
		if err != nil {
			return fmt.Errorf("marshaling keywords for %s: %w", u.Domain, err)
		}
		signals, err := json.Marshal(u.Signals)
		if err != nil {
			return fmt.Errorf("marshaling signals for %s: %w", u.Domain, err)
		}
		args := append([]any{u.Score, string(keywords), string(signals), u.Category, u.Domain}, severityArgs()...)
		if _, err := stmt.ExecContext(ctx, args...); err != nil {
			return fmt.Errorf("updating score for %s: %w", u.Domain, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing scores: %w", err)
	}
	return nil
}
