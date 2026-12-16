#!/bin/bash
# Does:  Checks the page features of one watch run: a live hit's page is saved, a kit rule labels the kit page and not the others, a site that answers a browser differently is reported cloaked, and two hits serving the same kit are linked by a shared fact.
# Holds: The sites are one rig server answering by Host name, every token and name is invented here, and each claim is read through the product's own page, kit, links and query commands.

set -u
. "$(dirname "${BASH_SOURCE[0]}")/../rig/lib.sh"
CASE_HOSTS=(opensea-panel-alpha.com=192.0.9.10 opensea-panel-beta.com=192.0.9.10 paypal-plain-verify.com=192.0.9.10 coinbase-cloak-title.com=192.0.9.10)
case_enter "$@"
mkdir -p "$W/log" "$W/html"
TOKEN_ID=5550001234
TOKEN_SECRET=AbCdEfGhIjKlMnOpQrStUvWxYz0123456789

# Does:  Writes a page whose body class is the kit's and whose script names the same bot, with a title and desk text of its own.
kit_page() {
	cat >"$W/html/$1.html" <<PAGE
<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>$2</title>
<script>var sink = "https://api.telegram.org/bot$TOKEN_ID:$TOKEN_SECRET/sendMessage";</script>
</head><body class="kit-7f3a9c2e-panel"><div id="panel">$3</div>
<form method="post" action="/next"><input name="user"><input name="pw" type="password"><button>Sign in</button></form></body></html>
PAGE
}
kit_page alpha "Partner login" "Alpha regional desk 41c9"
kit_page beta "Partner portal" "Beta regional desk 8d02"
printf '<!doctype html>\n<html><head><meta charset="utf-8"><title>Claim your airdrop</title></head><body><p>Connect your wallet to claim.</p></body></html>\n' >"$W/html/plain.html"
printf '<!doctype html>\n<html><head><meta charset="utf-8"><title>Parcel delivery update</title></head><body><h1>Account review</h1><p>Your account is under review.</p></body></html>\n' >"$W/html/cloak-tool.html"
printf '<!doctype html>\n<html><head><meta charset="utf-8"><title>Coinbase account review</title></head><body><h1>Account review</h1><p>Your account is under review.</p></body></html>\n' >"$W/html/cloak-browser.html"
cat >"$W/routes.json" <<'ROUTES'
[
 {"host": "opensea-panel-alpha.com", "tool": "alpha.html"},
 {"host": "opensea-panel-beta.com", "tool": "beta.html"},
 {"host": "paypal-plain-verify.com", "tool": "plain.html"},
 {"host": "coinbase-cloak-title.com", "tool": "cloak-tool.html", "browser": "cloak-browser.html"}
]
ROUTES
printf 'title: kit 7f3a9c2e panel\ndetection:\n  panel:\n    html|contains: kit-7f3a9c2e-panel\n  condition: panel\n' >"$W/kit.yml"
specs_for opensea-panel-alpha.com opensea-panel-beta.com paypal-plain-verify.com coinbase-cloak-title.com >"$W/specs.jsonl"
gentlog add -dir "$W/log" -now "$(date -u +%FT%TZ)" <"$W/specs.jsonl" >/dev/null
printf '[campaigns]\ndisabled = true\n[kit]\nrules = "%s/kit.yml"\n[[ct_logs]]\nname = "fx"\ntype = "static"\nurl = "http://127.0.0.1:8081"\n' "$W" >"$W/c.toml"
chmod 600 "$W/c.toml"
rig_bg logsrv rigd logserve -dir "$W/log" -listen 127.0.0.1:8081 -log "$L/logsrv.jsonl"
rig_bg site rigd pages -listen 192.0.9.10:80 -log "$L/site.jsonl" -dir "$W/html" -routes "$W/routes.json"
rig_wait 127.0.0.1:8081 10
rig_wait 192.0.9.10:80 10
q() { ct "$W/c.toml" "$W/d.db" "$@"; }

