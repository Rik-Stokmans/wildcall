#!/bin/bash
# Stops the Wildcall world server on this Mac and removes its launchd agent.
#
#   ./uninstall-macos.sh                # keeps the world, password and logs (reinstall to resume)
#   ./uninstall-macos.sh --purge        # also deletes them (asks first; --yes skips the question)
#   ./uninstall-macos.sh --dry-run      # print what it would do
#
# Remember to remove the port forward on your router too.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"

purge=0 yes=0
while [ $# -gt 0 ]; do
	case "$1" in
	--purge) purge=1 ;;
	--yes | -y) yes=1 ;;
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
port=$(wc_port)
[ "$DRY_RUN" = 1 ] && say "${WC_B}Dry run${WC_R}: nothing is changed."

if [ "$DRY_RUN" = 1 ] || agent_loaded; then
	step "Stopping the server (it saves the world first)"
	agent_stop
fi
if [ -f "$WC_PLIST" ] || [ "$DRY_RUN" = 1 ]; then
	step "Removing $WC_PLIST"
	run rm -f "$WC_PLIST"
fi

if [ $purge = 1 ]; then
	if [ -d "$WC_DIR" ] || [ "$DRY_RUN" = 1 ]; then
		if [ $yes = 0 ] && [ "$DRY_RUN" != 1 ]; then
			[ -t 0 ] || die "--purge deletes the world and the password; add --yes to do it without a question"
			printf 'Delete %s (the world, the password, the logs)? [y/N] ' "$WC_DIR"
			read -r ans </dev/tty || ans=n
			case "$ans" in [yY]*) ;; *) die "kept everything in $WC_DIR" ;; esac
		fi
		step "Deleting $WC_DIR"
		run rm -rf "$WC_DIR"
	fi
	say "The Wildcall server is gone from this Mac."
else
	say "The Wildcall server is stopped and will not start again."
	if [ -d "$WC_DIR" ]; then
		say "Kept $WC_DIR (the world, the password, the logs): ./install-macos.sh picks it up again;"
		say "./uninstall-macos.sh --purge deletes it."
	fi
fi
say "Remember to remove the port forward (TCP $port) on your router."
