// Does:  Runs every heuristic on a domain and returns its score, severity, keywords, signals, category and, on request, each contribution.
// Holds: Severity is domain.SeverityFor of the score, and an explanation's points sum to the score they explain.

package scoring

import (
	"strings"

	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/domainutil"
)

type Config struct {
	BurnerTLDs     []string
	CheapTLDs      []string
	WatchPlatforms []string
	// Does:  Maps a lowercased keyword to its category; nil turns categorization off.
	CategoryKeywords map[string]string
}

type Engine struct {
	burnerTLDs       []string
	cheapTLDs        []string
	watchPlatforms   []string
	categoryKeywords map[string]string
}

func NewEngine(cfg ...Config) *Engine {
	var c Config
	if len(cfg) > 0 {
		c = cfg[0]
	}
	burner, cheap := config.ResolveTLDTiers(config.TLDTiers{Burner: c.BurnerTLDs, Cheap: c.CheapTLDs})
	return &Engine{
		burnerTLDs:       burner,
		cheapTLDs:        cheap,
		watchPlatforms:   c.WatchPlatforms,
		categoryKeywords: c.CategoryKeywords,
	}
}

func (e *Engine) Score(domainName string, profile *domain.Profile) domain.ScoredDomain {
	return e.ScoreWithCert(domainName, profile, domain.CertMeta{})
}

func (e *Engine) ScoreWithCert(domainName string, profile *domain.Profile, cert domain.CertMeta) domain.ScoredDomain {
	return e.score(domainName, profile, cert, nil)
}

func (e *Engine) Explain(domainName string, profile *domain.Profile, cert domain.CertMeta) (domain.ScoredDomain, []domain.SignalPoint) {
	var points []domain.SignalPoint
	scored := e.score(domainName, profile, cert, &points)
	// Why: A watched-platform tenant without a brand signal is discarded at 0 after its signals were recorded.
	if scored.Score == 0 {
		return scored, nil
	}
	return scored, points
}

func (e *Engine) score(domainName string, profile *domain.Profile, cert domain.CertMeta, points *[]domain.SignalPoint) domain.ScoredDomain {
	lower := strings.ToLower(domainName)

	if platform := e.matchWatchPlatform(lower); platform != "" {
		return e.scorePlatformTenant(domainName, lower, platform, profile, cert, points)
	}

	if domainutil.MatchesAnyTrackTarget(lower, profile.SkipSuffixes) {
		return domain.ScoredDomain{Domain: domainName}
	}

	acc := e.scoreCore(domainName, domainName, profile, cert, points)
	return acc.result(domainName)
}

type accumulator struct {
	engine    *Engine
	score     int
	matched   []string
	signals   []string
	category  string
	catWeight int
	// Why: Nil unless an explanation is asked for; a pointer, not a slice, keeps the struct in the 96-byte size class.
	points *[]domain.SignalPoint
}

func (e *Engine) newAccumulator() *accumulator {
	return &accumulator{engine: e}
}

func (a *accumulator) addSignal(points int, signal string) {
	if points == 0 {
		return
	}
	a.score += points
	if signal != "" && !contains(a.signals, signal) {
		a.signals = append(a.signals, signal)
	}
	if a.points != nil {
		a.record(signal, points, "")
	}
}

func (a *accumulator) addKeyword(kw string, points int, signal string) {
	a.score += points
	a.matched = append(a.matched, kw)
	if signal != "" && !contains(a.signals, signal) {
		a.signals = append(a.signals, signal)
	}
	a.attribute(kw, points)
	if a.points != nil {
		a.record(signal, points, kw)
	}
}

func (a *accumulator) record(signal string, points int, detail string) {
	*a.points = append(*a.points, domain.SignalPoint{Signal: signal, Points: points, Detail: detail})
}

func (a *accumulator) attribute(kw string, points int) {
	if a.engine.categoryKeywords == nil {
		return
	}
	// Why: Homoglyph and typosquat matches carry a "*" or "~" marker that the category keys lack.
	key := strings.ToLower(strings.TrimLeft(kw, "*~"))
	cat, ok := a.engine.categoryKeywords[key]
	if !ok {
		return
	}
	if points > a.catWeight {
		a.catWeight = points
		a.category = cat
	}
}

