// [S1] Round 9 (second friend test): whoever the tracker names has a mark of their own,
// and the tracker line says where and how far.
import test from 'node:test';
import assert from 'node:assert/strict';
import { trackedQuest, guidanceTarget, howFar, distanceWords } from './quest.js';

const defs = {
  unseen_singer: { id: 'unseen_singer', name: 'The Unseen Singer', giver: 'mara', ordered: true, autoStart: true, tutorial: true,
    objectives: [{ id: 'hear', text: 'Hear the unknown singer', count: 1 }] },
  perfect_moment: { id: 'perfect_moment', name: 'A Perfect Moment', giver: 'finn', objectives: [{ id: 'f', text: 'Photograph feeding', count: 1 }] },
  old_watchtower: { id: 'old_watchtower', name: 'The Old Watchtower', giver: 'june', objectives: [{ id: 't', text: 'Find it', count: 1, kind: 'discover', target: 'old_watchtower', params: { unmarked: 'true' } }] },
  quiet_creek: { id: 'quiet_creek', name: 'The Quiet Creek', giver: 'june', objectives: [
    { id: 'crossing', text: 'Visit the crossing at Creekside', kind: 'discover', target: 'creekside', count: 1 },
    { id: 'alder', text: 'Ask Professor Alder what it means', kind: 'talk', target: 'alder', count: 1 }] },
  golden_hour: { id: 'golden_hour', name: 'Golden Hour', giver: 'mara', objectives: [{ id: 'l', text: 'Photo', count: 1 }] },
  harrows_survey: { id: 'harrows_survey', name: "Harrow's Survey", giver: 'alder', objectives: [{ id: 's', text: 'Submit', count: 1 }] },
  contract_census: { id: 'contract_census', name: 'Contract: Valley Census', giver: 'board', objectives: [{ id: 's', text: 'Five', count: 5 }] },
};
const npcs = {
  mara: { id: 'mara', name: 'Mara', poi: 'npc_mara' }, finn: { id: 'finn', name: 'Finn', poi: 'npc_finn' },
  june: { id: 'june', name: 'June', poi: 'npc_june' }, alder: { id: 'alder', name: 'Professor Alder', poi: 'npc_alder' },
};
const pois = {
  cabin: { id: 'cabin', kind: 'cabin', pos: { x: 0, z: 0 } },
  npc_mara: { id: 'npc_mara', kind: 'npc', pos: { x: 4, z: 3 } },
  npc_finn: { id: 'npc_finn', kind: 'npc', pos: { x: 0, z: -300 } },
  npc_june: { id: 'npc_june', kind: 'npc', pos: { x: -400, z: 0 } },
  npc_alder: { id: 'npc_alder', kind: 'npc', pos: { x: 300, z: 300 } },
  creekside: { id: 'creekside', kind: 'landmark', name: 'Creekside', pos: { x: 290, z: 280 } },
  old_watchtower: { id: 'old_watchtower', kind: 'watchtower', name: 'Old Watchtower', pos: { x: 100, z: 100 }, data: { unmarked: '1' } },
};
const me = { x: -136, z: 3 }; // 140 m west of Mara
const world = { npcs, pois, me };

test('the hand-in line says where Mara is and how far: "Return to Mara on the cabin porch, 140 m east"', () => {
  const p = { quests: { unseen_singer: { status: 'complete', tracked: true, progress: { hear: 1 } } } };
  const t = trackedQuest(p, defs, 3, world);
  assert.equal(t.objectives[0].text, 'Return to Mara on the cabin porch, 140 m east');
  assert.deepEqual({ kind: t.target.kind, npc: t.target.npc, label: t.target.label, x: t.target.x, z: t.target.z },
    { kind: 'person', npc: 'mara', label: 'Mara – hand in', x: 4, z: 3 });
  // Standing beside her: no distance, just "a few steps away".
  const near = trackedQuest(p, defs, 3, { ...world, me: { x: 6, z: 5 } });
  assert.equal(near.objectives[0].text, 'Return to Mara on the cabin porch, a few steps away');
});

