import test from 'node:test';
import assert from 'node:assert/strict';
import { probeWanted, createProbe, PROBE_SECONDS, PROBE_SETTLE_SECONDS } from './quality-probe.js';

const params = (q = '') => new URLSearchParams(q);

test('the probe runs only on a first run without a chosen quality', () => {
  assert.equal(probeWanted({ savedSettings: {}, probeRecord: null, params: params() }), true);
  assert.equal(probeWanted({ savedSettings: { quality: 'medium' }, probeRecord: null, params: params() }), false);
  assert.equal(probeWanted({ savedSettings: {}, probeRecord: { fps: 60 }, params: params() }), false);
  assert.equal(probeWanted({ savedSettings: {}, probeRecord: null, params: params('play=1&nolock=1') }), false);
  assert.equal(probeWanted({ savedSettings: {}, probeRecord: null, params: params('noprobe=1') }), false);
});

function run(fps, playing = () => true) {
  const p = createProbe();
  const dt = 1 / fps;
  for (let t = 0; t < PROBE_SECONDS + PROBE_SETTLE_SECONDS + 1; t += dt) {
    const r = p.feed(dt, playing(t));
    if (r) return r;
  }
  return null;
}

test('below 40 fps the probe asks for low quality, otherwise not', () => {
  assert.deepEqual(run(30), { fps: 30, low: true });
  assert.equal(run(60).low, false);
  assert.equal(run(41).low, false);
});

test('frames outside play and stalls do not count', () => {
  const p = createProbe();
  assert.equal(p.feed(1 / 20, false), null);
  assert.equal(p.feed(5, true), null);
  assert.equal(run(30, () => false), null);
});
