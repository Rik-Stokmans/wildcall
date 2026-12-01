import test from 'node:test';
import assert from 'node:assert/strict';
import { visibleTrails, buildMarkers, trailSegments } from './map-data.js';
import { createTileCache } from './tile-cache.js';

const T = (id, hidden = false, n = 3) => ({ id, hidden, points: Array.from({ length: n }, (_, i) => ({ x: i * 10, y: 0, z: 0 })) });

test('trails follow mapDetail and the revealed list', () => {
  const trails = [T('main'), T('secret_pond', true), T('short', false, 1)];
  assert.deepEqual(visibleTrails(trails, 0, ['secret_pond']), []);
  assert.deepEqual(visibleTrails(trails, 1, []).map((t) => t.id), ['main']);
  assert.deepEqual(visibleTrails(trails, 2, ['secret_pond']).map((t) => t.id), ['main', 'secret_pond']);
});

const npcs = { mara: { id: 'mara', name: 'Mara', role: 'Veteran', poi: 'npc_mara' }, finn: { id: 'finn', name: 'Finn', role: 'Shop', poi: 'npc_finn' } };
const pois = new Map([
  ['npc_mara', { id: 'npc_mara', pos: { x: 5, y: 0, z: 5 } }],
  ['npc_finn', { id: 'npc_finn', pos: { x: 100, y: 0, z: 100 } }],
  ['old_watchtower', { id: 'old_watchtower', kind: 'watchtower', hidden: false, pos: { x: 200, y: 0, z: -200 } }],
  ['hidden_pond', { id: 'hidden_pond', kind: 'pond', hidden: true, pos: { x: -50, y: 0, z: 90 } }],
]);
const quests = {
  q1: { id: 'q1', name: 'Watch', ordered: false, objectives: [
    { id: 'a', kind: 'discover', target: 'old_watchtower', count: 1, text: 'Find the tower' },
    { id: 'b', kind: 'discover', target: 'hidden_pond', count: 1, text: 'Find the pond' },
    { id: 'c', kind: 'talk', target: 'finn', count: 1, text: 'Talk to Finn' },
    { id: 'd', kind: 'discover', target: 'kind:watchtower', count: 1, text: 'Any tower' },
    { id: 'e', kind: 'photo', target: 'any', count: 1, text: 'Photograph' },
  ] },
};
const base = { npcs, pois, quests, home: { x: 0, y: 0, z: 0 }, locations: {}, flags: {}, questStates: {}, isExplored: () => false };

test('cabin is always on the map; of the rest only the Trail Map home places, faint', () => {
  const m = buildMarkers(base);
  assert.deepEqual(m.map((x) => x.key), ['home', 'loc:old_watchtower']);
  const t = m[1];
  assert.equal(t.unvisited, true);
  assert.equal(t.sub, 'Not yet visited');
  assert.ok(!m.some((x) => x.key === 'loc:hidden_pond'), 'secret places stay secret');
});

test('[P7] home places beyond the valley are not on the starting map; a visited one is a normal place', () => {
  const far = new Map([...pois, ['far_tower', { id: 'far_tower', kind: 'watchtower', hidden: false, pos: { x: 900, y: 0, z: 0 } }]]);
  assert.ok(!buildMarkers({ ...base, pois: far }).some((x) => x.key === 'loc:far_tower'));
  const m = buildMarkers({ ...base, locations: { old_watchtower: { name: 'Old Watchtower', kind: 'watchtower', pos: { x: 200, z: -200 } } } });
  const t = m.filter((x) => x.key === 'loc:old_watchtower');
  assert.equal(t.length, 1);
  assert.ok(!t[0].unvisited);
});

test('[P7] every quest giver is marked from the start; others only once met', () => {
  const q = { ...quests, qm: { id: 'qm', name: 'M', giver: 'mara', objectives: [] }, qb: { id: 'qb', name: 'B', giver: 'board', objectives: [] } };
  const m = buildMarkers({ ...base, quests: q });
  assert.deepEqual(m.filter((x) => x.type === 'npc').map((x) => x.key), ['npc:mara']);
});

