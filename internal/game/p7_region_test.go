package game

import (
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// [P7] decision (h): the "trail closed" card once per region type, then a quiet toast
// at most once per crossing; standing in a locked region never repeats anything.
func TestLockedRegionCardOnceThenQuietToast(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	pos, ok := s.findRegion(core.RegionFrostveil)
	if !ok {
		t.Skip("no Frostveil within reach of home in this world")
	}
	inside := h.ground(pos.X, pos.Z)
	home := h.standNear("cabin", 6)
	h.tick(5)
	h.take()
	h.stand(inside, 0)
	if _, ok := h.last(proto.SRegion); !ok {
		t.Fatal("no card on first entering a locked region type")
	}
	// Three minutes standing inside: nothing more.
	var all []outMsg
	for i := 0; i < 180; i++ {
		h.send(proto.CPose, standPose(inside, 0))
		h.tick(10)
		all = append(all, h.take()...)
	}
	if n := countType(all, proto.SRegion); n != 0 {
		t.Fatalf("the locked card repeated %d times in 3 minutes", n)
	}
	if n := closedToasts(t, all); n != 0 {
		t.Fatalf("%d closed-ground toasts while standing still inside", n)
	}
	// Step out and back in: a quiet toast, not the card.
	h.stand(home, 0)
	h.take()
	h.stand(inside, 0)
	ms := h.take()
	if countType(ms, proto.SRegion) != 0 {
		t.Fatal("the full card came back on a later crossing")
	}
	if closedToasts(t, ms) != 1 {
		t.Fatal("no quiet closed-ground toast on a later crossing")
	}
	// Wiggling across the border straight away says nothing more.
	h.stand(home, 0)
	h.stand(inside, 0)
	if n := closedToasts(t, h.take()); n != 0 {
		t.Fatal("closed-ground toast repeated within the quiet window")
	}
	// A new session on the same profile remembers the card was shown.
	if !s.p.Flags[lockedFlag(core.RegionFrostveil)] {
		t.Fatal("the card is not remembered in the profile")
	}
}

func closedToasts(t *testing.T, ms []outMsg) int {
	n := 0
	for _, m := range ms {
		if m.T != proto.SToast {
			continue
		}
		if tt := decodeAs[proto.Toast](t, m.D); strings.HasPrefix(tt.Title, "Closed ground: ") {
			if !strings.Contains(tt.Text, "rank 4") {
				t.Fatalf("toast text %q does not name the rank", tt.Text)
			}
			n++
		}
	}
	return n
}

func TestLockedNoticeRule(t *testing.T) {
	cases := []struct {
		seen, inside bool
		last, now    float64
		want         lockedAction
	}{
		{false, false, 0, 10, lockedModal},
		{false, true, 0, 10, lockedModal},
		{true, true, 0, 500, lockedNone},
		{true, false, 0, 500, lockedToast},
		{true, false, 480, 500, lockedNone},
		{true, false, 400, 500, lockedToast},
	}
	for i, c := range cases {
		if got := lockedNotice(c.seen, c.inside, c.last, c.now); got != c.want {
			t.Errorf("case %d: got %v want %v", i, got, c.want)
		}
	}
}
