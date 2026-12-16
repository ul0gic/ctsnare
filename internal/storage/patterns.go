// Does:  Stores the learned naming patterns of campaigns, the reads that train and test them, and their retirement.
// Holds: A campaign has at most one pattern row, and only an armed pattern's members carry its pattern fact.

package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
	"github.com/ul0gic/ctsnare/internal/link"
	"github.com/ul0gic/ctsnare/internal/pattern"
)

const (
	reasonIdle     = "idle"
	reasonReplaced = "replaced"
)

func (d *DB) PatternCandidates(ctx context.Context, minSize int, since time.Time, settledBefore time.Time, limit int) ([]int64, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT c.id FROM campaigns c JOIN hits h ON h.campaign_id = c.id
		WHERE NOT EXISTS (SELECT 1 FROM patterns p WHERE p.campaign_id = c.id)
		GROUP BY c.id
		HAVING COUNT(DISTINCT h.base_domain) >= ? AND MAX(h.created_at) >= ? AND MAX(h.created_at) < ?
		ORDER BY c.id LIMIT ?`,
		minSize, since.UTC().Format(timestampFormat), settledBefore.UTC().Format(timestampFormat), limit)
	if err != nil {
		return nil, fmt.Errorf("querying pattern candidates: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scanning pattern candidate: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating pattern candidates: %w", err)
	}
	return ids, nil
}

func (d *DB) CampaignBaseDomains(ctx context.Context, campaignID int64) ([]string, error) {
	rows, err := d.db.QueryContext(ctx,
		`SELECT DISTINCT base_domain FROM hits WHERE campaign_id = ? ORDER BY base_domain`, campaignID)
	if err != nil {
		return nil, fmt.Errorf("querying base domains of campaign %d: %w", campaignID, err)
	}
	return scanNames(rows)
}

func (d *DB) RecentBaseDomains(ctx context.Context, excludeCampaign int64, limit int) ([]string, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT base_domain FROM (
			SELECT base_domain, id FROM hits
			WHERE (campaign_id IS NULL OR campaign_id != ?) AND category IS NOT 'tracker'
			ORDER BY id DESC LIMIT ?)
		GROUP BY base_domain ORDER BY MAX(id) DESC LIMIT ?`,
		excludeCampaign, pattern.SampleWindow*limit, limit)
	if err != nil {
		return nil, fmt.Errorf("querying recent base domains: %w", err)
	}
	return scanNames(rows)
}

func scanNames(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scanning name: %w", err)
		}
		names = append(names, domainutil.CleanText(name, domain.MaxNameRunes))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating names: %w", err)
	}
	return names, nil
}

