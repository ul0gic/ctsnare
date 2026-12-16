// Does:  Scores a stored hit again under the current rules, from the certificate facts the hit keeps.
// Holds: A hit with no stored end date keeps a stored short-lived fact, so a rescore never drops that signal for want of data.

package scoring

import "github.com/ul0gic/ctsnare/internal/domain"

func (e *Engine) Rescore(hit domain.Hit, profile *domain.Profile) domain.ScoredDomain {
	meta := domain.NewCertMeta(hit.IssuerCN, hit.Issuer, hit.CertNotBefore, hit.CertNotAfter, len(hit.SANDomains))
	// Why: A row with no end date has no validity, but its stored short-lived-brand signal proves the certificate was short-lived.
	if hit.CertNotAfter.IsZero() && contains(hit.Signals, SignalShortLivedBrand) {
		meta.ValidityDays = shortValidityDays
	}
	return e.ScoreWithCert(hit.Domain, profile, meta)
}
