# Tests

End-to-end cases that run the real `ctsnare` binary against fake services inside a sealed network sandbox. There are no unit tests.

## Run

```sh
go build -o ./ctsnare ./cmd/ctsnare
tests/run.sh                 # every case, one PASS or FAIL line each, exit 1 if any failed
tests/cases/ingest.sh        # one case; its output is its report
CTSNARE=/path/to/ctsnare tests/run.sh
```

Needs `unshare` (user and network namespaces), Go, `jq` and `sqlite3`. Each case runs in its own namespace on loopback and one invented public address, so nothing leaves the machine and nothing touches your own database or config. Scratch files go under `~/.cache/ctsnare-tests` (`CASE_TMPDIR` changes it); `CASE_KEEP=1` keeps a case's folder.

## Cases

| Case | What it checks |
|---|---|
| `ingest.sh` | `watch` starts at the head of a static log, stores matching entries soon after they are logged, resumes a partial tile, and reads from a trickle. |
| `lying-log.sh` | A false tree size or a tile that does not frame stores no position and the log is read once honest; oversize tiles, checkpoints and certificates are refused or skipped; a redirect is not followed. |
| `stop-restart.sh` | Stopping `watch` at random moments and starting it again loses no entry and stores none twice. |
| `webhook-retry.sh` | One signed POST per hit; failures counted in fixed classes with no URL or secret printed; a hanging receiver never slows ingestion; a hit flood never crowds out a campaign event; plain http to a non-loopback host is refused. |
| `hostile-text.sh` | Names that are not hostnames are refused, and hostile text from certificates, pages and log names reaches every output inert, defanged and formula-safe. |
| `skip-boundary.sh` | Skip rules and domain boundaries decide which names are hits and which are skipped. |
| `kit-page.sh` | With `--pages` and `--cloak-check`: a hit's page is saved, a kit rule labels only the matching page, a browser-gated site is reported cloaked, and two hits serving one kit are linked by a shared fact. |

## Layout

- `rig/rig.sh` runs a command in the sandbox; `rig/lib.sh` holds what every case shares.
- `rig/rigd` is the fake CT log, webhook receiver, website and page server (Go).
- `rig/gentlog` builds fake CT logs, including malformed ones (Go).
