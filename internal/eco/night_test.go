package eco

import (
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// Phase 3 (P4): the night has voices. Standing still by the Old Oak at 22:00 on a
// spring night, an owl hoots within earshot (250 m, the hoot's reach) within two
// real minutes, on every seed tried; the night is not silent.
func TestOwlHootsByTheOldOakAtNight(t *testing.T) {
	for _, seed := range []string{"meadow", "harrow", "fern", "wren", "alpha", "oak", "x4", "x6", "x7"} {
		s, w, spp := realSim(t, seed)
		owl := speciesIndex(t, spp, "tawny_owl")
		oak, ok := w.POI("old_oak")
		if !ok {
			t.Fatal("no old_oak POI")
		}
		obs := stillObserver(w, oak.Pos)
		// Arrive at dusk and wait for the night (a 40-minute day: 100 s per game hour).
		e := envAt(1, 20)
		for ; e.Time < 22; e = advanceEnv(e, 0.1/100) {
			s.Step(0.1, e, obs)
		}
		first := float32(-1)
		for tt := float32(0); tt < 120 && first < 0; tt += 0.1 {
			for _, ev := range s.Step(0.1, e, obs) {
				if ev.Kind == core.EvCall && ev.Species == owl && ev.Pos.Dist(obs.Pos) < 250 {
					first = tt
				}
			}
			e = advanceEnv(e, 0.1/100)
		}
		if first < 0 {
			t.Errorf("seed %s: no owl heard within 250 m of the Old Oak in 2 minutes after 22:00", seed)
		} else {
			t.Logf("seed %s: first hoot after %.0f s", seed, first)
		}
	}
}

// A night bird roosting when its active phase begins leaves the roost within
// wakeMax seconds, instead of sleeping on through a 90-240 s roost bout.
func TestNightBirdWakesAtDusk(t *testing.T) {
	s, w, spp := realSim(t, "meadow")
	owl := speciesIndex(t, spp, "tawny_owl")
	if !s.prof[owl].nocturnal {
		t.Fatal("the tawny owl is not marked nocturnal")
	}
	for i := range spp {
		if i != owl && s.prof[i].nocturnal && spp[i].Behavior.Activity[core.PhaseMidday] > 0.2 {
			t.Errorf("%s is marked nocturnal", spp[i].ID)
		}
	}
	oak, _ := w.POI("old_oak")
	obs := stillObserver(w, oak.Pos)
	day := envAt(1, 15)
	for k := 0; k < 30; k++ {
		s.Step(0.1, day, obs)
	}
	// Put every owl to roost with a long timer, as in the afternoon.
	var ids []uint32
	for i := range s.birds {
		b := &s.birds[i]
		if b.alive && int(b.sp) == owl && !b.moving {
			b.mode, b.act, b.timer = mRoost, core.ActRoosting, 240
			ids = append(ids, b.id)
		}
	}
	if len(ids) == 0 {
		t.Fatal("no owls near the oak")
	}
	night := envAt(1, 23)
	for k := 0; k < int(wakeMax/0.1)+20; k++ {
		s.Step(0.1, night, obs)
	}
	for _, id := range ids {
		if b := s.find(id); b != nil && b.mode == mRoost && b.timer > wakeMax {
			t.Errorf("owl %d still roosting at 23:00 with %.0f s to go", id, b.timer)
		}
	}
}

func speciesIndex(t *testing.T, spp []core.Species, id string) int {
	t.Helper()
	for i := range spp {
		if spp[i].ID == id {
			return i
		}
	}
	t.Fatalf("no species %s", id)
	return -1
}
