// Package linktest is a small world server for tests of the linked engine: it speaks
// the link protocol of internal/proto/link.go (handshake with linkauth, then the
// per-tick events, birds, players, env, nests and lures, and the answers to lure,
// seedAsk and circuit) over a real WebSocket on a loopback httptest server, and runs
// a real shared ecosystem (eco.Sim.StepShared) and clock.
//
// It is NOT the world server (internal/worldserver, part B): no rate limits, no
// state dir, no back-off on wrong passwords. It exists so the linked engine can be
// tested on its own, and it can run in lock-step: with Options.Manual the world
// moves only when the test calls Tick, so a test can drive a session tick by tick
// at full speed (Tick, then WaitSent / the client's received count).
package linktest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/eco"
	"github.com/Rik-Stokmans/wildcall/internal/env"
	"github.com/Rik-Stokmans/wildcall/internal/linkauth"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

// Options configure a test server.
type Options struct {
	Seed       int64
	SeedText   string
	World      *world.World // nil = world.New(Seed)
	Species    []core.Species
	Password   string
	Name       string // server name ("Test valley")
	ServerID   string // 16 hex ("" = 0123456789abcdef)
	Hour       float32
	Day        int
	DayLen     float32
	Manual     bool // lock-step: the world moves only on Tick
	MaxPlayers int
	// Iter is the PBKDF2 iteration count (default linkauth.MinIter, the fastest a
	// client accepts).
	Iter int
}

// Player is a connected player as the server sees it.
type Player struct {
	ID    uint32
	Name  string
	Key   string
	obs   proto.LinkObs
	nobs  atomic.Uint64
	sent  atomic.Uint64
	ws    *websocket.Conn
	out   chan []byte
	stop  chan struct{}
	once  sync.Once
	cache map[uint32]proto.LinkBird
	far   map[uint32]bool
	key   bool // the next birds message is a key frame
	holds map[string]bool
	lureN int
}

func (p *Player) end() { p.once.Do(func() { close(p.stop); _ = p.ws.Close() }) }

// Obs returns how many obs the server has received from the player.
func (p *Player) Obs() uint64 { return p.nobs.Load() }

// Sent returns how many messages the server has queued for the player.
func (p *Player) Sent() uint64 { return p.sent.Load() }

// Last returns the player's last obs.
func (p *Player) Last(s *Server) proto.LinkObs {
	s.mu.Lock()
	defer s.mu.Unlock()
	return p.obs
}

type srvLure struct {
	proto.LinkLureState
	ttl float32
}

type srvCircuit struct {
	id      uint32
	holders map[uint32]bool
}

// Server is a running test server.
type Server struct {
	opt   Options
	http  *httptest.Server
	world *world.World
	ver   linkauth.Verifier

	mu       sync.Mutex
	sim      *eco.Sim
	clock    *env.Clock
	tick     uint32
	players  map[uint32]*Player
	byKey    map[string]uint32
	nextID   uint32
	lures    []srvLure
	lureID   uint32
	circuits map[string]*srvCircuit
	refuse   string // refuse every hello with this reason ("" = accept)
	seedAsks atomic.Int64
	lureReqs []proto.LinkLure
	circReqs []proto.LinkCircuit
	stopTick chan struct{}
	closed   bool
}

// New starts a server on a loopback port.
func New(opt Options) *Server {
	if opt.ServerID == "" {
		opt.ServerID = "0123456789abcdef"
	}
	if opt.Name == "" {
		opt.Name = "Test valley"
	}
	if opt.Iter == 0 {
		opt.Iter = linkauth.MinIter
	}
	if opt.MaxPlayers == 0 {
		opt.MaxPlayers = proto.LinkDefaultPlayers
	}
	if opt.SeedText == "" {
		opt.SeedText = strconv.FormatInt(opt.Seed, 10)
	}
	w := opt.World
	if w == nil {
		w = world.New(opt.Seed)
	}
	s := &Server{opt: opt, world: w, players: map[uint32]*Player{}, byKey: map[string]uint32{},
		circuits: map[string]*srvCircuit{}, stopTick: make(chan struct{})}
	s.SetPassword(opt.Password)
	s.sim = eco.New(w, opt.Species, opt.Seed)
	s.clock = env.New(opt.Seed, opt.DayLen)
	if opt.Hour > 0 || opt.Day > 0 {
		day := opt.Day
		if day < 1 {
			day = 1
		}
		s.clock.Set(opt.Hour, day)
	}
	s.sim.Step(0.001, s.clock.Env(), core.Observer{})
	s.http = httptest.NewServer(http.HandlerFunc(s.handle))
	if !opt.Manual {
		go s.loop()
	}
	return s
}

