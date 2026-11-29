import test from 'node:test';
import assert from 'node:assert/strict';
import { shouldRelock, showLookPill, GESTURE_WINDOW_MS, KEYMAP, SCREEN_ACTIONS } from './input.js';

const base = { mode: 'play', prev: 'ui', locked: false, noLock: false, now: 10000, lastGesture: 9900, gestureKey: 'KeyJ' };

test('play resuming from a screen after a key press or click re-captures the mouse', () => {
  assert.equal(shouldRelock(base), true);                              // J closed the journal
  assert.equal(shouldRelock({ ...base, gestureKey: '' }), true);         // Resume button click
  assert.equal(shouldRelock({ ...base, prev: 'mainmenu' }), true);       // Continue on the title
});

test('no re-capture without a fresh gesture, after Esc, when locked or disabled', () => {
  assert.equal(shouldRelock({ ...base, lastGesture: base.now - GESTURE_WINDOW_MS - 1 }), false);
  assert.equal(shouldRelock({ ...base, lastGesture: -Infinity }), false);
  assert.equal(shouldRelock({ ...base, gestureKey: 'Escape' }), false);
  assert.equal(shouldRelock({ ...base, locked: true }), false);
  assert.equal(shouldRelock({ ...base, noLock: true }), false);
  assert.equal(shouldRelock({ ...base, mode: 'ui' }), false);
  assert.equal(shouldRelock({ ...base, prev: 'boot' }), false);
});

test('the "Click to look around" pill shows only in play without a captured mouse', () => {
  assert.equal(showLookPill({ mode: 'play', locked: false, noLock: false }), true);
  assert.equal(showLookPill({ mode: 'play', locked: true, noLock: false }), false);
  assert.equal(showLookPill({ mode: 'play', locked: false, noLock: true }), false);
  assert.equal(showLookPill({ mode: 'ui', locked: false, noLock: false }), false);
  assert.equal(showLookPill({ mode: 'mainmenu', locked: false, noLock: false }), false);
});

test('the control table is intact', () => {
  assert.equal(KEYMAP.KeyQ, 'follow');
  assert.ok(SCREEN_ACTIONS.has('escape'));
});
