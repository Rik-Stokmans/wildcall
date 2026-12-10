#!/bin/bash
# Is the Wildcall world server on this Mac running, who is connected, and what did
# it say last?
#
#   ./status.sh                 # summary + the last 15 log lines
#   ./status.sh -n 50           # more log lines
#   ./status.sh --show-password # also print a made-up password (password.txt) if there is one
#
# Exit status: 0 when the server runs and accepts connections, 1 when not.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"

lines=15 showpw=0
while [ $# -gt 0 ]; do
	case "$1" in
	-n) lines=${2:?-n needs a number}; shift ;;
	--show-password) showpw=1 ;;
	-h | --help)
		sed -n '2,/^set -euo/p' "$0" | sed -e '$d' -e 's/^# \{0,1\}//'
		exit 0
		;;
	*) die "unknown option $1 (see --help)" ;;
	esac
	shift
done
case "$lines" in '' | *[!0-9]*) die "-n must be a number" ;; esac
need_macos

port=$(wc_port)
ok=1

say "${WC_B}Wildcall world server${WC_R}  ($WC_DIR)"
if [ ! -f "$WC_PLIST" ]; then
	say "  Installed:   no (no $WC_PLIST) - run ./install-macos.sh"
	ok=0
else
	say "  Installed:   yes, launchd agent $WC_LABEL"
fi

pid=''
if agent_loaded; then
	state=$(agent_field state)
	pid=$(agent_pid || true)
	last=$(agent_field 'last exit code')
	if [ -n "$pid" ]; then
		started=$(ps -o lstart= -p "$pid" 2>/dev/null | sed -e 's/^ *//' -e 's/ *$//' -e 's/  */ /g' || true)
		cpu=$(ps -o %cpu=,rss= -p "$pid" 2>/dev/null | awk '{ printf "%s%% CPU, %.0f MB memory", $1, $2 / 1024 }' || true)
		say "  Running:     yes, pid $pid since ${started:-?} ($cpu)"
	else
		say "  Running:     no (launchd state: ${state:-?}, last exit: ${last:-?}; it retries every 10 s)"
		ok=0
	fi
else
	say "  Running:     no (the agent is not loaded)"
	ok=0
fi

if port_open "$port"; then
	say "  Port:        TCP $port is open on this Mac"
else
	say "  Port:        nothing answers on TCP $port"
	ok=0
fi

# Players: the server's open connections on its port (each player is one; a
# handshake in progress counts too). No password needed and nothing is sent.
if [ -n "$pid" ]; then
	peers=$(lsof -nP -a -p "$pid" -iTCP -sTCP:ESTABLISHED 2>/dev/null |
		awk -v p=":$port->" 'index($0, p) { sub(/.*->/, "", $(NF-1)); print $(NF-1) }' || true)
	n=$(printf '%s' "$peers" | grep -c . || true)
	if [ "$n" = 0 ]; then
		say "  Players:     nobody connected"
	else
		say "  Players:     $n connected, from: $(printf '%s' "$peers" | sed 's/:[0-9]*$//' | sort | uniq -c | awk '{ printf "%s%s (%d)", sep, $2, $1; sep = ", " }')"
	fi
fi
if [ -f "$WC_LOG" ]; then
	# The latest of the server's join / leave lines and its 10-minute status line (MP.6).
	st=$(grep -E ' (status: |join id=|leave id=)' "$WC_LOG" 2>/dev/null | tail -n 1 || true)
	if [ -n "$st" ]; then say "  Last news:   $st"; fi
fi

ip=$(lan_ip || true)
say "  Address:     ${ip:-?}:$port on your network; friends use your public address:$port (port forward)"
if [ -f "$WC_DIR/password.txt" ]; then
	if [ $showpw = 1 ]; then
		say "  Password:    $(head -n 1 "$WC_DIR/password.txt") (made up; set your own with ./set-password.sh)"
	else
		say "  Password:    a made-up one, in $WC_DIR/password.txt (--show-password prints it)"
	fi
elif [ -f "$WC_DIR/auth.json" ]; then
	say "  Password:    set (only a check value is stored; ./set-password.sh changes it)"
else
	say "  Password:    not set yet"
fi
if [ -f "$WC_LOG" ]; then
	size=$(wc -c <"$WC_LOG" | tr -d ' ')
	if [ "$size" -gt 52428800 ]; then
		warn "the log is $((size / 1048576)) MB; re-running ./install-macos.sh starts a fresh one."
	fi
	say ""
	say "${WC_B}Last $lines log lines${WC_R} ($WC_LOG):"
	tail -n "$lines" "$WC_LOG" | sed 's/^/  /'
fi
[ $ok = 1 ]
