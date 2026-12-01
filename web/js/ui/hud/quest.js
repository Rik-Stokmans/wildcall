// Pure quest-tracker derivation from profile.quests (QuestState) + welcome quests (QuestDef).
import { turnInLine, startLine, suggestedQuest, giverName, GIVER_PLACES, compassWord } from '../journal/quest-logic.js';

/** "Photograph a bird (2/5)"; objectives with count <= 1 show no counter. */
export function objectiveProgressText(def, progress) {
  const need = Math.max(1, def.count | 0);
  const have = Math.min(need, (progress && progress[def.id]) | 0);
  const text = def.text || '';
  return need > 1 ? `${text} (${have}/${need})` : text;
}

export function objectiveDone(def, progress) {
  const need = Math.max(1, def.count | 0);
  return ((progress && progress[def.id]) | 0) >= need;
}

// The giver table and POIs for the start lines ("Talk to June at the Ranger Station,
// south-west of the cabin"). The HUD binds the live state once (bindQuestWorld); tests
// pass their own `world`.
let questWorld = () => ({});
/**
 * Bind where trackedQuest() reads the NPC table and POIs from: a state with {npcs, pois}.
 * [S1] With `ctx`, also where the player stands (`me`), so the line can say how far.
 */
export function bindQuestWorld(state, ctx = null) {
  questWorld = () => {
    const f = ctx?.player?.feet || ctx?.player?.pos;
    return { npcs: state?.npcs, pois: state?.pois, home: state?.welcome?.world?.home, me: f && Number.isFinite(f.x) ? { x: f.x, z: f.z } : null };
  };
}
/** [S1] The world trackedQuest() reads by default (the HUD's compass pin uses the same). */
export function currentQuestWorld() { return questWorld(); }

/* --------------------------------------------------------------------------------------
 * [S1] Round 9 (second friend test): "The quest said 'Return to Mara', but the compass had
 * no clear mark for her, and on the map she is hidden under the home icon." Whoever the
 * tracker names gets a mark of their own: guidanceTarget() says who or where that is,
 * and the tracker line says where and how far ("Return to Mara on the cabin porch, 140 m
 * east"). The compass pin (search-area.js), the map and the minimap (journal/map-data.js
 * buildMarkers) all read the same target.
 * ------------------------------------------------------------------------------------ */

const poiOf = (pois, id) => (pois instanceof Map ? pois.get(id) : pois?.[id]) || null;
const poiList = (pois) => (pois instanceof Map ? [...pois.values()] : Object.values(pois || {}));

/** Where a person stands: their POI's position, or null. */
export function personPos(npc, world = {}) {
  const at = poiOf(world.pois, world.npcs?.[npc]?.poi || 'npc_' + npc);
  return at?.pos && Number.isFinite(at.pos.x) ? { x: at.pos.x, z: at.pos.z } : null;
}

function cabinPos(world = {}) {
  const c = poiOf(world.pois, 'cabin') || poiList(world.pois).find((p) => p?.kind === 'cabin');
  if (c?.pos) return { x: c.pos.x, z: c.pos.z };
  return world.home && Number.isFinite(world.home.x) ? { x: world.home.x, z: world.home.z } : null;
}

/** "140 m", "85 m", "1.2 km": the distance words of the tracker line and the compass pin. */
export function distanceWords(m) {
  if (!Number.isFinite(m)) return '';
  if (m >= 1000) return `${(m / 1000).toFixed(1)} km`;
  if (m >= 100) return `${Math.round(m / 10) * 10} m`;
  return `${Math.max(5, Math.round(m / 5) * 5)} m`;
}

/** NEAR_M: closer than this the line says "a few steps away" instead of a distance. */
export const NEAR_M = 12;

/** ", 140 m east" from the player to a point; ", a few steps away" when close; '' without a position. */
export function howFar(me, pos) {
  if (!me || !pos) return '';
  const d = Math.hypot(pos.x - me.x, pos.z - me.z);
  if (d < NEAR_M) return ', a few steps away';
  return `, ${distanceWords(d)} ${compassWord(me.x, me.z, pos.x, pos.z)}`;
}

