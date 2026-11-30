package game

import (
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/field"
)

// [INT] Round 8 replay: a photo at the seed ranked a perched blue tit first while three
// birds beside it were feeding; Finn's "bird in the act of feeding" did not count it.
func TestFeedingAlongsideCountsForTheQuest(t *testing.T) {
	perched := field.PhotoBird{ID: 1, Act: core.ActPerched, Size: 0.096, Visibility: 1}
	feeding := field.PhotoBird{ID: 2, Act: core.ActFeeding, Size: 0.125, Visibility: 1}
	speck := field.PhotoBird{ID: 3, Act: core.ActFeeding, Size: 0.02, Visibility: 1}
	hidden := field.PhotoBird{ID: 4, Act: core.ActFeeding, Size: 0.1, Visibility: 0.2}

	if b, ok := feedingAlongside([]field.PhotoBird{perched, feeding}); !ok || b.ID != 2 {
		t.Fatalf("a feeding bird beside a perched main subject was not used: %v %v", b, ok)
	}
	if _, ok := feedingAlongside([]field.PhotoBird{feeding, perched}); ok {
		t.Error("the main bird already feeds: nothing to swap")
	}
	if _, ok := feedingAlongside([]field.PhotoBird{perched, speck}); ok {
		t.Error("a speck in the corner must not stand in for the subject")
	}
	if _, ok := feedingAlongside([]field.PhotoBird{perched, hidden}); ok {
		t.Error("a bird hidden in cover must not stand in for the subject")
	}
	if _, ok := feedingAlongside([]field.PhotoBird{perched}); ok {
		t.Error("one bird: nothing to swap")
	}
}
