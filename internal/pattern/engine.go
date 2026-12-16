// Does:  Learns a campaign's pattern, arms it only when it is rare among other stored hits, and runs the periodic pass.
// Holds: A pattern is armed only on a full sample with at most MaxPerThousand matches per 1,000; every rejection carries a fixed reason.

package pattern

import (
	"context"
	"errors"
	"time"
)

type Status string

const (
	StatusArmed    Status = "armed"
	StatusRejected Status = "rejected"
	StatusRetired  Status = "retired"
)

const (
	reasonTooFewNames      = "too few names"
	reasonTooVaried        = "too varied"
	reasonTooFewStoredHits = "too few stored hits"
	reasonTooLoose         = "too loose"
)

// Why: Ten campaigns, each tested against a full sample, is what one pass is budgeted to take; the rest wait for the next pass.
const passCandidates = 10

var ErrExists = errors.New("campaign already has a pattern")

type Record struct {
	ID            int64
	CampaignID    int64
	Spec          Spec
	Status        Status
	Reason        string
	Trained       int
	Sample        int
	SampleMatches int
	CreatedAt     time.Time
	RetiredAt     time.Time
}

type Params struct {
	Settle       time.Duration
	RetireAfter  time.Duration
	AnnounceSize int
}

type PassResult struct {
	Armed    []Record
	Rejected int
	Retired  int
}

type Store interface {
	PatternCandidates(ctx context.Context, minSize int, since time.Time, settledBefore time.Time, limit int) ([]int64, error)
	CampaignBaseDomains(ctx context.Context, campaignID int64) ([]string, error)
	RecentBaseDomains(ctx context.Context, excludeCampaign int64, limit int) ([]string, error)
	SavePattern(ctx context.Context, rec Record, at time.Time) (id int64, err error)
	ListPatterns(ctx context.Context, status Status) ([]Record, error)
	RetirePatterns(ctx context.Context, idleBefore time.Time, maxArmed int, at time.Time) (retired int, err error)
	RetirePattern(ctx context.Context, id int64, reason string, at time.Time) error
}

type Engine struct {
	store  Store
	params Params
}

func NewEngine(store Store, p Params) *Engine {
	return &Engine{store: store, params: p}
}

// Does:  Learns, tests and saves one campaign's pattern; the sample is read only when learning succeeded.
func (e *Engine) Learn(ctx context.Context, campaignID int64, now time.Time) (Record, error) {
	names, err := e.store.CampaignBaseDomains(ctx, campaignID)
	if err != nil {
		return Record{}, err
	}
	rec := Record{CampaignID: campaignID, Status: StatusRejected, CreatedAt: now}
	spec, trained, learnErr := learn(names)
	rec.Trained = trained
	switch {
	case errors.Is(learnErr, ErrTooFew):
		rec.Reason = reasonTooFewNames
	case errors.Is(learnErr, ErrTooVaried):
		rec.Reason = reasonTooVaried
	default:
		var sample []string
		if sample, err = e.store.RecentBaseDomains(ctx, campaignID, SampleSize); err != nil {
			return Record{}, err
		}
		rec.Spec = spec
		rec.Sample = len(sample)
		for _, name := range sample {
			if spec.Match(name) {
				rec.SampleMatches++
			}
		}
		rec.Status, rec.Reason = judge(rec.Sample, rec.SampleMatches)
	}
	id, err := e.store.SavePattern(ctx, rec, now)
	if err != nil {
		return Record{}, err
	}
	rec.ID = id
	return rec, nil
}

func judge(sample, matches int) (Status, string) {
	if sample < SampleSize {
		return StatusRejected, reasonTooFewStoredHits
	}
	if matches*1000 > sample*MaxPerThousand {
		return StatusRejected, reasonTooLoose
	}
	return StatusArmed, ""
}

// Holds: On a store error the pass stops and the result so far is returned beside it, so a pattern already saved is never dropped.
func (e *Engine) Pass(ctx context.Context, now time.Time) (PassResult, error) {
	var res PassResult
	ids, err := e.store.PatternCandidates(ctx, e.params.AnnounceSize, now.Add(-e.params.RetireAfter), now.Add(-e.params.Settle), passCandidates)
	if err != nil {
		return res, err
	}
	for _, id := range ids[:min(len(ids), passCandidates)] {
		var rec Record
		if rec, err = e.Learn(ctx, id, now); err != nil {
			return res, err
		}
		if rec.Status == StatusArmed {
			res.Armed = append(res.Armed, rec)
		} else {
			res.Rejected++
		}
	}
	retired, err := e.store.RetirePatterns(ctx, now.Add(-e.params.RetireAfter), MaxArmed, now)
	if err != nil {
		return res, err
	}
	res.Retired = retired
	return res, nil
}
