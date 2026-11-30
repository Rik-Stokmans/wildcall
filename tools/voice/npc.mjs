// WILDCALL people's voices (docs/contract.md §13b): `node tools/voice/generate.mjs --npc …`.
// Node 22, no dependencies. Same API, pacing, retries, conversion and loudness as the
// narrator pack (generate.mjs), but every person has their own voice and direction.
//
//   tools/voice/cast.json            {model, common, speakers: {id: {voice, instructions, speed, alternatives, samples}}}
//   go run ./tools/voice/npclines    [{id, speaker, text}] — every line a person can say (content.SpokenLines)
//   web/voice/npc/<speaker>/<id>.ogg one clip per (speaker, line); id = first 16 hex of SHA-256(text)
//   web/voice/npc/manifest.json      {model, format, generated, speakers: {id: {voice, model, style}},
//                                     lines: {"<speaker>:<id>": {file: "<speaker>/<id>.ogg", dur}}}
//
// The narrator's pack (web/voice/*.ogg, web/voice/manifest.json) is never read or touched.
//
// Usage (from the repo root):
//   node tools/voice/generate.mjs --npc --dry-run        # lines per person, characters, estimated cost
//   node tools/voice/generate.mjs --npc --cast-samples   # casting page → tools/voice/samples/npc/index.html
//   node tools/voice/generate.mjs --npc                  # record every missing line (resumable)
//   node tools/voice/generate.mjs --npc --check          # verify every clip; prints outliers as JSON
//   node tools/voice/generate.mjs --npc --redo-outliers  # re-record what --check flags, once
// Options: --speaker mara,finn (only these people), --only <speaker:id,…>, --limit N,
//   --force, --lines <json>, --cast <json>, --out <dir>, --samples-dir <dir>,
//   --concurrency N (3), --rpm N (60), --retries N (6), --base-url <url>, --no-prune.
// Re-casting one person: change cast.json (voice or instructions) and re-run; their
// lines are re-recorded because the manifest's style for them no longer matches.
import { createHash } from 'node:crypto';
import { execFile as execFileCb, execFileSync } from 'node:child_process';
import { promisify } from 'node:util';
import * as fs from 'node:fs';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';
import {
  REPO, DEFAULT_BASE, DEFAULT_MODEL, lineId, apiKey, synthesize, requestFormat, takesInstructions,
  estimateSeconds, withRetry, pacer, encode, haveTool, fetchPricing, pool, writeManifest,
} from './generate.mjs';

const execFile = promisify(execFileCb);
const HERE = path.dirname(fileURLToPath(import.meta.url));

export function parseNpcArgs(argv) {
  const o = {
    dryRun: false, castSamples: false, check: false, redo: false, force: false, prune: true,
    limit: Infinity, only: null, speakers: null, lines: null,
    cast: path.join(HERE, 'cast.json'), out: path.join(REPO, 'web', 'voice', 'npc'),
    samplesDir: path.join(HERE, 'samples', 'npc'), format: null,
    concurrency: 3, rpm: 60, retries: 6, baseUrl: process.env.OPENROUTER_BASE_URL || DEFAULT_BASE, ffmpeg: true,
  };
  const need = (i) => { if (i + 1 >= argv.length) throw new Error(`${argv[i]} needs a value`); return argv[i + 1]; };
  const num = (v, a) => { const n = Number(v); if (!Number.isInteger(n) || n < 1) throw new Error(`${a} must be a positive integer`); return n; };
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    switch (a) {
      case '--dry-run': o.dryRun = true; break;
      case '--cast-samples': o.castSamples = true; break;
      case '--check': o.check = true; break;
      case '--redo-outliers': o.redo = true; break;
      case '--force': o.force = true; break;
      case '--no-prune': o.prune = false; break;
      case '--no-ffmpeg': o.ffmpeg = false; break;
      case '--limit': o.limit = num(need(i), a); i++; break;
      case '--only': o.only = new Set(need(i).split(/[\s,]+/).filter(Boolean)); i++; break;
      case '--speaker': o.speakers = new Set(need(i).split(/[\s,]+/).filter(Boolean)); i++; break;
      case '--lines': o.lines = path.resolve(need(i)); i++; break;
      case '--cast': o.cast = path.resolve(need(i)); i++; break;
      case '--out': o.out = path.resolve(need(i)); i++; break;
      case '--samples-dir': o.samplesDir = path.resolve(need(i)); i++; break;
      case '--concurrency': o.concurrency = num(need(i), a); i++; break;
      case '--rpm': o.rpm = num(need(i), a); i++; break;
      case '--retries': o.retries = Number(need(i)); i++; break;
      case '--base-url': o.baseUrl = need(i).replace(/\/+$/, ''); i++; break;
      default: throw new Error(`unknown option ${a}`);
    }
  }
  return o;
}

