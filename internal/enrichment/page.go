// Does:  Reads a hit's page under the tool or the browser identity, paces page reads per address, and turns the reads into page rows, saved bytes and facts.
// Holds: With page saving or the cloak check on, no page request leaves the hit's registrable domain and no body is read past pagestore.MaxPageBytes.

package enrichment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ul0gic/ctsnare/internal/anatomy"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
	"github.com/ul0gic/ctsnare/internal/kitrule"
	"github.com/ul0gic/ctsnare/internal/link"
	"github.com/ul0gic/ctsnare/internal/pagestore"
)

const (
	MaxHitsReadPerAddr = 10
	AddrWindow         = time.Minute
)

const (
	browserAccept   = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
	browserLanguage = "en-US,en;q=0.9"
)

// Why: The same three hops the probe client follows before it returns the last response unfollowed.
const maxPageRedirects = 3

type pageRead struct {
	page      anatomy.Page
	truncated bool
	at        time.Time
}

// Does:  Issues one page read: contained follows a redirect only inside the hit's registrable domain and reads up to the page store's cap.
func (e *Enricher) readPage(ctx context.Context, host, rootURL string, browser, contained bool) (pageRead, error) {
	client, limit := e.httpClient, int64(domain.MaxPageBytes)
	if contained {
		client, limit = e.pageClient, pagestore.MaxPageBytes
	}
	own := domainutil.BaseDomain(host)
	target := rootURL
	for hop := 0; ; hop++ {
		resp, err := pageGET(ctx, client, target, e.browserAgent(browser))
		if err != nil {
			return pageRead{}, err
		}
		location := ""
		if contained {
			follow, leaves := redirectStep(resp, own)
			if follow != "" && hop < maxPageRedirects {
				resp.Body.Close()
				target = follow
				continue
			}
			location = leaves
		}
		return finishRead(resp, host, location, limit), nil
	}
}

// Does:  Decides a contained read's redirect: a target inside the registrable domain to follow, or one that leaves it to report as the location.
func redirectStep(resp *http.Response, own string) (follow, leaves string) {
	next, ok := redirectTarget(resp)
	if !ok {
		return "", ""
	}
	if (next.Scheme == "https" || next.Scheme == "http") && domainutil.BaseDomain(next.Hostname()) == own {
		return next.String(), ""
	}
	return "", next.String()
}

// Does:  Reads at most limit bytes of the body and closes it; a body cut short by an error keeps the bytes read before it.
func finishRead(resp *http.Response, host, location string, limit int64) pageRead {
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	resp.Body.Close()
	if err != nil {
		slog.Debug("page body cut short", "domain", host, "error", err)
	}
	truncated := int64(len(body)) > limit
	if truncated {
		body = body[:limit]
	}
	return pageRead{
		page:      anatomy.Page{Host: host, FinalURL: resp.Request.URL.String(), Location: location, Status: resp.StatusCode, Body: body},
		truncated: truncated,
		at:        time.Now(),
	}
}

func (e *Enricher) browserAgent(browser bool) string {
	if browser {
		return e.opts.CloakUserAgent
	}
	return ""
}

// Does:  Sends a GET under the tool identity, or under the browser identity when agent is set.
func pageGET(ctx context.Context, client *http.Client, rawURL, agent string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if agent == "" {
		req.Header.Set("User-Agent", userAgent)
		return client.Do(req)
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept", browserAccept)
	req.Header.Set("Accept-Language", browserLanguage)
	return client.Do(req)
}

func redirectTarget(resp *http.Response) (*url.URL, bool) {
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return nil, false
	}
	loc := resp.Header.Get("Location")
	if loc == "" {
		return nil, false
	}
	next, err := resp.Request.URL.Parse(loc)
	if err != nil {
		return nil, false
	}
	return next, true
}

// Does:  Counts the hits given a page read per resolved address within one window.
type addrBudget struct {
	mu     sync.Mutex
	start  time.Time
	counts map[string]int
}

// Does:  Reports whether a hit may have its page read, and counts it against each of its addresses when it may.
func (b *addrBudget) allow(ips []string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if now.Sub(b.start) >= AddrWindow {
		b.start = now
		clear(b.counts)
	}
	for _, ip := range ips {
		if b.counts[ip] >= MaxHitsReadPerAddr {
			return false
		}
	}
	for _, ip := range ips {
		b.counts[ip]++
	}
	return true
}

// Does:  Holds the page counts of one run and which once-per-run lines were already written.
type pageCounts struct {
	saved, notSaved, paced         atomic.Int64
	fullSaid, failSaid, pacingSaid atomic.Bool
}

