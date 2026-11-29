package game

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/progress"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// [P5] A one-of-a-kind find that lands in cabin storage because the pack is full
// says so on its Rare Item card (RareItemMsg.Stored), and one that fits does not.
func TestRareItemCardSaysWhenItWentToStorage(t *testing.T) {
	rare := func(h *harness) proto.RareItemMsg {
		var m proto.RareItemMsg
		for _, o := range h.take() {
			if o.T == proto.SRareItem {
				_ = json.Unmarshal(o.D, &m)
			}
		}
		return m
	}

	// Full pack: the Forgotten Journal goes to storage, and the card says so.
	h := newHarness(t, false)
	s := h.s
	for {
		if _, err := progress.AddToPack(s.p, "nettle", 99); errors.Is(err, progress.ErrPackFull) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	h.standNear("cache_watchtower", 1.5)
	h.take()
	h.send(proto.CInteract, proto.Interact{POI: "cache_watchtower"})
	m := rare(h)
	if m.Item != "forgotten_journal" || !m.Stored || progress.Where(s.p, "forgotten_journal") != progress.ToStorage {
		t.Fatalf("full pack: card %+v, item in %q", m, progress.Where(s.p, "forgotten_journal"))
	}

	// Room in the pack: carried, and the card does not mention storage.
	h2 := newHarness(t, false)
	h2.standNear("cache_watchtower", 1.5)
	h2.take()
	h2.send(proto.CInteract, proto.Interact{POI: "cache_watchtower"})
	if m := rare(h2); m.Item != "forgotten_journal" || m.Stored {
		t.Fatalf("room in pack: card %+v", m)
	}
}
