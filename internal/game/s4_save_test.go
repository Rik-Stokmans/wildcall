package game

import (
	"testing"
	"time"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// [S4] The runner saves at least every autosaveWall real seconds once the player is
// in the adventure, and the save carries the position of the last pose.
func TestAutosaveOnTheWallClock(t *testing.T) {
	dir := t.TempDir()
	s := newSession(t, dir, testSeedText, false)
	t0 := time.Now()
	s.autosaveDue(t0) // not started: nothing
	if !s.lastAutosave.IsZero() {
		t.Fatal("an unstarted adventure was autosaved")
	}
	s.hasSave = true
	s.autosaveDue(t0) // starts the cadence
	s.p.Pos = core.V(12.5, 3, -40.25)
	s.autosaveDue(t0.Add(autosaveWall - time.Second))
	if !s.lastAutosave.Equal(t0) {
		t.Fatal("saved before autosaveWall")
	}
	s.autosaveDue(t0.Add(autosaveWall))
	for i := 0; i < 200 && s.saving.Load(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	f, _, _, err := s.cfg.Store.Load()
	if err != nil || f == nil {
		t.Fatalf("no save: %v", err)
	}
	if f.Profile.Pos.DistXZ(core.V(12.5, 3, -40.25)) > 0.01 {
		t.Fatalf("saved position %+v", f.Profile.Pos)
	}
	if autosaveWall > 15*time.Second {
		t.Fatalf("autosaveWall %v: at most 15 s of play may be lost", autosaveWall)
	}
}
