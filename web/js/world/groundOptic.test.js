// [R3] A clean view through a raised optic: the lens cone and the optic's sight lines
// (groundField.js lensParams / lensCap / opticGaps; the shader in groundCover.js mirrors them).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { lensParams, lensCap, opticGaps, LENS, OPTIC_GAPS, OPTIC_BIRD_H, sightCap } from './groundField.js';

const flat = () => 0;
const airborne = (a) => a === 3;

test('[R3] lens cone: grass a few metres in front of a raised optic stays under the view', () => {
  const lens = lensParams({}, { x: 0, y: 0, z: -1 }, 17.5, 16 / 9, 15); // 4x, level, focused at 15 m
  assert.ok(lens.on);
  assert.ok(lens.reach >= LENS.min && lens.reach <= LENS.max);
  const cam = { x: 0, y: 1.0, z: 0 }; // crouched
  // A 1.2 m blade 2 m in front, on the axis: capped below the eye.
  const cap = lensCap(lens, cam, 0, -2, 0);
  assert.ok(cap < 1.0, `capped: ${cap}`);
  // Beside the cone, behind the player, or beyond the reach: untouched.
  assert.equal(lensCap(lens, cam, 6, -2, 0), Infinity);
  assert.equal(lensCap(lens, cam, 0, 2, 0), Infinity);
  assert.equal(lensCap(lens, cam, 0, -(lens.reach + 0.5), 0), Infinity);
  // Looking up into a crown, the cone allows the grass its height.
  const up = lensParams({}, { x: 0, y: 0.5, z: -0.866 }, 17.5, 16 / 9, 15);
  assert.ok(lensCap(up, cam, 0, -2, 0) > 1.2);
  // No optic direction (straight down): off.
  assert.equal(lensParams({}, { x: 0, y: -1, z: 0 }, 17.5, 1.7, 5).on, false);
});

test('[R3] optic sight lines: where the lens points, then birds low in the field, nearest the axis first', () => {
  const out = new Float32Array(OPTIC_GAPS * 4), y = new Float32Array(OPTIC_GAPS);
  const cam = { x: 0, y: 1.0, z: 0 }, fwd = { x: 0, y: -0.05, z: -0.9987 };
  const birds = [
    { pos: { x: 0.5, y: 0.4, z: -15 }, act: 0 }, // in a bush at knee height: a line
    { pos: { x: 0, y: 6, z: -12 }, act: 0 }, // high in a crown: grass does not matter
    { pos: { x: 30, y: 0, z: -10 }, act: 0 }, // outside the field
    { pos: { x: 0, y: 0.5, z: -14 }, act: 3 }, // flying
    { pos: { x: -0.2, y: 0.0, z: -20 }, act: 1 }, // on the ground: a line
  ];
  const n = opticGaps(out, y, cam, fwd, Math.cos(0.2), birds, airborne, flat, 15);
  assert.equal(n, 3, 'focus point + two low birds in the field');
  assert.ok(Math.abs(out[2] - 0.4) < 1e-6 && out[3] === 1, 'the focus line shrinks nothing around itself');
  const xs = [out[4], out[8]].sort((a, b) => a - b);
  assert.deepEqual(xs.map((v) => Math.round(v * 10) / 10), [-0.2, 0.5]);
  // The shader's sight cone then keeps the grass between the eye and a bird under the line.
  const cap = sightCap(cam, 0.25, -7.5, 0, 0.5, -15, y[1] > 0.3 ? y[1] : y[2]);
  assert.ok(cap < 1.0, `grass halfway capped: ${cap}`);
  assert.ok(OPTIC_BIRD_H >= 2, 'knee to head height and a little more');
});

test('[R3] optic sight lines: never more than OPTIC_GAPS, the nearest the axis kept', () => {
  const out = new Float32Array(OPTIC_GAPS * 4), y = new Float32Array(OPTIC_GAPS);
  const birds = Array.from({ length: 20 }, (_, i) => ({ pos: { x: (i - 10) * 0.3, y: 0.2, z: -20 }, act: 0 }));
  const n = opticGaps(out, y, { x: 0, y: 1.6, z: 0 }, { x: 0, y: 0, z: -1 }, Math.cos(0.3), birds, airborne, flat, 0);
  assert.equal(n, OPTIC_GAPS);
  for (let i = 0; i < n; i++) assert.ok(Math.abs(out[i * 4]) <= 0.61, `slot ${i} at x ${out[i * 4]}`);
});
