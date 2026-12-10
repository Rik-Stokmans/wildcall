package eco

import (
	"fmt"
	"hash"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// The single-player path, pinned (multiplayer round, part A). The shared ecosystem
// rewrote how the Sim looks at its observer(s); with one observer it must do exactly
// what it did before. These scenarios were run on the code from before the change
// and their digests written to testdata/single_golden_<arch>.txt; every later build
// must reproduce them bit for bit. Floating point may fuse differently on another
// architecture, so a digest is only checked on the architecture that wrote it.
//
// Regenerate (only when single-player behaviour is meant to change):
//
//	WILDCALL_ECO_GOLDEN=write go test ./internal/eco -run TestSinglePathGolden

type goldenRun struct {
	name string
	run  func(t *testing.T, h hash.Hash64) // feeds the trace into h
}

// stepFn is how a scenario steps the sim: Step, or StepShared with one observer.
type stepFn func(s *Sim, dt float32, env core.Env, o core.Observer) []core.EcoEvent

func viaStep(s *Sim, dt float32, env core.Env, o core.Observer) []core.EcoEvent {
	return s.Step(dt, env, o)
}

func hashF(h hash.Hash64, v float32) {
	var b [4]byte
	u := math.Float32bits(v)
	b[0], b[1], b[2], b[3] = byte(u), byte(u>>8), byte(u>>16), byte(u>>24)
	h.Write(b[:])
}

func hashU(h hash.Hash64, v uint64) {
	var b [8]byte
	for i := range b {
		b[i] = byte(v >> (8 * i))
	}
	h.Write(b[:])
}

func hashV(h hash.Hash64, v core.Vec3) { hashF(h, v.X); hashF(h, v.Y); hashF(h, v.Z) }

func hashEvents(h hash.Hash64, evs []core.EcoEvent) {
	hashU(h, uint64(len(evs)))
	for _, e := range evs {
		hashU(h, uint64(e.Kind))
		hashU(h, uint64(e.Bird))
		hashU(h, uint64(e.Species))
		hashU(h, uint64(e.Call))
		hashU(h, uint64(e.Repeats))
		hashV(h, e.Pos)
		hashV(h, e.From)
		hashV(h, e.To)
		hashF(h, e.Dur)
	}
}

// hashBirds hashes every live bird's public state and the inner state that drives it.
func hashBirds(h hash.Hash64, s *Sim) {
	hashU(h, uint64(s.count))
	for i := range s.birds {
		b := &s.birds[i]
		if !b.alive {
			continue
		}
		st := b.state()
		hashU(h, uint64(st.ID)<<32|uint64(st.Species)<<16|uint64(st.Act)<<8|uint64(st.Flags))
		hashV(h, st.Pos)
		hashF(h, st.Yaw)
		hashF(h, st.Speed)
		hashF(h, st.Cover)
		hashF(h, b.fear)
		hashF(h, b.habit)
		hashF(h, b.watch)
		hashF(h, b.timer)
		hashU(h, uint64(b.mode)<<8|uint64(st.Perch))
	}
	hashU(h, uint64(len(s.lures)))
	for _, l := range s.lures {
		hashU(h, uint64(l.id)<<8|uint64(l.visitors))
		hashF(h, l.ttl)
		hashF(h, l.food)
		hashF(h, l.next)
	}
}

// stroll is a scripted visit: walk in, stop, sit, creep, sprint at birds, make a
// noise, scatter seed, leave for a while and come back.
func stroll(t *testing.T, h hash.Hash64, s *Sim, start core.Vec3, ticks int, step stepFn) {
	t.Helper()
	env := envAt(2, 5.5)
	o := observerAt(start)
	for tick := 0; tick < ticks; tick++ {
		env = advanceEnv(env, 0.1/60) // one in-game minute per real second
		o.Speed, o.Move, o.Vel, o.Crouch, o.Sitting, o.Prone, o.Noise = 0, "still", core.Vec3{}, false, false, false, 0
		o.Present = true
		phase := tick % 1200
		switch {
		case phase < 200: // walk east
			o.Speed, o.Move, o.Vel = 1.4, "walk", core.V(1.4, 0, 0)
			o.Pos.X += 0.14
			o.Still = 0
		case phase < 450: // sit
			o.Sitting = true
			o.Still += 0.1
		case phase < 520: // creep north
			o.Crouch, o.Speed, o.Move, o.Vel = true, 0.8, "crouch", core.V(0, 0, -0.8)
			o.Pos.Z -= 0.08
			o.Still = 0
		case phase < 600: // stand still, then a noise
			o.Still += 0.1
			if phase == 590 {
				o.Noise = 0.8
			}
		case phase < 680: // sprint west
			o.Speed, o.Move, o.Vel = 6, "sprint", core.V(-6, 0, 0)
			o.Pos.X -= 0.6
			o.Still = 0
		case phase < 700: // scatter seed, then back off
			if phase == 680 {
				s.AddLure(core.Lure{Pos: core.V(o.Pos.X+2, 0, o.Pos.Z), Radius: 80, TTL: 600, Kind: "seed"})
			}
			o.Speed, o.Move, o.Vel = 1.4, "walk", core.V(-1.4, 0, 0)
			o.Pos.X -= 0.14
		case phase < 900: // crouch and wait for the seed visitors
			o.Crouch = true
			o.Still += 0.1
		case phase < 1000: // prone, crawling
			o.Prone, o.Speed, o.Move, o.Vel = true, 0.3, "crawl", core.V(0, 0, 0.3)
			o.Pos.Z += 0.03
		case phase < 1100: // gone (a screen, a loading pause)
			o.Present = false
		default: // run back south
			o.Speed, o.Move, o.Vel = 4, "run", core.V(0, 0, 4)
			o.Pos.Z += 0.4
		}
		evs := step(s, 0.1, env, o)
		hashEvents(h, evs)
		set := append([]uint32(nil), s.Settled()...)
		sort.Slice(set, func(i, j int) bool { return set[i] < set[j] })
		for _, id := range set {
			hashU(h, uint64(id))
		}
		if tick%10 == 0 {
			hashBirds(h, s)
		}
	}
}

func goldenRuns(step stepFn) []goldenRun {
	return []goldenRun{
		{"fixture-wood", func(t *testing.T, h hash.Hash64) {
			s, _ := newTestSim(11, nil)
			stroll(t, h, s, woodPos, 6000, step)
		}},
		{"extra-species", func(t *testing.T, h hash.Hash64) {
			s, _ := newTestSim(3, extraSpecies())
			stroll(t, h, s, woodPos, 6000, step)
		}},
		{"circuit", func(t *testing.T, h hash.Hash64) {
			s, _ := newTestSim(5, nil)
			posts := []core.Perch{
				{Pos: core.V(woodPos.X+20, 3, woodPos.Z), Kind: core.PerchShrub, Cover: 0.2},
				{Pos: core.V(woodPos.X+32, 2.5, woodPos.Z+8), Kind: core.PerchShrub, Cover: 0.2},
				{Pos: core.V(woodPos.X+26, 3.2, woodPos.Z-10), Kind: core.PerchBranch, Cover: 0.1},
			}
			s.AddCircuit(Circuit{Species: spWren, Key: 42, Posts: posts})
			stroll(t, h, s, woodPos, 3000, step)
		}},
		{"long-walk", func(t *testing.T, h hash.Hash64) {
			s, _ := newTestSim(7, nil)
			env := envAt(9, 7)
			o := observerAt(core.V(0, 5, 0))
			o.Speed, o.Move, o.Vel = 5, "run", core.V(3, 0, 4)
			for tick := 0; tick < 4000; tick++ {
				o.Pos.X += 0.3
				o.Pos.Z += 0.4
				hashEvents(h, step(s, 0.1, env, o))
				if tick%20 == 0 {
					hashBirds(h, s)
				}
			}
		}},
		{"real-cabin", func(t *testing.T, h hash.Hash64) {
			s, w, _ := realSim(t, "golden")
			stroll(t, h, s, cabinPos(t, w), 2500, step)
		}},
	}
}

// viaShared steps through StepShared with the one observer and an absent second
// one: the shared entry point with one present observer is the single-player path.
func viaShared(s *Sim, dt float32, env core.Env, o core.Observer) []core.EcoEvent {
	o.ID = 0
	return s.StepShared(dt, env, []core.Observer{{ID: 9}, o})
}

func goldenFile() string {
	return filepath.Join("testdata", "single_golden_"+runtime.GOARCH+".txt")
}

func TestSinglePathGolden(t *testing.T) {
	if testing.Short() {
		t.Skip("long run")
	}
	got := map[string]string{}
	var lines []string
	for _, r := range goldenRuns(viaStep) {
		h := fnv.New64a()
		r.run(t, h)
		got[r.name] = fmt.Sprintf("%016x", h.Sum64())
		lines = append(lines, r.name+" "+got[r.name])
	}
	// The same runs through StepShared with one present observer give the same trace
	// on every architecture.
	for _, r := range goldenRuns(viaShared) {
		h := fnv.New64a()
		r.run(t, h)
		if d := fmt.Sprintf("%016x", h.Sum64()); d != got[r.name] {
			t.Errorf("%s: StepShared with one observer %s, Step %s", r.name, d, got[r.name])
		}
	}
	if os.Getenv("WILDCALL_ECO_GOLDEN") == "write" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenFile(), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %s", goldenFile())
		return
	}
	data, err := os.ReadFile(goldenFile())
	if err != nil {
		t.Skipf("no golden digests for %s (%v)", runtime.GOARCH, err)
	}
	for _, ln := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		f := strings.Fields(ln)
		if len(f) != 2 {
			continue
		}
		if got[f[0]] != f[1] {
			t.Errorf("%s: single-player trace %s, want %s (the one-observer path changed)", f[0], got[f[0]], f[1])
		}
	}
}
