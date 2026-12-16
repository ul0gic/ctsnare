// Does:  Polls one CT log through its source, scores each certificate name, stores the hits, hands their facts to the sink and keeps the log's cursor.
// Holds: The cursor's NextIndex is assigned only by an Entries result that moved past its from and gave nothing up, once RecordHits and the sink returned for every entry below it.

package poller

import (
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
	"github.com/ul0gic/ctsnare/internal/fetch"
	"github.com/ul0gic/ctsnare/internal/link"
	"github.com/ul0gic/ctsnare/internal/pattern"
)

const trackProfileName = "domain-track"

// Does:  Holds the store threshold when neither --min-score nor min_score is set; the live feed still shows every name above 0.
const DefaultMinScore = 4

const maxBackoff = 5 * time.Minute

const (
	statusOK      = "ok"
	statusWaiting = "waiting: head below cursor"
	statusStore   = "error: store"
)

var errStore = errors.New("hit not stored")

type PollStats struct {
	// Does:  Counts certificates the log delivered, so an issuance seen in several logs or as precertificate and certificate counts each time.
	CertsScanned int64
	// Does:  Counts names stored, so a name fed live but under the store threshold is not counted.
	HitsFound int64
	// Does:  Index of the next entry to fetch, not of the last one processed.
	CurrentIndex int64
	TreeSize     int64
	LogName      string
}

// Does:  Holds the run-wide choices every poller of a run shares.
type Settings struct {
	Scorer       domain.Scorer
	Profile      *domain.Profile
	BatchSize    int
	PollInterval time.Duration
	Backtrack    int64
	CatchupMax   int64
	MinScore     int
	Session      string
	TrackDomains []string
	// Does:  Tells whether the log client carries a contact string, which decides the wording of a 429 status.
	ContactSet bool
	// Does:  Takes all of a read's sightings and their facts in one call once the read is committed; nil attaches none.
	Sink domain.FactSink
	// Does:  Holds the armed naming patterns a created hit is matched against; nil matches none.
	Patterns  *pattern.Set
	FirstSeen *FirstSeen
}

// Does:  Holds where a poller sends what it finds; a nil channel is never sent on.
type Outputs struct {
	// Does:  Takes every name scoring above zero, stored or not; a hit the reader cannot take now is dropped.
	Feed chan<- domain.Hit
	// Does:  Takes each hit RecordHits created, once its read is committed; the send waits, stopped or not, so none is lost.
	NewHits  chan<- domain.Hit
	Stats    chan<- PollStats
	Discards chan<- string
}

type Poller struct {
	desc     domain.LogDescriptor
	source   domain.LogSource
	recorder domain.HitRecorder
	s        Settings
	out      Outputs

	// Does:  Marks a start not yet fixed, none chosen or one taken from the size: chosen again from each head until a call moves the position and gives nothing up.
	// Holds: Only Run's goroutine reads or writes the fields from provisional to stats.
	provisional bool
	behind      bool
	size        int64
	next        int64
	cut         int64
	backoff     time.Duration
	stats       PollStats

	mu     sync.Mutex
	cursor domain.LogCursor
}

func NewPoller(desc domain.LogDescriptor, source domain.LogSource, recorder domain.HitRecorder, s Settings, stored domain.LogCursor, out Outputs) *Poller {
	stored.Key, stored.Name, stored.Kind = desc.Key, desc.Name, desc.Kind
	return &Poller{
		desc:        desc,
		source:      source,
		recorder:    recorder,
		s:           s,
		out:         out,
		stats:       PollStats{LogName: desc.Name},
		cursor:      stored,
		provisional: true,
	}
}

// Does:  Gives a copy of the cursor as it stands, safe to read while Run goes on.
func (p *Poller) Cursor() domain.LogCursor {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cursor
}

