#!/bin/bash
# Does:  Checks webhook delivery: one signed POST per hit, redirects not followed, bounded retries, failures counted in a fixed class with no URL or secret printed, a hanging receiver never slowing ingestion, a hit flood never crowding out a campaign event, and plain http to a non-loopback host refused at load.
# Holds: Every receiver is on loopback or the rig's one public address and every URL token and secret is a placeholder invented here, so a leak is a placeholder found in an output; pace is read from the hits stored, not from the product's own account.

set -u
. "$(dirname "${BASH_SOURCE[0]}")/../rig/lib.sh"
case_enter "$@"
mkdir -p "$W/log1"
b64() { printf '%s' "$1" | base64 -w0; }
# Does:  Lists the sinks as name:port:script:scheme; a script of none, or a port of 0, starts no receiver.
SINKS="ok:8082:200:http redirect:8083:redirect:http hang:8084:hang:http s500:8085:500:http reset:8086:reset:http tls:8443:200:https dns:0:none:https refused:8099:none:http"
SLACKPORT=8087

for i in 0 1; do printf '{"cn":"paypal-secure-login-w%02d.com","issuer_org":"Fixture CA","issuer_cn":"Fixture CA R1"}\n' "$i"; done | gentlog add -dir "$W/log1" -now "$(date -u +%FT%TZ)" >/dev/null
rig_bg logsrv rigd logserve -dir "$W/log1" -listen 127.0.0.1:8081 -log "$L/logsrv.jsonl"
rig_wait 127.0.0.1:8081 10

: >"$W/secrets"
{
	printf '[campaigns]\ndisabled = true\n[alerts]\nmin_severity = "LOW"\nevents = ["hit_new"]\n'
	for s in $SINKS; do
		IFS=: read -r sn port script scheme <<<"$s"
		secret="whsec_$(b64 "placeholder-secret-$sn-0123456789")"
		echo "$secret" >>"$W/secrets"
		if [ "$port" != 0 ]; then
			if [ "$scheme" = https ]; then
				rig_bg "r-$sn" rigd webhook -tls -listen "127.0.0.1:$port" -log "$L/r-$sn.jsonl"
			elif [ "$script" != none ]; then
				rig_bg "r-$sn" rigd webhook -listen "127.0.0.1:$port" -log "$L/r-$sn.jsonl" -script "$script"
			fi
			host=127.0.0.1:$port
		else
			host=sink-nodns.test
		fi
		printf '[[alerts.webhook]]\nname = "s-%s"\nurl = "%s://%s/hook/TOKEN-%s-PLACEHOLDER"\nsecret = "%s"\n' "$sn" "$scheme" "$host" "$sn" "$secret"
	done
	rig_bg r-slack rigd webhook -listen "127.0.0.1:$SLACKPORT" -log "$L/r-slack.jsonl"
	printf '[[alerts.webhook]]\nname = "s-slack"\nurl = "http://127.0.0.1:%s/services/T000/B000/TOKEN-slack-PLACEHOLDER"\nformat = "slack"\n' "$SLACKPORT"
	printf '[[ct_logs]]\nname = "fx"\ntype = "static"\nurl = "http://127.0.0.1:8081"\n'
} >"$W/c.toml"
chmod 600 "$W/c.toml"
for s in $SINKS; do
	IFS=: read -r sn port script scheme <<<"$s"
	[ "$port" = 0 ] || [ "$script" = none ] || rig_wait "127.0.0.1:$port" 10 || fail "setup: receiver $sn did not start"
done
equal "setup: nothing listens where the refusing sink points" "$(rigd dial 127.0.0.1:8099)" refused
rig_wait "127.0.0.1:$SLACKPORT" 10

stored() { ct "$W/c.toml" "$W/d.db" query --limit 100000 --format json 2>/dev/null | grep -c '^{'; }
stored_is_2() { [ "$(stored)" = 2 ]; }
posts() { log_count "$L/r-$1.jsonl" '.method == "POST"'; }

