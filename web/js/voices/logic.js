// Spoken dialogue (the people you meet speak their lines): the pure part.
//
// The pack is recorded by tools/voice (another engineer's generator) into
//
//   web/voice/npc/manifest.json   {speakers: {<npc id>: {voice, model}},
//                                  lines: {"<speaker>:<id>": {file, dur}}}
//   web/voice/npc/<speaker>/<id>.ogg
//
// where id = the first 16 hex chars of SHA-256 of the exact line text as shown (the
// narrator's hashing, web/js/narrator/pack.js, reused here). A line without a clip is
// simply shown: there is never a speech-synthesis stand-in.
//
// This file holds what can be tested without audio: the id and lookup, the pacing of
// the typing effect against the clip, a bounded LRU cache, and the speaking state
// machine (one line at a time, cut with a short fade, never a click, never overlapping).
import { sha256HexSync } from '../narrator/pack.js';

/** Seconds of the fade when a line is cut (advance, close, a menu over the dialogue). */
export const FADE_S = 0.12;
/** Decoded clips kept in memory (a conversation node has a handful of lines). */
export const MAX_CLIPS = 12;
/** How many upcoming lines of the current node are fetched ahead. */
export const PREFETCH_AHEAD = 2;

const encoder = new TextEncoder();
const idMemo = new Map();
const MAX_IDS = 512;

/** The line id (first 16 hex of SHA-256 of the exact UTF-8 text), synchronous and memoised. */
export function lineIdSync(text) {
  const t = String(text ?? '');
  let id = idMemo.get(t);
  if (!id) {
    id = sha256HexSync(encoder.encode(t)).slice(0, 16);
    if (idMemo.size >= MAX_IDS) idMemo.delete(idMemo.keys().next().value);
    idMemo.set(t, id);
  }
  return id;
}

/** The manifest key of a speaker's line. */
export function lineKey(speaker, text) { return `${speaker}:${lineIdSync(text)}`; }

/** The cards that pop up over a conversation when a quest is handed in (web/js/ui/encounter). */
export const CELEBRATION_SCREENS = new Set(['rewards', 'rankup', 'region', 'rareitem']);

/**
 * Whether opening screen `name` over a conversation cuts the person's voice. The menu,
 * the shop and the like do; the hand-in cards do not: the thank-you plays on under them.
 */
export function cutsVoice(name) {
  return !!name && name !== 'dialog' && !CELEBRATION_SCREENS.has(String(name));
}

const SAFE_ID = /^[a-z0-9_-]{1,64}$/i;

/** True when a manifest looks usable: an object with at least one line. */
export function validManifest(m) {
  return !!m && typeof m === 'object' && !!m.lines && typeof m.lines === 'object' && Object.keys(m.lines).length > 0;
}

/**
 * The clip of `speaker` saying `text`: {key, id, file, dur} or null. The file must be a
 * plain relative path inside the pack (no '..', no absolute path, no scheme).
 */
export function lookupLine(manifest, speaker, text) {
  if (!validManifest(manifest) || !speaker || !SAFE_ID.test(String(speaker))) return null;
  const t = String(text ?? '');
  if (!t.trim()) return null;
  const id = lineIdSync(t);
  const key = `${speaker}:${id}`;
  const e = manifest.lines[key];
  if (!e || typeof e.file !== 'string' || !e.file) return null;
  const f = e.file;
  if (f.includes('..') || f.startsWith('/') || f.includes('\\') || /^[a-z]+:/i.test(f)) return null;
  const dur = Number(e.dur);
  return { key, id, file: f, dur: Number.isFinite(dur) && dur > 0 ? dur : 0 };
}

/**
 * Pacing of the typing effect against a clip: the characters to add per tick so the
 * text is complete a little before the voice ends (it reads ahead of the voice, never
 * behind it). Without a known duration: null (the dialogue's own speed).
 * @param {number} chars  length of the line
 * @param {number} durS   clip duration, seconds
 * @param {number} tickMs the typing timer's interval
 */
export function typingStep(chars, durS, tickMs) {
  if (!(chars > 0) || !(durS > 0) || !(tickMs > 0)) return null;
  const lead = Math.min(0.8, Math.max(0.25, durS * 0.15));
  const typeS = Math.max(0.3, durS - lead);
  const ticks = Math.max(1, (typeS * 1000) / tickMs);
  // Never slower than ~6 chars/s nor faster than the dialogue's ordinary 2 chars/tick x 3.
  return Math.min(6, Math.max(0.1, chars / ticks));
}

/** A small least-recently-used map with a hard bound. */
export class Lru {
  constructor(max = MAX_CLIPS) { this.max = Math.max(1, max | 0); this.map = new Map(); }
  get size() { return this.map.size; }
  has(k) { return this.map.has(k); }
  get(k) {
    if (!this.map.has(k)) return undefined;
    const v = this.map.get(k);
    this.map.delete(k); this.map.set(k, v);
    return v;
  }
  set(k, v) {
    this.map.delete(k);
    this.map.set(k, v);
    while (this.map.size > this.max) this.map.delete(this.map.keys().next().value);
    return v;
  }
  delete(k) { return this.map.delete(k); }
  clear() { this.map.clear(); }
  keys() { return [...this.map.keys()]; }
}

