package proto

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

func sampleBird() LinkBird {
	return LinkBird{BirdState: core.BirdState{
		ID: 4294967295, Species: 17, Act: core.ActFeeding, Flags: core.FlagSinging | core.FlagWary,
		Pos: core.V(-1234.567, 12.345, 98765.4321), Yaw: 3.14159, Speed: 4.256,
		Cover: 0.337, Fear: 0.5, Perch: 4,
	}, Mixed: 7}
}

func TestLinkBirdRow(t *testing.T) {
	b := sampleBird()
	got := string(AppendLinkBird(nil, b))
	want := "[4294967295,17,2,3,-1234.57,12.35,98765.43,3.142,4.26,0.34,0.5,4,7]"
	if got != want {
		t.Fatalf("row\n got %s\nwant %s", got, want)
	}
	var back LinkBird
	if err := json.Unmarshal([]byte(got), &back); err != nil {
		t.Fatal(err)
	}
	if !back.Same(b) || back.ID != b.ID || back.Mixed != 7 || back.Perch != 4 || back.Act != core.ActFeeding {
		t.Fatalf("round trip: %+v", back)
	}
	// Trailing zeros are left out; the first nine always go out.
	z := LinkBird{BirdState: core.BirdState{ID: 9, Pos: core.V(1, 2, 3)}}
	if got := string(AppendLinkBird(nil, z)); got != "[9,0,0,0,1,2,3,0,0]" {
		t.Fatalf("short row %s", got)
	}
	var zb LinkBird
	if err := json.Unmarshal([]byte("[9,0,0,0,1,2,3,0,0]"), &zb); err != nil || !zb.Same(z) {
		t.Fatalf("short row decode %+v %v", zb, err)
	}
	for _, bad := range []string{"[1,2,3]", "[-1,0,0,0,0,0,0,0,0]", `{"id":1}`, "[1,0,0,0,0,0,0,0,0,0,0,0,0,0]"} {
		if err := json.Unmarshal([]byte(bad), &zb); err == nil {
			t.Errorf("decoded %s", bad)
		}
	}
	// NaN never reaches the wire.
	n := b
	n.Pos.X = float32(math.NaN())
	if s := string(AppendLinkBird(nil, n)); strings.Contains(s, "NaN") {
		t.Fatalf("NaN on the wire: %s", s)
	}
}

func TestLinkBirdSame(t *testing.T) {
	a := sampleBird()
	b := a
	b.Pos.X += 0.001 // below the centimetre
	if !a.Same(b) {
		t.Fatal("sub-centimetre change counted")
	}
	b.Pos.X += 0.02
	if a.Same(b) {
		t.Fatal("2 cm change missed")
	}
	c := a
	c.Flags ^= core.FlagHidden
	if a.Same(c) {
		t.Fatal("flag change missed")
	}
}

func TestLinkBirdsFrameMatchesJSON(t *testing.T) {
	for _, m := range []LinkBirds{
		{Tick: 12, Key: true, B: []LinkBird{sampleBird(), {BirdState: core.BirdState{ID: 3, Pos: core.V(1, 2, 3)}}}},
		{Tick: 13, B: []LinkBird{}, Gone: []uint32{3, 4294967295}},
		{Tick: 14, B: []LinkBird{sampleBird()}},
	} {
		fast := AppendLinkBirdsFrame(nil, &m)
		slow, err := Encode(LBirds, m)
		if err != nil {
			t.Fatal(err)
		}
		if string(fast) != string(slow) {
			t.Fatalf("frame\nfast %s\nslow %s", fast, slow)
		}
		var env Envelope
		if err := json.Unmarshal(fast, &env); err != nil || env.T != LBirds {
			t.Fatalf("envelope %v %v", env.T, err)
		}
		var back LinkBirds
		if err := json.Unmarshal(env.D, &back); err != nil {
			t.Fatal(err)
		}
		if back.Tick != m.Tick || back.Key != m.Key || len(back.B) != len(m.B) || !reflect.DeepEqual(back.Gone, m.Gone) {
			t.Fatalf("decoded %+v", back)
		}
	}
}

