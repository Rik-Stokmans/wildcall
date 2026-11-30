package game

import (
	"encoding/json"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// [R7] The world holds still while a blocking screen is open (pause.go).

// birdSpots maps every simulated bird near the player to its position.
func birdSpots(h *harness) map[uint32]core.Vec3 {
	out := map[uint32]core.Vec3{}
	for _, b := range h.s.sim.Near(h.s.eye(), 300, nil) {
		out[b.ID] = b.Pos
	}
	return out
}

func lastEnv(t *testing.T, ms []outMsg) (proto.EnvMsg, bool) {
	t.Helper()
	d, ok := lastOf(ms, proto.SEnv)
	if !ok {
		return proto.EnvMsg{}, false
	}
	var e proto.EnvMsg
	if err := json.Unmarshal(d, &e); err != nil {
		t.Fatal(err)
	}
	return e, true
}

func TestPauseHoldsTheWorldDuringADialogue(t *testing.T) {
	h := newHarness(t, true)
	h.standNear("npc_mara", 2)
	h.tick(30) // the world is running: birds about, the clock moving

	// A drink with 20 real seconds left.
	until := h.s.gameHours() + 20*24/float64(h.s.clock.DayLen())
	h.s.p.Buffs = append(h.s.p.Buffs, proto.Buff{Item: "pine_tip_tea", Name: "Pine-Tip Tea", Slot: "drink", Until: until, Hours: 0.2})

	h.take()
	h.send(proto.CInteract, proto.Interact{POI: "npc_mara"})
	if _, ok := lastOf(h.take(), proto.SDialog); !ok {
		t.Fatal("Mara did not answer")
	}
	h.send(proto.CPause, proto.PauseMsg{Paused: true, Screen: "dialog"})
	if e, ok := lastEnv(t, h.take()); !ok || !e.Paused {
		t.Fatalf("the pause was not told to the client at once: %+v %v", e, ok)
	}

	hours, now, birds := h.s.gameHours(), h.s.now, birdSpots(h)
	if len(birds) == 0 {
		t.Fatal("no birds near Mara to watch")
	}
	// 60 real seconds of dialogue; the client renews the pause every 5 s.
	sawEnv := 0
	for i := 0; i < 600; i++ {
		if i%50 == 0 {
			h.send(proto.CPause, proto.PauseMsg{Paused: true, Screen: "dialog"})
		}
		h.tick(1)
		if e, ok := lastEnv(t, h.take()); ok {
			sawEnv++
			if !e.Paused {
				t.Fatalf("an env during the pause did not say paused: %+v", e)
			}
		}
	}
	if sawEnv < 50 {
		t.Errorf("env kept flowing only %d times in 60 s", sawEnv)
	}
	if got := h.s.gameHours(); got != hours {
		t.Errorf("game clock advanced during the dialogue: %.4f → %.4f h", hours, got)
	}
	if h.s.now != now {
		t.Errorf("session timers advanced: %.2f → %.2f", now, h.s.now)
	}
	if len(h.s.p.Buffs) != 1 {
		t.Fatalf("the drink wore off during the dialogue: %+v", h.s.p.Buffs)
	}
	after := birdSpots(h)
	for id, p := range birds {
		if q, ok := after[id]; ok && q != p {
			t.Fatalf("bird %d moved during the dialogue: %v → %v", id, p, q)
		}
	}

	// The dialogue closes: everything runs again.
	h.send(proto.CPause, proto.PauseMsg{Paused: false})
	if e, ok := lastEnv(t, h.take()); !ok || e.Paused {
		t.Fatalf("the end of the pause was not told at once: %+v %v", e, ok)
	}
	h.tick(300)
	if got := h.s.gameHours(); got <= hours+0.25 {
		t.Errorf("clock did not run after the pause: %.4f → %.4f h", hours, got)
	}
	if len(h.s.p.Buffs) != 0 {
		t.Errorf("the drink should have worn off 20 s after the pause: %+v", h.s.p.Buffs)
	}
	moved := false
	for id, p := range birds {
		if q, ok := birdSpots(h)[id]; ok && q != p {
			moved = true
		}
	}
	if !moved {
		t.Error("no bird moved in the 30 s after the pause")
	}
}

func TestPauseLapsesWithoutRenewal(t *testing.T) {
	h := newHarness(t, true)
	h.standNear("cabin", 6)
	h.tick(10)
	h.send(proto.CPause, proto.PauseMsg{Paused: true, Screen: "journal"})
	hours := h.s.gameHours()
	h.tick(10 * (pauseLease - 1))
	if !h.s.Paused() || h.s.gameHours() != hours {
		t.Fatal("the pause should hold for its lease")
	}
	h.take()
	h.tick(20)
	if h.s.Paused() {
		t.Fatal("a pause nobody renewed must lapse")
	}
	if e, ok := lastEnv(t, h.take()); !ok || e.Paused {
		t.Fatalf("the lapse was not told to the client: %+v %v", e, ok)
	}
	if h.s.gameHours() <= hours {
		t.Error("the clock did not run again after the lapse")
	}
}

func TestNewConnectionIsNeverPaused(t *testing.T) {
	h := newHarness(t, true)
	h.standNear("cabin", 6)
	h.send(proto.CPause, proto.PauseMsg{Paused: true, Screen: "menu"})
	if !h.s.Paused() {
		t.Fatal("pause was not taken")
	}
	h.s.Attach(h.out)
	if h.s.Paused() {
		t.Fatal("a new connection must start unpaused")
	}
	h.send(proto.CHello, proto.Hello{Name: "Tester"})
	h.send(proto.CPause, proto.PauseMsg{Paused: true})
	h.send(proto.CHello, proto.Hello{Name: "Tester"})
	if h.s.Paused() {
		t.Fatal("hello must start unpaused")
	}
}

func TestRestStillAdvancesTimeWhilePaused(t *testing.T) {
	h := newHarness(t, true)
	h.standNear("cabin", 4)
	h.tick(5)
	h.send(proto.CPause, proto.PauseMsg{Paused: true, Screen: "base"})
	before := h.s.clock.Env().Time
	target := float32(int(before) + 3) // three hours later, on the hour
	if target >= 24 {
		target -= 24
	}
	h.take()
	h.send(proto.CCabin, proto.CabinAction{Action: "rest", Until: target})
	if e, ok := hasError(h.take()); ok {
		t.Fatalf("rest refused: %s", e)
	}
	if got := h.s.clock.Env().Time; got < target-0.01 || got > target+0.01 {
		t.Fatalf("rest at the cabin should still move the clock: %.2f → %.2f (want %.2f)", before, got, target)
	}
	if !h.s.Paused() {
		t.Error("resting must not end the pause (the cabin screen is still open)")
	}
}
