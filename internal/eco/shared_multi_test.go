package eco

import (
	"fmt"
	"hash/fnv"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/core/coretest"
	"github.com/Rik-Stokmans/wildcall/internal/species"
)

// The shared ecosystem with several observers (multiplayer round, part A).

func idObs(id uint32, pos core.Vec3) core.Observer {
	o := observerAt(pos)
	o.ID = id
	o.Move = "still"
	o.Still = 60
	return o
}

// denseSim is a test sim with the fixture species at three times their density (as
// benchSim), so there are birds close to wherever a test player stands.
func denseSim(seed int64) *Sim {
	species := coretest.Species()
	for i := range species {
		species[i].Behavior.Density *= 3.3
	}
	return New(coretest.NewFlat(), species, seed)
}

// birdsNear counts living birds within r (horizontally) of p.
func birdsNear(s *Sim, p core.Vec3, r float32) int {
	n := 0
	for i := range s.birds {
		if b := &s.birds[i]; b.alive && distXZ2(b.pos, p) <= r*r {
			n++
		}
	}
	return n
}

// Two players far apart (4 km, both in woodland) each have a living wood around
// them, as full as one player alone would have; birds near the second player are
// stepped at the full rate, flush from them, and report their movements to them.
func TestSharedTwoFarObserversBothHaveLivingBirds(t *testing.T) {
	a := idObs(1, woodPos)
	b := idObs(2, core.V(woodPos.X, woodPos.Y, woodPos.Z+4000))
	env := envAt(1, 8)

	alone, _ := newTestSim(21, nil)
	for i := 0; i < 300; i++ {
		alone.Step(0.1, env, b)
	}
	want := birdsNear(alone, b.Pos, 260)

	s, _ := newTestSim(21, nil)
	for i := 0; i < 300; i++ {
		s.StepShared(0.1, env, []core.Observer{a, b})
	}
	na, nb := birdsNear(s, a.Pos, 260), birdsNear(s, b.Pos, 260)
	t.Logf("birds within 260 m: A %d, B %d (B alone: %d); %d birds in %d cells", na, nb, want, s.Count(), s.Stats().Cells)
	if na < want/2 || nb < want*3/4 || nb == 0 {
		t.Fatalf("a player is in an empty wood: A %d, B %d birds near, B alone had %d", na, nb, want)
	}

	// B moves on through the wood: birds take off ahead of them (flushes by B), and
	// the movement cues near B are reported.
	b.Move, b.Speed, b.Vel, b.Still = "sprint", 6, core.V(0, 0, 6), 0
	byB, moves := 0, 0
	for i := 0; i < 900; i++ {
		b.Pos.Z += 0.6
		for _, e := range s.StepShared(0.1, env, []core.Observer{a, b}) {
			switch e.Kind {
			case core.EvFlush:
				if e.By == 2 {
					byB++
				}
				if e.By == 1 {
					t.Fatalf("a flush 4 km from A was put down to A: %+v", e)
				}
			case core.EvMove:
				if distXZ2(e.Pos, b.Pos) > moveCueRadius*moveCueRadius && distXZ2(e.Pos, a.Pos) > moveCueRadius*moveCueRadius {
					t.Fatalf("a movement cue far from everybody: %+v", e)
				}
				if distXZ2(e.Pos, b.Pos) <= moveCueRadius*moveCueRadius {
					moves++
				}
			}
		}
	}
	t.Logf("B's run: %d flushes by B, %d movement cues near B", byB, moves)
	if byB == 0 || moves == 0 {
		t.Fatalf("the second player's run disturbed nothing (%d flushes, %d cues)", byB, moves)
	}
}

