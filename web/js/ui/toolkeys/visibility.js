// Visibility state machine for the equipment key legend (spec §29.1: the HUD stays
// subtle). Pure: time is passed in, nothing touches the DOM.
//
//   change(now, key?)  the tool or its state changed (selected, raised, lowered,
//                recording); key names the new state ('camera:true'), so only the first
//                time of each state is shown at full strength
//   reset()      a fresh start (entering the field from the title): every state is new again
//   used(now)    the player pressed a mouse button / turned the wheel with a tool
//   view({now, mode, hints, tool, raised, focus}) → {show, strength}
//     show      'hidden' | 'panel' | 'line'   ('line' = the minimal row while an optic is raised)
//     strength  'full' | 'rest'
//
// Rules:
//  - hidden outside play (title screen, any screen open, boot);
//  - after a change: full for FULL_FOR seconds the first time that state is seen
//    (each tool's first raise, say), then the faint resting state;
//  - hands free (no tool): hidden once the full showing is over - the legend is a key
//    reference, not a finding aid, and the quick slots already show 1/2/3;
//  - a tool in hand, lowered, unused for UNSURE_AFTER seconds: full once more;
//  - focused listening dims it to rest (the HUD dims too);
//  - settings.hints off: only the resting state, for OFF_FOR seconds after a change.
export const FULL_FOR = 6;
export const UNSURE_AFTER = 10;  // after the first full showing has faded
export const OFF_FOR = 2;

export class LegendVisibility {
  constructor({ fullFor = FULL_FOR, unsureAfter = UNSURE_AFTER, offFor = OFF_FOR } = {}) {
    this.fullFor = fullFor;
    this.unsureAfter = unsureAfter;
    this.offFor = offFor;
    this.changedAt = -Infinity;
    this.fullUntil = -Infinity;
    this.lastUse = -Infinity;
    this.unsureShown = true;   // nothing to be unsure about before the first change
    this.seen = new Set();
  }

  change(now, key = '') {
    this.changedAt = now;
    const fresh = !key || !this.seen.has(key);
    if (key) this.seen.add(key);
    if (fresh) this.fullUntil = now + this.fullFor;
    else this.fullUntil = Math.min(this.fullUntil, now);
    this.lastUse = now;
    this.unsureShown = false;
  }

  reset() { this.seen.clear(); }

  /** [R4] The states already shown in full, for the per-adventure memory. */
  seenList() { return [...this.seen]; }
  /** [R4] Restore that memory (a reload or Continue must not show the legend again). */
  restore(list) { this.seen = new Set(Array.isArray(list) ? list.filter((k) => typeof k === 'string') : []); }
  /**
   * [R4] The adventure's memory arrives after the field is entered (the store binds on
   * the server's welcome), so the current state may already be showing in full. Restore
   * `list`; a state this adventure has seen goes to rest at once, and a state shown in
   * full before the memory arrived is kept as seen. Returns true when the memory grew
   * (the caller saves it).
   */
  rebind(list, now, key = '') {
    const shownBefore = !!key && this.seen.has(key);
    this.restore(list);
    if (!key) return false;
    if (this.seen.has(key)) { this.fullUntil = Math.min(this.fullUntil, now); return false; }
    if (shownBefore) { this.seen.add(key); return true; }
    return false;
  }

  used(now) {
    this.lastUse = now;
    this.unsureShown = true;   // they know what to do with it
  }

  view({ now, mode = 'play', hints = true, tool = 'none', raised = false, focus = false }) {
    if (mode !== 'play') return { show: 'hidden', strength: 'rest' };
    const show = raised && (tool === 'binoculars' || tool === 'camera') ? 'line' : 'panel';
    if (!hints) {
      return now - this.changedAt < this.offFor ? { show, strength: 'rest' } : { show: 'hidden', strength: 'rest' };
    }
    if (tool !== 'none' && !raised && !this.unsureShown && now - this.lastUse >= this.unsureAfter) {
      this.unsureShown = true;
      this.fullUntil = now + this.fullFor;
    }
    const full = now < this.fullUntil;
    if (tool === 'none' && !full) return { show: 'hidden', strength: 'rest' };
    const strength = !focus && full ? 'full' : 'rest';
    return { show, strength };
  }

  /** Seconds until the view may change by time alone (Infinity if never). */
  nextEdge(now) {
    let t = Infinity;
    if (this.fullUntil > now) t = Math.min(t, this.fullUntil - now);
    if (this.changedAt + this.offFor > now) t = Math.min(t, this.changedAt + this.offFor - now);
    if (!this.unsureShown) t = Math.min(t, Math.max(0, this.lastUse + this.unsureAfter - now));
    return t;
  }
}