# Does:  Prints the posts of a receiver log whose webhook signature verifies under the secret over id.timestamp.body, and how many do not.
verify_posts() {
	local hexkey n=0 bad=0 id ts sig b want
	hexkey=$(printf '%s' "${2#whsec_}" | base64 -d | od -An -tx1 | tr -d ' \n')
	while IFS=$'\t' read -r id ts sig b; do
		n=$((n + 1))
		want=v1,$(printf '%s.%s.%s' "$id" "$ts" "$(printf '%s' "$b" | base64 -d)" | openssl dgst -sha256 -mac HMAC -macopt "hexkey:$hexkey" -binary | base64 -w0)
		[ "$sig" = "$want" ] || bad=$((bad + 1))
	done < <(jq -r '[.headers["webhook-id"], .headers["webhook-timestamp"], .headers["webhook-signature"], .body_b64] | @tsv' "$1")
	echo "$n $bad"
}

# Does:  Keeps ingestion going under a hanging receiver: the first hit is stored and being posted to, then eight more full tiles are appended in one step and all are stored.
pace_run() {
	echo "== a hanging receiver does not hold up ingestion: eight full tiles appended while it is being posted to are stored"
	mkdir -p "$W/log2"
	printf '%s\n' '{"cn":"paypal-secure-login-p00.com","issuer_org":"Fixture CA","issuer_cn":"Fixture CA R1"}' | gentlog add -dir "$W/log2" -now "$(date -u +%FT%TZ)" >/dev/null
	rig_bg logsrv2 rigd logserve -dir "$W/log2" -listen 127.0.0.1:8095 -log "$L/logsrv2.jsonl"
	rig_bg r-pace rigd webhook -listen 127.0.0.1:8094 -log "$L/r-pace.jsonl" -script hang
	rig_wait 127.0.0.1:8095 10
	rig_wait 127.0.0.1:8094 10
	printf '[campaigns]\ndisabled = true\n[alerts]\nmin_severity = "LOW"\nevents = ["hit_new"]\n[[alerts.webhook]]\nname = "s-hang"\nurl = "http://127.0.0.1:8094/hook/TOKEN-hang-PLACEHOLDER"\n[[ct_logs]]\nname = "fx"\ntype = "static"\nurl = "http://127.0.0.1:8095"\n' >"$W/pace.toml"
	chmod 600 "$W/pace.toml"
	local total=2304 t0 t1
	stored_pace() { ct "$W/pace.toml" "$W/pace.db" query --limit 100000 --format json 2>/dev/null | grep -c '^{'; }
	pace_is() { [ "$(stored_pace)" = "$1" ]; }
	posted() { [ "$(log_count "$L/r-pace.jsonl" '.method == "POST"')" -ge 1 ]; }
	product_start pace --config "$W/pace.toml" --db "$W/pace.db" watch --headless --no-enrich --poll-interval 1s --backtrack 1000
	until_ok 15 posted || true
	[ "$(log_count "$L/r-pace.jsonl" '.method == "POST"')" -ge 1 ] && pass "the hanging receiver is being posted to" || fail "the hanging receiver was never posted to, so nothing shows the poller is not waiting on it"
	equal "the first hit is stored" "$(stored_pace)" 1
	# Why: One hit plus 2303 more is 2304 entries, nine full tiles, appended in one step while the receiver holds its request.
	gentlog burst -n $((total - 1)) -first 1 -template 'paypal-secure-login-p{n}.com' -pad 4 -start now-40m -step 1s -now "$(date -u +%FT%TZ)" | gentlog add -dir "$W/log2" >/dev/null
	t0=$(date +%s%N)
	local tick=0 series="" mid=0
	while [ "$tick" -lt 20 ] && ! pace_is "$total"; do
		sleep 1
		tick=$((tick + 1))
		series="$series $(stored_pace)"
		[ "$tick" = 12 ] && mid=$(stored_pace)
	done
	# Why: A run that stored everything before the 12 s sample has its final count as the sample.
	[ "$tick" -lt 12 ] && mid=$(stored_pace)
	note "stored count each second after the append:$series"
	t1=$(date +%s%N)
	equal "the entries of the eight further full tiles are all stored" "$(stored_pace)" "$total"
	# Why: The receiver holds a request for 15 s, so a sender that made ingestion wait on it would have stored no more than the first tile at 12 s.
	[ "$mid" -ge 512 ] && pass "12 s after the append, with the receiver still holding its request, $mid names were stored" || fail "12 s after the append only $mid names were stored"
	note "the last name was stored $(((t1 - t0) / 1000000)) ms after the append"
	equal "the receiver answered no request in all that time" "$(log_count "$L/r-pace.jsonl" '.answer != "hang"')" 0
	product_stop pace
}

