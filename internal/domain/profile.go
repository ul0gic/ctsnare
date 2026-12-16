// Does:  Defines a keyword profile, built in or read from a TOML section of the config file, and the base it extends.
// Holds: Every list is optional, so a custom profile written before a list existed still loads and scores.

package domain

import "strings"

type Profile struct {
	Name string `toml:"name"`

	// Does:  Holds the generic terms, matched as case-insensitive substrings and weighted below brands.
	Keywords []string `toml:"keywords"`

	// Does:  Holds brand names, weighted above Keywords and the only names the typosquat check compares against.
	BrandKeywords []string `toml:"brand_keywords"`

	// Does:  Holds TLDs with their leading dot, such as .xyz.
	SuspiciousTLDs []string `toml:"suspicious_tlds"`

	// Does:  Holds suffixes whose names score zero whatever keywords they hold.
	SkipSuffixes []string `toml:"skip_suffixes"`

	Description string `toml:"description"`

	// Does:  Names the built-in profile whose lists a custom profile adds to.
	Extends string `toml:"extends"`
}

const legacyExtendsPrefix = "extends:"

// Does:  Returns the built-in a custom profile adds to, from extends or the older description "extends:<name>"; "" when none.
func (p Profile) Base() string {
	if p.Extends != "" {
		return p.Extends
	}
	if base, ok := strings.CutPrefix(p.Description, legacyExtendsPrefix); ok {
		return base
	}
	return ""
}
