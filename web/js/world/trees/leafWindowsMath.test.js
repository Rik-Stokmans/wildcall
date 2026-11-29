import { test } from 'node:test';
import assert from 'node:assert/strict';
import { evidenceCone, opticRaised, pickNestWindows, MAX_NEST_WINDOWS } from './leafWindowsMath.js';

const DEG = Math.PI / 180;

test('[P2] the window cone is the engine evidence cone', () => {
  assert.ok(Math.abs(evidenceCone(70) - 12 * DEG) < 1e-9, 'naked eye: capped at 12 deg');
  assert.ok(Math.abs(evidenceCone(10) - (3 + 0.4 * 5) * DEG) < 1e-9, 'binoculars 10 deg FOV: 5 deg');
});

test('[P2] only a raised optic opens optic windows', () => {
  assert.equal(opticRaised({ raised: true, active: 'binoculars' }), true);
  assert.equal(opticRaised({ raised: true, active: 'camera' }), true);
  assert.equal(opticRaised({ raised: false, active: 'binoculars' }), false);
  assert.equal(opticRaised({ raised: true, active: 'recorder' }), false);
  assert.equal(opticRaised(null), false);
});

test('[P2] nests inside the cone and range get windows, nearest the axis first', () => {
  const cam = { x: 0, y: 0, z: 0, fx: 0, fy: 0, fz: -1, cone: 5 * DEG };
  const on = { x: 0, y: 0, z: -10, size: 0.12 };
  const slight = { x: 0.5, y: 0, z: -10, size: 0.12 }; // ~2.9 deg off
  const off = { x: 3, y: 0, z: -10, size: 0.12 }; // ~16.7 deg off
  const far = { x: 0, y: 0, z: -60, size: 0.12 };
  const picks = pickNestWindows([off, slight, far, on], cam);
  assert.deepEqual(picks.map((p) => p.nest), [on, slight]);
  const many = Array.from({ length: 9 }, (_, i) => ({ x: 0, y: 0, z: -5 - i, size: 0.1 }));
  assert.equal(pickNestWindows(many, cam).length, MAX_NEST_WINDOWS);
});
