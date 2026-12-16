# ctsnare

[![CI](https://github.com/ul0gic/ctsnare/actions/workflows/ci.yml/badge.svg)](https://github.com/ul0gic/ctsnare/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/ul0gic/ctsnare)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/ul0gic/ctsnare?include_prereleases)](https://github.com/ul0gic/ctsnare/releases)
[![Go Report Card](https://goreportcard.com/badge/github.com/ul0gic/ctsnare)](https://goreportcard.com/report/github.com/ul0gic/ctsnare)

ctsnare reads Certificate Transparency logs, scores every name in each newly logged certificate for phishing, typosquatting and brand impersonation signals, and stores the names that score in a local SQLite database. It can probe stored names for DNS and HTTP liveness, group names issued together into campaigns, send alerts to webhooks or local programs, and show all of it in a terminal UI. It is one binary that talks to the logs directly: no relay, no account, no API key.

A hit is a lead for a person to check, not a verdict. ctsnare does not verify the logs it reads, and a campaign can be coincidence. [SECURITY.md](SECURITY.md) lists every request the product makes and what each one reveals.

- **Log discovery**: the log set comes from Chrome's signed CT log list, verified, cached and backed by a copy built into the binary. Both log kinds are read: static (tiled) logs and RFC 6962 logs.
- **Resume**: each log's position is stored, so a restart picks up what was logged while ctsnare was stopped.
- **Scoring**: tiered brand and generic keywords plus punycode, homoglyph, typosquat, TLD, structure and certificate heuristics. `ctsnare score` explains any name's score signal by signal; `ctsnare rescore` replays stored hits under changed rules.
- **Campaigns**: bursts of similar names from one issuer become one object with a stable id.
- **Alerts**: new HIGH hits and new campaigns go to webhooks (JSON, optionally signed, or Slack format) and local commands. Nothing is sent until you configure a sink.
- **Probing**: DNS, hosting provider and HTTP liveness for each new stored hit, never directly to a private address. Opt-in page title and favicon fingerprints, and re-checks of dark campaign members. `--no-enrich` turns all of it off.
- **Links**: hits that share a fact (a certificate key, a favicon, a naming pattern, a page's form target or Telegram bot, a hosting network) are linked, and a shared value that returns after a quiet period can raise an alert.
- **Pages, kits and cloaking**: opt-in saving of each live hit's page, phishing-kit rules matched against it, and a check for pages that answer a browser differently.
- **Report, TUI and CLI**: a Markdown or JSON situation report, STIX 2.1 and MISP export, a live dashboard with explorer, network and campaign views, and composable `query` filters for scripts.

## Quick start

```bash
go install github.com/ul0gic/ctsnare/cmd/ctsnare@latest

ctsnare watch
```

Before the first run, know what it contacts. By default `watch` reads the logs of two operators, Let's Encrypt and Google (see [What a default run reads](#what-a-default-run-reads)), and probes every new stored hit from your own address: a DNS lookup and an HTTP `HEAD` request that names ctsnare in its User-Agent. Add `--no-enrich` and no request goes to any name a certificate carries.

`watch` opens the TUI, scores names against the `all` profile (crypto, phishing and AI-vendor keywords), and stores hits scoring 4 or more in `~/.local/share/ctsnare/ctsnare.db`. The first run on a database starts at the current end of each log, so hits appear as new certificates are logged; later runs resume where the last one stopped. Press `Tab` to cycle Live Feed, DB Explorer, Network and Campaigns, `?` for help, `q` to quit.

```bash
# Headless (server, tmux, systemd): polls and stores until SIGINT or SIGTERM
ctsnare watch --headless

# Probe nothing; read the logs and score only
ctsnare watch --headless --no-enrich

# Start 5,000 entries back in each log instead of at the stored position
ctsnare watch --backtrack 5000

# Track a brand: store every certificate for the apex and all its subdomains
ctsnare watch --domain openai.com --session openai

# Query what you have collected
ctsnare query --severity HIGH --since 24h --format json | jq -r '.Domain'
```

Pre-built binaries for Linux, macOS and Windows are on the [Releases](https://github.com/ul0gic/ctsnare/releases) page. To build from source you need the Go version named in `go.mod` (1.27.5): `go build -o ctsnare ./cmd/ctsnare`.

## Upgrading from 0.10

Behaviour you will notice after an upgrade:

- **The log set comes from Chrome's log list.** The three Google logs built into 0.10 no longer accept certificates, so 0.10 on defaults stored nothing new. A default run now reads the logs of Let's Encrypt and Google. `[[ct_logs]]` entries in your config file still replace the list, so remove any you copied from the 0.10 README (`argon2026h1` and the like) or that run reads only those.
- **The default config file is read.** `~/.config/ctsnare/config.toml` now applies without `--config`. Settings in it that earlier runs ignored now take effect.
- **Restarts resume.** Each log's position is stored every 10 seconds and at shutdown; `--backtrack` overrides it for one run.
- **Skip and TLD entries match whole labels.** `paypal.com` on the skip list covers `paypal.com` and `www.paypal.com`, and no longer hides `login-paypal.com` or `fakepaypal.com`, which 0.10 left unscored. Expect more stored hits for brands on the skip list. An entry written `.example.com` or `*.example.com` now covers `example.com` too, and a TLD entry `ru` no longer matches `example.guru`. Names hidden before the upgrade were never stored, so `rescore` cannot bring them back; they are scored the next time a log carries them, or by a `watch --backtrack` run.
- **Probing changed.** Only new stored hits are probed, once, where 0.10 probed every scored name once per log carrying it. A probe never connects directly to a private, loopback or reserved address, so a hit that resolves only to one is stored as not live.
- **The database gains tables and columns** on the first open, and one index is built over the hits table. Stored hits are kept.
- **`query --format json` gains five keys**: `CampaignID`, `CertNotAfter`, `LoggedAt`, `PageTitle`, `FaviconSHA256`. Existing keys are unchanged.
- **A config file that defines alert sinks** is refused on Linux and macOS when its group or other users can write to it.

## What a default run reads

Chrome's log list names every log a browser trusts. ctsnare takes the RFC 6962 logs in state `usable` and the static logs in state `usable` or `qualified` whose time window is open, then keeps the logs of the operators that `[logs] operators` names. The default names Let's Encrypt and Google: on the list of 2026-12-15 that is 15 of 79 logs, carrying about a quarter of the entries added to all 79, at about 1 MB/s of download (roughly 85 GB a day). Certificates logged with neither operator are not seen on defaults.

`ctsnare logs` shows the set, the list's source and age, and each log's stored position and last status:

```console
$ ctsnare logs
reading 15 of 79 logs (operators: let's encrypt, google); source embedded, list of 2026-12-15 (0 days old); [logs] operators = ["all"] reads all 79
NAME                          OPERATOR       KIND    STATE      NEXT_INDEX  TREE_SIZE  SKIPPED  STATUS  UPDATED_AT
Google ParcelYard2026h2       Google         static  usable     0           0          0
...
Let's Encrypt Willow2028h2    Let's Encrypt  static  qualified  0           0          0
```

A log that has been read shows `ok` in `STATUS`; `NEXT_INDEX` well below `TREE_SIZE` means ctsnare is behind on that log. A log that refuses anonymous clients shows `backoff: HTTP 429 (set [logs] contact)`. `SKIPPED` counts entries ctsnare passed over without being asked: entries it could not read or parse, and the gap cut off by `catchup_max` at a start.

`waiting: head below cursor` means the log now shows fewer entries than ctsnare has already read from it. Usually the log or its CDN gave a stale answer, and the status clears on a later poll by itself. If it does not clear, the log may have been replaced, and the one way out is to remove that log's stored position. Stop `watch`, delete the log's row from the `log_cursors` table by the name `ctsnare logs` shows (here `Google ParcelYard2026h2`; `ctsnare db path` prints the database file), and start `watch` again:

```bash
sqlite3 ~/.local/share/ctsnare/ctsnare.db "DELETE FROM log_cursors WHERE name = 'Google ParcelYard2026h2'"
```

`ctsnare logs` then shows that log with `NEXT_INDEX` 0 and no status, and the next run starts reading it at its newest entry.

To widen or narrow the set:

```toml
[logs]
operators = ["all"]                          # every listed log: several times the traffic of the default
# operators = ["let's encrypt"]              # one operator; names match case-insensitively by substring
```

An operator name that matches nothing stops the run and prints the operators the list has. `[[ct_logs]]` entries replace the list entirely and make no list request.

The list is fetched from `www.gstatic.com` when the newest list ctsnare holds was signed more than 24 hours ago, verified against Google's key built into the binary, and cached beside the database. A list that fails verification, or is older than one already held, is discarded; ctsnare then uses the cached copy or the copy built into the binary. `watch` and `logs` say so in one line on stderr, for example when the fetch could not connect:

```text
warning: log list fetch failed: refused; using embedded list of 2026-12-15 (0 days old)
```

`ctsnare logs --refresh` fetches the list now.

The list is read once per start, so a run that outlives a new log's first use misses that log until it restarts.

**Resume and catch-up.** A restart resumes each log at its stored position. When a log has grown by more than `catchup_max` (default 250,000 entries) since then, the start skips ahead to that distance from the end and adds the cut to `SKIPPED`; the cap applies only at a start. `--backtrack N` starts each log N entries before its end instead; it counts entries, not time, and the busiest logs add hundreds of entries a second. For a domain's full certificate history use [crt.sh](https://crt.sh).

## Commands

Every command documents its flags and examples under `--help`.

| Command | What it does |
|---|---|
| `ctsnare watch` | Read the logs, score, store, probe, group campaigns, send alerts. TUI by default, `--headless` for servers |
| `ctsnare logs` | The log set, the list's source and age, each log's position and status (`--refresh`, `--format json`) |
| `ctsnare query` | Search stored hits with composable filters; table, JSON Lines or CSV |
| `ctsnare campaigns` / `show <id>` / `detect` | List campaigns, show one with its hits, group stored hits now |
| `ctsnare score <domain>...` | Explain a name's score signal by signal, offline |
| `ctsnare rescore` | Report how stored hits score under the current rules; `--apply` writes |
| `ctsnare report` | Markdown or JSON report of a window (default 24 h) |
| `ctsnare links <domain>` / `links --top` | The facts a hit carries and the other hits that share each; the most shared values |
| `ctsnare patterns` / `learn <campaign id>` / `retire <id>` | List learned naming patterns, learn one from a campaign now, retire one |
| `ctsnare firstseen` | State of the first-seen set: off, cold or armed |
| `ctsnare page status` / `show <domain>` / `prune --before <d>` | Saved pages: store size, one hit's reads and cloak verdict, prune by age |
| `ctsnare kit rules` / `scan` / `draft` | Kit rules that load, rescan saved pages, draft a rule from shared strings |
| `ctsnare net update` / `status` / `lookup <address>` | Install, inspect and query the local address-to-network table |
| `ctsnare intel` | Export hits as a STIX 2.1 bundle or a MISP event |
| `ctsnare alerts test` | Send a test event to every configured sink |
| `ctsnare db stats` / `clear` / `export` / `path` / `recompute` | Database management (`clear` needs `--confirm`, takes `--session`; `recompute` rewrites registrable domains under the current suffix rule) |
| `ctsnare profiles` / `profiles show <name>` | List and inspect keyword profiles |
| `ctsnare skip list` / `add` / `remove` / `reset` | Manage the skip list |

Global flags: `--config <file>`, `--db <file>`, `--verbose` (debug log as JSON on stderr). Without `--verbose`, `watch --headless` prints only warnings and errors.

### Watching

```bash
ctsnare watch --profile crypto --session morning-run
ctsnare watch --headless --poll-interval 10s
ctsnare watch --headless --contact abuse-desk@example.org
ctsnare watch --fingerprint --reprobe
```

| Flag | Effect |
|---|---|
| `--profile <name>` | Keyword profile: `all` (default), `crypto`, `phishing`, `ai`, or a custom one |
| `--headless` | No TUI: poll and store only |
| `--session <tag>` | Tag this run's hits for `query --session` and `db clear --session` |
| `--min-score <n>` | Store hits scoring at least n (default 4) |
| `--backtrack <n>` | Start each log n entries before its end instead of the stored position |
| `--domain <apex>` | Tracker mode, below (repeatable) |
| `--poll-interval <d>` | Wait between polls of a log that is caught up (default 5s) |
| `--batch-size <n>` | Entries per request to an RFC 6962 log (default 256); static logs are read a tile of 256 at a time |
| `--contact <text>` | Added to the User-Agent of log reads; see [Configuration](#before-you-edit-the-file) |
| `--no-enrich` | No DNS query and no connection for any hit's name |
| `--fingerprint` | Read each live hit's page title and `/favicon.ico` hash |
| `--reprobe` | Re-check dark campaign members until they answer |
| `--pages` | Save each live hit's page and keep what it holds as facts; see [Saved pages](#saved-pages-kits-and-cloaking) |
| `--cloak-check` | Read each live hit's page as a browser too and compare it with the tool's read |

At startup `watch` prints one `warning:` line on stderr for each thing you should know before it runs: a log list it could not refresh, probes that go through a proxy, probes allowed to private addresses, a config file others can read. With alert sinks configured, it prints `alerts: sent N, failed N, dropped N` at exit.

### Domain-tracker mode

Pass one or more `--domain` flags to store every newly logged certificate name for an apex and all its subdomains, whatever its score or profile:

```bash
ctsnare watch --domain openai.com --domain anthropic.com --session brands
```

Matching is exact: `--domain openai.com` matches `openai.com` and `api.openai.com` but not `notopenai.com` or `openai.com.evil.com`. Use keyword profiles for lookalikes and `--domain` for names you own or watch precisely. Tracked hits get category `tracker`; pair them with `--session` to filter later.

### Querying

```bash
ctsnare query --severity HIGH
ctsnare query --keyword login --tld .xyz --since 6h
ctsnare query --live-only --min-score 5 --format json
ctsnare query --domain openai.com --session openai
ctsnare query --signal burner-tld --signal numeric-sld --format csv
ctsnare query --category hosted-abuse --since 24h
ctsnare query --issuer "let's encrypt" --severity HIGH
ctsnare query --brand paypal --format json | jq -r '.Domain'
ctsnare query --shared-ip 203.0.113.7 --format json | jq -r '.Domain'
ctsnare query --campaign 12
ctsnare query --favicon 770429db70da7d71ffcc0c2c86a510937cea63a51137706b5a33da5ca7a9866e
ctsnare query --session midnight-run --format csv > midnight-run.csv
ctsnare query --fact asn:AS13335 --since 7d
ctsnare query --cloaked --format json
```

Filters combine with AND. `--fact kind:value` returns every hit carrying that fact, common ones included (see [Links](#links-between-hits)). `--cloaked` returns hits whose page differed between a browser read and the tool's read. `--since` takes Go durations plus a day suffix (`12h`, `7d`). `--signal` is repeatable. `--issuer` and `--provider` are case-insensitive substring matches. `--brand` matches a brand in any form (exact, `~typosquat`, `*homoglyph`). `--shared-ip` returns every name that resolved to that address. `--limit` defaults to 50.

`query --format json` prints one object per line with Go field names (`Domain`, `Score`, `Severity`, …), as 0.10 did, plus the lower-case keys `held`, `last_live_at`, `cloak`, `cloak_reasons` and `cloak_checked_at`. Times that were never set print as `0001-01-01T00:00:00Z`. In CSV output a cell that starts with `=`, `+`, `-` or `@` is prefixed with `'` so a spreadsheet does not run it as a formula.

### Campaigns

A campaign is a lead, not an attribution: names issued together that share an issuer organization, a top-level label and a label shape. ctsnare groups stored hits whose certificates were issued at most `gap` apart (default 2 minutes, one to the next) and that cover at least `min_size` registrable domains (default 8). The shape describes the first label of the registrable domain: its class (`alpha`, `digit`, `alnum`, `hyph` for one with a hyphen, `idn` for punycode) and its length, so `sk3fmg.cc` has shape `alnum:6` and suffix `cc`. Issue time is the certificate's notBefore, or the time the log accepted it when the certificate authority stamps only the day.

```console
$ ctsnare campaigns
ID  NAMES  LIVE  STATE   TOP_SCORE  ISSUER             SUFFIX   SHAPE    FIRST_SEEN           LAST_SEEN
2   12     0     staged  8          Second Fixture CA  example  hyph:7   2026-12-16 04:55:20  2026-12-16 05:00:50
1   25     1     live    10         Fixture CA         test     alnum:6  2026-12-16 04:25:20  2026-12-16 04:37:20
```

Every campaign size ctsnare shows, and both thresholds, count names: distinct registrable domains, taken from the public suffix list. `pay-k01.example` and `www.pay-k01.example` are two hits and one name, so campaign 2 above has 12 names and 24 member hits. `LIVE` counts names with a member that answered a probe.

`STATE` is `staged` when no member has ever answered, `live` when one answered at its latest check, and `dark` when members answered before but none did at their last check. `campaigns show <id>` and the TUI print a timeline: when the names were issued, when a member was first seen live and how long after the first issuance, and when one was last seen live. "Last seen live" is the last check that got an answer, not the time a site went down, and only `--reprobe` adds checks after a hit's first probe. `campaigns show <id> --format json` carries `state`, `live_since`, `last_live` and `time_to_launch_seconds`.

Read small campaigns with care:

- On the stored hits the rule was tuned on, most campaigns of 8 to 19 names were chance groupings or mixed unrelated names. ctsnare records a campaign from 8 names and announces it by alert only from `announce_size` (default 20), so a real campaign of 8 to 19 names is listed but never announced.
- A busy key, such as one certificate authority, one cheap TLD and one common shape, can chain into one long campaign that gathers strangers.
- One actor using two certificate authorities, or issuing on two days, shows as two or more campaigns. A hit joins one campaign and never moves, and campaigns never merge.

While `watch` runs, a pass every 60 seconds groups hits stored in the last 6 hours. For hits stored earlier, run a pass yourself; it sends no alert:

```console
$ ctsnare campaigns detect --since 30d
recorded 2 campaigns, 49 hits
```

```bash
ctsnare campaigns --since 24h --min-size 20     # filters: --since, --min-size, --live-only, --limit
ctsnare campaigns show 1                        # the campaign, then its member hits
ctsnare campaigns --format json                 # JSON Lines, one campaign object per line
ctsnare query --campaign 1 --format json        # every member hit in full
```

### Explaining and rescoring

`ctsnare score` scores names with the current rules and profile and prints every signal that fired. It makes no request and stores nothing. No certificate is involved, so the certificate signals (`san-count`, `short-lived-brand`, `free-ca-brand`) do not fire.

```console
$ ctsnare score paypal-login-secure.xyz login-paypal.com
paypal-login-secure.xyz: score 7, MED, category phishing
  3  brand-keyword    paypal
  1  generic-keyword  login
  1  suspicious-tld
  1  hyphens
  1  entropy

login-paypal.com: score 4, LOW, category phishing
  3  brand-keyword    paypal
  1  generic-keyword  login
```

`--format json` prints one object per name with `domain`, `score`, `severity`, `category` and `signals`. A name that is not hostname syntax prints `Error: <name>: not a hostname`, and the command exits 1 after scoring the others.

`ctsnare rescore` scores stored hits again with the profile each was stored under, the current TLD tiers and skip list, and the certificate facts the hit keeps. It reports by default and writes only with `--apply`:

```console
$ ctsnare rescore          # after adding a TLD to the burner tier
scanned 12, changed 4 (raised 4, lowered 0)
severity: MED->HIGH 4
skipped: tracker 0, unknown profile 0, bad name 0
dry run: nothing written (use --apply)
```

`--since 7d` limits it to hits stored in that window; `--format json` prints one object.

Tracker hits, hits whose profile no longer exists, and stored names that are not hostnames are skipped and counted. A hit that rescores to 0 keeps its row with score 0 and no severity; `rescore` never deletes, so bookmarks, campaign membership and probe results stay.

### Reports

`ctsnare report` prints a Markdown report of the hits stored in a window (default `--since 24h`): counts per severity, the 100 newest HIGH hits, the campaigns last seen in the window, and the top suffixes and issuers. Names in the Markdown are defanged (`login[.]example[.]com`) so a reader cannot click them; `--format json` keeps them as stored.

```console
$ ctsnare report --since 24h
# ctsnare report

Period: last 24h, generated 2026-12-16T06:05:31Z

Hits: 52 (HIGH 23, MED 23, LOW 6)

Campaigns: 2

A campaign is a lead, not an attribution: names issued together that share an issuer, a top-level label and a shape.

## New HIGH hits
...
```

A long window reads every hit stored in it and can take several seconds on a large database.

### Alerts

Nothing is sent until the config file names a sink. Three events exist:

| Event | Sent when |
|---|---|
| `hit_new` | A new hit at or above `min_severity` (default `HIGH`) is stored |
| `campaign_new` | A campaign reaches `announce_size` names (default 20) during `watch` |
| `campaign_live` | With `--reprobe`, a member of a campaign of at least `announce_size` names answers for the first time, and the campaign had no live member before |
| `link_return` | A new hit carries a key, favicon, naming pattern, form target, Telegram bot or wallet fact that earlier hits carried and that no hit carried for `[links] quiet` (12 h) |

A sink is a webhook or a local command; see [Alert sinks](#alert-sinks) for the keys. Check every sink before a run depends on it:

```console
$ ctsnare alerts test
local-json: delivered
local-slack: delivered
```

A sink that failed prints its class instead, such as `local-json: failed: refused`, and `alerts test` exits 1 when any sink failed or none is configured. Failures are reported as a class (`timeout`, `dns`, `tls`, `refused`, `network`, `HTTP <code>`, `exit <code>`, `hook timeout`, `start failed`), never with the sink's URL or the receiver's reply.

Delivery is at most once. Each sink gets at most one event per second from a queue of 100; `hit_new` and `link_return` are dropped once 80 are queued, so campaign events keep 20 places. A webhook gets 3 attempts after a network error, a 429 or a 5xx (waiting 2 s, then 8 s, or the receiver's `Retry-After` up to 30 s), 15 seconds each; any 2xx counts as delivered, and a 410 disables that sink for the rest of the run. A command runs once. An event is lost when its sink stays down, when the queue is full, or when ctsnare stops; the counts are printed at exit. The hits themselves are always in the database. A flood of HIGH hits sends about the first 80 and drops the rest; the `campaign_new` event for the burst tells that story.

**`json` webhooks** receive one object per event: `id`, `type`, `time` (RFC 3339, UTC), `source` (`ctsnare/<version>`), and `hit`, `campaign` and `link` objects where the event has them; `link` holds `kind`, `value`, `label`, `prior_hits` and `last_seen`. The `hit` object holds `domain`, `score`, `severity`, `keywords`, `signals`, `category`, `issuer`, `issuer_cn`, `ct_log`, `cert_not_before`, `logged_at`, `campaign_id`, `is_live`, `resolved_ips`, `page_title` and `favicon_sha256`; the `campaign` object is the one `campaigns --format json` prints. Text from certificates and pages arrives as stored, not defanged. With a `secret`, each request carries `webhook-id`, `webhook-timestamp` and `webhook-signature: v1,<base64 HMAC-SHA256>` over `<id>.<timestamp>.<body>`, keyed with the base64-decoded part of the secret after `whsec_`, which is the Standard Webhooks scheme. A receiver can check it like this:

```python
import base64, hashlib, hmac

def verify(secret: str, headers: dict, body: bytes) -> bool:
    key = base64.b64decode(secret.removeprefix("whsec_"))
    signed = f"{headers['webhook-id']}.{headers['webhook-timestamp']}.".encode() + body
    expected = base64.b64encode(hmac.new(key, signed, hashlib.sha256).digest()).decode()
    return hmac.compare_digest("v1," + expected, headers["webhook-signature"])
```

**`slack` webhooks** receive `{"text": "..."}`: one line with the event type, the name or campaign summary, score and severity, at most 2,000 characters. Every name and other text from a certificate is defanged, and the page title is left out. Slack incoming webhooks accept it, and so does a Discord webhook URL with `/slack` appended. This format is never signed. In this text and in the Markdown report a wildcard name is written without its asterisk, as `[.]example[.]com`, and `*` and `_` from certificates never appear; the exact name is in the `json` body and in `query`.

**Commands** run the configured `argv` exactly as written, with no shell, the event's JSON object on stdin, ctsnare's own environment, and output discarded. Nothing from a certificate goes into the arguments or the environment. A command still running after 10 seconds is killed.

### Probing and fingerprints

Unless `--no-enrich` is set, each new stored hit is probed once: DNS addresses, a hosting provider from known address ranges or reverse DNS, and an HTTP `HEAD` to `https://<name>/`, then `http://<name>/`. Any HTTP answer, 4xx and 5xx included, marks the hit live. At most 5 probes start per second; when 1,000 names are waiting, new ones are not probed. A probe connects directly only to public addresses, judged on every address tried and every redirect hop. A probe asks `https://<name>/` and, only when that gave no answer, `http://<name>/`; each of the two, and each fingerprint read, is at most three requests, redirects included.

- `--fingerprint` (or `[enrichment] fingerprint = true`) also reads each live hit's page, up to 256 KiB, for its title, and hashes `/favicon.ico` (up to 512 KiB) with SHA-256. The hash is not the MurmurHash3 value some search engines index. Find sites that share a favicon with `query --favicon <hash>`.
- `--reprobe` (or `[enrichment] reprobe = true`) checks dark campaign members stored in the last `reprobe_days` (7) again every `reprobe_interval` (6h), at most one a second. The first member to answer marks its campaign live once.

What a probe reveals to the suspect, and how a proxy changes it, is in [SECURITY.md](SECURITY.md#probing-what-it-reveals).

### Links between hits

Each stored hit carries facts, written `kind:value`: `key` (the certificate's public key) and `cert` from every certificate, `title` and `favicon` with `--fingerprint`, `pattern` from an armed naming pattern, `target`, `tgbot`, `tgchat`, `email`, `wallet` and `kit` from saved pages, `asn` from the network table and `ns` with `[enrichment] nameservers`. `ctsnare links <domain>` lists a hit's facts, how many hits carry each and those hits, newest first. A fact on more than 5,000 hits reads `common` and lists no hits; `query --fact` still returns them. `links --top` lists the most shared values of each kind (`--kind`, `--min-hits`).

A link is a lead, not an attribution: a shared value can mean one hosting platform, one kit or one default page. Facts in `[links] ignore` never raise a `link_return` alert.

### Naming patterns

While `watch` runs, ctsnare learns a naming pattern from each campaign that has had no new member for `[patterns] settle` (1 h), and tests it against the stored names outside the campaign. A pattern that matched at most 1 in 1,000 of them is armed; any other is saved as rejected with its reason. An armed pattern labels a new matching hit with `pattern:<id>`, so the same scheme is recognised when it returns under another issuer. It labels only names the score already stores and never widens what is stored, and on real data most campaigns do not yield a distinctive pattern. A pattern with no match for `retire_after` (30 days) is retired. `patterns learn <campaign id>` learns one now; `patterns retire <id>` stops one, keeping the labels it wrote.

### First seen

With `[firstseen] enabled = true`, a hit whose registrable domain this instance has never seen before gains the held signal `first-seen` (+2). It means the first certificate this instance has read for that domain, not a newly registered domain. The set is a 256 MB file (`firstseen.set`) beside the database. It is `cold` and gives no points until fewer than 5% of the domains it saw in the last 24 hours were new, which takes weeks of unbroken running; then it is `armed`. `ctsnare firstseen` shows the state.

### Saved pages, kits and cloaking

Off by default. `--pages` (or `[enrichment] pages = true`) reads each live hit's page once with a `GET`, up to 1 MiB, following redirects only inside the hit's registrable domain, and at most 10 hits per address a minute. The page is saved as a gzip file in `pages/` beside the database, up to `pages_max_bytes` (2 GiB) in all; when the store is full, pages are read and not saved. What the page source spells out becomes facts: the origins its forms post to outside its own domain (`target`), Telegram bot and chat ids, email addresses, and Bitcoin, Ethereum and TRON addresses. A kit that posts to its own server keeps the real destination there, and a drainer page usually yields a script reference, not wallets.

`ctsnare page show <domain>` lists a hit's page reads, the cloak verdict, its facts and the kits its page matched; `--source` prints each saved page as cleaned text. `page status` shows the store's size and cap, and `page prune --before 30d` deletes pages not read again in 30 days.

`[kit] rules` names a folder of IOK-format YAML rules, or one file. A rule that matches a saved page labels the hit `kit:<rule title>`. Only rules a single response can feed run; `kit rules` lists how many loaded and each file skipped with its reason (such as `needs a browser`). `kit scan` matches every saved page against the current rules with no request. `kit draft a.example b.example` (or `--campaign <id>`) prints a draft rule of strings those pages share and recent other pages lack; review it before use.

`--cloak-check` (or `[enrichment] cloak_check = true`) reads each live hit's page a second time with a browser's User-Agent (`cloak_user_agent`, an iPhone Safari string by default) and records `same` or `differs` with the features that differ; `query --cloaked` lists the hits that differ. It sees only pages that gate on the User-Agent. Most kits filter on the visitor's address or in script, which this check cannot see, so no difference does not mean no cloaking.

### Hosting networks and neighbourhoods

`ctsnare net update` downloads the iptoasn.com address-to-network table with one `GET` and installs it beside the database; `net update --file <path>` installs a copy you already have and makes no request. With a table installed, each probed hit gets the fact `asn:AS<n>`. Nothing updates the table but `net update`; `net status` reports it stale after 30 days, and `net lookup <address>` answers from it offline.

When a hit is probed and the newest 500 other hits carrying one of its `asn` or `ns` facts span at least 20 registrable domains scoring HIGH, and those are at least half of the registrable domains in that sample, the hit gains the held signal `bad-neighborhood` (`[neighborhood] points`, +2; `0` turns it off). It raises a name after it is probed, not at issuance, and counts registrable domains, so one site's many names count once. Tracker hits are never raised.

### Exporting intel

`ctsnare intel` writes the selected hits as a STIX 2.1 bundle (default) or, with `--format misp`, a MISP event, to stdout or `--output`. Select with `--since`, `--severity` or `--campaign`; a selection over `--limit` (10,000) is refused and nothing is written.

```bash
ctsnare intel --format stix --since 24h --output today.json
ctsnare intel --format misp --severity HIGH --org "Example CERT"
```

Each name carries a note with its heuristic score (not a verdict), its signals, where it was seen and what its probe found. Addresses are written only for names found live, and values seen in a page are note lines, not objects. The export holds observations, not indicators a recipient's system would block on.

### TUI keys

`Tab` cycles the four views: Live Feed, DB Explorer, Network, Campaigns. `?` shows every key; `q` quits.

- **Live Feed**: `p` pause, `j`/`k` scroll.
- **DB Explorer**: `Enter` detail, `f` filter, `/` search, `s` sort, `b` bookmark, `Space`/`a`/`A` select, `d`/`D` delete, `C` clear the database, `r` reload, `Esc` back. A resolved-IP column appears in wide terminals.
- **Detail**: the Scoring section lists held signals (`first-seen`, `bad-neighborhood`) with their points. The Links section lists the hit's facts and how many hits share each; `n`/`N` picks the next or previous link and `Enter` opens the explorer on the hits that share it. A `common` link opens no list.
- **Network**: shared-IP clusters (two or more names on one address, CDN edges excluded). `Enter` opens the explorer on that address's names; `r` reloads.
- **Campaigns**: the campaigns in the database with a State column, and under the table the timeline of the campaign under the cursor. `Enter` opens the explorer on that campaign's hits; `r` reloads.

## Scoring

Every name in a certificate is scored on its own; the total maps to a severity. Each heuristic adds a stable signal key, stored with the hit and filterable with `query --signal`.

| Heuristic | Signal | Points | Condition |
|-----------|--------|--------|-----------|
| Brand keyword | `brand-keyword` | +3 per keyword | High-precision brand term (`paypal`, `metamask`, `openai`). Brands of 4 characters or fewer (`dhl`) match only on label boundaries |
| Generic keyword | `generic-keyword` | +1 per keyword | Broad term (`login`, `swap`, `token`) |
| Punycode / IDN | `punycode` | +2 | Any label is an `xn--` A-label |
| Homoglyph keyword | `homoglyph` | +3 / +1 | A keyword matches only after decoding punycode and folding confusables (reported with a `*` prefix) |
| Typosquat | `typosquat` | +3 | A label is 1 or 2 edits from a brand keyword without an exact match (reported with a `~` prefix) |
| Burner TLD | `burner-tld` | +6 | TLD is in the burner tier |
| Cheap TLD | `suspicious-tld` | +1 | TLD is in the cheap tier or in the profile's `suspicious_tlds` |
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
| First seen (held) | `first-seen` | +2 | Off by default; the registrable domain is new to this instance's armed set. See [First seen](#first-seen) |
| Bad neighbourhood (held) | `bad-neighborhood` | +2 | After a probe, at least 20, and at least half, of the registrable domains on the hit's network or nameserver score HIGH. See [Hosting networks](#hosting-networks-and-neighbourhoods) |

Severity: **HIGH** 8 and up, **MED** 5 to 7, **LOW** 1 to 4. By default hits scoring 4 or more are stored, names scoring 1 to 3 appear in the live feed only, and 0 is discarded; change it with `--min-score` or `min_score`. One exact brand (+3) is LOW on its own and needs a second keyword, a tiered TLD or corroborating structure to rise. A burner TLD alone (+6) is MED and stored. Each hit also gets a category (`crypto`, `phishing`, `ai`, `hosted-abuse`, `tracker`) from its strongest match, filterable with `query --category`.

Names a certificate carries that are not hostname syntax are not scored or stored.

Held signals are added to a stored hit outside its certificate's score and stay with it: a later certificate for the name and `rescore` keep them. They count toward the score and severity, and show under `held` in `query --format json`.

**Profiles.** Built-in: `crypto` (exchanges, wallets, casinos), `phishing` (brands, credential bait), `ai` (AI-vendor impersonation: `openai`, `anthropic`, `claude`, …) and `all` (all three combined). Each splits its terms into a brand tier (+3) and a generic tier (+1). `ctsnare profiles show <name>` prints one; define your own under [`[custom_profiles]`](#keyword-profiles-tld-tiers-and-the-skip-list).

**Skip list.** A name equal to a skip entry or under it (`paypal.com` covers `www.paypal.com`, not `login-paypal.com`) is not scored. The built-in entries are cloud providers, CDNs and large platforms' own domains. Manage it with `ctsnare skip list|add|remove|reset`; the effective list is the built-ins plus your additions minus your removals. Free-hosting platforms (`pages.dev`, `netlify.app`, `vercel.app`, `github.io`, …) are a separate watch class: ctsnare scores only the tenant label, so `paypal-login.pages.dev` scores (+2 `hosted-abuse`) and benign tenants drop out. `skip list` marks them `[watch]`.

**TLD tiers.** Burner (+6) and cheap (+1) TLDs are data under `[tld_tiers]`, because the abuse picture changes every few months. An entry matches the last label exactly: `ru` and `.ru` match `example.ru`, not `example.guru`.

## Configuration

ctsnare runs with no configuration. Settings come from defaults, then the config file, then flags, each overriding the last. The file is `~/.config/ctsnare/config.toml` (`$XDG_CONFIG_HOME/ctsnare/config.toml` when that is set), or the path given with `--config`. Durations are Go duration strings (`"90s"`, `"2m"`, `"6h"`). A key that is out of range stops the command with `Error: loading config: <key>: <reason>`.

### Before you edit the file

- **`contact` goes to every log operator and to nothing else.** It is appended to the User-Agent of every log read (`ctsnare/<version> (<contact>)`), because ctsnare cannot tell which operators want it. It never goes to the log list host, to a probed host or to a webhook. Default none; printable ASCII, at most 200 characters. Set it only when a log answers `backoff: HTTP 429 (set [logs] contact)`.
- **A config file with alert sinks must not be writable by others, and a webhook must be `https`.** The file holds webhook URLs and secrets and names programs to run, so whoever can write it can run programs as you. On Linux and macOS a file that defines a sink and is writable by its group or other users is refused: `Error: loading config: <path>: writable by other users, alert sinks refused (chmod go-w)`. A file that defines a webhook and is readable by them prints `warning: <path> holds alert credentials and is readable by other users (chmod 600)`. Run `chmod 600` on it. A webhook URL must be `https`, or plain `http` only to `localhost` or a loopback address.
- **Use one database per profile.** A run resumes each log where the last run on that database stopped, whatever profile, threshold or session that run used. Entries read under another profile are never scored again for this one. Keep separate positions with `--db`, for example `ctsnare watch --profile crypto --db ~/hunt/crypto.db`.
- **`skip add`, `skip remove` and `skip reset` rewrite the config file.** The rewrite keeps every key but drops your comments.

### Complete example

Saved as `example.toml` with mode `600`, this file loads as written: `ctsnare --config example.toml profiles` lists the `brand` profile. Every value shown is the default except the sinks, the skip addition and the custom profile.

```toml
batch_size    = 256     # entries per request to an RFC 6962 log
poll_interval = "5s"    # wait between polls of a log that is caught up
backtrack     = 0       # start each log N entries before its end instead of the stored position
min_score     = 0       # 0 stores scores of 4 and up
# db_path = "/home/analyst/hunt/ctsnare.db"   # default: ~/.local/share/ctsnare/ctsnare.db

[logs]
operators   = ["let's encrypt", "google"]    # ["all"] reads every listed log
contact     = ""                             # sent to every log operator; see above
catchup_max = 250000                         # entries per log a start may catch up
# list_url  = "https://www.gstatic.com/ct/log_list/v3/log_list.json"

[enrichment]
disabled         = false   # true: no DNS query or connection for any hit
fingerprint      = false   # page title and /favicon.ico hash of live hits
reprobe          = false   # re-check dark campaign members
reprobe_interval = "6h"
reprobe_days     = 7
allow_private    = false   # let probes reach private addresses
pages            = false   # save each live hit's page
pages_max_bytes  = 2147483648
cloak_check      = false   # read live pages as a browser too
nameservers      = false   # look up each hit's nameservers
# cloak_user_agent = "Mozilla/5.0 (iPhone; ...)"   # default: an iPhone Safari User-Agent

[campaigns]
disabled      = false
gap           = "2m"
min_size      = 8
announce_size = 20

[links]
quiet  = "12h"
ignore = []                # kind:value facts that never raise link_return

[patterns]
disabled     = false
settle       = "1h"
retire_after = "720h"

[firstseen]
enabled    = false
points     = 2
arm_below  = 0.05
arm_window = "24h"
size_mb    = 256

[kit]
rules = ""                 # folder of IOK rule files, or one file

[neighborhood]
points = 2

[alerts]
min_severity = "HIGH"
events       = ["hit_new", "campaign_new", "campaign_live", "link_return"]

[[alerts.webhook]]
name   = "soc"
url    = "https://hooks.example.net/ctsnare"
format = "json"
secret = "whsec_v7a0tfYZzPyNMVOgAS+wpxJMKRTN9ZbR"

[[alerts.webhook]]
name   = "chat"
url    = "https://hooks.slack.com/services/T000/B000/XXXXXXXX"
format = "slack"

[[alerts.command]]
name = "notify"
argv = ["/usr/local/bin/ctsnare-notify", "--queue", "phish"]

[skip_overrides]
additions = ["sailpoint.com"]
removals  = []

[tld_tiers]   # setting a tier replaces its built-in list; these are the built-in lists
burner = [".su", ".ru", ".tk", ".ml", ".ga", ".cf", ".gq", ".cfd", ".sbs", ".icu", ".bond", ".xin", ".top", ".cc"]
cheap  = [".xyz", ".click", ".buzz", ".monster", ".quest", ".rest", ".lol", ".win", ".bet", ".vip", ".shop", ".casino", ".cyou", ".boats", ".mom"]

[custom_profiles.brand]
name            = "brand"
description     = "Brand protection monitoring for Acme Corp"
brand_keywords  = ["acmecorp", "acmepay"]
keywords        = ["acme", "acme-bank"]
suspicious_tlds = [".xyz", ".top", ".vip", ".click"]
```

Generate a secret with `echo "whsec_$(head -c 24 /dev/urandom | base64)"`.

### Top-level keys

| Key | Default | What it changes |
|---|---|---|
| `batch_size` | `256` | Entries per request to an RFC 6962 log; `--batch-size` |
| `poll_interval` | `"5s"` | Wait between polls of a log that is caught up; `--poll-interval` |
| `backtrack` | `0` | Start each log this many entries before its end instead of the stored position; `--backtrack` |
| `min_score` | `0` | Lowest score stored; `0` means 4; `--min-score` |
| `db_path` | `~/.local/share/ctsnare/ctsnare.db` (`$XDG_DATA_HOME/ctsnare/ctsnare.db`) | The database; the cached log list sits beside it; `--db` |

### `[logs]`

| Key | Default | What it changes |
|---|---|---|
| `operators` | `["let's encrypt", "google"]` | Which operators' logs are read: each entry matches an operator name case-insensitively by substring; `["all"]` reads every listed log. An empty list or entry is refused |
| `contact` | `""` | Text added to the User-Agent of log reads; `--contact`. See above |
| `catchup_max` | `250000` | At a start, the most entries per log ctsnare catches up; the rest is skipped and counted. `0` or more |
| `list_url` | `https://www.gstatic.com/ct/log_list/v3/log_list.json` | Where the list is fetched; the signature is fetched from the same URL ending in `.sig`. The verifying key does not change |

### `[[ct_logs]]`

Listing any log here replaces the log list: only these logs are read and no list request is made.

| Key | Default | What it changes |
|---|---|---|
| `url` | none | The log's base URL: the RFC 6962 URL, or a static log's monitoring URL |
| `name` | none | The name `ctsnare logs` shows |
| `type` | `"rfc6962"` | `"rfc6962"` or `"static"` |

### `[enrichment]`

| Key | Default | What it changes |
|---|---|---|
| `disabled` | `false` | `true` makes no DNS query and no connection for any hit's name; `--no-enrich` |
| `fingerprint` | `false` | Read each live hit's page title and `/favicon.ico` hash; `--fingerprint` |
| `reprobe` | `false` | Re-check dark campaign members; `--reprobe` |
| `reprobe_interval` | `"6h"` | How long a dark member waits between checks; at least `1m` |
| `reprobe_days` | `7` | Only members stored within this many days are re-checked; at least 1 |
| `allow_private` | `false` | Let probes connect to private, loopback and reserved addresses; `watch` warns at startup. Meant for a lab |
| `pages` | `false` | Save each live hit's page and extract its facts; `--pages` |
| `pages_max_bytes` | `2147483648` (2 GiB) | Cap on all saved page files; at least 1048576 |
| `cloak_check` | `false` | Read each live hit's page as a browser too and compare; `--cloak-check` |
| `cloak_user_agent` | an iPhone Safari User-Agent | The browser read's User-Agent; printable ASCII |
| `nameservers` | `false` | Look up each new hit's registrable-domain nameservers as `ns` facts |

### `[links]`

| Key | Default | What it changes |
|---|---|---|
| `quiet` | `"12h"` | How long a fact must go unseen before its return raises `link_return`; at least `1m` |
| `ignore` | `[]` | `kind:value` facts that never raise `link_return` |

### `[patterns]`

| Key | Default | What it changes |
|---|---|---|
| `disabled` | `false` | `true` stops learning and labelling during `watch` |
| `settle` | `"1h"` | How long a campaign must gain no member before its pattern is learned; at least `1m` |
| `retire_after` | `"720h"` | The oldest campaign learned from, and how long an armed pattern lives without a match; at least `1h` |

### `[firstseen]`

| Key | Default | What it changes |
|---|---|---|
| `enabled` | `false` | Keep the first-seen set and give the `first-seen` signal once armed |
| `points` | `2` | Points the signal adds; 1 to 5 |
| `arm_below` | `0.05` | The set arms when the share of new registrable domains falls below this; above 0 and below 1 |
| `arm_window` | `"24h"` | The window that share is measured over; at least `2m` |
| `size_mb` | `256` | Size of the set file: 256, 512, 1024 or 2048 |

### `[kit]` and `[neighborhood]`

| Key | Default | What it changes |
|---|---|---|
| `[kit] rules` | `""` | A folder of `.yml` and `.yaml` IOK rule files, or one such file; empty loads none |
| `[neighborhood] points` | `2` | Points the `bad-neighborhood` signal adds; 0 to 5, `0` turns it off |

### `[campaigns]`

| Key | Default | What it changes |
|---|---|---|
| `disabled` | `false` | `true` stops the campaign pass during `watch` |
| `gap` | `"2m"` | Longest wait between one certificate of a burst and the next; `10s` to `1h` |
| `min_size` | `8` | Names (registrable domains) a burst needs to be recorded; at least 2 |
| `announce_size` | `20` | Names a campaign needs before `campaign_new` and `campaign_live` are sent; at least `min_size` |

### `[alerts]`

| Key | Default | What it changes |
|---|---|---|
| `min_severity` | `"HIGH"` | Lowest severity that sends `hit_new`: `"HIGH"`, `"MED"` or `"LOW"` |
| `events` | all four | Which of `hit_new`, `campaign_new`, `campaign_live`, `link_return` are sent |

### Alert sinks

Each sink needs a `name`, unique across all sinks; it is the only part of a sink ctsnare ever prints or logs.

`[[alerts.webhook]]`:

| Key | Default | What it changes |
|---|---|---|
| `name` | none | Required |
| `url` | none | `https`, or `http` only to `localhost` or a loopback address. Redirects are not followed |
| `format` | `"json"` | `"json"` or `"slack"` |
| `secret` | none | `json` only: `whsec_` followed by base64. Signs every request |

`[[alerts.command]]`:

| Key | Default | What it changes |
|---|---|---|
| `name` | none | Required |
| `argv` | none | The program and its arguments, used exactly as written. The program must be an absolute path |

### Keyword profiles, TLD tiers and the skip list

`[custom_profiles.<name>]` defines a profile for `--profile <name>`:

| Key | What it holds |
|---|---|
| `name` | The profile's name |
| `description` | Shown by `profiles`; `"extends:crypto"` (or any built-in) adds this profile's terms to that built-in |
| `brand_keywords` | Brand tier, +3 each |
| `keywords` | Generic tier, +1 each |
| `suspicious_tlds` | Cheap-tier TLDs added for this profile, +1 |

`[tld_tiers]` has `burner` and `cheap`, lists of TLDs. Setting either replaces that tier's built-in list; leave it out to keep the built-in. A profile's `suspicious_tlds` add to the cheap tier.

`[skip_overrides]` has `additions` and `removals`, written for you by `ctsnare skip add` and `ctsnare skip remove`. A profile's own `skip_suffixes` key is ignored.

## How it works

```mermaid
flowchart TD
    LL["Chrome's signed log list\n(refreshed when a day old, verified, cached)"] -->|"log set"| P
    LOGS["CT logs\nstatic tiles · RFC 6962"] -->|"checkpoints, tiles, get-entries"| P

    P["Pollers, one per log\n(internal/poller, internal/tilelog)\nposition stored every 10 s"] -->|"names from each certificate"| S
    S["Scoring\n(internal/scoring)\nprofile keywords + heuristics"]
    S -->|"score 1-3"| F["Live feed only"]
    S -->|"score 4+"| DB[("SQLite\n(internal/storage)")]

    DB -->|"new stored hit"| E["Probes\n(internal/enrichment)\nDNS · HTTP HEAD · fingerprint"]
    E --> DB
    DB -->|"every 60 s, last 6 h"| C["Campaign pass\n(internal/campaign)"]
    C --> DB
    DB -->|"hit_new, campaign_new, campaign_live"| A["Alerts\n(internal/alert)\nwebhooks · commands"]
    DB --> UI["TUI · query · report"]
```

- Probes and alerts each have a bounded queue; when one is full, new work is dropped rather than holding up the log reads.
- The same name seen again updates its row, which then describes the latest certificate seen for it.
- A log's stored position only moves past entries ctsnare received, so a log that reports a false size cannot make a restart skip entries.
- SQLite is pure Go (`modernc.org/sqlite`) in WAL mode: no CGo and no system libraries.

## Development

Requires the Go version in `go.mod` and [golangci-lint](https://golangci-lint.run/usage/install/).

```bash
git clone https://github.com/ul0gic/ctsnare.git
cd ctsnare
make check    # build + vet + lint
```

Other targets: `make build`, `make lint`, `make fmt`, `make vet`, `make clean`.

## License

MIT License. See [LICENSE](LICENSE).
