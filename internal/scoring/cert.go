// Does:  Scores certificate signals: a large SAN set, and a short-lived or free-CA certificate behind a brand hit.
// Holds: A zero CertMeta adds no points, and short-lived plus free-CA points never exceed certIssuerCap.

package scoring

import (
	"strings"

	"github.com/ul0gic/ctsnare/internal/domain"
)

const (
	largeSANCount     = 20
	shortValidityDays = 90
	certSANPoints     = 1
	certShortLived    = 1
	certFreeCAPoints  = 1
	// Why: Short-lived and free-CA describe the same free-CA abuse, so their points share one cap.
	certIssuerCap = 2
)

var freeCASubstrings = []string{
	"let's encrypt",
	"lets encrypt",
	"letsencrypt",
	"zerossl",
	"google trust services",
}

func (e *Engine) scoreCertSignals(acc *accumulator, cert domain.CertMeta, brandHit bool) {
	if cert.SANCount >= largeSANCount {
		acc.addSignal(certSANPoints, SignalSANCount)
	}

	if !brandHit {
		return
	}

	issuerContribution := 0
	shortLived := cert.ValidityDays > 0 && cert.ValidityDays <= shortValidityDays
	freeCA := isFreeCA(cert.Issuer)

	if shortLived {
		issuerContribution += certShortLived
	}
	if freeCA {
		issuerContribution += certFreeCAPoints
	}
	if issuerContribution > certIssuerCap {
		issuerContribution = certIssuerCap
	}

	remaining := issuerContribution
	if shortLived {
		give := min2(certShortLived, remaining)
		acc.addSignal(give, SignalShortLivedBrand)
		remaining -= give
	}
	if freeCA {
		acc.addSignal(remaining, SignalFreeCABrand)
	}
}

func isFreeCA(issuer string) bool {
	if issuer == "" {
		return false
	}
	lower := strings.ToLower(issuer)
	for _, sub := range freeCASubstrings {
		if strings.Contains(lower, sub) {
			return true
		}
	}
	return false
}

func min2(a, b int) int {
	if a < b {
		return a
	}
	return b
}
