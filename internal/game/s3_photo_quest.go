package game

// [S3] Photos that ask for care: a quest only counts a photograph whose bird is really
// its subject (field.QuestSubject: large enough in the frame and not at its very
// edge). The stars are unchanged. When a photo objective was waiting for this bird
// and the frame did not count, the photo's notes say why, first.

import (
	"github.com/Rik-Stokmans/wildcall/internal/content"
	"github.com/Rik-Stokmans/wildcall/internal/field"
)

// photoQuestWaiting reports whether an active quest has an unfinished photo objective
// this species could satisfy (by kind and target only; the other filters are the
// tracker's).
func (s *Session) photoQuestWaiting(speciesID string) bool {
	if s.p == nil {
		return false
	}
	for id, st := range s.p.Quests {
		if st == nil || st.Status != content.StatusActive {
			continue
		}
		q, ok := s.tracker.Quest(id)
		if !ok {
			continue
		}
		cur, _ := s.tracker.Current(s.p, id)
		for i := range q.Objectives {
			o := &q.Objectives[i]
			if o.Kind != content.KindPhoto || st.Progress[o.ID] >= max(o.Count, 1) {
				continue
			}
			if q.Ordered && o.ID != cur.ID {
				continue // an ordered quest only looks at its current step
			}
			if o.Target == "" || o.Target == content.TargetAny || o.Target == speciesID {
				return true
			}
		}
	}
	return false
}

// questPhotoCounts reports whether a quest may count the photo of b (species
// speciesID) and, when it may not and a quest was waiting, the note saying why.
func (s *Session) questPhotoCounts(b field.PhotoBird, speciesID string) (bool, string) {
	ok, note := field.QuestSubject(b)
	if ok || !s.photoQuestWaiting(speciesID) {
		return ok, ""
	}
	return false, note
}
