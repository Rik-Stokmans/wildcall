package game

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/content"
	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// [S3] Second friend test: "I picked one elderflower but never found the next marked
// plant." On 20 worlds, in spring, summer and autumn, Tea at the Cabin's three picks
// are each pointed at a reachable plant of a kind that still counts, within about
// 120 m of the cabin, named with what it looks like; each pick moves the mark on. In
// winter only young pine and dog rose bear in the valley (content's yields), so the
// test only asks that the mark finds those two, wherever they are.
func TestTeaNextPlantEverySeason(t *testing.T) {
	seeds := 20
	if testing.Short() {
		seeds = 4
	}
	for i := 1; i <= seeds; i++ {
		seed := fmt.Sprintf("tea-%d", i)
		h := &harness{t: t, dir: t.TempDir(), out: &capture{}}
		h.s = newSession(t, h.dir, seed, true)
		h.s.Attach(h.out)
		h.send(proto.CHello, proto.Hello{Name: "Tester"})
		s := h.s
		cabin, _ := s.world.POI("cabin")
		for _, se := range []core.Season{core.Spring, core.Summer, core.Autumn, core.Winter} {
			h.setSeason(se)
			s.p.Forage = map[string]int{}
			s.p.Journal.Plants = nil // a fresh adventure in this season: nothing picked yet
			s.p.Inventory = nil
			s.p.Quests[content.TutorialQuest] = &proto.QuestState{Status: content.StatusTurnedIn, Progress: map[string]int{}}
			delete(s.p.Quests, content.ForageGuideQuest)
			s.tracker.Sync(s.p)
			if _, err := s.tracker.Accept(s.p, content.ForageGuideQuest, s.clock.Env().Day); err != nil {
				t.Fatalf("%s: accept: %v", seed, err)
			}
			h.stand(h.ground(cabin.Pos.X+5, cabin.Pos.Z+5), 0)
			need := 3
			if se == core.Winter {
				need = 2
			}
			var kinds []string
			for pick := 0; pick < need; pick++ {
				h.tick(12)
				st := s.p.Quests[content.ForageGuideQuest]
				if st.Area == nil {
					t.Errorf("%s %v: no mark for pick %d (picked %v)", seed, se, pick+1, kinds)
					break
				}
				a := *st.Area
				if d := (core.Vec3{X: a.X, Z: a.Z}).DistXZ(cabin.Pos); d > 125 && se != core.Winter {
					t.Errorf("%s %v: pick %d marked %.0f m from the cabin: %q", seed, se, pick+1, d, a.Name)
				}
				if !strings.Contains(a.Name, ": ") {
					t.Errorf("%s %v: the mark does not say what the plant looks like: %q", seed, se, a.Name)
				}
				plants := s.world.ForageNear(a.X, a.Z, 0.5)
				if len(plants) == 0 {
					t.Fatalf("%s %v: no plant under the mark %+v", seed, se, a)
				}
				fp := plants[0]
				if !s.world.ForageReachable(fp) {
					t.Errorf("%s %v: marked plant %s cannot be walked up to", seed, se, fp.ID)
				}
				pl, _ := content.PlantByVeg(int(fp.Veg.Kind))
				for _, k := range kinds {
					if k == pl.ID {
						t.Errorf("%s %v: marked %s twice", seed, se, k)
					}
				}
				h.standBy(fp)
				if r := h.forage(fp.ID); !r.OK {
					t.Fatalf("%s %v: the marked %s cannot be picked: %+v", seed, se, pl.ID, r)
				}
				kinds = append(kinds, pl.ID)
			}
			// The next step is "cook something at the cabin kettle": the picks must allow it.
			if !s.canCookKnown() {
				t.Errorf("%s %v: picked %v but nothing known can be cooked from them", seed, se, kinds)
			}
			if i == 1 {
				t.Logf("%s %v: %v", seed, se, kinds)
			}
		}
	}
}

// [S3] A Fair Share (five plants in Greenhollow) gets the same mark.
func TestFairShareIsMarked(t *testing.T) {
	h := newHarness(t, true)
	s := h.s
	h.setSeason(core.Summer)
	cabin, _ := s.world.POI("cabin")
	h.stand(h.ground(cabin.Pos.X+5, cabin.Pos.Z+5), 0)
	s.p.Quests[content.TutorialQuest] = &proto.QuestState{Status: content.StatusTurnedIn, Progress: map[string]int{}}
	s.tracker.Sync(s.p)
	if _, err := s.tracker.Accept(s.p, "a_fair_share", s.clock.Env().Day); err != nil {
		t.Fatalf("accept: %v", err)
	}
	h.tick(12)
	a := s.p.Quests["a_fair_share"].Area
	if a == nil || !strings.Contains(a.Name, ": ") {
		t.Fatalf("A Fair Share has no named plant mark: %+v", a)
	}
}

func TestForageLookNeverClaimsTheWrongSeason(t *testing.T) {
	if l := content.ForageLook("elder", int(core.Winter)); strings.Contains(l, "flower") || strings.Contains(l, "berr") {
		t.Errorf("elder in winter: %q", l)
	}
	if l := content.ForageLook("elder", int(core.Spring)); !strings.Contains(l, "cream flower") {
		t.Errorf("elder in spring: %q", l)
	}
	for _, pl := range content.Plants() {
		if content.ForageLook(pl.ID, 0) == "" {
			t.Errorf("%s has no look", pl.ID)
		}
	}
}