test('[P7] a complete quest gets a turn-in marker at its giver, a board contract at the cabin', () => {
  const q = {
    qf: { id: 'qf', name: 'Finn job', giver: 'finn', objectives: [{ id: 'a', kind: 'photo', target: 'any', count: 1, text: 'x' }] },
    qf2: { id: 'qf2', name: 'Finn job 2', giver: 'finn', objectives: [] },
    qb: { id: 'qb', name: 'Census', giver: 'board', objectives: [] },
    qa: { id: 'qa', name: 'Still going', giver: 'finn', objectives: [] },
  };
  const m = buildMarkers({ ...base, quests: q, questStates: { qf: { status: 'complete' }, qf2: { status: 'complete' }, qb: { status: 'complete' }, qa: { status: 'active' } } });
  const t = m.filter((x) => x.turnIn);
  assert.equal(t.length, 2, 'two quests at Finn share one pin');
  const finn = t.find((x) => x.x === 100);
  assert.equal(finn.label, 'Hand in 2 quests');
  assert.equal(finn.rim, true);
  const board = t.find((x) => x.x === 0 && x.z === 0);
  assert.ok(board, 'board contracts point at the cabin');
});

test('discovered places and met NPCs appear', () => {
  const m = buildMarkers({ ...base, locations: { old_watchtower: { name: 'Old Watchtower', kind: 'watchtower', pos: { x: 200, z: -200 } } }, flags: { 'met:mara': true } });
  assert.deepEqual(m.map((x) => x.key).sort(), ['home', 'loc:old_watchtower', 'npc:mara']);
  assert.equal(m.find((x) => x.key === 'loc:old_watchtower').icon, 'tower');
});

test('quest markers: only tracked quests, only known targets, never secret places or kind targets', () => {
  const untracked = buildMarkers({ ...base, questStates: { q1: { status: 'active', tracked: false, progress: {} } }, isExplored: () => true });
  assert.ok(!untracked.some((x) => x.type === 'quest'));
  const tracked = buildMarkers({ ...base, questStates: { q1: { status: 'active', tracked: true, progress: {} } }, isExplored: () => true });
  const q = tracked.filter((x) => x.type === 'quest').map((x) => x.key).sort();
  assert.deepEqual(q, ['quest:q1:a', 'quest:q1:c'], 'hidden pond and kind: targets are not revealed');
  const unexplored = buildMarkers({ ...base, questStates: { q1: { status: 'active', tracked: true, progress: {} } } });
  // [P7] the home-valley tower is on the starting Trail Map, so its quest target shows;
  // a far place on unexplored ground still reveals nothing
  assert.deepEqual(unexplored.filter((x) => x.type === 'quest').map((x) => x.key), ['quest:q1:a']);
  const farPois = new Map([...pois, ['old_watchtower', { ...pois.get('old_watchtower'), pos: { x: 2000, y: 0, z: 0 } }]]);
  const far = buildMarkers({ ...base, pois: farPois, questStates: { q1: { status: 'active', tracked: true, progress: {} } } });
  assert.ok(!far.some((x) => x.type === 'quest'), 'unexplored ground beyond the valley reveals nothing');
});

test('discovered hidden place gets a quest marker; finished objectives do not', () => {
  const m = buildMarkers({
    ...base, locations: { hidden_pond: { name: 'Hidden Pond', kind: 'pond', pos: { x: -50, z: 90 }, hidden: true } },
    questStates: { q1: { status: 'active', tracked: true, progress: { a: 1 } } },
  });
  const q = m.filter((x) => x.type === 'quest').map((x) => x.key);
  assert.ok(q.includes('quest:q1:b'));
  assert.ok(!q.includes('quest:q1:a'));
});

test('talk marker for a met NPC even on unexplored ground', () => {
  const m = buildMarkers({ ...base, flags: { 'met:finn': true }, questStates: { q1: { status: 'active', tracked: true, progress: {} } } });
  assert.ok(m.some((x) => x.key === 'quest:q1:c'));
});

test('trail segments break at unexplored ground', () => {
  const trail = { points: [0, 10, 20, 30, 40, 50].map((x) => ({ x, z: 0 })) };
  const segs = trailSegments(trail, (x) => x !== 30);
  assert.deepEqual(segs.map((s) => s.length), [3, 2]);
});

class FakeImage { constructor() { FakeImage.all.push(this); } set src(v) { this._src = v; } get src() { return this._src; } }
FakeImage.all = [];