// SetPassword changes the password (new salt): later handshakes need the new one.
func (s *Server) SetPassword(pw string) {
	salt, _ := linkauth.NewSalt()
	p := linkauth.Params{Alg: linkauth.AlgPBKDF2SHA256, Iter: s.opt.Iter, Len: linkauth.KeyLen}
	key, err := linkauth.Derive(pw, salt, p)
	if err != nil {
		panic(err)
	}
	s.mu.Lock()
	s.ver = linkauth.Verifier{KDF: p, Salt: salt, Key: key}
	s.mu.Unlock()
}

// Addr is the server's host:port.
func (s *Server) Addr() string { return strings.TrimPrefix(s.http.URL, "http://") }

// Sim is the shared ecosystem (lock it with Lock while the server runs on its own).
func (s *Server) Sim() *eco.Sim { return s.sim }

// Lock / Unlock guard the world when a test reads it directly.
func (s *Server) Lock()   { s.mu.Lock() }
func (s *Server) Unlock() { s.mu.Unlock() }

// Refuse makes every later hello be refused with this reason ("" = accept again).
func (s *Server) Refuse(reason string) {
	s.mu.Lock()
	s.refuse = reason
	s.mu.Unlock()
}

// Players returns the connected players, by id.
func (s *Server) Players() []*Player {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Player, 0, len(s.players))
	for _, p := range s.players {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Player returns a connected player.
func (s *Server) Player(id uint32) *Player {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.players[id]
}

// SeedAsks counts the seedAsk messages received.
func (s *Server) SeedAsks() int { return int(s.seedAsks.Load()) }

// LureRequests returns every lure message received.
func (s *Server) LureRequests() []proto.LinkLure {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]proto.LinkLure(nil), s.lureReqs...)
}

// CircuitRequests returns every circuit message received.
func (s *Server) CircuitRequests() []proto.LinkCircuit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]proto.LinkCircuit(nil), s.circReqs...)
}

// CircuitID is the bird id of a held circuit (0 = none).
func (s *Server) CircuitID(key uint64) uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c := s.circuits[strconv.FormatUint(key, 10)]; c != nil {
		return c.id
	}
	return 0
}

// Notice sends a notice to a player and, unless it is "info", drops the connection.
func (s *Server) Notice(id uint32, n proto.LinkNotice) {
	s.mu.Lock()
	p := s.players[id]
	s.mu.Unlock()
	if p == nil {
		return
	}
	s.noticeThenDrop(p, n, "kicked")
}

// noticeThenDrop queues a notice and, unless it is "info", drops the connection once
// the notice has gone out.
func (s *Server) noticeThenDrop(p *Player, n proto.LinkNotice, reason string) {
	s.send(p, proto.LNotice, n)
	if n.Kind == proto.NoticeInfo {
		return
	}
	for i := 0; i < 100 && len(p.out) > 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond)
	s.drop(p, reason)
}

// DropAll closes every connection without a word (a lost link).
func (s *Server) DropAll() {
	for _, p := range s.Players() {
		s.drop(p, "lost")
	}
}

// Close stops the server.
func (s *Server) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	close(s.stopTick)
	s.DropAll()
	s.http.CloseClientConnections()
	s.http.Close()
}

func (s *Server) loop() {
	t := time.NewTicker(time.Second / core.TickHz)
	defer t.Stop()
	for {
		select {
		case <-s.stopTick:
			return
		case <-t.C:
			s.Tick()
		}
	}
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != proto.LinkPath {
		http.NotFound(w, r)
		return
	}
	up := websocket.Upgrader{EnableCompression: true, CheckOrigin: func(*http.Request) bool { return true }}
	ws, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	p := s.handshake(ws)
	if p == nil {
		_ = ws.Close()
		return
	}
	go s.writer(p)
	s.reader(p)
}

