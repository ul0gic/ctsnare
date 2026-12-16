# Security Policy

## Reporting a Vulnerability

If you discover a security vulnerability in this project, please report it
through GitHub's private vulnerability reporting:

**[Report a vulnerability](../../security/advisories/new)**

Please do not open a public issue for security vulnerabilities.

## Maintainer

ul0gic (CoreLift LLC)

## Response

We aim to acknowledge reports within 48 hours and provide a fix or mitigation
timeline within 7 days.

## What ctsnare sends over the network

ctsnare runs on your machine and contacts five kinds of host. Nothing else leaves it: `score`, `rescore`, `query`, `campaigns`, `report`, `db`, `profiles`, `skip`, `links`, `patterns`, `firstseen`, `page`, `kit`, `intel`, `net status` and `net lookup` make no request. Every option that adds a request below is off by default.

| Request | Goes to | When | Identifies itself as |
|---|---|---|---|
| Log list: `log_list.json` and `log_list.sig` | `www.gstatic.com`, or `[logs] list_url` | At the start of `watch` and `logs` when the newest list held was signed more than 24 hours ago, and on `logs --refresh`. Never when `[[ct_logs]]` entries are configured | `ctsnare/<version>` |
| Log reads: checkpoints and data tiles, or `get-sth` and `get-entries` | Every log in the selected set and the CDNs that serve them | While `watch` runs: each log about every `poll_interval` (5 s) once it is caught up, continuously while it is behind | `ctsnare/<version>`, plus ` (<contact>)` when `[logs] contact` or `--contact` is set |
| Probes: DNS lookups of the name (and a reverse lookup of its address when no known hosting range matches), then HTTP `HEAD` to `https://<name>/` and `http://<name>/` | The names ctsnare stored, which are suspected phishing hosts, and the DNS servers that answer for them | During `watch`, once for each new stored hit, unless `--no-enrich` | `ctsnare/1.0 (domain-liveness-check)` |
| Fingerprint: `GET` of the page and of `/favicon.ico` | The same hosts | Only with `--fingerprint`: once for each hit that answered a probe | `ctsnare/1.0 (domain-liveness-check)` |
| Page read: `GET` of the page, redirects followed only inside the hit's registrable domain | The same hosts | Only with `--pages` or `--cloak-check`: once for each hit that answered a probe, at most 10 hits per address a minute | `ctsnare/1.0 (domain-liveness-check)` |
| Cloak check: `GET` of the page | The same hosts | Only with `--cloak-check`: once for each new hit, within the same per-address limit, in place of its `HEAD` probe, then the page read above | A browser: `[enrichment] cloak_user_agent`, an iPhone Safari string by default |
| Nameserver lookup: DNS `NS` query for the hit's registrable domain | Your resolver and the DNS servers that answer for the domain | Only with `[enrichment] nameservers = true`: once for each new stored hit | Your resolver |
| Network table: one `GET` | `iptoasn.com` | Only when you run `net update` without `--file` | `ctsnare/<version>` |
| Re-probe | The same hosts | Only with `--reprobe`: dark campaign members stored in the last `reprobe_days` (7), every `reprobe_interval` (6 h), at most one a second | `ctsnare/1.0 (domain-liveness-check)` |
| Alerts: `POST` of an event | The webhook URLs in your config file | During `watch` for each event, and once per sink on `alerts test`. None unless you configure a webhook | `ctsnare/<version>` |

Command sinks are programs on your machine, run with the event on stdin. What they send is up to them.

No request follows a redirect except probes, fingerprint reads, page reads and the cloak check. A probe asks `https://<name>/` and, only when that gave no answer, `http://<name>/`; each of the two, and each fingerprint read, is at most three requests, redirects included. The contact string goes to log operators only: never to the list host, a probed host or a webhook.

## Hits are leads, not evidence

ctsnare does not verify the logs it reads. It checks TLS to the log's host but not the checkpoint signatures or the Merkle tree, so a log, its storage or its CDN could serve entries that were never logged, or hold some back, and ctsnare would not notice. The log list itself is verified against Google's key, which is built into the binary; the copy cached beside the database is verified again on every load, and a list older than one already held is never used in its place.

Treat every hit and every campaign as a lead for a person to check. A campaign groups names by issuer, top-level label, name shape and timing, and a small one is often coincidence.

**A command or webhook that acts without a person acts on unverified data.** If a sink blocks domains, files takedown requests or changes anything else on its own, it acts on names ctsnare could not verify and on campaigns that may be chance. Put a person between the alert and the action.

