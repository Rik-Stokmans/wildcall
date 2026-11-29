package game

import (
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// [P7] Climbing the Old Watchtower charts the land around it, once.
func TestTowerPlatformChartsTheMap(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	tower, _ := s.world.POI("old_watchtower")
	ground := s.world.HeightAt(tower.Pos.X, tower.Pos.Z)
	before := exploredCells(s)

	// At the foot of the tower: nothing beyond the usual 48 m.
	foot := tower.Pos
	foot.Y = ground
	h.stand(foot, 0)
	h.tick(12)
	if s.p.Flags[vistaFlag("old_watchtower")] {
		t.Fatal("charted from the ground")
	}
	afterFoot := exploredCells(s)

	top := foot
	top.Y = ground + oldTowerPlatformForTest
	h.take()
	h.stand(top, 0)
	h.tick(12)
	if !s.p.Flags[vistaFlag("old_watchtower")] {
		t.Fatal("climbing the tower did not chart the map")
	}
	got := exploredCells(s) - afterFoot
	if got < 150 { // a 250 m circle is ~190 cells of 32 m
		t.Fatalf("only %d new cells charted from the platform (before %d)", got, before)
	}
	toasts := 0
	for _, m := range h.take() {
		if m.T == proto.SToast && decodeAs[proto.Toast](t, m.D).Title == "Map filled in" {
			toasts++
		}
	}
	if toasts != 1 {
		t.Fatalf("%d 'Map filled in' toasts, want 1", toasts)
	}
	// Down and up again: once per place.
	h.stand(foot, 0)
	h.tick(12)
	h.stand(top, 0)
	h.tick(12)
	for _, m := range h.take() {
		if m.T == proto.SToast && decodeAs[proto.Toast](t, m.D).Title == "Map filled in" {
			t.Fatal("charted twice")
		}
	}
}

const oldTowerPlatformForTest = 7.93

func exploredCells(s *Session) int {
	n := 0
	for _, mask := range s.p.Explored {
		for _, b := range mask {
			for ; b != 0; b &= b - 1 {
				n++
			}
		}
	}
	return n
}
