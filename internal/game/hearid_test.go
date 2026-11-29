package game

// Phase 3, P2 (hear and identify): the seed toast, the scolding line near a nest, the
// rare-item storage flag and the "certain needs colour" rule, end to end.

import (
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/field"
	"github.com/Rik-Stokmans/wildcall/internal/progress"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

func TestSeedToastSaysWhoComes(t *testing.T) {
	if !strings.Contains(seedToastText(0), "No seed-eaters") {
		t.Fatalf("no takers: %q", seedToastText(0))
	}
	if !strings.Contains(seedToastText(3), "will come") {
		t.Fatalf("takers: %q", seedToastText(3))
	}
	h := newHarness(t, false)
	s := h.s
	feet := h.standNear("cabin", 12)
	h.tick(2)
	if _, err := progress.AddItem(s.p, "seed_mix", 1); err != nil {
		t.Skip("no seed mix item:", err)
	}
	h.take()
	h.send(proto.CUse, proto.ItemAction{Item: "seed_mix"})
	var text string
	for _, m := range h.take() {
		if m.T == proto.SToast {
			tm := decodeAs[proto.Toast](t, m.D)
			if tm.Title == "Seed scattered" {
				text = tm.Text
			}
		}
	}
	if text == "" {
		t.Fatal("no seed toast")
	}
	pos := feet.Add(core.HeadingDir(s.pose.Yaw).Scale(2))
	if want := seedToastText(s.sim.LureTakers(pos, lureRadius)); text != want {
		t.Fatalf("toast %q, takers say %q", text, want)
	}
}

func TestScoldingLineNearANest(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	springWithNests(t, h)
	cabin, _ := s.world.POI("cabin")
	for _, b := range s.sim.Near(cabin.Pos, 450, nil) {
		n, ok := s.sim.NestOf(b.ID)
		sp := s.spAt(b.Species)
		if !ok || n.Stage == core.NestOld || sp == nil {
			continue
		}
		alarm := -1
		for i, c := range sp.Calls {
			if c.Kind == "alarm" {
				alarm = i
			}
		}
		if alarm < 0 {
			continue
		}
		s.feet = n.Pos
		hd := field.Heard{Bird: b.ID, Species: b.Species, Call: alarm}
		s.nestScoldLine(&hd)
		if hd.Clue.Perch != ScoldLine {
			t.Fatalf("alarm call near its active nest: perch %q", hd.Clue.Perch)
		}
		song := field.Heard{Bird: b.ID, Species: b.Species, Call: 0}
		if sp.Calls[0].Kind != "alarm" {
			s.nestScoldLine(&song)
			if song.Clue.Perch == ScoldLine {
				t.Fatal("a song is not scolding")
			}
		}
		s.feet = n.Pos.Add(core.V(scoldNear+20, 0, 0))
		far := field.Heard{Bird: b.ID, Species: b.Species, Call: alarm}
		s.nestScoldLine(&far)
		if far.Clue.Perch == ScoldLine {
			t.Fatal("far from the nest: no scolding line")
		}
		return
	}
	t.Skip("no nesting bird with an alarm call around the cabin")
}

// A correct guess on a silhouette and a habit alone is "probable", whatever the
// table says: certain needs a colour or a mark.
func TestCertainNeedsColourOrMark(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	sp := s.spByID("common_chaffinch")
	m := mysteryWith(h, sp.ID, "size", "shape", "behavior", "habitat")
	h.send(proto.CIdentify, proto.Identify{Mystery: m.ID, Species: sp.ID})
	d, _ := h.last(proto.SIdentify)
	r := decodeAs[proto.IdentifyResult](t, d)
	if r.Outcome == "certain" {
		t.Fatalf("silhouette only must not be certain: %+v", r)
	}
}
