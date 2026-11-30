import { test } from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { lineIdSync, lineKey, lookupLine, validManifest, typingStep, Lru, createSpeaker, FADE_S, MAX_CLIPS } from './logic.js';
import { lineId } from '../narrator/pack.js';

const flush = async (n = 8) => { for (let i = 0; i < n; i++) await new Promise((r) => setTimeout(r, 0)); };
const nodeId = (t) => createHash('sha256').update(t, 'utf8').digest('hex').slice(0, 16);

test('line ids match the Go side (narrator.LineID) on known strings', async () => {
  // Printed by internal/narrator LineID.
  const GO = {
    "Morning. The kettle's on if you want it.": '254326ef9fcdc6ba',
    'Ünïcödé, naïve café — “quotes”.': 'fb832c2773f9325a',
    '': 'e3b0c44298fc1c14',
  };
  for (const [t, id] of Object.entries(GO)) {
    assert.equal(lineIdSync(t), id);
    assert.equal(await lineId(t), id); // the narrator's async hashing agrees
  }
  for (const t of ['x'.repeat(300), 'Finn: two coins, mind.']) assert.equal(lineIdSync(t), nodeId(t));
  assert.equal(lineKey('mara', 'Hello.'), `mara:${nodeId('Hello.')}`);
});

const MARA1 = 'You found the wren? Good. Sit, tell me everything.';
const MARA2 = 'It sings louder than it has any right to.';
const MARA3 = 'Come back when the marsh wakes up.';
const FINN1 = 'Two coins, and the notebook is yours.';

function manifest() {
  const m = { speakers: { mara: { voice: 'Aoede', model: 'm' }, finn: { voice: 'Puck', model: 'm' } }, lines: {} };
  for (const [s, t, d] of [['mara', MARA1, 3.2], ['mara', MARA2, 2.4], ['mara', MARA3, 2], ['finn', FINN1, 2.8]]) {
    m.lines[`${s}:${nodeId(t)}`] = { file: `${s}/${nodeId(t)}.ogg`, dur: d };
  }
  return m;
}

test('lookup: by speaker + exact text; other speakers, other text and unsafe files miss', () => {
  const m = manifest();
  const e = lookupLine(m, 'mara', MARA1);
  assert.deepEqual(e, { key: `mara:${nodeId(MARA1)}`, id: nodeId(MARA1), file: `mara/${nodeId(MARA1)}.ogg`, dur: 3.2 });
  assert.equal(lookupLine(m, 'finn', MARA1), null, 'Mara\'s line in Finn\'s voice does not exist');
  assert.equal(lookupLine(m, 'mara', MARA1 + ' '), null, 'exact text only');
  assert.equal(lookupLine(m, 'mara', ''), null);
  assert.equal(lookupLine(m, '', MARA1), null);
  assert.equal(lookupLine(m, '../x', MARA1), null);
  assert.equal(lookupLine(null, 'mara', MARA1), null);
  assert.equal(lookupLine({ lines: {} }, 'mara', MARA1), null);
  for (const bad of ['../etc/passwd', '/abs.ogg', 'http://x/y.ogg', 'a\\b.ogg', '']) {
    const mm = { lines: { [`mara:${nodeId(MARA1)}`]: { file: bad, dur: 1 } } };
    assert.equal(lookupLine(mm, 'mara', MARA1), null, bad);
  }
  assert.equal(validManifest(m), true);
  assert.equal(validManifest({ speakers: {} }), false);
});

test('pacing: the text is complete a little before the clip ends', () => {
  for (const [chars, dur] of [[50, 3.2], [120, 7], [20, 1.2], [200, 12]]) {
    const step = typingStep(chars, dur, 16);
    const typedS = (chars / step) * 0.016;
    assert.ok(typedS < dur, `${chars} chars in ${dur}s: typed in ${typedS.toFixed(2)}s`);
    assert.ok(typedS > dur - 1.0 || step === 6, `not far ahead of the voice (${typedS.toFixed(2)}s of ${dur}s)`);
  }
  assert.equal(typingStep(40, 0, 16), null);
  assert.equal(typingStep(0, 2, 16), null);
  assert.ok(typingStep(400, 0.5, 16) <= 6, 'bounded');
});

test('lru: bounded, least recently used goes first', () => {
  const c = new Lru(3);
  c.set('a', 1); c.set('b', 2); c.set('c', 3);
  c.get('a');
  c.set('d', 4);
  assert.deepEqual(c.keys(), ['c', 'a', 'd']);
  assert.equal(c.has('b'), false);
  assert.equal(c.size, 3);
  for (let i = 0; i < 50; i++) c.set('k' + i, i);
  assert.equal(c.size, 3);
});