// A bird between two players flees the one who comes at it - away from them, and
// not into the other's lap - and the flush is theirs.
func TestSharedBirdBetweenTwoFleesTheApproacher(t *testing.T) {
	flushes, tried := 0, 0
	for seed := int64(30); seed < 40 && flushes < 3; seed++ {
		s := denseSim(seed)
		env := envAt(1, 9)
		a := idObs(1, core.V(woodPos.X-45, woodPos.Y, woodPos.Z))
		b := idObs(2, core.V(woodPos.X+45, woodPos.Y, woodPos.Z))
		for i := 0; i < 300; i++ {
			s.StepShared(0.1, env, []core.Observer{a, b})
		}
		// A settled, perched, lone bird near the middle.
		var target *bird
		bestD := float32(15 * 15)
		for i := range s.birds {
			x := &s.birds[i]
			if !x.alive || x.moving || x.airborne() || x.fear > 0 || x.circ != 0 || s.prof[x.sp].flock || s.prof[x.sp].raptor {
				continue
			}
			if x.mode != mIdle && x.mode != mGround && x.mode != mGlean {
				continue
			}
			if d := distXZ2(x.pos, woodPos); d < bestD {
				target, bestD = x, d
			}
		}
		if target == nil {
			continue
		}
		tried++
		id := target.id
		// Put the two on either side of it, 35 m off, and let it calm down.
		mid := target.pos
		a.Pos = core.V(mid.X-35, a.Pos.Y, mid.Z)
		b.Pos = core.V(mid.X+35, b.Pos.Y, mid.Z)
		for i := 0; i < 100; i++ {
			s.StepShared(0.1, env, []core.Observer{a, b})
		}
		a.Move, a.Speed, a.Still = "sprint", 6, 0
		got := false
		for i := 0; i < 200 && !got; i++ {
			tb := s.find(id)
			if tb == nil {
				break
			}
			dx, dz := tb.pos.X-a.Pos.X, tb.pos.Z-a.Pos.Z
			l := sqrt32(dx*dx + dz*dz)
			if l < 1 {
				break
			}
			a.Vel = core.V(6*dx/l, 0, 6*dz/l)
			a.Pos.X += 0.6 * dx / l
			a.Pos.Z += 0.6 * dz / l
			for _, e := range s.StepShared(0.1, env, []core.Observer{a, b}) {
				if e.Kind != core.EvFlush || e.Bird != id {
					continue
				}
				if e.By != 1 {
					t.Fatalf("seed %d: the chased bird's flush was put down to the still player: %+v", seed, e)
				}
				got = true
				// Away from A: the escape ends farther from A than it began.
				if distXZ2(e.To, a.Pos) <= distXZ2(e.From, a.Pos) {
					t.Errorf("seed %d: the bird fled towards the player chasing it: from %v to %v, A at %v", seed, e.From, e.To, a.Pos)
				}
				if distXZ2(e.To, b.Pos) < 3*3 {
					t.Errorf("seed %d: the bird fled into the other player's lap: to %v, B at %v", seed, e.To, b.Pos)
				}
			}
		}
		if got {
			flushes++
		}
	}
	t.Logf("%d of %d targets flushed by the approaching player", flushes, tried)
	if flushes == 0 {
		t.Fatal("no bird flushed from the approaching player")
	}
}

// Fear builds from the most alarming observer and falls only when everyone near is
// calm: a bird with a walker close by stays wary even if a second player sits by it.
func TestSharedFearFollowsTheMostAlarming(t *testing.T) {
	s := denseSim(12)
	env := envAt(1, 9)
	sit := idObs(1, woodPos)
	sit.Sitting = true
	far := idObs(2, core.V(woodPos.X, woodPos.Y, woodPos.Z+3000))
	for i := 0; i < 600; i++ {
		s.StepShared(0.1, env, []core.Observer{sit, far})
	}
	// A calm bird near the sitter.
	var target *bird
	bestD := float32(30 * 30)
	for i := range s.birds {
		x := &s.birds[i]
		if x.alive && !x.moving && !x.airborne() && x.circ == 0 && x.fear < fearWary && x.mode != mAway {
			if d := distXZ2(x.pos, sit.Pos); d < bestD {
				target, bestD = x, d
			}
		}
	}
	if target == nil {
		t.Skip("no bird close to the sitter")
	}
	id := target.id
	// The second player now walks round and round it at 6-8 m.
	maxFear := float32(0)
	for i := 0; i < 300; i++ {
		tb := s.find(id)
		if tb == nil || tb.mode == mAway {
			break
		}
		ang := float32(i) * 0.05
		far.Pos = core.V(tb.pos.X+7*sin32(ang), far.Pos.Y, tb.pos.Z-7*cos32(ang))
		far.Move, far.Speed, far.Vel, far.Still = "walk", 1.4, core.V(1.4*cos32(ang), 0, 1.4*sin32(ang)), 0
		s.StepShared(0.1, env, []core.Observer{sit, far})
		maxFear = max32(maxFear, tb.fear)
	}
	t.Logf("fear with a walker circling: max %.2f", maxFear)
	if maxFear < fearWary {
		t.Fatalf("a walker circling at 7 m left the bird calm (fear %.2f): the sitter's calm must not cancel them", maxFear)
	}
}

