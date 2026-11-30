// [R7] E means one thing at a time: forgiving prompts for people, tight ones for small
// things, a prompt that does not blink off, and the pack only when no prompt is near.
import test from 'node:test';
import assert from 'node:assert/strict';
import { pickInteractable, interactReach } from './field.js';
import { packOnInteract, PACK_AFTER_PROMPT_MS } from '../core/ui.js';

const eye = { x: 0, y: 1.65, z: 0 };
// yaw 0 looks along -z (HeadingDir); place things by distance d and angle a off the view.
const at = (d, a, y = 1) => ({ x: Math.sin(a) * d, y, z: -Math.cos(a) * d });

test('people are easier to address than small things', () => {
  const mara = { id: 'npc_mara', kind: 'npc', pos: at(4.8, 0), radius: 3.5 };
  const sign = { id: 'sign_1', kind: 'sign', pos: at(4.8, 0), radius: 3 };
  assert.equal(pickInteractable([mara], eye, 0, 0)?.id, 'npc_mara');
  assert.equal(pickInteractable([sign], eye, 0, 0), null);
  // Off to the side (60°) at 3 m: Mara still answers, a plant does not.
  const mara60 = { ...mara, pos: at(3, 1.05) };
  const plant60 = { id: 'fg@1', kind: 'forage', pos: at(3, 1.05), radius: 1.75 };
  assert.equal(pickInteractable([mara60], eye, 0, 0)?.id, 'npc_mara');
  assert.equal(pickInteractable([plant60], eye, 0, 0), null);
  assert.ok(interactReach({ kind: 'npc', radius: 3.5 }, 4).reach > interactReach({ kind: 'sign', radius: 3 }, 4).reach);
});

test('the prompted item keeps its prompt while the player drifts half a step', () => {
  const list = [{ id: 'npc_mara', kind: 'npc', pos: at(5.6, 0), radius: 3.5 }];
  assert.equal(pickInteractable(list, eye, 0, 0), null, 'too far to start a prompt');
  assert.equal(pickInteractable(list, eye, 0, 0, 'npc_mara')?.id, 'npc_mara', 'but kept once shown');
  // Half a step past her on the porch: she is now well off to the side.
  const past = [{ id: 'npc_mara', kind: 'npc', pos: at(2, 1.75), radius: 3.5 }];
  assert.equal(pickInteractable(past, eye, 0, 0), null);
  assert.equal(pickInteractable(past, eye, 0, 0, 'npc_mara')?.id, 'npc_mara');
  // Walking away for real ends it.
  const gone = [{ id: 'npc_mara', kind: 'npc', pos: at(7.5, 0), radius: 3.5 }];
  assert.equal(pickInteractable(gone, eye, 0, 0, 'npc_mara'), null);
  // A thing squarely in view wins over the one only kept.
  const two = [...list, { id: 'cabin', kind: 'cabin', pos: at(3, 0.05), radius: 4 }];
  assert.equal(pickInteractable(two, eye, 0, 0, 'npc_mara')?.id, 'cabin');
});

test('E opens the pack only when no prompt has shown for a moment', () => {
  const t = { id: 'npc_mara' };
  assert.equal(packOnInteract({ target: t, promptGoneAt: -Infinity, now: 1000 }), false);
  assert.equal(packOnInteract({ target: null, promptGoneAt: 1000, now: 1000 + PACK_AFTER_PROMPT_MS - 50 }), false);
  assert.equal(packOnInteract({ target: null, promptGoneAt: 1000, now: 1000 + PACK_AFTER_PROMPT_MS }), true);
  assert.equal(packOnInteract({ target: null, promptGoneAt: -Infinity, now: 0 }), true);
});
