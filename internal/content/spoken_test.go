package content

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
	"github.com/Rik-Stokmans/wildcall/internal/species"
)

// spokenIndex is SpokenLines as speaker → text → true.
func spokenIndex(t *testing.T) map[string]map[string]bool {
	t.Helper()
	idx := map[string]map[string]bool{}
	for _, l := range SpokenLines() {
		if idx[l.Speaker] == nil {
			idx[l.Speaker] = map[string]bool{}
		}
		idx[l.Speaker][l.Text] = true
	}
	return idx
}

func spClone(t *testing.T, p *proto.Profile) *proto.Profile {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var q proto.Profile
	if err := json.Unmarshal(b, &q); err != nil {
		t.Fatal(err)
	}
	if q.Rep == nil {
		q.Rep = map[string]int{}
	}
	if q.Flags == nil {
		q.Flags = map[string]bool{}
	}
	if q.Quests == nil {
		q.Quests = map[string]*proto.QuestState{}
	}
	return &q
}

// spFingerprint is the part of a profile a conversation reads and changes.
func spFingerprint(p *proto.Profile) string {
	var qs []string
	for id, st := range p.Quests {
		if st != nil {
			qs = append(qs, id+"="+st.Status)
		}
	}
	var fl []string
	for f, v := range p.Flags {
		if v {
			fl = append(fl, f)
		}
	}
	var inv []string
	for _, s := range p.Inventory {
		inv = append(inv, fmt.Sprintf("%s:%d", s.Item, s.Qty))
	}
	sort.Strings(qs)
	sort.Strings(fl)
	sort.Strings(inv)
	return strings.Join(qs, ",") + "|" + strings.Join(fl, ",") + "|" + strings.Join(inv, ",") + "|" + strings.Join(p.Recipes, ",")
}

// spPlay plays one person's conversation through every branch, applying each choice's
// actions to a copy of the profile as the session would (accepting a quest also
// branches into the quest finished, so the hand-in is reached), and calls see for
// every node shown. It returns the number of nodes visited.
func spPlay(t *testing.T, npc string, start *proto.Profile, see func(where string, n proto.DialogNode)) int {
	t.Helper()
	tr := NewTracker()
	type st struct {
		p    *proto.Profile
		via  string
		id   string // "" = Talk
		hops int    // quests accepted or handed in on the way here
	}
	first := spClone(t, start)
	fps := map[*proto.Profile]string{first: spFingerprint(first)}
	queue := []st{{p: first, via: "Talk"}}
	seen := map[string]bool{}
	visits := 0
	for len(queue) > 0 && visits < 6000 {
		s := queue[0]
		queue = queue[1:]
		key := s.id + "#" + fps[s.p]
		if seen[key] {
			continue
		}
		seen[key] = true
		visits++
		var n proto.DialogNode
		var acts []Action
		if s.id == "" {
			n = Talk(npc, s.p)
		} else {
			n, acts = Choose(npc, s.id, s.p)
		}
		see(npc+" via "+s.via, n)
		// The state after this node's actions (shared when nothing changes).
		after := []*proto.Profile{s.p}
		if len(acts) > 0 {
			after[0] = spClone(t, s.p)
		}
		hops := s.hops
		for _, a := range acts {
			for _, p := range after {
				switch a.Kind {
				case ActionSetFlag:
					p.Flags[a.Flag] = a.Value
				case ActionGiveItem:
					if !(&dctx{p: p}).owns(a.Item) {
						p.Inventory = append(p.Inventory, proto.ItemStack{Item: a.Item, Qty: max(a.Qty, 1)})
					}
				case ActionLearnRecipe:
					if !strings.Contains(","+strings.Join(p.Recipes, ",")+",", ","+a.Recipe+",") {
						p.Recipes = append(p.Recipes, a.Recipe)
					}
				case ActionTurnInQuest:
					_, _ = tr.TurnIn(p, a.Quest)
				case ActionAcceptQuest:
					_, _ = tr.Accept(p, a.Quest, 1)
				}
			}
			switch a.Kind {
			case ActionAcceptQuest:
				hops++
				done := spClone(t, after[0])
				if qs := done.Quests[a.Quest]; qs != nil {
					qs.Status = StatusComplete
				}
				after = append(after, done)
			case ActionTurnInQuest:
				hops++
			}
		}
		for _, p := range after {
			if _, ok := fps[p]; !ok {
				fps[p] = spFingerprint(p)
			}
		}
		for _, c := range n.Choices {
			// Two quest changes per path reach every kind of node; more only multiplies states.
			if c.Kind == choiceBye || (hops >= 2 && (c.Kind == choiceAccept || c.Kind == choiceTurnIn)) {
				continue
			}
			for _, p := range after {
				if !seen[c.ID+"#"+fps[p]] {
					queue = append(queue, st{p: p, via: s.via + " > " + c.ID, id: c.ID, hops: hops})
				}
			}
		}
	}
	return visits
}

