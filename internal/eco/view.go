package eco

import (
	"math"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// Seeing is the payoff (Phase 3, round 8, lead decision b). A bird that someone is
// quietly waiting for close by works its way into view: whenever it chooses its next
// perch, hop, song post or foraging spot, the places the watcher can see it from
// (terrain, crowns and trunks all counted, the same sight test the clarity model
// uses) and the open ones are strongly preferred, within the species' own habits -
// a wren still keeps to its bushes, but sings from the top of one in plain view.
// The longer the wait, the more certain it is. It never works the other way round:
// an undisturbed bird does not pick a perch for being hidden from the player; only a
// frightened one (fear.go, followflight.go) does that.

const (
	watchR    = 35 // m: a bird this close to a quiet observer is being waited for
	watchFrom = 4  // s of quiet waiting before it starts to tell
	watchFull = 30 // s of quiet waiting after which nearly every move lands in view
	watchMax  = 120

	viewR      = 12  // m: how far from its intended spot a watched bird looks for one in view
	viewNear   = 9   // m: a gleaner or a resting bird moving within its crown / patch
	viewShort  = 8   // candidates that get the (costlier) line-of-sight test
	inViewAt   = 0.6 // sight at or above this counts as "in clear view"
	viewTries  = 4   // samples for a small step (a hop in the crown, a step on the ground)
	viewBodyY  = 0.1 // the sight test aims at the bird's body, not its feet (m)
	viewTrunkY = 0.08
)

// viewOff turns the drawing into view off (tests measure the difference).
var viewOff bool

// trunkSight is implemented by a terrain that can tell how much of a target the tree
// trunks in a sight line hide (world.World.TrunkOcclusion); optional, so test
// terrains without trees need nothing.
type trunkSight interface {
	TrunkOcclusion(from, to core.Vec3) float32
}

// watchTick keeps bird.watch: the seconds a calm observer (still, sitting, or
// creeping) has been waiting within watchR. Walking about starts it again.
func (s *Sim) watchTick(b *bird, dt float32) {
	if s.multi {
		s.watchTickMulti(b, dt) // the observer who has waited longest (shared.go)
		return
	}
	if !s.obs.Present {
		b.watch = 0
		return
	}
	switch {
	case s.oCalm && b.fear < fearAlert && distXZ2(b.pos, s.obs.Pos) <= watchR*watchR:
		b.watch = min32(b.watch+dt, watchMax)
		b.watchBy = s.obs.ID
	case s.oMove > moveCrouch:
		b.watch = 0
	default:
		b.watch = max32(0, b.watch-2*dt)
	}
}

// watched (0..1) is how strongly the bird's next move is drawn into view. A bird
// that is frightened, flushed, leaving or busy elsewhere is not drawn at all. With
// several observers a watched bird puts its watcher in focus: the sight tests that
// follow are from their eye (shared.go).
func (s *Sim) watched(b *bird) float32 {
	if viewOff || b.watch <= watchFrom || s.silent || !s.obs.Present || b.fled || b.fear >= fearWary || b.circ != 0 {
		return 0
	}
	switch b.mode {
	case mAway, mLeave, mPass, mHide, mAlert, mRoost, mNest:
		return 0
	}
	if s.multi {
		k := s.viewOf(b.watchBy)
		if k < 0 {
			return 0 // the one it was showing itself to has gone
		}
		s.focus(k)
	}
	return smooth(watchFrom, watchFull, b.watch)
}

// sightAt (0..1) is how much of a bird at pc a watcher's eye sees: terrain, the
// crowns and shrubs along the line, the trunks, and the perch's own cover (a bold
// bird sits at the edge of a bush, a skulker deep inside it), as the clarity model
// counts them (internal/field sightline).
func (s *Sim) sightAt(p *profile, pc core.Perch) float32 {
	eye := s.obs.Pos
	occ := clamp(s.t.Occlusion(eye, core.V(pc.Pos.X, pc.Pos.Y+viewBodyY, pc.Pos.Z)), 0, 1)
	if occ < 0.95 {
		if tt, ok := s.t.(trunkSight); ok {
			occ = max32(occ, clamp(tt.TrunkOcclusion(eye, core.V(pc.Pos.X, pc.Pos.Y+viewTrunkY, pc.Pos.Z)), 0, 1))
		}
	}
	hide := clamp(pc.Cover, 0, 1) * (0.3 + 0.62*p.skulk)
	return (1 - occ) * (1 - 0.9*hide)
}

// viewUse tells which of the bird's habits a move serves, so a replacement is only
// chosen among places it would use for the same thing.
type viewUse uint8

const (
	useRest   viewUse = iota // resting, preening, social, song: a perch to sit on
	useSong                  // a song post
	useGlean                 // working through foliage
	useGround                // foraging on the ground
	useNone                  // anything else: not redirected
)

func useOf(th then) viewUse {
	switch th {
	case thenPerch, thenPreen, thenSocial:
		return useRest
	case thenSong:
		return useSong
	case thenGlean:
		return useGlean
	case thenForage:
		return useGround
	}
	return useNone
}

// intoView may replace the destination of an everyday move (to, memory index dest)
// with a place close to it that the waiting observer can see. It reports the
// (possibly unchanged) destination.
func (s *Sim) intoView(b *bird, p *profile, to core.Perch, dest int8, act core.BirdAct, th then) (core.Perch, int8) {
	u := useOf(th)
	if u == useNone || act != core.ActFlying || b.lure != 0 || b.mixed != 0 || dest == memRoost {
		return to, dest
	}
	w := s.watched(b)
	if w <= 0 || distXZ2(to.Pos, s.obs.Pos) > (watchR+viewR)*(watchR+viewR) || !s.chance(w) {
		return to, dest
	}
	if dest != memSong && (u == useSong || u == useRest && p.skulk >= 0.5) {
		to = s.topFor(p, to) // song from the top of the bush (the song post is topped already)
	}
	cur := s.sightAt(p, to)
	if cur >= inViewAt {
		return to, dest
	}
	if pc, v, ok := s.viewPerch(b, p, to.Pos, u, viewR, s.viewReach(b, p, act, th)); ok && v > cur {
		return pc, noPerch
	}
	return to, dest
}

// viewPerch finds a place within r of centre that suits the bird for use u and that
// the observer can see, and (reach > 0) within reach of where the bird is now. v is
// its sight.
func (s *Sim) viewPerch(b *bird, p *profile, centre core.Vec3, u viewUse, r, reach float32) (core.Perch, float32, bool) {
	reach2 := reach * reach
	type cand struct {
		pc core.Perch
		w  float32
	}
	var short [viewShort]cand
	n := 0
	push := func(pc core.Perch, w float32) {
		if n < viewShort {
			short[n] = cand{pc, w}
			n++
			return
		}
		worst := 0
		for i := 1; i < n; i++ {
			if short[i].w < short[worst].w {
				worst = i
			}
		}
		if w > short[worst].w {
			short[worst] = cand{pc, w}
		}
	}
	r2 := r * r
	far2 := float32(watchR * watchR)
	comfort2 := s.comfort2(b)
	if u == useGround {
		// Open ground around the spot it meant to work: a few samples.
		for i := 0; i < 2*viewShort; i++ {
			a := s.rnd(0, 2*math.Pi)
			d := s.rnd(0, min32(r, 8))
			pc, ok := s.groundAt(p, centre.X+d*sin32(a), centre.Z-d*cos32(a), p.waterBird)
			if !ok || !s.groundFeeder(p, pc.Kind) || reach > 0 && distXZ2(pc.Pos, b.pos) > reach2 {
				continue
			}
			if s.crowded(b, pc.Pos, comfort2) {
				continue
			}
			push(pc, s.rnd(0.8, 1.2))
		}
	} else if c := b.cell; c != nil {
		for i := range c.perches {
			pc := c.perches[i]
			if distXZ2(pc.Pos, centre) > r2 || distXZ2(pc.Pos, s.obs.Pos) > far2 || reach > 0 && distXZ2(pc.Pos, b.pos) > reach2 {
				continue
			}
			if s.crowded(b, pc.Pos, comfort2) {
				continue
			}
			h := c.perchH[i]
			var fit float32
			switch u {
			case useGlean:
				switch pc.Kind {
				case core.PerchCanopy, core.PerchBranch, core.PerchShrub, core.PerchReed:
					fit = p.perchPref[pc.Kind] * p.heightFit(h)
				}
				if p.feedSpot[pc.Kind] {
					fit = max32(fit, 0.5*p.heightFit(h))
				}
			default:
				fit = p.showFit(pc.Kind, h)
			}
			if fit < suitFit {
				continue
			}
			if u == useSong || p.skulk >= 0.5 && (pc.Kind == core.PerchShrub || pc.Kind == core.PerchReed) && u != useGlean {
				pc = s.topFor(p, pc)
			}
			k := float32(expoGen)
			if u == useSong {
				k = expoSong
			}
			// Cheap part of the score: habit, openness, and staying near what it meant to do.
			w := fit * p.expo(pc.Cover, k) / (1 + distXZ2(pc.Pos, centre)/36) * s.rnd(0.85, 1.15)
			push(pc, w)
		}
	}
	best, bestS, bestV := -1, float32(0), float32(0)
	for i := 0; i < n; i++ {
		v := s.sightAt(p, short[i].pc)
		if v < inViewAt*0.75 {
			continue
		}
		if sc := short[i].w * v * v * v; sc > bestS {
			best, bestS, bestV = i, sc, v
		}
	}
	if best < 0 {
		return core.Perch{}, 0, false
	}
	return short[best].pc, bestV, true
}

// viewStep picks the better of a few small steps (a hop within the crown, a step on
// the ground) for a watched bird: the one the observer sees best. try returns
// candidate i of n; ok false skips it.
func (s *Sim) viewStep(b *bird, p *profile, try func() (core.Perch, bool)) (core.Perch, bool) {
	w := s.watched(b)
	if w <= 0 || !s.chance(w) {
		return try()
	}
	var best core.Perch
	bestV, found := float32(-1), false
	for i := 0; i < viewTries; i++ {
		pc, ok := try()
		if !ok {
			continue
		}
		v := s.sightAt(p, pc)
		if v > bestV {
			best, bestV, found = pc, v, true
		}
		if v >= inViewAt {
			break
		}
	}
	return best, found
}

// inView reports whether the bird, where it is now, is in clear view of the observer.
func (s *Sim) inView(b *bird, p *profile) bool {
	return s.sightAt(p, core.Perch{Pos: b.pos, Kind: b.destKind, Cover: b.cover}) >= inViewAt
}

// peekTick: a bird that has been waited for a good while and sits, sings or feeds
// where the watcher cannot see it does not stay there for the rest of its bout: every
// few seconds it may move to a place close by, for the same thing, that is in view -
// a wren to the top or the edge of its bush, a tit to the near side of the crown.
func (s *Sim) peekTick(b *bird, p *profile, dt float32) {
	if b.moving || b.airborne() || b.lure != 0 || b.mixed != 0 {
		return
	}
	if b.peek -= dt; b.peek > 0 {
		return
	}
	b.peek = s.rnd(showMin, showMax)
	w := s.watched(b)
	if w < showFrom || !s.chance(w) {
		return
	}
	var th then
	switch b.mode {
	case mIdle:
		th = thenPerch
		if b.cur == memSong || b.flags&core.FlagSinging != 0 {
			th = thenSong
		}
	case mGlean:
		th = thenGlean
	case mGround:
		th = thenForage
	default:
		return
	}
	if s.inView(b, p) {
		return
	}
	r := float32(viewNear)
	if p.skulk >= 0.5 {
		r = 6 // a skulker shows itself at its own bush, not across the clearing
	}
	pc, _, ok := s.viewPerch(b, p, b.pos, useOf(th), r, s.viewReach(b, p, core.ActFlying, th))
	if !ok {
		return
	}
	s.fly(b, p, pc, noPerch, core.ActFlying, 1, th)
}

const (
	showFrom = 0.5 // how strongly it must be waited for before it comes out to be seen
	showMin  = 4   // s between its looks for a place in view
	showMax  = 9
)

// viewReach keeps a move into view within what a bird lingering for a calm observer
// may do (linger.go): a hop of under lingerHop metres while it is holding still, at
// most lingerMax once it may move again. 0 means no limit.
func (s *Sim) viewReach(b *bird, p *profile, act core.BirdAct, th then) float32 {
	if !s.lingerApplies(b, p, act, th) {
		return 0
	}
	if b.since < lingerHold(b) {
		return lingerHop - 0.3
	}
	return lingerMax - 1
}

// circuitShowHold: seconds a circuit resident (the tutorial's singer) that is waited for
// stays on a post the watcher cannot see before it moves to one they can.
const circuitShowHold = 6

// circuitViewPost is the post of a circuit resident's round to go to so that a person
// waiting for it sees it, or -1: when it is not waited for, already in view, or no
// other post is in view (and clear of the observer's flush distance).
func (s *Sim) circuitViewPost(b *bird, c *circuit) int {
	if !s.obs.Present || b.watch < watchFull/2 || len(c.def.Posts) < 2 || c.release {
		return -1
	}
	if s.multi {
		k := s.viewOf(b.watchBy)
		if k < 0 {
			return -1
		}
		s.focus(k) // the posts in view of whoever is waiting for it
	}
	p := &s.prof[b.sp]
	if s.sightAt(p, c.def.Posts[c.post]) >= inViewAt {
		return -1
	}
	fd := s.circuitFlush(c)
	best, bestV := -1, float32(inViewAt)
	for i, pc := range c.def.Posts {
		if i == c.post || distXZ2(pc.Pos, s.obs.Pos) < sq(1.3*fd) {
			continue
		}
		if v := s.sightAt(p, pc); v >= bestV {
			best, bestV = i, v
		}
	}
	return best
}
