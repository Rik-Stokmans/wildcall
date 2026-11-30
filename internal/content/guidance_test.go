package content

import (
	"os"
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// guidanceProfiles are the stages of a first session the guidance spine must hold
// at: a fresh adventure, the tutorial under way, just after it, after the first
// errands, and a well-travelled naturalist with standing everywhere.
func guidanceProfiles() map[string]*proto.Profile {
	out := map[string]*proto.Profile{}
	fresh := newProfile()
	NewTracker().Sync(fresh)
	out["fresh"] = fresh

	under := newProfile()
	setStatus(under, StatusActive, TutorialQuest)
	out["tutorial under way"] = under

	after := newProfile()
	setStatus(after, StatusTurnedIn, TutorialQuest)
	NewTracker().Sync(after)
	out["after the tutorial"] = after

	later := afterTutorial()
	setStatus(later, StatusTurnedIn, "old_watchtower", "quiet_creek", "tea_at_the_cabin", "harrows_survey")
	Reveal(later, "golden_flute")
	NewTracker().Sync(later)
	out["after the first errands"] = later

	vet := afterTutorial()
	vet.Rank = 3
	vet.Rep = map[string]int{FactionNaturalists: 120, FactionOutfitters: 120, FactionResearch: 120, FactionRangers: 120}
	vet.Journal.Plants = map[string]*proto.PlantEntry{"nettle": {}}
	setStatus(vet, StatusTurnedIn, "old_watchtower", "quiet_creek", "tea_at_the_cabin")
	NewTracker().Sync(vet)
	out["veteran"] = vet
	return out
}

// Every quest the log attributes to Mara, June, Finn or Alder ("Talk to X to take
// this on") is pitched in that NPC's main menu.
func TestEveryAvailableQuestIsPitchedByItsGiver(t *testing.T) {
	tr := NewTracker()
	for name, p := range guidanceProfiles() {
		for _, id := range tr.Available(p) {
			q, _ := tr.Quest(id)
			if q.Giver == BoardGiver {
				continue
			}
			hub, _ := Choose(q.Giver, nodeHub, p)
			found := false
			for _, c := range hub.Choices {
				found = found || c.ID == pfxOffer+id
			}
			if !found {
				t.Errorf("%s: %s does not pitch %q (hub %v)", name, q.Giver, id, choiceIDs(hub))
			}
		}
	}
}

// No main menu outgrows the dialogue card: at most eight choices (the card fits
// eight without scrolling), the way out always last, and the reference topics one
// level down.
func TestHubFitsTheCardWithTheWayOutLast(t *testing.T) {
	for name, p := range guidanceProfiles() {
		for _, npc := range npcIDs {
			for _, id := range []string{nodeHub, nodeTopics} {
				n, _ := Choose(npc, id, p)
				if len(n.Choices) == 0 {
					t.Fatalf("%s/%s/%s: no choices", name, npc, id)
				}
				if last := n.Choices[len(n.Choices)-1]; last.Kind != choiceBye {
					t.Errorf("%s/%s/%s: the last choice is %q, not the way out", name, npc, id, last.ID)
				}
				if id == nodeHub && len(n.Choices) > 8 {
					t.Errorf("%s/%s: %d choices in the hub: %v", name, npc, len(n.Choices), choiceIDs(n))
				}
				if id == nodeTopics && len(n.Choices) > 8 {
					t.Errorf("%s/%s: %d choices on the topics page: %v", name, npc, len(n.Choices), choiceIDs(n))
				}
				if len(n.Choices) > 10 {
					t.Errorf("%s/%s/%s: %d choices cannot all be keyed", name, npc, id, len(n.Choices))
				}
			}
		}
	}
	// Tea at the Cabin is pitched in Mara's hub, not only behind a topic.
	p := guidanceProfiles()["after the tutorial"]
	if !hubHas(NPCMara, pfxOffer+"tea_at_the_cabin", p) {
		t.Error("Mara does not pitch Tea at the Cabin")
	}
	// Her kitchen topics wait for the first forage.
	if hubHas(NPCMara, "t_kettle", p) {
		t.Error("the kettle topic is listed before anything was picked")
	}
}

// Mara teaches the controls the game really has.
func TestMaraTeachesTodaysControls(t *testing.T) {
	c := &dctx{p: newProfile(), t: defaultTracker()}
	listen := strings.Join(tutListen(c), " ")
	for _, w := range []string{"ring", "Q to follow", "Q again"} {
		if !strings.Contains(listen, w) {
			t.Errorf("the listening lesson does not mention %q", w)
		}
	}
	if strings.Contains(listen, "compass") {
		t.Error("the listening lesson still describes the old compass tick")
	}
	move := strings.Join(tutMove(c), " ")
	for _, w := range []string{"Z lies you down", "E opens your pack"} {
		if !strings.Contains(move, w) {
			t.Errorf("the movement lesson does not mention %q", w)
		}
	}
	journal := strings.Join(tutJournal(c), " ")
	for _, w := range []string{"waypoint", "little map in the corner"} {
		if !strings.Contains(journal, w) {
			t.Errorf("the journal lesson does not mention %q", w)
		}
	}
	// Her accept line agrees with the quest hint: between the cabin and the Entrance.
	taken := strings.Join(maraSpeaker().taken[TutorialQuest], " ")
	if !strings.Contains(taken, "between here and the Woodland Entrance") {
		t.Errorf("Mara's singer location disagrees with the quest hint: %q", taken)
	}
	// Her hand-in names one next step and the skill points.
	done := strings.Join(maraSpeaker().done[TutorialQuest], " ")
	for _, w := range []string{"next step", "Finn", "June at the Ranger Station", "Press K"} {
		if !strings.Contains(done, w) {
			t.Errorf("the tutorial hand-in does not mention %q", w)
		}
	}
	if strings.Contains(strings.Join(tutWelcome(c), " "), "damp") {
		t.Error("Mara's greeting assumes the weather")
	}
}

// Quests handed in to a person have their own closing line.
func TestHandInLines(t *testing.T) {
	for npc, ids := range map[string][]string{
		NPCMara: {"tea_at_the_cabin", "a_meal_from_the_wood", "familiar_voice"},
		NPCJune: {"a_fair_share"},
	} {
		sp := speakers[npc]
		for _, id := range ids {
			if len(sp.done[id]) == 0 {
				t.Errorf("%s has no hand-in line for %s", npc, id)
			}
		}
	}
}

// Alder greets a stranger as one, and his creek line follows the quest.
func TestAlderMeetsTheNewNaturalist(t *testing.T) {
	p := afterTutorial()
	p.Journal.Species = map[string]*proto.SpeciesEntry{"eurasian_wren": {Level: proto.LevelIdentified}}
	first := strings.Join(Talk(NPCAlder, p).Lines, " ")
	if !strings.Contains(first, "Ah, the new naturalist") || strings.Contains(first, "Welcome back") {
		t.Errorf("first meeting: %q", first)
	}
	p.Flags["met:"+NPCAlder] = true
	setStatus(p, StatusActive, "quiet_creek")
	if l := strings.Join(Talk(NPCAlder, p).Lines, " "); strings.Contains(l, "grey wagtail") {
		t.Errorf("Alder named the creek bird before it was identified: %q", l)
	}
	p.Quests["quiet_creek"].Progress["wagtail"] = 1
	if l := strings.Join(Talk(NPCAlder, p).Lines, " "); !strings.Contains(l, "grey wagtail on the stones") {
		t.Errorf("no creek line once the wagtail step is done: %q", l)
	}
}

// Finn only asks for credits when the player has few.
func TestFinnGreetingFollowsTheCredits(t *testing.T) {
	p := newProfile()
	p.Credits = 860
	if l := strings.Join(Talk(NPCFinn, p).Lines, " "); strings.Contains(l, "few more credits") {
		t.Errorf("Finn asks a rich player for credits: %q", l)
	}
	p.Credits = 60
	if l := strings.Join(Talk(NPCFinn, p).Lines, " "); !strings.Contains(l, "few more credits") {
		t.Errorf("Finn's line for a new player: %q", l)
	}
}

// The Long Watch's bathing step needs a bird that is bathing.
func TestLongWatchBathingNeedsBathing(t *testing.T) {
	tr := NewTracker()
	p := afterTutorial()
	p.Rep = map[string]int{FactionNaturalists: 60}
	mustAccept(t, tr, p, "the_long_watch")
	at := Place(core.RegionGreenhollow, core.HabWoodland, core.PhaseMidday)
	if ps := tr.OnEvent(p, Observed("european_robin", "perched", at)); progressed(ps, "the_long_watch", "bathing") {
		t.Errorf("a perched robin ticked the bathing step: %+v", ps)
	}
	if ps := tr.OnEvent(p, Observed("european_robin", "bathing", at)); !progressed(ps, "the_long_watch", "bathing") {
		t.Errorf("a bathing robin did not tick it: %+v", ps)
	}
}

// The validate rule: an observe objective that names a behaviour must filter on it.
func TestValidateCatchesUnfilteredBehaviour(t *testing.T) {
	bad := o("x", KindObserve, TargetAny, 1, "Watch a bird bathing", "")
	if errs := validateObjective(bad, nil, nil, nil, nil, nil, larderRefs{}); len(errs) == 0 {
		t.Error("an unfiltered bathing objective passed validation")
	}
	good := o("x", KindObserve, TargetAny, 1, "Watch a bird bathing", "", ParamBehavior, "bathing")
	if errs := validateObjective(good, nil, nil, nil, nil, nil, larderRefs{}); len(errs) != 0 {
		t.Errorf("a filtered objective failed: %v", errs)
	}
	near := o("x", KindIdentify, TargetAny, 1, "Name it", "", ParamNear, "true")
	if errs := validateObjective(near, nil, nil, nil, nil, nil, larderRefs{}); len(errs) == 0 {
		t.Error("near on an identify objective passed validation")
	}
}

// The night and canopy quests say what the night and the canopy allow.
func TestNightAndCanopyHints(t *testing.T) {
	hint := func(q, o string) string {
		def, _ := QuestByID(q)
		for _, ob := range def.Objectives {
			if ob.ID == o {
				return ob.Hint
			}
		}
		t.Fatalf("%s/%s missing", q, o)
		return ""
	}
	for _, qo := range [][2]string{{"contract_night_shift", "hear"}, {"harrows_survey", "owl"}} {
		if h := hint(qo[0], qo[1]); !strings.Contains(h, "name it by its voice") {
			t.Errorf("%s/%s: %q", qo[0], qo[1], h)
		}
	}
	for _, qo := range [][2]string{{"golden_flute", "oriole"}, {"harrows_survey", "thrush"}} {
		if h := hint(qo[0], qo[1]); !strings.Contains(h, "sit where you can see into the crown") && !strings.Contains(h, "Sit where you can see into the crown") {
			t.Errorf("%s/%s: %q", qo[0], qo[1], h)
		}
	}
}

func choiceIDs(n proto.DialogNode) []string {
	var out []string
	for _, c := range n.Choices {
		out = append(out, c.ID)
	}
	return out
}

func TestTopicPagesAreEven(t *testing.T) {
	for n, want := range map[int]int{0: 1, 3: 3, 5: 5, 7: 4, 8: 4, 10: 5, 11: 4, 13: 5} {
		if got := topicPageSize(n); got != want {
			t.Errorf("topicPageSize(%d) = %d, want %d", n, got, want)
		}
	}
}

// R4: a place the story says must be found carries ParamUnmarked, the map keeps it
// unlabelled until it is discovered, and the parameter never filters the event.
func TestUnmarkedPlacesAreFoundNotLabelled(t *testing.T) {
	q, _ := QuestByID("old_watchtower")
	tower := q.Objectives[0]
	if tower.Kind != KindDiscover || tower.Params[ParamUnmarked] != "true" {
		t.Fatalf("the watchtower objective is not unmarked: %+v", tower)
	}
	if !strings.Contains(q.Summary, "somewhere off the trail") || !strings.Contains(tower.Hint, "not on your map") {
		t.Errorf("the watchtower texts do not say it must be found: %q / %q", q.Summary, tower.Hint)
	}
	tr := NewTracker()
	p := newProfile()
	mustAccept(t, tr, p, "old_watchtower")
	tr.OnEvent(p, Discovered("old_watchtower", "watchtower", noPlace))
	if p.Quests["old_watchtower"].Progress["tower"] != 1 {
		t.Errorf("finding the tower did not count: %+v", p.Quests["old_watchtower"].Progress)
	}
	bad := o("x", KindDiscover, "kind:watchtower", 1, "Find a tower", "", ParamUnmarked, "true")
	if errs := validateObjective(bad, nil, map[string]bool{}, nil, nil, nil, larderRefs{}); len(errs) == 0 {
		t.Error("unmarked on a kind target passed validation")
	}
}

// R4: Finn's quest says the true seed rule (R1, internal/eco/lure.go and game/seed.go):
// a meadow edge by day, about 8 m back, sit, still, about a minute, and a bag is kept
// when nothing can come.
func TestSeedHintSaysTheTrueRule(t *testing.T) {
	q, _ := QuestByID("perfect_moment")
	h := q.Objectives[0].Hint
	for _, want := range []string{"(G)", "meadow edge", "by day", "8 m", "sit (X)", "minute", "keep your seed"} {
		if !strings.Contains(h, want) {
			t.Errorf("A Perfect Moment hint lacks %q: %q", want, h)
		}
	}
	if strings.Contains(h, "in the open") {
		t.Errorf("the hint still sends the player into the open: %q", h)
	}
	// [INT] A visitor feeds 25-50 s at seed (eco/lure.go seedVisitMin/Max): no text may
	// still say it lasts "a second or two".
	src, err := os.ReadFile("dialogue_finn.go")
	if err != nil {
		t.Fatal(err)
	}
	finn := string(src)
	for _, txt := range []string{h, finn} {
		if strings.Contains(txt, "second or two") {
			t.Errorf("a seed text still says a bird feeds for a second or two")
		}
	}
}
