# WILDCALL

> Listen closer. Look further. Discover more.

A cozy first-person naturalist RPG. You start as an amateur birdwatcher in a big,
seed-generated wilderness. Birds are heard before they are seen, and every discovery
is earned: follow an unfamiliar call, find the bird in the branches, watch it through
binoculars, work out what it is, photograph or record it, and write it into your
field journal.

**Status: playable prototype, in friend testing.** Game design: [`Wildcall Spec.md`](Wildcall%20Spec.md).
Testers: start at [For testers](#for-testers). Playing together: [Play with friends](#play-with-friends).

## For testers

Thank you for playing! Wildcall is an early test build: expect rough edges, and
please tell me about them.

**1. Get one file**: the one Rik sends you, or, once a release is published, from the
[Releases page](https://github.com/Rik-Stokmans/wildcall/releases) (the newest release,
under *Assets*):

| Your computer | File |
|---|---|
| Mac with an Apple chip (M1 or newer) | `Wildcall-<version>-mac-arm64.dmg` |
| Mac with an Intel chip | `Wildcall-<version>-mac-x64.dmg` |
| Windows 10 or 11 | `Wildcall-<version>-win-x64.zip` |

Not sure which Mac you have? Apple menu → About This Mac: "Chip: Apple M…" means
Apple chip, "Processor: Intel…" means Intel.

**2. First launch on a Mac.** Open the `.dmg` and drag Wildcall into Applications.
The app is not notarised by Apple, so macOS stops it the first time:

1. Open Wildcall from Applications. macOS says "Apple could not verify Wildcall is free
   of malware" (or that it "cannot be opened"): click **Done** (not *Move to Bin*).
2. Open **System Settings → Privacy & Security**, scroll down to the message about
   Wildcall and click **Open Anyway**, then confirm with your password. (The button
   only shows for about an hour after step 1; if it is missing, do step 1 again.)
3. From then on it opens normally.

If macOS ever says the app *is damaged*, run this once in Terminal, then open it again:

```sh
xattr -dr com.apple.quarantine /Applications/Wildcall.app
```

**2. First launch on Windows.** Unzip the file (right-click → *Extract All*), open the
folder and start `Wildcall.exe`. SmartScreen may say "Windows protected your PC":
click **More info → Run anyway**. Keep the whole folder together; you can pin
`Wildcall.exe` to Start or the taskbar.

**3. Play.** Choose *New Adventure*; a name and a world seed are optional. Mara, on
the cabin porch, starts you off. A game day lasts 40 real minutes and starts at 06:00;
the clock stops while a conversation, a reward card or any page (identification, menu,
journal, map, quests, shop, cabin) is open, so take your time reading. Your adventure saves itself as
you play (and at once after an identification, a quest hand-in or a purchase). When
you are done, press *Esc*: the *Field Notes* page opens with **Main menu**,
**Quit to desktop** and **Resume** at its bottom right. Settings, waypoints and the
tips you have seen are remembered too.

**Where things live.** Everything stays on your computer. Wildcall goes online only when
you choose [Play with friends](#play-with-friends), and even then your progress stays here.

- macOS: `~/Library/Application Support/Wildcall` (in Finder: Go → Go to Folder…)
- Windows: `%APPDATA%\Wildcall` (paste it into the Explorer address bar)

In that folder: `save.json` (your adventure, with `save.json.bak` as the previous
save), `photos/`, `store.json` (settings and per-adventure memory), `window.json` and
`logs/`. Delete the folder to start completely fresh.

**Something odd? Send feedback.** Send me a message with:

- what you were doing and what happened (a screenshot helps),
- the version line at the bottom left of the title screen, for example `v0.1.0 · a1b2c3d`,
- the files from the log folder: *Esc → Settings → Game → Open log folder*
  (`engine.log` and any `engine.log.1`, `engine.log.2`).

If Wildcall stops unexpectedly it offers **Restart** and **Open log folder**. If it
cannot open your adventure, it opens the save made just before it (`save.json.bak`, at
most a minute older) and the title screen says so; if that fails too, it starts fresh.
Either way the damaged file is kept in the save folder; nothing is deleted.

## Controls

| | |
|---|---|
| Move | `W A S D` or the arrow keys |
| Look around | mouse (click the game if a *Click to look around* note shows) |
| Run / sprint | hold `Shift` / double-tap `Shift` and hold |
| Crouch / sit and wait / lie down | `C` or `Ctrl` / `X` / `Z` (move while lying down to crawl; press again, or walk, to stand) |
| Jump, climb a ledge | `Space` |
| Listen closely | hold `F` |
| Follow one voice (the sound you are facing) | `Q` (again to let go) |
| Binoculars / camera / recorder / hands free | `1` / `2` / `3` / `4` or `` ` `` |
| Raise the tool, zoom, shoot or record | hold right mouse, mouse wheel, left mouse |
| Identify the bird you are watching | `T` |
| Interact, talk, pick plants (whatever the *E* prompt on screen says) | `E` |
| Open the pack | `E` with no prompt on screen, or `I` |
| Scatter seed mix / jot a field note | `G` / `N` |
| Journal / map / quests / skills / inventory / collection | `J` / `M` / `L` / `K` / `I` / `O` |
| Field Notes menu (Main menu, Quit to desktop, Settings) | `Esc` or `Tab` |
| Close a page | `Esc` (or the key that opened it) |
| Fullscreen | `F11` (Mac: `Ctrl-Cmd-F`) |

The same list, grouped by tool, is in *Esc → Settings → Controls*.

## Play with friends

Friends can play together in one shared valley. Everyone sees the same birds at the same
time of day, in the same weather. You see each other walking about, with a name tag, and
as small named dots on the map. There is no chat and no other contact. Other players count
as people in the woods: their footsteps, their noise and their seed scare or draw the birds
for everyone. If a friend runs past, the wren you were stalking flies off for you too.

One computer (for us, Rik's Mac mini) runs the **world server**. It keeps the shared birds,
the clock and the weather, and passes each player's position on to the others. It shows no
graphics and holds nobody's progress. Every player still plays the full game on their own
computer, and their own Wildcall keeps their progress.

### Joining a server (friends)

1. **Get the same version as the host.** Ask the host which build to use. Wildcall checks
   when you join: a different version says *"This server runs a different version of
   Wildcall"*. The version line is at the bottom left of the title screen.
2. On the title screen choose **Play with friends** and fill in:
   - **Server address**: what the host gave you, e.g. `203.0.113.7` or
     `myvalley.example.net` (add `:port` only if the host uses a port other than 47800).
   - **Your name**: what the others see above your head.
   - **Password**: the one the host told you. Tick *Remember password on this computer* to
     keep it, encrypted with your system's keychain (it is never saved in plain text).
3. **Join.** The first time, you start a new adventure at the cabin, just like a new
   game, but in the server's season and time of day.

While you play together:

- **The clock keeps running.** It no longer stops for menus and conversations, and you
  cannot rest to skip time: the world keeps time with your friends.
- **Who is online**: *Esc* lists the players with their distance and direction.
  *Settings → Playing together → Name tags* hides the name tags.
- **If the connection drops**, Wildcall says so and reconnects by itself; play on
  meanwhile. Nothing you have done is ever lost, because it is saved on your computer.
  If the server is gone for good, choose *Return to the title*.
- **To stop**, quit, choose **Leave server** at the bottom of the *Esc* menu, or **Leave the
  server** on the title screen. Your single-player adventure is still there, untouched.

**What is shared and what is yours**

| Shared: the server keeps it | Yours: on your computer |
|---|---|
| The birds, flocks, nests and passing raptors | The landscape (every player's game builds the same one from the server's seed) |
| Time of day, day, season, weather | What you hear and see, identifications, photos, recordings, journal |
| Scattered seed, the hide's tray, garden feeders | Quests, levels, skills, inventory, shop, cabin, foraging, the inner voice |
| The quest singer, while someone needs it | Your save: one separate adventure per server and name, in your save folder under `servers/` |
| Who is connected, where they stand, what they hold | Settings and remembered servers (a remembered password only encrypted by the system keychain) |

### Hosting a server (on a Mac)

The host needs one Mac that stays on. The scripts are in
[`tools/server/`](tools/server/README.md). The server runs as your user, without
administrator rights, as a background job (a launchd *LaunchAgent*). It starts again by
itself after a crash or a restart, as long as you are logged in.

1. **Install it on the Mac.** From a checkout with Go installed:

   ```sh
   tools/server/install-macos.sh
   ```

   No Go on that Mac? Build the bundle on another Mac and copy it over (here over Tailscale
   or the home network):

   ```sh
   tools/server/build-server.sh                         # → dist/wildcall-server-macos/
   scp -r dist/wildcall-server-macos <mac-mini>:
   ssh -t <mac-mini> 'cd wildcall-server-macos && ./install-macos.sh'
   ```

   The script asks for a **password** (typing is hidden). Press Enter instead and it makes
   one up, like `heron-maple-427`, and shows it. At the end it prints this Mac's address
   on your network and what to tell friends. Options: `--name "Rik's valley"`
   (the name friends see), `--port`, `--max-players` (default 8), `--seed` (for a brand-new
   world), `--dry-run` (shows every step and changes nothing).
2. **Forward the port on your router.** In your router's admin page, find *Port forwarding*
   (it may be called *Virtual server*, *NAT* or *Applications*). Send **TCP port 47800** to
   the Mac's address on your network (the script prints it, e.g. `192.168.1.20`), port 47800.
   Also give the Mac a fixed address in the router (a *DHCP reservation*), so the forward
   keeps pointing at it.
3. **Tell friends your public address.** Your router's status page shows its Internet
   (WAN) address; so does any "what is my IP" website opened on that Mac. Most home
   addresses change from time to time. A free dynamic-DNS name (many routers have one
   built in) gives friends a name that keeps working. They type that name, plus the
   password.
4. **Keep the Mac awake.** A sleeping Mac cannot host. In *System Settings → Energy*, turn on
   *Prevent automatic sleeping when the display is off* (or run `sudo pmset -a sleep 0`). Turn
   on *Start up automatically after a power failure*. Also turn on automatic login
   (*Users & Groups*): the server runs in your login session. The install script warns if
   the Mac would sleep.
5. **If the macOS firewall is on**, allow the server once. Click *Allow* when macOS asks, or
   use the two `socketfilterfw` commands the install script prints. Do it again after each
   update.

Day to day, in the same folder as the install script:

| | |
|---|---|
| `./status.sh` | Is it running? Who is connected (by address)? The last log lines. |
| `./logs.sh` | Follow the server log: joins, leaves, wrong passwords. |
| `./set-password.sh` | Choose a new password (or `--generate`). |
| `./install-macos.sh` | Run it again to **update** after pulling a new version. The world and the password stay. Friends must update to the same version. |
| `./uninstall-macos.sh` | Stop and remove it. The world is kept unless you add `--purge`. Remove the port forward too. |

On another system, run the binary yourself:
`wildcall -server -listen :47800 -state <folder> [-name <text>] [-max-players 8]`.
On the first start it makes up a password and prints it. `wildcall -server -set-password
-state <folder>` changes it (it reads the new one from standard input).
`go run ./tools/server/botclient` connects test players, to check that a server works and
what it costs in bandwidth.

### Behind a Cloudflare Tunnel (no port forwarding)

The link is a WebSocket over HTTP, so it passes through a Cloudflare Tunnel. Run the
server bound to loopback and let `cloudflared` publish it:

```sh
WILDCALL_SERVER_BIND=127.0.0.1 WILDCALL_SERVER_PORT=47800 \
WILDCALL_SERVER_PASSWORD='...' WILDCALL_LOG_FORMAT=json wildcall -server
# cloudflared ingress:  hostname: wildcall.example.com  ->  service: http://127.0.0.1:47800
```

Friends type `wildcall.example.com` (or `wss://wildcall.example.com`) under **Multiplayer**:
a public hostname without a port is reached over `wss://` on 443; `ip:port` stays a plain
`ws://` connection for the LAN. `GET /healthz` answers `{"status":"ok","players":N,...}`.
Environment: `WILDCALL_SERVER_PASSWORD` (held in memory, never written to disk),
`_BIND`, `_PORT`, `_LISTEN`, `_STATE`, `_NAME`, `_SEED`, `_MAX_PLAYERS`, `_PASSWORD_FILE`,
`WILDCALL_LOG_FORMAT=json`. Behind the tunnel the player's address comes from
`CF-Connecting-IP`, so the wrong-password limits (5 a minute, then a 5 minute block) count
per player. Wrong passwords answer "Onjuist wachtwoord.".

### Security notes

- **The password never crosses the network.** The server sends a random challenge. The
  game answers with a code made from the password and that challenge, and the server
  checks it. An eavesdropper sees neither the password nor anything that can be replayed.
  The server stores only a check value derived from the password (`auth.json`, readable
  only by you), never the password itself. The exception is a made-up one: it is kept in
  `password.txt` until you set your own.
- **The game traffic is not encrypted.** Names, positions and the birds travel in the
  clear. That is fine for a birdwatching game, but it is not secret.
- **Only one port is open: TCP 47800.** The server answers only the game's own connection
  there. It serves no files and no web pages, and it gives no access to the Mac.
- **Guessing is slowed down.** After a wrong password, the next attempt from that
  address must wait 1 s, then 2 s, 4 s and so on, up to 60 s. Ten wrong passwords in
  15 minutes block the address for 15 minutes. Every wrong attempt is logged with its address
  (`./logs.sh`).
- **If the password leaks**, run `./set-password.sh` and tell your friends the new one.
  Anyone already connected stays until they leave. To drop everyone at once, restart the
  server: `launchctl kickstart -k gui/$(id -u)/net.wildcall.server`. Then they can only
  come back with the new password. Use a password you use nowhere else.
- To stop hosting for good, run `./uninstall-macos.sh` and remove the port forward.

## Build it yourself

**Build the app** (needs Go 1.26+ and Node 22+):

```sh
cd desktop
npm ci
npm run dist:mac     # → desktop/dist/Wildcall-<version>-mac-<arch>.dmg (ad-hoc signed)
npm run dist:win     # → desktop/dist/Wildcall-<version>-win-x64.zip
```

**Run from source** (development; opens in your browser instead of the app window):

```sh
go run ./cmd/wildcall -dev -open
```

Every push builds and smoke-tests both apps on GitHub Actions. Pushing a tag `v<version>`
(for example `git tag v0.1.0 && git push origin v0.1.0`) publishes a release with the
three files above; see [`desktop/README.md`](desktop/README.md).

## What is in it

- **A generated world.** An unbounded landscape grown from a seed — forest, marsh,
  highlands, coast, autumn woods, snowfields — streamed in as you walk. Every world
  has a home valley with your cabin, four characters and the opening quests.
- **A living ecosystem.** 40 real European bird species with their real habits (23 of
  them live in the home valley; the others in the regions you open later):
  daily routines, territories, flocks, seasons, shyness. They perch on the actual
  branches of the trees, and in spring they nest where the real species nests.
- **Sound first.** Spatial audio, focused listening, clues that never name the bird.
- **Identification by evidence.** Watching reveals size, shape, colours, field marks;
  a confidence table narrows the candidates; you make the call.
- **A naturalist's RPG.** Levels, five skill disciplines, equipment with real
  tradeoffs, rare finds, quests, a field journal, a home cabin.
- **Foraging and a field kitchen.** 18 wild plants with real seasons; teas, snacks and
  meals that give a gentle, timed bonus.
- **An optional inner voice.** The naturalist's own muttered thoughts, off by default
  (Settings → Narrator). Nothing in the game depends on it.

## How it is built

A Go engine generates the world, simulates the ecosystem and owns every rule; a
Three.js + Web Audio client renders it; an Electron shell packages both into one app.

- Architecture and decisions: [`docs/superpowers/specs/2026-11-26-wildcall-design.md`](docs/superpowers/specs/2026-11-26-wildcall-design.md)
- Interfaces between the parts: [`docs/contract.md`](docs/contract.md)
- Tests: `go test ./...` and `cd web && node --test $(find js -name '*.test.js')`
- Screenshots without a window: [`tools/shot/shot.cjs`](tools/shot/shot.cjs)

## Voice and sound

- **Inner voice** (optional, off by default) — every line the narrator can say is
  pregenerated into `web/voice/` by `tools/voice/generate.mjs` (text-to-speech through
  OpenRouter; needs an API key in a git-ignored `.env`). A line without a clip is shown
  as a caption. Re-run the tool after editing narrator lines; it only voices what is new.
- **Real bird recordings** — `web/birdsong/` holds 125 trimmed excerpts of openly
  licensed recordings of all 40 species, fetched and credited by `tools/birdsong/`
  (see `web/birdsong/CREDITS.md`, also shown in the game under *About* on the title
  screen). Most are CC BY-SA: if you redistribute them, keep the attribution and the
  licence. Call types without their own recording borrow the
  species' ordinary call.
