package core

import "testing"

// [R1] The habitat word comes from where the bird sits: low in a bush is shrub even
// where the map says woodland; up in a crown over the meadow edge is woodland.
func TestPerchHabitat(t *testing.T) {
	cases := []struct {
		perch uint8
		land  Habitat
		want  Habitat
	}{
		{0, HabWoodland, HabWoodland},
		{uint8(PerchShrub) + 1, HabWoodland, HabShrub},
		{uint8(PerchCanopy) + 1, HabShrub, HabWoodland},
		{uint8(PerchBranch) + 1, HabConifer, HabConifer},
		{uint8(PerchReed) + 1, HabRiver, HabMarsh},
		{uint8(PerchGround) + 1, HabMeadow, HabMeadow},
	}
	for _, c := range cases {
		if got := PerchHabitat(c.perch, c.land); got != c.want {
			t.Errorf("perch %d on %s: %s, want %s", c.perch, c.land.Key(), got.Key(), c.want.Key())
		}
	}
}
