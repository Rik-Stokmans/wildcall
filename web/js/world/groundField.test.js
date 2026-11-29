// P3: the prone sight lane runs on to the focus distance while an optic is raised.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { collectGaps, laneReach, MAX_GAPS, NO_SIGHT, PRONE_LANE, LANE_REACH_MAX, LANE_SIGHT } from './groundField.js';

const flat = () => 0;
const airborne = () => false;

test('laneReach: none for close focus, capped at 25 m', () => {
  assert.equal(laneReach(0), 0);
  assert.equal(laneReach(2), 0);
  assert.equal(laneReach(13), 13);
  assert.equal(laneReach(400), LANE_REACH_MAX);
  assert.equal(laneReach(undefined), 0);
});

test('prone with an optic: one low sight point at the focus distance', () => {
  const out = new Float32Array(MAX_GAPS * 4), y = new Float32Array(MAX_GAPS);
  const feet = { x: 0, y: 0, z: 0 };
  const lane = { dx: 0, dz: -1, reach: 0 };
  const n0 = collectGaps(out, { x: 0, z: 0 }, [], airborne, flat, null, feet, y, lane);
  assert.equal(n0, 1 + PRONE_LANE.length);
  lane.reach = 13;
  const n = collectGaps(out, { x: 0, z: 0 }, [], airborne, flat, null, feet, y, lane);
  assert.equal(n, 2 + PRONE_LANE.length);
  const i = n - 1;
  assert.equal(out[i * 4], 0);
  assert.equal(out[i * 4 + 1], -13);
  assert.equal(out[i * 4 + 3], 1);           // shrinks nothing around itself
  assert.ok(Math.abs(y[i] - LANE_SIGHT) < 1e-6);   // a sight line low over the ground
  for (let k = 1; k < i; k++) assert.equal(y[k], NO_SIGHT);
  // The budget still holds with many ground birds about.
  const birds = Array.from({ length: 20 }, (_, k) => ({ act: 0, pos: { x: k - 10, y: 0, z: -5 } }));
  assert.ok(collectGaps(out, { x: 0, z: 0 }, birds, airborne, flat, null, feet, y, lane) <= MAX_GAPS);
});
