// Does:  Runs the rate-limited worker pool that probes stored names for DNS, hosting, liveness, and on first contact the page work, networks and nameservers.
// Holds: At most maxWorkers probes run at once, at most 5 probes and page reads start a second, and a full queue drops a name, never blocks.

package enrichment

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/ul0gic/ctsnare/internal/anatomy"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/kitrule"
	"github.com/ul0gic/ctsnare/internal/link"
	"github.com/ul0gic/ctsnare/internal/netmap"
	"github.com/ul0gic/ctsnare/internal/pagestore"
)

type EnrichResult struct {
	Domain          string
	IsLive          bool
	ResolvedIPs     []string
	HostingProvider string
	HTTPStatus      int
	Error           error
	Reprobe         bool
	PageTitle       string
	FaviconSHA256   string

	// Does:  Holds the network, nameserver, page and kit facts this probe found, each built with link.New.
	Facts []link.Fact

	// Does:  Holds the cloak verdict of the browser read against the tool read, empty when not compared.
	Cloak string
}

type Options struct {
	AllowPrivate bool

	Fingerprints domain.FingerprintStore

	// Does:  Switches page saving and extraction on when non-nil.
	Pages *pagestore.Store

	PageRecords domain.PageStore

	Rules *kitrule.Set

	Networks *netmap.Table

	Nameservers bool

	CloakCheck bool

	CloakUserAgent string

	// Does:  Answers whether a re-probed hit was ever live; nil leaves a re-probe as the liveness probe alone.
	Live domain.LiveReader
}

const maxWorkers = 5

const queueCapacity = 1000

type probeJob struct {
	domainName string
	reprobe    bool
}

type Enricher struct {
	store      domain.Store
	httpClient *http.Client
	limiter    *rate.Limiter
	resultCh   chan<- EnrichResult
	queue      chan probeJob
	wg         sync.WaitGroup
	opts       Options

	// Does:  Reads pages without following any redirect, so the page read decides each hop.
	pageClient *http.Client
	budget     addrBudget
	pages      pageCounts
}

func NewEnricher(store domain.Store, enrichCh chan<- EnrichResult, opts Options) *Enricher {
	transport := newProbeTransport(opts.AllowPrivate)
	return &Enricher{
		store: store,
		pageClient: &http.Client{
			Timeout:   5 * time.Second,
			Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		budget: addrBudget{counts: map[string]int{}},
		httpClient: &http.Client{
			Timeout:   5 * time.Second,
			Transport: transport,
			// Why: Per net/http, ErrUseLastResponse returns the last response unfollowed, so a redirect chain costs at most 3 requests.
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= 3 {
					return http.ErrUseLastResponse
				}
				return nil
			},
		},
		limiter:  rate.NewLimiter(rate.Limit(5), maxWorkers),
		resultCh: enrichCh,
		queue:    make(chan probeJob, queueCapacity),
		opts:     opts,
	}
}

func (e *Enricher) Enqueue(domainName string) {
	e.enqueue(probeJob{domainName: domainName})
}

func (e *Enricher) EnqueueReprobe(domainName string) {
	e.enqueue(probeJob{domainName: domainName, reprobe: true})
}

func (e *Enricher) enqueue(job probeJob) {
	select {
	case e.queue <- job:
	default:
		slog.Warn("enrichment queue full, dropping domain", "domain", job.domainName)
	}
}

func (e *Enricher) Run(ctx context.Context) error {
	for i := 0; i < maxWorkers; i++ {
		e.wg.Add(1)
		go e.worker(ctx)
	}

	<-ctx.Done()
	e.wg.Wait()
	return ctx.Err()
}

func (e *Enricher) worker(ctx context.Context) {
	defer e.wg.Done()

	for {
		select {
		case <-ctx.Done():
			return
		case job, ok := <-e.queue:
			if !ok {
				return
			}
			if err := e.limiter.Wait(ctx); err != nil {
				return
			}
			e.probe(ctx, job)
		}
	}
}

