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

// [R1] The seed toast says who is about and what to do; with nobody about, or in the
// dark, the bag is kept (seed.go).
func TestSeedToastSaysWhoComes(t *testing.T) {
	if txt := seedComingText([]string{"finches", "tits"}); !strings.Contains(txt, "finches and tits are about") || !strings.Contains(txt, "Back off") {
		t.Fatalf("coming text: %q", txt)
	}
	h := newHarness(t, false)
	s := h.s
	feet := h.standNear("cabin", 12)
	h.tick(2)
	if _, err := progress.AddItem(s.p, "seed_mix", 1); err != nil {
		t.Skip("no seed mix item:", err)
	}
	before := progress.Carried(s.p, "seed_mix")
	h.take()
	pos := feet.Add(core.HeadingDir(s.pose.Yaw).Scale(2))
	o := s.sim.SeedOutlook(pos, seedRadius)
	h.send(proto.CUse, proto.ItemAction{Item: "seed_mix"})
	var title, text string
	for _, m := range h.take() {
		if m.T == proto.SToast {
			tm := decodeAs[proto.Toast](t, m.D)
			if strings.Contains(tm.Title, "seed") || strings.Contains(tm.Title, "Seed") {
				title, text = tm.Title, tm.Text
			}
		}
	}
	after := progress.Carried(s.p, "seed_mix")
	switch {
	case o.Dark:
		if title != seedDarkTitle || after != before {
			t.Fatalf("dark: %q %q, bags %d -> %d", title, text, before, after)
		}
	case o.Birds == 0:
		if title != seedNoneTitle || after != before {
			t.Fatalf("nobody about: %q %q, bags %d -> %d", title, text, before, after)
		}
	default:
		if title != seedTitle || after != before-1 || !strings.Contains(text, "Back off") {
			t.Fatalf("birds about: %q %q, bags %d -> %d", title, text, before, after)
		}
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
		// [R1] Standing at the nest: its adults raise the alarm (eco), then the line shows.
		h.stand(h.ground(n.Pos.X+1, n.Pos.Z), 0)
		h.tick(3)
		if !s.sim.NestAlarm(b.ID) {
			continue
		}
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
		h.stand(h.ground(n.Pos.X+scoldNear+20, n.Pos.Z), 0)
		h.tick(3)
		far := field.Heard{Bird: b.ID, Species: b.Species, Call: alarm}
		s.nestScoldLine(&far)
		if far.Clue.Perch == ScoldLine {
			t.Fatal("far from the nest: no scolding line")
		}
		return
	}
	t.Skip("no nesting bird with an alarm call around the cabin")
}

// [R1] The round-8 friend heard "Scolding: you are close to a nest" all evening and
// night from 25 m. The line needs real closeness to an active nest (the adults'
// alarm), ends when the player backs off, and the adults rest at night.
func TestScoldingNeedsRealClosenessAndRestsAtNight(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	springWithNests(t, h)
	cabin, _ := s.world.POI("cabin")
	tried := 0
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
		line := func() string {
			hd := field.Heard{Bird: b.ID, Species: b.Species, Call: alarm}
			s.nestScoldLine(&hd)
			return hd.Clue.Perch
		}
		// 25 m off, by day: no scolding line.
		h.stand(h.ground(n.Pos.X+25, n.Pos.Z), 0)
		h.tick(5)
		if line() == ScoldLine {
			t.Fatalf("%s: scolding line from 25 m", sp.ID)
		}
		// Night, a few metres off: they sleep on.
		s.clock.Set(23, s.clock.Env().Day)
		h.tick(30)
		h.stand(h.ground(n.Pos.X+0.5*scoldNear/3, n.Pos.Z), 0)
		h.tick(10)
		if line() == ScoldLine {
			t.Fatalf("%s: scolding at night from %.0f m", sp.ID, 0.5*scoldNear/3)
		}
		s.clock.Set(10, s.clock.Env().Day)
		h.tick(30)
		tried++
		if tried == 3 {
			return
		}
	}
	if tried == 0 {
		t.Skip("no nesting bird with an alarm call around the cabin")
	}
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
