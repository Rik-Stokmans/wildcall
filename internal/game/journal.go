package game

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/Rik-Stokmans/wildcall/internal/content"
	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/field"
	"github.com/Rik-Stokmans/wildcall/internal/narrator"
	"github.com/Rik-Stokmans/wildcall/internal/progress"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// fieldCtx builds the perception context for the current state.
func (s *Session) fieldCtx() *field.Context {
	return &field.Context{
		Terrain: s.world, Species: s.species, Env: s.clock.Env(), Stats: s.p.Stats,
		Know: field.ProfileKnowledge{P: s.p}, Regions: s.p.Regions,
	}
}

func (s *Session) spAt(i int) *core.Species {
	if i < 0 || i >= len(s.species) {
		return nil
	}
	return &s.species[i]
}

func (s *Session) spByID(id string) *core.Species {
	for i := range s.species {
		if s.species[i].ID == id {
			return &s.species[i]
		}
	}
	return nil
}

func (s *Session) entry(id string) *proto.SpeciesEntry { return s.p.Journal.Species[id] }

func (s *Session) identified(id string) bool { return s.entry(id) != nil }

// knownSp returns the species for the narrator only when the player has identified it.
func (s *Session) knownSp(sp *core.Species) *core.Species {
	if sp != nil && s.identified(sp.ID) {
		return sp
	}
	return nil
}

// at describes where and when something happened, for quest events.
func (s *Session) at(pos core.Vec3) content.At {
	return content.Place(s.world.RegionAt(pos.X, pos.Z), s.world.HabitatAt(pos.X, pos.Z), s.clock.Env().Phase())
}

// ---------------------------------------------------------------------------
// Mysteries

// mysteryOf returns the open mystery of a species (nil if none).
func (s *Session) mysteryOf(spID string) *proto.Mystery {
	for _, m := range s.p.Journal.Mysteries {
		if m != nil && m.Species == spID {
			return m
		}
	}
	return nil
}

func (s *Session) mysteryByID(id string) *proto.Mystery {
	for _, m := range s.p.Journal.Mysteries {
		if m != nil && m.ID == id {
			return m
		}
	}
	return nil
}

// ensureMystery returns the species' mystery, creating it at the given discovery
// level (2 heard, 3 encountered) if it does not exist, and raising its level.
func (s *Session) ensureMystery(sp *core.Species, level int, pos core.Vec3) *proto.Mystery {
	m := s.mysteryOf(sp.ID)
	if m == nil {
		n := s.seq.Mystery
		s.seq.Mystery++
		m = &proto.Mystery{
			ID: "m" + strconv.Itoa(n+1),
			// [R2] Titled by its best clues, never a letter ("The high trill in the
			// shrubs"); reviewMysteries keeps the title in step with the evidence.
			Label:    field.MysteryTitle(nil, level >= proto.LevelEncountered),
			Level:    level,
			Evidence: map[string]string{},
			Photos:   []string{}, Recs: []string{}, Wrong: []string{},
			FirstDay: s.clock.Env().Day,
			Region:   int(s.world.RegionAt(pos.X, pos.Z)),
			Pos:      pos, Candidates: []proto.Candidate{},
			Species: sp.ID,
		}
		s.p.Journal.Mysteries = append(s.p.Journal.Mysteries, m)
		s.changed()
	}
	if level > m.Level {
		m.Level = level
		s.changed()
	}
	m.Pos = pos
	migrateHeard(m)               // [R2] an older save's call count becomes encounters first
	m.LastDay = s.clock.Env().Day // [R2] for fading very thin mysteries
	s.noteQuarry(sp.ID, m.ID)
	return m
}

// ---------------------------------------------------------------------------
// [R2] What a guess is worth, and the pile of mysteries

// FadeDays: a very thin mystery (fewer than field.MinEvidence clues, never seen, no
// photo, recording or pencilled guess, no quest about it) that has not been noticed
// for this many days fades from the journal. Hearing it again starts a fresh one.
const fadeDays = 2

