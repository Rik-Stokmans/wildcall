// WILDCALL encounter module: the identification screen, NPC dialogue and the four
// "moment" overlays (rewards, rare item, region discovery, rank-up).
//
// Screens (names pinned in docs/contract.md §5.3): identify, dialog, rewards, rareitem,
// region, rankup. Server messages that open them: net:dialog, net:rewards, net:rareItem,
// net:region, net:rankUp. Several overlays arriving together are queued and shown one
// after another (OverlayQueue).
//
// Public API (ctx.encounter):
//   openIdentify(mysteryOrId?, extra?)  open the identification screen; with no argument it
//                                       uses what T identifies (tTarget): the bird watched
//                                       through an optic, else the voice being followed
//   tTarget()                           [R2] what T would identify right now (for the HUD)
//   showOverlay(name, data)             queue an overlay screen ('rewards'|'rareitem'|'region'|'rankup')
//   lastSighting                        latest net:sighting with a bird (or null)
import { createIdentify } from './identify.js';
import { createDialog } from './dialog.js';
import { createRewards } from './rewards.js';
import { createRareItem } from './rareitem.js';
import { createRegion } from './region.js';
import { createRankUp } from './rankup.js';
import { OverlayQueue, tTarget } from './logic.js';
import { installHeard } from './heard.js'; // [INT] what you heard, to play again

const OVERLAYS = new Set(['rewards', 'rareitem', 'region', 'rankup']);
/** Pause between queued overlays so each one lands on its own beat. */
const GAP_MS = 260;

export default {
  name: 'encounter',
  init(ctx) {
    const { bus, ui, state } = ctx;
    const guard = (what, fn) => { try { fn(); } catch (err) { console.error(`[encounter] ${what} failed`, err); } };

    guard('heard', () => installHeard(ctx)); // [INT] before the screens that play it back
    guard('identify', () => createIdentify(ctx));
    const dialog = (() => { try { return createDialog(ctx); } catch (err) { console.error('[encounter] dialog failed', err); return null; } })();
    guard('rewards', () => createRewards(ctx));
    guard('rareitem', () => createRareItem(ctx));
    guard('region', () => createRegion(ctx));
    guard('rankup', () => createRankUp(ctx));

    /* ---- overlay queue --------------------------------------------------- */
    const queue = new OverlayQueue();
    let timer = 0;

    function present(entry) {
      if (!entry) return;
      if (!ui.open(entry.name, entry.data)) showNext(queue.finish(entry.name));
    }
    function showNext(entry) {
      clearTimeout(timer);
      if (entry) timer = setTimeout(() => present(entry), GAP_MS);
    }
    function showOverlay(name, data) {
      if (!ui.has(name)) return;
      const entry = queue.push(name, data);
      if (entry) present(entry);
    }
    bus.on('ui:close', ({ name }) => { if (OVERLAYS.has(name)) showNext(queue.finish(name)); });

    bus.on('net:rewards', (m) => showOverlay('rewards', m));
    bus.on('net:rareItem', (m) => showOverlay('rareitem', m));
    bus.on('net:region', (m) => showOverlay('region', m));
    bus.on('net:rankUp', (m) => showOverlay('rankup', m));
    bus.on('net:dialog', (node) => dialog?.receive(node));

    /* ---- identification entry point --------------------------------------- */
    let lastSighting = null;
    // [R2] The last unnamed bird watched THROUGH AN OPTIC, so that T still works when it
    // has just hopped behind a leaf (the sighting drops to bird 0 for a moment).
    let lastWatched = null;
    const opticNow = () => {
      const t = ctx.tools;
      return !!t?.raised && (t.active === 'binoculars' || t.active === 'camera');
    };
    bus.on('net:sighting', (s) => {
      lastSighting = s && s.bird ? s : null;
      if (s && s.bird && s.mystery && opticNow()) lastWatched = { s, at: performance.now(), tool: ctx.tools?.active };
    });

    /** [R2] What T would identify right now (encounter/logic.js tTarget). */
    function target() {
      return tTarget({
        sighting: lastSighting,
        optic: opticNow(),
        recent: lastWatched ? { sighting: lastWatched.s, age: (performance.now() - lastWatched.at) / 1000 } : null,
        follow: ctx.soundring?.followClue || null,
        mysteries: state.profile?.journal?.mysteries,
      });
    }

    function openIdentify(target0, extra = {}) {
      if (target0) return ui.open('identify', { mystery: target0, sighting: extra.sighting || null, subject: extra.subject || null });
      const t = target();
      if (t.ready && t.mystery) {
        const subject = t.kind === 'voice' ? { kind: 'voice', clue: t.clue }
          : { kind: 'bird', optic: !!t.optic, tool: t.optic ? (ctx.tools?.active || lastWatched?.tool) : '' };
        return ui.open('identify', { mystery: t.mystery, sighting: t.sighting, subject });
      }
      let title = t.title, text = t.text;
      if (t.kind === 'known') {
        const sp = state.speciesById[t.species];
        title = sp ? `You know this one: ${sp.name}` : 'You already know this bird';
      }
      bus.emit('toast', { kind: 'info', title, text });
      return false;
    }

    // T: identify the bird under observation (also closes the screen again).
    bus.on('action:identify', () => {
      if (ui.isOpen('identify')) { ui.close('identify'); return; }
      if (state.mode !== 'play') return;
      openIdentify();
    });

    ctx.encounter = {
      openIdentify,
      /** [R2] What T would identify now: { kind 'bird'|'voice'|'known'|'none', ready, mystery, clue, sighting }. */
      tTarget: target,
      showOverlay,
      get lastSighting() { return lastSighting; },
    };
  },
};
