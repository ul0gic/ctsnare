# The terminal UI

`ctsnare watch` opens four views, and `Tab` moves between them. The keys are the same in every view:

| Key | Does |
|---|---|
| `↑` / `↓` (or `k` / `j`) | Move the highlight |
| `Enter` | Open the highlighted row |
| `Esc` | Go back one step, to the row you left |
| `Tab` | Next view; from inside a drill-down, back to the top level |
| `?` | Every key, and what each view and marker means |
| `q` | Quit |

The panel title is a breadcrumb of how you got there, such as `Campaigns › campaign 20 (8 names, GoDaddy.com, .top) › www.example.top`, and the bottom line says where `Esc` leads.

**Feed** shows every certificate name that scored, as it is issued. `p` pauses it.

**Explorer** lists the stored hits. `[L]` marks a site that answered a probe, and `~word` a name that looks like the word without spelling it. `s` sorts, `f` filters, `/` searches, `b` bookmarks, `Space` selects, `d` deletes a hit, `D` deletes the selection, `C` clears the database and `r` reloads. With a filter on and nothing to go back to, `Esc` clears it. A type bar above the table lists every scam type with its hit count under the other filters; `1` to `9` pick an entry (`1` is all), and `↑` on the top row moves into the bar, where `←` / `→` (or `h` / `l`) step through the types and `↓` or `Enter` returns to the table. The line under the bar lists the active filters, and the `Type` column shows each hit's scam type.

**Detail** opens from any hit: its certificate, the signals behind its score, what a probe found, its campaign, and the other stored sites it is linked to. A link is listed only when another site shares the value; `Enter` on one lists those sites.

**Network** lists IP addresses that two or more stored sites resolve to, CDN edges excluded. `Enter` lists the sites on an address.

**Campaigns** lists bursts of similar names from one issuer, with the timeline of the highlighted campaign under the table. `Enter` lists a campaign's names. [Campaigns](campaigns.md#campaigns) explains the columns.
