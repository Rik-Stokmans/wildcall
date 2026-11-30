package content

import (
	"strconv"
	"strings"

	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// Spoken dialogue (docs/contract.md §13b): every sentence a person can say in a
// conversation is known ahead of time, so each one can be recorded once in that
// person's own voice (tools/voice, web/voice/npc/). A line here is exactly one entry
// of proto.DialogNode.Lines as Talk / Choose produce it; the player's choices are not
// spoken.
//
// The list is built by running the real dialogue functions (hubs, topics, quest
// pitches, accept / decline / hand-in lines, reminders, the shop) over a sweep of
// player states that reaches every branch and every value a formatted line can
// carry: rank 1..5, each reputation band, credit thresholds, kit owned, every
// species count up to spokenSpeciesMax with documented counts, every quest at every
// objective. spoken_test.go plays every conversation through every branch with
// fresh, mid-game and late-game profiles and checks each line shown is listed here.
//
// One line is deliberately not listed: a quest refused for lack of reputation says
// "…(you have N)." with the player's live reputation. It is reachable only through a
// stale choice id (the hub never offers a quest the player cannot take), and is shown
// as text.

// SpokenLine is one sentence a person says in a conversation.
type SpokenLine struct {
	Speaker string `json:"speaker"` // NPC id (NPCMara, …)
	Text    string `json:"text"`    // exactly as it appears in DialogNode.Lines
}

// spokenSpeciesMax is the largest species count a journal can hold (the size of the
// species catalog; spoken_test.go checks it against internal/species).
const spokenSpeciesMax = 40

// SpokenLines lists every line every person can say, speakers in NPCs() order, each
// (speaker, text) once.
func SpokenLines() []SpokenLine {
	var out []SpokenLine
	seen := map[string]bool{}
	profiles := spokenProfiles()
	for _, npc := range NPCs() {
		sp := speakers[npc.ID]
		if sp == nil {
			continue
		}
		add := func(lines ...string) {
			for _, l := range lines {
				if strings.TrimSpace(l) == "" {
					continue
				}
				if k := npc.ID + "\x00" + l; !seen[k] {
					seen[k] = true
					out = append(out, SpokenLine{Speaker: npc.ID, Text: l})
				}
			}
		}
		t := defaultTracker()
		v := sp.voice
		add(v.offer, v.taken, v.declined, v.report, v.thanks, v.busy, v.nothing)
		for _, p := range profiles {
			c := &dctx{p: p, t: t, sp: sp, npc: npc}
			add(c.hubNode(nil).lines...)
			add(c.progressNode().lines...)
			for page := 0; page <= len(sp.topics); page++ {
				add(c.topicsNode(page).lines...)
			}
			for i := range sp.topics {
				add(sp.topics[i].lines(c)...)
			}
			if sp.shop {
				nd, _ := c.node(nodeShop)
				add(nd.lines...)
			}
		}
		// Every quest this person gives: pitch, accept, report, hand-in, and why it
		// cannot be taken up yet.
		for i := range t.quests {
			q := &t.quests[i]
			if q.Giver != npc.ID {
				continue
			}
			c := &dctx{p: spokenOpenTo(q), t: t, sp: sp, npc: npc}
			add(c.offerNode(q.ID).lines...)
			nd, _ := c.acceptNode(q.ID)
			add(nd.lines...)
			c.p.Quests[q.ID] = &proto.QuestState{Status: StatusComplete, Progress: map[string]int{}}
			add(c.completeNode(q.ID).lines...)
			nd, _ = c.turnInNode(q.ID)
			add(nd.lines...)
			for _, p := range spokenRefusals(q) {
				if ok, why := t.canAccept(p, q); !ok {
					add(why)
				}
			}
		}
	}
	return out
}

// spokenOpenTo is a profile that can take the quest up right now.
func spokenOpenTo(q *proto.QuestDef) *proto.Profile {
	p := spokenBase()
	p.Rank = 5
	for _, f := range []string{FactionNaturalists, FactionOutfitters, FactionResearch, FactionRangers} {
		p.Rep[f] = 1000
	}
	for _, r := range q.Requires {
		p.Quests[r] = &proto.QuestState{Status: StatusTurnedIn, Progress: map[string]int{}}
	}
	p.Flags[revealFlag(q.ID)] = true
	p.Flags[FlagBoardOpen] = true
	return p
}

// spokenRefusals are the profiles that are refused the quest for each reason except
// reputation (see the file comment).
func spokenRefusals(q *proto.QuestDef) []*proto.Profile {
	var out []*proto.Profile
	p := spokenOpenTo(q)
	p.Quests[q.ID] = &proto.QuestState{Status: StatusActive, Progress: map[string]int{}}
	out = append(out, p)
	if q.Hidden {
		p = spokenOpenTo(q)
		delete(p.Flags, revealFlag(q.ID))
		out = append(out, p)
	}
	if q.ReqRank > 1 {
		p = spokenOpenTo(q)
		p.Rank = q.ReqRank - 1
		out = append(out, p)
	}
	for _, r := range q.Requires {
		p = spokenOpenTo(q)
		delete(p.Quests, r)
		out = append(out, p)
	}
	return out
}

func spokenBase() *proto.Profile {
	return &proto.Profile{
		Level: 1, Rank: 1,
		Rep: map[string]int{}, Flags: map[string]bool{}, Quests: map[string]*proto.QuestState{},
		Journal: proto.Journal{
			Species: map[string]*proto.SpeciesEntry{}, Locations: map[string]*proto.LocEntry{},
			Collectibles: map[string]int{}, Plants: map[string]*proto.PlantEntry{},
		},
	}
}

// spokenProfiles is the sweep of player states SpokenLines runs every line function
// over: three starting points (a newcomer, one who has met Alder, one past the
// tutorial), each varied along one dimension at a time, plus the tutorial at every
// step. A sentence that depends on two dimensions at once (Alder's species and
// documented counts) is swept jointly.
func spokenProfiles() []*proto.Profile {
	t := defaultTracker()
	fresh := spokenBase
	metAlder := func() *proto.Profile {
		p := spokenBase()
		p.Flags["met:"+NPCAlder] = true
		p.Flags["tutorial:intro"] = true
		return p
	}
	after := func() *proto.Profile {
		p := metAlder()
		p.Quests[TutorialQuest] = &proto.QuestState{Status: StatusTurnedIn, Progress: map[string]int{}}
		p.Flags[FlagBoardOpen] = true
		return p
	}
	var out []*proto.Profile
	for _, base := range []func() *proto.Profile{fresh, metAlder, after} {
		out = append(out, base())
		for r := 1; r <= 5; r++ {
			p := base()
			p.Rank = r
			out = append(out, p)
		}
		for _, f := range []string{FactionNaturalists, FactionOutfitters, FactionResearch, FactionRangers} {
			for _, v := range []int{0, 19, 20, 24, 25, 39, 40, 59, 60, 79, 80, 99, 100, 119, 120, 149, 150} {
				p := base()
				p.Rep[f] = v
				out = append(out, p)
			}
		}
		for _, cr := range []int{0, 99, 100, 179, 180, 1000} {
			p := base()
			p.Credits = cr
			out = append(out, p)
			p = base()
			p.Credits = cr
			p.Inventory = []proto.ItemStack{{Item: "explorer_binoculars", Qty: 1}}
			out = append(out, p)
		}
		for _, item := range []string{"explorer_binoculars", "forgotten_journal", itemSeed} {
			p := base()
			p.Inventory = []proto.ItemStack{{Item: item, Qty: 1}}
			out = append(out, p)
		}
		for _, fl := range []string{"gift:mara_seed", "met:" + NPCAlder, "tutorial:intro"} {
			p := base()
			p.Flags[fl] = true
			out = append(out, p)
		}
		p := base()
		p.Journal.Plants["any"] = &proto.PlantEntry{}
		out = append(out, p)
		p = base()
		p.Journal.Rare = []*proto.RareDiscovery{{ID: "r", Title: "A rare find"}}
		out = append(out, p)
		for s := 0; s <= spokenSpeciesMax; s++ {
			docs := []int{0, 1, s - 1, s} // none, one, all but one, all
			for j, d := range docs {
				if d < 0 || d > s || (j > 0 && d <= docs[j-1]) {
					continue
				}
				p := base()
				for i := 0; i < s; i++ {
					lv := proto.LevelIdentified
					if i < d {
						lv = proto.LevelDocumented
					}
					id := "s" + strconv.Itoa(i)
					p.Journal.Species[id] = &proto.SpeciesEntry{ID: id, Level: lv}
				}
				out = append(out, p)
			}
		}
		// Every quest at every step: each objective current (those before it done), each
		// objective done alone, complete, handed in.
		for i := range t.quests {
			q := &t.quests[i]
			for k := range q.Objectives {
				p := base()
				prog := map[string]int{}
				for _, o := range q.Objectives[:k] {
					prog[o.ID] = need(&o)
				}
				p.Quests[q.ID] = &proto.QuestState{Status: StatusActive, Progress: prog}
				out = append(out, p)
				p = base()
				p.Quests[q.ID] = &proto.QuestState{Status: StatusActive, Progress: map[string]int{q.Objectives[k].ID: need(&q.Objectives[k])}}
				out = append(out, p)
			}
			for _, st := range []string{StatusComplete, StatusTurnedIn} {
				p := base()
				p.Quests[q.ID] = &proto.QuestState{Status: st, Progress: map[string]int{}}
				out = append(out, p)
			}
		}
	}
	return out
}