// Someone waiting sees birds come into view while another player walks about
// elsewhere (real worlds, the measure of view_test.go): the walker 70 m off neither
// resets the wait nor stops the drawing into view.
func TestSharedWaiterSeesBirdsWhileOtherWalks(t *testing.T) {
	if testing.Short() {
		t.Skip("real worlds")
	}
	var alone, shared, off viewTally
	for _, seed := range []string{"meadow", "harrow", "fern"} {
		_, w, spp := realSim(t, seed)
		for _, id := range []string{"woodland_entrance", "old_oak", "fern_valley", "creekside", "meadow_clearing", "cabin"} {
			poi, ok := w.POI(id)
			if !ok {
				continue
			}
			for mode := 0; mode < 3; mode++ {
				viewOff = mode == 2
				s := New(w, spp, int64(len(seed))*31+int64(len(id)))
				a := stillObserver(w, poi.Pos.Add(core.V(6, 0, 6)))
				a.ID, a.Still = 1, 0
				walker := stillObserver(w, poi.Pos.Add(core.V(70, 0, 0)))
				walker.ID = 2
				e := envAt(1, 8)
				for k := 0; k <= 600; k++ {
					ang := float32(k) * 0.01
					walker.Pos.X = poi.Pos.X + 70*cos32(ang)
					walker.Pos.Z = poi.Pos.Z + 70*sin32(ang)
					walker.Pos.Y = w.HeightAt(walker.Pos.X, walker.Pos.Z) + core.EyeHeight
					walker.Move, walker.Speed, walker.Still = "walk", 1.4, 0
					walker.Vel = core.V(-0.7*sin32(ang), 0, 0.7*cos32(ang))
					if mode == 0 {
						s.Step(0.1, e, a)
					} else {
						s.StepShared(0.1, e, []core.Observer{a, walker})
					}
					a.Still += 0.1
					e = advanceEnv(e, 0.1/60)
					if k != 300 && k != 450 && k != 600 {
						continue
					}
					for j := range s.birds {
						b := &s.birds[j]
						if !b.alive || b.moving || b.airborne() || s.prof[b.sp].skulk >= 0.6 || b.pos.DistXZ(a.Pos) > 30 {
							continue
						}
						tally := &alone
						switch mode {
						case 1:
							tally = &shared
						case 2:
							tally = &off
						}
						tally.n++
						if clearFrom(s, b, a.Pos) {
							tally.clear++
						}
					}
				}
			}
		}
	}
	viewOff = false
	t.Logf("within 30 m after 30-60 s, in clear view: alone %.0f%% (n=%d), with a walker 70 m off %.0f%% (n=%d), no drawing %.0f%% (n=%d)",
		100*alone.share(), alone.n, 100*shared.share(), shared.n, 100*off.share(), off.n)
	if shared.n < 30 {
		t.Fatalf("too few birds measured (%d)", shared.n)
	}
	if shared.share() < 0.7 || shared.share() < alone.share()-0.1 {
		t.Errorf("with someone walking elsewhere only %.0f%% are in view (alone %.0f%%)", 100*shared.share(), 100*alone.share())
	}
	if shared.share() < off.share()+0.15 {
		t.Errorf("waiting next to a walker brings no more birds into view (%.2f vs %.2f without drawing)", shared.share(), off.share())
	}
}

