package world

import (
	"math"

	"github.com/Rik-Stokmans/wildcall/internal/core"
	"github.com/Rik-Stokmans/wildcall/internal/noise"
)

// Vegetation is scattered per chunk on three jittered lattices - trees (5.3 m),
// understory and ground decor (4 m), waterside reeds and lily pads (3.2 m) - with
// densities from the habitat and region type at each spot. It is a pure function
// of (seed, cx, cz) and the chunk's vertex grid, generated once for all LODs.

// LOD classes: the coarsest LOD that still shows an instance.
const (
	lodDecor = 0 // flowers, grass, ferns, mushrooms, logs, stumps, lily pads, driftwood
	lodMid   = 1 // shrubs, rocks, reeds
	lodTrees = 2 // trees and snags
)

// foliage is a soft occluder: a tree crown, a shrub or a reed clump, modelled as
// an axis-aligned ellipsoid.
type foliage struct {
	x, y, z float64 // centre
	rx, ry  float64 // horizontal / vertical semi-axes
	occ     float64 // occlusion added by a line through the centre
	cover   float64 // cover (0..1) directly under the centre
}

type vegSet struct {
	veg    []core.Veg
	lod    []uint8
	shapes []foliage
}

// treeShape is a vegetation kind's nominal geometry at scale 1.
type treeShape struct {
	height       float64
	crownY       float64 // crown centre as a fraction of height
	rx, ry       float64 // crown semi-axes in metres
	occ, cover   float64
	isTree, snag bool
}

// Tree crowns are open and layered (treemodel.go): a line through the middle of
// one is partly blocked, not walled off.
var shapes = [core.VegKindCount]treeShape{
	core.VegOak:        {height: 11, crownY: 0.64, rx: 3.7, ry: 3.1, occ: 0.3, cover: 0.85, isTree: true},
	core.VegAmberOak:   {height: 11, crownY: 0.64, rx: 3.7, ry: 3.1, occ: 0.3, cover: 0.8, isTree: true},
	core.VegBirch:      {height: 10, crownY: 0.66, rx: 2.5, ry: 3.0, occ: 0.26, cover: 0.7, isTree: true},
	core.VegAmberBirch: {height: 10, crownY: 0.66, rx: 2.5, ry: 3.0, occ: 0.26, cover: 0.65, isTree: true},
	core.VegPine:       {height: 14, crownY: 0.56, rx: 2.9, ry: 5.4, occ: 0.3, cover: 0.8, isTree: true},
	core.VegSnowPine:   {height: 14, crownY: 0.56, rx: 2.9, ry: 5.4, occ: 0.3, cover: 0.8, isTree: true},
	core.VegSnag:       {height: 8, snag: true},
	core.VegChestnut:   {height: 13, crownY: 0.62, rx: 4.6, ry: 3.6, occ: 0.33, cover: 0.85, isTree: true},
	// Forage bushes: soft occluders and shrub perches (nominal sizes at scale 1).
	core.VegBramble:      {height: 1.3, crownY: 0.5, rx: 1.1, ry: 0.65, occ: 0.25, cover: 0.75},
	core.VegElder:        {height: 3.4, crownY: 0.6, rx: 1.5, ry: 1.3, occ: 0.25, cover: 0.6},
	core.VegDogRose:      {height: 1.9, crownY: 0.55, rx: 1.0, ry: 0.85, occ: 0.2, cover: 0.55},
	core.VegHazel:        {height: 4.2, crownY: 0.55, rx: 1.8, ry: 1.8, occ: 0.28, cover: 0.65},
	core.VegSeaBuckthorn: {height: 2.2, crownY: 0.55, rx: 1.2, ry: 1.0, occ: 0.25, cover: 0.6},
	core.VegShrub:        {height: 1.6, crownY: 0.5, rx: 1.15, ry: 0.85, occ: 0.25, cover: 0.75},
	core.VegReeds:        {height: 2, crownY: 0.5, rx: 0.85, ry: 1.0, occ: 0.2, cover: 0.6},
}

