#!/bin/bash
# Installs the Wildcall world server on this Mac (the Mac mini) as a launchd
# LaunchAgent that starts at login and restarts if it stops (docs/contract.md MP.9).
#
#   ./install-macos.sh                      # from a checkout (builds with Go) or from the
#                                           # dist bundle (uses the wildcall-darwin-* binary)
#   ./install-macos.sh --binary ./wildcall  # use this binary
#   ./install-macos.sh --dry-run            # print what it would do, change nothing
#
# Options:
#   --binary PATH          the wildcall binary to install (else: build, or the bundle's)
#   --port N               TCP port to listen on (default 47800, or what the last install used)
#   --bind ADDR            address to listen on (default: all interfaces). Use 127.0.0.1 when
#                          the server sits behind a Cloudflare Tunnel or another reverse proxy
#   --name TEXT            the server's name friends see (default "Wildcall")
#   --seed WORD            world seed for a new server (only before the first start: the
#                          world is kept after that; --purge an old one for a new world)
#   --max-players N        1-16 (default 8)
#   --password-file FILE   take the password from FILE's first line
#   --generate-password    make up a new password (e.g. heron-maple-427) and show it
#   --keep-password        keep the current password (the default when there is one and
#                          nobody is at the keyboard)
#   --no-start             install everything but do not start the server
#   --dry-run              change nothing; print the steps
#
# Re-running it updates the binary and the settings; the world, the password (unless
# you change it) and the logs stay. It needs no administrator rights.
#
# Why a LaunchAgent and not a LaunchDaemon: an agent runs as you, needs no sudo and
# keeps its files in your Library. It runs while you are logged in, so let the Mac mini
# log in automatically (System Settings → Users & Groups → Automatically log in as).
# To run it without anyone logged in instead, copy the plist this script writes to
# /Library/LaunchDaemons (owner root, mode 644), add a UserName key with your user and
# load it with: sudo launchctl bootstrap system /Library/LaunchDaemons/net.wildcall.server.plist
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=lib.sh
. "$here/lib.sh"

opt_bind='' opt_bin='' opt_port='' opt_name='' opt_seed='' opt_max='' opt_pwfile=''
opt_gen=0 opt_keep=0 opt_start=1
while [ $# -gt 0 ]; do
	case "$1" in
	--binary) opt_bin=${2:?--binary needs a path}; shift ;;
	--bind) opt_bind=${2:?--bind needs an address}; shift ;;
	--port) opt_port=${2:?--port needs a number}; shift ;;
	--name) opt_name=${2?--name needs text}; shift ;;
	--seed) opt_seed=${2:?--seed needs a word}; shift ;;
	--max-players) opt_max=${2:?--max-players needs a number}; shift ;;
	--password-file) opt_pwfile=${2:?--password-file needs a path}; shift ;;
	--generate-password) opt_gen=1 ;;
	--keep-password) opt_keep=1 ;;
	--no-start) opt_start=0 ;;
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
[ $((opt_gen + opt_keep)) -le 1 ] || die "choose one of --generate-password and --keep-password"
[ -z "$opt_pwfile" ] || [ $((opt_gen + opt_keep)) -eq 0 ] || die "--password-file goes alone"

# Settings: what was asked now, else what the last install used, else the defaults.
port=${opt_port:-$(wc_port)}
name=${opt_name:-$(conf_get NAME)}
maxp=${opt_max:-$(conf_get MAX_PLAYERS)}
maxp=${maxp:-8}
seed=$opt_seed
# The seed only makes the first world; afterwards the state dir holds it.
if [ -n "$seed" ] && [ -f "$WC_DIR/server.json" ]; then
	die "this server already has its world. For a new world, uninstall with --purge first (or keep
  the old one: move $WC_DIR away), then install with --seed again."
fi
case "$port" in '' | *[!0-9]*) die "--port must be a number" ;; esac
[ "$port" -ge 1 ] && [ "$port" -le 65535 ] || die "--port must be 1-65535"
case "$maxp" in '' | *[!0-9]*) die "--max-players must be a number" ;; esac
[ "$maxp" -ge 1 ] && [ "$maxp" -le 16 ] || die "--max-players must be 1-16"
name=$(printf '%s' "$name" | tr -d '\r\n')

[ "$DRY_RUN" = 1 ] && say "${WC_B}Dry run${WC_R}: nothing is changed."
say "Wildcall world server → $WC_DIR"

# --- 1. The binary ------------------------------------------------------------------
case "$(uname -m)" in
arm64) arch=darwin-arm64 ;;
x86_64) arch=darwin-x64 ;;
*) arch=unknown ;;
esac
tmpdir=$(mktemp -d "${TMPDIR:-/tmp}/wildcall-install.XXXXXX")
trap 'rm -rf "$tmpdir"' EXIT
repo=$(cd "$here/../.." 2>/dev/null && pwd || true)
src=''
if [ -n "$opt_bin" ]; then
	src=$opt_bin
