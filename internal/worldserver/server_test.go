package worldserver

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

func TestAuthSuccess(t *testing.T) {
	ts := startServer(t, "", nil)
	c := dial(t, ts.Addr())
	defer c.close()
	r, err := c.join("  Sam\t the​  Birder ", testPassword, newAdventureKey(), 0)
	if err != nil || r.accepted == nil {
		t.Fatalf("join: %v %+v", err, r.refused)
	}
	ch, a := r.challenge, r.accepted
	if ch.Protocol != proto.LinkProtocol || len(ch.Nonce) != 32 || len(ch.Salt) != 16 || ch.KDF.Validate() != nil ||
		ch.ServerName != "Test valley" || ch.ServerID != ts.ServerID() {
		t.Fatalf("challenge %+v", ch)
	}
	if a.PlayerID != 1 || a.Name != "Sam the Birder" || a.ServerID != ts.ServerID() || a.Seed != ts.Seed() ||
		a.SeedText != "wren" || a.TickHz != core.TickHz || a.MaxPlayers != 8 || a.InterestRadius != proto.LinkInterestR {
		t.Fatalf("accepted %+v", a)
	}
	if a.Env.Day < 1 || a.Env.Phase == "" || a.Env.DayLen != 2400 || len(a.Env.Forecast) == 0 {
		t.Fatalf("accepted env %+v", a.Env)
	}
	w := cachedWorld(ts.Seed())
	if len(a.Probe) != len(proto.LinkProbePoints) {
		t.Fatalf("probe %v", a.Probe)
	}
	for i, pt := range proto.LinkProbePoints {
		if d := a.Probe[i] - w.HeightAt(pt[0], pt[1]); d > proto.LinkProbeTol || d < -proto.LinkProbeTol {
			t.Fatalf("probe %d: %v vs %v", i, a.Probe[i], w.HeightAt(pt[0], pt[1]))
		}
	}
	// The server speaks: env within a second or so.
	if _, ok := c.await(proto.LEnv, 3*time.Second, nil); !ok {
		t.Fatal("no env after accepted")
	}
	if got := ts.Players(); len(got) != 1 || got[0].Name != "Sam the Birder" {
		t.Fatalf("registry %+v", got)
	}
	if !strings.Contains(ts.log.String(), `join id=1 name="Sam the Birder"`) {
		t.Fatalf("join not logged:\n%s", ts.log.String())
	}
}

