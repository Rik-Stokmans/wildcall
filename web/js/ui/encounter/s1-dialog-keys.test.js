// [S1] Round 9 (second friend test): "Dialogue choices show 1/2/3 number badges, but
// pressing the number keys did nothing; only clicking worked." Keyboard events, as the
// browser makes them (code + key, repeat, target), dispatched through an event target in
// every state of a conversation. (Node has no KeyboardEvent; this is the same shape: an
// Event with code / key / repeat. The running game was checked with real key presses:
// tools/shot/plans/s1-dialog-keys.json.)
import test from 'node:test';
import assert from 'node:assert/strict';
import { dialogKeyAction, dialogInFront, keyChoiceIndex } from './dialog.js';

class KeyboardEvent extends Event {
  constructor(type, init = {}) {
    super(type, { bubbles: true, cancelable: true });
    this.code = init.code ?? '';
    this.key = init.key ?? '';
    this.repeat = !!init.repeat;
    this._target = init.target || null;
  }
  get target() { return this._target || super.target; }
}

const hub = { choices: Array.from({ length: 9 }, (_, i) => ({ id: 'c' + i, text: 'choice ' + i })) };

/** Press keys at a window-like target whose listener applies the dialogue's key rule. */
function press(state, ...keys) {
  const win = new EventTarget();
  const got = [];
  win.addEventListener('keydown', (e) => {
    const k = dialogKeyAction(e, state);
    if (k.act !== 'none') e.preventDefault();
    got.push(k);
  }, true);
  for (const k of keys) {
    const init = typeof k === 'string' ? { code: k, key: k.replace(/^(Digit|Numpad)/, '') } : k;
    win.dispatchEvent(new KeyboardEvent('keydown', init));
  }
  return got;
}

test('a line still typing: the first number shows the whole speech, it is never lost', () => {
  const [k] = press({ top: 'dialog', view: hub, typing: true, atEnd: true }, 'Digit2');
  assert.deepEqual(k, { act: 'reveal', index: 1 });
});

test('more lines waiting: a number reveals them; Space advances', () => {
  const [n, s] = press({ top: 'dialog', view: hub, typing: false, atEnd: false }, 'Digit1', 'Space');
  assert.equal(n.act, 'reveal');
  assert.equal(s.act, 'advance');
});

test('line complete, a hub with many choices: every badge 1-9 picks its choice, Numpad too', () => {
  const st = { top: 'dialog', view: hub, typing: false, atEnd: true };
  const keys = Array.from({ length: 9 }, (_, i) => 'Digit' + (i + 1));
  assert.deepEqual(press(st, ...keys).map((k) => k.index), [0, 1, 2, 3, 4, 5, 6, 7, 8]);
  assert.ok(press(st, ...keys).every((k) => k.act === 'choose'));
  assert.deepEqual(press(st, 'Numpad3')[0], { act: 'choose', index: 2 });
  // a number past the list does nothing
  assert.equal(press({ ...st, view: { choices: hub.choices.slice(0, 3) } }, 'Digit5')[0].act, 'none');
});

test('a keyboard or tool that sends no code still works by key', () => {
  const [k] = press({ top: 'dialog', view: hub, atEnd: true }, { code: '', key: '3' });
  assert.deepEqual(k, { act: 'choose', index: 2 });
  assert.equal(keyChoiceIndex({ code: 'Digit0', key: '0' }), 9);
  assert.equal(keyChoiceIndex({ code: 'KeyA', key: 'a' }), -1);
  // AZERTY: the top row sends '&' as key but Digit1 as code: the code wins
  assert.equal(keyChoiceIndex({ code: 'Digit1', key: '&' }), 0);
});

test('under the reward card the keys belong to the card; back in front they work again', () => {
  // the hand-in: the reward card is on top, the conversation waits behind it
  assert.equal(press({ top: 'rewards', view: hub, atEnd: true }, 'Digit1')[0].act, 'none');
  assert.equal(press({ top: 'dialog', view: hub, atEnd: true, held: true }, 'Digit1')[0].act, 'none');
  // after the card (or the shop) closed: the conversation is in front again
  assert.deepEqual(press({ top: 'dialog', view: hub, atEnd: true, held: false }, 'Digit1')[0], { act: 'choose', index: 0 });
  assert.equal(dialogInFront('dialog'), true);
  assert.equal(dialogInFront('rewards'), false);
});

test('key repeats, text fields and a focused button are left alone', () => {
  const st = { top: 'dialog', view: hub, atEnd: true };
  assert.equal(press(st, { code: 'Digit1', key: '1', repeat: true })[0].act, 'none');
  assert.equal(press(st, { code: 'Digit1', key: '1', target: { tagName: 'INPUT' } })[0].act, 'none');
  assert.equal(press(st, { code: 'Space', key: ' ', target: { tagName: 'BUTTON' } })[0].act, 'none');
  // a number with a focused button (the last choice clicked) still picks
  assert.equal(press(st, { code: 'Digit2', key: '2', target: { tagName: 'BUTTON' } })[0].act, 'choose');
});
