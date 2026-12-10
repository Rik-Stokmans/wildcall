#!/bin/bash
# Builds the Wildcall server bundle for a Mac without Go: both Mac binaries plus these
# scripts, in dist/wildcall-server-macos/ (--tar: and a .tar.gz of it). Run it on the
# development Mac from anywhere in the checkout; copy the folder to the Mac mini and
# install there:
#
#   tools/server/build-server.sh
#   scp -r dist/wildcall-server-macos <mac-mini>:                 # e.g. its Tailscale name
#   ssh -t <mac-mini> 'cd wildcall-server-macos && ./install-macos.sh'
#
# (ssh -t gives the install a terminal, so it can ask for the password.)
#
# The binaries are the ordinary engine (cmd/wildcall); 'wildcall -server' is the world
# server. WILDCALL_BUILD=<text> names the build like the desktop app's build script;
# by default Go stamps the git revision. The friends' game must speak the same link
# protocol and build the same world: give them the app built from the same commit.
set -euo pipefail

tarball=0
case "${1:-}" in
--tar) tarball=1 ;; # also pack the folder into dist/wildcall-server-macos.tar.gz
'') ;;
*)
	echo "usage: build-server.sh [--tar]" >&2
	exit 2
	;;
esac

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
[ -f "$repo/go.mod" ] || {
	echo "Error: run this from a Wildcall checkout" >&2
	exit 1
}
command -v go >/dev/null 2>&1 || {
	echo "Error: Go is needed to build (https://go.dev/dl/)" >&2
	exit 1
}

out=$repo/dist/wildcall-server-macos
rm -rf "$out" "$repo/dist/wildcall-server-macos.tar.gz"
mkdir -p "$out"
# dist/ is build output: keep it out of git without touching the repository's .gitignore.
[ -f "$repo/dist/.gitignore" ] || printf '*\n' >"$repo/dist/.gitignore"

build=$(printf '%s' "${WILDCALL_BUILD:-}" | tr -cd '0-9A-Za-z._+-')
ldflags='-s -w'
[ -n "$build" ] && ldflags="$ldflags -X github.com/Rik-Stokmans/wildcall/internal/proto.BuildOverride=$build"

for t in darwin-arm64:arm64 darwin-x64:amd64; do
	key=${t%%:*} goarch=${t##*:}
	echo "==> wildcall-$key"
	(cd "$repo" && CGO_ENABLED=0 GOOS=darwin GOARCH=$goarch go build -trimpath -ldflags "$ldflags" -o "$out/wildcall-$key" ./cmd/wildcall)
done

for f in install-macos.sh uninstall-macos.sh status.sh logs.sh set-password.sh lib.sh README.md; do
	cp "$here/$f" "$out/$f"
done
chmod 755 "$out"/*.sh "$out"/wildcall-*

native=''
case "$(uname -m)" in arm64) native=darwin-arm64 ;; x86_64) native=darwin-x64 ;; esac
if [ "$(uname -s)" = Darwin ] && [ -n "$native" ]; then
	"$out/wildcall-$native" -version | sed 's/^/    /'
fi

echo
echo "Built $out:"
(cd "$out" && du -h -- * | sed 's/^/    /')
if [ "$tarball" = 1 ]; then
	(cd "$repo/dist" && tar -czf wildcall-server-macos.tar.gz wildcall-server-macos)
	echo "    and $repo/dist/wildcall-server-macos.tar.gz"
fi
echo
echo "Copy it to the Mac mini and install there:"
echo "    scp -r \"$out\" <mac-mini>:"
echo "    ssh -t <mac-mini> 'cd wildcall-server-macos && ./install-macos.sh'"
