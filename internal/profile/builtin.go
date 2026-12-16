// Does:  Defines the built-in scam-type keyword profiles and the suffix lists every profile skips or watches.
// Holds: Built-in keywords are lowercase ASCII, so lower-casing them while scoring never allocates.

package profile

import (
	"slices"

	"github.com/ul0gic/ctsnare/internal/domain"
)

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
	// Why: OpenAI hosts these (registered through MarkMonitor on its Cloudflare nameservers), and their tenants flood CT logs.
	"chatgpt.site",
	"chatgpt-team.site",
	"microsoft-int.com",
	"amazonaws.eu",
	"amazon.dev",
	"amazonwebservices.com.cn",
	"amazonwebservices.eu",
	"microsoft-falcon.net",
	"amazongamelift.com",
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

// Why: A word over four letters matches anywhere, so none sits inside a common word but a few core lures worth 1 point.
var scamProfiles = []domain.Profile{
	{
		Name: "account",
		BrandKeywords: []string{
			"paypal", "microsoft", "office365", "netflix", "instagram",
			"facebook", "whatsapp", "telegram", "docusign", "dropbox",
			"icloud", "appleid", "linkedin", "snapchat", "tiktok",
			"amazon", "discord", "adobe",
		},
		Keywords: []string{
			"signin", "sign-in", "login", "log-in", "verify", "verification", "suspended",
			"unlock", "password", "credential", "webscr", "unauthorized",
			"security-alert", "reactivate", "confirm-identity",
		},
		SuspiciousTLDs: []string{
			".xyz", ".top", ".click", ".buzz", ".icu", ".monster",
			".tk", ".ml", ".ga", ".cf", ".quest", ".sbs", ".cfd",
			".rest", ".online", ".site",
		},
		SkipSuffixes: GlobalSkipSuffixes,
		Description:  "Account and credential phishing: bait brands and sign-in lures",
	},
	{
		Name: "delivery",
		BrandKeywords: []string{
			"usps", "ups", "fedex", "dhl", "dpd", "royalmail", "evri",
			"parcelforce", "postnl", "canadapost", "auspost", "laposte",
			"correos", "chronopost", "japanpost", "purolator",
			"ezpass", "e-zpass", "sunpass", "fastrak", "txtag", "ezdrive",
		},
		Keywords: []string{
			"redeliver", "re-deliver", "parcel", "toll", "unpaid",
			"reschedule", "undelivered", "postage", "customs-fee",
		},
		SuspiciousTLDs: []string{
			".top", ".xin", ".vip", ".cc", ".icu", ".xyz", ".shop",
			".info", ".online", ".bond", ".cyou", ".sbs", ".win", ".life",
		},
		SkipSuffixes: GlobalSkipSuffixes,
		Description:  "Parcel redelivery and unpaid toll text scams",
	},
	{
		Name: "drainer",
		BrandKeywords: []string{
			"metamask", "trustwallet", "phantom", "coinbase", "binance",
			"uniswap", "opensea", "walletconnect", "pancakeswap",
			"ledgerlive", "trezor", "solflare", "raydium", "arbitrum",
			"zksync", "layerzero", "kraken",
		},
		Keywords: []string{
			"airdrop", "claim", "revoke", "presale", "whitelist", "giveaway",
			"freemint", "rugpull", "seedphrase", "seed-phrase",
			"dapp", "defi", "nft", "web3",
		},
		SuspiciousTLDs: []string{
			".xyz", ".app", ".top", ".click", ".site", ".online",
			".network", ".finance", ".icu", ".sbs", ".cfd", ".buzz",
		},
		SkipSuffixes: GlobalSkipSuffixes,
		Description:  "Wallet drainers and fake airdrops",
	},
	{
		Name: "investment",
		BrandKeywords: []string{
			"etoro", "plus500", "robinhood", "metatrader", "bybit",
			"kucoin", "okx", "bitget", "quantumai", "immediateedge",
		},
		Keywords: []string{
			"trading", "forex", "investment", "hyip", "copytrade", "recover",
			"binaryoption", "binary-option", "fundsrecovery",
			"funds-recovery", "fundrecovery", "assetrecovery",
			"recoverfunds", "passiveincome", "dailyprofit",
			"cryptoinvest", "bitcoin",
		},
		SuspiciousTLDs: []string{
			".pro", ".trade", ".finance", ".xyz", ".top", ".online",
			".site", ".vip", ".club", ".ltd", ".company", ".icu",
		},
		SkipSuffixes: GlobalSkipSuffixes,
		Description:  "Fake trading platforms and fund recovery scams",
	},
	{
		Name: "government",
		BrandKeywords: []string{
			"irs", "hmrc", "govuk", "gov-uk", "mygov", "dvla", "ssa",
			"dmv", "impots", "belastingdienst", "skatteverket",
		},
		Keywords: []string{
			"taxrefund", "tax-refund", "taxreturn", "tax-return",
			"refund", "penalty", "rebate", "stimulus", "pcn", "parkingfine",
			"parking-fine", "ulez", "counciltax", "council-tax",
			"summons", "overdue",
		},
		SuspiciousTLDs: []string{
			".top", ".xyz", ".icu", ".online", ".site", ".info",
			".cc", ".xin", ".vip", ".sbs", ".cfd", ".click",
		},
		SkipSuffixes: GlobalSkipSuffixes,
		Description:  "Tax refund, fine and benefit lures in a government's name",
	},
	{
		Name: "casino",
		BrandKeywords: []string{
			"1xbet", "vavada", "mostbet", "pinup", "melbet", "1win",
			"joycasino", "azino777", "riobet", "fonbet", "pokerdom",
			"catcasino", "bet365", "betway",
		},
		Keywords: []string{
			"kazino", "kasino", "zerkalo", "rabochee", "casino",
			"jackpot", "roulette", "blackjack", "poker", "freespins",
			"free-spins", "sportsbet", "gambling", "lottery", "stavki",
			"bukmeker",
		},
		SuspiciousTLDs: []string{
			".bet", ".casino", ".win", ".vip", ".top", ".xyz",
			".fun", ".games", ".lol", ".click", ".buzz", ".monster",
		},
		SkipSuffixes: GlobalSkipSuffixes,
		Description:  "Gambling scams and Russian-language casino mirrors",
	},
	{
		Name: "ai",
		BrandKeywords: []string{
			"openai", "chatgpt", "claude", "gemini", "copilot",
			"midjourney", "deepseek", "perplexity", "huggingface",
			"stabilityai", "grok", "elevenlabs", "runwayml",
		},
		Keywords: []string{
			"free-credits", "freecredits", "ai-credits", "aitoken",
			"ai-token", "aivideo", "aigenerator", "freegpt",
		},
		SuspiciousTLDs: []string{
			".xyz", ".top", ".click", ".buzz", ".icu", ".monster",
			".quest", ".sbs", ".cfd", ".rest", ".app",
		},
		SkipSuffixes: GlobalSkipSuffixes,
		Description:  "Fake AI apps and free-credit scams",
	},
}

