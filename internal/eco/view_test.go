package eco

import (
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// [R1] Seeing is the payoff (Phase 3, round 8, lead decision b): birds near someone
// who stands still work their way into view. Measured on real worlds: of the birds
// within 30 m of a still watcher, the share in clear view (terrain, crowns, trunks
// and the perch's own cover, as the clarity model counts them) after 0, 30 and 60
// s; and of the moves birds within 25 m make after 30 s of waiting, the share that
// land in clear view. Drawing into view is compared with it switched off.

type viewTally struct{ n, clear int }

func (v viewTally) share() float64 {
	if v.n == 0 {
		return 0
	}
	return float64(v.clear) / float64(v.n)
}

type viewMeasure struct {
	at, atSk     [3]viewTally // t = 0, 30, 60 s: non-skulkers, skulkers
	land, landSk viewTally    // moves within 25 m after 30 s of waiting
}

func measureView(t *testing.T, seeds []string, pois []string, hours []float32) viewMeasure {
	var m viewMeasure
	for _, seed := range seeds {
		_, w, spp := realSim(t, seed)
		for _, id := range pois {
			poi, ok := w.POI(id)
			if !ok {
				continue
			}
			for _, hr := range hours {
				s := New(w, spp, int64(len(seed))*31+int64(hr)+int64(len(id)))
				obs := stillObserver(w, poi.Pos.Add(core.V(6, 0, 6)))
				obs.Still = 0
				e := envAt(1, hr)
				wasMoving := map[uint32]bool{}
				from := map[uint32]core.Vec3{}
				for k := 0; k <= 600; k++ {
					s.Step(0.1, e, obs)
					obs.Still += 0.1
					e = advanceEnv(e, 0.1/60)
					sample := k == 0 || k == 300 || k == 600
					for j := range s.birds {
						b := &s.birds[j]
						if !b.alive {
							continue
						}
						d := b.pos.DistXZ(obs.Pos)
						sk := s.prof[b.sp].skulk >= 0.6
						if sample && d <= 30 && !b.moving && !b.airborne() {
							a := &m.at[k/300]
							if sk {
								a = &m.atSk[k/300]
							}
							a.n++
							if clearFrom(s, b, obs.Pos) {
								a.clear++
							}
						}
						if !wasMoving[b.id] && b.moving {
							from[b.id] = b.pos
						}
						if k > 300 && d <= 25 && wasMoving[b.id] && !b.moving && b.mode != mAway && !b.airborne() &&
							b.pos.DistXZ(from[b.id]) > 1.5 && b.mode != mNest {
							a := &m.land
							if sk {
								a = &m.landSk
							}
							a.n++
							if clearFrom(s, b, obs.Pos) {
								a.clear++
							}
						}
						wasMoving[b.id] = b.moving
					}
				}
			}
		}
	}
	return m
}

// clearFrom: the bird is in clear view of an eye at eye (the field clarity model's
// sight line: terrain and crowns, trunks, and its perch's cover by its skulking).
func clearFrom(s *Sim, b *bird, eye core.Vec3) bool {
	if b.flags&core.FlagHidden != 0 {
		return false
	}
	occ := clamp(s.t.Occlusion(eye, b.pos), 0, 1)
	if tt, ok := s.t.(trunkSight); ok {
		occ = max32(occ, clamp(tt.TrunkOcclusion(eye, b.pos.Add(core.V(0, viewTrunkY, 0))), 0, 1))
	}
	hide := clamp(b.cover, 0, 1) * (0.3 + 0.62*s.prof[b.sp].skulk)
	return (1-occ)*(1-0.9*hide) >= inViewAt
}

func TestBirdsWorkTheirWayIntoView(t *testing.T) {
	if testing.Short() {
		t.Skip("real worlds")
	}
	seeds := []string{"meadow", "harrow", "fern"}
	pois := []string{"woodland_entrance", "old_oak", "fern_valley", "creekside", "meadow_clearing", "cabin"}
	hours := []float32{7, 10}
	viewOff = true
	off := measureView(t, seeds, pois, hours)
	viewOff = false
	on := measureView(t, seeds, pois, hours)
	for i := range on.at {
		t.Logf("t=%2d s, within 30 m in clear view: non-skulkers %.0f%% -> %.0f%% (n=%d), skulkers %.0f%% -> %.0f%% (n=%d)",
			i*30, 100*off.at[i].share(), 100*on.at[i].share(), on.at[i].n, 100*off.atSk[i].share(), 100*on.atSk[i].share(), on.atSk[i].n)
	}
	t.Logf("moves within 25 m after 30 s still, landing in clear view: non-skulkers %.0f%% -> %.0f%% (n=%d), skulkers %.0f%% -> %.0f%% (n=%d)",
		100*off.land.share(), 100*on.land.share(), on.land.n, 100*off.landSk.share(), 100*on.landSk.share(), on.landSk.n)
	if on.land.n < 15 || on.at[1].n < 20 {
		t.Fatalf("too few birds measured (%d moves, %d at 30 s)", on.land.n, on.at[1].n)
	}
	if on.land.share() < 0.8 {
		t.Errorf("after 30 s of waiting only %.0f%% of non-skulkers' moves land in clear view (want 80%%)", 100*on.land.share())
	}
	if on.at[1].share() < 0.8 || on.at[2].share() < 0.8 {
		t.Errorf("non-skulkers in clear view after 30/60 s: %.0f%%/%.0f%% (want 80%%)", 100*on.at[1].share(), 100*on.at[2].share())
	}
	if on.at[2].share() <= off.at[2].share() || on.atSk[2].share() <= off.atSk[2].share() {
		t.Errorf("waiting brings no more birds into view than before (%.2f/%.2f vs %.2f/%.2f)",
			on.at[2].share(), on.atSk[2].share(), off.at[2].share(), off.atSk[2].share())
	}
	if on.at[0].share() > off.at[0].share()+0.05 {
		t.Errorf("birds are in view before anyone has waited (%.2f vs %.2f): the draw must come from waiting", on.at[0].share(), off.at[0].share())
	}
}

// A bird nobody is waiting for is not drawn anywhere: no watch, no pull.
func TestNoDrawWithoutAWatcher(t *testing.T) {
	s, _ := newTestSim(5, nil)
	env := envAt(1, 9)
	for i := 0; i < 600; i++ {
		s.Step(0.1, env, core.Observer{})
	}
	for i := range s.birds {
		if b := &s.birds[i]; b.alive && (b.watch != 0 || s.watched(b) != 0) {
			t.Fatalf("bird %d watched %.1f with nobody about", b.id, b.watch)
		}
	}
}

// The state says what the bird sits on, so the clue's habitat word is where it is.
func TestStateCarriesPerch(t *testing.T) {
	s, _ := newTestSim(7, nil)
	env := envAt(1, 9)
	for i := 0; i < 300; i++ {
		s.Step(0.1, env, core.Observer{})
	}
	n := 0
	for i := range s.birds {
		b := &s.birds[i]
		if !b.alive {
			continue
		}
		st := b.state()
		if b.moving || b.airborne() {
			if st.Perch != 0 {
				t.Fatalf("bird in the air reports perch %d", st.Perch)
			}
			continue
		}
		if st.Perch != uint8(b.destKind)+1 {
			t.Fatalf("perch %d, sits on kind %d", st.Perch, b.destKind)
		}
		n++
	}
	if n == 0 {
		t.Fatal("no perched bird")
	}
}