// The watch belongs to the watcher: a walker elsewhere does not reset it, a walker
// coming up to the bird does, and the bird's watcher is the one who waits.
func TestSharedWatchBelongsToTheWatcher(t *testing.T) {
	s := denseSim(8)
	env := envAt(1, 9)
	a := idObs(1, woodPos)
	a.Still = 0
	walker := idObs(2, core.V(woodPos.X+90, woodPos.Y, woodPos.Z))
	walker.Move, walker.Speed, walker.Still = "walk", 1.4, 0
	for i := 0; i < 400; i++ {
		walker.Pos.Z = woodPos.Z + 30*sin32(float32(i)*0.02)
		walker.Vel = core.V(0, 0, 0.6*cos32(float32(i)*0.02))
		s.StepShared(0.1, env, []core.Observer{a, walker})
		a.Still += 0.1
	}
	watched := 0
	for i := range s.birds {
		b := &s.birds[i]
		if !b.alive || b.pos.DistXZ(a.Pos) > watchR-5 || b.fear >= fearAlert || b.mode == mAway || b.moving {
			continue
		}
		if b.watchBy == 1 && b.watch > 20 {
			watched++
		}
		if b.watchBy == 2 && b.watch > 0 {
			t.Fatalf("bird %d is waiting for the walker", b.id)
		}
	}
	if watched == 0 {
		t.Fatal("no bird near the waiting player is being waited for")
	}
}

// Seed with two players: the owner keeps back and the birds come even while the
// other walks about 150 m off - as many as for the owner alone; the other walking
// onto the seed sends them off.
func TestSharedSeedWithTwoPlayers(t *testing.T) {
	lurePos := core.V(woodPos.X, 5, woodPos.Z)
	run := func(shared bool, untilVisitor bool) (*Sim, []core.Observer, int, int) {
		s := denseSim(4)
		env := envAt(1, 9)
		owner := idObs(1, core.V(lurePos.X-30, 5, lurePos.Z))
		owner.Sitting = true
		other := idObs(2, core.V(lurePos.X+150, 5, lurePos.Z))
		other.Move, other.Speed, other.Still = "walk", 1.4, 0
		step := func() {
			if shared {
				s.StepShared(0.1, env, []core.Observer{owner, other})
			} else {
				s.Step(0.1, env, owner)
			}
		}
		step()
		s.AddLure(core.Lure{Pos: lurePos, Radius: 40, TTL: 900, Kind: "seed", Owner: 1})
		maxAt, visits := 0, 0
		for i := 0; i < 3600; i++ {
			other.Pos.Z = lurePos.Z + 40*sin32(float32(i)*0.01)
			other.Vel = core.V(0, 0, 0.4*cos32(float32(i)*0.01))
			step()
			n := seedFeeding(s, lurePos)
			maxAt = max(maxAt, n)
			visits += n
			if untilVisitor && n > 0 {
				break
			}
		}
		return s, []core.Observer{owner, other}, maxAt, visits
	}
	_, _, aloneMax, aloneVisits := run(false, false)
	_, _, maxAt, visits := run(true, false)
	t.Logf("seed: alone up to %d at once (%d bird-ticks), with another player walking 150 m off up to %d (%d bird-ticks)",
		aloneMax, aloneVisits, maxAt, visits)
	if maxAt == 0 || visits < aloneVisits/2 {
		t.Fatalf("the owner's seed drew %d bird-ticks with someone walking about far off (alone %d)", visits, aloneVisits)
	}
	// Once a visitor is down, the other walks in from 30 m onto the seed.
	env := envAt(1, 9)
	s, obs, _, _ := run(true, true)
	if seedFeeding(s, lurePos) == 0 {
		t.Skip("no visitor at the seed to walk in on")
	}
	other := &obs[1]
	other.Pos = core.V(lurePos.X+30, 5, lurePos.Z+1)
	for i := 0; i < 300 && other.Pos.X > lurePos.X+1; i++ {
		other.Pos.X -= 0.14
		other.Vel = core.V(-1.4, 0, 0)
		s.StepShared(0.1, env, obs)
	}
	for i := 0; i < 50; i++ {
		s.StepShared(0.1, env, obs) // walking about on it
	}
	if n := seedFeeding(s, lurePos); n > 0 {
		t.Fatalf("%d birds still feeding with someone walking on the seed", n)
	}
	if len(s.lures) > 0 && s.lures[0].quiet {
		t.Fatal("seed counts as quiet with someone walking on it")
	}
}

