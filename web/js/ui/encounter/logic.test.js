import test from 'node:test';
import assert from 'node:assert/strict';
import {
  EVIDENCE_KEYS, evidenceRows, evidenceCount, missingEvidence, revealKeys, orderCandidates, confidenceTone,
  guideSpecies, filterSpecies, filterOptions, compareRows, traitFit, sketchSpecies, resultView, nearestPlace,
  repTier, dialogView, LineCursor, OverlayQueue, habitatKey, habitatPhrase, mixHex, shadeHex, safeHex, NEUTRAL_LOOK,
} from './logic.js';

const sp = (id, name, traits, extra = {}) => ({
  id, name, family: 'F', regions: [0], habitats: [{ habitat: 'woodland', weight: 0.6 }, { habitat: 'shrub', weight: 0.4 }],
  calls: [{ pitch: 'high', pattern: 'trill' }], look: { ...NEUTRAL_LOOK, colors: { ...NEUTRAL_LOOK.colors } }, traits: { size: 'small', shape: 'songbird', primary: 'brown', secondary: 'buff', marking: 'pale eyebrow', bill: 'thin', flight: 'direct', ...traits }, ...extra,
});
const robin = sp('robin', 'Robin', { marking: 'orange-red breast', primary: 'brown', secondary: 'orange' });
const wren = sp('wren', 'Wren', { size: 'tiny', marking: 'cocked tail' }, { regions: [0, 1], calls: [{ pitch: 'high', pattern: 'chatter' }] });
const heron = sp('heron', 'Grey Heron', { size: 'huge', shape: 'heron', primary: 'grey', secondary: 'white' }, { regions: [1], habitats: [{ habitat: 'river', weight: 1 }], calls: [{ pitch: 'low', pattern: 'harsh' }] });
const catalog = [robin, wren, heron];

test('evidence rows follow core order and cover every key', () => {
  const rows = evidenceRows({});
  assert.equal(rows.length, EVIDENCE_KEYS.length);
  assert.deepEqual(rows.map((r) => r.key), EVIDENCE_KEYS);
  assert.ok(rows.every((r) => !r.known && r.text === 'not yet observed' && r.hint));
});

test('evidence wording and merging', () => {
  const rows = evidenceRows({ size: 'small', pitch: 'high', pattern: 'repeated', behavior: 'foraging', habitat: 'shrub', shape: 'thrush', bill: 'long curved' });
  const line = (k) => rows.find((r) => r.key === k)?.line;
  assert.equal(line('size'), 'Size: small');
  assert.equal(line('shape'), 'Shape: thrush-like');
  assert.equal(line('pitch'), 'Call: high, repeated');
  assert.equal(line('behavior'), 'Seen: foraging in dense shrubs');
  assert.equal(line('bill'), 'Bill: long curved');
  assert.equal(rows.find((r) => r.key === 'habitat'), undefined, 'habitat merged into behaviour');
  assert.equal(rows.find((r) => r.key === 'pattern'), undefined);
  assert.equal(rows.length, EVIDENCE_KEYS.length - 2);
});

test('single behaviour / habitat / call keys stay separate', () => {
  const rows = evidenceRows({ habitat: 'Dense shrubs', pitch: 'High' });
  assert.equal(rows.find((r) => r.key === 'habitat').line, 'Habitat: dense shrubs');
  assert.equal(rows.find((r) => r.key === 'pitch').line, 'Call pitch: high');
  assert.equal(rows.find((r) => r.key === 'pattern').known, false);
});

test('evidence counting helpers', () => {
  assert.equal(evidenceCount({ size: 'small', shape: '', bill: 'thin' }), 2);
  assert.equal(missingEvidence({ size: 'small' }).length, EVIDENCE_KEYS.length - 1);
  assert.deepEqual(revealKeys({ size: 'small', flight: 'direct', primary: 'red', habitat: 'x' }), ['size', 'primary']);
});

