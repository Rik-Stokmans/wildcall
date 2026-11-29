// Keyboard / mouse input. Translates physical keys into named actions (the table below
// is the pinned control scheme — docs/contract.md §Controls), tracks held state, and
// manages pointer lock. Gameplay input is only delivered while state.mode === 'play'.
//
// Bus events:
//   'action:<name>'      a bound key was pressed (gameplay actions only in 'play' mode;
//                        screen actions also in 'ui' mode)
//   'action-up:<name>'   it was released
//   'mouse:down' {button} / 'mouse:up' {button}     (play mode only; 0 = left, 2 = right)
//   'mouse:wheel' {dy}                               (play mode only)
//   'pointerlock' {locked}
//
// Pointer lock (phase 3): the mouse is captured again whenever play resumes because of a
// key press or a button click (closing a screen with J, E, Tab, Resume…), since those
// count as a user gesture. When it is not captured during play (e.g. the screen was
// closed with Esc, which is no gesture), a small cream "Click to look around" pill shows;
// the click that captures the mouse is then also delivered as a normal mouse:down (and
// its mouse:up), so a held right button still raises the tool.

export const KEYMAP = {
  // movement
  KeyW: 'forward', ArrowUp: 'forward',
  KeyS: 'back', ArrowDown: 'back',
  KeyA: 'left', ArrowLeft: 'left',
  KeyD: 'right', ArrowRight: 'right',
  ShiftLeft: 'run', ShiftRight: 'run',      // hold = run; double-tap and hold = sprint
  ControlLeft: 'crouch', KeyC: 'crouch',    // toggle
  Space: 'jump',
  KeyX: 'sit',                              // toggle: settle down and wait
  KeyZ: 'prone',                            // toggle: lie down flat; move to crawl
  // field actions
  KeyE: 'interact',                         // also opens the inventory when there is nothing to interact with
  KeyF: 'focus',                            // hold: focused listening
  KeyQ: 'follow',                           // follow one voice: the sound you are facing (again to let go)
  KeyT: 'identify',                         // open identification for the bird under observation
  KeyG: 'seed',                             // scatter seed mix (supply)
  KeyN: 'note',                             // jot a field note
  Digit1: 'tool-binoculars',
  Digit2: 'tool-camera',
  Digit3: 'tool-recorder',
  Digit4: 'tool-none', Backquote: 'tool-none',
  // screens (handled by core/ui.js)
  Tab: 'menu',
  KeyJ: 'journal',
  KeyM: 'map',
  KeyL: 'quests',
  KeyK: 'skills',
  KeyI: 'inventory',
  KeyO: 'collection',
  Escape: 'escape',
};

/** Actions that open screens; they also fire while a screen is open. */
export const SCREEN_ACTIONS = new Set(['menu', 'journal', 'map', 'quests', 'skills', 'inventory', 'collection', 'escape']);

/** How recent (ms) a key press or click must be for a resume to count as caused by it. */
export const GESTURE_WINDOW_MS = 1000;

/**
 * Pure: should play resuming re-capture the mouse? Only when the change to 'play' came
 * from a key press or a click a moment ago (browsers only allow pointer lock from a user
 * gesture), and not when the mouse is already captured or capture is disabled.
 */
export function shouldRelock({ mode, prev, locked, noLock, now, lastGesture, gestureKey }) {
  if (mode !== 'play' || noLock || locked) return false;
  if (prev !== 'ui' && prev !== 'mainmenu') return false;
  if (!(now - lastGesture <= GESTURE_WINDOW_MS)) return false;
  return gestureKey !== 'Escape'; // Esc is never a user activation: the request would only fail
}

/** Pure: show the "Click to look around" pill? */
export function showLookPill({ mode, locked, noLock }) {
  return mode === 'play' && !locked && !noLock;
}

