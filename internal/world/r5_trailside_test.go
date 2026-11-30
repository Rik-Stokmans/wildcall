package world

import (
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// [R5] A beginner walking the Greenhollow Trail from the cabin to the Woodland
// Entrance in spring passes at least three kinds of plant that can be picked then
// (nettle, elder flowers, wild garlic, water mint, pine tips), within 10 m of the tread.
func TestTrailsideSpringForage(t *testing.T) {
	spring := map[core.VegKind]bool{core.VegNettle: true, core.VegElder: true, core.VegWildGarlic: true, core.VegWaterMint: true, core.VegYoungPine: true}
	for seed := int64(1); seed <= 12; seed++ {
		w := New(seed * 7919)
		var pts []core.Vec3
		for _, tr := range w.hl.trails {
			if tr.ID == "main" {
				pts = tr.Points
			}
		}
		cabin, _ := w.POI("cabin")
		we, _ := w.POI("woodland_entrance")
		near := func(p core.Vec3) int {
			bi := 0
			for i, q := range pts {
				if q.DistXZ(p) < pts[bi].DistXZ(p) {
					bi = i
				}
			}
			return bi
		}
		ia, ib := near(cabin.Pos), near(we.Pos)
		if ia > ib {
			ia, ib = ib, ia
		}
		kinds := map[core.VegKind]int{}
		for _, f := range w.ForageNear(cabin.Pos.X, cabin.Pos.Z, 600) {
			if !spring[f.Veg.Kind] {
				continue
			}
			for i := ia; i <= ib; i++ {
				if pts[i].DistXZ(f.Veg.Pos) < 10 {
					kinds[f.Veg.Kind]++
					break
				}
			}
		}
		if len(kinds) < 3 {
			t.Errorf("seed %d: %d spring kinds beside the trail from the cabin to the entrance (%v), want 3+", seed*7919, len(kinds), kinds)
		}
		if seed <= 2 {
			t.Logf("seed %d: trail %d points, %v", seed*7919, ib-ia, kinds)
		}
	}
}
