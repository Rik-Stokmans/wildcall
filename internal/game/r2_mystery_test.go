package game

import (
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/field"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// [R2] The pile of mysteries: human titles, encounters not calls, thin ones fade.
func TestMysteriesAreTitledByTheirClues(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	a := mysteryWith(h, "eurasian_wren", "pitch", "pattern")
	a.Evidence["habitat"] = "shrub"
	b := mysteryWith(h, "goldcrest")
	s.tick = 0
	s.reviewMysteries()
	if a.Label != "The very high trill in the shrubs" {
		t.Fatalf("title from clues: %q", a.Label)
	}
	if strings.HasPrefix(b.Label, "Unknown bird") || b.Label == "" {
		t.Fatalf("a mystery with nothing noted still has a human title: %q", b.Label)
	}
	// Two alike are told apart.
	c := mysteryWith(h, "long_tailed_tit")
	c.Evidence = map[string]string{"pitch": "very high", "pattern": "trill", "habitat": "shrub"}
	s.reviewMysteries()
	if c.Label == a.Label {
		t.Fatalf("two mysteries with the same title: %q", c.Label)
	}
}

func TestHeardCountsEncountersNotCalls(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	m := mysteryWith(h, "eurasian_wren")
	m.Heard = 0
	for i := 0; i < 40; i++ { // forty phrases, a few seconds apart
		hh := field.Heard{}
		s.countHeard(m, &hh)
		s.board.Advance(4)
	}
	if m.Heard != 1 {
		t.Fatalf("forty calls in a row counted as %d encounters", m.Heard)
	}
	s.board.Advance(field.EncounterGap + 5)
	hh := field.Heard{}
	s.countHeard(m, &hh)
	if m.Heard != 2 {
		t.Fatalf("heard again after a silence: %d encounters", m.Heard)
	}
}

func TestVeryThinMysteriesFade(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	day := s.clock.Env().Day
	thin := mysteryWith(h, "goldcrest", "habitat")
	thin.Seen = 0
	thin.LastDay = day - fadeDays
	kept := mysteryWith(h, "eurasian_wren", "pitch", "pattern")
	kept.LastDay = day - fadeDays
	fresh := mysteryWith(h, "great_tit", "habitat")
	fresh.Seen = 0
	fresh.LastDay = day
	pencilled := mysteryWith(h, "blue_tit", "pitch")
	pencilled.Seen = 0
	pencilled.Pencil = "great_tit"
	pencilled.LastDay = day - fadeDays
	s.tick = 0
	s.reviewMysteries()
	if s.mysteryByID(thin.ID) != nil {
		t.Fatal("a very thin mystery not heard for days did not fade")
	}
	for _, m := range []*proto.Mystery{kept, fresh, pencilled} {
		if s.mysteryByID(m.ID) == nil {
			t.Fatalf("mystery %s (%v) faded but should stay", m.ID, m.Evidence)
		}
	}
}

// An older save counted every call: its counts become encounters once, and only once.
func TestOldCallCountsBecomeEncounters(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	m := mysteryWith(h, "eurasian_wren", "pitch", "pattern")
	m.Heard, m.LastDay = 87, 0 // as loaded from a save before encounters
	s.tick = 0
	s.reviewMysteries()
	if m.Heard != 5 || m.LastDay == 0 {
		t.Fatalf("87 calls became %d encounters (lastDay %d), want 5", m.Heard, m.LastDay)
	}
	s.reviewMysteries()
	if m.Heard != 5 {
		t.Fatalf("migrated twice: %d", m.Heard)
	}
	// Heard again right after loading: converted before the new encounter is counted.
	m2 := mysteryWith(h, "goldcrest", "pitch")
	m2.Heard, m2.LastDay = 40, 0
	s.ensureMystery(s.spByID("goldcrest"), proto.LevelHeard, s.feet)
	if m2.Heard != 2 {
		t.Fatalf("40 calls became %d encounters, want 2", m2.Heard)
	}
}
