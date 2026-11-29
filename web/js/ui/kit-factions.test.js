import test from 'node:test';
import assert from 'node:assert/strict';
import { FACTIONS, FACTION_ORDER, factionName } from './kit.js';

test('one display name per faction (owner decision; mirrors core.FactionName)', () => {
  assert.deepEqual({ ...FACTIONS }, {
    naturalists: 'Field Naturalists', research: 'Research Society', rangers: 'Rangers', outfitters: "Finn's Outfitters",
  });
  assert.deepEqual([...FACTION_ORDER].sort(), Object.keys(FACTIONS).sort());
  assert.equal(factionName('research'), 'Research Society');
  assert.equal(factionName('toString'), 'toString');
  assert.equal(factionName(undefined), '');
  assert.ok(Object.isFrozen(FACTIONS));
});
