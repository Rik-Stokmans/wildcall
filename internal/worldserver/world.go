package worldserver

import (
	"bytes"
	"context"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/eco"
	"github.com/Rik-Stokmans/wildcall/internal/env"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// The world loop (docs/contract.md MP.6): at core.TickHz, drain the players' inputs
// → advance the clock → StepShared with every present player → per player: events,
// birds, players; then env, nests and lures when due.

const (
	idleStep     = 0.5              // s: the ecosystem's step while nobody is present (2 Hz)
	statusEvery  = 10 * time.Minute // a status line while anyone is connected
	feederTTL    = 1e9              // s: a feeder lasts (as the local engine's garden feeder)
	nestGrid     = 50               // m: the nests list's centre snaps to this grid
	interestR2   = proto.LinkInterestR * proto.LinkInterestR
	nearR2       = proto.LinkNearR * proto.LinkNearR
	interestNear = proto.LinkInterestR + 120 // 3D radius of the Near query; rows are then cut at LinkInterestR horizontally
)

type srvLure struct {
	id     uint32
	owner  uint32
	kind   string
	pos    core.Vec3
	radius float32
	life   float32 // seed: s left; feeder: 0
}

type srvCircuit struct {
	key     string
	id      uint32
	holders map[uint32]bool
}

// worldLoop is the world goroutine's own state.
type worldLoop struct {
	tick     uint32
	now      float64 // s since start
	idleAcc  float32
	envAcc   float64
	lastWx   core.Weather
	lastSea  core.Season
	lastSave time.Time

	lures    []*srvLure
	lureSeq  uint32
	circuits map[uint64]*srvCircuit

	// Scratch, reused every tick.
	birds   []core.BirdState
	nests   []core.Nest
	obs     []core.Observer
	evs     []core.EcoEvent
	evFlags []uint8
	rowBuf  []byte
	rowAt   map[uint32][2]int32 // bird id → its row in rowBuf this tick
	frame   []byte

	// Stats for the status line and measurements.
	statAt    time.Time
	statTicks int
	statNs    int64
	statWire  int64
}

func (w *worldLoop) init() {
	w.circuits = map[uint64]*srvCircuit{}
	w.rowAt = make(map[uint32][2]int32, 1024)
	w.lastSave = time.Now()
	w.statAt = time.Now()
}

func (s *Server) loop(ctx context.Context) {
	defer close(s.done)
	t := time.NewTicker(time.Second / core.TickHz)
	defer t.Stop()
	e := s.clock.Env()
	s.w.lastWx, s.w.lastSea = e.Weather, e.Season
	for {
		select {
		case <-ctx.Done():
			if err := s.saveWorld(); err != nil {
				s.logf("world.json: %v", err)
			}
			return
		case <-t.C:
			s.step()
		}
	}
}

// step is one world tick.
func (s *Server) step() {
	start := time.Now()
	const dt = float32(1) / core.TickHz
	w := &s.w
	w.tick++
	w.now += float64(dt)

	for drained := false; !drained; {
		select {
		case f := <-s.calls:
			f()
		default:
			drained = true
		}
	}
	s.mu.Lock()
	list := s.sortedLocked()
	s.mu.Unlock()

	// Inputs.
	for _, p := range list {
		if p.out.stalled(start) {
			s.logf("dropping id=%d name=%q: its connection fell too far behind", p.id, p.name)
			s.drop(p, "lost", nil)
			continue
		}
		s.safely(p, func() { s.takeInputs(p) })
	}
	s.reconcileCircuits(list)

	// Clock and ecosystem.
	s.clock.Advance(dt)
	envNow := s.clock.Env()
	w.obs = w.obs[:0]
	for _, p := range list {
		if p.view.present {
			w.obs = append(w.obs, p.view.obs.Observer(p.id))
		}
	}
	var evs []core.EcoEvent
	if len(w.obs) == 0 {
		w.idleAcc += dt
		if w.idleAcc >= idleStep-1e-4 {
			evs = s.sim.StepShared(w.idleAcc, envNow, nil)
			w.idleAcc = 0
		}
	} else {
		evs = s.sim.StepShared(dt+w.idleAcc, envNow, w.obs)
		w.idleAcc = 0
	}
	w.evs = append(w.evs[:0], evs...)
	w.evFlags = w.evFlags[:0]
	for i := range w.evs {
		var fl uint8
		if b, ok := s.sim.Get(w.evs[i].Bird); ok {
			fl = b.Flags
		}
		w.evFlags = append(w.evFlags, fl)
	}
	s.tickLures(dt)

	// Per player: events, birds, players.
	clear(w.rowAt)
	w.rowBuf = w.rowBuf[:0]
	for _, p := range list {
		if !p.view.present {
			continue
		}
		s.safely(p, func() {
			s.sendEvents(p)
			s.sendBirds(p)
			p.view.nestAcc += float64(dt)
			if p.view.nestAcc >= proto.LinkNestEvery-1e-4 {
				p.view.nestAcc = 0
				s.sendNests(p)
			}
			p.view.lureAcc += float64(dt)
			if p.view.lureAcc >= proto.LinkLureEvery-1e-4 {
				p.view.lureAcc = 0
				s.sendLures(p)
			}
		})
	}
	s.sendPlayers(list)

	// Env: 1 Hz, and at once on a weather or season change.
	w.envAcc += float64(dt)
	if w.envAcc >= proto.LinkEnvEvery-1e-4 || envNow.Weather != w.lastWx || envNow.Season != w.lastSea {
		w.envAcc = 0
		w.lastWx, w.lastSea = envNow.Weather, envNow.Season
		m := s.envMsg()
		data := mustEncode(proto.LEnv, m)
		for _, p := range list {
			p.out.push(data, false, start)
		}
		s.mu.Lock()
		s.snapEnv = m
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.snapTick = w.tick
	s.mu.Unlock()

	if time.Since(w.lastSave) >= proto.LinkSaveEvery {
		w.lastSave = time.Now()
		if err := s.saveWorld(); err != nil {
			s.logf("world.json: %v", err)
		}
	}

	el := time.Since(start)
	w.statTicks++
	w.statNs += el.Nanoseconds()
	if time.Since(w.statAt) >= statusEvery {
		if len(list) > 0 {
			s.logf("status: players=%d birds=%d ms/tick=%.2f out=%.1f kB/s lures=%d circuits=%d",
				len(list), s.sim.Count(), float64(w.statNs)/float64(w.statTicks)/1e6,
				float64(s.wire.Load()-w.statWire)/time.Since(w.statAt).Seconds()/1000, len(w.lures), len(w.circuits))
		}
		w.statAt, w.statTicks, w.statNs, w.statWire = time.Now(), 0, 0, s.wire.Load()
	}
	if s.opt.OnTick != nil {
		s.opt.OnTick(w.tick, float64(el.Nanoseconds())/1e6)
	}
}

// inWorld runs f on the world goroutine (between ticks) and waits for it. It
// returns false when the world loop is not running.
func (s *Server) inWorld(f func()) bool {
	done := make(chan struct{})
	select {
	case s.calls <- func() { f(); close(done) }:
	case <-s.done:
		return false
	}
	select {
	case <-done:
		return true
	case <-s.done:
		return false
	}
}

// safely runs f for one player; a panic drops that player only.
func (s *Server) safely(p *player, f func()) {
	defer func() {
		if r := recover(); r != nil {
			s.logf("panic while serving id=%d name=%q: %v", p.id, p.name, r)
			s.drop(p, "lost", nil)
		}
	}()
	f()
}

// takeInputs applies one player's latest obs and answers its requests.
func (s *Server) takeInputs(p *player) {
	o, has, inbox, circ := p.takeInputs()
	v := &p.view
	was := v.present
	v.present = has && o.Present
	if has {
		v.obs = o
		v.eye = core.V(o.X, o.Y, o.Z)
	}
	if v.present && !was {
		v.sent = nil // a key frame first
		v.nestsSent, v.luresSent = nil, nil
		v.nestAcc, v.lureAcc = proto.LinkNestEvery, proto.LinkLureEvery
	}
	for _, m := range inbox {
		switch m := m.(type) {
		case *proto.LinkLure:
			p.send(proto.LLureAck, s.lureReq(p, m))
		case *proto.LinkSeedAsk:
			p.send(proto.LSeedInfo, s.seedInfo(m))
		}
	}
	for _, c := range circ {
		s.circuitReq(p, c)
	}
}

// ---------------------------------------------------------------------------
// Streams

func dist2(a, b core.Vec3) float32 {
	dx, dy, dz := a.X-b.X, a.Y-b.Y, a.Z-b.Z
	return dx*dx + dy*dy + dz*dz
}

func distXZ2(a, b core.Vec3) float32 {
	dx, dz := a.X-b.X, a.Z-b.Z
	return dx*dx + dz*dz
}

func (s *Server) sendEvents(p *player) {
	w := &s.w
	var m proto.LinkEvents
	eye := p.view.eye
	for i := range w.evs {
		e := &w.evs[i]
		r := proto.LinkEventRange(e.Kind)
		if r <= 0 || dist2(e.Pos, eye) > r*r {
			continue
		}
		m.Ev = append(m.Ev, proto.LinkEventOf(*e, w.evFlags[i]))
	}
	if st := s.sim.SettledFor(p.id); len(st) > 0 {
		m.Settled = append([]uint32(nil), st...)
	}
	if len(m.Ev) == 0 && len(m.Settled) == 0 {
		return
	}
	m.Tick = w.tick
	p.send(proto.LEvents, m)
}

// rowOf is the wire row of a bird this tick (encoded once per tick for everyone).
func (s *Server) rowOf(b *core.BirdState) []byte {
	w := &s.w
	if at, ok := w.rowAt[b.ID]; ok {
		return w.rowBuf[at[0]:at[1]]
	}
	start := len(w.rowBuf)
	w.rowBuf = proto.AppendLinkBird(w.rowBuf, proto.LinkBird{BirdState: *b, Mixed: s.sim.MixedFlock(b.ID)})
	w.rowAt[b.ID] = [2]int32{int32(start), int32(len(w.rowBuf))}
	return w.rowBuf[start:]
}

type sentRow struct {
	row  string
	seen uint32 // the tick the bird was last inside this player's interest
}

// sendBirds streams the birds around one player: a key frame every LinkKeyEvery
// ticks (or after a dropped message), deltas between.
func (s *Server) sendBirds(p *player) {
	w := &s.w
	v := &p.view
	key := v.sent == nil || v.sinceKey+1 >= proto.LinkKeyEvery || p.out.needKey.Swap(false)
	farTick := (w.tick+p.id)%proto.LinkFarEvery == 0
	w.birds = s.sim.Near(v.eye, interestNear, w.birds[:0])
	f := w.frame[:0]
	f = append(f, `{"t":"birds","d":{"tick":`...)
	f = strconv.AppendUint(f, uint64(w.tick), 10)
	if key {
		f = append(f, `,"key":true`...)
		v.sinceKey = 0
		if v.sent == nil {
			v.sent = make(map[uint32]sentRow, 512)
		} else {
			clear(v.sent)
		}
	} else {
		v.sinceKey++
	}
	f = append(f, `,"b":[`...)
	n := 0
	for i := range w.birds {
		b := &w.birds[i]
		d2 := distXZ2(b.Pos, v.eye)
		if d2 > interestR2 {
			continue
		}
		row := s.rowOf(b)
		prev, had := v.sent[b.ID]
		if !key && d2 > nearR2 && !farTick {
			if had {
				prev.seen = w.tick
				v.sent[b.ID] = prev
			}
			continue // far rows refresh every LinkFarEvery ticks
		}
		if key || !had || prev.row != string(row) {
			if n > 0 {
				f = append(f, ',')
			}
			f = append(f, row...)
			n++
			prev.row = string(row)
		}
		prev.seen = w.tick
		v.sent[b.ID] = prev
	}
	f = append(f, ']')
	gone := 0
	for id, r := range v.sent {
		if r.seen == w.tick {
			continue
		}
		if gone == 0 {
			f = append(f, `,"gone":[`...)
		} else {
			f = append(f, ',')
		}
		f = strconv.AppendUint(f, uint64(id), 10)
		gone++
		delete(v.sent, id)
	}
	if gone > 0 {
		f = append(f, ']')
	}
	f = append(f, "}}"...)
	w.frame = f
	p.out.push(bytes.Clone(f), true, time.Now())
}

// sendNests sends the nests around a player when they changed, or every
// LinkNestBeat seconds.
func (s *Server) sendNests(p *player) {
	w := &s.w
	v := &p.view
	// The list is centred on the player's position snapped to a nestGrid grid, with
	// the radius grown by half the cell's diagonal: every nest within LinkNestR of
	// the player is in it, and a walking player's list changes only as they cross a
	// grid line (a nests message of a wooded valley is ~20 kB raw).
	c := core.V(float32(math.Round(float64(v.eye.X)/nestGrid))*nestGrid, v.eye.Y, float32(math.Round(float64(v.eye.Z)/nestGrid))*nestGrid)
	const r = proto.LinkNestR + nestGrid*0.7072
	w.nests = s.sim.Nests(c, r+60, w.nests[:0])
	list := make([]proto.LinkNest, 0, len(w.nests))
	idx := map[uint32]int{}
	for _, n := range w.nests {
		if distXZ2(n.Pos, c) > r*r {
			continue
		}
		idx[n.ID] = len(list)
		list = append(list, proto.LinkNestOf(n, false, nil))
	}
	if len(list) > 0 {
		for i := range w.birds { // the birds of this tick's Near (sendBirds ran first)
			b := &w.birds[i]
			if distXZ2(b.Pos, v.eye) > interestR2 {
				continue
			}
			n, ok := s.sim.NestOf(b.ID)
			if !ok {
				continue
			}
			if k, ok := idx[n.ID]; ok {
				list[k].Adults = append(list[k].Adults, b.ID)
				if s.sim.NestAlarm(b.ID) {
					list[k].Alarm = true
				}
			}
		}
	}
	for i := range list { // Near's order follows the grid: make the list stable
		slices.Sort(list[i].Adults)
	}
	data := mustEncode(proto.LNests, proto.LinkNests{List: list})
	if bytes.Equal(data, v.nestsSent) && w.now-v.nestsAt < proto.LinkNestBeat-1e-3 {
		return
	}
	v.nestsSent, v.nestsAt = data, w.now
	p.out.push(data, false, time.Now())
}

// sendLures sends the lures around a player when the set changed, or every
// LinkLureBeat seconds (with the seed's life left).
func (s *Server) sendLures(p *player) {
	w := &s.w
	v := &p.view
	list := make([]proto.LinkLureState, 0, len(w.lures))
	var sig []byte
	for _, l := range w.lures {
		if distXZ2(l.pos, v.eye) > proto.LinkLureR*proto.LinkLureR {
			continue
		}
		life := l.life
		if l.kind == "feeder" {
			life = 0
		}
		list = append(list, proto.LinkLureState{ID: l.id, Owner: l.owner, Kind: l.kind, Pos: l.pos, Radius: l.radius,
			Life: float32(math.Round(float64(life)*10) / 10)})
		sig = strconv.AppendUint(sig, uint64(l.id), 10)
		sig = append(sig, ',')
	}
	if bytes.Equal(sig, v.luresSent) && v.luresSent != nil && w.now-v.luresAt < proto.LinkLureBeat-1e-3 {
		return
	}
	if sig == nil {
		sig = []byte{}
	}
	v.luresSent, v.luresAt = sig, w.now
	p.send(proto.LLures, proto.LinkLures{List: list})
}

// sendPlayers sends everyone the other present players (10 Hz), and one empty
// list when the last other one goes.
func (s *Server) sendPlayers(list []*player) {
	var all []proto.LinkPlayer
	for _, p := range list {
		if !p.view.present {
			continue
		}
		o := p.view.obs
		all = append(all, proto.LinkPlayer{ID: p.id, X: round(o.X, 100), Y: round(o.FY, 100), Z: round(o.Z, 100),
			Yaw: round(o.Yaw, 1000), Pitch: round(o.Pitch, 1000), Speed: round(o.Speed, 100),
			Stance: o.Stance(), Move: o.Move, Tool: o.Tool, Raised: o.Raised})
	}
	for _, p := range list {
		others := make([]proto.LinkPlayer, 0, len(all))
		for _, q := range all {
			if q.ID != p.id {
				others = append(others, q)
			}
		}
		if len(others) == 0 && !p.view.sawOthers {
			continue
		}
		p.view.sawOthers = len(others) > 0
		p.send(proto.LPlayers, proto.LinkPlayers{Tick: s.w.tick, List: others})
	}
}

// round keeps 1/scale of a unit (positions to the centimetre, angles to the
// milliradian): the players stream stays short on the wire.
func round(v, scale float32) float32 {
	return float32(math.Round(float64(v)*float64(scale)) / float64(scale))
}

func (s *Server) envMsg() proto.EnvMsg {
	e := s.clock.Env()
	return proto.EnvMsg{Env: e, Phase: env.LightPhase(e).String(), Forecast: s.clock.Forecast(), DayLen: s.clock.DayLen(),
		WeatherWord: env.SkyWord(e)}
}

// ---------------------------------------------------------------------------
// Lures, seed and circuits

func finite(vs ...float32) bool {
	for _, v := range vs {
		if f := float64(v); math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
	}
	return true
}

func inWorld(p core.Vec3) bool {
	return finite(p.X, p.Y, p.Z) && math.Abs(float64(p.X)) < proto.LinkWorldBound &&
		math.Abs(float64(p.Z)) < proto.LinkWorldBound && math.Abs(float64(p.Y)) < 10000
}

// lureReq places a lure for a player (MP.3 "lure").
func (s *Server) lureReq(p *player, l *proto.LinkLure) proto.LinkLureAck {
	w := &s.w
	ack := proto.LinkLureAck{Req: l.Req}
	if !inWorld(l.Pos) || !finite(l.Radius, l.TTL) || l.Radius < 1 || l.Radius > proto.LinkMaxLureRadius {
		ack.Reason = "bad"
		return ack
	}
	switch l.Kind {
	case "feeder":
		feeders := 0
		for _, ex := range w.lures {
			if ex.kind != "feeder" {
				continue
			}
			if dist2(ex.pos, l.Pos) <= proto.LinkFeederSame*proto.LinkFeederSame {
				ack.ID, ack.OK = ex.id, true
				return ack
			}
			feeders++
		}
		if feeders >= proto.LinkMaxFeeders {
			ack.Reason = "feeders"
			return ack
		}
		ack.ID, ack.OK = s.addLure(p.id, "feeder", l.Pos, l.Radius, 0), true
		s.logf("feeder id=%d placed by id=%d at %.0f,%.0f", ack.ID, p.id, l.Pos.X, l.Pos.Z)
	case "seed":
		if l.TTL < 1 || l.TTL > proto.LinkMaxSeedTTL {
			ack.Reason = "bad"
			return ack
		}
		if !p.view.present || distXZ2(l.Pos, p.view.eye) > proto.LinkLureReach*proto.LinkLureReach {
			ack.Reason = "far"
			return ack
		}
		mine := 0
		for _, ex := range w.lures {
			if ex.kind == "seed" && ex.owner == p.id {
				mine++
			}
		}
		if mine >= proto.LinkMaxLuresEach {
			ack.Reason = "limit"
			return ack
		}
		ack.ID, ack.OK = s.addLure(p.id, "seed", l.Pos, l.Radius, l.TTL), true
	default:
		ack.Reason = "bad"
	}
	return ack
}

// addLure puts a lure into the ecosystem and the server's list; life 0 = a feeder.
func (s *Server) addLure(owner uint32, kind string, pos core.Vec3, radius, life float32) uint32 {
	w := &s.w
	ttl := life
	if kind == "feeder" {
		ttl, life = feederTTL, 0
	} else {
		// Seed lies on the ground (as eco.AddLure puts it).
		pos.Y = max(s.world.HeightAt(pos.X, pos.Z), 0)
	}
	s.sim.AddLure(core.Lure{Pos: pos, Radius: radius, TTL: ttl, Kind: kind, Owner: owner})
	w.lureSeq++
	w.lures = append(w.lures, &srvLure{id: w.lureSeq, owner: owner, kind: kind, pos: pos, radius: radius, life: life})
	return w.lureSeq
}

func (s *Server) restoreLure(l savedLure) {
	if !inWorld(l.Pos) || !(l.Radius >= 1) || l.Radius > proto.LinkMaxLureRadius {
		return
	}
	switch {
	case l.Kind == "feeder":
		s.addLure(0, "feeder", l.Pos, l.Radius, 0)
	case l.Kind == "seed" && l.Life > 0 && l.Life <= proto.LinkMaxSeedTTL:
		s.addLure(0, "seed", l.Pos, l.Radius, l.Life)
	}
}

// tickLures runs the seed down and forgets what is eaten up or stale.
func (s *Server) tickLures(dt float32) {
	w := &s.w
	out := w.lures[:0]
	for _, l := range w.lures {
		if l.kind == "seed" {
			l.life -= dt
			if l.life <= 0 || !s.sim.SeedLeft(l.pos) {
				continue
			}
		}
		out = append(out, l)
	}
	clear(w.lures[len(out):])
	w.lures = out
}

func (s *Server) seedInfo(a *proto.LinkSeedAsk) proto.LinkSeedInfo {
	info := proto.LinkSeedInfo{Req: a.Req, Species: []int{}}
	if !inWorld(a.Pos) || !finite(a.Radius) {
		return info
	}
	r := min(max(a.Radius, 0), proto.LinkMaxLureRadius)
	o := s.sim.SeedOutlook(a.Pos, r)
	info.Dark, info.Birds = o.Dark, o.Birds
	for _, sp := range o.Species {
		info.Species = append(info.Species, int(sp))
	}
	return info
}

// circuitReq holds or lets go of a circuit resident for a player (MP.3 "circuit").
func (s *Server) circuitReq(p *player, c proto.LinkCircuit) {
	w := &s.w
	key, err := strconv.ParseUint(c.Key, 10, 64)
	if err != nil {
		p.send(proto.LCircuitID, proto.LinkCircuitID{Key: truncate(c.Key, 24)})
		return
	}
	ex := w.circuits[key]
	if !c.Want {
		if ex != nil {
			delete(ex.holders, p.id)
			s.releaseIfFree(key, ex)
		}
		return
	}
	if ex != nil {
		ex.holders[p.id] = true
		p.send(proto.LCircuitID, proto.LinkCircuitID{Key: c.Key, ID: ex.id})
		return
	}
	held := 0
	for _, x := range w.circuits {
		if x.holders[p.id] {
			held++
		}
	}
	id := uint32(0)
	if held < proto.LinkMaxCircuitsEach && len(w.circuits) < proto.LinkMaxCircuits && c.Species >= 0 &&
		c.Species < s.nSpecies && validPosts(c.Posts) {
		posts := make([]core.Perch, len(c.Posts))
		for i, lp := range c.Posts {
			posts[i] = lp.Perch()
		}
		id = s.sim.AddCircuit(eco.Circuit{Species: c.Species, Key: key, Posts: posts})
	}
	if id != 0 {
		w.circuits[key] = &srvCircuit{key: c.Key, id: id, holders: map[uint32]bool{p.id: true}}
		s.logf("circuit %s (bird %d) held by id=%d", c.Key, id, p.id)
	}
	p.send(proto.LCircuitID, proto.LinkCircuitID{Key: c.Key, ID: id})
}

func validPosts(posts []proto.LinkPerch) bool {
	if len(posts) == 0 || len(posts) > proto.LinkMaxPosts {
		return false
	}
	var c core.Vec3
	for _, lp := range posts {
		pp := core.V(lp.X, lp.Y, lp.Z)
		if !inWorld(pp) || !finite(lp.Cover) {
			return false
		}
		c = c.Add(pp)
	}
	c = c.Scale(1 / float32(len(posts)))
	for _, lp := range posts {
		if core.V(lp.X, lp.Y, lp.Z).Dist(c) > proto.LinkPostSpread {
			return false
		}
	}
	return true
}

// reconcileCircuits drops holders who are no longer connected.
func (s *Server) reconcileCircuits(list []*player) {
	if len(s.w.circuits) == 0 {
		return
	}
	on := make(map[uint32]bool, len(list))
	for _, p := range list {
		on[p.id] = true
	}
	for key, c := range s.w.circuits {
		for id := range c.holders {
			if !on[id] {
				delete(c.holders, id)
			}
		}
		s.releaseIfFree(key, c)
	}
}

func (s *Server) releaseIfFree(key uint64, c *srvCircuit) {
	if len(c.holders) > 0 {
		return
	}
	s.sim.ReleaseCircuit(c.id)
	delete(s.w.circuits, key)
	s.logf("circuit %s (bird %d) released", c.key, c.id)
}

// ---------------------------------------------------------------------------
// Persistence

// saveWorld writes world.json (world goroutine, or after it stopped).
func (s *Server) saveWorld() error {
	ws := worldState{Version: stateVersion, SavedAt: time.Now().UTC(), Tick: s.w.tick, Clock: s.clock.State(), Lures: []savedLure{}}
	for _, l := range s.w.lures {
		ws.Lures = append(ws.Lures, savedLure{Kind: l.kind, Pos: l.pos, Radius: l.radius, Life: l.life})
	}
	return writeJSON(filepath.Join(s.dir, worldFile), ws, 0o644)
}
