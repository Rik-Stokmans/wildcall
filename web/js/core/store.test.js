import test from 'node:test';
import assert from 'node:assert/strict';
import { createStore, adventureIdOf, LEGACY_SETTINGS_KEY, LEGACY_HINTS_KEY } from './store.js';

/** A fake window.wildcallDesktop with a store over a plain object (like store.json). */
function fakeBridge(file = {}) {
  return {
    file,
    store: {
      get: (k) => (k in file ? file[k] : null),
      set: (k, v) => { file[k] = v; return true; },
      remove: (k) => { delete file[k]; return true; },
      keys: () => Object.keys(file),
    },
  };
}

/** A localStorage-like object. */
function fakeLocal(init = {}) {
  const m = new Map(Object.entries(init));
  return {
    map: m,
    get length() { return m.size; },
    key: (i) => [...m.keys()][i] ?? null,
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => { m.set(k, String(v)); },
    removeItem: (k) => { m.delete(k); },
  };
}

const throwingLocal = () => { throw new Error('SecurityError: storage is blocked'); };
function brokenLocal() {
  return {
    get length() { throw new Error('blocked'); },
    key() { throw new Error('blocked'); },
    getItem() { throw new Error('blocked'); },
    setItem() { throw new Error('QuotaExceededError'); },
    removeItem() { throw new Error('blocked'); },
  };
}

test('desktop backend: values persist across store instances (a relaunch on another port)', () => {
  const bridge = fakeBridge();
  const a = createStore({ bridge, getLocal: () => fakeLocal() });
  assert.equal(a.backend, 'desktop');
  assert.equal(a.machine.set('settings', { fov: 95, invertY: true }), true);
  a.bindAdventure('adv1', { seed: 7, hasSave: true });
  a.adventure.storage.setItem('wildcall.waypoints.7', '{"v":1}');
  // A new page on a new origin: localStorage is empty, the desktop file is not.
  const b = createStore({ bridge, getLocal: () => fakeLocal() });
  assert.deepEqual(b.machine.get('settings'), { fov: 95, invertY: true });
  b.bindAdventure('adv1');
  assert.equal(b.adventure.storage.getItem('wildcall.waypoints.7'), '{"v":1}');
  assert.ok(bridge.file['machine/settings']);
  assert.ok(bridge.file['adventure:adv1/wildcall.waypoints.7']);
});

test('local backend when there is no desktop bridge', () => {
  const ls = fakeLocal();
  const s = createStore({ bridge: null, getLocal: () => ls });
  assert.equal(s.backend, 'local');
  s.machine.set('quality', 'low');
  assert.equal(ls.getItem('wildcall:machine/quality'), '"low"');
  assert.equal(createStore({ bridge: null, getLocal: () => ls }).machine.get('quality'), 'low');
});

test('a throwing localStorage never throws out of the store', () => {
  for (const getLocal of [throwingLocal, () => brokenLocal()]) {
    const s = createStore({ bridge: null, getLocal });
    assert.doesNotThrow(() => {
      s.machine.set('settings', { a: 1 });
      // The value is still there for this session.
      assert.deepEqual(s.machine.get('settings'), { a: 1 });
      s.machine.remove('settings');
      assert.equal(s.machine.get('settings', 'none'), 'none');
      s.bindAdventure('x', { seed: 1, hasSave: true });
      s.adventure.storage.setItem('k', 'v');
      assert.equal(s.adventure.storage.getItem('k'), 'v');
      s.machine.keys();
    });
  }
  assert.equal(createStore({ bridge: null, getLocal: throwingLocal }).backend, 'memory');
});

test('a throwing desktop bridge falls back to the cache', () => {
  const bridge = { store: { get() { throw new Error('ipc'); }, set() { throw new Error('ipc'); }, remove() { throw new Error('ipc'); }, keys() { throw new Error('ipc'); } } };
  const s = createStore({ bridge, getLocal: () => fakeLocal() });
  assert.equal(s.backend, 'desktop');
  assert.equal(s.machine.set('x', 1), false);
  assert.equal(s.machine.get('x'), 1);
  assert.ok(s.machine.keys().includes('x'));
});