func (a *accumulator) result(domainName string) domain.ScoredDomain {
	matched := a.matched
	if len(matched) == 0 {
		matched = nil
	}
	signals := a.signals
	if len(signals) == 0 {
		signals = nil
	}
	return domain.ScoredDomain{
		Domain:          domainName,
		Score:           a.score,
		Severity:        domain.SeverityFor(a.score),
		MatchedKeywords: matched,
		Signals:         signals,
		Category:        a.category,
	}
}

// Does:  Scores domainName; owner is the full name whose own brand does not count, "" for a hosted tenant.
func (e *Engine) scoreCore(domainName, owner string, profile *domain.Profile, cert domain.CertMeta, points *[]domain.SignalPoint) *accumulator {
	acc := e.newAccumulator()
	acc.points = points
	e.scoreKeywordTiers(acc, domainName, owner, profile)
	// Why: Shape, TLD and certificate signals fit most ordinary CT names, so a name with no keyword-family match scores 0.
	if len(acc.matched) == 0 {
		return e.newAccumulator()
	}
	e.scoreStructural(acc, domainName, profile)

	brandHit := contains(acc.signals, SignalBrandKeyword) ||
		contains(acc.signals, SignalHomoglyph) ||
		contains(acc.signals, SignalTyposquat)
	e.scoreCertSignals(acc, cert, brandHit)

	acc.addSignal(scoreMultiKeywordBonus(len(acc.matched)), SignalMultiKeyword)
	return acc
}

func (e *Engine) scoreKeywordTiers(acc *accumulator, domainName, owner string, profile *domain.Profile) {
	for _, kw := range matchKeywords(domainName, profile.BrandKeywords, brandKeywordPoints) {
		if owner != "" && isOwnBrand(owner, kw) {
			continue
		}
		acc.addKeyword(kw, brandKeywordPoints, SignalBrandKeyword)
	}
	for _, kw := range matchKeywords(domainName, profile.Keywords, genericKeywordPoints) {
		acc.addKeyword(kw, genericKeywordPoints, SignalGenericKeyword)
	}

	acc.addSignal(scorePunycode(domainName), SignalPunycode)
	for _, m := range scoreConfusableKeywords(domainName, profile.BrandKeywords, profile.Keywords) {
		acc.addKeyword(m.keyword, m.points, SignalHomoglyph)
	}

	for _, kw := range scoreTyposquat(domainName, profile.BrandKeywords) {
		acc.addKeyword(kw, typosquatPoints, SignalTyposquat)
	}
}

// Does:  Reports whether brand is the registrable label or the TLD of name, as on docusign.net or dev.microsoft.
func isOwnBrand(name, brand string) bool {
	base := domainutil.BaseDomain(name)
	label, _, _ := strings.Cut(base, ".")
	tld := base[strings.LastIndex(base, ".")+1:]
	return strings.EqualFold(label, brand) || strings.EqualFold(tld, brand)
}

func (e *Engine) scoreStructural(acc *accumulator, domainName string, profile *domain.Profile) {
	points, signal := e.scoreTLDTier(domainName, profile.SuspiciousTLDs)
	acc.addSignal(points, signal)

	tier := signal
	acc.addSignal(scoreNumericSLD(domainName, tier), SignalNumericSLD)

	brandHit := contains(acc.signals, SignalBrandKeyword) ||
		contains(acc.signals, SignalHomoglyph) ||
		contains(acc.signals, SignalTyposquat)
	keywordHit := len(acc.matched) > 0
	acc.addSignal(scoreDeceptivePrefix(domainName, keywordHit, tier != "", brandHit), SignalDeceptivePrefix)

	acc.addSignal(scoreDomainLength(domainName), SignalLongDomain)
	acc.addSignal(scoreHyphenDensity(domainName), SignalHyphens)
	acc.addSignal(scoreNumberSequences(domainName), SignalDigitSeq)
	acc.addSignal(scoreDGA(domainName), SignalEntropy)
}

// Why: Brand keywords are precise alone; generic keywords gain weight only alongside other signals.
const (
	brandKeywordPoints   = 3
	genericKeywordPoints = 1
)

func contains(slice []string, s string) bool {
	for _, v := range slice {
		if v == s {
			return true
		}
	}
	return false
}