func TestLinkEventRoundTrip(t *testing.T) {
	for _, e := range []core.EcoEvent{
		{Kind: core.EvCall, Bird: 5, Species: 2, Call: 1, Repeats: 3, Pos: core.V(1, 2, 3), Dur: 2.5, Seed: 99},
		{Kind: core.EvFlush, Bird: 6, Species: 4, Repeats: 2, Pos: core.V(4, 5, 6), Dur: 3, From: core.V(4, 5, 6), To: core.V(40, 8, -6), By: 2},
		{Kind: core.EvLand, Bird: 6, Species: 4, Pos: core.V(40, 8, -6), From: core.V(4, 5, 6), To: core.V(40, 8, -6), By: 2},
		{Kind: core.EvMove, Bird: 7, Species: 1, Pos: core.V(1, 1, 1)},
		{Kind: core.EvArrive, Bird: 8, Species: 9, Pos: core.V(-1, 0, 1)},
	} {
		le := LinkEventOf(e, core.FlagVagrant)
		b, err := json.Marshal(le)
		if err != nil {
			t.Fatal(err)
		}
		var back LinkEvent
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		if got := back.Eco(); !reflect.DeepEqual(got, e) || back.Flags != core.FlagVagrant {
			t.Fatalf("event %s\n got %+v\nwant %+v", b, got, e)
		}
		if LinkEventRange(e.Kind) <= 0 {
			t.Fatalf("event kind %d is never sent", e.Kind)
		}
	}
	if LinkEventRange(core.EvMove) != 60 || LinkEventRange(core.EvCall) != LinkCallR {
		t.Fatal("event ranges moved")
	}
}

