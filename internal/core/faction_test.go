package core

import "testing"

func TestFactionNames(t *testing.T) {
	want := map[string]string{
		"naturalists": "Field Naturalists",
		"research":    "Research Society",
		"rangers":     "Rangers",
		"outfitters":  "Finn's Outfitters",
		"unknown":     "unknown",
	}
	for k, v := range want {
		if got := FactionName(k); got != v {
			t.Errorf("FactionName(%q) = %q, want %q", k, got, v)
		}
	}
	if len(Factions) != 4 {
		t.Errorf("Factions = %v", Factions)
	}
}

func TestBaseStatsFoundation(t *testing.T) {
	s := BaseStats()
	// The pockets of your clothes: the Canvas Satchel adds 2×1 for the starting 5×4.
	if s.PackW != 3 || s.PackH != 3 || s.Capacity != 9 {
		t.Errorf("base pack %vx%v (capacity %v), want 3x3 (9)", s.PackW, s.PackH, s.Capacity)
	}
	// Feathers and signs glint from 20 m.
	if s.TrackSigns != 20 {
		t.Errorf("base trackSigns %v, want 20", s.TrackSigns)
	}
}