// spProfiles are the coverage profiles: fresh, mid-game and late-game, each with and
// without a player name.
func spProfiles() map[string]*proto.Profile {
	fresh := spokenBase()
	fresh.Credits = 60

	mid := spokenBase()
	mid.Rank, mid.Level, mid.Credits = 2, 6, 210
	mid.Rep = map[string]int{FactionNaturalists: 30, FactionOutfitters: 45, FactionResearch: 22, FactionRangers: 65}
	mid.Flags["tutorial:intro"] = true
	mid.Flags[FlagBoardOpen] = true
	mid.Quests[TutorialQuest] = &proto.QuestState{Status: StatusTurnedIn, Progress: map[string]int{}}
	mid.Quests["familiar_voice"] = &proto.QuestState{Status: StatusComplete, Progress: map[string]int{}}
	mid.Quests["quiet_creek"] = &proto.QuestState{Status: StatusActive, Progress: map[string]int{}}
	mid.Journal.Plants["nettle"] = &proto.PlantEntry{}
	for i := 0; i < 7; i++ {
		lv := proto.LevelIdentified
		if i < 3 {
			lv = proto.LevelDocumented
		}
		id := fmt.Sprintf("m%d", i)
		mid.Journal.Species[id] = &proto.SpeciesEntry{ID: id, Level: lv}
	}

	late := spokenBase()
	late.Rank, late.Level, late.Credits = 5, 30, 2400
	late.Rep = map[string]int{FactionNaturalists: 160, FactionOutfitters: 130, FactionResearch: 150, FactionRangers: 155}
	late.Flags["tutorial:intro"] = true
	late.Flags[FlagBoardOpen] = true
	late.Flags["gift:mara_seed"] = true
	late.Inventory = []proto.ItemStack{{Item: "forgotten_journal", Qty: 1}, {Item: "explorer_binoculars", Qty: 1}}
	late.Journal.Plants["elder"] = &proto.PlantEntry{}
	late.Journal.Rare = []*proto.RareDiscovery{{ID: "x", Title: "Once in a lifetime: Snowy Owl"}}
	for i := 0; i < len(species.All()); i++ {
		id := fmt.Sprintf("l%d", i)
		late.Journal.Species[id] = &proto.SpeciesEntry{ID: id, Level: proto.LevelDocumented}
	}
	for i, q := range Quests() {
		switch i % 3 {
		case 0:
			late.Quests[q.ID] = &proto.QuestState{Status: StatusTurnedIn, Progress: map[string]int{}}
		case 1:
			late.Quests[q.ID] = &proto.QuestState{Status: StatusComplete, Progress: map[string]int{}}
		}
	}
	late.Quests[TutorialQuest] = &proto.QuestState{Status: StatusTurnedIn, Progress: map[string]int{}}

	out := map[string]*proto.Profile{}
	for name, p := range map[string]*proto.Profile{"fresh": fresh, "mid-game": mid, "late-game": late} {
		out[name] = p
		named := *p
		named.Name = "Wren Featherstonehaugh"
		out[name+" (named)"] = &named
	}
	return out
}

func TestSpokenLinesCoverEveryLineOfEveryConversation(t *testing.T) {
	idx := spokenIndex(t)
	for name, p := range spProfiles() {
		for _, npc := range NPCs() {
			missing := map[string]string{}
			nodes := spPlay(t, npc.ID, p, func(where string, n proto.DialogNode) {
				for _, l := range n.Lines {
					if !idx[npc.ID][l] {
						missing[l] = where
					}
					if p.Name != "" && strings.Contains(l, p.Name) {
						t.Errorf("%s / %s: a spoken line carries the player's name: %q", name, npc.ID, l)
					}
				}
			})
			t.Logf("%s / %s: %d nodes", name, npc.ID, nodes)
			if nodes < 5 {
				t.Errorf("%s / %s: only %d nodes reached", name, npc.ID, nodes)
			}
			for l, where := range missing {
				t.Errorf("%s / %s: line not in SpokenLines (reached %s): %q", name, npc.ID, where, l)
			}
		}
	}
}

