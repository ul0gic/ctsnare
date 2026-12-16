// Does:  Recomputes stored registrable domains one page of hits at a time, by the current rule.
// Holds: A page writes only rows whose stored value differs, touches no other column, and keeps no position between calls.

package storage

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/ul0gic/ctsnare/internal/domainutil"
)

type baseDomainFix struct {
	id   int64
	base string
}

func (d *DB) RecomputeBaseDomains(ctx context.Context, afterID int64, limit int) (changed int, lastID int64, err error) {
	err = immediate(ctx, d.db, func(conn *sql.Conn) error {
		var fixes []baseDomainFix
		fixes, lastID, err = staleBaseDomains(ctx, conn, afterID, limit)
		if err != nil {
			return err
		}
		for _, f := range fixes {
			if _, err = conn.ExecContext(ctx, `UPDATE hits SET base_domain = ? WHERE id = ?`, f.base, f.id); err != nil {
				return fmt.Errorf("writing base domain of row %d: %w", f.id, err)
			}
		}
		changed = len(fixes)
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return changed, lastID, nil
}

// Does:  Reads the next page of hits after a row id and returns the rows whose stored registrable domain differs, with the last id read.
func staleBaseDomains(ctx context.Context, q querier, afterID int64, limit int) ([]baseDomainFix, int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, domain, base_domain FROM hits WHERE id > ? ORDER BY id LIMIT ?`,
		afterID, limit)
	if err != nil {
		return nil, 0, fmt.Errorf("reading hits after row %d: %w", afterID, err)
	}
	defer rows.Close()
	var fixes []baseDomainFix
	var lastID int64
	for rows.Next() {
		var name, stored string
		if err := rows.Scan(&lastID, &name, &stored); err != nil {
			return nil, 0, fmt.Errorf("scanning hit: %w", err)
		}
		if base := domainutil.BaseDomain(name); base != stored {
			fixes = append(fixes, baseDomainFix{id: lastID, base: base})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating hits: %w", err)
	}
	return fixes, lastID, nil
}