/**
 * Who or where the tracker line points to, for the pins: null, or
 * { kind: 'person'|'desk'|'place', npc?, name, role, label, x, z, questId, stage }.
 * role is what to do there ('hand in', 'new quest', 'talk'); label is the map's words
 * ("Mara – hand in"). Stage 'handin' → the giver (the cabin's desk for a board contract);
 * 'start' → the giver; 'active' → the person a "talk" objective names, or a place a
 * "discover" objective names once the player knows where it is (never a secret one).
 */
export function guidanceTarget(q, questDefs, world = {}) {
  if (!q) return null;
  const def = questDefs?.[q.id];
  if (!def) return null;
  const person = (npc, role) => {
    const pos = personPos(npc, world);
    if (!pos) return null;
    const name = giverName(npc, world.npcs);
    return { kind: 'person', npc, name, role, label: `${name} – ${role}`, x: pos.x, z: pos.z, questId: q.id, stage: q.stage };
  };
  const desk = (role) => {
    const pos = cabinPos(world);
    return pos ? { kind: 'desk', name: 'Research Desk', role, label: `Research Desk – ${role}`, x: pos.x, z: pos.z, questId: q.id, stage: q.stage } : null;
  };
  if (q.stage === 'handin') return def.giver === 'board' ? desk('hand in') : person(def.giver, 'hand in');
  if (q.stage === 'start') return def.giver === 'board' ? desk('new contract') : person(def.giver, q.suggested ? 'next quest' : 'new quest');
  if (q.stage !== 'active') return null;
  const open = new Set((q.objectives || []).map((o) => o.id));
  for (const o of def.objectives || []) {
    if (!open.has(o.id)) continue;
    if (o.kind === 'talk' && o.target) return person(o.target, 'talk');
    if (o.kind === 'discover' && o.target && !(o.params?.unmarked === 'true')) {
      const known = world.locations?.[o.target]?.pos;
      const poi = poiOf(world.pois, o.target);
      const pos = known || (poi && !poi.hidden && !(poi.data?.unmarked === '1' || poi.data?.unmarked === 'true') ? poi.pos : null);
      if (pos) return { kind: 'place', name: world.locations?.[o.target]?.name || poi?.name || '', role: 'find', label: world.locations?.[o.target]?.name || poi?.name || o.text, x: pos.x, z: pos.z, questId: q.id, stage: q.stage };
    }
    if (def.ordered) break;
  }
  return null;
}

/** The hand-in line with its place: "Return to Mara on the cabin porch". */
function handInWhere(def, world) {
  if (def?.giver === 'board') return 'Hand it in at the Research Desk in your cabin';
  const where = GIVER_PLACES[def?.giver];
  return where ? `Return to ${giverName(def?.giver, world.npcs)} ${where}` : turnInLine(def, world.npcs);
}

/** The start line with the player-relative distance in place of "…of the cabin". */
function startWhere(def, world) {
  if (!world.me || def?.giver === 'board') return startLine(def, world);
  const where = GIVER_PLACES[def?.giver];
  return `Talk to ${giverName(def?.giver, world.npcs)}${where ? ' ' + where : ''}`;
}

const oneLine = (id, text) => ({ id, text, done: false, have: 0, need: 1 });

/**
 * The guidance spine: the one quest line the HUD tracker shows. In order:
 *   1. the tracked quest: under way → its next objective(s) (stage 'active');
 *      finished → "Return to Mara to hand it in" (stage 'handin');
 *   2. nothing tracked: a finished quest → its hand-in line;
 *   3. an AutoStart quest not yet taken (the tutorial) → "Talk to Mara on the cabin porch"
 *      (stage 'start');
 *   4. nothing under way at all: the suggested next quest (quest-logic suggestedQuest)
 *      → "Talk to Finn at his stall…" (stage 'start', suggested: true).
 * Returns null or { id, name, stage, objectives: [{id, text, done, have, need}], remaining,
 * total, quarry[, suggested] }. Ordered quests show just the next open objective; others
 * list up to `max` open ones.
 */