test('adventure namespaces are separate and store.adventure follows the bound id', () => {
  const events = [];
  const bus = { emit: (e, d) => events.push([e, d]) };
  const s = createStore({ bridge: fakeBridge(), getLocal: () => fakeLocal(), bus });
  // Before the welcome: a scratch namespace, never persisted.
  assert.equal(s.adventureId, '');
  assert.equal(s.adventure.set('early', 1), false);
  assert.equal(s.adventure.get('early'), 1);
  s.bindAdventure('one');
  assert.equal(s.adventure.get('early'), null, 'scratch is dropped on binding');
  s.adventure.set('hints', { seen: ['movement'] });
  s.bindAdventure('two');
  assert.equal(s.adventure.get('hints'), null);
  assert.deepEqual(s.ns('adventure:one').get('hints'), { seen: ['movement'] });
  assert.equal(s.adventure.name, 'adventure:two');
  s.bindAdventure('two'); // same id again: no event
  assert.deepEqual(events, [['store:adventure', { id: 'one' }], ['store:adventure', { id: 'two' }]]);
  assert.deepEqual(s.ns('adventure:one').keys(), ['hints']);
});

test('one-time migration of the keys kept in localStorage before the store', () => {
  const ls = fakeLocal({
    [LEGACY_SETTINGS_KEY]: JSON.stringify({ fov: 88, invertY: true }),
    [LEGACY_HINTS_KEY]: '{"seen":["movement"]}',
    'wildcall.waypoints.42': '{"v":1,"seq":2,"list":[]}',
    'wildcall.regions.42': '{"0,0":1}',
    'wildcall.waypoints.99': '{"v":1,"seq":5,"list":[]}',
  });
  const bridge = fakeBridge();
  const s = createStore({ bridge, getLocal: () => ls });
  assert.deepEqual(s.machine.get('settings'), { fov: 88, invertY: true });
  // A brand-new adventure does not inherit the old memory…
  s.bindAdventure('fresh', { seed: 42, hasSave: false });
  assert.equal(s.adventure.storage.getItem(LEGACY_HINTS_KEY), null);
  // …the adventure that existed before the store does, for its own seed only.
  s.bindAdventure('old', { seed: 42, hasSave: true });
  assert.equal(s.adventure.storage.getItem(LEGACY_HINTS_KEY), '{"seen":["movement"]}');
  assert.equal(s.adventure.storage.getItem('wildcall.waypoints.42'), '{"v":1,"seq":2,"list":[]}');
  assert.equal(s.adventure.storage.getItem('wildcall.regions.42'), '{"0,0":1}');
  assert.equal(s.adventure.storage.getItem('wildcall.waypoints.99'), null);
  // Only once: a later adventure (or a settings change) is not overwritten from the old keys.
  s.bindAdventure('later', { seed: 42, hasSave: true });
  assert.equal(s.adventure.storage.getItem(LEGACY_HINTS_KEY), null);
  s.machine.set('settings', { fov: 70 });
  const again = createStore({ bridge, getLocal: () => ls });
  assert.deepEqual(again.machine.get('settings'), { fov: 70 });
});

test('corrupt values read as the fallback', () => {
  const bridge = fakeBridge({ 'machine/settings': '{oops' });
  const s = createStore({ bridge, getLocal: () => fakeLocal() });
  assert.equal(s.machine.get('settings', 'fb'), 'fb');
});

test('adventureIdOf', () => {
  assert.equal(adventureIdOf({ adventureId: 'a1b2' }), 'a1b2');
  assert.equal(adventureIdOf({ world: { seed: 12 } }), 'seed-12');
  assert.equal(adventureIdOf({ seed: 5 }), 'seed-5');
  assert.equal(adventureIdOf(null), '');
});