func vegLOD(k core.VegKind) uint8 {
	switch {
	case k.IsTree():
		return lodTrees
	case k == core.VegShrub || k == core.VegRock || k == core.VegReeds || isForage(k):
		// Forage plants are in the lists at LOD 0 and 1 (contract §12).
		return lodMid
	}
	return lodDecor
}

func (w *World) vegetation(cx, cz int) *vegSet {
	return w.veg.get(chunkKey{cx, cz}, func() *vegSet { return w.buildVeg(cx, cz) })
}

type option struct {
	k core.VegKind
	p float64
}

func (w *World) buildVeg(cx, cz int) *vegSet {
	gr := w.grid(cx, cz)
	vs := &vegSet{veg: make([]core.Veg, 0, 320)}
	r := noise.NewRNG(noise.Hash2(uint64(w.seed)^0x7e6e7a, int64(cx), int64(cz)))
	bx, bz := float64(cx*core.ChunkSize), float64(cz*core.ChunkSize)

	add := func(k core.VegKind, x, y, z, scale float64) {
		// 252 = 42 x 6: the variant selects a tree model (variant % 6) uniformly.
		vs.veg = append(vs.veg, core.Veg{Kind: k, Variant: uint8(r.Intn(252)), Pos: vec(x, y, z), Scale: float32(scale), Rot: quantRot(r.Range(0, 2*math.Pi))})
		vs.lod = append(vs.lod, vegLOD(k))
	}
	lookup := func(x, z float64) (*gvert, float64) {
		fx, fz := gr.local(x, z)
		return &gr.v[gr.nearest(fx, fz)], gr.heightAt(fx, fz)
	}

	// Special instances: the Old Oak, stepping stones, landmark trees and rocks.
	inChunk := func(p core.Vec3) bool {
		return chunkOf(float64(p.X)) == cx && chunkOf(float64(p.Z)) == cz
	}
	for _, v := range w.hl.special {
		if inChunk(v.Pos) {
			v.Rot = quantRot(float64(v.Rot))
			vs.veg = append(vs.veg, v)
			vs.lod = append(vs.lod, vegLOD(v.Kind))
		}
	}
	for dz := -1; dz <= 1; dz++ {
		for dx := -1; dx <= 1; dx++ {
			c := w.cell(cellOf(bx+32)+dx, cellOf(bz+32)+dz)
			for _, v := range c.special {
				if inChunk(v.Pos) {
					fx, fz := gr.local(float64(v.Pos.X), float64(v.Pos.Z))
					v.Pos.Y = float32(gr.heightAt(fx, fz))
					v.Rot = quantRot(float64(v.Rot))
					vs.veg = append(vs.veg, v)
					vs.lod = append(vs.lod, vegLOD(v.Kind))
				}
			}
		}
	}

	// The home valley's guaranteed forage patches keep the trees off themselves.
	var home []core.Veg
	if hypot(bx+32, bz+32) < core.HomeRadius+150 {
		home = w.homeForage()
	}

	// --- trees -----------------------------------------------------------------
	const tn = 12
	ts := core.ChunkSize / float64(tn)
	young := false
	for j := 0; j < tn; j++ {
		for i := 0; i < tn; i++ {
			x := bx + (float64(i)+0.1+0.8*r.Float64())*ts
			z := bz + (float64(j)+0.1+0.8*r.Float64())*ts
			roll, pick, sc := r.Float64(), r.Float64(), r.Float64()
			v, h := lookup(x, z)
			p := treeDensity(v, h)
			if roll >= p || (home != nil && nearHomeForage(home, x, z, forageHomeKeep)) {
				continue
			}
			k, lo, hi := treeKind(core.RegionID(v.reg), core.Habitat(v.hab), v, pick)
			if treeBase(k) == core.VegPine && edgeNear(gr, x, z) > 0.2 {
				// No young, low-branched pines crowding a trail or a glade edge: the
				// trees that line them are mature, bare-stemmed ones.
				lo = math.Max(lo, 0.95)
				hi = math.Max(hi, lo)
				young = true
			}
			switch core.RegionID(v.reg) {
			case core.RegionWindpeak:
				// Stunted pines towards the treeline.
				f := 1 - 0.4*smoothstep(45, 95, h)
				lo, hi = lo*f, hi*f
			case core.RegionWhisperingCoast:
				// Salt-pruned, low trees close to the sea.
				f := 1 - 0.3*smoothstep(90, 25, float64(v.seaDist))
				lo, hi = lo*f, hi*f
			}
			add(k, x, h, z, lerp(lo, hi, sc))
			if young {
				young = false
				if last := &vs.veg[len(vs.veg)-1]; int(last.Variant)%core.TreeVariants == youngPine {
					last.Variant -= youngPine // the same seed's mature model
				}
			}
		}
	}
	// --- understory and ground decor ----------------------------------------------
	const un = 16
	us := core.ChunkSize / float64(un)
	var opts [10]option
	for j := 0; j < un; j++ {
		for i := 0; i < un; i++ {
			x := bx + (float64(i)+r.Float64())*us
			z := bz + (float64(j)+r.Float64())*us
			roll, sc := r.Float64(), r.Float64()
			v, h := lookup(x, z)
			if h < 0.05 || v.keep > 0.35 || v.trail > 0.2 {
				continue
			}
			n := groundOptions(v, h, opts[:0])
			thinUnderstorey(n, v, gr, x, z)
			for _, o := range n {
				if roll < o.p {
					if home != nil && nearHomeForage(home, x, z, 1.1) {
						break
					}
					if solidDecor(o.k) && (float64(v.slope) > steepSolid || gridSlope(gr, x, z) > steepSolid) {
						break // [P7] no boulders or bushes stuck to a cliff face
					}
					lo, hi := decorScale(o.k)
					add(o.k, x, h, z, lerp(lo, hi, sc))
					break
				}
				roll -= o.p
			}
		}
	}
	// --- waterside: reeds and lily pads ----------------------------------------
	const wn = 20
	ws := core.ChunkSize / float64(wn)
	for j := 0; j < wn; j++ {
		for i := 0; i < wn; i++ {
			x := bx + (float64(i)+r.Float64())*ws
			z := bz + (float64(j)+r.Float64())*ws
			roll, sc := r.Float64(), r.Float64()
			v, h := lookup(x, z)
			if v.keep > 0.35 || v.flags&(vfSea|vfIce) != 0 || v.reg == uint8(core.RegionNone) {
				continue
			}
			marsh := v.reg == uint8(core.RegionMurmurMarsh)
			calm := marsh || v.pond > 0 || v.flags&vfFlowing == 0
			wet := marsh || v.pond > 0 || v.hab == uint8(core.HabRiver) || v.hab == uint8(core.HabMarsh)
			switch {
			case wet && h > -0.55 && h < 0.55:
				p := 0.42
				if marsh {
					p = 0.6
				}
				if v.reg == uint8(core.RegionFrostveil) || v.reg == uint8(core.RegionWindpeak) {
					p *= 0.4
				}
				if roll < p {
					add(core.VegReeds, x, h, z, lerp(0.75, 1.3, sc))
				}
			case calm && h <= -0.3 && h > -1.6 && (marsh || v.pond > 0 || v.hab == uint8(core.HabRiver)):
				if roll < 0.16 {
					add(core.VegLilyPads, x, 0, z, lerp(0.7, 1.3, sc))
				}
			}
		}
	}

	// --- forage plants (last, so their indices never move other records) -------
	w.placeForage(cx, cz, gr, vs, home)

	// Foliage shapes for occlusion and cover: tree crowns from their models.
	for i := range vs.veg {
		v := &vs.veg[i]
		sh := shapes[v.Kind]
		if sh.rx == 0 {
			continue
		}
		s := float64(v.Scale)
		if v.Kind.IsTree() {
			m := treeModelFor(v.Kind, v.Variant)
			x := instanceXform(v)
			c := x.apply(m.crown)
			vs.shapes = append(vs.shapes, foliage{
				x: c.x, y: c.y, z: c.z,
				rx: math.Min(m.crownR*s, occReach), ry: m.crownH * s, occ: sh.occ, cover: sh.cover,
			})
			continue
		}
		vs.shapes = append(vs.shapes, foliage{
			x: float64(v.Pos.X), y: float64(v.Pos.Y) + sh.height*sh.crownY*s, z: float64(v.Pos.Z),
			rx: sh.rx * s, ry: sh.ry * s, occ: sh.occ, cover: sh.cover,
		})
	}
	return vs
}