// seedFeeding counts the birds feeding or foraging on the seed at p.
func seedFeeding(s *Sim, p core.Vec3) int {
	at := 0
	for _, b := range s.Near(p, 2.5, nil) {
		if b.Act == core.ActFeeding || b.Act == core.ActForaging {
			at++
		}
	}
	return at
}

// The seed's pace with several observers: the owner's rules, then everyone else.
func TestSharedSeedRate(t *testing.T) {
	s, _ := newTestSim(4, nil)
	env := envAt(1, 9)
	lp := core.V(woodPos.X, 5, woodPos.Z)
	cases := []struct {
		name    string
		owner   core.Observer
		other   core.Observer
		rate    float32
		trample bool
	}{
		{"owner crouched back, other far", crouchAt(1, lp, 12), idObs(2, lp.Add(core.V(300, 0, 0))), seedSitFaster, false},
		{"owner crouched back, other standing on it", crouchAt(1, lp, 12), idObs(2, lp.Add(core.V(2, 0, 0))), 0.25, false},
		{"owner crouched back, other walking on it", crouchAt(1, lp, 12), walkAt(2, lp.Add(core.V(2, 0, 0))), 0, true},
		{"owner crouched back, other walking nearby", crouchAt(1, lp, 12), walkAt(2, lp.Add(core.V(25, 0, 0))), 0.5, false},
		{"owner crouched back, other walking beyond its reach", crouchAt(1, lp, 12), walkAt(2, lp.Add(core.V(60, 0, 0))), seedSitFaster, false},
		{"owner standing on it", idObs(1, lp.Add(core.V(2, 0, 0))), idObs(2, lp.Add(core.V(300, 0, 0))), 0.25, false},
	}
	for _, c := range cases {
		s.StepShared(0.1, env, []core.Observer{c.owner, c.other})
		l := &lure{pos: lp, radius: 40, owner: 1}
		rate, trample := s.seedRateMulti(l)
		if rate != c.rate || trample != c.trample {
			t.Errorf("%s: rate %.2f trample %v, want %.2f %v", c.name, rate, trample, c.rate, c.trample)
		}
	}
}

func crouchAt(id uint32, lp core.Vec3, back float32) core.Observer {
	o := idObs(id, lp.Add(core.V(-back, 0, 0)))
	o.Crouch = true
	return o
}

func walkAt(id uint32, p core.Vec3) core.Observer {
	o := idObs(id, p)
	o.Move, o.Speed, o.Vel, o.Still = "walk", 1.4, core.V(1.4, 0, 0), 0
	return o
}

// Settling is credited per observer: SettledFor(id) only lists birds near that one.
func TestSharedSettledPerObserver(t *testing.T) {
	got := map[uint32]int{}
	alone := 0
	for seed := int64(11); seed < 17; seed++ {
		for _, shared := range []bool{false, true} {
			s := denseSim(seed)
			env := envAt(1, 7)
			a := idObs(1, woodPos)
			b := idObs(2, core.V(woodPos.X, woodPos.Y, woodPos.Z+3000))
			for tick := 0; tick < 4000; tick++ {
				o := a
				if tick%600 < 40 { // A strides into the wood now and then, then stands still
					o.Move, o.Speed, o.Vel, o.Still = "run", 4, core.V(4, 0, 0), 0
					a.Pos.X += 0.4
					a.Still = 0
				} else {
					a.Still += 0.1
					o.Still = a.Still
				}
				if !shared {
					s.Step(0.1, env, o)
					alone += len(s.Settled())
					continue
				}
				s.StepShared(0.1, env, []core.Observer{o, b})
				for _, id := range []uint32{1, 2} {
					for _, bid := range s.SettledFor(id) {
						x := s.find(bid)
						if x == nil {
							continue
						}
						me := o.Pos
						if id == 2 {
							me = b.Pos
						}
						if distXZ2(x.pos, me) > (settleR+10)*(settleR+10) {
							t.Fatalf("bird %d settled for %d is %.0f m from them", bid, id, x.pos.DistXZ(me))
						}
						got[id]++
					}
				}
				if n := len(s.Settled()); n < len(s.SettledFor(1)) || n < len(s.SettledFor(2)) {
					t.Fatal("Settled is not the union of everyone's")
				}
			}
		}
	}
	t.Logf("settled: A alone %d; shared A %d, B %d", alone, got[1], got[2])
	if got[1] == 0 || got[1] < alone/3 {
		t.Fatalf("A's patience settled %d birds in the shared world (alone %d)", got[1], alone)
	}
}

