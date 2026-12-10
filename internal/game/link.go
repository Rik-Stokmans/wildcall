package game

// [MP] Linked mode (docs/contract.md "Multiplayer", MP.7): the session joins a world
// server. The player's own engine keeps everything personal (terrain, perception,
// quests, progress, the save); the shared world (birds, nests, lures, the clock and
// the weather) comes over the link, through the remote proxies of remote.go.
//
//	client → engine  link {addr, name, password}   join (the password goes no further
//	                                                than this engine: it derives the MAC)
//	client → engine  unlink                         leave: back to the single-player save
//	engine → client  link LinkStatus                on every change, and after every welcome
//	engine → client  players PlayersMsg             the other players, 10 Hz
//	engine → client  playerEvent PlayerEvent        someone joined or left
//
// While linked: the clock never pauses for screens, there is no resting, debug
// commands are off, and a friend's flush (EcoEvent.By != 0) is not the player's.
// The linked adventure is its own save, <save dir>/servers/<serverId>/<nameKey>/.

import (
	"encoding/json"
	"sort"
	"sync/atomic"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/eco"
	"github.com/Rik-Stokmans/wildcall/internal/linkauth"
	"github.com/Rik-Stokmans/wildcall/internal/linkclient"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/save"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

// Linked-mode lines and timings.
const (
	linkNoRest    = "The world keeps time with your friends: no resting while you play together."
	linkNoDebug   = "Debug commands are off while you play with friends."
	linkHold      = 5.0 // s the world holds what it last knew after the link drops; then the forest goes quiet
	linkKeepAlive = 0.9 // s between absent obs while nobody steps the world (title, no client)
	linkSeedWait  = 3.0 // s the seed flow waits for the server's answer
	linkPlayersGo = 1.0 // s without a players message before the client is told nobody is about
	// linkLureBit marks the client's lure ids of other players' lures (1<<30 | server id).
	linkLureBit = 1 << 30
	// byWorld is the By of a flush nobody caused (a raptor's pass): not the player's.
	byWorld = ^uint32(0)
)

// linkClient is what the session needs of a link (a *linkclient.Client).
type linkClient interface {
	linkSender
	Poll(dst []linkclient.Event) []linkclient.Event
	Close(reason string)
}

// linkState is the session's multiplayer state (Session.mp).
type linkState struct {
	client linkClient
	addr   string // normalised host:port
	name   string // the player's name as typed, cleaned
	status proto.LinkStatus
	acc    *proto.LinkAccepted // the last accepted
	advKey string
	names  map[uint32]string // the other players connected

	on      bool // a linked adventure is installed
	remote  *remoteWorld
	clock   *remoteClock
	spStore *save.Store                // the single-player save, to return to
	store   atomic.Pointer[save.Store] // the linked save (photos are served from it: any goroutine)
	enter   bool                       // a fresh welcome is due once "linked" has been told

	lost, keepAcc float64
	quiet         bool
	playersShown  bool
	playersAge    float64
	others        map[uint32]proto.LureMsg // other players' lures the client was told about (client ids)
	seed          *seedWait
	evBuf         []linkclient.Event

	// start opens a link (tests replace it).
	start func(linkclient.Options) linkClient
}

// seedWait is a seed scatter waiting for the server's seedInfo.
type seedWait struct {
	item     string
	pos      core.Vec3
	left     float32
	answered bool
}

// linked reports whether the adventure being played is a linked one.
func (s *Session) linked() bool { return s.mp.on }

// LinkStatus is the link's state (tests and tools).
func (s *Session) LinkStatus() proto.LinkStatus {
	if s.mp.status.State == "" {
		return proto.LinkStatus{State: proto.LinkOff}
	}
	return s.mp.status
}

// photoStore is the store photos are served from (Runner.PhotoPath; any goroutine).
func (s *Session) photoStore() *save.Store {
	if st := s.mp.store.Load(); st != nil {
		return st
	}
	return s.cfg.Store
}

// ---------------------------------------------------------------------------
// Joining and leaving

// msgLink handles the client's join request.
func (s *Session) msgLink(d []byte) {
	var m proto.LinkRequest
	if err := decode(d, &m); err != nil {
		s.fail("That could not be read.")
		return
	}
	if s.mp.on {
		s.fail("Leave the server first.")
		return
	}
	s.stopLink("rejoin")
	addr, err := proto.LinkAddr(m.Addr)
	if err != nil {
		s.setLinkStatus(proto.LinkStatus{State: proto.LinkFailed, Text: err.Error()})
		return
	}
	name, ok := proto.LinkCleanName(m.Name)
	if !ok {
		s.setLinkStatus(proto.LinkStatus{State: proto.LinkRefusedState, Addr: addr, Reason: proto.RefuseName, Text: proto.LinkRefusalText[proto.RefuseName]})
		return
	}
	if err := linkauth.CheckPassword(m.Password); err != nil {
		s.setLinkStatus(proto.LinkStatus{State: proto.LinkRefusedState, Addr: addr, Name: name, Reason: proto.RefusePassword,
			Text: "The password is 4 to 128 characters long."})
		return
	}
	s.mp.addr, s.mp.name = addr, name
	root := s.cfg.Store.Dir()
	start := s.mp.start
	if start == nil {
		start = func(o linkclient.Options) linkClient { return linkclient.Start(o) }
	}
	s.logf("link: joining %s as %q", addr, name)
	s.mp.client = start(linkclient.Options{
		Addr: addr, Name: name, Password: m.Password, Build: proto.BuildInfo(), Logf: s.cfg.Logf,
		// The adventure key of this player's adventure on that server, if one exists
		// (read on the link's goroutine; the adventure is not open yet).
		AdventureKey: func(serverID string) string {
			if dir, err := save.LinkedDir(root, serverID, name); err == nil {
				if l := save.ReadLink(dir); l != nil && proto.LinkValidAdventureKey(l.AdventureKey) {
					return l.AdventureKey
				}
			}
			return save.NewAdventureKey()
		},
	})
}

// msgUnlink leaves the server.
func (s *Session) msgUnlink([]byte) { s.leaveLink("unlink", true) }

// stopLink closes a link that has no adventure installed (connecting, refused,
// failed).
func (s *Session) stopLink(reason string) {
	if s.mp.client != nil && !s.mp.on {
		s.mp.client.Close(reason)
		s.mp.client = nil
	}
}

// leaveLink says bye, saves the linked adventure and returns to the single-player
// one. With welcome, a fresh welcome follows (when a client is greeted).
func (s *Session) leaveLink(reason string, welcome bool) {
	if s.mp.client != nil {
		s.mp.client.Close(reason)
		s.mp.client = nil
	}
	was := s.mp.on
	if was {
		s.endSeedWait()
		if err := s.Save(); err != nil {
			s.logf("save: %v", err)
		}
		s.cfg.Store = s.mp.spStore
		s.mp.store.Store(nil)
	}
	start := s.mp.start
	s.mp = linkState{start: start}
	s.mp.status = proto.LinkStatus{State: proto.LinkOff}
	if was {
		f, st, _, err := s.cfg.Store.Load()
		if st == save.Loaded {
			s.adopt(f)
			s.hasSave = !f.Unstarted
		} else {
			if err != nil {
				s.logf("save: %v; starting a new adventure", err)
			}
			s.newAdventure("", s.cfg.Seed)
			if err := s.Save(); err != nil {
				s.logf("save: %v", err)
			}
		}
		s.logf("link: left the server; back to the single-player adventure")
	}
	s.sendLinkStatus()
	if was && welcome && s.out != nil && s.greeted {
		s.hello(proto.Hello{})
	}
}

// linkShutdown is the engine stopping: bye (the runner saves afterwards).
func (s *Session) linkShutdown() {
	if s.mp.client != nil {
		s.mp.client.Close("quit")
		s.mp.client = nil
	}
}

// ---------------------------------------------------------------------------
// The link's events, every tick (also while no client is attached)

// linkTick applies what the link brought since the last tick. Called first in Tick.
func (s *Session) linkTick(dt float32) {
	if s.mp.client == nil {
		return
	}
	s.mp.evBuf = s.mp.client.Poll(s.mp.evBuf[:0])
	for i := range s.mp.evBuf {
		e := &s.mp.evBuf[i]
		switch e.Kind {
		case linkclient.EvStatus:
			s.onLinkStatus(e.Status)
		case linkclient.EvAccepted:
			s.onAccepted(e.Accepted, e.AdventureKey)
		case linkclient.EvMessage:
			s.onLinkMessage(e.T, e.D)
		}
		if s.mp.client == nil {
			break
		}
	}
	clear(s.mp.evBuf)
	if !s.mp.on {
		return
	}
	r := s.mp.remote
	r.now += float64(dt)
	if s.mp.client != nil && s.mp.client.Connected() {
		s.mp.lost, s.mp.quiet = 0, false
	} else if s.mp.lost += float64(dt); s.mp.lost >= linkHold && !s.mp.quiet {
		s.mp.quiet = true
		r.clear()
	}
	if !s.Active() {
		r.dropEvents()
		if s.mp.keepAcc += float64(dt); s.mp.keepAcc >= linkKeepAlive {
			s.mp.keepAcc = 0
			r.keepAlive()
		}
	} else {
		s.mp.keepAcc = 0
	}
	r.pump()
	if s.mp.playersShown {
		if s.mp.playersAge += float64(dt); s.mp.playersAge >= linkPlayersGo {
			s.sendPlayers(nil)
		}
	}
	s.seedTick(dt)
}

func (s *Session) onLinkStatus(st proto.LinkStatus) {
	if s.mp.acc != nil {
		if st.PlayerID == 0 {
			st.PlayerID = s.mp.acc.PlayerID
		}
		if st.Name == "" || st.State == proto.LinkLinked {
			st.Name = s.mp.acc.Name
		}
	}
	if st.State == proto.LinkLinked || st.State == proto.LinkReconnecting {
		st.Players = len(s.mp.names) + 1
	}
	switch st.State {
	case proto.LinkRefusedState, proto.LinkFailed:
		// The link has given up. Without an adventure nothing changed locally; with
		// one the player keeps playing until they return to the title.
		if s.mp.client != nil {
			s.mp.client.Close("")
			s.mp.client = nil
		}
	case proto.LinkReconnecting:
		s.endSeedWait()
	}
	s.setLinkStatus(st)
	if st.State == proto.LinkLinked && s.mp.enter {
		s.mp.enter = false
		if s.out != nil && s.greeted {
			s.hello(proto.Hello{})
		}
	}
}

func (s *Session) setLinkStatus(st proto.LinkStatus) {
	s.mp.status = st
	s.sendLinkStatus()
}

func (s *Session) sendLinkStatus() {
	if s.out == nil || !s.greeted {
		return
	}
	st := s.LinkStatus()
	if st.State == proto.LinkLinked && s.mp.on {
		// the roster after a reconnect: the server's ids are per run (MP integration)
		st.Others = make([]proto.LinkPlayerInfo, 0, len(s.mp.names))
		for _, id := range sortedIDs(s.mp.names) {
			st.Others = append(st.Others, proto.LinkPlayerInfo{ID: id, Name: s.mp.names[id]})
		}
	}
	s.send(proto.SLink, st)
}

// onAccepted installs the linked adventure (the first handshake) or resumes the
// shared world after a reconnect.
func (s *Session) onAccepted(acc *proto.LinkAccepted, key string) {
	if acc == nil {
		return
	}
	if !s.mp.on {
		if !s.probeMatches(acc) {
			s.logf("link: the server's world differs from this build's (probe)")
			s.mp.client.Close("version")
			s.mp.client = nil
			s.setLinkStatus(proto.LinkStatus{State: proto.LinkRefusedState, Addr: s.mp.addr, ServerName: acc.ServerName,
				ServerID: acc.ServerID, Reason: proto.RefuseVersion,
				Text: "This server makes a different world - update both to the same version."})
			return
		}
		if err := s.enterLinked(acc, key); err != nil {
			s.logf("link: %v", err)
			s.mp.client.Close("save")
			s.mp.client = nil
			s.setLinkStatus(proto.LinkStatus{State: proto.LinkFailed, Addr: s.mp.addr, ServerName: acc.ServerName,
				Text: "Your adventure on this server could not be opened: " + err.Error()})
		}
		return
	}
	if acc.Seed != s.seed {
		s.logf("link: the server now runs another world (seed %d, was %d)", acc.Seed, s.seed)
		s.mp.client.Close("version")
		s.mp.client = nil
		s.setLinkStatus(proto.LinkStatus{State: proto.LinkRefusedState, Addr: s.mp.addr, ServerName: acc.ServerName,
			Reason: proto.RefuseVersion, Text: "The server now runs a different world. Return to the title."})
		return
	}
	s.logf("link: back on %s as player %d", acc.ServerName, acc.PlayerID)
	s.mp.acc = acc
	s.setNames(acc.Players)
	s.mp.remote.accepted(acc.PlayerID)
	s.mp.clock.snap(acc.Env)
	// The server may have restarted: the quest singer is asked for again (syncSinger
	// holds him from the next tick; same key, same bird).
	s.singer.id = 0
	s.mp.lost, s.mp.quiet = 0, false
}

// probeMatches compares the server's terrain heights with this build's world.
func (s *Session) probeMatches(acc *proto.LinkAccepted) bool {
	if len(acc.Probe) != len(proto.LinkProbePoints) {
		return false
	}
	w := s.worldFor(acc.Seed)
	for i, pt := range proto.LinkProbePoints {
		d := w.HeightAt(pt[0], pt[1]) - acc.Probe[i]
		if d > proto.LinkProbeTol || d < -proto.LinkProbeTol || d != d {
			return false
		}
	}
	return true
}

func (s *Session) worldFor(seed int64) *world.World {
	if s.world != nil && s.seed == seed {
		return s.world
	}
	if s.cfg.Worlds != nil {
		return s.cfg.Worlds(seed)
	}
	return world.New(seed)
}

func (s *Session) setNames(list []proto.LinkPlayerInfo) {
	s.mp.names = map[uint32]string{}
	for _, p := range list {
		s.mp.names[p.ID] = p.Name
	}
}

// enterLinked saves the single-player adventure and opens (or begins) the player's
// adventure on this server, played on the remote proxies.
func (s *Session) enterLinked(acc *proto.LinkAccepted, key string) error {
	dir, err := save.LinkedDir(s.cfg.Store.Dir(), acc.ServerID, s.mp.name)
	if err != nil {
		return err
	}
	st, err := save.Open(dir)
	if err != nil {
		return err
	}
	if err := s.Save(); err != nil {
		s.logf("save: %v", err)
	}
	s.mp.spStore = s.cfg.Store
	s.cfg.Store = st
	s.mp.store.Store(st)
	s.mp.acc, s.mp.advKey = acc, key
	s.setNames(acc.Players)
	s.mp.remote = newRemoteWorld(s.mp.client, acc.PlayerID)
	s.mp.remote.pose = s.linkPose
	s.mp.clock = newRemoteClock(acc.Seed, acc.Env)
	s.mp.others = map[uint32]proto.LureMsg{}
	s.mp.on, s.mp.enter = true, true
	f, status, aside, lerr := st.Load()
	if status == save.Loaded && f.Seed == acc.Seed {
		s.logf("link: opened your adventure on %s (%s)", acc.ServerName, dir)
		s.adopt(f)
		s.hasSave = !f.Unstarted
	} else {
		if lerr != nil {
			s.logf("save: %v; a new adventure on this server", lerr)
		}
		if aside != "" {
			s.logf("save: the unusable linked save was kept as %s", aside)
		}
		s.logf("link: a new adventure on %s (%s)", acc.ServerName, dir)
		s.newAdventure(s.mp.name, "")
		if err := s.Save(); err != nil {
			s.logf("save: %v", err)
		}
	}
	return nil
}

// linkSeedOr is the server's world seed for a linked adventure, sd and text
// otherwise (the newAdventure hook).
func (s *Session) linkSeedOr(sd int64, text string) (int64, string) {
	if s.mp.on && s.mp.acc != nil {
		return s.mp.acc.Seed, s.mp.acc.SeedText
	}
	return sd, text
}

// linkClockOr is the server's clock for a linked adventure, c otherwise.
func (s *Session) linkClockOr(c WorldClock) WorldClock {
	if s.mp.on && s.mp.clock != nil {
		return s.mp.clock
	}
	return c
}

// ecoFor is the ecosystem of an adventure: the remote proxy when linked.
func (s *Session) ecoFor(sd int64) EcoWorld {
	if s.mp.on && s.mp.remote != nil {
		return s.mp.remote
	}
	return eco.New(s.world, s.species, sd)
}

// linkSave is the save's Link (nil for the single-player adventure).
func (s *Session) linkSave() *save.Link {
	if !s.mp.on || s.mp.acc == nil {
		return nil
	}
	return &save.Link{ServerID: s.mp.acc.ServerID, ServerName: s.mp.acc.ServerName, Addr: s.mp.addr, Name: s.mp.name, AdventureKey: s.mp.advKey}
}

// linkedInfo is Welcome.Linked.
func (s *Session) linkedInfo() *proto.LinkedInfo {
	if !s.mp.on || s.mp.acc == nil {
		return nil
	}
	acc := s.mp.acc
	info := &proto.LinkedInfo{Addr: s.mp.addr, ServerName: acc.ServerName, ServerID: acc.ServerID, PlayerID: acc.PlayerID,
		Name: acc.Name, Players: []proto.LinkPlayerInfo{}, InterestRadius: acc.InterestRadius}
	for _, id := range sortedIDs(s.mp.names) {
		info.Players = append(info.Players, proto.LinkPlayerInfo{ID: id, Name: s.mp.names[id]})
	}
	return info
}

// linkAfterWelcome follows every welcome: the link's state, and while linked the
// other players' lures.
func (s *Session) linkAfterWelcome() {
	s.sendLinkStatus()
	if !s.mp.on {
		return
	}
	for _, id := range sortedIDs(s.mp.others) {
		s.send(proto.SLure, s.mp.others[id])
	}
}

// linkPose adds what other players need to draw this one.
func (s *Session) linkPose(o *proto.LinkObs) {
	o.FY = s.feet.Y
	o.Yaw, o.Pitch = s.pose.Yaw, s.pose.Pitch
	o.Tool, o.Raised = s.pose.Tool, s.pose.Raised
	switch o.Tool {
	case "binoculars", "camera", "recorder":
	default:
		o.Tool, o.Raised = "none", false
	}
}

// ---------------------------------------------------------------------------
// Server messages

func (s *Session) onLinkMessage(t string, d json.RawMessage) {
	if !s.mp.on {
		return
	}
	r := s.mp.remote
	switch t {
	case proto.LEnv:
		var m proto.EnvMsg
		if json.Unmarshal(d, &m) == nil {
			s.mp.clock.snap(m)
		}
	case proto.LPlayers:
		var m proto.LinkPlayers
		if json.Unmarshal(d, &m) == nil {
			s.sendPlayers(m.List)
		}
	case proto.LJoined:
		var m proto.LinkPlayerInfo
		if json.Unmarshal(d, &m) != nil || m.ID == 0 {
			return
		}
		if s.mp.names == nil {
			s.mp.names = map[uint32]string{}
		}
		s.mp.names[m.ID] = m.Name
		s.logf("link: %s joined", m.Name)
		if s.greeted {
			s.send(proto.SPlayerEvent, proto.PlayerEvent{Kind: "joined", ID: m.ID, Name: m.Name})
		}
		s.refreshLinkCount()
	case proto.LLeft:
		var m proto.LinkLeft
		if json.Unmarshal(d, &m) != nil {
			return
		}
		delete(s.mp.names, m.ID)
		s.logf("link: %s left (%s)", m.Name, m.Reason)
		if s.greeted {
			s.send(proto.SPlayerEvent, proto.PlayerEvent{Kind: "left", ID: m.ID, Name: m.Name, Reason: m.Reason})
		}
		if len(s.mp.names) == 0 && s.mp.playersShown {
			s.sendPlayers(nil)
		}
		s.refreshLinkCount()
	case proto.LNotice:
		var m proto.LinkNotice
		if json.Unmarshal(d, &m) == nil && m.Kind == proto.NoticeInfo && m.Text != "" {
			s.toast("info", s.mp.acc.ServerName, trim(m.Text, 200), 0, "info")
		}
	case proto.LLures:
		r.apply(t, d)
		s.syncOtherLures()
	default:
		r.apply(t, d)
	}
}

func (s *Session) refreshLinkCount() {
	if s.mp.status.State == proto.LinkLinked {
		st := s.mp.status
		st.Players = len(s.mp.names) + 1
		s.setLinkStatus(st)
	}
}

// sendPlayers forwards the other players (with names) to the client.
func (s *Session) sendPlayers(list []proto.LinkPlayer) {
	s.mp.playersAge = 0
	s.mp.playersShown = len(list) > 0
	if !s.greeted {
		return
	}
	m := proto.PlayersMsg{You: s.mp.acc.PlayerID, List: make([]proto.LinkPlayer, 0, len(list))}
	for _, p := range list {
		if p.ID == m.You {
			continue
		}
		p.Name = s.mp.names[p.ID]
		m.List = append(m.List, p)
	}
	s.send(proto.SPlayers, m)
}

// syncOtherLures tells the client about the lures other players put down (and the
// ones that are gone). The session's own lures (its seed, the hide's tray, the
// garden feeder) it draws itself.
func (s *Session) syncOtherLures() {
	r := s.mp.remote
	seen := map[uint32]bool{}
	for _, l := range r.lures {
		if r.ownFeeder(l) || r.ownSeed(l) {
			continue
		}
		id := linkLureBit | l.ID
		seen[id] = true
		if _, ok := s.mp.others[id]; ok {
			continue
		}
		m := proto.LureMsg{ID: id, Pos: l.Pos, Kind: l.Kind, Active: true, Radius: l.Radius, Life: l.Life}
		s.mp.others[id] = m
		s.send(proto.SLure, m)
	}
	for _, id := range sortedIDs(s.mp.others) {
		if !seen[id] {
			m := s.mp.others[id]
			m.Active, m.Life = false, 0
			delete(s.mp.others, id)
			s.send(proto.SLure, m)
		}
	}
}

// ---------------------------------------------------------------------------
// Seed: ask first (seed.go)

// linkSeedWait is the seed flow's hook: while linked, the server is asked what seed
// would bring before a bag is used. It returns true when the flow must stop here
// (the question went out, or cannot); when the answer is in it sets pos to where
// the question was asked and returns false (SeedOutlook then gives the answer).
func (s *Session) linkSeedWait(item string, pos *core.Vec3) bool {
	if !s.mp.on {
		return false
	}
	r := s.mp.remote
	if w := s.mp.seed; w != nil {
		if w.answered && w.item == item {
			*pos = w.pos
			s.mp.seed = nil
			return false
		}
		return true // a question is out already
	}
	if s.mp.client == nil || !s.mp.client.Connected() {
		s.toast("item", "The forest did not answer", "The link to the server is down - try again in a moment. You kept your seed.", 0, "seed")
		return true
	}
	if r.liveSeed() >= proto.LinkMaxLuresEach {
		s.toast("item", "Enough seed down", "You have seed down in six places already: let the birds finish some first. You kept your seed.", 0, "seed")
		return true
	}
	r.req++
	r.seedReq, r.seedAnswer = r.req, nil
	if !r.link.Send(proto.LSeedAsk, proto.LinkSeedAsk{Req: r.req, Pos: *pos, Radius: seedRadius}) {
		r.seedReq = 0
		s.toast("item", "The forest did not answer", "Try again in a moment. You kept your seed.", 0, "seed")
		return true
	}
	s.mp.seed = &seedWait{item: item, pos: *pos, left: linkSeedWait}
	return true
}

// seedTick finishes a seed scatter once the answer is in, or gives up after
// linkSeedWait seconds (the bag is kept).
func (s *Session) seedTick(dt float32) {
	w := s.mp.seed
	if w == nil {
		return
	}
	r := s.mp.remote
	if r.seedAnswer != nil {
		w.answered = true
		r.seedReq = 0
		s.scatterSeed(w.item)
		s.mp.seed = nil
		r.seedAnswer = nil
		return
	}
	if w.left -= dt; w.left <= 0 {
		s.endSeedWait()
		s.toast("item", "The forest did not answer", "The forest did not answer - try again. You kept your seed.", 0, "seed")
	}
}

func (s *Session) endSeedWait() {
	s.mp.seed = nil
	if r := s.mp.remote; r != nil {
		r.seedReq, r.seedAnswer = 0, nil
	}
}

// sortedIDs returns a map's keys in order.
func sortedIDs[V any](m map[uint32]V) []uint32 {
	ids := make([]uint32, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}
