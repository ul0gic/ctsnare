// Does:  Records campaigns and their members, and reads hits for burst detection and re-probing.
// Holds: A hit joins at most one campaign and never moves; first and last seen and the counts are derived from members on every read.

package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

func (d *DB) RecentHitRefs(ctx context.Context, since time.Time) ([]domain.HitRef, error) {
	// Why: The driver parses a DATETIME column into a time.Time and the scan formats it back on every row; text skips both.
	const query = `SELECT domain, base_domain, issuer, CAST(cert_not_before AS TEXT), CAST(logged_at AS TEXT),
		CAST(created_at AS TEXT), campaign_id
		FROM hits WHERE created_at >= ? AND category IS NOT 'tracker'`

	rows, err := d.db.QueryContext(ctx, query, since.UTC().Format(timestampFormat))
	if err != nil {
		return nil, fmt.Errorf("querying recent hits: %w", err)
	}
	defer rows.Close()

	var refs []domain.HitRef
	for rows.Next() {
		var r domain.HitRef
		var certNotBefore, loggedAt *string
		var createdAt string
		var campaignID sql.NullInt64
		if err := rows.Scan(&r.Domain, &r.BaseDomain, &r.Issuer, &certNotBefore, &loggedAt, &createdAt, &campaignID); err != nil {
			return nil, fmt.Errorf("scanning recent hit: %w", err)
		}
		r.Domain = domainutil.CleanText(r.Domain, domain.MaxNameRunes)
		r.BaseDomain = domainutil.CleanText(r.BaseDomain, domain.MaxNameRunes)
		r.Issuer = domainutil.CleanText(r.Issuer, domain.MaxTextRunes)
		r.CertNotBefore = parseOptionalTimestamp(certNotBefore)
		r.LoggedAt = parseOptionalTimestamp(loggedAt)
		r.CreatedAt = parseTimestamp(createdAt)
		r.CampaignID = campaignID.Int64
		refs = append(refs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating recent hits: %w", err)
	}
	return refs, nil
}

// Holds: Dark members come first exactly as before; live ones follow, one per campaign none of whose members was live since checkedBefore.
func (d *DB) ReprobeCandidates(ctx context.Context, memberSince, checkedBefore time.Time, limit int) ([]string, error) {
	// Why: Unhinted, SQLite picks idx_hits_is_live and reads almost every hit; the partial index holds campaign members only.
	const darkQuery = `SELECT domain FROM hits INDEXED BY idx_hits_campaign
		WHERE campaign_id IS NOT NULL AND created_at >= ? AND is_live = 0
			AND (live_checked_at IS NULL OR live_checked_at < ?)
		ORDER BY live_checked_at, id LIMIT ?`
	const liveQuery = `SELECT domain FROM (
			SELECT domain, live_checked_at, id,
				ROW_NUMBER() OVER (PARTITION BY campaign_id ORDER BY live_checked_at, id) AS pick
			FROM hits INDEXED BY idx_hits_campaign
			WHERE campaign_id IS NOT NULL AND created_at >= ?1 AND is_live = 1
				AND (live_checked_at IS NULL OR live_checked_at < ?2)
				AND campaign_id NOT IN (SELECT campaign_id FROM hits INDEXED BY idx_hits_campaign
					WHERE campaign_id IS NOT NULL AND last_live_at >= ?2))
		WHERE pick = 1 ORDER BY live_checked_at, id LIMIT ?3`

	since, before := memberSince.UTC().Format(timestampFormat), checkedBefore.UTC().Format(timestampFormat)
	domains, err := d.candidateNames(ctx, darkQuery, since, before, limit)
	if err != nil || len(domains) >= limit {
		return domains, err
	}
	live, err := d.candidateNames(ctx, liveQuery, since, before, limit-len(domains))
	if err != nil {
		return nil, err
	}
	return append(domains, live...), nil
}

func (d *DB) candidateNames(ctx context.Context, query, since, before string, limit int) ([]string, error) {
	rows, err := d.db.QueryContext(ctx, query, since, before, limit)
	if err != nil {
		return nil, fmt.Errorf("querying re-probe candidates: %w", err)
	}
	defer rows.Close()

	var domains []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("scanning re-probe candidate: %w", err)
		}
		domains = append(domains, domainutil.CleanText(name, domain.MaxNameRunes))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating re-probe candidates: %w", err)
	}
	return domains, nil
}

