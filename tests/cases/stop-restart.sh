#!/bin/bash
# Does:  Checks that watch loses no alert count when it is stopped at any moment: it is stopped by SIGTERM shortly after each start and started again until a log of full tiles is read, and the sent, failed and dropped counts of every exit line add up to the hits stored.
# Holds: Every hit stored in a run is offered to the one webhook sink exactly once across all runs, so the sum of the three counts equals the stored hits; a stop before watch listens for it ends the process by the signal and changes nothing stored.

set -u
. "$(dirname "${BASH_SOURCE[0]}")/../rig/lib.sh"
case_enter "$@"
bin=$BIN
w=$W/w
log=$w/log
db=$w/hits.db
TILES=${TILES:-14}
TOTAL=$((TILES * 256))
mkdir -p "$w"
q() { sqlite3 -readonly -separator ' ' "$db" "$1" 2>/dev/null; }

echo "== fixture: $TOTAL entries ($TILES full tiles), every name scores"
gentlog burst -n "$TOTAL" -template 'paypal-secure-login-{n}.com' -pad 5 -start now-4h -step 1s | gentlog add -dir "$log" >/dev/null || { echo "gentlog failed"; exit 1; }
rig_bg logserve rigd logserve -dir "$log" -listen 127.0.0.1:8080 -log "$L/access.jsonl"
rig_bg hook rigd webhook -listen 127.0.0.1:8082 -log "$w/hook.jsonl"
rig_wait 127.0.0.1:8080 10 && rig_wait 127.0.0.1:8082 10 || { echo "receivers did not start"; exit 1; }
printf '[alerts]\nmin_severity = "LOW"\nevents = ["hit_new"]\n[[alerts.webhook]]\nname = "rec"\nurl = "http://127.0.0.1:8082/hook"\n[[ct_logs]]\nname = "fx"\ntype = "static"\nurl = "http://127.0.0.1:8080"\n' >"$w/config.toml"
chmod 600 "$w/config.toml"
echo "database folder filesystem: $(stat -f -c %T "$w") (a memory filesystem commits too fast to land a stop in the hand-over)"

cursor() { q "select next_index from log_cursors" | head -1; }
# Does:  Runs watch for the given seconds, stops it with SIGTERM, waits for it to end and returns its exit line counts as three numbers.
one_run() {
	extra=
	[ "${cursor_now:-0}" = 0 ] && extra="--backtrack $((TOTAL * 2))"
	# shellcheck disable=SC2086
	"$bin" --config "$w/config.toml" --db "$db" watch --headless --no-enrich --poll-interval 1s $extra >"$w/run.out" 2>"$w/run.err" &
	pid=$!
	sleep "$1"
	kill -TERM "$pid" 2>/dev/null
	n=0
	while kill -0 "$pid" 2>/dev/null && [ "$n" -lt 150 ]; do
		sleep 0.1
		n=$((n + 1))
	done
	if kill -0 "$pid" 2>/dev/null; then
		kill -KILL "$pid"
		echo "killed"
		return 0
	fi
	wait "$pid" 2>/dev/null
	rc=$?
	counts=$(sed -n 's/.*alerts: sent \([0-9]*\), failed \([0-9]*\), dropped \([0-9]*\).*/\1 \2 \3/p' "$w/run.err" | tail -1)
	if [ -n "$counts" ]; then echo "$counts"; else echo "noline $rc"; fi
}

echo "== runs: each stopped by SIGTERM 0.1 to 1.5 s after it starts, until the cursor reaches $TOTAL"
sum=0
stops=0
early=0
runs=0
cursor_now=0
while [ "$(cursor)" != "$TOTAL" ] && [ "$runs" -lt 300 ]; do
	secs=$(awk -v r="$RANDOM" 'BEGIN { printf "%.2f", 0.1 + (r % 1400) / 1000 }')
	hits_before=$(q "select count(*) from hits" 2>/dev/null)
	hits_before=${hits_before:-0}
	cursor_before=${cursor_now:-0}
	counts=$(one_run "$secs")
	runs=$((runs + 1))
	cursor_now=$(cursor)
	cursor_now=${cursor_now:-0}
	hits_after=$(q "select count(*) from hits" 2>/dev/null)
	hits_after=${hits_after:-0}
	set -- $counts
	if [ "$#" = 3 ]; then
		stops=$((stops + 1))
		sum=$((sum + $1 + $2 + $3))
		echo "run $runs stopped after $secs s: sent $1 failed $2 dropped $3, cursor $cursor_now, hits $hits_after"
	elif [ "$1" = noline ] && [ "$2" = 143 ]; then
		early=$((early + 1))
		echo "run $runs stopped after $secs s before watch listened for the stop: ended by the signal (143), no exit line, not counted among the stops"
		[ "$hits_after" = "$hits_before" ] && [ "$cursor_now" = "$cursor_before" ] || fail "run $runs ended by the signal with no exit line but stored or moved something (hits $hits_before to $hits_after, cursor $cursor_before to $cursor_now)"
	else
		fail "run $runs stopped after $secs s printed no exit line and did not end by the signal (status ${2:-$counts})"
	fi
done
hits=$(q "select count(*) from hits")
echo "early stops before watch listened: $early"
echo "stops: $stops, sum of sent, failed and dropped: $sum, stored hits: $hits, cursor: $(cursor)"
[ "$stops" -ge 10 ] && pass "the log took $stops stops to read (at least ten)" || fail "only $stops stops: the log was read too fast to land ten stops in it"
[ "$(cursor)" = "$TOTAL" ] && pass "the cursor reached $TOTAL" || fail "the cursor stopped at $(cursor)"
[ "$hits" = "$TOTAL" ] && pass "every entry's name is stored ($hits)" || fail "stored hits $hits, wanted $TOTAL"
[ "$sum" = "$hits" ] && pass "sent + failed + dropped over all runs equals the stored hits ($sum)" || fail "sent + failed + dropped over all runs is $sum, stored hits are $hits"
case_end