export function trackedQuest(profile, questDefs, max = 3, world = questWorld()) {
  const quests = profile?.quests || {};
  const entries = Object.entries(quests).filter(([id, qs]) => qs && questDefs?.[id]);
  const tracked = entries.find(([, qs]) => qs.tracked && (qs.status === 'active' || qs.status === 'complete'));
  const handIn = ([id, qs]) => {
    const def = questDefs[id];
    const n = (def.objectives || []).length;
    const q = { id, name: def.name, stage: 'handin', objectives: [], remaining: 0, total: n, quarry: '' };
    q.target = guidanceTarget(q, questDefs, world); // [S1]
    q.objectives = [oneLine('handin', handInWhere(def, world) + howFar(world.me, q.target))];
    return q;
  };
  if (tracked && tracked[1].status === 'complete') return handIn(tracked);
  // [integration] A quest finished in passing (the tower's satchel opened while A Perfect
  // Moment is tracked) points to its hand-in before the tracked quest's next step:
  // after every finished quest the tracker says where to hand it in (friend checklist 4).
  const complete = entries.find(([, qs]) => qs.status === 'complete');
  if (complete) return handIn(complete);
  if (tracked) {
    const [id, qs] = tracked;
    const def = questDefs[id];
    const progress = qs.progress || {};
    const rows = (def.objectives || []).map((o) => ({
      id: o.id, text: objectiveProgressText(o, progress), done: objectiveDone(o, progress),
      have: Math.min(Math.max(1, o.count | 0), progress[o.id] | 0), need: Math.max(1, o.count | 0),
    }));
    const open = rows.filter((r) => !r.done);
    const shown = def.ordered ? open.slice(0, 1) : open.slice(0, max);
    const q = { id, name: def.name, stage: 'active', objectives: shown, remaining: open.length, total: rows.length, quarry: quarryLabel(profile, id) };
    q.target = guidanceTarget(q, questDefs, { ...world, locations: profile?.journal?.locations }); // [S1] a person or known place to go to
    if (q.target && world.me && shown[0]) shown[0] = { ...shown[0], text: shown[0].text + howFar(world.me, q.target) };
    return q;
  }
  const start = (id, suggested) => {
    const def = questDefs[id];
    const q = { id, name: def.name, stage: 'start', suggested, objectives: [], remaining: 1, total: (def.objectives || []).length, quarry: '' };
    q.target = guidanceTarget(q, questDefs, world); // [S1]
    q.objectives = [oneLine('start', startWhere(def, world) + howFar(world.me, q.target))];
    return q;
  };
  const auto = entries.find(([id, qs]) => qs.status === 'available' && questDefs[id].autoStart);
  if (auto) return start(auto[0], false);
  if (entries.some(([, qs]) => qs.status === 'active')) return null; // the player put the tracker away
  const next = suggestedQuest(quests);
  return next && questDefs[next] ? start(next, true) : null;
}

/**
 * Mystery ids an active quest is about: the server sets the flag
 * "quarry:<quest id>:<mystery id>" when it notices the quest's target species as a
 * mystery. Only mysteries still unnamed count (an identified bird has its own name).
 */
export function quarryMysteries(profile, questId) {
  const pre = 'quarry:' + questId + ':';
  const live = new Set((profile?.journal?.mysteries || []).map((m) => m.id));
  return Object.keys(profile?.flags || {}).filter((k) => profile.flags[k] && k.startsWith(pre))
    .map((k) => k.slice(pre.length)).filter((id) => live.has(id));
}

/** The label of the mystery a quest is about ("Unknown bird E"), or ''. */
export function quarryLabel(profile, questId) {
  const id = quarryMysteries(profile, questId)[0];
  if (!id) return '';
  return (profile.journal.mysteries.find((m) => m.id === id)?.label) || '';
}

/** Name of the active quest whose quarry is this mystery, or ''. */
export function questForMystery(profile, questDefs, mysteryId) {
  if (!mysteryId) return '';
  for (const [id, qs] of Object.entries(profile?.quests || {})) {
    if (!qs || qs.status !== 'active') continue;
    if (quarryMysteries(profile, id).includes(mysteryId)) return questDefs?.[id]?.name || '';
  }
  return '';
}