export function createInput(bus, state, canvas) {
  const held = new Set();
  let dx = 0, dy = 0;
  let locked = false;
  let dragging = false;
  // ?nolock=1 disables pointer lock: hold the left mouse button and drag to look.
  const noLock = new URLSearchParams(location.search).has('nolock');
  // The last key press / click anywhere (capture phase, before any handler runs).
  let lastGesture = -Infinity;
  let gestureKey = '';
  const now = () => (typeof performance !== 'undefined' ? performance.now() : Date.now());
  window.addEventListener('keydown', (e) => { lastGesture = now(); gestureKey = e.code || e.key || ''; }, true);
  window.addEventListener('mousedown', () => { lastGesture = now(); gestureKey = ''; }, true);
  window.addEventListener('click', () => { lastGesture = now(); gestureKey = ''; }, true);
  // A button pressed to capture the mouse, delivered once the capture succeeds.
  let pending = null; // {button, shift, at}
  let lastRequest = -Infinity;

  const typing = (e) => {
    const t = e.target;
    return t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable);
  };

  window.addEventListener('keydown', (e) => {
    if (typing(e)) { if (e.code === 'Escape') e.target.blur(); return; }
    const action = KEYMAP[e.code];
    if (!action) return;
    if (e.code === 'Tab' || e.code === 'Space' || e.code.startsWith('Arrow')) e.preventDefault();
    if (e.repeat) return;
    const isScreen = SCREEN_ACTIONS.has(action);
    if (state.mode === 'play' || (isScreen && (state.mode === 'ui' || state.mode === 'mainmenu'))) {
      if (state.mode === 'play') held.add(action);
      bus.emit('action:' + action, { code: e.code });
    } else if (state.mode === 'ui' && action === 'interact') {
      // E also closes the inventory it opened (see core/ui.js); gameplay never sees this.
      bus.emit('ui:key', { action, code: e.code });
    }
  });
  window.addEventListener('keyup', (e) => {
    const action = KEYMAP[e.code];
    if (!action) return;
    if (held.delete(action)) bus.emit('action-up:' + action, { code: e.code });
  });
  window.addEventListener('blur', () => releaseAll());

  function releaseAll() {
    for (const a of [...held]) { held.delete(a); bus.emit('action-up:' + a, {}); }
    dragging = false;
  }
  bus.on('mode', ({ mode, prev }) => {
    if (mode !== 'play') {
      releaseAll();
      pending = null;
      if (document.pointerLockElement) document.exitPointerLock();
    } else if (shouldRelock({ mode, prev, locked, noLock, now: now(), lastGesture, gestureKey })) {
      input.lock();
    }
    updatePill();
  });

  canvas.addEventListener('contextmenu', (e) => e.preventDefault());
  canvas.addEventListener('mousedown', (e) => {
    if (state.mode !== 'play') return;
    if (!noLock && !locked) {
      // This click captures the mouse; once that succeeds it is delivered as a normal
      // press too (see 'pointerlockchange'), unless it was released before.
      pending = { button: e.button, shift: e.shiftKey, at: now() };
      input.lock();
      return;
    }
    if (noLock && e.button === 0 && !e.shiftKey) dragging = true;
    bus.emit('mouse:down', { button: e.button, shift: e.shiftKey });
  });
  window.addEventListener('mouseup', (e) => {
    dragging = false;
    if (pending && pending.button === e.button) { pending = null; return; } // never delivered: no up either
    if (state.mode === 'play') bus.emit('mouse:up', { button: e.button });
  });
  window.addEventListener('mousemove', (e) => {
    if (state.mode !== 'play') return;
    if (locked || dragging) { dx += e.movementX; dy += e.movementY; }
  });
  canvas.addEventListener('wheel', (e) => {
    if (state.mode !== 'play') return;
    e.preventDefault();
    bus.emit('mouse:wheel', { dy: e.deltaY });
  }, { passive: false });
  document.addEventListener('pointerlockchange', () => {
    locked = document.pointerLockElement === canvas;
    lastRequest = -Infinity;
    bus.emit('pointerlock', { locked });
    const p = pending;
    pending = null;
    if (locked && p && state.mode === 'play' && now() - p.at < 2000) {
      bus.emit('mouse:down', { button: p.button, shift: p.shift });
    }
    updatePill();
  });
  document.addEventListener('pointerlockerror', () => { pending = null; lastRequest = -Infinity; updatePill(); });

  // "Click to look around": a small cream pill while playing without a captured mouse.
  // Shown after a short delay so a re-capture in progress never flashes it.
  let pill = null;
  let pillTimer = 0;
  function updatePill() {
    if (typeof document === 'undefined' || !document.body) return;
    const want = showLookPill({ mode: state.mode, locked, noLock });
    if (!pill && want) {
      pill = document.createElement('div');
      pill.id = 'look-pill';
      pill.className = 'look-pill';
      pill.setAttribute('role', 'status');
      pill.textContent = 'Click to look around';
      pill.hidden = true;
      document.body.appendChild(pill);
    }
    clearTimeout(pillTimer);
    if (!pill) return;
    if (!want) { pill.hidden = true; return; }
    pillTimer = setTimeout(() => {
      if (pill) pill.hidden = !showLookPill({ mode: state.mode, locked, noLock });
    }, 350);
  }

  const input = {
    noLock,
    get locked() { return locked; },
    /** Is the "Click to look around" pill showing? */
    get pillShown() { return !!(pill && !pill.hidden); },
    /** Is a gameplay action currently held? e.g. input.isDown('forward') */
    isDown(action) { return held.has(action); },
    /** Mouse movement since the last call, in pixels: {dx, dy}. Call once per frame. */
    consumeMouse() { const m = { dx, dy }; dx = 0; dy = 0; return m; },
    lock() {
      if (noLock || locked) return;
      // One request at a time: a second one while the first is in flight only errors.
      const t = now();
      if (t - lastRequest < 400) return;
      lastRequest = t;
      try { const p = canvas.requestPointerLock(); if (p && p.catch) p.catch(() => {}); } catch { /* ignore */ }
    },
    unlock() { if (document.pointerLockElement) document.exitPointerLock(); },
    /** Human label for an action's primary key, for prompts: keyLabel('interact') → "E". */
    keyLabel(action) {
      for (const [code, a] of Object.entries(KEYMAP)) {
        if (a !== action) continue;
        if (code.startsWith('Key')) return code.slice(3);
        if (code.startsWith('Digit')) return code.slice(5);
        return ({ ShiftLeft: 'Shift', ControlLeft: 'Ctrl', Space: 'Space', Tab: 'Tab', Escape: 'Esc', Backquote: '`' })[code] || code;
      }
      return '';
    },
  };
  return input;
}
