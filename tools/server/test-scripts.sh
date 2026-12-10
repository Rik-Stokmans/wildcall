#!/bin/bash
# Round-trip test of the Mac mini scripts on this machine, in a temporary HOME, so
# the real ~/Library is never touched:
#
#   tools/server/test-scripts.sh                 # launchd is played by a fake launchctl
#   tools/server/test-scripts.sh --real-launchd  # the real launchctl, with a throw-away
#                                                # label and the plist in the temp HOME
#   WILDCALL_TEST_PORT=47890 tools/server/test-scripts.sh
#
# It builds the engine and the bot client from this checkout, then: dry-run install
# (changes nothing) → install (generated password) → status → bots play → set a new
# password (old one refused, new one works) → logs → reinstall keeping the password →
# a second --seed is refused → uninstall (keeps the world) → reinstall → uninstall
# --purge. It stops everything it starts.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
[ "$(uname -s)" = Darwin ] || {
	echo "skip: macOS only"
	exit 0
}

real=0
[ "${1:-}" = --real-launchd ] && real=1
port=${WILDCALL_TEST_PORT:-47891}
work=$(mktemp -d "${TMPDIR:-/tmp}/wc-scripts-test.XXXXXX")
label="net.wildcall.server.test$$"
real_home=$HOME
# Build first, with the real HOME (Go's caches live there).
echo "building the engine and the bot client…"
(cd "$repo" && go build -o "$work/wildcall" ./cmd/wildcall && go build -o "$work/botclient" ./tools/server/botclient)
export HOME="$work/home"
mkdir -p "$HOME"
export WILDCALL_LABEL=$label
dir="$HOME/Library/Application Support/WildcallServer"
plist="$HOME/Library/LaunchAgents/$label.plist"
pass=0

ok() {
	pass=$((pass + 1))
	printf '  ok  %s\n' "$*"
}
fail() {
	printf 'FAIL  %s\n' "$*" >&2
	[ -f "$dir/logs/server.log" ] && tail -n 20 "$dir/logs/server.log" | sed 's/^/      log: /' >&2
	exit 1
}

cleanup() {
	"${WILDCALL_LAUNCHCTL:-launchctl}" bootout "gui/$(id -u)/$label" >/dev/null 2>&1 || true
	if [ -f "$work/fake/pid" ]; then kill "$(cat "$work/fake/pid")" 2>/dev/null || true; fi
	[ -n "${botpid:-}" ] && kill "$botpid" 2>/dev/null || true
	chmod -R u+w "$work" 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

# The fake launchctl: bootstrap starts the plist's program (stdout/stderr to its log),
# bootout stops it, print reports it - enough of launchd for the scripts.
mkdir -p "$work/fake"
cat >"$work/fake/launchctl" <<'EOF'
#!/bin/bash
state=$(dirname "$0")
echo "launchctl $*" >>"$state/calls.log"
alive() { [ -f "$state/pid" ] && kill -0 "$(cat "$state/pid")" 2>/dev/null; }
case "$1" in
print)
	[ -f "$state/loaded" ] || { echo "Could not find service" >&2; exit 113; }
	if alive; then printf '\tstate = running\n\tpid = %s\n\tlast exit code = (never exited)\n' "$(cat "$state/pid")"
	else printf '\tstate = not running\n\tlast exit code = 1\n'; fi ;;
bootstrap)
	[ -f "$state/loaded" ] && { echo "Bootstrap failed: 5: Input/output error" >&2; exit 5; }
	p=$3 args=() i=0
	while v=$(plutil -extract "ProgramArguments.$i" raw -o - "$p" 2>/dev/null); do args+=("$v"); i=$((i + 1)); done
	out=$(plutil -extract StandardOutPath raw -o - "$p")
	cd "$(plutil -extract WorkingDirectory raw -o - "$p")" || exit 1
	nohup "${args[@]}" >>"$out" 2>&1 </dev/null &
	echo $! >"$state/pid"
	: >"$state/loaded" ;;
bootout)
	[ -f "$state/loaded" ] || exit 3
	if alive; then
		pid=$(cat "$state/pid"); kill "$pid"
		for _ in $(seq 1 40); do kill -0 "$pid" 2>/dev/null || break; sleep 0.25; done
	fi
	rm -f "$state/loaded" "$state/pid" ;;
