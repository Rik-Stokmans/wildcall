// [MP] Playing on a world server (docs/contract.md MP.8).
//
// ctx.link = {
//   state,          // 'off' | 'connecting' | 'linked' | 'reconnecting' | 'refused' | 'failed'
//   linked,         // a linked adventure is loaded (state linked or reconnecting)
//   status,         // the last LinkStatus message, as received
//   info,           // welcome.linked or null
//   serverName, addr, playerId, name,
//   players,        // the other players present: Map id -> {id, name, x, y, z, yaw, pitch, speed, stance, move, tool, raised, at}
//   roster,         // everyone else connected: Map id -> name (from welcome.linked.players and joined/left)
//   quality,        // 'good' | 'patchy' | 'poor' | 'lost'
//   join({addr, name, password, remember}) -> Promise<{ok, state, reason?, text?, retryAfter?}>,
//   leave() -> Promise<void>,   // sends 'unlink', resolves on the next welcome
//   servers() -> [{addr, name, serverName, serverId, lastPlayed, hasPassword}],
//   forget(addr),
//   password(addr) -> string    // a remembered password ('' when none), for the join form only
//   last() -> {addr, name} | null
//   canRemember     // the desktop shell can keep a password safely (wildcallDesktop.secrets.available)
// }
//
// Bus events: 'link:status' (every net:link), 'players' {you, list} (every net:players),
// 'player:joined' / 'player:left' {id, name, reason?} (net:playerEvent, with a quiet toast).
//
// Remembered servers live in ctx.store.machine 'link.servers' (never a password) and
// 'link.last' {addr, name}. A password is kept only when the player ticks "Remember
// password on this computer", and only through the desktop shell's encrypted secrets
// (window.wildcallDesktop.secrets, key 'link:<addr>'): never in the store, never in
// the page's localStorage.
//
// In play: a small quiet chip under the minimap (server, company, connection), a calm
// banner while reconnecting with "Return to the title", and a card when the server
// refuses us mid-game.

import { el, fill, button, icon } from '../ui/kit.js';
import { hudLevel } from '../ui/hud/visibility.js';
import * as L from './logic.js';

const JOIN_TIMEOUT_MS = 30000;
const LEAVE_TIMEOUT_MS = 8000;

let tick = null;

