package content

import (
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/progress"
)

// [S1] Round 9 (second friend test): the texts say what the game does.

// "You found one singer with your eyes, find the next three with your ears", while the
// wren (heard, then seen) counted at once as 1 of 3 by ear. The count is right (Mara's
// own hand-in line says the player found it with their ears, and a mixed identification
// counts as one by ear); the quest's sentence now agrees with it.
func TestFamiliarVoiceStoryAgreesWithItsCount(t *testing.T) {
	q, _ := QuestByID("familiar_voice")
	if strings.Contains(q.Story, "with your eyes") || strings.Contains(q.Story, "next three") {
		t.Errorf("story still says the first singer does not count: %q", q.Story)
	}
	if !strings.Contains(q.Story, "that one counts") {
		t.Errorf("story does not say the first singer can count: %q", q.Story)
	}
	tr := NewTracker()
	p := newProfile()
	setStatus(p, StatusTurnedIn, TutorialQuest)
	identifiedIn(p, tutorialSpecies, core.RegionGreenhollow, "mixed")
	mustAccept(t, tr, p, "familiar_voice")
	if got := progressOf(p, "familiar_voice", "voices"); got != 1 {
		t.Errorf("a wren heard and seen counts %d of 3, want 1 (as the story says)", got)
	}
}

// Mara called the song "long, loud, rattling", the clue card "very high trill": the
// quest uses the card's words (pitch "very high", pattern "trill": the species data that
// the clue card shows; agreed with S2, who owns the clue words).
func TestTheSingerIsDescribedInTheCardsWords(t *testing.T) {
	q, _ := QuestByID(TutorialQuest)
	texts := []string{q.Story}
	for _, o := range q.Objectives {
		texts = append(texts, o.Text, o.Hint)
	}
	all := strings.Join(texts, " ")
	if strings.Contains(strings.ToLower(all), "rattl") {
		t.Errorf("the tutorial still calls the song rattling: %q", all)
	}
	if !strings.Contains(q.Story, "very high trill") || !strings.Contains(q.Objectives[0].Hint, "very high trill") {
		t.Errorf("the tutorial does not use the clue card's words \"very high trill\"")
	}
}

// Golden Hour's hint says the hours its phase filter counts (core.PhaseAt).
func TestGoldenHourHintSaysTheHoursItCounts(t *testing.T) {
	q, _ := QuestByID("golden_hour")
	o := q.Objectives[0]
	if o.Params[ParamPhase] != "dawn|evening" {
		t.Fatalf("golden_hour phases = %q", o.Params[ParamPhase])
	}
	for _, w := range []string{"04:30", "07:00", "18:00", "21:30"} {
		if !strings.Contains(o.Hint, w) {
			t.Errorf("golden_hour hint does not say %s: %q", w, o.Hint)
		}
	}
	for _, c := range []struct {
		hour  float32
		phase core.DayPhase
	}{{4.5, core.PhaseDawn}, {6.99, core.PhaseDawn}, {7, core.PhaseMorning}, {18, core.PhaseEvening}, {21.49, core.PhaseEvening}, {21.5, core.PhaseNight}} {
		if got := core.PhaseAt(c.hour); got != c.phase {
			t.Errorf("PhaseAt(%v) = %v, want %v: the hint's hours are out of date", c.hour, got, c.phase)
		}
	}
}

// "Picked dry on a sunny morning" showed for an elderflower picked in the rain at
// midday: flavour text on a foraged ingredient makes no claim about this pick.
func TestForagedFlavourMakesNoClaimAboutThePick(t *testing.T) {
	for _, id := range progress.ForagedIngredients() {
		it, ok := progress.Item(id)
		if !ok {
			continue
		}
		for _, s := range strings.Split(it.Desc, ". ") {
			if strings.HasPrefix(s, "Picked ") || strings.HasPrefix(s, "Gathered ") {
				t.Errorf("%s says how this one was picked: %q", id, s)
			}
		}
	}
}