test('tile cache: bounded concurrency, LRU eviction, error backoff', () => {
  FakeImage.all = [];
  let t = 0, changes = 0;
  const c = createTileCache({ max: 3, maxLoading: 2, retryMs: 1000, makeImage: () => new FakeImage(), now: () => t, onChange: () => changes++ });
  assert.equal(c.get('a', '/a'), null);
  assert.equal(c.get('b', '/b'), null);
  assert.equal(c.get('c', '/c'), null);
  assert.equal(FakeImage.all.length, 2, 'only two requests in flight');
  assert.equal(c.loading, 2);
  FakeImage.all[0].onload();
  assert.equal(changes, 1);
  assert.ok(c.get('a', '/a'), 'loaded tile is returned');
  assert.equal(c.get('c', '/c'), null);
  assert.equal(FakeImage.all.length, 3, 'queued tile starts once a slot frees up');
  FakeImage.all[1].onerror();
  assert.equal(c.get('b', '/b'), null);
  assert.equal(FakeImage.all.length, 3, 'failed tile is not retried immediately');
  t = 2000;
  c.get('b', '/b');
  assert.equal(FakeImage.all.length, 4, 'retried after the pause');
  // eviction: touching d pushes out the least recently used
  c.get('d', '/d');
  assert.equal(c.size, 3);
});

test('tile cache never loads anything it is not asked for', () => {
  FakeImage.all = [];
  const c = createTileCache({ makeImage: () => new FakeImage() });
  assert.equal(c.size, 0);
  assert.equal(FakeImage.all.length, 0);
});

test('map labels never overlap: a quest label wins, then home, people give way', async () => {
  const { quietLabels } = await import('./map-data.js');
  const q = quietLabels([
    { key: 'npc:mara', type: 'npc', x: 100, y: 100, label: 'Mara' },
    { key: 'home', type: 'home', x: 104, y: 102, label: 'Naturalist Cabin' },
    { key: 'loc:far', type: 'place', x: 400, y: 300, label: 'Old Oak' },
  ]);
  assert.deepEqual([...q], ['npc:mara']);
});

test('[P7] people\'s labels win over places beside them', async () => {
  const { quietLabels } = await import('./map-data.js');
  const q = quietLabels([
    { key: 'loc:lab', type: 'place', x: 100, y: 100, label: 'Creekside Field Lab' },
    { key: 'npc:alder', type: 'npc', x: 104, y: 112, label: 'Professor Alder' },
  ]);
  assert.deepEqual([...q], ['loc:lab']);
});

test('[P7] a label never runs under another marker\'s icon; generated places are not on the Trail Map', async () => {
  const { quietLabels, isHomePlace } = await import('./map-data.js');
  const q = quietLabels([
    { key: 'loc:a', type: 'place', x: 100, y: 100, label: 'Creekside Field Lab' },
    { key: 'npc:alder', type: 'npc', x: 160, y: 104, label: 'Alder' },
  ]);
  assert.ok(q.has('loc:a'), 'the lab label would run under Alder\'s pin');
  assert.ok(!isHomePlace({ id: 'landmark@1,1', kind: 'landmark', pos: { x: 10, z: 10 } }, { x: 0, z: 0 }));
  assert.ok(isHomePlace({ id: 'old_oak', kind: 'landmark', pos: { x: 10, z: 10 } }, { x: 0, z: 0 }));
});

test('[P7] a turn-in label at the cabin is shown, not hidden by the cabin pin under it', async () => {
  const { quietLabels } = await import('./map-data.js');
  const q = quietLabels([
    { key: 'home', type: 'home', x: 300, y: 300, label: 'Naturalist Cabin' },
    { key: 'npc:mara', type: 'npc', x: 303, y: 302, label: 'Mara' },
    { key: 'turnin:t', type: 'quest', x: 303, y: 302, label: 'Return to Mara' },
  ]);
  assert.ok(!q.has('turnin:t'));
});

test('[P7] someone on the cabin porch is named on the cabin label', () => {
  const near = new Map([...pois, ['npc_mara', { id: 'npc_mara', pos: { x: 5, y: 0, z: 5 } }]]);
  const m = buildMarkers({ ...base, pois: near, quests: { qm: { id: 'qm', name: 'M', giver: 'mara', objectives: [] } } });
  assert.equal(m.find((x) => x.key === 'home').label, 'Naturalist Cabin · Mara');
  assert.ok(m.some((x) => x.key === 'npc:mara'));
});

test('[R5] an unmarked place (the Old Watchtower) is neither a place nor a quest pin until found', () => {
  const um = new Map([...pois, ['old_watchtower', { ...pois.get('old_watchtower'), data: { unmarked: '1' } }]]);
  const qs = { q1: { status: 'active', tracked: true, progress: {} } };
  const m = buildMarkers({ ...base, pois: um, questStates: qs, isExplored: () => true });
  assert.ok(!m.some((x) => x.key === 'loc:old_watchtower'), 'no faint "not yet visited" label');
  assert.ok(!m.some((x) => x.key === 'quest:q1:a'), 'no quest pin on the tower');
  const found = buildMarkers({ ...base, pois: um, questStates: qs, locations: { old_watchtower: { name: 'Old Watchtower', kind: 'watchtower', pos: { x: 200, z: -200 } } } });
  assert.ok(found.some((x) => x.key === 'loc:old_watchtower'), 'on the map once discovered');
});