func (s *Server) send(p *Player, t string, v any) {
	data, err := proto.Encode(t, v)
	if err != nil {
		panic(err)
	}
	s.sendRaw(p, data)
}

func (s *Server) sendRaw(p *Player, data []byte) {
	select {
	case p.out <- data:
		p.sent.Add(1)
	case <-p.stop:
	}
}

func (s *Server) writer(p *Player) {
	for {
		select {
		case data := <-p.out:
			_ = p.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := p.ws.WriteMessage(websocket.TextMessage, data); err != nil {
				s.drop(p, "lost")
				return
			}
		case <-p.stop:
			return
		}
	}
}

func refuse(ws *websocket.Conn, reason string) {
	data, _ := proto.Encode(proto.LRefused, proto.LinkRefused{Reason: reason, Text: proto.LinkRefusalText[reason]})
	_ = ws.WriteMessage(websocket.TextMessage, data)
}

func readEnv(ws *websocket.Conn, want string, v any) bool {
	_, data, err := ws.ReadMessage()
	if err != nil {
		return false
	}
	var e proto.Envelope
	if json.Unmarshal(data, &e) != nil || e.T != want {
		return false
	}
	return json.Unmarshal(e.D, v) == nil
}

func (s *Server) handshake(ws *websocket.Conn) *Player {
	_ = ws.SetReadDeadline(time.Now().Add(proto.LinkHandshakeTimeout))
	var h proto.LinkHello
	if !readEnv(ws, proto.LHello, &h) {
		refuse(ws, proto.RefuseMalformed)
		return nil
	}
	s.mu.Lock()
	why, ver := s.refuse, s.ver
	s.mu.Unlock()
	if h.Protocol != proto.LinkProtocol {
		why = proto.RefuseVersion
	}
	name, ok := proto.LinkCleanName(h.Name)
	if why == "" && !ok {
		why = proto.RefuseName
	}
	if why != "" {
		refuse(ws, why)
		return nil
	}
	nonce, _ := linkauth.NewNonce()
	data, _ := proto.Encode(proto.LChallenge, proto.LinkChallenge{Protocol: proto.LinkProtocol, Nonce: nonce, Salt: ver.Salt,
		KDF: ver.KDF, ServerName: s.opt.Name, ServerID: s.opt.ServerID})
	if ws.WriteMessage(websocket.TextMessage, data) != nil {
		return nil
	}
	var a proto.LinkAuth
	if !readEnv(ws, proto.LAuth, &a) || !proto.LinkValidAdventureKey(a.AdventureKey) {
		refuse(ws, proto.RefuseMalformed)
		return nil
	}
	if !ver.Check(nonce, a.ClientNonce, a.MAC) {
		refuse(ws, proto.RefusePassword)
		return nil
	}
	s.mu.Lock()
	id, known := s.byKey[a.AdventureKey]
	if old := s.players[id]; known && old != nil {
		delete(s.players, id)
		s.mu.Unlock()
		go s.noticeThenDrop(old, proto.LinkNotice{Kind: proto.NoticeReplaced, Text: "You joined from somewhere else."}, "replaced")
		s.mu.Lock()
	}
	if len(s.players) >= s.opt.MaxPlayers {
		s.mu.Unlock()
		refuse(ws, proto.RefuseFull)
		return nil
	}
	if !known {
		s.nextID++
		id = s.nextID
		s.byKey[a.AdventureKey] = id
	}
	// Unique names.
	base, n := name, 1
	for taken := true; taken; {
		taken = false
		for _, o := range s.players {
			if strings.EqualFold(o.Name, name) {
				taken = true
				n++
				name = base + " " + strconv.Itoa(n)
				break
			}
		}
	}
	p := &Player{ID: id, Name: name, Key: a.AdventureKey, ws: ws, out: make(chan []byte, 4096), stop: make(chan struct{}),
		cache: map[uint32]proto.LinkBird{}, far: map[uint32]bool{}, key: true, holds: map[string]bool{}}
	acc := proto.LinkAccepted{PlayerID: id, Name: name, ServerID: s.opt.ServerID, ServerName: s.opt.Name, Build: proto.BuildInfo(),
		Seed: s.opt.Seed, SeedText: s.opt.SeedText, Tick: s.tick, TickHz: core.TickHz, Env: s.envMsg(),
		Players: []proto.LinkPlayerInfo{}, MaxPlayers: s.opt.MaxPlayers, InterestRadius: proto.LinkInterestR,
		Proof: linkauth.Proof(ver.Key, nonce, a.ClientNonce)}
	for _, o := range s.players {
		acc.Players = append(acc.Players, proto.LinkPlayerInfo{ID: o.ID, Name: o.Name})
	}
	for _, pt := range proto.LinkProbePoints {
		acc.Probe = append(acc.Probe, s.world.HeightAt(pt[0], pt[1]))
	}
	others := make([]*Player, 0, len(s.players))
	for _, o := range s.players {
		others = append(others, o)
	}
	s.players[id] = p
	s.mu.Unlock()
	_ = ws.SetReadDeadline(time.Time{})
	// Written before the writer starts (and not counted in Sent: the client counts
	// the messages after accepted).
	if ws.WriteMessage(websocket.TextMessage, enc(proto.LAccepted, acc)) != nil {
		s.mu.Lock()
		delete(s.players, id)
		s.mu.Unlock()
		return nil
	}
	for _, o := range others {
		s.send(o, proto.LJoined, proto.LinkPlayerInfo{ID: id, Name: name})
	}
	return p
}

