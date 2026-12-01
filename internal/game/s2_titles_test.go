package game

import (
	"strings"
	"testing"
)

// [S2] A voice keeps one title for as long as it is the same mystery, and two alike
// are told apart in words, not by "(2)".
func TestMysteryTitlesStayAndDifferInWords(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	robin := mysteryWith(h, "european_robin")
	robin.Evidence["pitch"], robin.Evidence["pattern"], robin.Evidence["habitat"] = "high", "melodic", "shrub"
	s.retitleMysteries()
	first := robin.Label
	if first != "The high song in the shrubs" || !robin.TitleSet {
		t.Fatalf("robin voice title %q (set %v)", first, robin.TitleSet)
	}
	// A look at it later does not rename the voice the player has been following.
	robin.Evidence["size"], robin.Evidence["primary"], robin.Seen = "small", "orange", 1
	s.retitleMysteries()
	if robin.Label != first {
		t.Fatalf("title changed after a look: %q -> %q", first, robin.Label)
	}

	cap := mysteryWith(h, "eurasian_blackcap")
	cap.Evidence["pitch"], cap.Evidence["pattern"], cap.Evidence["habitat"] = "high", "melodic", "shrub"
	s.retitleMysteries()
	if cap.Label != "Another high song in the shrubs" {
		t.Fatalf("second alike voice: %q", cap.Label)
	}
	// The first one leaves the list (named, or faded): the second keeps its title.
	s.p.Journal.Mysteries = s.p.Journal.Mysteries[1:]
	s.retitleMysteries()
	if cap.Label != "Another high song in the shrubs" {
		t.Fatalf("title changed when the other left: %q", cap.Label)
	}

	// A save from before: a bare "(2)" is rewritten once into words.
	cap.Label = "The high song in the shrubs (2)"
	s.retitleMysteries()
	if strings.Contains(cap.Label, "(") {
		t.Fatalf("legacy number kept: %q", cap.Label)
	}
}
