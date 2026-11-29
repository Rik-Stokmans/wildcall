'use strict';
// Remembers the window: its size, position and fullscreen state, in
// <userData>/window.json. Pure helpers plus two tiny file functions; no Electron
// imports, so it is unit-testable.

const fs = require('node:fs');
const path = require('node:path');

const FILE = 'window.json';
const DEFAULT = Object.freeze({ width: 1440, height: 900 });
const MIN = Object.freeze({ width: 1024, height: 640 });

const num = (v) => typeof v === 'number' && Number.isFinite(v);

/**
 * Pure: the bounds to open the window with. `saved` is what was stored (or null),
 * `displays` the work areas of the connected screens [{x, y, width, height}].
 * A saved position is kept only when the window's top-left corner area is still on
 * a connected screen (a monitor may have been unplugged); the size is clamped to the
 * minimum and to that screen.
 * @returns {{width:number, height:number, x?:number, y?:number, fullscreen:boolean}}
 */
function restoreBounds(saved, displays) {
  const out = { width: DEFAULT.width, height: DEFAULT.height, fullscreen: false };
  if (!saved || typeof saved !== 'object') return out;
  out.fullscreen = saved.fullscreen === true;
  if (num(saved.width) && num(saved.height)) {
    out.width = Math.max(MIN.width, Math.round(saved.width));
    out.height = Math.max(MIN.height, Math.round(saved.height));
  }
  if (num(saved.x) && num(saved.y)) {
    const x = Math.round(saved.x), y = Math.round(saved.y);
    const screen = (displays || []).find((d) => x + 80 > d.x && x + 80 < d.x + d.width && y + 20 >= d.y && y + 20 < d.y + d.height);
    if (screen) {
      out.x = x;
      out.y = y;
      out.width = Math.min(out.width, Math.max(MIN.width, screen.width));
      out.height = Math.min(out.height, Math.max(MIN.height, screen.height));
    }
  }
  return out;
}

/** Pure: what to store for a window, from its normal (non-fullscreen) bounds. */
function snapshot(bounds, fullscreen) {
  if (!bounds) return null;
  return { x: bounds.x, y: bounds.y, width: bounds.width, height: bounds.height, fullscreen: !!fullscreen };
}

function load(dir) {
  try {
    return JSON.parse(fs.readFileSync(path.join(dir, FILE), 'utf8'));
  } catch {
    return null;
  }
}

function save(dir, state) {
  if (!state) return false;
  try {
    fs.mkdirSync(dir, { recursive: true });
    const file = path.join(dir, FILE);
    fs.writeFileSync(file + '.tmp', JSON.stringify(state));
    fs.renameSync(file + '.tmp', file);
    return true;
  } catch {
    return false;
  }
}

module.exports = { restoreBounds, snapshot, load, save, WINDOW_FILE: FILE, DEFAULT_SIZE: DEFAULT, MIN_SIZE: MIN };