func (d *DB) SavePattern(ctx context.Context, rec pattern.Record, at time.Time) (id int64, err error) {
	spec, err := json.Marshal(rec.Spec)
	if err != nil {
		return 0, fmt.Errorf("marshaling pattern spec: %w", err)
	}
	now := at.UTC().Format(timestampFormat)
	err = immediate(ctx, d.db, func(conn *sql.Conn) error {
		id, err = insertPattern(ctx, conn, rec, string(spec), now)
		if err != nil || rec.Status != pattern.StatusArmed {
			return err
		}
		_, err = conn.ExecContext(ctx, `INSERT INTO hit_facts (kind, value, hit_id, seen_at)
			SELECT ?, ?, id, ? FROM hits WHERE campaign_id = ? ON CONFLICT DO NOTHING`,
			string(link.KindPattern), strconv.FormatInt(id, 10), at.Unix(), rec.CampaignID)
		if err != nil {
			return fmt.Errorf("tagging members of campaign %d: %w", rec.CampaignID, err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// Does:  Inserts the pattern row in place of a rejected one of the same campaign; an armed or retired one stays and refuses it.
func insertPattern(ctx context.Context, q querier, rec pattern.Record, spec, now string) (int64, error) {
	_, err := q.ExecContext(ctx, `DELETE FROM patterns WHERE campaign_id = ? AND status = ?`,
		rec.CampaignID, string(pattern.StatusRejected))
	if err != nil {
		return 0, fmt.Errorf("replacing rejected pattern of campaign %d: %w", rec.CampaignID, err)
	}
	res, err := q.ExecContext(ctx, `INSERT INTO patterns (campaign_id, spec, status, reason, trained, sample,
		sample_matches, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(campaign_id) DO NOTHING`,
		rec.CampaignID, spec, string(rec.Status), rec.Reason, rec.Trained, rec.Sample, rec.SampleMatches, now)
	if err != nil {
		return 0, fmt.Errorf("saving pattern of campaign %d: %w", rec.CampaignID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("saving pattern of campaign %d: %w", rec.CampaignID, err)
	}
	if n == 0 {
		return 0, pattern.ErrExists
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("reading pattern id: %w", err)
	}
	return id, nil
}

func (d *DB) ListPatterns(ctx context.Context, status pattern.Status) ([]pattern.Record, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id, campaign_id, spec, status, reason, trained, sample, sample_matches,
		created_at, retired_at FROM patterns WHERE ?1 = '' OR status = ?1 ORDER BY id DESC`, string(status))
	if err != nil {
		return nil, fmt.Errorf("querying patterns: %w", err)
	}
	defer rows.Close()
	var records []pattern.Record
	for rows.Next() {
		var r pattern.Record
		var spec, status, createdAt string
		var retiredAt *string
		if err := rows.Scan(&r.ID, &r.CampaignID, &spec, &status, &r.Reason, &r.Trained, &r.Sample, &r.SampleMatches,
			&createdAt, &retiredAt); err != nil {
			return nil, fmt.Errorf("scanning pattern: %w", err)
		}
		if err := json.Unmarshal([]byte(spec), &r.Spec); err != nil {
			return nil, fmt.Errorf("unmarshaling spec of pattern %d: %w", r.ID, err)
		}
		cleanSpec(&r.Spec)
		r.Status = pattern.Status(domainutil.CleanText(status, domain.MaxTextRunes))
		r.Reason = domainutil.CleanText(r.Reason, domain.MaxTextRunes)
		r.CreatedAt = parseTimestamp(createdAt)
		r.RetiredAt = parseOptionalTimestamp(retiredAt)
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating patterns: %w", err)
	}
	return records, nil
}

func cleanSpec(s *pattern.Spec) {
	for i, suffix := range s.Suffixes {
		s.Suffixes[i] = domainutil.CleanText(suffix, domain.MaxNameRunes)
	}
	for i := range s.Templates {
		s.Templates[i].Classes = domainutil.CleanText(s.Templates[i].Classes, domain.MaxNameRunes)
	}
}

// Holds: The write lock is taken before the first read, and past maxArmed the pattern armed longest is the one retired.
func (d *DB) RetirePatterns(ctx context.Context, idleBefore time.Time, maxArmed int, at time.Time) (retired int, err error) {
	now := at.UTC().Format(timestampFormat)
	err = immediate(ctx, d.db, func(conn *sql.Conn) error {
		retired, err = retireIdle(ctx, conn, idleBefore, now)
		if err != nil {
			return err
		}
		var armed int
		if err = conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM patterns WHERE status = ?`,
			string(pattern.StatusArmed)).Scan(&armed); err != nil {
			return fmt.Errorf("counting armed patterns: %w", err)
		}
		if armed <= maxArmed {
			return nil
		}
		var replaced int64
		replaced, err = retireOldest(ctx, conn, armed-maxArmed, now)
		retired += int(replaced)
		return err
	})
	if err != nil {
		return 0, err
	}
	return retired, nil
}

func retireOldest(ctx context.Context, q querier, n int, now string) (int64, error) {
	res, err := q.ExecContext(ctx, `UPDATE patterns SET status = ?1, reason = ?2, retired_at = ?3
		WHERE id IN (SELECT id FROM patterns WHERE status = ?4 ORDER BY created_at, id LIMIT ?5)`,
		string(pattern.StatusRetired), reasonReplaced, now, string(pattern.StatusArmed), n)
	if err != nil {
		return 0, fmt.Errorf("retiring the oldest armed patterns: %w", err)
	}
	replaced, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("retiring the oldest armed patterns: %w", err)
	}
	return replaced, nil
}

// Does:  Retires every armed pattern whose newest pattern fact is older than idleBefore, or that tags no hit.
func retireIdle(ctx context.Context, q querier, idleBefore time.Time, now string) (int, error) {
	res, err := q.ExecContext(ctx, `UPDATE patterns SET status = ?1, reason = ?2, retired_at = ?3
		WHERE status = ?4 AND COALESCE((SELECT MAX(f.seen_at) FROM hit_facts f
			WHERE f.kind = ?5 AND f.value = CAST(patterns.id AS TEXT)), 0) < ?6`,
		string(pattern.StatusRetired), reasonIdle, now, string(pattern.StatusArmed),
		string(link.KindPattern), idleBefore.Unix())
	if err != nil {
		return 0, fmt.Errorf("retiring idle patterns: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("retiring idle patterns: %w", err)
	}
	return int(n), nil
}

func (d *DB) RetirePattern(ctx context.Context, id int64, reason string, at time.Time) error {
	res, err := d.db.ExecContext(ctx, `UPDATE patterns SET status = ?, reason = ?, retired_at = ? WHERE id = ? AND status = ?`,
		string(pattern.StatusRetired), reason, at.UTC().Format(timestampFormat), id, string(pattern.StatusArmed))
	if err != nil {
		return fmt.Errorf("retiring pattern %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("retiring pattern %d: %w", id, err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

var _ pattern.Store = (*DB)(nil)
