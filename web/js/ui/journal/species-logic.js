// Pure derivation for the species section of the Field Journal: which species appear in
// the grid and in what state, the discovery ladder, knowledge-gated depth, the player's
// own activity chart, evidence lists. Never reveals anything about a species the player
// has not identified: unidentified cards carry NO name, rarity or colour data.

import { PHASE_NAMES, capital } from './format.js';
import { SITE_WORDS } from '../../nests/sites.js';

export const LEVELS = { UNKNOWN: 1, HEARD: 2, ENCOUNTERED: 3, IDENTIFIED: 4, DOCUMENTED: 5, STUDIED: 6 };
export const DEFAULT_LEVEL_NAMES = ['', 'Unknown', 'Heard', 'Encountered', 'Identified', 'Documented', 'Studied'];

/** What the player has to do to reach each level (shown on the status ladder). */
export const LEVEL_HINTS = {
  2: 'Hear its call out in the field.',
  3: 'See it with your own eyes, or through binoculars.',
  4: 'Gather evidence and name it in the identification screen.',
  5: 'Photograph it, record its call, or write down an observation.',
  6: 'Study it at the research desk in your cabin.',
};

/** Order evidence keys are listed in (matches core.EvidenceKeys). */
export const EVIDENCE_ORDER = ['size', 'shape', 'primary', 'secondary', 'marking', 'bill', 'flight', 'behavior', 'pitch', 'pattern', 'habitat'];
export const EVIDENCE_LABELS = {
  size: 'Size', shape: 'Shape', primary: 'Main colour', secondary: 'Other colour', marking: 'Field mark', bill: 'Bill',
  flight: 'Flight', behavior: 'Behaviour', pitch: 'Pitch', pattern: 'Song pattern', habitat: 'Habitat',
};

export const METHOD_LABELS = { sight: 'by sight', sound: 'by sound', photo: 'from a photo', mixed: 'by sight and sound' };

/** A neutral, completely generic bird used to draw silhouettes for mysteries ("?"). */
export const GENERIC_BIRD = {
  id: '', name: '', look: {
    length: 0.16, wingspan: 0.24, plump: 1, neck: 0.2, legs: 0.3, tail: 0.7, tailShape: 'square', bill: 1, billShape: 'cone',
    crest: false, wingShape: 'rounded', marks: [],
    colors: { back: '#6b5d4f', belly: '#6b5d4f', head: '#6b5d4f', wing: '#6b5d4f', tail: '#6b5d4f', bill: '#4a3f35', legs: '#4a3f35', eye: '#2a221b' },
  },
};

/** Is the player allowed to see this species in their field guide at all? */
export function isUnlockedSpecies(sp, regionIds) {
  const set = new Set(regionIds || []);
  return (sp.regions || []).some((r) => set.has(r));
}

/**
 * Grid cards for every species of the player's unlocked regions (plus any species the
 * player has identified elsewhere), in catalog order.
 * Identified cards expose the species; unknown cards expose only the catalog index.
 */
export function speciesCards(species, profile) {
  const known = profile?.journal?.species || {};
  const regions = profile?.regions || [];
  const cards = [];
  for (const sp of species || []) {
    const entry = known[sp.id];
    if (!entry && !isUnlockedSpecies(sp, regions)) continue;
    if (entry) cards.push({ key: sp.id, index: sp.index, known: true, sp, entry, level: entry.level || LEVELS.IDENTIFIED, probable: !!entry.probable });
    else cards.push({ key: `?${sp.index}`, index: sp.index, known: false, sp: null, entry: null, level: LEVELS.UNKNOWN, probable: false });
  }
  cards.sort((a, b) => a.index - b.index);
  return cards;
}

/** Filter cards: 'all' | 'known' | 'unknown'. */
export function filterCards(cards, mode) {
  if (mode === 'known') return cards.filter((c) => c.known);
  if (mode === 'unknown') return cards.filter((c) => !c.known);
  return cards;
}

export function progressCounts(cards) {
  const known = cards.filter((c) => c.known).length;
  const documented = cards.filter((c) => c.known && c.level >= LEVELS.DOCUMENTED).length;
  return { known, total: cards.length, documented };
}