echo "== the run: --pages and --cloak-check"
HOSTS=(opensea-panel-alpha.com opensea-panel-beta.com paypal-plain-verify.com coinbase-cloak-title.com)
# Does:  Holds until every hit has both its page reads recorded, the second being the browser read.
ready() {
	local h
	for h in "${HOSTS[@]}"; do q page show "$h" 2>/dev/null | grep -q '^page tool' || return 1; done
}
product_start run --config "$W/c.toml" --db "$W/d.db" watch --headless --pages --cloak-check --poll-interval 1s --backtrack 1000
until_ok 90 ready || note "not every page was saved within 90 s"
sleep 3
product_stop run
for h in "${HOSTS[@]}"; do q page show "$h" >"$W/show-$h.txt" 2>&1; done
show() { cat "$W/show-$1.txt"; }
list() { grep '^{' | jq -r .Domain | LC_ALL=C sort | tr '\n' ' '; }

echo "== a live hit's page is saved"
for h in "${HOSTS[@]}"; do
	has "$h: a page read by this tool is stored with status 200" "$(show "$h")" "status 200, final host $h"
done
has "opensea-panel-alpha.com: the saved page's title is read from the page" "$(show opensea-panel-alpha.com)" "title: Partner login"
has "paypal-plain-verify.com: the saved page's title is read from the page" "$(show paypal-plain-verify.com)" "title: Claim your airdrop"
has "page status counts the saved files" "$(q page status 2>&1)" " files, "
equal "the page server saw the product's own request for every site" "$(log_count "$L/site.jsonl" '(.user_agent | startswith("Mozilla/") | not) and .status == 200')" "$(( ${#HOSTS[@]} ))"

echo "== a kit rule matches the page it should and not the one it should not"
has "kit rules lists the rule as loaded" "$(q kit rules 2>&1)" "loaded 1 rules"
for h in opensea-panel-alpha.com opensea-panel-beta.com; do
	has "$h carries the kit label" "$(show "$h")" "kit:kit 7f3a9c2e panel"
done
for h in paypal-plain-verify.com coinbase-cloak-title.com; do
	lacks "$h, whose page lacks the kit's marker, carries no kit label" "$(show "$h")" "kit:"
done
equal "the kit label finds exactly the two kit hits" "$(q query --fact 'kit:kit 7f3a9c2e panel' --limit 100 --format json 2>&1 | list)" "opensea-panel-alpha.com opensea-panel-beta.com "

echo "== a site that answers a browser differently is reported cloaked"
equal "query --cloaked lists the one site whose browser page differs" "$(q query --cloaked --limit 100 --format json 2>&1 | list)" "coinbase-cloak-title.com "
has "coinbase-cloak-title.com: page show says the reads differ" "$(show coinbase-cloak-title.com)" "cloak: differs"
has "the two reads differ in title" "$(show coinbase-cloak-title.com)" "Parcel delivery update"
has "the browser read shows the other title" "$(show coinbase-cloak-title.com)" "Coinbase account review"
for h in opensea-panel-alpha.com opensea-panel-beta.com paypal-plain-verify.com; do
	has "$h answers both reads alike and is reported the same" "$(show "$h")" "cloak: same"
done
equal "the page server was asked by a browser User-Agent once for every site" "$(log_count "$L/site.jsonl" '.user_agent | startswith("Mozilla/")')" "${#HOSTS[@]}"

echo "== two hits serving the same kit are linked by a shared fact"
links=$(q links opensea-panel-alpha.com 2>&1)
has "links names the Telegram bot as a shared fact" "$links" "tgbot:$TOKEN_ID"
has "links lists the other kit hit under the shared bot" "$(sed -n "/^tgbot:$TOKEN_ID/,/^\$/p" <<<"$links")" "opensea-panel-beta.com"
lacks "links does not list the unrelated hits" "$links" "paypal-plain-verify.com"
equal "query --fact on the bot returns exactly the two kit hits" "$(q query --fact "tgbot:$TOKEN_ID" --limit 100 --format json 2>&1 | list)" "opensea-panel-alpha.com opensea-panel-beta.com "
has "the shared bot is a fact on the page of the other kit hit as well" "$(show opensea-panel-beta.com)" "tgbot:$TOKEN_ID"
lacks "the bot's secret is never printed" "$links$(show opensea-panel-alpha.com)" "$TOKEN_SECRET"
case_end
