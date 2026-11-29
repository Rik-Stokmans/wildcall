package eco

import (
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// Phase 3 (P4): a hide pays back into birding. The session folds a hide into the
// observer (stealth x0.3, settle x2, noise x0.3) and keeps a feeding tray stocked
// in front of the Creek Hide's slit (see game/tick.go); these tests replay that on
// the real world and catalog.

// hideSetup is the Creek Hide with the session's feeder in front of it, as
// game.hideFeederSpot places it (game/tick.go).(game/tick.go).
func hideSetup(t *testing.T, seed string) (*Sim, core.Vec3) {
	t.Helper()
	s, w, _ := realSim(t, seed)
	hide, ok := w.POI("hide_creek")
	if !ok {
		t.Fatal("no hide_creek POI")
	}
	pos := hide.Pos
	pos.Y = max32(pos.Y, w.HeightAt(pos.X, pos.Z))
	for d := float32(7); d >= 3; d-- {
		f := pos.Add(core.HeadingDir(hide.Yaw).Scale(d))
		if g := w.HeightAt(f.X, f.Z); g > 0.05 {
			f.Y = g + 1.2
			s.AddLure(core.Lure{Pos: f, Kind: "feeder", TTL: 1e9, Radius: 70}) // game.hideFeederRadius
			break
		}
	}
	return s, pos
}

// Standing still in the Creek Hide on a spring morning, birds come to feed within
// 10 m of it within five minutes.
func TestBirdsFeedCloseToTheHide(t *testing.T) {
	for _, seed := range []string{"meadow", "harrow", "fern", "wren", "x1", "x2", "x3", "x4"} {
		s, pos := hideSetup(t, seed)
		obs := observerAt(pos)
		obs.Still, obs.Move = 100, "still"
		obs.Stealth, obs.Settle = 0.3, 2
		e := envAt(1, 8)
		close := map[uint32]bool{}
		var buf []core.BirdState
		for k := 0; k < 3000; k++ { // 5 real minutes
			s.Step(0.1, e, obs)
			e = advanceEnv(e, 0.1/100)
			if k%10 != 0 {
				continue
			}
			for _, b := range s.Near(obs.Pos, 25, buf[:0]) {
				if (b.Act == core.ActFeeding || b.Act == core.ActForaging) && b.Pos.DistXZ(obs.Pos) <= 10 {
					close[b.ID] = true
				}
			}
		}
		t.Logf("seed %s: %d birds fed within 10 m of the hide", seed, len(close))
		if len(close) == 0 {
			t.Errorf("seed %s: no bird fed within 10 m of the Creek Hide in 5 minutes", seed)
		}
	}
}

// Moving about inside the hide (stepping to the slit, shifting along the bench)
// scares off far fewer birds than the same movements in the open.
func TestHideConcealsMovement(t *testing.T) {
	total := [2]int{}
	for _, seed := range []string{"meadow", "harrow", "fern", "wren"} {
		for i, st := range []float32{1, hideStealthForTest} {
			s, pos := hideSetup(t, seed)
			e := envAt(1, 8)
			still := observerAt(pos)
			still.Still, still.Move, still.Stealth = 100, "still", st
			for k := 0; k < 600; k++ { // a minute to settle in
				s.Step(0.1, e, still)
			}
			for k := 0; k < 1200; k++ { // two minutes of pacing
				dir := float32(1)
				if (k/30)%2 == 1 {
					dir = -1
				}
				o := observerAt(pos.Add(core.V(dir*0.8, 0, 0)))
				o.Move, o.Speed, o.Vel, o.Stealth = "walk", 1.2, core.V(dir*1.2, 0, 0), st
				for _, ev := range s.Step(0.1, e, o) {
					if ev.Kind == core.EvFlush && ev.Pos.DistXZ(pos) < 40 {
						total[i]++
					}
				}
			}
		}
	}
	t.Logf("flushes within 40 m while pacing: open %d, in the hide %d", total[0], total[1])
	if total[1]*2 > total[0] || total[0] == 0 {
		t.Errorf("the hide does not conceal movement: %d flushes in the open, %d in the hide", total[0], total[1])
	}
}

const hideStealthForTest = 0.3 // game.hideStealth
