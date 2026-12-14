// [MP] Pure logic for playing on a world server (docs/contract.md MP.8): the join
// form, remembered servers, the status lines the title screen and the in-play chip
// show, and the connection-quality read. No DOM, so it is unit-tested (logic.test.js).

/** The world server's default port (proto.LinkDefaultPort). */
export const DEFAULT_PORT = 47800;
/** Remembered servers kept on this computer (most recent first). */
export const MAX_SERVERS = 12;
/** Runes in a player name (proto.LinkMaxName). */
export const MAX_NAME = 24;
/** Password bytes accepted by the server (linkauth.CheckPassword). */
export const PASSWORD_MIN = 4;
export const PASSWORD_MAX = 128;

/** What the cabin bed (and anything else that would skip time) says while linked. */
export const REST_LINKED_TEXT = 'The world keeps time with your friends: no resting while you play together.';

/** Link states (proto.Link*). */
export const STATES = Object.freeze(['off', 'connecting', 'linked', 'reconnecting', 'refused', 'failed']);

/** The server's sentence per refusal (proto.LinkRefusalText); used when a status has no text. */
export const REFUSAL_TEXT = Object.freeze({
  version: 'This server runs a different version of Wildcall. Update both to the same version.',
  password: 'Onjuist wachtwoord.',
  full: 'The server is full. Try again a little later.',
  blocked: 'Too many wrong passwords. Wait a while before trying again.',
  busy: 'The server is busy. Try again in a moment.',
  name: 'Choose a name to play with.',
  malformed: 'The server did not understand this game.',
  shutdown: 'The server is shutting down.',
  kicked: 'The host asked you to leave the server.',
  replaced: 'This adventure was opened on the server from somewhere else.',
});

/** The secrets key of a remembered password (window.wildcallDesktop.secrets). */
export function secretKey(addr) { return 'link:' + String(addr || ''); }

/** The address the multiplayer screen starts with (Rik's server, behind a Cloudflare Tunnel). */
export const DEFAULT_ADDR = 'wildcall.rikstokmans.com';
/** The port of a wss:// address that names none (proto.LinkTLSPort). */
export const TLS_PORT = 443;

/** A public DNS name: not an IP, not "localhost", not single-label or .local/.lan (proto.linkPublicName). */
function isPublicName(host) {
  const h = host.toLowerCase().replace(/\.$/, '');
  if (!h.includes('.') || h.includes(':') || /^\d+(\.\d+){3}$/.test(h)) return false;
  return !/\.(local|lan|home|internal|localdomain|test|localhost)$/.test(h);
}

/**
 * Normalise an address as typed, like proto.LinkAddr: "host", "host:port",
 * "[v6]:port" (plain ws://, port 47800 when none), "wss://host[:port][/link]" or
 * "https://..." (TLS, "wss://host:port", port 443 when none), "ws://"/"http://" (plain),
 * and a public DNS name without scheme or port (TLS on 443).
 * @returns {{ok: true, addr: string} | {ok: false, error: string}}
 */
export function normalizeAddr(text) {
  let s = String(text ?? '').trim();
  let tls = false;
  let scheme = false;
  const m = /^(wss|https|ws|http):\/\//i.exec(s);
  if (m) { tls = /^(wss|https)$/i.test(m[1]); scheme = true; s = s.slice(m[0].length); }
  if (s.endsWith('/')) s = s.slice(0, -1);
  if (s.endsWith('/link')) s = s.slice(0, -5);
  if (s.endsWith('/')) s = s.slice(0, -1);
  if (!s) return { ok: false, error: "Enter the server's address." };
  if (/[/?#@ \t]/.test(s) || s.includes('://')) {
    return { ok: false, error: 'The address should look like wildcall.example.com, wss://wildcall.example.com or 192.168.1.20:47800.' };
  }
  let host, port;
  const v6 = /^\[([^\]]*)\](?::(.*))?$/.exec(s);
  if (v6) { host = v6[1]; port = v6[2]; }
  else {
    const colons = (s.match(/:/g) || []).length;
    if (colons === 1) { const i = s.indexOf(':'); host = s.slice(0, i); port = s.slice(i + 1); }
    else { host = s; port = undefined; } // no port, or a bare IPv6 address
  }
  if (!host) return { ok: false, error: "Enter the server's address." };
  if (port === undefined) {
    if (!scheme && isPublicName(host)) tls = true;
    port = String(tls ? TLS_PORT : DEFAULT_PORT);
  }
  const p = /^\d{1,5}$/.test(port) ? Number(port) : NaN;
  if (!(p >= 1 && p <= 65535)) return { ok: false, error: 'The port must be a number from 1 to 65535.' };
  const hp = host.includes(':') ? `[${host}]:${p}` : `${host}:${p}`;
  return { ok: true, addr: tls ? `wss://${hp}` : hp };
}

