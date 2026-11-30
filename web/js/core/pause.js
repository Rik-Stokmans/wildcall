// [R7] The world holds still while a blocking screen is open (Phase 3 round 8, decision
// a): dialogue, rewards and rank-up, identification, the Esc/Tab menu, the journal, the
// map, the quest log, the shop, the cabin stations, cooking and every kit confirm. This
// is a single-player game: reading Mara's lines must not cost the morning.
//
// The client asks the engine with {t: 'pause', d: {paused, screen}} (internal/game/
// pause.go). While a screen stays open the request is repeated every few seconds; the
// engine lets a pause that is not renewed lapse after 90 s (long enough for a hidden window whose timers the
// browser slows to once a minute), and every check here also
// re-reads the real state, so the game can never stay paused with no screen open.
// The title screen (and screens opened over it before play) never pause: the engine's
// clock does not run there anyway, and the birds keep singing behind the menu.

/** Seconds between repeats of a pause request while a screen stays open. */
export const PAUSE_RENEW_S = 4;

/**
 * Pure: should the world be paused?
 * @param {{mode: string, anyOpen: boolean, playing: boolean}} s
 *   mode     state.mode ('boot' | 'mainmenu' | 'play' | 'ui')
 *   anyOpen  ui.isOpen(): a screen or a held modal is open
 *   playing  the player has entered the world (game:start)
 */
export function wantPause({ mode, anyOpen, playing }) {
  if (!playing) return false;
  if (mode === 'ui') return true;                 // a screen over the world
  return mode === 'play' && !!anyOpen;           // a held modal (kit confirm) during play
}

/**
 * Pure: what to send now, or null. `last` is the last request sent ({paused, at}) or
 * null; `now` in seconds.
 */
export function pauseMessage(want, last, now, renew = PAUSE_RENEW_S) {
  if (!last || last.paused !== want) return { paused: want };
  if (want && now - last.at >= renew) return { paused: true }; // keep the lease alive
  return null;
}

/**
 * Wires the pause to the screens. Returns {get paused(), sync()}.
 * @param {{bus, state, ui, net, now?: () => number}} deps
 */
export function createPause({ bus, state, ui, net, now = () => performance.now() / 1000 }) {
  let playing = false;
  let last = null; // {paused, at}
  let screen = '';

  function sync() {
    if (!state.welcome || state.mode === 'boot') return;
    const want = wantPause({ mode: state.mode, anyOpen: ui.isOpen(), playing });
    const t = now();
    const msg = pauseMessage(want, last, t);
    if (!msg) return;
    // Nothing was ever paused and nothing needs to be: stay quiet.
    if (!last && !want) { last = { paused: false, at: t }; return; }
    last = { paused: msg.paused, at: t };
    try { net.send('pause', msg.paused ? { paused: true, screen: screen || ui.top || '' } : { paused: false }); } catch { /* not connected */ }
    bus.emit('pause', { paused: msg.paused });
  }

  bus.on('game:start', () => { playing = true; sync(); });
  bus.on('ui:open', (e) => { screen = e?.name || screen; sync(); });
  bus.on('ui:close', () => { screen = ui.top || ''; sync(); });
  bus.on('mode', () => sync());
  // A new connection (or New Adventure) starts unpaused on the engine side.
  bus.on('net:welcome', () => { last = null; });
  // Renew the lease and heal any missed transition, a few times a second at most.
  const timer = setInterval(sync, 1000);
  timer?.unref?.();

  return {
    get paused() { return !!last?.paused; },
    sync,
    dispose() { clearInterval(timer); },
  };
}
