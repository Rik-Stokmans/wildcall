// Stance indicator in #tool-overlay (styled by css/tools.css, "tool-stance"): one cream
// HUD chip with the current stance's 20 px pictogram and its word ("Crouched"). It
// shows for a couple of seconds after a stance change and then fades away (spec §29.1:
// the HUD stays subtle). DOM only; the fade curve is stance.js indicatorAlpha.
import { indicatorAlpha } from './stance.js';

const ICONS = {
  // 20×20 line pictograms: head + body, drawn in currentColor.
  stand: '<circle cx="10" cy="3.2" r="2"/><path d="M10 6v6.5M10 12.5l-2.6 5.8M10 12.5l2.6 5.8M10 7.8l-3.4 3.4M10 7.8l3.4 3.4"/>',
  crouch: '<circle cx="10.5" cy="6.4" r="2"/><path d="M10 9.2l-1.6 4.6M8.4 13.8l3.8 1.2-1.2 3.6M8.4 13.8l-1.4 4.4M9.8 10.4l3.4 1.8"/>',
  sit: '<circle cx="8" cy="5" r="2"/><path d="M8 7.8v6.2h6l1 4.4M8 10.2l3.6 1.8M3.5 18.4h13"/>',
  prone: '<circle cx="16.4" cy="13.4" r="2"/><path d="M14 15.4H5.2M5.2 15.4l-3 1.6M14 15.4l-1.2 2.6M10.8 15.4l1.4 2.4"/>',
};

/** The word on the chip for each stance. */
export const STANCE_WORDS = Object.freeze({ stand: 'Standing', crouch: 'Crouched', sit: 'Sitting', prone: 'Lying down' });

/** Normalise a stance name to one the badge can draw. */
export function badgeStance(stance) {
  return Object.prototype.hasOwnProperty.call(STANCE_WORDS, stance) ? stance : 'stand';
}

export function createStanceBadge(root) {
  root = root || document.getElementById('tool-overlay') || document.body;
  const el = document.createElement('div');
  el.className = 'tool-stance';
  el.setAttribute('aria-hidden', 'true');
  const iconEl = document.createElement('span');
  iconEl.className = 'tool-stance-icon';
  const word = document.createElement('span');
  word.className = 'tool-stance-word';
  el.append(iconEl, word);
  root.appendChild(el);
  let shown = '', alpha = -1;

  return {
    /** @param {string} stance stand|crouch|prone|sit  @param {number} since seconds since the change */
    update(stance, since, playing) {
      const k = badgeStance(stance);
      if (k !== shown) {
        iconEl.innerHTML = `<svg viewBox="0 0 20 20" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round">${ICONS[k]}</svg>`;
        word.textContent = STANCE_WORDS[k];
        el.dataset.stance = k;
        shown = k;
      }
      const a = playing ? Math.round(indicatorAlpha(since) * 100) / 100 : 0;
      if (a !== alpha) { el.style.opacity = String(a); alpha = a; }
    },
  };
}
