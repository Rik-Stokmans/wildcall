// Leaf windows (setting leafFade): the foliage must not bury a bird the engine considers
// visible. Like the grass parting around ground birds (groundCover.js gaps), leaf cards
// in a slim sight-line cone between the camera and a nearby bird are thinned out with a
// stable screen-space dither, so the bird sits in a small natural window in the leaves.
// Only leaf cards: trunks, limbs and terrain are never opened, and the window reaches
// only a few metres in front of the bird (its own crown) plus, at the player's end, a
// pinhole through the leaves within a few metres of the camera (the player parting the
// branches right in front of them; angular, 1.6x the bird's apparent size). Trees
// standing in between stay solid — a window, not a tunnel.
//
// Leaf cards are large (about a metre), so the window is cut per pixel: the vertex
// stage flags the cards that may overlap a window (a cheap broad test with the card's
// size), and only on those the fragment stage measures each pixel's distance from the
// sight line and dithers it away inside the cone (soft edge, so the leaf texture gives
// the hole a ragged, natural rim).
//
// The birds module (web/js/birds) owns the list: it writes up to MAX_LEAF_WINDOWS
// birds into these shared uniforms (no allocation) — A = body centre xyz + strength
// 0..1, B = radius at the bird, window depth, radius at the far end, depth of the
// camera-end pinhole (0 = none). The maths is
// mirrored by leafCut() in web/js/birds/visibility.js (unit-tested there); keep them
// in step.
//
// Phase 3 [P2], canopy findability and nests:
//   * Along the optic axis: while binoculars or the camera are raised, a bird window
//     whose bird lies inside the evidence cone around the view axis (the cone the
//     engine studies birds in) becomes a slim sight line all the way from the camera
//     (an angular cone, 2.1x the bird's size: the pinhole stretched to the bird), so a
//     thrush on a crown perch or a treecreeper on a trunk deep in a wood is not buried
//     by the crowns in front of it. Only for the bird being glassed; trunks, limbs and
//     terrain are still never opened.
//   * Nests: through raised optics, up to MAX_NEST_WINDOWS nests inside that cone
//     (within NEST_WINDOW_RANGE m) get the same slim sight line, stopping just in front
//     of the nest. The engine counts a nest in a bush as seen only in exactly this case
//     (internal/field/nest.go NestView), so "Nest found" means the player saw it.
//   updateOpticWindows(ctx, nests) writes both (called by the nests module each frame).
import * as THREE from 'three';
import { evidenceCone, opticRaised, pickNestWindows, MAX_NEST_WINDOWS, NEST_WINDOW_RANGE, lensLeaves, LENS_LEAVES } from './leafWindowsMath.js';

export { evidenceCone, opticRaised, pickNestWindows, MAX_NEST_WINDOWS, NEST_WINDOW_RANGE, lensLeaves, LENS_LEAVES };

const _lens = { spread: 0, reach: 0, pad: 0 };
function lensCone(v, fov, aspect) {
  lensLeaves(_lens, fov, aspect);
  v.set(_lens.spread, _lens.reach, _lens.pad, 0);
}

export const MAX_LEAF_WINDOWS = 12;

/** Live uniforms shared by every leaf material (main pass only). */
export const LEAF_WINDOWS = {
  uLeafWinA: { value: Array.from({ length: MAX_LEAF_WINDOWS }, () => new THREE.Vector4(0, -1e4, 0, 0)) },
  uLeafWinB: { value: Array.from({ length: MAX_LEAF_WINDOWS }, () => new THREE.Vector4(0.25, 2.2, 0.45, 0)) },
  uLeafWinN: { value: 0 },
  // [P2] optic axis: xyz = camera forward, w = cos(evidence cone); w <= 0 = no optic raised
  uLeafOptic: { value: new THREE.Vector4(0, 0, -1, 0) },
  // [P2] nest windows: xyz = nest centre, w = strength; B.x = nest radius
  uLeafNestA: { value: Array.from({ length: MAX_NEST_WINDOWS }, () => new THREE.Vector4(0, -1e4, 0, 0)) },
  uLeafNestB: { value: Array.from({ length: MAX_NEST_WINDOWS }, () => new THREE.Vector4(0.1, 0, 0, 0)) },
  uLeafNestN: { value: 0 },
  // [R3] the lens cone: leaves within a couple of metres in front of a raised optic are
  // cleared (they would fill the glass). x = lateral growth per metre, y = reach (m;
  // 0 = off), z = radius at the lens (m).
  uLeafLens: { value: new THREE.Vector4(0.5, 0, 0.3, 0) },
};

