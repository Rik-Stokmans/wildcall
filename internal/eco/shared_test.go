package eco

import (
	"reflect"
	"testing"

	"github.com/Rik-Stokmans/wildcall/internal/core"
)

// The single-player path must not notice the shared world: Step(o) and
// StepShared([o]) are the same simulation (core.SharedEcosystem rule 1). Engineer A
// keeps this green while making StepShared truly multi-observer.
func TestStepSharedOneObserverIsStep(t *testing.T) {
	a, _ := newTestSim(11, nil)
	b, _ := newTestSim(11, nil)
	env := envAt(1, 7)
	obs := observerAt(woodPos)
	walk := obs
	walk.Speed, walk.Move = 2.2, "walk"
	var bufA, bufB []core.BirdState
	for tick := 0; tick < 600; tick++ {
		o := obs
		if tick%200 > 120 {
			o = walk
			o.Pos.X += float32(tick%200-120) * 0.22
		}
		ea := append([]core.EcoEvent(nil), a.Step(0.1, env, o)...)
		eb := append([]core.EcoEvent(nil), b.StepShared(0.1, env, []core.Observer{o})...)
		if !reflect.DeepEqual(ea, eb) {
			t.Fatalf("tick %d: events differ\nStep:       %+v\nStepShared: %+v", tick, ea, eb)
		}
		if !reflect.DeepEqual(a.Settled(), b.SettledFor(0)) {
			t.Fatalf("tick %d: settled differ", tick)
		}
	}
	bufA = a.Near(obs.Pos, 2000, bufA)
	bufB = b.Near(obs.Pos, 2000, bufB)
	if !reflect.DeepEqual(bufA, bufB) {
		t.Fatal("bird states differ after a minute")
	}
	// Nobody present: the same as Step with an absent observer.
	ea := append([]core.EcoEvent(nil), a.Step(0.1, env, core.Observer{})...)
	eb := append([]core.EcoEvent(nil), b.StepShared(0.1, env, nil)...)
	if !reflect.DeepEqual(ea, eb) {
		t.Fatal("events differ with no observer")
	}
}

// A flush is attributed to the observer who caused it.
func TestStepSharedAttributesFlushes(t *testing.T) {
	s, _ := newTestSim(5, nil)
	env := envAt(1, 9)
	o := observerAt(woodPos)
	o.ID = 3
	for tick := 0; tick < 50; tick++ {
		s.StepShared(0.1, env, []core.Observer{o})
	}
	o.Speed, o.Move, o.Noise = 6.5, "sprint", 1
	flushes := 0
	for tick := 0; tick < 600 && flushes == 0; tick++ {
		o.Pos.X += 0.65
		for _, e := range s.StepShared(0.1, env, []core.Observer{o}) {
			if e.Kind == core.EvFlush {
				flushes++
				if e.By != 3 {
					t.Fatalf("flush By %d, want 3", e.By)
				}
			}
		}
	}
	if flushes == 0 {
		t.Skip("no flush in this stretch of woodland (seed); nothing to check")
	}
}
