// Does:  Runs one campaign pass: detects bursts among recent hits, records them as campaigns in bounded batches and picks the ones to announce.
// Holds: A hit that already belongs to a campaign is never moved; a campaign is announced only by the write that takes it to AnnounceSize.

package campaign

import (
	"context"
	"time"

	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
)

// Why: 2,000 members hold the write lock for about 0.25 s of work and one commit, a twentieth of the busy timeout RecordHits waits inside.
const BatchMembers = 2000

type Engine struct {
	store  domain.CampaignStore
	params Params
}

type PassResult struct {
	Created int

	// Does:  Counts hits storage gave a campaign id in this pass, new campaigns' members included: hits, not names.
	Joined int

	Announce []domain.Campaign
}

func ParamsFrom(cfg config.CampaignsConfig) Params {
	return Params{
		Gap:          cfg.Gap,
		MinSize:      cfg.MinSize,
		AnnounceSize: cfg.AnnounceSize,
		Lookback:     6 * time.Hour,
	}
}

func NewEngine(store domain.CampaignStore, p Params) *Engine {
	return &Engine{store: store, params: p}
}

// Holds: On a store error the result of the batches already committed is returned beside it, never dropped.
func (e *Engine) Pass(ctx context.Context, since time.Time) (PassResult, error) {
	var res PassResult
	refs, err := e.store.RecentHitRefs(ctx, since)
	if err != nil {
		return res, err
	}
	var batch []domain.BurstWrite
	members := 0
	for _, b := range Detect(refs, e.params) {
		w := domain.BurstWrite{CampaignID: b.ExistingID, Domains: b.NewDomains}
		if b.ExistingID == 0 {
			w.Campaign = domain.Campaign{Key: b.Key, Issuer: b.Issuer, Suffix: b.Suffix, Shape: b.Shape}
			w.Domains = b.Domains
		} else if len(b.NewDomains) == 0 {
			continue
		}
		batch = append(batch, w)
		members += len(w.Domains)
		if members < BatchMembers {
			continue
		}
		if err = e.write(ctx, batch, &res); err != nil {
			return res, err
		}
		batch, members = nil, 0
	}
	err = e.write(ctx, batch, &res)
	return res, err
}

// Does:  Records one batch and adds all it wrote to res, each campaign it took to AnnounceSize as storage returned it.
// Holds: Nothing that can fail runs after the commit, so every committed result reaches res.
func (e *Engine) write(ctx context.Context, batch []domain.BurstWrite, res *PassResult) error {
	written, err := e.store.RecordBursts(ctx, batch)
	if err != nil {
		return err
	}
	for i, w := range written {
		if batch[i].CampaignID == 0 && w.Campaign.ID != 0 {
			res.Created++
		}
		res.Joined += w.Joined
		if w.Before < e.params.AnnounceSize && w.Campaign.BaseDomainCount >= e.params.AnnounceSize {
			res.Announce = append(res.Announce, w.Campaign)
		}
	}
	return nil
}
