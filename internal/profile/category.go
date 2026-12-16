// Does:  Maps each built-in keyword to the category of the scam-type profile it comes from.
// Holds: A category is the name of a scam-type profile, and a keyword in several keeps the first in profile order.

package profile

import "strings"

func CategoryKeywords() map[string]string {
	m := make(map[string]string)
	register := func(category string, keywords ...[]string) {
		for _, list := range keywords {
			for _, kw := range list {
				k := strings.ToLower(kw)
				if _, exists := m[k]; !exists {
					m[k] = category
				}
			}
		}
	}
	for _, p := range scamProfiles {
		register(p.Name, p.BrandKeywords, p.Keywords)
	}
	return m
}
