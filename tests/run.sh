#!/bin/bash
# Does:  Runs every case under tests/cases, three at a time, and prints one PASS or FAIL line per case.
# Holds: The exit status is 1 when any case failed or died, and each case's full output is kept in a file named on its line.

set -u
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
export CTSNARE=${CTSNARE:-$here/../ctsnare}
out=${CASE_TMPDIR:-$HOME/.cache/ctsnare-tests}/run-$$
mkdir -p "$out"
cases=("$here"/cases/*.sh)
printf '%s\n' "${cases[@]}" | xargs -P 3 -I{} sh -c 'n=$(basename {} .sh); s=$(date +%s); if {} >"$1/$n.txt" 2>&1; then r=PASS; else r=FAIL; fi; echo "$r $n ($(( $(date +%s) - s )) s) $1/$n.txt" >"$1/$n.res"' _ "$out"
fails=0
for c in "${cases[@]}"; do
	n=$(basename "$c" .sh)
	if [ -f "$out/$n.res" ]; then cat "$out/$n.res"; else echo "FAIL $n did not finish"; fi
	grep -q '^PASS' "$out/$n.res" 2>/dev/null || fails=$((fails + 1))
done
[ "$fails" = 0 ]
