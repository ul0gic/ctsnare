# ctsnare docs

| Page | Covers |
|---|---|
| [Hunting](hunting.md) | `watch`, scam-type profiles, your own brand, `query`, `score`, `rescore` |
| [Campaigns and links](campaigns.md) | `campaigns`, `links`, naming patterns, first-seen |
| [Probing, pages and kits](pages-and-kits.md) | probes, saved pages, kit rules, cloak check |
| [Infrastructure](infrastructure.md) | network table, bad neighbourhoods |
| [Alerts, reports and export](alerts-and-export.md) | alerts and sinks, `report`, `intel` |
| [Terminal UI](tui.md) | views and keys |
| [Scoring](scoring.md) | how a name earns its score |
| [Configuration](configuration.md) | the config file, logs, profiles, TLD tiers, skip list |

## Every command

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
