// [P8] Unit tests of the shell's log file and remembered window (no Electron needed).
import { createRequire } from 'node:module';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';

const require = createRequire(import.meta.url);
const { RotatingLog } = require('../src/logfile.js');
const ws = require('../src/window-state.js');
const { Engine } = require('../src/engine.js');

const tmp = () => fs.mkdtempSync(path.join(os.tmpdir(), 'wildcall-shell-'));

test('log lines are appended with time and source', () => {
  const dir = tmp();
  const log = new RotatingLog({ dir: path.join(dir, 'logs'), now: () => new Date('2026-01-02T03:04:05Z') });
  assert.equal(log.write('engine', 'hello\n'), true);
  log.write('client', 'error: boom');
  const text = fs.readFileSync(path.join(dir, 'logs', 'engine.log'), 'utf8');
  assert.equal(text, '2026-01-02T03:04:05.000Z [engine] hello\n2026-01-02T03:04:05.000Z [client] error: boom\n');
  fs.rmSync(dir, { recursive: true, force: true });
});

test('the log rotates at its size limit and keeps two old files', () => {
  const dir = tmp();
  const log = new RotatingLog({ dir, maxBytes: 200, keep: 2 });
  for (let i = 0; i < 40; i++) log.write('engine', `line ${i} ${'x'.repeat(40)}`);
  const files = fs.readdirSync(dir).sort();
  assert.deepEqual(files, ['engine.log', 'engine.log.1', 'engine.log.2']);
  for (const f of files) assert.ok(fs.statSync(path.join(dir, f)).size <= 200, `${f} too big`);
  assert.match(fs.readFileSync(path.join(dir, 'engine.log'), 'utf8'), /line 39/);
  // A new log object on the same folder (a relaunch) continues the same file.
  const again = new RotatingLog({ dir, maxBytes: 200, keep: 2 });
  again.write('shell', 'relaunched');
  assert.match(fs.readFileSync(path.join(dir, 'engine.log'), 'utf8'), /relaunched/);
  fs.rmSync(dir, { recursive: true, force: true });
});

test('a log that cannot be written goes quiet instead of throwing', () => {
  const dir = tmp();
  const blocker = path.join(dir, 'file');
  fs.writeFileSync(blocker, 'x');
  const log = new RotatingLog({ dir: path.join(blocker, 'logs') }); // a file where a folder should be
  assert.equal(log.write('engine', 'x'), false);
  assert.equal(log.write('engine', 'y'), false);
  fs.rmSync(dir, { recursive: true, force: true });
});

test('the engine supervisor writes every output line to the log', () => {
  const lines = [];
  const e = new Engine({ base: ['x'], saveDir: '/s', log: { write: (src, l) => lines.push(`${src}:${l}`) } });
  e.pushLine('wildcall: save dir /s');
  assert.deepEqual(lines, ['engine:wildcall: save dir /s']);
  assert.equal(e.output(), 'wildcall: save dir /s');
});

test('window bounds: defaults, restore, off-screen and too-small windows', () => {
  const screen = [{ x: 0, y: 0, width: 1920, height: 1080 }];
  assert.deepEqual(ws.restoreBounds(null, screen), { width: 1440, height: 900, fullscreen: false });
  assert.deepEqual(ws.restoreBounds({ x: 100, y: 50, width: 1280, height: 800, fullscreen: true }, screen),
    { x: 100, y: 50, width: 1280, height: 800, fullscreen: true });
  // The monitor it was on is gone: keep the size, let the system place it.
  assert.deepEqual(ws.restoreBounds({ x: 3000, y: 50, width: 1280, height: 800 }, screen), { width: 1280, height: 800, fullscreen: false });
  // Never smaller than the minimum, never bigger than its screen.
  assert.deepEqual(ws.restoreBounds({ x: 0, y: 0, width: 300, height: 200 }, screen), { x: 0, y: 0, width: 1024, height: 640, fullscreen: false });
  assert.deepEqual(ws.restoreBounds({ x: 0, y: 0, width: 5000, height: 4000 }, screen), { x: 0, y: 0, width: 1920, height: 1080, fullscreen: false });
  // Garbage is ignored.
  assert.deepEqual(ws.restoreBounds({ x: 'a', width: NaN }, screen), { width: 1440, height: 900, fullscreen: false });
});

test('window state survives a relaunch through window.json', () => {
  const dir = tmp();
  assert.equal(ws.load(dir), null);
  assert.equal(ws.save(dir, ws.snapshot({ x: 10, y: 20, width: 1300, height: 820 }, true)), true);
  assert.deepEqual(ws.load(dir), { x: 10, y: 20, width: 1300, height: 820, fullscreen: true });
  fs.writeFileSync(path.join(dir, 'window.json'), '{broken');
  assert.equal(ws.load(dir), null);
  fs.rmSync(dir, { recursive: true, force: true });
});
