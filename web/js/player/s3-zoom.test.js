// [S3] The starter camera zooms 1-3x; the wheel reaches the end; the readout shows the range.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { zoomRange, wheelZoom, zoomReadout } from './optics.js';

test('the wheel reaches the starter camera\'s full zoom in a few notches', () => {
  const stats = { camZoom: 3 };
  assert.deepEqual(zoomRange('camera', stats), [1, 3]);
  let z = 1, n = 0;
  while (z < 3 && n < 20) { z = wheelZoom('camera', z, -100, stats); n++; }
  assert.equal(z, 3);
  assert.ok(n <= 4, `took ${n} notches`);
  assert.equal(wheelZoom('camera', 3, -100, stats), 3, 'stops at the end');
});

test('the camera zoom readout shows the range', () => {
  assert.equal(zoomReadout(3, 3), '3.0× of 3×');
  assert.equal(zoomReadout(1.4, 3.5), '1.4× of 3.5×');
  assert.equal(zoomReadout(2, 0), '2.0×');
});
