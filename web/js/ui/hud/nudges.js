// Onboarding nudges: one-time gentle hints that point a new naturalist at the rest of
// the game once the first quest is done (spec §27 stage 9, QA play-through). Pure: the
// HUD feeds it the profile and what the hint tracker remembers.
//
// Sequence: a new adventure -> "Mara is waiting on the porch" (until the tutorial is
// taken up); The Unseen Singer turned in -> "visit Finn's stall" (with a soft compass
// tick toward it) -> "use the cabin's stations"; Finn met -> "June and Alder have work
// for you". Independently, first time near a pickable plant -> foraging, first nest
// found -> nests, first ingredient carried -> cooking. Each is shown once and only while
// settings.hints is on (HintTracker). The evening, too-dark and nest-material notes are
// raised by events (hints.js installGuidance) with the rules below.
import { headingTo } from './compass.js';

export const TUTORIAL_QUEST = 'unseen_singer';
export const NUDGE_ORDER = ['mara', 'finn', 'cabin', 'guide', 'nest', 'forage', 'cook'];

/** Hints that wait while Mara's tutorial is not yet accepted: "talk to Mara" comes first. */
const AFTER_MARA = new Set(['focus', 'follow', 'binoculars']);

/** [R4] Hints that wait until the first quest is handed in: a beginner sees only what is relevant now. */
const AFTER_TUTORIAL = new Set(['forage', 'cook']);

/**
 * Must this hint wait right now? (HintTracker.gate) The listening and binocular hints
 * wait until the tutorial is known to be taken up; before the profile has arrived the
 * first voices are already heard, so "not known yet" waits too. The foraging and
 * cooking hints wait until the tutorial is handed in.
 */
export function hintBlocked(id, profile) {
  const st = profile?.quests?.[TUTORIAL_QUEST]?.status;
  if (AFTER_TUTORIAL.has(id)) return st !== 'turned_in';
  if (!AFTER_MARA.has(id)) return false;
  return !st || st === 'available';
}

/**
 * [R4] Is a plant with something to pick within `r` metres? `targets` are the forage
 * module's interactables ({kind:'forage', verb:'Pick'|'Look', pos}); only ripe ones
 * ('Pick') count. The first-time "E: pick" hint fires on this, before the prompt.
 */
export function nearPickable(targets, feet, r = 5) {
  if (!feet || !Array.isArray(targets)) return false;
  for (const t of targets) {
    if (t?.kind !== 'forage' || !/pick/i.test(t.verb || '') || !t.pos) continue;
    if (Math.hypot(t.pos.x - feet.x, t.pos.z - feet.z) <= r) return true;
  }
  return false;
}

const phaseOf = (env) => String(env?.phase || '').toLowerCase();

/** Is it evening or night, with the light going? (the one calm evening note) */
/**
 * [S1] Round 9: the note said "The light is going" at 19:26, in the middle of Golden
 * Hour's evening window (a clear spring evening still has light 0.42 then). It now waits
 * for the sun to be down: EVENING_LIGHT is about the light at sunset under a clear sky
 * (internal/env daylight), so it comes earlier only on an overcast evening, when it is true.
 */
export const EVENING_LIGHT = 0.2;
export function eveningDue(env) {
  if (!env) return false;
  const p = phaseOf(env);
  const light = Number.isFinite(env.light) ? env.light : 0;
  return (p === 'evening' || p === 'dusk' || p === 'night') && light < EVENING_LIGHT;
}

/** Too dark for marks through the binoculars (P2's light curve needs about 0.15). */
export function darkForMarks(env) {
  return !!env && Number.isFinite(env.light) && env.light < 0.15;
}

/** A spring sighting of a bird busy at a nest (carrying material, visiting, sitting). */
export function nestMaterialDue(sighting, env) {
  return sighting?.behavior === 'nesting' && (env?.season ?? 0) === 0;
}

/** Is the first (tutorial) quest still under way? */
export function tutorialActive(profile) {
  const st = profile?.quests?.[TUTORIAL_QUEST]?.status;
  return st === 'active' || st === 'complete';
}

/** Does the player carry (pack or storage) something of this item kind? */
export function carriesKind(profile, items, kind) {
  for (const list of [profile?.inventory, profile?.storage]) {
    for (const s of list || []) if (s && s.qty > 0 && items?.[s.item]?.kind === kind) return true;
  }
  return false;
}

/**
 * Is a nudge due right now?
 * @param id     nudge id (NUDGE_ORDER)
 * @param s      { profile, items, nearForage: bool, wasShown(id) -> bool }
 */
export function nudgeDue(id, s = {}) {
  const p = s.profile;
  if (!p) return false;
  const shown = (k) => !!s.wasShown?.(k);
  switch (id) {
    case 'mara': return p.quests?.[TUTORIAL_QUEST]?.status === 'available';
    case 'guide': return p.quests?.[TUTORIAL_QUEST]?.status === 'turned_in' && !!p.flags?.['met:finn']
      && !(p.flags?.['met:june'] && p.flags?.['met:alder']);
    case 'finn': return p.quests?.[TUTORIAL_QUEST]?.status === 'turned_in' && !p.flags?.['met:finn'];
    case 'cabin': return p.quests?.[TUTORIAL_QUEST]?.status === 'turned_in' && shown('finn');
    case 'nest': return (p.journal?.nests || []).length > 0;
    case 'forage': return !!s.nearForage;
    case 'cook': return carriesKind(p, s.items, 'ingredient') && (!!p.recipes?.length || shown('forage'));
    default: return false;
  }
}

/** The first due nudge that the tracker still allows (`available(id)`), or null. */
export function nextNudge(s = {}, available = () => true) {
  for (const id of NUDGE_ORDER) if (available(id) && nudgeDue(id, s)) return id;
  return null;
}

/**
 * Where a nudge points (for the compass tick): Finn's stall, Mara on the porch, June's
 * station (Alder's lab once June is met), or null. `flags` = profile.flags.
 */
export function nudgeTarget(id, pois, flags) {
  const list = Object.values(pois || {});
  if (id === 'finn') return list.find((p) => p?.kind === 'shop') || list.find((p) => p?.id === 'finn') || null;
  if (id === 'mara') return pois?.npc_mara || null;
  if (id === 'guide') return (flags?.['met:june'] ? pois?.npc_alder : pois?.npc_june) || null;
  return null;
}

/** Compass bearing from the player to a nudge target, or null. */
export function nudgeBearing(target, px, pz) {
  if (!target?.pos || !Number.isFinite(px) || !Number.isFinite(pz)) return null;
  return headingTo(px, pz, target.pos.x, target.pos.z);
}

/** Has the player done what the nudge asked? `near` = metres to the nudge target. */
export function nudgeComplete(id, { near = Infinity, opened = '' } = {}) {
  if (id === 'finn') return near < 14 || opened === 'shop';
  if (id === 'cabin') return opened === 'base';
  if (id === 'cook') return opened === 'cook';
  if (id === 'nest') return opened === 'journal';
  return false;
}
