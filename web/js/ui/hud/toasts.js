// Pure toast model (phase 3, decision (d) in docs/contract.md): at most two toasts on
// screen, one card per action. Toasts of one group merge into one card with a count,
// reputation rides along as a suffix on the toast that caused it, and while a screen is
// open everything except warnings waits in a queue that is released when it closes.
import { resolveIcon } from '../kit/icons.js';

const LIFE = { level: 6.5, warn: 6, discovery: 5.5, quest: 5.5, xp: 3.2, hint: 7 };
export const DEFAULT_LIFE = 4.5;
/** Toasts visible at once; the rest wait their turn in the queue. */
export const MAX_TOASTS = 2;
/** XP toasts arriving within this many seconds of the last one are merged into it. */
export const XP_WINDOW = 2.4;
/** A queued or visible card of the same group touched this recently takes a new toast in. */
export const MERGE_WINDOW = 3;
/** A reputation toast attaches to a toast that arrived at most this long before it… */
export const REP_WINDOW = 1.5;
/** …or waits this long for the toast that caused it (the engine may send it first). */
export const REP_WAIT = 0.4;
/** A queued toast shown while more wait behind it lives this long at least. */
export const QUEUED_MIN_LIFE = 3;
/** Lines of different text a merged card keeps (the newest win). */
export const MAX_LINES = 2;

export function toastLife(kind) { return LIFE[kind] || DEFAULT_LIFE; }

const ICONS = {
  xp: 'xp', discovery: 'bird', level: 'level', quest: 'quest', item: 'backpack', info: 'info',
  warn: 'warning', location: 'pin', journal: 'journal', rep: 'reputation', credits: 'credits', behavior: 'eye',
  buff: 'heart', lens: 'lens', nest: 'nest', forage: 'leaf', rare: 'star', hint: 'leaf',
};
/** Neutral icon for kinds this client does not know yet (never the kit's bare dot). */
export const FALLBACK_TOAST_ICON = 'leaf';
/**
 * Icon for a toast: the server's icon when the kit can draw it, else the kind's icon,
 * else a neutral leaf. Item icons the kit lacks (and new toast kinds) degrade softly.
 */
export function toastIcon(t) {
  if (t?.icon && resolveIcon(t.icon)) return t.icon;
  const k = ICONS[t?.kind];
  return k && resolveIcon(k) ? k : FALLBACK_TOAST_ICON;
}

const SOUNDS = { level: 'level', discovery: 'discover', quest: 'page', item: 'reward', credits: 'coin', warn: 'error', location: 'discover', journal: 'page' };
/** ui sound for a toast kind, or '' for silence (plain XP gains stay quiet). */
export function toastSound(kind) { return SOUNDS[kind] || ''; }

/** Text with its numbers taken out: "Hear six voices (4/6)" and "(5/6)" are one line. */
export function lineKey(s) { return String(s || '').replace(/\d+/g, '#').trim(); }

/**
 * The merge key of a toast: the engine's group when it sends one, else the quest name
 * for quest toasts ("The Dawn Count" 1/6 … 6/6 is one card), one 'level' card for all
 * level-ups, and otherwise kind + title + text with the numbers ignored ("Bought" "Film
 * Roll" four times is one card; "Discovered" two different places are two).
 */
export function toastGroup(t) {
  if (t?.group) return String(t.group);
  const kind = t?.kind || 'info';
  if (kind === 'quest') return 'quest:' + (t.title || '');
  if (kind === 'level') return 'level';
  if (kind === 'xp') return 'xp';
  return kind + '|' + lineKey(t?.title) + '|' + lineKey(t?.text);
}

/** "+2 reputation: …" → 2 (1 when the text carries no number). */
export function repAmount(text) {
  const m = /^\s*\+?(\d+)/.exec(String(text || ''));
  return m ? Number(m[1]) : 1;
}

/** "+1 Rangers · +2 Research Society" for a card's reputation suffix. */
export function repSuffix(reps) {
  if (!reps || !reps.size) return '';
  return [...reps].map(([name, n]) => `+${n} ${name}`).join(' · ');
}

