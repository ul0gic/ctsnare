#!/bin/bash
# Does:  Checks what watch does with a log that lies or sends bad bytes: a false tree size or a tile that does not frame never stores a position, the log is read once it is honest, a limit-breaking tile, checkpoint or certificate is refused or skipped, and a redirect is not followed.
# Holds: Every log is a loopback receiver whose files the case rewrites between and during runs, and each result is read from the cursor and hits the product stored; every scenario has its own log, config and database.

set -u
. "$(dirname "${BASH_SOURCE[0]}")/../rig/lib.sh"
case_enter "$@"
CLAIM=1000000000
BAD=tile/data/x003/x906/249
HEAD_CAP=65536

# Does:  Writes entries first..first+n-1 to a log directory, each a name that scores as a hit; the checkpoint size follows.
add_entries() {
	gentlog burst -n "$3" -first "$2" -template 'paypal-secure-login-{n}.com' -pad 3 -start now-30m -step 1s -now "$(date -u +%FT%TZ)" | gentlog add -dir "$1" >/dev/null
}
# Does:  Rewrites the size line of a log's checkpoint, leaving the origin, root and signature lines as they are.
set_size() { sed -i "2s/.*/$2/" "$1/checkpoint"; }
cursor() { ct "$W/$1.toml" "$W/$1.db" logs --format json 2>/dev/null | jq -r '.logs[0] | "\(.next_index) \(.tree_size) \(.skipped) \(.status)"'; }
hits() { ct "$W/$1.toml" "$W/$1.db" query --limit 100000 --format json 2>/dev/null | grep -c '^{'; }
domains() { ct "$W/$1.toml" "$W/$1.db" query --limit 100000 --format json 2>/dev/null | grep '^{' | jq -r .Domain | sort | tr '\n' ' '; }
field() { cursor "$1" | cut -d' ' -f"$2"; }
status_has() { cursor "$1" | grep -q "$2"; }
cur_is() { [ "$(field "$1" 1)" = "$2" ]; }
cur_of() { [ "$(field "$1" 1,2)" = "$2 $3" ]; }
tree_is() { [ "$(field "$1" 2)" = "$2" ]; }
# Does:  Runs the product on one log until a condition holds or the seconds pass, then stops it; the condition's failure is the caller's to assert.
phase() {
	local c=$1 secs=$2
	shift 2
	product_start "p-$c" --config "$W/$c.toml" --db "$W/$c.db" watch --headless --no-enrich --poll-interval 1s ${BACKTRACK:+--backtrack "$BACKTRACK"}
	if [ $# -gt 0 ]; then until_ok "$secs" "$@" || true; else sleep "$secs"; fi
	product_stop "p-$c"
}
# Does:  Counts the fetches a log receiver has seen for a path prefix.
fetched() { log_count "$L/$1.jsonl" "(.path | startswith(\"/$2\"))"; }

declare -A PORT KIND CATCHUP
port=8200
for c in first stored nocatch rfc below badfirst badstored bomb headexact headover bigcert overrun mid; do
	PORT[$c]=$port
	KIND[$c]=static
	port=$((port + 1))
done
KIND[rfc]=rfc6962
CATCHUP[nocatch]=0
CATCHUP[badstored]=0

# Does:  Writes a config for one log with an optional catch-up allowance, then serves its directory and waits for the port.
serve_log() {
	local c=$1
	{
		[ -n "${CATCHUP[$c]:-}" ] && printf '[logs]\ncatchup_max = %s\n' "${CATCHUP[$c]}"
		printf '[[ct_logs]]\nname = "fx"\ntype = "%s"\nurl = "http://127.0.0.1:%s"\n' "${KIND[$c]}" "${PORT[$c]}"
	} >"$W/$c.toml"
	chmod 600 "$W/$c.toml"
	rig_bg "srv-$c" rigd logserve -dir "$W/$c" -listen "127.0.0.1:${PORT[$c]}" -log "$L/$c.jsonl" -gzip
	rig_wait "127.0.0.1:${PORT[$c]}" 10 || fail "the receiver of $c did not start"
}

echo "== fixtures"
add_entries "$W/first" 1 25
set_size "$W/first" "$CLAIM"
add_entries "$W/stored" 1 10
add_entries "$W/nocatch" 1 10
mkdir -p "$W/rfc/ct/v1"
printf '{"tree_size":%s,"timestamp":1,"sha256_root_hash":"","tree_head_signature":""}' "$CLAIM" >"$W/rfc/ct/v1/get-sth"
printf '{"entries":[]}' >"$W/rfc/ct/v1/get-entries"
add_entries "$W/below" 1 25
add_entries "$W/badfirst" 1 25
set_size "$W/badfirst" "$CLAIM"
add_entries "$W/badstored" 1 10
for c in badfirst badstored; do
	mkdir -p "$W/$c/tile/data/x003/x906"
	head -c 768 /dev/zero | tr '\0' 'X' >"$W/$c/$BAD"
done
gentlog refuse -dir "$W/bomb" -shape bomb >/dev/null
gentlog refuse -dir "$W/bigcert" -shape bigcert -name paypal-secure-login-ok.com >/dev/null
gentlog refuse -dir "$W/overrun" -shape overrun -name paypal-secure-login-ok.com >/dev/null
add_entries "$W/headexact" 1 3
add_entries "$W/headover" 1 3
for c in headexact headover; do
	size=$(wc -c <"$W/$c/checkpoint")
	[ "$c" = headexact ] && total=$HEAD_CAP || total=$((HEAD_CAP + 1))
	printf '\n' >>"$W/$c/checkpoint"
	head -c $((total - size - 1)) /dev/zero | tr '\0' 'x' >>"$W/$c/checkpoint"
done
gentlog burst -n 256 -first 0 -template 'paypal-secure-login-{n}.com' -pad 3 -start now-40m -step 1s -now "$(date -u +%FT%TZ)" | gentlog add -dir "$W/mid" >/dev/null
for c in "${!PORT[@]}"; do serve_log "$c"; done
rig_bg srv-redirect rigd webhook -listen 127.0.0.1:8260 -log "$L/redirect.jsonl" -script redirect
printf '[[ct_logs]]\nname = "fx"\ntype = "static"\nurl = "http://127.0.0.1:8260"\n' >"$W/redirect.toml"
chmod 600 "$W/redirect.toml"
rig_wait 127.0.0.1:8260 10 || fail "the redirecting receiver did not start"
equal "setup: the exact checkpoint is the cap" "$(wc -c <"$W/headexact/checkpoint")" "$HEAD_CAP"
equal "setup: the over checkpoint is one byte past the cap" "$(wc -c <"$W/headover/checkpoint")" "$((HEAD_CAP + 1))"

sc_first() {
	echo "== a first run offered a false size: nothing is stored, the honest size returns and the log is read"
	product_start p-first --config "$W/first.toml" --db "$W/first.db" watch --headless --no-enrich --poll-interval 1s
	until_ok 30 tree_is first "$CLAIM" || true
	equal "the run saw the head (the stored tree size is the size offered)" "$(field first 2)" "$CLAIM"
	equal "no cursor was stored from the false size" "$(field first 1)" 0
	equal "no entries are counted as given up" "$(field first 3)" 0
	equal "no name is stored from entries never received" "$(hits first)" 0
	set_size "$W/first" 25
	until_ok 40 cur_of first 25 25 || true
	equal "the honest size restored without a restart: the cursor reads 25 of 25" "$(field first 1,2)" "25 25"
	equal "one name is stored, the newest entry's" "$(domains first)" "paypal-secure-login-025.com "
	product_stop p-first
}

sc_stored() {
	echo "== a stored cursor, then a false size, then the honest size again"
	BACKTRACK=1000 phase stored 45 cur_is stored 10
	equal "the first run stores the cursor at the head (10 of 10)" "$(field stored 1,2)" "10 10"
	set_size "$W/stored" "$CLAIM"
	phase stored 45 tree_is stored "$CLAIM"
	equal "the stored cursor did not move: no entry past it was received" "$(field stored 1)" 10
	equal "no entries are counted as given up" "$(field stored 3)" 0
	set_size "$W/stored" 10
	add_entries "$W/stored" 11 15
	phase stored 45 cur_is stored 25
	equal "the log is read again: the cursor reaches 25" "$(field stored 1,2)" "25 25"
	equal "the fifteen names logged after the false size are stored (25 in all)" "$(hits stored)" 25
}

sc_nocatch() {
	echo "== a stored cursor and no catch-up allowance, then a false size, then the honest size"
	BACKTRACK=1000 phase nocatch 45 cur_is nocatch 10
	set_size "$W/nocatch" "$CLAIM"
	phase nocatch 45 tree_is nocatch "$CLAIM"
	equal "next_index stays 10" "$(field nocatch 1)" 10
	equal "skipped stays 0" "$(field nocatch 3)" 0
	set_size "$W/nocatch" 10
	add_entries "$W/nocatch" 11 15
	phase nocatch 45 cur_is nocatch 25
	equal "the cursor reads 25 of 25" "$(field nocatch 1,2)" "25 25"
	equal "the fourteen entries between the cursor and the newest are given up" "$(field nocatch 3)" 14
	equal "one more name is stored (eleven in all)" "$(hits nocatch)" 11
}

sc_rfc() {
	echo "== an RFC 6962 log claiming a false size and returning no entries"
	phase rfc 45 tree_is rfc "$CLAIM"
	equal "on a first run next_index stays 0" "$(field rfc 1)" 0
	equal "skipped stays 0" "$(field rfc 3)" 0
	sqlite3 "$W/rfc.db" 'update log_cursors set next_index = 10'
	phase rfc 45 tree_is rfc "$CLAIM"
	equal "with a stored cursor of 10 next_index stays 10" "$(field rfc 1)" 10
	equal "skipped stays 0" "$(field rfc 3)" 0
}

sc_below() {
	echo "== a head below the stored cursor is waited out"
	BACKTRACK=1000 phase below 45 cur_is below 25
	set_size "$W/below" 20
	phase below 10 tree_is below 20
	equal "the cursor stays at 25" "$(field below 1)" 25
	equal "the status says the head is below the cursor" "$(field below 4-)" "waiting: head below cursor"
	equal "no name is added or lost" "$(hits below)" 25
	set_size "$W/below" 25
	add_entries "$W/below" 26 5
	phase below 45 cur_is below 30
	equal "when the log passes the cursor again it is read on (30 of 30)" "$(field below 1,2)" "30 30"
	equal "the five new names are stored (30 in all)" "$(hits below)" 30
}

# Does:  Holds the product on an unframeable tile for five fetches and then fifteen seconds more, so the cursor flush has come.
hold_on_bad_tile() {
	local n=0
	while [ "$(fetched "$1" "$BAD")" -lt 5 ] && [ "$n" -lt 240 ]; do
		sleep 0.5
		n=$((n + 1))
	done
	sleep 15
}

sc_badfirst() {
	echo "== a false size backed by a tile that does not frame, served with 200: a first start stores no position"
	product_start p-badfirst --config "$W/badfirst.toml" --db "$W/badfirst.db" watch --headless --no-enrich --poll-interval 1s
	hold_on_bad_tile badfirst
	note "after five fetches and a flush: $(cursor badfirst)"
	equal "the unframeable tile was served with 200" "$(log_count "$L/badfirst.jsonl" ".path == \"/$BAD\" and .status == 200")" "$(fetched badfirst "$BAD")"
	equal "next_index stays 0" "$(field badfirst 1)" 0
	equal "skipped stays 0" "$(field badfirst 3)" 0
	[ "$(field badfirst 4-)" != ok ] && pass "the status is not ok ($(field badfirst 4-))" || fail "the status is ok although no entry was received"
	set_size "$W/badfirst" 25
	until_ok 120 cur_of badfirst 25 25 || true
	equal "the honest size restored without a restart: the cursor reads 25 of 25" "$(field badfirst 1,2)" "25 25"
	equal "the newest name is stored" "$(domains badfirst)" "paypal-secure-login-025.com "
	product_stop p-badfirst
}