/** The cast table, with each person's full direction (their paragraph + the common rules). */
export function loadCast(file) {
  const c = JSON.parse(fs.readFileSync(file, 'utf8'));
  if (!c || typeof c.speakers !== 'object') throw new Error(`${file}: no speakers`);
  const model = c.model || DEFAULT_MODEL;
  const out = {};
  for (const [id, s] of Object.entries(c.speakers)) {
    if (!s?.voice || !s?.instructions) throw new Error(`${file}: ${id} needs a voice and instructions`);
    out[id] = {
      id, model, voice: s.voice, speed: Number(s.speed) || 1,
      instructions: [s.instructions, c.common || ''].join(' ').trim(),
      alternatives: s.alternatives || [], samples: s.samples || [],
    };
  }
  return out;
}

/** A short fingerprint of how a person is voiced: change it and their lines are re-recorded. */
export function styleOf(s) {
  return createHash('sha256').update(`${s.model}\n${s.voice}\n${s.speed}\n${s.instructions}`, 'utf8').digest('hex').slice(0, 12);
}

export const keyOf = (l) => `${l.speaker}:${l.id}`;

function loadNpcLines(o) {
  const raw = o.lines ? fs.readFileSync(o.lines, 'utf8')
    : execFileSync('go', ['run', './tools/voice/npclines', '-compact'], { cwd: REPO, maxBuffer: 64 << 20, encoding: 'utf8' });
  const lines = JSON.parse(raw);
  if (!Array.isArray(lines)) throw new Error('line list is not a JSON array');
  for (const l of lines) {
    if (typeof l?.text !== 'string' || !l.text || typeof l.speaker !== 'string' || !/^[a-z0-9_-]+$/.test(l.speaker)) throw new Error('bad line entry');
    const id = lineId(l.text);
    if (l.id && l.id !== id) throw new Error(`line id ${l.id} does not match its text (${id})`);
    l.id = id;
  }
  return lines;
}

export function readNpcManifest(dir) {
  try {
    const m = JSON.parse(fs.readFileSync(path.join(dir, 'manifest.json'), 'utf8'));
    if (m && typeof m.lines === 'object') return { speakers: {}, ...m };
  } catch { /* none yet */ }
  return null;
}

/** Words per second bounds and minimum length for a plausible clip. */
export function judgeClip(text, dur, meanDb) {
  const words = text.trim().split(/\s+/).filter(Boolean).length;
  const wps = dur > 0 ? words / dur : Infinity;
  const why = [];
  if (!(dur >= 0.4)) why.push(`too short (${dur} s)`);
  if (wps < 1.3) why.push(`slow (${wps.toFixed(2)} words/s)`);
  if (wps > 4.5 && dur >= 0.4) why.push(`fast (${wps.toFixed(2)} words/s)`);
  if (meanDb !== null && meanDb !== undefined && !(meanDb > -45)) why.push(`silent (mean ${meanDb} dB)`);
  return why;
}

function esc(s) { return String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c])); }