test('habitat resolution accepts keys and labels', () => {
  assert.equal(habitatKey('Woodland canopy'), 'woodland');
  assert.equal(habitatKey('shrub'), 'shrub');
  assert.equal(habitatKey('nonsense'), '');
  assert.equal(habitatPhrase('nonsense'), 'in nonsense');
});

test('candidate ordering: by confidence, ties by name, ruled-out last', () => {
  const byId = { a: { name: 'Alpha' }, b: { name: 'Bravo' }, c: { name: 'Charlie' }, d: { name: 'Delta' } };
  const rows = orderCandidates([{ species: 'b', confidence: 30 }, { species: 'a', confidence: 30 }, { species: 'c', confidence: 40 }, { species: 'd', confidence: 5 }], ['d', 'zzz'], byId);
  assert.deepEqual(rows.map((r) => r.species), ['c', 'a', 'b', 'd', 'zzz']);
  assert.deepEqual(rows.map((r) => r.ruledOut), [false, false, false, true, true]);
  assert.equal(rows[3].confidence, 0);
  assert.equal(rows[4].name, 'zzz');
  assert.deepEqual(orderCandidates(null, null, null), []);
});

test('confidence tone', () => {
  assert.equal(confidenceTone(75), 'high');
  assert.equal(confidenceTone(40), 'mid');
  assert.equal(confidenceTone(10), 'low');
});

test('guide lists species of unlocked regions, sorted', () => {
  assert.deepEqual(guideSpecies(catalog, [0]).map((s) => s.id), ['robin', 'wren']);
  assert.deepEqual(guideSpecies(catalog, [1]).map((s) => s.id), ['heron', 'wren']);
  assert.equal(guideSpecies(catalog, []).length, 3);
});

test('field-guide filters', () => {
  assert.deepEqual(filterSpecies(catalog, { size: 'tiny' }).map((s) => s.id), ['wren']);
  assert.deepEqual(filterSpecies(catalog, { shape: 'heron' }).map((s) => s.id), ['heron']);
  assert.deepEqual(filterSpecies(catalog, { colour: 'orange' }).map((s) => s.id), ['robin']);
  assert.deepEqual(filterSpecies(catalog, { colour: 'white' }).map((s) => s.id), ['heron']);
  assert.deepEqual(filterSpecies(catalog, { habitat: 'river' }).map((s) => s.id), ['heron']);
  assert.deepEqual(filterSpecies(catalog, { pattern: 'chatter' }).map((s) => s.id), ['wren']);
  assert.deepEqual(filterSpecies(catalog, { query: 'GREY' }).map((s) => s.id), ['heron']);
  assert.equal(filterSpecies(catalog, { size: 'any', shape: '' }).length, 3);
  assert.equal(filterSpecies(catalog, { size: 'tiny', shape: 'heron' }).length, 0);
});

test('fit-to-evidence filter drops contradicted species', () => {
  const ev = { size: 'small', pitch: 'high' };
  assert.deepEqual(filterSpecies(catalog, {}, { fitOnly: true, evidence: ev }).map((s) => s.id), ['robin']);
  assert.deepEqual(traitFit(wren, ev).mismatches, ['size']);
  assert.equal(traitFit(robin, { habitat: 'Dense shrubs' }).match, 1);
  assert.equal(traitFit(heron, { habitat: 'woodland' }).mismatch, 1);
});

test('filter options are distinct and size-ordered', () => {
  const o = filterOptions(catalog);
  assert.deepEqual(o.size, ['tiny', 'small', 'huge']);
  assert.ok(o.colour.includes('orange') && o.colour.includes('white'));
  assert.deepEqual(o.habitat, ['river', 'shrub', 'woodland']);
});

test('compare rows flag shared and differing traits', () => {
  const rows = compareRows(robin, wren);
  assert.equal(rows.find((r) => r.label === 'Size').same, false);
  assert.equal(rows.find((r) => r.label === 'Family').same, true);
  assert.equal(compareRows(null, wren).length, 0);
});