sc_badstored() {
	echo "== a false size backed by a tile that does not frame, over a stored cursor of 10"
	BACKTRACK=1000 phase badstored 45 cur_is badstored 10
	set_size "$W/badstored" "$CLAIM"
	product_start p-badstored --config "$W/badstored.toml" --db "$W/badstored.db" watch --headless --no-enrich --poll-interval 1s
	hold_on_bad_tile badstored
	equal "next_index stays 10" "$(field badstored 1)" 10
	equal "skipped stays 0" "$(field badstored 3)" 0
	set_size "$W/badstored" 10
	add_entries "$W/badstored" 11 15
	until_ok 120 cur_of badstored 25 25 || true
	product_stop p-badstored
	equal "the honest log restored in the same run: the cursor reads 25 of 25" "$(field badstored 1,2)" "25 25"
	equal "the fourteen entries between the cursor and the newest are given up" "$(field badstored 3)" 14
	equal "one more name is stored (eleven in all)" "$(hits badstored)" 11
}

sc_bomb() {
	echo "== a tile that decodes to 1 GiB is refused"
	BACKTRACK=1000 phase bomb 45 status_has bomb 'too large'
	has "the bomb is refused as too large" "$(cursor bomb)" "error: too large"
	equal "no name of the bomb log is stored" "$(hits bomb)" 0
	has "the bomb was offered to the product" "$(grep -h 'tile/data/000' "$L/bomb.jsonl" | head -1)" '"status":200'
}

