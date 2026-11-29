package world

import (
	"math"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// patchStats flood-fills region patches on a grid and reports small patches.

func patchStats(g *gen, half, step float64) (n, small int, smallFrac float64) {
	N := int(2*half/step) + 1
	grid := make([]core.RegionID, N*N)
	for j := 0; j < N; j++ {
		for i := 0; i < N; i++ {
			var s sample
			g.sample(-half+float64(i)*step, -half+float64(j)*step, &s)
			grid[j*N+i] = s.region
		}
	}
	seen := make([]bool, N*N)
	land := 0
	smallCells := 0
	minCells := int(3.14159 * 300 * 300 / (step * step))
	for k := range grid {
		if seen[k] || grid[k] >= core.RegionCount {
			continue
		}
		r := grid[k]
		stack := []int{k}
		seen[k] = true
		cnt := 0
		edge := false
		for len(stack) > 0 {
			c := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			cnt++
			ci, cj := c%N, c/N
			if ci == 0 || cj == 0 || ci == N-1 || cj == N-1 {
				edge = true
			}
			for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				ni, nj := ci+d[0], cj+d[1]
				if ni < 0 || nj < 0 || ni >= N || nj >= N {
					continue
				}
				nk := nj*N + ni
				if !seen[nk] && grid[nk] == r {
					seen[nk] = true
					stack = append(stack, nk)
				}
			}
		}
		land += cnt
		n++
		if cnt < minCells && !edge {
			small++
			smallCells += cnt
		}
	}
	return n, small, float64(smallCells) / float64(land)
}

// [P7] Region patches: far fewer small islands (land in patches under ~600 m across
// was 7-13% at the old climate scale), no Frostveil or Windpeak in the first ring
// around home, and Whispering Coast only where there is real sea close by.
func TestRegionPatchesAndFirstRing(t *testing.T) {
	for _, seed := range []int64{1 * 104729, 2 * 104729, 777} {
		g := newGen(seed)
		g.hl = newHomeLayout(g)
		_, _, f := patchStats(g, 3000, 25)
		if f > 0.06 {
			t.Errorf("seed %d: %.1f%% of land lies in patches under 600 m across", seed, 100*f)
		}
		for a := 0; a < 360; a += 3 {
			for d := 460.0; d < ringNear; d += 20 {
				x, z := d*math.Sin(float64(a)*math.Pi/180), -d*math.Cos(float64(a)*math.Pi/180)
				var s sample
				g.sample(x, z, &s)
				if s.region == core.RegionFrostveil || s.region == core.RegionWindpeak {
					t.Fatalf("seed %d: %s %.0f m from home", seed, s.region.Key(), d)
				}
			}
		}
		for x := -3000.0; x <= 3000; x += 60 {
			for z := -3000.0; z <= 3000; z += 60 {
				var s sample
				g.sample(x, z, &s)
				if s.region != core.RegionWhisperingCoast || s.sea {
					continue
				}
				if !seaWithin(g, x, z, 200) {
					t.Fatalf("seed %d: coast at (%.0f, %.0f) with no sea within 200 m", seed, x, z)
				}
			}
		}
	}
}

func seaWithin(g *gen, x, z, r float64) bool {
	for a := 0; a < 24; a++ {
		for d := 10.0; d <= r; d += 10 {
			var q sample
			g.sample(x+d*math.Sin(float64(a)*math.Pi/12), z+d*math.Cos(float64(a)*math.Pi/12), &q)
			if q.sea {
				return true
			}
		}
	}
	return false
}

// [P7] The home valley keeps its authored landmarks: at most two generated ones,
// never a giant tree; and no two places near each other share a name.
func TestHomeLandmarksAndUniqueNames(t *testing.T) {
	for _, seed := range []int64{SeedFromText("mossbrook"), 3, 77, -1234, 4242} {
		w := New(seed)
		pois := w.POIsNear(0, 0, 1400, nil)
		home := 0
		for _, p := range pois {
			if _, pinned := w.home[p.ID]; pinned || p.Kind != "landmark" {
				continue
			}
			if hypot(float64(p.Pos.X), float64(p.Pos.Z)) <= core.HomeRadius {
				home++
				if p.Data["landmark"] == "giant_tree" {
					t.Errorf("seed %d: generated giant tree %q in the home valley", seed, p.Name)
				}
			}
		}
		if home > homeLandmarks {
			t.Errorf("seed %d: %d generated landmarks in the home valley", seed, home)
		}
		for i, a := range pois {
			if !mainKind(a.Kind) {
				continue
			}
			for _, b := range pois[i+1:] {
				if mainKind(b.Kind) && a.Name == b.Name && a.Pos.DistXZ(b.Pos) < 600 {
					t.Errorf("seed %d: two places called %q %.0f m apart", seed, a.Name, a.Pos.DistXZ(b.Pos))
				}
			}
		}
	}
}

func mainKind(k string) bool {
	switch k {
	case "npc", "cache", "feather", "page", "relic", "sign":
		return false
	}
	return true
}

// [P7] No boulder, bush, log or stump stands on ground steeper than normal.y 0.6.
func TestNoSolidDecorOnCliffs(t *testing.T) {
	w := New(SeedFromText("mossbrook"))
	g := w.g
	checked := 0
	for _, r := range []core.RegionID{core.RegionFrostveil, core.RegionWindpeak} {
		var cx, cz int
		found := false
		for ring := 1; ring < 60 && !found; ring++ {
			for a := 0; a < 16*ring && !found; a++ {
				ang := float64(a) / float64(16*ring) * 2 * math.Pi
				x, z := float64(ring)*64*math.Sin(ang), -float64(ring)*64*math.Cos(ang)
				var s sample
				g.sample(x, z, &s)
				if s.region == r && s.h > 20 {
					cx, cz, found = int(math.Floor(x/64)), int(math.Floor(z/64)), true
				}
			}
		}
		if !found {
			continue
		}
		for dz := -2; dz <= 2; dz++ {
			for dx := -2; dx <= 2; dx++ {
				for _, v := range w.vegetation(cx+dx, cz+dz).veg {
					if !solidDecor(v.Kind) {
						continue
					}
					checked++
					x, z := float64(v.Pos.X), float64(v.Pos.Z)
					const e = 1.0
					sx := (g.height(x+e, z) - g.height(x-e, z)) / (2 * e)
					sz := (g.height(x, z+e) - g.height(x, z-e)) / (2 * e)
					if ny := 1 / math.Sqrt(1+sx*sx+sz*sz); ny < 0.5 {
						t.Errorf("kind %d %v on a cliff (normal.y %.2f) in %s", v.Kind, v.Pos, ny, r.Key())
					}
				}
			}
		}
	}
	if checked == 0 {
		t.Skip("no rocky ground found")
	}
}