// youngPine is the pine model variant that is a young, low-branched tree.
const youngPine = 5

// edgeNear is how strongly (0..1) the spot lies beside a trail, a pad or a glade:
// the vegetation-clearing weights sampled 5 m around it (within the chunk's grid).
func edgeNear(gr *grid, x, z float64) float64 {
	e := 0.0
	for k := 0; k < 8; k++ {
		a := float64(k) * math.Pi / 4
		fx, fz := gr.local(x+5*math.Sin(a), z+5*math.Cos(a))
		v := &gr.v[gr.nearest(fx, fz)]
		e = math.Max(e, math.Max(float64(v.keep), math.Max(float64(v.trail), smoothstep(0.3, 0.6, float64(v.clear)))))
	}
	return e
}

// thinUnderstorey keeps the woods airy: the shrub layer of woodland and conifer
// forest is about a third thinner than its full density, and thinner again along
// trails and glade edges, so the player can see in between the trunks. Thickets,
// the fern hollow and the home dressing keep their full density - dense patches
// are features, not everywhere.
func thinUnderstorey(o []option, v *gvert, gr *grid, x, z float64) {
	hab := core.Habitat(v.hab)
	if hab != core.HabWoodland && hab != core.HabConifer {
		return
	}
	f := 0.64
	if e := edgeNear(gr, x, z); e > 0 {
		f *= 1 - 0.45*e
	}
	keep := math.Max(smoothstep(0.25, 0.5, float64(v.thicket)), smoothstep(0.1, 0.4, float64(v.fern)))
	f = lerp(f, 1, keep)
	for i := range o {
		if o[i].k == core.VegShrub {
			o[i].p *= f
		}
	}
}

