'use strict';
// Wildcall desktop shell (main process). See docs/contract.md §7.
//
// Environment (development and tests only):
//   WILDCALL_ENGINE_CMD   full command used instead of the bundled engine, e.g. "go run ./cmd/wildcall -dev"
//   WILDCALL_ENGINE_PATH  path to an engine binary used instead of the bundled one
//   WILDCALL_ENGINE_CWD   working directory for the above (default: repo root)
//   WILDCALL_USER_DATA    override the userData (and so save) directory
//   WILDCALL_SMOKE=1      hidden window, no dialogs, verify the page + preload bridge, then exit 0/1
//   WILDCALL_SMOKE_DEEP=1 with SMOKE: also wait until the game reaches its title screen (needs WebGL)
//   WILDCALL_SMOKE_JS     an async JS body evaluated in the page once it is up (with SMOKE_DEEP:
//                         once the game is); its JSON result is printed as "SMOKE_JS <json>" (tests only)

const { app, BrowserWindow, Menu, dialog, ipcMain, session, shell, screen, safeStorage } = require('electron');
const path = require('node:path');
const fs = require('node:fs');
const { Engine, tokenize } = require('./engine');
const { KVStore } = require('./store');
const { SecretStore } = require('./secrets'); // [MP] remembered server passwords
const { RotatingLog } = require('./logfile');
const windowState = require('./window-state');

const SMOKE = process.env.WILDCALL_SMOKE === '1';
const REPO_ROOT = path.resolve(__dirname, '..', '..');
const isMac = process.platform === 'darwin';

app.setName('Wildcall');
if (process.env.WILDCALL_USER_DATA) app.setPath('userData', process.env.WILDCALL_USER_DATA);

let engine = null;
let win = null;
let kv = null; // [foundation] <userData>/store.json behind window.wildcallDesktop.store
let secrets = null; // [MP] <userData>/secrets.json behind window.wildcallDesktop.secrets (safeStorage)
let engineOrigin = '';
let quitting = false;
let logDir = '';
let log = null; // <userData>/logs/engine.log: engine output, shell notes, page errors

/** A note from the shell itself in the log file (and on stderr for developers). */
function note(line) {
  try { log?.write('shell', line); } catch { /* never block on logging */ }
}

function openLogFolder() {
  if (!logDir) return Promise.resolve('no log folder yet');
  fs.mkdirSync(logDir, { recursive: true });
  if (SMOKE) {
    note('open log folder (smoke run: not opened)'); // tests never open a visible window
    return Promise.resolve('');
  }
  return shell.openPath(logDir);
}

function engineBase() {
  if (process.env.WILDCALL_ENGINE_CMD) return tokenize(process.env.WILDCALL_ENGINE_CMD);
  if (process.env.WILDCALL_ENGINE_PATH) return [process.env.WILDCALL_ENGINE_PATH];
  const exe = process.platform === 'win32' ? 'wildcall.exe' : 'wildcall';
  return [path.join(process.resourcesPath, 'bin', exe)];
}

function fail(title, detail) {
  note(`fail: ${title}: ${detail}`);
  if (SMOKE) {
    process.stderr.write(`SMOKE_FAIL ${title}\n${detail}\n`);
    shutdown(1);
    return;
  }
  // The dialog stays short: the whole engine output is in the log file.
  const lines = String(detail).split('\n');
  const short = lines.length > 12 ? [...lines.slice(0, 2), '…', ...lines.slice(-8)].join('\n') : String(detail);
  askWithLogs({ type: 'error', title: 'Wildcall', message: title, detail: short, buttons: ['Quit'] }).then(() => shutdown(1));
}

/**
 * A short native message with an extra "Open log folder" button that opens the folder
 * and asks again (so a tester can send the log, then choose). Resolves with the index
 * of the chosen button in `opts.buttons`.
 */
async function askWithLogs(opts) {
  const buttons = [...opts.buttons, 'Open log folder'];
  for (;;) {
    const parent = win && !win.isDestroyed() ? win : undefined;
    const { response } = await (parent
      ? dialog.showMessageBox(parent, { ...opts, buttons, defaultId: 0, cancelId: opts.buttons.length - 1, noLink: true })
      : dialog.showMessageBox({ ...opts, buttons, defaultId: 0, cancelId: opts.buttons.length - 1, noLink: true }));
    if (response !== buttons.length - 1) return response;
    await openLogFolder();
  }
}