func (s *Server) drop(p *Player, reason string) {
	s.mu.Lock()
	cur := s.players[p.ID] == p
	if cur {
		delete(s.players, p.ID)
		for k, c := range s.circuits {
			if c.holders[p.ID] {
				delete(c.holders, p.ID)
				if len(c.holders) == 0 {
					s.sim.ReleaseCircuit(c.id)
					delete(s.circuits, k)
				}
			}
		}
	}
	others := make([]*Player, 0, len(s.players))
	for _, o := range s.players {
		others = append(others, o)
	}
	s.mu.Unlock()
	p.end()
	if cur {
		for _, o := range others {
			s.send(o, proto.LLeft, proto.LinkLeft{ID: p.ID, Name: p.Name, Reason: reason})
		}
	}
}

func (s *Server) reader(p *Player) {
	defer s.drop(p, "lost")
	for {
		_, data, err := p.ws.ReadMessage()
		if err != nil {
			return
		}
		var e proto.Envelope
		if json.Unmarshal(data, &e) != nil {
			return
		}
		switch e.T {
		case proto.LObs:
			var o proto.LinkObs
			if json.Unmarshal(e.D, &o) == nil && o.Clamp() {
				s.mu.Lock()
				p.obs = o
				s.mu.Unlock()
			}
			p.nobs.Add(1)
		case proto.LLure:
			var l proto.LinkLure
			if json.Unmarshal(e.D, &l) != nil {
				continue
			}
			s.send(p, proto.LLureAck, s.addLure(p, l))
		case proto.LSeedAsk:
			var q proto.LinkSeedAsk
			if json.Unmarshal(e.D, &q) != nil {
				continue
			}
			s.seedAsks.Add(1)
			s.mu.Lock()
			o := s.sim.SeedOutlook(q.Pos, q.Radius)
			s.mu.Unlock()
			info := proto.LinkSeedInfo{Req: q.Req, Dark: o.Dark, Birds: o.Birds, Species: []int{}}
			for _, sp := range o.Species {
				info.Species = append(info.Species, int(sp))
			}
			s.send(p, proto.LSeedInfo, info)
		case proto.LCircuit:
			var c proto.LinkCircuit
			if json.Unmarshal(e.D, &c) != nil {
				continue
			}
			s.send(p, proto.LCircuitID, s.circuit(p, c))
		case proto.LBye:
			s.drop(p, "left")
			return
		}
	}
}