// Shared runs are deterministic for (seed, sequence of calls).
func TestSharedDeterministic(t *testing.T) {
	run := func() string {
		s, _ := newTestSim(13, extraSpecies())
		env := envAt(2, 6)
		obs := []core.Observer{idObs(1, woodPos), idObs(4, core.V(woodPos.X+80, woodPos.Y, woodPos.Z)), idObs(7, core.V(woodPos.X, woodPos.Y, woodPos.Z+2500))}
		h := fnv.New64a()
		for tick := 0; tick < 2500; tick++ {
			obs[0].Pos.X += 0.12
			obs[0].Move, obs[0].Speed, obs[0].Vel = "walk", 1.2, core.V(1.2, 0, 0)
			if tick == 900 {
				s.AddLure(core.Lure{Pos: obs[1].Pos.Add(core.V(5, 0, 0)), Radius: 60, Kind: "seed", Owner: 4})
			}
			if tick%600 > 400 {
				obs[2].Move, obs[2].Speed, obs[2].Vel, obs[2].Pos.Z = "sprint", 6, core.V(0, 0, 6), obs[2].Pos.Z+0.6
			} else {
				obs[2].Move, obs[2].Speed, obs[2].Vel = "still", 0, core.Vec3{}
			}
			list := obs
			if tick%1000 > 800 {
				list = obs[:2] // the far one drops out for a while
			}
			evs := s.StepShared(0.1, env, list)
			hashEvents(h, evs)
			for _, e := range evs {
				hashU(h, uint64(e.By))
			}
			if tick%10 == 0 {
				hashBirds(h, s)
			}
			env = advanceEnv(env, 0.1/60)
		}
		return fmt.Sprintf("%x", h.Sum64())
	}
	if a, b := run(), run(); a != b {
		t.Fatalf("two identical shared runs differ: %s vs %s", a, b)
	}
}

// Memory stays bounded with eight observers far apart, walking on; when all but one
// leave, the world shrinks back to one observer's.
func TestSharedMemoryBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("long walk")
	}
	s, _ := newTestSim(17, nil)
	env := envAt(1, 9)
	obs := make([]core.Observer, 8)
	for i := range obs {
		obs[i] = idObs(uint32(i+1), core.V(woodPos.X, woodPos.Y, woodPos.Z+float32(i)*1500))
		obs[i].Move, obs[i].Speed, obs[i].Still = "run", 4, 0
	}
	maxCells, maxBirds := 0, 0
	for tick := 0; tick < 3000; tick++ {
		for i := range obs {
			dir := float32(1)
			if i%2 == 1 {
				dir = -1
			}
			obs[i].Pos.X += 0.4 * dir * 0.3
			obs[i].Pos.Z += 0.4 * dir
			obs[i].Vel = core.V(1.2*dir, 0, 4*dir)
		}
		s.StepShared(0.1, env, obs)
		st := s.Stats()
		maxCells, maxBirds = max(maxCells, st.Cells), max(maxBirds, st.Birds)
	}
	// One observer keeps about 52 cells alive and at most ~90 before retiring.
	t.Logf("eight observers: up to %d cells, %d birds (%d slots)", maxCells, maxBirds, len(s.birds))
	if maxCells > 8*95 {
		t.Fatalf("%d cells alive for eight observers", maxCells)
	}
	for tick := 0; tick < 200; tick++ {
		s.StepShared(0.1, env, obs[:1])
	}
	if st := s.Stats(); st.Cells > 95 {
		t.Fatalf("%d cells still alive with one observer left", st.Cells)
	}
}

