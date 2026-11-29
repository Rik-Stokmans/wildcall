'use strict';
// The game page's small persistent key-value store (window.wildcallDesktop.store),
// kept in <userData>/store.json. The engine runs on a random port each launch, so the
// page's own localStorage (keyed by origin) is lost every time; this file is not.
// The client's ctx.store (web/js/core/store.js) writes through it.
//
// Keys and values are strings (the client stores JSON text). The map lives in memory
// and is authoritative; writes reach the disk a moment later (debounced) and on
// flush(), atomically: a temporary file is written, synced and renamed over
// store.json. A missing or unreadable file starts empty (an unreadable one is kept
// aside as store.corrupt-<time>.json). No Electron imports, so it is unit-testable.

const fs = require('node:fs');
const path = require('node:path');

const FILE = 'store.json';
const MAX_KEY = 512;
const MAX_VALUE = 4 * 1024 * 1024; // one value
const MAX_TOTAL = 32 * 1024 * 1024; // the whole store
const WRITE_DELAY_MS = 250;

class KVStore {
  /** @param {{dir: string, delayMs?: number, log?: (msg: string) => void}} opts */
  constructor(opts) {
    this.dir = opts.dir;
    this.file = path.join(opts.dir, FILE);
    this.delayMs = opts.delayMs ?? WRITE_DELAY_MS;
    this.log = opts.log || (() => {});
    this.data = new Map();
    this.size = 0;
    this.timer = null;
    this.dirty = false;
    this.load();
  }

  load() {
    let raw;
    try {
      raw = fs.readFileSync(this.file, 'utf8');
    } catch {
      return; // no store yet
    }
    try {
      const parsed = JSON.parse(raw);
      const entries = parsed && typeof parsed === 'object' && parsed.data && typeof parsed.data === 'object' ? parsed.data : null;
      if (!entries) throw new Error('no data object');
      for (const [k, v] of Object.entries(entries)) {
        if (typeof v === 'string' && validKey(k)) {
          this.data.set(k, v);
          this.size += k.length + v.length;
        }
      }
    } catch (err) {
      const aside = path.join(this.dir, `store.corrupt-${Date.now()}.json`);
      try { fs.renameSync(this.file, aside); } catch { /* leave it */ }
      this.log(`store: ${this.file} could not be read (${err.message}); kept as ${aside}, starting empty`);
    }
  }

  get(key) {
    return validKey(key) && this.data.has(key) ? this.data.get(key) : null;
  }

  /** @returns {boolean} false when the key or value is refused */
  set(key, value) {
    if (!validKey(key) || typeof value !== 'string' || value.length > MAX_VALUE) return false;
    const old = this.data.get(key);
    const next = this.size - (old != null ? key.length + old.length : 0) + key.length + value.length;
    if (next > MAX_TOTAL) return false;
    if (old === value) return true;
    this.data.set(key, value);
    this.size = next;
    this.schedule();
    return true;
  }

  remove(key) {
    if (!validKey(key) || !this.data.has(key)) return false;
    this.size -= key.length + this.data.get(key).length;
    this.data.delete(key);
    this.schedule();
    return true;
  }

  keys() {
    return [...this.data.keys()];
  }

  schedule() {
    this.dirty = true;
    if (this.timer) return;
    this.timer = setTimeout(() => {
      this.timer = null;
      this.flush();
    }, this.delayMs);
    if (this.timer.unref) this.timer.unref();
  }

  /** Write now if anything changed (atomic: temp file, fsync, rename). */
  flush() {
    if (this.timer) {
      clearTimeout(this.timer);
      this.timer = null;
    }
    if (!this.dirty) return true;
    const tmp = this.file + '.tmp';
    try {
      fs.mkdirSync(this.dir, { recursive: true });
      const body = JSON.stringify({ v: 1, savedAt: new Date().toISOString(), data: Object.fromEntries(this.data) });
      const fd = fs.openSync(tmp, 'w');
      try {
        fs.writeSync(fd, body);
        fs.fsyncSync(fd);
      } finally {
        fs.closeSync(fd);
      }
      fs.renameSync(tmp, this.file);
      this.dirty = false;
      return true;
    } catch (err) {
      this.log(`store: could not write ${this.file}: ${err.message}`);
      try { fs.rmSync(tmp, { force: true }); } catch { /* ignore */ }
      return false;
    }
  }
}

function validKey(k) {
  return typeof k === 'string' && k.length > 0 && k.length <= MAX_KEY;
}

module.exports = { KVStore, STORE_FILE: FILE, MAX_VALUE, MAX_TOTAL };
