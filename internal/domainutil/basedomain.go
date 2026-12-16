// Does:  Answers registrable-domain and public-suffix questions about a name from the list compiled into golang.org/x/net.
// Holds: All three read a name as lower case with its "*." and one trailing dot removed, and only this file imports the list.

package domainutil

import (
	"net/netip"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Why: The list lookup is case-sensitive, and rows stored by older releases can hold upper case.
func suffixListName(domainName string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(domainName, "*."), "."))
}

func BaseDomain(domainName string) string {
	name := suffixListName(domainName)
	base, err := publicsuffix.EffectiveTLDPlusOne(name)
	// Why: The lookup refuses a public suffix, a single label or an IP address, and each such name is its own base domain.
	if err != nil {
		return name
	}
	return base
}

// Holds: An IP address and the empty name are never a suffix, though the list's lookup returns either one whole.
func IsPublicSuffix(domainName string) bool {
	name := suffixListName(domainName)
	if name == "" {
		return false
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return false
	}
	suffix, _ := publicsuffix.PublicSuffix(name)
	return suffix == name
}

func HasListedSuffix(domainName string) bool {
	name := suffixListName(domainName)
	if _, err := netip.ParseAddr(name); err == nil {
		return false
	}
	suffix, icann := publicsuffix.PublicSuffix(name)
	// Why: A private-section match comes back as not ICANN, and only the default rule returns a single label that is not ICANN.
	return icann || strings.Contains(suffix, ".")
}
