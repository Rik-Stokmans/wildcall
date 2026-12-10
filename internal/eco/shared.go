package eco

import (
	"math"
	"slices"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// Shared worlds (docs/contract.md "Multiplayer"): the world server steps one Sim
// with every connected player as an observer (core.SharedEcosystem).
//
// How it works. Every rule of the simulation was written for one observer and reads
// it from the Sim's embedded obsView. With several observers that view is the one
// "in focus", and the focus moves as the Step goes: each bird is stepped looking at
// the observer that matters to it - the nearest one by default, the most alarming
// one for fear and flight (so it flees from whoever came at it and picks its refuge
// in that person's sight), the one waiting for it for the drawing into view. The
// rules that are about everybody at once are written out here: fear builds from
// the most alarming observer (never a sum a crowd could not escape) and only decays
// at the pace of the least settled one nearby; habituation needs everyone close by
// to be calm; scattered seed waits for its owner and is spoiled by anyone walking
// onto it; a perch is "too close" if it is too close to anyone; a bird only enters or
// leaves the world out of everybody's sight; cells are alive around every observer.
//
// With one observer (Step, or StepShared with one present) none of this runs: the
// Sim takes exactly the single-player path (golden_test.go pins it bit for bit).

var _ core.SharedEcosystem = (*Sim)(nil)

// scanPt is where an observer stood at the last cell scan.
type scanPt struct {
	id  uint32
	pos core.Vec3
}

// settledFor holds the birds that settled for one observer this Step.
type settledFor struct {
	id  uint32
	ids []uint32
}

// newcomerR: when an observer joins a shared world, the cells within this distance of
// them are filled at once (silently, as on the first Step), so they arrive among
// living birds rather than watching the wood fill up.
const newcomerR = 300

// StepShared advances the simulation with several observers (core.SharedEcosystem).
// Absent observers are ignored; at most core.MaxObservers are used (the lowest IDs);
// a repeated ID counts once. With one present observer it is Step.
func (s *Sim) StepShared(dt float32, env core.Env, obs []core.Observer) []core.EcoEvent {
	list := s.obsBuf[:0]
	for i := range obs {
		if obs[i].Present {
			list = append(list, obs[i])
		}
	}
	slices.SortStableFunc(list, func(a, b core.Observer) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		}
		return 0
	})
	list = slices.CompactFunc(list, func(a, b core.Observer) bool { return a.ID == b.ID })
	if len(list) > core.MaxObservers {
		list = list[:core.MaxObservers]
	}
	s.obsBuf = list
	switch len(list) {
	case 0:
		return s.step(dt, env, core.Observer{}, nil)
	case 1:
		return s.step(dt, env, list[0], nil)
	}
	return s.step(dt, env, list[0], list)
}

// SettledFor returns the birds that settled during the last step thanks to the
// patience of the observer with this id (core.SharedEcosystem).
func (s *Sim) SettledFor(id uint32) []uint32 {
	if !s.multi {
		if len(s.views) == 0 || s.views[0].obs.ID == id {
			return s.settled
		}
		return nil
	}
	for i := range s.setBy {
		if s.setBy[i].id == id {
			return s.setBy[i].ids
		}
	}
	return nil
}

func (s *Sim) clearSettledFor() {
	for i := range s.setBy {
		s.setBy[i].ids = s.setBy[i].ids[:0]
	}
}

// setObservers makes the present observers (sorted by ID, at least two) those of
// this Step.
func (s *Sim) setObservers(list []core.Observer) {
	s.multi, s.wasMulti = true, true
	s.views = s.views[:0]
	for _, o := range list {
		s.setObserver(o)
		s.views = append(s.views, s.obsView)
	}
	s.obsView, s.focusK = s.views[0], 0
	s.centre = s.views[0].obs.Pos
	// SettledFor lists, one per observer (by index in views); the buffers are reused.
	for len(s.setBy) < len(s.views) {
		s.setBy = append(s.setBy, settledFor{})
	}
	s.setBy = s.setBy[:len(s.views)]
	for k := range s.views {
		s.setBy[k].id = s.views[k].obs.ID
		s.setBy[k].ids = s.setBy[k].ids[:0]
	}
}

