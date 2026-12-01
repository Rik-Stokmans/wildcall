// P1 guidance spine: the tracker line, per-adventure hint memory, the onboarding order
// and the quest-log helpers the map uses.
import test from 'node:test';
import assert from 'node:assert/strict';
import { trackedQuest } from './quest.js';
import { HintTracker, HINTS, installGuidance } from './hints.js';
import { hintBlocked, eveningDue, darkForMarks, nestMaterialDue, nudgeDue, nextNudge, nudgeTarget } from './nudges.js';
import {
  turnInTarget, turnInLine, availableText, startLine, compassWord, suggestedQuest, giverWhere, turnInText,
} from '../journal/quest-logic.js';
import { createStore } from '../../core/store.js';

const defs = {
  unseen_singer: { id: 'unseen_singer', name: 'The Unseen Singer', giver: 'mara', ordered: true, autoStart: true, tutorial: true,
    objectives: [{ id: 'hear', text: 'Hear the unknown singer', count: 1 }, { id: 'photo', text: 'Photograph it', count: 1 }] },
  perfect_moment: { id: 'perfect_moment', name: 'A Perfect Moment', giver: 'finn', objectives: [{ id: 'f', text: 'Photograph feeding', count: 1 }] },
  old_watchtower: { id: 'old_watchtower', name: 'The Old Watchtower', giver: 'june', objectives: [{ id: 't', text: 'Find it', count: 1 }] },
  contract_census: { id: 'contract_census', name: 'Contract: Valley Census', giver: 'board', objectives: [{ id: 's', text: 'Five', count: 5 }] },
};
const npcs = {
  mara: { id: 'mara', name: 'Mara', poi: 'npc_mara' }, finn: { id: 'finn', name: 'Finn', poi: 'npc_finn' },
  june: { id: 'june', name: 'June', poi: 'npc_june' }, alder: { id: 'alder', name: 'Professor Alder', poi: 'npc_alder' },
};
const pois = {
  cabin: { id: 'cabin', kind: 'cabin', pos: { x: 9, z: -20 } },
  npc_mara: { id: 'npc_mara', kind: 'npc', pos: { x: 12, z: -16 } },
  npc_june: { id: 'npc_june', kind: 'npc', pos: { x: -201, z: -348 } },
  npc_finn: { id: 'npc_finn', kind: 'npc', pos: { x: 0, z: -130 } },
};
const world = { npcs, pois };

test('a new adventure: the tracker says to talk to Mara on the porch (AutoStart)', () => {
  const p = { quests: { unseen_singer: { status: 'available', tracked: false, progress: {} } } };
  const t = trackedQuest(p, defs, 3, world);
  assert.equal(t.stage, 'start');
  assert.equal(t.name, 'The Unseen Singer');
  assert.deepEqual(t.objectives.map((o) => o.text), ['Talk to Mara on the cabin porch']);
});

test('a finished quest keeps its line: return to the giver to hand it in', () => {
  const p = { quests: { unseen_singer: { status: 'complete', tracked: true, progress: { hear: 1, photo: 1 } } } };
  const t = trackedQuest(p, defs, 3, world);
  assert.equal(t.stage, 'handin');
  assert.deepEqual(t.objectives.map((o) => o.text), ['Return to Mara on the cabin porch']);
  // Untracked but finished: still shown when nothing else is tracked.
  p.quests.unseen_singer.tracked = false;
  assert.equal(trackedQuest(p, defs, 3, world).objectives[0].text, 'Return to Mara on the cabin porch');
  // A board contract is handed in at the desk.
  const b = { quests: { contract_census: { status: 'complete', tracked: true, progress: { s: 5 } } } };
  assert.equal(trackedQuest(b, defs, 3, world).objectives[0].text, 'Hand it in at the Research Desk in your cabin');
});

test('a quest finished in passing points to its hand-in before the tracked quest', () => {
  // [integration] friend checklist 4: the satchel at the tower finishes June's quest
  // while A Perfect Moment is tracked; the tracker must say where to hand it in.
  const p = { quests: {
    unseen_singer: { status: 'turned_in', progress: {} },
    perfect_moment: { status: 'active', tracked: true, progress: {} },
    old_watchtower: { status: 'complete', tracked: false, progress: { t: 1 } },
  } };
  const t = trackedQuest(p, defs, 3, world);
  assert.equal(t.stage, 'handin');
  assert.equal(t.id, 'old_watchtower');
  assert.deepEqual(t.objectives.map((o) => o.text), ['Return to June at the Ranger Station']);
  // Once handed in, the tracked quest's next step comes back.
  p.quests.old_watchtower.status = 'turned_in';
  assert.deepEqual(trackedQuest(p, defs, 3, world).objectives.map((o) => o.text), ['Photograph feeding']);
});

