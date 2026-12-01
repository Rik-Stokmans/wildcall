// A quest's search area (proto.QuestState.area: {name, x, z, radius}): the place a quest
// points the player to, e.g. "the low bushes beside the old trail" for The Unseen Singer.
// It is a named circle on the ground, never a bird. Shown as:
//   * a soft amber band on the compass strip, as wide as the circle looks from here, with
//     the distance under it (createCompassArea, hooked in from hud/index.js);
//   * a line under the quest tracker ("Search the low bushes beside the old trail");
//   * a quest marker on the minimap and the big map (journal/map-data.js buildMarkers).
// Pure helpers first (tested in search-area.test.js), then the small DOM part.
import { headingTo, stripOffset, relBearing } from './compass.js';
import { trackedQuest, distanceWords } from './quest.js'; // [S1] the person pin
import { icon } from '../kit.js';

/**
 * [R4] Quests whose area marks a plant to pick rather than a place to listen (mirrors
 * internal/content ForageGuideQuest): Tea at the Cabin hands the first forage over.
 */
export const FORAGE_AREA_QUESTS = new Set(['tea_at_the_cabin', 'a_fair_share']); // [INT] mirrors content.ForageGuideQuests

/**
 * The search area to show: the tracked active quest's area, else the first active quest
 * with one. Returns null or { questId, name, x, z, radius, kind } (kind 'forage' for a
 * plant to pick, else 'search').
 */
export function questSearchArea(profile) {
  let any = null;
  for (const [id, qs] of Object.entries(profile?.quests || {})) {
    const a = qs?.area;
    if (!a || qs.status !== 'active' || !Number.isFinite(a.x) || !Number.isFinite(a.z)) continue;
    const out = { questId: id, name: a.name || '', x: a.x, z: a.z, radius: Math.max(0, a.radius || 0), kind: FORAGE_AREA_QUESTS.has(id) ? 'forage' : 'search' };
    if (qs.tracked) return out;
    if (!any) any = out;
  }
  return any;
}

/**
 * Where the area sits on the compass strip (±halfSpan rad around the heading).
 * Returns { offset (-1..1, or null when off the strip), width (strip fraction), dist (m to
 * the edge of the circle, 0 inside), inside }.
 */
export function areaOnStrip(area, px, pz, yaw, halfSpan) {
  const dx = area.x - px, dz = area.z - pz;
  const centre = Math.hypot(dx, dz);
  const r = area.radius || 0;
  const inside = centre <= r;
  const dist = Math.max(0, centre - r);
  if (inside) return { offset: null, width: 0, dist: 0, inside: true };
  const bearing = headingTo(px, pz, area.x, area.z);
  const half = Math.asin(Math.min(1, r / Math.max(centre, 1e-3)));
  const offset = stripOffset(bearing, yaw, halfSpan + half);
  const width = Math.min(1, Math.max(0.02, (2 * half) / (2 * halfSpan)));
  return { offset: offset == null ? null : Math.max(-1, Math.min(1, offset * (halfSpan + half) / halfSpan)), width, dist, inside: false };
}

/**
 * The tracker line: "Search the low bushes beside the old trail"; for a plant to pick
 * (kind 'forage'): "Pick from the elder by the cabin (E beside it)".
 */
export function areaLine(area, inside, from) {
  if (!area?.name) return '';
  // [S3 hook] a plant to pick names itself and what it looks like ("Water Mint: low,
  // purple-flushed leaves by the cabin"); with the player's feet the line adds how far
  // and which way: "…, 80 m north", and close by: "… - press E beside it".
  if (area.kind === 'forage' && from && Number.isFinite(from.x)) {
    const d = Math.hypot(area.x - from.x, area.z - from.z);
    if (d <= Math.max(area.radius || 0, 4)) return `${area.name} - right here: walk up to it and press E`;
    return `${area.name}, ${areaDistance(d)} ${compassWord(headingTo(from.x, from.z, area.x, area.z))}`;
  }
  if (area.kind === 'forage') return inside ? `You are at ${area.name}: press E beside it to pick` : `Pick from ${area.name} (E beside it)`;
  return inside ? `You are at ${area.name}: listen, then look low` : `Search ${area.name}`;
}

/**
 * [INT round 9] The plant line of a quest that is not the one in the tracker: "Tea at the
 * Cabin: Stinging Nettle: a bed of tall, toothed leaves by the cabin, 80 m north".
 */
export function otherAreaLine(area, questDefs, from) {
  const line = areaLine(area, false, from);
  if (!line) return '';
  const name = questDefs?.[area.questId]?.name;
  return name ? `${name}: ${line}` : line;
}

/** [S3 hook] Eight-point compass word for a heading in radians (0 = north, clockwise). */
export function compassWord(h) {
  const words = ['north', 'north-east', 'east', 'south-east', 'south', 'south-west', 'west', 'north-west'];
  const i = Math.round((((h % (2 * Math.PI)) + 2 * Math.PI) % (2 * Math.PI)) / (Math.PI / 4)) % 8;
  return words[i];
}

/** Distance words for the compass pin: "85 m", "1.2 km". */
export function areaDistance(m) {
  if (!(m > 0)) return '';
  return m >= 1000 ? `${(m / 1000).toFixed(1)} km` : `${Math.round(m / 5) * 5 || Math.round(m)} m`;
}

/**
 * [S1] Where the person pin sits on the compass strip. Unlike the area band it never
 * leaves the strip: behind or to the side it waits at the edge (`edge` -1 / 1) with an
 * arrow, inside the strip's soft fade, so the person is always findable.
 * Returns { offset (-PIN_EDGE..PIN_EDGE), edge (-1|0|1), dist }.
 */