/** A fake audio world: clips play until the test ends them; fades are recorded. */
function rig({ enabled = true, canPlay = true, failLoad = false, maxClips } = {}) {
  let t = 0;
  const timers = [];
  const m = manifest();
  const loads = [];
  const plays = [];
  const marks = [];
  const io = {
    maxClips,
    manifest: () => m,
    enabled: () => enabled,
    gain: () => 0.9,
    canPlay: () => canPlay,
    now: () => t,
    later: (fn, ms) => timers.push({ at: t + ms / 1000, fn }),
    load: async (e) => { loads.push(e.key); if (failLoad) throw new Error('404'); return { key: e.key }; },
    play(buf, { gain, onEnded }) {
      const p = { key: buf.key, gain, startedAt: t, faded: 0, stopped: false, ended: false, onEnded };
      p.end = () => { if (p.ended) return; p.ended = true; onEnded(); };
      plays.push(p);
      return { stop() { p.stopped = true; p.end(); }, fade(s) { p.faded = s; }, setGain(v) { p.gain = v; } };
    },
    onChange: (c) => marks.push(c.speaking),
  };
  const sp = createSpeaker(io);
  const advance = (s) => {
    t += s;
    for (const tm of timers.splice(0)) { if (tm.at <= t) tm.fn(); else timers.push(tm); }
  };
  return { sp, loads, plays, marks, advance, setEnabled: (v) => { enabled = v; } };
}

test('a shown line plays its clip; the mark shows while it speaks', async () => {
  const r = rig();
  const res = r.sp.say('mara', MARA1, { next: [MARA2, MARA3] });
  assert.equal(res.dur, 3.2);
  await flush();
  assert.equal(r.plays.length, 1);
  assert.equal(r.plays[0].key, `mara:${nodeId(MARA1)}`);
  assert.equal(r.plays[0].gain, 0.9);
  assert.equal(r.sp.speaking, true);
  assert.deepEqual(r.loads.sort(), [MARA1, MARA2, MARA3].map((t) => `mara:${nodeId(t)}`).sort(), 'the next lines are prefetched');
  r.plays[0].end();
  assert.equal(r.sp.speaking, false);
  assert.deepEqual(r.marks, [true, false]);
});

test('a line without a clip is silent (no stand-in), as is everything with the setting off', async () => {
  const r = rig();
  assert.equal(r.sp.say('mara', 'Not recorded.'), null);
  assert.equal(r.sp.say('alder', MARA1), null);
  const off = rig({ enabled: false });
  assert.equal(off.sp.say('mara', MARA1), null);
  const mute = rig({ canPlay: false });
  assert.equal(mute.sp.say('mara', MARA1), null);
  await flush();
  assert.equal(r.plays.length + off.plays.length + mute.plays.length, 0);
  assert.equal(off.loads.length + mute.loads.length, 0, 'nothing is even fetched');
});

test('advancing cuts with a fade, and the next line waits for the fade: never two at once', async () => {
  const r = rig();
  r.sp.say('mara', MARA1, { next: [MARA2] });
  await flush();
  r.advance(1);
  r.sp.say('mara', MARA2);
  await flush();
  assert.equal(r.plays[0].faded, FADE_S, 'the first line fades out');
  assert.equal(r.plays.length, 1, 'the second line has not started during the fade');
  r.advance(FADE_S + 0.01);
  await flush();
  assert.equal(r.plays.length, 2);
  assert.ok(r.plays[1].startedAt >= 1 + FADE_S);
  assert.equal(r.sp.current.key, `mara:${nodeId(MARA2)}`);
  // the first clip's late end does not touch the second line
  r.plays[0].end();
  assert.equal(r.sp.speaking, true);
});

test('a line cut while it loads never starts; stop() and dispose() fade and empty the cache', async () => {
  const r = rig();
  r.sp.say('mara', MARA1);
  r.sp.stop('close');
  await flush();
  assert.equal(r.plays.length, 0);
  r.sp.say('finn', FINN1);
  await flush();
  assert.equal(r.plays.length, 1);
  r.sp.dispose();
  assert.equal(r.plays[0].faded, FADE_S);
  assert.equal(r.sp.cacheSize, 0);
  assert.equal(r.sp.speaking, false);
});

test('a new conversation while the last one fades starts after the fade', async () => {
  const r = rig();
  r.sp.say('mara', MARA1);
  await flush();
  r.sp.dispose(); // the dialogue closed
  r.sp.say('finn', FINN1);
  await flush();
  assert.equal(r.plays.length, 1);
  r.advance(FADE_S + 0.01);
  await flush();
  assert.equal(r.plays.length, 2);
  assert.equal(r.plays[1].key, `finn:${nodeId(FINN1)}`);
});

test('a clip that fails to load leaves the line silent and the state idle', async () => {
  const r = rig({ failLoad: true });
  assert.ok(r.sp.say('mara', MARA1));
  await flush();
  assert.equal(r.plays.length, 0);
  assert.equal(r.sp.current, null);
  assert.equal(r.sp.speaking, false);
});

test('the decoded clip cache is bounded', async () => {
  const r = rig({ maxClips: 2 });
  r.sp.say('mara', MARA1, { next: [MARA2, MARA3] });
  await flush();
  assert.ok(r.sp.cacheSize <= 2);
  assert.equal(MAX_CLIPS > 2, true);
});

test('volume changes reach the line that is speaking', async () => {
  const r = rig();
  r.sp.say('mara', MARA1);
  await flush();
  r.sp.setGain(0.3);
  assert.equal(r.plays[0].gain, 0.3);
});

// [voices verify] the hand-in cards must not silence the thank-you under them.
test('only screens that replace the conversation cut the voice', async () => {
  const { cutsVoice } = await import('./logic.js');
  for (const s of ['rewards', 'rankup', 'region', 'rareitem', 'dialog', '', undefined]) assert.equal(cutsVoice(s), false, String(s));
  for (const s of ['menu', 'shop', 'identify', 'cabin']) assert.equal(cutsVoice(s), true, s);
});