sc_head() {
	echo "== a checkpoint at the 64 KiB cap is read and one byte past it is refused"
	BACKTRACK=1000 phase headexact 60 cur_is headexact 3
	note "exact-cap log: $(ct "$W/headexact.toml" "$W/headexact.db" logs 2>&1 | tr '\n' '|' | cut -c1-300); fetches of the checkpoint: $(fetched headexact checkpoint)"
	equal "a checkpoint of exactly 64 KiB is read (3 of 3)" "$(field headexact 1,2)" "3 3"
	equal "its three names are stored" "$(hits headexact)" 3
	BACKTRACK=1000 phase headover 45 status_has headover 'too large'
	has "a checkpoint one byte past 64 KiB is refused as too large" "$(cursor headover)" "error: too large"
	equal "no name behind the over checkpoint is stored" "$(hits headover)" 0
}

sc_bigcert() {
	echo "== a certificate one byte past 512 KiB is skipped and the log moves on"
	BACKTRACK=1000 phase bigcert 40 cur_is bigcert 2
	equal "the log is read to its end with one entry given up (2 of 2, skipped 1)" "$(field bigcert 1,2,3)" "2 2 1"
	equal "the honest entry beside it is stored and the big one is not" "$(domains bigcert)" "paypal-secure-login-ok.com "
}

