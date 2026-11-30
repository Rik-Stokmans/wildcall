// Screen manager. Screens (full-screen or modal UI) register themselves by name and
// are opened/closed through here so that game mode, pointer lock and the Escape key
// behave consistently. Screen names are pinned in docs/contract.md §Screens.
//
//   ctx.ui.register('journal', {
//     root,                 // HTMLElement with class "screen" (already appended to #screens, hidden)
//     open(data) {},        // populate + show; called every time it is opened
//     close() {},           // optional cleanup
//     overlay: false,       // true = stacks on top of the current screen instead of replacing it
//     closable: true,       // false = Escape does not close it (main menu, forced dialogs)
//   });
//   ctx.ui.open('journal', { section: 'species' });
//   ctx.ui.close();         // close the top screen
//
// Bus events (guaranteed for every screen, phase 3):
//   'ui:open'  {name, data}        after a screen is shown (also when an open screen is
//                                  brought back to the top)
//   'ui:close' {name, anyOpen}     after a screen is hidden; anyOpen = ui.isOpen() now.
//                                  When one screen replaces another, the new one is already
//                                  on the stack while the old one closes, so anyOpen stays
//                                  true and ui.isOpen() never blinks false in between.
// ui.isOpen() is true while any screen, or any modal held with ui.hold() (the kit's
// confirmDialog), is open. Toasts are held while it is true (P6).
import { SCREEN_ACTIONS } from './input.js';

// action → [screen name, data]
const ACTION_SCREENS = {
  menu: ['menu', { tab: 'character' }],
  skills: ['menu', { tab: 'skills' }],
  inventory: ['menu', { tab: 'inventory' }],
  journal: ['journal', {}],
  map: ['map', {}],
  quests: ['quests', {}],
  collection: ['collection', {}],
};

/** [R7] Milliseconds without any prompt before E opens the pack instead. */
export const PACK_AFTER_PROMPT_MS = 400;

/** [R7] Pure: does E open the pack? Only with no prompt now and none for a moment. */
export function packOnInteract({ target, promptGoneAt, now }) {
  if (target) return false;
  return !(now - promptGoneAt < PACK_AFTER_PROMPT_MS);
}

