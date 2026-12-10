package game

// [MP] The linked engine against a test world server (internal/linkclient/linktest:
// the link protocol over a real loopback WebSocket, a real shared eco.Sim), run in
// lock-step so a session can be driven tick by tick at full speed.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/content"
	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/eco"
	"github.com/Rik-Stokmans/wildcall/internal/linkclient"
	"github.com/Rik-Stokmans/wildcall/internal/linkclient/linktest"
	"github.com/Rik-Stokmans/wildcall/internal/progress"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/save"
	"github.com/Rik-Stokmans/wildcall/internal/species"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

const linkPW = "wren-oak-47"

func linkServer(t *testing.T, hour float32) *linktest.Server {
	t.Helper()
	sd := world.SeedFromText(testSeedText)
	srv := linktest.New(linktest.Options{Seed: sd, SeedText: testSeedText, World: sharedWorld(sd), Species: species.All(),
		Password: linkPW, Manual: true, Hour: hour, Day: 3})
	t.Cleanup(srv.Close)
	return srv
}

// fastLinks makes the session's links reconnect quickly.
func fastLinks(s *Session) {
	s.mp.start = func(o linkclient.Options) linkClient {
		o.Backoff = []time.Duration{30 * time.Millisecond, 60 * time.Millisecond}
		return linkclient.Start(o)
	}
}

// linkUp starts a single-player harness and joins srv as name.
func linkUp(t *testing.T, srv *linktest.Server, name string, dev bool) *harness {
	t.Helper()
	h := newHarness(t, dev)
	fastLinks(h.s)
	t.Cleanup(func() { h.s.linkShutdown() })
	h.take()
	h.send(proto.CLink, proto.LinkRequest{Addr: srv.Addr(), Name: name, Password: linkPW})
	waitFor(t, 15*time.Second, func() bool {
		h.s.linkTick(0)
		return h.s.linked() && h.s.LinkStatus().State == proto.LinkLinked
	}, "linked")
	return h
}

