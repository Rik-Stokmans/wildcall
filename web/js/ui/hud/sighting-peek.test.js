// [R3] The "right there but hidden" line on the sighting card.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { peekLine } from './sighting.js';

test('[R3] peek line: own card when the engine shows none, on the card of the same bird, never over another', () => {
  const pk = { id: 5, text: 'Something is moving behind those leaves – wait, or step to the side' };
  assert.deepEqual(peekLine(pk, 0), { text: pk.text, own: true });
  assert.deepEqual(peekLine(pk, 5), { text: pk.text, own: false });
  assert.equal(peekLine(pk, 6), null);
  assert.equal(peekLine(null, 0), null);
  assert.equal(peekLine({ id: 5, text: '' }, 0), null);
});