/** The engine died while playing: say so calmly, offer a restart (the save is on disk). */
async function engineDied(code, signal) {
  note(`the engine stopped unexpectedly (${signal ? 'signal ' + signal : 'code ' + code})`);
  if (SMOKE) {
    fail('The Wildcall engine stopped unexpectedly', `It exited (${signal ? 'signal ' + signal : 'code ' + code}).\n\n${engine ? engine.output() : ''}`);
    return;
  }
  const choice = await askWithLogs({
    type: 'warning',
    title: 'Wildcall',
    message: 'Wildcall stopped unexpectedly.',
    detail: 'Your adventure is saved after every identification, hand-in and purchase, and every half minute. '
      + 'Restart to carry on. If it keeps happening, please send the files in the log folder.',
    buttons: ['Restart', 'Quit'],
  });
  if (choice === 0) {
    note('restarting after the engine stopped');
    app.relaunch();
  }
  shutdown(0);
}

/** Stop the engine (letting it save), then leave. Safe to call more than once. */
let shuttingDown = false;
function shutdown(code) {
  if (shuttingDown) return;
  shuttingDown = true;
  quitting = true;
  try { kv?.flush(); } catch { /* never block quitting */ }
  saveWindowState();
  const done = () => app.exit(code);
  if (engine) engine.stop().then(done, done);
  else done();
}

function installMenu() {
  if (!isMac) {
    Menu.setApplicationMenu(null);
    return;
  }
  Menu.setApplicationMenu(
    Menu.buildFromTemplate([
      { role: 'appMenu' },
      { role: 'editMenu' },
      { label: 'View', submenu: [{ role: 'togglefullscreen' }] },
      { role: 'windowMenu' },
    ]),
  );
}

/** Remember the window's size, place and fullscreen state (window.json). */
function saveWindowState() {
  if (SMOKE || !win || win.isDestroyed()) return;
  try { windowState.save(app.getPath('userData'), windowState.snapshot(win.getNormalBounds(), win.isFullScreen())); } catch { /* ignore */ }
}

function toggleFullscreen() {
  if (win && !win.isDestroyed()) win.setFullScreen(!win.isFullScreen());
}

