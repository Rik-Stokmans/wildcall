package game

// [MP] The remote proxies of a linked adventure (docs/contract.md "Multiplayer",
// MP.7): remoteWorld stands in for the session's *eco.Sim (EcoWorld) and remoteClock
// for its *env.Clock (WorldClock). They are fed by the link (link.go applies every
// server message to them on the simulation goroutine), so the session's own code
// runs unchanged on the shared world: Step sends this player's observer state and
// returns the events received since the last Step; Near/Get/Nests answer from the
// latest snapshot; AddLure, AddCircuit and SeedOutlook become world actions.

import (
	"encoding/json"
	"sort"
	"strconv"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/eco"
	"github.com/Rik-Stokmans/wildcall/internal/env"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// linkSender is the part of the link the proxies use (a *linkclient.Client).
type linkSender interface {
	Send(t string, payload any) bool
	Connected() bool
}

const (
	remoteMaxEvents = 4096 // events held for the next Step (the oldest go first)
	remoteObsGap    = 0.095
	remoteLureGap   = proto.LinkLureGap + 0.1 // s between two lure messages (the server's LinkLureGap)
	remoteCircGap   = 1.0                     // s between two circuit requests for one key
	ownLureNear     = 0.5                     // m: a server lure this close to an own lure is that lure
)

// ownLure is a lure this engine asked for (seed, the hide's tray, the garden feeder).
type ownLure struct {
	req    uint32
	kind   string
	pos    core.Vec3
	radius float32
	ttl    float32
	sent   bool   // the lure message went out (on this connection)
	acked  bool   // lureAck arrived
	ok     bool   // ... and the server put it down
	id     uint32 // the server's lure id
	gone   bool   // a later lures list (in range) no longer had it
}

// remoteCircuit is a circuit resident this engine holds (the quest singer).
type remoteCircuit struct {
	c        eco.Circuit
	key      string
	id       uint32
	want     bool
	lastAsk  float64
	released bool // want false sent: forget once answered
}

// remoteWorld is the linked session's ecosystem (EcoWorld).
type remoteWorld struct {
	link     linkSender
	playerID uint32
	now      float64 // seconds of Step time (for request pacing)

	birds   map[uint32]proto.LinkBird
	events  []core.EcoEvent
	out     []core.EcoEvent // returned by Step (reused)
	settled []uint32
	setOut  []uint32
	nests   []proto.LinkNest
	nestOf  map[uint32]int // adult bird id → index in nests
	lures   []proto.LinkLureState
	lastEye core.Vec3

	own      []*ownLure
	req      uint32
	lureSent float64 // when the last lure message went out

	circuits map[string]*remoteCircuit
	byID     map[uint32]*remoteCircuit

	// The seed flow's question and answer (seed.go asks first).
	seedReq    uint32
	seedAnswer *eco.SeedOutlook

	// pose fills in what other players need to draw this one (feet height, yaw,
	// pitch, tool, raised); set by the session.
	pose    func(o *proto.LinkObs)
	obsAcc  float32
	lastObs proto.LinkObs
}

func newRemoteWorld(link linkSender, playerID uint32) *remoteWorld {
	return &remoteWorld{link: link, playerID: playerID, birds: map[uint32]proto.LinkBird{}, nestOf: map[uint32]int{},
		circuits: map[string]*remoteCircuit{}, byID: map[uint32]*remoteCircuit{}, lureSent: -remoteLureGap}
}

var _ EcoWorld = (*remoteWorld)(nil)

// ---------------------------------------------------------------------------
// core.Ecosystem

// Step sends the observer (at most LinkObsHz) and returns the events received since
// the last Step, with this player's own flushes mapped to By 0.
func (r *remoteWorld) Step(dt float32, _ core.Env, o core.Observer) []core.EcoEvent {
	r.obsAcc += dt
	if r.obsAcc >= remoteObsGap {
		r.obsAcc = 0
		r.sendObs(o)
	}
	r.pump()
	r.out = append(r.out[:0], r.events...)
	r.events = r.events[:0]
	r.setOut = append(r.setOut[:0], r.settled...)
	r.settled = r.settled[:0]
	return r.out
}

// sendObs sends the observer and the pose extras.
func (r *remoteWorld) sendObs(o core.Observer) {
	m := proto.LinkObs{Present: o.Present, X: o.Pos.X, Y: o.Pos.Y, Z: o.Pos.Z, VX: o.Vel.X, VY: o.Vel.Y, VZ: o.Vel.Z,
		Speed: o.Speed, Move: o.Move, Crouch: o.Crouch, Sit: o.Sitting, Prone: o.Prone, Still: o.Still, Noise: o.Noise,
		Stealth: o.Stealth, CrouchBonus: o.CrouchBonus, Settle: o.Settle, Familiarity: o.Familiarity, Tool: "none"}
	if !o.Present {
		m.Stealth, m.CrouchBonus, m.Settle, m.Familiarity = 1, 1, 1, 1
	} else {
		r.lastEye = o.Pos
		if r.pose != nil {
			r.pose(&m)
		}
	}
	r.lastObs = m
	r.link.Send(proto.LObs, m)
}

// keepAlive sends an absent obs (the title screen, no client attached): the link's
// keep-alive, at least LinkObsMinHz.
func (r *remoteWorld) keepAlive() {
	r.sendObs(core.Observer{})
}

func (r *remoteWorld) Near(center core.Vec3, radius float32, buf []core.BirdState) []core.BirdState {
	if !(radius > 0) {
		return buf
	}
	r2 := radius * radius
	start := len(buf)
	for _, b := range r.birds {
		d := b.Pos.Sub(center)
		if d.X*d.X+d.Y*d.Y+d.Z*d.Z <= r2 {
			buf = append(buf, b.BirdState)
		}
	}
	tail := buf[start:]
	sort.Slice(tail, func(i, j int) bool { return tail[i].ID < tail[j].ID })
	return buf
}

func (r *remoteWorld) Get(id uint32) (core.BirdState, bool) {
	b, ok := r.birds[id]
	return b.BirdState, ok
}

func (r *remoteWorld) Count() int { return len(r.birds) }

func (r *remoteWorld) Nests(center core.Vec3, radius float32, buf []core.Nest) []core.Nest {
	r2 := radius * radius
	for _, n := range r.nests {
		d := n.Pos.Sub(center)
		if d.X*d.X+d.Y*d.Y+d.Z*d.Z <= r2 {
			buf = append(buf, n.Nest())
		}
	}
	return buf
}

// AddLure asks the server for the lure (paced to the server's LinkLureGap; feeders
// are remembered and asked for again after every reconnect).
func (r *remoteWorld) AddLure(l core.Lure) {
	if l.Kind == "feeder" {
		for _, o := range r.own {
			if o.kind == "feeder" && o.pos.Dist(l.Pos) <= proto.LinkFeederSame {
				return
			}
		}
	}
	r.req++
	ttl := l.TTL
	if l.Kind == "seed" && ttl > proto.LinkMaxSeedTTL {
		ttl = proto.LinkMaxSeedTTL
	}
	radius := l.Radius
	if radius > proto.LinkMaxLureRadius {
		radius = proto.LinkMaxLureRadius
	}
	r.own = append(r.own, &ownLure{req: r.req, kind: l.Kind, pos: l.Pos, radius: radius, ttl: ttl})
	r.pump()
}

// FastForward does nothing: the shared world keeps its own time (rest is off).
func (r *remoteWorld) FastForward(float32, core.Env) {}

// ---------------------------------------------------------------------------
// The eco.Sim queries (EcoWorld)

func (r *remoteWorld) Settled() []uint32 { return r.setOut }

func (r *remoteWorld) Stats() eco.Stats {
	st := eco.Stats{Birds: len(r.birds), Lures: len(r.lures)}
	for _, b := range r.birds {
		if b.Act >= 0 && int(b.Act) < len(st.ByAct) {
			st.ByAct[b.Act]++
		}
		if b.Flags&core.FlagSinging != 0 {
			st.Singing++
		}
		if b.Flags&core.FlagWary != 0 {
			st.Wary++
		}
		if b.Flags&core.FlagVagrant != 0 {
			st.Vagrants++
		}
		if b.Flags&core.FlagRarePlumage != 0 {
			st.RarePlumage++
		}
		if b.Flags&core.FlagHabituated != 0 {
			st.Habituated++
		}
	}
	return st
}

func (r *remoteWorld) NestAlarm(birdID uint32) bool {
	if i, ok := r.nestOf[birdID]; ok {
		return r.nests[i].Alarm
	}
	return false
}

func (r *remoteWorld) NestOf(birdID uint32) (core.Nest, bool) {
	if i, ok := r.nestOf[birdID]; ok {
		return r.nests[i].Nest(), true
	}
	return core.Nest{}, false
}

func (r *remoteWorld) MixedFlock(id uint32) uint32 { return r.birds[id].Mixed }

// SeedOutlook answers from the last seedInfo (the seed flow asks first: link.go
// linkSeedWait); with no answer it says nothing can come, so no bag is spent.
func (r *remoteWorld) SeedOutlook(core.Vec3, float32) eco.SeedOutlook {
	if r.seedAnswer != nil {
		o := *r.seedAnswer
		r.seedAnswer = nil
		return o
	}
	return eco.SeedOutlook{}
}

// SeedLeft reports whether seed scattered at pos is still on the ground: until the
// server has listed it (or while the link is down, or it lies beyond the lures
// range) it is assumed to be.
func (r *remoteWorld) SeedLeft(pos core.Vec3) bool {
	for _, o := range r.own {
		if o.kind != "seed" || o.pos.Dist(pos) > ownLureNear {
			continue
		}
		switch {
		case o.acked && !o.ok:
			return false
		case o.gone:
			return false
		}
		return true
	}
	return false
}

// AddCircuit asks the server to hold the circuit and returns its bird id once the
// server has answered (0 until then; the session asks again every tick and the
// request goes out at most once a second).
func (r *remoteWorld) AddCircuit(c eco.Circuit) uint32 {
	key := strconv.FormatUint(c.Key, 10)
	rc := r.circuits[key]
	if rc == nil {
		rc = &remoteCircuit{c: c, key: key, lastAsk: -remoteCircGap}
		r.circuits[key] = rc
	}
	rc.want, rc.released = true, false
	if rc.id != 0 {
		return rc.id
	}
	if r.now-rc.lastAsk >= remoteCircGap && r.link.Connected() {
		rc.lastAsk = r.now
		r.sendCircuit(rc)
	}
	return 0
}

func (r *remoteWorld) sendCircuit(rc *remoteCircuit) {
	m := proto.LinkCircuit{Key: rc.key, Species: rc.c.Species, Want: rc.want}
	if rc.want {
		for i, p := range rc.c.Posts {
			if i >= proto.LinkMaxPosts {
				break
			}
			m.Posts = append(m.Posts, proto.LinkPerchOf(p))
		}
	}
	r.link.Send(proto.LCircuit, m)
}

// ReleaseCircuit lets go of a held circuit (want false).
func (r *remoteWorld) ReleaseCircuit(id uint32) {
	rc := r.byID[id]
	if rc == nil {
		return
	}
	delete(r.byID, id)
	rc.want, rc.id, rc.released = false, 0, true
	r.sendCircuit(rc)
	delete(r.circuits, rc.key)
}

// CircuitOf knows only the id and the posts (the server keeps the rest).
func (r *remoteWorld) CircuitOf(id uint32) (eco.CircuitInfo, bool) {
	rc := r.byID[id]
	if rc == nil {
		return eco.CircuitInfo{}, false
	}
	_, moving := r.birds[id]
	return eco.CircuitInfo{ID: id, Posts: rc.c.Posts, Moving: moving && r.birds[id].Act == core.ActFlying}, true
}

// SpawnNear does nothing (debug commands are off while linked).
func (r *remoteWorld) SpawnNear(int, core.Vec3) uint32 { return 0 }

// ---------------------------------------------------------------------------
// Feeding the proxy (link.go calls these on the simulation goroutine)

// pump sends what waits: the next lure (paced).
func (r *remoteWorld) pump() {
	if !r.link.Connected() {
		return
	}
	for _, o := range r.own {
		if o.sent {
			continue
		}
		if r.now-r.lureSent < remoteLureGap {
			return
		}
		ttl := o.ttl
		if o.kind == "feeder" {
			ttl = 0
		}
		if r.link.Send(proto.LLure, proto.LinkLure{Req: o.req, Kind: o.kind, Pos: o.pos, Radius: o.radius, TTL: ttl}) {
			o.sent = true
			r.lureSent = r.now
		}
		return
	}
}

// accepted resets the proxy for a (re)connection: the bird cache waits for the key
// frame, feeders and held circuits are asked for again.
func (r *remoteWorld) accepted(playerID uint32) {
	r.playerID = playerID
	keep := r.own[:0]
	for _, o := range r.own {
		switch {
		case o.kind == "feeder":
			o.sent, o.acked, o.ok, o.gone = false, false, false, false
		case !o.acked && !o.sent:
		default:
			// Seed sent before the drop: the server kept it or not; the next lures
			// list tells.
			if !o.acked {
				o.acked, o.ok = true, true
			}
		}
		keep = append(keep, o)
	}
	r.own = keep
	r.lureSent = r.now - remoteLureGap
	for _, rc := range r.circuits {
		if rc.want {
			rc.id = 0
			rc.lastAsk = -remoteCircGap
		}
	}
	r.byID = map[uint32]*remoteCircuit{}
	r.seedReq, r.seedAnswer = 0, nil
}

// clear empties what the world shows (the link has been down for a while).
func (r *remoteWorld) clear() {
	clear(r.birds)
	r.events = r.events[:0]
	r.settled = r.settled[:0]
	r.nests = nil
	clear(r.nestOf)
}

// dropEvents forgets queued events (nobody is stepping: no client attached).
func (r *remoteWorld) dropEvents() {
	r.events = r.events[:0]
	r.settled = r.settled[:0]
}

// apply handles one server message. It returns false for a type it does not know.
func (r *remoteWorld) apply(t string, d json.RawMessage) bool {
	switch t {
	case proto.LEvents:
		var m proto.LinkEvents
		if json.Unmarshal(d, &m) != nil {
			return true
		}
		for _, le := range m.Ev {
			ev := le.Eco()
			if ev.By == r.playerID {
				ev.By = 0
			} else if ev.By == 0 && (ev.Kind == core.EvFlush || ev.Kind == core.EvLand) {
				// A flush by nobody in particular (the world's own): not ours either.
				ev.By = byWorld
			}
			if b, ok := r.birds[ev.Bird]; ok {
				b.Flags = le.Flags
				r.birds[ev.Bird] = b
			}
			r.events = append(r.events, ev)
		}
		if n := len(r.events) - remoteMaxEvents; n > 0 {
			r.events = append(r.events[:0], r.events[n:]...)
		}
		r.settled = append(r.settled, m.Settled...)
		if n := len(r.settled) - remoteMaxEvents; n > 0 {
			r.settled = append(r.settled[:0], r.settled[n:]...)
		}
	case proto.LBirds:
		var m proto.LinkBirds
		if json.Unmarshal(d, &m) != nil {
			return true
		}
		if m.Key {
			clear(r.birds)
		}
		for _, b := range m.B {
			r.birds[b.ID] = b
		}
		for _, id := range m.Gone {
			delete(r.birds, id)
		}
	case proto.LNests:
		var m proto.LinkNests
		if json.Unmarshal(d, &m) != nil {
			return true
		}
		r.nests = m.List
		clear(r.nestOf)
		for i, n := range r.nests {
			for _, a := range n.Adults {
				r.nestOf[a] = i
			}
		}
	case proto.LLures:
		var m proto.LinkLures
		if json.Unmarshal(d, &m) != nil {
			return true
		}
		r.lures = m.List
		for _, o := range r.own {
			if !o.acked || !o.ok || o.gone {
				continue
			}
			found := false
			for _, l := range m.List {
				if l.ID == o.id {
					found = true
					break
				}
			}
			if !found && o.kind == "seed" && o.pos.DistXZ(r.lastEye) < proto.LinkLureR-50 {
				o.gone = true
			}
		}
		r.pruneOwn()
	case proto.LLureAck:
		var m proto.LinkLureAck
		if json.Unmarshal(d, &m) != nil {
			return true
		}
		for _, o := range r.own {
			if o.req == m.Req {
				o.acked, o.ok, o.id = true, m.OK, m.ID
			}
		}
	case proto.LSeedInfo:
		var m proto.LinkSeedInfo
		if json.Unmarshal(d, &m) != nil || m.Req != r.seedReq || r.seedReq == 0 {
			return true
		}
		o := eco.SeedOutlook{Dark: m.Dark, Birds: m.Birds}
		for _, sp := range m.Species {
			o.Species = append(o.Species, int16(sp))
		}
		r.seedAnswer = &o
	case proto.LCircuitID:
		var m proto.LinkCircuitID
		if json.Unmarshal(d, &m) != nil {
			return true
		}
		rc := r.circuits[m.Key]
		if rc == nil || !rc.want {
			return true
		}
		if rc.id != 0 && rc.id != m.ID {
			delete(r.byID, rc.id)
		}
		rc.id = m.ID
		if m.ID != 0 {
			r.byID[m.ID] = rc
		}
	default:
		return false
	}
	return true
}

// pruneOwn forgets seed lures that are gone or refused.
func (r *remoteWorld) pruneOwn() {
	keep := r.own[:0]
	for _, o := range r.own {
		if o.kind == "seed" && (o.gone || (o.acked && !o.ok)) {
			continue
		}
		keep = append(keep, o)
	}
	clear(r.own[len(keep):])
	r.own = keep
}

// ownFeeder reports whether a server lure is one of this engine's own feeders (the
// hide's tray or the garden feeder): those the session draws itself.
func (r *remoteWorld) ownFeeder(l proto.LinkLureState) bool {
	for _, o := range r.own {
		if o.kind == "feeder" && (o.id == l.ID || o.pos.Dist(l.Pos) <= proto.LinkFeederSame) {
			return true
		}
	}
	return false
}

// ownSeed reports whether a server lure is seed this engine scattered.
func (r *remoteWorld) ownSeed(l proto.LinkLureState) bool {
	if l.Kind != "seed" || l.Owner != r.playerID {
		return false
	}
	for _, o := range r.own {
		if o.kind == "seed" && (o.id == l.ID || o.pos.Dist(l.Pos) <= ownLureNear) {
			return true
		}
	}
	return false
}

// liveSeed counts this engine's seed lures still on the ground.
func (r *remoteWorld) liveSeed() int {
	n := 0
	for _, o := range r.own {
		if o.kind == "seed" && !o.gone && !(o.acked && !o.ok) {
			n++
		}
	}
	return n
}

// ---------------------------------------------------------------------------
// The clock

// remoteClock is the linked session's clock (WorldClock): the server's env, moved
// on between its 1 Hz updates.
type remoteClock struct {
	env      core.Env
	forecast []proto.ForecastSlot
	dayLen   float32
	seed     int64
	have     bool
}

var _ WorldClock = (*remoteClock)(nil)

func newRemoteClock(seed int64, m proto.EnvMsg) *remoteClock {
	c := &remoteClock{seed: seed, dayLen: env.DefaultDayLen}
	c.snap(m)
	return c
}

// snap takes the server's env as it is now.
func (c *remoteClock) snap(m proto.EnvMsg) {
	c.env = m.Env
	if m.Forecast != nil {
		c.forecast = m.Forecast
	}
	if m.DayLen > 0 {
		c.dayLen = m.DayLen
	}
	if c.env.Day < 1 {
		c.env.Day = 1
	}
	c.have = true
}

// Advance moves the time of day on (24/DayLen hours per real second) until the next
// update snaps it back to the server's.
func (c *remoteClock) Advance(dt float32) {
	if !(dt > 0) || c.dayLen <= 0 {
		return
	}
	c.env.Time += dt * 24 / c.dayLen
	for c.env.Time >= 24 {
		c.env.Time -= 24
		c.env.Day++
	}
}

func (c *remoteClock) Env() core.Env                  { return c.env }
func (c *remoteClock) Forecast() []proto.ForecastSlot { return c.forecast }
func (c *remoteClock) DayLen() float32                { return c.dayLen }
func (c *remoteClock) SetDayLen(float32)              {}
func (c *remoteClock) SkipTo(float32) float32         { return 0 }
func (c *remoteClock) Set(float32, int)               {}
func (c *remoteClock) SetWeather(core.Weather)        {}
func (c *remoteClock) SetSeason(core.Season)          {}

// State is what the linked save keeps of the clock (only for the record: a linked
// adventure always takes the server's time when it is opened).
func (c *remoteClock) State() env.State {
	return env.State{Seed: c.seed, DayLen: c.dayLen, Hours: float64(c.env.Day-1)*24 + float64(c.env.Time),
		Wind: c.env.Wind, Rain: c.env.Rain, Cloud: c.env.Cloud, Mist: c.env.Mist}
}

// Restore does nothing: the server's env is the truth.
func (c *remoteClock) Restore(env.State) {}
