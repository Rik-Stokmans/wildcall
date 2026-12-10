'use strict';
// Sandboxed preload: the only bridge between the game page and the shell.
const { contextBridge, ipcRenderer } = require('electron');

const versionArg = process.argv.find((a) => a.startsWith('--wildcall-version='));

contextBridge.exposeInMainWorld('wildcallDesktop', {
  quit: () => {
    ipcRenderer.send('wildcall:quit');
  },
  toggleFullscreen: () => {
    ipcRenderer.send('wildcall:toggle-fullscreen');
  },
  isFullscreen: () => ipcRenderer.invoke('wildcall:is-fullscreen'),
  platform: process.platform,
  // [P8] One line into <userData>/logs/engine.log (level 'error' | 'warn' | 'info'),
  // and the log folder opened in the system file browser (Settings -> Game).
  log: (level, message) => {
    ipcRenderer.send('wildcall:log', String(level), String(message).slice(0, 4000));
  },
  openLogs: () => ipcRenderer.invoke('wildcall:open-logs'),
  version: versionArg ? versionArg.slice('--wildcall-version='.length) : '0.0.0',
  // [foundation] Persistent key-value store in <userData>/store.json (desktop/src/store.js),
  // synchronous so the page can read its settings before it draws. Strings only; the
  // client's ctx.store (web/js/core/store.js) keeps JSON text in it.
  store: {
    get: (key) => ipcRenderer.sendSync('wildcall:store-get', String(key)),
    set: (key, value) => ipcRenderer.sendSync('wildcall:store-set', String(key), String(value)),
    remove: (key) => ipcRenderer.sendSync('wildcall:store-remove', String(key)),
    keys: () => ipcRenderer.sendSync('wildcall:store-keys'),
  },
  // [MP] Remembered server passwords, only when the player ticks "Remember password on
  // this computer": encrypted with the OS keychain (safeStorage) into
  // <userData>/secrets.json (desktop/src/secrets.js). Keys 'link:<host:port>'.
  // available is false when this computer cannot keep them safely: then nothing is kept.
  secrets: {
    available: ipcRenderer.sendSync('wildcall:secret-available') === true,
    get: (key) => ipcRenderer.sendSync('wildcall:secret-get', String(key)),
    set: (key, value) => ipcRenderer.sendSync('wildcall:secret-set', String(key), String(value)) === true,
    remove: (key) => ipcRenderer.sendSync('wildcall:secret-remove', String(key)) === true,
  },
});
