// Does:  Assembles one watch run for the headless and the TUI path alike: the log set, pollers, probing and its stores, facts, the campaign and pattern passes, re-probes and alerts.
// Holds: Only hits RecordHits created are probed or announced as new, and no enricher or enrichment store is opened when enrichment is disabled.

package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ul0gic/ctsnare/internal/alert"
	"github.com/ul0gic/ctsnare/internal/campaign"
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/enrichment"
	"github.com/ul0gic/ctsnare/internal/fetch"
	"github.com/ul0gic/ctsnare/internal/firstseen"
	"github.com/ul0gic/ctsnare/internal/kitrule"
	"github.com/ul0gic/ctsnare/internal/link"
	"github.com/ul0gic/ctsnare/internal/loglist"
	"github.com/ul0gic/ctsnare/internal/netmap"
	"github.com/ul0gic/ctsnare/internal/pagestore"
	"github.com/ul0gic/ctsnare/internal/pattern"
	"github.com/ul0gic/ctsnare/internal/poller"
	"github.com/ul0gic/ctsnare/internal/scoring"
)

// Why: A burst stored at any moment is in a pass within 60 s, inside the 90 s it may take to become a campaign.
const campaignEvery = time.Minute

const (
	reprobeEvery = time.Minute
	// Why: 60 names a minute is one probe a second, a fifth of the enricher's rate limit.
	reprobeBatch = 60
)

const httpTimeout = 30 * time.Second

type Store interface {
	domain.Store
	domain.HitRecorder
	domain.CursorStore
	domain.CampaignStore
	domain.ReprobeStore
	domain.FingerprintStore
	link.Store
	pattern.Store
	domain.PageStore
	domain.LiveReader
	domain.SignalHolder
	domain.FactAccess
}

const firstSeenFile = "firstseen.set"

type Settings struct {
	Config       *config.Config
	Store        Store
	Scorer       domain.Scorer
	Profile      *domain.Profile
	Version      string
	Session      string
	TrackDomains []string
}

// Does:  Holds the channels the TUI reads; every one is nil on a headless run, and Results is nil without enrichment.
type Feeds struct {
	Hits     chan domain.Hit
	Stats    chan poller.PollStats
	Discards chan string
	Results  chan enrichment.EnrichResult
}

type Pipeline struct {
	s       Settings
	logs    loglist.Result
	feeds   Feeds
	notices []string
	links   link.Params

	manager    *poller.Manager
	enricher   *enrichment.Enricher
	results    chan enrichment.EnrichResult
	engine     *campaign.Engine
	params     campaign.Params
	dispatcher *alert.Dispatcher
	newHits    chan domain.Hit

	patternEngine *pattern.Engine
	patterns      *pattern.Set
	patternsMu    sync.Mutex
	// Does:  Maps each armed pattern's id to the campaign it was learned from.
	patternCampaigns map[int64]int64

	firstSeen *firstseen.Set
	pages     *pagestore.Store

	neighbourhoodSaid atomic.Bool

	cancel     context.CancelFunc
	workers    sync.WaitGroup
	consumed   chan struct{}
	stopAlerts context.CancelFunc
	alertsDone chan struct{}
}