export default {
  name: 'link',

  init(ctx) {
    const { bus, net, state } = ctx;
    const machine = () => ctx.store?.machine || null;
    const secrets = () => {
      const s = window.wildcallDesktop?.secrets;
      return s && s.available === true && typeof s.get === 'function' && typeof s.set === 'function' ? s : null;
    };

    let status = { state: 'off' };
    let info = null;
    const present = new Map(); // id -> latest LinkPlayer (+ at)
    const roster = new Map();  // id -> name
    const cadence = L.createCadence();
    let you = 0;
    let pending = null;        // a join in progress
    const leaveWaiters = [];

    const isLinked = () => status.state === 'linked' || status.state === 'reconnecting';

    /* --------------------------------------------------------------- remembered */
    function readServers() {
      try { return L.sanitizeServers(machine()?.get('link.servers', [])); } catch { return []; }
    }
    function writeServers(list) { try { machine()?.set('link.servers', L.sanitizeServers(list)); } catch { /* memory only */ } }
    function hasPassword(addr) { try { return !!secrets()?.get(L.secretKey(addr)); } catch { return false; } }

    /* --------------------------------------------------------------- messages */
    function setStatus(s) {
      status = s && typeof s === 'object' ? { ...s, state: L.STATES.includes(s.state) ? s.state : 'off' } : { state: 'off' };
      if (status.playerId) you = status.playerId;
      // a linked status carries everyone else connected now: after a reconnect the
      // server may have handed out new ids, so the roster is rebuilt from it
      if (status.state === 'linked' && Array.isArray(status.others)) {
        roster.clear();
        for (const p of status.others) {
          const id = Number(p?.id);
          if (id > 0 && id !== you) roster.set(id, String(p?.name || ''));
        }
        for (const id of [...present.keys()]) if (!roster.has(id)) present.delete(id);
      }
      if (status.state !== 'linked') cadence.reset();
      if (!isLinked() && status.state !== 'connecting') { present.clear(); }
      if (status.state === 'off') roster.clear();
      if (pending) {
        const out = L.joinOutcome(status, true);
        if (out) settleJoin(out);
      }
      bus.emit('link:status', status);
      syncUI(true);
    }

    net.on('link', setStatus);

    net.on('players', (m) => {
      const now = performance.now();
      if (Number(m?.you)) you = Number(m.you);
      const seen = new Set();
      for (const p of Array.isArray(m?.list) ? m.list : []) {
        const id = Number(p?.id);
        if (!(id > 0) || id === you) continue;
        seen.add(id);
        present.set(id, { ...p, id, at: now });
        if (p.name && !roster.has(id)) roster.set(id, String(p.name));
      }
      for (const id of [...present.keys()]) if (!seen.has(id)) present.delete(id);
      if (seen.size) cadence.push(now); else cadence.reset();
      bus.emit('players', { you, list: Array.isArray(m?.list) ? m.list : [] });
    });

    net.on('playerEvent', (e) => {
      const id = Number(e?.id);
      const ev = { id, name: String(e?.name || ''), reason: e?.reason || undefined };
      if (e?.kind === 'joined') { if (id > 0) roster.set(id, ev.name); bus.emit('player:joined', ev); }
      else if (e?.kind === 'left') { roster.delete(id); present.delete(id); bus.emit('player:left', ev); }
      else return;
      const toast = L.playerEventToast(e);
      if (toast) bus.emit('toast', toast);
      syncUI(true);
    });

    bus.on('net:welcome', (w) => {
      info = w?.linked && typeof w.linked === 'object' ? w.linked : null;
      roster.clear();
      if (info) {
        you = Number(info.playerId) || you;
        for (const p of Array.isArray(info.players) ? info.players : []) {
          const id = Number(p?.id);
          if (id > 0 && id !== you) roster.set(id, String(p.name || ''));
        }
        // the engine follows every welcome with a link status; until it does, the
        // welcome itself says we are linked
        if (status.state === 'off') {
          status = { state: 'linked', addr: info.addr, serverName: info.serverName, serverId: info.serverId, playerId: info.playerId, name: info.name, players: roster.size + 1 };
        }
      } else if (isLinked()) {
        status = { state: 'off' };
        present.clear();
      }
      for (const fn of leaveWaiters.splice(0)) fn();
      syncUI(true);
    });

    /* --------------------------------------------------------------- join / leave */
    function settleJoin(out) {
      const p = pending;
      if (!p) return;
      pending = null;
      clearTimeout(p.timer);
      if (out.ok) remember(p);
      p.password = '';
      p.resolve(out);
    }

    function remember(p) {
      const list = L.rememberServer(readServers(), {
        addr: status.addr || p.addr, name: status.name || p.name, serverName: status.serverName || '', serverId: status.serverId || '',
      });
      writeServers(list);
      try { machine()?.set('link.last', { addr: list[0]?.addr || p.addr, name: p.name }); } catch { /* ignore */ }
      const s = secrets();
      const key = L.secretKey(status.addr || p.addr);
      try {
        if (p.remember && s) s.set(key, p.password);
        else s?.remove?.(key);
      } catch { /* the shell could not keep it: nothing else to do */ }
    }

    function join({ addr, name, password, remember: keep = false } = {}) {
      const v = L.validateJoin({ addr, name, password });
      if (!v.ok) return Promise.resolve({ ok: false, state: 'failed', reason: 'form', text: v.first, errors: v.errors });
      if (pending) return Promise.resolve({ ok: false, state: status.state, reason: 'busy', text: 'Already finding the server…' });
      return new Promise((resolve) => {
        pending = { resolve, addr: v.addr, name: v.name, password: v.password, remember: !!keep && !!secrets() };
        pending.timer = setTimeout(() => {
          if (!pending) return;
          try { net.send('unlink', {}); } catch { /* not connected */ }
          settleJoin({ ok: false, state: 'failed', reason: 'timeout', text: 'The server did not answer. Check the address and try again.' });
        }, JOIN_TIMEOUT_MS);
        try { net.send('link', { addr: v.addr, name: v.name, password: v.password }); } catch {
          settleJoin({ ok: false, state: 'failed', reason: 'engine', text: 'The game is not ready yet. Try again in a moment.' });
        }
      });
    }

    function leave() {
      return new Promise((resolve) => {
        let done = false;
        const finish = () => { if (!done) { done = true; resolve(); } };
        leaveWaiters.push(finish);
        setTimeout(finish, LEAVE_TIMEOUT_MS);
        try { net.send('unlink', {}); } catch { finish(); }
      });
    }

    async function leaveToTitle(btn) {
      if (btn) { btn.disabled = true; btn.setLabel?.('Leaving…'); }
      await leave();
      location.assign(location.pathname);
    }

    ctx.link = {
      get state() { return status.state; },
      get linked() { return isLinked(); },
      get status() { return status; },
      get info() { return info; },
      get serverName() { return status.serverName || info?.serverName || ''; },
      get addr() { return status.addr || info?.addr || ''; },
      get playerId() { return status.playerId || info?.playerId || you || 0; },
      get name() { return status.name || info?.name || ''; },
      get players() { return present; },
      get roster() { return roster; },
      get others() { return Math.max(roster.size, present.size); },
      get quality() { return quality(); },
      get canRemember() { return !!secrets(); },
      join,
      leave,
      leaveToTitle,
      servers() { return readServers().map((s) => ({ ...s, hasPassword: hasPassword(s.addr) })); },
      forget(addr) {
        const a = L.normalizeAddr(addr);
        writeServers(L.forgetServer(readServers(), addr));
        if (a.ok) { try { secrets()?.remove?.(L.secretKey(a.addr)); } catch { /* ignore */ } }
        const last = this.last();
        if (last && a.ok && last.addr === a.addr) { try { machine()?.set('link.last', { addr: '', name: last.name }); } catch { /* ignore */ } }
      },
      password(addr) {
        const a = L.normalizeAddr(addr);
        if (!a.ok) return '';
        try { return String(secrets()?.get(L.secretKey(a.addr)) || ''); } catch { return ''; }
      },
      last() {
        try {
          const v = machine()?.get('link.last', null);
          return v && typeof v === 'object' ? { addr: String(v.addr || ''), name: L.cleanName(v.name) } : null;
        } catch { return null; }
      },
    };

    function quality() {
      const c = cadence.read(performance.now());
      return L.linkQuality({ state: status.state, others: present.size, ...c });
    }

    /* --------------------------------------------------------------- in-play UI */
    const bars = el('span', { class: 'pl-chip-bars' }, el('i'), el('i'), el('i'));
    const chipTitle = el('span', { class: 'pl-chip-title' });
    const chipSub = el('span', { class: 'pl-chip-sub' });
    const chip = el('div', { class: 'pl-chip', hidden: true, role: 'status' }, bars, el('span', { class: 'pl-chip-text' }, chipTitle, chipSub));
    document.body.appendChild(chip);

    const bannerTitle = el('div', { class: 'pl-banner-title' });
    const bannerDetail = el('div', { class: 'pl-banner-detail' });
    const bannerBtn = button('Return to the title', { variant: 'ghost', small: true, icon: 'home', onClick: () => leaveToTitle(bannerBtn) });
    const banner = el('div', { class: 'pl-banner', hidden: true, role: 'status', 'aria-live': 'polite' },
      el('span', { class: 'pl-banner-icon' }, icon('wind', 20)),
      el('div', { class: 'pl-banner-text' }, bannerTitle, bannerDetail), bannerBtn);
    document.body.appendChild(banner);

    const cardText = el('div', { class: 'pl-card-text' });
    const cardBtn = button('Return to the title', { variant: 'primary', icon: 'home', onClick: () => leaveToTitle(cardBtn) });
    const card = el('div', { class: 'pl-card-wrap', hidden: true, role: 'alertdialog', 'aria-modal': 'true' },
      el('div', { class: 'pl-card' },
        el('div', { class: 'pl-card-title' }, 'The server let you go'),
        cardText,
        el('div', { class: 'pl-card-note' }, 'Everything you found on the server is saved on this computer.'),
        el('div', { class: 'pl-card-actions' }, cardBtn)));
    document.body.appendChild(card);

    let uiClock = 0;
    let chipTop = '';
    function syncUI(force = false) {
      const inGame = state.mode === 'play' || state.mode === 'ui';
      const st = status.state;
      // the chip: only in play with the full HUD (it is quiet, not an alarm)
      const tl = ctx.tools;
      const full = hudLevel({ mode: state.mode, tool: tl?.active, raised: !!tl?.raised }) === 'full';
      const c = L.chipContent(status, Math.max(roster.size, present.size));
      const showChip = c.show && full && (st === 'linked' || st === 'reconnecting');
      if (chip.hidden === showChip) chip.hidden = !showChip;
      if (showChip) {
        if (chipTitle.textContent !== c.title) chipTitle.textContent = c.title;
        if (chipSub.textContent !== c.sub) chipSub.textContent = c.sub;
        const q = quality();
        if (chip.dataset.q !== q) { chip.dataset.q = q; chip.title = L.QUALITY_TEXT[q] || ''; }
        chip.classList.toggle('warn', c.tone === 'warn');
        // beside the minimap, clear of the compass (in its place when it is hidden)
        const mm = ctx.minimap?.el;
        const r = mm && !mm.classList.contains('mm-hidden') ? mm.getBoundingClientRect() : null;
        const vw = window.innerWidth || 1280;
        const left = r && r.width ? Math.round(r.right + 12) : 20;
        const room = Math.round(vw / 2 - Math.min(440, vw * 0.42) / 2 - 14 - left); // the compass strip sits centred at the top
        const place = `${left}|${room}`;
        if (place !== chipTop) {
          chipTop = place;
          chip.style.left = `${left}px`;
          chip.style.top = '16px';
          chip.style.maxWidth = `${Math.max(120, Math.min(220, room))}px`;
        }
      }
      // the reconnect banner: in the game, while reconnecting
      const showBanner = inGame && st === 'reconnecting';
      if (banner.hidden === showBanner) banner.hidden = !showBanner;
      if (showBanner) {
        bannerTitle.textContent = L.statusText(status);
        bannerDetail.textContent = L.reconnectDetail(status) || 'Your progress is kept on this computer.';
      }
      // refused mid-game (the host changed the password, the adventure opened elsewhere…)
      const showCard = inGame && st === 'refused' && !!info;
      if (card.hidden === showCard) {
        card.hidden = !showCard;
        if (showCard) { try { ctx.input?.unlock?.(); } catch { /* ignore */ } queueMicrotask(() => cardBtn.focus()); }
      }
      if (showCard) cardText.textContent = L.statusText(status);
      if (force) uiClock = 0.5;
    }
    bus.on('mode', () => syncUI(true));

    tick = (dt) => {
      uiClock -= dt;
      if (uiClock > 0) return;
      uiClock = 0.5;
      syncUI();
    };
  },

  update(dt) { tick?.(dt); },
};
