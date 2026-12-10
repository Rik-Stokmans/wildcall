package main

import (
	"math"
	"math/rand/v2"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/proto"
)

// Eye heights above the feet by stance (m), roughly the client's.
const (
	eyeStand  = core.EyeHeight
	eyeCrouch = 1.1
	eyeSit    = 0.95
	eyeProne  = 0.4
)

// Speeds (m/s).
const (
	walkSpeed = 1.4
	runSpeed  = 3.6
)

// rest kinds.
const (
	restStand = iota
	restSit
	restCrouch
	restProne
)

// walker moves one bot like a quiet birder: walk (sometimes run) to a spot near its
// patch, then stand, sit, crouch or lie there a while, sometimes with binoculars up.
type walker struct {
	rng    *rand.Rand
	ground func(x, z float32) float32

	centre core.Vec3 // middle of the bot's patch (feet)
	radius float32   // how far from the centre it wanders
	still  bool      // -walk still: never walks

	feet   core.Vec3
	yaw    float32
	target core.Vec3
	moving bool
	run    bool
	rest   int     // rest kind while not moving
	wait   float32 // s left of the rest
	quiet  float32 // s motionless
	binos  bool
}

// newWalker places a bot: "cabin" and "still" around the spawn in front of the cabin,
// "spread" on its own patch on a widening golden-angle spiral (up to ~1 km out), so
// the bots' interest areas overlap less and the server sends the most.
func newWalker(mode string, idx int, spawn core.Vec3, yaw float32, rng *rand.Rand, ground func(x, z float32) float32) walker {
	w := walker{rng: rng, ground: ground, centre: spawn, radius: 40, yaw: yaw}
	switch mode {
	case "still":
		w.radius, w.still = 6, true
	case "spread":
		a := float64(idx) * 2.39996
		r := 150 + 110*float64(idx%8)
		w.centre = core.V(spawn.X+float32(r*math.Sin(a)), 0, spawn.Z-float32(r*math.Cos(a)))
		w.radius = 30
	}
	w.feet = w.pick()
	w.target = w.feet
	w.wait = 1 + rng.Float32()*3
	return w
}

// pick chooses a dry spot within the patch (feet on the ground).
func (w *walker) pick() core.Vec3 {
	var p core.Vec3
	for try := 0; try < 12; try++ {
		a := w.rng.Float64() * 2 * math.Pi
		r := w.radius * float32(math.Sqrt(w.rng.Float64()))
		p = core.V(w.centre.X+r*float32(math.Sin(a)), 0, w.centre.Z-r*float32(math.Cos(a)))
		p.Y = w.ground(p.X, p.Z)
		if p.Y > 0.2 { // not in the sea or a lake
			return p
		}
	}
	p.Y = max(p.Y, 0)
	return p
}

func (w *walker) resting() bool { return !w.moving }

// step advances the bot by dt seconds and returns its obs.
func (w *walker) step(dt float32) proto.LinkObs {
	if dt <= 0 || dt > 1 {
		dt = 0.1
	}
	var vel core.Vec3
	speed := float32(0)
	if w.moving {
		speed = walkSpeed
		if w.run {
			speed = runSpeed
		}
		d := core.V(w.target.X-w.feet.X, 0, w.target.Z-w.feet.Z)
		dist := float32(math.Hypot(float64(d.X), float64(d.Z)))
		if dist <= speed*dt {
			w.feet = w.target
			w.moving = false
			w.startRest()
		} else {
			dir := d.Scale(1 / dist)
			w.yaw = core.HeadingTo(w.feet, w.target)
			w.feet = w.feet.Add(dir.Scale(speed * dt))
			w.feet.Y = w.ground(w.feet.X, w.feet.Z)
			vel = dir.Scale(speed)
		}
		w.quiet = 0
	} else {
		w.wait -= dt
		w.quiet += dt
		if w.wait <= 0 {
			if w.still {
				w.startRest()
			} else {
				w.target = w.pick()
				w.moving, w.run = true, w.rng.Float32() < 0.15
				w.binos = false
			}
		}
	}
	return w.obs(vel, speed)
}

func (w *walker) startRest() {
	switch r := w.rng.Float32(); {
	case r < 0.4:
		w.rest, w.wait = restSit, 10+w.rng.Float32()*20
	case r < 0.6:
		w.rest, w.wait = restCrouch, 5+w.rng.Float32()*10
	case r < 0.65:
		w.rest, w.wait = restProne, 8+w.rng.Float32()*10
	default:
		w.rest, w.wait = restStand, 2+w.rng.Float32()*4
	}
	w.binos = w.rest != restProne && w.rng.Float32() < 0.5
}

func (w *walker) obs(vel core.Vec3, speed float32) proto.LinkObs {
	o := proto.LinkObs{
		Present: true,
		X:       w.feet.X, Z: w.feet.Z, FY: w.feet.Y,
		VX: vel.X, VY: vel.Y, VZ: vel.Z, Speed: speed,
		Stealth: 1, CrouchBonus: 1, Settle: 1, Familiarity: 1,
		Yaw: w.yaw, Tool: "none",
	}
	eye := float32(eyeStand)
	switch {
	case w.moving && w.run:
		o.Move = "run"
		o.Noise = 0.15
	case w.moving:
		o.Move = "walk"
	default:
		o.Move, o.Still = "still", w.quiet
		switch w.rest {
		case restSit:
			o.Sit, eye = true, eyeSit
		case restCrouch:
			o.Crouch, eye = true, eyeCrouch
		case restProne:
			o.Prone, eye = true, eyeProne
		}
		if w.binos {
			o.Tool, o.Raised, o.Pitch = "binoculars", true, 0.15
		}
	}
	o.Y = w.feet.Y + eye
	return o
}

// seedSpot is two metres in front of the bot, on the ground (the engine's seedSpot).
func (w *walker) seedSpot() core.Vec3 {
	p := w.feet.Add(core.HeadingDir(w.yaw).Scale(2))
	p.Y = w.ground(p.X, p.Z)
	if p.Y < 0 {
		return w.feet
	}
	return p
}
