# Probing, pages and kits

Check which hits answer, save their pages, and match kit rules.

## Probing and fingerprints

Unless `--no-enrich` is set, each new stored hit is probed once: DNS addresses, a hosting provider from known address ranges or reverse DNS, and an HTTP `HEAD` to `https://<name>/`, then `http://<name>/`. Any HTTP answer, 4xx and 5xx included, marks the hit live. At most 5 probes start per second; when 1,000 names are waiting, new ones are not probed. A probe connects directly only to public addresses, judged on every address tried and every redirect hop. A probe asks `https://<name>/` and, only when that gave no answer, `http://<name>/`; each of the two, and each fingerprint read, is at most three requests, redirects included.

- `--fingerprint` (or `[enrichment] fingerprint = true`) also reads each live hit's page, up to 256 KiB, for its title, and hashes `/favicon.ico` (up to 512 KiB) with SHA-256. The hash is not the MurmurHash3 value some search engines index. Find sites that share a favicon with `query --favicon <hash>`.
- `--reprobe` (or `[enrichment] reprobe = true`) checks dark campaign members stored in the last `reprobe_days` (7) again every `reprobe_interval` (6h), at most one a second. The first member to answer marks its campaign live once.

What a probe reveals to the suspect, and how a proxy changes it, is in [SECURITY.md](../SECURITY.md#probing-what-it-reveals).

## `[enrichment]`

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

## Saved pages, kits and cloaking

Off by default. `--pages` (or `[enrichment] pages = true`) reads each live hit's page once with a `GET`, up to 1 MiB, following redirects only inside the hit's registrable domain, and at most 10 hits per address a minute. The page is saved as a gzip file in `pages/` beside the database, up to `pages_max_bytes` (2 GiB) in all; when the store is full, pages are read and not saved. What the page source spells out becomes facts: the origins its forms post to outside its own domain (`target`), Telegram bot and chat ids, email addresses, and Bitcoin, Ethereum and TRON addresses. A kit that posts to its own server keeps the real destination there, and a drainer page usually yields a script reference, not wallets.

`ctsnare page show <domain>` lists a hit's page reads, the cloak verdict, its facts and the kits its page matched; `--source` prints each saved page as cleaned text. `page status` shows the store's size and cap, and `page prune --before 30d` deletes pages not read again in 30 days.

`[kit] rules` names a folder of IOK-format YAML rules, or one file. A rule that matches a saved page labels the hit `kit:<rule title>`. Only rules a single response can feed run; `kit rules` lists how many loaded and each file skipped with its reason (such as `needs a browser`). `kit scan` matches every saved page against the current rules with no request. `kit draft a.example b.example` (or `--campaign <id>`) prints a draft rule of strings those pages share and recent other pages lack; review it before use.

`--cloak-check` (or `[enrichment] cloak_check = true`) reads each live hit's page a second time with a browser's User-Agent (`cloak_user_agent`, an iPhone Safari string by default) and records `same` or `differs` with the features that differ; `query --cloaked` lists the hits that differ. It sees only pages that gate on the User-Agent. Most kits filter on the visitor's address or in script, which this check cannot see, so no difference does not mean no cloaking.

## `[kit]`

| Key | Default | What it changes |
|---|---|---|
| `[kit] rules` | `""` | A folder of `.yml` and `.yaml` IOK rule files, or one such file; empty loads none |