test('the tracked active quest wins; nothing under way offers the suggested quest', () => {
  const p = { quests: {
    unseen_singer: { status: 'turned_in', progress: {} },
    perfect_moment: { status: 'available', progress: {} },
    old_watchtower: { status: 'available', progress: {} },
  } };
  const s = trackedQuest(p, defs, 3, world);
  assert.equal(s.stage, 'start');
  assert.equal(s.suggested, true);
  assert.equal(s.id, 'perfect_moment');
  assert.equal(s.objectives[0].text, "Talk to Finn at Finn's Field Supply by the Woodland Entrance");
  p.quests.old_watchtower = { status: 'active', tracked: true, progress: {} };
  assert.deepEqual(trackedQuest(p, defs, 3, world).objectives.map((o) => o.text), ['Find it']);
  // The player put the tracker away: an untracked active quest means no suggestion.
  p.quests.old_watchtower.tracked = false;
  assert.equal(trackedQuest(p, defs, 3, world), null);
});

test('quest-log helpers: places, directions, the hand-in target for the map', () => {
  assert.equal(compassWord(0, 0, 0, -10), 'north');
  assert.equal(compassWord(0, 0, 10, 0), 'east');
  assert.equal(compassWord(0, 0, -10, 10), 'south-west');
  assert.equal(giverWhere('mara', world), 'on the cabin porch'); // a few metres: no direction
  assert.equal(giverWhere('june', world), 'at the Ranger Station, north-west of the cabin');
  assert.equal(availableText(defs.old_watchtower, npcs, { pois }), 'Talk to June at the Ranger Station, north-west of the cabin, to take this on.');
  assert.equal(availableText(defs.old_watchtower, npcs), 'Talk to June at the Ranger Station to take this on.');
  assert.equal(startLine(defs.unseen_singer, world), 'Talk to Mara on the cabin porch');
  assert.deepEqual(turnInTarget(defs.unseen_singer, npcs), { npc: 'mara', poi: 'npc_mara', text: 'Return to Mara to hand it in' });
  assert.deepEqual(turnInTarget(defs.contract_census), { poi: 'cabin', text: 'Hand it in at the Research Desk' });
  assert.equal(turnInTarget(defs.old_watchtower).text, 'Return to June to hand it in'); // no NPC table: built-in names
  assert.equal(turnInLine({ giver: 'alder' }), 'Return to Professor Alder to hand it in');
  assert.match(turnInText({ giver: 'june' }, npcs), /Return to June at the Ranger Station/i);
  assert.equal(suggestedQuest({ old_watchtower: { status: 'available' }, perfect_moment: { status: 'active' } }), 'old_watchtower');
  assert.equal(suggestedQuest({}), null);
});

test('hint memory is per adventure: a second new adventure shows the first-time hints again', () => {
  const handlers = {};
  const bus = { on: (n, f) => { (handlers[n] ||= []).push(f); }, emit: (n, d) => (handlers[n] || []).forEach((f) => f(d)) };
  const ls = new Map();
  const local = { getItem: (k) => (ls.has(k) ? ls.get(k) : null), setItem: (k, v) => ls.set(k, String(v)), removeItem: (k) => ls.delete(k), key: (i) => [...ls.keys()][i], get length() { return ls.size; } };
  const store = createStore({ bridge: null, getLocal: () => local, bus });
  const state = { profile: { quests: { unseen_singer: { status: 'active' } } } };
  const hints = new HintTracker(store.adventure.storage, () => true);
  installGuidance({ bus, state, store }, { hints, wantHint() {}, wanted: new Map(), renderHint() {} });

  store.bindAdventure('a1', { seed: 1 });
  assert.ok(hints.request('movement', 0));
  hints.complete('movement');
  assert.equal(hints.available('movement'), false);

  store.bindAdventure('a2', { seed: 2 }); // New Adventure
  assert.equal(hints.available('movement'), true, 'fresh adventure, fresh hints');

  store.bindAdventure('a1', { seed: 1 }); // back to the first one (Continue)
  assert.equal(hints.available('movement'), false, 'the first adventure remembers');

  // A fresh store over the same storage (a relaunch) still remembers.
  const again = createStore({ bridge: null, getLocal: () => local, bus: { emit() {} } });
  again.bindAdventure('a1', { seed: 1 });
  assert.equal(new HintTracker(again.adventure.storage).isDone('movement'), true);
});

