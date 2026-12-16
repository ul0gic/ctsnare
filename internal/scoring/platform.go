// Does:  Scores a domain under a watched free-hosting platform by its tenant labels alone.
// Holds: A hosted domain scores above zero only when a brand, typosquat or homoglyph signal fires on its tenant.

package scoring

import (
	"strings"

	"github.com/ul0gic/ctsnare/internal/domain"
)

const platformBonusPoints = 2

func (e *Engine) matchWatchPlatform(lower string) string {
	best := ""
	for _, p := range e.watchPlatforms {
		suffix := strings.ToLower(p)
		if lower == suffix || strings.HasSuffix(lower, "."+suffix) {
			// Why: The longest suffix wins, so a general platform suffix never shadows a more specific one.
			if len(suffix) > len(best) {
				best = suffix
			}
		}
	}
	return best
}

func (e *Engine) scorePlatformTenant(domainName, lower, platform string, profile *domain.Profile, cert domain.CertMeta, points *[]domain.SignalPoint) domain.ScoredDomain {
	tenant := strings.TrimSuffix(lower, "."+platform)
	if tenant == lower || tenant == "" {
		return domain.ScoredDomain{Domain: domainName}
	}

	// Why: The suffix list makes a tenant its own registrable domain, so paypal.pages.dev would pass as PayPal's own.
	acc := e.scoreCore(tenant, "", profile, cert, points)

	brandSignal := contains(acc.signals, SignalBrandKeyword) ||
		contains(acc.signals, SignalTyposquat) ||
		contains(acc.signals, SignalHomoglyph)
	if !brandSignal {
		return domain.ScoredDomain{Domain: domainName}
	}

	acc.addSignal(platformBonusPoints, SignalHostedAbuse)
	acc.category = CategoryHostedAbuse

	result := acc.result(domainName)
	result.Domain = domainName
	return result
}
