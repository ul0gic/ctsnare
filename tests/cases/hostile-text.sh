#!/bin/bash
# Does:  Checks that text written by a certificate, a probed page or a log arrives inert: names that are not hostname syntax are not stored, and issuer, title and log-name text reaches the terminal, JSON, CSV, report and Slack text without control or bidirectional characters, with names defanged and formula cells prefixed.
# Holds: The hostile text is in the certificates, the page and the config of the run itself and in stored rows this script rewrites, and each claim is read from the output a person would see, never from the database alone.

set -u
. "$(dirname "${BASH_SOURCE[0]}")/../rig/lib.sh"
CASE_HOSTS=(paypal-secure-login-c00.com=192.0.9.10 paypal-secure-login-c01.com=192.0.9.10 paypal-secure-login-c02.com=192.0.9.10)
case_enter "$@"
export LC_ALL=C.UTF-8

esc=$'\x1b'
rlo=$'\xe2\x80\xae'
zwsp=$'\xe2\x80\x8b'
mkdir -p "$W/log" "$W/out"

# Does:  Lists every hostile character class a person's terminal or chat could act on: C0 and C1 controls except tab and newline, zero-width and bidirectional marks, and the byte order mark.
BAD='[\x{00}-\x{08}\x{0b}-\x{1f}\x{7f}\x{80}-\x{9f}\x{200b}-\x{200f}\x{2028}-\x{202e}\x{2060}-\x{2069}\x{feff}]'
# Does:  Prints the hostile characters found in a file as code points, from its raw text and, for JSON, from every decoded string.
inert() {
	local f=$1 kind=$2
	{
		grep -aoP "$BAD" "$f" | od -An -c | tr -s ' \n' ' '
		[ "$kind" = json ] && grep -a '^{\|^\[' "$f" | jq -r '.. | strings' 2>/dev/null | grep -aoP "$BAD" | od -An -c | tr -s ' \n' ' '
	} | sed 's/^ *//; s/ *$//'
}

