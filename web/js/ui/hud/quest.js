// Pure quest-tracker derivation from profile.quests (QuestState) + welcome quests (QuestDef).
import { turnInLine, startLine, suggestedQuest } from '../journal/quest-logic.js';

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
/** Bind where trackedQuest() reads the NPC table and POIs from: a state with {npcs, pois}. */
export function bindQuestWorld(state) { questWorld = () => ({ npcs: state?.npcs, pois: state?.pois }); }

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
    return { id, name: def.name, stage: 'handin', objectives: [oneLine('handin', turnInLine(def, world.npcs))], remaining: 0, total: n, quarry: '' };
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
    return { id, name: def.name, stage: 'active', objectives: shown, remaining: open.length, total: rows.length, quarry: quarryLabel(profile, id) };
  }
  const start = (id, suggested) => {
    const def = questDefs[id];
    return { id, name: def.name, stage: 'start', suggested, objectives: [oneLine('start', startLine(def, world))], remaining: 1, total: (def.objectives || []).length, quarry: '' };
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
