// Does:  Normalizes track targets and matches a name against them as the apex or any subdomain.
// Holds: A name matches a target only when equal to it or ending in a dot and the target, so notopenai.com never matches openai.com.

package domainutil

import "strings"

func NormalizeTrackTarget(target string) string {
	t := strings.ToLower(strings.TrimSpace(target))
	t = strings.TrimPrefix(t, "*.")
	t = strings.TrimPrefix(t, ".")
	t = strings.TrimSuffix(t, ".")
	return t
}

func NormalizeTrackTargets(targets []string) []string {
	if len(targets) == 0 {
		return nil
	}
	out := make([]string, 0, len(targets))
	for _, t := range targets {
		if n := NormalizeTrackTarget(t); n != "" {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Holds: Matches exactly the names storage's domain predicate matches, given a target NormalizeTrackTarget returned.
func MatchesTrackTarget(d, target string) bool {
	if target == "" {
		return false
	}
	dl := strings.ToLower(d)
	if dl == target {
		return true
	}
	return strings.HasSuffix(dl, "."+target)
}

func MatchesAnyTrackTarget(d string, targets []string) bool {
	for _, t := range targets {
		if MatchesTrackTarget(d, t) {
			return true
		}
	}
	return false
}
