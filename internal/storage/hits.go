// Does:  Writes, updates, deletes and queries stored hits, building each query's SQL from a QueryFilter.
// Holds: Filter values reach SQL only as bound arguments, and a sort name only through the sanitizeSortColumn allowlist.

package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

const timestampFormat = "2006-01-02T15:04:05Z"

const insertHitSQL = `
	INSERT INTO hits (domain, score, severity, keywords, signals, category, issuer, issuer_cn, san_domains,
		cert_not_before, ct_log, profile, session, created_at, updated_at,
		is_live, resolved_ips, hosting_provider, http_status, live_checked_at, bookmarked,
		base_domain, cert_not_after, logged_at, held_signals, held_points)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

const recordHitSQL = insertHitSQL + ` ON CONFLICT(domain) DO NOTHING`

// Does:  Refreshes a re-sighted hit from its new certificate, keeping created_at, logged_at, bookmark, campaign, fingerprint, probe and held fields.
const resightHitSQL = `
	UPDATE hits SET score = ?1 + held_points,
		severity = CASE WHEN ?1 + held_points >= ?16 THEN ?17 WHEN ?1 + held_points >= ?18 THEN ?19
			WHEN ?1 + held_points >= ?20 THEN ?21 ELSE '' END,
		keywords = ?2, signals = ?3, category = ?4, issuer = ?5, issuer_cn = ?6,
		san_domains = ?7, cert_not_before = ?8, cert_not_after = ?9, ct_log = ?10, profile = ?11, session = ?12,
		updated_at = ?13, base_domain = ?14
	WHERE domain = ?15`

func (d *DB) UpsertHit(ctx context.Context, hit domain.Hit) error {
	_, err := d.RecordHits(ctx, []domain.Hit{hit})
	return err
}

// Does:  Stores each hit's Score as its sighting's own; the stored score is that plus the held points, and severity follows the sum.
// Holds: Every hit commits in one transaction before the call returns, or none does, so a cursor saved afterwards never passes an unstored hit.
func (d *DB) RecordHits(ctx context.Context, hits []domain.Hit) (created []bool, err error) {
	if len(hits) == 0 {
		return nil, nil
	}
	now := time.Now().UTC().Format(timestampFormat)
	// Why: The first statement is the insert, a write, so the lock is taken inside the busy timeout and never upgraded from a read (SQLite, BEGIN TRANSACTION).
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("recording hits: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op

	created = make([]bool, len(hits))
	for i, hit := range hits {
		if created[i], err = recordHit(ctx, tx, hit, now); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("committing hits: %w", err)
	}
	return created, nil
}

// Does:  Inserts a hit or, when its name is stored already, refreshes the row from this sighting; reports whether the row is new.
func recordHit(ctx context.Context, tx *sql.Tx, hit domain.Hit, now string) (bool, error) {
	cols, err := marshalHitColumns(hit)
	if err != nil {
		return false, err
	}

	res, err := tx.ExecContext(ctx, recordHitSQL, insertHitArgs(hit, cols, now)...)
	if err != nil {
		return false, fmt.Errorf("recording hit for %s: %w", hit.Domain, err)
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("recording hit for %s: %w", hit.Domain, err)
	}
	if inserted > 0 {
		return true, nil
	}

	if _, err = mergeHeld(ctx, tx, hit.Domain, hit.Held); err != nil {
		return false, err
	}
	args := []any{
		hit.Score,
		cols.keywords,
		cols.signals,
		hit.Category,
		hit.Issuer,
		hit.IssuerCN,
		cols.sanDomains,
		hit.CertNotBefore.UTC().Format(timestampFormat),
		cols.certNotAfter,
		hit.CTLog,
		hit.Profile,
		hit.Session,
		now,
		domainutil.BaseDomain(hit.Domain),
		hit.Domain,
	}
	if _, err = tx.ExecContext(ctx, resightHitSQL, append(args, severityArgs()...)...); err != nil {
		return false, fmt.Errorf("updating hit for %s: %w", hit.Domain, err)
	}
	return false, nil
}

func insertHitArgs(hit domain.Hit, cols hitColumns, now string) []interface{} {
	total := hit.Score + cols.heldPoints
	return []interface{}{
		hit.Domain,
		total,
		string(domain.SeverityFor(total)),
		cols.keywords,
		cols.signals,
		hit.Category,
		hit.Issuer,
		hit.IssuerCN,
		cols.sanDomains,
		hit.CertNotBefore.UTC().Format(timestampFormat),
		hit.CTLog,
		hit.Profile,
		hit.Session,
		now,
		now,
		cols.isLive,
		cols.resolvedIPs,
		hit.HostingProvider,
		hit.HTTPStatus,
		cols.liveCheckedAt,
		cols.bookmarked,
		domainutil.BaseDomain(hit.Domain),
		cols.certNotAfter,
		cols.loggedAt,
		cols.held,
		cols.heldPoints,
	}
}

type hitColumns struct {
	keywords      string
	signals       string
	sanDomains    string
	resolvedIPs   string
	isLive        int
	bookmarked    int
	liveCheckedAt interface{}
	certNotAfter  interface{}
	loggedAt      interface{}
	held          string
	heldPoints    int
}

func optionalTimestamp(t time.Time) interface{} {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(timestampFormat)
}

func marshalHitColumns(hit domain.Hit) (hitColumns, error) {
	keywords, err := json.Marshal(hit.Keywords)
	if err != nil {
		return hitColumns{}, fmt.Errorf("marshaling keywords: %w", err)
	}
	signals, err := json.Marshal(hit.Signals)
	if err != nil {
		return hitColumns{}, fmt.Errorf("marshaling signals: %w", err)
	}
	sanDomains, err := json.Marshal(hit.SANDomains)
	if err != nil {
		return hitColumns{}, fmt.Errorf("marshaling SAN domains: %w", err)
	}
	resolvedIPs, err := json.Marshal(hit.ResolvedIPs)
	if err != nil {
		return hitColumns{}, fmt.Errorf("marshaling resolved IPs: %w", err)
	}

	held := normalizeHeld(hit.Held)
	heldJSON, err := marshalHeld(held)
	if err != nil {
		return hitColumns{}, err
	}

	c := hitColumns{
		held:          heldJSON,
		heldPoints:    heldSum(held),
		keywords:      string(keywords),
		signals:       string(signals),
		sanDomains:    string(sanDomains),
		resolvedIPs:   string(resolvedIPs),
		liveCheckedAt: optionalTimestamp(hit.LiveCheckedAt),
		certNotAfter:  optionalTimestamp(hit.CertNotAfter),
		loggedAt:      optionalTimestamp(hit.LoggedAt),
	}
	if hit.IsLive {
		c.isLive = 1
	}
	if hit.Bookmarked {
		c.bookmarked = 1
	}
	return c, nil
}

func (d *DB) InsertHit(ctx context.Context, hit domain.Hit) error {
	cols, err := marshalHitColumns(hit)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(timestampFormat)

	_, err = d.db.ExecContext(ctx, insertHitSQL, insertHitArgs(hit, cols, now)...)
	if err != nil {
		return fmt.Errorf("inserting hit for %s: %w", hit.Domain, err)
	}
	return nil
}

func buildWhereClause(filter domain.QueryFilter) (where []string, args []interface{}) {
	for _, f := range []struct {
		predicate string
		value     string
	}{
		{"severity = ?", filter.Severity},
		{"session = ?", filter.Session},
		{"base_domain = ?", filter.BaseDomain},
		{"category = ?", filter.Category},
		{"favicon_sha256 = ?", filter.FaviconSHA256},
	} {
		if f.value != "" {
			where = append(where, f.predicate)
			args = append(args, f.value)
		}
	}
	if filter.CampaignID != 0 {
		where = append(where, "campaign_id = ?")
		args = append(args, filter.CampaignID)
	}

	where, args = appendMatchPredicates(filter, where, args)
	where, args = appendSignalPredicates(filter, where, args)
	if filter.FactKind != "" || filter.FactValue != "" {
		where = append(where, "id IN (SELECT hit_id FROM hit_facts WHERE kind = ? AND value = ?)")
		args = append(args, filter.FactKind, filter.FactValue)
	}
	if filter.Cloaked {
		where = append(where, "id IN (SELECT hit_id FROM pages WHERE cloak NOT IN ('', 'same'))")
	}

	if pred := bookmarkedPredicate(filter.Bookmarked); pred != "" {
		where = append(where, pred)
	}
	if filter.LiveOnly {
		where = append(where, "is_live = 1")
	}
	return where, args
}

func appendMatchPredicates(filter domain.QueryFilter, where []string, args []interface{}) ([]string, []interface{}) {
	if filter.Keyword != "" {
		where = append(where, "keywords LIKE ?")
		args = append(args, "%"+filter.Keyword+"%")
	}
	if filter.ScoreMin > 0 {
		where = append(where, "score >= ?")
		args = append(args, filter.ScoreMin)
	}
	if filter.Since > 0 {
		since := time.Now().Add(-filter.Since).UTC().Format(timestampFormat)
		where = append(where, "created_at >= ?")
		args = append(args, since)
	}
	if filter.TLD != "" {
		tld := filter.TLD
		if !strings.HasPrefix(tld, ".") {
			tld = "." + tld
		}
		where = append(where, "domain LIKE ?")
		args = append(args, "%"+tld)
	}
	if filter.Issuer != "" {
		where = append(where, "(issuer LIKE ? OR issuer_cn LIKE ?)")
		pat := "%" + filter.Issuer + "%"
		args = append(args, pat, pat)
	}
	if filter.Provider != "" {
		where = append(where, "hosting_provider LIKE ?")
		args = append(args, "%"+filter.Provider+"%")
	}
	if filter.Brand != "" {
		// Why: Matching the quoted JSON element, plain or with its ~ or * prefix, stops a brand matching inside a longer keyword.
		where = append(where, `(keywords LIKE ? OR keywords LIKE ? OR keywords LIKE ?)`)
		args = append(args,
			`%"`+filter.Brand+`"%`,
			`%"~`+filter.Brand+`"%`,
			`%"*`+filter.Brand+`"%`,
		)
	}
	if pred, target := domainTrackPredicate(filter.Domain); pred != "" {
		where = append(where, pred)
		args = append(args, target, "%."+target)
	}
	where, args = appendSharedIPPredicate(filter, where, args)
	return where, args
}

func appendSharedIPPredicate(filter domain.QueryFilter, where []string, args []interface{}) ([]string, []interface{}) {
	if filter.SharedIP == "" {
		return where, args
	}
	where = append(where, "EXISTS (SELECT 1 FROM json_each(hits.resolved_ips) WHERE json_each.value = ?)")
	args = append(args, filter.SharedIP)
	return where, args
}

func appendSignalPredicates(filter domain.QueryFilter, where []string, args []interface{}) ([]string, []interface{}) {
	for _, sig := range filter.Signals {
		if sig == "" {
			continue
		}
		// Why: A held entry matches by its signal name alone, never by the text of its detail.
		where = append(where, `(signals LIKE ? OR EXISTS (SELECT 1 FROM json_each(hits.held_signals) WHERE json_extract(json_each.value, '$.signal') = ?))`)
		args = append(args, `%"`+sig+`"%`, sig)
	}
	return where, args
}

func domainTrackPredicate(domainFilter string) (predicate, target string) {
	target = domainutil.NormalizeTrackTarget(domainFilter)
	if target == "" {
		return "", ""
	}
	return "(LOWER(domain) = ? OR LOWER(domain) LIKE ?)", target
}

func bookmarkedPredicate(bookmarked *bool) string {
	if bookmarked == nil {
		return ""
	}
	if *bookmarked {
		return "bookmarked = 1"
	}
	return "bookmarked = 0"
}

// Why: As text HIGH < LOW < MED, so severity sorts by its threat rank instead.
const severityRankExpr = "CASE severity WHEN 'HIGH' THEN 3 WHEN 'MED' THEN 2 WHEN 'LOW' THEN 1 ELSE 0 END"

func orderClause(filter domain.QueryFilter) string {
	sortBy := "created_at"
	if filter.SortBy != "" {
		sortBy = sanitizeSortColumn(filter.SortBy)
	}
	sortDir := "DESC"
	if strings.EqualFold(filter.SortDir, "ASC") {
		sortDir = "ASC"
	}
	sortExpr := sortBy
	if sortBy == "severity" {
		sortExpr = severityRankExpr
	}
	// Why: ORDER BY cannot take a bound parameter, so only an allowlisted column and a fixed direction are formatted in.
	return fmt.Sprintf(" ORDER BY %s %s", sortExpr, sortDir)
}

const hitColumnsSQL = `domain, score, severity, keywords, signals, category, issuer, issuer_cn, san_domains,
	cert_not_before, ct_log, profile, session, created_at, updated_at, is_live, resolved_ips, hosting_provider,
	http_status, live_checked_at, bookmarked, base_domain, campaign_id, cert_not_after, logged_at, page_title,
	favicon_sha256, held_signals, last_live_at, browser.cloak, browser.fetched_at, id`

// Why: The cloak verdict lives on the hit's browser page row, read by its primary key, so no hit column copies it.
const selectHitSQL = `SELECT ` + hitColumnsSQL + ` FROM hits
	LEFT JOIN pages AS browser ON browser.hit_id = hits.id AND browser.identity = 'browser'`

func (d *DB) GetHit(ctx context.Context, domainName string) (domain.Hit, error) {
	const query = selectHitSQL + ` WHERE hits.domain = ?`
	hit, _, err := scanHit(d.db.QueryRowContext(ctx, query, domainName))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Hit{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Hit{}, err
	}
	return hit, nil
}

func (d *DB) QueryHits(ctx context.Context, filter domain.QueryFilter) ([]domain.Hit, error) {
	where, args := buildWhereClause(filter)

	query := selectHitSQL
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}

	query += orderClause(filter)

	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
	}
	if filter.Offset > 0 {
		query += " OFFSET ?"
		args = append(args, filter.Offset)
	}

	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying hits: %w", err)
	}
	defer rows.Close()

	var hits []domain.Hit
	for rows.Next() {
		hit, _, err := scanHit(rows)
		if err != nil {
			return nil, err
		}
		hits = append(hits, hit)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating hit rows: %w", err)
	}

	return hits, nil
}

const countByCategorySQL = `SELECT COALESCE(category, ''), COUNT(*) AS n FROM hits`

func (d *DB) CategoryCounts(ctx context.Context, filter domain.QueryFilter) ([]domain.NameCount, error) {
	filter.Category = ""
	where, args := buildWhereClause(filter)

	query := countByCategorySQL
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " GROUP BY category ORDER BY n DESC, category"
	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
	}

	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("counting hits by category: %w", err)
	}
	defer rows.Close()

	var counts []domain.NameCount
	for rows.Next() {
		var nc domain.NameCount
		if err := rows.Scan(&nc.Name, &nc.Count); err != nil {
			return nil, fmt.Errorf("scanning category count: %w", err)
		}
		nc.Name = domainutil.CleanText(nc.Name, domain.MaxTextRunes)
		counts = append(counts, nc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating category counts: %w", err)
	}
	return counts, nil
}

// Holds: Every hit the package returns is scanned here, so its names, issuer, log and title have passed CleanText.
func scanHit(rows interface {
	Scan(dest ...interface{}) error
},
) (domain.Hit, int64, error) {
	var hit domain.Hit
	var id int64
	var severity string
	var keywordsJSON string
	var signalsJSON string
	var sanDomainsJSON string
	var certNotBeforeStr *string
	var createdAtStr string
	var updatedAtStr string
	var isLive int
	var resolvedIPsJSON string
	var liveCheckedAtStr *string
	var bookmarked int
	var campaignID sql.NullInt64
	var certNotAfterStr *string
	var loggedAtStr *string
	var heldJSON string
	var lastLiveAtStr *string
	var cloak *string
	var cloakCheckedAtStr *string

	err := rows.Scan(
		&hit.Domain,
		&hit.Score,
		&severity,
		&keywordsJSON,
		&signalsJSON,
		&hit.Category,
		&hit.Issuer,
		&hit.IssuerCN,
		&sanDomainsJSON,
		&certNotBeforeStr,
		&hit.CTLog,
		&hit.Profile,
		&hit.Session,
		&createdAtStr,
		&updatedAtStr,
		&isLive,
		&resolvedIPsJSON,
		&hit.HostingProvider,
		&hit.HTTPStatus,
		&liveCheckedAtStr,
		&bookmarked,
		&hit.BaseDomain,
		&campaignID,
		&certNotAfterStr,
		&loggedAtStr,
		&hit.PageTitle,
		&hit.FaviconSHA256,
		&heldJSON,
		&lastLiveAtStr,
		&cloak,
		&cloakCheckedAtStr,
		&id,
	)
	if err != nil {
		return domain.Hit{}, 0, fmt.Errorf("scanning hit row: %w", err)
	}

	hit.Severity = domain.Severity(severity)
	hit.CreatedAt = parseTimestamp(createdAtStr)
	hit.UpdatedAt = parseTimestamp(updatedAtStr)
	hit.IsLive = isLive != 0
	hit.Bookmarked = bookmarked != 0
	hit.CampaignID = campaignID.Int64
	hit.CertNotBefore = parseOptionalTimestamp(certNotBeforeStr)
	hit.LiveCheckedAt = parseOptionalTimestamp(liveCheckedAtStr)
	hit.CertNotAfter = parseOptionalTimestamp(certNotAfterStr)
	hit.LoggedAt = parseOptionalTimestamp(loggedAtStr)
	hit.LastLiveAt = parseOptionalTimestamp(lastLiveAtStr)
	setCloak(&hit, cloak, cloakCheckedAtStr)

	if err := json.Unmarshal([]byte(keywordsJSON), &hit.Keywords); err != nil {
		return domain.Hit{}, 0, fmt.Errorf("unmarshaling keywords: %w", err)
	}
	if signalsJSON != "" {
		if err := json.Unmarshal([]byte(signalsJSON), &hit.Signals); err != nil {
			return domain.Hit{}, 0, fmt.Errorf("unmarshaling signals: %w", err)
		}
	}
	if err := json.Unmarshal([]byte(sanDomainsJSON), &hit.SANDomains); err != nil {
		return domain.Hit{}, 0, fmt.Errorf("unmarshaling SAN domains: %w", err)
	}
	if resolvedIPsJSON != "" {
		if err := json.Unmarshal([]byte(resolvedIPsJSON), &hit.ResolvedIPs); err != nil {
			return domain.Hit{}, 0, fmt.Errorf("unmarshaling resolved IPs: %w", err)
		}
	}

	if err := json.Unmarshal([]byte(heldJSON), &hit.Held); err != nil {
		return domain.Hit{}, 0, fmt.Errorf("unmarshaling held signals: %w", err)
	}

	cleanHitText(&hit)
	return hit, id, nil
}

// Does:  Sets the hit's cloak fields from its browser page row: same, or differs with the verdict's reasons; none when not compared.
func setCloak(hit *domain.Hit, verdict, checkedAt *string) {
	if verdict == nil || *verdict == "" {
		return
	}
	hit.Cloak = *verdict
	if *verdict != "same" {
		hit.Cloak = "differs"
		hit.CloakReasons = strings.Split(*verdict, ",")
	}
	hit.CloakCheckedAt = parseOptionalTimestamp(checkedAt)
}

func cleanHitText(hit *domain.Hit) {
	hit.Domain = domainutil.CleanText(hit.Domain, domain.MaxNameRunes)
	hit.BaseDomain = domainutil.CleanText(hit.BaseDomain, domain.MaxNameRunes)
	for i, name := range hit.SANDomains {
		hit.SANDomains[i] = domainutil.CleanText(name, domain.MaxNameRunes)
	}
	hit.Issuer = domainutil.CleanText(hit.Issuer, domain.MaxTextRunes)
	hit.IssuerCN = domainutil.CleanText(hit.IssuerCN, domain.MaxTextRunes)
	hit.CTLog = domainutil.CleanText(hit.CTLog, domain.MaxTextRunes)
	hit.PageTitle = domainutil.CleanText(hit.PageTitle, domain.MaxTextRunes)
	for i := range hit.Held {
		hit.Held[i].Detail = domainutil.CleanText(hit.Held[i].Detail, domain.MaxTextRunes)
	}
	for i, reason := range hit.CloakReasons {
		hit.CloakReasons[i] = domainutil.CleanText(reason, domain.MaxTextRunes)
	}
}

func parseOptionalTimestamp(s *string) time.Time {
	if s == nil {
		return time.Time{}
	}
	return parseTimestamp(*s)
}

func sanitizeSortColumn(col string) string {
	allowed := map[string]string{
		"domain":          "domain",
		"score":           "score",
		"severity":        "severity",
		"keywords":        "keywords",
		"session":         "session",
		"created_at":      "created_at",
		"updated_at":      "updated_at",
		"ct_log":          "ct_log",
		"profile":         "profile",
		"category":        "category",
		"is_live":         "is_live",
		"bookmarked":      "bookmarked",
		"http_status":     "http_status",
		"live_checked_at": "live_checked_at",
		"base_domain":     "base_domain",
		"resolved_ips":    "resolved_ips",
		// Why: The Explorer's Issuer column shows IssuerCN, so "issuer" sorts by issuer_cn.
		"issuer": "issuer_cn",
	}
	if safe, ok := allowed[strings.ToLower(col)]; ok {
		return safe
	}
	return "created_at"
}

func (d *DB) SetBookmark(ctx context.Context, domain string, bookmarked bool) error {
	val := 0
	if bookmarked {
		val = 1
	}
	_, err := d.db.ExecContext(ctx, "UPDATE hits SET bookmarked = ? WHERE domain = ?", val, domain)
	if err != nil {
		return fmt.Errorf("setting bookmark for %s: %w", domain, err)
	}
	return nil
}

func (d *DB) DeleteHit(ctx context.Context, domain string) error {
	_, err := d.db.ExecContext(ctx, "DELETE FROM hits WHERE domain = ?", domain)
	if err != nil {
		return fmt.Errorf("deleting hit for %s: %w", domain, err)
	}
	return nil
}

func (d *DB) DeleteHits(ctx context.Context, domains []string) error {
	if len(domains) == 0 {
		return nil
	}

	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning delete transaction: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // rollback after commit is a no-op

	placeholders := make([]string, len(domains))
	args := make([]interface{}, len(domains))
	for i, dom := range domains {
		placeholders[i] = "?"
		args[i] = dom
	}

	query := "DELETE FROM hits WHERE domain IN (" + strings.Join(placeholders, ",") + ")" //nolint:gosec // placeholders are literal "?", values are parameterized
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("deleting %d hits: %w", len(domains), err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing delete transaction: %w", err)
	}
	return nil
}

func (d *DB) CountByBaseDomain(ctx context.Context, baseDomain string) (int, error) {
	var count int
	err := d.db.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM hits WHERE base_domain = ?", baseDomain,
	).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("counting hits for base domain %s: %w", baseDomain, err)
	}
	return count, nil
}

func (d *DB) QueryHitsByBaseDomain(ctx context.Context, baseDomain string) ([]domain.Hit, error) {
	return d.QueryHits(ctx, domain.QueryFilter{BaseDomain: baseDomain})
}

func (d *DB) UpdateEnrichment(ctx context.Context, domain string, isLive bool, resolvedIPs []string, hostingProvider string, httpStatus int) error {
	ipsJSON, err := json.Marshal(resolvedIPs)
	if err != nil {
		return fmt.Errorf("marshaling resolved IPs: %w", err)
	}

	isLiveInt := 0
	if isLive {
		isLiveInt = 1
	}

	now := time.Now().UTC().Format(timestampFormat)

	const query = `UPDATE hits SET is_live = ?1, resolved_ips = ?2, hosting_provider = ?3, http_status = ?4,
		live_checked_at = ?5, last_live_at = CASE WHEN ?1 = 1 THEN ?5 ELSE last_live_at END WHERE domain = ?6`
	_, err = d.db.ExecContext(ctx, query, isLiveInt, string(ipsJSON), hostingProvider, httpStatus, now, domain)
	if err != nil {
		return fmt.Errorf("updating enrichment for %s: %w", domain, err)
	}
	return nil
}

func (d *DB) UpdateFingerprint(ctx context.Context, domainName, title, faviconSHA256 string) error {
	const query = `UPDATE hits SET page_title = ?, favicon_sha256 = ? WHERE domain = ?`
	if _, err := d.db.ExecContext(ctx, query, title, faviconSHA256, domainName); err != nil {
		return fmt.Errorf("updating fingerprint for %s: %w", domainName, err)
	}
	return nil
}
