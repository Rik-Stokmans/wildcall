package game

// [INT] Round 8 integration: which bird of a photo the quests hear about.

import (
	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/field"
)

// feedingAlongside returns a feeding bird of the frame when the bird the photo is
// scored on (birds[0]) is not feeding and the feeding one shows about as well: at
// least 60% of its size in the frame and half its visibility. A frame of tits and
// finches at scattered seed is a photograph of birds feeding, whichever of them the
// composition happened to rank first.
func feedingAlongside(birds []field.PhotoBird) (field.PhotoBird, bool) {
	if len(birds) < 2 || birds[0].Act == core.ActFeeding {
		return field.PhotoBird{}, false
	}
	main := birds[0]
	for _, b := range birds[1:] {
		if b.Act == core.ActFeeding && b.Size >= 0.6*main.Size && b.Visibility >= 0.5*main.Visibility {
			return b, true
		}
	}
	return field.PhotoBird{}, false
}