export function createUI(bus, state, input) {
  const screens = new Map();
  const stack = []; // open screen names, bottom → top
  const host = document.getElementById('screens');

  function sync() {
    if (state.mode === 'boot') return;
    if (stack.length === 0) {
      if (state.mode !== 'play') state.setMode('play');
    } else if (stack[0] === 'mainmenu') {
      state.setMode('mainmenu');
    } else {
      state.setMode('ui');
    }
  }

  // Modals that are not screens (the kit's confirmDialog) but must count as open.
  const holds = new Map(); // name → count

  function hide(name) {
    const s = screens.get(name);
    if (!s) return;
    if (s.root) s.root.hidden = true;
    try { s.close?.(); } catch (err) { console.error(`[ui] ${name}.close threw`, err); }
    bus.emit('ui:close', { name, anyOpen: ui.isOpen() });
  }

  const ui = {
    register(name, def) {
      if (def.root) {
        def.root.classList.add('screen');
        def.root.hidden = true;
        if (!def.root.parentNode) host.appendChild(def.root);
      }
      screens.set(name, { closable: true, overlay: false, ...def });
    },
    has(name) { return screens.has(name); },
    /** Is the named screen open, or (no name) any screen or held modal? */
    isOpen(name) { return name ? stack.includes(name) || holds.has(name) : stack.length > 0 || holds.size > 0; },
    /**
     * Count a modal that is not a registered screen as open (e.g. kit confirmDialog):
     * emits 'ui:open' {name}; returns a release function that emits 'ui:close'. Does not
     * change the game mode.
     */
    hold(name) {
      holds.set(name, (holds.get(name) || 0) + 1);
      bus.emit('ui:open', { name, data: {}, held: true });
      let done = false;
      return () => {
        if (done) return;
        done = true;
        const n = (holds.get(name) || 1) - 1;
        if (n > 0) holds.set(name, n); else holds.delete(name);
        bus.emit('ui:close', { name, anyOpen: ui.isOpen(), held: true });
      };
    },
    get top() { return stack[stack.length - 1] || null; },

    open(name, data = {}) {
      const s = screens.get(name);
      if (!s) { console.warn(`[ui] unknown screen "${name}"`); return false; }
      const at = stack.indexOf(name);
      const replaced = [];
      if (at >= 0) stack.splice(at, 1);
      else if (!s.overlay) {
        // A normal screen replaces whatever is open — except the title screen, which
        // stays underneath so that closing the screen returns to it.
        while (stack.length && !(stack.length === 1 && stack[0] === 'mainmenu' && name !== 'mainmenu')) replaced.push(stack.pop());
      }
      // The new screen is on the stack before the replaced ones close, so ui.isOpen()
      // stays true through their 'ui:close' events.
      stack.push(name);
      for (const r of replaced) hide(r);
      if (s.root) s.root.hidden = false;
      sync();
      try { s.open?.(data); } catch (err) { console.error(`[ui] ${name}.open threw`, err); }
      bus.emit('ui:open', { name, data });
      return true;
    },
    /** Close a named screen, or the top one. */
    close(name) {
      const target = name || ui.top;
      const at = stack.indexOf(target);
      if (at < 0) return;
      stack.splice(at, 1);
      hide(target);
      sync();
    },
    closeAll() { while (stack.length) hide(stack.pop()); sync(); },
    toggle(name, data) { if (ui.isOpen(name)) ui.close(name); else ui.open(name, data); },
  };

  for (const action of SCREEN_ACTIONS) {
    bus.on('action:' + action, () => {
      if (state.mode === 'boot') return;
      if (action === 'escape') {
        const top = screens.get(ui.top);
        if (top) { if (top.closable) ui.close(); }
        else ui.open('menu', { tab: 'character' });
        return;
      }
      if (state.mode === 'mainmenu' && ui.top === 'mainmenu') return;
      const top = screens.get(ui.top);
      if (top && !top.closable) return;
      const [name, data] = ACTION_SCREENS[action];
      // Pressing the same key again closes the screen it opened.
      if (ui.top === name && !(name === 'menu' && data.tab !== lastMenuTab)) { ui.close(name); return; }
      lastMenuTab = data.tab;
      ui.open(name, data);
    });
  }
  let lastMenuTab = null;

  // E interacts with whatever is in front of the player; with nothing there it opens the
  // inventory, and pressing it again closes it. [R7] E means one thing at a time: while a
  // prompt is on screen E performs it (player/controller.js), and the pack opens only
  // when no prompt has been visible for PACK_AFTER_PROMPT_MS, so a prompt that blinked
  // off a moment ago never turns E into "open the pack".
  let interactTarget = null;
  let promptGoneAt = -Infinity;
  bus.on('interact:target', (t) => {
    if (interactTarget && !t) promptGoneAt = performance.now();
    interactTarget = t || null;
  });
  bus.on('action:interact', () => {
    if (state.mode !== 'play' || !screens.has('menu')) return;
    if (!packOnInteract({ target: interactTarget, promptGoneAt, now: performance.now() })) return;
    lastMenuTab = 'inventory';
    ui.open('menu', { tab: 'inventory' });
  });
  bus.on('ui:key', ({ action }) => {
    if (action === 'interact' && ui.top === 'menu') ui.close('menu');
  });

  // Losing pointer lock during play (the browser's own Esc) pauses into the menu.
  bus.on('pointerlock', ({ locked }) => {
    if (!locked && !input.noLock && state.mode === 'play' && screens.has('menu')) {
      ui.open('menu', { tab: 'character' });
    }
  });

  return ui;
}
