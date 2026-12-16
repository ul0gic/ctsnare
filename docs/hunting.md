# Hunting

Run the watcher, pick a scam type, and read what it stored.

## Watching

```bash
ctsnare watch --profile drainer --session morning-run
ctsnare watch --headless --poll-interval 10s
ctsnare watch --headless --contact abuse-desk@example.org
ctsnare watch --fingerprint --reprobe
```

| Flag | Effect |
|---|---|
| `--profile <name>` | Keyword profile: `all` (default), one [scam type](../README.md#hunt-by-scam-type), or [your own](#watch-your-own-brand) |
| `--headless` | No TUI: poll and store only |
| `--session <tag>` | Tag this run's hits for `query --session` and `db clear --session` |
| `--min-score <n>` | Store hits scoring at least n (default 4) |
| `--backtrack <n>` | Start each log n entries before its end instead of the stored position |
| `--domain <apex>` | Store every certificate for this apex and its subdomains (repeatable); see [Watch your own brand](#watch-your-own-brand) |
| `--poll-interval <d>` | Wait between polls of a log that is caught up (default 5s) |
| `--batch-size <n>` | Entries per request to an RFC 6962 log (default 256); static logs are read a tile of 256 at a time |
| `--contact <text>` | Added to the User-Agent of log reads; see [Configuration](configuration.md#before-you-edit-the-file) |
| `--no-enrich` | No DNS query and no connection for any hit's name |
| `--fingerprint` | Read each live hit's page title and `/favicon.ico` hash |
| `--reprobe` | Re-check dark campaign members until they answer |
| `--pages` | Save each live hit's page and keep what it holds as facts; see [Saved pages](pages-and-kits.md#saved-pages-kits-and-cloaking) |
| `--cloak-check` | Read each live hit's page as a browser too and compare it with the tool's read |

At startup `watch` prints one `warning:` line on stderr for each thing you should know before it runs: a log list it could not refresh, probes that go through a proxy, probes allowed to private addresses, a config file others can read. With alert sinks configured, it prints `alerts: sent N, failed N, dropped N` at exit.

## Watch your own brand


The built-in profiles carry no bank brands and know nothing of yours: brand monitoring is your own configuration. To watch for lookalikes of your brand, add a custom profile to the [config file](configuration.md#configuration) that extends the built-in profile closest to how your brand is abused:

```toml
[custom_profiles.acme]
extends        = "account"
brand_keywords = ["acmebank", "acmepay"]    # +3 each; typosquats and homoglyphs of these score too
keywords       = ["acme-login", "acme-id"]   # +1 each
```

```bash
ctsnare score --profile acme acmebank-login.top   # check what it scores, offline
ctsnare watch --profile acme --db ~/hunt/acme.db
```

The profile keeps every term of `account` and adds yours. `extends` must name a built-in profile; any other name stops the command at startup with an error that lists the built-ins. A brand of 4 characters or fewer matches only on label boundaries.

To store every certificate logged for a domain you own and all its subdomains, whatever it scores, add `--domain`:

```bash
ctsnare watch --domain acme.com --domain acmepay.com --session acme
```

Matching is exact: `--domain acme.com` matches `acme.com` and `api.acme.com` but not `notacme.com` or `acme.com.evil.com`. These hits get category `tracker`; `--session` tags them for `query --session` later.

## Querying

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

Filters combine with AND. `--fact kind:value` returns every hit carrying that fact, common ones included (see [Links](campaigns.md#links-between-hits)). `--cloaked` returns hits whose page differed between a browser read and the tool's read. `--since` takes Go durations plus a day suffix (`12h`, `7d`). `--signal` is repeatable. `--issuer` and `--provider` are case-insensitive substring matches. `--brand` matches a brand in any form (exact, `~typosquat`, `*homoglyph`). `--shared-ip` returns every name that resolved to that address. `--limit` defaults to 50.

`query --format json` prints one object per line with Go field names (`Domain`, `Score`, `Severity`, …), plus the lower-case keys `held`, `last_live_at`, `cloak`, `cloak_reasons` and `cloak_checked_at`. Times that were never set print as `0001-01-01T00:00:00Z`. In CSV output a cell that starts with `=`, `+`, `-` or `@` is prefixed with `'` so a spreadsheet does not run it as a formula.

## Explaining and rescoring

`ctsnare score` scores names with the current rules and profile and prints every signal that fired. It makes no request and stores nothing. No certificate is involved, so the certificate signals (`san-count`, `short-lived-brand`, `free-ca-brand`) do not fire.

```console
$ ctsnare score paypal-login-secure.xyz login-paypal.com
paypal-login-secure.xyz: score 7, MED, category account
  3  brand-keyword    paypal
  1  generic-keyword  login
  1  suspicious-tld
  1  hyphens
  1  entropy

login-paypal.com: score 4, LOW, category account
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
