// Does:  Stores and loads each CT log's read position, one row per log key.
// Holds: SaveCursors writes every cursor it is given or none of them.

package storage

import (
	"context"
	"fmt"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

func (d *DB) LoadCursors(ctx context.Context) ([]domain.LogCursor, error) {
	const query = `SELECT log_key, name, kind, next_index, tree_size, skipped, status, updated_at
		FROM log_cursors ORDER BY log_key`

	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("querying log cursors: %w", err)
	}
	defer rows.Close()

	var cursors []domain.LogCursor
	for rows.Next() {
		var c domain.LogCursor
		var kind, updatedAt string
		if err := rows.Scan(&c.Key, &c.Name, &kind, &c.NextIndex, &c.TreeSize, &c.Skipped, &c.Status, &updatedAt); err != nil {
			return nil, fmt.Errorf("scanning log cursor: %w", err)
		}
		c.Name = domainutil.CleanText(c.Name, domain.MaxTextRunes)
		c.Kind = domain.LogKind(kind)
		c.UpdatedAt = parseTimestamp(updatedAt)
		cursors = append(cursors, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating log cursors: %w", err)
	}
	return cursors, nil
}

func (d *DB) SaveCursors(ctx context.Context, cursors []domain.LogCursor) error {
	if len(cursors) == 0 {
		return nil
	}

	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning cursor transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op

	const query = `
		INSERT INTO log_cursors (log_key, name, kind, next_index, tree_size, skipped, status, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(log_key) DO UPDATE SET
			name = excluded.name,
			kind = excluded.kind,
			next_index = excluded.next_index,
			tree_size = excluded.tree_size,
			skipped = excluded.skipped,
			status = excluded.status,
			updated_at = excluded.updated_at`

	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return fmt.Errorf("preparing cursor upsert: %w", err)
	}
	defer stmt.Close() //nolint:errcheck // closing prepared statement in deferred cleanup

	for _, c := range cursors {
		_, err := stmt.ExecContext(ctx, c.Key, c.Name, string(c.Kind), c.NextIndex, c.TreeSize, c.Skipped, c.Status,
			c.UpdatedAt.UTC().Format(timestampFormat))
		if err != nil {
			return fmt.Errorf("saving cursor %s: %w", c.Key, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing cursors: %w", err)
	}
	return nil
}
