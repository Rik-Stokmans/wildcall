// node --test tools/voice/npc.test.mjs — the people's voices mode (npc.mjs), pure parts.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import { loadCast, styleOf, judgeClip, parseNpcArgs, keyOf } from './npc.mjs';
import { requestBody, STYLE } from './generate.mjs';

const HERE = path.dirname(fileURLToPath(import.meta.url));

test('the cast gives every person a distinct voice, never the narrator\'s', () => {
  const cast = loadCast(path.join(HERE, 'cast.json'));
  const ids = Object.keys(cast);
  for (const id of ['mara', 'finn', 'alder', 'june']) assert.ok(cast[id], id);
  const voices = ids.map((id) => cast[id].voice);
  assert.equal(new Set(voices).size, voices.length);
  assert.ok(!voices.includes('Algenib'));
  for (const id of ids) {
    assert.ok(cast[id].instructions.length > 200, id);
    assert.match(cast[id].instructions, /original/i);
    assert.equal(cast[id].samples.length, 3, id);
    assert.ok(!cast[id].alternatives.includes(cast[id].voice));
  }
});

test('a person\'s style fingerprint changes with voice or direction only', () => {
  const s = { model: 'm', voice: 'Kore', speed: 1, instructions: 'x' };
  assert.equal(styleOf(s), styleOf({ ...s }));
  assert.notEqual(styleOf(s), styleOf({ ...s, voice: 'Gacrux' }));
  assert.notEqual(styleOf(s), styleOf({ ...s, instructions: 'y' }));
});

test('per-person instructions replace the narrator direction', () => {
  const b = requestBody('Hi.', { model: 'google/gemini-3.8-flash-tts', voice: 'Kore', instructions: 'June' });
  assert.equal(b.instructions, 'June');
  assert.equal(b.speed, undefined);
  assert.equal(requestBody('Hi.', { model: 'google/gemini-3.8-flash-tts', voice: 'Algenib' }).instructions, STYLE);
  assert.equal(requestBody('Hi.', { model: 'google/gemini-3.8-flash-tts', voice: 'Kore', speed: 0.9 }).speed, 0.9);
});

test('clip judgement: words per second, minimum length, silence', () => {
  assert.deepEqual(judgeClip('one two three four', 2, -20), []);
  assert.match(judgeClip('one two three four five six seven eight nine ten', 1.5, -20).join(), /fast/);
  assert.match(judgeClip('one two', 3, -20).join(), /slow/);
  assert.match(judgeClip('Hi', 0.3, -20).join(), /too short/);
  assert.match(judgeClip('one two three', 1.5, -60).join(), /silent/);
});

test('arguments and keys', () => {
  const o = parseNpcArgs(['--speaker', 'mara,june', '--only', 'mara:abc', '--limit', '3', '--dry-run']);
  assert.ok(o.speakers.has('june') && o.only.has('mara:abc') && o.limit === 3 && o.dryRun);
  assert.match(o.out, /web[\\/]voice[\\/]npc$/);
  assert.throws(() => parseNpcArgs(['--nope']));
  assert.equal(keyOf({ speaker: 'finn', id: '0123' }), 'finn:0123');
});
