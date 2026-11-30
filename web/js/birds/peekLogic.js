// "It is right there but hidden" ([R3], round 8): the pure rules. No three.js, no DOM.
//
// A friend scanned a bush with binoculars for an hour and saw only leaves, although the
// wren they were following sat in it. Now, while binoculars or the camera are raised,
// the birds module picks ONE bird to care about — the voice being followed (Q), else a
// bird with a live clue card, nearest the middle of the glass — and a few times a second
// measures how much of it is really on screen (peek.js: the visibility audit's depth
// test, for that one bird only). When it lies inside the glass but stays hidden, the
// sighting card says so in plain words and what to do; after about a second of looking
// its leaf window opens fully, along the whole sight line (leaves only: never trunks,
// terrain or buildings). Birds the engine reports as hiding keep their cover.

import { ACT, FLAG, isAirborneAct } from './constants.js';

export const PEEK = Object.freeze({
  every: 0.25, // s between depth tests (4 Hz), only while an optic is raised
  range: 45, // m: farther birds are not "right there"
  hidden: 0.3, // visible share below which the bird counts as hidden
  showAfter: 0.6, // s hidden inside the glass before the card says so
  clearAfter: 0.5, // s visible again before the line goes
  openAfter: 1.0, // s of looking before the target's leaf window opens fully
  field: 0.92, // share of the glass (an ellipse in NDC) that counts as "in the field"
});

/** What hides it, in plain words, and what to do. */
export const PEEK_TEXT = Object.freeze({
  leaves: 'Something is moving behind those leaves – wait, or step to the side',
  grass: 'Something is moving in the grass – wait, or find a higher spot',
  solid: 'Something is moving behind that – step to the side',
  ground: 'Something is moving beyond that rise – find higher ground',
  hidden: 'Something is moving there, out of sight – wait, or step to the side',
});

/**
 * The card line for what blocks it: the world's clearPath hit ('trunk' | 'crown' |
 * 'ground' | null), how high the bird is above the ground and how high the eye is (m).
 * Grass is named only when both are low (crouched or lying in a meadow); a hit-less ray
 * otherwise gets the neutral line.
 */
export function peekKind(hit, heightAboveGround, eyeAboveGround = 1.6) {
  if (hit === 'trunk') return 'solid';
  if (hit === 'ground') return 'ground';
  if (hit === 'crown') return 'leaves';
  if (heightAboveGround >= 0.6) return 'leaves';
  return eyeAboveGround < 1.3 ? 'grass' : 'hidden';
}

/** Inside the glass: an ellipse in normalised device coordinates, in front of the lens. */
export function inField(ndcX, ndcY, ndcZ, share = PEEK.field) {
  if (!(ndcZ < 1 && ndcZ > -1)) return false;
  const a = ndcX / share, b = ndcY / share;
  return a * a + b * b <= 1;
}

/** May this bird be the one cared about (perched or on the ground, not tucked away)? */
export function peekable(act, flags) {
  return !isAirborneAct(act) && act !== ACT.HIDING;
}

/** Whether the engine is keeping it in cover (its leaf window stays shut). */
export function keepsCover(act, flags) {
  return act === ACT.HIDING || (flags & FLAG.HIDDEN) !== 0;
}

/**
 * The bird to care about among candidates [{id, field (bool), clue (bool), axis
 * (angle from the view axis, rad), dist}]: the followed voice when it is in the field,
 * else the in-field bird with a live clue nearest the view axis; 0 = none.
 */
export function pickTarget(cands, followId = 0) {
  let best = 0, bestA = Infinity;
  for (const c of cands || []) {
    if (!c || !c.field || !(c.dist <= PEEK.range)) continue;
    if (followId && c.id === followId) return c.id;
    if (!c.clue) continue;
    if (c.axis < bestA) { bestA = c.axis; best = c.id; }
  }
  return best;
}

/** A fresh peek state. */
export function createPeek() {
  return { id: 0, look: 0, hidden: 0, clear: 0, show: false, open: false, frac: 1 };
}

/**
 * Advance the peek state by dt seconds. `id` is the target (0 = none), `frac` its
 * measured visible share (NaN = not measured this step: keep the last), `field` whether
 * it lies inside the glass. Returns st (show: say it on the card; open: full window).
 */
export function stepPeek(st, id, field, frac, dt) {
  if (id !== st.id) { st.id = id; st.look = 0; st.hidden = 0; st.clear = 0; st.show = false; st.open = false; st.frac = 1; }
  if (!id || !field) {
    st.look = Math.max(0, st.look - dt * 2);
    st.hidden = 0; st.show = false;
    st.open = st.look >= PEEK.openAfter;
    return st;
  }
  st.look = Math.min(st.look + dt, PEEK.openAfter * 3);
  if (Number.isFinite(frac)) st.frac = frac;
  if (st.frac < PEEK.hidden) { st.hidden += dt; st.clear = 0; } else { st.clear += dt; st.hidden = 0; }
  if (!st.show && st.hidden >= PEEK.showAfter) st.show = true;
  if (st.show && st.clear >= PEEK.clearAfter) st.show = false;
  st.open = st.look >= PEEK.openAfter;
  return st;
}