/** A player name as the server will see it (proto.LinkCleanName, near enough). */
export function cleanName(text) {
  const s = String(text ?? '')
    .replace(/\s+/g, ' ') // before the control test: a tab is both
    // control and format characters (C0, C1, zero-width and direction marks)
    .replace(/[\u0000-\u001f\u007f-\u009f​-‏‪-‮⁠-⁤﻿]/g, '')
    .replace(/ +/g, ' ')
    .trim();
  return [...s].slice(0, MAX_NAME).join('').trim();
}

/** UTF-8 length in bytes (passwords are limited in bytes). */
function utf8Len(s) {
  let n = 0;
  for (const ch of s) { const c = ch.codePointAt(0); n += c < 0x80 ? 1 : c < 0x800 ? 2 : c < 0x10000 ? 3 : 4; }
  return n;
}

/**
 * Check the "Play with friends" form before anything is sent.
 * @returns {{ok: boolean, addr: string, name: string, password: string,
 *   errors: {addr?: string, name?: string, password?: string}, first: string}}
 *   `first` is the first error in form order ('' when ok); the password is sent as typed
 *   (the engine trims it like the server).
 */
export function validateJoin({ addr, name, password } = {}) {
  const errors = {};
  const a = normalizeAddr(addr);
  if (!a.ok) errors.addr = a.error;
  const n = cleanName(name);
  if (!n) errors.name = 'Choose a name to play with.';
  const pw = String(password ?? '');
  const len = utf8Len(pw.trim());
  if (!len) errors.password = 'Enter the password your host gave you.';
  else if (len < PASSWORD_MIN) errors.password = `The password has at least ${PASSWORD_MIN} characters.`;
  else if (len > PASSWORD_MAX) errors.password = 'That password is too long.';
  const first = errors.addr || errors.name || errors.password || '';
  return { ok: !first, addr: a.ok ? a.addr : '', name: n, password: pw, errors, first };
}

/** "8 s", "about 2 min". */
export function waitText(s) {
  const v = Math.max(0, Math.ceil(Number(s) || 0));
  if (v < 60) return `${Math.max(1, v)} s`;
  const m = Math.round(v / 60);
  return `about ${m} min`;
}

/** The server's name, else its address, else "the server". */
export function serverLabel(status) {
  return String(status?.serverName || '').trim() || String(status?.addr || '').trim() || 'the server';
}

/**
 * One calm line for the join form (and the in-play cards) for a LinkStatus.
 * '' for 'off'.
 */
export function statusText(status) {
  const st = status?.state || 'off';
  const text = String(status?.text || '').trim();
  switch (st) {
    case 'connecting': return 'Finding the server…';
    case 'linked': return `Joined ${serverLabel(status)}. Walking into the valley…`;
    case 'reconnecting': return text || `Lost the connection to ${serverLabel(status)} - reconnecting…`;
    case 'refused': {
      let out = text || REFUSAL_TEXT[status?.reason] || 'The server did not let you in.';
      const wait = refusalWait(status);
      if (wait > 0 && ['blocked', 'password', 'busy', 'full'].includes(status?.reason)) out += ` You can try again in ${waitText(wait)}.`;
      return out;
    }
    case 'failed': return text || 'Could not reach the server. Check the address, and that the server is running.';
    default: return '';
  }
}

