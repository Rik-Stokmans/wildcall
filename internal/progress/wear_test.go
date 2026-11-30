package progress

import "testing"

// Round 8 (R6): gear bought in the shop can be worn in one step. The new item goes
// straight into its slot; the one it replaces goes into the pack, or to cabin storage
// with a clear outcome when the pack has no room.

func TestBuyWearPutsTheNewPairOnAndTheOldInThePack(t *testing.T) {
	p := NewProfile("t")
	p.Credits, p.Rank = 5000, 3
	price := PriceFor(p, "explorer_binoculars")
	if err := CanBuyWear(p, "explorer_binoculars"); err != nil {
		t.Fatal(err)
	}
	prev, old, err := BuyWear(p, "explorer_binoculars")
	if err != nil {
		t.Fatal(err)
	}
	if p.Equipped[SlotOptics] != "explorer_binoculars" {
		t.Fatalf("not worn: %q", p.Equipped[SlotOptics])
	}
	if prev != "basic_binoculars" || old != OldPack || Carried(p, "basic_binoculars") != 1 {
		t.Fatalf("old pair: prev %q old %q carried %d", prev, old, Carried(p, "basic_binoculars"))
	}
	if Carried(p, "explorer_binoculars") != 0 || p.Credits != 5000-price || !PackGrid(p).Valid() {
		t.Fatalf("carried %d credits %d valid %v", Carried(p, "explorer_binoculars"), p.Credits, PackGrid(p).Valid())
	}
	// Bought twice: refused as already owned, nothing changes.
	snap := snapshot(t, p)
	_, _, err = BuyWear(p, "explorer_binoculars")
	wantErr(t, err, ErrAlreadyOwned)
	if snapshot(t, p) != snap {
		t.Error("refused buy changed the profile")
	}
}

func TestBuyWearWithAFullPackSendsTheOldPairToStorage(t *testing.T) {
	p := NewProfile("t")
	p.Credits, p.Rank = 5000, 3
	fillPack(p, "nettle", StackLimit(p, "nettle", ToInventory))
	if FreeSlots(p) != 0 {
		t.Fatalf("pack not full: %d free", FreeSlots(p))
	}
	// A plain Buy is refused (no room for the new pair) ...
	wantErr(t, CanBuy(p, "explorer_binoculars"), ErrPackFull)
	// ... but wearing it needs no room: the old pair goes to the cabin.
	before := counts(p.Inventory)
	prev, old, err := BuyWear(p, "explorer_binoculars")
	if err != nil {
		t.Fatal(err)
	}
	if p.Equipped[SlotOptics] != "explorer_binoculars" || old != OldStorage || prev != "basic_binoculars" || Stored(p, "basic_binoculars") != 1 {
		t.Fatalf("worn %q old %q stored %d", p.Equipped[SlotOptics], old, Stored(p, "basic_binoculars"))
	}
	after := counts(p.Inventory)
	for id, n := range before {
		if after[id] != n {
			t.Errorf("%s: %d before, %d after", id, n, after[id])
		}
	}
}

func TestBuyWearRefusals(t *testing.T) {
	p := NewProfile("t")
	p.Credits, p.Rank = 5000, 3
	// Not equipment: a supply works from the pack.
	wantErr(t, CanBuyWear(p, "seed_mix"), ErrInvalid)
	// Not enough credits: the same refusal as Buy.
	p.Credits = 1
	_, _, err := BuyWear(p, "explorer_binoculars")
	wantErr(t, err, ErrCredits)
	if p.Equipped[SlotOptics] != "basic_binoculars" {
		t.Error("refused buy changed the slot")
	}
	// A backpack whose grid cannot hold the things carried is refused.
	q := NewProfile("t")
	q.Credits, q.Rank = 5000, 3
	Buy(q, "expedition_pack")
	Equip(q, "expedition_pack", false)
	fillPack(q, "nettle", StackLimit(q, "nettle", ToInventory))
	snap := snapshot(t, q)
	_, _, err = BuyWear(q, "explorer_pack")
	wantErr(t, err, ErrPackFull)
	if snapshot(t, q) != snap {
		t.Error("refused buy changed the profile")
	}
}