*) echo "fake launchctl: $1 not supported" >&2; exit 64 ;;
esac
EOF
chmod +x "$work/fake/launchctl"
if [ $real = 0 ]; then
	export WILDCALL_LAUNCHCTL="$work/fake/launchctl"
	echo "launchd: fake ($WILDCALL_LAUNCHCTL)"
else
	echo "launchd: real, label $label (plist in the temporary HOME)"
fi

bots() { # bots PASSWORD SECONDS N [extra…]
	local pw=$1 s=$2 n=$3
	shift 3
	WILDCALL_PASSWORD=$pw "$work/botclient" -addr "127.0.0.1:$port" -n "$n" -seconds "$s" -quiet -stagger 0.1 "$@"
}

echo "1. dry run"
out=$("$here/install-macos.sh" --dry-run --binary "$work/wildcall" --port "$port" </dev/null)
[ ! -e "$HOME/Library" ] || fail "--dry-run created $HOME/Library"
grep -q "bootstrap" <<<"$out" || fail "dry run does not show the bootstrap step"
grep -q -- "<string>:$port</string>" <<<"$out" || fail "dry run does not show the plist"
out=$("$here/install-macos.sh" --dry-run --binary "$work/wildcall" </dev/null)
grep -q -- "<string>:47800</string>" <<<"$out" || fail "a fresh install does not default to port 47800"
[ ! -e "$HOME/Library" ] || fail "--dry-run created $HOME/Library"
ok "dry run printed the plan (default port 47800) and changed nothing"

echo "2. install (generated password)"
out=$("$here/install-macos.sh" --binary "$work/wildcall" --port "$port" --name "Test & <valley>" --seed testworld --generate-password </dev/null 2>&1) ||
	fail "install failed: $out"
[ -f "$plist" ] || fail "no plist"
plutil -lint -s "$plist" || fail "plist does not lint"
[ "$(plutil -extract Label raw -o - "$plist")" = "$label" ] || fail "label"
[ "$(plutil -extract ProgramArguments.2 raw -o - "$plist")" = "-listen" ] || fail "arguments: $(plutil -p "$plist")"
grep -q '<string>Test &amp; &lt;valley&gt;</string>' "$plist" || fail "the name is not escaped in the plist"
[ "$(plutil -extract KeepAlive raw -o - "$plist")" = true ] && [ "$(plutil -extract RunAtLoad raw -o - "$plist")" = true ] || fail "KeepAlive/RunAtLoad"
[ -x "$dir/bin/wildcall" ] || fail "binary not installed"
[ "$(stat -f %Lp "$dir/auth.json")" = 600 ] || fail "auth.json is not 0600"
pw=$(head -n 1 "$dir/password.txt")
[[ "$pw" =~ ^[a-z]+-[a-z]+-[0-9]{3}$ ]] || fail "generated password looks odd: $pw"
grep -q "Password: .*$pw" <<<"$out" || fail "the generated password was not shown"
grep -q "listening on" <<<"$out" || fail "install did not see the server listen"
grep -q "Port .*$port\|TCP port $port" <<<"$out" || fail "no port-forward instructions"
ok "installed, plist valid, password generated ($pw) and shown, server listening"

echo "3. status and bots"
"$here/status.sh" >"$work/status.txt" || fail "status says not running: $(cat "$work/status.txt")"
grep -q "TCP $port is open" "$work/status.txt" || fail "status: port"
grep -q "nobody connected" "$work/status.txt" || fail "status: players"
bots "$pw" 6 2 >"$work/bots.txt" 2>&1 &
botpid=$!
sleep 3
"$here/status.sh" >"$work/status.txt" || true
grep -q "Players: *2 connected, from: 127.0.0.1 (2)" "$work/status.txt" || fail "status does not count the 2 bots: $(cat "$work/status.txt")"
wait $botpid || fail "bots: $(cat "$work/bots.txt")"
botpid=''
grep -q "linked 2, refused 0, failed 0, dropped 0 of 2: OK" "$work/bots.txt" || fail "bots: $(cat "$work/bots.txt")"
ok "status sees the server and 2 players; the bots played"

