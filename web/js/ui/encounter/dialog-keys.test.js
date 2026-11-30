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

// R4 (friend test): a number pressed while a line is typing was lost.
import { numberKeyAction, repPanel } from './dialog.js';

test('a number key is never lost: first it reveals, then it chooses', () => {
  const choices = [{ id: 'a' }, { id: 'b' }];
  assert.equal(numberKeyAction({ typing: true, atEnd: true, choices, index: 0 }), 'reveal');
  assert.equal(numberKeyAction({ typing: false, atEnd: false, choices, index: 1 }), 'reveal');
  assert.equal(numberKeyAction({ typing: false, atEnd: true, choices, index: 1 }), 'choose');
  assert.equal(numberKeyAction({ typing: false, atEnd: true, choices, index: 5 }), 'none');
  assert.equal(numberKeyAction({ typing: true, atEnd: true, choices, index: -1 }), 'none');
});

test('the faction panel shows the live reputation, labelled as reputation', () => {
  // The turn-in node was dressed before the +15 was paid: the profile wins.
  const p = repPanel('naturalists', 2, 17, 'Field Naturalists');
  assert.equal(p.rep, 17);
  assert.equal(p.title, 'Field Naturalists reputation');
  assert.equal(repPanel('naturalists', 2, undefined, 'Field Naturalists').rep, 2);
  assert.equal(repPanel('naturalists', undefined, undefined, 'X').rep, 0);
  // The person's standing is a word, labelled apart from the faction's number.
  const m = repPanel('naturalists', 2, 17, 'Field Naturalists', 'Mara');
  assert.equal(m.standing, 'Mara knows you as: Acquaintance');
  assert.equal(m.next, 'Trusted at 60 reputation');
});