function createWindow(url) {
  // Open where and how the player left it (size, position, fullscreen): window.json.
  const userData = app.getPath('userData');
  let displays = [];
  try { displays = screen.getAllDisplays().map((d) => d.workArea); } catch { /* headless */ }
  const restored = windowState.restoreBounds(windowState.load(userData), displays);
  win = new BrowserWindow({
    width: restored.width,
    height: restored.height,
    ...(restored.x !== undefined ? { x: restored.x, y: restored.y } : {}),
    minWidth: windowState.MIN_SIZE.width,
    minHeight: windowState.MIN_SIZE.height,
    backgroundColor: '#1c2a22',
    title: 'WILDCALL',
    show: false,
    autoHideMenuBar: true,
    webPreferences: {
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
      autoplayPolicy: 'no-user-gesture-required',
      backgroundThrottling: false,
      preload: path.join(__dirname, 'preload.js'),
      additionalArguments: [`--wildcall-version=${app.getVersion()}`],
    },
  });
  if (restored.fullscreen && !SMOKE) win.setFullScreen(true);
  win.on('close', saveWindowState);
  // Errors from the game page go to the log file as well (the packaged app has no devtools).
  win.webContents.on('console-message', (...args) => {
    const d = args[0] && typeof args[0] === 'object' && 'message' in args[0] ? args[0] : null;
    const level = d ? d.level : args[1];
    const message = d ? d.message : args[2];
    if (level === 'error' || level === 3) log?.write('client', `console error: ${message}`);
  });
  win.webContents.on('render-process-gone', (_e, details) => note(`the game page stopped: ${details?.reason} (${details?.exitCode})`));

  win.on('page-title-updated', (e) => e.preventDefault()); // keep the title "WILDCALL"
  win.once('ready-to-show', () => {
    if (!SMOKE) win.show();
  });
  win.on('closed', () => {
    win = null;
    shutdown(0); // closing the window quits on every platform, engine included
  });

  // F11 everywhere; Ctrl-Cmd-F comes from the macOS View menu role, so do not double-handle it.
  win.webContents.on('before-input-event', (event, input) => {
    if (input.type === 'keyDown' && input.key === 'F11') {
      event.preventDefault();
      toggleFullscreen();
    }
  });

  // Only the engine's own origin may be shown; nothing opens new windows.
  const allowed = (u) => {
    try {
      return new URL(u).origin === engineOrigin;
    } catch {
      return false;
    }
  };
  win.webContents.on('will-navigate', (e, u) => {
    if (!allowed(u)) e.preventDefault();
  });
  win.webContents.on('will-redirect', (e, u) => {
    if (!allowed(u)) e.preventDefault();
  });
  win.webContents.setWindowOpenHandler(() => ({ action: 'deny' }));

  if (SMOKE) {
    win.webContents.once('did-finish-load', async () => {
      try {
        const info = await win.webContents.executeJavaScript(
          `({title: document.title, body: document.body ? document.body.innerText : '',
             bridge: typeof window.wildcallDesktop,
             api: window.wildcallDesktop ? {
               quit: typeof window.wildcallDesktop.quit,
               toggleFullscreen: typeof window.wildcallDesktop.toggleFullscreen,
               isFullscreen: typeof window.wildcallDesktop.isFullscreen,
               platform: window.wildcallDesktop.platform,
               version: window.wildcallDesktop.version,
               store: window.wildcallDesktop.store ? typeof window.wildcallDesktop.store.get : 'none',
               log: typeof window.wildcallDesktop.log,
               openLogs: typeof window.wildcallDesktop.openLogs,
               node: typeof require} : null})`,
        );
        const fsState = await win.webContents.executeJavaScript('window.wildcallDesktop.isFullscreen()');
        if (info.bridge !== 'object' || info.api.quit !== 'function' || info.api.toggleFullscreen !== 'function' || info.api.store !== 'function' ||
            info.api.log !== 'function' || info.api.openLogs !== 'function' ||
            info.api.isFullscreen !== 'function' || typeof fsState !== 'boolean' || info.api.node !== 'undefined') {
          fail('Smoke: bridge wrong', JSON.stringify(info));
          return;
        }
        // The log file exists and holds the engine's output (Settings -> Open log folder).
        info.log = { dir: logDir, engineLog: fs.existsSync(path.join(logDir, 'engine.log')) };
        // WILDCALL_SMOKE_DEEP=1: also wait for the game itself to come up - the client
        // connected to the engine over its WebSocket, received the world and reached the
        // title screen. Needs WebGL; where there is none (some CI machines) the shallow
        // check stands and the result says so.
        if (process.env.WILDCALL_SMOKE_DEEP === '1') {
          const deep = await win.webContents.executeJavaScript(`(async () => {
            const gl = !!document.createElement('canvas').getContext('webgl2');
            const t0 = Date.now();
            let mode = 'none';
            while (Date.now() - t0 < 90000) {
              mode = (window.wildcall && window.wildcall.state && window.wildcall.state.mode) || 'none';
              if (mode === 'mainmenu' || mode === 'play') break;
              await new Promise((r) => setTimeout(r, 500));
            }
            const st = window.wildcall && window.wildcall.state;
            return { webgl2: gl, mode, seconds: Math.round((Date.now() - t0) / 100) / 10,
              species: st && st.species ? st.species.length : 0,
              chunks: window.wildcall && window.wildcall.world && window.wildcall.world.debug ? window.wildcall.world.debug.chunks : 0,
              bootText: (document.getElementById('boot-status') || {}).textContent || '' };
          })()`);
          info.deep = deep;
          if (deep.webgl2 && deep.mode !== 'mainmenu' && deep.mode !== 'play') {
            fail('Smoke: the game did not reach the title screen', JSON.stringify(deep));
            return;
          }
        }
        if (process.env.WILDCALL_SMOKE_JS) {
          const res = await win.webContents.executeJavaScript(`(async () => { ${process.env.WILDCALL_SMOKE_JS}\n })()`);
          process.stdout.write(`SMOKE_JS ${JSON.stringify(res === undefined ? null : res)}\n`);
        }
        process.stdout.write(`SMOKE_OK ${JSON.stringify(info)}\n`);
        shutdown(0);
      } catch (err) {
        fail('Smoke: page check threw', String(err));
      }
    });
  }
  win.webContents.on('did-fail-load', (_e, code, desc, u) => {
    fail('The game page could not be loaded', `${desc} (${code}) at ${u}\n\n${engine ? engine.output() : ''}`);
  });
  win.loadURL(url);
}