// Holds: Page work runs only on the probe that first finds the hit live, and the address budget is asked before any page request.
func (e *Enricher) probe(ctx context.Context, job probeJob) {
	domainName := job.domainName
	result := EnrichResult{Domain: domainName, Reprobe: job.reprobe}

	ips, provider, err := ResolveDomain(ctx, domainName)
	if err != nil {
		slog.Debug("DNS resolution failed", "domain", domainName, "error", err)
	}
	result.ResolvedIPs = ips
	result.HostingProvider = provider

	firstContact := e.firstContact(ctx, job)
	reads := e.mayRead(firstContact, ips)
	browser, rootURL := e.liveness(ctx, reads, &result)

	if err := e.store.UpdateEnrichment(ctx, domainName, result.IsLive, result.ResolvedIPs, result.HostingProvider, result.HTTPStatus); err != nil {
		result.Error = err
		slog.Warn("failed to persist enrichment", "domain", domainName, "error", err)
	}

	facts := newFactList()
	if result.IsLive && firstContact {
		e.pageWork(ctx, rootURL, browser, reads, facts, &result)
	}
	e.contactFacts(ctx, job, firstContact && result.IsLive, ips, facts)
	result.Facts = facts.facts

	select {
	case e.resultCh <- result:
	case <-ctx.Done():
	}
}

// Does:  Reports whether this probe reads pages for saving or the cloak check; a hit the address budget refuses is counted paced and read as if both were off.
func (e *Enricher) mayRead(firstContact bool, ips []string) bool {
	if !firstContact || (e.opts.Pages == nil && !e.opts.CloakCheck) {
		return false
	}
	if e.budget.allow(ips, time.Now()) {
		return true
	}
	e.pages.pacedHit()
	return false
}

// Does:  Decides liveness: the browser read when the cloak check reads this hit, the HEAD probe otherwise; gives the browser read and the root that answered.
func (e *Enricher) liveness(ctx context.Context, reads bool, result *EnrichResult) (*pageRead, string) {
	if reads && e.opts.CloakCheck {
		browser, rootURL := e.browserProbe(ctx, result.Domain)
		if browser != nil {
			result.IsLive = true
			result.HTTPStatus = browser.page.Status
		}
		return browser, rootURL
	}
	rootURL, status, live, err := probeLiveness(ctx, e.httpClient, result.Domain)
	if err != nil {
		slog.Debug("HTTP probe failed", "domain", result.Domain, "error", err)
	}
	result.HTTPStatus, result.IsLive = status, live
	return nil, rootURL
}

// Does:  Adds the network facts on a first probe and on the re-probe that first finds the hit live, and the nameservers on a first probe.
func (e *Enricher) contactFacts(ctx context.Context, job probeJob, firstLive bool, ips []string, facts *factList) {
	if !job.reprobe || firstLive {
		e.networkFacts(ips, facts)
	}
	if job.reprobe || !e.opts.Nameservers {
		return
	}
	for _, host := range lookupNameservers(ctx, job.domainName) {
		facts.add(link.KindNS, host)
	}
}

// Does:  Reports whether this probe is the hit's first contact: any first probe, and a re-probe of a hit no probe has found live.
func (e *Enricher) firstContact(ctx context.Context, job probeJob) bool {
	if !job.reprobe || e.opts.Live == nil {
		return true
	}
	ever, err := e.opts.Live.EverLive(ctx, job.domainName)
	if err != nil {
		slog.Debug("live history not read", "domain", job.domainName, "error", err)
		return false
	}
	return !ever
}

// Does:  Reads the root under the browser identity over each scheme in turn; the first answer is the liveness answer.
func (e *Enricher) browserProbe(ctx context.Context, domainName string) (*pageRead, string) {
	for _, scheme := range probeSchemes {
		rootURL := scheme + "://" + domainName + "/"
		r, err := e.readPage(ctx, domainName, rootURL, true, true)
		if err == nil {
			return &r, rootURL
		}
		slog.Debug("browser read failed", "domain", domainName, "error", err)
	}
	return nil, ""
}

