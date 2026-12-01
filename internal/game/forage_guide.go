package game

// [R4] The first forage, handed to the player: while Tea at the Cabin is on its
// "pick" step, the quest's search area (QuestState.Area) points at one nearby plant
// that has something to give right now and has not been counted yet. The client shows
// it the way it shows the singer's area (compass band, tracker line, map marker).
// Called once a second from syncSinger (singer.go, one marked line).
//
// [S3] Every quest with a forage objective (content.ForageGuideQuests) gets the same
// guide; the area names the plant and what it looks like, and only a plant a player
// can walk up to (world.ForageReachable) and that stands where the objective counts
// (its region) is chosen.

import (
	"math"
	"slices"
	"strings"

	"github.com/Rik-Stokmans/wildcall/internal/content"
	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/progress"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

// forageGuideReach are the search radii (m) around the player, nearest first.
var forageGuideReach = []float32{120, 260, 480}

// forageGuideHome is how far (m) from the cabin the player may be for the guide to
// look near the cabin first.
const forageGuideHome = 250

// forageGuideNear is how far (m) a home place may be to name the area after it.
const forageGuideNear = 70

// syncForageGuide keeps each forage quest's search area on a pickable plant.
func (s *Session) syncForageGuide() {
	if s.p == nil || s.world == nil || s.tick%10 != 0 {
		return
	}
	for _, id := range content.ForageGuideQuests {
		s.syncForageGuideFor(id)
	}
}

func (s *Session) syncForageGuideFor(id string) {
	st := s.p.Quests[id]
	if st == nil {
		return
	}
	o, ok := content.ForageGuideStepOf(s.p, id)
	if !ok {
		if st.Area != nil {
			st.Area = nil
			s.changed()
		}
		return
	}
	env := s.clock.Env()
	regions := o.Params[content.ParamRegion]
	usable := func(fp world.ForagePlant) (proto.PlantDef, bool) {
		pl, ok := content.PlantByVeg(int(fp.Veg.Kind))
		if !ok || len(content.YieldsIn(pl.ID, int(env.Season))) == 0 {
			return pl, false
		}
		if !progress.ForageReady(s.p, fp.ID, env.Day, pl.Regrow) || content.ForageCountedIn(s.p, id, o, pl.ID) {
			return pl, false
		}
		if regions != "" && !inRegions(s.world.RegionAt(fp.Veg.Pos.X, fp.Veg.Pos.Z).Key(), regions) {
			return pl, false
		}
		return pl, true
	}
	// Keep the plant already pointed at while it still counts: the area must not hop.
	if a := st.Area; a != nil {
		for _, fp := range s.world.ForageNear(a.X, a.Z, 0.5) {
			if _, ok := usable(fp); ok {
				return
			}
		}
	}
	from := s.feet
	if !s.havePose {
		if c, ok := s.world.POI("cabin"); ok {
			from = c.Pos
		}
	}
	// Tea at the Cabin goes on to "cook something": until the pack holds what a known
	// recipe needs, a plant that completes one (pine tips, water mint, nettles for the
	// starting teas) is pointed at first, so the errand never ends with nothing to cook.
	wantCook := id == content.ForageGuideQuest && !s.canCookKnown()
	// Where to look, in order (X, Z centre, Y radius): near home, the plants close to
	// the cabin (the generator guarantees the everyday ones within
	// world.CabinForageReach), nearest to the player first; then ever wider around the
	// player.
	var rings []core.Vec3
	if c, ok := s.world.POI("cabin"); ok && c.Pos.DistXZ(from) < forageGuideHome {
		rings = append(rings, core.V(c.Pos.X, world.CabinForageReach+5, c.Pos.Z))
	}
	for _, r := range forageGuideReach {
		rings = append(rings, core.V(from.X, r, from.Z))
	}
	var best world.ForagePlant
	var bestPl proto.PlantDef
	for _, prefer := range []bool{true, false} {
		if prefer && !wantCook {
			continue
		}
		bestD := float32(math.MaxFloat32)
		for _, ring := range rings {
			for _, fp := range s.world.ForageNear(ring.X, ring.Z, ring.Y) {
				pl, ok := usable(fp)
				if !ok || (prefer && !s.completesRecipe(pl.ID, int(env.Season))) {
					continue
				}
				if d := fp.Veg.Pos.DistXZ(from); d < bestD && s.world.ForageReachable(fp) {
					best, bestPl, bestD = fp, pl, d
				}
			}
			if best.ID != "" {
				break
			}
		}
		if best.ID != "" {
			break
		}
	}
	if best.ID == "" {
		if st.Area != nil {
			st.Area = nil
			s.changed()
		}
		return
	}
	near, cabin := s.forageGuidePlace(best.Veg.Pos)
	a := proto.SearchArea{
		Name: content.ForageAreaName(bestPl.Name, content.ForageLook(bestPl.ID, int(env.Season)), near, cabin),
		X:    best.Veg.Pos.X, Z: best.Veg.Pos.Z, Radius: content.ForageGuideRadius,
	}
	if st.Area == nil || *st.Area != a {
		st.Area = &a
		s.changed()
	}
}

// canCookKnown reports whether the pack holds what some known recipe needs.
func (s *Session) canCookKnown() bool {
	for _, r := range content.Recipes() {
		if slices.Contains(s.p.Recipes, r.ID) && progress.CanCook(s.p, r, 1) == nil {
			return true
		}
	}
	return false
}

// completesRecipe reports whether the least a pick of plantID gives this season, with
// what the pack holds, is everything a known recipe needs.
func (s *Session) completesRecipe(plantID string, season int) bool {
	for _, y := range content.YieldsIn(plantID, season) {
		for _, r := range content.Recipes() {
			if !slices.Contains(s.p.Recipes, r.ID) {
				continue
			}
			uses, ok := false, true
			for _, in := range r.Inputs {
				have := progress.Carried(s.p, in.Item)
				if in.Item == y.Item {
					uses, have = true, have+y.Min
				}
				if have < in.Qty {
					ok = false
				}
			}
			if uses && ok {
				return true
			}
		}
	}
	return false
}

// inRegions reports whether region key k is one of the "|"-separated keys.
func inRegions(k, list string) bool {
	for _, r := range strings.Split(list, "|") {
		if r == k {
			return true
		}
	}
	return false
}

// forageGuidePlace names the home place nearest to p (within forageGuideNear).
func (s *Session) forageGuidePlace(p core.Vec3) (name string, cabin bool) {
	bestD := float32(forageGuideNear)
	for _, poi := range s.world.HomePOIs() {
		if poi.Hidden || poi.Kind == "npc" || poi.Kind == "cache" {
			continue
		}
		if d := poi.Pos.DistXZ(p); d < bestD {
			bestD, name, cabin = d, poi.Name, poi.Kind == "cabin"
		}
	}
	return name, cabin
}
