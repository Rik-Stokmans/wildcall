'use strict';
// [MP] Remembered server passwords (window.wildcallDesktop.secrets), kept encrypted in
// <userData>/secrets.json (docs/contract.md MP.8). Only when the player ticks "Remember
// password on this computer"; never in store.json, never in the page's localStorage.
//
// Encryption is Electron's safeStorage (macOS Keychain, Windows DPAPI, Linux secret
// service), passed in as `crypto` so this file has no Electron import and is unit-tested
// with a stand-in. The keychain is touched only when a password is actually kept or
// read back: listing and removing never decrypt, and a key with nothing stored is
// answered without asking the keychain (a fresh ad-hoc-signed build would otherwise ask
// the player for keychain access at every start).
//
// Keys are 'link:<host:port>' only. Values are strings of at most 1 KiB. The file is
// written atomically (temporary file, fsync, rename) with mode 0600.

const fs = require('node:fs');
const path = require('node:path');

const FILE = 'secrets.json';
const MAX_VALUE = 1024;
const MAX_ENTRIES = 64;
const KEY_RE = /^link:[^\s]{1,300}$/;

class SecretStore {
  /**
   * @param {{dir: string, crypto: {isEncryptionAvailable(): boolean, encryptString(s: string): Buffer,
   *   decryptString(b: Buffer): string} | null, platform?: string, log?: (msg: string) => void}} opts
   */
  constructor(opts) {
    this.dir = opts.dir;
    this.file = path.join(opts.dir, FILE);
    this.crypto = opts.crypto || null;
    this.platform = opts.platform || process.platform;
    this.log = opts.log || (() => {});
    this.data = null; // Map key -> base64 ciphertext, loaded on first use
    this._available = null;
  }

  /**
   * Whether a password can be kept safely here. On macOS and Windows the OS keeps the
   * key (Keychain, DPAPI), so this is answered without touching it; on Linux it needs a
   * running secret service (safeStorage.isEncryptionAvailable()).
   */
  get available() {
    if (this._available === null) {
      let ok = false;
      const c = this.crypto;
      if (c && typeof c.encryptString === 'function' && typeof c.decryptString === 'function') {
        if (this.platform === 'darwin' || this.platform === 'win32') ok = true;
        else { try { ok = !!c.isEncryptionAvailable(); } catch { ok = false; } }
      }
      this._available = ok;
    }
    return this._available;
  }

  load() {
    if (this.data) return this.data;
    this.data = new Map();
    let raw;
    try { raw = fs.readFileSync(this.file, 'utf8'); } catch { return this.data; }
    try {
      const parsed = JSON.parse(raw);
      const entries = parsed && typeof parsed === 'object' && parsed.data && typeof parsed.data === 'object' ? parsed.data : null;
      if (!entries) throw new Error('no data object');
      for (const [k, v] of Object.entries(entries)) {
        if (KEY_RE.test(k) && typeof v === 'string' && v.length < 8192) this.data.set(k, v);
      }
    } catch (err) {
      const aside = path.join(this.dir, `secrets.corrupt-${Date.now()}.json`);
      try { fs.renameSync(this.file, aside); } catch { /* leave it */ }
      this.log(`secrets: ${this.file} could not be read (${err.message}); kept as ${aside}, starting empty`);
    }
    return this.data;
  }

  /** @returns {string|null} the kept value, or null (none, unavailable, or it no longer decrypts) */
  get(key) {
    if (!validKey(key) || !this.available) return null;
    const enc = this.load().get(key);
    if (!enc) return null;
    try {
      const v = this.crypto.decryptString(Buffer.from(enc, 'base64'));
      return typeof v === 'string' && v ? v : null;
    } catch (err) {
      this.log(`secrets: a kept password could not be read back (${err.message})`);
      return null;
    }
  }

  /** @returns {boolean} true when the value was encrypted and written */
  set(key, value) {
    if (!validKey(key) || typeof value !== 'string' || !value || value.length > MAX_VALUE || !this.available) return false;
    const data = this.load();
    if (!data.has(key) && data.size >= MAX_ENTRIES) return false;
    let enc;
    try {
      enc = Buffer.from(this.crypto.encryptString(value)).toString('base64');
    } catch (err) {
      this.log(`secrets: could not encrypt (${err.message})`);
      return false;
    }
    data.set(key, enc);
    return this.flush();
  }

  /** @returns {boolean} true when something was removed */
  remove(key) {
    if (!validKey(key)) return false;
    const data = this.load();
    if (!data.has(key)) return false;
    data.delete(key);
    this.flush();
    return true;
  }

  /** Write the file now (atomic; mode 0600). An empty store removes the file. */
  flush() {
    const data = this.load();
    const tmp = this.file + '.tmp';
    try {
      if (!data.size) {
        fs.rmSync(this.file, { force: true });
        return true;
      }
      fs.mkdirSync(this.dir, { recursive: true });
      const body = JSON.stringify({ v: 1, savedAt: new Date().toISOString(), data: Object.fromEntries(data) });
      const fd = fs.openSync(tmp, 'w', 0o600);
      try {
        fs.writeSync(fd, body);
        fs.fsyncSync(fd);
      } finally {
        fs.closeSync(fd);
      }
      fs.renameSync(tmp, this.file);
      try { fs.chmodSync(this.file, 0o600); } catch { /* Windows */ }
      return true;
    } catch (err) {
      this.log(`secrets: could not write ${this.file}: ${err.message}`);
      try { fs.rmSync(tmp, { force: true }); } catch { /* ignore */ }
      return false;
    }
  }
}

function validKey(k) {
  return typeof k === 'string' && KEY_RE.test(k);
}

module.exports = { SecretStore, SECRETS_FILE: FILE, MAX_SECRET: MAX_VALUE };
