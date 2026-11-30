// [R1] Height words with hysteresis.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { steadyElevationText, resetSteadyElevation } from './elev-steady.js';

const D = Math.PI / 180;

test('a source near eye level does not flip between a little below and a little above', () => {
  resetSteadyElevation();
  assert.equal(steadyElevationText(7, '', -8 * D), 'a little below you');
  // Small wobbles around the edges keep the word.
  assert.equal(steadyElevationText(7, '', -4 * D), 'a little below you');
  assert.equal(steadyElevationText(7, '', -9 * D), 'a little below you');
  // Above the eye: it must pass eye level, never jump straight to "a little above".
  assert.equal(steadyElevationText(7, '', 1 * D), 'at eye level');
  assert.equal(steadyElevationText(7, '', 8 * D), 'at eye level');
  assert.equal(steadyElevationText(7, '', 12 * D), 'a little above you');
});

test('sources are remembered apart; no id or no angle falls back to the plain word', () => {
  resetSteadyElevation();
  assert.equal(steadyElevationText(1, '', -8 * D), 'a little below you');
  assert.equal(steadyElevationText(2, '', -4 * D), 'at eye level');
  assert.equal(steadyElevationText(0, '', -4 * D), 'at eye level');
  assert.equal(steadyElevationText(3, 'above', undefined), 'from above');
});
