# WILDCALL — Build Contract

This is the binding interface document for everyone building the prototype in parallel.
The game spec is `Wildcall Spec.md` (repo root). The architecture and the reasons behind
it are in `docs/superpowers/specs/2026-11-26-wildcall-design.md`.

**Sources of truth, in order:** the Go types in `internal/core` and `internal/proto`
(compiled, field names are the wire format) → this document (semantics, ownership,
pinned ids) → the game spec (what the player should experience).

**Rules for parallel work**

1. Only create or edit files inside the paths your task owns (§1). Never edit
   `internal/core`, `internal/proto`, `web/js/core`, `web/js/main.js`, `web/index.html`,
   `web/css/base.css`, `go.mod`, or another task's files. If the contract is wrong or
   missing something you need, do the most reasonable thing inside your own files and
   say so in your final report under "Contract issues".
2. Do not run `git add`, `git commit` or any other git write command. The lead commits.
3. Go: build and test only your own package(s) (`go test ./internal/<pkg>/...`). Other
   packages are being written at the same time and may not compile.
4. No new dependencies. Go: standard library only (plus `gorilla/websocket`, server
   only). Client: vanilla ES modules + the vendored `three` (r170) — no npm, no bundler,
   no CDN, no external fonts or assets. All art is procedural (geometry, canvas, SVG,
   Web Audio synthesis).
5. Everything must be deterministic for a given seed where the contract says so.

---

## 1. Ownership

### Go (module `github.com/Rik-Stokmans/wildcall`)

| Task | Owns | Purpose |
|---|---|---|
| lead (done) | `internal/core`, `internal/proto`, `internal/species/catalog.go` | contract types |
| `world` | `internal/noise`, `internal/world` | the unbounded world generator: terrain, region types, vegetation, perches, POIs, trails, chunks, map tiles |
| `species-greenhollow` | `internal/species/greenhollow.go`, `greenhollow_test.go` | Greenhollow roster (20 species) |
| `species-regional` | `internal/species/regional.go`, `regional_test.go` | all other regions (18 species) |
| `eco` | `internal/eco`, `internal/env` | bird simulation; clock, seasons, weather, forecast |
| `progress` | `internal/progress` | ranks, skills, items, cabin upgrades, stats, XP, inventory, shop rules |
| `content` | `internal/content` | regions, NPCs + dialogue, quests + quest engine, collectibles, lore |
| `field` | `internal/field` | perception: hearing/clues, movement cues, observation/evidence, ID confidence, photo & recording scoring, rare discoveries |
| `server` (stage 2) | `internal/game`, `internal/server`, `internal/save`, `cmd/wildcall` | session orchestration, WebSocket/HTTP, persistence, main |
| `desktop` | `desktop/`, `.github/workflows/` | Electron shell, packaging for macOS + Windows, CI builds (§7) |
| `narrator` | `internal/narrator`, `web/js/narrator/`, `web/css/narrator.css` | the narrator: line bank + director (Go), speech + captions (client) (§8) |

### Client (`web/`, embedded into the Go engine binary, shown inside the desktop app window)

| Task | Owns | ctx API |
|---|---|---|
| lead (done) | `index.html`, `css/base.css`, `js/main.js`, `js/core/*`, `js/ui/kit.js` signatures | `ctx.bus net state input ui` |
| `c-world` | `js/world/` | `ctx.world` |
| `c-sky` | `js/sky/`, `js/props/` | `ctx.sky`, `ctx.props` |
| `c-birds` | `js/birds/` | `ctx.birds` |
| `c-player` | `js/player/`, `css/tools.css` | `ctx.player`, `ctx.tools` |
| `c-audio` | `js/audio/` | `ctx.audio` |
| `c-kit` | `js/ui/kit.js` (bodies only), `js/ui/kit/`, `css/kit.css` | `ctx.kit` |
| `c-hud` | `js/ui/hud/`, `css/hud.css` | — |
| `c-encounter` | `js/ui/encounter/`, `css/encounter.css` | — |
| `c-menu` | `js/ui/menu/`, `css/menu.css` | — |
| `c-journal` | `js/ui/journal/`, `css/journal.css` | — |
| `c-base` | `js/ui/base/`, `css/base-screen.css` | — |

A module may add any number of files inside its own directory. Client tests are plain
`node --test` files next to the code (`*.test.js`) covering pure logic (no DOM, no
three.js); every JS file must pass `node --check`.

---

## 2. World

Coordinates, units, yaw/pitch conventions and constants: see the header comment of
`internal/core/types.go`. Summary: metres, Y up, north = −Z, east = +X, yaw is a
compass heading (0 = north, π/2 = east), sea level is `y = 0` and all standing water
(sea, lakes, rivers, marsh pools, ponds) is that one plane.

**Client camera mapping:** `camera.rotation.order = 'YXZ'`, `rotation.y = -yaw`,
`rotation.x = pitch`.

### 2.1 A big generated world

The world is **unbounded and generated on demand from a seed**, Minecraft-style, in
WILDCALL's stylised look. Every query (`HeightAt`, `RegionAt`, chunks, POIs, perches…)
is a deterministic function of the seed and the position; chunk coordinates are
signed; there are no world edges. A new adventure gets a random seed unless the player
types one (text is hashed). The same seed always gives the same world.

- **Region types.** The spec's six regions are the world's biome-like region types.
  They form large patches (typically 600–1600 m across) chosen from smooth climate
  fields (continentalness → sea/coast/inland, elevation/ruggedness → highlands,
  temperature → frost, moisture → marsh, a slow "season drift" field → Amberwood):
  Greenhollow Woods (temperate broadleaf forest with pine stands, clearings, thickets,
  streams, ponds — the most common type), Murmur Marsh (reedbeds, pools and channels
  at/just below sea level), Windpeak Highlands (mountains to 150–300 m, rock, scree,
  sparse pines, cliffs), Whispering Coast (the land within ~150 m of the sea: beaches,
  dunes, sea cliffs, stacks), Amberwood (autumn-coloured forest), Frostveil (cold high
  plateaus: snowfields, frozen lakes treated as flat ice at y = 0.3, snow-laden pines).
  Transitions blend over ~60 m in height and colour; `RegionAt` is a hard classification.
  Land dominates (~75 %); seas and lakes are bounded bodies, so one can travel far on
  foot, but deep water is impassable (the player wades to ~1.2 m).
- **Rivers and creeks.** A river-mask noise carves winding channels to just below
  y = 0 through lowland (base elevation under ~14 m); they widen into lakes and reach
  the sea. In higher ground they fade into dry gullies. Shallow reaches (0.2–0.7 m)
  are wadeable.
- **Terrain detail.** Within a region: rolling hills, hollows, knolls, clearings,
  rocky outcrops; walkable slopes (< ~32°) across most of every region except
  Windpeak's faces and sea cliffs.
- **The home valley.** Within `core.HomeRadius` (450 m) of the origin the region is
  always Greenhollow Woods and the terrain is gentle (2–35 m). The generator lays out
  the starting area of spec §18 there for every seed — arranged differently per seed
  by a deterministic site search — and shapes the ground for it: a creek (channel just
  below y = 0, 3–6 m wide) crossing the valley, a meadow clearing ~120 m across, a
  damp fern hollow downstream, a wooded rise for the watchtower, a small secluded
  pond. Outside the home valley everything is purely procedural.

### 2.2 Points of interest

`POI.Kind` vocabulary: `cabin ranger_station watchtower shop research_site
abandoned_station hidden_cabin camp viewpoint hide landmark pond npc feather page relic
cache sign`.

**Home valley (pinned ids, present in every world):**

| id | kind | name | notes |
|---|---|---|---|
| `cabin` | cabin | Naturalist Cabin | player home, within 60 m of the origin on a flattened pad. Spawn is 6 m in front of the door, facing away towards the Woodland Entrance. |
| `npc_mara` | npc | Mara | beside the cabin porch. `Data{"npc":"mara"}` |
| `woodland_entrance` | landmark | Woodland Entrance | timber arch on the main path ~120 m from the cabin |
| `shop_finn` | shop | Finn's Field Supply | stall beside the Woodland Entrance |
| `npc_finn` | npc | Finn | at the stall. `Data{"npc":"finn"}` |
| `old_oak` | landmark | The Old Oak | one giant oak (scale ≥ 2.4) in a small clearing |
| `creekside` | landmark | Creekside | where the main path meets the creek (stepping stones) |
| `research_creekside` | research_site | Creekside Field Lab | canvas lab tent by the creek |
| `npc_alder` | npc | Professor Alder | at the field lab. `Data{"npc":"alder"}` |
| `fern_valley` | landmark | Fern Valley | damp hollow, dense ferns and shrubs, downstream of Creekside |
| `meadow_clearing` | landmark | Meadow Clearing | open meadow with wildflowers |
| `ranger_station` | ranger_station | Greenhollow Ranger Station | at the far end of the main path |
| `npc_june` | npc | June | at the ranger station. `Data{"npc":"june"}` |
| `old_watchtower` | watchtower | Old Watchtower | abandoned, on a wooded rise off the trail; climbable (client) |
| `hidden_pond` | pond | Hidden Pond | **Hidden.** small pond ringed by reeds and shrubs, off-trail |
| `hide_creek` | hide | Creek Hide | wooden bird hide overlooking the creek |
| `viewpoint_lookout` | viewpoint | Lookout Rock | **Hidden.** rocky outcrop with a long view |
| `hidden_cabin` | hidden_cabin | Trapper's Cabin | **Hidden.** ruined cabin deep off-trail |
| `camp_survey` | camp | Old Survey Camp | **Hidden.** abandoned camp in the pines |
| `cache_watchtower` | cache | Weathered Satchel | at the Old Watchtower. `Data{"item":"forgotten_journal"}` |
| `cache_hidden_cabin` | cache | Dusty Leather Case | at Trapper's Cabin. `Data{"item":"historical_binoculars"}` |
| `cache_camp` | cache | Oilcloth Bundle | at Old Survey Camp. `Data{"item":"vintage_recorder"}` |
| `page_0` | page | Torn Journal Page | inside the Old Watchtower. `Data{"collectible":"page_0"}` |

Hidden home POIs are genuinely off-trail (≥ 60 m from the main trail), tucked into
terrain and vegetation, all inside the home valley.

**Generated POIs (everywhere else, and a few extra inside the home valley).** A
structure grid of 192 m cells; each cell deterministically holds zero or one feature
chosen by region type, terrain and a seeded roll (about 45 % of land cells have one):

| kind | where | notes |
|---|---|---|
| `watchtower` | high ground, any region | climbable; long views |
| `hide` | by water: marsh, rivers, lakes, coast | |
| `camp` | forest, highlands | **Hidden** half the time |
| `hidden_cabin` | deep forest (Greenhollow, Amberwood) | **Hidden**; has a `cache` beside it |
| `abandoned_station` | marsh, highlands, frost, coast | **Hidden** half the time; has a `cache` |
| `viewpoint` | local summits, cliff tops | **Hidden** |
| `pond` | forest hollows | **Hidden**; a real carved pond with reeds |
| `landmark` | anywhere | a notable natural or old human feature fitting the region: giant tree, standing stones, waterfall rocks, sea arch, lighthouse (coast, rare), boardwalk (marsh), cairn (highlands), frozen falls (frost) |
| `ranger_station` | rare (≈ 1 per 2 km²), on gentle ground | a waypoint with a signpost; no NPC |
| `feather` | off-trail spots in fitting habitat (≈ 1 per 3 cells, as an extra) | `Data{"region":"<key>"}` |
| `page` | at some camps / stations / hidden cabins | a journal page lies there |
| `relic` | rare; at landmarks | |
| `cache` | beside hidden cabins and abandoned stations | `Data{"region":"<key>"}` |

