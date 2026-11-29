package world

import (
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// Phase 3 (P4): the home creek is lined with water mint (15 or more plants within
// 450 m of the cabin in every world), and the plants behind the three starting
// recipes (young pine for Pine-Tip Tea, water mint, nettle) all grow at home, so the
// starting recipes can be made in the first spring. (Which seasons a plant bears in
// is content's; content's tests check that pine tips, water mint and nettles bear in
// spring.)
func TestHomeCreekWaterMint(t *testing.T) {
	for seed := int64(1); seed <= 12; seed++ {
		w := New(seed * 7919)
		cabin, _ := w.POI("cabin")
		got := map[core.VegKind]int{}
		for _, f := range w.ForageNear(cabin.Pos.X, cabin.Pos.Z, 450) {
			got[f.Veg.Kind]++
		}
		if got[core.VegWaterMint] < 15 {
			t.Errorf("seed %d: %d water mint plants within 450 m of the cabin, want 15+", seed*7919, got[core.VegWaterMint])
		}
		for _, k := range []core.VegKind{core.VegYoungPine, core.VegNettle} {
			if got[k] < 2 {
				t.Errorf("seed %d: %d of %v near home", seed*7919, got[k], k)
			}
		}
		if seed == 1 {
			t.Logf("seed %d: water mint %d, young pine %d, nettle %d", seed*7919, got[core.VegWaterMint], got[core.VegYoungPine], got[core.VegNettle])
		}
	}
}
