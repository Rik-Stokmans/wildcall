package game

// [P8] Friend-ready rules of the session: "Continue" only after play began, saves
// right after milestones, the one-time repack toast and the optional player name.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

func helloWelcome(t *testing.T, s *Session, h proto.Hello) (proto.Welcome, *capture) {
	t.Helper()
	out := &capture{}
	s.Attach(out)
	b, _ := json.Marshal(h)
	s.Handle(proto.CHello, b)
	for _, m := range out.msgs {
		if m.T == proto.SWelcome {
			return decodeAs[proto.Welcome](t, m.D), out
		}
	}
	t.Fatal("no welcome")
	return proto.Welcome{}, out
}

func waitSaved(s *Session) {
	for i := 0; i < 500 && s.saving.Load(); i++ {
		time.Sleep(5 * time.Millisecond)
	}
}

// Opening the app and looking at the title (hello, no pose) must not create an
// adventure that the next launch offers as "Continue".
func TestTitleOnlyVisitDoesNotOfferContinue(t *testing.T) {
	dir := t.TempDir()
	s := newSession(t, dir, testSeedText, false)
	if w, _ := helloWelcome(t, s, proto.Hello{Name: "Naturalist"}); w.HasSave {
		t.Fatal("a fresh install offers Continue")
	}
	s.Detach() // quit from the title
	s2 := newSession(t, dir, testSeedText, false)
	if w, _ := helloWelcome(t, s2, proto.Hello{Name: "Naturalist"}); w.HasSave {
		t.Fatal("a title-only visit is offered as Continue on the next launch")
	}
	// Entering play (the first pose) makes it a real adventure.
	feet := s2.p.Pos
	s2.Handle(proto.CPose, toJSON(t, standPose(feet, 0)))
	if !s2.hasSave {
		t.Fatal("the first pose did not mark the adventure as existing")
	}
	s2.Detach()
	s3 := newSession(t, dir, testSeedText, false)
	if w, _ := helloWelcome(t, s3, proto.Hello{Name: "Naturalist"}); !w.HasSave {
		t.Fatal("an adventure that was played is not offered as Continue")
	}
}

// A milestone (here a purchase-sized change of credits and a level) is written at
// once, not at the next 30 s autosave: a crash right after keeps it.
func TestMilestoneSavesImmediately(t *testing.T) {
	h := newHarness(t, true)
	s := h.s
	h.stand(s.p.Pos, 0) // in play
	waitSaved(s)
	s.p.Credits += 111
	s.p.Level++
	h.send(proto.CDebug, proto.DebugMsg{Cmd: "time"}) // any message runs the check
	waitSaved(s)
	raw, err := os.ReadFile(filepath.Join(h.dir, "save.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Profile proto.Profile `json:"profile"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if f.Profile.Credits != s.p.Credits || f.Profile.Level != s.p.Level {
		t.Fatalf("save has credits %d level %d, want %d / %d", f.Profile.Credits, f.Profile.Level, s.p.Credits, s.p.Level)
	}
	// From the tick as well (XP from watching can level up between messages).
	s.p.Level++
	h.tick(12)
	waitSaved(s)
	raw, _ = os.ReadFile(filepath.Join(h.dir, "save.json"))
	_ = json.Unmarshal(raw, &f)
	if f.Profile.Level != s.p.Level {
		t.Fatalf("tick level-up not saved: %d, want %d", f.Profile.Level, s.p.Level)
	}
}

// An old save whose pack no longer fits is repacked; the player is told once, when
// play begins, and not before (the title screen).
func TestRepackToastOnceWhenPlayBegins(t *testing.T) {
	js := `{"version":2,"seed":5,"profile":{"name":"Old Hand","level":4,"rank":2,
		"inventory":[{"item":"headphones","qty":1},{"item":"field_stool","qty":1},{"item":"film_roll","qty":9},
			{"item":"tripod","qty":1},{"item":"explorer_binoculars","qty":1},
			{"item":"pocket_guide","qty":1},{"item":"blackberry","qty":7},{"item":"seed_mix","qty":8}],
		"storage":[],
		"equipped":{"optics":"basic_binoculars","camera":"starter_camera","backpack":"canvas_satchel"}}}`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "save.json"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newSession(t, dir, "", true)
	if len(s.repacked) == 0 {
		t.Fatal("nothing reported as moved to storage")
	}
	_, out := helloWelcome(t, s, proto.Hello{Name: "x"})
	count := func() int {
		n := 0
		for _, m := range out.msgs {
			if m.T == proto.SToast && decodeAs[proto.Toast](t, m.D).Title == "Your pack was repacked" {
				n++
			}
		}
		return n
	}
	if count() != 0 {
		t.Fatal("the repack toast came on the title screen")
	}
	pose := toJSON(t, standPose(s.p.Pos, 0))
	s.Handle(proto.CPose, pose)
	s.Handle(proto.CPose, pose)
	if count() != 1 {
		t.Fatalf("repack toasts: %d, want 1", count())
	}
}

func TestMovedToStorage(t *testing.T) {
	got := movedToStorage(
		map[string]int{"seed_mix": 8, "tripod": 1, "film_roll": 9},
		map[string]int{"oats": 4},
		map[string]int{"tripod": 1, "film_roll": 9},
		map[string]int{"oats": 4, "seed_mix": 8})
	if len(got) != 1 || got[0] != "seed_mix" {
		t.Fatalf("moved %v", got)
	}
}

// A new game without a name keeps none (screens show the rank instead), and the
// boot hello's placeholder never becomes a name; a real one given later sticks.
func TestPlayerNameIsOptional(t *testing.T) {
	s := newSession(t, t.TempDir(), testSeedText, false)
	// progress.Normalize keeps "Naturalist" as the placeholder; the client shows the
	// rank instead of it.
	unnamed := func() bool { return s.p.Name == "" || s.p.Name == "Naturalist" }
	if !unnamed() {
		t.Fatalf("new adventure name %q, want none", s.p.Name)
	}
	helloWelcome(t, s, proto.Hello{Name: "Naturalist"})
	if !unnamed() {
		t.Fatalf("the placeholder became a name: %q", s.p.Name)
	}
	helloWelcome(t, s, proto.Hello{Name: "Robin", NewGame: true})
	if s.p.Name != "Robin" {
		t.Fatalf("name %q, want Robin", s.p.Name)
	}
	helloWelcome(t, s, proto.Hello{Name: "Naturalist"})
	if s.p.Name != "Robin" {
		t.Fatalf("a later hello replaced the name: %q", s.p.Name)
	}
}

func toJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