// Does:  Opens the stores enrichment uses, decides the log set and builds every part the configuration asks for; nothing runs until Start.
// Holds: A refused page store or rule path fails before any request, and every store opened is closed when New fails.
func New(ctx context.Context, s Settings, withFeeds bool) (_ *Pipeline, err error) {
	cfg := s.Config
	p := &Pipeline{s: s, newHits: make(chan domain.Hit, 256)}
	defer func() {
		if err != nil {
			p.closeStores()
		}
	}()
	if p.links, err = link.NewParams(cfg.Links.Quiet, cfg.Links.Ignore); err != nil {
		return nil, err
	}

	var opts enrichment.Options
	if !cfg.Enrichment.Disabled {
		if opts, err = p.enrichmentOptions(); err != nil {
			return nil, err
		}
	}

	if err = p.loadLogs(ctx); err != nil {
		return nil, err
	}
	if withFeeds {
		p.feeds = Feeds{
			Hits:     make(chan domain.Hit, 256),
			Stats:    make(chan poller.PollStats, 64),
			Discards: make(chan string, 256),
		}
	}
	if !cfg.Enrichment.Disabled {
		p.buildEnricher(opts, withFeeds)
	}
	if err = p.buildCampaigns(ctx); err != nil {
		return nil, err
	}

	if err = p.buildAlerts(); err != nil {
		return nil, err
	}

	firstSeen := p.openFirstSeen()

	logClient := fetch.New(fetch.UserAgent(s.Version, cfg.Logs.Contact), httpTimeout)
	p.manager = poller.NewManager(p.logs.Logs, logClient, s.Store, poller.Settings{
		Scorer:       s.Scorer,
		Profile:      s.Profile,
		BatchSize:    cfg.BatchSize,
		PollInterval: cfg.PollInterval,
		Backtrack:    cfg.Backtrack,
		CatchupMax:   cfg.Logs.CatchupMax,
		MinScore:     cfg.MinScore,
		Session:      s.Session,
		TrackDomains: s.TrackDomains,
		ContactSet:   cfg.Logs.Contact != "",
		Sink:         p.addFacts,
		Patterns:     p.patterns,
		FirstSeen:    firstSeen,
	})
	return p, nil
}

// Does:  Builds the alert dispatcher; it is kept only when a sink is configured.
func (p *Pipeline) buildAlerts() error {
	dispatcher, err := alert.New(p.s.Config.Alerts, p.s.Version)
	if err != nil {
		return err
	}
	if dispatcher.Enabled() {
		p.dispatcher = dispatcher
	}
	return nil
}

func (p *Pipeline) loadLogs(ctx context.Context) error {
	listClient := fetch.New(fetch.UserAgent(p.s.Version, ""), httpTimeout)
	logs, err := loglist.Load(ctx, p.s.Config, listClient, filepath.Dir(p.s.Config.DBPath), false)
	if err != nil {
		return err
	}
	p.logs = logs
	if logs.Warning != "" {
		p.warn(logs.Warning)
	}
	return nil
}

func (p *Pipeline) buildEnricher(opts enrichment.Options, withFeeds bool) {
	p.results = make(chan enrichment.EnrichResult, 256)
	p.enricher = enrichment.NewEnricher(p.s.Store, p.results, opts)
	for _, n := range enrichment.Notices(opts) {
		p.warn(n)
	}
	if withFeeds {
		p.feeds.Results = make(chan enrichment.EnrichResult, 256)
	}
}

// Does:  Builds the campaign engine unless campaigns are off, and the pattern engine with its armed set unless patterns are off too.
func (p *Pipeline) buildCampaigns(ctx context.Context) error {
	cfg := p.s.Config
	if cfg.Campaigns.Disabled {
		return nil
	}
	p.params = campaign.ParamsFrom(cfg.Campaigns)
	p.engine = campaign.NewEngine(p.s.Store, p.params)
	if cfg.Patterns.Disabled {
		return nil
	}
	return p.loadPatterns(ctx)
}

func (p *Pipeline) warn(sentence string) {
	p.notices = append(p.notices, "warning: "+sentence)
}

func (p *Pipeline) note(sentence string) {
	p.notices = append(p.notices, "note: "+sentence)
}

// Does:  Opens the page store, the network table and the kit rules as configured, and gives the enricher's options with the notices they raise.
func (p *Pipeline) enrichmentOptions() (enrichment.Options, error) {
	cfg := p.s.Config
	en := cfg.Enrichment
	opts := enrichment.Options{
		AllowPrivate:   en.AllowPrivate,
		Nameservers:    en.Nameservers,
		CloakCheck:     en.CloakCheck,
		CloakUserAgent: en.CloakUserAgent,
	}
	if en.Fingerprint {
		opts.Fingerprints = p.s.Store
	}
	if en.Reprobe {
		opts.Live = p.s.Store
	}
	dir := filepath.Dir(cfg.DBPath)

	if en.Pages {
		if err := p.openPages(dir); err != nil {
			return opts, err
		}
		opts.Pages = p.pages
	}
	if opts.Pages != nil || opts.CloakCheck {
		opts.PageRecords = p.s.Store
	}

	opts.Networks = p.openNetworks(dir)

	rules, err := p.loadRules()
	if err != nil {
		return opts, err
	}
	opts.Rules = rules
	if cfg.Neighborhood.Points > 0 && cfg.MinScore >= domain.HighFrom {
		p.note("bad-neighborhood is off: min_score stores only HIGH hits, so a network's share of them cannot be judged")
	}
	return opts, nil
}