func TestWrongPassword(t *testing.T) {
	ts := startServer(t, "", nil)
	c := dial(t, ts.Addr())
	defer c.close()
	r, err := c.join("Sam", "not-the-password", newAdventureKey(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if r.refused == nil || r.refused.Reason != proto.RefusePassword || r.refused.RetryAfter != 1 ||
		r.refused.Text != proto.LinkRefusalText[proto.RefusePassword] {
		t.Fatalf("got %+v", r.refused)
	}
	if !strings.Contains(ts.log.String(), "wrong password from 127.0.0.1") {
		t.Fatalf("not logged:\n%s", ts.log.String())
	}
	if len(ts.Players()) != 0 {
		t.Fatal("a wrong password got in")
	}
}

// A MAC seen on the wire is worthless for another connection: the server's nonce is
// fresh every time.
func TestReplayedMAC(t *testing.T) {
	ts := startServer(t, "", nil)
	c := dial(t, ts.Addr())
	r, err := c.join("Sam", testPassword, newAdventureKey(), 0)
	if err != nil || r.accepted == nil {
		t.Fatalf("join: %v %+v", err, r.refused)
	}
	c.close()

	// An eavesdropper replays the client nonce and MAC on a new connection.
	e := dial(t, ts.Addr())
	defer e.close()
	if err := e.send(proto.LHello, proto.LinkHello{Protocol: proto.LinkProtocol, Name: "Mallory"}); err != nil {
		t.Fatal(err)
	}
	env, err := e.readOne(5 * time.Second)
	if err != nil || env.T != proto.LChallenge {
		t.Fatalf("challenge: %v %v", env.T, err)
	}
	var ch proto.LinkChallenge
	json.Unmarshal(env.D, &ch)
	if string(ch.Nonce) == string(r.nonce) {
		t.Fatal("the server repeated a nonce")
	}
	e.send(proto.LAuth, proto.LinkAuth{ClientNonce: r.cnonce, MAC: r.mac, AdventureKey: newAdventureKey()})
	env, err = e.readOne(5 * time.Second)
	if err != nil || env.T != proto.LRefused {
		t.Fatalf("replay: %v %v", env.T, err)
	}
	var ref proto.LinkRefused
	json.Unmarshal(env.D, &ref)
	if ref.Reason != proto.RefusePassword {
		t.Fatalf("replay refused with %+v", ref)
	}
}

// fakeClock is the guard's clock in the back-off test.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (f *fakeClock) now() time.Time { f.mu.Lock(); defer f.mu.Unlock(); return f.t }
func (f *fakeClock) add(d time.Duration) {
	f.mu.Lock()
	f.t = f.t.Add(d)
	f.mu.Unlock()
}

func TestBruteForceBackoff(t *testing.T) {
	clk := &fakeClock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	ts := startServer(t, "", func(o *Options) { o.Now = clk.now })
	try := func(pw string) *proto.LinkRefused {
		t.Helper()
		c := dial(t, ts.Addr())
		defer c.close()
		r, err := c.join("Guesser", pw, newAdventureKey(), 0)
		if err != nil {
			t.Fatal(err)
		}
		return r.refused
	}
	// The n-th wrong password: back off min(2^(n-1), 60) s.
	for n := 1; n <= 4; n++ {
		ref := try("guess-" + string(rune('a'+n)))
		want := float32(math.Min(math.Pow(2, float64(n-1)), 60))
		if ref == nil || ref.Reason != proto.RefusePassword || ref.RetryAfter != want {
			t.Fatalf("wrong #%d: %+v, want retry %v", n, ref, want)
		}
		// Even the right password is refused during the back-off, at hello.
		if ref := try(testPassword); ref == nil || ref.Reason != proto.RefuseBlocked || ref.RetryAfter != want {
			t.Fatalf("during back-off #%d: %+v", n, ref)
		}
		clk.add(time.Duration(want) * time.Second)
	}
	// The fifth wrong password within a minute blocks the IP for 5 minutes.
	if ref := try("guess-5"); ref == nil || ref.Reason != proto.RefusePassword || ref.RetryAfter != 300 {
		t.Fatalf("fifth: %+v", ref)
	}
	clk.add(4 * time.Minute)
	if ref := try(testPassword); ref == nil || ref.Reason != proto.RefuseBlocked || ref.RetryAfter != 60 {
		t.Fatalf("still blocked: %+v", ref)
	}
	if !strings.Contains(ts.log.String(), "blocked for 5m0s") || strings.Contains(ts.log.String(), "unblocked") {
		t.Fatalf("block not logged:\n%s", ts.log.String())
	}
	clk.add(61 * time.Second)
	// The right password now gets in and clears the record.
	c := dial(t, ts.Addr())
	r, err := c.join("Guesser", testPassword, newAdventureKey(), 0)
	if err != nil || r.accepted == nil {
		t.Fatalf("after the block: %v %+v", err, r.refused)
	}
	c.close()
	if !strings.Contains(ts.log.String(), "unblocked 127.0.0.1") {
		t.Fatalf("unblock not logged:\n%s", ts.log.String())
	}
	if ts.guard.tracked() != 0 {
		t.Fatal("a correct password did not clear the record")
	}
}

// A slow guesser (one try a minute, under the burst rule) is still blocked for
// 15 minutes at the tenth wrong password within 15 minutes.
func TestGuardSlowGuesser(t *testing.T) {
	clk := &fakeClock{t: time.Unix(1e9, 0)}
	g := newGuard(clk.now)
	var wait time.Duration
	var blocked bool
	for i := 1; i <= 10; i++ {
		wait, blocked = g.fail("slow")
		if i < 10 && blocked {
			t.Fatalf("blocked at %d", i)
		}
		clk.add(61 * time.Second)
	}
	if !blocked || wait != guardBlockFor {
		t.Fatalf("tenth: %v %v", wait, blocked)
	}
}

func TestGuardForgetsOldest(t *testing.T) {
	clk := &fakeClock{t: time.Unix(1e9, 0)}
	g := newGuard(clk.now)
	for i := 0; i < guardMaxIPs+50; i++ {
		clk.add(time.Millisecond)
		g.fail("10.0." + itoa(i/256) + "." + itoa(i%256))
	}
	if g.tracked() != guardMaxIPs {
		t.Fatalf("tracking %d IPs", g.tracked())
	}
	if ok, _, _, _ := g.check("10.0.0.0"); !ok {
		t.Fatal("the oldest record was kept")
	}
	if ok, _, _, _ := g.check("10.0.4.49"); ok {
		t.Fatal("the newest record was lost")
	}
	// Failures older than the window do not count.
	g2 := newGuard(clk.now)
	for i := 0; i < 5; i++ {
		g2.fail("x")
		clk.add(16 * time.Minute)
	}
	if w, _ := g2.fail("x"); w != time.Second {
		t.Fatalf("stale failures counted: %v", w)
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestVersionMismatch(t *testing.T) {
	ts := startServer(t, "", nil)
	c := dial(t, ts.Addr())
	defer c.close()
	r, err := c.join("Sam", testPassword, newAdventureKey(), proto.LinkProtocol+1)
	if err != nil {
		t.Fatal(err)
	}
	if r.refused == nil || r.refused.Reason != proto.RefuseVersion || !strings.Contains(r.refused.Text, "different version") {
		t.Fatalf("got %+v", r.refused)
	}
}

func TestHandshakeOrder(t *testing.T) {
	ts := startServer(t, "", nil)
	// auth before hello → malformed.
	c := dial(t, ts.Addr())
	c.send(proto.LAuth, proto.LinkAuth{})
	env, err := c.readOne(5 * time.Second)
	if err != nil || env.T != proto.LRefused || !strings.Contains(string(env.D), proto.RefuseMalformed) {
		t.Fatalf("auth first: %v %s %v", env.T, env.D, err)
	}
	c.close()
	// An oversize hello is cut off.
	c = dial(t, ts.Addr())
	big := `{"t":"hello","d":{"protocol":1,"name":"` + strings.Repeat("a", 3000) + `"}}`
	c.sendRaw([]byte(big))
	if _, err := c.readOne(5 * time.Second); err == nil {
		t.Log("(server answered before closing)")
	}
	c.close()
	// An empty name.
	c = dial(t, ts.Addr())
	r, err := c.join(" ​\t ", testPassword, newAdventureKey(), 0)
	if err != nil || r.refused == nil || r.refused.Reason != proto.RefuseName {
		t.Fatalf("empty name: %v %+v", err, r.refused)
	}
	c.close()
	// A bad adventure key.
	c = dial(t, ts.Addr())
	r, err = c.join("Sam", testPassword, "NOT-HEX", 0)
	if err != nil || r.refused == nil || r.refused.Reason != proto.RefuseMalformed {
		t.Fatalf("bad key: %v %+v", err, r.refused)
	}
	c.close()
	// The server is still fine.
	connect(t, ts.Addr(), "Sam").close()
}

func TestOversizeMessage(t *testing.T) {
	ts := startServer(t, "", nil)
	c := connect(t, ts.Addr(), "Sam")
	defer c.close()
	big := `{"t":"obs","d":{"move":"` + strings.Repeat("x", proto.LinkMaxClientMsg) + `"}}`
	c.sendRaw([]byte(big))
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
		t.Fatal("still connected after an oversize message")
	}
	waitFor(t, func() bool { return len(ts.Players()) == 0 }, "the player to be dropped")
	// Bad JSON after accepted: notice limit, then close.
	c2 := connect(t, ts.Addr(), "Sam")
	defer c2.close()
	c2.sendRaw([]byte(`{"t":"obs","d":`))
	n, ok := c2.await(proto.LNotice, 5*time.Second, nil)
	if !ok {
		t.Fatal("no notice after bad JSON")
	}
	var note proto.LinkNotice
	json.Unmarshal(n.D, &note)
	if note.Kind != proto.NoticeLimit || !note.Reconnect {
		t.Fatalf("notice %+v", note)
	}
	// A flood empties the token bucket.
	c3 := connect(t, ts.Addr(), "Sam")
	defer c3.close()
	o := obsAt(cachedWorld(ts.Seed()), 0, 0)
	for i := 0; i < 200; i++ {
		if c3.send(proto.LObs, o) != nil {
			break
		}
	}
	if n, ok := c3.await(proto.LNotice, 5*time.Second, nil); !ok || !strings.Contains(string(n.D), proto.NoticeLimit) {
		t.Fatalf("flood: %v %s", ok, n.D)
	}
}

func waitFor(t *testing.T, f func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestMaxPlayers(t *testing.T) {
	ts := startServer(t, "", func(o *Options) { o.MaxPlayers = 2 })
	a := connect(t, ts.Addr(), "Ann")
	defer a.close()
	b := connect(t, ts.Addr(), "Ann") // same name: made unique
	defer b.close()
	if b.acc.Name != "Ann 2" || b.acc.PlayerID != 2 || len(b.acc.Players) != 1 || b.acc.Players[0].Name != "Ann" {
		t.Fatalf("second: %+v", b.acc)
	}
	c := dial(t, ts.Addr())
	defer c.close()
	r, err := c.join("Cid", testPassword, newAdventureKey(), 0)
	if err != nil || r.refused == nil || r.refused.Reason != proto.RefuseFull {
		t.Fatalf("third: %v %+v", err, r.refused)
	}
	// Someone leaves: there is room again, and the others hear of it.
	b.send(proto.LBye, proto.LinkBye{Reason: "quit"})
	l, ok := a.await(proto.LLeft, 5*time.Second, nil)
	if !ok || !strings.Contains(string(l.D), `"reason":"left"`) {
		t.Fatalf("left: %v %s", ok, l.D)
	}
	waitFor(t, func() bool { return len(ts.Players()) == 1 }, "the bye")
	d := connect(t, ts.Addr(), "Dee")
	defer d.close()
	if j, ok := a.await(proto.LJoined, 5*time.Second, nil); !ok || !strings.Contains(string(j.D), "Dee") {
		t.Fatalf("joined: %v %s", ok, j.D)
	}
}

func TestReplaceSameAdventure(t *testing.T) {
	ts := startServer(t, "", nil)
	other := connect(t, ts.Addr(), "Ann")
	defer other.close()
	key := newAdventureKey()
	c1 := dial(t, ts.Addr())
	r1, _ := c1.join("Sam", testPassword, key, 0)
	if r1.accepted == nil {
		t.Fatal("first")
	}
	other.await(proto.LJoined, 3*time.Second, nil)
	c2 := dial(t, ts.Addr())
	defer c2.close()
	r2, _ := c2.join("Sam", testPassword, key, 0)
	if r2.accepted == nil || r2.accepted.PlayerID != r1.accepted.PlayerID || r2.accepted.Name != "Sam" {
		t.Fatalf("replacement: %+v", r2.accepted)
	}
	n, ok := c1.await(proto.LNotice, 5*time.Second, nil)
	if !ok || !strings.Contains(string(n.D), proto.NoticeReplaced) {
		t.Fatalf("old connection: %v %s", ok, n.D)
	}
	time.Sleep(300 * time.Millisecond)
	if other.count(proto.LLeft) != 0 {
		t.Fatal("a replacement was announced as leaving")
	}
	if got := ts.Players(); len(got) != 2 {
		t.Fatalf("registry %+v", got)
	}
}

// Two players near each other see each other's poses and the same birds.
func TestTwoPlayersSeeEachOther(t *testing.T) {
	ts := startServer(t, "", nil)
	w := cachedWorld(ts.Seed())
	spawn, _ := w.Spawn()
	a := connect(t, ts.Addr(), "Ann")
	defer a.close()
	b := connect(t, ts.Addr(), "Ben")
	defer b.close()
	oa := obsAt(w, spawn.X, spawn.Z)
	oa.Yaw, oa.Tool, oa.Raised = 1.25, "binoculars", true
	ob := obsAt(w, spawn.X+30, spawn.Z-10)
	ob.Crouch, ob.Move, ob.Speed = true, "crouch", 1.1
	stop := make(chan struct{})
	defer close(stop)
	go a.pump(func() proto.LinkObs { return oa }, stop)
	go b.pump(func() proto.LinkObs { return ob }, stop)

	seeOther := func(c *client, wantID uint32, want proto.LinkObs) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			e, ok := c.await(proto.LPlayers, time.Second, nil)
			if !ok {
				continue
			}
			var m proto.LinkPlayers
			json.Unmarshal(e.D, &m)
			if len(m.List) != 1 {
				continue
			}
			p := m.List[0]
			near := func(a, b float32) bool { return math.Abs(float64(a-b)) <= 0.006 }
			if p.ID != wantID || !near(p.X, want.X) || !near(p.Y, want.FY) || !near(p.Z, want.Z) || p.Stance != want.Stance() ||
				p.Tool != want.Tool || p.Raised != want.Raised || p.Name != "" {
				t.Fatalf("player %+v, want id %d at %v,%v,%v %s", p, wantID, want.X, want.FY, want.Z, want.Stance())
			}
			return
		}
		t.Fatalf("player %d never saw player %d", c.acc.PlayerID, wantID)
	}
	seeOther(a, b.acc.PlayerID, ob)
	seeOther(b, a.acc.PlayerID, oa)

	// Birds: collect each one's cache for a few seconds (key frames + deltas).
	cache := func(c *client) map[uint32]proto.LinkBird {
		m := map[uint32]proto.LinkBird{}
		keys := 0
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			e, ok := c.await(proto.LBirds, time.Second, nil)
			if !ok {
				continue
			}
			var bm proto.LinkBirds
			if err := json.Unmarshal(e.D, &bm); err != nil {
				t.Fatal(err)
			}
			if bm.Key {
				keys++
				clear(m)
			}
			for _, bd := range bm.B {
				m[bd.ID] = bd
			}
			for _, id := range bm.Gone {
				delete(m, id)
			}
		}
		if keys == 0 {
			t.Fatal("no key frame in 3 s")
		}
		return m
	}
	ca, cb := cache(a), cache(b)
	if len(ca) < 20 || len(cb) < 20 {
		t.Fatalf("few birds: %d and %d", len(ca), len(cb))
	}
	shared := 0
	for id, x := range ca {
		if y, ok := cb[id]; ok {
			shared++
			if x.Species != y.Species {
				t.Fatalf("bird %d is a different species to the two players", id)
			}
		}
	}
	if shared < len(ca)*2/3 {
		t.Fatalf("only %d of %d birds are shared by two players 32 m apart", shared, len(ca))
	}
	// One leaves: the other gets left and then one empty players list.
	b.send(proto.LBye, proto.LinkBye{Reason: "quit"})
	if _, ok := a.await(proto.LLeft, 3*time.Second, nil); !ok {
		t.Fatal("no left")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		e, ok := a.await(proto.LPlayers, time.Second, nil)
		if ok {
			var m proto.LinkPlayers
			json.Unmarshal(e.D, &m)
			if len(m.List) == 0 {
				return
			}
		}
	}
	t.Fatal("no empty players list after the last other player left")
}

// Every birds frame the server builds by hand is what json.Marshal would give.
func TestBirdsFrameDecodes(t *testing.T) {
	ts := startServer(t, "", nil)
	w := cachedWorld(ts.Seed())
	spawn, _ := w.Spawn()
	a := connect(t, ts.Addr(), "Ann")
	defer a.close()
	stop := make(chan struct{})
	defer close(stop)
	go a.pump(func() proto.LinkObs { return obsAt(w, spawn.X, spawn.Z) }, stop)
	n, deltas, rows := 0, 0, 0
	deadline := time.Now().Add(4 * time.Second)
	var last uint32
	for time.Now().Before(deadline) {
		e, ok := a.await(proto.LBirds, time.Second, nil)
		if !ok {
			continue
		}
		var m proto.LinkBirds
		if err := json.Unmarshal(e.D, &m); err != nil {
			t.Fatalf("frame: %v", err)
		}
		again := proto.AppendLinkBirdsFrame(nil, &m)
		var back proto.Envelope
		if err := json.Unmarshal(again, &back); err != nil || back.T != proto.LBirds {
			t.Fatal(err)
		}
		if last != 0 && m.Tick != last+1 {
			t.Fatalf("tick %d after %d", m.Tick, last)
		}
		last = m.Tick
		n++
		if !m.Key {
			deltas++
			rows += len(m.B)
		}
	}
	if n < 30 {
		t.Fatalf("%d birds messages in 4 s", n)
	}
	t.Logf("%d messages, %d deltas averaging %.1f rows", n, deltas, float64(rows)/float64(max(deltas, 1)))
}

func TestRestartRestoresClock(t *testing.T) {
	dir := t.TempDir()
	ts := startServer(t, dir, func(o *Options) { o.DayLen = 60 }) // a fast day: an hour per 2.5 s
	w := cachedWorld(ts.Seed())
	spawn, _ := w.Spawn()
	c := connect(t, ts.Addr(), "Ann")
	o := obsAt(w, spawn.X, spawn.Z)
	stop := make(chan struct{})
	go c.pump(func() proto.LinkObs { return o }, stop)
	time.Sleep(300 * time.Millisecond)
	c.send(proto.LLure, proto.LinkLure{Req: 7, Kind: "seed", Pos: core.V(spawn.X+5, 0, spawn.Z), Radius: 80, TTL: 600})
	ack, ok := c.await(proto.LLureAck, 3*time.Second, nil)
	if !ok || !strings.Contains(string(ack.D), `"ok":true`) {
		t.Fatalf("lure: %v %s", ok, ack.D)
	}
	time.Sleep(2500 * time.Millisecond) // an in-game hour passes
	close(stop)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := ts.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	cancel()
	if n, ok := c.await(proto.LNotice, 3*time.Second, nil); !ok || !strings.Contains(string(n.D), proto.NoticeShutdown) {
		t.Fatalf("no shutdown notice: %s", n.D)
	}
	var saved worldState
	if ok, err := readJSON(filepath.Join(dir, worldFile), &saved); !ok || err != nil {
		t.Fatalf("world.json: %v %v", ok, err)
	}
	if saved.Clock.Hours <= 6.5 || saved.Tick < 20 || len(saved.Lures) != 1 || saved.Lures[0].Kind != "seed" {
		t.Fatalf("saved %+v", saved)
	}
	// Start again on the same state dir: the clock carries on from where it stopped.
	ts2 := startServer(t, dir, nil)
	if got := ts2.clock.State().Hours; math.Abs(got-saved.Clock.Hours) > 0.01 {
		t.Fatalf("restored %.3f h, saved %.3f h", got, saved.Clock.Hours)
	}
	if ts2.cfg.DayLen != 60 || ts2.ServerID() != ts.ServerID() {
		t.Fatalf("config %+v", ts2.cfg)
	}
	var lures []srvLure
	ts2.inWorld(func() {
		for _, l := range ts2.w.lures {
			lures = append(lures, *l)
		}
	})
	if len(lures) != 1 || lures[0].owner != 0 || lures[0].kind != "seed" {
		t.Fatalf("lures not restored: %+v", lures)
	}
	c2 := connect(t, ts2.Addr(), "Ann")
	defer c2.close()
	if c2.acc.Tick < saved.Tick || c2.acc.Env.Day != int(saved.Clock.Hours/24)+1 {
		t.Fatalf("accepted after restart: tick %d env %+v (saved tick %d, %.2f h)", c2.acc.Tick, c2.acc.Env.Env, saved.Tick, saved.Clock.Hours)
	}
	// A different -seed on an existing world is an error.
	_, err := New(Options{StateDir: dir, Seed: "oak", Worlds: cachedWorld, Stdout: &syncBuf{}})
	if err == nil || !strings.Contains(err.Error(), `already holds the world "wren"`) {
		t.Fatalf("other seed: %v", err)
	}
}

func TestLures(t *testing.T) {
	ts := startServer(t, "", nil)
	w := cachedWorld(ts.Seed())
	spawn, _ := w.Spawn()
	c := connect(t, ts.Addr(), "Ann")
	defer c.close()
	o := obsAt(w, spawn.X, spawn.Z)
	stop := make(chan struct{})
	defer close(stop)
	go c.pump(func() proto.LinkObs { return o }, stop)
	time.Sleep(300 * time.Millisecond)
	ask := func(l proto.LinkLure) proto.LinkLureAck {
		t.Helper()
		c.send(proto.LLure, l)
		for {
			e, ok := c.await(proto.LLureAck, 3*time.Second, nil)
			if !ok {
				t.Fatal("no lureAck")
			}
			var a proto.LinkLureAck
			json.Unmarshal(e.D, &a)
			if a.Req == l.Req {
				return a
			}
		}
	}
	gap := func() { ts.forgetLureGap(c.acc.PlayerID) }
	if a := ask(proto.LinkLure{Req: 1, Kind: "seed", Pos: core.V(spawn.X+200, 0, spawn.Z), Radius: 80, TTL: 300}); a.OK || a.Reason != "far" {
		t.Fatalf("far: %+v", a)
	}
	if a := ask(proto.LinkLure{Req: 2, Kind: "seed", Pos: core.V(spawn.X, 0, spawn.Z), Radius: 80, TTL: 300}); a.OK || a.Reason != "rate" {
		t.Fatalf("rate: %+v", a)
	}
	gap()
	if a := ask(proto.LinkLure{Req: 3, Kind: "seed", Pos: core.V(spawn.X, 0, spawn.Z), Radius: 500, TTL: 300}); a.OK || a.Reason != "bad" {
		t.Fatalf("bad: %+v", a)
	}
	for i := 0; i < proto.LinkMaxLuresEach; i++ {
		gap()
		if a := ask(proto.LinkLure{Req: uint32(10 + i), Kind: "seed", Pos: core.V(spawn.X+float32(i)*3, 0, spawn.Z+4), Radius: 80, TTL: 300}); !a.OK || a.ID == 0 {
			t.Fatalf("seed %d: %+v", i, a)
		}
	}
	gap()
	if a := ask(proto.LinkLure{Req: 20, Kind: "seed", Pos: core.V(spawn.X, 0, spawn.Z-4), Radius: 80, TTL: 300}); a.OK || a.Reason != "limit" {
		t.Fatalf("limit: %+v", a)
	}
	// Feeders: the same spot is the same feeder; at most four.
	fpos := core.V(spawn.X+1000, 20, spawn.Z) // no reach check for feeders
	gap()
	f1 := ask(proto.LinkLure{Req: 30, Kind: "feeder", Pos: fpos, Radius: 30})
	gap()
	f2 := ask(proto.LinkLure{Req: 31, Kind: "feeder", Pos: fpos.Add(core.V(0.5, 0, 0)), Radius: 30})
	if !f1.OK || !f2.OK || f1.ID != f2.ID {
		t.Fatalf("feeder dedupe: %+v %+v", f1, f2)
	}
	for i := 1; i < proto.LinkMaxFeeders; i++ {
		gap()
		if a := ask(proto.LinkLure{Req: uint32(40 + i), Kind: "feeder", Pos: fpos.Add(core.V(float32(i)*10, 0, 0)), Radius: 30}); !a.OK {
			t.Fatalf("feeder %d: %+v", i, a)
		}
	}
	gap()
	if a := ask(proto.LinkLure{Req: 50, Kind: "feeder", Pos: fpos.Add(core.V(-50, 0, 0)), Radius: 30}); a.OK || a.Reason != "feeders" {
		t.Fatalf("fifth feeder: %+v", a)
	}
	// The lures stream lists what is near: six seeds by the cabin (the feeders are 1 km
	// off). The change went out while the acks were awaited; the next comes with the
	// LinkLureBeat.
	deadline := time.Now().Add(proto.LinkLureBeat*time.Second + 2*time.Second)
	for time.Now().Before(deadline) {
		e, ok := c.await(proto.LLures, time.Second, nil)
		if !ok {
			continue
		}
		var m proto.LinkLures
		json.Unmarshal(e.D, &m)
		if len(m.List) == proto.LinkMaxLuresEach {
			for _, l := range m.List {
				if l.Owner != c.acc.PlayerID || l.Kind != "seed" || l.Life <= 0 {
					t.Fatalf("lure %+v", l)
				}
			}
			// seedAsk answers.
			c.send(proto.LSeedAsk, proto.LinkSeedAsk{Req: 99, Pos: core.V(spawn.X, 0, spawn.Z), Radius: 80})
			e, ok := c.await(proto.LSeedInfo, 3*time.Second, nil)
			if !ok || !strings.Contains(string(e.D), `"req":99`) {
				t.Fatalf("seedInfo: %v %s", ok, e.D)
			}
			return
		}
	}
	t.Fatal("the lures stream never listed the six seeds")
}

// forgetLureGap lets a test place lures back to back.
func (s *Server) forgetLureGap(id uint32) {
	s.mu.Lock()
	p := s.players[id]
	s.mu.Unlock()
	if p != nil {
		p.mu.Lock()
		p.lureAt = time.Time{}
		p.mu.Unlock()
	}
}

func TestCircuitHeldWhileAnyoneHolds(t *testing.T) {
	ts := startServer(t, "", nil)
	w := cachedWorld(ts.Seed())
	spawn, _ := w.Spawn()
	a := connect(t, ts.Addr(), "Ann")
	defer a.close()
	b := connect(t, ts.Addr(), "Ben")
	defer b.close()
	var posts []proto.LinkPerch
	for i := 0; i < 3; i++ {
		x, z := spawn.X+40+float32(i)*8, spawn.Z+30
		posts = append(posts, proto.LinkPerch{X: x, Y: w.HeightAt(x, z) + 3, Z: z, Kind: uint8(core.PerchBranch), Cover: 0.2})
	}
	req := proto.LinkCircuit{Key: "18446744073709551557", Species: 3, Posts: posts, Want: true}
	id := func(c *client) uint32 {
		t.Helper()
		c.send(proto.LCircuit, req)
		e, ok := c.await(proto.LCircuitID, 3*time.Second, nil)
		if !ok {
			t.Fatal("no circuitId")
		}
		var m proto.LinkCircuitID
		json.Unmarshal(e.D, &m)
		if m.Key != req.Key {
			t.Fatalf("key %q", m.Key)
		}
		return m.ID
	}
	ia := id(a)
	ib := id(b)
	if ia == 0 || ia != ib {
		t.Fatalf("ids %d %d", ia, ib)
	}
	var inWorld bool
	ts.inWorld(func() { _, inWorld = ts.sim.Get(ia) })
	if !inWorld {
		t.Fatal("the resident is not in the world")
	}
	// A lets go: still held by B.
	a.send(proto.LCircuit, proto.LinkCircuit{Key: req.Key, Want: false})
	time.Sleep(300 * time.Millisecond)
	if !ts.circuitHeld(req.Key) {
		t.Fatal("released while B holds it")
	}
	// B leaves: released.
	b.send(proto.LBye, proto.LinkBye{})
	waitFor(t, func() bool { return !ts.circuitHeld(req.Key) }, "the circuit to be released")
	// Bad posts are refused.
	far := req
	far.Key = "5"
	far.Posts = append([]proto.LinkPerch(nil), posts...)
	far.Posts[0].X += 500
	a.send(proto.LCircuit, far)
	e, _ := a.await(proto.LCircuitID, 3*time.Second, nil)
	if !strings.Contains(string(e.D), `"id":0`) {
		t.Fatalf("spread posts: %s", e.D)
	}
}

// circuitHeld reports whether the server holds a circuit key.
func (s *Server) circuitHeld(key string) (held bool) {
	s.inWorld(func() {
		for _, c := range s.w.circuits {
			held = held || c.key == key
		}
	})
	return held
}

func TestIdleDropped(t *testing.T) {
	ts := startServer(t, "", nil)
	ts.idle = 600 * time.Millisecond
	c := connect(t, ts.Addr(), "Ann")
	defer c.close()
	n, ok := c.await(proto.LNotice, 5*time.Second, nil)
	if !ok || !strings.Contains(string(n.D), proto.NoticeIdle) {
		t.Fatalf("idle: %v %s", ok, n.D)
	}
	waitFor(t, func() bool { return len(ts.Players()) == 0 }, "the idle player to go")
}

func TestPasswordSetup(t *testing.T) {
	dir := t.TempDir()
	out := &syncBuf{}
	ts := startServer(t, dir, func(o *Options) { o.PasswordFile, o.Stdout = "", out })
	pwText, err := os.ReadFile(filepath.Join(dir, passwordFile))
	if err != nil {
		t.Fatal(err)
	}
	pw := strings.TrimSpace(string(pwText))
	if !strings.Contains(out.String(), "WILDCALL_SERVER_PASSWORD "+pw+"\n") || !strings.Contains(out.String(), "WILDCALL_SERVER_LISTENING 127.0.0.1:") {
		t.Fatalf("stdout %q", out.String())
	}
	for _, f := range []string{authFile, passwordFile} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", f, err, fi.Mode())
		}
	}
	auth, _ := os.ReadFile(filepath.Join(dir, authFile))
	if strings.Contains(string(auth), pw) {
		t.Fatal("auth.json holds the password")
	}
	c := dial(t, ts.Addr())
	if r, err := c.join("Ann", pw, newAdventureKey(), 0); err != nil || r.accepted == nil {
		t.Fatalf("generated password: %v %+v", err, r.refused)
	}
	c.close()
	// -set-password while running: the next hello uses the new one.
	var msg syncBuf
	time.Sleep(20 * time.Millisecond) // a different mtime
	if err := SetPassword(dir, strings.NewReader("  heron-reed-9  \nignored\n"), &msg); err != nil || msg.String() != "Password set.\n" {
		t.Fatalf("set: %v %q", err, msg.String())
	}
	if _, err := os.Stat(filepath.Join(dir, passwordFile)); !os.IsNotExist(err) {
		t.Fatal("password.txt kept after -set-password")
	}
	c = dial(t, ts.Addr())
	if r, _ := c.join("Ann", pw, newAdventureKey(), 0); r.refused == nil || r.refused.Reason != proto.RefusePassword {
		t.Fatalf("the old password still works: %+v", r)
	}
	c.close()
	ts.guard.ok("127.0.0.1")
	c = dial(t, ts.Addr())
	if r, _ := c.join("Ann", "heron-reed-9", newAdventureKey(), 0); r.accepted == nil {
		t.Fatalf("the new password: %+v", r.refused)
	}
	c.close()
	if err := SetPassword(dir, strings.NewReader("abc\n"), &msg); err == nil {
		t.Fatal("a 3-character password was accepted")
	}
	// A second start prints no password.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	ts.Shutdown(ctx)
	cancel()
	out2 := &syncBuf{}
	startServer(t, dir, func(o *Options) { o.PasswordFile, o.Stdout = "", out2 })
	if strings.Contains(out2.String(), "PASSWORD") {
		t.Fatalf("printed again: %q", out2.String())
	}
}

