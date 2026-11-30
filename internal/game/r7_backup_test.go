package game

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// [R7] A damaged save.json falls back to save.json.bak.
func TestCorruptSaveFallsBackToBackup(t *testing.T) {
	dir := t.TempDir()
	s := newSession(t, dir, testSeedText, false)
	s.hasSave = true
	s.p.Credits = 777
	if err := s.Save(); err != nil { // this one becomes save.json.bak
		t.Fatal(err)
	}
	id := s.adventureID
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "save.json"), []byte(`{"version": 3, "prof`), 0o644); err != nil {
		t.Fatal(err)
	}

	r := newSession(t, dir, testSeedText, false)
	if r.adventureID != id || r.p.Credits != 777 || !r.hasSave {
		t.Fatalf("the backup was not used: id %q (want %q), credits %d, hasSave %v", r.adventureID, id, r.p.Credits, r.hasSave)
	}
	w := welcomeOf(t, r)
	if !strings.Contains(w.SaveNotice, "damaged") || !strings.Contains(w.SaveNotice, "save.corrupt-") {
		t.Errorf("notice %q", w.SaveNotice)
	}
	if _, err := os.Stat(filepath.Join(dir, "save.json")); err != nil {
		t.Errorf("save.json was not restored: %v", err)
	}
}

// Without a usable backup the old behaviour stands: a fresh adventure and the notice.
func TestCorruptSaveAndCorruptBackupStartFresh(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"save.json", "save.json.bak"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := newSession(t, dir, testSeedText, false)
	if s.hasSave {
		t.Fatal("a fresh adventure must not offer Continue")
	}
	if w := welcomeOf(t, s); !strings.Contains(w.SaveNotice, "could not be opened") {
		t.Errorf("notice %q", w.SaveNotice)
	}
}
