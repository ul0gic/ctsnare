// Does:  Defines the signal keys a scored hit carries and the category values scoring sets itself.
// Holds: Each value is stored with hits and matched by saved queries, so an existing value is never renamed.

package scoring

const (
	SignalBrandKeyword    = "brand-keyword"
	SignalGenericKeyword  = "generic-keyword"
	SignalTyposquat       = "typosquat"
	SignalHomoglyph       = "homoglyph"
	SignalPunycode        = "punycode"
	SignalSuspiciousTLD   = "suspicious-tld"
	SignalBurnerTLD       = "burner-tld"
	SignalNumericSLD      = "numeric-sld"
	SignalDeceptivePrefix = "deceptive-prefix"
	SignalEntropy         = "entropy"
	SignalLongDomain      = "long-domain"
	SignalHyphens         = "hyphens"
	SignalDigitSeq        = "digit-seq"
	SignalSANCount        = "san-count"
	SignalShortLivedBrand = "short-lived-brand"
	SignalFreeCABrand     = "free-ca-brand"
	SignalHostedAbuse     = "hosted-abuse"
	SignalMultiKeyword    = "multi-keyword"
)

// Why: A keyword hit's category is its scam-type profile's name, which the profile package owns.
const (
	CategoryHostedAbuse = "hosted-abuse"
	CategoryTracker     = "tracker"
)
