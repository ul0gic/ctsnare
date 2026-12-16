// Does:  Builds the scoring engine and loads a profile the way every scoring command needs them.
// Holds: Every command that scores builds its engine and profile here, so a name scores alike in each.

package cmd

import (
	"github.com/ul0gic/ctsnare/internal/config"
	"github.com/ul0gic/ctsnare/internal/domain"
	"github.com/ul0gic/ctsnare/internal/profile"
	"github.com/ul0gic/ctsnare/internal/scoring"
)

func buildScorer(cfg *config.Config) *scoring.Engine {
	burnerTLDs, cheapTLDs := config.ResolveTLDTiers(cfg.TLDTiers)
	return scoring.NewEngine(scoring.Config{
		BurnerTLDs:       burnerTLDs,
		CheapTLDs:        cheapTLDs,
		WatchPlatforms:   profile.WatchPlatformSuffixes,
		CategoryKeywords: profile.CategoryKeywords(),
	})
}

func loadProfile(cfg *config.Config, name string) (*domain.Profile, error) {
	prof, err := profile.NewManager(cfg.CustomProfiles).LoadProfile(name)
	if err != nil {
		return nil, err
	}
	// Why: The merged list replaces the profile's own suffixes, so the user's skip edits apply to every profile.
	prof.SkipSuffixes = config.MergeSkipSuffixes(profile.GlobalSkipSuffixes, cfg.SkipOverrides)
	return prof, nil
}
