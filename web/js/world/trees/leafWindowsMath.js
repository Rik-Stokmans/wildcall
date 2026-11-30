// Pure maths for the optic-axis and nest leaf windows (leafWindows.js, phase 3 [P2]):
// no three.js, unit-tested in leafWindowsMath.test.js.

export const MAX_NEST_WINDOWS = 4;
/** Metres within which a glassed nest gets a leaf window. */
export const NEST_WINDOW_RANGE = 40;

const DEG = Math.PI / 180;
/** Tools that look through glass: binoculars (and the scope) and the camera. */
const OPTIC_TOOLS = new Set(['binoculars', 'camera', 'scope']);

/**
 * The evidence cone half-angle (radians) for a vertical field of view in degrees: the
 * engine's min(3 deg + 0.4 x half-FOV, 12 deg) (internal/field/observe.go), so the
 * window opens exactly where the engine studies a bird or a nest.
 */
export function evidenceCone(fovDeg) {
  const half = ((Number(fovDeg) || 70) * DEG) / 2;
  return Math.min(3 * DEG + 0.4 * half, 12 * DEG);
}

/** Whether the tool in hand is a raised optic ({raised, active} = ctx.tools). */
export function opticRaised(tools) {
  return !!(tools && tools.raised && OPTIC_TOOLS.has(tools.active));
}

/**
 * Pure: the nests to open a window onto. cam = {x, y, z, fx, fy, fz (unit forward),
 * cone (rad)}; nests = [{x, y, z, size}]. Nests within `range` m whose direction lies
 * inside the cone, nearest the axis first, at most `max`. Returns [{nest, angle, dist}].
 */
export function pickNestWindows(nests, cam, range = NEST_WINDOW_RANGE, max = MAX_NEST_WINDOWS) {
  const out = [];
  for (const n of nests || []) {
    const dx = n.x - cam.x, dy = n.y - cam.y, dz = n.z - cam.z;
    const dist = Math.hypot(dx, dy, dz);
    if (!(dist > 0.2) || dist > range) continue;
    const c = (dx * cam.fx + dy * cam.fy + dz * cam.fz) / dist;
    const angle = Math.acos(Math.max(-1, Math.min(1, c)));
    if (angle > cam.cone) continue;
    out.push({ nest: n, angle, dist });
  }
  out.sort((a, b) => a.angle - b.angle || a.dist - b.dist);
  return out.slice(0, max);
}

/**
 * [R3] The lens cone for leaves: within `reach` m in front of a raised optic, leaf cards
 * inside the view's half-diagonal (a little generous) are cleared, so the glass never
 * fills with the magnified leaves of a bush the player stands in. Leaves only: trunks,
 * limbs and terrain stay. Writes {spread (radius growth per metre), reach (m), pad (m)}.
 */
export const LENS_LEAVES = Object.freeze({ reach: 3.5, pad: 0.3, widen: 1.3 });
export function lensLeaves(out, fovDeg, aspect) {
  const halfV = ((Number(fovDeg) || 70) * DEG) / 2;
  out.spread = Math.tan(halfV) * Math.hypot(1, Math.max(1, Number(aspect) || 1)) * LENS_LEAVES.widen;
  out.reach = LENS_LEAVES.reach;
  out.pad = LENS_LEAVES.pad;
  return out;
}

/** Mirror of the shader's lens cut (0..1) for a leaf point p (camera at cam, unit forward fwd). */
export function lensLeafCut(p, cam, fwd, lens, cardR = 0) {
  const lx = p[0] - cam[0], ly = p[1] - cam[1], lz = p[2] - cam[2];
  const s = lx * fwd[0] + ly * fwd[1] + lz * fwd[2];
  if (!(s > -cardR && s < lens.reach + cardR)) return 0;
  const d = Math.hypot(lx - fwd[0] * s, ly - fwd[1] * s, lz - fwd[2] * s) - cardR;
  const r = lens.pad + Math.max(s, 0) * lens.spread;
  const sm = (a, b, x) => { const t = Math.min(1, Math.max(0, (x - a) / (b - a))); return t * t * (3 - 2 * t); };
  return (1 - sm(r * 0.75, r, d)) * (1 - sm(lens.reach * 0.7, lens.reach + cardR, s));
}
