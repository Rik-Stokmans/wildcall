import { test } from 'node:test';
import assert from 'node:assert/strict';
import { PEEK, PEEK_TEXT, peekKind, inField, peekable, keepsCover, pickTarget, createPeek, stepPeek } from './peekLogic.js';
import { ACT, FLAG } from './constants.js';

test('[R3] peek: the followed voice first, else the clued bird nearest the middle of the glass', () => {
  const c = [
    { id: 1, field: true, clue: true, axis: 0.5, dist: 10 },
    { id: 2, field: true, clue: true, axis: 0.1, dist: 30 },
    { id: 3, field: true, clue: false, axis: 0.0, dist: 5 },
    { id: 4, field: false, clue: true, axis: 0.0, dist: 5 },
    { id: 5, field: true, clue: true, axis: 0.0, dist: PEEK.range + 1 },
  ];
  assert.equal(pickTarget(c, 0), 2, 'nearest the axis among clued birds in the field and in range');
  assert.equal(pickTarget(c, 1), 1, 'the followed voice wins');
  assert.equal(pickTarget(c, 3), 3, 'followed, even without a clue card');
  assert.equal(pickTarget(c, 4), 2, 'followed but outside the glass: not it');
  assert.equal(pickTarget([], 0), 0);
});

test('[R3] peek: the glass is an ellipse in front of the lens', () => {
  assert.ok(inField(0, 0, 0.5));
  assert.ok(inField(0.6, 0.6, 0.5));
  assert.ok(!inField(0.9, 0.9, 0.5));
  assert.ok(!inField(0, 0, 1.2), 'behind the camera');
});

test('[R3] peek: hidden inside the glass for a moment -> say so; visible again -> the line goes', () => {
  const st = createPeek();
  stepPeek(st, 7, true, 0.05, 0.25);
  assert.equal(st.show, false, 'not at once');
  for (let i = 0; i < 3; i++) stepPeek(st, 7, true, NaN, 0.25); // measured 4x a second, frames between keep the last value
  assert.equal(st.show, true, 'after ~0.6 s hidden');
  assert.equal(st.open, true, 'after ~1 s of looking the window opens fully');
  stepPeek(st, 7, true, 0.9, 0.25);
  assert.equal(st.show, true, 'not gone on the first visible test');
  stepPeek(st, 7, true, NaN, 0.3);
  assert.equal(st.show, false, 'gone once it stayed visible');
  // Looking away: no line, the window closes again; a new target starts afresh.
  stepPeek(st, 7, false, NaN, 1);
  assert.equal(st.show, false);
  stepPeek(st, 9, true, 0, 0.1);
  assert.equal(st.look, 0.1);
  assert.equal(st.open, false);
});

test('[R3] peek: plain words for what is in the way', () => {
  assert.equal(peekKind('trunk', 2), 'solid');
  assert.equal(peekKind('ground', 2), 'ground');
  assert.equal(peekKind('crown', 0.2), 'leaves');
  assert.equal(peekKind(null, 0.2, 1.0), 'grass', 'crouched, a bird on the ground');
  assert.equal(peekKind(null, 0.2, 1.6), 'hidden', 'standing: no guessing what hides it');
  assert.equal(peekKind(null, 1.4), 'leaves');
  assert.match(PEEK_TEXT.leaves, /leaves.*wait, or step to the side/);
  for (const t of Object.values(PEEK_TEXT)) assert.ok(t.length < 70, t);
});

test('[R3] peek: flying and hiding birds are not cared about; hiding keeps its cover', () => {
  assert.ok(peekable(ACT.PERCHED, 0));
  assert.ok(!peekable(ACT.FLYING, 0));
  assert.ok(!peekable(ACT.HIDING, 0));
  assert.ok(keepsCover(ACT.PERCHED, FLAG.HIDDEN));
  assert.ok(!keepsCover(ACT.FORAGING, 0));
});