// focus puts views[k] in focus.
func (s *Sim) focus(k int) {
	if k != s.focusK {
		s.obsView, s.focusK = s.views[k], k
	}
}

// focusNearest puts the observer nearest to p (horizontally) in focus and returns
// the squared distance to them. Multi only.
func (s *Sim) focusNearest(p core.Vec3) float32 {
	d2, k := s.nearest(p)
	if k >= 0 {
		s.focus(k)
	}
	return d2
}

// nearest is the squared horizontal distance from p to the nearest present observer
// and that observer's index (+Inf and -1 with nobody present).
func (s *Sim) nearest(p core.Vec3) (float32, int) {
	best, k := float32(math.Inf(1)), -1
	for i := range s.views {
		if d := distXZ2(p, s.views[i].obs.Pos); d < best {
			best, k = d, i
		}
	}
	return best, k
}

// nearXZ2 is the squared horizontal distance from p to the nearest present observer
// (+Inf with nobody present).
func (s *Sim) nearXZ2(p core.Vec3) float32 {
	d2, _ := s.nearest(p)
	return d2
}

// viewOf is the index in views of the observer with this id, or -1.
func (s *Sim) viewOf(id uint32) int {
	for i := range s.views {
		if s.views[i].obs.ID == id {
			return i
		}
	}
	return -1
}

// ---------------------------------------------------------------------------
// Cells around every observer

func (s *Sim) scan() {
	if s.multi {
		s.scanCellsMulti()
		return
	}
	s.scanCells()
}

type pendingCell struct {
	k cellKey
	d float32
}

// scanCellsMulti is scanCells with a centre at every observer: a cell is alive if it
// is within activeR of anyone and retired once it is beyond retireR of everyone.
// Pending cells are filled nearest (to anyone) first; a newcomer's own surroundings
// are filled at once.
func (s *Sim) scanCellsMulti() {
	moved := !s.scanned || len(s.scanPts) != len(s.views)
	if !moved {
		for i, v := range s.views {
			if pt := s.scanPts[i]; pt.id != v.obs.ID || distXZ2(v.obs.Pos, pt.pos) >= scanMoved*scanMoved {
				moved = true
				break
			}
		}
	}
	if !moved {
		return
	}
	var fresh [core.MaxObservers]bool
	for i, v := range s.views {
		fresh[i] = true
		for _, pt := range s.scanPts {
			if pt.id == v.obs.ID {
				fresh[i] = false
				break
			}
		}
	}
	s.scanPts = s.scanPts[:0]
	for _, v := range s.views {
		s.scanPts = append(s.scanPts, scanPt{id: v.obs.ID, pos: v.obs.Pos})
	}
	s.scanned, s.lastScan = true, s.centre

	for i := 0; i < len(s.cellList); {
		c := s.cellList[i]
		x, z := c.key.centre()
		if s.nearXZ2(core.V(x, 0, z)) > retireR*retireR {
			s.retire(c)
			continue
		}
		i++
	}

	list := s.pendBuf[:0]
	for _, v := range s.views {
		cx, cz := v.obs.Pos.X, v.obs.Pos.Z
		k0, k1 := keyAt(cx-activeR, cz-activeR), keyAt(cx+activeR, cz+activeR)
		for kz := k0.z; kz <= k1.z; kz++ {
			for kx := k0.x; kx <= k1.x; kx++ {
				k := cellKey{kx, kz}
				if s.cells[k] != nil {
					continue
				}
				x, z := k.centre()
				dx, dz := x-cx, z-cz
				if dx*dx+dz*dz <= activeR*activeR {
					list = append(list, pendingCell{k: k, d: s.nearXZ2(core.V(x, 0, z))})
				}
			}
		}
	}
	slices.SortFunc(list, func(a, b pendingCell) int {
		switch {
		case a.d < b.d:
			return -1
		case a.d > b.d:
			return 1
		case a.k.z != b.k.z:
			return int(a.k.z - b.k.z)
		}
		return int(a.k.x - b.k.x)
	})
	list = slices.CompactFunc(list, func(a, b pendingCell) bool { return a.k == b.k })
	s.pendBuf = list
	s.pending = s.pending[:0]
	for _, pc := range list {
		s.pending = append(s.pending, pc.k)
	}
	if s.silent {
		return // the first Step fills everything anyway
	}
	// A newcomer arrives among living birds: their nearest cells now, silently.
	for i, v := range s.views {
		if !fresh[i] {
			continue
		}
		n := 0
		for _, k := range s.pending {
			x, z := k.centre()
			if s.cells[k] == nil && distXZ2(core.V(x, 0, z), v.obs.Pos) <= newcomerR*newcomerR {
				was := s.silent
				s.silent = true
				s.activate(k)
				s.silent = was
				continue
			}
			s.pending[n] = k
			n++
		}
		s.pending = s.pending[:n]
	}
}

