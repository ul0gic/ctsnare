#!/bin/bash
# Does:  Runs a command in a private user, network and mount namespace where loopback and one public-looking address are the only network, with its own hosts file, resolver, config and data folders.
# Holds: Nothing inside can reach a host outside the namespace; the host's /etc files, XDG folders and proxy variables are never read or changed, and every process dies with the command.

set -eu

if [ -z "${RIG_INNER:-}" ]; then
	here=$(cd "$(dirname "$0")" && pwd)
	root=$(cd "$here/../.." && pwd)
	export PATH=/usr/local/go/bin:$HOME/go/bin:$PATH
	hosts=()
	keep=0
	while [ $# -gt 0 ]; do
		case $1 in
		--host) hosts+=("${2:?--host wants NAME=IP}"); shift 2 ;;
		--keep) keep=1; shift ;;
		--) shift; break ;;
		-*) echo "rig.sh: unknown option $1" >&2; exit 2 ;;
		*) break ;;
		esac
	done
	[ $# -gt 0 ] || { echo "usage: rig.sh [--host NAME=IP]... [--keep] [--] command [args]" >&2; exit 2; }
	dir=$(mktemp -d "${TMPDIR:-/tmp}/rig.XXXXXX")
	cleanup() { [ "$keep" = 1 ] && echo "rig.sh: kept $dir" >&2 || rm -rf "$dir"; }
	trap cleanup EXIT
	mkdir -p "$dir/bin" "$dir/log" "$dir/xdg/data" "$dir/xdg/config"
	printf '127.0.0.1 localhost\n' >"$dir/hosts"
	for h in ${hosts[@]+"${hosts[@]}"}; do
		case $h in
		*=*) name=${h%%=*}; addr=${h#*=}
			case $name$addr in *[[:space:]]*|'') echo "rig.sh: bad --host $h" >&2; exit 2 ;; esac
			echo "$addr $name" >>"$dir/hosts" ;;
		*) echo "rig.sh: bad --host $h" >&2; exit 2 ;;
		esac
	done
	printf 'nameserver 127.0.0.1\n' >"$dir/resolv.conf"
	printf 'hosts: files dns\n' >"$dir/nsswitch.conf"
	(cd "$root" && go build -o "$dir/bin/gentlog" ./tests/rig/gentlog && go build -o "$dir/bin/rigd" ./tests/rig/rigd)
	set +e
	RIG_INNER=1 RIG_DIR=$dir RIG_ROOT=$root unshare -rnm --pid --fork --kill-child --mount-proc "$0" "$@"
	rc=$?
	exit $rc
fi

ip link set lo up
ip addr add 192.0.9.10/32 dev lo
mount --bind "$RIG_DIR/hosts" /etc/hosts
mount --bind "$RIG_DIR/resolv.conf" "$(readlink -f /etc/resolv.conf)"
mount --bind "$RIG_DIR/nsswitch.conf" /etc/nsswitch.conf
unset HTTP_PROXY HTTPS_PROXY ALL_PROXY NO_PROXY http_proxy https_proxy all_proxy no_proxy
export RIG_PUBLIC_IP=192.0.9.10
export RIG_HOSTS_FILE=$RIG_DIR/hosts
export RIG_BIN=$RIG_DIR/bin
export XDG_DATA_HOME=$RIG_DIR/xdg/data
export XDG_CONFIG_HOME=$RIG_DIR/xdg/config
export PATH=$RIG_BIN:$PATH
cd "$RIG_ROOT"
set +e
"$@"
exit $?