func TestOnlyLinkPath(t *testing.T) {
	ts := startServer(t, "", nil)
	_, resp, err := websocket.DefaultDialer.Dial("ws://"+ts.Addr()+"/other", nil)
	if err == nil || resp == nil || resp.StatusCode != 404 {
		t.Fatalf("/other: %v %v", err, resp)
	}
}

func TestHealthz(t *testing.T) {
	ts := startServer(t, "", nil)
	resp, err := http.Get("http://" + ts.Addr() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var h struct {
		Status     string `json:"status"`
		Players    int    `json:"players"`
		MaxPlayers int    `json:"maxPlayers"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil || resp.StatusCode != 200 || h.Status != "ok" || h.Players != 0 || h.MaxPlayers < 1 {
		t.Fatalf("healthz: %v %d %+v", err, resp.StatusCode, h)
	}
	c := dial(t, ts.Addr())
	defer c.close()
	if r, err := c.join("Ann", testPassword, newAdventureKey(), 0); err != nil || r.accepted == nil {
		t.Fatal(err)
	}
	resp2, err := http.Get("http://" + ts.Addr() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if err := json.NewDecoder(resp2.Body).Decode(&h); err != nil || h.Players != 1 {
		t.Fatalf("healthz with a player: %v %+v", err, h)
	}
	req, _ := http.NewRequest(http.MethodPost, "http://"+ts.Addr()+"/healthz", nil)
	if r3, err := http.DefaultClient.Do(req); err != nil || r3.StatusCode != 405 {
		t.Fatalf("POST /healthz: %v %v", err, r3)
	}
}

func TestEnvPassword(t *testing.T) {
	dir := t.TempDir()
	ts := startServer(t, dir, func(o *Options) { o.PasswordFile, o.Password = "", "Kaassaus-test" })
	if _, err := os.Stat(filepath.Join(dir, authFile)); !os.IsNotExist(err) {
		t.Fatal("auth.json written for an environment password")
	}
	if _, err := os.Stat(filepath.Join(dir, passwordFile)); !os.IsNotExist(err) {
		t.Fatal("a password was generated")
	}
	if strings.Contains(ts.out.String(), "WILDCALL_SERVER_PASSWORD") || strings.Contains(ts.log.String(), "Kaassaus") {
		t.Fatalf("password leaked: %q %q", ts.out.String(), ts.log.String())
	}
	c := dial(t, ts.Addr())
	if r, _ := c.join("Ann", testPassword, newAdventureKey(), 0); r.refused == nil || r.refused.Reason != proto.RefusePassword || r.refused.Text != "Onjuist wachtwoord." {
		t.Fatalf("wrong password: %+v", r)
	}
	c.close()
	ts.guard.ok("127.0.0.1")
	c = dial(t, ts.Addr())
	defer c.close()
	if r, _ := c.join("Ann", "Kaassaus-test", newAdventureKey(), 0); r.accepted == nil {
		t.Fatalf("env password refused: %+v", r.refused)
	}
	if _, err := New(Options{StateDir: t.TempDir(), Password: "abc", Worlds: cachedWorld}); err == nil {
		t.Fatal("a 3-character env password was accepted")
	}
}

func TestRemoteIPBehindProxy(t *testing.T) {
	mk := func(peer string, hdr map[string]string) *http.Request {
		r := &http.Request{RemoteAddr: peer, Header: http.Header{}}
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		return r
	}
	for _, c := range []struct {
		peer string
		hdr  map[string]string
		want string
	}{
		{"127.0.0.1:5000", map[string]string{"CF-Connecting-IP": "203.0.113.9"}, "203.0.113.9"},
		{"127.0.0.1:5000", map[string]string{"X-Forwarded-For": "1.1.1.1, 203.0.113.9"}, "203.0.113.9"},
		{"127.0.0.1:5000", map[string]string{"CF-Connecting-IP": "garbage"}, "127.0.0.1"},
		{"198.51.100.4:5000", map[string]string{"CF-Connecting-IP": "203.0.113.9"}, "198.51.100.4"},
		{"[::1]:5000", nil, "::1"},
	} {
		if got := remoteIP(mk(c.peer, c.hdr)); got != c.want {
			t.Errorf("remoteIP(%s, %v) = %s, want %s", c.peer, c.hdr, got, c.want)
		}
	}
}