// countHeard records one hearing of a mystery's voice: encounters, not calls, and the
// phrases of its song heard well (field.Heard.HeardWell). Called from onHeard.
func (s *Session) countHeard(m *proto.Mystery, h *field.Heard) {
	if s.board.Encounter(m.Species) {
		m.Heard++
		s.changed()
	}
	if h.HeardWell(s.pose.Yaw) && m.WellHeard < 99 {
		m.WellHeard++
		s.changed()
	}
}

// mysteryOnFile reports a rated photograph or recording of the mystery: the player
// has the bird on file, which names it as surely as a good look.
func (s *Session) mysteryOnFile(mysteryID string) bool {
	if mysteryID == "" {
		return false
	}
	for _, ph := range s.p.Journal.Photos {
		if ph != nil && ph.Stars > 0 && len(ph.Subjects) > 0 && ph.Subjects[0].Mystery == mysteryID {
			return true
		}
	}
	for _, r := range s.p.Journal.Recordings {
		if r != nil && r.Stars > 0 && r.Mystery == mysteryID {
			return true
		}
	}
	return false
}

// isQuarry reports a mystery an active quest points at (quarry.go).
func (s *Session) isQuarry(mysteryID string) bool {
	suffix := ":" + mysteryID
	for k, on := range s.p.Flags {
		if on && strings.HasPrefix(k, quarryPrefix) && strings.HasSuffix(k, suffix) {
			return true
		}
	}
	return false
}

// referenced reports a photo, recording or note that still points at the mystery.
func (s *Session) referenced(mysteryID string) bool {
	for _, ph := range s.p.Journal.Photos {
		for _, sub := range ph.Subjects {
			if sub.Mystery == mysteryID {
				return true
			}
		}
	}
	for _, r := range s.p.Journal.Recordings {
		if r.Mystery == mysteryID {
			return true
		}
	}
	for _, o := range s.p.Journal.Observations {
		if o.Mystery == mysteryID {
			return true
		}
	}
	return false
}

// reviewMysteries keeps the open mysteries honest (twice a second): titles follow the
// best clues, pencilled guesses are confirmed or corrected once the evidence is
// strong, and very thin mysteries fade after a while.
func (s *Session) reviewMysteries() {
	if s.p == nil || len(s.p.Journal.Mysteries) == 0 || s.tick%5 != 0 {
		return
	}
	for _, m := range s.p.Journal.Mysteries {
		if migrateHeard(m) {
			s.changed()
		}
	}
	s.settlePencils()
	s.fadeMysteries()
	s.retitleMysteries()
}

// callsPerEncounter is the rough number of calls one encounter used to count as, for
// saves from before encounters (a voice singing for a while was "heard 80×").
const callsPerEncounter = 20

// migrateHeard turns an older save's call count into encounters, once: a mystery from
// before this rule has no LastDay; from then on it has one.
func migrateHeard(m *proto.Mystery) bool {
	if m == nil || m.LastDay != 0 {
		return false
	}
	if m.Heard > 1 {
		m.Heard = (m.Heard + callsPerEncounter - 1) / callsPerEncounter
	}
	m.LastDay = m.FirstDay
	if m.LastDay == 0 {
		m.LastDay = 1
	}
	return true
}

