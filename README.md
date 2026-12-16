# ctsnare

[![CI](https://github.com/ul0gic/ctsnare/actions/workflows/ci.yml/badge.svg)](https://github.com/ul0gic/ctsnare/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/ul0gic/ctsnare)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Release](https://img.shields.io/github/v/release/ul0gic/ctsnare?include_prereleases)](https://github.com/ul0gic/ctsnare/releases)

ctsnare watches Certificate Transparency logs for scam sites while they are being set up. It scores every name on each new certificate, stores the ones that match a scam type, groups names issued together into campaigns, and shows it all in a terminal UI. It is one binary that reads the logs directly and needs no account or API key.

| | |
|---|---|
| [![Feed](docs/screenshots/feed.png)](docs/screenshots/feed.png) | [![Explorer](docs/screenshots/explorer.png)](docs/screenshots/explorer.png) |
| **Feed**: names scored as they are issued | **Explorer**: stored hits, filtered by scam type |
| [![Network](docs/screenshots/network.png)](docs/screenshots/network.png) | [![Campaigns](docs/screenshots/campaigns.png)](docs/screenshots/campaigns.png) |
| **Network**: sites that share an address | **Campaigns**: bursts of similar names |

A hit is a lead for a person to check: ctsnare does not verify the logs it reads, and a campaign can be coincidence. [SECURITY.md](SECURITY.md) lists every request ctsnare makes.

## Install

```bash
go install github.com/ul0gic/ctsnare/cmd/ctsnare@latest
```

Binaries for Linux, macOS and Windows are on the [Releases](https://github.com/ul0gic/ctsnare/releases) page.

## Quick start

```bash
ctsnare watch                      # TUI: Tab switches views, ? for help, q quits
ctsnare watch --headless           # no TUI, for servers
ctsnare watch --no-enrich          # read the logs only; never contact a hit
ctsnare query --severity HIGH --since 24h
```

By default `watch` reads Let's Encrypt and Google's logs and probes each new hit from your address (a DNS lookup and an HTTP `HEAD`). `--no-enrich` turns probing off. Hits go to `~/.local/share/ctsnare/ctsnare.db`.

## Hunt by scam type

| Profile | Finds |
|---|---|
| `account` | Fake sign-in and account-verification pages |
| `delivery` | Parcel and toll text scams |
| `drainer` | Wallet drainers and fake airdrops |
| `investment` | Fake trading platforms and fund recovery |
| `government` | Tax refund and fine lures |
| `casino` | Gambling scams and casino mirrors |
| `ai` | Fake AI apps and free-credit scams |
| `all` | Everything above (default) |

```bash
ctsnare watch --profile casino
```

In the TUI's Explorer, `1` to `9` or the arrow keys pick a scam type. To watch your own brand, add a [custom profile](docs/hunting.md#watch-your-own-brand).

## Docs

- [Hunting](docs/hunting.md): watch, profiles, your own brand, query, score
- [Campaigns and links](docs/campaigns.md): names issued together and shared infrastructure
- [Probing, pages and kits](docs/pages-and-kits.md) and [Infrastructure](docs/infrastructure.md)
- [Alerts, reports and export](docs/alerts-and-export.md)
- [Terminal UI](docs/tui.md), [Scoring](docs/scoring.md), [Configuration](docs/configuration.md)
- [Every command](docs/README.md#every-command)

## Development

```bash
make check    # build, vet, lint
```

Changes reach `main` through a pull request. A merge that changes `VERSION` tags and publishes that release.

## License

MIT. See [LICENSE](LICENSE).
