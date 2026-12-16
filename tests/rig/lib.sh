# Does:  Helpers every case sources: entry into the rig, product runs, receivers, polling, and the checks that print PASS or FAIL lines.
# Holds: A case exits 1 when any check failed and 0 otherwise; nothing here reads or writes the user's config or data folders.

rig_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
case_fails=0

# Why: Each case runs in the rig's namespace, where no address outside the machine has a route, so a probe or a stray request cannot leave it.
case_enter() {
	if [ -z "${RIG_INNER:-}" ]; then
		local bin args=() h
		bin=$(realpath "${CTSNARE:-$rig_dir/../../ctsnare}")
		[ -x "$bin" ] || { echo "$0: $bin is not an executable; set CTSNARE" >&2; exit 2; }
		for h in ${CASE_HOSTS[@]+"${CASE_HOSTS[@]}"}; do args+=(--host "$h"); done
		[ "${CASE_KEEP:-0}" = 1 ] && args+=(--keep)
		# Why: The default temporary folder can be memory-backed and a case writes large tiles, so the rig's folder goes to the user's cache.
		export TMPDIR=${CASE_TMPDIR:-${XDG_CACHE_HOME:-$HOME/.cache}/ctsnare-tests}
		mkdir -p "$TMPDIR"
		export CTSNARE=$bin
		exec "$rig_dir/rig.sh" ${args[@]+"${args[@]}"} -- "$(cd "$(dirname "$0")" && pwd)/$(basename "$0")"
	fi
	BIN=$CTSNARE
	W=$RIG_DIR
	L=$W/log
	export BIN W L
	note "binary: $("$BIN" --version 2>&1 | head -1)"
}

note() { echo "     $*"; }
pass() { echo "PASS $1"; }
fail() {
	echo "FAIL $1"
	case_fails=$((case_fails + 1))
}

# Does:  Passes when the command succeeds and fails otherwise; the first argument is the claim in words.
check() {
	local claim=$1
	shift
	if "$@"; then pass "$claim"; else fail "$claim"; fi
}

# Does:  Passes when the second argument contains the third (a fixed string); the first is the claim.
has() {
	if printf '%s' "$2" | grep -qF -- "$3"; then pass "$1"; else fail "$1 (wanted: $3)"; note "got: $(printf '%s' "$2" | head -c 400)"; fi
}

# Does:  Passes when the second argument does not contain the third (a fixed string).
lacks() {
	if printf '%s' "$2" | grep -qF -- "$3"; then fail "$1 (found: $3)"; else pass "$1"; fi
}

# Does:  Passes when two values are equal.
equal() {
	if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got: $2, wanted: $3)"; fi
}

# Does:  Runs the product under test with a configuration file and a database path, then the given arguments.
ct() {
	local cfg=$1 db=$2
	shift 2
	"$BIN" --config "$cfg" --db "$db" "$@"
}

# Does:  Polls a command once every half second until it succeeds or the time in seconds is up.
until_ok() {
	local limit n=0
	limit=$(($1 * 2))
	shift
	while ! "$@" >/dev/null 2>&1; do
		n=$((n + 1))
		[ "$n" -le "$limit" ] || return 1
		sleep 0.5
	done
}

# Does:  Starts a receiver or the product in the background under a name; its output goes to $L/<name>.out and .err and its pid to $L/<name>.pid.
rig_bg() {
	local tag=$1
	shift
	"$@" >"$L/$tag.out" 2>"$L/$tag.err" &
	echo $! >"$L/$tag.pid"
}

# Does:  Waits until host:port accepts a connection, or the given seconds pass.
rig_wait() {
	local n=0 limit=$((${2:-10} * 10))
	while ! rigd dial "$1" >/dev/null 2>&1; do
		n=$((n + 1))
		[ "$n" -le "$limit" ] || return 1
		sleep 0.1
	done
}

# Does:  Stops a background receiver by name.
rig_stop() {
	local pid
	pid=$(cat "$L/$1.pid" 2>/dev/null) || return 0
	kill "$pid" 2>/dev/null
	wait "$pid" 2>/dev/null
	return 0
}

# Does:  Starts the product in the background under a name.
product_start() {
	local tag=$1
	shift
	rig_bg "$tag" "$BIN" "$@"
}

# Does:  Ends a background product with SIGINT so it prints its closing line, then with SIGKILL if it has not gone in ten seconds.
product_stop() {
	local pid n=0
	pid=$(cat "$L/$1.pid" 2>/dev/null) || return 0
	kill -INT "$pid" 2>/dev/null || return 0
	while kill -0 "$pid" 2>/dev/null && [ "$n" -lt 20 ]; do
		sleep 0.5
		n=$((n + 1))
	done
	kill -KILL "$pid" 2>/dev/null
	wait "$pid" 2>/dev/null
	return 0
}

# Does:  Prints how many lines of a receiver's JSON log satisfy a jq condition over the line.
log_count() {
	[ -s "$1" ] || { echo 0; return; }
	jq -c "select($2)" "$1" 2>/dev/null | wc -l
}

# Does:  Prints one entry spec per name, each under a key of its own so no two certificates share one.
specs_for() {
	local n
	for n in "$@"; do
		printf '{"cn":"%s","sans":["%s"],"issuer_org":"Fixture CA","issuer_cn":"Fixture CA R1","not_before":"now-1h","logged":"now","subject_key":"k-%s"}\n' "$n" "$n" "$n"
	done
}

# Does:  Ends the case with one summary line and the exit status.
case_end() {
	echo "result: $case_fails failed"
	[ "$case_fails" -eq 0 ]
	exit $?
}
