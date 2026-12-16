// Does:  Groups hit references into bursts: names sharing issuer organization, last label and shape, issued within a gap of each other.
// Holds: Detect reads its input only and its result does not depend on the order of the references given.

package campaign

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ul0gic/ctsnare/internal/domain"
)

type Params struct {
	Gap time.Duration

	MinSize int

	AnnounceSize int

	Lookback time.Duration
}

type Burst struct {
	Key string

	Issuer string

	Suffix string

	Shape string

	Domains []string

	NewDomains []string

	// Does:  Holds the smallest campaign id a member already carries, or 0 when no member has one.
	ExistingID int64
}

type groupKey struct {
	issuer, suffix, shape string
}

type member struct {
	at  time.Time
	ref domain.HitRef
}

func Detect(refs []domain.HitRef, p Params) []Burst {
	groups := make(map[groupKey][]member)
	for _, r := range refs {
		if r.Issuer == "" || r.CertNotBefore.IsZero() {
			continue
		}
		suffix, shape := Shape(r.BaseDomain)
		k := groupKey{issuer: r.Issuer, suffix: suffix, shape: shape}
		groups[k] = append(groups[k], member{at: burstTime(r), ref: r})
	}

	var bursts []Burst
	for _, k := range slices.SortedFunc(maps.Keys(groups), compareKeys) {
		ms := groups[k]
		slices.SortFunc(ms, func(a, b member) int {
			return cmp.Or(a.at.Compare(b.at), strings.Compare(a.ref.Domain, b.ref.Domain))
		})
		start := 0
		for i := 1; i <= len(ms); i++ {
			if i < len(ms) && ms[i].at.Sub(ms[i-1].at) <= p.Gap {
				continue
			}
			if b, ok := newBurst(k, ms[start:i], p.MinSize); ok {
				bursts = append(bursts, b)
			}
			start = i
		}
	}
	return bursts
}

func burstTime(r domain.HitRef) time.Time {
	nb := r.CertNotBefore.UTC()
	// Why: Some certificate authorities stamp notBefore with the day only, which would make a key's whole day one burst.
	if h, m, s := nb.Clock(); h != 0 || m != 0 || s != 0 || nb.Nanosecond() != 0 {
		return nb
	}
	if !r.LoggedAt.IsZero() {
		return r.LoggedAt
	}
	return r.CreatedAt
}

func compareKeys(a, b groupKey) int {
	return cmp.Or(strings.Compare(a.issuer, b.issuer), strings.Compare(a.suffix, b.suffix), strings.Compare(a.shape, b.shape))
}

func newBurst(k groupKey, run []member, minSize int) (Burst, bool) {
	bases := make(map[string]struct{}, len(run))
	for _, m := range run {
		bases[m.ref.BaseDomain] = struct{}{}
	}
	if len(bases) < minSize {
		return Burst{}, false
	}
	b := Burst{
		Key:     k.issuer + "|" + k.suffix + "|" + k.shape,
		Issuer:  k.issuer,
		Suffix:  k.suffix,
		Shape:   k.shape,
		Domains: make([]string, 0, len(run)),
	}
	for _, m := range run {
		b.Domains = append(b.Domains, m.ref.Domain)
		if m.ref.CampaignID == 0 {
			b.NewDomains = append(b.NewDomains, m.ref.Domain)
			continue
		}
		if b.ExistingID == 0 || m.ref.CampaignID < b.ExistingID {
			b.ExistingID = m.ref.CampaignID
		}
	}
	return b, true
}
