package game

// [R1] Scattered seed (Phase 3, round 8): Finn's "A Perfect Moment" must be doable
// with his two free bags. Seed draws the seed-eaters foraging within seedRadius (birds
// forage over 60-100 m); the first comes down within a minute or so once the player
// has backed off and keeps still (internal/eco/lure.go). The message says truly who
// is about and what to do, and a bag is never used up when nothing can come: at
// night, or where no seed-eater is within reach.

import (
	"strings"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/eco"
	"github.com/Rik-Stokmans/wildcall/internal/progress"
)

// seedRadius is how far (m) scattered seed draws the seed-eaters from.
const seedRadius = 80

// Seed toast lines.
const (
	seedTitle     = "Seed scattered"
	seedDarkTitle = "Too dark for seed"
	seedDarkText  = "Nothing will come to seed before first light. You kept your seed."
	seedNoneTitle = "No seed-eaters about"
	seedNoneText  = "No seed-eating bird is within reach of this spot, so you kept your seed. " +
		"Finches, tits and robins feed by day at the meadow edges near the cabin and at the Woodland Entrance."
)

// seedSpot is where seed scattered now lands: two metres in front of the player, or
// at their feet when that would be in the water.
func (s *Session) seedSpot() core.Vec3 {
	pos := s.feet.Add(core.HeadingDir(s.pose.Yaw).Scale(2))
	pos.Y = s.world.HeightAt(pos.X, pos.Z)
	if pos.Y < 0 {
		pos = s.feet
	}
	return pos
}

// scatterSeed handles using a bag of seed: it looks first and only spends the bag
// when birds can come.
func (s *Session) scatterSeed(item string) {
	pos := s.seedSpot()
	if s.linkSeedWait(item, &pos) {
		return // [MP hook] linked: the server is asked first; the answer comes back here (link.go)
	}
	o := s.sim.SeedOutlook(pos, seedRadius)
	switch {
	case o.Dark:
		s.toast("item", seedDarkTitle, seedDarkText, 0, "seed")
		return
	case o.Birds == 0:
		s.toast("item", seedNoneTitle, seedNoneText, 0, "seed")
		return
	}
	if _, err := progress.UseItem(s.p, item); err != nil {
		s.failErr(err)
		return
	}
	s.addLure(pos, "seed", 600, false)
	s.toast("item", seedTitle, seedComingText(s.seedGroups(o)), 0, "seed")
	s.changed()
}

// seedGroups names, most numerous first, the kinds of seed-eater about (at most
// three), in words a beginner knows: "finches", "tits", "thrushes".
func (s *Session) seedGroups(o eco.SeedOutlook) []string {
	var out []string
	seen := map[string]bool{}
	for _, i := range o.Species {
		sp := s.spAt(int(i))
		if sp == nil {
			continue
		}
		g := seedGroup(sp)
		if g == "" || seen[g] {
			continue
		}
		seen[g] = true
		out = append(out, g)
		if len(out) == 3 {
			break
		}
	}
	return out
}

// seedGroup is the plain group word for a species' family.
func seedGroup(sp *core.Species) string {
	switch sp.Family {
	case "Finches", "Buntings":
		return "finches"
	case "Tits":
		return "tits"
	case "Thrushes & Chats":
		return "thrushes"
	case "Crows & Jays":
		return "jays"
	case "Nuthatches":
		return "nuthatches"
	case "Sparrows":
		return "sparrows"
	case "Pigeons & Doves":
		return "pigeons"
	}
	f := strings.ToLower(sp.Family)
	if i := strings.Index(f, " &"); i > 0 {
		f = f[:i]
	}
	return f
}

// seedComingText is the scatter toast: who is about and what to do now.
func seedComingText(groups []string) string {
	who := "seed-eaters are"
	switch len(groups) {
	case 1:
		who = groups[0] + " are"
	case 2:
		who = groups[0] + " and " + groups[1] + " are"
	case 3:
		who = groups[0] + ", " + groups[1] + " and " + groups[2] + " are"
	}
	return "Back off about 8 m and sit still (X): " + who + " about. The first should come down within a minute or so."
}

// seedEaten takes seed the birds have finished off the ground (tickLures).
func (s *Session) seedEaten(l lure) bool {
	return l.kind == "seed" && !l.permanent && s.sim != nil && !s.sim.SeedLeft(l.pos)
}