ipcMain.on('wildcall:quit', () => shutdown(0));
// [foundation] window.wildcallDesktop.store: synchronous, only for the game's own page.
const fromGamePage = (e) => {
  try { return !!win && e.sender === win.webContents && new URL(e.senderFrame ? e.senderFrame.url : e.sender.getURL()).origin === engineOrigin; } catch { return false; }
};
ipcMain.on('wildcall:store-get', (e, key) => { e.returnValue = kv && fromGamePage(e) ? kv.get(key) : null; });
ipcMain.on('wildcall:store-set', (e, key, value) => { e.returnValue = !!(kv && fromGamePage(e) && kv.set(key, value)); });
ipcMain.on('wildcall:store-remove', (e, key) => { e.returnValue = !!(kv && fromGamePage(e) && kv.remove(key)); });
ipcMain.on('wildcall:store-keys', (e) => { e.returnValue = kv && fromGamePage(e) ? kv.keys() : []; });
// [MP] window.wildcallDesktop.secrets: remembered server passwords, encrypted with
// safeStorage; synchronous, only for the game's own page, only keys 'link:<addr>'.
ipcMain.on('wildcall:secret-available', (e) => { e.returnValue = !!(secrets && fromGamePage(e) && secrets.available); });
ipcMain.on('wildcall:secret-get', (e, key) => { e.returnValue = secrets && fromGamePage(e) ? secrets.get(String(key)) : null; });
ipcMain.on('wildcall:secret-set', (e, key, value) => { e.returnValue = !!(secrets && fromGamePage(e) && secrets.set(String(key), String(value))); });
ipcMain.on('wildcall:secret-remove', (e, key) => { e.returnValue = !!(secrets && fromGamePage(e) && secrets.remove(String(key))); });
// [P8] window.wildcallDesktop.log / openLogs: the page's errors into engine.log, and
// "Settings -> Open log folder".
const LOG_LEVELS = new Set(['error', 'warn', 'info']);
ipcMain.on('wildcall:log', (e, level, message) => {
  if (!fromGamePage(e)) return;
  log?.write('client', `${LOG_LEVELS.has(level) ? level : 'info'}: ${String(message).slice(0, 4000)}`);
});
ipcMain.handle('wildcall:open-logs', async (e) => {
  if (!fromGamePage(e)) return false;
  const err = await openLogFolder();
  return !err;
});
ipcMain.on('wildcall:toggle-fullscreen', toggleFullscreen);
ipcMain.handle('wildcall:is-fullscreen', () => !!(win && !win.isDestroyed() && win.isFullScreen()));

async function boot() {
  const saveDir = app.getPath('userData');
  fs.mkdirSync(saveDir, { recursive: true });
  logDir = path.join(saveDir, 'logs');
  log = new RotatingLog({ dir: logDir, name: 'engine.log' });
  note(`Wildcall ${app.getVersion()} starting (${process.platform}-${process.arch}, Electron ${process.versions.electron})`);
  kv = new KVStore({ dir: saveDir, log: (m) => { process.stderr.write(m + '\n'); note(m); } });
  // [MP] Smoke runs never reach the OS keychain (it could ask for access in a window).
  secrets = new SecretStore({ dir: saveDir, crypto: SMOKE ? null : safeStorage, log: note });
  const usingOverride = process.env.WILDCALL_ENGINE_CMD || process.env.WILDCALL_ENGINE_PATH;
  engine = new Engine({
    base: engineBase(),
    saveDir,
    cwd: usingOverride ? process.env.WILDCALL_ENGINE_CWD || REPO_ROOT : undefined,
    log,
  });
  let url;
  try {
    url = await engine.start();
  } catch (err) {
    fail('Wildcall could not start', err.message);
    return;
  }
  engineOrigin = new URL(url).origin;
  engine.onExit = (code, signal) => {
    if (quitting) return;
    engineDied(code, signal);
  };
  // The game needs exactly two browser permissions, and only for its own page: capturing
  // the mouse for first-person look (pointer lock) and fullscreen. Everything else is denied.
  const GAME_PERMISSIONS = new Set(['pointerLock', 'fullscreen']);
  const fromGame = (wc, details) => {
    try { return new URL((details && details.requestingUrl) || wc.getURL()).origin === engineOrigin; } catch { return false; }
  };
  session.defaultSession.setPermissionRequestHandler((wc, perm, cb, details) => cb(GAME_PERMISSIONS.has(perm) && fromGame(wc, details)));
  session.defaultSession.setPermissionCheckHandler((wc, perm, origin) => GAME_PERMISSIONS.has(perm) && (origin === engineOrigin || (wc && fromGame(wc))));
  installMenu();
  createWindow(url);
}

if (!app.requestSingleInstanceLock()) {
  app.exit(0);
} else {
  app.on('second-instance', () => {
    if (win) {
      if (win.isMinimized()) win.restore();
      win.focus();
    }
  });
  app.on('window-all-closed', () => shutdown(0));
  app.on('before-quit', (e) => {
    if (!shuttingDown) {
      e.preventDefault();
      shutdown(0);
    }
  });
  for (const sig of ['SIGINT', 'SIGTERM']) process.on(sig, () => shutdown(0));
  app.whenReady().then(boot);
}
