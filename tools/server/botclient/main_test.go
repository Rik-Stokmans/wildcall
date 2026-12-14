package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/linkauth"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

const testPassword = "wren-oak-47"

// fakeServer speaks just enough of the link (MP.3) for the bots: the handshake with a
// real linkauth verifier, a 10 Hz bird stream with key frames, players, and answers
// to seedAsk and lure. It records what the bots sent.
type fakeServer struct {
	t     *testing.T
	v     linkauth.Verifier
	seed  int64
	probe []float32

	mu    sync.Mutex
	got   map[string]int
	names []string
	obs   []proto.LinkObs
	byes  int
}

func newFakeServer(t *testing.T) (*fakeServer, string) {
	t.Helper()
	v, err := linkauth.NewVerifier(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	fs := &fakeServer{t: t, v: v, seed: 4242, got: map[string]int{}}
	w := world.New(fs.seed)
	for _, p := range proto.LinkProbePoints {
		fs.probe = append(fs.probe, w.HeightAt(p[0], p[1]))
	}
	mux := http.NewServeMux()
	mux.HandleFunc(proto.LinkPath, fs.serve)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return fs, strings.TrimPrefix(ts.URL, "http://")
}

func (fs *fakeServer) serve(w http.ResponseWriter, r *http.Request) {
	up := websocket.Upgrader{EnableCompression: true}
	c, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer c.Close()
	read := func() (proto.Envelope, bool) {
		_, data, err := c.ReadMessage()
		if err != nil {
			return proto.Envelope{}, false
		}
		var e proto.Envelope
		if json.Unmarshal(data, &e) != nil {
			return proto.Envelope{}, false
		}
		return e, true
	}
	var wmu sync.Mutex
	send := func(t string, v any) error {
		data, _ := proto.Encode(t, v)
		wmu.Lock()
		defer wmu.Unlock()
		return c.WriteMessage(websocket.TextMessage, data)
	}
	e, ok := read()
	if !ok || e.T != proto.LHello {
		return
	}
	var hello proto.LinkHello
	_ = json.Unmarshal(e.D, &hello)
	if hello.Protocol != proto.LinkProtocol {
		_ = send(proto.LRefused, proto.LinkRefused{Reason: proto.RefuseVersion, Text: proto.LinkRefusalText[proto.RefuseVersion]})
		return
	}
	nonce, _ := linkauth.NewNonce()
	_ = send(proto.LChallenge, proto.LinkChallenge{Protocol: proto.LinkProtocol, Nonce: nonce, Salt: fs.v.Salt, KDF: fs.v.KDF, ServerName: "Test valley", ServerID: "0123456789abcdef"})
	e, ok = read()
	if !ok || e.T != proto.LAuth {
		return
	}
	var auth proto.LinkAuth
	_ = json.Unmarshal(e.D, &auth)
	if !fs.v.Check(nonce, auth.ClientNonce, auth.MAC) {
		_ = send(proto.LRefused, proto.LinkRefused{Reason: proto.RefusePassword, Text: proto.LinkRefusalText[proto.RefusePassword], RetryAfter: 1})
		return
	}
	if !proto.LinkValidAdventureKey(auth.AdventureKey) {
		_ = send(proto.LRefused, proto.LinkRefused{Reason: proto.RefuseMalformed})
		return
	}
	name, _ := proto.LinkCleanName(hello.Name)
	fs.mu.Lock()
	fs.names = append(fs.names, name)
	id := uint32(len(fs.names))
	fs.mu.Unlock()
	_ = send(proto.LAccepted, proto.LinkAccepted{PlayerID: id, Name: name, ServerID: "0123456789abcdef", ServerName: "Test valley",
		Seed: fs.seed, SeedText: "4242", TickHz: core.TickHz, MaxPlayers: 8, InterestRadius: proto.LinkInterestR,
		Probe: fs.probe, Proof: linkauth.Proof(fs.v.Key, nonce, auth.ClientNonce)})

	done := make(chan struct{})
	go func() { // the bird stream
		defer close(done)
		tk := time.NewTicker(100 * time.Millisecond)
		defer tk.Stop()
		for tick := uint32(1); ; tick++ {
			<-tk.C
			m := proto.LinkBirds{Tick: tick, Key: tick%proto.LinkKeyEvery == 1}
			n := 3
			if m.Key {
				n = 50
			}
			for i := 0; i < n; i++ {
				m.B = append(m.B, proto.LinkBird{BirdState: core.BirdState{ID: uint32(i + 1), Species: i % 7, Pos: core.V(float32(i), 10, float32(tick))}})
			}
			wmu.Lock()
			err := c.WriteMessage(websocket.TextMessage, proto.AppendLinkBirdsFrame(nil, &m))
			wmu.Unlock()
			if err != nil {
				return
			}
			if send(proto.LPlayers, proto.LinkPlayers{Tick: tick, List: []proto.LinkPlayer{{ID: 99, Stance: "stand"}}}) != nil {
				return
			}
		}
	}()
	for {
		e, ok := read()
		if !ok {
			break
		}
		fs.mu.Lock()
		fs.got[e.T]++
		fs.mu.Unlock()
		switch e.T {
		case proto.LObs:
			var o proto.LinkObs
			if json.Unmarshal(e.D, &o) == nil && o.Clamp() {
				fs.mu.Lock()
				fs.obs = append(fs.obs, o)
				fs.mu.Unlock()
			}
		case proto.LSeedAsk:
			var a proto.LinkSeedAsk
			_ = json.Unmarshal(e.D, &a)
			_ = send(proto.LSeedInfo, proto.LinkSeedInfo{Req: a.Req, Species: []int{1, 2}, Birds: 3})
		case proto.LLure:
			var l proto.LinkLure
			_ = json.Unmarshal(e.D, &l)
			_ = send(proto.LLureAck, proto.LinkLureAck{Req: l.Req, ID: l.Req + 100, OK: true})
		case proto.LBye:
			fs.mu.Lock()
			fs.byes++
			fs.mu.Unlock()
			_ = c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
		}
	}
	_ = c.Close()
	<-done
}

func testConfig(addr string) config {
	return config{Addr: addr, Password: testPassword, N: 2, Walk: "cabin", Duration: 1500 * time.Millisecond,
		Name: "Bot", SeedEvery: 50 * time.Millisecond, ObsHz: 10, Stagger: 50 * time.Millisecond, Quiet: true, Seed: 7}
}

func TestBotsPlayAgainstALinkServer(t *testing.T) {
	fs, addr := newFakeServer(t)
	cfg := testConfig(addr)
	rep := run(context.Background(), cfg, nil)
	if !rep.OK || rep.Linked != 2 {
		t.Fatalf("report not OK: %+v", rep.Per)
	}
	for _, b := range rep.Per {
		if b.State != stateDone || b.KeyFrames == 0 || b.Deltas == 0 || b.DownWireBps <= 0 || b.DownRawBps <= 0 {
			t.Errorf("%s: %s, %d key frames, %d deltas, %.0f B/s wire, %.0f B/s raw (%s)", b.Name, b.State, b.KeyFrames, b.Deltas, b.DownWireBps, b.DownRawBps, b.Err)
		}
		if b.ProbeDiff > proto.LinkProbeTol {
			t.Errorf("%s: probe differs by %v", b.Name, b.ProbeDiff)
		}
		if b.OthersSeen != 1 {
			t.Errorf("%s: saw %d others, want 1", b.Name, b.OthersSeen)
		}
		if b.KeyRows/b.KeyFrames != 50 {
			t.Errorf("%s: %d rows per key frame, want 50", b.Name, b.KeyRows/b.KeyFrames)
		}
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.byes != 2 {
		t.Errorf("byes = %d, want 2", fs.byes)
	}
	if fs.got[proto.LObs] < 20 {
		t.Errorf("only %d obs for 2 bots × 1.5 s at 10 Hz", fs.got[proto.LObs])
	}
	if fs.got[proto.LSeedAsk] == 0 || fs.got[proto.LLure] == 0 {
		t.Errorf("no seed: %d asks, %d lures", fs.got[proto.LSeedAsk], fs.got[proto.LLure])
	}
	sort.Strings(fs.names) // the bots may finish their handshakes in either order
	if len(fs.names) != 2 || fs.names[0] != "Bot 1" || fs.names[1] != "Bot 2" {
		t.Errorf("names %q", fs.names)
	}
	// Every obs a bot sent survives the server's clamp unchanged in kind and stays on
	// the ground near the cabin.
	spawn, _ := world.New(fs.seed).Spawn()
	for _, o := range fs.obs {
		if !o.Present || o.Y < o.FY || o.Y-o.FY > 1.7 {
			t.Fatalf("odd obs %+v", o)
		}
		if dx, dz := o.X-spawn.X, o.Z-spawn.Z; dx*dx+dz*dz > 45*45 {
			t.Fatalf("obs %v,%v is more than 45 m from the cabin spawn %v", o.X, o.Z, spawn)
		}
	}
	// The report prints and encodes.
	var sb strings.Builder
	rep.write(&sb)
	if !strings.Contains(sb.String(), ": OK") || !strings.Contains(sb.String(), "Bot 2") {
		t.Errorf("report:\n%s", sb.String())
	}
	if _, err := json.Marshal(rep); err != nil {
		t.Errorf("JSON report: %v", err)
	}
}

func TestProgressLinesWhileBotsPlay(t *testing.T) {
	_, addr := newFakeServer(t)
	cfg := testConfig(addr)
	cfg.Quiet, cfg.Every = false, 300*time.Millisecond
	var log syncBuf
	if rep := run(context.Background(), cfg, &log); !rep.OK {
		t.Fatalf("%+v", rep.Per)
	}
	if out := log.String(); !strings.Contains(out, "linked 2/2") {
		t.Errorf("no progress line:\n%s", out)
	}
}

// syncBuf is a strings.Builder safe for the bots' goroutines.
type syncBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestWrongPasswordIsRefused(t *testing.T) {
	_, addr := newFakeServer(t)
	cfg := testConfig(addr)
	cfg.N, cfg.Wrong = 1, true
	rep := run(context.Background(), cfg, nil)
	if !rep.OK || rep.Refused != 1 {
		t.Fatalf("want one refusal, got %+v", rep.Per)
	}
	if r := rep.Per[0].Refusal; r == nil || r.Reason != proto.RefusePassword || r.RetryAfter != 1 {
		t.Fatalf("refusal %+v", r)
	}
	var sb strings.Builder
	rep.write(&sb)
	if !strings.Contains(sb.String(), "refused: password") {
		t.Errorf("report:\n%s", sb.String())
	}
	// Without -wrong the same refusal is a failed run.
	cfg.Wrong, cfg.Password = false, "something else"
	if rep := run(context.Background(), cfg, nil); rep.OK {
		t.Error("a refused bot counted as OK")
	}
}

func TestUnreachableServerFails(t *testing.T) {
	cfg := testConfig("127.0.0.1:1")
	cfg.N = 1
	rep := run(context.Background(), cfg, nil)
	if rep.OK || rep.Failed != 1 || !strings.Contains(rep.Per[0].Err, "dial") {
		t.Fatalf("%+v", rep.Per)
	}
}

func TestParseFlags(t *testing.T) {
	env := func(k string) string {
		if k == "WILDCALL_PASSWORD" {
			return "from-env"
		}
		return ""
	}
	cfg, err := parseFlags([]string{"-addr", "example.net:47800", "-n", "3", "-walk", "spread", "-seconds", "5"}, env)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "example.net:47800" || cfg.Password != "from-env" || cfg.N != 3 || cfg.Walk != "spread" || cfg.Duration != 5*time.Second {
		t.Errorf("%+v", cfg)
	}
	noEnv := func(string) string { return "" }
	for _, args := range [][]string{
		{},                  // no password
		{"-password", "ab"}, // too short
		{"-password", "x1234", "-walk", "fly"},
		{"-password", "x1234", "-n", "0"},
		{"-password", "x1234", "-obs-hz", "50"},
		{"-password", "x1234", "-addr", "a/b"},
		{"-password", "x1234", "extra"},
	} {
		if _, err := parseFlags(args, noEnv); err == nil {
			t.Errorf("%q: no error", args)
		}
	}
	if _, err := parseFlags([]string{"-wrong"}, noEnv); err != nil {
		t.Errorf("-wrong needs no password: %v", err)
	}
}

func TestWalkerStaysOnTheGround(t *testing.T) {
	w := world.New(99)
	spawn, yaw := w.Spawn()
	for _, mode := range []string{"cabin", "spread", "still"} {
		for idx := 0; idx < 4; idx++ {
			wk := newWalker(mode, idx, spawn, yaw, newBot(idx, &shared{cfg: config{Name: "B", Seed: 3}}).rng, w.HeightAt)
			moved := false
			start := wk.feet
			for i := 0; i < 1200; i++ { // two minutes at 10 Hz
				o := wk.step(0.1)
				if !o.Clamp() {
					t.Fatalf("%s: obs does not clamp: %+v", mode, o)
				}
				if g := w.HeightAt(o.X, o.Z); o.FY < g-0.05 || o.FY > g+0.05 {
					t.Fatalf("%s: feet %.2f, ground %.2f", mode, o.FY, g)
				}
				if o.Speed > 0 {
					moved = true
				}
			}
			if mode == "still" && (moved || wk.feet != start) {
				t.Errorf("still bot moved")
			}
			if mode != "still" && !moved {
				t.Errorf("%s bot %d never moved", mode, idx)
			}
			if mode == "spread" {
				d := wk.centre.Sub(spawn)
				d.Y = 0
				if d.Len() < 140 {
					t.Errorf("spread bot %d centre only %.0f m out", idx, d.Len())
				}
			}
		}
	}
}