test('sketch species is composed from evidence only', () => {
  const none = sketchSpecies({}, catalog, []);
  assert.deepEqual(none.look.colors, NEUTRAL_LOOK.colors);
  const s = sketchSpecies({ shape: 'heron', primary: 'red', size: 'tiny' }, catalog, []);
  assert.equal(s.look.colors.back, '#B9473C');
  assert.equal(s.look.length, 0.11);
  assert.equal(s.name, 'Unknown bird');
  assert.notEqual(s.id, 'heron');
  // the catalogue entry is never mutated
  assert.equal(heron.look.colors.back, NEUTRAL_LOOK.colors.back);
});

test('result views', () => {
  const byId = { robin: { name: 'Robin' }, wren: { name: 'Wren' } };
  const c = resultView({ outcome: 'certain', species: 'robin', xp: 100, first: true, feedback: '' }, { speciesById: byId });
  assert.equal(c.tone, 'joy'); assert.equal(c.lead, 'Robin'); assert.equal(c.xp, 100); assert.ok(c.added);
  assert.ok(c.lines.some((l) => /first/i.test(l)));
  const p = resultView({ outcome: 'probable', species: 'robin', confidence: 55 }, { speciesById: byId });
  assert.equal(p.title, 'Probable identification'); assert.match(p.lead, /55%/); assert.ok(p.lines.join(' ').includes('confirm'));
  const w = resultView({ outcome: 'wrong', guess: 'wren', feedback: 'The tail is too short.' }, { speciesById: byId });
  assert.equal(w.xp, 0); assert.equal(w.lead, 'The tail is too short.'); assert.ok(w.lines[0].includes('Wren'));
  const i = resultView({ outcome: 'insufficient' }, { evidence: { size: 'small' } });
  assert.ok(i.lines.length > 0 && i.lines[0].startsWith('Shape'));
  assert.equal(resultView({ outcome: '???' }).kind, 'unknown');
});

test('nearest place within range', () => {
  const locs = { a: { name: 'Creekside', pos: { x: 10, z: 10 } }, b: { name: 'Far', pos: { x: 500, z: 0 } } };
  assert.equal(nearestPlace({ x: 0, z: 0 }, locs), 'Creekside');
  assert.equal(nearestPlace({ x: 300, z: 300 }, locs), '');
  assert.equal(nearestPlace(null, locs), '');
});

test('reputation tiers', () => {
  assert.equal(repTier(0).name, 'Stranger');
  assert.equal(repTier(60).name, 'Trusted');
  assert.equal(repTier(1000).progress, 1);
  const t = repTier(30);
  assert.equal(t.next, 'Trusted'); assert.ok(t.progress > 0 && t.progress < 1);
});

test('dialog view and line cursor', () => {
  assert.ok(dialogView({ lines: [], choices: [] }).empty);
  assert.ok(dialogView({}).empty);
  const v = dialogView({ lines: ['a', ' ', 'b'], choices: [{ id: 'x', text: 'Bye', kind: 'bye' }] });
  assert.equal(v.lines.length, 2); assert.ok(v.hasBye && v.canEscape && !v.empty);
  assert.equal(dialogView({ lines: ['a'], choices: [{ id: 'n', text: 'Go', kind: 'next' }] }).canEscape, false);
  const c = new LineCursor(v.lines);
  assert.equal(c.current, 'a'); assert.ok(!c.atEnd); assert.ok(c.advance()); assert.equal(c.current, 'b'); assert.ok(c.atEnd); assert.ok(!c.advance());
  assert.ok(new LineCursor([]).atEnd);
});

