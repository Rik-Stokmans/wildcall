// [MP] Unit tests of the remembered-password store behind window.wildcallDesktop.secrets
// (desktop/src/secrets.js), with a stand-in for Electron's safeStorage.
import { createRequire } from 'node:module';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';

const require = createRequire(import.meta.url);
const { SecretStore, MAX_SECRET } = require('../src/secrets.js');

const tmp = () => fs.mkdtempSync(path.join(os.tmpdir(), 'wildcall-secrets-'));

/** A stand-in for safeStorage: reversible, but the plain text never appears in the output. */
function fakeCrypto({ available = true } = {}) {
  const calls = { encrypt: 0, decrypt: 0, available: 0 };
  return {
    calls,
    isEncryptionAvailable() { calls.available++; return available; },
    encryptString(s) { calls.encrypt++; return Buffer.from('ENC:' + Buffer.from(s, 'utf8').toString('hex').split('').reverse().join('')); },
    decryptString(b) {
      calls.decrypt++;
      const t = b.toString();
      if (!t.startsWith('ENC:')) throw new Error('bad ciphertext');
      return Buffer.from(t.slice(4).split('').reverse().join(''), 'hex').toString('utf8');
    },
  };
}

test('a kept password survives a relaunch, encrypted, in a private file', () => {
  const dir = tmp();
  const a = new SecretStore({ dir, crypto: fakeCrypto(), platform: 'darwin' });
  assert.equal(a.available, true);
  assert.equal(a.get('link:riks.example.net:47800'), null);
  assert.equal(a.set('link:riks.example.net:47800', 'wren-oak-47'), true);
  assert.equal(a.get('link:riks.example.net:47800'), 'wren-oak-47');
  const file = path.join(dir, 'secrets.json');
  const text = fs.readFileSync(file, 'utf8');
  assert.doesNotMatch(text, /wren-oak-47/);
  if (process.platform !== 'win32') assert.equal(fs.statSync(file).mode & 0o777, 0o600);
  assert.equal(fs.existsSync(file + '.tmp'), false);
  const b = new SecretStore({ dir, crypto: fakeCrypto(), platform: 'darwin' });
  assert.equal(b.get('link:riks.example.net:47800'), 'wren-oak-47');
  assert.equal(b.remove('link:riks.example.net:47800'), true);
  assert.equal(b.remove('link:riks.example.net:47800'), false);
  assert.equal(new SecretStore({ dir, crypto: fakeCrypto(), platform: 'darwin' }).get('link:riks.example.net:47800'), null);
  assert.equal(fs.existsSync(file), false, 'an empty store leaves no file');
  fs.rmSync(dir, { recursive: true, force: true });
});

test('only link keys and sensible values are kept', () => {
  const dir = tmp();
  const s = new SecretStore({ dir, crypto: fakeCrypto(), platform: 'win32' });
  assert.equal(s.set('machine/settings', 'x'), false);
  assert.equal(s.set('link:', 'x'), false);
  assert.equal(s.set('link:a b', 'x'), false);
  assert.equal(s.set('link:a:1', ''), false);
  assert.equal(s.set('link:a:1', 42), false);
  assert.equal(s.set('link:a:1', 'x'.repeat(MAX_SECRET + 1)), false);
  assert.equal(s.get(undefined), null);
  assert.equal(s.remove('nope'), false);
  for (let i = 0; i < 64; i++) assert.equal(s.set(`link:h${i}:1`, 'pw'), true);
  assert.equal(s.set('link:one-too-many:1', 'pw'), false);
  assert.equal(s.set('link:h3:1', 'new'), true); // replacing is fine
  fs.rmSync(dir, { recursive: true, force: true });
});

test('the keychain is not asked when nothing is kept, and never on macOS/Windows to check availability', () => {
  const dir = tmp();
  const c = fakeCrypto();
  const s = new SecretStore({ dir, crypto: c, platform: 'darwin' });
  assert.equal(s.available, true);
  assert.equal(s.get('link:a:1'), null);
  assert.equal(s.remove('link:a:1'), false);
  assert.deepEqual(c.calls, { encrypt: 0, decrypt: 0, available: 0 });
  // Linux asks the secret service whether it can encrypt
  const l = new SecretStore({ dir, crypto: fakeCrypto({ available: false }), platform: 'linux' });
  assert.equal(l.available, false);
  assert.equal(l.set('link:a:1', 'pw'), false);
  assert.equal(l.get('link:a:1'), null);
  fs.rmSync(dir, { recursive: true, force: true });
});

test('without encryption nothing is kept; an unreadable file is set aside', () => {
  const dir = tmp();
  const none = new SecretStore({ dir, crypto: null, platform: 'darwin' });
  assert.equal(none.available, false);
  assert.equal(none.set('link:a:1', 'pw'), false);
  assert.equal(fs.existsSync(path.join(dir, 'secrets.json')), false);
  fs.writeFileSync(path.join(dir, 'secrets.json'), '{broken');
  const logs = [];
  const s = new SecretStore({ dir, crypto: fakeCrypto(), platform: 'darwin', log: (m) => logs.push(m) });
  assert.equal(s.get('link:a:1'), null);
  assert.equal(logs.length, 1);
  assert.ok(fs.readdirSync(dir).some((f) => f.startsWith('secrets.corrupt-')));
  // a value that no longer decrypts (a new keychain) reads as nothing kept
  fs.writeFileSync(path.join(dir, 'secrets.json'), JSON.stringify({ v: 1, data: { 'link:a:1': Buffer.from('garbage').toString('base64') } }));
  const t = new SecretStore({ dir, crypto: fakeCrypto(), platform: 'darwin', log: (m) => logs.push(m) });
  assert.equal(t.get('link:a:1'), null);
  fs.rmSync(dir, { recursive: true, force: true });
});
