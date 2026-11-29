package field

import (
	"math"
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// shotAt aims a sharp, steady camera at a point with the given vertical FOV.
func shotAt(target core.Vec3, fov float32) proto.Photo {
	p := lookAt(standing(), target)
	return proto.Photo{X: p.X, Y: p.Y, Z: p.Z, Yaw: p.Yaw, Pitch: p.Pitch, FOV: fov, Aspect: 1.5, Sharp: 1, Shake: 0}
}

func hasTag(tags []string, tag string) bool { return contains(tags, tag) }

func hasNote(notes []string, note string) bool { return contains(notes, note) }

func TestPhotoEmptySky(t *testing.T) {
	c, _ := newCtx()
	s := ScorePhoto(c, shotAt(north(30, 20), 20), nil)
	if s.Meta.Stars != 0 || s.Meta.Score != 0 || len(s.Meta.Subjects) != 0 || len(s.Birds) != 0 {
		t.Errorf("empty sky should score 0 stars: %+v", s.Meta)
	}
	// A bird outside the frame does not count either.
	b := birdAt(1, spRobin, core.V(origin.X+20, origin.Y, origin.Z), core.ActPerched, 0.1)
	if s := ScorePhoto(c, shotAt(north(30, 0), 20), []core.BirdState{b}); s.Meta.Stars != 0 {
		t.Errorf("bird outside the frame: %d stars", s.Meta.Stars)
	}
}

func TestPhotoGoodShot(t *testing.T) {
	c, _ := newCtx()
	c.Stats.CamQuality = 0.8
	b := birdAt(1, spRobin, north(4, 0), core.ActFeeding, 0.1)
	s := ScorePhoto(c, shotAt(b.Pos, 8), []core.BirdState{b})
	m := s.Meta
	if m.Stars < 4 {
		t.Errorf("centred, sharp, close bird in good light: %d stars (%+v)", m.Stars, m)
	}
	if !hasTag(m.Tags, "behavior:feeding") {
		t.Errorf("behaviour tag missing: %v", m.Tags)
	}
	if len(m.Subjects) != 1 || m.Subjects[0].Species != "" || m.Subjects[0].Behavior != "feeding" {
		t.Errorf("unidentified subject must not be named: %+v", m.Subjects)
	}
	if s.Birds[0].Species != spRobin {
		t.Errorf("server-side truth missing")
	}
	for _, v := range []int{m.Focus, m.Composition, m.Distance, m.Lighting, m.Visibility} {
		if v < 0 || v > 100 {
			t.Errorf("sub-score out of range: %+v", m)
		}
	}
	// Identified species are named.
	c.Know = &Memory{Known: map[string]bool{"test_robin": true}}
	if s := ScorePhoto(c, shotAt(b.Pos, 8), []core.BirdState{b}); s.Meta.Subjects[0].Species != "test_robin" {
		t.Errorf("identified subject should carry its id")
	}
	// A flying subject is tagged flight.
	f := b
	f.Act = core.ActFlying
	if s := ScorePhoto(c, shotAt(f.Pos, 8), []core.BirdState{f}); !hasTag(s.Meta.Tags, "flight") {
		t.Errorf("flight tag missing: %v", s.Meta.Tags)
	}
}

func TestPhotoCamQualityCaps(t *testing.T) {
	c, _ := newCtx()
	b := birdAt(1, spRobin, north(4, 0), core.ActPerched, 0.1)
	ph := shotAt(b.Pos, 8)
	c.Stats.CamQuality = 1
	best := ScorePhoto(c, ph, []core.BirdState{b})
	c.Stats.CamQuality = 0.5
	capped := ScorePhoto(c, ph, []core.BirdState{b})
	if capped.Meta.Score > 70 || !capped.Capped || !hasNote(capped.Notes, capNote) {
		t.Errorf("CamQuality 0.5 caps at 70: score %d capped %v notes %v", capped.Meta.Score, capped.Capped, capped.Notes)
	}
	if best.Meta.Score <= capped.Meta.Score {
		t.Errorf("better camera should score higher: %d <= %d", best.Meta.Score, capped.Meta.Score)
	}
	c.Stats.CamQuality = 0
	if s := ScorePhoto(c, ph, []core.BirdState{b}); s.Meta.Score > 40 {
		t.Errorf("CamQuality 0 caps at 40: %d", s.Meta.Score)
	}
}

func TestPhotoNotesAndTags(t *testing.T) {
	c, _ := newCtx()
	c.Stats.CamQuality = 1
	b := birdAt(1, spRobin, north(4, 0), core.ActPerched, 0.1)

	soft := shotAt(b.Pos, 8)
	soft.Sharp = 0.6
	if s := ScorePhoto(c, soft, []core.BirdState{b}); !hasNote(s.Notes, "Slightly soft - let the focus settle") {
		t.Errorf("soft focus note missing: %v", s.Notes)
	}

	eve := *c
	eve.Env.Time, eve.Env.Light = 19.5, 0.5
	s := ScorePhoto(&eve, shotAt(b.Pos, 8), []core.BirdState{b})
	if !hasNote(s.Notes, "Lovely evening light") || !hasTag(s.Meta.Tags, "golden hour") {
		t.Errorf("golden hour: notes %v tags %v", s.Notes, s.Meta.Tags)
	}

	far := birdAt(2, spRobin, north(35, 0), core.ActPerched, 0.1)
	if s := ScorePhoto(c, shotAt(far.Pos, 10), []core.BirdState{far}); !hasNote(s.Notes, "Too far for detail") || s.Meta.Stars == 0 {
		t.Errorf("far bird: stars %d notes %v", s.Meta.Stars, s.Notes)
	}

	hid := birdAt(3, spWren, north(4, -0.6), core.ActPerched, 0.9)
	if s := ScorePhoto(c, shotAt(hid.Pos, 8), []core.BirdState{hid}); !hasNote(s.Notes, "Hidden behind foliage") {
		t.Errorf("hidden bird: %v (vis %d)", s.Notes, s.Meta.Visibility)
	}

	// Score ordering: a sharp shot beats a shaky one.
	shaky := shotAt(b.Pos, 8)
	shaky.Shake = 1
	if a, z := ScorePhoto(c, shotAt(b.Pos, 8), []core.BirdState{b}), ScorePhoto(c, shaky, []core.BirdState{b}); z.Meta.Score >= a.Meta.Score {
		t.Errorf("shake should cost score")
	}

	// Exceptional + rare tag only for an identified rare subject.
	r := b
	r.Flags = core.FlagRarePlumage
	s = ScorePhoto(c, shotAt(r.Pos, 8), []core.BirdState{r})
	if !s.Rare || hasTag(s.Meta.Tags, "rare") {
		t.Errorf("rare plumage of an unknown species: Rare=%v tags=%v", s.Rare, s.Meta.Tags)
	}
	c.Know = &Memory{Known: map[string]bool{"test_robin": true}}
	s = ScorePhoto(c, shotAt(r.Pos, 8), []core.BirdState{r})
	if !hasTag(s.Meta.Tags, "rare") {
		t.Errorf("identified rare subject should be tagged rare: %v", s.Meta.Tags)
	}
	if s.Meta.Score >= 90 && !hasTag(s.Meta.Tags, "exceptional") {
		t.Errorf("score %d without exceptional tag", s.Meta.Score)
	}
}

func TestPhotoMomentBonus(t *testing.T) {
	c, _ := newCtx()
	c.Stats.CamQuality = 1
	b := birdAt(1, spRobin, north(6, 0), core.ActBathing, 0.1)
	ph := shotAt(b.Pos, 8)
	ph.Sharp = 0.8
	base := ScorePhoto(c, ph, []core.BirdState{b}).Meta.Score
	c.Stats.MomentBonus = 1
	if got := ScorePhoto(c, ph, []core.BirdState{b}).Meta.Score; got <= base {
		t.Errorf("MomentBonus should add to behaviour photos: %d <= %d", got, base)
	}
}

const capNote = "This camera has given all it can - better glass would do the scene justice"

// frameFOV is the vertical FOV the client sends for the viewfinder frame (82 % of the
// screen height, web/js/player/optics.js FRAME_SHARE) at a magnification.
func frameFOV(baseFOV, zoom float64) float32 {
	return float32(2 * math.Atan(0.82*math.Tan(baseFOV*math.Pi/360)/zoom) * 180 / math.Pi)
}

func TestPhotoApparentSize(t *testing.T) {
	c, _ := newCtx()
	c.Stats.CamQuality = 0.6 // the starter camera
	// A wren 12 m off with the starter camera at 1.0x (70 deg view): the client draws it
	// about 2x larger than life, and still it is a few pixels: "too small to show",
	// never "No bird".
	w := birdAt(1, spWren, north(12, 0), core.ActPerched, 0)
	ph := shotAt(w.Pos, frameFOV(70, 1))
	ph.ApparentScale = 2.06
	s := ScorePhoto(c, ph, []core.BirdState{w})
	if s.Meta.Stars != 0 || len(s.Notes) != 1 || s.Notes[0] != NoteTooSmall {
		t.Errorf("wren at 12 m, 1x: stars %d notes %v", s.Meta.Stars, s.Notes)
	}
	// The same wren from 6 m at full zoom (3x) scores two or three stars.
	w.Pos = north(6, 0)
	ph = shotAt(w.Pos, frameFOV(70, 3))
	ph.ApparentScale = 1.4
	s = ScorePhoto(c, ph, []core.BirdState{w})
	if s.Meta.Stars < 2 || s.Meta.Stars > 3 {
		t.Errorf("wren at 6 m, 3x: %d stars (%+v)", s.Meta.Stars, s.Meta)
	}
	// An empty frame still says so.
	if s := ScorePhoto(c, shotAt(north(30, 20), 20), nil); s.Notes[0] != NoteNoBird {
		t.Errorf("empty frame note: %v", s.Notes)
	}
	// The scale is clamped: a forged huge factor cannot make a speck a portrait.
	w.Pos = north(12, 0)
	ph = shotAt(w.Pos, frameFOV(70, 1))
	ph.ApparentScale = 50
	if s := ScorePhoto(c, ph, []core.BirdState{w}); s.Meta.Stars > 1 {
		t.Errorf("apparentScale must be clamped: %d stars", s.Meta.Stars)
	}
}

func TestPhotoSpeckCapsAtOneStar(t *testing.T) {
	c, _ := newCtx()
	c.Stats.CamQuality = 1
	// A robin just above the minimum: under 10 px of a 360-px photo, everything else
	// perfect. One star at most.
	for _, d := range []float32{16, 18, 20} {
		b := birdAt(1, spRobin, north(d, 0), core.ActPerched, 0)
		s := ScorePhoto(c, shotAt(b.Pos, 20), []core.BirdState{b})
		if len(s.Birds) == 1 && s.Birds[0].Size*360 < 10 && s.Meta.Stars > 1 {
			t.Errorf("robin %v px tall: %d stars", s.Birds[0].Size*360, s.Meta.Stars)
		}
	}
	if weakLinkCap(100, 100, 100, 3.0/360) >= 40 {
		t.Errorf("a 3-px subject must cap below two stars: %v", weakLinkCap(100, 100, 100, 3.0/360))
	}
	if weakLinkCap(100, 100, 100, sizeFullAt) < 100 {
		t.Errorf("from 15%% of the frame height size no longer limits")
	}
}

func TestPhotoNightCapsAtTwoStars(t *testing.T) {
	c, _ := newCtx()
	c.Stats.CamQuality = 1
	c.Env.Time, c.Env.Light = 21.5, 0.03
	b := birdAt(1, spRobin, north(5, 0), core.ActPerched, 0)
	s := ScorePhoto(c, shotAt(b.Pos, 8), []core.BirdState{b})
	if s.Meta.Stars > 2 || !hasNote(s.Notes, "Too dark for a clean exposure") {
		t.Errorf("21:30 photo: %d stars, lighting %d, notes %v", s.Meta.Stars, s.Meta.Lighting, s.Notes)
	}
	// Golden hour is not hurt.
	g := *c
	g.Env.Time, g.Env.Light = 19.5, 0.5
	if s := ScorePhoto(&g, shotAt(b.Pos, 8), []core.BirdState{b}); s.Meta.Stars < 4 {
		t.Errorf("golden hour: %d stars", s.Meta.Stars)
	}
}

func TestPhotoStarterCanReachFourStars(t *testing.T) {
	c, _ := newCtx()
	c.Stats.CamQuality = 0.6
	b := birdAt(1, spRobin, north(4, 0), core.ActPerched, 0)
	ph := shotAt(b.Pos, frameFOV(70, 3))
	ph.ApparentScale = 1.35
	s := ScorePhoto(c, ph, []core.BirdState{b})
	if s.Meta.Stars != 4 {
		t.Errorf("perfect starter shot: %d stars (%+v)", s.Meta.Stars, s.Meta)
	}
	if s.Capped && s.Meta.Score < 76 {
		t.Errorf("cap note on a shot that did not reach the cap")
	}
	// A poor shot with the same camera never gets the "better glass" note.
	ph.Sharp = 0.3
	if s := ScorePhoto(c, ph, []core.BirdState{b}); s.Capped || hasNote(s.Notes, capNote) {
		t.Errorf("cap note on a soft shot: %v", s.Notes)
	}
}

func TestPhotoCompositionStatMeansPoints(t *testing.T) {
	c, _ := newCtx()
	c.Stats.CamQuality = 1
	b := birdAt(1, spRobin, north(8, 0), core.ActPerched, 0)
	ph := shotAt(b.Pos, 10)
	base := ScorePhoto(c, ph, []core.BirdState{b}).Meta.Composition
	c.Stats.Composition = 0.15 // Wildlife Composition rank 1: "+15 points"
	if got := ScorePhoto(c, ph, []core.BirdState{b}).Meta.Composition; got-base != 15 && got != 100 {
		t.Errorf("composition 0.15 should add 15 points: %d -> %d", base, got)
	}
}

func TestPhotoShakeNoteNamesRealControls(t *testing.T) {
	c, _ := newCtx()
	b := birdAt(1, spRobin, north(4, 0), core.ActPerched, 0)
	ph := shotAt(b.Pos, 8)
	ph.Shake, ph.Sharp = 1, 0.5
	s := ScorePhoto(c, ph, []core.BirdState{b})
	for _, n := range s.Notes {
		if strings.Contains(n, "breathe") {
			t.Errorf("the camera has no breath hold: %q", n)
		}
	}
	if !hasNote(s.Notes, "Camera shake blurred the shot - brace, crouch, sit or stand still a moment first") {
		t.Errorf("shake note: %v", s.Notes)
	}
}
