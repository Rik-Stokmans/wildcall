package content

import "testing"

// [INT] Round 8: the pack and herbarium showed an egg on mushrooms and a seed on berries.
// Every forage plant uses a glyph that shows what it gives (web/js/ui/kit/icons.js).
func TestPlantIconsShowWhatTheyGive(t *testing.T) {
	want := map[string]string{
		"bramble": "berry", "wild_strawberry": "berry", "bilberry": "berry", "dog_rose": "berry",
		"sea_buckthorn": "berry", "cloudberry": "berry", "hazel": "nut", "sweet_chestnut": "nut",
		"chanterelle": "mushroom", "penny_bun": "mushroom", "elder": "flower", "chamomile": "flower",
	}
	for _, p := range Plants() {
		if w, ok := want[p.ID]; ok && p.Icon != w {
			t.Errorf("%s: icon %q, want %q", p.ID, p.Icon, w)
		}
		if p.Icon == "egg" || p.Icon == "seed" {
			t.Errorf("%s: icon %q does not show a plant", p.ID, p.Icon)
		}
	}
}