// Everyone counts for the quest singer: a second player walking at it pushes it on.
func TestSharedCircuitPushedByAnyone(t *testing.T) {
	s, _ := newTestSim(6, nil)
	env := envAt(1, 9)
	posts := []core.Perch{
		{Pos: core.V(woodPos.X+20, 6, woodPos.Z), Kind: core.PerchShrub, Cover: 0.2},
		{Pos: core.V(woodPos.X+34, 6, woodPos.Z+10), Kind: core.PerchShrub, Cover: 0.2},
		{Pos: core.V(woodPos.X+28, 7, woodPos.Z-12), Kind: core.PerchBranch, Cover: 0.1},
	}
	a := idObs(1, woodPos)
	b := idObs(2, core.V(woodPos.X+70, woodPos.Y, woodPos.Z+30))
	s.StepShared(0.1, env, []core.Observer{a, b})
	id := s.AddCircuit(Circuit{Species: spWren, Key: 7, Posts: posts})
	for i := 0; i < 50; i++ {
		s.StepShared(0.1, env, []core.Observer{a, b})
	}
	before, _ := s.CircuitOf(id)
	b.Move, b.Speed, b.Still = "walk", 1.4, 0
	for i := 0; i < 600; i++ {
		ci, _ := s.CircuitOf(id)
		x := s.find(id)
		if x == nil || ci.Pushes > before.Pushes {
			break
		}
		dx, dz := x.pos.X-b.Pos.X, x.pos.Z-b.Pos.Z
		l := sqrt32(dx*dx + dz*dz)
		if l > 0.5 {
			b.Pos.X += 0.14 * dx / l
			b.Pos.Z += 0.14 * dz / l
			b.Vel = core.V(1.4*dx/l, 0, 1.4*dz/l)
		}
		s.StepShared(0.1, env, []core.Observer{a, b})
	}
	after, _ := s.CircuitOf(id)
	if after.Pushes <= before.Pushes {
		t.Fatal("the second player walking up to the singer did not push it on")
	}
	// Released, it stays while anyone is near and goes once everyone is far.
	s.ReleaseCircuit(id)
	for i := 0; i < 20; i++ {
		s.StepShared(0.1, env, []core.Observer{a, b})
	}
	if _, ok := s.CircuitOf(id); !ok {
		t.Fatal("a released singer left in front of the players")
	}
	a.Pos.X -= 500
	b.Pos.X += 500
	for i := 0; i < 20; i++ {
		s.StepShared(0.1, env, []core.Observer{a, b})
	}
	if _, ok := s.CircuitOf(id); ok {
		t.Fatal("a released singer stayed with nobody about")
	}
}

// The shared step costs: 1, 4 and 8 observers, together (strolling round one spot,
// the cabin case) and spread out (1.2 km apart, each with a wood of their own).
func BenchmarkStepShared(b *testing.B) {
	for _, spread := range []bool{false, true} {
		for _, n := range []int{1, 4, 8} {
			name := fmt.Sprintf("together-%d", n)
			if spread {
				name = fmt.Sprintf("apart-%d", n)
			}
			b.Run(name, func(b *testing.B) {
				species := coretest.Species() // as BenchmarkStep
				for i := range species {
					species[i].Behavior.Density *= 3.3
				}
				s := New(coretest.NewFlat(), species, 1)
				env := envAt(1, 6)
				obs := make([]core.Observer, n)
				for i := range obs {
					p := core.V(woodPos.X+float32(i%3)*8, woodPos.Y, woodPos.Z+float32(i/3)*8)
					if spread {
						p = core.V(woodPos.X, woodPos.Y, woodPos.Z+float32(i)*1200)
					}
					obs[i] = idObs(uint32(i+1), p)
				}
				for i := 0; i < 600; i++ {
					s.StepShared(0.1, env, obs)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					dir := float32(1)
					if (i/2000)%2 == 1 {
						dir = -1
					}
					for k := range obs {
						obs[k].Pos.X += 0.1 * dir
						obs[k].Vel = core.V(dir, 0, 0)
						obs[k].Speed, obs[k].Move = 1, "walk"
					}
					s.StepShared(0.1, env, obs)
				}
				b.ReportMetric(float64(s.Count()), "birds")
			})
		}
	}
}

