// First-time contextual hints. Pure: storage is injected so it can be tested.
//
// The memory lives per adventure (docs/contract.md 16 (c)): the HUD's tracker reads
// ctx.store.adventure.storage and is reloaded whenever the bound adventure changes, so
// a second New Adventure on the same computer, or a second friend, sees the first-time
// hints again.
import { hintBlocked, eveningDue, nestMaterialDue, darkForMarks, nearPickable, TUTORIAL_QUEST } from './nudges.js';
import { bindQuestWorld } from './quest.js';
import { questSearchArea } from './search-area.js';

// [S1] Round 9: a tip shows after its key badge ("[M] Your map. …"), so every text reads
// as a sentence of its own, starting with a capital (it read "[M] opens your map…").
export const HINTS = {
  movement: { keys: ['W', 'A', 'S', 'D'], text: 'Walk. Hold Shift to run, double-tap Shift to sprint, C to crouch. Slow steps spook fewer birds.' },
  focus: { keys: ['F'], text: 'Hold to listen closely. It sharpens what you hear, but never shows you the bird.' },
  follow: { keys: ['Q'], text: 'Follow this voice: its mark stays on the ring and its card stays up, even while it is quiet. Q again lets it go.', seconds: 11 },
  binoculars: { keys: ['1'], text: 'Take out the binoculars, then hold the right mouse button to raise them.' },
  journal: { keys: ['J'], text: 'Open your field journal to review what you have found.' },
  interact: { keys: ['E'], text: 'Use what is in front of you. With nothing in front of you, E opens your pack.' },
  // Onboarding nudges (shown once each; see nudges.js for when they are due).
  mara: { keys: ['E'], text: 'Mara is waiting for you on the cabin porch. Walk up to her and press E to talk.', once: true, seconds: 22, icon: 'npc' },
  guide: { keys: [], text: 'June keeps the Ranger Station and Professor Alder the field lab at Creekside. Both have work for you, and both are on your map (M).', once: true, seconds: 20, icon: 'map' },
  evening: { keys: [], text: 'The sun is down and the light is going. Listen instead: voices can be named by ear at any hour. Or rest at the cabin (E at the door, then Rest) to wake at dawn.', once: true, seconds: 20, icon: 'moon' },
  dark: { keys: ['Q'], text: 'Too dark to make out marks. Follow a voice instead, then press T to name it by ear.', once: true, seconds: 14, icon: 'ear' },
  nestMaterial: { keys: [], text: 'That bird is carrying nest material. Watch where it goes, and keep your distance.', once: true, seconds: 13, icon: 'nest' },
  finn: { keys: [], text: "Finn keeps an outfitter's stall at the Woodland Entrance. Follow the soft mark on your compass when you are ready.", once: true, seconds: 24, icon: 'shop' },
  cabin: { keys: ['E'], text: 'At the cabin door: use its stations, the research desk, the equipment rack and the kitchen.', once: true, seconds: 16, icon: 'cabin' },
  forage: { keys: ['E'], text: 'Pick: a plant right here has something to give. Walk up to it until the prompt shows. What you pick goes in your pack and the Herbarium.', once: true, seconds: 13, icon: 'leaf' },
  // [R4] The lessons Mara no longer gives before the first walk arrive when needed.
  map: { keys: ['M'], text: 'Your map. It shows where an errand says to look, never where a bird is.', once: true, seconds: 12, icon: 'map' },
  nest: { keys: ['J'], text: 'A nest! Watch it quietly from a distance. It is noted in your journal under Nests.', once: true, seconds: 12, icon: 'nest' },
  cook: { keys: [], text: 'You have ingredients. Cook them at the cabin stove or over a camp fire for a meal that helps in the field.', once: true, seconds: 13, icon: 'heart' },
};

const KEY = 'wildcall.hud.hints.v1';