/** The six-step discovery ladder for an identified species entry. */
export function discoveryLadder(entry, names = DEFAULT_LEVEL_NAMES) {
  const level = entry?.level || LEVELS.IDENTIFIED;
  const steps = [];
  for (let l = 2; l <= 6; l++) {
    steps.push({
      level: l,
      name: names[l] || DEFAULT_LEVEL_NAMES[l],
      state: l <= level ? (l === level ? 'current' : 'done') : 'todo',
      hint: LEVEL_HINTS[l],
    });
  }
  return steps;
}

/** One sentence on what unlocks the next level, or the closing line at "Studied". */
export function nextStepText(entry, names = DEFAULT_LEVEL_NAMES) {
  const level = entry?.level || LEVELS.IDENTIFIED;
  if (level >= LEVELS.STUDIED) return 'Fully studied. You know this bird well.';
  const next = level + 1;
  let text = `Next: ${names[next] || DEFAULT_LEVEL_NAMES[next]}. ${LEVEL_HINTS[next]}`;
  if (next === LEVELS.STUDIED && entry) text += ` Research ${Math.max(0, Math.min(100, entry.study || 0))}/100.`;
  if (entry?.probable) text = 'Probable identification: gather a little more evidence, or a decent photo or recording, to confirm it.';
  return text;
}

/**
 * Which blocks of species depth the player's Knowledge stats unlock.
 * journalInfo: facts; habitatKnow: habitats & perches; seasonKnow: seasons & daily curve;
 * ecoKnow: relations. Description, ID tips and the player's own record are always shown.
 */
export function infoGates(stats) {
  const s = stats || {};
  return {
    fact: (s.journalInfo || 0) >= 1,
    habitats: (s.habitatKnow || 0) >= 1,
    seasons: (s.seasonKnow || 0) >= 1,
    relations: (s.ecoKnow || 0) >= 1,
    similar: (s.journalInfo || 0) >= 2,
    // Field Experience rank 3: how hard the bird is to find, and how and when it nests.
    depth: (s.journalInfo || 0) >= 3,
  };
}

const DIFFICULTY_WORDS = ['', 'Easy to find', 'Usually found with a little patience', 'Takes some searching', 'Hard to find', 'Very elusive'];

/** {value 1..5, word} for Species.difficulty, or null when the catalog has none. */
export function difficultyInfo(sp) {
  const d = Math.round(Number(sp?.difficulty) || 0);
  if (d < 1) return null;
  const v = Math.min(5, d);
  return { value: v, max: 5, word: DIFFICULTY_WORDS[v] };
}

const SEASON_WORDS = ['spring', 'summer', 'autumn', 'winter'];

/** "spring and summer" / "spring, summer and autumn" / "all year". */
export function seasonList(flags) {
  const on = SEASON_WORDS.filter((_, i) => flags?.[i]);
  if (on.length === 4) return 'all year';
  if (!on.length) return '';
  return on.length === 1 ? on[0] : `${on.slice(0, -1).join(', ')} and ${on[on.length - 1]}`;
}

/**
 * The nest paragraph for a species page: {site, height, season, desc} as display text,
 * or null when the species does not nest in the game (site "none" or missing).
 */
export function nestInfo(sp) {
  const n = sp?.nest;
  if (!n || !n.site || n.site === 'none') return null;
  const lo = Number(n.heightMin) || 0, hi = Number(n.heightMax) || 0;
  let height = '';
  if (hi > 0.3) height = lo > 0.3 ? `${fmtM(lo)}–${fmtM(hi)} above the ground` : `up to ${fmtM(hi)} above the ground`;
  else if (n.site !== 'burrow') height = 'on or near the ground';
  const season = seasonList(n.seasons);
  return {
    site: SITE_WORDS[n.site] || capital(n.site),
    height,
    season: season ? (season === 'all year' ? 'Nests may be active at any time of year' : `Active in ${season}`) : '',
    desc: n.desc || '',
  };
}
function fmtM(v) { return v >= 10 ? `${Math.round(v)} m` : `${Math.round(v * 10) / 10} m`; }

/**
 * Does the player have the Forgotten Field Journal? 'carried' when it is in the pack or
 * equipped, 'stored' when it waits in cabin storage, '' otherwise.
 */
export const OLD_JOURNAL = 'forgotten_journal';
export function oldJournalState(profile) {
  const has = (list) => (list || []).some((s) => s?.item === OLD_JOURNAL && (s.qty == null || s.qty > 0));
  if (has(profile?.inventory) || Object.values(profile?.equipped || {}).includes(OLD_JOURNAL)) return 'carried';
  if (has(profile?.storage)) return 'stored';
  return '';
}