export const PIN_EDGE = 0.62;
export function pinOnStrip(target, px, pz, yaw, halfSpan) {
  const dist = Math.hypot(target.x - px, target.z - pz);
  const rel = relBearing(headingTo(px, pz, target.x, target.z), yaw);
  const off = rel / halfSpan;
  if (Math.abs(off) <= PIN_EDGE) return { offset: off, edge: 0, dist };
  return { offset: Math.sign(off) * PIN_EDGE, edge: Math.sign(off), dist };
}

/** The pin's words: "Mara 140 m"; beside them just the name. */
export function pinText(target, dist) {
  const who = target.kind === 'desk' ? 'Desk' : target.name;
  return dist < 12 ? who : `${who} ${distanceWords(dist)}`;
}

/**
 * [S1] The person pin on the compass: an amber head with a person (or cabin, for the
 * Research Desk) and the name and distance under the strip. Same amber as the search band.
 */
function createPersonPin(ctx, strip) {
  let node = null, text = null, arrow = null, last = { left: '', text: '', edge: 9, shown: null, kind: '' };
  let target = null, frames = 0;
  const host = () => strip.parentElement || strip;
  function make(kind) {
    node?.remove();
    node = document.createElement('div');
    node.className = 'hud-person-pin';
    Object.assign(node.style, { position: 'absolute', top: '0', left: '50%', width: '0', height: '100%', pointerEvents: 'none', zIndex: '2' });
    const head = document.createElement('div');
    Object.assign(head.style, {
      position: 'absolute', left: '-10px', top: '6px', width: '20px', height: '20px', borderRadius: '50%',
      background: '#E3A25E', boxShadow: '0 0 0 1.5px #F2EBDD, 0 0 10px 2px rgba(240,195,142,.55), 0 1px 3px rgba(30,22,14,.6)',
      display: 'flex', alignItems: 'center', justifyContent: 'center', color: '#24402F',
    });
    const ico = icon(kind === 'desk' ? 'cabin' : kind === 'place' ? 'quest' : 'npc', 13);
    ico.setAttribute('stroke-width', '2.4');
    head.appendChild(ico);
    arrow = document.createElement('b');
    Object.assign(arrow.style, { position: 'absolute', top: '8px', font: '700 12px/1 var(--font-ui)', color: '#F0C38E', textShadow: '0 1px 2px rgba(30,22,14,.9)' });
    text = document.createElement('span');
    Object.assign(text.style, {
      position: 'absolute', left: '0', top: '37px', transform: 'translateX(-50%)', whiteSpace: 'nowrap',
      font: '700 11px/1 var(--font-ui)', letterSpacing: '.03em', color: '#F0C38E',
      textShadow: '0 1px 2px rgba(30,22,14,.95), 0 0 6px rgba(30,22,14,.6)',
    });
    node.append(head, arrow, text);
    host().appendChild(node);
    last = { left: '', text: '', edge: 9, shown: true, kind };
  }
  const show = (on) => { if (last.shown !== on) { last.shown = on; if (node) node.style.display = on ? '' : 'none'; } };
  return {
    get target() { return target; },
    update(px, pz, yaw, halfSpan) {
      if (!(frames++ % 15)) {
        try { target = trackedQuest(ctx.state?.profile, ctx.state?.quests)?.target || null; } catch { target = null; }
      }
      if (!target) { show(false); return; }
      if (!node || last.kind !== target.kind) make(target.kind);
      show(true);
      const s = pinOnStrip(target, px, pz, yaw, halfSpan);
      const left = `${(50 + s.offset * 50).toFixed(1)}%`;
      if (left !== last.left) { last.left = left; node.style.left = left; }
      if (s.edge !== last.edge) {
        last.edge = s.edge;
        arrow.textContent = s.edge < 0 ? '‹' : s.edge > 0 ? '›' : '';
        arrow.style.left = s.edge < 0 ? '-22px' : '14px';
      }
      const t = pinText(target, s.dist);
      if (t !== last.text) { last.text = t; text.textContent = t; }
    },
  };
}

/** Compass band for the area (one element, no per-frame allocation, writes only on change). */
export function createCompassArea(ctx, strip) {
  const person = createPersonPin(ctx, strip); // [S1] whoever the tracker names
  let node = null, label = null, lastLeft = '', lastWidth = '', lastText = '', lastShown = null;
  let stripW = 0, frames = 0;
  function make() {
    node = document.createElement('div');
    node.className = 'hud-area-band';
    node.appendChild(document.createElement('i'));
    label = document.createElement('span');
    node.appendChild(label);
    strip.appendChild(node);
  }
  const show = (on) => { if (lastShown !== on) { lastShown = on; if (node) node.style.display = on ? '' : 'none'; } };
  return {
    person,
    update(px, pz, yaw, halfSpan) {
      person.update(px, pz, yaw, halfSpan); // [S1]
      const area = questSearchArea(ctx.state?.profile);
      if (!area) { show(false); return; }
      const s = areaOnStrip(area, px, pz, yaw, halfSpan);
      if (s.offset == null) { show(false); return; }
      if (!node) make();
      show(true);
      if (!(frames++ % 120) || !stripW) stripW = strip.clientWidth || 600; // a layout read now and then, not every frame
      const left = `${(50 + s.offset * 50).toFixed(1)}%`;
      const width = `${Math.max(12, Math.round(s.width * stripW))}px`;
      if (left !== lastLeft) { lastLeft = left; node.style.left = left; }
      if (width !== lastWidth) { lastWidth = width; node.firstChild.style.width = width; node.firstChild.style.marginLeft = `-${parseInt(width, 10) / 2}px`; }
      const text = areaDistance(s.dist);
      if (text !== lastText) { lastText = text; label.textContent = text; }
    },
  };
}
