// Does:  Clears stored hits with their facts, pages, patterns and campaigns, keeping log cursors, and computes the statistics `db stats` prints.
// Holds: Top keywords are ordered by count, then by keyword, so the same rows always give the same list.

package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
)

func (d *DB) ClearAll(ctx context.Context) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning clear transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op

	// Why: Facts and pages go first, so the delete triggers on hits find nothing left to remove row by row.
	for _, stmt := range []string{"DELETE FROM hit_facts", "DELETE FROM patterns", "DELETE FROM pages"} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("clearing stored hits: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM hits"); err != nil {
		return fmt.Errorf("clearing all hits: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM campaigns"); err != nil {
		return fmt.Errorf("clearing all campaigns: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing clear: %w", err)
	}
	return nil
}

func (d *DB) ClearSession(ctx context.Context, session string) error {
	_, err := d.db.ExecContext(ctx, "DELETE FROM hits WHERE session = ?", session)
	if err != nil {
		return fmt.Errorf("clearing session %q: %w", session, err)
	}
	return nil
}

func (d *DB) Stats(ctx context.Context) (domain.DBStats, error) {
	var stats domain.DBStats

	err := d.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM hits").Scan(&stats.TotalHits)
	if err != nil {
		return stats, fmt.Errorf("counting total hits: %w", err)
	}

	if stats.TotalHits == 0 {
		stats.BySeverity = make(map[domain.Severity]int)
		return stats, nil
	}

	stats.BySeverity = make(map[domain.Severity]int)
	rows, err := d.db.QueryContext(ctx, "SELECT severity, COUNT(*) FROM hits GROUP BY severity")
	if err != nil {
		return stats, fmt.Errorf("counting by severity: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var severity string
		var count int
		if err = rows.Scan(&severity, &count); err != nil {
			return stats, fmt.Errorf("scanning severity count: %w", err)
		}
		stats.BySeverity[domain.Severity(severity)] = count
	}
	if err = rows.Err(); err != nil {
		return stats, fmt.Errorf("iterating severity rows: %w", err)
	}

	var firstStr, lastStr string
	err = d.db.QueryRowContext(ctx,
		"SELECT MIN(created_at), MAX(created_at) FROM hits",
	).Scan(&firstStr, &lastStr)
	if err != nil {
		return stats, fmt.Errorf("querying hit time range: %w", err)
	}
	stats.FirstHit = parseTimestamp(firstStr)
	stats.LastHit = parseTimestamp(lastStr)

	stats.TopKeywords, err = d.topKeywords(ctx, 10)
	if err != nil {
		return stats, fmt.Errorf("querying top keywords: %w", err)
	}

	return stats, nil
}

func (d *DB) topKeywords(ctx context.Context, limit int) ([]domain.KeywordCount, error) {
	rows, err := d.db.QueryContext(ctx, "SELECT keywords FROM hits")
	if err != nil {
		return nil, fmt.Errorf("querying keywords: %w", err)
	}
	defer rows.Close()

	counts := make(map[string]int)
	for rows.Next() {
		var keywordsJSON string
		if err := rows.Scan(&keywordsJSON); err != nil {
			return nil, fmt.Errorf("scanning keywords JSON: %w", err)
		}
		var keywords []string
		if err := json.Unmarshal([]byte(keywordsJSON), &keywords); err != nil {
			continue
		}
		for _, kw := range keywords {
			counts[kw]++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating keyword rows: %w", err)
	}

	return topN(counts, limit), nil
}

func topN(counts map[string]int, n int) []domain.KeywordCount {
	type kv struct {
		key   string
		count int
	}

	items := make([]kv, 0, len(counts))
	for k, v := range counts {
		items = append(items, kv{k, v})
	}

	for i := 0; i < len(items) && i < n; i++ {
		maxIdx := i
		for j := i + 1; j < len(items); j++ {
			// Why: Map iteration order is unspecified (Go spec, For statements), so equal counts are ordered by key.
			if items[j].count > items[maxIdx].count ||
				(items[j].count == items[maxIdx].count && items[j].key < items[maxIdx].key) {
				maxIdx = j
			}
		}
		items[i], items[maxIdx] = items[maxIdx], items[i]
	}

	limit := n
	if limit > len(items) {
		limit = len(items)
	}

	result := make([]domain.KeywordCount, limit)
	for i := 0; i < limit; i++ {
		result[i] = domain.KeywordCount{
			Keyword: items[i].key,
			Count:   items[i].count,
		}
	}

	return result
}

// Does:  Parses a stored timestamp in any of the listed layouts, returning the zero time when none matches.
func parseTimestamp(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	// Why: The product writes timestampFormat, and no earlier layout matches it, so trying it first saves three failed parses per value.
	formats := []string{
		timestampFormat,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02T15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02T15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05",
		time.RFC3339Nano,
		time.RFC3339,
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

var (
	_ domain.Store               = (*DB)(nil)
	_ domain.HitRecorder         = (*DB)(nil)
	_ domain.CursorStore         = (*DB)(nil)
	_ domain.CampaignStore       = (*DB)(nil)
	_ domain.ReprobeStore        = (*DB)(nil)
	_ domain.FingerprintStore    = (*DB)(nil)
	_ domain.RescoreStore        = (*DB)(nil)
	_ domain.ReportStore         = (*DB)(nil)
	_ domain.CategoryCounter     = (*DB)(nil)
	_ domain.CampaignTraitReader = (*DB)(nil)
	_ domain.PageStore           = (*DB)(nil)
	_ domain.LiveReader          = (*DB)(nil)
	_ domain.SignalHolder        = (*DB)(nil)
	_ domain.FactAccess          = (*DB)(nil)
)
