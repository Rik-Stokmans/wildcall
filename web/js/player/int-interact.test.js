// [INT round 9] Friend test 2: "at the porch pressing E entered the cabin instead of talking
// to Mara". With people first (pickInteractable), the remaining gap was a stale target:
// a turn from the door to Mara and E at once acted on the door, picked up to one scan
// (0.12 s, longer on a loaded machine) earlier. E now re-picks before it acts.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { pickInteractable } from './field.js';

test('E re-picks what is in front before it acts', () => {
  const src = readFileSync(new URL('./controller.js', import.meta.url), 'utf8');
  const h = src.slice(src.indexOf("bus.on('action:interact'"));
  const body = h.slice(0, h.indexOf('});'));
  assert.ok(/scanInteract\(0\)/.test(body), 'the handler scans again');
  assert.ok(body.indexOf('scanInteract(0)') < body.indexOf("net.send('interact'"), 'before it sends');
});

test('turned toward Mara on the porch, the fresh pick is Mara, not the door', () => {
  const list = [
    { id: 'cabin', kind: 'cabin', pos: { x: 0, y: 0, z: -1 } },
    { id: 'npc_mara', kind: 'npc', pos: { x: 1.2, y: 0, z: -4.6 } },
  ];
  const eye = { x: 2.66, y: 1.6, z: -3.09 };
  const yawTo = (p) => Math.atan2(p.x - eye.x, -(p.z - eye.z));
  const toMara = pickInteractable(list, eye, yawTo(list[1].pos), -0.2, 'cabin');
  assert.equal(toMara?.id, 'npc_mara');
});