// ---------------------------------------------------------------------------
// Fear: the most alarming observer frightens, the least settled one holds it

// disturbMulti is disturb with several observers. Fear rises at the rate of the most
// alarming observer (and the loudest noise), and only falls when nobody is inside
// their awareness band, at the slowest decay of those who can matter. Habituation
// grows near a calm observer only while nobody close by is uneasy, and is worn away
// by anyone running at it. The bird then reacts to the most alarming observer, who
// stays in focus (it faces them, flees from them, picks its refuge in their sight).
func (s *Sim) disturbMulti(b *bird, p *profile, dt float32) {
	matters := b.fear > 0
	for k := 0; k < len(s.views) && !matters; k++ {
		matters = dist2(b.pos, s.views[k].obs.Pos) <= p.senseR2
	}
	if !matters {
		return // too far from everyone to matter: the common case, kept cheap
	}
	var (
		rise, noise, gain float32
		startle, loss     bool
		uneasy            bool
		threat            = -1
		threatP           = float32(math.Inf(-1))
		threatD, threatFD float32
		decay             = float32(-1)
		nearD2            = float32(math.Inf(1))
		nearDecay         float32
	)
	for k := range s.views {
		s.focus(k)
		d2 := dist2(b.pos, s.obs.Pos)
		d := sqrt32(d2)
		fd := s.flushDist(b, p)
		band := s.oAware
		if !(band > 1) {
			band = awareBand
		}
		pr := (band*fd - d) / ((awareBand - 1) * fd)
		if threat < 0 || pr > threatP {
			threat, threatP, threatD, threatFD = k, pr, d, fd
		}
		if pr > 0 {
			pr = min32(pr, 2.5)
			rise = max32(rise, pr*pr*fearRise*dt)
			if s.oMoving && d < 0.5*fd && !b.airborne() {
				startle = true
			}
		} else {
			dk := s.oDecay
			if d > 1.5*band*fd {
				dk *= 2 // well out of the way
			}
			if d2 <= p.senseR2 && (decay < 0 || dk < decay) {
				decay = dk
			}
			if d2 < nearD2 {
				nearD2, nearDecay = d2, dk
			}
		}
		if s.obs.Noise > 0 && d < p.noiseR {
			noise = max32(noise, s.obs.Noise*0.7*(1-d/p.noiseR))
		}
		if d2 < p.habitR2 {
			if s.oCalm {
				r := habitRate * p.habituate * s.obs.Familiarity
				if s.obs.Sitting || (s.obs.Prone && !s.oMoving) {
					r *= 1.4
				}
				gain = max32(gain, r)
			} else {
				uneasy = true
			}
		}
		if s.oMove >= moveRun && d < band*fd {
			loss = true
		}
	}
	if rise > 0 {
		b.fear += rise
		if startle {
			b.fear = max32(b.fear, fearFlee+0.05) // startled at close quarters
		}
	} else if b.fear > 0 {
		if decay < 0 {
			decay = nearDecay
		}
		b.fear -= decay * dt
	}
	b.fear = clamp(b.fear+noise, 0, 1)

	if loss {
		b.habit = max32(0, b.habit-0.04*dt)
	} else if gain > 0 && !uneasy && b.fear < fearAlert {
		b.habit = min32(1, b.habit+gain*dt)
	}
	if b.habit >= habitOn {
		b.flags |= core.FlagHabituated
	} else if b.habit < habitOff {
		b.flags &^= core.FlagHabituated
	}
	s.focus(threat)
	s.react(b, p, threatD, threatFD)
}

