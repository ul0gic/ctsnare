// Does:  Defines a keyword profile, built in or read from a TOML section of the config file.
// Holds: Every list is optional, so a custom profile written before a list existed still loads and scores.

package domain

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
}
