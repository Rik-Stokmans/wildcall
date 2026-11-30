package game

// [foundation] Welcome.adventureId / build / saveNotice and the lure message.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

func welcomeOf(t *testing.T, s *Session) proto.Welcome {
	t.Helper()
	out := &capture{}
	s.Attach(out)
	b, _ := json.Marshal(proto.Hello{Name: "Tester"})
	s.Handle(proto.CHello, b)
	out.mu.Lock()
	defer out.mu.Unlock()
	for i := len(out.msgs) - 1; i >= 0; i-- {
		if out.msgs[i].T == proto.SWelcome {
			return decodeAs[proto.Welcome](t, out.msgs[i].D)
		}
	}
	t.Fatal("no welcome")
	return proto.Welcome{}
}

func TestAdventureIDStablePerSaveNewPerAdventure(t *testing.T) {
	dir := t.TempDir()
	s := newSession(t, dir, testSeedText, false)
	w := welcomeOf(t, s)
	if w.AdventureID == "" || w.Build == "" || w.Version != proto.Version || w.SaveNotice != "" {
		t.Fatalf("welcome identity: id %q build %q version %q notice %q", w.AdventureID, w.Build, w.Version, w.SaveNotice)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	// The same save, opened again (a relaunch): the same adventure.
	s2 := newSession(t, dir, testSeedText, false)
	if w2 := welcomeOf(t, s2); w2.AdventureID != w.AdventureID {
		t.Errorf("reloaded adventure id %q, want %q", w2.AdventureID, w.AdventureID)
	}
	// New Adventure: a new id, even on the same seed.
	out := &capture{}
	s2.Attach(out)
	b, _ := json.Marshal(proto.Hello{Name: "Tester", NewGame: true, Seed: testSeedText})
	s2.Handle(proto.CHello, b)
	var w3 proto.Welcome
	for _, m := range out.msgs {
		if m.T == proto.SWelcome {
			w3 = decodeAs[proto.Welcome](t, m.D)
		}
	}
	if w3.AdventureID == "" || w3.AdventureID == w.AdventureID {
		t.Errorf("new adventure id %q (old %q)", w3.AdventureID, w.AdventureID)
	}
}

func TestLegacySaveGetsStableAdventureID(t *testing.T) {
	dir := t.TempDir()
	s := newSession(t, dir, testSeedText, false)
	s.adventureID = "" // a save written before adventure ids
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	a := welcomeOf(t, newSession(t, dir, testSeedText, false)).AdventureID
	b := welcomeOf(t, newSession(t, dir, testSeedText, false)).AdventureID
	if a == "" || a != b || !strings.HasPrefix(a, "seed-") {
		t.Errorf("legacy ids %q, %q", a, b)
	}
}

func TestSaveNoticeWhenSaveUnreadable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "save.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newSession(t, dir, testSeedText, false)
	w := welcomeOf(t, s)
	if !strings.Contains(w.SaveNotice, "could not be opened") || !strings.Contains(w.SaveNotice, "save.corrupt-") {
		t.Errorf("save notice %q", w.SaveNotice)
	}
	// Starting a New Adventure clears it.
	out := &capture{}
	s.Attach(out)
	b, _ := json.Marshal(proto.Hello{Name: "Tester", NewGame: true})
	s.Handle(proto.CHello, b)
	for _, m := range out.msgs {
		if m.T == proto.SWelcome {
			if w := decodeAs[proto.Welcome](t, m.D); w.SaveNotice != "" {
				t.Errorf("notice survived a new adventure: %q", w.SaveNotice)
			}
		}
	}
}

func TestLureMessageCarriesRadiusAndLife(t *testing.T) {
	l := lure{id: 3, kind: "seed", ttl: 420}
	if m := l.msg(true); m.Radius != seedRadius || m.Life != 420 || !m.Active { // [R1] seed draws from seedRadius
		t.Errorf("active seed: %+v", m)
	}
	if m := l.msg(false); m.Life != 0 || m.Active {
		t.Errorf("expired seed: %+v", m)
	}
	if m := (lure{id: 1, kind: "feeder", ttl: 1e9, permanent: true}).msg(true); m.Life != 0 {
		t.Errorf("feeder life %v, want 0 (lasts)", m.Life)
	}
}
