package field

import (
	"math/rand/v2"
	"sort"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/species"
)

// [S2] Naming a bird by ear must be learnable: after one well-heard phrase (F held:
// pitch, pattern and habitat on the card) the candidate table should usually be short
// and led by the true bird. soundIDMeasure simulates many such hearings of every
// species in the real catalog and reports how the table does.

type soundIDStats struct {
	cases       int
	top         int // true species leads the table
	sure        int // true species >= 60 %
	missing     int // true species not shown at all
	shown       []int
	medianShown float64
}

// hearOnce is the evidence one focused hearing gives: the call is the song (call 0)
// about 70 % of the time, another of its calls otherwise; the habitat is where the
// bird sits, drawn by the species' own habitat weights.
func hearOnce(sp *core.Species, rng *rand.Rand) map[string]string {
	ci := 0
	if len(sp.Calls) > 1 && rng.Float64() > 0.7 {
		ci = 1 + rng.IntN(len(sp.Calls)-1)
	}
	call := sp.Calls[ci]
	ev := map[string]string{"pitch": call.Pitch, "pattern": call.Pattern}
	if len(sp.Habitats) > 0 {
		var tot float32
		for _, h := range sp.Habitats {
			tot += h.Weight
		}
		r := float32(rng.Float64()) * tot
		for _, h := range sp.Habitats {
			r -= h.Weight
			if r <= 0 {
				ev["habitat"] = h.Habitat
				break
			}
		}
		if ev["habitat"] == "" {
			ev["habitat"] = sp.Habitats[0].Habitat
		}
	}
	return ev
}

// soundIDMeasure runs n hearings per species. unlockedAll: every region open (late
// game); otherwise only the species' own home region is open (early game).
func soundIDMeasure(catalog []core.Species, n int, unlockedAll bool) soundIDStats {
	rng := rand.New(rand.NewPCG(11, 29))
	st := core.BaseStats()
	var out soundIDStats
	for i := range catalog {
		sp := &catalog[i]
		if len(sp.Calls) == 0 || len(sp.Regions) == 0 {
			continue
		}
		for k := 0; k < n; k++ {
			region := sp.Regions[rng.IntN(len(sp.Regions))]
			var seasons []core.Season
			for s := core.Season(0); s < 4; s++ {
				if sp.Seasons[s] {
					seasons = append(seasons, s)
				}
			}
			ic := IDContext{Region: region, Season: seasons[rng.IntN(len(seasons))]}
			if !unlockedAll {
				ic.Unlocked = []int{int(region)}
			}
			ev := hearOnce(sp, rng)
			cands := Candidates(ev, nil, ic, st, catalog)
			out.cases++
			out.shown = append(out.shown, len(cands))
			pct := Confidence(cands, sp.ID)
			if pct == 0 {
				out.missing++
			}
			if len(cands) > 0 && cands[0].Species == sp.ID {
				out.top++
			}
			if pct >= 60 {
				out.sure++
			}
		}
	}
	sort.Ints(out.shown)
	if m := len(out.shown); m > 0 {
		out.medianShown = float64(out.shown[m/2])
		if m%2 == 0 {
			out.medianShown = float64(out.shown[m/2-1]+out.shown[m/2]) / 2
		}
	}
	return out
}

func (s soundIDStats) pct(x int) float64 { return 100 * float64(x) / float64(max(1, s.cases)) }

