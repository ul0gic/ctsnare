# Alerts, reports and export

Send new hits somewhere, write a report, and export intel for other tools.

## Alerts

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

## `[alerts]`

| Key | Default | What it changes |
|---|---|---|
| `min_severity` | `"HIGH"` | Lowest severity that sends `hit_new`: `"HIGH"`, `"MED"` or `"LOW"` |
| `events` | all four | Which of `hit_new`, `campaign_new`, `campaign_live`, `link_return` are sent |

## Alert sinks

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

## Reports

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

## Exporting intel

`ctsnare intel` writes the selected hits as a STIX 2.1 bundle (default) or, with `--format misp`, a MISP event, to stdout or `--output`. Select with `--since`, `--severity` or `--campaign`; a selection over `--limit` (10,000) is refused and nothing is written.

```bash
ctsnare intel --format stix --since 24h --output today.json
ctsnare intel --format misp --severity HIGH --org "Example CERT"
```

Each name carries a note with its heuristic score (not a verdict), its signals, where it was seen and what its probe found. Addresses are written only for names found live, and values seen in a page are note lines, not objects. The export holds observations, not indicators a recipient's system would block on.