func (d *DB) EverLive(ctx context.Context, domainName string) (bool, error) {
	var live bool
	err := d.db.QueryRowContext(ctx, `SELECT last_live_at IS NOT NULL OR is_live = 1 FROM hits WHERE domain = ?`,
		domainName).Scan(&live)
	if errors.Is(err, sql.ErrNoRows) {
		return false, domain.ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("reading liveness of %s: %w", domainName, err)
	}
	return live, nil
}

const joinCampaignSQL = `UPDATE hits SET campaign_id = ? WHERE campaign_id IS NULL AND domain IN (SELECT value FROM json_each(?))`

const campaignSizeSQL = `SELECT COUNT(DISTINCT base_domain) FROM hits WHERE campaign_id = ?`

// Holds: A batch commits whole or not at all, and a campaign row is committed only together with a hit that joined it.
func (d *DB) RecordBursts(ctx context.Context, writes []domain.BurstWrite) ([]domain.BurstWritten, error) {
	if len(writes) == 0 {
		return nil, nil
	}
	now := time.Now().UTC().Format(timestampFormat)

	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("beginning campaign transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op

	written := make([]domain.BurstWritten, len(writes))
	for i, w := range writes {
		if w.CampaignID == 0 {
			written[i], err = createCampaign(ctx, tx, w, now)
		} else {
			written[i], err = joinExisting(ctx, tx, w, now)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("committing campaigns: %w", err)
	}
	return written, nil
}

// Does:  Inserts the campaign and joins its first members, deleting the row again when no hit joined it.
func createCampaign(ctx context.Context, tx *sql.Tx, w domain.BurstWrite, now string) (domain.BurstWritten, error) {
	c := w.Campaign
	res, err := tx.ExecContext(ctx, `INSERT INTO campaigns (key, issuer, suffix, shape, created_at) VALUES (?, ?, ?, ?, ?)`,
		c.Key, c.Issuer, c.Suffix, c.Shape, now)
	if err != nil {
		return domain.BurstWritten{}, fmt.Errorf("inserting campaign: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.BurstWritten{}, fmt.Errorf("reading campaign id: %w", err)
	}
	joined, err := joinCampaign(ctx, tx, id, w.Domains, now)
	if err != nil {
		return domain.BurstWritten{}, err
	}
	if joined == 0 {
		if _, err = tx.ExecContext(ctx, `DELETE FROM campaigns WHERE id = ?`, id); err != nil {
			return domain.BurstWritten{}, fmt.Errorf("deleting empty campaign %d: %w", id, err)
		}
		return domain.BurstWritten{}, nil
	}
	stored, err := scanCampaign(tx.QueryRowContext(ctx, campaignByIDSQL, id))
	if err != nil {
		return domain.BurstWritten{}, err
	}
	return domain.BurstWritten{Campaign: stored, Joined: joined}, nil
}

func joinExisting(ctx context.Context, tx *sql.Tx, w domain.BurstWrite, now string) (domain.BurstWritten, error) {
	id := w.CampaignID
	// Why: A transaction that reads first cannot take the write lock once another writer has committed (SQLITE_BUSY), so it writes first.
	if _, err := tx.ExecContext(ctx, `UPDATE campaigns SET live_since = live_since WHERE id = ?`, id); err != nil {
		return domain.BurstWritten{}, fmt.Errorf("locking campaign %d: %w", id, err)
	}
	var out domain.BurstWritten
	if err := tx.QueryRowContext(ctx, campaignSizeSQL, id).Scan(&out.Before); err != nil {
		return domain.BurstWritten{}, fmt.Errorf("counting campaign %d: %w", id, err)
	}
	joined, err := joinCampaign(ctx, tx, id, w.Domains, now)
	if err != nil {
		return domain.BurstWritten{}, err
	}
	out.Joined = joined
	if out.Campaign, err = scanCampaign(tx.QueryRowContext(ctx, campaignByIDSQL, id)); err != nil {
		return domain.BurstWritten{}, err
	}
	return out, nil
}

// Does:  Gives the named hits that have no campaign this one, and marks it live now when one of them already is.
func joinCampaign(ctx context.Context, tx *sql.Tx, id int64, domains []string, now string) (int, error) {
	names, err := json.Marshal(domains)
	if err != nil {
		return 0, fmt.Errorf("marshaling campaign domains: %w", err)
	}
	res, err := tx.ExecContext(ctx, joinCampaignSQL, id, string(names))
	if err != nil {
		return 0, fmt.Errorf("joining hits to campaign %d: %w", id, err)
	}
	joined, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("joining hits to campaign %d: %w", id, err)
	}
	if joined == 0 {
		return 0, nil
	}
	const markLive = `UPDATE campaigns SET live_since = ? WHERE id = ? AND live_since IS NULL AND EXISTS (
		SELECT 1 FROM hits WHERE campaign_id = ? AND is_live = 1 AND domain IN (SELECT value FROM json_each(?)))`
	if _, err := tx.ExecContext(ctx, markLive, now, id, id, string(names)); err != nil {
		return 0, fmt.Errorf("marking campaign %d live: %w", id, err)
	}
	return int(joined), nil
}

const campaignColumnsSQL = `c.id, c.key, c.issuer, c.suffix, c.shape, c.live_since, c.created_at,
	MIN(h.cert_not_before), MAX(h.cert_not_before) AS last_seen, COUNT(DISTINCT h.base_domain) AS size,
	COUNT(DISTINCT CASE WHEN h.is_live = 1 THEN h.base_domain END) AS live, MAX(h.score), MAX(h.last_live_at)`

func (d *DB) ListCampaigns(ctx context.Context, f domain.CampaignFilter) ([]domain.Campaign, error) {
	// Why: Neutral values switch a filter off: an empty since, minimums of 0, and a negative LIMIT, which SQLite reads as no bound (lang_select.html).
	const query = `SELECT ` + campaignColumnsSQL + ` FROM campaigns c JOIN hits h ON h.campaign_id = c.id GROUP BY c.id
		HAVING (? = '' OR last_seen >= ?) AND size >= ? AND live >= ?
		ORDER BY last_seen DESC, c.id DESC LIMIT ?`

	since := ""
	if f.Since > 0 {
		since = time.Now().Add(-f.Since).UTC().Format(timestampFormat)
	}
	minLive := 0
	if f.LiveOnly {
		minLive = 1
	}
	limit := -1
	if f.Limit > 0 {
		limit = f.Limit
	}

	rows, err := d.db.QueryContext(ctx, query, since, since, f.MinSize, minLive, limit)
	if err != nil {
		return nil, fmt.Errorf("querying campaigns: %w", err)
	}
	defer rows.Close()

	var campaigns []domain.Campaign
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return nil, err
		}
		campaigns = append(campaigns, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating campaigns: %w", err)
	}
	return campaigns, nil
}

// Why: Ties go to the first category by name and the first name by order, so the same members always give the same traits.
const campaignTraitsSQL = `
	WITH counted AS (
		SELECT campaign_id, COALESCE(category, '') AS category, COUNT(*) AS n
		FROM hits WHERE campaign_id IS NOT NULL
		GROUP BY campaign_id, category
	),
	top AS (
		SELECT campaign_id, category, ROW_NUMBER() OVER (PARTITION BY campaign_id ORDER BY n DESC, category) AS rn
		FROM counted
	),
	sample AS (
		SELECT campaign_id, domain, ROW_NUMBER() OVER (PARTITION BY campaign_id ORDER BY score DESC, domain) AS rn
		FROM hits WHERE campaign_id IS NOT NULL
	)
	SELECT top.campaign_id, top.category, sample.domain
	FROM top JOIN sample ON sample.campaign_id = top.campaign_id AND sample.rn = 1
	WHERE top.rn = 1`

func (d *DB) CampaignTraits(ctx context.Context) ([]domain.CampaignTraits, error) {
	rows, err := d.db.QueryContext(ctx, campaignTraitsSQL)
	if err != nil {
		return nil, fmt.Errorf("querying campaign traits: %w", err)
	}
	defer rows.Close()

	var traits []domain.CampaignTraits
	for rows.Next() {
		var t domain.CampaignTraits
		if err := rows.Scan(&t.ID, &t.Category, &t.Sample); err != nil {
			return nil, fmt.Errorf("scanning campaign traits: %w", err)
		}
		t.Category = domainutil.CleanText(t.Category, domain.MaxTextRunes)
		t.Sample = domainutil.CleanText(t.Sample, domain.MaxNameRunes)
		traits = append(traits, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating campaign traits: %w", err)
	}
	return traits, nil
}

const campaignByIDSQL = `SELECT ` + campaignColumnsSQL + ` FROM campaigns c LEFT JOIN hits h ON h.campaign_id = c.id
	WHERE c.id = ? GROUP BY c.id`

func (d *DB) GetCampaign(ctx context.Context, id int64) (domain.Campaign, error) {
	c, err := scanCampaign(d.db.QueryRowContext(ctx, campaignByIDSQL, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Campaign{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Campaign{}, err
	}
	return c, nil
}

func scanCampaign(row interface {
	Scan(dest ...interface{}) error
},
) (domain.Campaign, error) {
	var c domain.Campaign
	var liveSince, firstSeen, lastSeen, lastLive *string
	var createdAt string
	var maxScore sql.NullInt64
	err := row.Scan(&c.ID, &c.Key, &c.Issuer, &c.Suffix, &c.Shape, &liveSince, &createdAt,
		&firstSeen, &lastSeen, &c.BaseDomainCount, &c.LiveCount, &maxScore, &lastLive)
	if err != nil {
		return domain.Campaign{}, fmt.Errorf("scanning campaign: %w", err)
	}
	c.Key = domainutil.CleanText(c.Key, domain.MaxTextRunes)
	c.Issuer = domainutil.CleanText(c.Issuer, domain.MaxTextRunes)
	c.Suffix = domainutil.CleanText(c.Suffix, domain.MaxTextRunes)
	c.LiveSince = parseOptionalTimestamp(liveSince)
	c.CreatedAt = parseTimestamp(createdAt)
	c.FirstSeen = parseOptionalTimestamp(firstSeen)
	c.LastSeen = parseOptionalTimestamp(lastSeen)
	c.MaxScore = int(maxScore.Int64)
	c.LastLive = parseOptionalTimestamp(lastLive)
	return c, nil
}

// Does:  Sets live_since when it is unset; the one call that sets it gets the campaign as it stands, read before the commit.
func (d *DB) MarkCampaignLive(ctx context.Context, id int64, at time.Time) (c domain.Campaign, first bool, err error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Campaign{}, false, fmt.Errorf("beginning live mark transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op

	res, err := tx.ExecContext(ctx, `UPDATE campaigns SET live_since = ? WHERE id = ? AND live_since IS NULL`,
		at.UTC().Format(timestampFormat), id)
	if err != nil {
		return domain.Campaign{}, false, fmt.Errorf("marking campaign %d live: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return domain.Campaign{}, false, fmt.Errorf("marking campaign %d live: %w", id, err)
	}
	if n != 1 {
		return domain.Campaign{}, false, nil
	}
	if c, err = scanCampaign(tx.QueryRowContext(ctx, campaignByIDSQL, id)); err != nil {
		return domain.Campaign{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return domain.Campaign{}, false, fmt.Errorf("committing live mark of campaign %d: %w", id, err)
	}
	return c, true, nil
}