/**
 * The previous naturalist's margin note on a species, shown only for species the player
 * has identified and only while the old journal is carried. Returns the text or ''.
 */
export function marginNote(marginNotes, profile, speciesId) {
  if (!speciesId || !profile?.journal?.species?.[speciesId]) return '';
  if (oldJournalState(profile) !== 'carried') return '';
  const t = marginNotes?.[speciesId];
  return typeof t === 'string' ? t.trim() : '';
}

/** The player's own encounters per day phase as normalised bars. */
export function activityBars(phases) {
  const vals = PHASE_NAMES.map((_, i) => Math.max(0, Number(phases?.[i]) || 0));
  const max = Math.max(...vals, 0);
  return { total: vals.reduce((a, b) => a + b, 0), bars: vals.map((v, i) => ({ name: PHASE_NAMES[i], value: v, frac: max > 0 ? v / max : 0 })) };
}

/** The species' typical activity curve per phase (Behavior.Activity), as 0..1 fractions. */
export function expectedActivity(sp) {
  const a = sp?.behavior?.activity || [];
  return PHASE_NAMES.map((name, i) => ({ name, frac: Math.max(0, Math.min(1, Number(a[i]) || 0)) }));
}

/** Evidence map -> ordered [{key, label, value}] rows. */
export function evidenceRows(evidence) {
  const rows = [];
  for (const key of EVIDENCE_ORDER) {
    const v = evidence?.[key];
    if (v) rows.push({ key, label: EVIDENCE_LABELS[key], value: capital(v) });
  }
  for (const [key, v] of Object.entries(evidence || {})) {
    if (v && !EVIDENCE_ORDER.includes(key)) rows.push({ key, label: capital(key), value: capital(v) });
  }
  return rows;
}

const HABITAT_PHRASE = {
  ocean: 'over the sea', beach: 'on the shore', meadow: 'in the meadow', woodland: 'in woodland', conifer: 'in the pines',
  marsh: 'in the reeds', river: 'by the water', alpine: 'on the slopes', cliff: 'on the cliffs', snow: 'on the snow',
  shrub: 'in the bushes',
};
const PATTERN_NOUN = {
  repeated: 'repeated call', trill: 'trill', melodic: 'melodic song', single: 'single note', harsh: 'harsh call',
  drumming: 'drumming', booming: 'booming call', whistle: 'whistle', chatter: 'chatter', laughing: 'laughing call',
};

/**
 * A mystery's title from its best clue (phase 3: letters gave no memory hook), e.g.
 * "Small brown finch-like bird", "High trill in woodland", "A voice in the reeds".
 * Only what the player noted is used; '' when there is nothing to go on.
 */
export function mysteryTitle(evidence) {
  const ev = evidence || {};
  const capital = (t) => (t ? t.charAt(0).toUpperCase() + t.slice(1) : ''); // keeps "finch-like"
  const lc = (v) => String(v || '').trim().toLowerCase().replace(/_/g, ' ');
  const hab = HABITAT_PHRASE[lc(ev.habitat)] || '';
  if (ev.size || ev.shape || ev.primary) {
    const shape = ev.shape ? `${lc(ev.shape)}-like bird` : 'bird';
    const words = [lc(ev.size), lc(ev.primary), shape].filter(Boolean).join(' ');
    return capital(ev.shape || ev.primary ? words : `${words} ${hab}`.trim());
  }
  if (ev.pitch || ev.pattern) {
    const noun = PATTERN_NOUN[lc(ev.pattern)] || (ev.pattern ? lc(ev.pattern) + ' call' : 'call');
    return capital([lc(ev.pitch), noun, hab].filter(Boolean).join(' '));
  }
  if (ev.flight) return capital(`a ${lc(ev.flight)} flier ${hab}`.trim());
  if (hab) return capital(`a voice ${hab}`);
  return '';
}

/**
 * The journal's "of <name>" line: '' when the player gave no name (phase 3: the old
 * placeholder "Naturalist" is not a name and collides with the rank title).
 */
export function ownerLine(name) {
  const n = String(name || '').trim();
  return n && n !== 'Naturalist' ? `of ${n}` : '';
}

