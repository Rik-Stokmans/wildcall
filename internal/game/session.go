// Package game is the WILDCALL session: it owns the world, the ecosystem, the clock
// and the player's profile, and implements every rule of docs/contract.md §3.6 and
// every message of §4 on top of the engine packages (world, eco, env, field,
// progress, content, narrator).
//
// Threading: a Session is NOT safe for concurrent use. Every method is called from
// one goroutine (see Runner). The only state other goroutines may read is exposed
// through Runner.Terrain and Session.Explored (both synchronised).
package game

import (
	crand "crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/content"
	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/eco"
	"github.com/Rik-Stokmans/wildcall/internal/env"
	"github.com/Rik-Stokmans/wildcall/internal/field"
	"github.com/Rik-Stokmans/wildcall/internal/narrator"
	"github.com/Rik-Stokmans/wildcall/internal/progress"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/save"
	"github.com/Rik-Stokmans/wildcall/internal/species"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

// Tuning of the session rules.
const (
	tickDT        = 1.0 / core.TickHz
	observeEvery  = 0.25 // s: observation ticks at 4 Hz
	envEvery      = 1.0  // s
	poiEvery      = 1.0  // s
	autosaveEvery = 30.0 // s of tick time (see autosaveWall)
	// [S4] autosaveWall is the real-time ceiling on lost play: the tick's dt is
	// clamped, so on a loaded machine 30 "tick seconds" took a minute or more.
	autosaveWall  = 15 * time.Second
	minorPushGap  = 2.0 // s between profile pushes caused only by fog / totals
	poiRadius     = 700 // m: POIs and trails streamed around the player
	poiForget     = 950 // m: beyond this a sent POI is forgotten (the client drops it at ~900)
	snapshotR     = field.MaxSightRange
	cabinEnter    = 16 // m from the cabin: arrival (develops the film)
	cabinLeave    = 30 // m: hysteresis
	cabinUse      = 25 // m: cabin actions allowed within this distance
	shopUse       = 25 // m from Finn's stall / Finn
	npcUse        = 15 // m from an NPC for dialogue and quest hand-ins
	interactSlack = 3  // m added to a POI's radius for interaction
	fogRadius     = 48 // m
	lockedRepeat  = 60 // s between "region locked" messages per region type
	investigateR  = 25 // m: closing in on a heard bird counts as investigating it
	callSendRange = 1.3
	recMaxSeconds = 90
)

// Config configures a Session.
type Config struct {
	Store *save.Store
	// Dev enables debug commands.
	Dev bool
	// DayLen is real seconds per in-game day (0 = default).
	DayLen float32
	// Seed is the world seed text used when there is no save yet ("" = random).
	Seed string
	// Logf receives diagnostics (nil = silent).
	Logf func(format string, args ...any)
	// Worlds builds the world for a seed (nil = world.New). Tests share instances.
	Worlds func(seed int64) *world.World
}

// Sink receives encoded outbound messages. Send must not block.
type Sink interface {
	// Send delivers one JSON envelope of message type t.
	Send(t string, data []byte)
}

// Session is one adventure: the world, its ecosystem, the clock and the player.
type Session struct {
	cfg     Config
	species []core.Species
	tracker *content.Tracker

	// The adventure (replaced on a new game).
	// [MP hook] sim is *eco.Sim, or the link's remote proxy; clock is *env.Clock, or
	// the server's clock (remote.go).
	seed     int64
	seedText string
	world    *world.World
	sim      EcoWorld
	follow   followWatch // flushed birds the player may be following (followflight.go)
	clock    WorldClock
	narr     *narrator.Narrator
	p        *proto.Profile
	seq      save.Seq
	hasSave  bool
	// [foundation] adventureID is stable per save, new for every New Adventure
	// (Welcome.AdventureID). saveNotice tells the player once per engine run that
	// the previous save could not be opened (Welcome.SaveNotice).
	adventureID string
	saveNotice  string
	// [P8] repacked lists what an old save's migration moved from the pack to cabin
	// storage; one toast tells the player once play begins. milestone is the last
	// milestone signature seen, so an identification, hand-in, purchase or level-up
	// is saved at once instead of at the next 30 s autosave.
	repacked  []string
	milestone milestoneSig
	msAcc     float64

	worldPtr atomic.Pointer[world.World]

	// Explored map tiles (for the map-tile endpoint, read by other goroutines).
	expMu    sync.RWMutex
	expTiles map[string]bool

	// Connection.
	out     Sink
	greeted bool

	// Per-connection streaming state.
	sentPOI   map[string]core.Vec3
	sentTrail map[string]core.Vec3
	// The 700 m POI/trail query runs off the simulation goroutine (a cold query
	// generates structure cells and routes trails: tens of milliseconds).
	saving atomic.Bool // an autosave write is in flight
	// [S4] lastAutosave is when the last autosave was started (wall clock): the runner
	// saves at least every autosaveWall real seconds, however slowly the ticks come.
	lastAutosave time.Time
	poiCh        chan poiResult
	poiBusy      bool
	warmed       map[[2]int32]bool // eco cells whose perches have been pre-generated
	warmedW      *world.World

	// Player state.
	pose       proto.Pose
	havePose   bool
	feet       core.Vec3
	vel        core.Vec3
	lastPoseAt float64
	still      float32
	noise      float32 // pending one-shot disturbance (shutter)
	atCabin    bool
	developed  int // film developed on the last arrival, reported by the next base message
	region     core.RegionID
	lockedAt   map[core.RegionID]float64
	lastFocus  bool
	lastSit    bool

	// Narrator moments (latched; see moments.go).
	climbed, waded, sheltered bool
	emptyFor                  float32
	emptySaid                 bool

	// Perception.
	rng          *rand.Rand
	board        field.ClueBoard
	watch        field.Watch
	calls        field.CallLog
	rec          *field.Recording
	recObsAcc    float32
	sightBird    uint32
	nestWatch    field.NestWatch
	sightNests   []core.Nest
	nestBuf      []core.Nest
	lastNests    []byte
	lastNestsAt  float64
	heardBirds   map[uint32]bool
	investigated map[uint32]bool
	mysteryBird  map[string]birdRef
	singer       singerState // the tutorial's findable wren (singer.go)

	lures  []lure
	lureID uint32

	// ledgerCredits is the balance the credit ledger has accounted for.
	ledgerCredits int

	// The mixed feeding flock being watched: its id and when each species was seen.
	flockID   uint32
	flockSeen map[string]float64

	// Narration held back while a client message is handled (sent after its reply),
	// and the time until which a dialogue is assumed open (the narrator stays quiet).
	holdNarr    bool
	heldNarr    []proto.Narration
	dialogUntil float64

	// Clocks.
	now                             float64
	tick                            uint32
	obsAcc, envAcc, poiAcc, saveAcc float64
	narrAcc, discAcc, nestAcc       float64
	worstTick                       float64
	dirty, minor                    bool
	lastPush                        float64
	lastLevel                       int
	birdBuf                         []core.BirdState
	evBuf                           []core.EcoEvent
	poiBuf                          []core.POI
	trailBuf                        []core.Trail
	bytesOut                        int64
	dev                             devStats   // -dev soak metrics (devstats.go)
	day                             dayWatch   // [P4 hook] season and hide notices (tick.go)
	pause                           pauseState // [R7] the world holds still behind a blocking screen (pause.go)
	mp                              linkState  // [MP hook] multiplayer: the link and the linked adventure (link.go)
}

type birdRef struct {
	id    uint32
	flags uint8
}

type lure struct {
	id        uint32
	pos       core.Vec3
	kind      string
	ttl       float32
	permanent bool
}

// New creates a session: it loads the save (or starts a new adventure) and builds
// the world and the ecosystem. It runs the ecosystem's first (populating) step, so
// it takes a few hundred milliseconds.
func New(cfg Config) (*Session, error) {
	if cfg.Store == nil {
		return nil, fmt.Errorf("game: no save store")
	}
	if cfg.DayLen <= 0 {
		cfg.DayLen = env.DefaultDayLen
	}
	s := &Session{
		cfg:     cfg,
		species: species.All(),
		tracker: content.NewTracker().WithSpecies(species.All()),
		poiCh:   make(chan poiResult, 1),
	}
	f, st, aside, err := cfg.Store.Load()
	recovered := false
	if st == save.Corrupt && aside != "" { // only once the damaged file is out of the way
		// [R7] A damaged save.json falls back to save.json.bak, the save written just
		// before it (at most one autosave, about 30 s of play, earlier).
		if bf, ok := loadBackup(cfg.Store); ok {
			s.logf("%v; recovered the previous save from %s.bak", err, cfg.Store.Path())
			f, st, recovered = bf, save.Loaded, true
		}
	}
	switch st {
	case save.Loaded:
		s.logf("save: loaded %s (seed %d)", cfg.Store.Path(), f.Seed)
		s.adopt(f)
		s.hasSave = !f.Unstarted // [P8] a title-only visit is not an adventure yet
		if recovered {
			s.saveNotice = recoveredNoticeText(aside, cfg.Store.Dir())
		}
	default:
		if err != nil {
			s.logf("save: %v; starting a new adventure", err)
		}
		if aside != "" {
			s.logf("save: the unusable save was kept as %s", aside)
			s.saveNotice = saveNoticeText(aside, cfg.Store.Dir())
		}
		// No name yet: the client asks for one (optional) on New Adventure, and shows
		// only the rank while there is none.
		s.newAdventure("", cfg.Seed)
		if err := s.Save(); err != nil {
			s.logf("save: %v", err)
		}
	}
	return s, nil
}

// loadBackup restores save.json.bak as save.json and loads it ([R7]). The damaged
// save.json has already been moved aside by Store.Load; the .bak itself is left in
// place. ok is false when there is no usable backup.
func loadBackup(st *save.Store) (*save.File, bool) {
	data, err := os.ReadFile(st.Path() + ".bak")
	if err != nil || len(data) == 0 {
		return nil, false
	}
	if err := st.Write(data); err != nil {
		return nil, false
	}
	f, status, _, _ := st.Load()
	if status != save.Loaded || f == nil {
		return nil, false
	}
	return f, true
}

// recoveredNoticeText is the title's calm line after a fall-back to the backup ([R7]).
func recoveredNoticeText(aside, dir string) string {
	return fmt.Sprintf("Your last save was damaged, so Wildcall opened the one made just before it: "+
		"you may have lost a minute of play. The damaged file is kept as %s in %s.", filepath.Base(aside), dir)
}

func (s *Session) logf(format string, args ...any) {
	if s.cfg.Logf != nil {
		s.cfg.Logf(format, args...)
	}
}

// Terrain returns the current world (safe from any goroutine).
func (s *Session) Terrain() *world.World { return s.worldPtr.Load() }

// Explored reports whether the map tile (tx, tz) holds at least one explored cell
// in the current profile (safe from any goroutine).
func (s *Session) Explored(tx, tz int) bool {
	s.expMu.RLock()
	defer s.expMu.RUnlock()
	return s.expTiles[tileKey(tx, tz)]
}

func (s *Session) setExplored(key string) {
	s.expMu.Lock()
	s.expTiles[key] = true
	s.expMu.Unlock()
}

func (s *Session) resetExplored() {
	m := map[string]bool{}
	for k, v := range s.p.Explored {
		for _, b := range v {
			if b != 0 {
				m[k] = true
				break
			}
		}
	}
	s.expMu.Lock()
	s.expTiles = m
	s.expMu.Unlock()
}

// randomSeed draws a world seed for "a random world".
func randomSeed() int64 {
	var b [8]byte
	if _, err := crand.Read(b[:]); err != nil {
		return int64(rand.Uint64() >> 1)
	}
	return int64(binary.LittleEndian.Uint64(b[:]) >> 1)
}

// seedFor turns the player's seed text into a seed and its display text.
func seedFor(text string) (int64, string) {
	if text == "" {
		sd := randomSeed()
		return sd, strconv.FormatInt(sd, 10)
	}
	return world.SeedFromText(text), text
}

// newAdventure throws the current adventure away and builds a fresh one.
func (s *Session) newAdventure(name, seedText string) {
	sd, txt := seedFor(trim(seedText, 64))
	sd, txt = s.linkSeedOr(sd, txt) // [MP hook] a linked adventure grows the server's world
	p := progress.NewProfile(trim(name, 40))
	// The home valley is known: no Region Discovery card at the very start.
	p.Flags[regionFlag(core.RegionGreenhollow)] = true
	clock := s.linkClockOr(env.New(sd, s.cfg.DayLen)) // [MP hook] ... and runs on the server's clock
	s.install(sd, txt, p, clock, nil, save.Seq{})
	s.adventureID = newAdventureID() // [foundation]
	spawn, yaw := s.world.Spawn()
	// Wake facing Mara, who waits by the cabin to begin the tutorial (spec §27).
	if mara, ok := s.world.POI("npc_mara"); ok && mara.Pos.DistXZ(spawn) > 1 {
		yaw = core.HeadingTo(spawn, mara.Pos)
	}
	s.p.Pos, s.p.Yaw = spawn, yaw
	s.feet = spawn
	s.explore(spawn) // the player stands here: the map around the cabin is known
	s.hasSave = false
	s.repacked = nil
	s.milestone = s.milestoneNow()
}

// adopt installs a loaded save.
func (s *Session) adopt(f *save.File) {
	before := packCounts(f.Profile.Inventory)
	storeBefore := packCounts(f.Profile.Storage)
	progress.Normalize(f.Profile)
	s.repacked = movedToStorage(before, storeBefore, packCounts(f.Profile.Inventory), packCounts(f.Profile.Storage))
	s.sanitize(f.Profile)
	s.sanitizeLarder(f.Profile)
	clock := env.New(f.Seed, s.cfg.DayLen)
	clock.Restore(f.Clock)
	clock.SetDayLen(s.cfg.DayLen)
	wc := s.linkClockOr(clock) // [MP hook] a linked adventure runs on the server's clock
	// Saves from before the credit ledger: open it with the balance brought forward.
	progress.MigrateLedger(f.Profile, wc.Env().Day)
	s.install(f.Seed, f.SeedText, f.Profile, wc, f.Narrator, f.Seq)
	// [foundation] Saves from before adventure ids get a stable one from their seed.
	s.adventureID = f.AdventureID
	if s.adventureID == "" {
		s.adventureID = "seed-" + strconv.FormatInt(f.Seed, 36)
	}
	s.milestone = s.milestoneNow()
}

func (s *Session) install(sd int64, seedText string, p *proto.Profile, clock WorldClock, ns *narrator.State, seq save.Seq) { // [MP hook] WorldClock
	s.seed, s.seedText = sd, seedText
	if s.seedText == "" {
		s.seedText = strconv.FormatInt(sd, 10)
	}
	if s.cfg.Worlds != nil {
		s.world = s.cfg.Worlds(sd)
	} else {
		s.world = world.New(sd)
	}
	s.worldPtr.Store(s.world)
	// [MP hook] eco.New, or the remote proxy when linked (link.go).
	s.sim = s.ecoFor(sd)
	s.follow = followWatch{} // flushes being followed belong to the old world
	s.clock = clock
	s.narr = narrator.New(sd)
	if ns != nil {
		s.safeNarrator(func() { s.narr.Restore(*ns) })
	}
	s.p = p
	s.seq = seq
	s.rng = rand.New(rand.NewPCG(uint64(sd), 0x5eed))
	for _, r := range content.UnlockedRegions(p.Rank) {
		progress.UnlockRegionID(p, core.RegionID(r))
	}
	s.tracker.Sync(p)
	// Quests accepted before the journal held their evidence (or saved by an older
	// build that only counted later events) catch up with what the journal proves.
	s.tracker.Reconcile(p)
	s.ledgerCredits = p.Credits
	progress.Recompute(p)
	// Buffs run on the game clock: whatever ran out while the game was closed (or
	// was saved with an older clock) is gone now.
	progress.ExpireBuffs(p, s.gameHours())
	progress.PruneForage(p, s.clock.Env().Day)
	s.syncLoreRecipes()
	s.lastLevel = p.Level
	s.resetExplored()
	s.lures = nil
	s.resetPerception()
	s.feet = p.Pos
	s.havePose = false
	// Populate the ecosystem now (the first Step activates every cell around home).
	s.sim.Step(0.001, s.clock.Env(), core.Observer{})
	s.singer = singerState{}
	s.syncSinger()
	if progress.HasCabin(p, progress.CabinGarden) {
		s.addGardenFeeder()
	}
}

func (s *Session) resetPerception() {
	s.board.Reset()
	s.watch.Reset()
	s.nestWatch.Reset()
	s.lastNests = nil
	s.climbed, s.waded, s.sheltered = false, false, false
	s.emptyFor, s.emptySaid = 0, false
	s.calls = field.CallLog{}
	s.rec = nil
	s.sightBird = 0
	s.heardBirds = map[uint32]bool{}
	s.investigated = map[uint32]bool{}
	s.mysteryBird = map[string]birdRef{}
	s.lockedAt = map[core.RegionID]float64{}
	s.sentPOI = map[string]core.Vec3{}
	s.sentTrail = map[string]core.Vec3{}
}

// File builds the save file of the current adventure.
func (s *Session) File() *save.File {
	ns := s.narr.State()
	return &save.File{
		Seed: s.seed, SeedText: s.seedText,
		Profile:  s.p,
		Clock:    s.clock.State(),
		Narrator: &ns,
		Seq:      s.seq,
		// [foundation]
		AdventureID: s.adventureID,
		Unstarted:   !s.hasSave, // [P8]
		// [MP hook] nil for the single-player adventure.
		Link: s.linkSave(),
	}
}

// Save writes the adventure to disk.
func (s *Session) Save() error {
	return s.cfg.Store.Save(s.File())
}

// autosave encodes the adventure on the simulation goroutine and writes it on a
// helper goroutine, so disk latency (fsync) never stalls a tick.
func (s *Session) autosave() {
	if s.saving.Load() {
		return
	}
	s.lastAutosave = time.Now() // [S4] the runner's real-time cadence (autosaveWall)
	st := s.cfg.Store
	gen := st.Stamp() // [S4] taken before encoding: an older write never lands after a newer one
	data, err := save.Encode(s.File())
	if err != nil {
		s.logf("autosave: %v", err)
		return
	}
	s.saving.Store(true)
	go func() {
		defer s.saving.Store(false)
		if err := st.WriteAt(gen, data); err != nil {
			s.logf("autosave: %v", err)
		}
	}()
}

// Profile returns the server-side profile (tests and tools; do not mutate from
// another goroutine).
func (s *Session) Profile() *proto.Profile { return s.p }

// Sim returns the ecosystem (tests and tools).
func (s *Session) Sim() *eco.Sim { sim, _ := s.sim.(*eco.Sim); return sim } // [MP hook] nil while linked

// Clock returns the clock (tests and tools).
func (s *Session) Clock() *env.Clock { c, _ := s.clock.(*env.Clock); return c } // [MP hook] nil while linked

// Seed returns the world seed.
func (s *Session) Seed() int64 { return s.seed }

// WorstTick returns the slowest tick so far in seconds and resets it.
func (s *Session) WorstTick() float64 { w := s.worstTick; s.worstTick = 0; return w }

// BytesOut is the number of bytes handed to the sink so far.
func (s *Session) BytesOut() int64 { return s.bytesOut }

// Attach connects a client. The client must say hello before anything happens.
func (s *Session) Attach(out Sink) {
	s.out = out
	s.greeted = false
	s.resetPause() // [R7] a new connection never starts paused
	s.resetPerception()
	s.havePose = false
}

// Detach disconnects the client and saves.
func (s *Session) Detach() {
	if s.rec != nil {
		s.rec = nil
	}
	s.out = nil
	s.greeted = false
	if err := s.Save(); err != nil {
		s.logf("save: %v", err)
	}
}

// Handle processes one client message (an envelope's type and payload).
func (s *Session) Handle(t string, d json.RawMessage) {
	defer s.recoverMsg(t)
	if t == proto.CHello {
		var h proto.Hello
		if err := decode(d, &h); err != nil {
			s.fail("That greeting could not be read.")
			return
		}
		s.hello(h)
		s.flush()
		return
	}
	if !s.greeted {
		s.fail("Say hello first.")
		return
	}
	h, ok := handlers[t]
	if !ok {
		s.fail("Unknown message " + strconv.Quote(trim(t, 32)) + ".")
		return
	}
	s.holdNarr = true
	h(s, d)
	s.afterChange()
	if t == proto.CPose {
		s.enteredPlay()
	} else {
		s.saveOnMilestone()
	}
	s.releaseNarration()
	s.flush()
}

// enteredPlay runs once the client's first pose arrives: the player is in the world
// (the title screen sends no poses). Only from now on does the adventure exist, so
// a friend who opens the app and quits from the title is not offered "Continue".
func (s *Session) enteredPlay() {
	if !s.havePose {
		return
	}
	if !s.hasSave {
		s.hasSave = true
	}
	if len(s.repacked) > 0 {
		s.repacked = nil
		s.toast("info", "Your pack was repacked",
			"The pack has a new layout; what did not fit is in your cabin storage.", 0, "backpack")
	}
}

// milestoneSig is what must never be lost to a crash: identifications, quests
// handed in, purchases and credits, levels, ranks, skills and cabin upgrades.
type milestoneSig struct {
	species, confirmed, quests, level, rank, credits, skills, cabin, upgrades int
}

func (s *Session) milestoneNow() milestoneSig {
	p := s.p
	if p == nil {
		return milestoneSig{}
	}
	m := milestoneSig{level: p.Level, rank: p.Rank, credits: p.Credits, cabin: len(p.Cabin)}
	for _, e := range p.Journal.Species {
		if e != nil {
			m.species++
			if !e.Probable {
				m.confirmed++
			}
		}
	}
	for _, q := range p.Quests {
		switch {
		case q == nil:
		case q.Status == content.StatusComplete:
			m.quests++
		case q.Status == content.StatusTurnedIn:
			m.quests += 1000 // a hand-in changes the sum even when the quest was complete
		}
	}
	for _, r := range p.Skills {
		m.skills += r
	}
	for _, u := range p.Upgrades {
		m.upgrades += len(u)
	}
	return m
}

// saveOnMilestone writes the save at once (off the simulation goroutine) when a
// milestone changed since the last check. Called after every client message and,
// once a second, from the tick.
func (s *Session) saveOnMilestone() {
	m := s.milestoneNow()
	if m == s.milestone {
		return
	}
	s.milestone = m
	if s.hasSave {
		s.autosave()
	}
}

// tickMilestones is the tick's once-a-second milestone check (XP from watching
// birds can level the player up between messages).
func (s *Session) tickMilestones(dt float64) {
	s.msAcc += dt
	if s.msAcc < 1 {
		return
	}
	s.msAcc = 0
	s.saveOnMilestone()
}

// packCounts sums item quantities by id.
func packCounts(stacks []proto.ItemStack) map[string]int {
	m := map[string]int{}
	for _, st := range stacks {
		m[st.Item] += st.Qty
	}
	return m
}

// movedToStorage lists the item ids that a migration moved from the pack into cabin
// storage (fewer in the pack, more in storage afterwards), sorted.
func movedToStorage(packBefore, storeBefore, packAfter, storeAfter map[string]int) []string {
	var out []string
	for id, n := range packBefore {
		if packAfter[id] < n && storeAfter[id] > storeBefore[id] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func (s *Session) recoverMsg(t string) {
	if r := recover(); r != nil {
		s.holdNarr, s.heldNarr = false, s.heldNarr[:0]
		s.logf("game: panic handling %q: %v\n%s", t, r, debug.Stack())
		s.fail("Something went wrong there.")
	}
}

var handlers map[string]func(*Session, []byte)

func init() {
	handlers = map[string]func(*Session, []byte){
		proto.CPose:         (*Session).msgPose,
		proto.CChunkReq:     (*Session).msgChunk,
		proto.CPhoto:        (*Session).msgPhoto,
		proto.CRecStart:     (*Session).msgRecStart,
		proto.CRecStop:      (*Session).msgRecStop,
		proto.CIdentify:     (*Session).msgIdentify,
		proto.CInteract:     (*Session).msgInteract,
		proto.CDialogChoice: (*Session).msgDialogChoice,
		proto.CQuest:        (*Session).msgQuest,
		proto.CBuy:          (*Session).msgBuy,
		proto.CUpgrade:      (*Session).msgUpgrade,
		proto.CEquip:        (*Session).msgEquip,
		proto.CUnequip:      (*Session).msgUnequip,
		proto.CMove:         (*Session).msgMove,
		proto.CPlace:        (*Session).msgPlace,
		proto.CTidy:         (*Session).msgTidy,
		proto.CUse:          (*Session).msgUse,
		proto.CSkill:        (*Session).msgSkill,
		proto.CCabin:        (*Session).msgCabin,
		proto.CNote:         (*Session).msgNote,
		proto.CForage:       (*Session).msgForage,
		proto.CCook:         (*Session).msgCook,
		proto.CDebug:        (*Session).msgDebug,
		proto.CPause:        (*Session).msgPause, // [R7]
		// [MP hook] join and leave a world server (link.go).
		proto.CLink:   (*Session).msgLink,
		proto.CUnlink: (*Session).msgUnlink,
	}
}

func decode(d []byte, v any) error {
	if len(d) == 0 {
		d = []byte("{}")
	}
	return json.Unmarshal(d, v)
}

// hello starts (or restarts) the conversation with the client.
func (s *Session) hello(h proto.Hello) {
	resumed := s.hasSave
	if h.NewGame && s.linked() {
		s.leaveLink("new adventure", false) // [MP hook] a new adventure is a single-player one
	}
	if h.NewGame {
		s.saveNotice = "" // [foundation] the player has moved on
		s.newAdventure(h.Name, h.Seed)
		if err := s.cfg.Store.ClearPhotos(); err != nil {
			s.logf("save: clear photos: %v", err)
		}
		if err := s.Save(); err != nil {
			s.logf("save: %v", err)
		}
		resumed = false
	} else if n := trim(h.Name, 40); n != "" && n != "Naturalist" && (s.p.Name == "" || s.p.Name == "Naturalist") {
		s.p.Name = n
	}
	s.greeted = true
	s.resetPause() // [R7]
	s.resetPerception()
	s.havePose = false
	s.feet = s.p.Pos
	s.region = s.world.RegionAt(s.feet.X, s.feet.Z)
	cabin, _ := s.world.POI("cabin")
	s.atCabin = cabin.Pos.DistXZ(s.feet) <= cabinEnter
	s.send(proto.SWelcome, s.welcome())
	// [P8] The adventure only counts as existing ("Continue") once play begins: see
	// enteredPlay, run on the first pose. The title screen sends no poses.
	for _, l := range s.lures {
		s.send(proto.SLure, l.msg(true)) // [foundation] carries radius and life
	}
	s.linkAfterWelcome() // [MP hook] the link's state after every welcome (link.go)
	s.dirty = false
	s.lastPush = s.now
	if resumed {
		s.narrate(narrator.Event{Kind: narrator.Resumed})
	} else {
		s.narrate(narrator.Event{Kind: narrator.NewAdventure})
	}
}

// welcome assembles the welcome message: every catalog, the home valley and what is
// in range, the profile and the environment.
func (s *Session) welcome() proto.Welcome {
	home := s.world.HomePOIs()
	cabin, _ := s.world.POI("cabin")
	pois := append([]core.POI(nil), home...)
	for _, poi := range home {
		s.sentPOI[poi.ID] = poi.Pos
	}
	s.poiBuf = s.world.POIsNear(s.feet.X, s.feet.Z, poiRadius, s.poiBuf[:0])
	for _, poi := range s.poiBuf {
		if _, ok := s.sentPOI[poi.ID]; !ok {
			s.sentPOI[poi.ID] = poi.Pos
			pois = append(pois, poi)
		}
	}
	var trails []core.Trail
	for _, c := range []core.Vec3{cabin.Pos, s.feet} {
		s.trailBuf = s.world.TrailsNear(c.X, c.Z, poiRadius, s.trailBuf[:0])
		for _, t := range s.trailBuf {
			if _, ok := s.sentTrail[t.ID]; !ok && len(t.Points) > 0 {
				s.sentTrail[t.ID] = t.Points[len(t.Points)/2]
				trails = append(trails, t)
			}
		}
	}
	if trails == nil {
		trails = []core.Trail{}
	}
	ids := make([]string, len(s.species))
	for i := range s.species {
		ids[i] = s.species[i].ID
	}
	spawnYaw := s.p.Yaw
	return proto.Welcome{
		Version: proto.Version,
		Seed:    s.seed,
		Dev:     s.cfg.Dev && !s.linked(), // [MP hook] debug is off while linked
		HasSave: s.hasSave,
		World: proto.WorldInfo{
			Seed: s.seed, SeedText: s.seedText,
			ChunkSize: core.ChunkSize, SeaLevel: core.SeaLevel,
			MapTileSize: core.MapTileSize, MapTilePx: core.MapTilePx,
			MapURL:  "/map/{tx}/{tz}.png",
			FogCell: core.FogCell, Home: cabin.Pos, HomeRadius: core.HomeRadius,
		},
		Regions:      content.Regions(),
		Species:      s.species,
		Ranks:        progress.Ranks(),
		Disciplines:  progress.Disciplines(),
		SkillTiers:   progress.SkillTiers(),
		Skills:       progress.Skills(),
		Items:        progress.Items(),
		CabinUps:     progress.CabinUpgrades(),
		NPCs:         content.NPCs(),
		Quests:       s.questView(),
		Collectibles: content.Collectibles(s.species),
		Lore:         content.Lore(),
		Plants:       content.Plants(),
		Recipes:      content.Recipes(),
		// Always sent: the client shows a species' note only while the player owns
		// the forgotten_journal item AND has identified that species.
		MarginNotes: content.MarginNotes(),
		POIs:        pois,
		Trails:      trails,
		Shop:        progress.ShopItems(),
		Profile:     s.clientView(),
		Env:         s.envMsg(),
		Spawn:       proto.Teleport{Pos: s.feet, Yaw: spawnYaw},
		Trees:       s.world.TreeModels(),

		// [foundation] phase 3 identity fields
		Build:       proto.BuildInfo(),
		AdventureID: s.adventureID,
		SaveNotice:  s.saveNotice,
		Linked:      s.linkedInfo(), // [MP hook] set exactly for a linked adventure
	}
}

func (s *Session) envMsg() proto.EnvMsg {
	e := s.clock.Env()
	// [P4 hook] the HUD phase follows the light (Night whenever it is dark).
	m := proto.EnvMsg{Env: e, Phase: env.LightPhase(e).String(), Forecast: s.clock.Forecast(), DayLen: s.clock.DayLen(),
		Paused: s.pause.on} // [R7]
	m.WeatherWord = env.SkyWord(e) // [R5 hook] "Clear night", never "Sunny" after dark
	return m
}

func trim(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	out := string(r)
	for len(out) > 0 && (out[0] == ' ' || out[0] == '\t') {
		out = out[1:]
	}
	for len(out) > 0 && (out[len(out)-1] == ' ' || out[len(out)-1] == '\t') {
		out = out[:len(out)-1]
	}
	return out
}

// autosaveDue saves when autosaveWall real seconds have passed since the last
// autosave ([S4]), once the player is in the adventure; Tick's own 30 s cadence runs
// on clamped tick time and falls behind on a loaded machine.
func (s *Session) autosaveDue(now time.Time) {
	if !s.hasSave || s.p == nil {
		return
	}
	if s.lastAutosave.IsZero() {
		s.lastAutosave = now
		return
	}
	if now.Sub(s.lastAutosave) >= autosaveWall {
		s.autosave()
	}
}
