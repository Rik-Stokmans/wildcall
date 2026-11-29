import test from 'node:test';
import assert from 'node:assert/strict';
import { createBus } from './bus.js';
import { createUI } from './ui.js';

// A minimal DOM: core/ui.js only needs #screens and elements with hidden/classList.
globalThis.document = globalThis.document || {
  getElementById: () => ({ appendChild() {} }),
};
const root = () => ({ hidden: false, parentNode: {}, classList: { add() {} } });

function setup() {
  const bus = createBus();
  const state = { mode: 'play', setMode(m) { if (state.mode !== m) { const prev = state.mode; state.mode = m; bus.emit('mode', { mode: m, prev }); } } };
  const ui = createUI(bus, state, { noLock: true });
  const log = [];
  bus.on('ui:open', (e) => log.push(['open', e.name, ui.isOpen()]));
  bus.on('ui:close', (e) => log.push(['close', e.name, e.anyOpen, ui.isOpen()]));
  for (const n of ['journal', 'map', 'menu', 'mainmenu']) ui.register(n, { root: root() });
  ui.register('rareitem', { root: root(), overlay: true });
  return { bus, state, ui, log };
}

test('every open and close emits its event, and isOpen() never blinks false on a replace', () => {
  const { ui, log, state } = setup();
  ui.open('journal');
  assert.equal(state.mode, 'ui');
  ui.open('map'); // replaces the journal
  ui.open('rareitem'); // overlay on top
  ui.close();
  ui.close();
  assert.equal(state.mode, 'play');
  assert.deepEqual(log, [
    ['open', 'journal', true],
    ['close', 'journal', true, true],
    ['open', 'map', true],
    ['open', 'rareitem', true],
    ['close', 'rareitem', true, true],
    ['close', 'map', false, false],
  ]);
});

test('closeAll closes each screen; the last close reports nothing open', () => {
  const { ui, log } = setup();
  ui.open('journal');
  ui.open('rareitem');
  log.length = 0;
  ui.closeAll();
  assert.deepEqual(log, [['close', 'rareitem', true, true], ['close', 'journal', false, false]]);
  assert.equal(ui.isOpen(), false);
});

test('ui.hold counts a modal as open without changing the mode', () => {
  const { ui, log, state } = setup();
  const release = ui.hold('confirm');
  assert.equal(ui.isOpen(), true);
  assert.equal(ui.isOpen('confirm'), true);
  assert.equal(state.mode, 'play');
  const release2 = ui.hold('confirm');
  release();
  release(); // twice is harmless
  assert.equal(ui.isOpen(), true);
  release2();
  assert.equal(ui.isOpen(), false);
  assert.deepEqual(log.map((l) => l.slice(0, 2)), [['open', 'confirm'], ['open', 'confirm'], ['close', 'confirm'], ['close', 'confirm']]);
});
