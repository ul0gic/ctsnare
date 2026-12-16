# Configuration


ctsnare runs with no configuration, and it does not create a config file: write one only when you want to change a default. Settings come from defaults, then the config file, then flags, each overriding the last. The file is `~/.config/ctsnare/config.toml` (`$XDG_CONFIG_HOME/ctsnare/config.toml` when that is set), or the path given with `--config`. Durations are Go duration strings (`"90s"`, `"2m"`, `"6h"`). A key that is out of range stops the command with `Error: loading config: <key>: <reason>`.

## Before you edit the file

- **`contact` goes to every log operator and to nothing else.** It is appended to the User-Agent of every log read (`ctsnare/<version> (<contact>)`), because ctsnare cannot tell which operators want it. It never goes to the log list host, to a probed host or to a webhook. Default none; printable ASCII, at most 200 characters. Set it only when a log answers `backoff: HTTP 429 (set [logs] contact)`.
- **A config file with alert sinks must not be writable by others, and a webhook must be `https`.** The file holds webhook URLs and secrets and names programs to run, so whoever can write it can run programs as you. On Linux and macOS a file that defines a sink and is writable by its group or other users is refused: `Error: loading config: <path>: writable by other users, alert sinks refused (chmod go-w)`. A file that defines a webhook and is readable by them prints `warning: <path> holds alert credentials and is readable by other users (chmod 600)`. Run `chmod 600` on it. A webhook URL must be `https`, or plain `http` only to `localhost` or a loopback address.
- **Use one database per profile.** A run resumes each log where the last run on that database stopped, whatever profile, threshold or session that run used. Entries read under another profile are never scored again for this one. Keep separate positions with `--db`, for example `ctsnare watch --profile drainer --db ~/hunt/drainer.db`.
- **`skip add`, `skip remove` and `skip reset` rewrite the config file.** The rewrite keeps every key but drops your comments.

## Example file

Saved as `example.toml` with mode `600`, this file loads as written: `ctsnare --config example.toml profiles` lists the `acme` profile. It adds three alert sinks, a skip entry and a custom profile, and sets the TLD tiers to their built-in lists; every other key keeps the default the tables below give.

```toml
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

[custom_profiles.acme]
extends         = "account"
description     = "Lookalikes of Acme Bank"
brand_keywords  = ["acmebank", "acmepay"]
keywords        = ["acme-login", "acme-id"]
suspicious_tlds = [".xyz", ".top", ".vip", ".click"]
```

Generate a secret with `echo "whsec_$(head -c 24 /dev/urandom | base64)"`.

## Top-level keys

| Key | Default | What it changes |
|---|---|---|
| `batch_size` | `256` | Entries per request to an RFC 6962 log; `--batch-size` |
| `poll_interval` | `"5s"` | Wait between polls of a log that is caught up; `--poll-interval` |
| `backtrack` | `0` | Start each log this many entries before its end instead of the stored position; `--backtrack` |
| `min_score` | `0` | Lowest score stored; `0` means 4; `--min-score` |
| `db_path` | `~/.local/share/ctsnare/ctsnare.db` (`$XDG_DATA_HOME/ctsnare/ctsnare.db`) | The database; the cached log list sits beside it; `--db` |

## `[logs]`

| Key | Default | What it changes |
|---|---|---|
| `operators` | `["let's encrypt", "google"]` | Which operators' logs are read: each entry matches an operator name case-insensitively by substring; `["all"]` reads every listed log. An empty list or entry is refused |
| `contact` | `""` | Text added to the User-Agent of log reads; `--contact`. See above |
| `catchup_max` | `250000` | At a start, the most entries per log ctsnare catches up; the rest is skipped and counted. `0` or more |
| `list_url` | `https://www.gstatic.com/ct/log_list/v3/log_list.json` | Where the list is fetched; the signature is fetched from the same URL ending in `.sig`. The verifying key does not change |

## `[[ct_logs]]`

Listing any log here replaces the log list: only these logs are read and no list request is made.

| Key | Default | What it changes |
|---|---|---|
| `url` | none | The log's base URL: the RFC 6962 URL, or a static log's monitoring URL |
| `name` | none | The name `ctsnare logs` shows |
| `type` | `"rfc6962"` | `"rfc6962"` or `"static"` |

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

## Keyword profiles, TLD tiers and the skip list

`[custom_profiles.<name>]` defines a profile for `--profile <name>`:

| Key | What it holds |
|---|---|
| `name` | The profile's name |
| `extends` | A built-in profile, `all` included, whose terms this one keeps and adds to. The older `description = "extends:<name>"` does the same. Any other name, a custom profile included, stops the command: `Error: loading config: custom_profiles.<name>.extends: "<base>" is not a built-in profile; built-ins: …` |
| `description` | Shown by `profiles`; in the older form, `profiles` shows `Custom profile extending <base>` |
| `brand_keywords` | Brand tier, +3 each |
| `keywords` | Generic tier, +1 each |
| `suspicious_tlds` | Cheap-tier TLDs added for this profile, +1 |

`[tld_tiers]` has `burner` and `cheap`, lists of TLDs. Setting either replaces that tier's built-in list; leave it out to keep the built-in. A profile's `suspicious_tlds` add to the cheap tier.

`[skip_overrides]` has `additions` and `removals`, written for you by `ctsnare skip add` and `ctsnare skip remove`. A profile's own `skip_suffixes` key is ignored.