func (s *Server) addLure(p *Player, l proto.LinkLure) proto.LinkLureAck {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lureReqs = append(s.lureReqs, l)
	if l.Kind == "feeder" {
		for _, x := range s.lures {
			if x.Kind == "feeder" && x.Pos.Dist(l.Pos) <= proto.LinkFeederSame {
				return proto.LinkLureAck{Req: l.Req, ID: x.ID, OK: true}
			}
		}
		l.TTL = 1e9
	} else if l.Kind != "seed" {
		return proto.LinkLureAck{Req: l.Req, Reason: "bad"}
	}
	s.lureID++
	s.sim.AddLure(core.Lure{Pos: l.Pos, Radius: l.Radius, TTL: l.TTL, Kind: l.Kind, Owner: p.ID})
	st := proto.LinkLureState{ID: s.lureID, Owner: p.ID, Kind: l.Kind, Pos: l.Pos, Radius: l.Radius}
	s.lures = append(s.lures, srvLure{LinkLureState: st, ttl: l.TTL})
	return proto.LinkLureAck{Req: l.Req, ID: s.lureID, OK: true}
}

func (s *Server) circuit(p *Player, c proto.LinkCircuit) proto.LinkCircuitID {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.circReqs = append(s.circReqs, c)
	cur := s.circuits[c.Key]
	if !c.Want {
		if cur != nil {
			delete(cur.holders, p.ID)
			if len(cur.holders) == 0 {
				s.sim.ReleaseCircuit(cur.id)
				delete(s.circuits, c.Key)
			}
		}
		return proto.LinkCircuitID{Key: c.Key}
	}
	if cur == nil {
		key, err := strconv.ParseUint(c.Key, 10, 64)
		if err != nil {
			return proto.LinkCircuitID{Key: c.Key}
		}
		posts := make([]core.Perch, len(c.Posts))
		for i, pp := range c.Posts {
			posts[i] = pp.Perch()
		}
		id := s.sim.AddCircuit(eco.Circuit{Species: c.Species, Key: key, Posts: posts})
		if id == 0 {
			return proto.LinkCircuitID{Key: c.Key}
		}
		cur = &srvCircuit{id: id, holders: map[uint32]bool{}}
		s.circuits[c.Key] = cur
	}
	cur.holders[p.ID] = true
	return proto.LinkCircuitID{Key: c.Key, ID: cur.id}
}

func (s *Server) envMsg() proto.EnvMsg {
	e := s.clock.Env()
	return proto.EnvMsg{Env: e, Phase: env.LightPhase(e).String(), Forecast: s.clock.Forecast(), DayLen: s.clock.DayLen(),
		WeatherWord: env.SkyWord(e)}
}

// Tick runs one server tick (10 Hz): clock, shared ecosystem, and every player's
// messages for the tick.
func (s *Server) Tick() {
	s.mu.Lock()
	const dt = 1.0 / core.TickHz
	s.tick++
	s.clock.Advance(dt)
	e := s.clock.Env()
	var obs []core.Observer
	ids := make([]uint32, 0, len(s.players))
	for id := range s.players {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if o := s.players[id].obs; o.Present {
			obs = append(obs, o.Observer(id))
		}
	}
	evs := s.sim.StepShared(dt, e, obs)
	// Lures run down; eaten seed goes.
	keep := s.lures[:0]
	for _, l := range s.lures {
		if l.Kind == "seed" {
			l.ttl -= dt
			if l.ttl <= 0 || !s.sim.SeedLeft(l.Pos) {
				continue
			}
			l.Life = l.ttl
		}
		keep = append(keep, l)
	}
	s.lures = keep
	type out struct {
		p    *Player
		msgs [][]byte
	}
	var outs []out
	for _, id := range ids {
		p := s.players[id]
		outs = append(outs, out{p: p, msgs: s.frame(p, evs, e)})
	}
	s.mu.Unlock()
	for _, o := range outs {
		for _, m := range o.msgs {
			s.sendRaw(o.p, m)
		}
	}
}

func enc(t string, v any) []byte {
	b, err := proto.Encode(t, v)
	if err != nil {
		panic(err)
	}
	return b
}

