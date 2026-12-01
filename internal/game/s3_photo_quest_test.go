package game

import (
	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"math"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/content"
	"github.com/Rik-Stokmans/wildcall/internal/field"
)

// clientApparentScale mirrors web/js/birds/visibility.js exaggeration() at the default
// naked-eye FOV (70°): what Photo.apparentScale the real client sends for a bird of
// true length `length` m at `dist` m. Scripted photographers in these tests send it so
// the engine grades what a player would have seen.
func clientApparentScale(length, dist float32) float32 {
	smooth := func(e0, e1, x float64) float64 {
		t := math.Max(0, math.Min(1, (x-e0)/(e1-e0)))
		return t * t * (3 - 2*t)
	}
	px := float64(length) / math.Max(float64(dist), 0.05) / (2 * math.Tan(70*math.Pi/360) / 720)
	t := smooth(math.Log(20), math.Log(3), math.Log(math.Max(px, 1e-3)))
	e := 1.35 + (2.8-1.35)*t
	small := 1 - smooth(0.2, 0.75, float64(length))
	return float32(1 + (e-1)*(0.12+(1-0.12)*small))
}

func TestClientApparentScaleMirror(t *testing.T) {
	// visibility.js: ~1.35 for a robin within ~5 m, ~2.8 beyond ~35 m; big birds ~true size.
	if a := clientApparentScale(0.14, 4); a < 1.3 || a > 1.5 {
		t.Errorf("robin at 4 m: %.2f", a)
	}
	if a := clientApparentScale(0.14, 40); a < 2.7 {
		t.Errorf("robin at 40 m: %.2f", a)
	}
	if a := clientApparentScale(0.95, 30); a > 1.3 {
		t.Errorf("heron at 30 m: %.2f", a)
	}
}

// [S3] A quest counts a photo only when the bird is its subject: large enough in the
// frame and not at its very edge; the reason is said plainly.
func TestQuestSubjectRule(t *testing.T) {
	for _, c := range []struct {
		b    field.PhotoBird
		ok   bool
		note string
	}{
		{field.PhotoBird{Size: 0.12, X: 0.1, Y: 0}, true, ""},
		{field.PhotoBird{Size: 0.03, X: 0, Y: 0}, false, field.NoteQuestTooSmall},
		{field.PhotoBird{Size: 0.2, X: 0.9, Y: 0}, false, field.NoteQuestEdge},
		{field.PhotoBird{Size: 0.2, X: 0.2, Y: -0.85}, false, field.NoteQuestEdge},
	} {
		ok, note := field.QuestSubject(c.b)
		if ok != c.ok || note != c.note {
			t.Errorf("%+v: %v %q, want %v %q", c.b, ok, note, c.ok, c.note)
		}
	}
	if field.NoteQuestTooSmall[:29] != "Too small in the frame for th" {
		t.Errorf("note: %q", field.NoteQuestTooSmall)
	}
}

// [S3] The note only appears when a photo objective was waiting for the bird.
func TestQuestPhotoNoteOnlyWhenWaiting(t *testing.T) {
	h := newHarness(t, true)
	s := h.s
	tiny := field.PhotoBird{Size: 0.02}
	for id := range s.p.Quests {
		delete(s.p.Quests, id)
	}
	if ok, why := s.questPhotoCounts(tiny, "eurasian_wren"); ok || why != "" {
		t.Errorf("no quest waiting: %v %q", ok, why)
	}
	if _, err := s.tracker.Accept(s.p, content.TutorialQuest, 1); err != nil {
		t.Fatal(err)
	}
	if _, why := s.questPhotoCounts(tiny, "eurasian_wren"); why != "" {
		t.Errorf("the tutorial is not at its photo step yet, but the note says %q", why)
	}
	st := s.p.Quests[content.TutorialQuest]
	q, _ := s.tracker.Quest(content.TutorialQuest)
	for _, o := range q.Objectives {
		if o.ID != "photograph" {
			st.Progress[o.ID] = max(o.Count, 1)
		}
	}
	if ok, why := s.questPhotoCounts(tiny, "eurasian_wren"); ok || why != field.NoteQuestTooSmall {
		t.Errorf("tutorial waiting: %v %q", ok, why)
	}
}

