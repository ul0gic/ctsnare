// Does:  Declares the scoring, storage and profile-loading interfaces, and the certificate facts scoring reads with their one builder.
// Holds: A Store implementation is safe for concurrent use by every goroutine that shares it.

package domain

import (
	"context"
	"time"
)

type CertMeta struct {
	SANCount int

	// Does:  Holds the certificate lifetime in days; zero is unknown and skips the lifetime heuristic.
	ValidityDays int

	// Does:  Holds the issuer CN and organization joined, matched against free certificate authorities; empty skips it.
	Issuer string
}

func NewCertMeta(issuerCN, issuerOrg string, notBefore, notAfter time.Time, names int) CertMeta {
	meta := CertMeta{SANCount: names}
	switch {
	case issuerCN == "":
		meta.Issuer = issuerOrg
	case issuerOrg == "":
		meta.Issuer = issuerCN
	default:
		meta.Issuer = issuerCN + " " + issuerOrg
	}
	if !notBefore.IsZero() && notAfter.After(notBefore) {
		meta.ValidityDays = int(notAfter.Sub(notBefore).Hours() / 24)
	}
	return meta
}

type Scorer interface {
	// Does:  Returns a score of 0 for no match, and the caller drops the name.
	Score(domain string, profile *Profile) ScoredDomain

	// Holds: A zero CertMeta scores exactly as Score does.
	ScoreWithCert(domain string, profile *Profile, cert CertMeta) ScoredDomain
}

type Store interface {
	// Does:  Fails when the domain is already stored; UpsertHit is the write path that merges.
	InsertHit(ctx context.Context, hit Hit) error

	QueryHits(ctx context.Context, filter QueryFilter) ([]Hit, error)

	UpsertHit(ctx context.Context, hit Hit) error

	Stats(ctx context.Context) (DBStats, error)

	ClearAll(ctx context.Context) error

	ClearSession(ctx context.Context, session string) error

	SetBookmark(ctx context.Context, domain string, bookmarked bool) error

	DeleteHit(ctx context.Context, domain string) error

	DeleteHits(ctx context.Context, domains []string) error

	UpdateEnrichment(ctx context.Context, domain string, isLive bool, resolvedIPs []string, hostingProvider string, httpStatus int) error

	CountByBaseDomain(ctx context.Context, baseDomain string) (int, error)

	QueryHitsByBaseDomain(ctx context.Context, baseDomain string) ([]Hit, error)

	// Does:  Groups the names by each IP that hosts two or more of them, leaving out CDN edge IPs.
	NetworkClusters(ctx context.Context) ([]NetworkCluster, error)

	Close() error
}

type ProfileLoader interface {
	LoadProfile(name string) (*Profile, error)

	// Holds: Returns the built-in and custom profile names together, sorted.
	ListProfiles() []string
}