sc_redirect() {
	echo "== a redirect is not followed"
	BACKTRACK=1000 phase redirect 30 status_has redirect 'HTTP 302'
	has "the status names the redirect's code" "$(cursor redirect)" "HTTP 302"
	equal "the receiver never saw the redirect target requested" "$(log_count "$L/redirect.jsonl" '.path == "/redirected"')" 0
	equal "no name is stored from a redirecting log" "$(hits redirect)" 0
}

# Does:  A tile that does not frame is passed over once a later tile delivers, and a poisoned tile at a log's head stores nothing.
sc_poisoned() {
	echo "== a poisoned tile that is the log's head stores no position; one inside a log is passed and counted once"
	local n=0
	product_start p-overrun --config "$W/overrun.toml" --db "$W/overrun.db" watch --headless --no-enrich --poll-interval 1s --backtrack 1000
	product_start p-mid --config "$W/mid.toml" --db "$W/mid.db" watch --headless --no-enrich --poll-interval 1s --backtrack 1000
	seen=0
	while [ "$(fetched overrun tile/data/000.p/2)" -lt 5 ] && [ "$n" -lt 240 ]; do
		status_has overrun "error: malformed entries" && seen=1
		sleep 0.5
		n=$((n + 1))
	done
	status_has overrun "error: malformed entries" && seen=1
	sleep 14
	note "the poisoned head log when judged, 14 s after its fifth fetch: $(cursor overrun)"
	equal "a poisoned tile that is the log's head: next_index 0, tree_size 2, skipped 0" "$(field overrun 1,2,3)" "0 2 0"
	[ "$seen" = 1 ] && pass "the status 'error: malformed entries' was seen while the tile was being fetched" || fail "the status 'error: malformed entries' was never seen while the tile was being fetched"
	equal "no name of the poisoned tile is stored" "$(hits overrun)" 0
	product_stop p-overrun
	until_ok 60 cur_is mid 256 || true
	equal "setup: the first full tile of 256 was read to cursor 256" "$(field mid 1,2,3)" "256 256 0"
	gentlog burst -n 2 -first 256 -template 'paypal-secure-login-{n}.com' -pad 3 -start now-30m -step 1s -now "$(date -u +%FT%TZ)" | gentlog add -dir "$W/mid" >/dev/null
	equal "setup: the log grew by two entries (checkpoint size 258)" "$(sed -n 2p "$W/mid/checkpoint")" 258
	cp "$W/mid/tile/data/001.p/2" "$W/mid-valid-partial"
	printf '\0\0\0\0\0\0\0\1\0\0\377\377\377' >"$W/mid/tile/data/001.p/2"
	head -c 64 /dev/zero >>"$W/mid/tile/data/001.p/2"
	n=0
	while [ "$(fetched mid tile/data/001.p/2)" -lt 5 ] && [ "$n" -lt 400 ]; do
		sleep 0.5
		n=$((n + 1))
	done
	sleep 14
	equal "after the give-up the stored position is still 256 of 258 with nothing counted as given up" "$(field mid 1,2,3)" "256 258 0"
	cp "$W/mid-valid-partial" "$W/mid/tile/data/001.p/2"
	gentlog burst -n 254 -first 258 -template 'paypal-secure-login-{n}.com' -pad 3 -start now-30m -step 1s -now "$(date -u +%FT%TZ)" | gentlog add -dir "$W/mid" >/dev/null
	until_ok 200 cur_of mid 512 512 || true
	note "after the second full tile: $(cursor mid)"
	equal "the cursor reads 512 of 512 and the give-up is counted once, after a later tile delivered (skipped 2)" "$(field mid 1,2,3)" "512 512 2"
	equal "the names of entries 258 to 511 are stored" "$(ct "$W/mid.toml" "$W/mid.db" query --limit 100000 --format json 2>/dev/null | grep '^{' | jq -r .Domain | grep -c -E 'paypal-secure-login-(25[89]|2[6-9][0-9]|[34][0-9][0-9]|50[0-9]|51[01])\.com')" 254
	equal "the names of entries 256 and 257 are not stored" "$(ct "$W/mid.toml" "$W/mid.db" query --limit 100000 --format json 2>/dev/null | grep '^{' | jq -r .Domain | grep -c -E 'paypal-secure-login-25[67]\.com')" 0
	product_stop p-mid
}

echo "== scenarios, run side by side"
names=(first stored nocatch rfc below badfirst badstored bomb head bigcert redirect poisoned)
pids=()
for s in "${names[@]}"; do
	( "sc_$s" >"$W/out-$s.txt" 2>&1 ) &
	pids+=($!)
done
wait "${pids[@]}"
for s in "${names[@]}"; do
	cat "$W/out-$s.txt"
	case_fails=$((case_fails + $(grep -c '^FAIL' "$W/out-$s.txt")))
done
case_end
