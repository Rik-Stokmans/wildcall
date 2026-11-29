package core

// Reputation tracks ("factions"). The keys are the wire names used in
// Profile.Rep, Reward.Rep and QuestDef rewards; content and progress keep their
// own constants with the same values.
const (
	FactionNaturalists = "naturalists" // Mara
	FactionOutfitters  = "outfitters"  // Finn
	FactionResearch    = "research"    // Professor Alder
	FactionRangers     = "rangers"     // June
)

// Factions lists the reputation tracks in display order.
var Factions = []string{FactionNaturalists, FactionResearch, FactionRangers, FactionOutfitters}

// FactionName is the one capitalised display name of a reputation track, for
// headings, toast titles and lists ("Field Naturalists"). It mirrors the client's
// FACTIONS table in web/js/ui/kit.js (docs/contract.md, Phase 3). For use inside a
// sentence keep content.FactionTitle. An unknown key is returned unchanged.
func FactionName(key string) string {
	switch key {
	case FactionNaturalists:
		return "Field Naturalists"
	case FactionResearch:
		return "Research Society"
	case FactionRangers:
		return "Rangers"
	case FactionOutfitters:
		return "Finn's Outfitters"
	}
	return key
}