function castingPage(rows) {
  const body = rows.map((p) => `<section><h2>${esc(p.name)}</h2>${p.voices.map((v) => `<h3>${esc(v.voice)}${v.chosen ? ' <em>(first choice)</em>' : ''}</h3>${
    v.clips.map((c) => `<p><audio controls preload="none" src="${esc(c.file)}"></audio><br>${esc(c.text)}</p>`).join('')}`).join('')}</section>`).join('\n');
  return `<!doctype html><meta charset="utf-8"><title>Wildcall casting</title>
<style>body{font:15px/1.5 Georgia,serif;max-width:60rem;margin:2rem auto;padding:0 1rem;background:#f6f1e6;color:#2b2a26}
h2{margin-top:2.5rem;border-bottom:1px solid #c9bfa8}h3{margin:1.2rem 0 .3rem}em{font-weight:normal;color:#5c7a52}audio{height:2rem}p{margin:.3rem 0 .8rem}</style>
<h1>Casting: the people of Greenhollow</h1><p>For each person, the same three of their lines in the first-choice voice and two alternatives. To change a voice, edit tools/voice/cast.json and delete web/voice/npc/&lt;person&gt;/.</p>
${body}\n`;
}

export async function npcMain(argv, { log = console.log, err = console.error } = {}) {
  const o = parseNpcArgs(argv);
  const cast = loadCast(o.cast);
  const all = loadNpcLines(o);
  const uncast = [...new Set(all.map((l) => l.speaker))].filter((s) => !cast[s]);
  if (uncast.length) err(`warning: no voice cast for ${uncast.join(', ')}; their lines are skipped (add them to cast.json)`);
  let lines = all.filter((l) => cast[l.speaker] && (!o.speakers || o.speakers.has(l.speaker)));
  if (o.only) lines = lines.filter((l) => o.only.has(keyOf(l)) || o.only.has(l.id));

  if (o.check || o.redo) {
    const outliers = await checkPack(o, lines, log);
    if (o.check && !o.redo) {
      log(JSON.stringify(outliers, null, 1));
      return outliers.length ? 1 : 0;
    }
    if (!outliers.length) { log('no outliers to re-record'); return 0; }
    o.only = new Set(outliers.map((x) => x.key));
    o.force = true;
    o.prune = false;
    lines = lines.filter((l) => o.only.has(keyOf(l)));
    log(`re-recording ${lines.length} outlier(s)`);
  }

  if (o.dryRun) {
    const m = readNpcManifest(o.out);
    const todo = (o.castSamples ? sampleSet(cast, all) : lines.filter((l) => o.force || !voiced(o, m, cast, l))).slice(0, o.limit);
    const { pricing, source } = await fetchPricing(o, Object.values(cast)[0].model);
    let usd = 0;
    const per = {};
    for (const l of todo) {
      const s = cast[l.speaker];
      const secs = estimateSeconds(l.text);
      const inTok = (l.text.length + (takesInstructions(s.model) ? s.instructions.length : 0)) / 4;
      usd += pricing ? inTok * pricing.prompt + secs * 25 * pricing.completion : 0;
      per[l.speaker] = per[l.speaker] || { lines: 0, chars: 0, secs: 0 };
      per[l.speaker].lines++; per[l.speaker].chars += l.text.length; per[l.speaker].secs += secs;
    }
    log(`${all.length} spoken lines; ${todo.length} to record${o.castSamples ? ' (casting samples)' : ''}`);
    for (const [s, v] of Object.entries(per)) log(`  ${s.padEnd(6)} ${cast[s].voice.padEnd(12)} ${String(v.lines).padStart(4)} lines ${String(v.chars).padStart(6)} chars ~${(v.secs / 60).toFixed(1)} min`);
    log(pricing ? `estimated cost $${usd.toFixed(2)} (pricing from ${source})` : 'cost unknown');
    return 0;
  }

  const key = apiKey();
  if (!key) { err('No OpenRouter API key: set OPENROUTER_API_KEY or put it in the repo-root .env (git-ignored).'); return 2; }
  const tools = { ffmpeg: o.ffmpeg ? haveTool('ffmpeg') : null, ffprobe: o.ffmpeg ? haveTool('ffprobe') : null };
  if (!tools.ffmpeg) log('ffmpeg not found: clips are written as returned by the API.');
  const pace = pacer(o.rpm);
  const isFatal = (e) => [401, 402, 403].includes(e?.status);
  let fatal = null;
  const voiceOne = async (text, s, voice, outBase) => {
    await pace();
    const audio = await withRetry(() => synthesize(text, {
      model: s.model, voice, instructions: s.instructions, speed: s.speed, baseUrl: o.baseUrl, key,
    }), o.retries, log);
    return encode(audio.bytes, audio.type || `audio/${requestFormat(s.model)}`, outBase, o, tools);
  };

  if (o.castSamples) {
    fs.mkdirSync(o.samplesDir, { recursive: true });
    const rows = [];
    for (const s of Object.values(cast)) {
      if (o.speakers && !o.speakers.has(s.id)) continue;
      const picks = pickSamples(s, all);
      const voices = [s.voice, ...s.alternatives];
      const row = { name: s.id, voices: [] };
      for (const v of voices) {
        const dir = path.join(o.samplesDir, s.id, v);
        fs.mkdirSync(dir, { recursive: true });
        const clips = [];
        await pool(picks, o.concurrency, async (l, k) => {
          if (fatal) return;
          try {
            const r = await voiceOne(l.text, s, v, path.join(dir, `${k + 1}-${l.id}`));
            clips[k] = { file: `${s.id}/${v}/${r.file}`, text: l.text, dur: r.dur };
          } catch (e) { if (isFatal(e)) fatal = e; err(`  ${s.id}/${v} ${l.id} failed: ${e.message}`); }
        });
        row.voices.push({ voice: v, chosen: v === s.voice, clips: clips.filter(Boolean) });
        log(`  ${s.id} / ${v}: ${clips.filter(Boolean).length} clips`);
        if (fatal) break;
      }
      rows.push(row);
      if (fatal) break;
    }
    fs.writeFileSync(path.join(o.samplesDir, 'index.html'), castingPage(rows));
    if (fatal) { err(`stopped: ${fatal.message}`); return 1; }
    log(`casting page: ${path.join(o.samplesDir, 'index.html')}`);
    return 0;
  }

  // The pack.
  fs.mkdirSync(o.out, { recursive: true });
  const manifest = readNpcManifest(o.out) || { speakers: {}, lines: {} };
  manifest.model = Object.values(cast)[0].model;
  manifest.format = o.format || (tools.ffmpeg ? 'opus' : requestFormat(manifest.model));
  const restyled = new Set();
  for (const s of Object.values(cast)) {
    if (o.speakers && !o.speakers.has(s.id)) continue;
    const want = { voice: s.voice, model: s.model, style: styleOf(s) };
    const had = manifest.speakers[s.id];
    if (had && had.style !== want.style) restyled.add(s.id);
  }
  const todo = lines.filter((l) => o.force || restyled.has(l.speaker) || !voiced(o, manifest, cast, l)).slice(0, o.limit);
  log(`${lines.length} lines, voicing ${todo.length} now${restyled.size ? ` (re-cast: ${[...restyled].join(', ')})` : ''}`);
  if (restyled.size) {
    // A re-cast person's old clips must not stay listed under the new voice.
    for (const k of Object.keys(manifest.lines)) if (restyled.has(k.split(':')[0])) delete manifest.lines[k];
  }
  for (const s of Object.values(cast)) {
    if (o.speakers && !o.speakers.has(s.id)) continue;
    manifest.speakers[s.id] = { voice: s.voice, model: s.model, style: styleOf(s) };
  }
  let done = 0, failed = 0, since = 0;
  const save = () => { manifest.generated = new Date().toISOString(); writeManifest(o.out, manifest); since = 0; };
  const onSig = () => { try { save(); } catch { /* ignore */ } process.exit(130); };
  process.once('SIGINT', onSig);
  try {
    await pool(todo, o.concurrency, async (l) => {
      if (fatal) return;
      try {
        const dir = path.join(o.out, l.speaker);
        fs.mkdirSync(dir, { recursive: true });
        const r = await voiceOne(l.text, cast[l.speaker], cast[l.speaker].voice, path.join(dir, l.id));
        manifest.lines[keyOf(l)] = { file: `${l.speaker}/${r.file}`, dur: r.dur };
        done++;
        if (++since >= 20) save();
        if (done % 25 === 0 || done === todo.length) log(`  ${done}/${todo.length}`);
      } catch (e) {
        failed++;
        if (isFatal(e)) fatal = e;
        err(`  ${keyOf(l)} failed: ${e.message}`);
      }
    });
    // Prune clips for lines nobody says any more (dialogue edits), on full runs only.
    if (o.prune && !o.only && !o.speakers && o.limit === Infinity && !fatal) {
      const live = new Set(all.filter((l) => cast[l.speaker]).map(keyOf));
      let pruned = 0;
      for (const [k, e] of Object.entries(manifest.lines)) {
        if (live.has(k)) continue;
        delete manifest.lines[k];
        fs.rmSync(path.join(o.out, e.file), { force: true });
        pruned++;
      }
      if (pruned) log(`pruned ${pruned} clip(s) for lines no longer spoken`);
    }
  } finally {
    process.removeListener('SIGINT', onSig);
    save();
  }
  const missing = all.filter((l) => cast[l.speaker] && !voiced(o, manifest, cast, l)).length;
  log(`done: ${done} voiced, ${failed} failed, ${Object.keys(manifest.lines).length} clips in the manifest, ${missing} line(s) still missing`);
  if (fatal) { err(`stopped: ${fatal.message}`); return 1; }
  return failed ? 1 : 0;
}