func waitFor(t *testing.T, d time.Duration, ok func() bool, what string) {
	t.Helper()
	end := time.Now().Add(d)
	for !ok() {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (h *harness) playerID() uint32 { return h.s.mp.acc.PlayerID }

func (h *harness) linkCounts() (recv uint64) {
	c, ok := h.s.mp.client.(*linkclient.Client)
	if !ok {
		return 0
	}
	recv, _, _ = c.Counts()
	return recv
}

// lockstep runs n ticks: every session ticks (its obs reaches the server), the
// server ticks, and every session has received the server's messages before the
// next tick.
func lockstep(t *testing.T, srv *linktest.Server, n int, hs ...*harness) {
	t.Helper()
	for i := 0; i < n; i++ {
		for _, h := range hs {
			p := srv.Player(h.playerID())
			if p == nil {
				t.Fatalf("%s is not on the server", h.s.mp.name)
			}
			before := p.Obs()
			h.s.Tick(0.1)
			waitFor(t, 5*time.Second, func() bool { return p.Obs() > before }, "obs")
		}
		srv.Tick()
		for _, h := range hs {
			p := srv.Player(h.playerID())
			waitFor(t, 5*time.Second, func() bool { return h.linkCounts() >= p.Sent() }, "server messages")
		}
	}
}

func TestLinkJoinOpensASeparateAdventure(t *testing.T) {
	srv := linkServer(t, 9)
	h := newHarness(t, false)
	fastLinks(h.s)
	defer h.s.linkShutdown()
	sp := h.s.p
	sp.Credits = 777 // the single-player adventure's marker
	if err := h.s.Save(); err != nil {
		t.Fatal(err)
	}
	h.take()
	h.send(proto.CLink, proto.LinkRequest{Addr: srv.Addr(), Name: "  Sam  ", Password: linkPW})
	waitFor(t, 15*time.Second, func() bool { h.s.linkTick(0); return h.s.linked() }, "linked")
	ms := h.take()

	// link connecting → linked, then a fresh welcome with Linked, then link again.
	var states []string
	welcomeAt, linkedAfter := -1, false
	for i, m := range ms {
		switch m.T {
		case proto.SLink:
			st := decodeAs[proto.LinkStatus](t, m.D)
			states = append(states, st.State)
			if welcomeAt >= 0 && st.State == proto.LinkLinked {
				linkedAfter = true
			}
		case proto.SWelcome:
			welcomeAt = i
			w := decodeAs[proto.Welcome](t, m.D)
			if w.Linked == nil || w.Linked.ServerName != "Test valley" || w.Linked.PlayerID != 1 || w.Linked.Name != "Sam" {
				t.Fatalf("welcome.linked %+v", w.Linked)
			}
			if w.Dev {
				t.Error("debug offered while linked")
			}
			if w.Profile.Credits == 777 {
				t.Error("the linked adventure shows the single-player profile")
			}
		}
	}
	if len(states) < 2 || states[0] != proto.LinkConnecting || welcomeAt < 0 || !linkedAfter {
		t.Fatalf("states %v, welcome at %d, linked after it %v", states, welcomeAt, linkedAfter)
	}
	// A new linked adventure: the server's world and clock, the cabin, the tutorial.
	if h.s.seed != world.SeedFromText(testSeedText) || h.s.Sim() != nil || h.s.Clock() != nil {
		t.Fatalf("linked session: seed %d sim %v clock %v", h.s.seed, h.s.Sim(), h.s.Clock())
	}
	if e := h.s.clock.Env(); e.Day != 3 || e.Time < 8.9 || e.Time > 9.2 {
		t.Fatalf("linked clock %+v, want the server's day 3, 9:00", e)
	}
	if h.s.p.Name != "Sam" || h.s.p == sp {
		t.Fatalf("linked profile %q", h.s.p.Name)
	}
	dir, _ := save.LinkedDir(h.dir, "0123456789abcdef", "Sam")
	if h.s.cfg.Store.Dir() != dir {
		t.Fatalf("linked store %s, want %s", h.s.cfg.Store.Dir(), dir)
	}
	l := save.ReadLink(dir)
	if l == nil || l.ServerID != "0123456789abcdef" || l.Name != "Sam" || l.Addr != srv.Addr() || !proto.LinkValidAdventureKey(l.AdventureKey) {
		t.Fatalf("linked save's link %+v", l)
	}
	if key := srv.Players()[0].Key; key != l.AdventureKey {
		t.Fatalf("server key %q, saved %q", key, l.AdventureKey)
	}
	// The password is nowhere on disk.
	filepath.Walk(h.dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), linkPW) {
				t.Errorf("%s holds the password", p)
			}
		}
		return nil
	})

	// Play a little: progress in the linked adventure.
	h.stand(h.s.feet, 0)
	lockstep(t, srv, 20, h)
	h.s.p.Credits = 31
	h.send(proto.CUnlink, struct{}{})
	ms = h.take()
	if h.s.linked() || h.s.p.Credits != 777 || h.s.cfg.Store.Dir() != h.dir {
		t.Fatalf("after unlink: linked %v credits %d store %s", h.s.linked(), h.s.p.Credits, h.s.cfg.Store.Dir())
	}
	if _, ok := h.s.sim.(*eco.Sim); !ok {
		t.Fatal("single-player ecosystem not back")
	}
	wd, ok := lastOf(ms, proto.SWelcome)
	if !ok || decodeAs[proto.Welcome](t, wd).Linked != nil {
		t.Fatal("no single-player welcome after unlink")
	}
	if sd, ok := lastOf(ms, proto.SLink); !ok || decodeAs[proto.LinkStatus](t, sd).State != proto.LinkOff {
		t.Fatal("no link off after unlink")
	}
	waitFor(t, 5*time.Second, func() bool { return len(srv.Players()) == 0 }, "bye")

	// Join again: the same adventure (and the same key) comes back.
	h.send(proto.CLink, proto.LinkRequest{Addr: srv.Addr(), Name: "sam", Password: linkPW})
	waitFor(t, 15*time.Second, func() bool { h.s.linkTick(0); return h.s.linked() }, "linked again")
	if h.s.p.Credits != 31 || h.s.p.Name != "Sam" {
		t.Fatalf("linked adventure not resumed: credits %d name %q", h.s.p.Credits, h.s.p.Name)
	}
	if key := srv.Players()[0].Key; key != l.AdventureKey {
		t.Fatalf("a different adventure key on rejoin: %q", key)
	}
}

