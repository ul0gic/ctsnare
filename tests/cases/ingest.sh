#!/bin/bash
# Does:  Checks that watch reads a static log: certificate and precertificate names become hits with their issuer and notBefore, a name that is not a hostname is never stored, a log gaining entries is followed, and a restart resumes where it stopped.
# Holds: Expected rows come from the fixture's own inputs, never from the product; the product runs on loopback with its own config, database and folders inside the rig.

set -u
. "$(dirname "${BASH_SOURCE[0]}")/../rig/lib.sh"
case_enter "$@"
bin=$BIN
w=$W/w
log=$w/log
db=$w/hits.db
access=$L/access.jsonl
addr=127.0.0.1:8080
mkdir -p "$w"
now() { date +%s.%N; }
elapsed() { awk -v a="$1" -v b="$2" 'BEGIN { printf "%.1f", b - a }'; }
q() { sqlite3 -readonly -separator ' ' "$db" "$1" 2>/dev/null; }

spec() {
	printf '{"type":"%s","cn":"%s","sans":["%s"],"issuer_org":"Fixture CA","issuer_cn":"%s","not_before":"%s","logged":"now"}\n' "$1" "$2" "$2" "$3" "$4"
}

# Does:  Appends the specs on stdin to the fixture log.
append() {
	gentlog add -dir "$log" >/dev/null || { echo "gentlog add failed"; exit 1; }
}

hit_count() { q "select count(*) from hits"; }
has_hits() { [ "$(hit_count)" = "$1" ]; }
cursor_at() { [ "$(q "select next_index || ' ' || status from log_cursors")" = "$1 ok" ]; }

wait_until() {
	limit=$(($(date +%s) + $1))
	shift
	while ! "$@"; do
		[ "$(date +%s)" -lt "$limit" ] || return 1
		sleep 0.5
	done
}

start_watch() {
	rig_bg watch "$bin" --config "$w/config.toml" --db "$db" watch --headless --no-enrich "$@"
	watch_pid=$(cat "$L/watch.pid")
}

stop_watch() {
	kill -TERM "$watch_pid" 2>/dev/null
	wait_until 15 sh -c "! kill -0 $watch_pid 2>/dev/null" && { wait "$watch_pid" 2>/dev/null; echo "watch exit $?"; } || { kill -KILL "$watch_pid"; return 1; }
}

printf 'poll_interval = "1s"\n[[ct_logs]]\nurl = "http://%s"\nname = "Fixture static"\ntype = "static"\n' "$addr" >"$w/config.toml"
chmod 600 "$w/config.toml"

echo "== fixture: 300 filler entries, one full tile and a partial"
gentlog burst -n 300 -template 'filler-{n}.test' -pad 3 -start 2026-12-15T09:00:00Z -step 1s | append
rig_bg logserve rigd logserve -dir "$log" -listen "$addr" -log "$access"
rig_wait "$addr" || { echo "logserve did not start"; exit 1; }

echo "== first run on a log already holding 300 entries, no --backtrack"
start_watch
wait_until 30 cursor_at 300 && pass "the cursor starts at the head of the log (next_index 300, status ok), nothing of the 300 earlier entries stored" || fail "cursor at 300: $(q 'select next_index, status from log_cursors')"
[ "$(hit_count)" = 0 ] || fail "hits stored before any matching entry: $(hit_count)"

echo "== four entries appended: an x509, a precertificate, a name that is not a hostname, a name no signal matches"
{
	spec x509 paypal-login-verify01.top "Fixture CA R1" 2026-12-15T10:01:00Z
	spec precert paypal-login-verify02.top "Fixture CA R2" 2026-12-15T10:02:00Z
	spec x509 "paypal login verify.top" "Fixture CA R1" 2026-12-15T10:03:00Z
	spec x509 plain-words.test "Fixture CA R1" 2026-12-15T10:04:00Z
} | append
t0=$(now)
wait_until 120 has_hits 2 && ok=1 || ok=0
t1=$(now)
lat=$(elapsed "$t0" "$t1")
[ "$ok" = 1 ] && pass "both matching entries stored ${lat} s after they were logged (target 70 s, accepted 120 s)" || fail "matching entries not stored within 120 s: $(hit_count) hits"
wait_until 30 cursor_at 304 && pass "the cursor reaches 304, every appended entry read" || fail "cursor: $(q 'select next_index, status from log_cursors')"
want="paypal-login-verify01.top Fixture CA R1 2026-12-15T10:01:00Z
paypal-login-verify02.top Fixture CA R2 2026-12-15T10:02:00Z"
got=$(q "select domain, issuer_cn, strftime('%Y-%m-%dT%H:%M:%SZ', cert_not_before) from hits order by domain")
[ "$got" = "$want" ] && pass "exactly the x509 and the precertificate name are stored, each with its issuer CN and notBefore" || { fail "stored rows differ"; echo "   want: $want"; echo "   got:  $got"; }
[ "$(q "select count(*) from hits where domain like '%login verify%' or domain like '% %' or san_domains like '%login verify%'")" = 0 ] && pass "the name that is not a hostname is in no stored column" || fail "the non-hostname was stored"