function voiced(o, m, cast, l) {
  const e = m?.lines?.[keyOf(l)];
  const sp = m?.speakers?.[l.speaker];
  return !!(e && sp && sp.style === styleOf(cast[l.speaker]) && fs.existsSync(path.join(o.out, e.file)));
}

/** A person's three casting lines: the first line starting with each of cast.samples. */
function pickSamples(s, all) {
  const mine = all.filter((l) => l.speaker === s.id);
  const out = [];
  for (const pre of s.samples) {
    const l = mine.find((x) => x.text.startsWith(pre) && !out.includes(x));
    if (l) out.push(l);
  }
  for (const l of mine) { if (out.length >= 3) break; if (!out.includes(l)) out.push(l); }
  return out.slice(0, 3);
}

function sampleSet(cast, all) {
  const out = [];
  for (const s of Object.values(cast)) for (let i = 0; i < 1 + s.alternatives.length; i++) out.push(...pickSamples(s, all));
  return out;
}

/** Decode every clip, measure it, and list the ones that look wrong. */
async function checkPack(o, lines, log) {
  const ffmpeg = haveTool('ffmpeg');
  if (!ffmpeg) throw new Error('--check needs ffmpeg');
  const m = readNpcManifest(o.out) || { lines: {} };
  const out = [];
  let checked = 0;
  await pool(lines, 6, async (l) => {
    const k = keyOf(l);
    const e = m.lines[k];
    const file = e && path.join(o.out, e.file);
    if (!e || !fs.existsSync(file)) { out.push({ key: k, why: ['missing'], text: l.text }); return; }
    let mean = null, why = [];
    try {
      // A clean decode prints nothing at -v error.
      const d = await execFile(ffmpeg, ['-v', 'error', '-i', file, '-f', 'null', '-']);
      if (d.stderr.trim()) why.push(`decode: ${d.stderr.trim().split('\n')[0]}`);
      const r = await execFile(ffmpeg, ['-hide_banner', '-nostats', '-i', file, '-af', 'volumedetect', '-f', 'null', '-']);
      const mm = /mean_volume:\s*(-?[\d.]+|-inf) dB/.exec(r.stderr);
      mean = mm ? (mm[1] === '-inf' ? -Infinity : Number(mm[1])) : null;
    } catch (x) { why.push(`decode failed: ${String(x.message).split('\n')[0]}`); }
    why = why.concat(judgeClip(l.text, Number(e.dur) || 0, mean));
    if (why.length) out.push({ key: k, why, dur: e.dur, mean, text: l.text });
    if (++checked % 100 === 0) log(`  checked ${checked}/${lines.length}`);
  });
  log(`checked ${lines.length} line(s): ${out.length} outlier(s)`);
  return out.sort((a, b) => (a.key < b.key ? -1 : 1));
}