// Holds: No error ends it: a failed poll is retried after its wait, until ctx ends.
func (p *Poller) Run(ctx context.Context) {
	slog.Info("starting poller", "log", p.desc.Name, "kind", p.desc.Kind)
	for {
		wait := p.poll(ctx)
		if ctx.Err() != nil {
			return
		}
		if wait == 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Does:  Reads and handles one batch, and returns how long to wait before the next: zero while the log is ahead.
func (p *Poller) poll(ctx context.Context) time.Duration {
	// Why: A batch that advanced and left the log ahead needs no new head first, which halves the requests of a catch-up.
	if !p.behind {
		size, err := p.source.Head(ctx)
		if err != nil {
			return p.fail(ctx, err)
		}
		p.setHead(size)
	}
	p.behind = false
	if !p.place() {
		p.setStatus(statusWaiting)
		return p.s.PollInterval
	}

	certs, next, gaveUp, err := p.read(ctx)
	if err != nil {
		return p.fail(ctx, err)
	}
	refused, err := p.handle(ctx, certs)
	if err != nil {
		return p.fail(ctx, err)
	}
	p.advance(next, int64(len(certs)), refused, gaveUp)

	if next > p.next {
		p.next = next
		p.provisional = p.provisional && gaveUp
		p.behind = next < p.size
	}
	if p.behind {
		return 0
	}
	return p.s.PollInterval
}

// Does:  Reads the next batch: a give-up comes back as gaveUp with no error, any other failure as the error.
func (p *Poller) read(ctx context.Context) (certs []domain.RawCert, next int64, gaveUp bool, err error) {
	certs, next, err = p.source.Entries(ctx, p.next, p.size)
	var skip *domain.SkippedError
	if !errors.As(err, &skip) {
		return certs, next, false, err
	}
	slog.Debug("entries given up", "log", p.desc.Name, "from", skip.From, "to", skip.To, "error", skip.Cause)
	return certs, next, true, nil
}

// Does:  Takes a new head; a start not yet fixed is chosen again from it, which replaces the count pending with it.
func (p *Poller) setHead(size int64) {
	if p.provisional {
		p.next, p.cut, p.provisional = p.startAt(size)
	}
	p.size = size
	p.stats.TreeSize = size
	p.mu.Lock()
	p.cursor.TreeSize = size
	p.mu.Unlock()
}

// Does:  Reports whether reading goes on under the head: a head below reading but not below the stored position sends reading back there; false waits.
// Holds: Reading is sent back no lower than the stored NextIndex, and once the start is fixed a head below the stored NextIndex is waited out.
func (p *Poller) place() bool {
	if p.next <= p.size {
		return true
	}
	if p.size < p.cursor.NextIndex {
		return false
	}
	// Why: Only give-ups passed the head the log now states, and they stored nothing, so reading resumes where entries were last received.
	p.next, p.cut = p.cursor.NextIndex, 0
	return true
}

// Does:  Picks where a run starts: back from the size by --backtrack, else the stored cursor cut to catchup_max, else the newest entry; the cut's count; and whether the start is provisional.
// Holds: No start taken from the size is above the size less one, so a first start reads the newest entry before anything is stored.
func (p *Poller) startAt(size int64) (next, cut int64, provisional bool) {
	stored := p.cursor.NextIndex
	switch {
	case p.s.Backtrack > 0:
		return max(size-p.s.Backtrack, 0), 0, true
	case stored > 0 && size-stored > p.s.CatchupMax:
		start := size - max(p.s.CatchupMax, 1)
		return start, start - stored, true
	case stored > 0:
		return stored, 0, false
	default:
		return max(size-1, 0), 0, true
	}
}

// Does:  Records a batch read from p.next to next: in the cursor its position, every index with no parsed certificate and the pending count; a give-up only adds to that count.
func (p *Poller) advance(next, delivered, refused int64, gaveUp bool) {
	p.backoff = 0
	p.stats.CurrentIndex = next
	if p.out.Stats != nil {
		// Why: Each update carries running totals, so one the reader cannot take now is dropped rather than stalling the poll.
		select {
		case p.out.Stats <- p.stats:
		default:
		}
	}

	passed := next - p.next - delivered + refused
	// Why: A give-up received no entry, so where it ends is only the log's claim; its count waits with the cut for a read that receives one.
	if gaveUp {
		p.cut += passed
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.cursor.Status = statusOK
	// Why: A log may claim a size it cannot serve, so only a read that moved the position may set it, or the log is blind across restarts.
	if next == p.next {
		return
	}
	p.cursor.NextIndex = next
	p.cursor.Skipped += passed + p.cut
	p.cut = 0
}

// Does:  Sets the status for a failed poll and returns the wait: the larger of the doubling backoff and the log's Retry-After.
func (p *Poller) fail(ctx context.Context, err error) time.Duration {
	if ctx.Err() != nil {
		return 0
	}
	if p.backoff == 0 {
		p.backoff = p.s.PollInterval
	} else {
		p.backoff = min(2*p.backoff, maxBackoff)
	}
	wait := p.backoff
	var statusErr *fetch.StatusError
	if errors.As(err, &statusErr) {
		wait = max(wait, statusErr.RetryAfter)
	}
	p.setStatus(failureStatus(err, p.s.ContactSet))
	slog.Debug("poll failed", "log", p.desc.Name, "status", failureStatus(err, p.s.ContactSet), "wait", wait)
	return wait
}

// Holds: Returns only fixed texts and a status code, never an error's own text.
func failureStatus(err error, contactSet bool) string {
	var statusErr *fetch.StatusError
	switch {
	case errors.Is(err, errStore):
		return statusStore
	case errors.Is(err, domain.ErrMalformedHead):
		return "error: malformed head"
	case errors.Is(err, domain.ErrMalformedEntries):
		return "error: malformed entries"
	case errors.As(err, &statusErr) && statusErr.Code == http.StatusTooManyRequests && !contactSet:
		return "backoff: HTTP 429 (set [logs] contact)"
	case errors.As(err, &statusErr):
		return "backoff: " + fetch.Classify(err)
	default:
		return "error: " + fetch.Classify(err)
	}
}

func (p *Poller) setStatus(status string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cursor.Status = status
}

// Does:  Scores every name of every certificate and stores the read's hits together; returns how many certificates x509 refused, or errStore.
func (p *Poller) handle(ctx context.Context, certs []domain.RawCert) (refused int64, err error) {
	now := time.Now()
	var hits []domain.Hit
	var keys []link.Fact
	for _, rc := range certs {
		p.stats.CertsScanned++
		names, cert, err := ParseCertDomains(rc.DER)
		if err != nil {
			refused++
			slog.Debug("certificate not parsed", "log", p.desc.Name, "index", rc.Index, "error", err)
			continue
		}
		f := newCertFacts(cert, names, rc.LoggedAt, now)
		for _, d := range names {
			if hit, keep := p.processDomain(d, &f, now); keep {
				hits = append(hits, hit)
				keys = append(keys, f.key)
			}
		}
	}
	p.s.FirstSeen.reportFailure(now)
	return refused, p.store(ctx, hits, keys)
}

// Does:  Stores one read's hits in one call, then hands all their facts to the sink in one call and on the hits it created; a failed write is errStore.
// Holds: Facts and created hits are handed on only after their read is committed, so a read stored again after a failure announces no hit twice.
func (p *Poller) store(ctx context.Context, hits []domain.Hit, keys []link.Fact) error {
	if len(hits) == 0 {
		return nil
	}
	created, err := p.recorder.RecordHits(ctx, hits)
	if err != nil {
		// Why: A store cut off by the stop is no failure; the read stays unstored and is redone at the next start.
		if ctx.Err() == nil {
			slog.Warn("hit not stored", "log", p.desc.Name, "error", err)
		}
		return errStore
	}
	// Why: The read is committed, so its facts are written even when the stop has begun; the cursor waits for them.
	views := make([]domain.Hit, len(hits))
	for i, hit := range hits {
		views[i] = withHeld(hit)
	}
	if p.s.Sink != nil {
		// Why: The read is committed, so its facts are written even when the stop has begun; the cursor waits for them.
		p.s.Sink(context.WithoutCancel(ctx), p.factBatch(views, keys, created))
	}
	for i := range hits {
		if !created[i] {
			continue
		}
		p.stats.HitsFound++
		if p.out.NewHits == nil {
			continue
		}
		// Why: The read is committed, so a stop must not lose its hand-over; the consumer reads until every poller has returned.
		p.out.NewHits <- views[i]
	}
	return nil
}

// Does:  Pairs each sighting with its certificate's key, and a created hit also with the armed patterns its registrable domain matches.
func (p *Poller) factBatch(views []domain.Hit, keys []link.Fact, created []bool) []domain.SightedFacts {
	batch := make([]domain.SightedFacts, len(views))
	for i, view := range views {
		facts := []link.Fact{keys[i]}
		if created[i] && p.s.Patterns != nil {
			facts = append(facts, p.s.Patterns.Match(domainutil.BaseDomain(view.Domain))...)
		}
		batch[i] = domain.SightedFacts{Hit: view, Facts: facts}
	}
	return batch
}

// Does:  Gives the sighting as the threshold, the feed, the sink and the alerts see it: its score plus the points it holds, with the severity of that sum.
func withHeld(hit domain.Hit) domain.Hit {
	hit.Score += hit.HeldPoints()
	hit.Severity = domain.SeverityFor(hit.Score)
	return hit
}

// Does:  Holds what every hit from one certificate shares, each fact cleaned or bounded once.
type certFacts struct {
	names     []string
	issuer    string
	issuerCN  string
	notBefore time.Time
	notAfter  time.Time
	loggedAt  time.Time
	meta      domain.CertMeta
	key       link.Fact
}

func newCertFacts(cert *x509.Certificate, names []string, loggedAt, now time.Time) certFacts {
	f := certFacts{
		names:     names,
		issuerCN:  domainutil.CleanText(cert.Issuer.CommonName, domain.MaxTextRunes),
		notBefore: cert.NotBefore,
		notAfter:  cert.NotAfter,
		key:       link.KeyFact(cert.RawSubjectPublicKeyInfo),
	}
	if len(cert.Issuer.Organization) > 0 {
		f.issuer = domainutil.CleanText(cert.Issuer.Organization[0], domain.MaxTextRunes)
	}
	// Why: A log can state any 64-bit millisecond value; outside the CT era and the skew allowed it is stored as absent.
	if !loggedAt.Before(domain.EarliestEntryTime) && !loggedAt.After(now.Add(domain.EntryTimeSkew)) {
		f.loggedAt = loggedAt
	}
	f.meta = domain.NewCertMeta(f.issuerCN, f.issuer, f.notBefore, f.notAfter, len(names))
	return f
}

// Does:  Observes the name in the first-seen set, feeds it to the live feed when its mode allows, and reports whether its hit is to be stored.
func (p *Poller) processDomain(d string, f *certFacts, now time.Time) (domain.Hit, bool) {
	held := p.s.FirstSeen.observe(d, now)
	if len(p.s.TrackDomains) > 0 {
		return p.processTracked(d, f, held)
	}
	return p.processScored(d, f, held)
}

// Does:  Feeds and keeps every match of a tracked target, whatever its score.
func (p *Poller) processTracked(d string, f *certFacts, held []domain.SignalPoint) (domain.Hit, bool) {
	if !domainutil.MatchesAnyTrackTarget(d, p.s.TrackDomains) {
		return domain.Hit{}, false
	}
	scored := p.s.Scorer.ScoreWithCert(d, p.s.Profile, f.meta)
	hit := p.newHit(d, f, scored, held)
	hit.Category = "tracker"
	hit.Profile = trackProfileName
	p.feed(withHeld(hit))
	return hit, true
}

// Does:  Feeds every name scoring above zero to the live feed but keeps only those whose score with held points reaches the threshold.
func (p *Poller) processScored(d string, f *certFacts, held []domain.SignalPoint) (domain.Hit, bool) {
	scored := p.s.Scorer.ScoreWithCert(d, p.s.Profile, f.meta)
	if scored.Score == 0 {
		p.publishDiscard(d)
		return domain.Hit{}, false
	}
	hit := p.newHit(d, f, scored, held)
	view := withHeld(hit)
	p.feed(view)

	threshold := p.s.MinScore
	if threshold == 0 {
		threshold = DefaultMinScore
	}
	return hit, view.Score >= threshold
}

// Does:  Builds the sighting's hit; held is kept only on a name that scores, since a name at 0 is no hit.
func (p *Poller) newHit(d string, f *certFacts, scored domain.ScoredDomain, held []domain.SignalPoint) domain.Hit {
	if scored.Score < 1 {
		held = nil
	}
	return domain.Hit{
		Held:          held,
		Domain:        d,
		Score:         scored.Score,
		Severity:      scored.Severity,
		Keywords:      scored.MatchedKeywords,
		Signals:       scored.Signals,
		Category:      scored.Category,
		Issuer:        f.issuer,
		IssuerCN:      f.issuerCN,
		SANDomains:    f.names,
		CertNotBefore: f.notBefore,
		CertNotAfter:  f.notAfter,
		LoggedAt:      f.loggedAt,
		CTLog:         p.desc.Name,
		Profile:       p.s.Profile.Name,
		Session:       p.s.Session,
		CreatedAt:     time.Now(),
	}
}

func (p *Poller) feed(hit domain.Hit) {
	if p.out.Feed == nil {
		return
	}
	select {
	case p.out.Feed <- hit:
	default:
	}
}

func (p *Poller) publishDiscard(d string) {
	if p.out.Discards == nil {
		return
	}
	select {
	case p.out.Discards <- d:
	default:
	}
}
