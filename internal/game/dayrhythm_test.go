package game

import (
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/env"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// Phase 3 (P4): the day's rhythm in the session — hides conceal, the Creek Hide's
// tray is stocked and drawn, the season turning is announced without the narrator,
// and the HUD phase follows the light.

func toastsSince(t *testing.T, h *harness, from int) []proto.Toast {
	t.Helper()
	h.take()
	var out []proto.Toast
	for _, m := range h.all[from:] {
		if m.T == proto.SToast {
			out = append(out, decodeAs[proto.Toast](t, m.D))
		}
	}
	return out
}

func TestHideConcealsAndSaysSoOnce(t *testing.T) {
	h := newHarness(t, true)
	s := h.s
	hide, ok := s.world.POI("hide_creek")
	if !ok {
		t.Fatal("no Creek Hide")
	}
	h.standNear("cabin", 3)
	h.tick(10)
	open := s.observer()
	if s.day.inHide {
		t.Fatal("in a hide at the cabin")
	}
	h.take()
	from := len(h.all)
	h.stand(hide.Pos, hide.Yaw)
	h.tick(10)
	in := s.observer()
	if !s.day.inHide {
		t.Fatal("standing in the Creek Hide is not in a hide")
	}
	if in.Stealth > open.Stealth*hideStealth+1e-6 || in.Settle < open.Settle*hideSettle-1e-6 {
		t.Fatalf("hide not folded in: stealth %v -> %v, settle %v -> %v", open.Stealth, in.Stealth, open.Settle, in.Settle)
	}
	var told int
	for _, tt := range toastsSince(t, h, from) {
		if tt.Title == "In the hide" {
			told++
		}
	}
	if told != 1 || !s.p.Flags[flagToldHide] {
		t.Fatalf("hide toast sent %d times", told)
	}
	// Out and back in: no second toast.
	h.standNear("cabin", 3)
	h.tick(10)
	from = len(h.all)
	h.stand(hide.Pos, hide.Yaw)
	h.tick(10)
	for _, tt := range toastsSince(t, h, from) {
		if tt.Title == "In the hide" {
			t.Fatal("the hide toast came again")
		}
	}
}

func TestHideFeederIsStockedAndDrawn(t *testing.T) {
	h := newHarness(t, true)
	s := h.s
	spot, ok := hideFeederSpot(s.world)
	if !ok {
		t.Fatal("no spot for the Creek Hide's feeder")
	}
	hide, _ := s.world.POI("hide_creek")
	if d := spot.DistXZ(hide.Pos); d < 3 || d > hideFeederDist+0.01 {
		t.Fatalf("feeder %.1f m from the hide", d)
	}
	h.take()
	from := len(h.all)
	h.standNear("cabin", 3)
	h.tick(5)
	h.take()
	var lures []proto.LureMsg
	for _, m := range h.all[from:] {
		if m.T == proto.SLure {
			lures = append(lures, decodeAs[proto.LureMsg](t, m.D))
		}
	}
	if len(lures) != 1 || lures[0].ID != hideFeederID || lures[0].Kind != "feeder" || !lures[0].Active {
		t.Fatalf("lure messages %+v", lures)
	}
	if st := s.sim.Stats(); st.Lures < 1 {
		t.Fatal("the hide feeder is not in the ecosystem")
	}
	// Once per ecosystem, however long the session runs.
	n := s.sim.Stats().Lures
	h.tick(20)
	if s.sim.Stats().Lures != n {
		t.Fatal("the hide feeder was added twice")
	}
}

func TestSeasonChangeToast(t *testing.T) {
	h := newHarness(t, true)
	s := h.s
	h.standNear("cabin", 3)
	h.tick(5)
	from := len(h.all)
	h.tick(5)
	for _, tt := range toastsSince(t, h, from) {
		if strings.HasSuffix(tt.Title, "has come to the valley") {
			t.Fatalf("a season toast with no change: %+v", tt)
		}
	}
	from = len(h.all)
	s.clock.SetSeason(core.Summer)
	h.tick(2)
	var got []proto.Toast
	for _, tt := range toastsSince(t, h, from) {
		if tt.Title == "Summer has come to the valley" {
			got = append(got, tt)
		}
	}
	if len(got) != 1 || got[0].Kind != "info" || got[0].Text == "" {
		t.Fatalf("season toasts %+v", got)
	}
}

func TestEnvPhaseFollowsTheLight(t *testing.T) {
	h := newHarness(t, true)
	s := h.s
	if s.clock.DayLen() != env.DefaultDayLen || env.DefaultDayLen != 2400 {
		t.Fatalf("day length %v", s.clock.DayLen())
	}
	e := s.clock.Env()
	s.clock.SetSeason(core.Spring)
	s.clock.Set(21, e.Day) // the clock says Evening; a spring sky is dark by now
	m := s.envMsg()
	if m.Light >= 0.05 || m.Phase != "Night" {
		t.Fatalf("21:00 in spring: light %v, phase %q", m.Light, m.Phase)
	}
	s.clock.Set(10, e.Day+1)
	if m := s.envMsg(); m.Phase != "Morning" {
		t.Fatalf("10:00: phase %q", m.Phase)
	}
}