// treeDensity is the chance that a tree-lattice cell holds a tree.
func treeDensity(v *gvert, h float64) float64 {
	if h < 0.5 || v.slope > 0.85 || v.keep > 0.15 || v.trail > 0.05 || v.flags&vfIce != 0 {
		return 0
	}
	reg := core.RegionID(v.reg)
	var p float64
	switch core.Habitat(v.hab) {
	case core.HabWoodland:
		p = 0.72 // a high wood with room between the trunks
	case core.HabConifer:
		p = 0.74
		if reg == core.RegionFrostveil || reg == core.RegionWindpeak {
			p = 0.55
		}
	case core.HabShrub:
		p = 0.16
	case core.HabMeadow:
		p = 0.035
		if reg == core.RegionWhisperingCoast {
			p = 0.02
		}
	case core.HabMarsh:
		if h > 0.9 {
			p = 0.06
		}
	case core.HabRiver:
		if h > 0.7 {
			p = 0.22
		}
	case core.HabAlpine:
		p = 0.05 * (1 - smoothstep(80, 130, h))
	case core.HabSnow:
		p = 0.04
	}
	// Clearings thin the trees out smoothly, the fern hollow keeps a few.
	p *= 1 - 0.9*smoothstep(0.35, 0.6, float64(v.clear))
	p *= 1 - 0.95*float64(v.meadow)
	p *= 1 - 0.7*float64(v.fern)
	p *= 1 - smoothstep(0.55, 0.85, float64(v.slope))
	return p
}

