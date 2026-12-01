package game

import (
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/content"
	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// R4: Tea at the Cabin hands the first forage to the player. Its search area sits on
// a nearby plant that bears now; picking it moves the area to a plant that still
// counts; the area goes once the picking step is done.
func TestTeaPointsAtAPickablePlant(t *testing.T) {
	h := newHarness(t, true)
	s := h.s
	h.setSeason(core.Spring)
	cabin, _ := s.world.POI("cabin")
	h.stand(h.ground(cabin.Pos.X+6, cabin.Pos.Z+6), 0)
	s.p.Quests[content.TutorialQuest] = &proto.QuestState{Status: content.StatusTurnedIn, Progress: map[string]int{}}
	s.tracker.Sync(s.p)
	if _, err := s.tracker.Accept(s.p, content.ForageGuideQuest, s.clock.Env().Day); err != nil {
		t.Fatalf("accept: %v", err)
	}
	h.tick(12)
	st := s.p.Quests[content.ForageGuideQuest]
	if st.Area == nil {
		t.Fatal("Tea at the Cabin has no search area")
	}
	first := *st.Area
	centre := core.Vec3{X: first.X, Z: first.Z}
	t.Logf("area: %+v, %.0f m from the cabin", first, centre.DistXZ(cabin.Pos))
	if !strings.Contains(first.Name, ": ") || centre.DistXZ(cabin.Pos) > 300 { // [S3] the area names the plant and its look
		t.Errorf("area %+v is not a nearby named plant", first)
	}
	plants := s.world.ForageNear(first.X, first.Z, 0.5)
	if len(plants) == 0 {
		t.Fatal("no plant at the area's centre")
	}
	fp := plants[0]
	h.standBy(fp)
	if r := h.forage(fp.ID); !r.OK {
		t.Fatalf("the pointed-at plant cannot be picked: %+v", r)
	}
	h.tick(12)
	if st.Area == nil || (st.Area.X == first.X && st.Area.Z == first.Z) {
		t.Fatalf("the area did not move on after the pick: %+v", st.Area)
	}
	pl, _ := content.PlantByVeg(int(fp.Veg.Kind))
	if next := s.world.ForageNear(st.Area.X, st.Area.Z, 0.5); len(next) > 0 {
		if p2, _ := content.PlantByVeg(int(next[0].Veg.Kind)); p2.ID == pl.ID {
			t.Errorf("the next area is the same plant kind (%s), which no longer counts", pl.ID)
		}
	}
	// The picking step done: no area.
	o, _ := content.ForageGuideStep(s.p)
	st.Progress[o.ID] = o.Count
	h.tick(12)
	if st.Area != nil {
		t.Errorf("area kept after the picking step: %+v", st.Area)
	}
}

func TestForageAreaNames(t *testing.T) {
	for _, c := range []struct {
		plant, look, near string
		cabin             bool
		want              string
	}{ // [S3] the plant is always named, with what it looks like
		{"Elder", "a pale-barked shrub", "Naturalist Cabin", true, "Elder: a pale-barked shrub by the cabin"},
		{"Bramble (Blackberry)", "", "Meadow Clearing", false, "Bramble near Meadow Clearing"},
		{"Water Mint", "low, purple-flushed leaves", "", false, "Water Mint: low, purple-flushed leaves"},
		{"", "", "Meadow Clearing", false, "A wild plant near Meadow Clearing"},
	} {
		if got := content.ForageAreaName(c.plant, c.look, c.near, c.cabin); got != c.want {
			t.Errorf("ForageAreaName(%q) = %q, want %q", c.plant, got, c.want)
		}
	}
}

// R4/R5: a place a quest says must be FOUND (ParamUnmarked on its discover objective)
// is a POI the map keeps unlabelled until discovered (Data["unmarked"] = "1"), and the
// other way round: the quest text and the map never disagree.
func TestUnmarkedQuestPlacesAreUnmarkedOnTheMap(t *testing.T) {
	h := newHarness(t, true)
	story := map[string]bool{}
	for _, q := range content.Quests() {
		for _, o := range q.Objectives {
			if o.Params[content.ParamUnmarked] == "true" {
				story[o.Target] = true
			}
		}
	}
	if !story["old_watchtower"] {
		t.Fatal("the Old Watchtower quest does not ask for the tower to be found")
	}
	for _, poi := range h.s.world.HomePOIs() {
		if (poi.Data["unmarked"] == "1") != story[poi.ID] {
			t.Errorf("%s: map unmarked=%q, quest says find it=%v", poi.ID, poi.Data["unmarked"], story[poi.ID])
		}
		delete(story, poi.ID)
	}
	for id := range story {
		t.Errorf("quest place %s is not a home POI", id)
	}
}
