import test from 'node:test';
import assert from 'node:assert/strict';
import { createBus } from './bus.js';
import { createUI } from './ui.js';
import { wantPause, pauseMessage, createPause, PAUSE_RENEW_S } from './pause.js';

globalThis.document = globalThis.document || { getElementById: () => ({ appendChild() {} }) };
const root = () => ({ hidden: false, parentNode: {}, classList: { add() {} } });

test('a blocking screen pauses only once play has begun', () => {
  assert.equal(wantPause({ mode: 'ui', anyOpen: true, playing: true }), true);
  assert.equal(wantPause({ mode: 'play', anyOpen: true, playing: true }), true); // kit confirm
  assert.equal(wantPause({ mode: 'play', anyOpen: false, playing: true }), false);
  assert.equal(wantPause({ mode: 'mainmenu', anyOpen: true, playing: true }), false);
  assert.equal(wantPause({ mode: 'ui', anyOpen: true, playing: false }), false); // settings over the title
});

test('requests are sent on change and renewed while the screen stays open', () => {
  assert.deepEqual(pauseMessage(true, null, 0), { paused: true });
  assert.equal(pauseMessage(true, { paused: true, at: 0 }, PAUSE_RENEW_S - 0.5), null);
  assert.deepEqual(pauseMessage(true, { paused: true, at: 0 }, PAUSE_RENEW_S), { paused: true });
  assert.deepEqual(pauseMessage(false, { paused: true, at: 0 }, 1), { paused: false });
  assert.equal(pauseMessage(false, { paused: false, at: 0 }, 100), null);
});

function setup() {
  const bus = createBus();
  const state = {
    mode: 'mainmenu', welcome: {},
    setMode(m) { if (state.mode !== m) { const prev = state.mode; state.mode = m; bus.emit('mode', { mode: m, prev }); } },
  };
  const ui = createUI(bus, state, { noLock: true });
  for (const n of ['mainmenu', 'menu', 'dialog', 'rewards']) ui.register(n, { root: root() });
  const sent = [];
  let t = 0;
  const pause = createPause({ bus, state, ui, net: { send: (type, d) => sent.push([type, d]) }, now: () => t });
  return { bus, state, ui, sent, pause, setT: (v) => { t = v; } };
}

test('the dialogue → rewards hand-over keeps one pause; closing the last screen ends it', () => {
  const { bus, state, ui, sent, pause } = setup();
  ui.open('mainmenu');
  ui.open('menu', { tab: 'settings' }); // settings over the title: no pause
  ui.close('menu');
  ui.close('mainmenu');
  state.setMode('play');
  bus.emit('game:start', {});
  assert.deepEqual(sent, []);
  ui.open('dialog');
  ui.open('rewards'); // replaces the dialogue; isOpen() never blinks false
  ui.close('rewards');
  assert.deepEqual(sent.map(([, d]) => d.paused), [true, false]);
  assert.equal(sent[0][1].screen, 'dialog');
  assert.equal(pause.paused, false);
  pause.dispose();
});

test('a held confirm during play pauses; the safety net heals a missed close', () => {
  const { bus, state, ui, sent, pause, setT } = setup();
  state.setMode('play');
  bus.emit('game:start', {});
  const release = ui.hold('confirm');
  assert.deepEqual(sent.at(-1)[1], { paused: true, screen: 'confirm' });
  setT(PAUSE_RENEW_S + 1);
  pause.sync(); // the periodic renewal
  assert.equal(sent.length, 2);
  release();
  assert.deepEqual(sent.at(-1)[1], { paused: false });
  pause.dispose();
});

test('[R7 hooks] the sky clock and the buff chip hold while the engine says paused', async () => {
  const { EnvInterp } = await import('../sky/skymath.js');
  const { gameHoursNow } = await import('../forage/logic.js');
  const env = { time: 10, day: 1, dayLen: 2400, paused: true };
  const ip = new EnvInterp();
  ip.set(env);
  for (let i = 0; i < 600; i++) ip.step(0.1);
  assert.equal(ip.cur.time, 10);
  assert.equal(gameHoursNow(env, 3), 10);
  ip.set({ ...env, paused: false });
  ip.step(60);
  assert.ok(ip.cur.time > 10.5);
  assert.ok(gameHoursNow({ ...env, paused: false }, 3) > 10);
});