// noteSettledMulti credits a bird that settled to every observer within settleR who
// is keeping still - unless somebody close by is walking about, in which case it was
// nobody's patience.
func (s *Sim) noteSettledMulti(b *bird) {
	if s.silent {
		return
	}
	any := false
	for k := range s.views {
		v := &s.views[k]
		if distXZ2(b.pos, v.obs.Pos) > settleR*settleR {
			continue
		}
		if v.oMoving {
			return
		}
		any = true
	}
	if !any {
		return
	}
	for k := range s.views {
		v := &s.views[k]
		if distXZ2(b.pos, v.obs.Pos) > settleR*settleR {
			continue
		}
		s.setBy[k].ids = appendOnce(s.setBy[k].ids, b.id)
	}
	s.settled = appendOnce(s.settled, b.id)
}

func appendOnce(ids []uint32, id uint32) []uint32 {
	for _, x := range ids {
		if x == id {
			return ids
		}
	}
	return append(ids, id)
}

// movingNear: some observer who is on the move is within sqrt(r2) of p.
func (s *Sim) movingNear(p core.Vec3, r2 float32) bool {
	for k := range s.views {
		if v := &s.views[k]; v.oMoving && distXZ2(p, v.obs.Pos) < r2 {
			return true
		}
	}
	return false
}

