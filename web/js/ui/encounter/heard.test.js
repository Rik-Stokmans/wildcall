// [INT round 9] "What you heard": friend test 2 asked to replay a heard call on the journal
// page and compare it with the field guide. The memory joins net:call and net:clue per
// bird, keeps a few calls per mystery, and picks each candidate's best-matching call.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { rememberHeard, heardCalls, bestCall, installHeard, HEARD_PER_MYSTERY, HEARD_MAX_MYSTERIES, HEARD_KEY } from './heard.js';
import { FORAGE_AREA_QUESTS } from '../hud/search-area.js';

test('heard: a mystery keeps its newest calls first, a repeat moves to the front, at most a few', () => {
  let m = rememberHeard({}, 'm1', 4, 0);
  m = rememberHeard(m, 'm1', 4, 1);
  m = rememberHeard(m, 'm1', 4, 0);
  assert.deepEqual(m.m1.calls, [{ sp: 4, call: 0 }, { sp: 4, call: 1 }]);
  for (let i = 2; i < 9; i++) m = rememberHeard(m, 'm1', 4, i);
  assert.equal(m.m1.calls.length, HEARD_PER_MYSTERY);
  assert.deepEqual(m.m1.calls[0], { sp: 4, call: 8 });
  assert.deepEqual(rememberHeard(m, '', 1, 1), m, 'no mystery: unchanged');
  assert.deepEqual(rememberHeard(m, 'm2', -1, 0), m, 'bad index: unchanged');
});

test('heard: the memory stays small', () => {
  let m = {};
  for (let i = 0; i < HEARD_MAX_MYSTERIES + 20; i++) m = rememberHeard(m, 'm' + i, 1, 0, i);
  assert.equal(Object.keys(m).length, HEARD_MAX_MYSTERIES);
  assert.ok(m['m' + (HEARD_MAX_MYSTERIES + 19)], 'the newest is kept');
  assert.ok(!m.m0, 'the oldest is forgotten');
});

test('heard: with nothing remembered, a recording of the mystery is played back', () => {
  const recs = [{ mystery: 'm3', spIndex: 7, call: 2 }, { mystery: 'm3', spIndex: 7, call: 2 }, { mystery: 'm4', spIndex: 1, call: 0 }];
  assert.deepEqual(heardCalls({}, 'm3', recs), [{ sp: 7, call: 2 }]);
  assert.deepEqual(heardCalls({ m3: { calls: [{ sp: 7, call: 0 }] } }, 'm3', recs), [{ sp: 7, call: 0 }]);
  assert.deepEqual(heardCalls({}, 'm9', recs), []);
});

test('heard: a candidate is compared by the call that fits the notes, a song first', () => {
  const sp = { calls: [{ kind: 'call', pitch: 'high', pattern: 'repeated' }, { kind: 'song', pitch: 'very high', pattern: 'trill' }, { kind: 'alarm', pitch: 'very high', pattern: 'rattle' }] };
  assert.equal(bestCall(sp, { pitch: 'Very high', pattern: 'Trill' }), 1);
  assert.equal(bestCall(sp, { pitch: 'High', pattern: 'Repeated' }), 0);
  assert.equal(bestCall(sp, {}), 1, 'no notes: the song');
  assert.equal(bestCall({ calls: [] }, {}), -1);
});

test('heard: a call and its clue are joined per bird, in either order, and stored per adventure', async () => {
  const handlers = {};
  const saved = {};
  const ctx = {
    bus: { on: (n, f) => { (handlers[n] ||= []).push(f); } },
    store: { adventure: { get: (k, d) => saved[k] ?? d, set: (k, v) => { saved[k] = v; return true; } } },
    state: { env: { day: 2 }, profile: { journal: { recordings: [] } } },
  };
  const emit = (n, d) => (handlers[n] || []).forEach((f) => f(d));
  const h = installHeard(ctx);
  assert.equal(installHeard(ctx), h, 'idempotent');
  emit('net:call', { bird: 11, sp: 5, call: 1 });
  emit('net:clue', { id: 11, mystery: 'm1' });
  emit('net:clue', { id: 12, mystery: 'm2' }); // clue first
  emit('net:call', { bird: 12, sp: 6, call: 0 });
  emit('net:clue', { id: 13, mystery: '' });
  assert.deepEqual(h.calls('m1'), [{ sp: 5, call: 1 }]);
  assert.deepEqual(h.calls('m2'), [{ sp: 6, call: 0 }]);
  await new Promise((r) => setTimeout(r, 1700));
  assert.deepEqual(saved[HEARD_KEY].m1.calls, [{ sp: 5, call: 1 }]);
});

test('forage marks: the client knows every quest the engine marks a plant for', () => {
  const go = readFileSync(new URL('../../../../internal/content/forage_guide.go', import.meta.url), 'utf8');
  const first = go.match(/const ForageGuideQuest = "([^"]+)"/)[1];
  const list = go.match(/var ForageGuideQuests = \[\]string\{([^}]*)\}/)[1];
  const ids = [first, ...[...list.matchAll(/"([^"]+)"/g)].map((x) => x[1])];
  for (const id of ids) assert.ok(FORAGE_AREA_QUESTS.has(id), id);
});

test('forage marks: a plant mark of a quest that is not tracked still gets its own, named line', async () => {
  const { otherAreaLine } = await import('../hud/search-area.js');
  const area = { questId: 'tea_at_the_cabin', kind: 'forage', name: 'Stinging Nettle: a bed of tall, toothed leaves by the cabin', x: 0, z: -80, radius: 6 };
  assert.equal(otherAreaLine(area, { tea_at_the_cabin: { name: 'Tea at the Cabin' } }, { x: 0, z: 0 }),
    'Tea at the Cabin: Stinging Nettle: a bed of tall, toothed leaves by the cabin, 80 m north');
  assert.equal(otherAreaLine({ ...area, name: '' }, {}, { x: 0, z: 0 }), '');
});

test('a probable name at full confidence says what is missing, not "100% sure"', async () => {
  const { resultView, CERTAIN_CONFIDENCE } = await import('./logic.js');
  const byId = { eurasian_wren: { id: 'eurasian_wren', name: 'Eurasian Wren' } };
  const v = resultView({ outcome: 'probable', species: 'eurasian_wren', confidence: 100, notes: [] }, { speciesById: byId });
  assert.ok(!/100% sure/.test(v.lead), v.lead);
  assert.match(v.lead, /no colour or mark/);
  const w = resultView({ outcome: 'probable', species: 'eurasian_wren', confidence: CERTAIN_CONFIDENCE - 10, notes: [] }, { speciesById: byId });
  assert.match(w.lead, /% sure/);
});