echo "4. set a new password"
out=$(printf 'new-secret-99\n' | "$here/set-password.sh") || fail "set-password: $out"
grep -q "Password set" <<<"$out" || fail "set-password said: $out"
[ ! -f "$dir/password.txt" ] || fail "password.txt still there after setting one"
bots "$pw" 1 1 >"$work/bots.txt" 2>&1 && fail "the old password still works"
grep -q "refused: password" "$work/bots.txt" || fail "old password: $(cat "$work/bots.txt")"
sleep 1.2 # the server's back-off after one wrong password
bots new-secret-99 1 1 >"$work/bots.txt" 2>&1 || fail "the new password does not work: $(cat "$work/bots.txt")"
out=$("$here/set-password.sh" --generate) || fail "set-password --generate"
gen=$(head -n 1 "$dir/password.txt")
grep -q "$gen" <<<"$out" || fail "generated password not shown"
printf '  pw2\n' | "$here/set-password.sh" >/dev/null 2>&1 && fail "a 3-character password was accepted"
printf 'new-secret-99\n' | "$here/set-password.sh" >/dev/null
ok "set-password: typed (old refused, new works), generated, too short refused"

echo "5. logs"
"$here/logs.sh" --no-follow -n 5 | grep -q . || fail "logs.sh printed nothing"
ok "logs.sh"

echo "6. reinstall (update) keeping the password; a second --seed is refused"
"$here/install-macos.sh" --binary "$work/wildcall" --seed other </dev/null >/dev/null 2>&1 && fail "a second --seed was accepted"
out=$("$here/install-macos.sh" --binary "$work/wildcall" --keep-password </dev/null) || fail "reinstall: $out"
grep -q -- "<string>:$port</string>" "$plist" || fail "the port was not remembered"
grep -q "Test &amp; &lt;valley&gt;" "$plist" || fail "the name was not remembered"
grep -q -- "-seed" "$plist" && fail "-seed is still in the plist of an existing world"
grep -q "Password: unchanged" <<<"$out" || fail "reinstall: $out"
bots new-secret-99 1 1 >"$work/bots.txt" 2>&1 || fail "after reinstall: $(cat "$work/bots.txt")"
ok "reinstall kept port, name, world and password"

echo "7. uninstall (keep), reinstall, uninstall --purge"
"$here/uninstall-macos.sh" </dev/null >/dev/null || fail "uninstall"
[ ! -f "$plist" ] || fail "plist still there"
[ -f "$dir/auth.json" ] && [ -f "$dir/server.json" ] || fail "uninstall did not keep the state"
"$here/status.sh" >/dev/null 2>&1 && fail "status says running after uninstall"
"$here/install-macos.sh" --binary "$work/wildcall" </dev/null >/dev/null || fail "install after uninstall"
bots new-secret-99 1 1 >/dev/null 2>&1 || fail "the kept password does not work after reinstall"
"$here/uninstall-macos.sh" --purge </dev/null >/dev/null 2>&1 && fail "--purge without --yes and without a terminal went ahead"
"$here/uninstall-macos.sh" --purge --yes </dev/null >/dev/null || fail "uninstall --purge"
[ ! -e "$dir" ] && [ ! -f "$plist" ] || fail "purge left files"
"${WILDCALL_LAUNCHCTL:-launchctl}" print "gui/$(id -u)/$label" >/dev/null 2>&1 && fail "the agent is still loaded"
ok "uninstall keeps the world, reinstall resumes it, --purge removes everything"

echo "8. install from a bundle (no Go: the binary next to the scripts)"
case "$(uname -m)" in arm64) arch=darwin-arm64 ;; *) arch=darwin-x64 ;; esac
mkdir -p "$work/x/y/bundle"
cp "$here"/install-macos.sh "$here"/uninstall-macos.sh "$here"/status.sh "$here"/lib.sh "$work/x/y/bundle/"
cp "$work/wildcall" "$work/x/y/bundle/wildcall-$arch"
out=$(cd "$work/x/y/bundle" && ./install-macos.sh --port "$port" --generate-password </dev/null 2>&1) || fail "bundle install: $out"
grep -q "Building" <<<"$out" && fail "the bundle install tried to build"
cmp -s "$work/wildcall" "$dir/bin/wildcall" || fail "the bundle's binary was not installed"
"$work/x/y/bundle/status.sh" >/dev/null || fail "bundle install: not running"
"$work/x/y/bundle/uninstall-macos.sh" --purge --yes >/dev/null || fail "bundle uninstall"
ok "a bundle installs its own wildcall-$arch"

[ ! -e "$real_home/Library/LaunchAgents/$label.plist" ] || fail "something wrote to the real LaunchAgents"
ok "the real ~/Library/LaunchAgents was not touched"
echo "all $pass checks passed"