// settlePencils confirms a pencilled guess (full XP, counts, quests) or corrects a
// wrong one once the evidence would name the bird outright.
func (s *Session) settlePencils() {
	ctx := s.fieldCtx()
	for _, m := range append([]*proto.Mystery(nil), s.p.Journal.Mysteries...) {
		if m == nil || m.Pencil == "" || m.Species == "" {
			continue
		}
		sp := s.spByID(m.Species)
		if sp == nil {
			continue
		}
		conf := field.ConfidenceFor(m.Species, m.Evidence, m.Wrong, field.MysteryContext(ctx, m), s.p.Stats, s.species)
		if field.EvidenceCount(m.Evidence) < field.MinEvidence || !field.StrongEvidence(m.Evidence, conf, m.WellHeard, s.mysteryOnFile(m.ID)) {
			continue
		}
		title := m.Label
		if m.Pencil == m.Species {
			res := s.nameMystery(m, sp, conf, proto.IdentifyResult{Mystery: m.ID, Guess: m.Pencil, Notes: []string{}})
			text := "Your pencilled guess holds: " + sp.Name + " is in your journal."
			if res.Outcome == "probable" {
				text = "Your pencilled guess holds: " + sp.Name + " is in your journal as probable."
			}
			s.toast("journal", "Confirmed: "+sp.Name, text, res.XP, "check")
			continue
		}
		guessName := "that guess"
		if g := s.spByID(m.Pencil); g != nil {
			guessName = withArticleName(g.Name)
		}
		m.Wrong, _ = addUnique(m.Wrong, m.Pencil)
		m.Pencil = ""
		s.changed()
		s.toast("journal", title, "What you have noted now does not fit "+guessName+". The pencil note is rubbed out: press T to name it.", 0, "note")
	}
}

// withArticleName is "a Blackcap" / "an Eurasian…" with the field package's rule.
func withArticleName(name string) string {
	if name == "" {
		return name
	}
	if field.SoundsLikeYou(name) {
		return "a " + name
	}
	switch name[0] {
	case 'A', 'E', 'I', 'O', 'U', 'a', 'e', 'i', 'o', 'u':
		return "an " + name
	}
	return "a " + name
}

// fadeMysteries lets very thin mysteries go (fadeDays).
func (s *Session) fadeMysteries() {
	day := s.clock.Env().Day
	out := s.p.Journal.Mysteries[:0]
	faded := false
	for _, m := range s.p.Journal.Mysteries {
		if m == nil {
			continue
		}
		last := m.LastDay
		if last == 0 {
			last = m.FirstDay
		}
		thin := field.EvidenceCount(m.Evidence) < field.MinEvidence && m.Seen == 0 && m.Pencil == "" &&
			len(m.Photos) == 0 && len(m.Recs) == 0
		if thin && day-last >= fadeDays && !s.isQuarry(m.ID) && !s.referenced(m.ID) {
			delete(s.mysteryBird, m.ID)
			faded = true
			continue
		}
		out = append(out, m)
	}
	if faded {
		// Clear the tail so the dropped pointers are not kept alive by the backing array.
		for i := len(out); i < len(s.p.Journal.Mysteries); i++ {
			s.p.Journal.Mysteries[i] = nil
		}
		s.p.Journal.Mysteries = out
		s.changed()
	}
}

// retitleMysteries keeps every mystery titled by its best clues. [S2] A title is
// settled once a full voice or a look gave it (field.TitleSettled) and then stays the
// same for as long as it is the same mystery; two alike are told apart in words
// ("Another very high trill in the shrubs"), never by a bare number.
var legacyNumber = regexp.MustCompile(` \(\d+\)$`)

func (s *Session) retitleMysteries() {
	taken := map[string]bool{}
	for _, m := range s.p.Journal.Mysteries {
		if m != nil && m.TitleSet && m.Label != "" && !legacyNumber.MatchString(m.Label) {
			taken[m.Label] = true
		}
	}
	for _, m := range s.p.Journal.Mysteries {
		if m == nil || (m.TitleSet && m.Label != "" && !legacyNumber.MatchString(m.Label)) {
			continue
		}
		t := field.DistinctTitle(field.MysteryTitle(m.Evidence, m.Seen > 0 || m.Level >= proto.LevelEncountered),
			func(x string) bool { return taken[x] })
		taken[t] = true
		settled := field.TitleSettled(m.Evidence)
		if m.Label != t || m.TitleSet != settled {
			m.Label, m.TitleSet = t, settled
			s.changed()
		}
	}
}

