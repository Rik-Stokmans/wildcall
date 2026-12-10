# shellcheck shell=bash
# Shared by the Wildcall world-server scripts in this folder (docs/contract.md MP.9).
# Written for the bash 3.2 that ships with macOS: no associative arrays, no ${x,,}.
#
# Everything is relative to $HOME, so a test can run the whole install/uninstall
# round-trip in a temporary HOME. Overrides (for tests and odd setups):
#
#   WILDCALL_SERVER_DIR   install + state dir (default ~/Library/Application Support/WildcallServer)
#   WILDCALL_LABEL        launchd label (default net.wildcall.server)
#   WILDCALL_LAUNCHCTL    the launchctl to call (default launchctl; tests use a fake)

WC_LABEL="${WILDCALL_LABEL:-net.wildcall.server}"
WC_DIR="${WILDCALL_SERVER_DIR:-$HOME/Library/Application Support/WildcallServer}"
WC_BIN="$WC_DIR/bin/wildcall"
WC_LOGS="$WC_DIR/logs"
WC_LOG="$WC_LOGS/server.log"
WC_CONF="$WC_DIR/install.conf"
WC_AGENTS="$HOME/Library/LaunchAgents"
WC_PLIST="$WC_AGENTS/$WC_LABEL.plist"
WC_LAUNCHCTL="${WILDCALL_LAUNCHCTL:-launchctl}"
WC_DOMAIN="gui/$(id -u)"
WC_DEFAULT_PORT=47800
DRY_RUN=${DRY_RUN:-0}

if [ -t 1 ]; then
	WC_B=$(printf '\033[1m') WC_D=$(printf '\033[2m') WC_R=$(printf '\033[0m')
else
	WC_B='' WC_D='' WC_R=''
fi

say() { printf '%s\n' "$*"; }
step() { printf '%s==>%s %s\n' "$WC_B" "$WC_R" "$*"; }
warn() { printf '%sNote:%s %s\n' "$WC_B" "$WC_R" "$*"; }
die() {
	printf 'Error: %s\n' "$*" >&2
	exit 1
}

# run CMD ARGS…: runs it, or with --dry-run only prints it.
run() {
	if [ "$DRY_RUN" = 1 ]; then
		printf '%s[dry-run]%s' "$WC_D" "$WC_R"
		printf ' %q' "$@"
		printf '\n'
		return 0
	fi
	"$@"
}

need_macos() {
	[ "$(uname -s)" = Darwin ] || die "this script is for macOS (the Mac mini). On other systems run 'wildcall -server' yourself."
}

# conf_get KEY: the value stored by the install script (empty when none).
conf_get() {
	[ -f "$WC_CONF" ] || return 0
	sed -n "s/^$1=//p" "$WC_CONF" | tail -n 1
}

# conf_write KEY=VALUE…: replaces the whole file.
conf_write() {
	local tmp
	if [ "$DRY_RUN" = 1 ]; then
		printf '%s[dry-run]%s write %s:%s\n' "$WC_D" "$WC_R" "$WC_CONF" "$(printf ' %s' "$@")"
		return 0
	fi
	tmp="$WC_CONF.tmp.$$"
	: >"$tmp"
	chmod 600 "$tmp"
	local kv
	for kv in "$@"; do
		printf '%s\n' "$kv" | tr -d '\r' | head -n 1 >>"$tmp"
	done
	mv -f "$tmp" "$WC_CONF"
}

wc_port() {
	local p
	p=$(conf_get PORT)
	printf '%s\n' "${p:-$WC_DEFAULT_PORT}"
}

# agent_loaded: true when launchd knows the job.
agent_loaded() { "$WC_LAUNCHCTL" print "$WC_DOMAIN/$WC_LABEL" >/dev/null 2>&1; }

# agent_field NAME: a top-level field of `launchctl print` ("state", "pid", "last exit code").
agent_field() {
	"$WC_LAUNCHCTL" print "$WC_DOMAIN/$WC_LABEL" 2>/dev/null |
		awk -v k="$1" -F' = ' '{ sub(/^[ \t]+/, "", $1) } $1 == k { print $2; exit }'
}

agent_pid() {
	local pid
	pid=$(agent_field pid)
	case "$pid" in '' | *[!0-9]*) return 1 ;; esac
	printf '%s\n' "$pid"
}

# agent_stop: unload the job (it stops the server: SIGTERM, then the server saves).
agent_stop() {
	if [ "$DRY_RUN" != 1 ] && ! agent_loaded; then
		return 0
	fi
	run "$WC_LAUNCHCTL" bootout "$WC_DOMAIN/$WC_LABEL" 2>/dev/null || true
	[ "$DRY_RUN" = 1 ] && return 0
	# bootout returns before the process is gone; give it the server's 5 s to save.
	local i=0
	while agent_loaded && [ $i -lt 40 ]; do
		sleep 0.25
		i=$((i + 1))
	done
}

