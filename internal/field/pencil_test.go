package field

import (
	"strings"
	"testing"
)

// [R2] What a guess is worth: the thin / strong line.
func TestStrongEvidence(t *testing.T) {
	sound := map[string]string{"pitch": "very high", "pattern": "trill", "habitat": "shrub"}
	cases := []struct {
		name       string
		ev         map[string]string
		conf, wh   int
		onFile     bool
		wantStrong bool
	}{
		{"a 24% guess from two sound clues", map[string]string{"pitch": "medium", "pattern": "melodic"}, 24, 5, false, false},
		{"three sound clues, never heard well", sound, 25, 0, false, false},
		{"three sound clues, one phrase heard well", sound, 25, 1, false, false},
		{"a song listened to properly", sound, 25, WellHeardPhrases, false, true},
		{"a silhouette at 56%", map[string]string{"size": "small", "shape": "tit"}, 56, 0, false, false},
		{"a clear look", map[string]string{"size": "small", "shape": "tit", "primary": "yellow"}, ThinConfidence, 0, false, true},
		{"a rated recording", map[string]string{"pitch": "high", "pattern": "trill"}, 10, 0, true, true},
		{"one clue is never enough by the table", map[string]string{"marking": "black cap"}, 90, 0, false, false},
	}
	for _, c := range cases {
		if got := StrongEvidence(c.ev, c.conf, c.wh, c.onFile); got != c.wantStrong {
			t.Errorf("%s: strong = %v, want %v", c.name, got, c.wantStrong)
		}
	}
}

func TestThinAdviceSaysWhatHelps(t *testing.T) {
	if a := ThinAdvice(map[string]string{"pitch": "high", "pattern": "trill"}, 0); !strings.Contains(a, "hold F") {
		t.Errorf("sound-only advice should say to listen: %q", a)
	}
	if a := ThinAdvice(map[string]string{"size": "small", "shape": "tit"}, 0); !strings.Contains(a, "Get a look") {
		t.Errorf("silhouette advice should say to look: %q", a)
	}
}

func TestMysteryTitle(t *testing.T) {
	cases := []struct {
		ev   map[string]string
		seen bool
		want string
	}{
		{map[string]string{"pitch": "very high", "pattern": "trill", "habitat": "shrub"}, false, "The very high trill in the shrubs"},
		{map[string]string{"pitch": "medium", "pattern": "melodic", "habitat": "woodland"}, false, "The medium song in the woods"},
		{map[string]string{"size": "small", "primary": "brown", "shape": "finch"}, true, "The small brown finch-like bird"},
		{map[string]string{"size": "tiny", "shape": "songbird", "pitch": "high"}, true, "The tiny songbird"},
		{map[string]string{"size": "small", "habitat": "marsh"}, true, "The small bird in the reeds"},
		{map[string]string{"habitat": "shrub"}, false, "A voice in the shrubs"},
		{nil, false, "An unfamiliar voice"},
		{nil, true, "An unfamiliar bird"},
	}
	for _, c := range cases {
		if got := MysteryTitle(c.ev, c.seen); got != c.want {
			t.Errorf("MysteryTitle(%v) = %q, want %q", c.ev, got, c.want)
		}
		if strings.Contains(MysteryTitle(c.ev, c.seen), "Unknown bird") {
			t.Error("a mystery title must not be a letter")
		}
	}
}

func TestHeardWellNeedsFocusFacingAndStrength(t *testing.T) {
	h := Heard{Primary: true, Loudness: 0.6, focus: true, truth: 1.0}
	if !h.HeardWell(1.2) {
		t.Fatal("focused, facing, fair: heard well")
	}
	if h.HeardWell(1.0 + 2.0) {
		t.Error("not facing it: not heard well")
	}
	h2 := h
	h2.focus = false
	if h2.HeardWell(1.0) {
		t.Error("without F: not heard well")
	}
	h3 := h
	h3.Loudness = 0.3
	if h3.HeardWell(1.0) {
		t.Error("faint: not heard well")
	}
	h4 := h
	h4.Primary = false
	if h4.HeardWell(1.0) {
		t.Error("an alarm call is not its song")
	}
}

// Encounters, not calls: a voice singing all morning is one encounter until it falls
// silent for EncounterGap.
func TestClueBoardCountsEncounters(t *testing.T) {
	var b ClueBoard
	if !b.Encounter("eurasian_wren") {
		t.Fatal("the first hearing is an encounter")
	}
	n := 1
	for i := 0; i < 200; i++ { // a call every 5 s for ~16 minutes
		b.Advance(5)
		if b.Encounter("eurasian_wren") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("a voice heard every 5 s counted %d encounters", n)
	}
	b.Advance(EncounterGap + 1)
	if !b.Encounter("eurasian_wren") {
		t.Fatal("heard again after a long silence: a new encounter")
	}
	if !b.Encounter("great_tit") {
		t.Fatal("another species is its own encounter")
	}
}
