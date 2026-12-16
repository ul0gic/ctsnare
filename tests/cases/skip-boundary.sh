#!/bin/bash
# Does:  Checks that a skip-list or burner-TLD entry matches a name only at a label boundary, by scoring named domains with and without a configured skip addition and burner TLD.
# Holds: The expected scores come from the boundary rule and its examples, never from the scorer; every run uses its own config and data folders inside the rig and makes no request.

set -u
. "$(dirname "${BASH_SOURCE[0]}")/../rig/lib.sh"
case_enter "$@"
bin=$BIN
work=$W/skip
export XDG_CONFIG_HOME=$work/config XDG_DATA_HOME=$work/data
mkdir -p "$XDG_CONFIG_HOME" "$XDG_DATA_HOME"

cat >"$work/extra.toml" <<'EOF'
[skip_overrides]
additions = [".Example.RU", "*.sample.ru", ""]

[tld_tiers]
burner = ["ru", ""]
EOF
chmod 600 "$work/extra.toml"

# Does:  Scores the names in order and checks each against "name score signal,signal" lines of expected values; a signal prefixed with ! must be absent.
score_case() {
	local label=$1 expected=$2 i=0 bad=0 line name score wanted got_domain got_score got_signals s want_count
	shift 2
	"$@" >"$work/out.jsonl" 2>"$work/err" || { fail "$label: ctsnare exited $?"; sed 's/^/     /' "$work/err"; return; }
	want_count=$(printf '%s\n' "$expected" | grep -c .)
	[ "$(grep -c . "$work/out.jsonl")" = "$want_count" ] || { fail "$label: expected $want_count results, got $(grep -c . "$work/out.jsonl")"; return; }
	while read -r name score wanted; do
		[ -n "$name" ] || continue
		i=$((i + 1))
		line=$(sed -n "${i}p" "$work/out.jsonl")
		got_domain=$(printf '%s' "$line" | jq -r .domain)
		got_score=$(printf '%s' "$line" | jq -r .score)
		got_signals=,$(printf '%s' "$line" | jq -r '[.signals[].signal] | join(",")'),
		[ "$got_domain" = "$(printf '%s' "$name" | tr 'A-Z' 'a-z')" ] || { note "$name: result is for $got_domain"; bad=1; }
		[ "$got_score" = "$score" ] || { note "$name: score $got_score, want $score"; bad=1; }
		for s in $(printf '%s' "$wanted" | tr ',' ' '); do
			case $s in
			'!'*) case $got_signals in *",${s#!},"*) note "$name: signal ${s#!} present, want absent"; bad=1 ;; esac ;;
			*) case $got_signals in *",$s,"*) ;; *) note "$name: signal $s absent, want present"; bad=1 ;; esac ;;
			esac
		done
	done <<<"$expected"
	if [ "$bad" = 0 ]; then pass "$label: $i names"; else fail "$label"; fi
}

score_case "run 1, no config, profile all: a name ending in a skip entry is scored, the entry's own names are skipped" '
paypal.com 0 !brand-keyword,!burner-tld
www.paypal.com 0 !brand-keyword
WWW.PayPal.COM 0 !brand-keyword
login-paypal.com 4 brand-keyword,generic-keyword,!burner-tld
fakepaypal.com 3 brand-keyword
paypal.com.evil.ru 9 brand-keyword,burner-tld
' "$bin" score --format json paypal.com www.paypal.com WWW.PayPal.COM login-paypal.com fakepaypal.com paypal.com.evil.ru

score_case "run 2, skip additions and burner tier in a config: entries cover the label and what is under it, never a longer label" '
example.ru 0 !burner-tld
login.example.ru 0 !burner-tld
sample.ru 0 !burner-tld
a.sample.ru 0 !burner-tld
notexample.ru 6 burner-tld
notsample.ru 6 burner-tld
example.guru 0 !burner-tld
example.org 0 !burner-tld
login-paypal.com 4 brand-keyword,!burner-tld
' "$bin" --config "$work/extra.toml" score --format json example.ru login.example.ru sample.ru a.sample.ru notexample.ru notsample.ru example.guru example.org login-paypal.com

case_end
