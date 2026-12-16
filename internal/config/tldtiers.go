// Does:  Defines the burner and cheap TLD tiers, their built-in lists and their points.
// Holds: A configured tier replaces its built-in list whole, and an empty one falls back to it.

package config

// Why: Abuse moves between TLDs over time, so the tiers are set in the config file rather than only in code.
type TLDTiers struct {
	// Does:  Holds TLDs that lift a name which already matched a keyword to MED; alone they score nothing.
	Burner []string `toml:"burner"`

	// Does:  Holds TLDs worth one point, which matter only beside other signals.
	Cheap []string `toml:"cheap"`
}

// Why: Only a scoring test reads these, to hold scoring's own tier points equal to them.
const (
	BurnerTLDPoints = 6
	CheapTLDPoints  = 1
)

var DefaultBurnerTLDs = []string{
	".su", ".ru", ".tk", ".ml", ".ga", ".cf", ".gq",
	".cfd", ".sbs", ".icu", ".bond", ".xin", ".top", ".cc",
}

var DefaultCheapTLDs = []string{
	".xyz", ".click", ".buzz", ".monster", ".quest", ".rest",
	".lol", ".win", ".bet", ".vip", ".shop", ".casino",
	".cyou", ".boats", ".mom",
}

func ResolveTLDTiers(t TLDTiers) (burner, cheap []string) {
	burner = t.Burner
	if len(burner) == 0 {
		burner = DefaultBurnerTLDs
	}
	cheap = t.Cheap
	if len(cheap) == 0 {
		cheap = DefaultCheapTLDs
	}
	return burner, cheap
}