test('Mara first: the F hint waits until the tutorial is accepted', () => {
  const fresh = { quests: { unseen_singer: { status: 'available' } } };
  assert.equal(hintBlocked('focus', fresh), true);
  assert.equal(hintBlocked('movement', fresh), false);
  assert.equal(hintBlocked('focus', null), true, 'before the profile arrives');
  assert.equal(hintBlocked('focus', { quests: { unseen_singer: { status: 'active' } } }), false);
  const h = new HintTracker(null, () => true);
  h.gate = (id) => hintBlocked(id, fresh);
  assert.equal(h.available('focus'), false);
  assert.equal(h.available('mara'), true);
  assert.equal(nextNudge({ profile: fresh }), 'mara');
  assert.equal(nudgeTarget('mara', pois).id, 'npc_mara');
  assert.match(HINTS.mara.text, /Mara/);
  assert.match(HINTS.interact.text, /opens your pack/);
  assert.match(HINTS.movement.text, /double-tap Shift to sprint/);
  assert.deepEqual(HINTS.follow.keys, ['Q']);
});

test('June and Alder after the first Finn visit', () => {
  const p = { quests: { unseen_singer: { status: 'turned_in' } }, flags: {} };
  assert.equal(nudgeDue('guide', { profile: p }), false);
  assert.equal(nudgeDue('finn', { profile: p }), true);
  p.flags['met:finn'] = true;
  assert.equal(nudgeDue('finn', { profile: p }), false, 'already met Finn: no Finn nudge');
  assert.equal(nudgeDue('guide', { profile: p }), true);
  assert.equal(nudgeTarget('guide', { ...pois, npc_alder: { id: 'npc_alder' } }, p.flags).id, 'npc_june');
  p.flags['met:june'] = true;
  assert.equal(nudgeTarget('guide', { ...pois, npc_alder: { id: 'npc_alder' } }, p.flags).id, 'npc_alder');
  p.flags['met:alder'] = true;
  assert.equal(nudgeDue('guide', { profile: p }), false);
});

test('evening, too-dark and nest-material notes', () => {
  assert.equal(eveningDue({ phase: 'Evening', light: 0.15 }), true);
  // [S1] Round 9: 19:26 on a clear spring evening (light about 0.42) is still Golden
  // Hour's window: the note must not say the light is going yet.
  assert.equal(eveningDue({ phase: 'Evening', light: 0.42 }), false);
  assert.equal(eveningDue({ phase: 'Evening', light: 0.3 }), false);
  assert.equal(eveningDue({ phase: 'Evening', light: 0.8 }), false);
  assert.equal(eveningDue({ phase: 'Night', light: 0 }), true);
  assert.equal(eveningDue({ phase: 'Midday', light: 1 }), false);
  assert.match(HINTS.evening.text, /rest at the cabin \(E at the door, then Rest\)/i);
  assert.equal(darkForMarks({ light: 0.05 }), true);
  assert.equal(darkForMarks({ light: 0.5 }), false);
  assert.equal(nestMaterialDue({ behavior: 'nesting' }, { season: 0 }), true);
  assert.equal(nestMaterialDue({ behavior: 'nesting' }, { season: 2 }), false);
  assert.equal(nestMaterialDue({ behavior: 'perched' }, { season: 0 }), false);
});

test('the too-dark note waits for real dusk, not for light being the weakest factor', () => {
  // [integration] At 18:40 (light 0.6) the engine may still name 'dark' as the weakest
  // view factor; the note must only come once the marks really are lost.
  const handlers = {};
  const bus = { on: (n, f) => { (handlers[n] ||= []).push(f); }, emit: (n, d) => (handlers[n] || []).forEach((f) => f(d)) };
  const state = { profile: { quests: { unseen_singer: { status: 'turned_in' } } }, env: { light: 0.6, phase: 'Evening', time: 18.6 } };
  const wanted = [];
  const hints = new HintTracker(null, () => true);
  installGuidance({ bus, state }, { hints, wantHint: (id) => wanted.push(id), wanted: new Map(), renderHint() {} });
  bus.emit('net:sighting', { bird: 1, blocked: 'dark' });
  assert.ok(!wanted.includes('dark'), 'bright evening: no too-dark note');
  state.env = { light: 0.08, phase: 'Night', time: 21.2 };
  bus.emit('net:sighting', { bird: 1, blocked: 'dark' });
  assert.ok(wanted.includes('dark'), 'real dusk: the note comes');
});

// [S1] Round 9 (friend test): "[M] opens your map..." read as broken. Every tip, with or
// without a key badge in front, is a sentence that starts with a capital letter.
test('every hint text reads as a sentence after its key badge', async () => {
  const { HINTS } = await import('./hints.js');
  for (const [id, h] of Object.entries(HINTS)) {
    assert.match(h.text, /^[A-Z]/, `hint ${id} starts in lowercase: ${h.text}`);
    assert.match(h.text, /[.!?)]$/, `hint ${id} does not end as a sentence: ${h.text}`);
  }
});
