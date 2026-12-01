// [S4] The Character page's abilities card for a beginner: only what is worth reading
// now (the instruments in hand, and anything a skill, item or meal has changed), under
// a few plain headings. Everything else waits behind "All details". Pure, no DOM.

/**
 * The stats of a brand-new naturalist with nothing equipped (core.BaseStats in Go;
 * internal/game/s4_basestats_test.go keeps the two in step). A stat absent here
 * starts at 0 (flags "No", percentages 0 %).
 */
export const BASE_STATS = Object.freeze({
  hearRange: 1, focusBonus: 0.35, dirAccuracy: 0.25, distAcc: 0.15, clueSlots: 2,
  recRange: 25, recQuality: 0.4,
  binoZoom: 6, binoFov: 48, binoStability: 0.35, binoFocus: 1.2, binoClarity: 0.5, binoWeight: 0.6, lowLight: 0.2,
  camZoom: 3, camStability: 0.4, camFocus: 1.0, camQuality: 0.6, camBurst: 1, camNoise: 0.5, camReady: 0.6, filmCap: 12,
  observeSpeed: 1, nakedEye: 1, moveSense: 18, settle: 1, trackSigns: 20,
  stealth: 1, crouchBonus: 0.75, moveSpeed: 1, stamina: 6, trailSense: 12, familiarity: 1,
  capacity: 9, packW: 3, packH: 3, xpMult: 1, creditMult: 1,
});

/** The rows that describe an instrument, shown whenever it is equipped (slot → keys). */
export const GEAR_ROWS = Object.freeze({
  optics: { title: 'Binoculars', keys: ['binoZoom', 'binoFov', 'binoClarity', 'lowLight'] },
  camera: { title: 'Camera', keys: ['camZoom', 'camQuality', 'filmCap'] },
  audio: { title: 'Recorder', keys: ['recRange', 'recQuality', 'recFocus', 'spectrogram'] },
});

// Stats that only matter with their instrument in hand: never listed as a change
// without it (they would describe gear the player does not carry).
const GEAR_GROUPS = { optics: 'optics', camera: 'camera' };
const RECORDER_KEYS = new Set(['recRange', 'recQuality', 'recFocus', 'spectrogram', 'audioAssist']);
// Folded into the "Pack" row instead of listed one by one.
const PACK_KEYS = new Set(['capacity', 'packW', 'packH']);

const near = (a, b) => Math.abs(a - b) < 1e-6;

/** Is this stat different from a new naturalist's? */
export function changedStat(key, value) {
  const v = Number(value);
  if (!Number.isFinite(v)) return false;
  return !near(v, BASE_STATS[key] ?? 0);
}

/** Does a stat carry information worth a row (a "No" flag or a 0 % never does)? */
function meaningful(key, value, info) {
  const v = Number(value);
  if (!Number.isFinite(v)) return false;
  if (info?.unit === 'flag') return v >= 1;
  if (info?.unit === '%' || info?.unit === 'lvl' || info?.unit === 'pts') return v > 0;
  return true;
}

/**
 * The beginner's view of the abilities card.
 * @param {object} stats    state.stats (wire keys)
 * @param {object} info     STAT_INFO (label, unit, group)
 * @param {object} equipped profile.equipped (slot → item id)
 * @returns {{sections: {title: string, rows: {key, value, info}[]}[], pack: {w, h}|null, shown: number, total: number}}
 */
export function abilitySummary(stats, info, equipped = {}) {
  const sections = [];
  const used = new Set();
  let total = 0;
  for (const key of Object.keys(info || {})) if (typeof stats?.[key] === 'number') total++;
  const row = (key) => ({ key, value: stats[key], info: info[key] });

  for (const [slot, def] of Object.entries(GEAR_ROWS)) {
    if (!equipped?.[slot]) continue;
    const rows = def.keys.filter((k) => typeof stats?.[k] === 'number' && meaningful(k, stats[k], info[k])).map(row);
    rows.forEach((r) => used.add(r.key));
    if (rows.length) sections.push({ title: def.title, rows });
  }

  const changed = [];
  for (const [key, meta] of Object.entries(info || {})) {
    const v = stats?.[key];
    if (typeof v !== 'number' || used.has(key) || PACK_KEYS.has(key)) continue;
    const gear = GEAR_GROUPS[meta.group];
    if (gear && !equipped?.[gear]) continue;
    if (RECORDER_KEYS.has(key) && !equipped?.audio) continue;
    if (!changedStat(key, v) || !meaningful(key, v, meta)) continue;
    changed.push(row(key));
  }
  if (changed.length) sections.push({ title: 'Senses and fieldcraft', rows: changed });

  const w = stats?.packW, h = stats?.packH;
  const pack = typeof w === 'number' && typeof h === 'number' ? { w, h } : null;
  const shown = sections.reduce((n, s) => n + s.rows.length, 0) + (pack ? 1 : 0);
  return { sections, pack, shown, total };
}