/** The lines a card shows: each distinct line once, "×4" when it was repeated. */
export function cardLines(item) {
  return (item?.lines || []).filter((l) => l.text).map((l) => (l.n > 1 ? `${l.text} ×${l.n}` : l.text));
}

const isHost = (i) => i.kind !== 'rep' && i.kind !== 'warn';

export class ToastStack {
  constructor(max = MAX_TOASTS) {
    this.max = max;
    this.visible = []; // on screen, oldest first
    this.queue = [];   // waiting for a slot (or for the screen to close)
    this.pendingRep = []; // reputation toasts waiting REP_WAIT for their cause
    this.held = false;
    this.nextId = 1;
  }

  /** Every toast the stack knows (visible first), for tests and diagnostics. */
  get items() { return [...this.visible, ...this.queue]; }

  _new(t, now) {
    const kind = t.kind || 'info';
    const item = {
      id: this.nextId++, kind, group: toastGroup(t), icon: toastIcon(t), xp: t.xp || 0,
      title: kind === 'xp' && !t.title ? `+${t.xp || 0} XP` : (t.title || ''),
      baseTitle: t.title || '', lines: [], count: 1, reps: new Map(),
      touched: now, born: now, expires: Infinity, rev: 1,
    };
    if (kind !== 'xp' || t.text) item.lines.push({ key: lineKey(t.text), text: t.text || '', n: 1 });
    return item;
  }

  _merge(item, t, now) {
    const kind = item.kind;
    item.count++;
    item.xp += t.xp || 0;
    item.touched = now;
    item.rev++;
    if (kind === 'xp') {
      item.title = `+${item.xp} XP`;
      if (t.text) item.lines = [{ key: lineKey(t.text), text: t.text, n: 1 }];
    } else if (item.group === 'level') {
      item.baseTitle = t.title || item.baseTitle;
      item.title = `${item.baseTitle} (+${item.count})`;
      const text = /^A skill point/i.test(t.text || '') ? `${item.count} skill points to spend (K).` : (t.text || '');
      item.lines = [{ key: lineKey(text), text, n: 1 }];
    } else {
      item.title = t.title || item.title;
      item.baseTitle = item.title;
      const key = lineKey(t.text);
      const same = item.lines.find((l) => l.key === key);
      if (same) {
        // Identical text is a repeat ("Bought Film Roll ×4"; a warning never counts up),
        // different numbers are progress ("(4/6)" replaces "(3/6)").
        if (same.text === (t.text || '')) { if (kind !== 'warn') same.n++; } else same.text = t.text || '';
        item.lines = [...item.lines.filter((l) => l !== same), same];
      } else {
        item.lines.push({ key, text: t.text || '', n: 1 });
        while (item.lines.length > MAX_LINES) item.lines.shift();
      }
    }
    if (this.visible.includes(item)) item.expires = now + toastLife(kind);
  }

  /** The newest card (visible or queued) of a group that may still take a toast in. */
  _mergeTarget(group, kind, now) {
    const all = this.items.filter((i) => i.group === group);
    all.sort((a, b) => b.touched - a.touched);
    const i = all[0];
    if (!i) return null;
    const window = kind === 'xp' ? XP_WINDOW : MERGE_WINDOW;
    // A card still on screen takes its group's toasts in however long it has been up.
    if (this.visible.includes(i) && i.expires > now) return i;
    return now - i.touched <= window ? i : null;
  }

  _attachRep(host, rep) {
    host.reps.set(rep.title, (host.reps.get(rep.title) || 0) + rep.n);
    host.rev++;
  }

