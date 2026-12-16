// Does:  Groups stored hits by shared resolved IP into clusters for the network view, with each cluster's most common category.
// Holds: Clusters are ordered by domain count and top score, both descending, then by IP; one hosted on a CDN edge is never returned.

package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

const minClusterSize = 2

const clusterSampleLimit = 5

// Why: A CDN edge IP serves thousands of unrelated sites, so sharing one says nothing about who runs them.
var cdnEdgeProviders = map[string]bool{
	"cloudflare": true,
	"fastly":     true,
	"akamai":     true,
}

func isCDNEdge(provider string) bool {
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "" {
		return false
	}
	for edge := range cdnEdgeProviders {
		if strings.Contains(p, edge) {
			return true
		}
	}
	return false
}

func (d *DB) NetworkClusters(ctx context.Context) ([]domain.NetworkCluster, error) {
	// Why: ROW_NUMBER() needs SQLite 3.25 and aggregate ORDER BY 3.44 (windowfunctions.html, release log 3.44.0).
	const query = `
		WITH m AS (
			SELECT
				je.value AS ip,
				h.domain AS domain,
				h.score AS score,
				h.cert_not_before AS cert_not_before,
				COALESCE(h.category, '') AS category,
				MAX(h.is_live) AS is_live_max
			FROM hits h, json_each(h.resolved_ips) je
			WHERE je.value != ''
			GROUP BY je.value, h.domain
		),
		cl AS (
			SELECT
				ip,
				COUNT(DISTINCT domain) AS domain_count,
				SUM(is_live_max) AS live_count,
				MAX(score) AS max_score,
				MIN(cert_not_before) AS first_seen,
				MAX(cert_not_before) AS last_seen
			FROM m
			GROUP BY ip
			HAVING COUNT(DISTINCT domain) >= ?
		),
		ranked AS (
			SELECT
				ip,
				domain,
				ROW_NUMBER() OVER (PARTITION BY ip ORDER BY score DESC, domain ASC) AS rn
			FROM m
			WHERE ip IN (SELECT ip FROM cl)
		),
		cat AS (
			SELECT
				ip,
				category,
				ROW_NUMBER() OVER (PARTITION BY ip ORDER BY COUNT(*) DESC, category ASC) AS rn
			FROM m
			WHERE ip IN (SELECT ip FROM cl)
			GROUP BY ip, category
		),
		sample AS (
			SELECT ip, json_group_array(domain ORDER BY rn) AS domains
			FROM ranked
			WHERE rn <= ?
			GROUP BY ip
		)
		SELECT
			cl.ip,
			cl.domain_count,
			cl.live_count,
			cl.max_score,
			cl.first_seen,
			cl.last_seen,
			COALESCE(
				(SELECT hosting_provider FROM (
					SELECT h2.hosting_provider, COUNT(*) AS c
					FROM hits h2, json_each(h2.resolved_ips) je2
					WHERE je2.value = cl.ip AND h2.hosting_provider != ''
					GROUP BY h2.hosting_provider
					ORDER BY c DESC
					LIMIT 1
				)),
				''
			) AS provider,
			sample.domains,
			COALESCE(cat.category, '') AS category
		FROM cl
		JOIN sample ON sample.ip = cl.ip
		LEFT JOIN cat ON cat.ip = cl.ip AND cat.rn = 1
		ORDER BY cl.domain_count DESC, cl.max_score DESC, cl.ip ASC`

	rows, err := d.db.QueryContext(ctx, query, minClusterSize, clusterSampleLimit)
	if err != nil {
		return nil, fmt.Errorf("querying network clusters: %w", err)
	}
	defer rows.Close()

	var clusters []domain.NetworkCluster
	for rows.Next() {
		var (
			c          domain.NetworkCluster
			firstStr   *string
			lastStr    *string
			liveCount  int
			sampleJSON string
		)
		if err := rows.Scan(&c.IP, &c.DomainCount, &liveCount, &c.MaxScore, &firstStr, &lastStr, &c.HostingProvider, &sampleJSON, &c.Category); err != nil {
			return nil, fmt.Errorf("scanning network cluster: %w", err)
		}
		if isCDNEdge(c.HostingProvider) {
			continue
		}
		c.LiveCount = liveCount
		c.Category = domainutil.CleanText(c.Category, domain.MaxTextRunes)
		if firstStr != nil {
			c.FirstSeen = parseTimestamp(*firstStr)
		}
		if lastStr != nil {
			c.LastSeen = parseTimestamp(*lastStr)
		}
		if err := json.Unmarshal([]byte(sampleJSON), &c.SampleDomains); err != nil {
			return nil, fmt.Errorf("unmarshaling cluster sample for %s: %w", c.IP, err)
		}
		for i, name := range c.SampleDomains {
			c.SampleDomains[i] = domainutil.CleanText(name, domain.MaxNameRunes)
		}

		clusters = append(clusters, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating network cluster rows: %w", err)
	}

	return clusters, nil
}