/** A voice only heard, with no clue noted yet: always folded into "Other voices heard". */
export function isBareVoice(card) {
  return !!card && card.rows.length === 0 && (card.level || 0) <= LEVELS.HEARD && !card.photos && !card.recs && !card.pencil;
}

/** [R2] How many mysteries a beginner sees at once; the rest fold into one expandable row. */
export const PROMINENT_MYSTERIES = 4;

/**
 * [R2] How promising a mystery is to work on now: a quest's bird first, then a pencilled
 * guess, then the most evidence (clues, a look, a photo or recording), then the most
 * recently noticed. Higher is better.
 */
export function mysteryPromise(card, quarry) {
  if (!card) return -1;
  let s = 0;
  if (quarry && quarry.has && quarry.has(card.id)) s += 1000;
  if (card.pencil) s += 200;
  s += 40 * card.rows.length + 30 * Math.min(1, card.seen) + 30 * Math.min(1, card.photos + card.recs);
  s += 3 * Math.min(10, card.lastDay || card.firstDay || 0);
  s += 4 * Math.min(3, card.wellHeard || 0) + Math.min(5, card.heard || 0); // listened to properly, met again
  return s;
}

/**
 * The mysteries as the journal and the Research Desk list them (round 8: a beginner
 * carries a handful): `cards` are the few most promising (at most `max`, quest birds
 * always), `rest` everything else (best first), and `voices` = rest.length, shown as one
 * "Other voices heard (n)" row that opens to the rest. Bare voices (nothing noted) never
 * take a prominent place.
 * @param opts { quarry: Set<mysteryId>, max }
 */
export function groupMysteries(cards, opts = {}) {
  const max = opts.max ?? PROMINENT_MYSTERIES;
  const quarry = opts.quarry || null;
  const list = (cards || []).map((c, i) => ({ c, i, score: mysteryPromise(c, quarry) }));
  list.sort((a, b) => b.score - a.score || a.i - b.i);
  const out = { cards: [], rest: [], voices: 0 };
  for (const { c } of list) {
    const q = !!(quarry && quarry.has && quarry.has(c.id));
    if (q || (!isBareVoice(c) && out.cards.length < max)) out.cards.push(c);
    else out.rest.push(c);
  }
  out.voices = out.rest.length;
  return out;
}

/** [R2] The pencilled guess of a mystery as the player wrote it: "Blackcap?", or ''. */
export function pencilText(m, speciesById) {
  if (!m?.pencil) return '';
  return `${speciesById?.[m.pencil]?.name || 'your guess'}?`;
}

/** [R2] Mystery ids an active quest is about (profile flags "quarry:<quest>:<mystery>"). */
export function activeQuarry(profile) {
  const live = new Set((profile?.journal?.mysteries || []).map((m) => m.id));
  const active = new Set(Object.entries(profile?.quests || {}).filter(([, q]) => q?.status === 'active').map(([id]) => id));
  const out = new Set();
  for (const [k, on] of Object.entries(profile?.flags || {})) {
    if (!on || !k.startsWith('quarry:')) continue;
    const rest = k.slice(7), i = rest.lastIndexOf(':');
    if (i > 0 && active.has(rest.slice(0, i)) && live.has(rest.slice(i + 1))) out.add(rest.slice(i + 1));
  }
  return out;
}

/**
 * [R2] The Research Desk's mysteries: the same handful the journal shows, then (when
 * `open`) the rest; `folded` is how many wait behind the "Other voices heard" row.
 * `list` keeps the desk's own order inside each group.
 */
export function deskMysteries(profile, sorted, open = false, speciesById = {}) {
  const cards = mysteryCards(profile);
  const g = groupMysteries(cards, { quarry: activeQuarry(profile) });
  const top = new Set(g.cards.map((c) => c.id));
  const raw = sorted || profile?.journal?.mysteries || [];
  const head = raw.filter((m) => top.has(m.id));
  const tail = raw.filter((m) => !top.has(m.id));
  const n = tail.length;
  return {
    list: open ? [...head, ...tail] : head,
    folded: n,
    foldTitle: `Other voices heard (${n})`,
    foldText: open ? 'Click to fold them away again' : 'Fainter leads: click to show them. Very thin ones fade after a couple of days.',
    pencil: (m) => (m?.pencil ? `Heard, unconfirmed: ${pencilText(m, speciesById)}` : ''),
    /** "Heard once", "Heard on 3 occasions · seen once": encounters, not calls. */
    heardSeen: (m) => {
      const h = m?.heard | 0, s = m?.seen | 0;
      const parts = [h ? (h === 1 ? 'heard once' : `heard on ${h} occasions`) : '', s ? (s === 1 ? 'seen once' : `seen ${s} times`) : ''].filter(Boolean);
      const t = parts.join(' · ') || 'noticed';
      return t.charAt(0).toUpperCase() + t.slice(1);
    },
  };
}