/**
 * The speaking state machine. Audio is injected so it runs in tests:
 *   load(entry)            → Promise<buffer>   fetch + decode one clip (cached here)
 *   play(buffer, {gain, onEnded}) → handle {stop(), fade(s), setGain(v)}; onEnded
 *                            fires once however the clip ends (also when it never starts)
 *   manifest()             → the loaded manifest or null
 *   enabled()              → spoken dialogue on?
 *   gain()                 → the voices volume (0..1)
 *   canPlay()              → audio output exists (no gesture yet = silent)
 *   now()                  → seconds (monotonic)
 *   later(fn, ms)          → setTimeout
 *   onChange({speaking, speaker, key}) the "speaking" mark
 *   log(record)            → diagnostics
 *
 * States: idle → loading → playing → (ended | fading) → idle. A new line while one
 * plays fades the old one out (FADE_S) and starts only after the fade: lines never
 * overlap. A load that finishes after its line was cut is dropped.
 */
export function createSpeaker(io) {
  const cache = new Lru(io.maxClips ?? MAX_CLIPS);
  let token = 0;
  let cur = null;      // {token, speaker, key, handle, state}
  let fadingUntil = 0; // io.now() when the last cut's fade is over
  let speaking = false;

  const now = () => io.now();
  const later = (fn, ms) => io.later(fn, ms);
  const changed = (on, c) => {
    if (on === speaking) return;
    speaking = on;
    try { io.onChange?.({ speaking: on, speaker: c?.speaker || '', key: c?.key || '' }); } catch { /* ignore */ }
  };
  const log = (r) => { try { io.log?.(r); } catch { /* ignore */ } };

  function clip(entry) {
    let p = cache.get(entry.key);
    if (p) return p;
    p = Promise.resolve().then(() => io.load(entry));
    p.catch(() => cache.delete(entry.key));
    cache.set(entry.key, p);
    return p;
  }

  /** Cut whatever is sounding, with a short fade. */
  function cut(reason = 'cut') {
    token++;
    const c = cur;
    cur = null;
    if (!c) return false;
    if (c.handle) {
      const h = c.handle;
      try {
        if (typeof h.fade === 'function') { h.fade(FADE_S); fadingUntil = Math.max(fadingUntil, now() + FADE_S); }
        else h.stop();
      } catch { try { h.stop(); } catch { /* ignore */ } }
      log({ ev: 'cut', speaker: c.speaker, key: c.key, reason });
    }
    changed(false, c);
    return true;
  }

  return {
    get speaking() { return speaking; },
    get current() { return cur ? { speaker: cur.speaker, key: cur.key, state: cur.state } : null; },
    get cacheSize() { return cache.size; },
    get fadingUntil() { return fadingUntil; },

    /**
     * A dialogue line is shown. Cuts the previous line, starts this one's clip.
     * @returns {{dur: number, key: string}|null} the clip found (for pacing), or null
     *   when the line is shown silently.
     */
    say(speaker, text, { next = [] } = {}) {
      cut('next');
      const m = io.manifest();
      const on = io.enabled();
      const e = on ? lookupLine(m, speaker, text) : null;
      log({ ev: 'line', speaker, id: lineIdSync(text), found: !!e, dur: e?.dur || 0, enabled: on });
      if (!e || !io.canPlay()) return null;
      const my = ++token;
      const c = { token: my, speaker, key: e.key, handle: null, state: 'loading' };
      cur = c;
      for (const t of (next || []).slice(0, PREFETCH_AHEAD)) {
        const n = lookupLine(m, speaker, t);
        if (n) clip(n).catch(() => {});
      }
      clip(e).then((buf) => {
        if (token !== my || cur !== c) return;
        const start = () => {
          if (token !== my || cur !== c) return;
          let h = null;
          try {
            h = io.play(buf, {
              gain: io.gain(),
              onEnded: () => {
                if (cur === c) { cur = null; changed(false, c); log({ ev: 'end', speaker, key: e.key }); }
              },
            });
          } catch { h = null; }
          if (!h) { if (cur === c) { cur = null; changed(false, c); } return; }
          c.handle = h;
          c.state = 'playing';
          // onEnded may already have run (no output): then cur is no longer c.
          if (cur === c) { changed(true, c); log({ ev: 'play', speaker, key: e.key, dur: e.dur }); }
        };
        const wait = (fadingUntil - now()) * 1000;
        if (wait > 1) later(start, wait + 5); else start();
      }, () => {
        if (cur === c) { cur = null; changed(false, c); log({ ev: 'error', speaker, key: e.key }); }
      });
      return { dur: e.dur, key: e.key };
    },

    /** Prefetch a speaker's lines (best effort). */
    prefetch(speaker, lines) {
      const m = io.manifest();
      if (!io.enabled() || !io.canPlay()) return;
      for (const t of (lines || []).slice(0, PREFETCH_AHEAD)) {
        const n = lookupLine(m, speaker, t);
        if (n) clip(n).catch(() => {});
      }
    },

    /** Cut the current line (fade). */
    stop(reason) { return cut(reason); },

    /** Live volume change for the line that is sounding. */
    setGain(v) { try { cur?.handle?.setGain?.(v); } catch { /* ignore */ } },

    /** Leaving the dialogue: cut and drop the decoded clips. */
    dispose() { cut('close'); cache.clear(); },
  };
}