// Does:  Opens the page store and walks it once, so the walk is paid at start and never inside a probe.
func (p *Pipeline) openPages(dir string) error {
	pagesDir := filepath.Join(dir, pagestore.DirName)
	store, err := pagestore.Open(pagesDir, p.s.Config.Enrichment.PagesMaxBytes)
	if errors.Is(err, pagestore.ErrUnsafeDir) {
		return fmt.Errorf("page store %s: a link, or writable by group or others; refusing to use it", pagesDir)
	}
	if err != nil {
		return fmt.Errorf("page store %s: %w", pagesDir, err)
	}
	p.pages = store
	if _, err := store.Stats(); err != nil {
		return fmt.Errorf("page store %s: %w", pagesDir, err)
	}
	return nil
}

// Does:  Loads the kit rules and says how many were skipped and when page saving is off; a path that is a link or unreadable stops the start.
func (p *Pipeline) loadRules() (*kitrule.Set, error) {
	path := p.s.Config.Kit.Rules
	rules, report, err := kitrule.Load(path)
	if errors.Is(err, kitrule.ErrIsLink) {
		return nil, fmt.Errorf("kit rules: %s: is a link; name the folder or file itself", path)
	}
	if err != nil {
		return nil, fmt.Errorf("kit rules: %s: cannot be read", path)
	}
	if len(report.Skipped) > 0 {
		p.notices = append(p.notices, fmt.Sprintf("kit rules: loaded %d, skipped %d (ctsnare kit rules lists them)", report.Loaded, len(report.Skipped)))
	}
	if path != "" && !p.s.Config.Enrichment.Pages {
		p.note("kit rules are loaded but page saving is off (--pages); no page is read for them")
	}
	return rules, nil
}

// Does:  Opens the installed network table and says when it is missing, unusable or old; nil leaves hits without a network.
func (p *Pipeline) openNetworks(dir string) *netmap.Table {
	table, err := netmap.Open(dir)
	if errors.Is(err, netmap.ErrNotInstalled) {
		p.note("no network table installed (ctsnare net update); hits get no network")
		return nil
	}
	if err != nil {
		p.warn("network table unusable (" + err.Error() + "); hits get no network")
		return nil
	}
	dated := table.Dated()
	if dated.IsZero() {
		p.warn("network table carries no date, so its age is unknown (ctsnare net update)")
	} else if age := time.Since(dated); age > netmap.StaleAfter {
		p.warn(fmt.Sprintf("network table is %d days old (ctsnare net update)", int(age.Hours()/24)))
	}
	return table
}

// Does:  Opens the first-seen set when enabled and gives the pollers' handle on it; an unusable file leaves the signal off for the run.
func (p *Pipeline) openFirstSeen() *poller.FirstSeen {
	cfg := p.s.Config.FirstSeen
	if !cfg.Enabled {
		return nil
	}
	opts := firstseen.Options{SizeMB: cfg.SizeMB, ArmBelow: cfg.ArmBelow, ArmWindow: cfg.ArmWindow}
	path := filepath.Join(filepath.Dir(p.s.Config.DBPath), firstSeenFile)
	now := time.Now()
	set, err := firstseen.Open(path, opts, now)
	if err != nil {
		p.warn(fmt.Sprintf("first-seen set %s is not usable (%s); the signal is off for this run", path, err))
		return nil
	}
	p.firstSeen = set
	p.note(firstseen.Notice(set.Status(now), opts))
	return poller.NewFirstSeen(set, opts, cfg.Points)
}

// Does:  Builds the pattern engine and the armed set from the stored armed patterns.
func (p *Pipeline) loadPatterns(ctx context.Context) error {
	cfg := p.s.Config
	p.patternEngine = pattern.NewEngine(p.s.Store, pattern.Params{
		Settle:       cfg.Patterns.Settle,
		RetireAfter:  cfg.Patterns.RetireAfter,
		AnnounceSize: cfg.Campaigns.AnnounceSize,
	})
	armed, err := p.s.Store.ListPatterns(ctx, pattern.StatusArmed)
	if err != nil {
		return fmt.Errorf("reading armed patterns: %w", err)
	}
	p.patterns = pattern.NewSet(armed)
	p.setPatternCampaigns(armed)
	return nil
}