// treeKind picks a tree species and scale range for a region and habitat.
func treeKind(reg core.RegionID, hab core.Habitat, v *gvert, u float64) (core.VegKind, float64, float64) {
	switch reg {
	case core.RegionAmberwood:
		switch {
		case hab == core.HabConifer && u < 0.7, u < 0.08:
			return core.VegPine, 0.88, 1.2
		case u < 0.15:
			return core.VegSnag, 0.8, 1.15
		case u < 0.21 && hab == core.HabWoodland:
			// Sweet chestnuts among the oaks (forage: nuts in autumn).
			return core.VegChestnut, 0.9, 1.2
		case u < 0.62:
			return core.VegAmberOak, 0.88, 1.3
		}
		return core.VegAmberBirch, 0.88, 1.2
	case core.RegionFrostveil:
		if u < 0.06 {
			return core.VegSnag, 0.7, 1.0
		}
		return core.VegSnowPine, 0.7, 1.15
	case core.RegionWindpeak:
		if u < 0.14 {
			return core.VegSnag, 0.6, 0.95
		}
		return core.VegPine, 0.6, 1.0
	case core.RegionWhisperingCoast:
		switch {
		case u < 0.1:
			return core.VegSnag, 0.6, 0.9
		case u < 0.6:
			return core.VegPine, 0.6, 0.95
		}
		return core.VegOak, 0.6, 0.9
	case core.RegionMurmurMarsh:
		// Wet carr: grey drowned snags among a few birches, the odd stunted oak.
		switch {
		case u < 0.45:
			return core.VegSnag, 0.6, 1.0
		case u < 0.9:
			return core.VegBirch, 0.6, 0.9
		}
		return core.VegOak, 0.6, 0.8
	}
	// Greenhollow Woods.
	if hab == core.HabConifer || v.conifer > 0.45 {
		switch {
		case u < 0.84:
			return core.VegPine, 0.88, 1.25
		case u < 0.94:
			return core.VegBirch, 0.85, 1.1
		}
		return core.VegSnag, 0.8, 1.1
	}
	switch {
	case u < 0.56:
		return core.VegOak, 0.88, 1.3
	case u < 0.84:
		return core.VegBirch, 0.88, 1.2
	case u < 0.93:
		return core.VegPine, 0.88, 1.2
	}
	return core.VegSnag, 0.75, 1.1
}

