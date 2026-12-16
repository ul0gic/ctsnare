// Does:  Defines the signal keys and category values a scored hit carries.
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

const (
	CategoryCrypto      = "crypto"
	CategoryPhishing    = "phishing"
	CategoryAI          = "ai"
	CategoryHostedAbuse = "hosted-abuse"
	CategoryTracker     = "tracker"
)
