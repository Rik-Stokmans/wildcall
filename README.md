# WILDCALL

> Listen closer. Look further. Discover more.

A cozy first-person naturalist RPG. You start as an amateur birdwatcher in a big,
seed-generated wilderness. Birds are heard before they are seen, and every discovery
is earned: follow an unfamiliar call, find the bird in the branches, watch it through
binoculars, work out what it is, photograph or record it, and write it into your
field journal.

**Status: playable prototype, in friend testing.** Game design: [`Wildcall Spec.md`](Wildcall%20Spec.md).
Testers: start at [For testers](#for-testers).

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

**Where things live.** Everything stays on your computer; Wildcall never goes online.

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