func TestLinkRefusalsChangeNothing(t *testing.T) {
	srv := linkServer(t, 9)
	h := newHarness(t, false)
	defer h.s.linkShutdown()
	p := h.s.p
	h.take()
	h.send(proto.CLink, proto.LinkRequest{Addr: srv.Addr(), Name: "Sam", Password: "not-the-password"})
	waitFor(t, 15*time.Second, func() bool { h.s.linkTick(0); return h.s.LinkStatus().State == proto.LinkRefusedState }, "refused")
	if st := h.s.LinkStatus(); st.Reason != proto.RefusePassword || st.Text == "" {
		t.Fatalf("refused %+v", st)
	}
	if h.s.linked() || h.s.p != p || h.s.mp.client != nil {
		t.Fatal("a refusal changed the adventure")
	}
	if _, err := os.Stat(filepath.Join(h.dir, save.ServersDir)); err == nil {
		t.Fatal("a linked save was made for a refused join")
	}
	h.send(proto.CLink, proto.LinkRequest{Addr: "bad address/x", Name: "Sam", Password: linkPW})
	if st := h.s.LinkStatus(); st.State != proto.LinkFailed || st.Text == "" {
		t.Fatalf("bad address: %+v", st)
	}
	h.send(proto.CLink, proto.LinkRequest{Addr: srv.Addr(), Name: "  ", Password: linkPW})
	if st := h.s.LinkStatus(); st.State != proto.LinkRefusedState || st.Reason != proto.RefuseName {
		t.Fatalf("empty name: %+v", st)
	}
}

func TestLinkProbeMismatchIsRefused(t *testing.T) {
	sd := world.SeedFromText(testSeedText)
	// A server that claims this seed but grows another world (another build).
	srv := linktest.New(linktest.Options{Seed: sd, World: sharedWorld(sd + 1), Species: species.All(), Password: linkPW, Manual: true})
	defer srv.Close()
	h := newHarness(t, false)
	defer h.s.linkShutdown()
	h.send(proto.CLink, proto.LinkRequest{Addr: srv.Addr(), Name: "Sam", Password: linkPW})
	waitFor(t, 15*time.Second, func() bool { h.s.linkTick(0); return h.s.LinkStatus().State == proto.LinkRefusedState }, "refused")
	if st := h.s.LinkStatus(); st.Reason != proto.RefuseVersion || !strings.Contains(st.Text, "different world") || h.s.linked() {
		t.Fatalf("probe mismatch: %+v linked %v", st, h.s.linked())
	}
}

func TestLinkedRules(t *testing.T) {
	srv := linkServer(t, 9)
	h := linkUp(t, srv, "Sam", true)
	h.stand(h.s.feet, 0)
	lockstep(t, srv, 3, h)
	h.take()
	h.send(proto.CPause, proto.PauseMsg{Paused: true, Screen: "journal"})
	if h.s.Paused() {
		t.Fatal("a screen paused the shared world")
	}
	h.send(proto.CDebug, proto.DebugMsg{Cmd: "time", Args: []string{"3"}})
	if e, bad := hasError(h.take()); !bad || e != linkNoDebug {
		t.Fatalf("debug while linked: %q %v", e, bad)
	}
	cabin, _ := h.s.world.POI("cabin")
	h.stand(cabin.Pos, 0)
	h.take()
	before := h.s.clock.Env()
	h.send(proto.CCabin, proto.CabinAction{Action: "rest", Until: 20})
	if e, bad := hasError(h.take()); !bad || e != linkNoRest {
		t.Fatalf("rest while linked: %q %v", e, bad)
	}
	if after := h.s.clock.Env(); after.Time-before.Time > 0.01 || after.Day != before.Day {
		t.Fatalf("rest moved the clock: %+v → %+v", before, after)
	}
	lockstep(t, srv, 12, h)
	for _, m := range h.take() {
		if m.T == proto.SEnv && decodeAs[proto.EnvMsg](t, m.D).Paused {
			t.Fatal("env paused while linked")
		}
	}
}

