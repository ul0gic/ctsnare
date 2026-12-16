# Scoring


Every name in a certificate is scored on its own; the total maps to a severity. Each heuristic adds a stable signal key, stored with the hit and filterable with `query --signal`.

| Heuristic | Signal | Points | Condition |
|-----------|--------|--------|-----------|
| Brand keyword | `brand-keyword` | +3 per keyword | High-precision brand term (`paypal`, `metamask`, `openai`). Brands of 4 characters or fewer (`dhl`) match only on label boundaries |
| Generic keyword | `generic-keyword` | +1 per keyword | Broad term (`login`, `parcel`, `airdrop`) |
| Punycode / IDN | `punycode` | +2 | Any label is an `xn--` A-label |
| Homoglyph keyword | `homoglyph` | +3 / +1 | A keyword matches only after decoding punycode and folding confusables (reported with a `*` prefix) |
| Typosquat | `typosquat` | +3 | A label is 1 or 2 edits from a brand keyword without an exact match (reported with a `~` prefix) |
| Burner TLD | `burner-tld` | +6 | TLD is in the burner tier |
| Cheap TLD | `suspicious-tld` | +1 | TLD is in the cheap tier or the profile's `suspicious_tlds` |
| Numeric SLD | `numeric-sld` | +3 | Registered label is all digits (3 or more) and the TLD is burner or cheap |
| Deceptive prefix | `deceptive-prefix` | +2 | Leading label or SLD starts with `com-` or `www-`, or the SLD ends in `-com`, corroborated by a keyword, a tiered TLD or a brand hit |
| Domain length | `long-domain` | +1 | Registered domain is longer than 30 characters |
| Hyphen density | `hyphens` | +1 | 2 or more hyphens |
| Digit sequence | `digit-seq` | +1 | 4 or more consecutive digits |
| Entropy / DGA | `entropy` | +1 | A label of 10 or more characters has high Shannon entropy, or a run of 4 or more consonants plus a digit |
| Certificate names | `san-count` | +1 | The certificate carries 20 or more valid hostnames |
| Short-lived brand cert | `short-lived-brand` | +1 | Certificate validity of 90 days or less, and a brand matched |
| Free-CA brand cert | `free-ca-brand` | +1 | Free CA (Let's Encrypt, ZeroSSL, Google Trust Services) and a brand matched; issuer signals together add at most +2 |
| Hosted abuse | `hosted-abuse` | +2 | A brand, typosquat or homoglyph hit on a tenant of a watched free-hosting platform |
| Multi-keyword bonus | `multi-keyword` | +2 | 3 or more keywords matched across both tiers, homoglyph and typosquat included |
| First seen (held) | `first-seen` | +2 | Off by default; the registrable domain is new to this instance's armed set. See [First seen](campaigns.md#first-seen) |
| Bad neighbourhood (held) | `bad-neighborhood` | +2 | After a probe, at least 20, and at least half, of the registrable domains on the hit's network or nameserver score HIGH. See [Hosting networks](infrastructure.md#hosting-networks-and-neighbourhoods) |

Severity: **HIGH** 8 and up, **MED** 5 to 7, **LOW** 1 to 4. By default hits scoring 4 or more are stored, names scoring 1 to 3 appear in the live feed only, and 0 is discarded; change it with `--min-score` or `min_score`. One exact brand (+3) is LOW on its own and needs a second keyword, a tiered TLD or corroborating structure to rise. A name that matched no keyword, brand, homoglyph or typosquat scores 0 whatever its TLD, shape or certificate, so it is neither stored nor shown in the feed; a `--domain` hit is still stored, with score 0. Each hit also gets a category from its strongest match, filterable with `query --category`: the name of the scam-type profile the keyword belongs to (`account`, `delivery`, `drainer`, `investment`, `government`, `casino`, `ai`; a word in two takes the first in that order), `hosted-abuse` or `tracker`. Hits stored by an earlier version keep `crypto` or `phishing`.

Names a certificate carries that are not hostname syntax are not scored or stored.

Held signals are added to a stored hit outside its certificate's score and stay with it: a later certificate for the name and `rescore` keep them. They count toward the score and severity, and show under `held` in `query --format json`.

**Profiles.** One built-in profile per [scam type](../README.md#hunt-by-scam-type), and `all`, their union. Each splits its terms into a brand tier (+3) and a generic tier (+1). `ctsnare profiles show <name>` prints one; [Watch your own brand](hunting.md#watch-your-own-brand) defines your own.

**Skip list.** A name equal to a skip entry or under it (`paypal.com` covers `www.paypal.com`, not `login-paypal.com`) is not scored. The built-in entries are cloud providers, CDNs and large platforms' own domains. Manage it with `ctsnare skip list|add|remove|reset`; the effective list is the built-ins plus your additions minus your removals. Free-hosting platforms (`pages.dev`, `netlify.app`, `vercel.app`, `github.io`, …) are a separate watch class: ctsnare scores only the tenant label, so `paypal-login.pages.dev` scores (+2 `hosted-abuse`) and benign tenants drop out. `skip list` marks them `[watch]`.

**TLD tiers.** Burner (+6) and cheap (+1) TLDs are data under `[tld_tiers]`, because the abuse picture changes every few months. An entry matches the last label exactly: `ru` and `.ru` match `example.ru`, not `example.guru`.
