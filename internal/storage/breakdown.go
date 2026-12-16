// Does:  Counts hits created in a window by severity, by last label of the base domain and by issuer organization.
// Holds: Counting happens in SQL; each top list holds at most ten non-empty names, largest count first and ties by name.

package storage

import (
	"context"
	"fmt"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

const breakdownTopN = 10

// Why: SQLite has no last-index function; rtrim with every character but the dot strips back to the last dot.
const lastLabelSQL = `substr(base_domain, length(rtrim(base_domain, replace(base_domain, '.', ''))) + 1)`

func (d *DB) Breakdown(ctx context.Context, since time.Duration) (domain.Breakdown, error) {
	window := "TRUE"
	var args []interface{}
	if since > 0 {
		window = "created_at >= ?"
		args = append(args, time.Now().Add(-since).UTC().Format(timestampFormat))
	}

	b := domain.Breakdown{BySeverity: make(map[domain.Severity]int)}
	// Why: Grouping on plain severity makes SQLite walk the whole severity index and drop the created_at window.
	rows, err := d.db.QueryContext(ctx, "SELECT severity, COUNT(*) FROM hits WHERE "+window+" GROUP BY +severity", args...)
	if err != nil {
		return b, fmt.Errorf("counting hits by severity: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var severity string
		var count int
		if err = rows.Scan(&severity, &count); err != nil {
			return b, fmt.Errorf("scanning severity count: %w", err)
		}
		b.BySeverity[domain.Severity(severity)] += count
		b.Total += count
	}
	if err = rows.Err(); err != nil {
		return b, fmt.Errorf("iterating severity counts: %w", err)
	}

	suffixes := "SELECT suffix, COUNT(*) AS n FROM (SELECT " + lastLabelSQL + " AS suffix FROM hits" +
		" WHERE instr(base_domain, '.') > 0 AND " + window + ") WHERE suffix != '' GROUP BY suffix ORDER BY n DESC, suffix LIMIT ?"
	if b.TopSuffixes, err = d.topNames(ctx, suffixes, args); err != nil {
		return b, fmt.Errorf("counting top suffixes: %w", err)
	}

	issuers := "SELECT issuer, COUNT(*) AS n FROM hits WHERE issuer != '' AND " + window +
		" GROUP BY issuer ORDER BY n DESC, issuer LIMIT ?"
	if b.TopIssuers, err = d.topNames(ctx, issuers, args); err != nil {
		return b, fmt.Errorf("counting top issuers: %w", err)
	}
	return b, nil
}

func (d *DB) topNames(ctx context.Context, query string, args []interface{}) ([]domain.NameCount, error) {
	rows, err := d.db.QueryContext(ctx, query, append(args, breakdownTopN)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var names []domain.NameCount
	for rows.Next() {
		var nc domain.NameCount
		if err := rows.Scan(&nc.Name, &nc.Count); err != nil {
			return nil, err
		}
		nc.Name = domainutil.CleanText(nc.Name, domain.MaxTextRunes)
		names = append(names, nc)
	}
	return names, rows.Err()
}