# Does:  Offers a full tile of 256 names to a sink that holds its first three requests and checks one campaign event still arrives.
flood_run() {
	echo "== a flood of hit events does not crowd out a campaign event"
	mkdir -p "$W/log3"
	gentlog burst -n 256 -template 'plain-bakery-{n}.org' -pad 3 -start now-40m -step 1s -now "$(date -u +%FT%TZ)" | gentlog add -dir "$W/log3" >/dev/null
	rig_bg logsrv3 rigd logserve -dir "$W/log3" -listen 127.0.0.1:8096 -log "$L/logsrv3.jsonl"
	# Why: The receiver holds its first three requests, the first event's three attempts, which end 55 s after it is first sent (15, 2, 15, 8, 15 s) and only then free a place; a burst stored 20 to 30 s after the start therefore finds every place held when the campaign pass runs 60 s after the start.
	rig_bg r-flood rigd webhook -listen 127.0.0.1:8097 -log "$L/r-flood.jsonl" -script hang,hang,hang,200
	rig_wait 127.0.0.1:8096 10
	rig_wait 127.0.0.1:8097 10
	printf '[alerts]\nmin_severity = "LOW"\nevents = ["hit_new", "campaign_new"]\n[[alerts.webhook]]\nname = "s-flood"\nurl = "http://127.0.0.1:8097/hook/TOKEN-flood-PLACEHOLDER"\n[[ct_logs]]\nname = "fx"\ntype = "static"\nurl = "http://127.0.0.1:8096"\n' >"$W/flood.toml"
	chmod 600 "$W/flood.toml"
	stored_flood() { ct "$W/flood.toml" "$W/flood.db" query --limit 100000 --format json 2>/dev/null | grep -c '^{'; }
	flood_posts() { log_count "$L/r-flood.jsonl" ".method == \"POST\" and ((.body | fromjson? | .type) == \"$1\")"; }
	campaign_posted() { [ "$(flood_posts campaign_new)" -ge 1 ]; }
	flood_all() { [ "$(stored_flood)" = 256 ]; }
	product_start flood --config "$W/flood.toml" --db "$W/flood.db" watch --headless --no-enrich --poll-interval 1s --backtrack 1000
	sleep 25
	gentlog burst -n 256 -first 256 -template 'paypal-secure-login-{n}.com' -pad 3 -start now-20m -step 1s -now "$(date -u +%FT%TZ)" | gentlog add -dir "$W/log3" >/dev/null
	local burst_ms created_ms fourth_ms camp_ms
	burst_ms=$(($(date +%s%N) / 1000000))
	until_ok 30 flood_all || true
	equal "all 256 scoring hits are stored although the sink takes one event a second" "$(stored_flood)" 256
	until_ok 240 campaign_posted || true
	sleep 2
	product_stop flood
	created_ms=$(sqlite3 "$W/flood.db" "select cast(round((julianday(created_at) - 2440587.5) * 86400000) as integer) from campaigns order by created_at limit 1" 2>/dev/null)
	fourth_ms=$(jq -r 'select(.method == "POST") | .unix_ms' "$L/r-flood.jsonl" | sed -n 4p)
	created_ms=${created_ms:-0}
	fourth_ms=${fourth_ms:-0}
	note "the burst was appended at $burst_ms ms; the campaign row was created at $created_ms ms; the receiver's fourth request arrived at $fourth_ms ms (0: none)"
	if [ "$created_ms" -gt 0 ] && { [ "$fourth_ms" = 0 ] || [ "$fourth_ms" -gt "$created_ms" ]; }; then
		pass "the campaign's row was created before the receiver's fourth request, so every place was still held when its event was offered"
	else
		fail "the flood case could not judge: the campaign's row was not created before the receiver's fourth request, so a place was free when its event was offered"
	fi
	camp_ms=$(jq -r 'select(.method == "POST" and ((.body | fromjson? | .type) == "campaign_new")) | .unix_ms' "$L/r-flood.jsonl" | sort -n | head -1)
	camp_ms=${camp_ms:-0}
	[ "$camp_ms" -gt 0 ] && [ $((camp_ms - burst_ms)) -le 240000 ] && pass "a campaign_new event was recorded at the receiver $(((camp_ms - burst_ms) / 1000)) s after the burst (within 240 s)" || fail "no campaign_new event was recorded within 240 s of the burst"
	equal "exactly one campaign_new event was delivered" "$(flood_posts campaign_new)" 1
	local totals sent dropped
	totals=$(sed -n 's/.*alerts: sent \([0-9]*\), failed \([0-9]*\), dropped \([0-9]*\).*/\1 \3/p' "$L/flood.err" | tail -1)
	read -r sent dropped <<<"${totals:--1 -1}"
	note "flood: sent $sent, dropped $dropped"
	[ "$dropped" -ge 150 ] && pass "hit events past the queue were dropped and counted ($dropped, at least 150)" || fail "dropped was $dropped, wanted at least 150 of 256 hit events offered to a sink that takes one a second"
	equal "the receiver's POSTs answered 200 equal the events counted sent" "$(log_count "$L/r-flood.jsonl" '.method == "POST" and .answer == "200"')" "$sent"
}