Generated ids are `"<kind>@<cellX>,<cellZ>"` (signed cell coordinates; companions such
as the cache of a station use their own kind with the same cell). Names are generated
from region-flavoured word lists ("Heron Reach Hide", "Thornback Tower", "Greywater
Station"), deterministic per id, unique-feeling. Every generated POI sits on land at a
sensible spot (flattened pad for structures), never under water, and
`POI.Region` is the region type at its position.

What a generated `feather`, `page`, `relic` or `cache` actually **contains** is not
the world's business: the session resolves it (§3.6) — feathers belong to a species of
that region, pages are handed out in story order, caches hold the next unique item
for that region type or a modest find.

`Radius`: 14 m for landmarks/structures (discovery), 3 m for npc/cache/collectibles
(interaction).

**Trails** (`core.Trail`): in the home valley `main` "Greenhollow Trail" (cabin →
Woodland Entrance → Old Oak → Creekside → Ranger Station, with a spur to the Meadow
Clearing), and hidden trails `secret_pond`, `secret_cabin`, `secret_lookout`,
`secret_camp`. Elsewhere, each non-hidden generated structure is linked to its
nearest non-hidden neighbour within 420 m by a generated trail (id
`"trail@<cellX>,<cellZ>"`), routed around water and steep ground; hidden POIs
sometimes get a hidden trail from the nearest visible one. Terrain is flattened
slightly and coloured as trodden earth along visible trails; hidden trails are only a
faint colour change.

### 2.3 Chunk binary format

`Terrain.Chunk(cx, cz, lod)` returns one binary WebSocket frame. Little endian.
`cx, cz` are signed. LOD cell size = `2 << lod` metres (lod 0 → 2 m, 1 → 4 m, 2 → 8 m);
`N = 64 / cell + 1` vertices per side (33, 17, 9).

```
offset size  field
0      4     magic  = bytes 'W','C','H','K'
4      1     version = 2
5      1     lod
6      2     N  (uint16)
8      4     cx (int32)
12     4     cz (int32)
16     N*N*4 heights   float32   row-major: index = iz*N + ix, world x = cx*64 + ix*cell, z = cz*64 + iz*cell
…      N*N*3 normals   int8 ×3   (x,y,z) * 127
…      N*N*3 colors    uint8 ×3  sRGB vertex colour (region/habitat palette, trails, shoreline already blended in)
…      N*N   region    uint8     core.RegionID at each vertex (255 = open water)
…      N*N   habitat   uint8     core.Habitat at each vertex
…      pad to a multiple of 4 bytes from the start of the frame
…      4     vegCount (uint32)
…      vegCount*20   each: kind u8, variant u8, rot u16 (radians = rot/65535*2π), x f32, y f32, z f32, scale f32
```

Vegetation by LOD: lod 0 → everything; lod 1 → trees, snags, shrubs, rocks, reeds;
lod 2 → trees and snags only. Vegetation positions are identical across LODs.
Chunks are edge-consistent: shared border vertices have identical heights, normals,
colours, region and habitat, including across LODs at shared vertices.

Generation must be fast and bounded: a lod-0 chunk (heights, colours, vegetation,
perches) in ≤ 4 ms on one laptop core; all caches are bounded LRUs (the world never
holds more than a few hundred chunks' worth of data); everything is safe for
concurrent use.

### 2.4 Perches and occlusion

Perches are derived deterministically from vegetation and terrain: tree crowns
(`canopy`, cover 0.6–0.9, at 55–90 % of tree height), outer branches and tops (`branch`,
cover 0.1–0.35), snags and posts (`snag`, cover 0), shrubs (`shrub`, cover 0.5–0.8),
reeds (`reed`, cover 0.5–0.7), open `ground` (cover from ground vegetation, 0–0.3),
`rock`, `water` (points on the water surface, y = 0), `shore` (water's edge),
`trunk` (on tree trunks at 2–8 m), `structure` (roofs, rails). `PerchesNear` must be
fast (per-chunk perch lists, cached) — the ecosystem calls it constantly.

`Occlusion(from, to)`: 1.0 if terrain blocks the segment; otherwise accumulate partial
occlusion from every tree crown (sphere/cone, ~0.35 each for a centre hit, scaled by
path length through it), shrub and reed bed crossed, clamped to 0..0.95.

### 2.5 Map tiles and fog of war

`Terrain.MapTile(tx, tz)`: a 128 px PNG covering 512 m (4 m per pixel), north up: a
stylised parchment-toned map with soft hillshade, region tints, water, beaches, visible
trails (no labels or icons; the client overlays those). Served at `/map/<tx>/<tz>.png`.
Fog of war is sparse: `Profile.Explored` maps tile keys to 256-bit masks of 32 m cells
(layout documented on the field). The client only ever draws tiles that contain an
explored cell.

---

## 3. Simulation rules

### 3.1 Time, seasons, weather (`internal/env`)

- One in-game day = `dayLen` real seconds (default 2400 = 40 real minutes, so one game hour is 100 real seconds; `env.DefaultDayLen`).
- A new game starts Day 1, 06:00, Spring, Sunny. A season lasts 4 days; year = 16 days.
- Weather changes on a Markov schedule in 2–5 hour blocks; Rain is less likely than
  Sunny/Cloudy; `Wind`, `Rain`, `Cloud`, `Mist` ease towards their targets (no pops).
  Mist forms at dawn and after rain. `Light` follows the sun (season-dependent day length).
- `Forecast` = the already-decided weather for the next 12 hours in 3-hour slots.
- `env.Clock` API: `New(seed int64, dayLen float32) *Clock`, `Advance(dt float32)`,
  `Env() core.Env`, `Forecast() []proto.ForecastSlot`, `SkipTo(hour float32) (hoursSkipped float32)`,
  `Set(time float32, day int)`, `SetWeather(w core.Weather)`, `SetSeason(s core.Season)`,
  `State() / Restore(State)` for saving (State is a JSON-serialisable struct).

### 3.2 Ecosystem (`internal/eco`)

Constructor: `eco.New(t core.Terrain, species []core.Species, seed int64) *Sim`
(`*Sim` implements `core.Ecosystem`). Spec §5, §6.3, §6.4, §11, §12.

- The world is unbounded, so the simulation is **local but persistent**: the land is
  divided into 128 m population cells; every cell's resident birds are a
  deterministic function of (seed, cell, season) — species by the region type and
  habitats found there (`Regions`/`Habitats`/`Density`), each individual with a stable
  id, home territory (centre + `Behavior.Territory`), favourite perches and feeding
  spots found with `Terrain.PerchesNear`, and (rarely) rare plumage. Cells within
  ~520 m of the observer are active and fully simulated (typically 350–600 birds);
  cells are activated/retired with hysteresis as the observer travels. On activation a
  bird is placed where its routine puts it at that time of day, so returning to a place
  finds the same individuals living their lives (design rule 5). Without an observer
  the cells around the home valley stay active. Each bird follows a daily routine
  driven by `Behavior.Activity[phase]`.
- Behaviour states: see `core.BirdAct`. Birds move between perches, forage, feed
  (`ActFeeding`, a few seconds), sing from song posts, preen, bathe, roost at night
  (owls invert), flock (`Sociality == "flock"`: members share a leader/target), soar or
  hover if their flight style says so, and show their `Behavior.Specials`.
- Vocalization: bouts start with probability from `Behavior.Vocal` × activity ×
  weather (rain and strong wind suppress) × dawn-chorus boost, never while fleeing or
  hiding. A bout emits one `EvCall` (`Call`, `Repeats`, `Dur`) and sets `FlagSinging`
  for its duration. A bird that has just been disturbed **stops calling** for a while.
- Player disturbance (spec §6.4 / §12.4 table): each bird accumulates `Fear` from the
  observer within its flush distance = `Shyness × moveFactor × approachFactor ×
  obs.Stealth × (crouch/sit ? obs.CrouchBonus : 1) × habituation`, where moveFactor is
  sprint 2.2, run 1.5, walk 1.0, crouch-walk 0.6, still 0.35; approachFactor is 1.3 for
  a direct approach (velocity pointing at the bird) and 0.8 for a tangential one;
  `obs.Noise` adds a burst. Low fear → `FlagWary`; medium → `ActAlert`; then
  either `ActHiding` (skulkers, cover nearby) or `ActFleeing` (emits `EvFlush`). Fear
  decays with distance and with `obs.Still` × `obs.Settle`; after fleeing, birds
  **return** to their territory after 40–150 s and resume normal behaviour. Birds that
  spend time near a calm observer become `FlagHabituated` (rate × `Habituate` ×
  `obs.Familiarity`).
- Seasons: species with `Seasons[season] == false` are absent (they leave / arrive over
  the first hours of a season, emitting `EvArrive` for arrivals).
- Rare discoveries (spec §11): ~1.5 % of individuals carry `FlagRarePlumage`. On windy
  or post-rain days, and at season changes, a small number of **vagrants** appear: a
  bird of a species from another region type placed in suitable habitat with
  `FlagVagrant` (always at least one vagrant among the active cells during autumn). `Rare`/`Legendary` species follow strict conditions from their data
  (phase, weather, habitat) and exist in very small numbers.
- `EvMove` is emitted for conspicuous movement (take-off, landing, branch-to-branch
  hop) of birds within 60 m of the observer — it feeds the movement cues.
- Lures (`AddLure`): seed-eating and ground-feeding species within `Radius` visit in
  turn and show `ActFeeding` at the lure.
- Performance budget: `Step` for 600 active birds in < 1 ms on a laptop core; cell
  activation must not hitch (spread it over ticks). Use a spatial grid for `Near`.
  Birds far from the observer may tick at a reduced rate, but they keep living
  (positions change, calls happen).
- Must be deterministic given seed + identical call sequence.

### 3.3 Perception (`internal/field`)

Pure, stateless-where-possible functions over `core.Terrain`, `core.Ecosystem`,
`core.Stats`, `core.Env` and the player's `proto.Profile`. The `server` stage wires
them into the session; design the API for that (documented exported funcs + small
state structs the session can hold). Required capabilities:

1. **Hearing → clues (spec §5).** Given an `EvCall`, the player pose (pos, yaw, focus,
   speed) and stats: is it audible? Audible range = `call.AudibleRange() × HearRange ×
   (focus ? 1 + FocusBonus : 1) × (1 − 0.5·occlusion) × (1 − noise·(1 − NoiseReduce))`
   where `noise = max(Terrain.AmbientNoise, env.WeatherNoise())` and moving fast adds
   own-footstep noise. If audible, build a `proto.Clue`: bearing with error and spread
   shrinking with `DirAccuracy` and focus; `Dir` text 8-point at low accuracy, 16-point
   when high; distance band only if `DistAcc` > 0.1 (band width shrinks with it);
   elevation word if `DirAccuracy` ≥ 0.5; pitch/pattern/habitat/perch only with the
   matching stat ≥ 1 (focus listening temporarily grants pitch and pattern);
   `Confidence` from strength; `Known` only if the player has identified the species
   AND (`CallRecognise` ≥ 1, or `CallMemory` ≥ 1 and they hold a recording of it);
   `Unusual` only with `Instinct` ≥ 1 for vagrants/rare species/rare plumage. At most
   `ClueSlots` clues are live at once (strongest win). **Never** put a species name in a
   clue for an unidentified species. Focus listening must not reveal birds — it only
   improves the numbers.
2. **Movement cues.** From `EvMove`/`EvFlush`: a `proto.MoveCue` when the bird is within
   `MoveSense` metres and inside the view cone, or within `Peripheral` metres outside it.
3. **Observation → evidence (spec §6, §13).** Each observation tick, find the bird the
   player is looking at (smallest angle to the view axis, within a cone of ~`FOV/2`
   and at most 3° + 40 % of the half-FOV from the centre for evidence gathering).
   `Clarity` 0..1 combines: apparent size (bird length × zoom / distance; naked-eye
   base range 14 m × `NakedEye`), `Terrain.Occlusion`, perch cover vs. `Skulking`,
   light (`env.Light`, helped by `LowLight`/`BinoClarity`), rain, camouflage (`Camo`,
   strong when the bird is still), motion (airborne birds are harder; `Pose.Sharp`
   optical focus multiplies everything). Evidence accumulates at
   `Clarity × ObserveSpeed`; each time progress fills, reveal the next evidence key the
   current clarity allows, in this order: `size`, `shape` (clarity ≥ 0.2) → `primary`,
   `flight` (if airborne) → `secondary`, `bill` (≥ 0.45) → `marking` (≥ 0.65).
   `behavior` and `habitat` evidence come from what the bird is doing / where it is.
   `Sighting.Blocked` names the dominant reason clarity is low.
   If the species is already identified by the player and `Recognise` ≥ 1 (or after
   ~1.5 s at clarity ≥ 0.35 otherwise) the sighting reports `Known`.
4. **Identification confidence (spec §13.1).** `Candidates(evidence, wrong, region,
   habitat, season, stats, catalog)`: score every species that occurs in the player's
   unlocked regions; each matching evidence key multiplies the score up, each
   mismatching key multiplies it down hard (but not to zero: observation can be
   wrong-ish for similar colours); habitat, region type and season give a mild prior; species in
   `wrong` are excluded. Normalise to percentages, return the top 5 (top 3 with
   IDAssist 0; `IDAssist` and `RareID` sharpen the distribution toward the truth by
   weighting evidence more strongly). Deterministic.
5. **Photo scoring (spec §13.2).** Given a `proto.Photo`, find birds in the frustum;
   for the best subject compute sub-scores 0..100: `Focus` (Photo.Sharp, shake),
   `Composition` (centred-ness, rule-of-thirds bonus, subject size in frame — ideal
   12–45 % of frame height, + `Stats.Composition`), `Distance` (size in frame),
   `Lighting` (env.Light, golden hour bonus at dawn/evening, rain/mist penalty),
   `Visibility` (occlusion, cover). `Score` = weighted mean capped by
   `40 + 60·CamQuality`; `Stars` = 0 if no bird is visible, else 1..5 by score
   (20/40/60/75/90). Tags: `behavior:<key>` for the subject's act, `golden hour`,
   `rare` (rare species, plumage or vagrant), `exceptional` (score ≥ 90), `flight`.
   `MomentBonus` adds to behaviour photos.
6. **Recording scoring (spec §13.2).** Track calls heard during a recording window:
   the best-captured call wins. Quality 0..100 from distance vs `RecRange`, noise
   (ambient + weather, reduced by `NoiseReduce`), on-axis aim (matters more as
   `RecFocus` rises — directional mics reject noise but must be pointed), duration
   (≥ 1 full phrase; more is better up to ~8 s), `RecQuality`. Also provide the live
   meter values for `proto.RecState`.
7. **Rare discovery detection.** Helpers that decide when an observation/photo/ID
   constitutes a `proto.RareDiscovery` (rare species first seen, rare plumage observed
   at clarity ≥ 0.5, vagrant identified, exceptional photo, first uncommon behaviour).

### 3.4 Progression (`internal/progress`)

- **Levels:** `XPForLevel(l) = 200 + 120·(l−1)` XP to go from level l to l+1; cap 40.
  Each level grants 1 skill point.
- **XP sources (spec §7.3) and anti-grind (spec §7.4)** — exported constants:
  discover landmark 25 · first encounter of a species ("spot") 50 · first
  identification 100 (150 uncommon / 250 rare / 400 legendary; probable ID pays half
  now, the rest on confirmation) · photograph 40 for the first photo of a species, then
  only when the star rating beats the player's best for that species (+15 per extra
  star) · recording 35 with the same rule · unique behaviour 75 (first time per
  species + uncommon behaviour) · rare discovery 250 · research quest 300 (from quest
  data). `Profile.XPLog` holds the counters. Everything is multiplied by `XPMult`.
- **Ranks (spec §7.2):** 1 Beginner (start) · 2 Observer: level 3, 5 species, quest
  `unseen_singer` turned in · 3 Naturalist: level 8, 12 species, 6 documented, rep 60 ·
  4 Field Specialist: level 14, 22 species, 14 documented, rep 150 · 5 Master
  Naturalist: level 22, 32 species, 25 documented, rep 300. Reaching a rank grants 2
  bonus skill points. Rank is checked after every profile change.
- **Skills (spec §8):** five disciplines `acoustics observation photography knowledge
  fieldcraft`, the seven skills the spec lists for each, ids = snake_case of the name
  (`keen_ears`, `sound_direction`, `acoustic_memory`, `frequency_awareness`,
  `deep_listening`, `echo_reading`, `natural_recognition`, `sharp_eyes`,
  `movement_recognition`, `patience`, `habitat_reading`, `peripheral_awareness`,
  `tracking`, `natural_instinct`, `steady_hands`, `quick_shot`, `focus_control`,
  `silent_shutter`, `wildlife_composition`, `long_lens_mastery`, `perfect_moment`,
  `field_experience`, `species_recognition`, `habitat_knowledge`, `seasonal_awareness`,
  `behavioral_insight`, `ecological_knowledge`, `master_naturalist`, `quiet_steps`,
  `trail_sense`, `weather_sense`, `concealment`, `campcraft`, `wildlife_familiarity`,
  `woodland_mastery`). Tiers: the first two listed skills are Tier I (max rank 3,
  cost 1), next two Tier II (max rank 2, cost 1), next two Tier III (max rank 2,
  cost 2), the last is Tier IV (max rank 1, cost 3). Tier requirements: II = 3 points
  invested in the discipline, III = 6, IV = 10 **and** naturalist rank ≥ 3. Every skill
  must change at least one `core.Stats` field through `Mods` so it has a real effect.
- **Items (spec §9, §10):** equipment slots `optics camera audio backpack navigation
  clothing`; tiers 1–4; rarity 0–4. Every tier-2+ item has real tradeoffs (negative
  mods and `Cons`). Pinned ids: starting kit `basic_binoculars`, `starter_camera`,
  `canvas_satchel` (backpack), `trail_map` (navigation), `field_clothes` (clothing);
  `basic_recorder` (audio, given by Mara during `unseen_singer`); `explorer_binoculars`
  (the "upgraded binoculars"); the six unique items of §2.2's caches —
  `forgotten_journal` (keepsake), `historical_binoculars` (optics), `vintage_recorder`
  (audio), `explorers_lens` (gadget), `naturalists_compass` (navigation),
  `research_backpack` (backpack); supplies `film_roll` (use `film`: +12 shots this
  expedition) and `seed_mix` (use `seed`: place a lure). Also provide: tier-3
  specialist binoculars and a spotting scope, the camera types of spec §9.6, the audio
  gear of §9.7 (directional/parabolic rigs and advanced recorder are `audio`-slot
  equipment; headphones, audio analyzer and spectrogram device are **gadgets** that
  work while carried), clothing (camouflage smock, rain shell, sturdy boots), better
  backpacks and navigation gear. Gadgets and keepsakes occupy backpack capacity;
  equipped items do not.
- **Stats:** `ComputeStats(p *proto.Profile) core.Stats` = `core.BaseStats()` + equipped
  item mods + their purchased upgrade mods + carried gadget/keepsake mods + skill mods ×
  rank + cabin upgrade mods, then clamped to sane ranges. Starting kit mods must be
  neutral-ish so base stats describe the beginner experience.
- **Cabin upgrades (spec §21.2):** `audio_lab`, `photo_wall`, `workshop`, `map_room`,
  `garden` (observation garden: a permanent feeder lure at the cabin).
- **Economy (spec §22):** Field Credits come from quests, research contracts, submitted
  photos/recordings (once each, modest) and discoveries — never from plain repeat
  sightings. Starting credits 60.
- **API shape:** exported pure functions over `*proto.Profile` that return an error for
  rule violations, e.g. `NewProfile(name) *proto.Profile`, `GrantXP(p, amount) (levels
  int)`, `AwardXP(p, source, speciesID string, amount int) int` (applies the anti-grind
  log), `CheckRank(p, rankFacts) (newRank int, ok bool)`, `BuySkill`, `Buy`,
  `BuyUpgrade`, `Equip`, `Unequip`, `MoveItem`, `AddItem`, `UseItem`, `BuyCabinUpgrade`,
  `ApplyReward(p, proto.Reward) (levels int, newItems []string)`, `Recompute(p)`, plus
  catalog getters `Ranks()`, `Disciplines()`, `SkillTiers()`, `Skills()`, `Items()`,
  `CabinUpgrades()`, `ShopItems()`.

### 3.5 Content (`internal/content`)

- `Regions() []proto.RegionInfo` — the six region TYPES. Gating by naturalist rank
  (a "ranger permit"): Greenhollow rank 1; Murmur Marsh rank 2; Amberwood rank 2;
  Windpeak rank 3; Whispering Coast rank 3; Frostveil rank 4. A locked region type is
  closed wherever it occurs in the generated world.
- `NPCs() []proto.NPCDef` — `mara` (Veteran Naturalist, faction `naturalists`, POI
  `npc_mara`), `finn` (Equipment Specialist, `outfitters`, `npc_finn`), `alder`
  (Researcher, `research`, `npc_alder`), `june` (Park Ranger, `rangers`, `npc_june`).
- Quests: the five from spec §15.2 with pinned ids `unseen_singer` (tutorial, Mara,
  auto-offered at first talk; the mystery singer is the **wren** — id `eurasian_wren`;
  objectives in order: hear the unknown call → investigate (get within 25 m of it /
  observe it) → record it → identify it → photograph it; reward includes
  `explorer_binoculars`-upgrade credit or audio equipment per the spec, XP 300,
  research reputation), `perfect_moment` (photography; photograph a bird feeding),
  `old_watchtower` (exploration, June; discover `old_watchtower`, collect `page_0`,
  open `cache_watchtower`; unlocks a hidden research quest), `familiar_voice`
  (acoustic; identify three species by sound), `visitor_from_afar` (research, Alder;
  document a vagrant: a `rare` objective with target `out_of_range`). Add at least
  nine more across all five categories (including conservation quests from June, one
  quest per outer region type that motivates the unlock, and 4+ repeat-free cabin
  research contracts with `Giver:"board"`), plus the hidden quest unlocked by the
  watchtower. Because the world is generated, quests may reference by id only the
  pinned **home-valley** POIs of §2.2; anything further afield must use kind targets
  with params (`discover` target `kind:watchtower` with `Params{"region":"windpeak"}`,
  `collect` target `kind:feather`, …).
- Quest engine: `content.NewTracker()`-style pure logic over
  `map[string]*proto.QuestState`: `Available(p) []string`, `Accept`, `OnEvent(p,
  Event) []Progress` (advances objectives, honours `Ordered`, marks `complete`),
  `TurnIn` (returns the `proto.Reward` for the session to apply via `progress`).
  `Event` is `content.Event{Kind, Target, Params map[string]string, Count int}` using
  exactly the objective vocabulary documented on `proto.ObjectiveDef`.
- Dialogue: `content.Talk(npcID string, p *proto.Profile) proto.DialogNode` and
  `content.Choose(npcID, choiceID string, p *proto.Profile) (node proto.DialogNode,
  actions []Action)` where actions are data (`accept quest`, `turn in quest`,
  `open shop`, `give item`, `set flag`, `close`) for the session to execute. Mara's
  first conversation is the tutorial (movement, listening with F, binoculars, journal).
  Every NPC has distinct voice, a few "ask about…" topics that teach real mechanics,
  and reacts to rank/reputation.
- Collectibles (`content.Collectibles(species []core.Species)`): one feather per
  species, id `feather_<species id>` (set "Feathers", named e.g. "Jay Wing Covert",
  rarity following the species); `page_0…7` (set "The Forgotten Field Journal": an
  earlier naturalist's diary handed out in order wherever pages are found, each
  hinting at the kinds of hidden places the world contains or a rare bird's
  conditions — environmental storytelling, never coordinates); `relic_0…5`; and
  awarded `badge_*` collectibles. `CollectibleDef.POI` is "" for all of these (the
  session maps found POIs to collectibles). Lore entries (`proto.LoreDef`) for
  Natural History. Also `content.CacheLoot(regionKey string) []string`: the ordered
  unique items a cache of that region type yields (marsh → `explorers_lens`; windpeak
  → `naturalists_compass`; whispering_coast → `research_backpack`; others none), and
  the fallback modest find.

### 3.6 Session rules (`internal/game`, stage 2)

- Tick 10 Hz: clock → ecosystem step (with `Observer` from the latest pose + stats) →
  events to perception → outbound messages. Bird snapshots: all birds within 260 m,
  every tick. `env` every second. Observation ticks 4 Hz. Autosave every 30 s and on
  disconnect to `<save dir>/save.json`; photos as `<save dir>/photos/<id>.jpg`.
- Mystery lifecycle: hearing or seeing an unidentified species creates/updates one
  `Mystery` per species (label "Unknown bird A/B/…"); level 2 heard, 3 encountered.
  `identify`: if the guess is the true species and the top candidate confidence for it
  is ≥ 70 % → `certain`; correct but < 70 % → `probable` (entry flagged, half XP;
  confirmed automatically when confidence later reaches 70 % or a ≥ 2-star photo /
  recording of it exists); wrong → `wrong` with gentle feedback naming one piece of
  evidence that does not fit (if any), the guess is added to `Wrong`, no other penalty;
  fewer than 2 evidence keys → `insufficient`. On identification the mystery becomes a
  `SpeciesEntry` (level 4; level 5 once any photo/recording/typed observation exists;
  level 6 when `Study` reaches 100 via cabin desk research, which needs level 5).
- Film: each photo uses one frame of `Film.Cap` (= `Stats.FilmCap`); arriving at the
  cabin develops the roll (`Film.Used = 0`).
- Region gating: stepping into a locked region type sends `region {unlocked:false,
  reason}` (at most once a minute per type) and the client turns the player back at
  the border; entering an unlocked region type for the first time ever sends `region
  {unlocked:true}` (Region Discovery screen) + XP.
- The world belongs to the save: the save stores the seed; `hello {newGame:true,
  seed}` builds a fresh world + ecosystem for that seed (random when empty).
- POI streaming: every second, POIs and trails within 700 m that have not been sent
  to this connection go out in a `pois` message (the welcome carries the home valley
  and whatever is in range at connect).
- Pinned profile flags: `taken:<poi id>` (a cache opened or a collectible POI picked
  up — the client hides/opens the prop), `met:<npc id>`, `tutorial:<step>`.
  Opening a cache: a pinned home cache gives its `Data["item"]`; a generated cache
  gives the next unique item for its region type that the player does not own yet
  (`content.CacheLoot`), else a modest find (a supply or two, some credits, sometimes
  a lore entry). Unique items are announced with `rareItem`.
  Picking up collectibles: a `feather` POI yields the feather of a species of that
  region type (deterministic per POI id, preferring ones not yet collected); a `page`
  POI yields the lowest-numbered page not yet collected (`page_0` first, at the Old
  Watchtower) plus its lore; a `relic` POI likewise. Recorded in
  `journal.collectibles` with XP.
- POI discovery: within `Radius` → journal location (`LocEntry` copies name, kind,
  region, position) + 25 XP (+ toast). Hidden POIs also reveal on the map when within
  `Stats.TrailSense`. Fog of war: 32 m cells within 48 m of the player are marked
  explored in the sparse `Profile.Explored`.
- The cabin (`interact` with `cabin`) opens the home base (`base` message). Resting
  advances time (`Ecosystem.FastForward`).
- `debug` commands work only with `-dev`.

---

## 4. Protocol semantics

Shapes: `internal/proto/messages.go` and `defs.go`. Envelope `{"t","d"}`.

| Client → Server | When |
|---|---|
| `hello` | once after connect (`newGame:true` wipes the save and generates a new world from `seed`) → `welcome` |
| `pose` | 10 Hz while in `play` mode, 2 Hz otherwise |
| `chunkReq` | whenever the client wants a chunk at a LOD → binary frame |
| `photo` | shutter pressed with the camera raised → `photoResult` (+ `profile`, toasts) |
| `recStart` / `recStop` | recorder toggled → `recState` at 4 Hz while recording, then `recResult` |
| `identify` | from the identification screen → `identifyResult` |
| `interact` | E on a POI/NPC/collectible/cache within range → `dialog` / `base` / `rewards` / `rareItem` / toast |
| `dialogChoice` | a dialogue choice clicked → next `dialog` node, or the dialog closes (server sends `dialog` with empty `lines` and no choices to close) |
| `quest`, `buy`, `upgrade`, `equip`, `unequip`, `move`, `use`, `skill`, `cabin`, `note` | UI actions → `profile` (and `error` on a rule violation) |

Server → client notes: `profile` is always the complete client view (cheap enough);
modules must diff what they care about. `birds` snapshots are authoritative — a bird
missing from a snapshot is gone. `clue` upserts by `id`. `sighting` with `bird: 0`
means nothing is under observation. `rewards` is sent for quest turn-ins and other
big payouts; small gains are `toast`s. `teleport` must be obeyed immediately.

---

## 5. Client

### 5.1 Module contract

Each module's `index.js` default-exports `{ name, init(ctx), update?(dt, ctx),
lateUpdate?(dt, ctx) }`. `init` runs before the welcome message; build world-dependent
things on the bus event `welcome`. Publish your API as `ctx[name]` in `init`. Use
optional chaining for other modules' APIs (`ctx.audio?.uiSound('page')`) — a failed
module must never crash yours.

`ctx` = `{ THREE, renderer, scene, camera, canvas, bus, net, state, input, ui, time,
stats, capture(width, quality) }` plus module APIs. `window.wildcall === ctx`.
`ctx.state`: see `js/core/state.js` (indexes by id for all welcome content,
`state.profile`, `state.env`, `state.mode`, `state.settings`, `state.stats`).

Performance budget: 60 fps on an integrated-GPU laptop at "medium". Use
`InstancedMesh`, merged geometry, shared materials; no per-frame allocations in hot
paths; dispose of GPU resources when chunks unload.

### 5.2 Module APIs

**`ctx.world`** (c-world) — streams the unbounded generated world: chunks around
the player in LOD rings (quality-dependent radius: low 5 / medium 7 / high 10 chunks;
lod 0 within 2 chunks, lod 1 to 4, lod 2 beyond; signed chunk coordinates; load
near-to-far, unload with hysteresis), builds terrain meshes (vertex colours,
flat-ish stylised shading, skirts to hide LOD cracks), instanced vegetation with
gentle wind sway, and the water surface with soft shorelines (rivers, lakes and sea
are all the y = 0 plane showing wherever terrain dips below it). API:
`heightAt(x, z) → number` (bilinear on the finest loaded chunk; falls back to 0),
`isLoaded(x, z) → bool`, `regionAt(x, z) → region id | 255` and `habitatAt(x, z) →
habitat id` (from the chunk's region/habitat bytes; 255/0 if not loaded),
`waterDepthAt(x, z) → number` (max(0, −height)), `collide(pos: Vector3, radius) →
void` (pushes pos out of tree trunks, rocks and registered blockers in XZ),
`addBlocker({x, z, r})` (props call this for buildings), `surfaceAt(x, z) → 'grass'|
'leaf'|'sand'|'rock'|'snow'|'water'|'mud'|'wood'` (for footsteps), `raycastTerrain(origin,
dir, maxDist) → Vector3 | null`, `canopyAt(x, z) → 0..1` (tree cover above, for light
& rain audio). Emits `world:ready` once the chunks around the spawn point are meshed,
and `world:chunk {cx, cz, lod}` on every load.

**`ctx.sky`** (c-sky) — sky dome with time-of-day gradient, sun and moon, stars at
night, drifting stylised clouds, scene fog matched to weather/mist, hemisphere +
directional lighting (soft shadows on "high" only), rain particles, wind-blown leaf
motes / seasonal tint hints, per-region atmosphere (Amberwood warm haze, Frostveil
cold light and snowfall). Driven by `env` events, interpolated between updates.
API: `sunDir → Vector3`, `daylight → 0..1`, `fogColor → Color`.

**`ctx.props`** (c-sky task) — builds POIs as they arrive (the welcome's list, then
`net:pois` as the player travels; drop props farther than ~900 m and rebuild them
when they are sent again) as stylised low-poly geometry, generic per kind so that
generated structures anywhere look right, with per-id variation: cabin (with porch, chimney smoke, lit window at night), Finn's
stall, ranger stations, watchtowers (with a climbable stair/ladder volume: register a
ramp so the player can reach the platform), field-lab tent, hides, camps, ruined
cabins/stations, lighthouse, signposts, standing stones, cairns, the Old Oak dressing, boardwalk,
collectibles (feather / page / relic models that gently bob and glint within
`stats.trackSigns` metres), caches, NPCs (procedural characters from `NPCDef.look`,
idle animation, turn to face the player), seed lures and the garden feeder. API:
`interactables() → [{id, kind, pos: Vector3, radius, label, verb}]` (only currently
available ones — collected collectibles disappear), `npcPos(id) → Vector3`,
`platformHeightAt(x, z, y) → number | null` (walkable surfaces above the terrain such
as tower platforms, boardwalks, hide floors; the player controller uses it).

**`ctx.birds`** (c-birds) — one procedural 3D model per species built from `look`
(body, head, bill by `billShape`, tail by `tailShape`, wings by `wingShape`, legs,
crest, field marks painted via vertex colours or small overlay meshes) — silhouettes,
proportions and colours must be clearly distinguishable between species (spec §2.3).
Renders birds from `net:birds` snapshots with interpolation (snapshots arrive at
10 Hz; render ~120 ms in the past), animations per `act` (perched bob/look-around,
hopping, wing flap at `flapHz`, flight styles: undulating bounding, soaring with
spread wings, hovering, direct; swimming bob, wading stalk, trunk climbing, preening,
bathing splash, feeding peck, alert upright posture, singing with bill open + throat
pulse while `FlagSinging`), pale/leucistic tint for `FlagRarePlumage`. LOD: beyond
~120 m draw a simple 2-triangle "speck"; pool meshes. API: `get(id) → {id, sp, act,
flags, pos: Vector3} | undefined`, `list() → iterable`, `count`.

**`ctx.player`** (c-player) — first-person controller: walk 2.4 m/s, run 4.4 (hold
Shift), sprint 6.5 (double-tap Shift and hold; drains `stats.stamina`), crouch (C /
Ctrl toggle, 1.2 m/s, eye height 1.0), jump, step up small obstacles / climb slopes
with slowdown on steep ground, shrubs and shallow water (reduced by `stats.terrain`),
sit and wait (X), wading up to ~1.2 m deep with deep water pushing back gently (no
swimming, no survival mechanics; there are no world edges),
head bob, smooth camera, collision via `ctx.world.collide` and
`ctx.props.platformHeightAt`. Region gate: refuse to walk more than a few metres into
a region not in `profile.regions` (soft push back + the server's `region` message
explains). Sends `pose`. Interaction: finds the nearest `ctx.props.interactables()`
in front of the player, emits `interact:target {id, label, verb} | null` for the HUD
prompt, sends `interact` on E. In `mainmenu` mode it runs a slow cinematic camera
drift near the cabin instead. API: `pos: Vector3` (eye), `yaw`, `pitch`, `speed`,
`move: 'still'|'crouch'|'walk'|'run'|'sprint'`, `crouching`, `sitting`, `stamina 0..1`,
`teleport(x, y, z, yaw)`, `feet: Vector3`.

**`ctx.tools`** (c-player task, `js/player/tools.js`) — the three instruments (spec
§5.4, §6.2, §9.2):
- *Binoculars* (1, hold RMB to raise): circular twin-barrel mask, magnification by
  wheel between 4× and `stats.binoZoom`, true FOV = `binoFov / zoom`, hand sway that
  grows with zoom and shrinks with `binoStability` (and when crouched/sitting/holding
  breath), focus that must catch up when the distance at the centre changes (speed
  `binoFocus`; blur via CSS filter on the canvas), edge softness from `binoClarity`,
  raise time from `binoWeight`, darker image at night unless `lowLight`.
- *Camera* (2, RMB to raise, LMB shutter, hold for burst at `camBurst`): viewfinder
  frame with focus brackets, zoom 1–`camZoom`, autofocus at `camFocus`, shake from
  `camStability`/`longLens`, shutter sound + brief blackout, film counter; on shutter
  sends `photo` with `ctx.capture(640)` and the current pose/FOV/sharpness/shake.
- *Recorder* (3, LMB start/stop): level meter from `recState`, timer, on-axis
  indicator, live spectrogram when `stats.spectrogram ≥ 1`
  (`ctx.audio.getSpectrum()`); sends `recStart`/`recStop`.
- *Focused listening* (hold F): slows movement to 40 %, dims the HUD, calls
  `ctx.audio.setFocus(true)`; emits `focus {on}`.
API: `active: 'none'|'binoculars'|'camera'|'recorder'`, `raised: bool`, `zoom`,
`fov`, `sharp 0..1`, `recording: bool`, `select(name)`. Emits `tool {active, raised}`.

**`ctx.audio`** (c-audio) — Web Audio engine (created on first user gesture; emits
`audio:ready`). Listener follows the camera. Bird calls from `net:call` are
synthesized from `species.calls[i].notes` (waves: sine, whistle, buzz, trill, noise,
click — see `core.Note`) and played through an HRTF `PannerNode` at the bird's
position (follows the bird while it sings via `ctx.birds.get`), with inverse-distance
rolloff matched to `call.loud` (audible range ≈ `40 + 260·loud` m ×
`stats.hearRange`), air absorption + occlusion as a low-pass (`CallMsg.occ`, updated
with `ctx.world.canopyAt`), light reverb in forest. Ambience layers (spec §24): wind
(env.wind, louder in Windpeak/coast), rustling leaves, creek/water near water, surf on
the coast, rain (muffled under canopy), insects by day in summer, night ambience;
footsteps by `ctx.world.surfaceAt` and player move mode; wing-flap whirr for close
take-offs (`net:cue`); equipment sounds; subtle generative music pads that fade out
during focused listening. Focus mode: ducks ambience by ~12 dB (scaled by
`stats.noiseReduce`), narrows nothing visually. API: `resume()`, `setFocus(on)`,
`playCall(spIndex, callIndex, {gain?, seed?}) → {stop()}` (non-spatial, for journal /
guide playback), `getSpectrum() → Uint8Array` (analyser of the bird-call bus, 512
bins), `uiSound(name)` (`click page open close reward discover shutter error level
equip coin`), `level → 0..1` (current call-bus loudness).

**`ctx.kit`** (c-kit) — see `js/ui/kit.js`; import its functions directly.

### 5.3 Screens (names pinned; registered with `ctx.ui.register`)

| name | owner | opened by | content (spec §28–§30) |
|---|---|---|---|
| `mainmenu` | c-menu | boot | Continue (if `welcome.hasSave`), New Adventure (optional world-seed text field, blank = random; confirm if a save exists → `net.send('hello',{newGame:true, seed})` then `location.assign('?play=1')` after the new `net:welcome`), Journal, Equipment, Skills, Map, Quests, Collection, Settings, and Quit (only when `window.wildcallDesktop` exists → `wildcallDesktop.quit()`); live forest behind it; `closable:false`. Starting play: `ui.close('mainmenu')` then `bus.emit('game:start', {fresh})`. |
| `menu` | c-menu | Tab / K / I / Esc | tabs `character` (level, XP bar, rank, skill points, progression unlocks, currency, reputation, totals), `skills` (five-discipline tree, node states locked/available/purchased, tier requirements, costs, buy), `inventory` (item grid, rarity, description, stats, equip/unequip, sort, filter, capacity, use supplies), `equipment` (six slots, current gear stats, comparison vs. selected, upgrade options), `rank` (current/next rank, requirements with progress, unlocks), `settings` (all of `state.settings`, a fullscreen toggle and "Quit to desktop" when `window.wildcallDesktop` exists, "Return to main menu"); data `{tab}`. |
| `journal` | c-journal | J | sections `species` (grid by discovery level incl. mysteries with their evidence and an "Identify" button → `ui.open('identify', {mystery})`; species page: illustration, name, rarity, discovery status, habitat, locations, activity patterns from the player's own `phases`, vocalizations with playback, behaviours, photos, observations, identification confidence, editable personal notes), `photos`, `recordings` (playback + spectrogram), `locations`, `history` (Natural History lore), `rare` (Rare Discoveries); data `{section, species}`. Field-guide view of all species of unlocked regions (silhouette until identified; "compare similar"). |
| `map` | c-journal | M | a pannable, zoomable map of the unbounded world drawn from map tiles (`welcome.world.mapUrl` with `{tx}`/`{tz}`; only tiles containing explored cells are fetched) under sparse fog of war from `profile.explored`, player arrow, the cabin and a "home" bearing when off-screen, trails (per `stats.mapDetail`; hidden trails only if in `profile.trails`), discovered places from `profile.journal.locations`, NPCs, tracked-quest markers, region names over explored areas with lock state, the world seed. Never birds. |
| `quests` | c-journal | L | active/available/completed quests, objectives + progress, rewards, categories, tracking toggle. |
| `collection` | c-journal | O | collectibles found/missing by set, rarity, progress. |
| `identify` | c-encounter | T while observing, or from the journal | Observation & Identification: sketch built from known evidence (`kit.birdIllustration(…, {reveal})`), evidence list, habitat, behaviour, candidate table with confidence, field-guide browser with filters to compare, "Submit identification" (→ `identify`) and "Keep observing"; shows the `identifyResult`. data `{mystery}`. |
| `dialog` | c-encounter | `net:dialog` | NPC portrait, name/role, lines (click to advance), choices, quest offer with rewards, reputation; `closable:false` until a `bye`-kind choice exists. |
| `rewards` | c-encounter | `net:rewards` | XP, items, credits, journal updates, skill points, reputation, level-up; `overlay:true`. |
| `rareitem` | c-encounter | `net:rareItem` | item artwork, rarity, description, history, special effect; `overlay:true`. |
| `region` | c-encounter | `net:region` | Region Discovery card (name, tagline, habitats, species count, opportunities) or the "trail closed" explanation; `overlay:true`. |
| `rankup` | c-encounter | `net:rankUp` | new rank ceremony with unlocks; `overlay:true`. |
| `base` | c-base | `net:base` | Home Base: cabin illustration with stations — Research Desk (review mysteries/identify, analyze recordings, study species, research contracts board with submit), Equipment Station (equip/upgrade), Journal Display, Photography Wall (pin/unpin own photos), Storage (move items), Cabin Upgrades, Rest until (dawn/morning/midday/evening/night); data `{station}`. |
| `shop` | c-base | dialogue action / Finn | Finn's shop: items for sale, currency, rarity, stats with comparison to equipped, requirements, buy; upgrades tab. |

Screens other than overlays replace each other. A screen must fully re-render from
`ctx.state` on `open()` and on every `profile` event while open.

### 5.4 HUD (c-hud; spec §29.1 — minimal, subtle)

Compass strip (top centre; detail per `stats.compass`; clue bearings appear on it as
soft unlabeled ticks), region name (fades in on change), weather + time (+ forecast
strip when `stats.forecast > 0`), current tool + three quick slots, detection clue
panel (one soft card per live clue: direction, distance band, pitch, pattern, habitat,
confidence; fades by TTL; **never** a species name unless `clue.known`), movement-cue
ripples at the screen edge / in view, observation readout while a `sighting` is live
(clarity ring, evidence gained, "T — identify"), interaction prompt, tracked-quest
objective, stamina arc only when draining, film/recording indicators, toasts (stack in
`#toasts`), first-time hints when `settings.hints`. HUD hides in `mainmenu`, dims
while focus listening, and hides under screens.

### 5.5 Bus events

| event | payload | emitted by |
|---|---|---|
| `welcome` | Welcome | main |
| `profile` | Profile | main (every server profile) |
| `env` | EnvMsg | main (1 Hz) |
| `mode` | `{mode, prev}` | state |
| `net:<type>` | payload | net (every server message) |
| `net:chunk` | ArrayBuffer | net |
| `settings` | `{key, value, settings}` | state |
| `resize` | `{w, h}` | main |
| `action:<name>` / `action-up:<name>` | `{code}` | input |
| `mouse:down` / `mouse:up` / `mouse:wheel` | `{button}` / `{dy}` | input |
| `pointerlock` | `{locked}` | input |
| `ui:open` / `ui:close` | `{name, data}` / `{name, anyOpen}` (phase 3, §17.6) | ui |
| `store:adventure` | `{id}` (phase 3, §17.3) | store (main) |
| `soundring:follow` | `{id, pinned}` | soundring |
| `waypoints` | `{list, selected}` | minimap |
| `minimap:zoom` | `{zoom}` | minimap |
| `capture:before` / `capture:after` | `{}` (around a photograph's render, §18) | main |
| `game:start` | `{fresh}` | main / main menu |
| `toast` | Toast | main (server toasts) and any module (local toasts) |
| `world:ready`, `world:chunk` | — / `{cx, cz, lod}` | world |
| `interact:target` | `{id, label, verb} \| null` | player |
| `tool` | `{active, raised}` | tools |
| `focus` | `{on}` | tools |
| `region:enter` | `{region}` (client-side, from `world.regionAt`) | player |
| `audio:ready` | — | audio |
| `photo:taken` | `{img}` (local, before the server answers) | tools |

### 5.6 Controls

See `KEYMAP` in `js/core/input.js` (pinned). Mouse: move = look, RMB hold = raise
tool, LMB = primary action, wheel = zoom. `?nolock=1` = drag-to-look without pointer
lock; `?play=1` = skip the main menu; `?noprobe=1` = no first-run quality probe.
Q = follow the faced voice (again to let go). Phase 3: the mouse is captured again when
play resumes from a key press or click, and a "Click to look around" pill shows while
it is not (§17.5).

### 5.7 Look and feel

Stylised, soft, warm (spec §2.3, §23): low-poly rounded forms, flat/toon-ish shading
with vertex colours, gentle gradients, atmospheric fog, no photo textures. UI: spec
§2.4 palette via the CSS variables in `css/base.css` — field-journal paper, rounded
but not bubbly, generous whitespace, soft shadows, illustrated icons, subtle
animation. Class prefixes: `kit-`, `tool-`, `hud-`, `enc-`, `menu-`, `jr-`, `base-`.

---

## 6. Engine binary (stage 2)

`go run ./cmd/wildcall [-addr 127.0.0.1:8080] [-seed <text>] [-save <dir>]
[-daylen 0 (= the default day)] [-dev] [-open] [-parent-stdin] [-version]` — serves the embedded `web/` at `/`,
the WebSocket at `/ws`, map tiles at `/map/<tx>/<tz>.png`, photos at
`/photos/<id>.jpg`. `-seed` only sets the seed used when no save exists yet.

- `-addr 127.0.0.1:0` picks a free port. As soon as it is accepting connections the
  engine prints exactly one line to stdout: `WILDCALL_LISTENING http://127.0.0.1:<port>`
  (the desktop shell waits for this line).
- `-save` defaults to the OS user-config directory (`os.UserConfigDir()/Wildcall`).
- `-parent-stdin`: exit cleanly (after saving) when stdin reaches EOF, so the engine
  never outlives the desktop shell. It also saves and exits on SIGINT/SIGTERM.
- `-dev` serves `web/` from disk (edit client files without rebuilding) and enables
  debug commands; `-open` opens the system browser (development only).
- Always binds to loopback unless `-addr` says otherwise. One player session at a
  time (a new connection takes over the world; multiplayer is out of scope, spec §33).
- Pure Go, no cgo: must cross-compile with `GOOS=windows GOARCH=amd64 go build`.

## 7. Desktop app (`desktop/`, task `desktop`)

WILDCALL ships as a **standalone desktop app for macOS and Windows** — players never
see a browser or a URL. `desktop/` is an Electron shell: its main process starts the
engine binary (bundled under the app's resources as `bin/wildcall[.exe]`) with
`-addr 127.0.0.1:0 -parent-stdin -save <app.getPath('userData')>`, waits for the
`WILDCALL_LISTENING` line, then opens a single frameless-chrome-free game window
(1440×900, min 1024×640, dark background `#1c2a22`, title "WILDCALL", no menu bar on
Windows, standard minimal menu on macOS) that loads the printed URL. Quitting the app
closes the engine. If the engine fails to start or dies, show a plain error dialog
with the last lines of its output.

- Window: `contextIsolation: true`, no node integration, `autoplayPolicy:
  'no-user-gesture-required'`, `backgroundThrottling: false`, F11 / Ctrl-Cmd-F
  toggles fullscreen, navigation to anything but the engine origin is blocked.
- Preload exposes `window.wildcallDesktop = { quit(), toggleFullscreen(),
  isFullscreen() → Promise<bool>, platform, version, log(level, message),
  openLogs() → Promise, store }` (`log`/`openLogs`/`store`: §19.5 and §17.3). The client
  must work when it is absent (plain-browser development).
- Packaging with electron-builder: macOS `.app` + `.dmg` (arm64 and x64), Windows x64
  portable `.exe` + `.zip`; unsigned. `desktop/scripts/build-engine.mjs` cross-compiles
  the Go engine for each target into `desktop/build/bin/<platform>-<arch>/`.
  `npm run dev` runs the shell against `go run ./cmd/wildcall -dev`;
  `npm run dist:mac`, `npm run dist:win`.
- `.github/workflows/build.yml`: on push to `main` and on tags, run `go vet` + `go
  test ./...`, then build the macOS and Windows apps on native runners and upload them
  as artifacts (and attach them to a GitHub release on `v*` tags).
- The same client also runs in a normal browser for development (`-dev -open`).

## 8. Narrator (task `narrator`)

An original narrator accompanies the player: a warm, unhurried, gently wry
nature-documentary voice that *thinks aloud* as you explore — never an imitation of
any real person's voice or name. It makes the world feel observed and alive without
ever doing the player's work for them.

- `internal/narrator` (Go, pure, depends only on `core` and `proto`): an authored line
  bank plus the director that decides what is worth saying and when. API:
  `narrator.New(seed int64) *Narrator`, `(*Narrator).Offer(ev Event, now float64)
  (proto.Narration, bool)` and `(*Narrator).Idle(ctx Context, now float64)
  (proto.Narration, bool)` for unprompted musings; `State()/Restore()` so recently
  used lines survive a save. `Event` describes what just happened in terms the
  session already has (a heard call with its clue fields, a sighting, an
  identification result, a flushed bird, a photo or recording result, a place or
  region discovered, weather/phase changes, rank/level, cabin arrival, long stillness).
- **Never spoils.** For a bird the player has not identified, lines may only draw on
  what the player has perceived (the clue's pitch/pattern/habitat/distance, the
  evidence gathered so far) — "A high, insistent trill, low in the thicket.
  Something small, I'd wager, with a great deal to say." Species names, families and
  facts appear only for species in the player's journal. Rarity is never announced.
- Pacing: at most one line every ~35 s (priority 0), sooner for higher priorities;
  never repeats a line within a long window; falls quiet when little is happening;
  never comments on every bird. Lines are short (one or two sentences, ≤ 25 words).
- `web/js/narrator/` + `css/narrator.css`: speaks `net:narrate` lines with the Web
  Speech API using the best available British English system voice (prefer a calm
  male voice; `settings.narratorVoice` overrides), rate ~0.92, volume
  `settings.volNarrator × volMaster`, and shows each line as an elegant caption in
  `#narrator` (always shown, even when no voice exists). Honours `settings.narrator`
  (off / sparse / normal / chatty), queues by priority and TTL, and stays silent while
  the player is focus-listening, recording, or in a dialogue. `ctx.narrator = { say(text,
  opts), stop(), voices() }`. The voice backend is isolated behind one small function
  so a recorded or neural voice pack can replace it later.

---

# Phase 2 — lush world, living trees, foraging, a real voice

Everything below was added after the first playable build. The rules for parallel
work at the top still apply. New ownership:

| Task | Owns |
|---|---|
| `world2` | `internal/world` (tree models, perches on real branches, nest-site perches, forage plant placement) |
| `nests` | `internal/species`, `internal/eco`, `internal/field` (nest data, nesting behaviour, nest photos) |
| `larder` | `internal/progress`, `internal/content` (plants, ingredients, food, recipes, buffs) |
| `voice` | `internal/narrator`, `web/js/narrator/`, `web/css/narrator.css`, `tools/voice/`, `web/voice/` |
| `birdsong` | `web/js/audio/`, `tools/birdsong/`, `web/birdsong/` |
| `c-ground` | `web/js/world/` except the three files below (terrain material, grass, ground cover, water, streaming) |
| `c-trees` | `web/js/world/vegModels.js`, `vegetation.js`, `season.js`, new `web/js/world/trees/` |
| `c-skyfx` | `web/js/sky/`, `web/js/fx/` |
| `session2` (stage 2) | `internal/game`, `internal/save`, `internal/server`, `cmd/wildcall` |
| `c-field` (stage 2) | `web/js/forage/`, `web/js/nests/`, `web/css/forage.css`, plus the small hooks it needs in `web/js/ui/journal`, `web/js/ui/base`, `web/js/ui/hud`, `web/js/birds`, `web/js/props` |

## 9. Seeing your own work — the screenshot harness

`tools/shot/shot.cjs` (read its header) renders the running game in a hidden window
and writes PNGs, so visual work can and must be checked by eye:

```
# 1. your own engine (pick your own port and a throwaway save dir; -dev serves web/ from disk)
go build -o /tmp/wc-<you> ./cmd/wildcall && /tmp/wc-<you> -dev -addr 127.0.0.1:<port> -save "$(mktemp -d)" -seed scenic &
# 2. screenshots (default tour of the home valley at several times of day, or your own --plan)
ELECTRON_DISABLE_SECURITY_WARNINGS=1 desktop/node_modules/.bin/electron tools/shot/shot.cjs \
    --url http://127.0.0.1:<port> --out /tmp/shots-<you> [--plan my-plan.json]
# 3. look at the PNGs with your image-reading tool, change code, repeat (the page reloads from disk each run)
```

The harness prints console errors and a frame-rate reading. Stop your engine when you
finish. Never open a visible window or a browser.

## 10. Art direction: lush, scenic, stylised

The target is the look of a hand-painted stylised world — think of the meadows and
forests of a Ghibli film or the best stylised Unreal scenes: **bright, lush, soft and
inviting**. Concretely:

- **Lush ground.** Dense, soft, wind-rippled grass that covers meadows and clearings
  (thousands of blades near the camera, fading smoothly into the terrain colour with
  distance — no visible end), wildflowers in drifts, ferns and leaf litter under
  trees, moss, reeds at the water. The bare flat green carpet must be gone.
- **Trees with real structure** (§11): visible trunks, limbs and branches carrying
  soft, full, layered foliage; believable species silhouettes (spreading oak, slender
  white-barked birch, layered pine); foliage shaded as soft masses (gradient from a
  warm lit top to a cool shaded underside, never faceted black), a little light
  through the leaves at the edges, gentle wind.
- **Light.** Warm golden sunlight, cool sky-blue shade, soft shadows on the ground
  under trees (dappled), long light at dawn and dusk, visible light shafts through
  the canopy and mist in the morning, a soft bloom on the brightest things, a gentle
  filmic grade (rich greens, warm highlights, slightly lifted blacks — never grey,
  never neon). Night is deep blue and readable, with moonlight, stars and fireflies.
- **Depth.** Strong atmospheric perspective: each ridge and tree line a step paler
  and bluer; distant hills readable as layered silhouettes; big soft cumulus clouds
  with lit tops and shaded bases; a real sun and moon.
- **Water.** Clear near the bank with the bed showing, deepening to a rich teal/blue,
  a soft foam line and darker wet edge at the shore, moving highlights, sky colour
  reflected at grazing angles, lily pads and reeds. No milky slabs, no white bands.
- **Shape and colour.** Chunky, rounded, slightly exaggerated shapes; colour does the
  work of detail; palettes per region type stay distinct (Greenhollow lush greens,
  Amberwood gold and rust, Frostveil blue-white, Murmur Marsh olive and ochre,
  Windpeak grey-violet rock and heather, Whispering Coast pale sand and sea-blue).
- **Cohesion.** Terrain, plants, props, birds and UI must look like one world.
- **Performance.** 60 fps at 1280×720 on an integrated-GPU laptop at "medium". The
  harness prints fps on this machine (it reaches ~120 today); stay above 90 here.
  Use instancing, LOD and distance fades; keep draw calls under ~900.

Post-processing: `ctx.post` (module `web/js/fx/`) owns the final render — main.js
calls `ctx.post.render(dt)` when it exists, also for photographs (`ctx.capture`).
`three/addons/` resolves to `web/vendor/three-addons/` (EffectComposer, RenderPass,
ShaderPass, OutputPass, UnrealBloomPass, SMAAPass and their shaders are vendored; ask
in your report if you need another official addon). Post effects must respect the
quality setting (low = none) and must not blur the picture when the binoculars or
camera are raised.

## 11. Trees with branches, birds on them, and nests

**Tree models.** `internal/world` generates `core.TreeVariants` (6) branching models
for every tree kind (`VegKind.IsTree()`: oak, birch, pine, snag, amber oak, amber
birch, snow pine, sweet chestnut): `(*World).TreeModels() []proto.TreeModel`,
deterministic and the same for every seed (they are species shapes, not world
content). An instance uses model `variant % 6` with its scale and Y rotation. Shapes
follow the real trees: oak — short stout trunk, heavy spreading limbs, broad domed
crown; birch — slim, leaning slightly, ascending limbs with fine drooping ends;
pine — straight trunk, whorls of near-horizontal branches, open layered crown, bare
lower trunk on big ones; snag — dead, bare broken limbs; chestnut — tall, spiralling
limbs, big crown. 25–70 branch segments and 6–18 foliage masses per model. The
welcome message carries all models (`welcome.trees`).

**Perches come from the model.** For every tree instance the world derives perches by
transforming points of its model: `branch` perches *on* limb segments in the outer
crown (the bird's feet on the top of the limb; cover from how much foliage surrounds
it), `canopy` perches on twigs inside foliage masses, `trunk` perches on the trunk
surface, `snag` perches on bare tips, `fork` perches where two sturdy limbs meet, and
`cavity` perches on the trunks/limbs of large old trees (oak, birch, snag, chestnut;
radius ≥ 0.18 m; 1.5–9 m up). Elsewhere the world provides `bank` perches (steep
earth banks beside water) and `ledge` perches (cliff and crag ledges, sea stacks).
A bird reported at a branch perch must visibly stand on that branch in the client.

**Client trees** (`c-trees`) build each model once from `welcome.trees` — tapered
limb geometry plus soft stylised foliage around each `TreeLeaf` — and instance it.
The foliage must hide small birds inside it and leave outer branches visible.

**Nests** (`nests` task). Every species carries its real nesting habit in
`Species.Nest` (`core.NestInfo`: site type, perch kinds, height range, season, size,
description) — accurate to the real bird: wren a domed ball low in thick cover; robin
a cup low in a bank or ivy; blackbird and song thrush cups in shrubs and forks; tits,
nuthatch, treecreeper, woodpeckers and tawny owl in cavities; long-tailed tit a domed
lichen ball in bramble; goldcrest a pendant cup under a conifer branch; buzzard,
raven and heron big stick platforms high in trees (or crags); kingfisher a burrow in
a waterside bank; mallard and moorhen on the ground or floating among reeds; reed
warbler woven among reed stems; bittern in reeds; gulls, cormorant and eagle on
ledges; puffin a burrow in turf; ptarmigan a ground scrape; winter visitors `none`.
In the breeding season the ecosystem pairs resident birds; each pair owns a nest on a
suitable perch in its territory (deterministic per population cell), passing through
`NestBuilding` → `NestEggs` → `NestChicks` over the season, with the adults showing
`ActNesting` (carrying material, visiting, sitting). Old nests remain as `NestOld`
until the next spring. `Ecosystem.Nests` reports them; the session streams them
(`nests` message — never the species). Getting too close to a nest makes the adults
alarm and leave until the player backs off (no punishment beyond that).
**Finding a nest** (observing it at clarity ≥ 0.5 or photographing it) records a
`NestEntry` and pays XP once per nest species (as "unique behaviour", 75) — the owner
is named in the journal only if the player has identified that species. **Nest
photos**: `field` adds the tag `nest` (and `nest:chicks` etc.) when a nest is in
frame and reasonably clear, with a score bonus; first nest photo per species pays the
photo XP again.

## 12. Foraging and the field kitchen

Wild plants can be picked and turned into food and drink that give a timed bonus.
Realistic and gentle: real temperate plants with their real seasons and habitats,
honest uses, no magic. Spec rule 8 holds (cozy; nothing harmful, nothing punishing).

**Plants** (`VegKind` 18+, placed by the world in fitting region types and habitats
at natural densities — a handful per forested chunk, clustered, seasonal availability
decided at pick time; they are in the chunk vegetation list at LOD 0 and 1). Pinned
plant ids → ingredient item ids:

| plant id | VegKind | yields (season) |
|---|---|---|
| `bramble` | 18 | `blackberry` (late summer, autumn) |
| `wild_strawberry` | 19 | `wild_strawberry` (summer) |
| `bilberry` | 20 | `bilberry` (summer, early autumn) |
| `elder` | 21 | `elderflower` (spring), `elderberry` (autumn) |
| `dog_rose` | 22 | `rosehip` (autumn, winter) |
| `hazel` | 23 | `hazelnut` (autumn) |
| `sweet_chestnut` | 24 | `chestnut` (autumn) |
| `nettle` | 25 | `nettle` (spring, summer) |
| `wild_garlic` | 26 | `wild_garlic` (spring) |
| `water_mint` | 27 | `water_mint` (spring, summer, autumn) |
| `chamomile` | 28 | `chamomile` (summer) |
| `young_pine` | 29 | `pine_tips` (all year; best in spring) |
| `chanterelle` | 30 | `chanterelle` (summer, autumn) |
| `penny_bun` | 31 | `penny_bun` (autumn) |
| `sea_buckthorn` | 32 | `sea_buckthorn` (autumn, winter) |
| `samphire` | 33 | `samphire` (summer) |
| `cloudberry` | 34 | `cloudberry` (summer) |
| `wild_thyme` | 35 | `wild_thyme` (spring, summer, autumn) |

Pantry staples sold by Finn: `oats`, `honey`, `flour`.

**Food** (pinned ids; `larder` decides inputs, durations and effects within these
bounds: every effect is a modest additive change to existing `core.Stats` fields that
makes sense for the food; durations are real minutes (`BuffDef.Minutes`): raw 2–5, snacks 5–8, drinks 12–15, meals 20–25; one active
buff per slot `drink | meal | snack`): teas `pine_tip_tea`, `mint_tea`,
`chamomile_tea`, `thyme_honey_tea`, `nettle_tea`; cordials and syrups
`elderflower_cordial`, `elderberry_syrup`, `rosehip_syrup`, `sea_buckthorn_juice`;
snacks `berry_oat_bars`, `hazelnut_trail_mix`, `roasted_chestnuts`,
`cloudberry_preserve`, `bilberry_tart`; meals `nettle_soup`, `wild_garlic_flatbread`,
`mushroom_broth`, `forager_stew`, `samphire_salad`. Raw berries and nuts can be eaten
as they are for a small, short snack effect. Suggested flavour of effects: pine-tip
tea steadies the hands; mint wakes the ears; chamomile calms (wildlife settles
sooner, quieter approach); bilberries help the eyes at dusk; oat bars and nuts feed
long walks; a hot meal makes rain and cold matter less.

**Rules.**
- Picking: E on a forage plant within 2.5 m sends `forage {id}` (id format on
  `proto.ForageMsg`). The session checks distance, season and regrowth
  (`profile.forage[id]` = day picked; bears again after `PlantDef.Regrow` days) and
  pack capacity, adds 1–3 ingredients (`ForagedMsg`), records the plant in the
  herbarium (`journal.plants`) the first time (+25 XP once per plant — never again),
  and teaches the recipes whose `Learn` is `plant:<id>`.
- Cooking: `cook {recipe, qty}` at the cabin (kettle and stove recipes) or within
  12 m of any `camp` POI (kettle recipes) when the recipe is known and the inputs are
  in the pack. Starting recipes: `pine_tip_tea`, `mint_tea`, `nettle_tea` (`berry_oat_bars` is learned on the first bramble pick).
- Eating/drinking: `use {item}` on a food or edible ingredient applies its `BuffDef`
  as a `proto.Buff` (replacing the current buff in that slot); `ComputeStats`
  includes active buffs; expired buffs are removed on the tick and the profile pushed.
- No XP or credits for repeat picking or cooking (spec §7.4, §22). First time cooking
  each recipe pays 20 XP once.
- Quests: `content` adds a few foraging/cooking quests using new objective kinds
  `forage` (Target plant id | "any") and `cook` (Target recipe id | "any") and `eat`.

**Client** (`c-field`): renders the forage plants from the chunk vegetation lists
(`ctx.world.vegOf(cx, cz)` → the parsed LOD-0 vegetation array of a loaded chunk, in
wire order, each `{kind, variant, x, y, z, scale, rot}`; the world module must skip
kinds ≥ 18 in its own rendering) as charming recognisable plants with their fruit,
flowers or caps shown only when they can be picked this season and are not in
`profile.forage`; a "Pick" interaction (short crouch-and-pick motion, soft sound);
buff chips on the HUD with time remaining; a `cook` screen (opened from a new
"Kitchen" station in the home base and by interacting with a camp's fire): known
recipes, what you have, what is missing, the effect, cook; a Herbarium section in the
journal (pressed-plant style pages: drawing, names, how to recognise it, uses,
caution, season, where found); ingredients and food in the inventory with "Eat".

## 13. The narrator's voice (task `voice`)

The narrator is the player's own inner voice: the mumbled thoughts of the naturalist
you are playing (§8 still applies: original character, never a real person's voice or
name, never spoils an identification).

- **More to say.** (a) When the player spots a bird they have identified, he may
  mumble one of its `Species.Facts` — every species gets at least six short, true,
  interesting facts (owned by `nests` in the species data; `voice` wires them in,
  rotating without repeats). (b) Activity mumbles: short, in-the-moment, first-person
  asides for doing things — picking each plant (2–3 lines per plant id of §12:
  "Mm. Blackberries. One for the pot, one for me."), cooking and tasting each food,
  filling the pack, finding a feather, opening an old cache, climbing a tower,
  wading the creek, sheltering from rain, sitting down to wait, finding a nest (by
  site type, never naming an unidentified owner), raising the binoculars on nothing,
  running out of film. New `narrator.Event` kinds for these (`Foraged`, `Cooked`,
  `Ate`, `NestFound`, `Collected`, `Climbed`, `Waded`, `Sheltered`, `SatDown`,
  `EmptyView`, `OutOfFilm`…) with an `Item` field for the plant/food/site id.
  Occasional, not constant: the same pacing budget as before.
- **Pregenerated voice.** Every line the narrator can ever say is known ahead of
  time, so the voice is generated once and shipped. `narrator.AllLines()` enumerates
  every final spoken sentence with a stable id (first 16 hex chars of the SHA-256 of
  the exact text); `proto.Narration.ID` stays a counter, and the client keys audio by
  hashing `text` the same way. Templates with slots must be made finite: rewrite
  them so that the number of distinct sentences stays manageable (target ≤ ~2 500
  lines in total) — prefer whole authored sentences over combinatorial slots.
  `tools/voice/generate.mjs` (Node 22, no dependencies) reads the line list (from
  `go run ./cmd/wildcall -narrator-lines` or a small Go tool), calls the OpenRouter
  API to synthesise each line, and writes `web/voice/<id>.<ext>` plus
  `web/voice/manifest.json` (`{voice, model, lines: {id: {file, dur}}}`). It must be
  resumable (skip existing files), rate-limited, retrying, with `--dry-run` (count,
  estimated cost), `--limit N`, `--only <ids>` and `--sample` (a dozen representative
  lines in several candidate voices into `tools/voice/samples/` for the user to
  choose from). The API key comes from the `OPENROUTER_API_KEY` environment variable
  or a git-ignored `.env` file in the repo root; never print it, never commit it.
  Look up the current OpenRouter documentation for audio/speech output before
  writing the client code. Voice direction: a calm, warm, slightly gravelly older
  British man speaking softly to himself, close to the microphone, unhurried, with
  quiet delight — an original voice, not an impression of anyone.
- **Playback.** `web/js/narrator/voice.js` plays the pregenerated file for a line
  when the manifest has it (through the audio engine's bus if available so it obeys
  the volume settings and ducks under focus listening) and falls back to speech
  synthesis only when it does not. `web/voice/` is embedded in the engine binary.

### §13b Spoken dialogue (addition: the people's voices)

Every line a person says in a conversation (an entry of `proto.DialogNode.Lines`;
never the player's choices) is pregenerated in that person's own voice.
`content.SpokenLines()` lists them as `{Speaker, Text}` by running the real dialogue
functions over a sweep of player states; `internal/content/spoken_test.go` plays every
conversation through every branch (fresh, mid-game and late-game players, with and
without a name, plus random players) and fails if a shown line is missing, so a new
or edited line must stay enumerable: no player name, no free-running number or
title in a spoken sentence (counts up to the species catalog and rank / region /
discount values are fine: they are enumerated). `go run ./tools/voice/npclines`
prints `[{id, speaker, text}]` (id as §13). The cast is `tools/voice/cast.json`
(speaker → Gemini voice, performance direction, speed; never the narrator's
Algenib, never an imitation of a real person). `node tools/voice/generate.mjs --npc`
writes `web/voice/npc/<speaker>/<id>.ogg` and `web/voice/npc/manifest.json`
`{model, format, speakers: {id: {voice, model, style}}, lines: {"<speaker>:<id>":
{file: "<speaker>/<id>.ogg", dur}}}` (`file` is relative to `web/voice/npc/`); it is
resumable, re-records a person whose cast entry changed, and prunes clips of lines
no longer spoken. The client plays the clip for (node.npc, sha256(line)[:16]) on the
voice bus; a line without a clip is shown as text only: never system speech
synthesis. The narrator's pack and its default (off) are unaffected.

## 14. Real bird sound (task `birdsong`)

So that players really learn birds, every species should be heard as it really
sounds. The audio engine gains a **sample path**: when `web/birdsong/manifest.json`
lists recordings for a species' call (`{species: {<species id>: {<call index>:
[{file, dur, gain}]}}, credits: [...]}`) it plays one of them through the same
spatial chain (position following the bird, distance roll-off, air absorption and
occlusion filters, reverb send) instead of the synthesised call; otherwise it falls
back to synthesis. Recordings are short (2–12 s), trimmed to the vocalisation,
loudness-normalised, mono, Ogg/Opus or MP3. `tools/birdsong/` holds a fetch tool that
finds suitable openly licensed recordings for each species and call type (song /
call / alarm / drumming) from a public archive, records the licence, recordist and
source URL for every file in `web/birdsong/CREDITS.md` and the manifest, and
converts them. **The tool must not download anything by default**: `--plan` writes
the candidate list (species, recording id, licence, length, quality, URL) for the
user to approve; `--fetch` runs only when explicitly invoked. Journal playback
(`ctx.audio.playCall`) uses the same recordings. Only recordings whose licence
permits redistribution with attribution may be used; note any non-commercial terms
prominently in the plan.

---

# Phase 3 — one game

Phase 3 turns the pieces into one game a friend can be handed: one guidance spine,
one HUD material, numbers that mean what the engine does, a night that is playable,
side systems that pay back into birding, and a shell that survives relaunches. The
rules for parallel work at the top still apply. The lead's foundation (this section's
interfaces) landed first; eight packages build on it.

## 15. Ownership (phase 3)

| Package | Owns |
|---|---|
| P1 Guidance spine: quests, dialogue, onboarding | `internal/content/**` (all files: dialogue_*.go, dialogue.go, quests*.go, tracker.go, validate.go, regions.go, npcs.go, recipes.go); `internal/game/singer.go`; `web/js/ui/journal/quest-logic.js`, `quests-screen.js`; `web/js/ui/hud/quest.js`, `hints.js`, `nudges.js`, `search-area.js`; `web/js/ui/encounter/dialog.js` |
| P2 Hear and identify (by day and by night) | `internal/field/` hearing.go, candidates.go, observe.go, evidence.go, knowledge.go, clarity.go, clueboard.go, nest.go (and their tests); `internal/game/journal.go`, `actions.go`, `nests.go`; `internal/eco/lure.go`; `web/js/ui/encounter/index.js`, `identify.js`, `logic.js`; `web/js/ui/soundring/**`; `web/js/world/trees/leafWindows.js`; `web/js/ui/journal/journal-species.js`, `species-logic.js`, `journal-screen.js` |
| P3 Camera, optics, tools and stances | `internal/field/photo.go`, `recording.go` (and tests); `internal/progress/items_camera.go`, `items_optics.go`, `items_misc.go`; `web/js/player/**`; `web/css/tools.css`; `web/js/viewmodel/**`; `web/js/world/groundField.js`; `web/js/ui/toolkeys/**`; `web/css/toolkeys.css` |
| P4 Day rhythm, night life and side systems | `internal/env/**`; `internal/eco/**` except lure.go; `internal/species/greenhollow.go`; `internal/game/tick.go`, `larder.go`; `internal/progress/items_larder.go`, `larder.go`; `internal/world/forage.go`; `web/js/forage/**`; `web/css/forage.css` |
| P5 Progression, pack, shop and cabin screens | `internal/progress/**` except items_camera.go, items_optics.go, items_misc.go, items_larder.go, larder.go; `internal/game/interact.go`; `web/js/ui/base/**`; `web/css/base-screen.css`; `web/js/ui/menu/**` except mainmenu.js, gamemenu.js, tab-settings.js, controls.js; `web/css/menu.css`; `web/js/ui/kit/**`; `web/css/kit.css`; `web/js/ui/encounter/rewards.js`, `rewardlogic.js`, `rareitem.js`, `rankup.js`, `itemlogic.js` |
| P6 One HUD and feedback layer | `web/js/ui/hud/index.js`, `toasts.js`, `sighting.js`, `clues.js`, `compass.js`, `weather.js`, `visibility.js`; `web/css/hud.css`; `internal/game/standing.go` |
| P7 World, map and 3D look | `internal/world/**` except forage.go; `internal/game/player.go`, `moments.go`; `web/js/world/**` except groundField.js and trees/leafWindows.js; `web/js/props/**`; `web/js/fx/**`; `web/js/sky/**`; `web/js/ui/journal/` map-data.js, map-screen.js, map-world.js, regions.js, region-memory.js, fog.js, mapmath.js, tile-cache.js; `web/js/ui/minimap/**`; `web/css/minimap.css`, `web/css/journal.css`; `web/js/ui/encounter/portrait.js`, `region.js` |
| P8 Friend-ready shell: install, persistence, reporting, title and settings | `desktop/**`; `.github/workflows/**`; `README.md`; `cmd/wildcall/**`; `internal/game/session.go`; `internal/save/**`; `internal/server/**`; `web/js/ui/menu/mainmenu.js`, `gamemenu.js`, `tab-settings.js`, `controls.js`; `web/js/narrator/**` (settings removal only) |
| lead (shared; use, do not restructure) | `web/js/core/*` (bus, net, state, store, input, ui, quality-probe), `web/js/main.js`, `web/index.html`, `web/css/base.css`, `web/js/ui/kit.js`, `internal/core`, `internal/proto`, `internal/game/identity.go`, `docs/contract.md` |

A change in a file you do not own: only a few lines, marked with a comment naming your
package (`// [P3 hook]`), after re-reading the file; list it in your report. The
foundation's own hooks are marked `[foundation]` / `[foundation hook]`.

Integration order: proto + core + store first (done). Then P1/P7 (`turnInTarget` → map
markers), P2/P6 (`Clue.familiar`), P3/P6 (`tools:raised` compact card) and P3/P2 (nest
visibility in photo scoring) agree on their small interfaces. Finally a whole-build play
pass of the friend-test checklist by the lead.

## 16. Decision record (phase 3)

Settled by the owner's defaults: a game day lasts **40 real minutes** and a new game
starts at **06:00**; faction display names are **Field Naturalists, Research Society,
Rangers, Finn's Outfitters** (the shop says "Finn's trust"); New Adventure asks for an
**optional name** (empty → screens show only the rank, never "Naturalist" as a name);
the **rank gates** around the valley stay. The spoken narrator stays **off** by default
and nothing may depend on it. The finding aids (larger birds, outline, leaf windows, song
ripples, sound ring, one clue card, Q) stay **on** by default. Popups are few and calm.
Nothing is published (no tags, releases or uploads): prepare, do not ship.

- **(a) Photo grading by apparent size with a weak-link cap.** Stars are capped by the
  weakest of focus, visibility, light and apparent size (`Photo.apparentScale`, what the
  player saw in the frame), so a speck or a dark frame cannot earn 3–4 stars. This
  resolves BL (lower the minimum size / scale by enlargement) against TC (raise the
  minimum size): scoring what the player sees keeps the aids and the stars in agreement.
- **(b) Buffs in real minutes:** raw 2–5 (berries 3), cooked snack 5–8, drink 12–15,
  meal 20–25 (`BuffDef.Minutes`; `BuffDef.Hours` is always 0; validation enforces the
  ranges). Resolves PR (×4–6) against WO (×8–10): lengths tied to the walk scale, not a
  multiplier on game hours. Every duration shown is the one the engine uses, and says
  "minutes". [R7] They run on the game clock, so they hold while the world is paused (§19).
- **(c) Hint memory per adventure in ctx.store, not in server flags.** Resolves FH/TC/FR:
  one fix covers the desktop port reset and the second friend on the same machine, with
  no engine message.
- **(d) Toast rules:** at most 2 visible; same `group` merges into one card with a count;
  reputation is a suffix on the toast that caused it, never a card of its own; toasts are
  held while `ui.isOpen()` and released on the last `ui:close`. Client-side merging was
  chosen over Go-side folding because it covers every source at once.
- **(e) Night:** visual identification fades with light; identification by ear is always
  allowed. The spec's sound-led identity is how the night stays playable.
- **(f) Dialogue hubs list all available quests and put topics in a submenu,** rather than
  keeping the two-pitch cap: the quest log must never point to a pitch that does not exist.
- **(g) Starter camera `CamQuality` 0.6,** rather than rewording Field Test, so effort is
  rewarded.
- **(h) Locked regions:** the modal card once per region type, then a quiet toast.

## 17. Foundation interfaces (phase 3)

### 17.1 Wire format 0.2.0 (`internal/proto`)

`proto.Version` is now `"0.2.0"` (the wire format, not the app). All new fields are
additive and optional (omitted when empty), so older code paths see the same messages.

| message | field | type | meaning | filled by |
|---|---|---|---|---|
| `Welcome` | `build` | string | engine build for bug reports: VCS revision (7 hex, `+dirty`), else module version, else `dev`; `proto.BuildInfo()`, overridable at link time with `-X github.com/Rik-Stokmans/wildcall/internal/proto.BuildOverride=…` | foundation |
| `Welcome` | `adventureId` | string | stable for one adventure (kept in `save.File.AdventureID`), new for every New Adventure (`"a"` + 16 hex); a save from before ids gets `"seed-<seed base36>"` | foundation |
| `Welcome` | `saveNotice` | string, omitempty | one calm sentence when the previous save could not be opened and was moved aside (names the kept file and the save folder); cleared when a New Adventure starts; `""` otherwise | foundation; P8 shows it on the title |
| `Clue` | `familiar` | bool, omitempty | the player has identified this species and knows the voice as "a familiar voice", even when `known` is `""`; never names a species by itself | P2 |
| `Toast` | `group` | string, omitempty | merge key for the client (`"quest:<id>"`, `"buy"`, `"level"`, `"rep:<faction>"`…); `""` = the client groups by kind + title | engine senders (P1/P5/P6…); P6 merges |
| `RareItemMsg` | `stored` | bool, omitempty | the pack was full, the item went to cabin storage | P5 (interact.go) / P2 (journal.go) |
| `Photo` (client → server) | `apparentScale` | float, omitempty | [P3] how much larger than life the client drew the bird nearest the middle of the frame (`birds/visibility.js` exaggeration, 1..3, clamped by the engine); the engine grades size × apparentScale, i.e. what the player saw. `fov`/`aspect` are the viewfinder frame's (82 % of the screen). 0 / absent = no bird in frame, true size | P3 sends and grades |
| `LureMsg` | `radius` | float, omitempty | metres from which seed-eaters come (30) | foundation (`lure.msg`) |
| `LureMsg` | `life` | float, omitempty | real seconds of seed left when sent; 0 = lasts (garden feeder) or gone | foundation; P4/P7 draw it |

### 17.2 Core (`internal/core`)

- `core.BaseStats()`: `TrackSigns` **20** (feathers and signs glint from 20 m; skills and
  the Explorer's Lens add to it); `PackW × PackH` **3 × 3** (the pockets of your clothes),
  `Capacity` 9. The **Canvas Satchel** now has mods `{packW: 2, packH: 1}`, so a new player
  still carries a 5 × 4 grid; every other pack gained the same +2/+1, so their grids are
  unchanged (Explorer 6×5, Expedition 7×6, Research 8×6). Validation allows a tier-1
  backpack's mods only when they are `packW`/`packH`. `progress.StartingStats()` is the
  stats of a new profile (base + satchel grid); compare a fresh profile against it, not
  against `BaseStats()`.
- `core.FactionName(key string) string` → `"Field Naturalists"`, `"Research Society"`,
  `"Rangers"`, `"Finn's Outfitters"`; unknown keys come back unchanged. Constants
  `core.FactionNaturalists|FactionResearch|FactionRangers|FactionOutfitters` and
  `core.Factions` (display order). Use it for headings and toast titles;
  `content.FactionTitle` stays for use inside a sentence.

### 17.3 The persistent client store: `ctx.store` (`web/js/core/store.js`)

The desktop app starts the engine on a random port, and browsers key `localStorage` by
origin, so nothing kept there survives a relaunch. `ctx.store` is a **synchronous**
key-value store backed by `window.wildcallDesktop.store` (`<userData>/store.json`) when the
shell provides it, else `localStorage` (every access in try/catch, keys prefixed
`wildcall:`), else memory. Values are JSON.

```js
ctx.store.machine                 // namespace 'machine': this computer
ctx.store.adventure               // namespace 'adventure:<welcome.adventureId>' (follows the bound adventure)
ctx.store.ns(name)                // any namespace by name
ctx.store.adventureId             // '' before the first welcome
ctx.store.backend                 // 'desktop' | 'local' | 'memory'
ctx.store.bindAdventure(id, { seed, hasSave })  // main.js, on every net:welcome, before any module

ns.get(key, fallback = null)      // the stored JSON value, or fallback (also on corrupt data)
ns.set(key, value) → boolean      // true when it reached persistent storage (the value is kept for the session either way)
ns.remove(key)
ns.keys() → string[]
ns.storage                        // localStorage-like {getItem, setItem, removeItem} over raw strings
```

Bus: `'store:adventure' {id}` when the bound adventure changes (it is bound inside
`net:welcome` handling, before `welcome`). Before the first welcome `store.adventure` is a
scratch map that is never persisted: read per-adventure memory on `store:adventure` or
`welcome`, not in `init`.

Keys in use:

| namespace | key | value | owner |
|---|---|---|---|
| machine | `settings` | `state.settings` object (loaded by `createState(bus, store)`, saved by `setSetting`) | lead / P8 |
| machine | `qualityProbe` | `{fps, switched, at}` once the first-run probe ran | lead |
| machine | `migrated.settings`, `migrated.adventure` | one-time migration markers | lead |
| adventure | `wildcall.hud.hints.v1` | hint memory (`HintTracker`) | P1 / P6 (switch from localStorage) |
| adventure | `wildcall.waypoints.<seed>` | waypoints (`createWaypointStore`) | P7 (switched: `[foundation hook]` in minimap/index.js) |
| adventure | `wildcall.regions.<seed>` | region memory | P7 (switch `region-memory.js` from localStorage) |

One-time migration of the pre-store `localStorage` keys: `wildcall.settings.v1` →
machine `settings`; `wildcall.hud.hints.v1`, `wildcall.waypoints.<seed>`,
`wildcall.regions.<seed>` → the same key names in the first adventure bound with
`hasSave` (the adventure that existed before the store). So a module switches by passing
`ctx.store.adventure.storage` where it passed `localStorage`.

Desktop side (`desktop/src/store.js`, `preload.js`, `main.js`): `window.wildcallDesktop.store`
= `{ get(key) → string|null, set(key, value: string) → boolean, remove(key) → boolean,
keys() → string[] }`, synchronous IPC (`wildcall:store-get|set|remove|keys`, answered only
for the game's own page). The map lives in the main process; writes reach
`<userData>/store.json` within 250 ms and on quit, atomically (temp file, fsync, rename).
An unreadable file is kept aside as `store.corrupt-<ms>.json`. Limits: key ≤ 512 chars,
value ≤ 4 MB, total ≤ 32 MB. `window.wildcallDesktop.version` is the app version.

### 17.4 Shared client state and boot (`main.js`, `core/state.js`)

- `createState(bus, store)`; `loadSettings(store)` → the saved settings object (or `{}`).
- `state.app = { version, build, desktop, platform }`: the app version from
  `wildcallDesktop.version` (`''` in a browser), the engine build from `welcome.build`.
  The title footer (P8) shows `v<version> · <build>`.
- `ctx.store` (above). `ctx` keeps every earlier field.
- Boot text "Waking the forest…". On `net:close` (outside boot) a persistent paper card
  "The forest has gone quiet" with **Reconnect** (reloads the page) replaces the old
  fading toast; `#conn-lost` in `base.css`.
- `module:error` {path, error}, frame errors, `window.onerror` and unhandled rejections
  go to the console and to `window.wildcallDesktop.log?.(level, message)` — **P8 adds
  `log(level: 'error'|'warn'|'info', message: string)` to the preload** (writing the log
  file); until then the call is a no-op.
- First-run quality probe (`core/quality-probe.js`): when the player never chose a quality
  and the probe never ran on this machine, 5 s of play (after 2 s to settle) are measured;
  below 40 fps the quality switches to `low` with one quiet toast ("Graphics set to Low"),
  and `machine/qualityProbe` records it. Skipped with `?nolock` or `?noprobe` (harnesses).

### 17.5 Input: re-capture and the look pill (`core/input.js`)

- When play resumes from a screen (`mode` → `play` from `ui` or `mainmenu`) within 1 s of a
  key press or click (a user gesture; Esc is not one), the mouse is captured again
  (`input.lock()`). Pure rule: `shouldRelock({mode, prev, locked, noLock, now, lastGesture,
  gestureKey})`.
- While `mode === 'play'` and the mouse is not captured (and not `?nolock`), a small cream
  pill **"Click to look around"** shows (`#look-pill`, `.look-pill` in base.css, after
  350 ms; clicks pass through it). `input.pillShown` reports it; pure rule `showLookPill`.
- The click that captures the mouse is delivered as a normal `mouse:down` once the
  capture succeeds (and its `mouse:up` on release); if the button was released before,
  neither is sent. So a held right button raises the tool on the capturing click.
- `input.lock()` sends at most one request per 400 ms.

### 17.6 Screens: `ui:open` / `ui:close` / `ui.isOpen()` (`core/ui.js`)

Guaranteed for every registered screen: `'ui:open' {name, data}` after it is shown (also
when brought back to the top) and `'ui:close' {name, anyOpen}` after it is hidden, with
`anyOpen === ui.isOpen()` at that moment. When a screen replaces another, the new one is
on the stack before the old one closes, so `ui.isOpen()` never blinks false in between:
hold toasts while `ui.isOpen()`, release them on a `ui:close` with `anyOpen === false`.
Modals that are not screens count too: `const release = ctx.ui.hold('confirm')` emits
`ui:open {name, held: true}` and `release()` emits `ui:close {name, anyOpen, held: true}`;
the kit's `confirmDialog` does this. `ui.isOpen(name)` also answers for held names.

### 17.7 HUD materials (`css/base.css`)

One HUD material: every raised HUD panel (quest tracker, key legend, clue cards, toasts,
prompts) is cream paper; dark glass only for the thin compass strip (with clock and
region on its pill). Tokens: `--hud-paper` (= `rgba(var(--hud-paper-rgb),
var(--hud-paper-alpha))`, alpha `.86`), `--hud-paper-rgb`, `--hud-paper-alpha`,
`--hud-paper-solid`, `--hud-ink`, `--hud-ink-soft`, `--hud-edge`, `--hud-shadow`,
`--hud-blur`, `--hud-glass` (compass only), `--hud-glass-ink`. `--z-toast` stays above
`--z-screen`; the HUD holds toasts while a screen is open (17.6) instead.

### 17.8 Factions in the client (`web/js/ui/kit.js`)

`FACTIONS` (frozen) `{naturalists: 'Field Naturalists', research: 'Research Society',
rangers: 'Rangers', outfitters: "Finn's Outfitters"}`, `FACTION_ORDER` (display order) and
`factionName(key) → string` (unknown keys unchanged). Mirrors `core.FactionName`. Every
screen and toast reads names from here (P5 replaces the local tables in menu/logic.js,
encounter/logic.js and journal/quest-logic.js).

## 18. Features added since the contract was last edited

- **Sound ring and following (`web/js/ui/soundring/`, `ctx.soundring`).** A thin ring
  around the centre of the view shows each heard voice (the strongest five) as a soft
  arc at its perceived bearing relative to the view (top = ahead); arc width is the
  clue's `spread`, outer track with "^" = above the line of sight, inner with "v" =
  below (`clue.elev`/`elevSpread`); a voice inside the view homes to its screen
  direction and the ring tightens when the gaze is inside the uncertainty. One voice is
  **followed** (`follow.js`): a voice pinned with **Q** (Q again lets go; kept through
  silences up to 45 s), else the tracked quest's target when audible, else the voice
  faced for about a second, else the loudest. `ctx.soundring = {facingId, facingLayer,
  followId, pinned, followLive, silentFor, visible, debug()}`; bus `'soundring:follow'
  {id, pinned}`. Driven only by clues, never by true positions; never names an unknown
  bird. Settings `soundRing`, `soundRingSize` (small|normal|large); following works with
  the ring off.
- **Clue card modes (`ui/hud/index.js`).** `settings.clueCards`: `'one'` (default) shows a
  single clue card on the left, for `ctx.soundring.followId`; other voices are a count
  ("2 other voices"). `'all'` shows a card per live clue. The followed card dims between
  calls and says how long it has been silent while pinned.
- **Song ripples (`web/js/songsight/`, `ctx.songsight`).** When a bird within 35 m (45 m
  with a live clue) sings, two or three thin soft rings open from its bill and fade within
  a second, depth-tested so they never show through terrain or foliage; a singer that
  first comes within a few degrees of the crosshair gets one brighter ring. No names or
  species colours. Setting `songRipples`. `ctx.songsight = {count, pulse(birdId,
  strength?), dispose()}`.
- **Bird outline and leaf windows.** `birds/outline.js`: an inverted-hull, warm-cream rim
  around birds the player has a line of sight to, depth-tested (hidden wherever the bird
  is), strength per bird from `birds/visibility.js outlineStyle()`; setting
  `birdOutline`. `world/trees/leafWindows.js`: leaf cards in a slim sight-line cone
  between the camera and a nearby visible bird are dithered away so it sits in a small
  window in its own crown (plus a pinhole near the camera); trunks, limbs and terrain are
  never opened; the birds module writes up to `MAX_LEAF_WINDOWS` birds into shared
  uniforms; maths mirrored in `birds/visibility.js leafCut()`. Setting `leafFade`.
- **Flight message (`proto.FlightMsg`, `internal/game/followflight.go`).** For flushes
  within sight, the engine sends `flight` `{bird, phase: 'flush'|'land', from, to, dur,
  flock}` at take-off and landing, and acknowledges (narrator) a player who keeps the bird
  in sight to its landing; never XP. The client's flight visuals (`birds/flightfx.js`:
  take-off/landing pose, faint trail of dabs — setting `flightTrails`, drifting leaf or
  feather, wing sound via `ctx.audio.wings`, ~10 s stronger outline after landing,
  distant flapping silhouettes) are derived from the birds snapshot; nothing subscribes
  to `net:flight` yet.
- **Quest search area.** `QuestState.area: {name, x, z, radius}` (`proto.SearchArea`) is a
  named circle a quest points to (e.g. "the low bushes beside the old trail"), never a
  bird. `ui/hud/search-area.js` draws it as a soft amber band on the compass strip with
  the distance, a line under the tracker ("Search …"), and a marker on the minimap and
  the big map (`journal/map-data.js`). The tracked quest's area wins, else the first
  active quest with one.
- **Grid inventory.** The pack is a `Stats.packW × packH` grid; `ItemStack` carries `x, y,
  r` (cell, turned). Client → server `place` (`PlaceItem {from, fx, fy, to, x, y, r}`:
  moves the stack whose top-left cell is (fx, fy) between `inventory` and `storage` (cabin
  only); same item merges up to the stack limit; overlap or out of bounds is refused with
  an `error` and nothing changes) and `tidy` (`TidyMsg {where}`: merge and re-pack,
  largest first). Changing backpacks re-fits the grid or refuses with "would not fit in
  W×H"; rewards that do not fit go to storage.
- **Minimap and waypoints (`web/js/ui/minimap/`).** `ctx.minimap = {zoom, setZoom(i),
  rangeM, el}` (bus `'minimap:zoom'`): a round map top-left showing exactly what the big
  map shows (explored tiles, 32 m fog, trails per `mapDetail`, discovered places, met NPCs,
  tracked-quest targets and search areas, the cabin, waypoints) — never birds or sounds.
  Settings `minimap`, `minimapRotate` (heading up / north up). `ctx.waypoints` = the
  player's own pins: `list()`, `add({x, z, name?, color?})`, `remove(id)`, `rename`,
  `recolor`, `clear()`, `nearest(x, z, r)`, `get(id)`, `select(id)`, `selectedId`,
  `size`, `full`; bus `'waypoints' {list, selected}`; up to twelve, lettered A…; stored in
  `ctx.store.adventure` under `wildcall.waypoints.<seed>` (17.3).
- **Photo capture events.** `ctx.capture(width, quality)` sets `ctx.capturing = true` and
  emits `'capture:before' {}` before rendering the frame and `'capture:after' {}` after it,
  so on-screen aids (outline, song ripples, flight trails, the held tool) hide from the
  photograph; a module with a visible aid must honour both.
- **Settings keys (`state.settings`, defaults in `core/state.js`).** `volMaster` 0.8,
  `volBirds` 1, `volAmbient` 0.7, `volMusic` 0.35, `volUI` 0.6, `volNarrator` 0.9,
  `narrator` `'off'` (off|sparse|normal|chatty), `narratorOptIn`, `narratorVoice` (dead;
  P8 removes), `sensitivity` 1, `invertY` false, `fov` 70, `quality` `'medium'`
  (low|medium|high; the first-run probe may set low), `hints` true, `subtitles` (unused;
  P8 removes or wires), `soundRing` true, `soundRingSize` `'normal'` (not in the defaults
  table; read with a fallback), `clueCards` `'one'`, `songRipples` true, `birdOutline`
  true, `leafFade` true, `flightTrails` true, `minimap` true, `minimapRotate` true.
  Persisted in `ctx.store` machine `settings`; bus `'settings' {key, value, settings}`.

New bus events in phase 3 so far: `store:adventure {id}`; `ui:close` gains `anyOpen`;
`ui:open`/`ui:close` with `held: true` for `ui.hold`; existing `soundring:follow`,
`waypoints`, `minimap:zoom`, `capture:before`, `capture:after` are documented above.

## 19. Round 8: after the friend test

A tester played an hour as a friend, with no access to the code. Three decisions by the
lead came out of it, on top of §16 (do not reopen §16):

- **(a) The clock stops while a blocking screen is open** (dialogue, rewards, rank-up,
  identification, the Esc/Tab menu, journal, map, quest log, collection, shop, cabin
  stations, cooking, kit confirms). This is a single-player game.
- **(b) Seeing is the payoff.** A bird the player waits for nearby works its way into
  view; a guess from sound alone is recorded as "heard, unconfirmed" and does not count
  as a species or pay full XP until confirmed (R2 documents its interfaces).
- **(c) A beginner sees only what is relevant now.**

### 19.1 The pause (`internal/game/pause.go`, `web/js/core/pause.js`) [R7]

- Client → server `pause` `proto.PauseMsg {paused: bool, screen?: string}` (`screen` is
  for the log only). The client (`core/pause.js`, `ctx.pause = {paused, sync(),
  dispose()}`) wants a pause exactly when play has begun (`game:start`) and either
  `state.mode === 'ui'` (any registered screen over the world) or a held modal is open
  in play (`ui.hold`). It sends on every change (`ui:open`, `ui:close`, `mode`), repeats
  `{paused: true}` every 4 s while the screen stays open, and re-checks the real state
  once a second (heals a missed transition). The title screen never pauses.
- While paused the engine's `Tick` does nothing to the world: the game clock, weather,
  the ecosystem (bird positions), lures, the clue board, buffs (they expire on the game
  clock) and every session timer (`s.now`) hold. Client messages are still handled, so
  dialogue, the shop, the cabin and identification work; **resting at the cabin still
  advances the clock** (it skips time on purpose). An `env` is still sent once a second
  (same time) and autosave keeps its rhythm.
- `proto.EnvMsg.paused` (omitempty) is true while the world holds; the engine sends an
  `env` at once on every change. Clients stop their local clock while it is set
  (`sky/skymath.js EnvInterp`, `forage/logic.js gameHoursNow`; `[R7 hook]`s). The HUD does
  not say "paused".
- Safety: a pause not renewed for **90 real seconds** lapses on its own (logged), and a
  new connection (`Attach`) or `hello` always starts unpaused, so the game can never stay
  frozen with no screen open. `Session.Paused()` reports it.

### 19.2 E means one thing at a time (`web/js/player/field.js`, `core/ui.js`) [R7]

- `pickInteractable(list, eye, yaw, pitch, prevId)`: reach and half-cone per kind
  (`INTERACT_REACH`, `interactReach(it, horiz, keep)`): people (`npc`) +1.75 m and a
  wide cone, the shop and the cabin +1.25 m, small things (plants, signs, feathers)
  +0.75 m and a narrow cone. The item already prompted (`prevId`) keeps its prompt over
  a slightly larger area (`INTERACT_KEEP`: reach ×1.2, cone +0.3 rad), so the prompt does
  not blink off when the player drifts half a step; anything squarely in view still wins.
- The prompt on screen (`interact:target`) is exactly what E acts on: with a prompt, E
  performs it; the pack opens on E only when no prompt has been visible for
  `PACK_AFTER_PROMPT_MS` (400 ms; pure rule `packOnInteract({target, promptGoneAt,
  now})`). `I` and `Tab` are unchanged.

### 19.3 Sitting (`web/js/player/controller.js`, `stance.js seatedStep`) [R7]

X sits the moment it is pressed whenever the player is on the ground: residual movement
is cancelled, and movement keys still held when X was pressed do not stand the player up
(only a fresh press or a jump does). Pressed in the air or mid-climb, the sit happens on
landing within 1.5 s; otherwise one quiet toast says why ("Find firm ground to sit").

### 19.4 Saves (`internal/save`, `internal/game/session.go`)

- `save.File.Unstarted` (omitempty): the engine makes an adventure at startup so the
  title has a world behind it; it is `Unstarted` until the player enters it, and the
  title offers *Continue* only for a started one (`Welcome.hasSave`). Older files lack
  it and count as started.
- Every save first copies the previous `save.json` to `save.json.bak`. [R7] When
  `save.json` is corrupt it is moved aside (`save.corrupt-<n>.json`) and the engine
  restores and loads `save.json.bak` (at most one autosave, about 30 s, older);
  `Welcome.saveNotice` then says the last save was damaged, that the one made just
  before it was opened, and names the kept file and folder. Only when the backup is
  missing or unusable too does a fresh adventure start (with the old notice).

### 19.5 Desktop shell (`desktop/`)

- `window.wildcallDesktop.log(level: 'error'|'warn'|'info', message)`: one line into
  `<userData>/logs/engine.log` (rotated at 1 MB, keeps `engine.log.1` and `.2`), tagged
  `[client]`; the engine's output (`[engine]`) and the shell's notes (`[shell]`) go to
  the same file. `openLogs()` opens that folder in the system file browser (Settings →
  Game → *Open log folder*). `main.js` sends page errors through `log`.
- `<userData>` holds `save.json`, `save.json.bak`, `photos/`, `store.json` (§17.3),
  `window.json` (size, place and fullscreen of the window) and `logs/`.
- Test switches: `WILDCALL_USER_DATA` (a throwaway userData), `WILDCALL_SMOKE=1` (hidden
  window, verify page and preload, exit 0/1), `WILDCALL_SMOKE_DEEP=1` (also wait for the
  title screen), `WILDCALL_SMOKE_JS` (an async JS body evaluated once the page, or with
  SMOKE_DEEP the game, is up; printed as `SMOKE_JS <json>`; works with or without
  SMOKE_DEEP).

### 19.6 Interfaces the phase 3 packages added (for reference)

- P1: quest objectives may carry `ParamNear` (`"near"`): a hear objective then counts only
  a voice within `content.NearHearM` (60 m). `content.FlagBoardOpen` (`"board:open"`) and
  `content.OpenBoard(p)`: the research board's contracts appear at the first cabin visit
  after the tutorial. Dev command `quest <id> accept|finish`. Client:
  `journal/quest-logic.js turnInTarget(def, npcs)` (where a finished quest is handed in,
  for the map markers), `startLine`, `suggestedQuest` (`SUGGESTED_ORDER`);
  `hud/hints.js installGuidance(ctx, hud)` and `setHintGate(fn)`.
- P6 (toasts, decision (d)): while an optic is raised only one small card shows, above
  the frame; with no `group` the merge key is the quest name for quest toasts, one card
  for all level-ups, else kind + title + text apart from numbers; a reputation gain with
  no toast to attach to still gets its own card.

### 19.7 Numbers in force (phase 3)

Day 2400 real seconds (40 minutes; one game hour = 100 s), start Day 1 06:00 Spring;
spring sun 05:30–20:00 (engine light and client sky agree). Buffs: §16 (b). Starting
recipes `pine_tip_tea`, `mint_tea`, `nettle_tea` (`berry_oat_bars` on the first bramble
pick). Pack: base pockets 3 × 3, the Canvas Satchel +2/+1 → 5 × 4; Explorer 6 × 5,
Expedition 7 × 6, Research 8 × 6. Starter camera quality 0.6. 40 species, 23 of them in
Greenhollow; 18 forage plants.

### [R2] What T identifies, and what a guess is worth (round 8)

- **T's subject** (`encounter/logic.js tTarget`, `ctx.encounter.tTarget()`): the bird watched through
  raised binoculars/camera (or so watched within 20 s), else the followed voice
  (`ctx.soundring.followClue`, the clue card's voice), else a bird seen with the naked eye; never
  another voice. The followed card shows "T identify this voice"; the sighting shows "T identify
  this bird" only when T would name that bird. The identification header names the subject
  ("The voice you are following · low, in dense shrubs, a very high trill", "The bird in your binoculars").
- **Thin evidence** (`field.StrongEvidence`): strong = a rated photo/recording of the mystery, or the
  table's top candidate ≥ 60 % with 2+ clues, or pitch + pattern + habitat with 2+ song phrases heard
  well (F held, facing, Fair+; `Mystery.wellHeard`). Otherwise `identify` answers outcome `thin`
  (Feedback says what helps; nothing changes); `Identify.pencil: true` answers `pencilled`:
  `Mystery.pencil` = the guess, 5 XP once, no species entry, no quest/rank credit. The engine confirms
  a pencil (full identification) or rubs a wrong one out (added to `wrong`) once evidence is strong.
- **Mysteries**: `label` is a title from the best clues ("The very high trill in the shrubs", "(2)" when
  alike), never a letter; `heard` counts encounters (a 90 s silence starts a new one; old saves'
  call counts are divided by 20 once); a mystery with < 2 clues, never seen, nothing on file, no
  pencil, no quest, not noticed for 2 days fades (`Mystery.lastDay`). Journal and Research Desk show
  the 4 most promising (quest birds always) and fold the rest into "Other voices heard (n)"
  (`journal/species-logic.js groupMysteries`, `deskMysteries`).

### [R1] Seed that works, birds that come into view (round 8)

- **Scattered seed** (`internal/game/seed.go`, `internal/eco/lure.go`): seed draws from
  `seedRadius` = 80 m (`LureMsg.radius` says so; the garden feeder keeps 30 m). Before a bag
  is used the engine looks (`eco.Sim.SeedOutlook(pos, r) → {Dark, Species (most numerous
  first), Birds}`): too dark (light < 0.08, or every seed-eater in reach asleep) → toast
  "Too dark for seed", bag kept; nobody in reach → "No seed-eaters about", bag kept; else the
  bag is used and the toast names the groups about ("Back off about 8 m and sit still (X):
  finches and tits are about…"). The first visitor is sent 22–50 calm seconds after the
  player is 8 m+ away and still (sitting/crouching/prone ×1.4; standing over it ×0.25;
  walking near 0; walking onto it sends the visitors off); more follow every 10–28 s (at
  most `lureVisitors`), each feeds 25–50 s in the open (ActFeeding, cover 0) on the part of
  the scatter the player can see. 480 bird-seconds of food per handful; when it is eaten
  the engine takes the seed off the ground (`eco.Sim.SeedLeft(pos)`, lure `active:false`).
  Seed-eaters = feeding ground/seeds/scavenge plus blue tit, coal/marsh tit, nuthatch; not
  grey wagtail or wheatear.
- **Into view** (`internal/eco/view.go`): `bird.watch` counts seconds a calm observer has
  been within 35 m (walking resets it). From 4 s, rising to certain at 30 s, everyday moves
  (perch, song post, preen, glean, ground forage) prefer places in clear view of the
  observer's eye (terrain + crowns, trunks, perch cover by skulking; skulkers take the top
  or edge of their bush, low-living birds never above their height habit); a waited-for
  bird out of sight hops to a place in view every 4–9 s. Lingering limits hold (a hop under
  3 m while it holds still, ≤ 7 m after). Frightened, flushed, nesting, roosting, lure and
  flock birds are not drawn; nothing is ever drawn out of view.
- **Truths**: `core.BirdState.Perch` (1 + PerchKind, 0 in the air) and
  `core.PerchHabitat(perch, land)`: the clue's habitat word is where the bird sits (in a bush
  = "Dense shrubs"). `eco.Sim.NestAlarm(birdID)`: the scolding line needs the nest's alarm
  (player within the species' alarm radius, 8–17 m for small birds), stops when they back
  off, and nest alarms rest at night. Height words on clue cards keep their word until the
  angle leaves its band by 4° (`web/js/ui/hud/elev-steady.js`). A raptor on its pass calls
  from where it is after moving that tick.

### [R3] Seeing the bird (round 8)

A raised optic shows a clean view, birds are a readable size through it, and a glassed
bird that is right there but hidden is said so on the card. Client only; no wire change.

- **Exaggeration follows the naked eye** (`birds/visibility.js exaggeration(len, dist,
  fov, naked?)`, `setNakedFov`, `opticZoom`; `EXAG` near 1.35 @ 20 px … far 2.8 @ 3 px of
  true naked-eye length at 720p). The glass then magnifies the drawn bird by its full
  power, so zooming in is always rewarded: a wren at 8 m through 3x is ~40 px long at
  720p, at 20 m through 4x ~27 px. `Photo.apparentScale` (player/tools.js) uses the same
  function, so the stars still grade what was seen. `EXAG_DEBUG.legacy` restores the old
  curve for paired audits.
- **Outline:** the cream rim gets a thin dark umber hairline just outside it
  (`outline.js OUTLINE_DARK`, `view.outlineDark`), so the rim reads on bright grass and
  pale sky as well as on dark leaves; faded out at night.
- **Clean view through a raised optic** (binoculars, scope, camera; every stance):
  `groundField.js lensParams / lensCap / opticGaps`, mirrored by `groundCover.js` uniforms
  `uLens`, `uLensW`, `uOGaps[OPTIC_GAPS]`, `uOGapY`, `uOGapN` (their own arrays, so
  `collectGaps` and `MAX_GAPS` are unchanged). Grass, flowers and ferns stay under a ray a
  little below the view centre for the first 2.5–7 m, a sight line runs to where the lens
  points, and to up to 5 birds low enough for plants to matter inside the field. Wired by
  `ground.setOpticSource(() => ctx)` in world/index.js (`[R3 hook]`).
  `world/trees/leafWindows.js` `uLeafLens` (`leafWindowsMath.js lensLeaves`): leaf cards
  within 3.5 m in front of a raised optic are cleared (leaves only; trunks, limbs,
  terrain, buildings stay). Debug: `groundCover.js GROUND_OPTIC_DEBUG.off`,
  `leafWindows.js OPTIC_DEBUG.off`.
- **"It is right there but hidden"** (`birds/peekLogic.js`, `birds/peek.js`): while an
  optic is raised, the birds module picks one bird — the followed voice
  (`ctx.soundring.followId`), else the in-field bird with a live clue card nearest the
  centre — and 4× a second renders the small square of the view around it with an
  occlusion query (no read-back). Hidden for 0.6 s inside the glass →
  `ctx.birds.peek = {id, kind: 'leaves'|'grass'|'solid'|'ground'|'hidden', text, frac}`
  (else null); the HUD shows `text` on the sighting card (`hud/sighting.js peekLine`,
  `[R3 hook]` in hud/index.js). After ~1 s of looking its leaf window opens fully along
  the whole sight line (outer leaves of a neighbouring crown too); birds the engine
  reports hiding (`ActHiding`, `FlagHidden`) keep their cover. `ctx.birds.peekState`,
  `ctx.birds.debugWindows.peek = false` for checks.
- **Photographs:** outline rims, the dark hairline, flight-trail dabs and song ripples
  hide between `capture:before` and `capture:after`.

### [INT] Round 8 integration (after the seven parts)

Replayed every "stuck" and "inconsistent" item of the round-8 friend report in the running game
(fresh save, real keys / clicks / walks of `tools/shot`). Changes made while doing so:

- **Seed keep-back** (`internal/eco/lure.go seedKeepBack`): 6 m, while every text still asks for
  "about 8 m". A real back-off by key from the scatter spot ended 7.1 m away and, at 8 m, no bird
  came in three minutes (`TestFinnsSeedQuestAFewStepsShort`).
- **Feeding photo** (`internal/game/int_photo.go feedingAlongside`, used in `media.go`): when the bird
  a photo is scored on is not feeding but another bird in the frame, about as large and as visible,
  is, the quest event names the feeding one. Stars and XP are unchanged.
- **Seed wording**: Finn's line and the quest hint no longer say a bird feeds "for a second or two"
  (a visitor feeds 25-50 s).
- **Tall bushes** (`web/js/world/constants.js`): elder and hazel solid cores 1.7 / 1.55 x scale (scales
  0.8-1.2), so the camera stops outside the crown and the pick prompt still reaches.
- **Map labels** (`journal/map-data.js quietLabels`): a person's label with no room on the right is
  drawn to the left of the pin (`quiet.left`, class `jr-mk-left`), unless a stronger marker at the
  same spot already names them (Mara on the porch). Professor Alder is named on the map again.
- **Icons**: forage plants use berry / nut / mushroom / flower; the kitchen stove uses `pot`.

### [S4] The door, the save and the last rough edges (round 9)

- **People first** (`player/field.js pickInteractable`, `NPC_FIRST_CONE` = 1.05 rad): a person
  within reach and no more than ~60° off the view wins over a door, the stall, a sign or a plant;
  further round to the side the usual "nearer and more central" order holds. The prompt is still
  exactly what E does.
- **Mara's spot** (`world/home.go maraOut` 3.6, `maraSide` 2.1): on the porch at the front rail,
  left of the steps (the door's right-hand side seen from the trail), facing the trail.
- **Porch side** (`props/structures.js buildCabin`): a 7.8 m flag pole with a red pennant beside
  the steps (seen over the roof from behind), a lantern post at the foot of the steps (lit with
  the windows); the side firewood is stacked end-on (it read as stairs to a side door).
- **Saves** (`internal/save` `Stamp` / `WriteAt`; `game.autosaveWall` 15 s): writes are ordered
  by encode time, so an autosave encoded before a quit can never land after the quit's save; the
  runner autosaves every 15 real seconds once play has begun (tick time is clamped and fell behind
  on a loaded machine). Quit to menu, quit to desktop and window close save on detach / shutdown.
- **Character page** (`ui/menu/charstats.js abilitySummary`, `BASE_STATS` mirrors
  `core.BaseStats`, kept in step by `internal/game/s4_basestats_test.go`): the abilities card
  shows the equipped instruments' rows, then stats that differ from a new naturalist's ("Senses
  and fieldcraft"), then the pack size; the full table sits behind "All details (n)". Field
  record rows still at zero are hidden (species always shown).
- **Night clouds** (`sky/skymath.js nightCloudTones`, `clouds.js uVeil`): at night clouds take
  the sky's own tone with a faint moonlit sheen and are drawn thinner (opacity ×0.55), so they no
  longer show as dark blobs.

### [S3] The next plant, and photos that ask for care (round 9)

- **Every forage objective is marked** (`internal/game/forage_guide.go`, `content/forage_guide.go`):
  Tea at the Cabin and A Fair Share (`content.ForageGuideQuests`) each get a search area on one
  reachable plant (`world.ForageReachable`: a free spot within pick reach, outside trunks, rocks,
  shrubs and bush cores) that bears now, still counts and stands in the objective's region; near
  home the plants within `world.CabinForageReach` of the cabin come first. Tea's picks prefer a
  plant that completes a known recipe until the pack can cook one (pine tips, water mint).
  `SearchArea.name` names the plant and its look: "Water Mint: low, purple-flushed leaves by the
  cabin" (`content.ForageLook`, season-aware); the tracker line adds distance and direction
  (`hud/search-area.js areaLine(area, inside, from)`: "…, 80 m north"; within the circle "… -
  right here: walk up to it and press E").
- **Plants near the cabin** (`world/forage.go cabinForage`): nettle, water mint (at the water
  only), bramble, dog rose, elder and young pine get a small patch 18-100 m from the cabin when
  none is within ~100 m, 22 m clear of the home trails (the singer's posts). On 20 seeds three
  reachable kinds bear within 120 m in spring, summer and autumn. Winter: only young pine and dog
  rose bear in Greenhollow (content yields), so Tea's three different plants cannot be done there
  in winter.
- **Highlight** (`forage/logic.js`): ripe plants in view glow within `HL_NEAR` 12 m (full within
  8); the quest's marked patch from `MARK_NEAR` 26 m; the plant body lifts too (`HL_BASE_LIFT`).
  A picked plant is drawn duller and a touch lower (`spentLook`) and its prompt says "picked".
- **Quest photos** (`field.QuestSubject`, `game/s3_photo_quest.go`, hook in `media.go`): a quest
  counts a photo only when its bird is at least `QuestMinSize` 0.05 of the frame height (apparent
  size) and within `QuestEdge` 0.78 of the middle; otherwise, when a photo step was waiting for
  that bird, the first note says why ("Too small in the frame for the quest - zoom in or get
  closer"). Stars unchanged. The camera readout shows the range: "3.0× of 3×"
  (`player/optics.js zoomReadout`).

### [INT] Round 9 integration (after the four parts)

- **What you heard** (`web/js/ui/encounter/heard.js`, installed by the encounter module as
  `ctx.heard = { calls(mysteryId) -> [{sp, call}], bestCall(species, evidence) }`): the client
  joins `net:call {bird, sp, call}` and `net:clue {id: bird, mystery}` per bird (either order,
  within 30 s) and keeps up to 3 calls per mystery, newest first, in
  `ctx.store.adventure` key `wildcall.heard.v1` (at most 80 mysteries); a mystery's
  recordings (`RecMeta.spIndex/call`) stand in when nothing was kept. Nothing here names a
  species. Shown on the journal's mystery page ("What you heard": the kept call with its
  spectrogram, then the songs of the top 3 candidates not ruled out, each by
  `bestCall`: the call whose pitch and pattern fit the notes, a song first) and in the
  identification screen beside a chosen candidate ("What you heard" / "<name>: song").
- **Forage marks on the client**: `hud/search-area.js FORAGE_AREA_QUESTS` mirrors
  `content.ForageGuideQuests` (Tea at the Cabin and A Fair Share; a test keeps them in step).
  A plant mark of a quest that is not the one in the tracker still gets its own line under
  it, named (`otherAreaLine`: "Tea at the Cabin: Stinging Nettle: …, 80 m north").
- **E re-picks** (`player/controller.js`): the interaction target is scanned again at the key
  press, so E acts on what is in front now, never on a scan up to 0.12 s old.
- **The tracker moves on** (`content.Tracker.TurnIn` → `trackNext`): handing in the tracked quest
  tracks a quest still under way (latest accepted first, then catalogue order); an untracked
  hand-in leaves the player's choice alone. Before, Tea at the Cabin could stay active but
  untracked and the HUD tracker (and its plant line) went blank.
- **Probable at full confidence**: the result card says "(no colour or mark noted yet)" instead
  of "(100% sure)" beside "Probable identification".

---

# Multiplayer (world server and linked mode)

The owner's request: friends play **the same game** in **one shared world**, hosted on his
Mac mini, behind a **password**. Decided: **everyone sees the same birds.** The Mac mini
runs the shared bird world, the clock and the weather headless (no graphics, no player
progress) and relays the players to each other; friends reach it by **router port
forwarding** (the owner sets that up himself). There is **no chat and no other
interaction**: other players are seen walking about, and their presence, movement, noise
and seed count as observers in the shared ecosystem, so they scare or settle birds for
everyone. The Mac mini is `riks-mac-mini-3011` on the owner's Tailscale network; nothing in
this work touches it - everything is built and tested on the dev machine, and the Mac mini
gets an install script.

Sources of truth, in order: `internal/proto/link.go` (every link message, limit and helper,
compiled), `internal/core/sim.go` (`Observer.ID`, `EcoEvent.By`, `Lure.Owner`,
`SharedEcosystem`, `MaxObservers`), `internal/linkauth` (the password check, with a fixed
test vector), `internal/game/linkapi.go` (the session's two seams), then this section.

## MP.1 Roles

**One binary, two roles.**

- `wildcall -server …` is the **world server**: the shared `core.SharedEcosystem` (all birds,
  nests, lures and seed, flight, the quest singer's circuit), the shared `env.Clock` (time,
  day, season, weather) and the registry of connected players. It generates the world
  (`world.New(seed)`) only because the ecosystem needs terrain and perches. No web client,
  no map tiles, no profiles, no quests, no saves of players. It answers exactly one HTTP
  path, `GET /link` (WebSocket upgrade); everything else is 404.
- `wildcall` without `-server` is the **local engine**, exactly the single-player game, until
  the player **links** it to a server from the title screen. While linked, the local session
  ("the linked engine") swaps its ecosystem and clock for remote proxies (`game.EcoWorld`,
  `game.WorldClock`) fed by the link; everything else stays local and unchanged: terrain
  (same seed ⇒ same world; checked by the probe, MP.3), perception, identification,
  photos, recordings, quests, progression, inventory, saves.

## MP.2 Transport

- WebSocket at `ws://<host>:<port>/link`, default port **47800** (`proto.LinkDefaultPort`).
  Text frames only; each is a JSON envelope `{"t","d"}` (`proto.Envelope`). Both ends enable
  permessage-deflate (gorilla `Upgrader{EnableCompression: true}` / `Dialer{EnableCompression:
  true}`). The server does not check `Origin` (the password is the gate).
- **No TLS** (the owner chose a plain port forward). Document for players: positions and
  names travel in the clear and are not secret; **the password never crosses the network**
  (challenge-response, MP.4); the server binds only its one port and answers only `/link`.
- Read limits: `LinkMaxHandshakeMsg` 2 KiB before `accepted`, `LinkMaxClientMsg` 8 KiB per
  client message after; the linked engine reads at most `LinkMaxServerMsg` 2 MiB.
- Keep-alive: the server pings every `LinkPingEvery` 15 s; a client that sends nothing for
  `LinkIdleTimeout` 30 s is dropped (notice `idle`). The client sends `obs` at least
  `LinkObsMinHz` (1 Hz), also on the title screen (`present: false`), and treats
  `LinkReadTimeout` 45 s of silence as a lost link.
- Client message rate: token bucket `LinkClientRate` 30/s, burst `LinkClientBurst` 60; an
  empty bucket, an oversize message or bad JSON after `accepted` → notice `limit`, close.
  Unknown message types after `accepted` are ignored (logged once per connection).

## MP.3 The link protocol (`internal/proto/link.go`)

`proto.LinkProtocol` = **1**. Bump it on any change to a link message, to world generation,
or to the meaning of a bird/event field. The link's version is separate from the client
wire version `proto.Version` (now **0.3.0**, additive: `Welcome.linked` and the messages in
MP.8).

### Handshake (server speaks only after hello; any other order → refused `malformed`)

| # | dir | type | payload | notes |
|---|---|---|---|---|
| 1 | C→S | `hello` | `LinkHello {protocol, build, name}` | version, block, busy, full and name are checked here, **before** any challenge: a refused hello costs the server nothing |
| 2 | S→C | `challenge` | `LinkChallenge {protocol, nonce, salt, kdf{alg,iter,len}, serverName, serverId}` | fresh 32-byte nonce per connection |
| 3 | C→S | `auth` | `LinkAuth {clientNonce, mac, adventureKey}` | `mac = linkauth.MAC(Derive(pw, salt, kdf), nonce, clientNonce)` |
| 4 | S→C | `accepted` | `LinkAccepted {playerId, name, serverId, serverName, build, seed, seedText, tick, tickHz, env, players[], maxPlayers, interestRadius, probe[], proof}` | or `refused` then close |
| - | S→C | `refused` | `LinkRefused {reason, text, retryAfter}` | reasons: `version password full blocked busy name malformed shutdown` (`proto.Refuse*`, sentences in `proto.LinkRefusalText`) |

The whole handshake must finish within `LinkHandshakeTimeout` 10 s. At most
`LinkMaxPending` 16 handshakes server-wide and `LinkMaxPendingPerIP` 4 per IP (else `busy`).
`full` = `-max-players` connected (checked at hello and again before accepted). A name is
cleaned with `proto.LinkCleanName` (control/format characters dropped, white space folded,
≤ 24 runes; empty → `name`) and made unique among connected players by appending " 2",
" 3"… (`accepted.name` is the result). `adventureKey` (`proto.LinkValidAdventureKey`: 16-64
lowercase hex) identifies the player's local adventure: a new connection with the key of a
connected player **replaces** that connection (old one gets notice `replaced`, `left` is not
broadcast) and keeps its `playerId`; ids start at 1 and are stable per key while the server
runs. `accepted.probe` = the server's `world.HeightAt` at `proto.LinkProbePoints` (in
order); the linked engine compares its own world there and, beyond `LinkProbeTol` 1 cm,
says bye and shows "This server makes a different world - update both to the same
version" (state `refused`, reason `version`). `accepted.proof = linkauth.Proof(...)`; the
linked engine checks it (mismatch ⇒ treated as `password`).

### After accepted, client → server

| type | payload | rate / limits | server does |
|---|---|---|---|
| `obs` | `LinkObs {present, x,y,z (eye), fy (feet height), vx,vy,vz, speed, move, crouch, sit, prone, still, noise, stealth, crouchBonus, settle, familiarity, yaw, pitch, tool, raised}` | ≤ `LinkObsHz` 10, ≥ 1 Hz | `Clamp()` (NaN/Inf or outside `LinkWorldBound` → ignored; ranges `LinkStealthMin..Max` 0.1-2, `LinkCrouchBonus` 0.2-1.5, `LinkSettle` 0.25-6, `LinkFamiliar` 0.25-6, speed ≤ 12, noise 0-1); keeps the latest; `noise` is the **max** since its last step; `Observer(playerId)` feeds `StepShared` |
| `lure` | `LinkLure {req, kind seed|feeder, pos, radius, ttl}` | one per `LinkLureGap` 2 s; ≤ `LinkMaxLuresEach` 6 live seed lures per player; radius 1-100; seed ttl 1-900 s; seed pos within `LinkLureReach` 60 m of the last obs | `AddLure(core.Lure{…, Owner: playerId})` → `lureAck {req, id, ok, reason}` (`rate limit far bad feeders`). A **feeder** is permanent and deduplicated: one within `LinkFeederSame` 1 m of an existing feeder IS that feeder (its id is returned, nothing added); at most `LinkMaxFeeders` 4 server-wide; no reach check (the Creek Hide's tray and the garden feeder are world-fixed, so every engine asks for the same spot) |
| `seedAsk` | `LinkSeedAsk {req, pos, radius}` | ≤ 2/s | `eco.Sim.SeedOutlook` → `seedInfo {req, dark, species[], birds}` |
| `circuit` | `LinkCircuit {key (uint64 as decimal string), sp, posts[≤4 LinkPerch], want}` | ≤ 1/s; ≤ 2 keys per player, ≤ 8 server-wide; posts finite, within 30 m of their centre | want: `AddCircuit` once per key (the first holder's posts), add holder → `circuitId {key, id}`; not want or holder leaves: drop holder; **no holders left → `ReleaseCircuit`** → `circuitId {key, id: 0}` to whoever still asks |
| `bye` | `LinkBye {reason}` | - | log, broadcast `left` (reason `left`), close |

### After accepted, server → client (per server tick, in this order)

| type | payload | when |
|---|---|---|
| `events` | `LinkEvents {tick, ev[] LinkEvent, settled[]}` | only when non-empty. `ev`: the tick's `core.EcoEvent`s within `proto.LinkEventRange(kind)` of the player's eye (3D): **EvCall 400 m, EvMove 60 m, EvFlush / EvLand / EvArrive 400 m**; each carries the bird's flags (`fl`) and `by` (the flushing player's id). `settled` = `SettledFor(playerId)` |
| `birds` | `LinkBirds {tick, key?, b[], gone[]}` | **every tick (10 Hz)**. Row = `[id, sp, act, flags, x, y, z, yaw, speed, cover, fear, perch, mixed]` (`proto.LinkBird`; cm / mrad / 1/100 rounding; trailing zeros may be dropped; `AppendLinkBirdsFrame` builds the envelope without reflection). **Key frame** (`key: true`): every bird within `LinkInterestR` 400 m (horizontal) - replace the cache. **Delta**: rows that differ on the wire from what this player was last sent (`LinkBird.Same`) or are new to its interest; rows beyond `LinkNearR` 260 m at most every `LinkFarEvery` 5 ticks; `gone` = left interest or the world. Key frame first after accepted, every `LinkKeyEvery` 20 ticks, and after any dropped message to this player |
| `players` | `LinkPlayers {tick, list[] LinkPlayer}` | 10 Hz while some **other** present player exists. `LinkPlayer {id, x,y,z (feet), yaw, pitch, speed, stance stand|crouch|sit|prone, move, tool, raised}` - every other present player wherever they are (names come with `accepted` / `joined`) |
| `env` | `proto.EnvMsg` (the client protocol's own; `paused` never set) | 1 Hz, and at once on a weather or season change |
| `nests` | `LinkNests {list[] LinkNest {id, sp, site, stage, p, size, yaw, alarm, adults[]}}` | checked 1 Hz; sent on change and at least every 10 s; nests within `LinkNestR` 300 m. `adults` = birds in the player's interest whose `NestOf` is that nest; `alarm` = `NestAlarm` of its adults (some player is close - may be a friend) |
| `lures` | `LinkLures {list[] {id, owner, kind, pos, radius, life}}` | checked 1 Hz; sent on change and at least every 5 s; lures within `LinkLureR` 500 m. A seed lure missing from the list is gone (`SeedLeft` false) |
| `joined` / `left` | `LinkPlayerInfo {id, name}` / `LinkLeft {id, name, reason left|lost|replaced|kicked}` | to everyone else, when it happens |
| `lureAck`, `seedInfo`, `circuitId` | answers (above) | when asked |
| `notice` | `LinkNotice {kind, text, reconnect, retryAfter}` | kinds `shutdown` (reconnect, retryAfter 10), `kicked`, `replaced` (no reconnect), `limit`, `idle` (reconnect), `info` (stays connected). Every kind but `info` is followed by close |

**Slow players.** Each player has an outbound queue (≤ 256 messages or 4 MiB). When full, a
`birds` message is dropped (the next one is then a key frame); if the queue stays full for
5 s the player is dropped (`left` reason `lost`). Events, players and answers are never
dropped while the connection lives.

**Bandwidth** (target: the order of the local stream, ~60 kB/s, or less): key frames of
~300 birds every 2 s plus deltas of the moving birds, compressed; B measures it in a test
with 8 headless players at the cabin and reports bytes/s per player (raw and on the wire).

## MP.4 Authentication (`internal/linkauth`)

- Password: what the host set, **trimmed** of surrounding white space (`linkauth.Clean`),
  4-128 bytes (`CheckPassword`).
- KDF: **PBKDF2-HMAC-SHA256**, `iter` **200 000** (`DefaultIter`), key **32 bytes**, salt **16
  random bytes per server** (fixed in `auth.json`). Announced as `kdf {alg:"pbkdf2-sha256",
  iter, len}`; a client refuses anything outside `Params.Validate` (alg, 100 000-2 000 000
  iterations, len 32). Go standard library `crypto/pbkdf2` (no new dependency).
- `MAC = HMAC-SHA256(key, nonce || clientNonce)` (server nonce first; both 32 random bytes
  from `crypto/rand`). The server checks with `linkauth.Verify` / `Verifier.Check`
  (`hmac.Equal`, constant time). `Proof = HMAC-SHA256(key, "wildcall-server" || nonce ||
  clientNonce)` goes back in `accepted`. `[]byte` fields are standard padded base64.
- The server stores only `linkauth.Verifier {kdf, salt, key}` (`auth.json`, mode 0600), never
  the password (except a generated one, MP.6). The linked engine keeps the **derived key** in
  memory for reconnects, never the password, and never writes either to disk.
- **Test vector** (`TestFixedVector`, cross-checked with Python hashlib/hmac): password
  `"  wren-oak-47  "` (cleaned `"wren-oak-47"`), salt = ASCII `"wildcall-salt-16"`, iter
  200 000, nonce = bytes 0x00…0x1f, clientNonce = bytes 0xff…0xe0 →
  key `fdde13fe84a491ae54ff4aa38468b461ef090d24dfe5f68d067479840d60c855`,
  mac `b6748f6cf1ec5b40080c0a7db61af74affb3edda29a6eaefb265f4688daa83cb`,
  proof `1536e7b79a48a3ed77fc260ef20dfda3bbfd0fe40d22c5519ae6ec205c8a9c62`.
- **Rate limiting** (per remote IP from the TCP connection; forwarded headers are never
  trusted; loopback is not exempt): after the n-th wrong password within 15 minutes the next
  attempt from that IP is refused `blocked` until `min(2^(n-1), 60)` s have passed; the
  **10th** wrong password within 15 minutes blocks the IP for **15 minutes**. A correct
  password clears the record. Blocked IPs are refused at `hello`, before any challenge. At
  most 1024 IPs are tracked (oldest evicted). Every wrong password, block and unblock is
  logged with the IP; a correct one is logged with the name.

## MP.5 Shared and local

| shared (world server) | local (linked engine, the player's own machine) |
|---|---|
| birds, flocks, mixed flocks, raptor passes, nests, vagrants, migrants | terrain, trees, POIs, trails, map tiles (generated from the same seed) |
| clock, day, season, weather, forecast, day length | perception: hearing, clues, sightings, cues, identification |
| lures and scattered seed, the hide tray, garden feeders | photos, recordings, journal, quests, NPC dialogue, rewards |
| the quest singer's circuit (while any player holds it) | progression, inventory, shop, cabin, foraging, buffs, narrator |
| who is connected, where they stand, what they hold | the save: one **separate linked adventure per (server id, player name)** |

## MP.6 The world server (part B)

Flags (`cmd/wildcall/main.go` hands over to `worldserver` when `-server` is given):

```
wildcall -server [-listen :47800] [-state <dir>] [-seed <word>] [-name <server name>]
                 [-password-file <path>] [-max-players 8] [-daylen <seconds>]
wildcall -server -set-password [-state <dir>]     # reads one line from stdin, then exits
wildcall -version
```

- `-listen` default `:47800` (all interfaces: the port forward reaches it). `-state` default
  `<os.UserConfigDir()>/WildcallServer` (macOS `~/Library/Application Support/WildcallServer`).
- `-seed` applies only when the state dir has no world yet; a different `-seed` later is an
  error ("this state dir already holds the world <seedText>; use a new -state for a new
  world"). `-name` (default `"Wildcall"`) and `-max-players` (1..`LinkMaxPlayers` 16) are
  stored and may change between runs. `-daylen` like the engine's (0 = `env.DefaultDayLen`;
  60..604800), stored with the world on first start.
- Password: `-password-file` - its first line (trimmed) is the password; when `auth.json` is
  missing or does not `Matches` it, a new verifier is written. Otherwise, with no `auth.json`,
  the first start **generates** one (`linkauth.GeneratePassword`, e.g. `k7mq-x3tp-9rwd`),
  writes it to `password.txt` (0600) and prints it once. `-set-password` reads a new
  password from stdin (one line; the install script prompts with echo off), writes
  `auth.json`, deletes `password.txt`, prints "Password set." and exits; a running server
  notices the changed `auth.json` (mtime) at the next hello - connected players stay.
- Stdout: exactly `WILDCALL_SERVER_LISTENING <host:port>` once serving, and
  `WILDCALL_SERVER_PASSWORD <password>` once when one was generated. Everything else goes
  to stderr with timestamps: start (build, seed, state dir, port), every join/leave (name,
  id, IP), wrong passwords and blocks, refusals, notices, a status line every 10 minutes
  while anyone is connected (players, birds, ms/tick, bytes/s out), shutdown.
- Loop: `core.TickHz` (10 Hz): drain inputs → `clock.Advance(dt)` → `StepShared(dt, env,
  observers sorted by id)` → per player: `events`, `birds`, `players`; then `env` / `nests` /
  `lures` when due. With **nobody connected** the clock keeps running in real time and the
  ecosystem may step at 2 Hz (dt 0.5) to save CPU. The server never calls `FastForward`.
- State dir:

  | file | content |
  |---|---|
  | `server.json` | `{version: 1, serverId (16 lowercase hex, made once), name, seed, seedText, dayLen, maxPlayers, createdAt}` |
  | `auth.json` (0600) | `{kdf, salt, key, setAt}` (`linkauth.Verifier` + time) |
  | `password.txt` (0600) | only a generated password, until the host sets one |
  | `world.json` | `{version: 1, savedAt, tick, clock: env.State, lures: [{kind, pos, radius, life}]}` - written atomically (temp, fsync, rename) every `LinkSaveEvery` 60 s and on shutdown; on start the clock is restored (time does not pass while the server is off) and live lures are put back with `Owner` 0 |
  | `logs/` | made by the install script for launchd's stdout/stderr (`server.log`) |

- Shutdown (SIGINT/SIGTERM): notice `shutdown` to everyone, close, write `world.json`, exit 0
  within 5 s. A malformed or idle connection never takes the server down; a panic in one
  player's handler is recovered and drops that player only.
- CPU budget on the Mac mini: < 5 % of one core with 8 players at the cabin (B measures
  ms/tick in a test and reports it).

## MP.7 The linked engine (part C)

- **Joining.** Client `link {addr, name, password}` → `proto.LinkAddr(addr)` (bad address →
  `link {state: failed, text}`) → `link {state: connecting}` → dial with
  `LinkHandshakeTimeout` → handshake. On `accepted`: open (or create) the linked adventure
  `<save dir>/servers/<serverId>/<nameKey>/` (`nameKey` = first 16 hex of SHA-256 of the
  lower-cased cleaned name; its own `save.json`, `.bak`, `photos/`), with
  `save.File.Link {serverId, serverName, addr, name, adventureKey}` (`adventureKey` = 32
  random hex made with the adventure; on a reconnect the same key is sent); the session
  installs `world.New(accepted.seed)` and the proxies, and sends `link {state: linked, …}`
  followed by a fresh `welcome` with `linked` set. A new linked adventure starts like a new
  game (spawn at the cabin facing Mara, the tutorial) **but its clock is the server's** (day,
  season, weather). Wrong password, full, version, probe mismatch → `link {state: refused,
  reason, text, retryAfter}`; nothing changes locally. Unreachable on the first attempt →
  `failed`.
- **Linked rules.** The clock never pauses for screens (`pause` is ignored; `env.paused`
  never set); **resting is refused** with the toast "The world keeps time with your friends:
  no resting while you play together." (the cabin's bed says the same, MP.8); `debug`
  commands are refused (even with `-dev`); `FastForward`/`SpawnNear` do nothing. A flush
  with `EcoEvent.By != 0` (a friend's) still gives cues and flight messages but does not
  count to the player's `Totals.Flushed` nor narrate "you flushed it". The singer of "The
  Unseen Singer" is requested with `circuit` (same `Key` = seed ^ singerKey, species, posts
  from `planSinger`) - `AddCircuit` returns 0 until `circuitId` arrives (the session simply
  retries each tick; the proxy sends at most one request per second); release sends `want:
  false`. Seed: the seed flow asks `seedAsk` first and uses the bag only on the answer
  (≤ 3 s; no answer → "The forest did not answer - try again", bag kept), then `lure`; the
  client sees every lure in its range as `LureMsg` (own ones with the session's ids, others
  from `lures` with id `1<<30 | serverId`; a server feeder at the spot of the session's own
  hide tray or garden feeder is not shown twice).
- **Observer.** Every engine tick (≤ 10 Hz) the proxy's `Step` sends `obs` built from exactly
  the `core.Observer` the session would have passed (`Session.observer()`, hide/camp/noise
  folded in) plus feet height, yaw, pitch, tool, raised; `present: false` before the first
  pose (title). It returns the events received since the last `Step`, with the server's ids
  mapped: `By == playerId → 0`. Bird cache from `birds` (key frame replaces, delta upserts,
  `gone` removes); `Get` of a bird not in the cache returns false (a call's flags come in the
  event).
- **Reconnect.** A dropped link (read error, `LinkReadTimeout`, notice with `reconnect`)
  sends `link {state: reconnecting, text: "Lost the connection to <server> - reconnecting…",
  attempt, retryIn}` and retries after 1, 2, 4, 8, 15, 30, 30… s (±20 % jitter; at least the
  notice's `retryAfter`) with the cached key, forever, until the player leaves (`unlink`).
  Meanwhile the world holds what it last knew for 5 s, then the bird cache empties (the
  forest goes quiet) while the clock runs on from the last `env`; the player keeps playing
  and saving locally - **progress is never lost**. A refusal while reconnecting (`password`
  after the host changed it, `version`) → state `refused`; the client offers "Return to the
  title". `kicked` / `replaced` → `refused` with the notice's text.
- **Leaving.** `unlink` (or quit): `bye`, save the linked adventure, switch back to the
  single-player save, fresh `welcome` without `linked`, `link {state: off}`. The engine never
  links on its own at start-up.
- Client messages while linked: `players` (`PlayersMsg {you, list[] LinkPlayer with
  names}`) at 10 Hz while another present player exists (one empty list when the last one
  goes), `playerEvent {kind joined|left, id, name, reason}`, and `link` on every state change
  plus once after every `welcome`.

## MP.8 The client (part D)

**`ctx.link`** (new module `web/js/link/index.js`, listed in `main.js` MODULES before the HUD):

```js
ctx.link = {
  state,          // 'off' | 'connecting' | 'linked' | 'reconnecting' | 'refused' | 'failed'
  linked,         // state === 'linked' || state === 'reconnecting' (a linked adventure is loaded)
  status,         // the last LinkStatus message, as received
  info,           // welcome.linked or null
  serverName, addr, playerId, name,
  players,        // the other players present: Map id → {id, name, x, y, z, yaw, pitch, speed, stance, move, tool, raised, at}
  join({ addr, name, password, remember }) → Promise<{ ok, state, reason?, text?, retryAfter? }>,
  leave() → Promise<void>,   // sends 'unlink', resolves on the next welcome
  servers() → [{ addr, name, serverName, serverId, lastPlayed, hasPassword }],
  forget(addr),
}
```

Bus events: **`'link:status'`** `LinkStatus` (every `net:link`), **`'players'`** `{you, list}`
(every `net:players`), **`'player:joined'`** / **`'player:left'`** `{id, name, reason?}` (from
`net:playerEvent`; a quiet toast "Sam joined the valley" / "Sam left", never while a screen
is open - toasts follow §16 (d)).

- **Title screen** (`ui/menu/mainmenu.js`): an entry **"Play with friends"** opens a panel:
  server address, your name (defaults to the last used), password, "Remember password on
  this computer" (shown only when `wildcallDesktop.secrets.available`), a list of remembered
  servers (click fills the form; "Forget"), Join. Status lines: connecting "Finding the
  server…", refused/failed text as sent. On `linked` + `welcome` the page reloads into play
  exactly like New Adventure (`?play=1`). With a linked adventure loaded, the title says
  "Playing on <server> with N others" and offers Continue and **Leave the server**.
- **In play**: a calm paper banner while `reconnecting` ("Lost the connection to <server> -
  reconnecting…", attempt, and "Return to the title" which calls `leave()`); a card on
  `refused` with the text and "Return to the title". No HUD element says "online".
- **Other players** (`web/js/players/`, `ctx.players = {list, get(id), count, figures}`): a
  simple stylised walker per present player in the game's painterly style (soft-shaded
  capsule body in a muted field-jacket colour picked from the id, head, hat brim, the held
  tool as a small dark shape when raised; stance poses for crouch/sit/prone; walking bob
  from `speed`), positions interpolated ~100 ms behind, a small cream name tag above the
  head (fades beyond 60 m, hidden beyond 150 m and through terrain; setting `playerTags`),
  hidden in photographs between `capture:before` / `capture:after`. Their footsteps are not
  needed. Instanced/shared materials; ≤ 16 figures.
- **Maps**: other players are small named dots (a warm ink colour, not a quest colour) on the
  minimap (`ui/minimap/`) and the big map (`ui/journal/map-data.js` / `map-screen.js`).
- **Esc menu** (`ui/menu/gamemenu.js`): a "Players" list (you, then the others: name, and
  the distance and direction from you) while linked; nothing to click.
- **Rest**: the cabin bed (`ui/base`, station `rest`) shows the line "The world keeps time
  with your friends: no resting while you play together." instead of the rest choices
  while `state.welcome.linked`.
- **Remembered servers**: `ctx.store.machine` key **`link.servers`** = `[{addr, name,
  serverName, serverId, lastPlayed}]` (most recent first, at most 12; **never a password**);
  key **`link.last`** = `{addr, name}`. Passwords only when the player ticks "remember", only
  through the desktop shell: **`window.wildcallDesktop.secrets`** = `{ available: boolean,
  get(key) → string|null, set(key, value) → boolean, remove(key) → boolean }` (synchronous
  IPC `wildcall:secret-get|set|remove`, answered only for the game's own page), key
  `link:<addr>`, encrypted with Electron `safeStorage` into `<userData>/secrets.json`
  (`available` is false when `safeStorage.isEncryptionAvailable()` is false - then nothing is
  remembered). Never in `store.json`, never in a web page's `localStorage`.
- Settings key **`playerTags`** (default `true`) in `core/state.js` DEFAULT_SETTINGS and
  Settings → Game.

## MP.9 Mac mini setup and docs (part E)

`tools/server/install-macos.sh` (run on the Mac mini, from a checkout or with a built
binary): build (`go build -o … ./cmd/wildcall`) or copy the binary to
`~/Library/Application Support/WildcallServer/bin/wildcall`, create the state dir, set the
password (prompt with echo off → `-set-password`, or keep the existing one, or generate and
show it), write `~/Library/LaunchAgents/net.wildcall.server.plist` (RunAtLoad, KeepAlive,
`ThrottleInterval` 10, stdout/stderr → `<state>/logs/server.log`), `launchctl bootstrap
gui/$UID` it, wait for `WILDCALL_SERVER_LISTENING` in the log, then print the Mac's LAN IP
(`ipconfig getifaddr en0` / `en1`), the port to forward (TCP 47800 → that IP), how to find
the public address, and the address friends type. `uninstall-macos.sh` (stop, remove the
agent; keeps the state dir unless `--purge`), `status.sh` (running? port open? last log
lines, players now), `logs.sh` (tail -f). A LaunchAgent (not a Daemon) because it needs no
root and the Mac mini stays logged in; the script says so and how to switch. `README.md`
"Play with friends": hosting (install, password, port forwarding in general router terms,
what the password protects and what it does not - positions are not secret, the password
never travels, only one port is open), joining (title → Play with friends → address, name,
password), what is shared and what stays yours, and that friends need the same version.
`tools/server/botclient` (Go `package main`): `go run ./tools/server/botclient -addr
127.0.0.1:47800 -password … -n 8 -walk cabin -seconds 60` connects N headless players
(proto + linkauth + gorilla only), walks them around the cabin with `obs` at 10 Hz,
asks for seed now and then, and reports per-player bytes/s, messages/s, birds per frame and
handshake time; `-wrong` sends a wrong password (to see the back-off).

## MP.10 Ownership (multiplayer round)

The rules of §15 hold: stay inside your files; a change in another part's file is only a
few lines marked `// [MP hook]` (JS too), after re-reading the file, listed in your report;
never revert or reformat code you did not write; no git writes; no new dependencies.

| Part | Owns |
|---|---|
| lead (contract, done) | `internal/proto/link.go` (+ test), `internal/proto` (`Version` 0.3.0, `Welcome.Linked`), `internal/core` (`Observer.ID`, `EcoEvent.By`, `Lure.Owner`, `MaxObservers`, `SharedEcosystem`), `docs/contract.md`. Changes here go through the lead; a part that needs one writes it as an `[MP hook]` and reports it |
| **A** shared ecosystem | `internal/eco/**` (including the placeholder `shared.go` / `shared_test.go` from the contract step, and `lure.go`), `internal/env/**` if needed |
| **B** world server | `internal/worldserver/**` (new), `cmd/wildcall/**` (the `-server` flags and hand-over), `internal/linkauth/**` (from now; keep `TestFixedVector` as it is) |
| **C** linked engine | `internal/game/**` linked-mode files: `linkapi.go` (the seams, from now), new `link*.go` / `remote*.go`, and `[MP hook]`s in `session.go`, `tick.go`, `pause.go`, `actions.go`, `debug.go`, `seed.go`, `singer.go`, `followflight.go`, `player.go`, `standing.go`, `nests.go`, `runner.go`; `internal/save/**`; `internal/linkclient/**` (new: dial, handshake, read/write pumps, reconnect); `internal/server/**` only if a route is needed |
| **D** client | `web/js/link/**` (new), `web/js/players/**` (new), `web/css/players.css` (new); `web/js/ui/menu/mainmenu.js`, `gamemenu.js`, `tab-settings.js`; `[MP hook]`s in `web/js/main.js` (MODULES), `web/index.html` (stylesheet), `web/js/core/state.js` (`playerTags` default), `web/js/ui/minimap/**`, `web/js/ui/journal/map-data.js` / `map-screen.js`, `web/js/ui/base/**` (rest line); `desktop/**` (`secrets`: `src/preload.js`, `src/main.js`, new `src/secrets.js`, tests) |
| **E** Mac mini setup and docs | `tools/server/**` (new: install / uninstall / status / logs scripts, `botclient/`), `README.md` ("Play with friends") |

Integration seams (agree on nothing else): A ↔ B through `core.SharedEcosystem` and the
`eco.Sim` methods listed in `game.EcoWorld`; B ↔ C and B ↔ E through `internal/proto/link.go`
and `internal/linkauth`; C ↔ D through MP.7's client messages (`link`, `players`,
`playerEvent`, `Welcome.linked`) and `link` / `unlink`. Tests: B tests the server with
headless Go clients; C tests the linked engine against a fake link server
(`httptest`) speaking `proto/link.go`; nobody waits for another part to land.

## MP.11 What changed to keep the tree compiling (contract step)

- `core.Observer.ID`, `core.EcoEvent.By`, `core.Lure.Owner` (zero values = today's
  meaning), `core.MaxObservers`, `core.SharedEcosystem`. `core.Ecosystem` and every
  existing `Step` caller are unchanged.
- `internal/eco/shared.go`: `(*Sim).StepShared` (placeholder: the first present observer,
  through `Step`, with `By` set on flush/land) and `(*Sim).SettledFor`; one field
  `sharedObs` in `eco.Sim` (`[MP hook]`). `shared_test.go`: `Step(o) ≡ StepShared([o])`
  (A keeps it green) and flush attribution.
- `internal/game/linkapi.go`: `game.EcoWorld`, `game.WorldClock` with compile-time checks
  against `*eco.Sim` / `*env.Clock`; the session does not use them yet (C switches).
- `internal/proto`: `link.go` + `link_test.go`; `Welcome.Linked`; `Version` 0.3.0.
- `internal/linkauth` (new) + tests with the fixed vector.

## MP.12 Integration (after the five parts)

Proved end to end on one machine: a world server, two local engines and two hidden game
windows driven through the real title-screen form (wrong password and back-off, joining,
walkers and map dots, the same birds, flushes and seed for both, the first quest on the
shared singer, progress saved on each player's side, server crash and restart, quitting
without ghosts) and a fresh single-player regression against the last commit. Changes:

- **`LinkStatus.others`** (`[]LinkPlayerInfo`, additive): every `link` status in state
  `linked` names the other players connected now. Player ids are per server run, so after
  a server restart the old ids could linger in the client's roster ("You and 2 friends",
  one of them a ghost); `web/js/link` rebuilds `ctx.link.roster` from it.
- **Refusal wait**: the engine sends a refusal's `retryAfter` in `LinkStatus.retryIn`
  (MP.7); the client now reads it there too (`refusalWait` in `web/js/link/logic.js`), so
  a wrong password says "You can try again in N s".
- **`world.(*World).ScaleCaches(observers)`**, called by the world server with its
  `-max-players`: the terrain caches (grids, vegetation, perches) were sized for one
  player and thrashed with players far apart (8 spread players: 9.5 ms/tick, ~10 % of a
  core; after: 3.6-3.9 ms/tick). About 25 KB per extra chunk grid; single-player and the
  linked engine are unchanged.
- `tools/server/install-macos.sh` prints the other scripts' real path when run from a
  checkout (it said `./status.sh` from the repository root).