// The gate every tracker consults (installGuidance sets it once): the HUD may replace
// its tracker when the adventure changes, and the new one must wait for Mara too.
let sharedGate = () => false;
/** Set the rule that holds hints back (id → true while it must wait). */
export function setHintGate(fn) { sharedGate = typeof fn === 'function' ? fn : () => false; }
const maxShows = (id) => (HINTS[id]?.once ? 1 : MAX_SHOWS);
const MAX_SHOWS = 3;

export function memoryStorage() {
  const m = new Map();
  return { getItem: (k) => (m.has(k) ? m.get(k) : null), setItem: (k, v) => { m.set(k, String(v)); } };
}

export class HintTracker {
  /** @param storage localStorage-like; @param enabled () => bool (settings.hints) */
  constructor(storage, enabled = () => true) {
    this.enabled = enabled;
    /** (id) => true while a hint must wait (the F hint until Mara's tutorial is accepted). */
    this.gate = (id) => sharedGate(id);
    this.rebind(storage);
  }

  /** Read (and from now on write) the memory in another storage: the adventure just bound. */
  rebind(storage) {
    this.storage = storage;
    this.data = { done: {}, shown: {}, count: {} };
    this.active = null; // {id, until}
    try {
      const raw = JSON.parse(storage?.getItem(KEY) || 'null');
      if (raw && typeof raw === 'object') this.data = { done: raw.done || {}, shown: raw.shown || {}, count: raw.count || {} };
    } catch { /* corrupt or unavailable: start fresh */ }
  }

  _save() { try { this.storage?.setItem(KEY, JSON.stringify(this.data)); } catch { /* ignore */ } }

  isDone(id) { return !!this.data.done[id]; }

  /** Has this hint any shows left? */
  available(id) { return !!(this.enabled() && HINTS[id] && !this.data.done[id] && (this.data.shown[id] || 0) < maxShows(id) && !this.gate(id)); }

  /** Has this hint been on screen at least once? */
  wasShown(id) { return (this.data.shown[id] || 0) > 0; }

  /** Show a hint now (only one at a time). Returns the hint or null. */
  request(id, now, seconds = HINTS[id]?.seconds || 9) {
    if (!this.available(id)) return null;
    if (this.active && this.active.until > now) return null;
    this.data.shown[id] = (this.data.shown[id] || 0) + 1;
    this.active = { id, until: now + seconds };
    this._save();
    return { id, ...HINTS[id] };
  }

  /** The player did the thing: never show it again. Returns true if it was on screen. */
  complete(id) {
    const wasActive = this.active?.id === id;
    if (!this.data.done[id]) { this.data.done[id] = true; this._save(); }
    if (wasActive) this.active = null;
    return wasActive;
  }

  /** Call every frame; returns true when the active hint just timed out. */
  tick(now) {
    if (this.active && this.active.until <= now) { this.active = null; return true; }
    return false;
  }

  /** Put the active hint away without marking it done (a dismiss click). */
  dismiss() { const a = this.active; this.active = null; if (a && HINTS[a.id]?.once) this.complete(a.id); return !!a; }

  /** A remembered counter (e.g. how often the player has used focused listening). */
  count(id) { return this.data.count[id] || 0; }
  bump(id) { this.data.count[id] = (this.data.count[id] || 0) + 1; this._save(); return this.data.count[id]; }

  /** Counted tip that is not a card (the "Hold F" line on clue cards). */
  tipAvailable(id, max = 4, doneId = id) { return this.enabled() && !this.data.done[doneId] && (this.data.shown[id] || 0) < max; }
  tipShown(id) { this.data.shown[id] = (this.data.shown[id] || 0) + 1; this._save(); }
}

/**
 * [P1] Wires the guidance hints into the HUD (hud/index.js calls this once, after its
 * hint tracker exists). `hud` = { hints, wantHint(id, delay), wanted (Map), renderHint() };
 * `hints` is the tracker, or a getter for it when the HUD replaces its tracker itself on
 * 'store:adventure' (it does: P6 reloads it per adventure).
 *   - per-adventure memory: with a tracker object, rebinds it to ctx.store.adventure.storage;
 *   - "E: talk to Mara" ahead of the F hint until the tutorial is accepted;
 *   - "Q: follow this voice" once, a little after the first clue card;
 *   - the evening, too-dark and spring nest-material notes;
 *   - the tracker's start lines read the live NPC table and POIs.
 */