// The shared step on the real world and catalog: 1, 4 and 8 players strolling round
// the cabin (the world server's common case).
func BenchmarkStepSharedRealCabin(b *testing.B) {
	for _, n := range []int{1, 4, 8} {
		b.Run(fmt.Sprintf("players-%d", n), func(b *testing.B) {
			w, seed := realWorld("bench")
			s := New(w, species.All(), seed)
			c, _ := w.POI("cabin")
			env := envAt(1, 8)
			obs := make([]core.Observer, n)
			for i := range obs {
				p := c.Pos.Add(core.V(float32(i%3)*10-10, 0, float32(i/3)*10-10))
				p.Y = w.HeightAt(p.X, p.Z)
				obs[i] = idObs(uint32(i+1), p)
			}
			for i := 0; i < 300; i++ {
				s.StepShared(0.1, env, obs)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				dir := float32(1)
				if (i/1000)%2 == 1 {
					dir = -1
				}
				for k := range obs {
					obs[k].Pos.X += 0.1 * dir
					obs[k].Vel = core.V(dir, 0, 0)
					obs[k].Speed, obs[k].Move = 1, "walk"
				}
				s.StepShared(0.1, env, obs)
			}
			b.ReportMetric(float64(s.Count()), "birds")
		})
	}
}

// No popping with several players: nothing appears or vanishes within 60 m of
// anyone, or within 150 m in front of anyone, as the season turns, vagrants come
// and one of them walks off across the land (nopop_test.go's rule, for everyone).
func TestSharedNoPopping(t *testing.T) {
	if testing.Short() {
		t.Skip("real world")
	}
	_, w, _ := realSim(t, "nopop")
	cabin := cabinPos(t, w)
	run := func(name string, startDay int, hour, hours float32, walk bool) {
		t.Run(name, func(t *testing.T) {
			s, _, _ := realSim(t, "nopop")
			env := envAt(startDay, hour)
			obs := []core.Observer{stillObserver(w, cabin), stillObserver(w, cabin.Add(core.V(450, 0, 250)))}
			obs[0].ID, obs[1].ID = 1, 2
			s.StepShared(0.1, env, obs)
			prev := map[uint32]core.Vec3{}
			pops := 0
			steps := int(hours * 60 * 10 / 20)
			if walk {
				steps = 6000 // ten minutes, 1.7 km
			}
			for i := 0; i < steps; i++ {
				yaws := []float32{float32(i) * 0.002, -float32(i) * 0.003}
				if walk {
					a := float32(i) / float32(steps) * 2
					obs[1].Pos.X += 0.28 * cos32(a)
					obs[1].Pos.Z -= 0.28 * sin32(a)
					obs[1].Pos.Y = max32(w.HeightAt(obs[1].Pos.X, obs[1].Pos.Z), 0) + core.EyeHeight
					obs[1].Move, obs[1].Speed, obs[1].Still = "walk", 2.8, 0
					yaws[1] = heading(cos32(a), -sin32(a))
				}
				obs[0].Still += 0.1
				s.StepShared(0.1, env, obs)
				if !walk {
					env = advanceEnv(env, 20*0.1/60)
				}
				now := make(map[uint32]core.Vec3, len(prev))
				for j := range s.birds {
					if b := &s.birds[j]; b.alive {
						now[b.id] = b.pos
					}
				}
				if i > 0 {
					check := func(p core.Vec3, what string, id uint32) {
						for k, o := range obs {
							if popSeen(o.Pos, yaws[k], p) {
								pops++
								if pops <= 5 {
									t.Errorf("bird %d %s %.0f m from player %d", id, what, p.DistXZ(o.Pos), o.ID)
								}
							}
						}
					}
					for id, p := range now {
						if _, ok := prev[id]; !ok {
							check(p, "appeared", id)
						}
					}
					for id, p := range prev {
						if _, ok := now[id]; !ok {
							check(p, "vanished", id)
						}
					}
				}
				prev = now
			}
			t.Logf("%s: %d steps, %d pops, %d birds", name, steps, pops, s.Count())
		})
	}
	run("season change", 4, 18, 20, false)
	run("autumn vagrants", 9, 6, 30, false)
	run("walk", 1, 9, 10, true)
}