// TestLinkedTutorialHearAndObserve plays The Unseen Singer's first steps on the
// shared world: the singer is the server's circuit resident (asked for with
// circuit), heard and watched through the link's events and bird stream.
func TestLinkedTutorialHearAndObserve(t *testing.T) {
	srv := linkServer(t, 7)
	h := linkUp(t, srv, "Sam", false)
	s := h.s
	h.stand(s.feet, 0)
	lockstep(t, srv, 30, h)
	key := uint64(s.seed) ^ singerKey
	if s.singer.id == 0 || srv.CircuitID(key) != s.singer.id {
		t.Fatalf("singer id %d, server circuit %d (requests %+v)", s.singer.id, srv.CircuitID(key), srv.CircuitRequests())
	}
	_, _ = h.talkUntil("npc_mara", "mara", "accept:unseen_singer")
	if st := h.questStatus("unseen_singer"); st != "active" {
		t.Fatalf("tutorial %q", st)
	}
	if s.p.Equipped[progress.SlotAudio] == "" {
		h.send(proto.CEquip, proto.ItemAction{Item: "basic_recorder"})
	}
	lockstep(t, srv, 5, h)
	bird := s.singer.id
	b, ok := s.sim.Get(bird)
	if !ok {
		t.Fatalf("the singer %d is not in the bird stream (player at %v)", bird, s.feet)
	}
	if b.Species != s.spByID(content.TutorialSpecies).Index {
		t.Fatalf("the singer is species %d", b.Species)
	}
	w := &watcher{h: h, bird: bird, dist: 11}
	for i := 0; i < 3000 && h.questProgress("unseen_singer", "hear") == 0; i++ {
		if _, ok := w.look("none", 1, true); !ok {
			lockstep(t, srv, 1, h)
			continue
		}
		lockstep(t, srv, 1, h)
	}
	if h.questProgress("unseen_singer", "hear") == 0 {
		t.Fatal("never heard the singer over the link")
	}
	m := s.mysteryOf(content.TutorialSpecies)
	if m == nil || m.Level < proto.LevelHeard {
		t.Fatalf("no heard mystery: %+v", m)
	}
	for i := 0; i < 2400 && h.questProgress("unseen_singer", "investigate") == 0; i++ {
		if _, ok := w.look("binoculars", s.p.Stats.BinoZoom, false); !ok {
			lockstep(t, srv, 1, h)
			continue
		}
		lockstep(t, srv, 1, h)
	}
	if h.questProgress("unseen_singer", "investigate") == 0 {
		t.Fatal("never observed the singer over the link")
	}
	t.Logf("heard and observed: evidence %v", m.Evidence)
	// The quest is the player's own: nothing of it went to the server.
	if s.p.Quests["unseen_singer"].Status != content.StatusActive {
		t.Fatal("quest status changed")
	}
}

