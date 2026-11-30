package field

import (
	"math"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// Clue board tuning (contract §3.3.1: "at most ClueSlots clues are live at once,
// strongest win").
const (
	// A live clue loses up to this fraction of its strength over its TTL when
	// competing for a slot, so a fading voice gives way to a fresh one.
	clueAgeFade = 0.6
	// A newcomer must beat the weakest live clue by this margin: no slot flicker
	// between two voices of the same loudness.
	clueEvictMargin = 0.05
	// Hearing the same singer again from the same spot refines the bearing
	// ("listen again", spec §4.1) down to this fraction of a single estimate's
	// spread. A bird that has moved more than clueSamePlace metres starts afresh.
	clueRefineFloor = 0.45
	clueSamePlace   = 5
	// Hearing the same unmoved singer again sharpens the clue (Heard.sharpen) by
	// 1/sqrt(1 + clueRepeatW·repeats + clueFixW·fixes): a repeat from the same spot
	// helps a little, a hearing from a new spot at least clueNewSpot metres from the
	// last one ("triangulation") helps a lot, down to clueFixFloor.
	clueRepeatW  = 0.5
	clueFixW     = 2.0
	clueNewSpot  = 3
	clueFixFloor = 0.35
	clueMaxCount = 8 // repeats and fixes stop counting here

	// FamiliarFocusSeconds: a familiar voice (a species the player has named, see
	// proto.Clue.Familiar) is named on the card after about this much focused
	// listening to that species; each focused hearing counts its bout, at least
	// familiarBoutMin and at most familiarBoutMax seconds. [P2]
	FamiliarFocusSeconds = 5
	familiarBoutMin      = 1.5
	familiarBoutMax      = 6

	// EncounterGap (real seconds): a voice heard again within this of its last call
	// is the same encounter. The journal counts encounters, not calls ("heard 3×",
	// not "heard 80×"). [R2]
	EncounterGap = 90
)

// ClueBoard holds the audio clues the player is currently attending to. The player
// can separate only Stats.ClueSlots sound sources at once (Deep Listening raises
// it); the strongest voices win a slot. The zero value is ready to use.
//
// The board is session state: one per player, discarded on a new game.
type ClueBoard struct {
	live []liveClue
	// voices: seconds of focused listening per familiar species this session; at
	// FamiliarFocusSeconds the voice is recognised (Clue.Known) from then on.
	voices map[string]float32
	// heardAt: board time each voice (species id) was last heard, for Encounter. [R2]
	heardAt map[string]float32
	clock   float32
}

// Encounter records a hearing of the voice key (a species id) and reports whether it
// begins a new encounter: the voice was not heard within EncounterGap seconds. [R2]
func (b *ClueBoard) Encounter(key string) bool {
	if b.heardAt == nil {
		b.heardAt = map[string]float32{}
	}
	last, ok := b.heardAt[key]
	b.heardAt[key] = b.clock
	return !ok || b.clock-last > EncounterGap
}

// recognise names a familiar voice on its clue once the player has listened to that
// species long enough with F.
func (b *ClueBoard) recognise(h *Heard) {
	if h.voiceOf == "" || h.Clue.Known != "" {
		return
	}
	if b.voices == nil {
		b.voices = map[string]float32{}
	}
	t := b.voices[h.voiceOf]
	if h.focus && t < FamiliarFocusSeconds {
		t += clamp(h.Clue.TTL-clueTTLPad, familiarBoutMin, familiarBoutMax)
		b.voices[h.voiceOf] = t
	}
	if t >= FamiliarFocusSeconds {
		h.Clue.Known = h.voiceOf
	}
}

// VoiceKnown reports whether focused listening has already put a name to this
// familiar species' voice this session.
func (b *ClueBoard) VoiceKnown(speciesID string) bool {
	return b.voices[speciesID] >= FamiliarFocusSeconds
}

type liveClue struct {
	clue   proto.Clue
	age    float32   // seconds since the last update
	pos    core.Vec3 // true source position at the last update
	sigma  float32   // single-estimate bearing sigma at the last update
	weight float32   // accumulated precision (1/sigma²) of the bearing estimate
	dir16  bool

	ear     core.Vec3 // where the listener stood at the last update
	repeats int       // hearings of this unmoved source after the first, from the same spot
	fixes   int       // hearings from a new spot (>= clueNewSpot from the previous one)
}

func (l *liveClue) effective() float32 {
	if l.clue.TTL <= 0 {
		return 0
	}
	return l.clue.Strength * (1 - clueAgeFade*clamp01(l.age/l.clue.TTL))
}

// Offer presents a heard call to the board and returns the clue messages to send to
// the client, in order: at most one evicted clue (a copy with TTL 0 and Strength 0,
// telling the client to fade it now) followed by the accepted clue. A voice that
// cannot win a slot returns nothing: the call is still audible in the world, the
// player just cannot pick it apart from the others.
//
// slots is Stats.ClueSlots (floored; at least one slot always exists).
func (b *ClueBoard) Offer(h Heard, slots float32) []proto.Clue {
	b.recognise(&h)
	n := int(slots)
	if n < 1 {
		n = 1
	}
	var out []proto.Clue

	// Slots lost since the last call (gear unequipped): drop the weakest.
	for len(b.live) > n {
		out = append(out, b.evict(b.weakest()))
	}

	fresh := liveClue{clue: h.Clue, pos: h.Pos, sigma: h.sigma, dir16: h.dir16, ear: h.ear}
	if h.sigma > 0 {
		fresh.weight = 1 / (h.sigma * h.sigma)
	}

	if i := b.index(h.Clue.ID); i >= 0 {
		old := &b.live[i]
		if old.pos.Dist(h.Pos) <= clueSamePlace && old.weight > 0 && fresh.weight > 0 {
			if h.ear != (core.Vec3{}) {
				// A full hearing: sharpen it by how often and from where it was heard.
				fresh.repeats, fresh.fixes = old.repeats, old.fixes
				if old.ear.DistXZ(h.ear) >= clueNewSpot {
					fresh.fixes = min(fresh.fixes+1, clueMaxCount)
				} else {
					fresh.repeats = min(fresh.repeats+1, clueMaxCount)
				}
				f := 1 / sqrt32(1+clueRepeatW*float32(fresh.repeats)+clueFixW*float32(fresh.fixes))
				floor := float32(clueRefineFloor)
				if fresh.fixes > 0 {
					floor = clueFixFloor
				}
				hh := h
				hh.sharpen(maxf(f, floor))
				fresh.clue = hh.Clue
			} else {
				refine(&fresh, old)
			}
		}
		b.live[i] = fresh
		return append(out, fresh.clue)
	}
	if len(b.live) >= n {
		w := b.weakest()
		if h.Clue.Strength <= b.live[w].effective()+clueEvictMargin {
			return out
		}
		out = append(out, b.evict(w))
	}
	b.live = append(b.live, fresh)
	return append(out, fresh.clue)
}

// refine merges a new bearing estimate with the previous one for the same,
// unmoved source: a precision-weighted circular mean with a tighter spread.
func refine(fresh, old *liveClue) {
	sx := fresh.weight*sin32(fresh.clue.Bearing) + old.weight*sin32(old.clue.Bearing)
	cx := fresh.weight*cos32(fresh.clue.Bearing) + old.weight*cos32(old.clue.Bearing)
	if absf(sx) < 1e-6 && absf(cx) < 1e-6 {
		return // exactly opposed estimates: keep the fresh one
	}
	fresh.weight += old.weight
	sigma := maxf(1/sqrt32(fresh.weight), clueRefineFloor*fresh.sigma)
	fresh.weight = 1 / (sigma * sigma)
	fresh.clue.Bearing = wrapTwoPi(float32(math.Atan2(float64(sx), float64(cx))))
	fresh.clue.Spread = sigma * spreadSigmas
	fresh.clue.Dir = directionWord(fresh.clue.Bearing, fresh.dir16)
}

// Advance ages the board by dt seconds and forgets clues past their TTL (the client
// fades those on its own; nothing needs to be sent).
func (b *ClueBoard) Advance(dt float32) {
	if dt > 0 {
		b.clock += dt
	}
	kept := b.live[:0]
	for _, l := range b.live {
		l.age += dt
		if l.age < l.clue.TTL {
			kept = append(kept, l)
		}
	}
	b.live = kept
}

// Live returns the clues currently holding a slot, strongest first.
func (b *ClueBoard) Live() []proto.Clue {
	out := make([]proto.Clue, 0, len(b.live))
	for _, l := range b.live {
		out = append(out, l.clue)
	}
	// Insertion sort: there are only ever a handful.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Strength > out[j-1].Strength; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// Len is the number of live clues.
func (b *ClueBoard) Len() int { return len(b.live) }

// SetMystery stamps a mystery id on the live clue of a sound source (used when a
// mystery is created after the clue was accepted). It reports whether the source
// holds a slot.
func (b *ClueBoard) SetMystery(source uint32, mysteryID string) bool {
	if i := b.index(source); i >= 0 {
		b.live[i].clue.Mystery = mysteryID
		return true
	}
	return false
}

// Reset forgets every clue (and the voices recognised by listening this session).
func (b *ClueBoard) Reset() { b.live = b.live[:0]; b.voices = nil; b.heardAt = nil }

func (b *ClueBoard) index(id uint32) int {
	for i := range b.live {
		if b.live[i].clue.ID == id {
			return i
		}
	}
	return -1
}

func (b *ClueBoard) weakest() int {
	w := 0
	for i := range b.live {
		if b.live[i].effective() < b.live[w].effective() {
			w = i
		}
	}
	return w
}

// evict removes a live clue and returns the "fade now" message for it.
func (b *ClueBoard) evict(i int) proto.Clue {
	gone := b.live[i].clue
	b.live = append(b.live[:i], b.live[i+1:]...)
	gone.TTL, gone.Strength, gone.New = 0, 0, false
	return gone
}

func sin32(x float32) float32 { return float32(math.Sin(float64(x))) }
func cos32(x float32) float32 { return float32(math.Cos(float64(x))) }
