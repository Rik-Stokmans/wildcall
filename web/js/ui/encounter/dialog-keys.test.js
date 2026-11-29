// P1: dialogue choices are keyed 1-9 then 0 for the tenth, and never numbered past ten.
import test from 'node:test';
import assert from 'node:assert/strict';
import { choiceKey, choiceIndex } from './dialog.js';

test('choice keys: 1-9, 0 for the tenth, none after', () => {
  assert.deepEqual(Array.from({ length: 12 }, (_, i) => choiceKey(i)), ['1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '', '']);
  assert.equal(choiceIndex('Digit1'), 0);
  assert.equal(choiceIndex('Digit9'), 8);
  assert.equal(choiceIndex('Digit0'), 9);
  assert.equal(choiceIndex('Numpad0'), 9);
  assert.equal(choiceIndex('KeyA'), -1);
  assert.equal(choiceIndex(''), -1);
});