func (p *Pipeline) setPatternCampaigns(armed []pattern.Record) {
	m := make(map[int64]int64, len(armed))
	for _, r := range armed {
		m[r.ID] = r.CampaignID
	}
	p.patternsMu.Lock()
	p.patternCampaigns = m
	p.patternsMu.Unlock()
}

func (p *Pipeline) closeStores() {
	if p.firstSeen != nil {
		if err := p.firstSeen.Close(); err != nil {
			slog.Warn("first-seen set not closed", "error", err)
		}
		p.firstSeen = nil
	}
	if p.pages != nil {
		if err := p.pages.Close(); err != nil {
			slog.Warn("page store not closed", "error", err)
		}
		p.pages = nil
	}
}

// Does:  Gives the lines an operator must read before the first poll, each led by its warning: or note: label.
func (p *Pipeline) Notices() []string {
	return p.notices
}

func (p *Pipeline) Feeds() Feeds {
	return p.feeds
}

// Does:  Gives the alert totals once Stop has returned, and false when no sink is configured.
func (p *Pipeline) AlertStats() (alert.Stats, bool) {
	if p.dispatcher == nil {
		return alert.Stats{}, false
	}
	return p.dispatcher.Stats(), true
}

func (p *Pipeline) Start(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	out := poller.Outputs{
		Feed:     p.feeds.Hits,
		NewHits:  p.newHits,
		Stats:    p.feeds.Stats,
		Discards: p.feeds.Discards,
	}
	if err := p.manager.Start(ctx, out); err != nil {
		cancel()
		p.closeStores()
		return err
	}
	p.cancel = cancel

	// Why: Alerts outlive the run's context, so the hits stored while the pollers stop are still offered before the drain.
	alertCtx, stopAlerts := context.WithCancel(context.WithoutCancel(ctx))
	p.stopAlerts = stopAlerts
	p.alertsDone = make(chan struct{})
	go func() {
		defer close(p.alertsDone)
		if p.dispatcher != nil {
			if err := p.dispatcher.Run(alertCtx); err != nil && !errors.Is(err, context.Canceled) {
				slog.Warn("alerts stopped", "error", err)
			}
		}
	}()

	if p.enricher != nil {
		p.workers.Go(func() {
			if err := p.enricher.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				slog.Warn("probing stopped", "error", err)
			}
		})
		p.workers.Go(func() { p.readResults(ctx) })
		if p.s.Config.Enrichment.Reprobe {
			p.workers.Go(func() { p.reprobeEvery(ctx) })
		}
	}
	if p.engine != nil {
		p.workers.Go(func() { p.campaignsEvery(ctx) })
	}
	p.consumed = make(chan struct{})
	go p.consumeNewHits()
	return nil
}

// Holds: Pollers stop first, so every created hit is consumed and offered to the alerts before their drain begins; the stores close last.
func (p *Pipeline) Stop(ctx context.Context) {
	defer p.closeStores()
	if p.cancel == nil {
		return
	}
	p.cancel()
	p.manager.Stop(ctx)
	close(p.newHits)
	<-p.consumed
	p.workers.Wait()
	p.stopAlerts()
	<-p.alertsDone
	if p.enricher != nil && (p.s.Config.Enrichment.Pages || p.s.Config.Enrichment.CloakCheck) {
		saved, notSaved, paced := p.enricher.PageCounts()
		slog.Info(fmt.Sprintf("pages: saved %d, not saved %d, paced %d", saved, notSaved, paced))
	}
}

func (p *Pipeline) consumeNewHits() {
	defer close(p.consumed)
	for hit := range p.newHits {
		if p.enricher != nil {
			p.enricher.Enqueue(hit.Domain)
		}
		if p.dispatcher != nil {
			p.dispatcher.Notify(domain.Event{Type: domain.EventHitNew, Hit: &hit})
		}
	}
}