test('overlay queue shows one at a time in order', () => {
  const q = new OverlayQueue();
  assert.deepEqual(q.push('rewards', 1), { name: 'rewards', data: 1 });
  assert.equal(q.push('rankup', 2), null);
  assert.equal(q.push('rewards', 3), null);
  assert.equal(q.length, 3);
  assert.equal(q.finish('region'), null, 'unrelated close ignored');
  assert.deepEqual(q.finish('rewards'), { name: 'rankup', data: 2 });
  assert.deepEqual(q.finish('rankup'), { name: 'rewards', data: 3 });
  assert.equal(q.finish('rewards'), null);
  assert.equal(q.length, 0);
  assert.deepEqual(q.push('region', 4), { name: 'region', data: 4 });
  q.clear(); assert.equal(q.length, 0);
});

test('colour helpers', () => {
  assert.equal(mixHex('#000000', '#ffffff', 0.5), '#808080');
  assert.equal(shadeHex('#ffffff', -0.5), '#808080');
  assert.equal(safeHex('nope', '#123456'), '#123456');
});

import { earTarget, hasCertainEvidence, confidenceNote } from './logic.js';

test('[P2] T with nothing in view names the followed voice by ear', () => {
  const ms = [{ id: 'm1', evidence: { pitch: 'high', pattern: 'trill' } }, { id: 'm2', evidence: { habitat: 'woodland' } }];
  assert.deepEqual(earTarget({ id: 7, mystery: 'm1' }, ms).mystery, 'm1');
  const thin = earTarget({ id: 8, mystery: 'm2' }, ms);
  assert.equal(thin.mystery, '');
  assert.match(thin.text, /Hold F to note its voice, then press T/);
  assert.equal(earTarget(null, ms).title, 'Nothing in view');
  assert.match(earTarget({ id: 9, familiar: true }, ms).text, /Hold F/);
});

test('[P2] the wrong-guess result only says "try another" while the next guess is free', () => {
  const free = resultView({ outcome: 'wrong', guess: 'robin', feedback: 'x', notes: [] }, { speciesById: { robin: { name: 'Robin' } } });
  assert.match(free.lines[0], /try another/);
  const locked = resultView({ outcome: 'wrong', guess: 'robin', feedback: 'x', notes: ['Before the next guess, note one new detail: hold F to hear it, then try again.'] },
    { speciesById: { robin: { name: 'Robin' } } });
  assert.doesNotMatch(locked.lines.join(' '), /try another/);
  assert.match(locked.lines.join(' '), /hold F/);
});

test('[P2] certain needs a colour or a mark (mirrors field.CertainEvidence)', () => {
  assert.equal(hasCertainEvidence({ size: 'small', shape: 'finch' }), false);
  assert.equal(hasCertainEvidence({ marking: 'white wing bars' }), true);
  assert.match(confidenceNote(90, 3, { size: 'small', shape: 'finch', habitat: 'woodland' }), /stays probable/);
  assert.match(confidenceNote(90, 3, { size: 'small', primary: 'pink' }), /clearly/);
});

/* [R2] What T identifies, and what a guess is worth. */
import { tTarget, tHint, subjectLine } from './logic.js';

