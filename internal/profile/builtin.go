// Does:  Defines the built-in keyword profiles and the suffix lists every profile skips or watches.
// Holds: Built-in keywords are lowercase ASCII, so lower-casing them while scoring never allocates.

package profile

import "github.com/ul0gic/ctsnare/internal/domain"

var GlobalSkipSuffixes = []string{
	"cloudflaressl.com",
	"amazonaws.com",
	"amazonaws.com.cn",
	"azurewebsites.net",
	"azurefd.net",
	"azure-api.net",
	"windows.net",
	"microsoftonline.com",
	"googleusercontent.com",
	"google.com",
	"googleapis.com",
	"gstatic.com",
	"1e100.net",
	"fastly.net",
	"akamaiedge.net",
	"akamai.net",
	"edgekey.net",
	"cloudfront.net",
	"trafficmanager.net",
	"herokuapp.com",
	"herokuspace.com",
	"appspot.com",
	"gitlab.io",
	"fly.dev",
	"render.com",
	"railway.app",
	"onrender.com",
	// Why: These hosts issue a steady churn of cloud test certificates on CT logs.
	"aws.dev",
	"a2z.eu",
	"crm.dev",
	"sslip.io",
	"nip.io",
	"xip.io",
	"apple.com",
	"icloud.com",
	"amazon.com",
	"facebook.com",
	"meta.com",
	"instagram.com",
	"whatsapp.net",
	"linkedin.com",
	"microsoft.com",
	"office.com",
	"office365.com",
	"outlook.com",
	"live.com",
	"netflix.com",
	"paypal.com",
	"google.co",
}

// Why: Free hosting platforms are watched rather than skipped, so brand phishing on a tenant is still scored.
var WatchPlatformSuffixes = []string{
	"pages.dev",
	"workers.dev",
	"r2.dev",
	"web.app",
	"firebaseapp.com",
	"netlify.app",
	"vercel.app",
	"glitch.me",
	"repl.co",
	"github.io",
	"weebly.com",
	"wixsite.com",
}

var DefaultUserAdditions = []string{
	"jpmchase.net",
	"sailpoint.com",
	"identitynow-demo.com",
	"appdomain.cloud",
	"therapymatch.info",
}

var CryptoProfile = domain.Profile{
	Name: "crypto",
	BrandKeywords: []string{
		"bitcoin", "ethereum", "binance", "coinbase", "metamask",
		"trustwallet", "ledger", "trezor", "opensea", "uniswap",
		"pancakeswap", "solana", "cardano",
		"1xbet", "bet365", "betway",
	},
	Keywords: []string{
		"airdrop", "presale", "giveaway", "rugpull",
		"moonshot", "pump-and", "freemint",
		"defi", "swap", "staking", "yield-farm", "liquidity",
		"flashloan", "smartcontract", "blockchain",
		"casino", "jackpot", "sportsbet",
		"slots", "poker", "roulette", "blackjack",
		"lottery", "gambling",
		"wallet", "token", "mining", "crypto", "nft",
	},
	SuspiciousTLDs: []string{
		".xyz", ".top", ".vip", ".win", ".bet",
		".casino", ".click", ".buzz", ".icu", ".monster",
		".quest", ".sbs", ".cfd", ".rest",
	},
	SkipSuffixes: GlobalSkipSuffixes,
	Description:  "Cryptocurrency scams, underground casinos, and financial fraud",
}

var PhishingProfile = domain.Profile{
	Name: "phishing",
	BrandKeywords: []string{
		"paypal", "netflix", "microsoft", "instagram", "facebook",
		"whatsapp", "telegram", "dropbox", "docusign", "linkedin",
		"snapchat", "tiktok", "twitter", "discord", "spotify",
		"chase", "wellsfargo", "bankofamerica", "citibank", "hsbc",
		"barclays", "santander", "capitalone",
		"dhl", "fedex", "usps", "royalmail",
	},
	Keywords: []string{
		"signin", "login", "verify", "password", "credential",
		"banking", "webscr", "authenticate", "suspended", "unauthorized",
		"security-alert", "helpdesk", "verification",
	},
	SuspiciousTLDs: []string{
		".xyz", ".top", ".click", ".buzz",
		".icu", ".monster", ".tk", ".ml", ".ga",
		".cf", ".quest", ".sbs", ".cfd", ".rest",
	},
	SkipSuffixes: GlobalSkipSuffixes,
	Description:  "Credential phishing and brand impersonation domains",
}

var AIProfile = domain.Profile{
	Name: "ai",
	BrandKeywords: []string{
		"openai", "chatgpt", "anthropic", "claude", "gemini",
		"copilot", "midjourney", "deepseek", "perplexity",
		"huggingface", "stability-ai", "grok-ai",
	},
	Keywords: []string{
		"airdrop", "free-credits", "gpt", "llm", "prompt",
	},
	SuspiciousTLDs: []string{
		".xyz", ".top", ".click", ".buzz", ".icu",
		".monster", ".quest", ".sbs", ".cfd", ".rest", ".app",
	},
	SkipSuffixes: GlobalSkipSuffixes,
	Description:  "AI/LLM product and vendor impersonation scams",
}

var AllProfile = buildAllProfile()

func buildAllProfile() domain.Profile {
	brand := mergeUnique(CryptoProfile.BrandKeywords, PhishingProfile.BrandKeywords)
	brand = mergeUnique(brand, AIProfile.BrandKeywords)
	keywords := mergeUnique(CryptoProfile.Keywords, PhishingProfile.Keywords)
	keywords = mergeUnique(keywords, AIProfile.Keywords)
	tlds := mergeUnique(CryptoProfile.SuspiciousTLDs, PhishingProfile.SuspiciousTLDs)
	tlds = mergeUnique(tlds, AIProfile.SuspiciousTLDs)

	return domain.Profile{
		Name:           "all",
		BrandKeywords:  brand,
		Keywords:       keywords,
		SuspiciousTLDs: tlds,
		SkipSuffixes:   GlobalSkipSuffixes,
		Description:    "Combined profile — all keywords and TLDs from crypto + phishing + ai",
	}
}

func mergeUnique(a, b []string) []string {
	seen := make(map[string]struct{}, len(a)+len(b))
	result := make([]string, 0, len(a)+len(b))

	for _, s := range a {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			result = append(result, s)
		}
	}
	for _, s := range b {
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			result = append(result, s)
		}
	}

	return result
}
