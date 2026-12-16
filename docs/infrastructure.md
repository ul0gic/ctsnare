# Infrastructure

Map hits to hosting networks and score bad neighbourhoods.

## Hosting networks and neighbourhoods

`ctsnare net update` downloads the iptoasn.com address-to-network table with one `GET` and installs it beside the database; `net update --file <path>` installs a copy you already have and makes no request. With a table installed, each probed hit gets the fact `asn:AS<n>`. Nothing updates the table but `net update`; `net status` reports it stale after 30 days, and `net lookup <address>` answers from it offline.

When a hit is probed and the newest 500 other hits carrying one of its `asn` or `ns` facts span at least 20 registrable domains scoring HIGH, and those are at least half of the registrable domains in that sample, the hit gains the held signal `bad-neighborhood` (`[neighborhood] points`, +2; `0` turns it off). It raises a name after it is probed, not at issuance, and counts registrable domains, so one site's many names count once. Tracker hits are never raised.

## `[neighborhood]`

| Key | Default | What it changes |
|---|---|---|
| `[neighborhood] points` | `2` | Points the `bad-neighborhood` signal adds; 0 to 5, `0` turns it off |