export function installGuidance(ctx, hud) {
  const { bus, state } = ctx;
  const getter = typeof hud.hints === 'function';
  const tracker = () => (getter ? hud.hints() : hud.hints);
  if (!bus || !tracker()) return;
  const want = (id, delay = 0) => { try { hud.wantHint?.(id, delay); } catch { /* the HUD is optional */ } };
  const done = (id) => { if (tracker().complete(id)) hud.renderHint?.(); hud.wanted?.delete?.(id); };
  bindQuestWorld(state, ctx); // [S1] with the player's position: the line says how far
  setHintGate((id) => hintBlocked(id, state?.profile));
  if (!getter) {
    const rebind = () => {
      const storage = ctx.store?.adventure?.storage;
      if (!storage) return;
      tracker().rebind(storage);
      hud.wanted?.clear?.();
      hud.renderHint?.();
    };
    if (ctx.store?.adventureId) rebind();
    bus.on('store:adventure', rebind);
  }

  let clues = 0;
  bus.on('net:clue', (c) => {
    if (!(c?.ttl > 0)) return;
    // Once the F hint has had its turn, teach Q on the next voice.
    if (++clues > 1 && tracker().wasShown('focus')) want('follow', 4);
  });
  bus.on('action:follow', () => done('follow'));
  bus.on('net:dialog', (d) => {
    if (d?.npc === 'mara') done('mara');
    if ((d?.npc === 'june' || d?.npc === 'alder') && tracker().wasShown('guide')) done('guide');
  });
  bus.on('env', (env) => { if (eveningDue(env || state?.env)) want('evening', 2); });
  // The too-dark note waits while the evening note (which says the same) is up.
  const dark = () => { if (tracker().active?.id !== 'evening') want('dark', 1); };
  bus.on('net:sighting', (s) => {
    // [integration] 'dark' only means light is the weakest factor; the note is for real dusk.
    if (s?.blocked === 'dark' && darkForMarks(state?.env)) dark();
    if (nestMaterialDue(s, state?.env)) want('nestMaterial', 1);
  });
  bus.on('tool', ({ active, raised } = {}) => {
    if (raised && active === 'binoculars' && darkForMarks(state?.env)) dark();
  });
  // [R4] The first time a quest points somewhere (the singer's bushes, Tea's plant):
  // one line about the map, which shows where to look and never a bird.
  let areaSeen = false;
  const areaCheck = () => {
    if (areaSeen || !questSearchArea(state?.profile)) return;
    areaSeen = true;
    want('map', 14);
  };
  bus.on('profile', areaCheck);
  bus.on('ui:open', ({ name } = {}) => { if (name === 'map') done('map'); });
  // [R4] Foraging was invisible: the first time a plant with something to pick is within
  // a few metres, say "E: pick" (the hint waits until the tutorial is handed in).
  const pickCheck = () => {
    if (state?.mode !== 'play' || !tracker()?.available?.('forage')) return;
    let targets = null;
    try { targets = ctx.forage?.interactables?.(); } catch { targets = null; }
    if (nearPickable(targets, ctx.player?.feet, 5)) want('forage', 0.3);
  };
  // unref: the check never keeps a test process (node) alive; in the page it is a number.
  if (typeof setInterval === 'function') { const iv = setInterval(pickCheck, 1000); iv?.unref?.(); }
  // A tutorial already under way when the adventure loads needs no "talk to Mara".
  bus.on('profile', () => {
    const st = state?.profile?.quests?.[TUTORIAL_QUEST]?.status;
    if (st && st !== 'available' && tracker().active?.id === 'mara') done('mara');
  });
}