// Why: These ordinary words sit one edit from a brand (finance from binance), so they never count as a typosquat.
var NotTyposquats = []string{
	"finance", "openapi", "postal", "lacoste", "trevor", "tresor",
	"gcloud", "mcloud", "pinus",
}

var allProfile = buildAllProfile()

func buildAllProfile() domain.Profile {
	var brand, keywords, tlds []string
	for _, p := range scamProfiles {
		brand = mergeUnique(brand, p.BrandKeywords)
		keywords = mergeUnique(keywords, p.Keywords)
		tlds = mergeUnique(tlds, p.SuspiciousTLDs)
	}

	return domain.Profile{
		Name:           "all",
		BrandKeywords:  brand,
		Keywords:       keywords,
		SuspiciousTLDs: tlds,
		SkipSuffixes:   GlobalSkipSuffixes,
		Description:    "Every scam type's keywords and TLDs combined",
	}
}

func builtinProfiles() []domain.Profile {
	return append(slices.Clone(scamProfiles), allProfile)
}

// Does:  Lists the built-in profile names in order, for help text and for refusing an unknown base.
func BuiltinNames() []string {
	builtins := builtinProfiles()
	names := make([]string, len(builtins))
	for i, p := range builtins {
		names[i] = p.Name
	}
	return names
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