/**
 * Mystery cards in server order. The title is the engine's own (round 8: titled by the
 * best clues, "The very high trill in the shrubs", numbered when two are alike); an old
 * lettered label falls back to the client's title from the clues.
 */
export function mysteryCards(profile, names = DEFAULT_LEVEL_NAMES) {
  return (profile?.journal?.mysteries || []).map((m) => {
    const label = m.label || '';
    const lettered = !label || /^Unknown bird\b/.test(label);
    return {
      id: m.id,
      label: label || 'Unknown bird',
      title: (lettered ? mysteryTitle(m.evidence) : label) || label || 'An unfamiliar voice',
      level: m.level,
      levelName: names[m.level] || DEFAULT_LEVEL_NAMES[m.level] || 'Unknown',
      rows: evidenceRows(m.evidence),
      heard: m.heard || 0,
      seen: m.seen || 0,
      photos: (m.photos || []).length,
      recs: (m.recs || []).length,
      wrong: m.wrong || [],
      pencil: m.pencil || '',
      wellHeard: m.wellHeard || 0,
      firstDay: m.firstDay || 0,
      lastDay: m.lastDay || m.firstDay || 0,
      canIdentify: evidenceRows(m.evidence).length >= 2,
      mystery: m,
    };
  });
}

/**
 * [R2] The Species page's count, said plainly (round 8: "0 of 23" read as the whole game
 * against the README's 40): the birds of the open regions, then the whole catalogue.
 * "0 of 23 Greenhollow birds identified · 40 in all".
 * @param counts progressCounts(...) of the open regions' cards
 * @param allCount the number of species in the game
 * @param regionNames names of the open regions
 */
export function speciesCountLine(counts, allCount, regionNames = []) {
  const known = counts?.known | 0, total = counts?.total | 0;
  const names = (regionNames || []).filter(Boolean);
  const where = names.length === 1 ? `${names[0]} birds` : 'birds of the open valleys';
  if (!allCount || allCount <= total) return `${known} of ${total} species identified`;
  return `${known} of ${total} ${where} identified · ${allCount} in all`;
}

export function photosOfSpecies(profile, id) {
  return (profile?.journal?.photos || []).filter((p) => (p.subjects || []).some((s) => s.species === id));
}
export function photosOfMystery(profile, id) {
  return (profile?.journal?.photos || []).filter((p) => (p.subjects || []).some((s) => s.mystery === id));
}
export function recordingsOfSpecies(profile, id) {
  return (profile?.journal?.recordings || []).filter((r) => r.species === id);
}
export function recordingsOfMystery(profile, id) {
  return (profile?.journal?.recordings || []).filter((r) => !r.species && r.mystery === id);
}
export function observationsOfSpecies(profile, id) {
  return (profile?.journal?.observations || []).filter((o) => o.species === id);
}

/** Similar species the player has identified (clickable) and how many they have not. */
export function similarSpecies(sp, speciesById, profile) {
  const known = profile?.journal?.species || {};
  const shown = [];
  let hidden = 0;
  for (const id of sp?.similar || []) {
    if (known[id] && speciesById[id]) shown.push(speciesById[id]); else hidden++;
  }
  return { shown, hidden };
}

/** Habitat weights as sorted [{key, label, frac}] with frac relative to the largest. */
export function habitatList(sp) {
  const hs = [...(sp?.habitats || [])].sort((a, b) => b.weight - a.weight);
  const max = hs.length ? hs[0].weight || 1 : 1;
  return hs.map((h) => ({ key: h.habitat, label: capital(h.habitat), frac: Math.max(0.08, (h.weight || 0) / max) }));
}

/** Study progress 0..100 clamped. */
export function studyPercent(entry) { return Math.max(0, Math.min(100, Math.round(entry?.study || 0))); }
