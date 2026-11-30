package world

import (
	"math"
	"testing"
)

// [R5] A world that does not lie: the Old Watchtower's stair faces the way a player
// comes (the cabin), a worn path leads to its foot, the tower is not marked on the map
// before it is found, and no signpost stands inside the Woodland Entrance arch.
func TestOldWatchtowerStairFacesTheCabin(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		w := New(seed * 7919)
		tw, _ := w.POI("old_watchtower")
		cabin, _ := w.POI("cabin")
		yaw := float64(tw.Yaw)
		// local +Z (the stair) in world space: (-sin yaw, cos yaw)
		sx, sz := -math.Sin(yaw), math.Cos(yaw)
		cx, cz := float64(cabin.Pos.X-tw.Pos.X), float64(cabin.Pos.Z-tw.Pos.Z)
		l := math.Hypot(cx, cz)
		if dot := (sx*cx + sz*cz) / l; dot < math.Cos(10*math.Pi/180) {
			t.Errorf("seed %d: the stair points %.0f degrees away from the cabin", seed, math.Acos(dot)*180/math.Pi)
		}
		if tw.Data["unmarked"] != "1" {
			t.Errorf("seed %d: the Old Watchtower is marked on the map before it is found", seed)
		}
		// a faint worn path ends at the stair foot
		fx, fz := float64(tw.Pos.X)+sx*towerPathFoot, float64(tw.Pos.Z)+sz*towerPathFoot
		found := false
		for _, s := range w.hl.ov.segs {
			if !s.hidden {
				continue
			}
			if d, _ := distSeg(fx, fz, s.ax, s.az, s.bx, s.bz); d < 0.5 {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("seed %d: no worn path reaches the stair foot", seed)
		}
	}
}

func TestSignpostsKeepClearOfTheArchAndTheStall(t *testing.T) {
	// arch half-span with its beam (2.4 m) + the longest painted arm (1.85 m) + room
	const clear = 4.8
	for seed := int64(1); seed <= 20; seed++ {
		w := New(seed * 7919)
		for _, id := range homeSigns {
			s, ok := w.POI(id)
			if !ok {
				t.Fatalf("seed %d: no %s", seed, id)
			}
			for _, other := range []string{"woodland_entrance", "shop_finn", "npc_finn"} {
				o, _ := w.POI(other)
				if d := s.Pos.DistXZ(o.Pos); d < clear {
					t.Errorf("seed %d: %s stands %.1f m from %s", seed, id, d, other)
				}
			}
		}
	}
}

// [R5] The ground around the Old Watchtower's stair foot can be walked up: from the
// foot outwards along the headings within 60 degrees of the worn path, no stretch of
// the first 16 m is steeper than the controller allows (grade 0.62, checked
// over 1 m steps). Other headings (the far side of the rise) are counted and logged:
// Before this round (blend 6 m): 109 steep headings within 20 m over 20 worlds,
// steepest metre 1.37; now 5 (natural banks 18-20 m out), steepest 0.67.
func TestOldWatchtowerStairFootIsWalkable(t *testing.T) {
	worst, steep := 0.0, 0
	for seed := int64(1); seed <= 20; seed++ {
		w := New(seed * 7919)
		tw, _ := w.POI("old_watchtower")
		yaw := float64(tw.Yaw)
		sx, sz := -math.Sin(yaw), math.Cos(yaw)
		fx, fz := float64(tw.Pos.X)+sx*13, float64(tw.Pos.Z)+sz*13
		for i := 0; i < 12; i++ {
			a := float64(i) * math.Pi / 6
			dx, dz := math.Sin(a), math.Cos(a)
			// skip headings that run back under the tower itself
			if dx*sx+dz*sz < -0.5 {
				continue
			}
			prev := float64(w.HeightAt(float32(fx), float32(fz)))
			for d := 1.0; d <= 16; d++ {
				h := float64(w.HeightAt(float32(fx+dx*d), float32(fz+dz*d)))
				if g := math.Abs(h - prev); g > worst {
					worst = g
				}
				if g := math.Abs(h - prev); g > 0.62 && h > 0.5 {
					steep++
					if dx*sx+dz*sz < 0.5 {
						break // not towards the path: counted, not required
					}
					t.Errorf("seed %d: heading %d, %.0f m from the stair foot: grade %.2f", seed*7919, i*30, d, g)
					break
				}
				prev = h
			}
		}
	}
	t.Logf("steepest metre within 16 m of the stair foot: %.2f; steep headings: %d", worst, steep)
}