func (c *pageCounts) pacedHit() {
	c.paced.Add(1)
	if c.pacingSaid.CompareAndSwap(false, true) {
		fmt.Fprintln(os.Stderr, "page reads paced: over 10 hits a minute on one address; the rest are probed and not read")
	}
}

// Does:  Gives the page counts of the run so far: saved, not saved and paced.
func (e *Enricher) PageCounts() (saved, notSaved, paced int64) {
	return e.pages.saved.Load(), e.pages.notSaved.Load(), e.pages.paced.Load()
}

// Does:  Keeps one probe's facts, each value once and at most link.MaxPerHit of a kind, in the order added.
type factList struct {
	facts  []link.Fact
	seen   map[link.Fact]bool
	byKind map[link.Kind]int
}

func newFactList() *factList {
	return &factList{seen: map[link.Fact]bool{}, byKind: map[link.Kind]int{}}
}

// Does:  Adds one value; false when link.New refuses it or its kind is already at link.MaxPerHit, so the caller counts it dropped.
func (l *factList) add(kind link.Kind, value string) bool {
	f, ok := link.New(kind, value)
	if !ok {
		return false
	}
	if l.seen[f] {
		return true
	}
	if l.byKind[kind] >= link.MaxPerHit {
		return false
	}
	l.seen[f] = true
	l.byKind[kind]++
	l.facts = append(l.facts, f)
	return true
}

// Does:  Reads one response's summary and, when extract is set and the page is the hit's own, its page and kit facts; returns the values not kept.
func (e *Enricher) digest(r pageRead, extract bool, facts *factList) (anatomy.Summary, int) {
	summary, found, dropped := anatomy.Read(r.page)
	if !extract {
		return summary, 0
	}
	for _, f := range found {
		if !facts.add(link.Kind(f.Kind), f.Value) {
			dropped++
		}
	}
	if e.opts.Rules == nil || summary.FinalBaseDomain != domainutil.BaseDomain(r.page.Host) {
		return summary, dropped
	}
	for _, title := range e.opts.Rules.Match(kitrule.FieldsOf(r.page.Host, r.page.Body)) {
		if !facts.add(link.KindKit, title) {
			dropped++
		}
	}
	return summary, dropped
}

// Does:  Writes the page row of one read, saving its bytes first when page saving is on.
func (e *Enricher) savePage(ctx context.Context, r pageRead, identity string, summary anatomy.Summary, dropped int, cloak anatomy.Verdict) {
	rec := domain.PageRecord{
		Domain:         r.page.Host,
		Identity:       identity,
		FetchedAt:      r.at,
		Status:         r.page.Status,
		FinalHost:      summary.FinalHost,
		Title:          summary.Title,
		PasswordFields: summary.PasswordFields,
		SHA256:         e.putPage(r.page.Body),
		Size:           int64(len(r.page.Body)),
		Truncated:      r.truncated,
		FactsDropped:   dropped,
		Cloak:          string(cloak),
	}
	if err := e.opts.PageRecords.SavePage(ctx, rec); err != nil {
		slog.Warn("page row not stored", "domain", rec.Domain, "error", err)
	}
}

// Does:  Saves a body in the page store when there is one and returns its hash; a refused or failed save is counted and said once.
func (e *Enricher) putPage(body []byte) string {
	if e.opts.Pages == nil {
		sum := sha256.Sum256(body)
		return hex.EncodeToString(sum[:])
	}
	hash, saved, err := e.opts.Pages.Put(body)
	switch {
	case err != nil:
		e.pages.notSaved.Add(1)
		if e.pages.failSaid.CompareAndSwap(false, true) {
			fmt.Fprintln(os.Stderr, "page not saved: a write failed; pages are still read")
		}
	case !saved:
		e.pages.notSaved.Add(1)
		if e.pages.fullSaid.CompareAndSwap(false, true) {
			fmt.Fprintf(os.Stderr, "page store full (%s): pages are read and not saved\n", e.storeCap())
		}
	default:
		e.pages.saved.Add(1)
	}
	return hash
}

func (e *Enricher) storeCap() string {
	st, err := e.opts.Pages.Stats()
	if err == nil && st.Files >= pagestore.MaxStoreFiles {
		return fmt.Sprintf("%d files", pagestore.MaxStoreFiles)
	}
	return binarySize(st.MaxBytes)
}

func binarySize(n int64) string {
	units := [...]string{"KiB", "MiB", "GiB", "TiB"}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	v := float64(n) / 1024
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