The text in an alert comes from certificates and web pages that attackers write. In `json` events, names, issuers and page titles arrive as stored: control and other non-printing characters are replaced with spaces, but nothing is escaped for your receiver's context, so escape them where you display or execute anything. `slack` text and Markdown reports defang every name (`login[.]example[.]com`) and drop markup characters. CSV output prefixes a cell that starts with `=`, `+`, `-` or `@` with `'`.

## Probing: what it reveals

Probing is on by default. Each new stored hit gets DNS lookups and an HTTP `HEAD` request from your machine soon after its certificate was logged. That tells whoever runs the host:

- the address the request came from (yours, unless a proxy carries it);
- that the tool is ctsnare, from the User-Agent;
- that someone found the name in a CT log, from the timing.

DNS lookups go through your system resolver, so the name's own DNS servers, which the attacker may run, see your resolver ask for it. `--fingerprint` adds a page read and a favicon read for each live host, `--pages` a page read, `--cloak-check` a second read that does not name ctsnare, and `--reprobe` checks dark campaign members again every 6 hours for up to 7 days. `[enrichment] nameservers` adds an `NS` lookup of each hit's registrable domain.

To contact no suspect host, run `watch --no-enrich` or set:

```toml
[enrichment]
disabled = true
```

Probes connect directly only to public addresses: private, loopback, link-local, shared, documentation and other reserved ranges of the IANA special-purpose registries are refused, for IPv4 and IPv6. IPv6 forms that carry an IPv4 address are refused too, except the NAT64 prefix `64:ff9b::/96`, which is judged by the IPv4 address it carries. The address is checked on every connection, every address tried and every redirect hop, so a name or redirect that points at your own network gets no connection. A hit no public address answered for is stored as not live. `[enrichment] allow_private = true` turns the check off for lab work, and `watch` warns at startup when it is set.

### Saved pages

With `--pages`, ctsnare stores the bytes that suspect hosts send: attacker-written content. Each page is a gzip file named by its SHA-256 in `pages/` beside the database, created with mode `700` for the folder and `600` for the files; a folder that is a link or writable by its group or others is refused. ctsnare never runs, renders or follows anything in a saved page, and no page request leaves the hit's registrable domain. `page show --source` prints a page only as cleaned text. A file whose bytes no longer match its name is refused when read. Do not open saved pages in a browser or another tool that runs them. `page prune --before <duration>` deletes old pages; `[enrichment] pages_max_bytes` (2 GiB) caps the folder.

### Proxies

ctsnare uses the proxy set in the environment (`HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`) for every HTTP request it makes: the log list, log reads, probes and webhooks. A proxy hides your address from probed hosts. Two limits:

- The address check sees only direct connections. A probe that goes through the proxy is checked as far as the proxy and no further, so the proxy decides where it ends. `watch` prints `warning: probes go through the proxy set in the environment; the address guard cannot see past it` when a proxy applies to probes. A host that `NO_PROXY` excludes is reached directly and checked.
- DNS lookups do not go through the proxy. Your resolver still asks for every probed name.

## Alert sinks and their secrets

Webhook URLs, webhook secrets and command paths live in the config file, in plain text: `~/.config/ctsnare/config.toml` or the file given with `--config`. ctsnare reads no secret from the environment. For Slack and Discord the URL itself is the credential.

ctsnare never prints or logs a sink's URL or secret, at any log level: a sink appears only by its `name`, and a failure only as a class such as `timeout` or `HTTP 503`.

On Linux and macOS, ctsnare refuses a config file that defines a sink and that its group or other users can write, because write access to that file is the power to run a program as you. It warns when a file that defines a webhook is readable by them. Keep the file at mode `600`. The directories above the file are not checked. When ctsnare creates the config directory, it creates it with mode `700`.

A webhook must use `https`; plain `http` is accepted only to `localhost` or a loopback address, so that neither the URL nor the events cross a network in clear text. A webhook to an address on your own network is allowed: you chose it.

A `json` webhook with a `secret` signs every request with HMAC-SHA256 (the Standard Webhooks headers `webhook-id`, `webhook-timestamp`, `webhook-signature`), so a receiver that checks the signature can reject forged events. A `json` webhook without a secret, and every `slack` webhook, has no protection beyond the secrecy of its URL.

A command sink runs the `argv` from the config file exactly as written: an absolute path, no shell, the event as JSON on stdin and nothing from a certificate in the arguments or the environment. A command still running after 10 seconds is killed.

## What does not hold everywhere

- **Windows, and any system other than Linux and macOS**: the config file's permissions are not checked, so a file other users can write is not refused. When a command sink times out, only that process is killed and any program it started keeps running.
- **Linux and macOS**: a timed-out command is killed with its whole process group, except a descendant that left the group.
- **Every platform**: a program started by a command sink that has already exited is not stopped.
- **Every platform**: alerts are delivered at most once. An event is lost when its sink stays down through three attempts, when its queue is full, or when ctsnare stops; the counts are printed when `watch` exits.