// ---------------------------------------------------------------------------
// Species entries

func (s *Session) nearestPlace(pos core.Vec3) string {
	best, name := float32(math.MaxFloat32), ""
	for _, l := range s.p.Journal.Locations {
		if d := l.Pos.DistXZ(pos); d < best {
			best, name = d, l.Name
		}
	}
	return name
}

func addUnique(list []string, v string) ([]string, bool) {
	for _, x := range list {
		if x == v {
			return list, false
		}
	}
	return append(list, v), true
}

func addUniqueInt(list []int, v int) []int {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// noteEncounter records that an identified species was seen or heard at pos.
func (s *Session) noteEncounter(e *proto.SpeciesEntry, pos core.Vec3, seen bool) {
	if seen {
		e.Seen++
		ph := int(s.clock.Env().Phase())
		if ph >= 0 && ph < len(e.Phases) {
			e.Phases[ph]++
		}
	} else if s.board.Encounter(e.ID) {
		// [R2] Count encounters, not calls: a bird singing for ten minutes was heard once.
		e.Heard++
	}
	hab := s.world.HabitatAt(pos.X, pos.Z).Key()
	e.Habitats, _ = addUnique(e.Habitats, hab)
	if r := s.world.RegionAt(pos.X, pos.Z); r < core.RegionCount {
		e.Regions = addUniqueInt(e.Regions, int(r))
	}
	s.minor = true
}

// documented reports whether a species (or its mystery) has a photo, a recording
// or a typed observation: discovery level 5.
func (s *Session) documented(spID, mysteryID string) bool {
	for _, ph := range s.p.Journal.Photos {
		if ph.Stars > 0 && len(ph.Subjects) > 0 {
			sub := ph.Subjects[0]
			if (spID != "" && sub.Species == spID) || (mysteryID != "" && sub.Mystery == mysteryID) {
				return true
			}
		}
	}
	for _, r := range s.p.Journal.Recordings {
		if (spID != "" && r.Species == spID) || (mysteryID != "" && r.Mystery == mysteryID) {
			return true
		}
	}
	for _, o := range s.p.Journal.Observations {
		if !o.Auto && ((spID != "" && o.Species == spID) || (mysteryID != "" && o.Mystery == mysteryID)) {
			return true
		}
	}
	return false
}

func (s *Session) raiseDocumented(e *proto.SpeciesEntry) {
	if e.Level < proto.LevelDocumented && s.documented(e.ID, "") {
		e.Level = proto.LevelDocumented
		s.changed()
		s.deedRep(content.FactionNaturalists, "document", e.ID, repDocument, "a species documented")
	}
}

// ---------------------------------------------------------------------------
// Identification (contract §3.6 mystery lifecycle)

func (s *Session) msgIdentify(d []byte) {
	var m proto.Identify
	if err := decode(d, &m); err != nil {
		s.fail("That identification could not be read.")
		return
	}
	res, err := s.identifyAs(m.Mystery, m.Species, m.Pencil)
	if err != nil {
		s.failErr(err)
		return
	}
	s.send(proto.SIdentify, res)
}

type gentleErr string

func (e gentleErr) Error() string { return string(e) }

func (s *Session) identify(mysteryID, guess string) (proto.IdentifyResult, error) {
	return s.identifyAs(mysteryID, guess, false)
}

// identifyAs judges an identification. [R2] On thin evidence (field.StrongEvidence)
// the guess is not judged at all: the result says what would help (outcome "thin"),
// and with pencil set the guess is pencilled in as "heard, unconfirmed" instead.
// Neither tells the player whether the guess was right.
func (s *Session) identifyAs(mysteryID, guess string, pencil bool) (proto.IdentifyResult, error) {
	m := s.mysteryByID(mysteryID)
	if m == nil {
		return proto.IdentifyResult{}, gentleErr("That bird is no longer an open mystery in your journal.")
	}
	gsp := s.spByID(guess)
	if gsp == nil {
		return proto.IdentifyResult{}, gentleErr("There is no such species in the field guide.")
	}
	res := proto.IdentifyResult{Mystery: m.ID, Guess: guess, Notes: []string{}}
	ctx := s.fieldCtx()
	ic := field.MysteryContext(ctx, m)
	if field.EvidenceCount(m.Evidence) < field.MinEvidence {
		res.Outcome = "insufficient"
		res.Feedback = "You need at least two pieces of evidence before you can name it. Keep watching and listening."
		s.narrate(narrator.Event{Kind: narrator.Identified, Outcome: res.Outcome, Subject: m.ID})
		return res, nil
	}
	if retryNeedsEvidence(len(m.Wrong)) && !s.newEvidenceSinceGuess(m) {
		// Design rule 1: guesses cannot simply be cycled to the answer. The first retry
		// after a wrong guess is free (a misclick on the obvious bird must not block
		// it); from the second wrong guess on, the next one needs something new to go
		// on. No other penalty. [P2]
		res.Outcome = "insufficient"
		res.Feedback = "Nothing new has turned up since your last guess. " + evidenceHint(m.Evidence)
		s.narrate(narrator.Event{Kind: narrator.Identified, Outcome: res.Outcome, Subject: m.ID})
		return res, nil
	}
	conf := field.ConfidenceFor(guess, m.Evidence, m.Wrong, ic, s.p.Stats, s.species)
	res.Confidence = conf
	// [R2] Thin is judged on the evidence, not on the guess: the leading candidate of
	// the table the player sees (a wrong guess on a clear look is still judged).
	top := 0
	if cands := field.Candidates(m.Evidence, m.Wrong, ic, s.p.Stats, s.species); len(cands) > 0 {
		top = cands[0].Confidence
	}
	if !field.StrongEvidence(m.Evidence, top, m.WellHeard, s.mysteryOnFile(m.ID)) {
		// [R2] A guess is not a species (lead decision b).
		advice := field.ThinAdvice(m.Evidence, m.WellHeard)
		if !pencil {
			res.Outcome = "thin"
			res.Feedback = advice
			return res, nil
		}
		res.Outcome = "pencilled"
		res.Feedback = advice
		if m.Pencil != guess {
			m.Pencil = guess
			s.changed()
		}
		res.XP = s.award("pencil", m.ID, field.PencilXP)
		return res, nil
	}
	if guess != m.Species {
		res.Outcome = "wrong"
		res.Feedback = field.MisfitNote(gsp, m.Evidence)
		if res.Feedback == "" {
			// Nothing in the notes contradicts the guess: say what that bird would
			// show that has not been noted yet, so the player knows what to look for.
			res.Feedback = field.UnnotedMarkNote(gsp, m.Evidence)
		}
		if res.Feedback == "" {
			res.Feedback = "On reflection the evidence does not quite point there. Keep looking."
		}
		key, _, _ := field.Misfit(gsp, m.Evidence)
		var added bool
		m.Wrong, added = addUnique(m.Wrong, guess)
		if added {
			s.changed()
		}
		s.markGuess(m)
		if retryNeedsEvidence(len(m.Wrong)) {
			// Say what unlocks the next try.
			res.Notes = append(res.Notes, wrongRetryNote(m.Evidence))
		}
		s.narrate(narrator.Event{Kind: narrator.Identified, Outcome: res.Outcome, Mismatch: key, Subject: m.ID})
		return res, nil
	}
	res = s.nameMystery(m, gsp, conf, res)
	return res, nil
}

// nameMystery turns a mystery into a species entry: the right guess on strong
// evidence, from the identification screen or a pencilled guess confirmed later.
func (s *Session) nameMystery(m *proto.Mystery, sp *core.Species, conf int, res proto.IdentifyResult) proto.IdentifyResult {
	// Certain needs the confidence AND one colour or marking key: a silhouette and a
	// habit name a family, not a species. [P2]
	probable := conf < field.CertainConfidence || !field.CertainEvidence(m.Evidence)
	res.Outcome = "certain"
	if probable {
		res.Outcome = "probable"
	}
	e := s.promote(m, sp, conf, probable)
	res.Species = sp.ID
	res.First = true
	res.XP = s.award(progress.SrcIdentify, sp.ID, progress.IdentifyXP(sp.FirstIDXP(), probable))
	s.deedRep(content.FactionResearch, "identify", sp.ID, repIdentify, "a new species on the record")
	// [R2] The result card already says "probable" and how to confirm it: no second
	// note saying the same thing.
	at := content.Place(core.RegionID(m.Region), s.world.HabitatAt(m.Pos.X, m.Pos.Z), s.clock.Env().Phase())
	s.questEvent(content.Identified(sp.ID, e.Method, sp.Rarity, at))
	for _, l := range content.LoreFor("identify:" + sp.ID) {
		if added := s.addLore(l); added {
			res.Notes = append(res.Notes, "New Natural History entry")
		}
	}
	ref := s.mysteryBird[m.ID]
	for _, rd := range field.RareFromIdentification(sp, ref.id, ref.flags, core.RegionID(m.Region)) {
		s.logRare(rd, sp.ID, m.Pos)
	}
	s.narrate(narrator.Event{Kind: narrator.Identified, Outcome: res.Outcome, Known: sp, Subject: m.ID})
	return res
}

// retryNeedsEvidence reports whether, with this many species ruled out on a
// mystery, the next guess needs new evidence first: the first retry is always free.
func retryNeedsEvidence(wrongGuesses int) bool { return wrongGuesses >= 2 }

// wrongRetryNote tells the player what unlocks the next guess after a second wrong
// one: one new detail, with the easiest way to get it.
func wrongRetryNote(ev map[string]string) string {
	if ev["pitch"] == "" || ev["pattern"] == "" {
		return "Before the next guess, note one new detail: hold F to hear it, then try again."
	}
	return "Before the next guess, note one new detail. " + evidenceHint(ev)
}

// promote turns a mystery into a species entry.
func (s *Session) promote(m *proto.Mystery, sp *core.Species, conf int, probable bool) *proto.SpeciesEntry {
	e := &proto.SpeciesEntry{
		ID: sp.ID, Level: proto.LevelIdentified, Probable: probable, Confidence: conf,
		Method:   field.IDMethod(m.Evidence),
		Evidence: map[string]string{},
		FirstDay: m.FirstDay, FirstRegion: m.Region, FirstPlace: s.nearestPlace(m.Pos),
		Seen: m.Seen, Heard: m.Heard,
		Behaviors: []string{}, Habitats: []string{}, Regions: []int{},
	}
	for k, v := range m.Evidence {
		e.Evidence[k] = v
	}
	if b := m.Evidence["behavior"]; b != "" {
		e.Behaviors = append(e.Behaviors, b)
	}
	if h := m.Evidence["habitat"]; h != "" {
		e.Habitats = append(e.Habitats, h)
	}
	if m.Region >= 0 && m.Region < int(core.RegionCount) {
		e.Regions = append(e.Regions, m.Region)
	}
	// Re-label everything the player documented about the mystery.
	bestPhoto, bestRec := -1, -1
	for _, ph := range s.p.Journal.Photos {
		for j := range ph.Subjects {
			if ph.Subjects[j].Mystery == m.ID {
				ph.Subjects[j].Species = sp.ID
				ph.Subjects[j].Mystery = ""
				if j == 0 {
					e.PhotoCount++
					if ph.Stars > bestPhoto {
						bestPhoto, e.BestPhoto = ph.Stars, ph.ID
					}
				}
			}
		}
		if len(ph.Subjects) > 0 && ph.Subjects[0].Species == sp.ID && sp.Rarity >= core.Rare {
			ph.Tags, _ = addUnique(ph.Tags, "rare")
		}
	}
	for _, r := range s.p.Journal.Recordings {
		if r.Mystery == m.ID {
			r.Species, r.Mystery = sp.ID, ""
			e.RecCount++
			if r.Stars > bestRec {
				bestRec, e.BestRec = r.Stars, r.ID
			}
		}
	}
	for _, o := range s.p.Journal.Observations {
		if o.Mystery == m.ID {
			o.Species, o.Mystery = sp.ID, ""
		}
	}
	for _, rd := range s.p.Journal.Rare {
		if rd.Kind == field.RareKindPlumage && rd.Species == "" && rd.ID != "" {
			if ref, ok := s.mysteryBird[m.ID]; ok && rd.ID == field.RareKindPlumage+":"+strconv.FormatUint(uint64(ref.id), 10) {
				rd.Species = sp.ID
			}
		}
	}
	s.clearGuess(m.ID)
	// Remove the mystery.
	out := s.p.Journal.Mysteries[:0]
	for _, x := range s.p.Journal.Mysteries {
		if x != m {
			out = append(out, x)
		}
	}
	s.p.Journal.Mysteries = out
	s.p.Journal.Species[sp.ID] = e
	s.raiseDocumented(e)
	// The species entry now holds the evidence; let the observation state forget it.
	s.watch.Forget(sp.Index)
	if bestPhoto >= 2 || bestRec >= 2 {
		// A good photo or recording already exists: confirm at once.
		s.confirm(e, sp)
	}
	s.changed()
	return e
}

// maybeConfirm confirms a probable identification once the evidence reaches the
// certain line or a ≥ 2-star photo / recording exists.
func (s *Session) maybeConfirm(e *proto.SpeciesEntry, sp *core.Species, stars int) {
	if e == nil || !e.Probable || sp == nil {
		return
	}
	if stars >= 2 {
		s.confirm(e, sp)
		return
	}
	ctx := s.fieldCtx()
	ic := field.IDContext{Region: core.RegionNone, Season: ctx.Env.Season, Unlocked: s.p.Regions, Include: []string{sp.ID}}
	if c := field.ConfidenceFor(sp.ID, e.Evidence, nil, ic, s.p.Stats, s.species); c >= field.CertainConfidence && field.CertainEvidence(e.Evidence) {
		e.Confidence = c
		s.confirm(e, sp)
	}
}

func (s *Session) confirm(e *proto.SpeciesEntry, sp *core.Species) {
	if !e.Probable {
		return
	}
	e.Probable = false
	if e.Confidence < field.CertainConfidence {
		e.Confidence = field.CertainConfidence
	}
	xp := s.award(progress.SrcIdentify, sp.ID, sp.FirstIDXP())
	s.toast("journal", "Identification confirmed", sp.Name+" is now a certain identification.", xp, "check")
	s.changed()
}

// ---------------------------------------------------------------------------
// Rewards, XP, quests, ranks

// award pays XP through the anti-grind log and returns the XP granted.
func (s *Session) award(source, key string, base int) int {
	xp := progress.AwardXP(s.p, source, key, base)
	if xp > 0 {
		s.changed()
	}
	return xp
}

func (s *Session) addLore(id string) bool {
	if id == "" {
		return false
	}
	var added bool
	s.p.Journal.Lore, added = addUnique(s.p.Journal.Lore, id)
	if added {
		s.changed()
	}
	return added
}

// logRare records a rare discovery once, with XP and quest progress.
func (s *Session) logRare(rd proto.RareDiscovery, trueSpecies string, pos core.Vec3) {
	if field.HasRare(s.p.Journal.Rare, rd.ID) {
		return
	}
	rd.Day = s.clock.Env().Day
	d := rd
	s.p.Journal.Rare = append(s.p.Journal.Rare, &d)
	xp := s.award(progress.SrcRare, rd.ID, progress.XPRare)
	s.toast("discovery", rd.Title, rd.Text, xp, "rare")
	s.questEvent(content.RareFound(rd.Kind, trueSpecies, s.at(pos)))
	s.narrate(narrator.Event{Kind: narrator.RareFind, RareKind: rd.Kind, Known: s.knownSp(s.spByID(rd.Species))})
	s.changed()
}

// questEvent advances quests and reports progress.
func (s *Session) questEvent(ev content.Event) {
	prog := s.tracker.OnEvent(s.p, ev)
	s.reportProgress(prog)
}

func (s *Session) reportProgress(prog []content.Progress) {
	for _, pr := range prog {
		s.changed()
		q, _ := content.QuestByID(pr.Quest)
		if pr.Complete {
			s.toast("quest", q.Name, "Ready to hand in.", 0, "quest")
		} else if pr.Done {
			s.toast("quest", q.Name, pr.Text+" - done", 0, "quest")
		} else if pr.Need > 1 {
			s.toast("quest", q.Name, fmt.Sprintf("%s (%d/%d)", pr.Text, pr.Count, pr.Need), 0, "quest")
		}
	}
}

// afterChange runs the checks that follow any profile change: rank-ups (with their
// bonus skill points and region permits), level-ups and the quest list.
func (s *Session) afterChange() {
	if s.p == nil {
		return
	}
	if s.p.Level > s.lastLevel {
		for l := s.lastLevel + 1; l <= s.p.Level; l++ {
			s.toast("level", "Level "+strconv.Itoa(l), "A skill point to spend (K).", 0, "level")
		}
		s.lastLevel = s.p.Level
		s.changed()
	}
	before := s.p.Rank
	if rank, ok := progress.CheckRank(s.p, progress.FactsFromProfile(s.p)); ok {
		for r := before + 1; r <= rank; r++ {
			s.send(proto.SRankUp, proto.RankUpMsg{Rank: r})
			s.narrate(narrator.Event{Kind: narrator.RankReached, Rank: r, RankName: progress.RankTitle(r)})
		}
		for _, id := range content.UnlockedRegions(rank) {
			progress.UnlockRegionID(s.p, core.RegionID(id))
		}
		progress.Recompute(s.p)
		s.changed()
	}
	s.storyItems()
	s.reviewMysteries() // [R2] titles, pencilled guesses, fading
	if added := s.tracker.Sync(s.p); len(added) > 0 {
		s.changed()
	}
	s.reportProgress(s.tracker.Reconcile(s.p))
	s.syncLoreRecipes()
	s.settleLedger()
}

// giveItems adds items to the player (backpack, overflowing into storage), equips
// new equipment into empty slots, and announces unique finds.
func (s *Session) giveItems(items []string, announce bool) []string {
	var got []string
	for _, id := range items {
		def, ok := progress.Item(id)
		if !ok {
			continue
		}
		stored, err := progress.AddItem(s.p, id, 1)
		if err != nil {
			continue
		}
		got = append(got, id)
		if def.Kind == progress.KindEquipment && s.p.Equipped[def.Slot] == "" {
			_ = progress.Equip(s.p, id, true)
			stored = 0
		}
		if announce {
			switch {
			case unique(def):
				s.send(proto.SRareItem, proto.RareItemMsg{Item: id, Stored: stored > 0}) // [P5 hook] the card says it went to storage
			case stored > 0:
				// Say where it went: a full pack sends it home, and a quest item the
				// player expects to carry must not vanish silently.
				s.toast("item", def.Name, "Your pack is full, so it went to the cabin storage.", 0, def.Icon)
			default:
				s.toast("item", def.Name, "Added to your pack.", 0, def.Icon)
			}
		}
		s.changed()
	}
	return got
}

func unique(def proto.ItemDef) bool {
	return def.Tier >= 4 || def.Rarity >= proto.RarityEpic
}

func regionFlag(r core.RegionID) string { return "region:" + r.Key() }

func lower(s string) string { return strings.ToLower(s) }