const UNIFORMS = /* glsl */`
uniform vec4 uLeafWinA[${MAX_LEAF_WINDOWS}];
uniform vec4 uLeafWinB[${MAX_LEAF_WINDOWS}];
uniform int uLeafWinN;
uniform vec4 uLeafOptic;
uniform vec4 uLeafNestA[${MAX_NEST_WINDOWS}];
uniform vec4 uLeafNestB[${MAX_NEST_WINDOWS}];
uniform int uLeafNestN;
uniform vec4 uLeafLens;
// Cut 0..1 of the windows at world point p; cardR widens the test by a card's half-size
// (vertex stage: "may this card overlap a window?"), 0 for an exact pixel; jit scales
// the radii per card (0.95..1.4: never below the bird itself) so the window's rim
// follows whole leaves, ragged and natural, instead of a clean dithered circle.
float leafWindowCut(vec3 p, float cardR, float jit) {
  float cut = 0.0;
  for (int i = 0; i < ${MAX_LEAF_WINDOWS}; i++) {
    if (i >= uLeafWinN) break;
    vec4 A = uLeafWinA[i];
    vec4 B = uLeafWinB[i];
    vec3 cb = A.xyz - cameraPosition;
    float L = length(cb);
    vec3 dir = cb / max(L, 1e-4);
    vec3 cp = p - cameraPosition;
    float s = dot(cp, dir);
    float ahead = L - s;
    float d = length(cp - dir * s) - cardR;
    // Glassed along the optic axis: the camera-end pinhole reaches all the way to the
    // window at the bird, a little wider, and opens fully.
    float nearD = B.w;
    float str = A.w;
    float widen = 1.6;
    if (uLeafOptic.w > 0.0 && dot(dir, uLeafOptic.xyz) >= uLeafOptic.w) {
      nearD = max(B.w, L - B.y * 0.5);
      str = 1.0;
      widen = 2.1;
    }
    if (ahead >= -0.1 - cardR && ahead <= B.y + cardR) {
      float u = clamp(ahead / B.y, 0.0, 1.0);
      float r = mix(B.x, max(B.z, B.x * 1.5), u) * jit;
      float f = (1.0 - smoothstep(r * 0.6, r, d)) * smoothstep(-0.1 - cardR, 0.05, ahead) * (1.0 - smoothstep(B.y * 0.8, B.y + cardR, ahead));
      cut = max(cut, f * str);
    }
    if (s > -cardR && s < nearD + cardR) {
      float rn = (max(s, 0.0) / max(L, 1e-4) * B.x * widen + 0.02) * jit;
      float fn = (1.0 - smoothstep(rn * 0.6, rn, d)) * (1.0 - smoothstep(nearD * 0.75, nearD + cardR, s));
      cut = max(cut, fn * str);
    }
  }
  // [R3] The lens cone: a raised optic never looks through the leaves right in front of
  // it (they would fill the glass, magnified and blurred). Leaf cards only.
  if (uLeafLens.y > 0.0) {
    vec3 lp = p - cameraPosition;
    float ls = dot(lp, uLeafOptic.xyz);
    if (ls > -cardR && ls < uLeafLens.y + cardR) {
      float ld = length(lp - uLeafOptic.xyz * ls) - cardR;
      float lr = (uLeafLens.z + max(ls, 0.0) * uLeafLens.x) * jit;
      float lf = (1.0 - smoothstep(lr * 0.75, lr, ld)) * (1.0 - smoothstep(uLeafLens.y * 0.7, uLeafLens.y + cardR, ls));
      cut = max(cut, lf);
    }
  }
  // Nests seen through raised optics: a slim sight line from the camera that stops just
  // in front of the nest (the leaves behind it stay).
  for (int j = 0; j < ${MAX_NEST_WINDOWS}; j++) {
    if (j >= uLeafNestN) break;
    vec4 NA = uLeafNestA[j];
    vec3 nb = NA.xyz - cameraPosition;
    float NL = length(nb);
    vec3 ndir = nb / max(NL, 1e-4);
    vec3 ncp = p - cameraPosition;
    float ns = dot(ncp, ndir);
    if (ns > -cardR && ns < NL + cardR) {
      float nd = length(ncp - ndir * ns) - cardR;
      float rn = (max(ns, 0.0) / max(NL, 1e-4) * uLeafNestB[j].x * 2.2 + 0.03) * jit;
      float stopAt = NL - uLeafNestB[j].x * 0.6;
      float fn = (1.0 - smoothstep(rn * 0.6, rn, nd)) * (1.0 - smoothstep(stopAt - 0.15, stopAt + cardR, ns));
      cut = max(cut, fn * NA.w);
    }
  }
  return cut;
}
`;