a43=$(printf 'a%.0s' $(seq 43))
lab63=paypal-secure-login-$a43
b63=$(printf 'b%.0s' $(seq 63))
c63=$(printf 'c%.0s' $(seq 63))
host253=$lab63.$b63.$c63.$(printf 'd%.0s' $(seq 57)).com
host254=$lab63.$b63.$c63.$(printf 'd%.0s' $(seq 58)).com
[ ${#host253} = 253 ] && [ ${#host254} = 254 ] || fail "setup: the long names are not 253 and 254 characters"
org="Sw${esc}[31m$(printf '%b' "$(for i in $(seq 33 126); do printf '\\x%02x' "$i"; done)")é中${rlo}‪⁦${zwsp}‍﻿ <!channel> @here *bold* _it_ ~s~ \`code\` [click](http://evil.example) end"
cn="Evil${esc}[0m CN <http://evil.example|click> ${rlo}"
valid=(paypal-a-b.example.com "$host253" "$lab63.example.com" paypal-secure-login-mix.example.com paypal-secure-login-c00.com paypal-secure-login-c01.com paypal-secure-login-c02.com paypal-secure-login-f01.com paypal-secure-login-f02.com paypal-secure-login-f03.com paypal-secure-login-f04.com)
invalid=("paypal-secure-login${esc}[31m.example.com" $'paypal-secure-login\n.example.com' 'paypal-secure-login x.example.com' 'paypal-secure-login<b>.example.com' "$host254" "paypal-secure-login-$(printf 'a%.0s' $(seq 44)).example.com")

{
	for n in paypal-a-b.example.com "$host253" "$lab63.example.com" "${invalid[@]}" '*.paypal-secure-login-wild-example.com'; do
		jq -nc --arg cn "$n" '{cn: $cn, issuer_org: "Fixture CA", issuer_cn: "Fixture CA R1"}'
	done
	jq -nc --arg bad "paypal-secure-login${esc}[31m-san.example.com" '{cn: "paypal-secure-login-mix.example.com", sans: ["paypal-secure-login-mix.example.com", $bad], issuer_org: "Fixture CA", issuer_cn: "Fixture CA R1"}'
	for i in 0 1 2; do
		jq -nc --arg o "$org" --arg c "$cn" --arg n "paypal-secure-login-c0$i.com" '{cn: $n, issuer_org: $o, issuer_cn: $c}'
	done
	i=1
	for f in '=HYPERLINK("http://evil.example","x")' '+1+cmd' '@SUM(1)' '-2+3'; do
		jq -nc --arg o "$f" --arg n "paypal-secure-login-f0$i.com" '{cn: $n, issuer_org: $o, issuer_cn: "Formula CA"}'
		i=$((i + 1))
	done
} >"$W/specs.jsonl"
gentlog add -dir "$W/log" -now "$(date -u +%FT%TZ)" <"$W/specs.jsonl" >/dev/null
check "setup: the fixture log holds a certificate issuer with an escape character" grep -qaF "${esc}[31m" "$W/log/tile/data/000.p/"*
check "setup: the fixture log holds a bidirectional override in an issuer" grep -qaF "$rlo" "$W/log/tile/data/000.p/"*

echo "== the run"
rig_bg logsrv rigd logserve -dir "$W/log" -listen 127.0.0.1:8081 -log "$L/logsrv.jsonl"
rig_bg hook rigd webhook -listen 127.0.0.1:8080 -log "$L/hook.jsonl"
rig_bg site rigd site -listen 192.0.9.10:80 -log "$L/site.jsonl" -title "Title${esc}[31m RED ${rlo}${zwsp} <!channel> @here *bold* [x](http://evil.example)"
rig_wait 127.0.0.1:8081 10
rig_wait 192.0.9.10:80 10
printf '[campaigns]\ngap = "30s"\nmin_size = 2\nannounce_size = 3\n[enrichment]\nfingerprint = true\n[alerts]\nmin_severity = "LOW"\n[[alerts.webhook]]\nname = "slk"\nurl = "http://127.0.0.1:8080/hook"\nformat = "slack"\n[[ct_logs]]\nname = "fx\\u001b[31m<b>\\u202e log"\ntype = "static"\nurl = "http://127.0.0.1:8081"\n' >"$W/c.toml"
chmod 600 "$W/c.toml"
product_start run --config "$W/c.toml" --db "$W/d.db" watch --headless --poll-interval 1s --backtrack 1000
campaign_sent() { [ "$(log_count "$L/hook.jsonl" '(.body // "") | contains("campaign_new")')" -ge 1 ]; }
until_ok 120 campaign_sent || note "no campaign_new event within 120 s"
sleep 3
product_stop run
OUT=$W/out
q() { ct "$W/c.toml" "$W/d.db" "$@"; }
jq -r 'select(.method == "POST") | .body | fromjson | .text' "$L/hook.jsonl" >"$OUT/slack.txt"
note "watch said: $(tail -1 "$L/run.err" 2>/dev/null)"

# Does:  Writes every output a person reads from a database into a folder, for one config and one database.
capture() {
	local cfg=$1 db=$2 out=$3
	mkdir -p "$out"
	ct "$cfg" "$db" query --limit 100000 >"$out/query.txt" 2>&1
	ct "$cfg" "$db" query --limit 100000 --format json >"$out/query.json" 2>&1
	ct "$cfg" "$db" query --limit 100000 --format csv >"$out/query.csv" 2>&1
	ct "$cfg" "$db" report >"$out/report.md" 2>&1
	ct "$cfg" "$db" report --format json >"$out/report.json" 2>&1
	ct "$cfg" "$db" campaigns >"$out/campaigns.txt" 2>&1
	ct "$cfg" "$db" campaigns --format json >"$out/campaigns.json" 2>&1
	ct "$cfg" "$db" campaigns show 1 >"$out/campaign1.txt" 2>&1
	ct "$cfg" "$db" logs >"$out/logs.txt" 2>&1
	ct "$cfg" "$db" logs --format json >"$out/logs.json" 2>&1
}
capture "$W/c.toml" "$W/d.db" "$OUT"

echo "== names that are not hostnames are not stored"
stored=$(grep '^{' "$OUT/query.json" | jq -r .Domain | grep -v wild-example | LC_ALL=C sort)
expect=$(printf '%s\n' "${valid[@]}" | LC_ALL=C sort)
equal "exactly the hostnames are stored (including 253 characters and a 63-character label)" "$stored" "$expect"
has "the 253-character name is stored" "$(cat "$OUT/query.json")" "$host253"
bad=0
all_sans=$(grep '^{' "$OUT/query.json" | jq -r '.Domain, (.SANDomains[]?)')
for n in "${invalid[@]}"; do
	grep -qxF -- "$n" <<<"$all_sans" && bad=$((bad + 1))
done
equal "no name with an escape, newline, space, '<', 254 characters or a 64-character label is stored, as a name or among the SANs" "$bad" 0
equal "the hit whose certificate also names a bad SAN keeps only its good name" "$(grep '^{' "$OUT/query.json" | jq -r 'select(.Domain == "paypal-secure-login-mix.example.com") | .SANDomains | join(",")')" paypal-secure-login-mix.example.com

echo "== issuer, title and log-name text reaches every output inert"
for f in query.txt query.json query.csv report.md report.json campaigns.txt campaigns.json campaign1.txt logs.txt logs.json slack.txt; do
	kind=text
	case $f in *.json) kind=json ;; esac
	equal "$f holds no control, bidirectional or zero-width character" "$(inert "$OUT/$f" $kind)" ""
done
for f in query.txt query.json query.csv report.md campaigns.txt campaign1.txt slack.txt; do
	[ -s "$OUT/$f" ] && pass "$f is not empty" || fail "$f is empty"
done
has "the issuer's letters survived (the text was cleaned, not dropped): query json" "$(cat "$OUT/query.json")" 'Sw'
has "the page title's letters survived: query json" "$(cat "$OUT/query.json")" 'Title'
equal "every certificate parsed: the bad names were refused by the hostname rule and not skipped as unparsable (skipped 0)" "$(jq '[.logs[].skipped] | add' "$OUT/logs.json")" 0
has "the log's name survived cleaning: logs" "$(cat "$OUT/logs.txt")" 'log'
has "the run reached the page: a title is stored" "$(grep '^{' "$OUT/query.json" | jq -r 'select(.Domain | contains("c00")) | .PageTitle')" 'Title'

echo "== Slack text and the report: names defanged, no link, mention, markup or formula"
grep -q campaign_new "$OUT/slack.txt" && pass "a campaign_new event was delivered" || fail "no campaign_new event was delivered"
for f in slack.txt report.md; do
	undef=""
	for n in "${valid[@]}"; do grep -qF -- "$n" "$OUT/$f" && undef="$undef ${n:0:30}"; done
	equal "$f shows no undefanged name" "$undef" ""
	has "$f shows names defanged" "$(cat "$OUT/$f")" '[.]com'
	for tok in '<' '>' '@' '](' 'http://evil.example' 'https://' '=HYPERLINK' '`'; do
		lacks "$f holds no '$tok' from remote text" "$(cat "$OUT/$f")" "$tok"
	done
	lacks "$f holds no undefanged domain from remote text" "$(cat "$OUT/$f")" 'evil.example'
	for tok in '*' '_' '~'; do
		lacks "$f holds no chat or Markdown emphasis character '$tok' from remote text" "$(sed 's/paypal-secure-login/PSL/g; s/hit_new//g; s/campaign_new//g; s/campaign_live//g' "$OUT/$f" | grep -v '^|---')" "$tok"
	done
done

echo "== a wildcard certificate: its name is written without the asterisk"
for f in slack.txt report.md; do
	has "$f writes the wildcard certificate's name as [.]paypal-secure-login-wild-example[.]com" "$(cat "$OUT/$f")" '[.]paypal-secure-login-wild-example[.]com'
	lacks "$f holds no name that keeps the asterisk" "$(cat "$OUT/$f")" '*.paypal-secure-login-wild'
	lacks "$f holds no asterisk next to the wildcard name" "$(cat "$OUT/$f")" '*[.]paypal-secure-login-wild-example'
done
has "the wildcard certificate's hit is stored (the case reached the output)" "$(cat "$OUT/query.json")" 'paypal-secure-login-wild-example.com'

echo "== CSV: a remote cell that starts like a formula is prefixed"
cells=$(sqlite3 :memory: ".import --csv $OUT/query.csv t" "select count(*) from t where substr(issuer,1,1) in ('=','+','-','@') or substr(issuer_cn,1,1) in ('=','+','-','@') or substr(page_title,1,1) in ('=','+','-','@') or substr(ct_log,1,1) in ('=','+','-','@')")
equal "no CSV cell of issuer, issuer_cn, page_title or ct_log starts with =, +, - or @" "$cells" 0
equal "the four formula issuers are present in the CSV (the rows exist)" "$(grep -c 'paypal-secure-login-f0' "$OUT/query.csv")" 4

echo "== rows stored before this release read back clean"
mkdir -p "$W/old"
cp "$W/d.db" "$W/old/d.db"
hostile="Old${esc}[31m<!channel> @here *x* ${rlo}${zwsp} row"
hostile=${hostile//\'/}
sqlite3 "$W/old/d.db" "update hits set issuer = '$hostile', issuer_cn = '$hostile', ct_log = '$hostile', page_title = '$hostile [y](http://evil.example)' where domain = 'paypal-secure-login-c00.com'"
sqlite3 "$W/old/d.db" "update hits set domain = 'paypal-secure-login${esc}[31m-old.example.com', base_domain = 'example.com' where domain = 'paypal-secure-login-c01.com'"
sqlite3 "$W/old/d.db" "update log_cursors set name = '$hostile'"
sqlite3 "$W/old/d.db" "update campaigns set issuer = '$hostile'" 2>/dev/null
capture "$W/c.toml" "$W/old/d.db" "$W/old/out"
OLD=$W/old/out
equal "setup: the stored row now holds an escape character and an override" "$(sqlite3 "$W/old/d.db" "select instr(issuer, char(27)) > 0 and instr(issuer, char(8238)) > 0 from hits where domain = 'paypal-secure-login-c00.com'")" 1
for f in query.txt query.json query.csv report.md report.json campaigns.txt campaigns.json campaign1.txt logs.txt logs.json; do
	kind=text
	case $f in *.json) kind=json ;; esac
	equal "old rows, $f: no control, bidirectional or zero-width character" "$(inert "$OLD/$f" $kind)" ""
done
has "old rows: the row's text is still shown (letters kept)" "$(cat "$OLD/query.json")" 'Old'
for tok in '<' '@' '](' 'evil.example' '*'; do
	lacks "old rows, report: no '$tok' from the stored row" "$(grep -v '^|---' "$OLD/report.md")" "$tok"
done

rig_stop logsrv
rig_stop hook
rig_stop site
case_end