func (p *Pipeline) readResults(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case r := <-p.results:
			p.handleResult(ctx, r)
			if p.feeds.Results == nil {
				continue
			}
			select {
			case p.feeds.Results <- r:
			case <-ctx.Done():
				return
			}
		}
	}
}

// Does:  Hands a probe result's fingerprint, network, page and kit facts to the sink, judges the neighbourhood, and marks a live hit's campaign live.
func (p *Pipeline) handleResult(ctx context.Context, r enrichment.EnrichResult) {
	var facts []link.Fact
	if f, ok := link.New(link.KindFavicon, r.FaviconSHA256); ok {
		facts = append(facts, f)
	}
	if f, ok := link.New(link.KindTitle, r.PageTitle); ok {
		facts = append(facts, f)
	}
	facts = append(facts, r.Facts...)
	if !r.IsLive && len(facts) == 0 {
		return
	}
	hit, err := p.s.Store.GetHit(ctx, r.Domain)
	if err != nil {
		return
	}
	if len(facts) > 0 {
		p.addFacts(ctx, []domain.SightedFacts{{Hit: hit, Facts: facts}})
		p.judgeNeighbourhood(ctx, hit, facts)
	}
	if r.IsLive {
		p.markLive(ctx, hit, r.Reprobe)
	}
}

// Does:  Marks the campaign of a live hit live; a re-probe announces it when this is its first live member and it is large enough.
func (p *Pipeline) markLive(ctx context.Context, hit domain.Hit, reprobe bool) {
	if hit.CampaignID == 0 {
		return
	}
	c, first, err := p.s.Store.MarkCampaignLive(ctx, hit.CampaignID, time.Now())
	if err != nil {
		slog.Warn("campaign not marked live", "campaign", hit.CampaignID, "error", err)
		return
	}
	// Why: A member live at its first probe was never seen dark, so its campaign was never dark to announce.
	if !reprobe || !first || p.dispatcher == nil {
		return
	}
	if c.BaseDomainCount >= p.s.Config.Campaigns.AnnounceSize {
		p.dispatcher.Notify(domain.Event{Type: domain.EventCampaignLive, Hit: &hit, Campaign: &c})
	}
}

func (p *Pipeline) reprobeEvery(ctx context.Context) {
	ticker := time.NewTicker(reprobeEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := time.Now()
			cfg := p.s.Config.Enrichment
			names, err := p.s.Store.ReprobeCandidates(ctx, now.AddDate(0, 0, -cfg.ReprobeDays), now.Add(-cfg.ReprobeInterval), reprobeBatch)
			if err != nil {
				slog.Warn("re-probe candidates not read", "error", err)
				continue
			}
			for _, name := range names {
				p.enricher.EnqueueReprobe(name)
			}
		}
	}
}

// Why: One goroutine runs every pass and a time.Ticker drops ticks for a slow receiver, so a tick during a pass is skipped.
func (p *Pipeline) campaignsEvery(ctx context.Context) {
	ticker := time.NewTicker(campaignEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.campaignPass(ctx)
			if p.patternEngine != nil {
				p.patternPass(ctx)
			}
		}
	}
}

// Holds: Each campaign the pass announces is offered to the alerts before the pass's error, if any, is handled.
func (p *Pipeline) campaignPass(ctx context.Context) {
	res, err := p.engine.Pass(ctx, time.Now().Add(-p.params.Lookback))
	if p.dispatcher != nil {
		for i := range res.Announce {
			p.dispatcher.Notify(domain.Event{Type: domain.EventCampaignNew, Campaign: &res.Announce[i]})
		}
	}
	slog.Info("campaign pass", "created", res.Created, "joined", res.Joined, "announced", len(res.Announce))
	if err != nil && ctx.Err() == nil {
		slog.Warn("campaign pass failed", "error", err)
	}
}

// Does:  Runs one pattern pass and rebuilds the armed set when the pass armed or retired a pattern.
func (p *Pipeline) patternPass(ctx context.Context) {
	res, err := p.patternEngine.Pass(ctx, time.Now())
	slog.Info("pattern pass", "armed", len(res.Armed), "rejected", res.Rejected, "retired", res.Retired)
	if err != nil && ctx.Err() == nil {
		slog.Warn("pattern pass failed", "error", err)
	}
	if len(res.Armed) == 0 && res.Retired == 0 {
		return
	}
	armed, err := p.s.Store.ListPatterns(ctx, pattern.StatusArmed)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("armed patterns not read", "error", err)
		}
		return
	}
	p.patterns.Replace(armed)
	p.setPatternCampaigns(armed)
}

