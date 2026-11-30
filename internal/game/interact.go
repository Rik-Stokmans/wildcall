package game

import (
	"hash/fnv"
	"sort"
	"strconv"

	"github.com/Rik-Stokmans/wildcall/internal/content"
	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/narrator"
	"github.com/Rik-Stokmans/wildcall/internal/progress"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

func takenFlag(poiID string) string { return "taken:" + poiID }

// dialogQuiet is how long after the last dialogue node the narrator assumes the
// conversation is still open (the client may close it without telling the server).
const dialogQuiet = 45

// msgInteract handles E on a POI, NPC, collectible or cache.
func (s *Session) msgInteract(d []byte) {
	var m proto.Interact
	if err := decode(d, &m); err != nil || m.POI == "" {
		s.fail("There is nothing there to use.")
		return
	}
	poi, ok := s.world.POI(m.POI)
	if !ok {
		s.fail("There is nothing there to use.")
		return
	}
	if !s.havePose || !s.inReach(poi, poi.Radius+interactSlack) {
		s.fail("That is too far away.")
		return
	}
	switch poi.Kind {
	case "npc":
		npc := poi.Data["npc"]
		if _, ok := content.NPC(npc); !ok {
			s.fail("There is nobody there.")
			return
		}
		s.talk(npc)
	case "shop":
		s.talk(content.NPCFinn)
	case "cabin":
		if content.OpenBoard(s.p) { // [P1 hook] the board's contracts appear on the first visit after the tutorial
			s.changed()
		}
		s.send(proto.SBase, proto.BaseMsg{FilmDeveloped: s.developed})
		s.developed = 0
		s.narrate(narrator.Event{Kind: narrator.CabinReturn})
	case "cache":
		s.openCache(poi)
	case "feather", "page", "relic":
		s.pickUp(poi)
	case "sign":
		text := poi.Data["text"]
		if text == "" {
			text = "A weathered signpost."
		}
		s.toast("info", poi.Name, text, 0, "map")
	default:
		s.toast("location", poi.Name, "", 0, "map")
	}
}

// elevatedPOI is how far above the ground under it a POI must sit to count as up
// on a structure (the torn page on the Old Watchtower's platform).
const elevatedPOI = 2

// inReach reports whether the player can reach a POI: within r metres across the
// ground, and for a POI raised on a platform within r metres in 3D as well, so it
// can only be picked up by climbing to it (not from the ground beneath).
func (s *Session) inReach(poi core.POI, r float32) bool {
	if poi.Pos.DistXZ(s.feet) > r {
		return false
	}
	if poi.Pos.Y-s.world.HeightAt(poi.Pos.X, poi.Pos.Z) > elevatedPOI {
		return poi.Pos.Dist(s.feet) <= r
	}
	return true
}

// talk opens a conversation.
func (s *Session) talk(npc string) {
	node := content.Talk(npc, s.p)
	s.questEvent(content.Talked(npc))
	s.send(proto.SDialog, node)
	s.dialogUntil = s.now + dialogQuiet
}

func (s *Session) msgDialogChoice(d []byte) {
	var m proto.DialogChoiceMsg
	if err := decode(d, &m); err != nil {
		s.fail("That choice could not be read.")
		return
	}
	def, ok := content.NPC(m.NPC)
	if !ok {
		s.send(proto.SDialog, proto.DialogNode{NPC: m.NPC, Lines: []string{}, Choices: []proto.DialogChoice{}})
		return
	}
	if !s.near(def.POI, npcUse) && !(m.NPC == content.NPCFinn && s.near("shop_finn", npcUse)) {
		s.send(proto.SDialog, proto.DialogNode{NPC: m.NPC, Lines: []string{}, Choices: []proto.DialogChoice{}})
		s.fail(def.Name + " is too far away to hear you.")
		return
	}
	node, acts := content.Choose(m.NPC, m.Choice, s.p)
	closing := false
	var rewards []proto.RewardsMsg
	for _, a := range acts {
		switch a.Kind {
		case content.ActionAcceptQuest:
			if err := s.acceptQuest(a.Quest); err != nil {
				s.failErr(err)
			}
		case content.ActionTurnInQuest:
			if r, err := s.turnIn(a.Quest); err != nil {
				s.failErr(err)
			} else {
				rewards = append(rewards, r)
			}
		case content.ActionGiveItem:
			qty := a.Qty
			if qty < 1 {
				qty = 1
			}
			for i := 0; i < qty; i++ {
				s.giveItems([]string{a.Item}, i == 0)
			}
		case content.ActionSetFlag:
			if a.Flag != "" {
				s.p.Flags[a.Flag] = a.Value
				s.changed()
			}
		case content.ActionLearnRecipe:
			s.learnRecipe(a.Recipe)
		case content.ActionClose:
			closing = true
		case content.ActionOpenShop:
			// The client opens the shop screen itself.
		}
	}
	if closing {
		node = proto.DialogNode{NPC: m.NPC, Name: def.Name, Role: def.Role, Lines: []string{}, Choices: []proto.DialogChoice{}}
	}
	s.send(proto.SDialog, node)
	if len(node.Lines) == 0 && len(node.Choices) == 0 {
		s.dialogUntil = 0
	} else {
		s.dialogUntil = s.now + dialogQuiet
	}
	for _, r := range rewards {
		s.send(proto.SRewards, r)
	}
}

// questPlace checks the player is where a quest is taken up or handed in: board
// contracts at the cabin, NPC quests with their giver.
func (s *Session) questPlace(id string) error {
	q, ok := content.QuestByID(id)
	if !ok {
		return gentleErr("There is no such quest.")
	}
	if q.Giver == content.BoardGiver {
		if !s.nearCabin() {
			return gentleErr("Research contracts are on the board at the cabin.")
		}
		return nil
	}
	if def, ok := content.NPC(q.Giver); ok && !s.near(def.POI, npcUse) {
		return gentleErr("Talk to " + def.Name + " about that.")
	}
	return nil
}

func (s *Session) acceptQuest(id string) error {
	acc, err := s.tracker.Accept(s.p, id, s.clock.Env().Day)
	if err != nil {
		return err
	}
	s.giveItems(acc.Items, true)
	s.reportProgress(acc.Progress)
	q, _ := content.QuestByID(id)
	s.toast("quest", "Quest accepted", q.Name, 0, "quest")
	s.changed()
	return nil
}

// turnIn pays a completed quest out and builds the Rewards screen.
func (s *Session) turnIn(id string) (proto.RewardsMsg, error) {
	q, _ := content.QuestByID(id)
	xp0, cr0, lvl0 := s.p.XPTotal, s.p.Credits, s.p.Level
	reward, err := s.tracker.TurnIn(s.p, id)
	if err != nil {
		return proto.RewardsMsg{}, err
	}
	s.settleLedger()
	_, items := progress.ApplyReward(s.p, reward)
	s.ledger(s.p.Credits-s.ledgerCredits, "Quest: "+q.Name)
	for _, it := range items {
		if def, ok := progress.Item(it); ok {
			if def.Kind == progress.KindEquipment && s.p.Equipped[def.Slot] == "" {
				_ = progress.Equip(s.p, it, true)
			}
			if unique(def) {
				// The card says where it is: a full pack sends it to the cabin storage,
				// where gadgets and keepsakes do nothing until carried.
				s.send(proto.SRareItem, proto.RareItemMsg{Item: it, Stored: progress.Where(s.p, it) == progress.ToStorage})
			} else if progress.Where(s.p, it) == progress.ToStorage {
				// A full pack sends it home: say so, as giveItems does.
				s.toast("item", def.Name, "Your pack is full, so it went to the cabin storage.", 0, def.Icon)
			}
		}
	}
	r := proto.RewardsMsg{
		Title: q.Name, Subtitle: "Quest complete",
		XP: s.p.XPTotal - xp0, Credits: s.p.Credits - cr0,
		Items: nonNil(items), Rep: reward.Rep, SkillPoints: reward.SkillPoints,
		Journal: []string{},
	}
	if r.Rep == nil {
		r.Rep = map[string]int{}
	}
	for _, l := range reward.Lore {
		if def, ok := content.LoreByID(l); ok {
			r.Journal = append(r.Journal, "Natural History: "+def.Title)
		}
	}
	if reward.Badge != "" {
		r.Journal = append(r.Journal, "Badge earned")
	}
	r.Journal = append(r.Journal, rewardUpgradeLines(reward)...)
	if s.p.Level > lvl0 {
		r.LevelUp = s.p.Level
		s.lastLevel = s.p.Level // the Rewards screen announces it
	}
	s.changed()
	return r, nil
}

// ---------------------------------------------------------------------------
// Caches and collectibles (contract §3.6)

func (s *Session) openCache(poi core.POI) {
	if s.p.Flags[takenFlag(poi.ID)] {
		s.fail("It is empty now.")
		return
	}
	var items []string
	credits := 0
	lore := ""
	if it := poi.Data["item"]; it != "" && !progress.Owned(s.p, it) {
		items = []string{it}
	} else if poi.Data["item"] == "" {
		for _, it := range content.CacheLoot(regionKeyOf(poi)) {
			if !progress.Owned(s.p, it) {
				items = []string{it}
				break
			}
		}
	}
	if len(items) == 0 {
		f := content.ModestFind(poi.ID, s.p.Journal.Lore)
		items, credits, lore = f.Items, f.Credits, f.Lore
	}
	s.p.Flags[takenFlag(poi.ID)] = true
	s.giveItems(items, true)
	if credits > 0 {
		if got := s.payModestFind(credits, "Found in "+poi.Name); got > 0 {
			s.toast("credits", "Field Credits", "+"+itoa(got), 0, "credits")
		}
	}
	if s.addLore(lore) {
		if def, ok := content.LoreByID(lore); ok {
			s.toast("journal", "Natural History", def.Title, 0, "journal")
		}
	}
	xp := s.award(progress.SrcCollectible, poi.ID, progress.XPCollectible)
	s.toast("item", poi.Name, "Opened.", xp, "cache")
	s.narrate(narrator.Event{Kind: narrator.Collected, Item: "cache"})
	s.questEvent(content.CacheOpened(poi.ID, s.at(poi.Pos)))
	s.changed()
}

func regionKeyOf(poi core.POI) string {
	if k := poi.Data["region"]; k != "" {
		return k
	}
	return poi.Region.Key()
}

func (s *Session) pickUp(poi core.POI) {
	if s.p.Flags[takenFlag(poi.ID)] {
		s.fail("There is nothing left here.")
		return
	}
	id := ""
	switch poi.Kind {
	case "feather":
		id = s.featherFor(poi)
	case "page":
		id = s.nextNumbered("page_", content.PageCount)
	case "relic":
		id = s.nextNumbered("relic_", content.RelicCount)
	}
	s.p.Flags[takenFlag(poi.ID)] = true
	s.changed()
	if id == "" {
		if got := s.payModestFind(15, "Found at "+poi.Name); got > 0 {
			s.toast("credits", poi.Name, "Nothing new, but a few coins: +"+itoa(got), 0, "credits")
		} else {
			s.toast("info", poi.Name, "Nothing new here.", 0, poi.Kind)
		}
		return
	}
	s.p.Journal.Collectibles[id] = s.clock.Env().Day
	xp := s.award(progress.SrcCollectible, id, progress.XPCollectible)
	for _, l := range content.LoreFor(id) {
		s.addLore(l)
	}
	title, text := "Collected", poi.Name
	if poi.Kind == "feather" {
		sp := s.spByID(id[len("feather_"):])
		if sp != nil && s.identified(sp.ID) {
			text = "A feather of " + withArticleLower(sp.Name) + "."
		} else {
			text = "A feather. Whose? You will know once you have identified its owner."
		}
		if l := s.lensFeather(sp, poi); l != "" {
			text += " " + l
		}
	} else {
		for _, c := range content.Collectibles(nil) {
			if c.ID == id {
				text = c.Name
			}
		}
	}
	s.toast("item", title, text, xp, poi.Kind)
	s.narrate(narrator.Event{Kind: narrator.Collected, Item: poi.Kind})
	s.questEvent(content.Collected(id, poi.Kind, s.at(poi.Pos)))
}

// featherFor resolves a feather POI to a species of its region type: deterministic
// per POI id, preferring feathers the player has not collected yet.
func (s *Session) featherFor(poi core.POI) string {
	r, ok := core.RegionFromKey(regionKeyOf(poi))
	if !ok {
		r = core.RegionGreenhollow
	}
	var ids []string
	for i := range s.species {
		for _, x := range s.species[i].Regions {
			if x == r {
				ids = append(ids, s.species[i].ID)
				break
			}
		}
	}
	if len(ids) == 0 {
		return ""
	}
	sort.Strings(ids)
	h := fnv.New32a()
	h.Write([]byte(poi.ID))
	start := int(h.Sum32() % uint32(len(ids)))
	for i := 0; i < len(ids); i++ {
		id := content.FeatherID(ids[(start+i)%len(ids)])
		if _, have := s.p.Journal.Collectibles[id]; !have {
			return id
		}
	}
	return ""
}

func (s *Session) nextNumbered(prefix string, n int) string {
	for i := 0; i < n; i++ {
		id := prefix + strconv.Itoa(i)
		if _, have := s.p.Journal.Collectibles[id]; !have {
			return id
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// [R6] Buy and wear: gear bought at Finn's goes on in one step.

// wornPhrase is where a piece of gear is once it is worn, for the buy toast.
var wornPhrase = map[string]string{
	progress.SlotBackpack:   "now on your back",
	progress.SlotNavigation: "now in your pocket",
	progress.SlotClothing:   "now what you are wearing",
}

// buyWearText is the buy toast's line: what the player now wears, and where the item
// it replaced went (the pack, or cabin storage when the pack had no room).
func buyWearText(name, slot, prevName, old string) string {
	where := wornPhrase[slot]
	if where == "" {
		where = "now in your hands"
	}
	text := name + " – " + where + "."
	switch old {
	case progress.OldPack:
		text += " Your " + prevName + " went into your pack."
	case progress.OldStorage:
		text += " No room in your pack: your " + prevName + " went to cabin storage."
	}
	return text
}

// msgBuyWear buys a piece of equipment and puts it on at once (proto.ItemAction.Wear).
// The caller (msgBuy) has checked that the player is at Finn's stall.
func (s *Session) msgBuyWear(m proto.ItemAction) {
	s.settleLedger()
	prev, old, err := progress.BuyWear(s.p, m.Item)
	if err != nil {
		s.failErr(err)
		return
	}
	def, _ := progress.Item(m.Item)
	prevName := prev
	if pd, ok := progress.Item(prev); ok {
		prevName = pd.Name
	}
	s.ledger(s.p.Credits-s.ledgerCredits, "Bought "+def.Name)
	s.send(proto.SToast, proto.Toast{Kind: "item", Title: "Bought", Text: buyWearText(def.Name, def.Slot, prevName, old), Icon: def.Icon, Group: "buywear:" + def.ID})
	s.deedRep(content.FactionOutfitters, "gear", m.Item, repBuyGear, "Finn remembers a good customer")
	s.changed()
}