// clientPhotoFOV is the vertical FOV of the photo the real client sends for a camera
// at zoom (player/tools.js: fovFor at the default 70° view, then the 82 % viewfinder).
func clientPhotoFOV(zoom float32) float32 {
	half := math.Atan(math.Tan(35*math.Pi/180) / math.Max(1, float64(zoom)))
	return float32(2 * math.Atan(0.82*math.Tan(half)) * 180 / math.Pi)
}

// [S3] The first quest's photograph stays achievable for a player who zooms in: on
// five worlds, the scripted beginner of the tutorial test (watching from ~11 m)
// photographs the wren at the camera's full zoom with the field of view and
// enlargement the real client sends, and the quest completes within a few frames.
// A frame at 1x from the same spot is too small for the quest, and says so.
func TestFirstQuestPhotoOnFiveWorlds(t *testing.T) {
	if testing.Short() {
		t.Skip("plays five worlds")
	}
	for _, seed := range []string{"wren", "meadow", "harrow", "fern", "sam"} {
		t.Run(seed, func(t *testing.T) {
			h := newHarnessSeed(t, seed)
			s := h.s
			_, m, w := playTutorialToIdentify(t, h)
			h.send(proto.CIdentify, proto.Identify{Mystery: m.ID, Species: wrenID})
			if h.questProgress("unseen_singer", "identify") == 0 {
				t.Fatal("identify objective not reached")
			}
			shoot := func(zoom float32) (proto.PhotoResult, float32) {
				var b core.BirdState
				for i := 0; i < 15; i++ {
					var ok bool
					if b, ok = w.look("camera", zoom, false); !ok {
						t.Fatal("the wren vanished")
					}
					h.tick(1)
				}
				eye := w.feet.Add(core.V(0, 1.0, 0))
				b, _ = s.sim.Get(w.bird)
				yaw, pitch := aim(eye, b.Pos)
				h.take()
				h.send(proto.CPhoto, proto.Photo{X: eye.X, Y: eye.Y, Z: eye.Z, Yaw: yaw, Pitch: pitch,
					FOV: clientPhotoFOV(zoom), Aspect: 1.6, Sharp: 1, Img: testJPEG,
					ApparentScale: clientApparentScale(s.spAt(int(b.Species)).Look.Length, eye.Dist(b.Pos))})
				d, ok := h.last(proto.SPhoto)
				if !ok {
					t.Fatal("no photoResult")
				}
				return decodeAs[proto.PhotoResult](t, d), eye.Dist(b.Pos)
			}
			// At 1x first: never enough for the quest.
			if pr, dist := shoot(1); pr.Photo != nil && len(pr.Photo.Subjects) > 0 {
				t.Logf("1x at %.1f m: size %.3f, %d stars, notes %v", dist, pr.Photo.Subjects[0].Size, pr.Photo.Stars, pr.Notes)
				if h.questStatus("unseen_singer") == "complete" {
					t.Errorf("a 1x frame of a wren at %.1f m counted for the quest", dist)
				}
			}
			zoom := s.p.Stats.CamZoom
			done := false
			for attempt := 0; attempt < 11 && !done; attempt++ {
				pr, dist := shoot(zoom)
				if pr.Photo != nil && len(pr.Photo.Subjects) > 0 {
					t.Logf("%.0fx at %.1f m: size %.3f, %d stars, notes %v", zoom, dist, pr.Photo.Subjects[0].Size, pr.Photo.Stars, pr.Notes)
				}
				done = h.questStatus("unseen_singer") == "complete"
			}
			if !done {
				t.Fatalf("the tutorial photo did not count at %.0fx", zoom)
			}
		})
	}
}
