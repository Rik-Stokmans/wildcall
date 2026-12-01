package content

import (
	"strings"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// The next plant is handed to the player (R4, friend test: "in about 15 minutes ...
// I never saw a pick prompt"; [S3] second friend test: "I picked one elderflower but
// never found the next marked plant"). While a quest's current objective is a forage
// one, the session points that quest's search area (QuestState.Area, the same
// mechanism The Unseen Singer uses) at one nearby plant that has something to give
// and still counts. This file holds the content side: which quests and steps, which
// plants still count, what the plant looks like and the plain-language name of the
// place.

// ForageGuideQuest is the first quest whose picking step gets a search area (the
// client mirrors the list in ui/hud/search-area.js FORAGE_AREA_QUESTS).
const ForageGuideQuest = "tea_at_the_cabin"

// [S3] ForageGuideQuests are all the quests with a forage objective; each gets its
// own search area on a plant while that objective is the current one.
var ForageGuideQuests = []string{ForageGuideQuest, "a_fair_share"}

// ForageGuideRadius is the radius in metres of the circle put around the chosen plant.
const ForageGuideRadius = 6

// ForageGuideStep returns Tea at the Cabin's forage objective when it is the current one.
func ForageGuideStep(p *proto.Profile) (proto.ObjectiveDef, bool) {
	return ForageGuideStepOf(p, ForageGuideQuest)
}

// ForageGuideStepOf returns quest id's current objective when it is a forage one.
func ForageGuideStepOf(p *proto.Profile, id string) (proto.ObjectiveDef, bool) {
	o, ok := defaultTracker().Current(p, id)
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

// ForageCounted reports whether picking plantID would no longer advance Tea at the
// Cabin's step (a distinct objective that has already counted that plant).
func ForageCounted(p *proto.Profile, o proto.ObjectiveDef, plantID string) bool {
	return ForageCountedIn(p, ForageGuideQuest, o, plantID)
}

// ForageCountedIn is ForageCounted for any quest; a specific target counts only itself.
func ForageCountedIn(p *proto.Profile, id string, o proto.ObjectiveDef, plantID string) bool {
	if o.Target != "" && o.Target != TargetAny && o.Target != plantID {
		return true
	}
	if o.Params[ParamDistinct] != "true" || p == nil {
		return false
	}
	st := p.Quests[id]
	return st != nil && st.Progress[distinctKey(&o, plantID)] > 0
}

// [S3] plantLooks is what each plant looks like from a few metres, in the words of
// the pick prompt for a plant not yet in the Herbarium (web/js/forage/plants.js
// KIND_INFO.unknown), so the tracker line and the prompt agree. Season-free: it never
// claims flowers or fruit the plant may not carry; ForageLook adds those per season.
var plantLooks = map[string]string{
	"bramble":         "a thorny, arching thicket",
	"wild_strawberry": "a low patch of leaves in threes",
	"bilberry":        "knee-high, wiry shrublets",
	"elder":           "a pale-barked shrub",
	"dog_rose":        "an arching, thorny shrub",
	"hazel":           "a many-stemmed shrub",
	"sweet_chestnut":  "spiny husks under a tall tree",
	"nettle":          "a bed of tall, toothed leaves",
	"wild_garlic":     "a carpet of broad leaves",
	"water_mint":      "low, purple-flushed leaves",
	"chamomile":       "little white daisies",
	"young_pine":      "a young conifer",
	"chanterelle":     "golden trumpets in the moss",
	"penny_bun":       "brown-capped mushrooms",
	"sea_buckthorn":   "a silvery, thorny shrub",
	"samphire":        "fleshy green shoots",
	"cloudberry":      "low, lobed leaves",
	"wild_thyme":      "a low, fragrant mat",
}

// seasonLooks adds what the plant carries in a season it bears in (0 spring … 3 winter).
var seasonLooks = map[string]map[int]string{
	"elder":      {0: " with flat cream flower heads", 2: " with dark berry clusters"},
	"bramble":    {1: " with dark berries", 2: " with dark berries"},
	"dog_rose":   {2: " with red hips", 3: " with red hips"},
	"hazel":      {2: " with nuts in green husks"},
	"bilberry":   {1: " with blue-black berries", 2: " with blue-black berries"},
	"young_pine": {0: " with pale new tips"},
}

// ForageLook is what the plant looks like in season ("a pale-barked shrub with flat
// cream flower heads"), or "" for an unknown plant.
func ForageLook(plantID string, season int) string {
	l := plantLooks[plantID]
	if l == "" {
		return ""
	}
	return l + seasonLooks[plantID][season]
}

// ForageAreaName is the area's name on the tracker line and the map, naming the plant
// and what it looks like: "Stinging nettle: a bed of tall, toothed leaves by the
// cabin", "Water mint: low, purple-flushed leaves near Creekside". plantName is the
// plant's name ("Bramble (Blackberry)" is shortened to "Bramble"), look from
// ForageLook ("" leaves it out), near the nearest home place ("" when none is close),
// cabin true when that place is the cabin.
func ForageAreaName(plantName, look, near string, cabin bool) string {
	n := plantName
	if i := strings.Index(n, " ("); i > 0 {
		n = n[:i]
	}
	if n == "" {
		n = "A wild plant"
	}
	if look != "" {
		n += ": " + look
	}
	switch {
	case cabin:
		return n + " by the cabin"
	case near != "":
		return n + " near " + near
	}
	return n
}
