package eco

import (
	"math"
	"sort"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// Lures: seed mix scattered by the player, the cabin garden feeder. Seed-eating and
// ground-feeding birds within the lure's radius come and feed at it, a few at a
// time, each for a short visit (ActFeeding).

const (
	lureVisitors   = 4   // birds feeding at one lure at once
	lureDefaultTTL = 600 // seconds, when the caller gives none
	lureDefaultR   = 30  // metres, when the caller gives none
)

// Scattered seed (Phase 3, round 8: Finn's "A Perfect Moment" must be doable). Seed
// on the ground is an event: the seed-eaters foraging within the lure's radius (the
// game uses 80 m; birds forage over 60-100 m) notice it, but only come down while
// the person who scattered it keeps back and quiet. The first visitor arrives about
// half a minute to a minute and a half after the player has backed off seedKeepBack
// metres and keeps still (sitting or crouching makes it quicker); more follow, each
// feeds on the ground in the open for a good while, and they leave when the seed is
// eaten or someone walks in on them.
const (
	seedKeepBack  = 6   // m: closer than this the birds wait. [INT] The texts ask for about 8 m; a player who stops a step or two short still gets birds (round 8: a real back-off by key ended 7.1 m away)
	seedFirstMin  = 22  // calm seconds before the first visitor sets off
	seedFirstMax  = 50  //
	seedNextMin   = 10  // calm seconds between the next visitors
	seedNextMax   = 28  //
	seedFood      = 480 // bird-seconds of feeding in one handful
	seedVisitMin  = 25  // s a visitor feeds before it moves off
	seedVisitMax  = 50  //
	seedSitFaster = 1.4 // sitting or crouching: the birds settle this much quicker
)

type lure struct {
	id       uint32
	pos      core.Vec3
	radius   float32
	ttl      float32
	feeder   bool
	visitors int
	owner    uint32 // core.Lure.Owner: whose seed it is (shared worlds, shared.go)

	// Scattered seed only.
	food   float32 // bird-seconds of feeding left
	next   float32 // calm seconds before the next visitor is sent
	quiet  bool    // the observer is keeping back and quiet this tick
	called bool    // the first visitor has been sent: others may drop in at their bout ends
}

// AddLure places an attraction. Lures with a TTL <= 0 last ten minutes; a radius
// <= 0 means 30 m.
func (s *Sim) AddLure(l core.Lure) {
	if l.Pos.X != l.Pos.X || l.Pos.Z != l.Pos.Z {
		return
	}
	s.lureSeq++
	lr := lure{id: s.lureSeq, pos: l.Pos, radius: l.Radius, ttl: l.TTL, feeder: l.Kind == "feeder", owner: l.Owner}
	if !(lr.radius > 0) {
		lr.radius = lureDefaultR
	}
	if !(lr.ttl > 0) {
		lr.ttl = lureDefaultTTL
	}
	if !lr.feeder {
		lr.food = seedFood
		lr.next = s.rnd(seedFirstMin, seedFirstMax)
	}
	// Seed lies on the ground; a feeder may stand above it.
	if g := s.t.HeightAt(l.Pos.X, l.Pos.Z); !lr.feeder || lr.pos.Y < g {
		lr.pos.Y = max32(g, 0)
	}
	s.lures = append(s.lures, lr)
}

func (s *Sim) tickLures(dt float32) {
	if len(s.lures) == 0 {
		return
	}
	for i := range s.lures {
		l := &s.lures[i]
		l.ttl -= dt
		if !l.feeder {
			s.seedTick(l, dt)
		}
	}
	s.pruneLures()
}

// seedTick runs scattered seed: who comes, when, and when it is gone.
func (s *Sim) seedTick(l *lure, dt float32) {
	rate := float32(1) // nobody about: the birds come in their own time
	near := false
	if s.multi {
		// Several observers: the owner keeps back and so does everyone else (shared.go).
		rate, near = s.seedRateMulti(l)
	} else if s.obs.Present {
		d2 := distXZ2(s.obs.Pos, l.pos)
		near = d2 < seedKeepBack*seedKeepBack
		switch {
		case near && s.oMoving:
			rate = 0 // walking about on the seed: nothing comes down
		case near:
			rate = 0.25 // standing over it: only the boldest risk it
		case !s.oCalm:
			rate = 0.5 // walking about nearby
		case s.obs.Sitting || s.obs.Crouch || s.obs.Prone || s.obs.Move == "crouch":
			rate = seedSitFaster
		}
	}
	l.quiet = rate >= 1
	if s.multi && near || !s.multi && near && s.oMoving {
		s.scareLure(l) // walked in on them: the visitors leave
	}
	if l.visitors > 0 {
		l.food -= dt * float32(l.visitors)
		if l.food <= 0 {
			l.ttl = 0 // eaten up; the visitors finish and go (pruneLures)
			return
		}
	}
	if rate <= 0 || l.visitors >= lureVisitors || s.env.Light < seedLight {
		return
	}
	if l.next -= dt * rate; l.next > 0 {
		return
	}
	if s.callToSeed(l) {
		l.called = true
		l.next = s.rnd(seedNextMin, seedNextMax)
	} else {
		l.next = s.rnd(3, 8) // nobody free just now: look again shortly
	}
}

// seedLight: below this daylight nothing comes to seed (dusk, night).
const seedLight = 0.08

// seedGone: the visitors at a lure that has gone finish within a few seconds.
func (s *Sim) seedGone(id uint32) {
	for i := range s.birds {
		b := &s.birds[i]
		if b.alive && b.lure == id && b.mode == mLure && !b.moving {
			b.timer = min32(b.timer, s.rnd(1, 4))
		}
	}
}

// seedVisitors are birds that come to scattered seed although seed is not what the
// species data says they mostly eat: tits and the nuthatch take sunflower hearts
// and nuts from the ground as readily as from a feeder.
var seedVisitors = map[string]bool{"blue_tit": true, "eurasian_nuthatch": true, "coal_tit": true, "marsh_tit": true}

// seedShy are ground feeders that do not come to scattered seed: they hunt insects
// at the water's edge or on bare ground.
var seedShy = map[string]bool{"grey_wagtail": true, "northern_wheatear": true}

// scareLure ends every visit to l at once: the birds fly up and away.
func (s *Sim) scareLure(l *lure) {
	for i := range s.birds {
		b := &s.birds[i]
		if b.alive && b.lure == l.id && b.mode == mLure && !b.moving {
			b.timer = min32(b.timer, s.rnd(0.1, 0.6))
		}
	}
}

// callToSeed sends one seed-eater within the lure's radius to it: a nearer bird
// more likely than a far one. It reports whether one is on its way.
func (s *Sim) callToSeed(l *lure) bool {
	r2 := l.radius * l.radius
	best, bestK := int32(-1), float32(math.MaxFloat32)
	for i := range s.birds {
		b := &s.birds[i]
		if !s.seedFree(b) {
			continue
		}
		d2 := distXZ2(b.pos, l.pos)
		if d2 > r2 {
			continue
		}
		w := 1 / (1 + sqrt32(d2)/20)
		if k := expKey(uint64(s.rng.Uint32()), w); k < bestK {
			best, bestK = int32(i), k
		}
	}
	if best < 0 {
		return false
	}
	b := &s.birds[best]
	p := &s.prof[b.sp]
	// It drops what it was doing (a bout of feeding, a rest) and comes down.
	s.releaseLure(b)
	if !b.airborne() {
		b.mode = mIdle
	}
	b.flags &^= core.FlagHidden
	b.n, b.sub = 0, 0
	return s.sendToLure(b, p, l)
}

// seedFree: a seed-eater that is awake, calm and not busy with something that
// cannot wait (a nest, a flock it travels with, an escape).
func (s *Sim) seedFree(b *bird) bool {
	if !b.alive || b.circ != 0 || b.lure != 0 || b.mixed != 0 || b.moving || b.fled || b.fear >= fearWary {
		return false
	}
	p := &s.prof[b.sp]
	if !p.lureEater || p.asleep[s.birdPhase(b)] {
		return false
	}
	switch b.mode {
	case mIdle, mGround, mGlean, mClimb:
		return true
	}
	return false
}

// pruneLures drops eaten-up lures. Birds still at one finish their visit.
func (s *Sim) pruneLures() {
	n := 0
	for _, l := range s.lures {
		if l.ttl <= 0 && l.visitors > 0 && !l.feeder {
			s.seedGone(l.id) // eaten up (or gone stale): the last visitors move off
		}
		if l.ttl > 0 {
			s.lures[n] = l
			n++
		}
	}
	s.lures = s.lures[:n]
}

// tryLure sends a seed-eater to a lure in range with a free place. It reports
// whether the bird is on its way.
func (s *Sim) tryLure(b *bird, p *profile) bool {
	for i := range s.lures {
		l := &s.lures[i]
		if l.visitors >= lureVisitors || distXZ2(b.pos, l.pos) > l.radius*l.radius {
			continue
		}
		if !l.feeder && (!l.called || !l.quiet) {
			continue // seed: nobody drops in before the first visitor has, or with someone on top of it
		}
		if !s.chance(0.7) {
			return false
		}
		if s.sendToLure(b, p, l) {
			return true
		}
	}
	return false
}

// sendToLure flies b to a spot at lure l (on the feeder tray, or on the ground
// among the seed). It reports whether it is on its way.
func (s *Sim) sendToLure(b *bird, p *profile, l *lure) bool {
	// Seed is spread over a metre or two: of a few places on it, a bird takes one
	// the person waiting for it can see (a trunk or a tussock between them hides only
	// part of the scatter).
	var best core.Perch
	bestV, found := float32(-1), false
	tries := 3
	if s.multi {
		s.focusLure(l) // the visitor shows itself to the seed's owner (shared.go)
	}
	if !l.feeder && s.obs.Present {
		tries = 6
	}
	for try := 0; try < tries; try++ {
		a := s.rnd(0, 2*math.Pi)
		r := s.rnd(0.3, 1.4)
		x, z := l.pos.X+r*sin32(a), l.pos.Z-r*cos32(a)
		var spot core.Perch
		if l.feeder && l.pos.Y > s.t.HeightAt(x, z)+0.2 {
			// On the feeder tray itself.
			r = s.rnd(0.05, 0.35)
			spot = core.Perch{Pos: core.V(l.pos.X+r*sin32(a), l.pos.Y, l.pos.Z-r*cos32(a)), Kind: core.PerchStructure}
		} else {
			pc, ok := s.groundAt(p, x, z, false)
			if !ok {
				continue
			}
			pc.Cover = 0 // in the open, on the seed
			spot = pc
		}
		if tries == 3 {
			best, found = spot, true
			break
		}
		v := s.sightAt(p, spot)
		if v > bestV {
			best, bestV, found = spot, v, true
		}
		if v >= inViewAt {
			break
		}
	}
	if !found {
		return false
	}
	l.visitors++
	b.lure = l.id
	s.fly(b, p, best, noPerch, core.ActFlying, 1, thenLure)
	return true
}

// lureVisit is how long a bird that has just come down at its lure feeds there:
// at scattered seed long enough to be watched and photographed.
func (s *Sim) lureVisit(b *bird) float32 {
	for i := range s.lures {
		if l := &s.lures[i]; l.id == b.lure && !l.feeder {
			return s.rnd(seedVisitMin, seedVisitMax)
		}
	}
	return s.rnd(10, 25)
}

// releaseLure ends a bird's visit to a lure, if it is on one.
func (s *Sim) releaseLure(b *bird) {
	if b.lure == 0 {
		return
	}
	for i := range s.lures {
		if s.lures[i].id == b.lure {
			if s.lures[i].visitors > 0 {
				s.lures[i].visitors--
			}
			break
		}
	}
	b.lure = 0
	b.lureCD = s.rnd(25, 70)
}

// LureTakers counts the birds within radius of pos that would come to seed (ground
// and seed feeders not already leaving), so the player can be told whether scattering
// seed here will bring anyone (phase 3: "nothing visible, nothing came"). radius <= 0
// means the default lure radius.
func (s *Sim) LureTakers(pos core.Vec3, radius float32) int {
	if !(radius > 0) {
		radius = lureDefaultR
	}
	r2 := radius * radius
	n := 0
	for i := range s.birds {
		b := &s.birds[i]
		if !b.alive || b.mode == mLeave || !s.prof[b.sp].lureEater {
			continue
		}
		if distXZ2(b.pos, pos) <= r2 {
			n++
		}
	}
	return n
}

// SeedOutlook is what scattering seed at a place would bring, for the message the
// player gets (Phase 3, round 8): whether it is too dark for anything to come, and
// which seed-eaters are about and awake within the lure's radius, most numerous
// first.
type SeedOutlook struct {
	Dark    bool    // too dark: nothing comes to seed before first light
	Species []int16 // species indexes of the seed-eaters about, most numerous first
	Birds   int     // how many seed-eaters are about
}

// SeedOutlook looks around pos for what scattered seed would bring.
func (s *Sim) SeedOutlook(pos core.Vec3, radius float32) SeedOutlook {
	if !(radius > 0) {
		radius = lureDefaultR
	}
	var o SeedOutlook
	o.Dark = s.env.Light < seedLight
	r2 := radius * radius
	count := map[int16]int{}
	for i := range s.birds {
		b := &s.birds[i]
		if !b.alive || b.mode == mLeave || b.circ != 0 || distXZ2(b.pos, pos) > r2 {
			continue
		}
		p := &s.prof[b.sp]
		if !p.lureEater || p.asleep[s.birdPhase(b)] {
			continue
		}
		if count[b.sp] == 0 {
			o.Species = append(o.Species, b.sp)
		}
		count[b.sp]++
		o.Birds++
	}
	if o.Birds == 0 && !o.Dark {
		// Everyone in reach is asleep: as good as dark for seed.
		for i := range s.birds {
			b := &s.birds[i]
			if b.alive && s.prof[b.sp].lureEater && distXZ2(b.pos, pos) <= r2 && s.prof[b.sp].asleep[s.birdPhase(b)] {
				o.Dark = true
				break
			}
		}
	}
	sort.SliceStable(o.Species, func(i, j int) bool { return count[o.Species[i]] > count[o.Species[j]] })
	return o
}

// SeedLeft reports whether scattered seed placed at pos is still there (not eaten
// up or gone stale): the session takes the seed off the ground when it is not.
func (s *Sim) SeedLeft(pos core.Vec3) bool {
	for i := range s.lures {
		l := &s.lures[i]
		if !l.feeder && l.ttl > 0 && distXZ2(l.pos, pos) < 0.25 {
			return true
		}
	}
	return false
}