elif [ -f "$repo/go.mod" ] && grep -q 'module github.com/Rik-Stokmans/wildcall' "$repo/go.mod" && command -v go >/dev/null 2>&1; then
	step "Building the server from $repo"
	if [ "$DRY_RUN" = 1 ]; then
		run go build -trimpath -ldflags "-s -w" -o "$tmpdir/wildcall" ./cmd/wildcall
		: >"$tmpdir/wildcall"
	else
		(cd "$repo" && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$tmpdir/wildcall" ./cmd/wildcall) ||
			die "go build failed"
	fi
	src=$tmpdir/wildcall
else
	for c in "$here/wildcall-$arch" "$here/wildcall" "./wildcall-$arch" "./wildcall"; do
		if [ -f "$c" ]; then
			src=$c
			break
		fi
	done
	[ -n "$src" ] || die "no wildcall binary here and no Go to build one. Build it on another Mac with
  tools/server/build-server.sh, copy dist/wildcall-server-macos over (scp -r) and run this script from there,
  or give --binary <path>."
fi
[ -f "$src" ] || die "no such file: $src"
if [ "$DRY_RUN" != 1 ]; then
	[ -x "$src" ] || chmod +x "$src" 2>/dev/null || true
	ver=$("$src" -version 2>/dev/null) || die "$src does not run on this Mac (wrong architecture? this Mac is $arch)"
	say "    $ver"
fi

# --- 2. Stop a running server (an update) ---------------------------------------------
if [ "$DRY_RUN" = 1 ] || agent_loaded; then
	step "Stopping the running server (it saves the world first)"
	agent_stop
fi

# --- 3. Files -------------------------------------------------------------------------
step "Installing to $WC_DIR"
run mkdir -p "$WC_DIR/bin" "$WC_LOGS"
run chmod 700 "$WC_DIR"
run install -m 755 "$src" "$WC_BIN"
# A binary that came through a browser carries the quarantine flag; launchd would refuse it.
run xattr -d com.apple.quarantine "$WC_BIN" 2>/dev/null || true
# Keep the log from growing without end: start a new one past 10 MB (one old one kept).
if [ -f "$WC_LOG" ] && [ "$(wc -c <"$WC_LOG" | tr -d ' ')" -gt 10485760 ]; then
	run mv -f "$WC_LOG" "$WC_LOG.1"
fi
conf_write "PORT=$port" "NAME=$name" "MAX_PLAYERS=$maxp" "LABEL=$WC_LABEL" "INSTALLED=$(date '+%Y-%m-%d %H:%M:%S')"

# --- 4. The password -------------------------------------------------------------------
have_pw=0
[ -f "$WC_DIR/auth.json" ] && have_pw=1
new_pw='' gen=0
if [ -n "$opt_pwfile" ]; then
	new_pw=$(read_password_file "$opt_pwfile")
	check_password "$new_pw" || die "the password in $opt_pwfile must be 4 to 128 characters"
elif [ $opt_gen = 1 ]; then
	new_pw=$(friendly_password) gen=1
	if [ "$DRY_RUN" = 1 ]; then new_pw='<made up>'; fi
elif [ $opt_keep = 1 ]; then
	[ $have_pw = 1 ] || [ "$DRY_RUN" = 1 ] || die "--keep-password: there is no password yet"
elif [ "$DRY_RUN" = 1 ]; then
	say "[dry-run] would ask for a password, or keep the current one"
elif [ -t 0 ] && [ -e /dev/tty ]; then
	if [ $have_pw = 1 ]; then
		printf 'A password is already set. Keep it? [Y/n] '
		read -r ans </dev/tty || ans=y
		case "$ans" in [nN]*) ask_password; new_pw=$WC_PW gen=$WC_PW_GEN ;; esac
	else
		ask_password
		new_pw=$WC_PW gen=$WC_PW_GEN
	fi
elif [ $have_pw = 0 ]; then
	new_pw=$(friendly_password) gen=1 # nobody to ask: make one up and show it below
fi
if [ -n "$new_pw" ]; then
	step "Setting the password"
	set_password "$new_pw"
	if [ $gen = 1 ]; then remember_generated "$new_pw"; fi
fi

# --- 5. The LaunchAgent ----------------------------------------------------------------
listen=":$port"
if [ -n "$opt_bind" ]; then
	case "$opt_bind" in *:*) listen="[$opt_bind]:$port" ;; *) listen="$opt_bind:$port" ;; esac
fi
args=(-server -listen "$listen" -state "$WC_DIR" -max-players "$maxp")
[ -n "$name" ] && args+=(-name "$name")
[ -n "$seed" ] && args+=(-seed "$seed")
plist_args=$(printf '\t\t<string>%s</string>\n' "$(xml "$WC_BIN")")
for a in "${args[@]}"; do
	plist_args+=$'\n'$(printf '\t\t<string>%s</string>' "$(xml "$a")")
