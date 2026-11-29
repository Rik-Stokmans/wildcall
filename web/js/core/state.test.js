import test from 'node:test';
import assert from 'node:assert/strict';
import { createBus } from './bus.js';
import { createState, loadSettings, DEFAULT_SETTINGS } from './state.js';
import { createStore } from './store.js';

function bridge() {
  const file = {};
  return { file, store: { get: (k) => file[k] ?? null, set: (k, v) => { file[k] = v; return true; }, remove: (k) => { delete file[k]; }, keys: () => Object.keys(file) } };
}

test('settings load from and save to ctx.store (machine/settings)', () => {
  const b = bridge();
  const store = createStore({ bridge: b, getLocal: () => null });
  const state = createState(createBus(), store);
  assert.equal(state.settings.fov, DEFAULT_SETTINGS.fov);
  state.setSetting('fov', 95);
  state.setSetting('invertY', true);
  assert.equal(JSON.parse(b.file['machine/settings']).fov, 95);
  // A relaunch: a new page (new origin, empty localStorage), the same desktop file.
  const again = createState(createBus(), createStore({ bridge: b, getLocal: () => null }));
  assert.equal(again.settings.fov, 95);
  assert.equal(again.settings.invertY, true);
  assert.equal(again.settings.soundRing, true, 'defaults fill keys that were never saved');
});

test('settings without a store, or with a corrupt value, fall back to the defaults', () => {
  assert.deepEqual(loadSettings(null), {});
  const b = bridge();
  b.file['machine/settings'] = '[1,2]';
  assert.deepEqual(loadSettings(createStore({ bridge: b, getLocal: () => null })), {});
  const state = createState(createBus());
  assert.doesNotThrow(() => state.setSetting('fov', 80));
  assert.equal(state.settings.fov, 80);
});

test('a narrator setting saved before it became opt-in is dropped', () => {
  const b = bridge();
  b.file['machine/settings'] = JSON.stringify({ narrator: 'normal' });
  const state = createState(createBus(), createStore({ bridge: b, getLocal: () => null }));
  assert.equal(state.settings.narrator, 'off');
});
