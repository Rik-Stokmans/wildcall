package game

// [R4] The first forage, handed to the player: while Tea at the Cabin is on its
// "pick" step, the quest's search area (QuestState.Area) points at one nearby plant
// that has something to give right now and has not been counted yet. The client shows
// it the way it shows the singer's area (compass band, tracker line, map marker).
// Called once a second from syncSinger (singer.go, one marked line).

import (
	"math"

	"github.com/Rik-Stokmans/wildcall/internal/content"
	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/progress"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/world"
)

// forageGuideReach are the search radii (m) around the player, nearest first.
var forageGuideReach = []float32{120, 260, 480}

// forageGuideNear is how far (m) a home place may be to name the area after it.
const forageGuideNear = 70

// syncForageGuide keeps Tea at the Cabin's search area on a pickable plant.
func (s *Session) syncForageGuide() {
	if s.p == nil || s.world == nil || s.tick%10 != 0 {
		return
	}
	st := s.p.Quests[content.ForageGuideQuest]
	if st == nil {
		return
	}
	o, ok := content.ForageGuideStep(s.p)
	if !ok {
		if st.Area != nil {
			st.Area = nil
			s.changed()
		}
		return
	}
	env := s.clock.Env()
	usable := func(fp world.ForagePlant) (proto.PlantDef, bool) {
		pl, ok := content.PlantByVeg(int(fp.Veg.Kind))
		if !ok || len(content.YieldsIn(pl.ID, int(env.Season))) == 0 {
			return pl, false
		}
		if !progress.ForageReady(s.p, fp.ID, env.Day, pl.Regrow) || content.ForageCounted(s.p, o, pl.ID) {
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
	var best world.ForagePlant
	var bestPl proto.PlantDef
	bestD := float32(math.MaxFloat32)
	for _, r := range forageGuideReach {
		for _, fp := range s.world.ForageNear(from.X, from.Z, r) {
			pl, ok := usable(fp)
			if !ok {
				continue
			}
			if d := fp.Veg.Pos.DistXZ(from); d < bestD {
				best, bestPl, bestD = fp, pl, d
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
		Name: content.ForageAreaName(content.KnownPlantName(s.p, bestPl), near, cabin),
		X:    best.Veg.Pos.X, Z: best.Veg.Pos.Z, Radius: content.ForageGuideRadius,
	}
	if st.Area == nil || *st.Area != a {
		st.Area = &a
		s.changed()
	}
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
