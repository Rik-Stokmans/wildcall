// [R1] Height words that do not flicker (Phase 3, round 8). A wren hopping about in a
// bush at eye height made the clue card flip between "a little below you" and "a little
// above you" on every call. A source keeps its word until the angle has left that
// word's band by a clear margin; to go from below to above it passes "at eye level".
import { elevationText } from './clues.js';

const DEG = Math.PI / 180;
/** Margin (rad) an angle must pass a band edge by before the word changes. */
export const ELEV_MARGIN = 4 * DEG;
// The bands elevationText uses, by word: [lo, hi] in radians (+ up).
const BANDS = {
  'at eye level': [-6 * DEG, 6 * DEG],
  'a little above you': [6 * DEG, 20 * DEG],
  'above you': [20 * DEG, 45 * DEG],
  'high above you': [45 * DEG, 90 * DEG],
  'a little below you': [-20 * DEG, -6 * DEG],
  'below you': [-45 * DEG, -20 * DEG],
  'right below you': [-90 * DEG, -45 * DEG],
};

const memo = new Map(); // source id -> last word
const MEMO_MAX = 200;

/** The height word for sound source `id`: elevationText with hysteresis. */
export function steadyElevationText(id, e, angle) {
  const word = elevationText(e, angle);
  const a = typeof angle === 'number' && Number.isFinite(angle) ? angle : null;
  if (id == null || id === '' || id === 0 || a == null) return word;
  const prev = memo.get(id);
  const band = prev && BANDS[prev];
  if (band && prev !== word && a >= band[0] - ELEV_MARGIN && a <= band[1] + ELEV_MARGIN) return prev;
  memo.delete(id);
  memo.set(id, word);
  if (memo.size > MEMO_MAX) memo.delete(memo.keys().next().value);
  return word;
}

/** Forget every remembered word (tests, a new adventure). */
export function resetSteadyElevation() { memo.clear(); }
