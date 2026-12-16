// Does:  Counts the hits stored at or below a row id, for a command that reports how many rows a paged pass read.
// Holds: The count is one range read of the row-id key and writes nothing.

package storage

import (
	"context"
	"fmt"
)

func (d *DB) CountHitsThrough(ctx context.Context, lastID int64) (int, error) {
	var n int
	if err := d.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM hits WHERE id <= ?`, lastID).Scan(&n); err != nil {
		return 0, fmt.Errorf("counting hits through row %d: %w", lastID, err)
	}
	return n, nil
}
