package world

import (
	"math"
	"testing"
)

// [S4] Mara stands on the porch off the door line, facing the trail: a player who
// comes up the path (from the spawn) reaches her before the door point.
func TestMaraStandsOffTheDoorLine(t *testing.T) {
	for seed := int64(1); seed <= 12; seed++ {
		w := New(seed * 7919)
		cabin, _ := w.POI("cabin")
		mara, _ := w.POI("npc_mara")
		fx, fz := headingDir(float64(cabin.Yaw))
		px, pz := -fz, fx
		dx, dz := float64(mara.Pos.X-cabin.Pos.X), float64(mara.Pos.Z-cabin.Pos.Z)
		out, side := dx*fx+dz*fz, dx*px+dz*pz
		if out < 2.7 || out > 4.2 {
			t.Errorf("seed %d: Mara %.2f m out from the cabin, want on the porch (2.7-4.2)", seed, out)
		}
		if math.Abs(side) < 1.6 || math.Abs(side) > 3.0 {
			t.Errorf("seed %d: Mara %.2f m off the door line, want 1.6-3.0", seed, side)
		}
		// She faces outwards, towards the approach.
		mfx, mfz := headingDir(float64(mara.Yaw))
		if mfx*fx+mfz*fz < 0.7 {
			t.Errorf("seed %d: Mara does not face the trail", seed)
		}
	}
}