# lan_ip: the Mac's address on the home network (what the router forwards to).
lan_ip() {
	local ifc ip
	ifc=$(route -n get default 2>/dev/null | awk '/interface:/ { print $2; exit }')
	for i in $ifc en0 en1 en2; do
		ip=$(ipconfig getifaddr "$i" 2>/dev/null) || continue
		if [ -n "$ip" ]; then
			printf '%s\n' "$ip"
			return 0
		fi
	done
	return 1
}

# tailscale_ip: the Mac's Tailscale address, when Tailscale runs.
tailscale_ip() {
	local ts
	for ts in tailscale /Applications/Tailscale.app/Contents/MacOS/Tailscale; do
		if command -v "$ts" >/dev/null 2>&1; then
			"$ts" ip -4 2>/dev/null | head -n 1
			return 0
		fi
	done
	return 1
}

# port_open PORT: something accepts connections on this Mac's port.
port_open() { nc -z -G 2 127.0.0.1 "$1" >/dev/null 2>&1; }

# xml TEXT: escaped for a plist string.
xml() { printf '%s' "$1" | sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g'; }

# check_password PW: the server's rule (linkauth.CheckPassword): 4-128 bytes after trimming.
check_password() {
	local n
	n=$(printf '%s' "$1" | LC_ALL=C wc -c | tr -d ' ')
	[ "$n" -ge 4 ] && [ "$n" -le 128 ]
}

# trim TEXT
trim() { printf '%s' "$1" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//'; }

# rand_below N: a random number 0..N-1 from /dev/urandom.
rand_below() {
	local r
	r=$(od -An -N4 -tu4 /dev/urandom | tr -d ' ')
	printf '%s\n' $((r % $1))
}

# friendly_password: a bird, a tree and a number, e.g. heron-maple-427 (about 23
# bits; the server's per-address back-off and block make that slow to guess - set a
# longer one with set-password.sh if you prefer).
WC_BIRDS="auk avocet bittern blackcap bunting buzzard chaffinch chiffchaff chough coot
cormorant crake crane crossbill cuckoo curlew dipper diver dotterel dove dunlin dunnock
eagle egret eider falcon fieldfare finch firecrest flycatcher gannet garganey godwit
goldcrest goldfinch goosander goose goshawk grebe greenfinch greenshank grouse guillemot
harrier hawfinch heron hobby hoopoe jackdaw jay kestrel kingfisher kite kittiwake knot
lapwing linnet magpie mallard martin merlin moorhen nightjar nuthatch oriole osprey ouzel
owl oystercatcher partridge pipit plover puffin quail rail raven redpoll redshank redstart
redwing robin rook ruff sanderling sandpiper scoter shag shelduck shrike siskin skylark
smew snipe sparrow spoonbill starling stint stonechat swallow swift teal tern thrush
treecreeper turnstone twite wagtail warbler waxwing wheatear whimbrel whinchat wigeon
woodcock woodlark wren wryneck yellowhammer"
WC_TREES="acacia alder almond apple ash aspen bay beech birch blackthorn box buckthorn
cedar cherry chestnut cypress damson dogwood elder elm fig fir gorse guelder hawthorn
hazel heather hemlock holly hornbeam juniper larch laurel lilac lime linden maple medlar
mulberry myrtle oak olive osier pear pine plane plum poplar quince rowan sallow sloe
spindle spruce sumac sycamore tamarisk walnut wayfaring whitebeam willow wisteria yew
bramble bracken clover cowslip foxglove harebell honeysuckle ivy meadowsweet
mistletoe nettle primrose sorrel thistle thyme violet yarrow"

pick_word() {
	# shellcheck disable=SC2086
	set -- $1
	local i
	i=$(rand_below $#)
	shift "$i"
	printf '%s\n' "$1"
}

friendly_password() {
	printf '%s-%s-%s\n' "$(pick_word "$WC_BIRDS")" "$(pick_word "$WC_TREES")" "$((100 + $(rand_below 900)))"
}

# set_password PW: hand it to the server binary (which stores only a verifier,
# never the password; a running server picks it up at the next connection).
set_password() {
	if [ "$DRY_RUN" = 1 ]; then
		printf '%s[dry-run]%s %q -server -set-password -state %q  (password on stdin)\n' "$WC_D" "$WC_R" "$WC_BIN" "$WC_DIR"
		return 0
	fi
	printf '%s\n' "$1" | "$WC_BIN" -server -set-password -state "$WC_DIR" >/dev/null ||
		die "the server did not accept the new password"
}

# remember_generated PW: keep a password the scripts made up in password.txt (0600),
# like the server does with one it generates, so status.sh --show-password can find it.
remember_generated() {
	[ "$DRY_RUN" = 1 ] && return 0
	(umask 077 && printf '%s\n' "$1" >"$WC_DIR/password.txt")
}

# ask_password: prompts twice with echo off on the terminal; an empty answer makes
# one up. Sets WC_PW (the password) and WC_PW_GEN (1 when made up).
ask_password() {
	local a b
	WC_PW='' WC_PW_GEN=0
	while :; do
		printf 'New password for your friends (Enter = make one up): ' >/dev/tty
		IFS= read -r -s a </dev/tty || die "no password given"
		printf '\n' >/dev/tty
		a=$(trim "$a")
		if [ -z "$a" ]; then
			WC_PW=$(friendly_password) WC_PW_GEN=1
			return 0
		fi
		if ! check_password "$a"; then
			say "It must be 4 to 128 characters. Try again." >/dev/tty
			continue
		fi
		printf 'Type it again: ' >/dev/tty
		IFS= read -r -s b </dev/tty || die "no password given"
		printf '\n' >/dev/tty
		if [ "$a" != "$(trim "$b")" ]; then
			say "Those were not the same. Try again." >/dev/tty
			continue
		fi
		WC_PW=$a
		return 0
	done
}

# read_password_file FILE: its first line, trimmed (like the server's -password-file).
read_password_file() {
	[ -r "$1" ] || die "cannot read $1"
	trim "$(head -n 1 "$1" | tr -d '\r')"
}

# friends_help PORT: how friends connect.
friends_help() {
	local port=$1 ip ts
	ip=$(lan_ip || true)
	ts=$(tailscale_ip || true)
	say ""
	say "${WC_B}Let your friends in${WC_R}"
	say "  1. On your router, forward ${WC_B}TCP port $port${WC_R} to this Mac (${ip:-its LAN address}), port $port."
	say "     (Router admin page → Port forwarding / Virtual server / NAT. Give the Mac a fixed"
	say "     address there too - a DHCP reservation - so the forward keeps pointing at it.)"
	say "  2. Find your public address: your router's status page shows its WAN/Internet IP,"
	say "     or open a 'what is my IP' site on this Mac. A home IP can change: a free dynamic-DNS"
	say "     name (many routers have this built in) gives friends a name that keeps working."
	say "  3. Friends open Wildcall → ${WC_B}Play with friends${WC_R} (on the title screen) and fill in:"
	if [ "$port" = "$WC_DEFAULT_PORT" ]; then
		say "       Server address:  <your public IP or DNS name>  (the :$port may be left out)"
	else
		say "       Server address:  <your public IP or DNS name>:$port"
	fi
	say "       Your name:       whatever they like"
	say "       Password:        the one you set (tell them yourself; the server never shows it)"
	if [ -n "$ip" ]; then
		say "  On your own network (same Wi-Fi) the address is simply ${WC_B}$ip:$port${WC_R}."
	fi
	if [ -n "$ts" ]; then
		say "  People on your Tailscale network can use ${WC_B}$ts:$port${WC_R} without any port forward."
	fi
}

# power_check: warn when the Mac would sleep (then nobody can reach the server).
power_check() {
	local sl
	sl=$(pmset -g 2>/dev/null | awk '$1 == "sleep" { print $2; exit }')
	if [ -n "$sl" ] && [ "$sl" != 0 ]; then
		warn "this Mac goes to sleep after $sl minute(s) idle, and a sleeping Mac cannot host."
		say "      System Settings → Energy: turn on 'Prevent automatic sleeping when the display is off'"
		say "      (or in Terminal: sudo pmset -a sleep 0). 'Start up automatically after a power"
		say "      failure' (sudo pmset -a autorestart 1) and automatic login keep it hosting after an outage."
	fi
}

# firewall_check BIN: the macOS firewall blocks incoming connections to new programs.
firewall_check() {
	local fw=/usr/libexec/ApplicationFirewall/socketfilterfw
	[ -x "$fw" ] || return 0
	if "$fw" --getglobalstate 2>/dev/null | grep -qi enabled; then
		warn "the macOS firewall is on. Allow the server once (and again after each update):"
		say "      sudo $fw --add \"$1\""
		say "      sudo $fw --unblockapp \"$1\""
		say "      (or click 'Allow' if macOS asks about incoming connections for 'wildcall')."
	fi
}