test('tTarget: optic bird first, then the followed voice, never another voice', () => {
  const ms = [{ id: 'mK', evidence: { pitch: 'medium', pattern: 'melodic' } }, { id: 'mD', evidence: { pitch: 'very high', pattern: 'trill' } }];
  const follow = { id: 4, mystery: 'mD' };
  const sightK = { bird: 9, mystery: 'mK', evidence: { size: 'small', shape: 'warbler' } };
  // Watching K through binoculars: T names K.
  assert.equal(tTarget({ sighting: sightK, optic: true, follow, mysteries: ms }).mystery, 'mK');
  // Naked eye on K while following D: T names the followed voice D, not K.
  const v = tTarget({ sighting: sightK, optic: false, follow, mysteries: ms });
  assert.equal(v.kind, 'voice');
  assert.equal(v.mystery, 'mD');
  // A bird watched through the optic a moment ago still counts while the optic is up.
  assert.equal(tTarget({ sighting: null, optic: true, recent: { sighting: sightK, age: 5 }, follow, mysteries: ms }).mystery, 'mK');
  assert.equal(tTarget({ sighting: null, optic: true, recent: { sighting: sightK, age: 30 }, follow, mysteries: ms }).mystery, 'mD');
  // Nothing at all: one calm line.
  const none = tTarget({ mysteries: ms });
  assert.equal(none.kind, 'none');
  assert.equal(none.ready, false);
  assert.ok(none.text.length > 0 && none.text.length < 120);
  // A followed voice with too little noted is not ready, and says how to get there.
  const thin = tTarget({ follow: { id: 5, mystery: 'mX' }, mysteries: [{ id: 'mX', evidence: { pitch: 'high' } }] });
  assert.equal(thin.ready, false);
  assert.match(thin.text, /Hold F/);
  // A known bird in the binoculars says so.
  assert.equal(tTarget({ sighting: { bird: 3, known: 'wren' }, optic: true }).kind, 'known');
});

test('tHint names the subject before T is pressed', () => {
  const ms = [{ id: 'mD', evidence: { pitch: 'very high', pattern: 'trill' } }];
  const t = tTarget({ follow: { id: 4, mystery: 'mD' }, mysteries: ms });
  assert.equal(tHint(t, 'voice'), 'identify this voice');
  assert.equal(tHint(t, 'bird'), '');
  const b = tTarget({ sighting: { bird: 1, mystery: 'mD', evidence: {} }, optic: true, mysteries: ms });
  assert.equal(tHint(b, 'bird'), 'identify this bird');
});

test('subjectLine: the identification header in the player\'s terms', () => {
  const m = { label: 'The very high trill in the shrubs', evidence: { pitch: 'very high', pattern: 'trill', habitat: 'shrub' } };
  const voice = subjectLine({ kind: 'voice', clue: { layer: 'Low, knee to head height' } }, m);
  assert.match(voice, /^The voice you are following · low, in /);
  assert.match(voice, /a very high trill$/);
  assert.doesNotMatch(voice, /Unknown bird/);
  assert.equal(subjectLine({ kind: 'bird', optic: true, tool: 'binoculars' }, m), 'The bird in your binoculars');
  assert.equal(subjectLine({ kind: 'bird', optic: true, tool: 'camera' }, m), 'The bird in your viewfinder');
  assert.equal(subjectLine(null, m), m.label);
  // A scolding line is not where the bird is.
  assert.doesNotMatch(subjectLine({ kind: 'voice', clue: { layer: 'Scolding: you are close to a nest' } }, m), /Scolding/);
});

test('resultView: thin offers the pencil, pencilled is not a species, probable says it once', () => {
  const byId = { blackcap: { id: 'blackcap', name: 'Blackcap' }, robin: { id: 'robin', name: 'Robin' } };
  const thin = resultView({ outcome: 'thin', guess: 'blackcap', feedback: 'Listen longer (hold F).' }, { speciesById: byId });
  assert.equal(thin.kind, 'thin');
  assert.equal(thin.added, false);
  assert.equal(thin.pencil, 'blackcap');
  assert.equal(thin.lead, 'Listen longer (hold F).');
  const p = resultView({ outcome: 'pencilled', guess: 'blackcap', xp: 5 }, { speciesById: byId });
  assert.equal(p.kind, 'pencilled');
  assert.equal(p.added, false);
  assert.match(p.lead, /Heard, unconfirmed: Blackcap\?/);
  assert.match(p.lines.join(' '), /does not count as a species/);
  const pr = resultView({ outcome: 'probable', species: 'robin', confidence: 62, notes: ['Logged as a probable identification. It will be confirmed later.'] }, { speciesById: byId });
  assert.equal(pr.lines.filter((l) => /probable/i.test(l)).length, 1, 'probable is said once');
});