test('[INT] a person\'s label with no room on the right goes to the left of the pin', async () => {
  const { quietLabels } = await import('./map-data.js');
  // round 8: Alder's pin just left of the Creekside pin, its label quiet
  const q = quietLabels([
    { key: 'loc:creek', type: 'place', x: 140, y: 100, label: 'Creekside' },
    { key: 'npc:alder', type: 'npc', x: 100, y: 104, label: 'Alder' },
  ]);
  assert.ok(!q.has('npc:alder'), 'Alder keeps a label');
  assert.ok(q.left.has('npc:alder'), 'drawn to the left of the pin');
  assert.ok(!q.left.has('loc:creek'));
});

test('[INT] Professor Alder at his lab keeps a label beside the Creekside pin', async () => {
  const { quietLabels } = await import('./map-data.js');
  // positions from the round-8 integration replay (screen px)
  const q = quietLabels([
    { key: 'loc:creekside', type: 'place', x: 656, y: 355, label: 'Creekside' },
    { key: 'loc:lab', type: 'place', x: 640, y: 362, label: 'Creekside Field Lab' },
    { key: 'npc:alder', type: 'npc', x: 641, y: 361, label: 'Professor Alder' },
    { key: 'npc:june', type: 'npc', x: 674, y: 318, label: 'June' },
  ]);
  assert.ok(!q.has('npc:alder'), 'Alder is named on the map');
});

// [S1] Round 9 (second friend test): Mara hidden under the home icon, no shop on the map.
test('[S1] the tracker names a person: a marker of their own, lifted beside the cabin, never quiet', async () => {
  const { buildMarkers, quietLabels, targetMarker } = await import('./map-data.js');
  const home = { x: 0, z: 0 };
  const pois = {
    cabin: { id: 'cabin', kind: 'cabin', pos: { x: 0, z: 0 } },
    npc_mara: { id: 'npc_mara', kind: 'npc', pos: { x: 5, z: 4 } },
    npc_finn: { id: 'npc_finn', kind: 'npc', pos: { x: 100, z: -200 } },
    shop_finn: { id: 'shop_finn', kind: 'shop', name: "Finn's Field Supply", pos: { x: 104, z: -203 } },
  };
  const npcs = { mara: { id: 'mara', name: 'Mara', poi: 'npc_mara', role: 'Veteran Naturalist' }, finn: { id: 'finn', name: 'Finn', poi: 'npc_finn', role: 'Equipment Specialist' } };
  const quests = {
    unseen_singer: { id: 'unseen_singer', name: 'The Unseen Singer', giver: 'mara', ordered: true, autoStart: true, objectives: [{ id: 'h', text: 'Hear', count: 1 }] },
    perfect_moment: { id: 'perfect_moment', name: 'A Perfect Moment', giver: 'finn', objectives: [{ id: 'f', text: 'Photo', count: 1 }] },
  };
  const ms = buildMarkers({ locations: {}, pois, npcs, flags: {}, quests, questStates: { unseen_singer: { status: 'complete', tracked: true, progress: { h: 1 } } }, home, isExplored: () => true });
  const t = ms.find((m) => m.type === 'target');
  assert.ok(t, 'no target marker');
  assert.equal(t.label, 'Mara – hand in');
  assert.equal(t.lift, true);
  assert.deepEqual([t.x, t.z], [5, 4]);
  // Its label is never quietened, even right on top of the cabin's.
  const items = ms.map((m) => ({ key: m.key, type: m.type, x: m.x, y: m.z, label: m.label }));
  assert.ok(!quietLabels(items).has('target'));
  // Finn's stall: his pin is the shop, named, and the shop has no hidden pin of its own.
  const f = ms.find((m) => m.key === 'npc:finn');
  assert.equal(f.icon, 'shop');
  assert.equal(f.label, "Finn's Field Supply · Finn");
  assert.ok(!ms.some((m) => m.key === 'loc:shop_finn'));
  // After the hand-in: the next person (Finn) is the target, lifted off his shop's pin.
  const next = targetMarker({ questStates: { unseen_singer: { status: 'turned_in' }, perfect_moment: { status: 'available', progress: {} } }, quests, npcs, pois, home });
  assert.equal(next.label, 'Finn – next quest');
  assert.equal(next.lift, true);
  assert.equal(next.nearHome, false);
});
