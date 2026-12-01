package content

import (
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// [INT] Round 9 friend test: after handing in the tracked quest, an active one (Tea at
// the Cabin) was left untracked and the HUD tracker went blank, taking its plant line
// with it. The tracker now moves on to a quest still under way.
func TestTurnInTracksTheNextQuest(t *testing.T) {
	tr := defaultTracker()
	p := &proto.Profile{Quests: map[string]*proto.QuestState{
		"perfect_moment":   {Status: StatusComplete, Tracked: true, Day: 1, Progress: map[string]int{"feeding": 1}},
		"tea_at_the_cabin": {Status: StatusActive, Day: 1, Progress: map[string]int{}},
		"golden_hour":      {Status: StatusAvailable},
	}}
	if _, err := tr.TurnIn(p, "perfect_moment"); err != nil {
		t.Fatal(err)
	}
	if got := Tracked(p); got != "tea_at_the_cabin" {
		t.Fatalf("tracked after the hand-in = %q, want tea_at_the_cabin", got)
	}
	// An untracked hand-in leaves the player's choice alone.
	p.Quests["tea_at_the_cabin"].Status = StatusComplete
	p.Quests["tea_at_the_cabin"].Tracked = false
	if _, err := tr.TurnIn(p, "tea_at_the_cabin"); err != nil {
		t.Fatal(err)
	}
	if got := Tracked(p); got != "" {
		t.Fatalf("tracked = %q, want none", got)
	}
}
