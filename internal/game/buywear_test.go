package game

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/progress"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// [R6] "Buy and wear" at Finn's: one step, and the toast says what happened.
func TestBuyAndWearAtFinns(t *testing.T) {
	h := newHarness(t, false)
	s := h.s
	s.p.Credits, s.p.Rank = 1000, 3
	h.standNear("shop_finn", 3)
	h.take()
	h.send(proto.CBuy, proto.ItemAction{Item: "explorer_binoculars", Wear: true})
	ms := h.take()
	if msg, bad := hasError(ms); bad {
		t.Fatalf("buy and wear: %s", msg)
	}
	if s.p.Equipped["optics"] != "explorer_binoculars" || progress.Carried(s.p, "basic_binoculars") != 1 {
		t.Fatalf("equipped %q, old pair carried %d", s.p.Equipped["optics"], progress.Carried(s.p, "basic_binoculars"))
	}
	text := ""
	for _, m := range ms {
		if m.T == proto.SToast {
			var tt proto.Toast
			json.Unmarshal(m.D, &tt)
			if tt.Title == "Bought" {
				text = tt.Text
			}
		}
	}
	if !strings.Contains(text, "Explorer Binoculars – now in your hands") || !strings.Contains(text, "Basic Binoculars went into your pack") {
		t.Fatalf("toast %q", text)
	}
	// Away from the stall it is refused, as a plain buy is.
	h.standNear("cabin", 6)
	h.take()
	h.send(proto.CBuy, proto.ItemAction{Item: "starter_camera", Wear: true})
	if _, bad := hasError(h.take()); !bad {
		t.Fatal("buy away from the shop")
	}
}

func TestBuyWearTextSaysWhereTheOldItemWent(t *testing.T) {
	if got := buyWearText("Explorer Pack", progress.SlotBackpack, "Canvas Satchel", progress.OldStorage); got != "Explorer Pack – now on your back. No room in your pack: your Canvas Satchel went to cabin storage." {
		t.Errorf("%q", got)
	}
	if got := buyWearText("Headphones", "audio", "", progress.OldNone); got != "Headphones – now in your hands." {
		t.Errorf("%q", got)
	}
}
