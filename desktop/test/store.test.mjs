// Unit tests of the desktop key-value store behind window.wildcallDesktop.store.
import { createRequire } from 'node:module';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';

const require = createRequire(import.meta.url);
const { KVStore, MAX_VALUE } = require('../src/store.js');

const tmp = () => fs.mkdtempSync(path.join(os.tmpdir(), 'wildcall-kv-'));

test('values survive a new store on the same folder (a relaunch)', () => {
  const dir = tmp();
  const a = new KVStore({ dir, delayMs: 5 });
  assert.equal(a.get('machine/settings'), null);
  assert.equal(a.set('machine/settings', '{"fov":95}'), true);
  assert.equal(a.set('adventure:x/wildcall.waypoints.1', '{"v":1}'), true);
  assert.equal(a.get('machine/settings'), '{"fov":95}');
  assert.equal(a.flush(), true);
  const b = new KVStore({ dir });
  assert.equal(b.get('machine/settings'), '{"fov":95}');
  assert.deepEqual(b.keys().sort(), ['adventure:x/wildcall.waypoints.1', 'machine/settings']);
  assert.equal(b.remove('machine/settings'), true);
  b.flush();
  assert.equal(new KVStore({ dir }).get('machine/settings'), null);
  assert.equal(fs.existsSync(path.join(dir, 'store.json.tmp')), false);
  fs.rmSync(dir, { recursive: true, force: true });
});

test('writes reach the disk on their own after a short delay', async () => {
  const dir = tmp();
  const a = new KVStore({ dir, delayMs: 10 });
  a.set('k', 'v');
  await new Promise((r) => setTimeout(r, 60));
  assert.equal(JSON.parse(fs.readFileSync(path.join(dir, 'store.json'), 'utf8')).data.k, 'v');
  fs.rmSync(dir, { recursive: true, force: true });
});

test('bad keys and values are refused; an unreadable file is kept aside', () => {
  const dir = tmp();
  fs.writeFileSync(path.join(dir, 'store.json'), '{broken');
  const logs = [];
  const a = new KVStore({ dir, log: (m) => logs.push(m) });
  assert.deepEqual(a.keys(), []);
  assert.equal(logs.length, 1);
  assert.ok(fs.readdirSync(dir).some((f) => f.startsWith('store.corrupt-')));
  assert.equal(a.set('', 'x'), false);
  assert.equal(a.set('k', 42), false);
  assert.equal(a.set('k'.repeat(600), 'x'), false);
  assert.equal(a.set('big', 'x'.repeat(MAX_VALUE + 1)), false);
  assert.equal(a.get(undefined), null);
  assert.equal(a.remove('nope'), false);
  fs.rmSync(dir, { recursive: true, force: true });
});