test('every giver: the start, hand-in and suggested lines name the person, the place and the pin', () => {
  for (const [id, who, where] of [
    ['unseen_singer', 'Mara', 'on the cabin porch'], ['perfect_moment', 'Finn', "at Finn's Field Supply by the Woodland Entrance"],
    ['old_watchtower', 'June', 'at the Ranger Station'], ['harrows_survey', 'Professor Alder', 'at the Creekside Field Lab'],
  ]) {
    const giver = defs[id].giver;
    const done = trackedQuest({ quests: { [id]: { status: 'complete', tracked: true, progress: {} } } }, defs, 3, world);
    assert.match(done.objectives[0].text, new RegExp(`^Return to ${who} ${where}, \\d+ m (north|south|east|west)`), id);
    assert.equal(done.target.npc, giver);
    assert.equal(done.target.label, `${who} – hand in`);
  }
  // A new adventure: the person to start with, with the pin.
  const s = trackedQuest({ quests: { unseen_singer: { status: 'available', progress: {} } } }, defs, 3, world);
  assert.equal(s.objectives[0].text, 'Talk to Mara on the cabin porch, 140 m east');
  assert.equal(s.target.label, 'Mara – new quest');
  // After the first hand-in: "what now" names the next person, with the same pin.
  const next = trackedQuest({ quests: { unseen_singer: { status: 'turned_in' }, perfect_moment: { status: 'available', progress: {} } } }, defs, 3, world);
  assert.equal(next.suggested, true);
  assert.match(next.objectives[0].text, /^Talk to Finn at Finn's Field Supply by the Woodland Entrance, \d+ m north-east$/);
  assert.equal(next.target.npc, 'finn');
  assert.equal(next.target.label, 'Finn – next quest');
  // A board contract: the Research Desk in the cabin.
  const b = trackedQuest({ quests: { contract_census: { status: 'complete', tracked: true, progress: { s: 5 } } } }, defs, 3, world);
  assert.equal(b.target.kind, 'desk');
  assert.match(b.objectives[0].text, /^Hand it in at the Research Desk in your cabin, \d+ m east$/);
});

test('an active quest pins the person a "talk" step names and a known place, never a secret one', () => {
  const p = { quests: { quiet_creek: { status: 'active', tracked: true, progress: { crossing: 1 } } } };
  const t = trackedQuest(p, defs, 3, world);
  assert.equal(t.target.npc, 'alder');
  assert.match(t.objectives[0].text, /^Ask Professor Alder what it means, \d+ m /);
  const p2 = { quests: { quiet_creek: { status: 'active', tracked: true, progress: {} } } };
  assert.equal(trackedQuest(p2, defs, 3, world).target.kind, 'place'); // Creekside is a home place
  const p3 = { quests: { old_watchtower: { status: 'active', tracked: true, progress: {} } } };
  assert.equal(trackedQuest(p3, defs, 3, world).target, null); // "find it yourself"
  assert.equal(trackedQuest(p3, defs, 3, world).objectives[0].text, 'Find it');
});

test('distance words', () => {
  assert.equal(distanceWords(3), '5 m');
  assert.equal(distanceWords(87), '85 m');
  assert.equal(distanceWords(143), '140 m');
  assert.equal(distanceWords(1260), '1.3 km');
  assert.equal(howFar(null, { x: 0, z: 0 }), '');
  assert.equal(howFar({ x: 0, z: 0 }, { x: 0, z: -50 }), ', 50 m north');
  assert.equal(guidanceTarget(null, defs), null);
});

test('the compass pin never leaves the strip: behind, it waits at the edge with an arrow', async () => {
  const { pinOnStrip, pinText, PIN_EDGE } = await import('./search-area.js');
  const t = { kind: 'person', name: 'Mara', x: 0, z: -100 };
  const ahead = pinOnStrip(t, 0, 0, 0, 1.2);
  assert.equal(ahead.edge, 0);
  assert.ok(Math.abs(ahead.offset) < 1e-6);
  const behind = pinOnStrip(t, 0, 0, Math.PI, 1.2);
  assert.notEqual(behind.edge, 0);
  assert.equal(Math.abs(behind.offset), PIN_EDGE);
  const right = pinOnStrip({ ...t, x: 100, z: 0 }, 0, 0, 0, 1.2); // east, facing north: to the right
  assert.equal(right.edge, 1);
  assert.equal(pinText(t, 143), 'Mara 140 m');
  assert.equal(pinText(t, 5), 'Mara');
  assert.equal(pinText({ kind: 'desk', name: 'Research Desk' }, 80), 'Desk 80 m');
});
