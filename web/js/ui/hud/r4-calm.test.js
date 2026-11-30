// R4 (a calm first hour): what a beginner sees, and when.
import test from 'node:test';
import assert from 'node:assert/strict';
import { HintTracker, HINTS, memoryStorage } from './hints.js';
import { hintBlocked, nearPickable } from './nudges.js';
import { laterView, suggestedQuest } from '../journal/quest-logic.js';

test('the foraging and cooking hints wait until the first quest is handed in', () => {
  const p = (st) => ({ quests: { unseen_singer: { status: st } } });
  for (const st of ['available', 'active', 'complete']) {
    assert.equal(hintBlocked('forage', p(st)), true, st);
    assert.equal(hintBlocked('cook', p(st)), true, st);
  }
  assert.equal(hintBlocked('forage', p('turned_in')), false);
  assert.equal(hintBlocked('map', p('active')), false);
});

test('"E: pick" fires near a ripe plant, never near a bare one or far away', () => {
  const feet = { x: 0, z: 0 };
  const ripe = { kind: 'forage', verb: 'Pick', pos: { x: 3, y: 0, z: 2 } };
  const bare = { kind: 'forage', verb: 'Look', pos: { x: 1, y: 0, z: 0 } };
  assert.equal(nearPickable([ripe], feet, 5), true);
  assert.equal(nearPickable([bare], feet, 5), false);
  assert.equal(nearPickable([{ ...ripe, pos: { x: 9, y: 0, z: 0 } }], feet, 5), false);
  assert.equal(nearPickable(null, feet), false);
  assert.equal(nearPickable([ripe], null), false);
});

test('the map hint says where to look, never where a bird is', () => {
  assert.match(HINTS.map.text, /where an errand says to look/);
  assert.match(HINTS.map.text, /never where a bird is/);
  assert.deepEqual(HINTS.map.keys, ['M']);
  assert.ok(HINTS.forage.once && HINTS.forage.keys.includes('E'));
});

test('hint memory survives a reload of the same adventure', () => {
  const store = memoryStorage();
  const a = new HintTracker(store);
  assert.ok(a.request('movement', 0));
  a.complete('movement');
  assert.ok(a.request('mara', 30));
  a.dismiss();
  const b = new HintTracker(store); // the page after a reload, same adventure storage
  assert.equal(b.available('movement'), false);
  assert.equal(b.available('mara'), false);
  assert.equal(b.request('movement', 100), null);
});

test('the quest log folds the quests not yet open behind one "Later" line', () => {
  const locked = Array.from({ length: 16 }, (_, i) => ({ def: { id: 'q' + i } }));
  const shut = laterView(locked);
  assert.deepEqual({ count: shut.count, open: shut.open, label: shut.label, rows: shut.rows.length }, { count: 16, open: false, label: 'Later', rows: 0 });
  assert.equal(laterView(locked, true).rows.length, 16);
  assert.deepEqual(laterView([], true), { count: 0, open: false, label: 'Later', rows: [] });
});

test('nothing is suggested over the first quest while it is under way', () => {
  const q = (st) => ({ unseen_singer: { status: st }, perfect_moment: { status: 'available' } });
  assert.equal(suggestedQuest(q('active')), null);
  assert.equal(suggestedQuest(q('complete')), null);
  assert.equal(suggestedQuest(q('turned_in')), 'perfect_moment');
});