/** Vertex declarations (leaf cards only). */
export const LEAF_WINDOW_HEAD = /* glsl */`
#ifdef TREE_CARDS
${UNIFORMS}
varying float vLeafNear;
varying float vLeafJit;
varying vec3 vLeafW;
#endif
`;

/**
 * Vertex body, after the card offset was added to `transformed`: `wc` is the card's
 * world centre, `cardR` its half-size; writes the flag and this vertex's world position.
 */
export const LEAF_WINDOW_VERTEX = /* glsl */`
#ifdef TREE_CARDS
  vLeafNear = (uLeafWinN > 0 || uLeafNestN > 0 || uLeafLens.y > 0.0) ? leafWindowCut(wc, cardR, 1.4) : 0.0;
  vLeafJit = 0.95 + 0.45 * fract(aTree.w * 7.31);
  vLeafW = wv;
#endif
`;

/** Fragment declarations. */
export const LEAF_WINDOW_FRAG_HEAD = /* glsl */`
#ifdef TREE_CARDS
${UNIFORMS}
varying float vLeafNear;
varying float vLeafJit;
varying vec3 vLeafW;
#endif
`;

/** Fragment body: dither the pixel away inside a window (a different noise phase than the LOD cross-fade). */
export const LEAF_WINDOW_FRAG = /* glsl */`
#ifdef TREE_CARDS
  if (vLeafNear > 0.002) {
    float wCut = leafWindowCut(vLeafW, 0.0, vLeafJit);
    if (wCut > 0.002) {
      float wD = fract(52.9829189 * fract(dot(gl_FragCoord.xy + vec2(23.0, 41.0), vec2(0.06711056, 0.00583715))));
      if (wD < wCut) discard;
    }
  }
#endif
`;

/* ------------------------------------------------------------ optic windows (JS) */

const _pos = new THREE.Vector3();
const _fwd = new THREE.Vector3();
const _cam = { x: 0, y: 0, z: 0, fx: 0, fy: 0, fz: -1, cone: 0 };

/**
 * Per frame (the nests module calls it): the optic axis for glassed birds and the nest
 * windows. Off when no optic is raised or the leafFade setting is off.
 * @param ctx   client ctx (camera, tools, state.settings)
 * @param nests [{x, y, z, size}] the nests in the world
 */
/** Debug / audits: { off: true } switches the optic-axis and nest windows off (paired before/after audits). */
export const OPTIC_DEBUG = { off: false };

export function updateOpticWindows(ctx, nests) {
  const U = LEAF_WINDOWS;
  const cam = ctx?.camera;
  const on = !!cam && !OPTIC_DEBUG.off && ctx.state?.settings?.leafFade !== false && opticRaised(ctx.tools);
  if (!on) { U.uLeafOptic.value.w = 0; U.uLeafNestN.value = 0; U.uLeafLens.value.y = 0; return; }
  cam.updateMatrixWorld();
  _pos.setFromMatrixPosition(cam.matrixWorld);
  _fwd.set(0, 0, -1).transformDirection(cam.matrixWorld);
  const cone = evidenceCone(cam.fov);
  U.uLeafOptic.value.set(_fwd.x, _fwd.y, _fwd.z, Math.cos(cone));
  lensCone(U.uLeafLens.value, cam.fov, cam.aspect); // [R3]
  _cam.x = _pos.x; _cam.y = _pos.y; _cam.z = _pos.z;
  _cam.fx = _fwd.x; _cam.fy = _fwd.y; _cam.fz = _fwd.z; _cam.cone = cone;
  const pick = pickNestWindows(nests, _cam);
  for (let i = 0; i < pick.length; i++) {
    const n = pick[i].nest;
    U.uLeafNestA.value[i].set(n.x, n.y, n.z, 1);
    U.uLeafNestB.value[i].set(Math.max(0.08, (Number(n.size) || 0.12) * 0.6), 0, 0, 0);
  }
  U.uLeafNestN.value = pick.length;
}