/**
 * Seconds a refused player should wait before trying again. The engine sends the
 * server's retryAfter in LinkStatus.retryIn (LinkStatus has no retryAfter field);
 * retryAfter is still read for older engines and tests.
 */
export function refusalWait(status) {
  return Math.max(0, Number(status?.retryAfter) || Number(status?.retryIn) || 0);
}

/** The second line of the reconnect banner: "Attempt 3 · next try in 4 s". */
export function reconnectDetail(status) {
  const n = Math.max(0, Math.floor(Number(status?.attempt) || 0));
  const wait = Number(status?.retryIn);
  const parts = [];
  if (n > 0) parts.push(`Attempt ${n}`);
  if (Number.isFinite(wait) && wait > 0) parts.push(`next try in ${waitText(wait)}`);
  else if (n > 0) parts.push('trying now');
  return parts.join(' · ');
}

/** How many OTHER players: LinkStatus.players counts you too. */
export function othersCount(players) {
  return Math.max(0, Math.floor(Number(players) || 0) - 1);
}

/** "You and 2 friends", "Just you so far". */
export function companyText(others) {
  const n = Math.max(0, Math.floor(Number(others) || 0));
  if (n === 0) return 'Just you so far';
  return n === 1 ? 'You and 1 friend' : `You and ${n} friends`;
}

/** The title screen while a linked adventure is loaded: "Playing on Rik's valley with 2 others". */
export function titleLinkedLine(serverName, others) {
  const name = String(serverName || '').trim() || 'a server';
  const n = Math.max(0, Math.floor(Number(others) || 0));
  if (n === 0) return `Playing on ${name}, on your own for now`;
  return `Playing on ${name} with ${n} ${n === 1 ? 'other' : 'others'}`;
}

/**
 * The in-play chip's content for a LinkStatus.
 * @returns {{show: boolean, title: string, sub: string, tone: 'calm'|'warn'}}
 */
export function chipContent(status, others) {
  const st = status?.state || 'off';
  if (st === 'linked') return { show: true, title: serverLabel(status), sub: companyText(others), tone: 'calm' };
  if (st === 'reconnecting') return { show: true, title: serverLabel(status), sub: 'Reconnecting…', tone: 'warn' };
  return { show: false, title: '', sub: '', tone: 'calm' };
}

/**
 * Connection quality from the cadence of the others' positions (10 Hz while someone
 * else is present). Alone, a linked connection reads as good.
 * @param {{state: string, others: number, sinceMs: number, gapMs: number}} q
 *   sinceMs  ms since the last 'players' message; gapMs the longest gap of the last few
 * @returns {'good'|'patchy'|'poor'|'lost'}
 */
export function linkQuality({ state, others = 0, sinceMs = 0, gapMs = 0 } = {}) {
  if (state !== 'linked') return 'lost';
  if (!(others > 0)) return 'good';
  const worst = Math.max(Number(sinceMs) || 0, Number(gapMs) || 0);
  if (worst > 2000) return 'poor';
  if (worst > 450) return 'patchy';
  return 'good';
}

/** Words for a quality (the chip's tooltip and the Esc menu). */
export const QUALITY_TEXT = Object.freeze({
  good: 'Steady connection', patchy: 'The connection is a little patchy', poor: 'The connection is struggling', lost: 'Not connected',
});

/** Rolling cadence of a message stream: push(nowMs) per message; read(nowMs) → {sinceMs, gapMs}. */
export function createCadence(keep = 12) {
  const at = [];
  return {
    push(now) { at.push(now); if (at.length > keep) at.shift(); },
    reset() { at.length = 0; },
    read(now) {
      if (!at.length) return { sinceMs: 0, gapMs: 0 };
      let gap = 0;
      for (let i = 1; i < at.length; i++) gap = Math.max(gap, at[i] - at[i - 1]);
      return { sinceMs: now - at[at.length - 1], gapMs: gap };
    },
  };
}