// frame builds one player's messages for this tick (under s.mu).
func (s *Server) frame(p *Player, evs []core.EcoEvent, e core.Env) [][]byte {
	var msgs [][]byte
	eye := core.V(p.obs.X, p.obs.Y, p.obs.Z)
	// Events.
	le := proto.LinkEvents{Tick: s.tick}
	for _, ev := range evs {
		r := proto.LinkEventRange(ev.Kind)
		if r == 0 || ev.Pos.Dist(eye) > r {
			continue
		}
		b, _ := s.sim.Get(ev.Bird)
		le.Ev = append(le.Ev, proto.LinkEventOf(ev, b.Flags))
	}
	le.Settled = append(le.Settled, s.sim.SettledFor(p.ID)...)
	if len(le.Ev) > 0 || len(le.Settled) > 0 {
		msgs = append(msgs, enc(proto.LEvents, le))
	}
	// Birds: key frames every LinkKeyEvery ticks, deltas between.
	near := s.sim.Near(eye, proto.LinkInterestR+200, nil)
	m := proto.LinkBirds{Tick: s.tick, Key: p.key || s.tick%proto.LinkKeyEvery == 0, B: []proto.LinkBird{}}
	p.key = false
	seen := map[uint32]bool{}
	for _, b := range near {
		if b.Pos.DistXZ(eye) > proto.LinkInterestR {
			continue
		}
		seen[b.ID] = true
		lb := proto.LinkBird{BirdState: b, Mixed: s.sim.MixedFlock(b.ID)}
		old, had := p.cache[b.ID]
		farRow := b.Pos.DistXZ(eye) > proto.LinkNearR
		switch {
		case m.Key:
		case !had:
		case old.Same(lb):
			continue
		case farRow && s.tick%proto.LinkFarEvery != 0:
			continue
		}
		p.cache[b.ID] = lb
		m.B = append(m.B, lb)
	}
	for id := range p.cache {
		if !seen[id] {
			delete(p.cache, id)
			if !m.Key {
				m.Gone = append(m.Gone, id)
			}
		}
	}
	msgs = append(msgs, proto.AppendLinkBirdsFrame(nil, &m))
	// Players.
	pl := proto.LinkPlayers{Tick: s.tick, List: []proto.LinkPlayer{}}
	for _, o := range s.players {
		if o == p || !o.obs.Present {
			continue
		}
		pl.List = append(pl.List, proto.LinkPlayer{ID: o.ID, X: o.obs.X, Y: o.obs.FY, Z: o.obs.Z, Yaw: o.obs.Yaw, Pitch: o.obs.Pitch,
			Speed: o.obs.Speed, Stance: o.obs.Stance(), Move: o.obs.Move, Tool: o.obs.Tool, Raised: o.obs.Raised})
	}
	if len(pl.List) > 0 {
		sort.Slice(pl.List, func(i, j int) bool { return pl.List[i].ID < pl.List[j].ID })
		msgs = append(msgs, enc(proto.LPlayers, pl))
	}
	if s.tick%10 == 0 {
		msgs = append(msgs, enc(proto.LEnv, s.envMsg()))
		// Nests with their adults.
		ns := proto.LinkNests{List: []proto.LinkNest{}}
		for _, n := range s.sim.Nests(eye, proto.LinkNestR, nil) {
			var adults []uint32
			alarm := false
			for id := range p.cache {
				if nn, ok := s.sim.NestOf(id); ok && nn.ID == n.ID {
					adults = append(adults, id)
					alarm = alarm || s.sim.NestAlarm(id)
				}
			}
			sort.Slice(adults, func(i, j int) bool { return adults[i] < adults[j] })
			ns.List = append(ns.List, proto.LinkNestOf(n, alarm, adults))
		}
		msgs = append(msgs, enc(proto.LNests, ns))
		ls := proto.LinkLures{List: []proto.LinkLureState{}}
		for _, l := range s.lures {
			if l.Pos.DistXZ(eye) <= proto.LinkLureR {
				ls.List = append(ls.List, l.LinkLureState)
			}
		}
		msgs = append(msgs, enc(proto.LLures, ls))
	}
	return msgs
}
