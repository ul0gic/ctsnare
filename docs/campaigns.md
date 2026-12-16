# Campaigns and links

Group names issued together and join hits that share infrastructure.

## Campaigns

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

## `[campaigns]`

| Key | Default | What it changes |
|---|---|---|
| `disabled` | `false` | `true` stops the campaign pass during `watch` |
| `gap` | `"2m"` | Longest wait between one certificate of a burst and the next; `10s` to `1h` |
| `min_size` | `8` | Names (registrable domains) a burst needs to be recorded; at least 2 |
| `announce_size` | `20` | Names a campaign needs before `campaign_new` and `campaign_live` are sent; at least `min_size` |

## Links between hits

Each stored hit carries facts, written `kind:value`: `key` (the certificate's public key) and `cert` from every certificate, `title` and `favicon` with `--fingerprint`, `pattern` from an armed naming pattern, `target`, `tgbot`, `tgchat`, `email`, `wallet` and `kit` from saved pages, `asn` from the network table and `ns` with `[enrichment] nameservers`. `ctsnare links <domain>` lists a hit's facts, how many hits carry each and those hits, newest first. A fact on more than 5,000 hits reads `common` and lists no hits; `query --fact` still returns them. `links --top` lists the most shared values of each kind (`--kind`, `--min-hits`).

A link is a lead, not an attribution: a shared value can mean one hosting platform, one kit or one default page. Facts in `[links] ignore` never raise a `link_return` alert.

## `[links]`

| Key | Default | What it changes |
|---|---|---|
| `quiet` | `"12h"` | How long a fact must go unseen before its return raises `link_return`; at least `1m` |
| `ignore` | `[]` | `kind:value` facts that never raise `link_return` |

## Naming patterns

While `watch` runs, ctsnare learns a naming pattern from each campaign that has had no new member for `[patterns] settle` (1 h), and tests it against the stored names outside the campaign. A pattern that matched at most 1 in 1,000 of them is armed; any other is saved as rejected with its reason. An armed pattern labels a new matching hit with `pattern:<id>`, so the same scheme is recognised when it returns under another issuer. It labels only names the score already stores and never widens what is stored, and on real data most campaigns do not yield a distinctive pattern. A pattern with no match for `retire_after` (30 days) is retired. `patterns learn <campaign id>` learns one now; `patterns retire <id>` stops one, keeping the labels it wrote.

## `[patterns]`

| Key | Default | What it changes |
|---|---|---|
| `disabled` | `false` | `true` stops learning and labelling during `watch` |
| `settle` | `"1h"` | How long a campaign must gain no member before its pattern is learned; at least `1m` |
| `retire_after` | `"720h"` | The oldest campaign learned from, and how long an armed pattern lives without a match; at least `1h` |

## First seen

With `[firstseen] enabled = true`, a hit whose registrable domain this instance has never seen before gains the held signal `first-seen` (+2). It means the first certificate this instance has read for that domain, not a newly registered domain. The set is a 256 MB file (`firstseen.set`) beside the database. It is `cold` and gives no points until fewer than 5% of the domains it saw in the last 24 hours were new, which takes weeks of unbroken running; then it is `armed`. `ctsnare firstseen` shows the state.

## `[firstseen]`

| Key | Default | What it changes |
|---|---|---|
| `enabled` | `false` | Keep the first-seen set and give the `first-seen` signal once armed |
| `points` | `2` | Points the signal adds; 1 to 5 |
| `arm_below` | `0.05` | The set arms when the share of new registrable domains falls below this; above 0 and below 1 |
| `arm_window` | `"24h"` | The window that share is measured over; at least `2m` |
| `size_mb` | `256` | Size of the set file: 256, 512, 1024 or 2048 |