echo "== trickle: one entry every 15 s, each must be stored within 120 s of being logged"
declare -A sent seen
names=(paypal-login-verify03.top paypal-login-verify04.top paypal-login-verify05.top)
nb=(2026-12-15T10:05:00Z 2026-12-15T10:06:00Z 2026-12-15T10:07:00Z)
observe() {
	for n in "${names[@]}"; do
		[ -n "${sent[$n]:-}" ] && [ -z "${seen[$n]:-}" ] && [ "$(q "select count(*) from hits where domain = '$n'")" = 1 ] && seen[$n]=$(now)
	done
}
all_seen() {
	for n in "${names[@]}"; do [ -n "${seen[$n]:-}" ] || return 1; done
}
for i in 0 1 2; do
	spec x509 "${names[$i]}" "Fixture CA R1" "${nb[$i]}" | append
	sent[${names[$i]}]=$(now)
	[ "$i" = 2 ] && break
	next=$(($(date +%s) + 15))
	while [ "$(date +%s)" -lt "$next" ]; do
		observe
		sleep 0.5
	done
done
limit=$(($(date +%s) + 120))
while [ "$(date +%s)" -lt "$limit" ] && ! all_seen; do
	observe
	sleep 0.5
done
for n in "${names[@]}"; do
	if [ -n "${seen[$n]:-}" ]; then
		lat=$(elapsed "${sent[$n]}" "${seen[$n]}")
		if [ "$(awk -v l="$lat" 'BEGIN { print (l <= 120) }')" = 1 ]; then pass "$n stored ${lat} s after it was logged"; else fail "$n stored ${lat} s after it was logged, over 120 s"; fi
	else
		fail "$n not stored within 120 s of being logged"
	fi
done

echo "== restart: stop, append two entries while stopped, start again with no --backtrack"
size=$(gentlog info -dir "$log" | jq -r .size)
wait_until 30 cursor_at "$size" && pass "before the stop the cursor holds $size, the size of the log" || fail "cursor before stop: $(q 'select next_index, status from log_cursors') want $size"
stop_watch && pass "watch stops on SIGTERM" || fail "watch did not stop on SIGTERM within 15 s"
{
	spec x509 paypal-login-verify06.top "Fixture CA R1" 2026-12-15T10:08:00Z
	spec precert paypal-login-verify07.top "Fixture CA R2" 2026-12-15T10:09:00Z
} | append
lines=$(wc -l <"$access")
start_watch
t0=$(now)
wait_until 120 has_hits 7 && ok=1 || ok=0
t1=$(now)
lat=$(elapsed "$t0" "$t1")
[ "$ok" = 1 ] && pass "both entries logged while stopped are stored ${lat} s after the restart" || fail "entries logged while stopped not stored within 120 s: $(hit_count) hits"
wait_until 30 cursor_at "$((size + 2))" && pass "the cursor reaches $((size + 2)) after the restart" || fail "cursor after restart: $(q 'select next_index, status from log_cursors') want $((size + 2))"
want="paypal-login-verify01.top
paypal-login-verify02.top
paypal-login-verify03.top
paypal-login-verify04.top
paypal-login-verify05.top
paypal-login-verify06.top
paypal-login-verify07.top"
[ "$(q "select domain from hits order by domain")" = "$want" ] && pass "the stored names are the seven matching ones, each once" || fail "stored names: $(q 'select domain from hits order by domain' | tr '\n' ' ')"
first=$(tail -n +$((lines + 1)) "$access" | jq -r 'select(.path | startswith("/tile/data/")) | .path' | head -1)
data0=$(tail -n +$((lines + 1)) "$access" | jq -r 'select(.path | startswith("/tile/data/000")) | .path' | head -1)
note "first data tile requested after the restart: ${first:-none}"
[ -n "$first" ] && [ "${first#/tile/data/001}" != "$first" ] && [ -z "$data0" ] && pass "after the restart the first data tile requested is the one holding the stored position, tile 000 is never asked for again" || fail "the restart did not resume at the stored position"
stop_watch || fail "watch did not stop at the end"

echo "== stderr of the runs"
head -20 "$L/watch.err"
case_end