// Does:  Is the run's one fact sink: writes a batch's facts in one write and raises link_return for each sighting the return rule accepts.
// Holds: A store error is logged and raises nothing; each event carries the sighting the write returned, in batch order.
func (p *Pipeline) addFacts(ctx context.Context, batch []domain.SightedFacts) {
	now := time.Now()
	sets := make([]link.FactSet, len(batch))
	for i, b := range batch {
		sets[i] = link.FactSet{Domain: b.Hit.Domain, Facts: b.Facts}
	}
	sightings, err := p.s.Store.AddFacts(ctx, sets, now)
	if err != nil {
		slog.Warn("facts not stored", "hits", len(batch), "error", err)
		return
	}
	if p.dispatcher == nil {
		return
	}
	for i := range batch {
		hit := batch[i].Hit
		for j := range sightings[i] {
			s := &sightings[i][j]
			if !link.Returned(*s, p.links, now) {
				continue
			}
			ev := domain.Event{Type: domain.EventLinkReturn, Hit: &hit, Link: s}
			if s.Fact.Kind() == link.KindPattern {
				ev.Campaign = p.patternCampaign(ctx, s.Fact)
			}
			p.dispatcher.Notify(ev)
		}
	}
}

// Does:  Reads the campaign a pattern fact's pattern was learned from; nil when it is unknown or the read fails, and the event goes without it.
func (p *Pipeline) patternCampaign(ctx context.Context, f link.Fact) *domain.Campaign {
	id, err := strconv.ParseInt(f.Value(), 10, 64)
	if err != nil {
		return nil
	}
	p.patternsMu.Lock()
	campaignID, ok := p.patternCampaigns[id]
	p.patternsMu.Unlock()
	if !ok {
		return nil
	}
	c, err := p.s.Store.GetCampaign(ctx, campaignID)
	if err != nil {
		slog.Warn("campaign of a returning pattern not read", "campaign", campaignID, "error", err)
		return nil
	}
	return &c
}

// Does:  Holds the neighbourhood raise on a hit at the first of its network or nameserver facts whose newest hits make a bad neighbourhood.
// Holds: The step writes no score of its own; HoldSignal alone decides whether the hit already holds the signal.
func (p *Pipeline) judgeNeighbourhood(ctx context.Context, hit domain.Hit, facts []link.Fact) {
	cfg := p.s.Config
	if cfg.Neighborhood.Points <= 0 || cfg.MinScore >= domain.HighFrom || hit.Category == scoring.CategoryTracker {
		return
	}
	for _, f := range facts {
		if f.Kind() != link.KindASN && f.Kind() != link.KindNS {
			continue
		}
		sample, err := p.s.Store.FactSample(ctx, f, hit.Domain, scoring.NeighborhoodSample)
		if err != nil {
			p.neighbourhoodFailed(ctx, err)
			return
		}
		if !scoring.NeighborhoodBad(sample, hit.BaseDomain) {
			continue
		}
		raise := domain.SignalPoint{
			Signal: scoring.NeighborhoodSignal,
			Points: cfg.Neighborhood.Points,
			Detail: time.Now().UTC().Format(time.DateOnly) + " " + f.String(),
		}
		if _, err := p.s.Store.HoldSignal(ctx, hit.Domain, raise); err != nil {
			p.neighbourhoodFailed(ctx, err)
		}
		return
	}
}

// Does:  Says once per run that a neighbourhood was not judged; a hit deleted since its probe is no failure.
func (p *Pipeline) neighbourhoodFailed(ctx context.Context, err error) {
	if errors.Is(err, domain.ErrNotFound) || ctx.Err() != nil {
		return
	}
	slog.Debug("neighbourhood not judged", "error", err)
	if p.neighbourhoodSaid.CompareAndSwap(false, true) {
		fmt.Fprintln(os.Stderr, "neighbourhood not judged: a database read or write failed; the hit stays as scored")
	}
}