done
plist=$(
	cat <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- Wildcall world server. Written by tools/server/install-macos.sh; re-run it to change. -->
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>$(xml "$WC_LABEL")</string>
	<key>ProgramArguments</key>
	<array>
$plist_args
	</array>
	<key>WorkingDirectory</key>
	<string>$(xml "$WC_DIR")</string>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>10</integer>
	<key>ExitTimeOut</key>
	<integer>10</integer>
	<!-- Low priority: it gives way to anything else on the Mac. Not ProcessType
	     Background: that throttles timers, and the world ticks ten times a second. -->
	<key>Nice</key>
	<integer>5</integer>
	<key>LowPriorityIO</key>
	<true/>
	<key>ProcessType</key>
	<string>Standard</string>
	<key>StandardOutPath</key>
	<string>$(xml "$WC_LOG")</string>
	<key>StandardErrorPath</key>
	<string>$(xml "$WC_LOG")</string>
</dict>
</plist>
EOF
)
step "Writing $WC_PLIST"
if [ "$DRY_RUN" = 1 ]; then
	printf '%s\n' "$plist" | sed 's/^/    /'
else
	mkdir -p "$WC_AGENTS"
	printf '%s\n' "$plist" >"$WC_PLIST.tmp.$$"
	plutil -lint -s "$WC_PLIST.tmp.$$" || die "the plist did not come out right"
	mv -f "$WC_PLIST.tmp.$$" "$WC_PLIST"
	chmod 644 "$WC_PLIST"
fi

# --- 6. Start ----------------------------------------------------------------------------
if [ $opt_start = 0 ]; then
	if [ -n "$new_pw" ] && [ $gen = 1 ]; then
		say "  Password: ${WC_B}$new_pw${WC_R} (made up for you; also in $WC_DIR/password.txt)"
	fi
	say "Not started (--no-start). Start it with: launchctl bootstrap $WC_DOMAIN \"$WC_PLIST\""
	exit 0
fi
step "Starting the server"
logsize=0
[ -f "$WC_LOG" ] && logsize=$(wc -c <"$WC_LOG" | tr -d ' ')
if ! run "$WC_LAUNCHCTL" bootstrap "$WC_DOMAIN" "$WC_PLIST"; then
	die "launchctl could not load the agent. Over SSH with nobody logged in on the Mac's screen there is
  no '$WC_DOMAIN' session: log in on the Mac (or turn on automatic login) and run this again."
fi
if [ "$DRY_RUN" != 1 ]; then
	listening=''
	i=0
	while [ $i -lt 120 ]; do # up to 30 s: the first start builds the world
		# (launchd creates the log only when the server starts: it may not exist yet)
		listening=$(tail -c +"$((logsize + 1))" "$WC_LOG" 2>/dev/null | sed -n 's/^WILDCALL_SERVER_LISTENING //p' | tail -n 1 || true)
		[ -n "$listening" ] && break
		if ! agent_pid >/dev/null && [ $i -gt 8 ] && [ "$(agent_field 'last exit code')" != "(never exited)" ]; then
			break # it exited; launchd will retry, but something is wrong
		fi
		sleep 0.25
		i=$((i + 1))
	done
	if [ -z "$listening" ]; then
		say "The server did not report that it is listening. The last lines of its log:"
		tail -n 20 "$WC_LOG" 2>/dev/null | sed 's/^/    /'
		die "see $WC_LOG"
	fi
	say "    listening on $listening (pid $(agent_pid || echo '?'))"
	srvpw=$(tail -c +"$((logsize + 1))" "$WC_LOG" | sed -n 's/^WILDCALL_SERVER_PASSWORD //p' | tail -n 1 || true)
	if [ -n "$srvpw" ] && [ -z "$new_pw" ]; then
		new_pw=$srvpw gen=1
	fi
fi

# --- 7. What now -------------------------------------------------------------------------
# the other scripts sit next to this one (./ when run from here, else their path)
sd=$here
[ "$(pwd -P)" = "$(cd "$here" && pwd -P)" ] && sd=.
say ""
say "${WC_B}The Wildcall server is running${WC_R} and starts again by itself after a restart or a crash."
if [ -n "$new_pw" ] && [ $gen = 1 ]; then
	say ""
	say "  Password: ${WC_B}$new_pw${WC_R}"
	say "  (made up for you; it is also in $WC_DIR/password.txt until you set your own"
	say "   with $sd/set-password.sh)"
elif [ -n "$new_pw" ]; then
	say "  Password: the one you just typed."
else
	say "  Password: unchanged."
fi
friends_help "$port"
say ""
power_check
firewall_check "$WC_BIN"
say ""
say "Check on it: $sd/status.sh   Follow the log: $sd/logs.sh   New password: $sd/set-password.sh"
say "Remove it:   $sd/uninstall-macos.sh (keeps the world; --purge removes everything)"
