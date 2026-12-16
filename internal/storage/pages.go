// Does:  Stores and reads the page row of each read of a hit, one per identity.
// Holds: Every page row belongs to a stored hit, and every title and final host read back has passed CleanText.

package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

const pageColumnsSQL = `h.domain, p.identity, p.fetched_at, p.status, p.final_host, p.title, p.password_fields, p.sha256,
	p.size, p.truncated, p.facts_dropped, p.cloak, p.hit_id`

func (d *DB) SavePage(ctx context.Context, rec domain.PageRecord) error {
	res, err := d.db.ExecContext(ctx, `INSERT OR REPLACE INTO pages (hit_id, identity, fetched_at, status, final_host,
		title, password_fields, sha256, size, truncated, facts_dropped, cloak)
		SELECT id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM hits WHERE domain = ?`,
		rec.Identity, rec.FetchedAt.UTC().Format(timestampFormat), rec.Status, rec.FinalHost, rec.Title,
		rec.PasswordFields, rec.SHA256, rec.Size, rec.Truncated, rec.FactsDropped, rec.Cloak, rec.Domain)
	if err != nil {
		return fmt.Errorf("saving page of %s: %w", rec.Domain, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("saving page of %s: %w", rec.Domain, err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (d *DB) PagesOf(ctx context.Context, domainName string) ([]domain.PageRecord, error) {
	id, _, err := hitRef(ctx, d.db, domainName)
	if err != nil {
		return nil, err
	}
	rows, err := d.db.QueryContext(ctx, `SELECT `+pageColumnsSQL+` FROM pages p JOIN hits h ON h.id = p.hit_id
		WHERE p.hit_id = ? ORDER BY p.identity = ? DESC, p.identity`, id, domain.IdentityBrowser)
	if err != nil {
		return nil, fmt.Errorf("reading pages of %s: %w", domainName, err)
	}
	recs, _, err := scanPages(rows)
	return recs, err
}

// Holds: A hit's rows are never split across two calls: a page that would cut the last hit ends before it.
func (d *DB) PagesAfter(ctx context.Context, afterHitID int64, limit int) (recs []domain.PageRecord, lastHitID int64, err error) {
	const query = `SELECT ` + pageColumnsSQL + ` FROM pages p JOIN hits h ON h.id = p.hit_id
		WHERE p.hit_id > ? ORDER BY p.hit_id, p.identity LIMIT ?`
	rows, err := d.db.QueryContext(ctx, query, afterHitID, limit+1)
	if err != nil {
		return nil, 0, fmt.Errorf("reading pages after hit %d: %w", afterHitID, err)
	}
	recs, ids, err := scanPages(rows)
	if err != nil {
		return nil, 0, err
	}
	if len(recs) <= limit {
		if len(ids) == 0 {
			return nil, 0, nil
		}
		return recs, ids[len(ids)-1], nil
	}
	cut := ids[len(ids)-1]
	end := len(recs)
	for end > 0 && ids[end-1] == cut {
		end--
	}
	if end > 0 {
		return recs[:end], ids[end-1], nil
	}
	// Why: One hit alone holds more rows than the limit, and returning it whole is the only way forward.
	rows, err = d.db.QueryContext(ctx, `SELECT `+pageColumnsSQL+` FROM pages p JOIN hits h ON h.id = p.hit_id
		WHERE p.hit_id = ? ORDER BY p.identity`, cut)
	if err != nil {
		return nil, 0, fmt.Errorf("reading pages of hit %d: %w", cut, err)
	}
	recs, _, err = scanPages(rows)
	if err != nil {
		return nil, 0, err
	}
	return recs, cut, nil
}

func scanPages(rows *sql.Rows) ([]domain.PageRecord, []int64, error) {
	defer rows.Close()
	var recs []domain.PageRecord
	var ids []int64
	for rows.Next() {
		var r domain.PageRecord
		var fetchedAt string
		var id int64
		if err := rows.Scan(&r.Domain, &r.Identity, &fetchedAt, &r.Status, &r.FinalHost, &r.Title, &r.PasswordFields,
			&r.SHA256, &r.Size, &r.Truncated, &r.FactsDropped, &r.Cloak, &id); err != nil {
			return nil, nil, fmt.Errorf("scanning page: %w", err)
		}
		r.FetchedAt = parseTimestamp(fetchedAt)
		r.Domain = domainutil.CleanText(r.Domain, domain.MaxNameRunes)
		r.FinalHost = domainutil.CleanText(r.FinalHost, domain.MaxTextRunes)
		r.Title = domainutil.CleanText(r.Title, domain.MaxTextRunes)
		r.Identity = domainutil.CleanText(r.Identity, domain.MaxTextRunes)
		r.Cloak = domainutil.CleanText(r.Cloak, domain.MaxTextRunes)
		recs = append(recs, r)
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterating pages: %w", err)
	}
	return recs, ids, nil
}

// Holds: At most ten times limit page rows are read, however few distinct hashes they hold.
func (d *DB) RecentPageHashes(ctx context.Context, exclude []string, limit int) ([]string, error) {
	excluded, err := json.Marshal(exclude)
	if err != nil {
		return nil, fmt.Errorf("marshaling excluded names: %w", err)
	}
	rows, err := d.db.QueryContext(ctx, `SELECT r.sha256 FROM (
			SELECT sha256, hit_id, fetched_at FROM pages INDEXED BY idx_pages_fetched ORDER BY fetched_at DESC LIMIT ?) r
		JOIN hits h ON h.id = r.hit_id
		WHERE h.domain NOT IN (SELECT value FROM json_each(?))
		GROUP BY r.sha256 ORDER BY MAX(r.fetched_at) DESC LIMIT ?`,
		10*limit, string(excluded), limit)
	if err != nil {
		return nil, fmt.Errorf("reading recent page hashes: %w", err)
	}
	return scanNames(rows)
}
