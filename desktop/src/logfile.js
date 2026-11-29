'use strict';
// A small rotating log file: <dir>/<name>, rolled over to <name>.1, <name>.2 ... once
// it passes maxBytes. The engine's output, the shell's own notes and errors from the
// game page all go here, so a tester can send it ("Settings -> Open log folder").
// Synchronous appends (a few lines a minute; never on a hot path). No Electron
// imports, so it is unit-testable.

const fs = require('node:fs');
const path = require('node:path');

const MAX_BYTES = 1024 * 1024; // 1 MB per file
const KEEP = 2; // engine.log plus engine.log.1 and engine.log.2
const MAX_LINE = 4000;

class RotatingLog {
  /** @param {{dir: string, name?: string, maxBytes?: number, keep?: number, now?: () => Date}} opts */
  constructor(opts) {
    this.dir = opts.dir;
    this.file = path.join(opts.dir, opts.name || 'engine.log');
    this.maxBytes = opts.maxBytes ?? MAX_BYTES;
    this.keep = opts.keep ?? KEEP;
    this.now = opts.now || (() => new Date());
    this.size = -1; // unknown until the first write
    this.broken = false;
  }

  /** Append one line, prefixed with the time and a source tag ("engine", "shell", "client"). */
  write(source, line) {
    if (this.broken) return false;
    const text = String(line).replace(/\r?\n$/, '').slice(0, MAX_LINE);
    const entry = `${this.now().toISOString()} [${source}] ${text}\n`;
    try {
      if (this.size < 0) {
        fs.mkdirSync(this.dir, { recursive: true });
        try { this.size = fs.statSync(this.file).size; } catch { this.size = 0; }
      }
      if (this.size + Buffer.byteLength(entry) > this.maxBytes && this.size > 0) this.rotate();
      fs.appendFileSync(this.file, entry);
      this.size += Buffer.byteLength(entry);
      return true;
    } catch {
      // A read-only or full disk must never take the game down: stop logging quietly.
      this.broken = true;
      return false;
    }
  }

  /** engine.log -> engine.log.1 -> engine.log.2 (the oldest is dropped). */
  rotate() {
    for (let i = this.keep; i >= 1; i--) {
      const from = i === 1 ? this.file : `${this.file}.${i - 1}`;
      const to = `${this.file}.${i}`;
      try { fs.renameSync(from, to); } catch { /* missing: fine */ }
    }
    this.size = 0;
  }
}

module.exports = { RotatingLog, LOG_MAX_BYTES: MAX_BYTES, LOG_KEEP: KEEP };
