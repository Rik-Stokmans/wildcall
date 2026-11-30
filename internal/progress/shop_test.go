package progress

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// Phase 3 (P5): the shop's numbers and refusals match what the engine does.

// A full 5×4 satchel must never block buying the bigger pack that fixes it: the
// pack is worn at once, and everything carried plus the satchel go into it.
func TestFullPackCanBuyAndWearTheBiggerPack(t *testing.T) {
	p := NewProfile("t")
	p.Credits, p.Rank = 5000, 3
	fillPack(p, "nettle", 3)
	if FreeSlots(p) != 0 {
		t.Fatalf("pack not full: %d free", FreeSlots(p))
	}
	before := counts(p.Inventory)
	price := PriceFor(p, "explorer_pack")
	if PackGrid(p).Room("explorer_pack", 1) != 0 || !WearsOnBuy(p, "explorer_pack") {
		t.Fatal("explorer pack should be bought and worn")
	}
	if err := CanBuy(p, "explorer_pack"); err != nil {
		t.Fatalf("CanBuy must agree: %v", err)
	}
	if err := Buy(p, "explorer_pack"); err != nil {
		t.Fatal(err)
	}
	if p.Equipped[SlotBackpack] != "explorer_pack" || Carried(p, "canvas_satchel") != 1 {
		t.Fatalf("wear: equipped %q, satchel carried %d", p.Equipped[SlotBackpack], Carried(p, "canvas_satchel"))
	}
	if w, h := PackSize(p); w != 6 || h != 5 || !PackGrid(p).Valid() {
		t.Fatalf("new pack %dx%d valid=%v", w, h, PackGrid(p).Valid())
	}
	after := counts(p.Inventory)
	for id, n := range before {
		if after[id] != n {
			t.Errorf("%s: %d before, %d after", id, n, after[id])
		}
	}
	if len(p.Storage) != 0 {
		t.Errorf("nothing may spill to storage: %+v", p.Storage)
	}
	if p.Credits != 5000-price {
		t.Errorf("credits not charged: %d", p.Credits)
	}
	// A pack with room just goes into the pack, as before.
	q := NewProfile("t")
	q.Credits, q.Rank = 5000, 3
	if WearsOnBuy(q, "explorer_pack") {
		t.Error("an empty satchel has room: no need to wear it")
	}
	if err := Buy(q, "explorer_pack"); err != nil || Carried(q, "explorer_pack") != 1 || q.Equipped[SlotBackpack] != "canvas_satchel" {
		t.Errorf("buy with room: %v", err)
	}
}

// When even the new pack cannot hold everything, the purchase is refused as a full
// pack, and nothing changes. Non-pack items never use the wear path.
func TestBuyAndWearRefusedWhenItWouldNotFit(t *testing.T) {
	p := NewProfile("t")
	p.Credits, p.Rank = 5000, 3
	Buy(p, "expedition_pack")
	Equip(p, "expedition_pack", false) // 7×6, the satchel goes into the pack
	// every cell full with full stacks (they cannot merge): an explorer pack (30
	// cells) cannot hold the 42 cells of things
	fillPack(p, "nettle", StackLimit(p, "nettle", ToInventory))
	snap := snapshot(t, p)
	if WearsOnBuy(p, "explorer_pack") {
		t.Fatal("explorer pack is smaller than the load")
	}
	wantErr(t, Buy(p, "explorer_pack"), ErrPackFull)
	wantErr(t, Buy(p, "headphones"), ErrPackFull)
	if snapshot(t, p) != snap {
		t.Error("refused buy changed the profile")
	}
}

// The reputation gate is Finn's trust (outfitters) only, and the refusal names it
// and says how to raise it.
func TestReputationRefusalNamesFinnsTrust(t *testing.T) {
	var gated *proto.ItemDef
	for _, it := range Items() {
		if it.ReqRep > 0 && it.Price > 0 {
			it := it
			gated = &it
			break
		}
	}
	if gated == nil {
		t.Skip("no reputation-gated item")
	}
	p := NewProfile("t")
	p.Credits, p.Rank = 9999, MaxRank
	p.Rep = map[string]int{FactionOutfitters: gated.ReqRep - 12, "naturalists": 500}
	Recompute(p)
	err := CanBuy(p, gated.ID)
	wantErr(t, err, ErrReputation)
	want := "reputation with Finn's Outfitters " + strconv.Itoa(gated.ReqRep-12) + " of " + strconv.Itoa(gated.ReqRep) // [R6] reputation, said as such
	if !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "help with his requests") {
		t.Errorf("refusal %q, want it to contain %q", err, want)
	}
	p.Rep[FactionOutfitters] = gated.ReqRep
	Recompute(p)
	if err := CanBuy(p, gated.ID); errors.Is(err, ErrReputation) {
		t.Errorf("at Finn's trust %d: %v", gated.ReqRep, err)
	}
}

// Skill effect texts that quote composition points: the composition stat means
// points out of 100 (internal/field/photo.go compStatBonus = 100, phase 3 decision),
// so "+N points" must be N = mod × 100.
func TestCompositionTextMatchesPoints(t *testing.T) {
	re := regexp.MustCompile(`\+(\d+) points of composition`)
	found := false
	for _, s := range Skills() {
		v, ok := s.Mods["composition"]
		if !ok {
			continue
		}
		found = true
		m := re.FindStringSubmatch(s.Effect)
		if m == nil {
			t.Errorf("%s: effect %q does not say how many points", s.ID, s.Effect)
			continue
		}
		if n, _ := strconv.Atoi(m[1]); float64(n) != math.Round(float64(v)*100) {
			t.Errorf("%s: text says +%d points, mod %.2f gives %.0f", s.ID, n, v, v*100)
		}
	}
	if !found {
		t.Error("no skill changes composition")
	}
}

// Satchel and pockets: the base is a 3×3, the satchel makes it 5×4, and the
// satchel's own text no longer limits film.
func TestSatchelTextMatchesGrid(t *testing.T) {
	d, _ := Item("canvas_satchel")
	for _, c := range append(append([]string{}, d.Pros...), d.Cons...) {
		if strings.Contains(strings.ToLower(c), "film") {
			t.Errorf("satchel claims a film limit: %q", c)
		}
	}
	if w, h := PackSize(NewProfile("t")); w != 5 || h != 4 {
		t.Errorf("new profile pack %dx%d", w, h)
	}
	if !strings.Contains(strings.Join(d.Pros, " "), "5×4") {
		t.Errorf("satchel pros should state its 5×4 grid: %v", d.Pros)
	}
	b, _ := Item("sturdy_boots")
	if b.Name != "Hiking Outfit" || b.Slot != SlotClothing {
		t.Errorf("boots: %q in %q", b.Name, b.Slot)
	}
}