// Does:  Runs a live hit's page work: the tool read and favicon as asked, then page rows, saved bytes, page and kit facts, the verdict and the fingerprint.
func (e *Enricher) pageWork(ctx context.Context, rootURL string, browser *pageRead, reads bool, facts *factList, result *EnrichResult) {
	tool, faviconHash, ok := e.toolReads(ctx, rootURL, reads, result.Domain)
	if !ok {
		return
	}
	toolSum := e.recordPages(ctx, browser, tool, reads, facts, result)
	if e.opts.Fingerprints == nil {
		return
	}
	result.PageTitle = toolSum.Title
	result.FaviconSHA256 = faviconHash
	if err := e.opts.Fingerprints.UpdateFingerprint(ctx, result.Domain, result.PageTitle, faviconHash); err != nil {
		result.Error = errors.Join(result.Error, err)
		slog.Warn("failed to persist fingerprint", "domain", result.Domain, "error", err)
	}
}

// Does:  Reads the root under the tool identity and the favicon, as fingerprinting and page reads ask; ok is false when the run stopped while waiting.
func (e *Enricher) toolReads(ctx context.Context, rootURL string, reads bool, name string) (tool *pageRead, faviconHash string, ok bool) {
	fingerprint := e.opts.Fingerprints != nil
	if fingerprint || reads {
		if e.limiter.Wait(ctx) != nil {
			return nil, "", false
		}
		r, err := e.readPage(ctx, name, rootURL, false, reads)
		if err != nil {
			slog.Debug("page read failed", "domain", name, "error", err)
		} else {
			tool = &r
		}
	}
	if !fingerprint {
		return tool, "", true
	}
	if e.limiter.Wait(ctx) != nil {
		return nil, "", false
	}
	hash, err := faviconSHA256(ctx, e.httpClient, rootURL)
	if err != nil {
		slog.Debug("favicon read failed", "domain", name, "error", err)
	}
	return tool, hash, true
}

// Does:  Digests each read into facts, writes its page row when rows are kept, and sets the verdict; gives the tool read's summary.
func (e *Enricher) recordPages(ctx context.Context, browser, tool *pageRead, reads bool, facts *factList, result *EnrichResult) anatomy.Summary {
	extract := reads && e.opts.Pages != nil
	keep := reads && e.opts.PageRecords != nil
	var browserSum, toolSum anatomy.Summary
	var browserDropped, toolDropped int
	if browser != nil {
		browserSum, browserDropped = e.digest(*browser, extract, facts)
	}
	if tool != nil {
		toolSum, toolDropped = e.digest(*tool, extract, facts)
	}
	if keep && browser != nil {
		verdict := verdictOf(browserSum, toolSum, tool != nil)
		result.Cloak = string(verdict)
		e.savePage(ctx, *browser, domain.IdentityBrowser, browserSum, browserDropped, verdict)
	}
	if keep && tool != nil {
		e.savePage(ctx, *tool, domain.IdentityTool, toolSum, toolDropped, "")
	}
	return toolSum
}

// Why: A tool read that got no response is no different page, so the verdict stays empty.
func verdictOf(browser, tool anatomy.Summary, toolAnswered bool) anatomy.Verdict {
	if !toolAnswered {
		return ""
	}
	return anatomy.Compare(browser, tool)
}

// Does:  Adds one asn fact per distinct network of the resolved addresses, when a network table is loaded.
func (e *Enricher) networkFacts(ips []string, facts *factList) {
	if e.opts.Networks == nil {
		return
	}
	for _, ip := range ips {
		addr, err := netip.ParseAddr(ip)
		if err != nil {
			continue
		}
		if n, ok := e.opts.Networks.Lookup(addr); ok {
			facts.add(link.KindASN, "AS"+strconv.FormatUint(uint64(n.Number), 10))
		}
	}
}