// nearOther: an observer other than the one in focus is within sqrt(r2) of p.
func (s *Sim) nearOther(p core.Vec3, r2 float32) bool {
	for k := range s.views {
		if k != s.focusK && distXZ2(p, s.views[k].obs.Pos) < r2 {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Waiting to see: the observer who has waited longest

// watchTickMulti keeps bird.watch for the bird's watcher (bird.watchBy): of the calm
// observers within watchR, the one already watching it keeps it; otherwise the one
// who has kept still longest takes over and the wait starts again. The wait is lost
// when the watcher walks about, or someone walks up to the bird; somebody walking
// about elsewhere does not matter.
func (s *Sim) watchTickMulti(b *bird, dt float32) {
	cur, best := -1, -1
	bestStill := float32(-1)
	if b.fear < fearAlert {
		for k := range s.views {
			v := &s.views[k]
			if !v.oCalm || distXZ2(b.pos, v.obs.Pos) > watchR*watchR {
				continue
			}
			if v.obs.ID == b.watchBy {
				cur = k
			}
			if v.obs.Still > bestStill {
				best, bestStill = k, v.obs.Still
			}
		}
	}
	switch {
	case cur >= 0:
		b.watch = min32(b.watch+dt, watchMax)
		return
	case best >= 0:
		b.watchBy = s.views[best].obs.ID
		b.watch = min32(dt, watchMax)
		return
	}
	if k := s.viewOf(b.watchBy); k >= 0 && s.views[k].oMove > moveCrouch {
		b.watch = 0 // the watcher walked about
		return
	}
	for k := range s.views {
		if v := &s.views[k]; v.oMove > moveCrouch && distXZ2(b.pos, v.obs.Pos) <= watchR*watchR {
			b.watch = 0 // someone walked up to it
			return
		}
	}
	b.watch = max32(0, b.watch-2*dt)
}

// ---------------------------------------------------------------------------
// Scattered seed: its owner keeps back, and so does everyone else

// seedRateMulti is seedTick's pace for scattered seed with several observers: the
// owner (if present) by the single-player rules, then anyone else on the seed holds
// it up, and anyone walking about within the lure's radius slows it. trample: somebody
// is walking about on the seed (the visitors leave).
func (s *Sim) seedRateMulti(l *lure) (rate float32, trample bool) {
	rate = 1
	own := s.viewOf(l.owner)
	if own >= 0 {
		v := &s.views[own]
		near := distXZ2(v.obs.Pos, l.pos) < seedKeepBack*seedKeepBack
		switch {
		case near && v.oMoving:
			rate = 0
		case near:
			rate = 0.25
		case !v.oCalm:
			rate = 0.5
		case v.obs.Sitting || v.obs.Crouch || v.obs.Prone || v.obs.Move == "crouch":
			rate = seedSitFaster
		}
		trample = near && v.oMoving
	}
	for k := range s.views {
		if k == own {
			continue
		}
		v := &s.views[k]
		d2 := distXZ2(v.obs.Pos, l.pos)
		switch {
		case d2 < seedKeepBack*seedKeepBack && v.oMoving:
			rate, trample = 0, true
		case d2 < seedKeepBack*seedKeepBack:
			rate = min32(rate, 0.25)
		case !v.oCalm && d2 < l.radius*l.radius:
			rate = min32(rate, 0.5)
		}
	}
	return rate, trample
}

// focusLure puts the lure's owner in focus (the one the visitors show themselves
// to), or failing that the observer nearest to it.
func (s *Sim) focusLure(l *lure) {
	if k := s.viewOf(l.owner); k >= 0 {
		s.focus(k)
		return
	}
	s.focusNearest(l.pos)
}

// ---------------------------------------------------------------------------
// Everybody's comfort distance

// crowded: pos is inside the bird's comfort distance from the observer (c2 is
// comfort2 for the observer in focus; 0 = nobody about) - with several observers,
// from any of them.
func (s *Sim) crowded(b *bird, pos core.Vec3, c2 float32) bool {
	if !s.multi {
		return c2 > 0 && distXZ2(pos, s.obs.Pos) < c2
	}
	if c2 <= 0 {
		return false
	}
	for k := range s.views {
		if distXZ2(pos, s.views[k].obs.Pos) < s.comfortOf(b, &s.views[k]) {
			return true
		}
	}
	return false
}

// clearOf: pos is beyond the bird's comfort distance from the observer (from every
// observer, with several). c2 as for crowded.
func (s *Sim) clearOf(b *bird, pos core.Vec3, c2 float32) bool {
	if !s.multi {
		return distXZ2(pos, s.obs.Pos) > c2
	}
	for k := range s.views {
		if distXZ2(pos, s.views[k].obs.Pos) <= s.comfortOf(b, &s.views[k]) {
			return false
		}
	}
	return true
}

func (s *Sim) comfortOf(b *bird, v *obsView) float32 {
	c := s.prof[b.sp].shy * 0.8 * (1 - habitCut*b.habit) * v.obs.Stealth
	return c * c
}

// lingerMulti is lingerApplies' observer test with several observers: a calm
// observer close by, and nobody close by hurrying.
func (s *Sim) lingerMulti(b *bird) bool {
	calm := false
	for k := range s.views {
		v := &s.views[k]
		if distXZ2(b.pos, v.obs.Pos) > lingerNear*lingerNear {
			continue
		}
		if v.oMove > moveWalk {
			return false
		}
		calm = true
	}
	return calm
}

// ---------------------------------------------------------------------------
// The quest singer's circuit

// focusCircuit puts in focus the observer pressing the circuit resident hardest (the
// smallest distance for their flush distance). Multi only.
func (s *Sim) focusCircuit(b *bird, c *circuit) {
	best, bestR := 0, float32(math.Inf(1))
	for k := range s.views {
		s.focus(k)
		fd := s.circuitFlush(c)
		r := sqrt32(dist2(b.pos, s.obs.Pos)) / max32(fd, 0.01)
		if r < bestR {
			best, bestR = k, r
		}
	}
	s.focus(best)
}

// circuitCrowded: some observer is within mult x their flush distance + add of pos;
// with one observer, the one observer.
func (s *Sim) circuitCrowded(c *circuit, pos core.Vec3, mult, add float32) bool {
	if !s.multi {
		return s.obs.Present && distXZ2(pos, s.obs.Pos) < sq(mult*s.circuitFlush(c)+add)
	}
	keep := s.focusK
	hit := false
	for k := range s.views {
		s.focus(k)
		if distXZ2(pos, s.obs.Pos) < sq(mult*s.circuitFlush(c)+add) {
			hit = true
			break
		}
	}
	s.focus(keep)
	return hit
}