func TestLinkObsClamp(t *testing.T) {
	o := LinkObs{Present: true, X: 10, Y: 2, Z: -5, Speed: 40, Noise: 3, Stealth: 0, CrouchBonus: 9, Settle: -1, Familiarity: 100,
		Pitch: 3, Yaw: 7, Move: "fly", Tool: "laser", Sit: true}
	if !o.Clamp() {
		t.Fatal("refused a finite obs")
	}
	if o.Speed != LinkSpeedMax || o.Noise != 1 || o.Stealth != LinkStealthMin || o.CrouchBonus != LinkCrouchBonusMax ||
		o.Settle != LinkSettleMin || o.Familiarity != LinkFamiliarMax || o.Move != "" || o.Tool != "none" || o.Pitch > math.Pi/2 || o.Yaw >= 2*math.Pi {
		t.Fatalf("clamped %+v", o)
	}
	if o.Stance() != "sit" {
		t.Fatal(o.Stance())
	}
	ob := o.Observer(5)
	if ob.ID != 5 || !ob.Present || !ob.Sitting || ob.Pos != core.V(10, 2, -5) {
		t.Fatalf("observer %+v", ob)
	}
	for _, bad := range []LinkObs{{X: float32(math.NaN())}, {Settle: float32(math.Inf(1))}, {X: LinkWorldBound}} {
		if bad.Clamp() {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestLinkCleanName(t *testing.T) {
	for in, want := range map[string]string{
		"  Sam  ":                   "Sam",
		"Anna\tde   Vries":          "Anna de Vries",
		"Bo​b\x07":                  "Bob",
		"Jürgen 🐦":                  "Jürgen 🐦",
		strings.Repeat("abcde", 9):  strings.Repeat("abcde", 4) + "abcd",
		"abcdefghijklmnopqrstuvw x": "abcdefghijklmnopqrstuvw",
	} {
		got, ok := LinkCleanName(in)
		if !ok || got != want {
			t.Errorf("LinkCleanName(%q) = %q %v, want %q", in, got, ok, want)
		}
		if n := len([]rune(got)); n > LinkMaxName {
			t.Errorf("%q has %d runes", got, n)
		}
	}
	for _, in := range []string{"", "   ", "​\x00"} {
		if _, ok := LinkCleanName(in); ok {
			t.Errorf("accepted %q", in)
		}
	}
}

func TestLinkAddr(t *testing.T) {
	for in, want := range map[string]string{
		"203.0.113.7":                     "203.0.113.7:47800",
		" 203.0.113.7:5000 ":              "203.0.113.7:5000",
		"ws://myhost.example.net/link":    "myhost.example.net:47800",
		"wildcall.rikstokmans.com":        "wss://wildcall.rikstokmans.com:443",
		"wss://wildcall.example.com/link": "wss://wildcall.example.com:443",
		"https://Wildcall.example.com/":   "wss://Wildcall.example.com:443",
		"wss://example.com:8443":          "wss://example.com:8443",
		"wildcall.example.com:8080":       "wildcall.example.com:8080",
		"192.168.1.20":                    "192.168.1.20:47800",
		"mini.local":                      "mini.local:47800",
		"localhost":                       "localhost:47800",
		"myhost:47801/":                   "myhost:47801",
		"[2001:db8::1]:47800":             "[2001:db8::1]:47800",
		"2001:db8::1":                     "[2001:db8::1]:47800",
		"riks-mac-mini-3011":              "riks-mac-mini-3011:47800",
	} {
		got, err := LinkAddr(in)
		if err != nil || got != want {
			t.Errorf("LinkAddr(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "  ", "ftp://x.org", "host:0", "host:99999", "host:abc", "a b", "user@host", "host/path"} {
		if got, err := LinkAddr(in); err == nil {
			t.Errorf("LinkAddr(%q) = %q, want an error", in, got)
		}
	}
	if LinkURL("h:1") != "ws://h:1/link" {
		t.Fatal(LinkURL("h:1"))
	}
	if LinkURL("wss://h:443") != "wss://h:443/link" {
		t.Fatal(LinkURL("wss://h:443"))
	}
}

func TestLinkAdventureKey(t *testing.T) {
	if !LinkValidAdventureKey("0123456789abcdef") || LinkValidAdventureKey("0123456789ABCDEF") ||
		LinkValidAdventureKey("abc") || LinkValidAdventureKey(strings.Repeat("a", 65)) {
		t.Fatal("adventure key shape")
	}
}

// Every message type is a distinct short string within its direction, and every
// refusal reason has a sentence.
func TestLinkMessageTypes(t *testing.T) {
	c2s := []string{LHello, LAuth, LObs, LLure, LSeedAsk, LCircuit, LBye}
	s2c := []string{LChallenge, LAccepted, LRefused, LEnv, LEvents, LBirds, LNests, LLures, LPlayers, LJoined, LLeft, LLureAck, LSeedInfo, LCircuitID, LNotice}
	for _, set := range [][]string{c2s, s2c} {
		seen := map[string]bool{}
		for _, t0 := range set {
			if seen[t0] || len(t0) == 0 || len(t0) > 12 {
				t.Fatalf("message type %q repeated or too long", t0)
			}
			seen[t0] = true
		}
	}
	for _, r := range []string{RefuseVersion, RefusePassword, RefuseFull, RefuseBlocked, RefuseBusy, RefuseName, RefuseMalformed, RefuseShutdown} {
		if LinkRefusalText[r] == "" {
			t.Fatalf("no text for %q", r)
		}
	}
	if LinkMaxPlayers < LinkDefaultPlayers {
		t.Fatal("player cap below the default")
	}
}

// The handshake messages survive JSON (bytes as base64).
func TestLinkHandshakeJSON(t *testing.T) {
	a := LinkAuth{ClientNonce: []byte{1, 2, 3}, MAC: []byte{0xff}, AdventureKey: "0123456789abcdef"}
	b, err := Encode(LAuth, a)
	if err != nil {
		t.Fatal(err)
	}
	var env Envelope
	if err := json.Unmarshal(b, &env); err != nil {
		t.Fatal(err)
	}
	var back LinkAuth
	if err := json.Unmarshal(env.D, &back); err != nil || !reflect.DeepEqual(back, a) {
		t.Fatalf("auth %s → %+v %v", b, back, err)
	}
	if !strings.Contains(string(b), `"clientNonce":"AQID"`) {
		t.Fatalf("bytes are not base64: %s", b)
	}
}
