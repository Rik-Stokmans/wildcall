#!/bin/bash
# Follows the Wildcall world server's log (Ctrl-C to stop watching; the server keeps
# running).
#
#   ./logs.sh              # the last 50 lines, then follow
#   ./logs.sh -n 200       # more history
#   ./logs.sh --no-follow  # print and exit
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"

lines=50 follow=1
while [ $# -gt 0 ]; do
	case "$1" in
	-n) lines=${2:?-n needs a number}; shift ;;
	--no-follow) follow=0 ;;
	-h | --help)
		sed -n '2,/^set -euo/p' "$0" | sed -e '$d' -e 's/^# \{0,1\}//'
		exit 0
		;;
	*) die "unknown option $1 (see --help)" ;;
	esac
	shift
done
case "$lines" in '' | *[!0-9]*) die "-n must be a number" ;; esac
[ -f "$WC_LOG" ] || die "no log yet at $WC_LOG (is the server installed? ./install-macos.sh)"
if [ $follow = 1 ]; then
	exec tail -n "$lines" -F "$WC_LOG"
fi
tail -n "$lines" "$WC_LOG"