/** A remembered server, with only the fields that may be kept (never a password). */
function cleanServer(s) {
  if (!s || typeof s !== 'object') return null;
  const a = normalizeAddr(s.addr);
  if (!a.ok) return null;
  const str = (v, n) => String(v ?? '').slice(0, n);
  return {
    addr: a.addr,
    name: cleanName(s.name),
    serverName: str(s.serverName, 80),
    serverId: /^[0-9a-f]{1,64}$/.test(String(s.serverId || '')) ? String(s.serverId) : '',
    lastPlayed: str(s.lastPlayed, 40),
  };
}

/** The stored 'link.servers' list, made safe: well-formed entries, one per address, at most MAX_SERVERS. */
export function sanitizeServers(raw) {
  const out = [];
  const seen = new Set();
  for (const s of Array.isArray(raw) ? raw : []) {
    const c = cleanServer(s);
    if (!c || seen.has(c.addr)) continue;
    seen.add(c.addr);
    out.push(c);
    if (out.length >= MAX_SERVERS) break;
  }
  return out;
}

/** The list after playing on a server: that server first, then the rest (at most MAX_SERVERS). */
export function rememberServer(list, entry, nowIso = new Date().toISOString()) {
  const c = cleanServer({ ...entry, lastPlayed: nowIso });
  const rest = sanitizeServers(list);
  if (!c) return rest;
  // keep what we knew of the server's name/id when this entry lacks it
  const old = rest.find((s) => s.addr === c.addr);
  if (old) {
    if (!c.serverName) c.serverName = old.serverName;
    if (!c.serverId) c.serverId = old.serverId;
    if (!c.name) c.name = old.name;
  }
  return [c, ...rest.filter((s) => s.addr !== c.addr)].slice(0, MAX_SERVERS);
}

/** The list without one address. */
export function forgetServer(list, addr) {
  const a = normalizeAddr(addr);
  return sanitizeServers(list).filter((s) => !a.ok || s.addr !== a.addr);
}

/** "today", "yesterday", "3 days ago", "12 Mar" for a remembered server. */
export function lastPlayedText(iso, now = new Date()) {
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return '';
  const day = (d) => Math.floor((d - new Date(d).getTimezoneOffset() * 60000) / 86400000);
  const diff = day(now.getTime()) - day(t);
  if (diff <= 0) return 'today';
  if (diff === 1) return 'yesterday';
  if (diff < 7) return `${diff} days ago`;
  const d = new Date(t);
  return `${d.getDate()} ${['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'][d.getMonth()]}`;
}

/** A quiet toast for someone joining or leaving, or null (replaced: nothing to say). */
export function playerEventToast(ev) {
  const name = cleanName(ev?.name) || 'Someone';
  if (ev?.kind === 'joined') return { kind: 'info', title: `${name} joined the valley`, text: '', icon: 'npc', group: 'players' };
  if (ev?.kind === 'left') {
    if (ev.reason === 'replaced') return null;
    return { kind: 'info', title: `${name} left`, text: '', icon: 'npc', group: 'players' };
  }
  return null;
}

/**
 * Settle a join() from the stream of statuses: null while still in progress, else the
 * result. `pending` is true once this attempt's 'link' request was sent (the engine
 * sends a status only on a change, so the next refused/failed after it is the answer;
 * a bad address is answered 'failed' without a 'connecting' first).
 */
export function joinOutcome(status, pending) {
  if (!pending) return null;
  const st = status?.state;
  if (st === 'linked') return { ok: true, state: st };
  if (st === 'refused' || st === 'failed') {
    return { ok: false, state: st, reason: status.reason || '', text: statusText(status), retryAfter: refusalWait(status) };
  }
  return null;
}

/**
 * [MP] The title entries with "Play with friends" after New Adventure; with a linked
 * adventure loaded: Continue, then "Leave the server" in place of New Adventure (a new
 * adventure is made on a server by joining it with a new name).
 */
export function titleWithFriends(entries, linked) {
  const out = [];
  for (const e of entries) {
    if (e.id === 'new') {
      if (linked) { out.push({ id: 'leaveServer' }); continue; }
      out.push(e, { id: 'friends' });
      continue;
    }
    out.push(e);
  }
  return out;
}