  /**
   * Add a toast. Returns {item, merged, shown[], gone[]}: `shown` are cards that just
   * came on screen (play their sound), `gone` are cards that just left it.
   */
  push(t, now) {
    if (!t) return { item: null, merged: false, shown: [], gone: [] };
    const kind = t.kind || 'info';
    if (kind === 'rep') {
      const rep = { title: t.title || 'Reputation', n: repAmount(t.text), text: t.text || '', icon: t.icon, at: now };
      const host = this.items.filter((i) => isHost(i) && now - i.touched <= REP_WINDOW).sort((a, b) => b.touched - a.touched)[0];
      if (host) { this._attachRep(host, rep); return { item: host, merged: true, ...this._settle(now) }; }
      this.pendingRep.push(rep);
      return { item: null, merged: true, ...this._settle(now) };
    }
    const group = toastGroup(t);
    let item = this._mergeTarget(group, kind, now);
    const merged = !!item;
    if (item) this._merge(item, t, now);
    else {
      item = this._new(t, now);
      // Warnings answer what the player just did on the open screen: they skip the queue.
      if (kind === 'warn') this._show(item, now, true);
      else this.queue.push(item);
    }
    // Reputation that arrived just before its cause joins it now.
    if (isHost(item) && this.pendingRep.length) {
      for (const rep of this.pendingRep) this._attachRep(item, rep);
      this.pendingRep = [];
    }
    const res = this._settle(now);
    if (!merged && kind === 'warn') res.shown.unshift(item);
    return { item, merged, ...res };
  }

  _show(item, now, front = false) {
    let life = toastLife(item.kind);
    if (this.queue.length) life = Math.max(QUEUED_MIN_LIFE, life * 0.75);
    item.expires = now + life;
    item.shownAt = now;
    if (front && this.visible.length >= this.max) {
      // A warning takes the oldest slot; that card goes back to wait at the head of the queue.
      const out = this.visible.shift();
      out.expires = Infinity;
      this.queue.unshift(out);
    }
    this.visible.push(item);
  }

  /** Expire, release lone reputation, promote queued cards. Returns {shown, gone}. */
  _settle(now) {
    const gone = this.visible.filter((i) => i.expires <= now);
    if (gone.length) this.visible = this.visible.filter((i) => i.expires > now);
    const keep = [];
    for (const rep of this.pendingRep) {
      if (now - rep.at < REP_WAIT) { keep.push(rep); continue; }
      // Nothing caused it on screen: a lone, quiet card of its own (rare).
      const item = this._new({ kind: 'rep', title: rep.title, text: rep.text, icon: rep.icon }, now);
      this.queue.push(item);
    }
    this.pendingRep = keep;
    const shown = [];
    while (!this.held && this.visible.length < this.max && this.queue.length) {
      const item = this.queue.shift();
      this._show(item, now);
      shown.push(item);
    }
    return { shown, gone };
  }

  /** Call every frame. Returns {shown, gone}. */
  tick(now) { return this._settle(now); }

  /** Remove and return toasts whose time is up (kept for older callers). */
  expire(now) { return this._settle(now).gone; }

  /**
   * Change how many cards may show (one while an optic is raised: the top margin above the
   * viewfinder holds one). Cards over the new limit go back to the head of the queue,
   * unread; a larger limit brings waiting cards up. Returns {shown, gone}.
   */
  setMax(n, now) {
    n = Math.max(1, n | 0);
    if (n === this.max) return { shown: [], gone: [] };
    this.max = n;
    const gone = [];
    while (this.visible.length > n) {
      const i = this.visible.findIndex((x) => x.kind !== 'warn');
      if (i < 0) break;
      const [out] = this.visible.splice(i, 1);
      out.expires = Infinity;
      gone.push(out);
    }
    this.queue = [...gone, ...this.queue];
    const res = this._settle(now);
    return { shown: res.shown, gone: gone.concat(res.gone) };
  }

  /**
   * Hold the stack while a screen is open: cards on screen (except warnings) go back to
   * the head of the queue, unread, and come out again when the hold ends.
   */
  setHeld(on, now) {
    on = !!on;
    if (on === this.held) return { shown: [], gone: [] };
    this.held = on;
    if (on) {
      const back = this.visible.filter((i) => i.kind !== 'warn');
      this.visible = this.visible.filter((i) => i.kind === 'warn');
      for (const i of back) i.expires = Infinity;
      this.queue = [...back, ...this.queue];
      return { shown: [], gone: back };
    }
    return this._settle(now);
  }
}