func TestTwoLinkedSessionsShareBirds(t *testing.T) {
	srv := linkServer(t, 9)
	a := linkUp(t, srv, "Sam", false)
	b := linkUp(t, srv, "Kim", false)
	cabin, _ := a.s.world.POI("cabin")
	feet := a.ground(cabin.Pos.X+12, cabin.Pos.Z+12)
	a.stand(feet, 0)
	b.stand(b.ground(feet.X+1.5, feet.Z), 0)
	a.take()
	b.take()
	lockstep(t, srv, 30, a, b)

	// The same birds: every bird either sees within 300 m of the pair, the other
	// sees too (same ids, same species).
	mid := feet
	ids := func(h *harness) map[uint32]int {
		m := map[uint32]int{}
		for _, bs := range h.s.sim.Near(mid, 300, nil) {
			m[bs.ID] = bs.Species
		}
		return m
	}
	ia, ib := ids(a), ids(b)
	if len(ia) < 5 {
		t.Fatalf("only %d birds around the cabin", len(ia))
	}
	for id, sp := range ia {
		if ib[id] != sp {
			t.Errorf("bird %d (species %d) seen by Sam but not by Kim (%d)", id, sp, ib[id])
		}
	}
	if len(ia) != len(ib) {
		t.Errorf("Sam sees %d birds, Kim %d", len(ia), len(ib))
	}
	keys := make([]uint32, 0, len(ia))
	for id := range ia {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	t.Logf("%d shared birds, e.g. %v", len(keys), keys[:min(5, len(keys))])

	// Each sees the other: players at 10 Hz with names, the joined event, the
	// welcome's list.
	var seen *proto.PlayersMsg
	for _, m := range a.take() {
		if m.T == proto.SPlayers {
			pm := decodeAs[proto.PlayersMsg](t, m.D)
			seen = &pm
		}
	}
	if seen == nil || seen.You != a.playerID() || len(seen.List) != 1 || seen.List[0].Name != "Kim" || seen.List[0].ID != b.playerID() {
		t.Fatalf("Sam's players %+v", seen)
	}
	if dx := seen.List[0].X - (feet.X + 1.5); dx*dx > 0.01 || seen.List[0].Stance != "stand" {
		t.Fatalf("Kim drawn at %+v", seen.List[0])
	}
	joined := false
	for _, m := range a.all {
		if m.T == proto.SPlayerEvent && decodeAs[proto.PlayerEvent](t, m.D).Name == "Kim" {
			joined = true
		}
	}
	if !joined {
		t.Error("no joined event for Kim")
	}
	if info := b.s.linkedInfo(); len(info.Players) != 1 || info.Players[0].Name != "Sam" {
		t.Errorf("Kim's welcome players %+v", info.Players)
	}

	// Kim leaves: Sam is told, and the players list empties.
	b.send(proto.CUnlink, struct{}{})
	waitFor(t, 5*time.Second, func() bool { return len(srv.Players()) == 1 }, "Kim's bye")
	lockstep(t, srv, 15, a)
	left, empty := false, false
	for _, m := range a.take() {
		switch m.T {
		case proto.SPlayerEvent:
			left = left || decodeAs[proto.PlayerEvent](t, m.D).Kind == "left"
		case proto.SPlayers:
			empty = len(decodeAs[proto.PlayersMsg](t, m.D).List) == 0
		}
	}
	if !left || !empty {
		t.Fatalf("after Kim left: left event %v, empty list %v", left, empty)
	}
}

func TestLinkDropHoldsReconnectsAndKeepsProgress(t *testing.T) {
	srv := linkServer(t, 9)
	h := linkUp(t, srv, "Sam", false)
	s := h.s
	cabin, _ := s.world.POI("cabin")
	h.stand(h.ground(cabin.Pos.X+10, cabin.Pos.Z+10), 0)
	lockstep(t, srv, 25, h)
	if s.sim.Count() == 0 {
		t.Fatal("no birds")
	}
	s.p.Credits = 4242
	p := s.p
	h.take()
	srv.DropAll()
	waitFor(t, 5*time.Second, func() bool { s.linkTick(0); return s.LinkStatus().State == proto.LinkReconnecting }, "reconnecting")
	st := s.LinkStatus()
	if st.Text != "Lost the connection to Test valley - reconnecting…" || st.Attempt != 1 {
		t.Fatalf("reconnecting status %+v", st)
	}
	// The world holds what it knew for a while (5 s), then goes quiet.
	srv.Refuse(proto.RefuseBusy) // keep it down meanwhile
	for i := 0; i < 30; i++ {
		s.Tick(0.1)
	}
	if s.sim.Count() == 0 {
		t.Fatal("the birds vanished at once")
	}
	for i := 0; i < 25; i++ {
		s.Tick(0.1)
	}
	if s.sim.Count() != 0 {
		t.Fatalf("%d birds still shown after the hold", s.sim.Count())
	}
	if s.p != p || s.p.Credits != 4242 || !s.linked() {
		t.Fatal("progress changed while the link was down")
	}
	srv.Refuse("")
	waitFor(t, 15*time.Second, func() bool { s.linkTick(0); return s.LinkStatus().State == proto.LinkLinked }, "linked again")
	lockstep(t, srv, 25, h)
	if s.sim.Count() == 0 || s.p != p {
		t.Fatalf("after the reconnect: %d birds, same profile %v", s.sim.Count(), s.p == p)
	}
	// The quest singer is held again (the server let him go when the link dropped).
	if key := uint64(s.seed) ^ singerKey; s.singer.id == 0 || srv.CircuitID(key) != s.singer.id {
		t.Fatalf("singer after the reconnect: session %d, server %d", s.singer.id, srv.CircuitID(key))
	}

	// The host changes the password: refused, and the player stays in the linked
	// adventure until they return to the title.
	srv.SetPassword("another-one")
	srv.DropAll()
	waitFor(t, 15*time.Second, func() bool { s.linkTick(0); return s.LinkStatus().State == proto.LinkRefusedState }, "refused")
	if !s.linked() || s.LinkStatus().Reason != proto.RefusePassword {
		t.Fatalf("after the password change: linked %v %+v", s.linked(), s.LinkStatus())
	}
	h.send(proto.CUnlink, struct{}{})
	if s.linked() || s.LinkStatus().State != proto.LinkOff {
		t.Fatal("could not return to the title")
	}
	dir, _ := save.LinkedDir(h.dir, "0123456789abcdef", "Sam")
	data, err := os.ReadFile(filepath.Join(dir, "save.json"))
	if err != nil || !strings.Contains(string(data), `"credits":4242`) {
		t.Fatalf("linked save lost progress: %v", err)
	}
}

func TestLinkedSeedAsksTheServer(t *testing.T) {
	srv := linkServer(t, 8.5)
	h := linkUp(t, srv, "Sam", false)
	s := h.s
	if _, err := progress.AddItem(s.p, "seed_mix", 2); err != nil {
		t.Fatal(err)
	}
	have := progress.Carried(s.p, "seed_mix")
	feet := h.standNear("npc_finn", 8)
	lockstep(t, srv, 25, h)
	lures0 := len(s.lures)
	h.take()
	h.send(proto.CUse, proto.ItemAction{Item: "seed_mix"})
	if progress.Carried(s.p, "seed_mix") != have {
		t.Fatal("a bag was used before the server answered")
	}
	waitFor(t, 5*time.Second, func() bool { return srv.SeedAsks() == 1 }, "seedAsk")
	lockstep(t, srv, 3, h)
	ms := h.take()
	toast := ""
	for _, m := range ms {
		if m.T == proto.SToast {
			toast += decodeAs[proto.Toast](t, m.D).Title + "; "
		}
	}
	if !strings.Contains(toast, seedTitle) || progress.Carried(s.p, "seed_mix") != have-1 || len(s.lures) != lures0+1 {
		t.Fatalf("toasts %q, bags %d (had %d), lures %d → %d", toast, progress.Carried(s.p, "seed_mix"), have, lures0, len(s.lures))
	}
	lockstep(t, srv, 30, h)
	var seed *proto.LinkLure
	for _, l := range srv.LureRequests() {
		if l.Kind == "seed" {
			l := l
			seed = &l
		}
	}
	if seed == nil || seed.Pos.DistXZ(feet) > 4 || seed.Radius != seedRadius {
		t.Fatalf("seed lure on the server %+v (lure requests %+v)", seed, srv.LureRequests())
	}
	// The seed stays on the ground locally while the server lists it.
	if l := s.lures[len(s.lures)-1]; l.kind != "seed" {
		t.Fatalf("the seed lure was dropped locally: %+v", s.lures)
	}
}

// TestRemoteEventsMapFlushes checks the proxy's id mapping: this player's flushes
// become By 0, a friend's keep the friend's id and do not count as the player's.
func TestRemoteEventsMapFlushes(t *testing.T) {
	r := newRemoteWorld(nopLink{}, 2)
	from, to := core.V(1, 2, 3), core.V(4, 5, 6)
	evs := proto.LinkEvents{Tick: 1, Ev: []proto.LinkEvent{
		proto.LinkEventOf(core.EcoEvent{Kind: core.EvFlush, Bird: 10, From: from, To: to, By: 2}, 0),
		proto.LinkEventOf(core.EcoEvent{Kind: core.EvFlush, Bird: 11, By: 5}, 0),
		proto.LinkEventOf(core.EcoEvent{Kind: core.EvFlush, Bird: 12, By: 0}, 0),
		proto.LinkEventOf(core.EcoEvent{Kind: core.EvCall, Bird: 13}, core.FlagSinging),
	}, Settled: []uint32{10}}
	d, _ := json.Marshal(evs)
	r.apply(proto.LEvents, d)
	out := r.Step(0.1, core.Env{}, core.Observer{})
	if len(out) != 4 || out[0].By != 0 || out[0].From != from || out[0].To != to || out[1].By != 5 || out[2].By != byWorld || out[3].By != 0 {
		t.Fatalf("events %+v", out)
	}
	if st := r.Settled(); len(st) != 1 || st[0] != 10 {
		t.Fatalf("settled %v", st)
	}
	if again := r.Step(0.1, core.Env{}, core.Observer{}); len(again) != 0 {
		t.Fatalf("events returned twice: %+v", again)
	}

	h := newHarness(t, false)
	h.stand(h.s.feet, 0)
	ctx := h.s.fieldCtx()
	eye := h.s.eye()
	before := h.s.p.Totals.Flushed
	near := core.EcoEvent{Kind: core.EvFlush, Bird: 99, Pos: eye.Add(core.V(5, 0, 0)), From: eye.Add(core.V(5, 0, 0)), To: eye.Add(core.V(40, 0, 0)), Dur: 2}
	near.By = 5
	h.s.onFlush(ctx, near, eye)
	if h.s.p.Totals.Flushed != before {
		t.Fatal("a friend's flush counted as the player's")
	}
	near.By, near.Bird = 0, 98
	h.s.onFlush(ctx, near, eye)
	if h.s.p.Totals.Flushed != before+1 {
		t.Fatal("the player's own flush did not count")
	}
}

type nopLink struct{}

func (nopLink) Send(string, any) bool { return true }
func (nopLink) Connected() bool       { return true }

// A linked status names everyone else connected, so the client can rebuild its roster
// after a reconnect (the server hands out ids per run: a stale id must not linger).
func TestLinkedStatusCarriesTheRoster(t *testing.T) {
	srv := linkServer(t, 9)
	a := linkUp(t, srv, "Sam", false)
	b := linkUp(t, srv, "Kim", false)
	lockstep(t, srv, 10, a, b)
	a.take()
	a.s.sendLinkStatus()
	d, ok := a.last(proto.SLink)
	if !ok {
		t.Fatal("no link status")
	}
	var st proto.LinkStatus
	if err := json.Unmarshal(d, &st); err != nil {
		t.Fatal(err)
	}
	if st.State != proto.LinkLinked || len(st.Others) != 1 || st.Others[0].Name != "Kim" || st.Others[0].ID != b.playerID() {
		t.Fatalf("linked status %+v", st)
	}
	if st.Players != 2 {
		t.Fatalf("players %d", st.Players)
	}
}