// Random player states, walked statelessly (every choice id from every node): a
// broader net than the three story profiles.
func TestSpokenLinesCoverRandomPlayers(t *testing.T) {
	idx := spokenIndex(t)
	rng := rand.New(rand.NewSource(7))
	quests := Quests()
	statuses := []string{"", StatusAvailable, StatusActive, StatusComplete, StatusTurnedIn}
	factions := []string{FactionNaturalists, FactionOutfitters, FactionResearch, FactionRangers}
	for i := 0; i < 250; i++ {
		p := spokenBase()
		p.Rank = 1 + rng.Intn(5)
		p.Credits = rng.Intn(400)
		for _, f := range factions {
			p.Rep[f] = rng.Intn(200)
		}
		for _, q := range quests {
			if s := statuses[rng.Intn(len(statuses))]; s != "" {
				p.Quests[q.ID] = &proto.QuestState{Status: s, Progress: map[string]int{}}
				if s == StatusActive && len(q.Objectives) > 0 {
					o := q.Objectives[rng.Intn(len(q.Objectives))]
					p.Quests[q.ID].Progress[o.ID] = rng.Intn(need(&o) + 1)
				}
			}
		}
		for _, f := range []string{"tutorial:intro", "met:" + NPCAlder, "gift:mara_seed", FlagBoardOpen} {
			p.Flags[f] = rng.Intn(2) == 0
		}
		ns := rng.Intn(len(species.All()) + 1)
		nd := 0
		if ns > 0 {
			nd = rng.Intn(ns + 1)
		}
		for k := 0; k < ns; k++ {
			lv := proto.LevelIdentified
			if k < nd {
				lv = proto.LevelDocumented
			}
			id := fmt.Sprintf("r%d", k)
			p.Journal.Species[id] = &proto.SpeciesEntry{ID: id, Level: lv}
		}
		if rng.Intn(3) == 0 {
			p.Journal.Plants["x"] = &proto.PlantEntry{}
		}
		if rng.Intn(3) == 0 {
			p.Journal.Rare = []*proto.RareDiscovery{{Title: "A pale Eurasian Wren"}}
		}
		if rng.Intn(2) == 0 {
			p.Inventory = []proto.ItemStack{{Item: []string{"forgotten_journal", "explorer_binoculars"}[rng.Intn(2)], Qty: 1}}
		}
		for _, npc := range NPCs() {
			nodes := []proto.DialogNode{Talk(npc.ID, p)}
			seen := map[string]bool{}
			for len(nodes) > 0 {
				n := nodes[0]
				nodes = nodes[1:]
				for _, l := range n.Lines {
					if !idx[npc.ID][l] {
						t.Errorf("random player %d / %s: line not in SpokenLines: %q", i, npc.ID, l)
					}
				}
				for _, c := range n.Choices {
					if c.Kind != choiceBye && !seen[c.ID] {
						seen[c.ID] = true
						next, _ := Choose(npc.ID, c.ID, p)
						nodes = append(nodes, next)
					}
				}
			}
		}
	}
}

func TestSpokenLinesAreWellFormed(t *testing.T) {
	if n := len(species.All()); n > spokenSpeciesMax {
		t.Fatalf("spokenSpeciesMax is %d but the catalog has %d species: raise it", spokenSpeciesMax, n)
	}
	lines := SpokenLines()
	per := map[string]int{}
	seen := map[string]bool{}
	for _, l := range lines {
		if _, ok := NPC(l.Speaker); !ok {
			t.Errorf("unknown speaker %q", l.Speaker)
		}
		if strings.TrimSpace(l.Text) == "" {
			t.Errorf("%s: empty line", l.Speaker)
		}
		k := l.Speaker + "\x00" + l.Text
		if seen[k] {
			t.Errorf("%s: duplicate %q", l.Speaker, l.Text)
		}
		seen[k] = true
		per[l.Speaker]++
	}
	for _, npc := range NPCs() {
		if per[npc.ID] < 30 {
			t.Errorf("%s has only %d spoken lines", npc.ID, per[npc.ID])
		}
	}
	if fmt.Sprint(lines) != fmt.Sprint(SpokenLines()) {
		t.Error("SpokenLines is not deterministic")
	}
}