// groundOptions lists the understory kinds possible at a vertex with their
// per-lattice-cell probabilities (the remainder is bare ground).
func groundOptions(v *gvert, h float64, o []option) []option {
	reg := core.RegionID(v.reg)
	frost := reg == core.RegionFrostveil
	amber := reg == core.RegionAmberwood
	switch core.Habitat(v.hab) {
	case core.HabWoodland:
		mush := 0.05
		if amber {
			mush = 0.1
		}
		o = append(o, option{core.VegShrub, 0.15}, option{core.VegFern, 0.2}, option{core.VegMushroom, mush},
			option{core.VegLog, 0.035}, option{core.VegStump, 0.035}, option{core.VegRock, 0.025},
			option{core.VegGrassTuft, 0.05}, option{core.VegFlowers, 0.02})
	case core.HabConifer:
		if frost {
			o = append(o, option{core.VegRock, 0.06}, option{core.VegShrub, 0.03}, option{core.VegLog, 0.03})
			break
		}
		o = append(o, option{core.VegFern, 0.1}, option{core.VegShrub, 0.08}, option{core.VegMushroom, 0.05},
			option{core.VegLog, 0.05}, option{core.VegStump, 0.04}, option{core.VegRock, 0.05})
	case core.HabShrub:
		if reg == core.RegionMurmurMarsh {
			// Marsh hummocks: scattered sallow bushes in the reeds.
			o = append(o, option{core.VegShrub, 0.26}, option{core.VegReeds, 0.1}, option{core.VegGrassTuft, 0.1})
			break
		}
		fern := 0.25 + 0.4*float64(v.fern)
		o = append(o, option{core.VegShrub, 0.5 - 0.2*float64(v.fern)}, option{core.VegFern, fern}, option{core.VegMushroom, 0.03})
	case core.HabMeadow:
		if reg == core.RegionWhisperingCoast {
			o = append(o, option{core.VegGrassTuft, 0.4}, option{core.VegFlowers, 0.1}, option{core.VegShrub, 0.05}, option{core.VegRock, 0.03})
			break
		}
		o = append(o, option{core.VegGrassTuft, 0.36}, option{core.VegFlowers, 0.3}, option{core.VegShrub, 0.04}, option{core.VegRock, 0.02})
	case core.HabRiver:
		if h < 0.9 {
			break // the waterside pass handles the wet margin
		}
		o = append(o, option{core.VegGrassTuft, 0.22}, option{core.VegShrub, 0.1}, option{core.VegFlowers, 0.05}, option{core.VegRock, 0.04})
	case core.HabMarsh:
		// Reed clumps with cattails across the flats (the client's ground cover grows
		// the reedbed around them), fewer bushes.
		reeds := 0.0
		if h < 1.3 {
			reeds = 0.14
		}
		o = append(o, option{core.VegReeds, reeds}, option{core.VegGrassTuft, 0.12}, option{core.VegShrub, 0.025})
	case core.HabAlpine:
		o = append(o, option{core.VegRock, 0.18 + 0.2*float64(v.rock)}, option{core.VegGrassTuft, 0.15}, option{core.VegShrub, 0.03}, option{core.VegFlowers, 0.02})
	case core.HabCliff:
		o = append(o, option{core.VegRock, 0.12})
	case core.HabBeach:
		if v.seaDist < 40 {
			o = append(o, option{core.VegDriftwood, 0.07}, option{core.VegRock, 0.05}) // [P7] more rocks on the strand for shore birds to stand on
		} else {
			o = append(o, option{core.VegGrassTuft, 0.12}, option{core.VegDriftwood, 0.015})
		}
	case core.HabSnow:
		o = append(o, option{core.VegRock, 0.05}, option{core.VegShrub, 0.015})
	}
	if frost {
		// No flowers or ferns under the snow.
		for i := range o {
			if o[i].k == core.VegFlowers || o[i].k == core.VegFern || o[i].k == core.VegMushroom {
				o[i].k = core.VegRock
				o[i].p *= 0.2
			}
		}
	}
	return o
}

// steepSolid is the slope (rise over run) beyond which no rock, bush, log or stump
// is placed: the ground normal's y is then below 0.6.
const steepSolid = 1.33

// gridSlope is the ground's slope (rise over run) at a point, from the chunk grid's
// interpolated heights 1 m either side.
func gridSlope(gr *grid, x, z float64) float64 {
	h := func(x, z float64) float64 { fx, fz := gr.local(x, z); return gr.heightAt(fx, fz) }
	return hypot(h(x+1, z)-h(x-1, z), h(x, z+1)-h(x, z-1)) / 2
}

// solidDecor reports the understory kinds that would hang off a cliff face.
func solidDecor(k core.VegKind) bool {
	switch k {
	case core.VegRock, core.VegShrub, core.VegLog, core.VegStump, core.VegDriftwood:
		return true
	}
	return false
}

// decorScale is the scale range of an understory kind.
func decorScale(k core.VegKind) (float64, float64) {
	switch k {
	case core.VegShrub:
		return 0.7, 1.35
	case core.VegRock:
		return 0.5, 1.4
	case core.VegLog:
		return 0.8, 1.3
	case core.VegFern:
		return 0.7, 1.3
	}
	return 0.75, 1.25
}
