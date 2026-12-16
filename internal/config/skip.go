// Does:  Merges the global skip suffixes with the user's additions and removals into the form the scorer matches.
// Holds: Every entry is in track-target normal form, none is empty or repeated, and a removal drops only a global entry.

package config

import "github.com/ul0gic/ctsnare/internal/domainutil"

func MergeSkipSuffixes(globals []string, overrides SkipOverrides) []string {
	removals := make(map[string]struct{}, len(overrides.Removals))
	for _, r := range overrides.Removals {
		removals[domainutil.NormalizeTrackTarget(r)] = struct{}{}
	}

	seen := make(map[string]struct{}, len(globals)+len(overrides.Additions))
	result := make([]string, 0, len(globals)+len(overrides.Additions))

	for _, g := range globals {
		n := domainutil.NormalizeTrackTarget(g)
		if n == "" {
			continue
		}
		if _, removed := removals[n]; removed {
			continue
		}
		if _, dup := seen[n]; dup {
			continue
		}
		seen[n] = struct{}{}
		result = append(result, n)
	}

	for _, a := range overrides.Additions {
		n := domainutil.NormalizeTrackTarget(a)
		if n == "" {
			continue
		}
		if _, dup := seen[n]; dup {
			continue
		}
		seen[n] = struct{}{}
		result = append(result, n)
	}

	return result
}
