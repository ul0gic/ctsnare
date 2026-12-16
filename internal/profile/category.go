// Does:  Maps each built-in keyword to the category of the profile it comes from.
// Holds: A keyword in several profiles keeps the first category registered: crypto, then phishing, then ai.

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
	register("crypto", CryptoProfile.BrandKeywords, CryptoProfile.Keywords)
	register("phishing", PhishingProfile.BrandKeywords, PhishingProfile.Keywords)
	register("ai", AIProfile.BrandKeywords, AIProfile.Keywords)
	return m
}
