import test from 'node:test';
import assert from 'node:assert/strict';
import { abilitySummary, BASE_STATS, changedStat } from './charstats.js';
import { STAT_INFO } from '../kit/format.js';

// A new naturalist: base stats, every other stat 0 (flags No, 0 %).
function fresh(over = {}) {
  const s = {};
  for (const k of Object.keys(STAT_INFO)) s[k] = BASE_STATS[k] ?? 0;
  return Object.assign(s, over);
}

test('a beginner sees the gear in hand and the pack, no "No" / 0 / 0% rows', () => {
  const sum = abilitySummary(fresh({ binoZoom: 8 }), STAT_INFO, { optics: 'field_binoculars' });
  const titles = sum.sections.map((s) => s.title);
  assert.deepEqual(titles, ['Binoculars']);
  const keys = sum.sections.flatMap((s) => s.rows.map((r) => r.key));
  assert.ok(keys.includes('binoZoom'));
  for (const r of sum.sections.flatMap((s) => s.rows)) {
    const info = STAT_INFO[r.key];
    if (info.unit === 'flag') assert.ok(r.value >= 1, r.key);
    if (info.unit === '%') assert.ok(r.value > 0, r.key);
  }
  assert.deepEqual(sum.pack, { w: 3, h: 3 });
  assert.ok(sum.shown <= 6, `${sum.shown} rows for a beginner`);
  assert.ok(sum.total > 40, 'the full table is still there');
});

test('a changed stat shows under Senses and fieldcraft; gear stats wait for their gear', () => {
  const sum = abilitySummary(fresh({ hearRange: 1.2, pitchInfo: 1, camZoom: 5 }), STAT_INFO, {});
  const sf = sum.sections.find((s) => s.title === 'Senses and fieldcraft');
  assert.ok(sf);
  assert.deepEqual(sf.rows.map((r) => r.key).sort(), ['hearRange', 'pitchInfo']);
  assert.ok(!sum.sections.some((s) => s.title === 'Camera'), 'no camera equipped');
  assert.equal(changedStat('moveSpeed', 1), false);
  assert.equal(changedStat('moveSpeed', 1.1), true);
});