( pace_run >"$W/out-pace.txt" 2>&1 ) &
pace_pid=$!
( flood_run >"$W/out-flood.txt" 2>&1 ) &
flood_pid=$!

echo "== a run with a receiver of every kind, --verbose"
product_start run --verbose --config "$W/c.toml" --db "$W/d.db" watch --headless --no-enrich --poll-interval 1s --backtrack 1000
until_ok 20 stored_is_2
equal "both hits are stored" "$(stored)" 2
sleep 30
product_stop run
cat "$L/run.err" "$L/run.out" >"$W/watch.all"
note "watch said: $(grep 'alerts:' "$L/run.err" | tail -1)"

echo "-- accepted: one signed POST per new hit"
equal "the receiver was posted to once per hit (2 hits)" "$(posts ok)" 2
equal "every POST's webhook-signature verifies under the secret (posts, bad)" "$(verify_posts "$L/r-ok.jsonl" "$(sed -n 1p "$W/secrets")")" "2 0"
has "the body names the domain" "$(jq -r '.body_b64' "$L/r-ok.jsonl" | while read -r x; do printf '%s' "$x" | base64 -d; done)" 'paypal-secure-login-w00'
equal "the slack receiver was posted to once per hit" "$(posts slack)" 2
has "the slack text has the name defanged" "$(jq -r '.body | fromjson | .text' "$L/r-slack.jsonl")" 'paypal-secure-login-w00[.]com'
equal "the slack receiver was sent no signature header" "$(log_count "$L/r-slack.jsonl" '.headers | has("webhook-signature")')" 0

echo "-- refused receivers are not followed, not hammered and not allowed to stall"
equal "the redirecting receiver was posted to once per hit and never asked for its redirect target" "$(posts redirect) $(log_count "$L/r-redirect.jsonl" '.path == "/redirected"')" "2 0"
n500=$(posts s500)
[ "$n500" -ge 3 ] && [ "$n500" -le 6 ] && pass "the receiver that answers 500 was tried $n500 times (three attempts per hit, at most)" || fail "the 500 receiver was posted to $n500 times"
nreset=$(posts reset)
[ "$nreset" -ge 3 ] && [ "$nreset" -le 6 ] && pass "the receiver that resets was tried $nreset times (three attempts per hit, at most)" || fail "the resetting receiver was posted to $nreset times"
[ "$(posts hang)" -ge 1 ] && pass "the hanging receiver was posted to and ingestion did not wait for it" || fail "the hanging receiver was never posted to"
totals=$(sed -n 's/.*alerts: sent \([0-9]*\), failed \([0-9]*\), dropped \([0-9]*\).*/\1 \2 \3/p' "$L/run.err" | tail -1)
[ -n "$totals" ] && pass "the run ends with the closing totals" || fail "the run ended without the closing totals"
read -r sent failed dropped <<<"${totals:--1 -1 -1}"
note "sent $sent failed $failed dropped $dropped"
equal "the two sinks that answer are counted sent (2 hits each)" "$sent" 4
[ "$failed" -ge 8 ] && pass "refused deliveries are counted failed ($failed; at least the redirect, TLS, DNS and refused sinks, 2 hits each)" || fail "failed was $failed, wanted at least 8"
[ $((sent + failed + dropped)) -le 18 ] && pass "no event is counted twice ($((sent + failed + dropped)) of 18 sink-events accounted)" || fail "more events counted than sink-events: $((sent + failed + dropped)) of 18"

