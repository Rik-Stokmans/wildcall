package content

import (
	"strings"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// The first forage is handed to the player (R4, friend test: "in about 15 minutes ...
// I never saw a pick prompt"). While Tea at the Cabin is on its "pick" step, the
// session points the quest's search area (QuestState.Area, the same mechanism The
// Unseen Singer uses) at one nearby plant that has something to give and has not been
// counted yet. This file holds the content side: which quest, which step, which plants
// still count, and the plain-language name of the place.

// ForageGuideQuest is the quest whose picking step gets a search area.
const ForageGuideQuest = "tea_at_the_cabin"

// ForageGuideRadius is the radius in metres of the circle put around the chosen plant.
const ForageGuideRadius = 6

// ForageGuideStep returns the forage objective the guide points for, when the quest is
// under way and that objective is the current one.
func ForageGuideStep(p *proto.Profile) (proto.ObjectiveDef, bool) {
	o, ok := defaultTracker().Current(p, ForageGuideQuest)
	if !ok || o.Kind != KindForage {
		return proto.ObjectiveDef{}, false
	}
	return o, true
}

// KnownPlantName is the plant's name when the player has it in the Herbarium, else "".
func KnownPlantName(p *proto.Profile, pl proto.PlantDef) string {
	if p == nil || p.Journal.Plants[pl.ID] == nil {
		return ""
	}
	return pl.Name
}

// ForageCounted reports whether picking plantID would no longer advance the step (a
// distinct objective that has already counted that plant).
func ForageCounted(p *proto.Profile, o proto.ObjectiveDef, plantID string) bool {
	if o.Params[ParamDistinct] != "true" || p == nil {
		return false
	}
	st := p.Quests[ForageGuideQuest]
	return st != nil && st.Progress[distinctKey(&o, plantID)] > 0
}

// ForageAreaName is the area's name on the tracker line and the map: "the elder by
// the cabin", "the stinging nettle near Fern Valley". near is the name of the nearest
// home place ("" when none is close), cabin true when that place is the cabin. A plant
// the player has not met yet (plantName "") is "a wild plant": the pick prompt does
// not name it either until it is in the Herbarium.
func ForageAreaName(plantName, near string, cabin bool) string {
	n := plantName
	if i := strings.Index(n, " ("); i > 0 {
		n = n[:i] // "Bramble (Blackberry)" -> "Bramble"
	}
	if n == "" {
		n = "a wild plant"
	} else {
		n = "the " + strings.ToLower(n)
	}
	switch {
	case cabin:
		return n + " by the cabin"
	case near != "":
		return n + " near " + near
	}
	return n
}
