// Pure view-model for the observation readout (net:sighting). Never reveals a species
// unless sighting.known is set by the server.

const BLOCKED = { foliage: 'foliage', distance: 'too far', dark: 'too dark', rain: 'rain', motion: 'movement' };
/** What to do instead of "too far" when the bird is only far for the naked eye. */
export const RAISE_BINOCULARS = 'Raise binoculars (1, hold right mouse)';
/**
 * The word for what blocks the view. With no optic raised (`optic === false`), a bird
 * that is too far for the naked eye says how to bring it closer instead.
 */
export function blockedWord(b, optic, light) {
  if (b === 'distance' && optic === false) return RAISE_BINOCULARS;
  // [integration] The engine names light whenever it is the weakest view factor, which in
  // a bright evening (light 0.6) is still not dark: say "low light" until it really is.
  if (b === 'dark' && Number.isFinite(light) && light >= DARK_LIGHT) return 'low light';
  return BLOCKED[b] || '';
}

/** Below this ambient light the marks really are lost (P2's colour cut, nudges.darkForMarks). */
export const DARK_LIGHT = 0.15;

/** Display order of evidence keys, matching the order the server reveals them. */
export const EVIDENCE_ORDER = ['size', 'shape', 'primary', 'flight', 'secondary', 'bill', 'marking', 'behavior', 'habitat'];
const KEY_WORDS = { primary: 'main colour', secondary: 'also', bill: 'bill', marking: 'marking', size: 'size', shape: 'shape', flight: 'flight', behavior: 'behaviour', habitat: 'habitat' };

function words(v) { const s = String(v || '').replace(/_/g, ' '); return s.charAt(0).toUpperCase() + s.slice(1); }

/** Evidence chips in a stable order; unknown keys follow alphabetically. Empty values are skipped. */
export function evidenceChips(evidence, newKey = '') {
  const ev = evidence || {};
  const keys = Object.keys(ev).filter((k) => ev[k] !== '' && ev[k] != null);
  keys.sort((a, b) => {
    const ia = EVIDENCE_ORDER.indexOf(a), ib = EVIDENCE_ORDER.indexOf(b);
    return (ia < 0 ? 99 : ia) - (ib < 0 ? 99 : ib) || (a < b ? -1 : 1);
  });
  return keys.map((k) => ({ key: k, name: KEY_WORDS[k] || k, text: words(ev[k]), isNew: k === newKey }));
}

/**
 * Evidence keys that watching a bird can teach (internal/field/observe.go traitOrder plus
 * a behaviour watched long enough). Sound keys (pitch, pattern) and the habitat come from
 * elsewhere and do not count toward the marks shown while watching.
 */
export const WATCH_KEYS = ['size', 'shape', 'primary', 'flight', 'secondary', 'bill', 'marking', 'behavior'];

/** {have, total, keys}: how many watchable marks of this bird are already noted. */
export function watchMarks(evidence) {
  const ev = evidence || {};
  const keys = WATCH_KEYS.filter((k) => ev[k] !== '' && ev[k] != null);
  return { have: keys.length, total: WATCH_KEYS.length, keys };
}

/** "1 mark noted" / "3 marks noted" / '' for none. */
export function marksText(n) {
  n = n | 0;
  if (n <= 0) return '';
  return `${n} mark${n === 1 ? '' : 's'} noted`;
}

/** The "T - identify" cue: an unidentified mystery with at least two pieces of evidence. */
export function canIdentify(s) {
  if (!s || s.known || !s.mystery) return false;
  return Object.values(s.evidence || {}).filter((v) => v !== '' && v != null).length >= 2;
}

/**
 * @param s net:sighting payload
 * @param speciesName (id) => string  resolves state.speciesById
 * @param isQuarry    (mysteryId) => bool  the bird an active quest is about
 * @param opts        { optic: bool }  binoculars or camera raised (undefined = unknown)
 */
export function sightingView(s, speciesName = () => '', isQuarry = () => false, opts = {}) {
  if (!s || !s.bird) return null;
  const known = s.known ? speciesName(s.known) : '';
  const marks = !s.known && s.mystery ? watchMarks(s.evidence) : { have: 0, total: WATCH_KEYS.length, keys: [] };
  const identify = canIdentify(s);
  return {
    marks,
    marksText: marksText(marks.have),
    // Two or more marks: the identify prompt breathes softly to say "you could try now".
    pulse: identify && marks.have >= 2,
    quarry: !s.known && !!s.mystery && !!isQuarry(s.mystery),
    bird: s.bird,
    clarity: Math.max(0, Math.min(1, s.clarity || 0)),
    progress: Math.max(0, Math.min(1, s.progress || 0)),
    blocked: blockedWord(s.blocked, opts.optic, opts.light),
    hint: s.blocked === 'distance' && opts.optic === false,
    chips: evidenceChips(s.evidence, s.newKey),
    behavior: s.behavior ? words(s.behavior) : '',
    identify,
    name: known,
    moment: !!s.moment,
  };
}

/**
 * [R3] The "right there but hidden" line (ctx.birds.peek, birds/peekLogic.js): while an
 * optic is raised and the bird being glassed lies in the field but stays hidden, the
 * sighting card says so in plain words and what to do. Shown on the engine's card when
 * it is about the same bird, or on a card of its own when there is none (`own`); never
 * over a card about another bird.
 * @param {{id:number, text:string}|null} peek
 * @param {number} shownBird  the bird the engine's card is showing (0 = none)
 * @returns {{text: string, own: boolean}|null}
 */
export function peekLine(peek, shownBird) {
  if (!peek || !peek.text) return null;
  if (shownBird && shownBird !== peek.id) return null;
  return { text: peek.text, own: !shownBird };
}
