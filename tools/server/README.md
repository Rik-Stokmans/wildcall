# Wildcall world server: Mac mini scripts and the load tool

The host's guide (install, password, port forwarding, what friends type) is the
[**Play with friends**](../../README.md#play-with-friends) section of the main README. This page
lists the tools. The design is in [`docs/contract.md`](../../docs/contract.md), sections MP.1 to MP.11.

| File | What it does |
|---|---|
| `install-macos.sh` | Run **on the Mac mini**. Builds the server with Go, or uses the bundle's `wildcall-darwin-<arch>` (or `--binary`). Installs it to `~/Library/Application Support/WildcallServer/bin/`, sets the password (asks with hidden typing, or makes one up like `heron-maple-427`), and writes and loads the LaunchAgent `~/Library/LaunchAgents/net.wildcall.server.plist`. The agent has RunAtLoad and KeepAlive, a 10 s throttle, nice 5, and logs to `…/WildcallServer/logs/server.log`. The script waits for the server to listen, then prints the LAN address, the port to forward and what friends type. Run it again to update; the world and the password stay. `--dry-run` prints every step and changes nothing. |
| `set-password.sh` | A new password: typed with echo off, `--generate`, `--password-file`, or from stdin. The running server picks it up at the next connection. |
| `status.sh` | Shows whether the server runs (pid, CPU, memory), whether the port is open, and who is connected (its established TCP connections, by IP). Also the latest join/leave/status line and the last log lines. `--show-password` prints a made-up password. Exits 1 when the server is not running. |
| `logs.sh` | `tail -F` of the server log (`--no-follow`, `-n N`). |
| `uninstall-macos.sh` | Stops the server and removes the agent. It keeps the world and the password unless you add `--purge` (it asks first; `--yes` skips the question). |
| `build-server.sh` | Run **on the development Mac**. Puts both Mac binaries (arm64 and x64, no cgo) plus these scripts in `dist/wildcall-server-macos/` and makes a `.tar.gz` of it, for a Mac mini without Go. |
| `test-scripts.sh` | Tries the whole sequence on this machine in a temporary HOME: dry run, install, status, bots, set-password, logs, reinstall, uninstall, purge. launchctl is faked by default; `--real-launchd` uses the real one with a throw-away label. It never touches the real `~/Library`. |
| `botclient/` | The load tool (below). |
| `lib.sh` | Shared by the scripts. It reads `WILDCALL_SERVER_DIR`, `WILDCALL_LABEL` and `WILDCALL_LAUNCHCTL`, so tests can redirect it. |

## Getting it onto the Mac mini

From a checkout on the Mac mini (with Go installed):

```sh
tools/server/install-macos.sh
```

From the development Mac, without Go on the Mac mini (over Tailscale or the LAN):

```sh
tools/server/build-server.sh
scp -r dist/wildcall-server-macos <mac-mini>:
ssh -t <mac-mini> 'cd wildcall-server-macos && ./install-macos.sh'
```

To update later, run the same commands again. The running server is stopped (it saves the world first), replaced and started again.

## The load tool

`botclient` connects headless players that speak the link exactly as a linked game does. It uses `internal/proto`, `internal/linkauth` and gorilla/websocket. It also uses `internal/world`, built from the seed the server announces, to find the cabin and the ground. The bots walk, sometimes run, then stand, sit, crouch or lie still with binoculars up. They send `obs` at 10 Hz and scatter seed now and then (`seedAsk`, then `lure` when birds can come). The tool reports, per bot:

- handshake time
- bytes per second down, raw JSON and on the wire (after permessage-deflate)
- bytes per second up, on the wire
- messages per second
- bird rows per key frame and per delta, and skipped ticks
- ping, seedAsk and lure round trips
- the share of each message type in the bytes received

```sh
go run ./tools/server/botclient -addr 127.0.0.1:47800 -password-file <state>/password.txt -n 8 -walk cabin -seconds 60
go run ./tools/server/botclient -addr 127.0.0.1:47800 -wrong -n 4 -stagger 0.6   # watch the back-off and the block
```

- **`-walk`**: `cabin` puts every bot around the cabin. `spread` gives each bot its own patch, up to about 1 km out. `still` keeps them standing.
- **`-json`**: prints the report as JSON.
- **Password**: comes from `-password`, `-password-file` or `WILDCALL_PASSWORD`.
- **Exit status**: 0 when every bot got in and stayed (with `-wrong`: when every bot was refused).

Run against the Mac mini from the development Mac (Tailscale address, real password) to see the bandwidth one remote player costs.

The bots count as players: their presence and seed scare and settle the shared birds like anyone's. Their seed also draws birds. Do not run them on a server while friends are playing unless they know.