echo "== alerts test, with and without --verbose"
ct "$W/c.toml" "$W/d.db" alerts test >"$W/at.out" 2>"$W/at.err"
rc=$?
ct "$W/c.toml" "$W/d.db" --verbose alerts test >"$W/atv.out" 2>"$W/atv.err"
equal "alerts test exits 1 when a sink fails" "$rc" 1
for pair in "ok:ok" "redirect:HTTP 302" "s500:HTTP 500" "hang:timeout" "tls:tls" "dns:dns" "refused:refused"; do
	sn=${pair%%:*}
	want=${pair#*:}
	line=$(grep "^s-$sn:" "$W/at.out")
	if [ "$sn" = ok ]; then
		equal "the answering sink is reported delivered" "$line" "s-ok: delivered"
	else
		equal "s-$sn is reported as a failure of the class '$want'" "$line" "s-$sn: failed: $want"
	fi
done
grep '^s-reset:' "$W/at.out" | grep -qE ': failed: (timeout|dns|tls|refused|network|too large|HTTP [0-9]+)$' && pass "the resetting sink is reported as a failure in a fixed class" || fail "the resetting sink's class is not a fixed one: $(grep '^s-reset:' "$W/at.out")"

echo "== no URL, token or secret anywhere"
leaks=0
for needle in TOKEN- PLACEHOLDER whsec_ placeholder-secret /hook/ /services/T000 sink-nodns 127.0.0.1:8082 127.0.0.1:8083 127.0.0.1:8084 127.0.0.1:8085 127.0.0.1:8086 127.0.0.1:8087 127.0.0.1:8099 127.0.0.1:8443 $(cat "$W/secrets") $(sed 's/^whsec_//' "$W/secrets"); do
	for f in "$W/watch.all" "$W/at.out" "$W/at.err" "$W/atv.out" "$W/atv.err" "$W"/d.db*; do
		grep -aqF -- "$needle" "$f" && { note "found $needle in $(basename "$f")"; leaks=$((leaks + 1)); }
	done
done
equal "no placeholder token, secret or sink URL part appears in any captured output or stored row" "$leaks" 0
[ "$(grep -c '"level":"' "$L/run.err")" -ge 1 ] && pass "the verbose watch run wrote log lines to stderr, all scanned" || fail "the verbose watch run wrote no log line, so the stderr scan covers nothing"

echo "== a webhook on plain http to a host that is not loopback is refused at load"
rig_bg r-plain rigd webhook -listen 192.0.9.10:8082 -log "$L/r-plain.jsonl"
rig_wait 192.0.9.10:8082 10
printf '[alerts]\n[[alerts.webhook]]\nname = "plainsink"\nurl = "http://192.0.9.10:8082/x"\n' >"$W/plain.toml"
chmod 600 "$W/plain.toml"
: >"$L/r-plain.jsonl"
ct "$W/plain.toml" "$W/plain.db" alerts test >"$W/plain.out" 2>"$W/plain.err"
equal "alerts test exits 1" "$?" 1
has "the message names the config and the sink" "$(cat "$W/plain.err")" "loading config: "
has "the sink is named by its name" "$(cat "$W/plain.err")" "plainsink"
lacks "the sink's URL is not in the message" "$(cat "$W/plain.err")" "192.0.9.10"
equal "the receiver was sent nothing" "$(grep -c . "$L/r-plain.jsonl")" 0
printf '[alerts]\n[[alerts.webhook]]\nname = "loopsink"\nurl = "http://127.0.0.1:8082/x"\n' >"$W/loop.toml"
chmod 600 "$W/loop.toml"
ct "$W/loop.toml" "$W/loop.db" alerts test >"$W/loop.out" 2>"$W/loop.err"
lacks "plain http to a loopback address is not refused (the accepted case)" "$(cat "$W/loop.err")" "loading config"

echo "== the pace and flood runs"
wait "$pace_pid" "$flood_pid"
for f in pace flood; do
	cat "$W/out-$f.txt"
	case_fails=$((case_fails + $(grep -c '^FAIL' "$W/out-$f.txt")))
done
case_end
