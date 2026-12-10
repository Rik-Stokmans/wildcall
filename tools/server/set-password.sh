#!/bin/bash
# Sets a new password for the Wildcall world server on this Mac. The running server
# uses it from the next connection on; friends who are playing stay connected (they
# need the new one when they reconnect).
#
#   ./set-password.sh                       # asks (typing is hidden); Enter makes one up
#   ./set-password.sh --generate            # make one up (e.g. heron-maple-427) and show it
#   ./set-password.sh --password-file FILE  # take FILE's first line
#   echo 'my secret' | ./set-password.sh    # from stdin when not at a terminal
#
# Only a check value derived from the password is stored (auth.json); the password
# itself is never written down - except one this script or the server made up, which
# is kept in password.txt (readable only by you) until you set your own.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"

mode=ask file=''
while [ $# -gt 0 ]; do
	case "$1" in
	--generate) mode=generate ;;
	--password-file) mode=file file=${2:?--password-file needs a path}; shift ;;
	--dry-run) DRY_RUN=1 ;;
	-h | --help)
		sed -n '2,/^set -euo/p' "$0" | sed -e '$d' -e 's/^# \{0,1\}//'
		exit 0
		;;
	*) die "unknown option $1 (see --help)" ;;
	esac
	shift
done
need_macos
[ -x "$WC_BIN" ] || [ "$DRY_RUN" = 1 ] || die "the server is not installed ($WC_BIN missing): run ./install-macos.sh"

pw='' gen=0
case $mode in
generate) pw=$(friendly_password) gen=1 ;;
file) pw=$(read_password_file "$file") ;;
ask)
	if [ -t 0 ] && [ -e /dev/tty ]; then
		ask_password
		pw=$WC_PW gen=$WC_PW_GEN
	else
		IFS= read -r pw || true
		pw=$(trim "$pw")
	fi
	;;
esac
check_password "$pw" || die "the password must be 4 to 128 characters"

set_password "$pw"
if [ $gen = 1 ]; then
	remember_generated "$pw"
	say "New password: ${WC_B}$pw${WC_R}"
	say "(also kept in $WC_DIR/password.txt, readable only by you)"
else
	say "Password set."
fi
say "Tell your friends; anyone already playing stays connected until they leave."
