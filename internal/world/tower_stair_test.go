package world

import (
	"math"
	"testing"
)

// [integration] The Old Watchtower's stair (client towerLayout: local +Z behind the
// tower, its foot 10-13.5 m out) must meet the ground. The tower stands on a rise; before
// the stair pad the ground there fell away and left the bottom step up to 3 m in the air,
// so the page on the platform could not be reached (friend checklist item 8).
func TestWatchtowerStairMeetsTheGround(t *testing.T) {
	for seed := int64(1); seed <= 20; seed++ {
		w := New(seed * 7919)
		p, ok := w.POI("old_watchtower")
		if !ok {
			t.Fatalf("seed %d: no Old Watchtower", seed)
		}
		yaw := float64(p.Yaw)
		for lz := 4.0; lz <= 13.5; lz += 0.5 {
			// props/logic.js localToWorld(x, z, yaw, 0, lz)
			x := float64(p.Pos.X) - lz*math.Sin(yaw)
			z := float64(p.Pos.Z) + lz*math.Cos(yaw)
			h := float64(w.HeightAt(float32(x), float32(z)))
			if d := h - float64(p.Pos.Y); math.Abs(d) > 0.3 {
				t.Errorf("seed %d: ground %.2f m off the tower base %.1f m along the stair", seed, d, lz)
				break
			}
		}
	}
}