func TestSoundIDSeparates(t *testing.T) {
	catalog := species.All()
	for _, all := range []bool{false, true} {
		s := soundIDMeasure(catalog, 200, all)
		name := "home region open"
		if all {
			name = "every region open"
		}
		t.Logf("%s: %d hearings of %d species: true bird top %.1f %%, >= 60 %% in %.1f %%, not shown %.1f %%, median candidates shown %.1f",
			name, s.cases, len(catalog), s.pct(s.top), s.pct(s.sure), s.pct(s.missing), s.medianShown)
		// Before round S2 (same hearings): top 65.2 %, >= 60 % in 19.2 % (home) / 0.0 %
		// (every region), not shown 4.0 %, median 3 names.
		if s.pct(s.top) < 78 {
			t.Errorf("%s: the true bird leads only %.1f %% of single focused hearings (want >= 78 %%)", name, s.pct(s.top))
		}
		if s.pct(s.sure) < 65 {
			t.Errorf("%s: the true bird reaches 60 %% in only %.1f %% of hearings (want >= 65 %%)", name, s.pct(s.sure))
		}
		if s.medianShown > 2 {
			t.Errorf("%s: median list length %.1f (want <= 2)", name, s.medianShown)
		}
		if s.pct(s.missing) > 1 {
			t.Errorf("%s: the true bird is off the table in %.1f %% of hearings (want <= 1 %%)", name, s.pct(s.missing))
		}
	}
}

// What is heard never rules out the singer itself: every call of every species fits it.
func TestVoiceNeverRulesOutItsOwnSinger(t *testing.T) {
	for _, sp := range species.All() {
		for i, c := range sp.Calls {
			for _, ev := range []map[string]string{
				{"pitch": c.Pitch, "pattern": c.Pattern}, {"pitch": c.Pitch}, {"pattern": c.Pattern},
			} {
				if VoiceRulesOut(&sp, ev) {
					t.Errorf("%s call %d (%v) rules out its own species", sp.ID, i, ev)
				}
			}
		}
	}
}

// The wren's song (very high trill) heard well in the shrubs of Greenhollow: the wren
// leads clearly; a high trill (a near pitch) is not the wren at all.
func TestWrenSongByEar(t *testing.T) {
	cat := species.All()
	ic := IDContext{Region: core.RegionGreenhollow, Season: core.Spring, Unlocked: []int{int(core.RegionGreenhollow)}}
	cands := Candidates(map[string]string{"pitch": "very high", "pattern": "trill", "habitat": "shrub"}, nil, ic, core.BaseStats(), cat)
	if len(cands) == 0 || cands[0].Species != "eurasian_wren" || cands[0].Confidence < 60 {
		t.Fatalf("wren song in shrubs: %v, want the wren first at >= 60 %%", cands)
	}
	if len(cands) > 3 {
		t.Errorf("wren song in shrubs: %d names, want a short list", len(cands))
	}
	cands = Candidates(map[string]string{"pitch": "high", "pattern": "trill", "habitat": "shrub"}, nil, ic, core.BaseStats(), cat)
	// The wren has a high call and a very high trill, never a high trill: it stays only
	// as an outsider (two different calls), the blue tit's high trill leads.
	if len(cands) == 0 || cands[0].Species == "eurasian_wren" || Confidence(cands, "eurasian_wren") > 15 {
		t.Errorf("a high trill should not point to the wren, got %v", cands)
	}
}

// [S2] A familiar voice the player has listened to closely (its pitch and pattern are
// in the species' journal notes) is named on the card, also after a reload; a voice
// of the same bird the notes do not hold stays "familiar" until it is listened to.
func TestNotedVoiceIsNamed(t *testing.T) {
	c, _ := newCtx()
	b := birdAt(4, spRobin, north(20, 2), core.ActPerched, 0.3)
	song := c.Species[spRobin].Calls[0]
	mem := &Memory{Known: map[string]bool{"test_robin": true}, Evid: map[string]map[string]string{"test_robin": {"size": "small"}}}
	c.Know = mem
	if h := mustHear(t, c, b, standing()); h.Clue.Known != "" || !h.Clue.Familiar {
		t.Fatalf("seen only: familiar, not named: %+v", h.Clue)
	}
	mem.Evid["test_robin"]["pitch"], mem.Evid["test_robin"]["pattern"] = song.Pitch, song.Pattern
	if h := mustHear(t, c, b, standing()); h.Clue.Known != "test_robin" {
		t.Fatalf("noted voice should be named: %+v", h.Clue)
	}
	mem.Evid["test_robin"]["pattern"] = "booming"
	if h := mustHear(t, c, b, standing()); h.Clue.Known != "" {
		t.Fatalf("a voice the notes do not hold is not named: %+v", h.Clue)
	}
}
