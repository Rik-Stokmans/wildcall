// Phase 3 (P6): the toast contract, decision (d) in docs/contract.md.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ToastStack, toastGroup, cardLines, repSuffix, repAmount, MAX_TOASTS, REP_WAIT } from './toasts.js';

const titles = (s) => s.visible.map((i) => i.title);

test('at most two cards are visible at once', () => {
  assert.equal(MAX_TOASTS, 2);
  const s = new ToastStack();
  for (const t of ['Discovered', 'Herbarium', 'Recipe learned', 'Picked']) s.push({ kind: 'journal', title: t, text: t + ' text' }, 0);
  assert.equal(s.visible.length, 2);
  assert.equal(s.queue.length, 2);
});

test("The Dawn Count's six ticks are one card that updates", () => {
  const s = new ToastStack();
  let first = null;
  for (let k = 1; k <= 6; k++) {
    const r = s.push({ kind: 'quest', title: 'The Dawn Count', text: `Hear six different voices at dawn (${k}/6)` }, k * 0.8);
    first ||= r.item;
    assert.equal(r.item, first);
  }
  assert.equal(s.items.length, 1);
  assert.deepEqual(cardLines(first), ['Hear six different voices at dawn (6/6)']);
});

test('finishing the tutorial recording: one quest card, reputation as a suffix', () => {
  const s = new ToastStack();
  // The engine's order: reputation first, then the quest ticks, then the level.
  s.push({ kind: 'rep', title: 'Field Naturalists', text: '+2 reputation: a species documented', group: 'rep:naturalists' }, 0);
  s.push({ kind: 'quest', title: 'The Unseen Singer', text: 'Record its song - done' }, 0.01);
  s.push({ kind: 'quest', title: 'The Unseen Singer', text: 'Identify the bird - done' }, 0.02);
  s.push({ kind: 'level', title: 'Level 2', text: 'A skill point to spend (K).' }, 0.03);
  s.tick(1);
  assert.ok(s.visible.length <= 2);
  assert.equal(s.items.length, 2, 'quest card + level card');
  const quest = s.items.find((i) => i.kind === 'quest');
  assert.deepEqual(cardLines(quest), ['Record its song - done', 'Identify the bird - done']);
  assert.equal(repSuffix(quest.reps), '+2 Field Naturalists');
  assert.ok(!s.items.some((i) => i.kind === 'rep'), 'no reputation card of its own');
});

test('reputation within 1.5 s of a toast attaches to it; sums per faction', () => {
  const s = new ToastStack();
  s.push({ kind: 'location', title: 'Discovered', text: 'Creekside', xp: 25 }, 0);
  s.push({ kind: 'rep', title: 'Rangers', text: '+1 reputation: a place on the rangers’ map' }, 0.5);
  s.push({ kind: 'rep', title: 'Rangers', text: '+1 reputation: x' }, 0.6);
  assert.equal(s.items.length, 1);
  assert.equal(repSuffix(s.items[0].reps), '+2 Rangers');
});

test('a lone reputation gain still says so after a short wait', () => {
  const s = new ToastStack();
  s.push({ kind: 'rep', title: 'Rangers', text: '+1 reputation: x' }, 0);
  assert.equal(s.items.length, 0);
  s.tick(REP_WAIT + 0.01);
  assert.deepEqual(titles(s), ['Rangers']);
  assert.equal(repAmount('+3 reputation'), 3);
});

test('purchases merge with a count, different items do not', () => {
  const s = new ToastStack();
  for (let i = 0; i < 4; i++) s.push({ kind: 'item', title: 'Bought', text: 'Film Roll' }, i * 0.5);
  s.push({ kind: 'item', title: 'Bought', text: 'Seed Mix' }, 2.1);
  const film = s.items.find((i) => cardLines(i)[0]?.startsWith('Film'));
  assert.deepEqual(cardLines(film), ['Film Roll ×4']);
  assert.equal(s.items.length, 2);
  assert.equal(toastGroup({ kind: 'item', title: 'Bought', text: 'Film Roll' }), toastGroup({ kind: 'item', title: 'Bought', text: 'Film Roll' }));
  assert.equal(toastGroup({ kind: 'x', group: 'buy' }), 'buy');
});

test('level-ups collapse into "Level 7 (+4)"', () => {
  const s = new ToastStack();
  for (let l = 4; l <= 7; l++) s.push({ kind: 'level', title: `Level ${l}`, text: 'A skill point to spend (K).' }, l * 0.1);
  assert.equal(s.items.length, 1);
  assert.equal(s.items[0].title, 'Level 7 (+4)');
  assert.deepEqual(cardLines(s.items[0]), ['4 skill points to spend (K).']);
});

test('an identical warning is never repeated while one is showing', () => {
  const s = new ToastStack();
  for (let i = 0; i < 4; i++) s.push({ kind: 'warn', title: '', text: 'Your pack is full.' }, i * 0.3);
  assert.equal(s.items.length, 1);
  assert.deepEqual(cardLines(s.items[0]), ['Your pack is full.']);
});

test('held while a screen is open, released when it closes; warnings pass', () => {
  const s = new ToastStack();
  s.push({ kind: 'location', title: 'Discovered', text: 'Woodland Entrance' }, 0);
  assert.equal(s.visible.length, 1);
  // Talking to Finn: the dialogue opens and the cards step back, unread.
  const h = s.setHeld(true, 0.2);
  assert.equal(h.gone.length, 1);
  assert.equal(s.visible.length, 0);
  s.push({ kind: 'location', title: 'Discovered', text: "Finn's Field Supply" }, 0.3);
  s.push({ kind: 'rep', title: 'Rangers', text: '+1 reputation: x' }, 0.3);
  assert.equal(s.visible.length, 0, 'nothing over the dialogue');
  const w = s.push({ kind: 'warn', title: '', text: 'Not enough Field Credits.' }, 1);
  assert.equal(w.shown.length, 1, 'a refusal on the open screen still shows');
  s.tick(30); // the warning expires while the dialogue is still open
  assert.equal(s.visible.length, 0);
  const r = s.setHeld(false, 31);
  assert.equal(r.shown.length, 2, 'released after closing');
  assert.equal(s.visible.length, 2);
  assert.equal(s.items.length, 2);
  const finn = s.items.find((i) => cardLines(i)[0] === "Finn's Field Supply");
  assert.equal(repSuffix(finn.reps), '+1 Rangers');
});

test('one card while an optic is raised; the other waits, unread', () => {
  const s = new ToastStack();
  s.push({ kind: 'info', title: 'a', text: 'one' }, 0);
  s.push({ kind: 'info', title: 'b', text: 'two' }, 0);
  const r = s.setMax(1, 1);
  assert.equal(s.visible.length, 1);
  assert.equal(r.gone.length, 1);
  assert.equal(s.queue.length, 1);
  const back = s.setMax(MAX_TOASTS, 2);
  assert.equal(back.shown.length, 1);
  assert.equal(s.visible.length, 2);
});
