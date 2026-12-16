// Does:  Writes the hits a filter selects as JSON Lines or as CSV with a header row.
// Holds: An export covers every hit the filter matches whatever its limit or offset; CSV records follow the header and no remote cell starts a formula.

package storage

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

func (d *DB) ExportJSONL(ctx context.Context, w io.Writer, filter domain.QueryFilter) error {
	filter.Limit = 0
	filter.Offset = 0

	hits, err := d.QueryHits(ctx, filter)
	if err != nil {
		return fmt.Errorf("querying hits for JSONL export: %w", err)
	}

	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, hit := range hits {
		if err := enc.Encode(hit); err != nil {
			return fmt.Errorf("encoding hit to JSONL: %w", err)
		}
	}

	return nil
}

func (d *DB) ExportCSV(ctx context.Context, w io.Writer, filter domain.QueryFilter) error {
	filter.Limit = 0
	filter.Offset = 0

	hits, err := d.QueryHits(ctx, filter)
	if err != nil {
		return fmt.Errorf("querying hits for CSV export: %w", err)
	}

	cw := csv.NewWriter(w)
	defer cw.Flush()

	header := []string{
		"domain", "score", "severity", "keywords", "signals", "category",
		"issuer", "issuer_cn",
		"san_domains", "cert_not_before", "ct_log", "profile", "session",
		"created_at", "updated_at",
		"is_live", "resolved_ips", "hosting_provider", "http_status",
		"live_checked_at", "bookmarked", "base_domain",
		"campaign_id", "cert_not_after", "logged_at", "page_title", "favicon_sha256",
		"held",
	}
	if err := cw.Write(header); err != nil {
		return fmt.Errorf("writing CSV header: %w", err)
	}

	for _, hit := range hits {
		if err := cw.Write(csvRecord(hit)); err != nil {
			return fmt.Errorf("writing CSV row: %w", err)
		}
	}

	return nil
}

func csvRecord(hit domain.Hit) []string {
	campaignID := ""
	if hit.CampaignID != 0 {
		campaignID = strconv.FormatInt(hit.CampaignID, 10)
	}
	return []string{
		domainutil.CSVCell(hit.Domain),
		strconv.Itoa(hit.Score),
		string(hit.Severity),
		strings.Join(hit.Keywords, ";"),
		strings.Join(hit.Signals, ";"),
		hit.Category,
		domainutil.CSVCell(hit.Issuer),
		domainutil.CSVCell(hit.IssuerCN),
		domainutil.CSVCell(strings.Join(hit.SANDomains, ";")),
		hit.CertNotBefore.UTC().Format(timestampFormat),
		domainutil.CSVCell(hit.CTLog),
		hit.Profile,
		hit.Session,
		hit.CreatedAt.UTC().Format(timestampFormat),
		hit.UpdatedAt.UTC().Format(timestampFormat),
		strconv.FormatBool(hit.IsLive),
		strings.Join(hit.ResolvedIPs, ";"),
		hit.HostingProvider,
		strconv.Itoa(hit.HTTPStatus),
		csvTime(hit.LiveCheckedAt),
		strconv.FormatBool(hit.Bookmarked),
		domainutil.CSVCell(hit.BaseDomain),
		campaignID,
		csvTime(hit.CertNotAfter),
		csvTime(hit.LoggedAt),
		domainutil.CSVCell(hit.PageTitle),
		hit.FaviconSHA256,
		heldNames(hit.Held),
	}
}

func heldNames(held []domain.SignalPoint) string {
	names := make([]string, len(held))
	for i, p := range held {
		names[i] = p.Signal
	}
	return domainutil.CSVCell(strings.Join(names, ";"))
}

func csvTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timestampFormat)
}
