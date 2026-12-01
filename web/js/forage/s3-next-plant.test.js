// [S3] The next plant: the highlight reaches ~12 m, a picked plant shows it is spent,
// and the tracker line names the plant, how it looks, how far and which way.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { highlightTarget, HL_NEAR, spentLook, SPENT_TINT } from './logic.js';
import { areaLine, compassWord, questSearchArea } from '../ui/hud/search-area.js';

test('the pick highlight reaches about 12 m in front of the player', () => {
  assert.equal(HL_NEAR, 12);
  assert.equal(highlightTarget(0, 6, 0, 0, 0, 1), 1, 'six metres ahead: full');
  assert.ok(highlightTarget(0, 10.5, 0, 0, 0, 1) > 0.2, 'ten and a half metres ahead: visible');
  assert.equal(highlightTarget(0, 12.5, 0, 0, 0, 1), 0, 'beyond 12 m: none');
  assert.equal(highlightTarget(0, -8, 0, 0, 0, 1), 0, 'behind: none');
});

test('a spent plant is drawn duller and lower; a bearing one as it is', () => {
  const s = spentLook(true), b = spentLook(false);
  assert.ok(s.sy < 1 && s.tint === SPENT_TINT);
  assert.ok(SPENT_TINT.every((c) => c < 1));
  assert.equal(b.sy, 1);
  assert.equal(b.tint, null);
});

test('the plant line says what to look for, how far and which way', () => {
  const p = { quests: { tea_at_the_cabin: { status: 'active', area: { name: 'Water Mint: low, purple-flushed leaves by the cabin', x: 0, z: -80, radius: 6 } } } };
  const a = questSearchArea(p);
  assert.equal(areaLine(a, false, { x: 0, z: 0 }), 'Water Mint: low, purple-flushed leaves by the cabin, 80 m north');
  assert.equal(areaLine(a, false, { x: 0, z: -78 }), 'Water Mint: low, purple-flushed leaves by the cabin - right here: walk up to it and press E');
  assert.match(areaLine(a), /^Pick from /, 'without a position: the old line');
  assert.equal(compassWord(Math.PI / 2), 'east');
  assert.equal(compassWord(-Math.PI / 4), 'north-west');
});

test('the quest\'s marked patch is lifted from about 25 m; other plants are not', async () => {
  const { markTarget, inMarkedPatch, baseGlowColor, MARK_NEAR } = await import('./logic.js');
  assert.equal(markTarget(0, 15, 0, 0, 0, 1), 1, '15 m ahead: full');
  assert.ok(markTarget(0, 22, 0, 0, 0, 1) > 0.3, '22 m ahead: visible');
  assert.equal(markTarget(0, MARK_NEAR + 1, 0, 0, 0, 1), 0);
  assert.equal(markTarget(0, -15, 0, 0, 0, 1), 0, 'behind: none');
  const area = { x: 10, z: 10, radius: 6 };
  assert.ok(inMarkedPatch({ kind: 25, x: 12, z: 11 }, area, 25));
  assert.ok(!inMarkedPatch({ kind: 27, x: 12, z: 11 }, area, 25), 'another kind in the circle');
  assert.ok(!inMarkedPatch({ kind: 25, x: 30, z: 11 }, area, 25), 'outside the circle');
  const base = [0.3, 0.5, 0.2];
  assert.deepEqual(baseGlowColor(base, 0), base);
  const lit = baseGlowColor(base, 1);
  assert.ok(lit[0] > base[0] && lit[1] > base[1] && lit[2] > base[2]);
});
