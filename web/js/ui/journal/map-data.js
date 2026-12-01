// Pure map content: which markers and trails the map shows. The map never shows birds,
// never shows a secret place before the player has discovered it, and never shows the
// position of anything on ground the player has not explored (except the cabin).

import { poiIcon, poiKindLabel } from './journal-logic.js';
// Namespace import: turnInTarget is P1's (quest-logic.js); a local fallback covers builds
// where it is not there yet.
import * as questLogic from './quest-logic.js';
import { trackedQuest } from '../hud/quest.js'; // [S1] the guidance target

const { objectiveRows } = questLogic;

/**
 * [S1] The tracker's person (or the desk, or a known place) as its own map marker:
 * {key: 'target', type: 'target', x, z, icon, label: "Mara – hand in", sub, nearHome}.
 * Round 9 friend test: Mara's pin sat under the home icon and the map never said "hand in
 * here". The marker is drawn above and beside the cabin when it stands on the porch
 * (`nearHome`), and its label is never quietened. Null when the tracker names nobody.
 */
export function targetMarker({ questStates, quests, npcs, pois, home, locations, flags }) {
  let q = null;
  try { q = trackedQuest({ quests: questStates || {}, journal: { locations: locations || {} }, flags: flags || {} }, quests || {}, 3, { npcs, pois, home }); } catch { q = null; }
  const t = q?.target;
  if (!t) return null;
  const icon = t.kind === 'desk' ? 'cabin' : t.kind === 'place' ? 'quest' : 'npc';
  const nearHome = !!home && Math.hypot(t.x - home.x, t.z - home.z) < NEAR_HOME_M;
  // lifted beside the spot whenever another pin names it: the cabin, or Finn's shop
  const lift = nearHome || (t.kind === 'person' && !!shopAt(pois, t));
  return { key: 'target', type: 'target', rim: true, x: t.x, z: t.z, icon, label: t.label, name: t.name, sub: q.name, nearHome, lift, npc: t.npc || '', questId: q.id };
}
/** Metres from the cabin within which the tracker's pin is lifted beside the home icon. */
export const NEAR_HOME_M = 25;

/** Metres around the cabin that count as the home valley (core.HomeRadius). */
export const HOME_RADIUS = 450;
/** Place kinds the starting Trail Map already shows in the home valley ("the main landmarks"). */
const HOME_PLACE_KINDS = new Set(['shop', 'ranger_station', 'research_site', 'watchtower', 'landmark', 'viewpoint', 'hide', 'camp', 'pond']);

/**
 * Where a finished quest is handed in: {npc} for an NPC giver, {poi: 'cabin'} for the
 * research board. Uses P1's quest-logic turnInTarget() when it exists.
 */
export function turnInFor(def, npcs) {
  if (!def) return null;
  try {
    const t = typeof questLogic.turnInTarget === 'function' ? questLogic.turnInTarget(def, npcs) : null;
    if (t && (t.npc || t.poi)) return t;
  } catch { /* fall back below */ }
  if (!def.giver) return null;
  if (def.giver === 'board') return { poi: 'cabin', text: 'Hand it in at the Research Desk' };
  return { npc: def.giver };
}

/**
 * True for a POI the starting Trail Map shows before it is visited: the valley's own
 * (authored, non-hidden) places. Generated places (ids with '@') are found by walking.
 */
export function isHomePlace(poi, home) {
  if (!poi || poi.hidden || isUnmarked(poi) || !HOME_PLACE_KINDS.has(poi.kind) || !poi.pos || String(poi.id).includes('@')) return false;
  const hx = home?.x ?? 0, hz = home?.z ?? 0;
  return Math.hypot(poi.pos.x - hx, poi.pos.z - hz) <= HOME_RADIUS;
}

/**
 * [R5] A place the story asks the player to find (the Old Watchtower: "look for a
 * roofline above the trees"): POI data `unmarked`. Never on the map, and never a quest
 * pin, before it is discovered.
 */
export function isUnmarked(poi) {
  const v = poi?.data?.unmarked;
  return v === '1' || v === 'true' || v === true;
}

/** [S1] The shop POI a person stands at (within SHOP_NEAR_M), or null. */
export const SHOP_NEAR_M = 15;
export function shopAt(pois, pos) {
  if (!pos) return null;
  for (const p of (pois instanceof Map ? pois.values() : Object.values(pois || {}))) {
    if (p?.kind === 'shop' && p.pos && !p.hidden && Math.hypot(p.pos.x - pos.x, p.pos.z - pos.z) < SHOP_NEAR_M) return p;
  }
  return null;
}

/** NPC ids that give at least one quest (people, not birds: always on the map). */
export function questGivers(quests) {
  const out = new Set();
  for (const def of Object.values(quests || {})) if (def?.giver && def.giver !== 'board') out.add(def.giver);
  return out;
}

/**
 * Trails to draw. stats.mapDetail 0 = landmarks only (no trails), >= 1 = trails.
 * Hidden trails appear only when the server has revealed them (Profile.trails).
 */
export function visibleTrails(trails, mapDetail, revealedIds) {
  if ((mapDetail || 0) < 1) return [];
  const revealed = new Set(revealedIds || []);
  return (trails || []).filter((t) => t.points && t.points.length >= 2 && (!t.hidden || revealed.has(t.id)));
}

/**
 * Marker descriptors {key, type, x, z, icon, label, sub[, unvisited][, turnIn][, rim]}.
 *   home    the cabin, always
 *   place   every entry of Journal.locations; plus the non-hidden home-valley places the
 *           starting Trail Map shows, as `unvisited` until discovered (no XP: client only)
 *   npc     every quest giver from the start (people, not birds) and anyone met (met:<id>)
 *   quest   objective markers of tracked quests: discover / talk targets that are known
 *           (a discovered place, a marked NPC or home place, or a visible POI on explored
 *           ground); and a turn-in marker (`turnIn`, `rim`) for every complete quest
 * `pois` is a Map or object of id -> core.POI the client has received.
 */
export function buildMarkers({ locations, pois, npcs, flags, quests, questStates, home, isExplored }) {
  const out = [];
  const poiList = pois instanceof Map ? pois : new Map(Object.entries(pois || {}));
  const discovered = locations || {};
  const homeMarker = { key: 'home', type: 'home', x: home.x, z: home.z, icon: 'cabin', label: 'Naturalist Cabin', sub: 'Home' };
  out.push(homeMarker);

  for (const [id, loc] of Object.entries(discovered)) {
    if (!loc?.pos) continue;
    out.push({ key: 'loc:' + id, type: 'place', x: loc.pos.x, z: loc.pos.z, icon: poiIcon(loc.kind), label: loc.name, sub: poiKindLabel(loc.kind) });
  }
  // [P7] the Trail Map's "main landmarks": known home places, faint until visited
  const homePlaces = new Set();
  for (const poi of poiList.values()) {
    if (!isHomePlace(poi, home)) continue;
    homePlaces.add(poi.id);
    if (discovered[poi.id]) continue;
    out.push({ key: 'loc:' + poi.id, type: 'place', unvisited: true, x: poi.pos.x, z: poi.pos.z, icon: poiIcon(poi.kind), label: poi.name, sub: 'Not yet visited' });
  }

  const givers = questGivers(quests);
  const npcPos = new Map();
  const marked = new Set();
  for (const npc of Object.values(npcs || {})) {
    const poi = poiList.get(npc.poi);
    if (!poi) continue;
    npcPos.set(npc.id, poi.pos);
    if (flags?.['met:' + npc.id] || givers.has(npc.id)) {
      marked.add(npc.id);
      // someone on the cabin porch shares the cabin's label ("Naturalist Cabin · Mara")
      if (Math.hypot(poi.pos.x - home.x, poi.pos.z - home.z) < 15) homeMarker.label += ' · ' + npc.name;
      // [S1] Round 9: "the map showed no shop". Finn stands at his stall, so the shop's own
      // pin sat under his and its name went quiet: the person's pin is the shop, named.
      const shop = shopAt(poiList, poi.pos);
      if (shop) {
        const i = out.findIndex((m) => m.key === 'loc:' + shop.id);
        if (i >= 0) out.splice(i, 1);
        out.push({ key: 'npc:' + npc.id, type: 'npc', shop: shop.id, x: poi.pos.x, z: poi.pos.z, icon: 'shop', label: `${shop.name} · ${npc.name}`, sub: `${npc.role} · Shop` });
        continue;
      }
      out.push({ key: 'npc:' + npc.id, type: 'npc', x: poi.pos.x, z: poi.pos.z, icon: 'npc', label: npc.name, sub: npc.role });
    }
  }

  // [S1] whoever the tracker names, with a marker of their own (see targetMarker)
  const target = targetMarker({ questStates, quests, npcs, pois: poiList, home, locations: discovered, flags });
  if (target) out.push(target);
  const turnIns = new Map(); // "x,z" -> marker (several quests to one giver share a pin)
  for (const def of Object.values(quests || {})) {
    const state = questStates?.[def.id];
    if (state?.status === 'complete') {
      const t = turnInFor(def, npcs);
      let pos = null, who = '';
      if (t?.npc) { pos = npcPos.get(t.npc); who = npcs?.[t.npc]?.name || ''; }
      else if (t?.poi === 'cabin' || t?.poi === 'home') { pos = home; who = 'the cabin'; }
      else if (t?.poi) { const loc = discovered[t.poi]; const poi = poiList.get(t.poi); pos = loc?.pos || poi?.pos || null; who = loc?.name || poi?.name || ''; }
      if (pos) {
        const k = `${Math.round(pos.x)},${Math.round(pos.z)}`;
        const prev = turnIns.get(k);
        if (prev) { prev.count++; prev.label = `Hand in ${prev.count} quests`; prev.sub = who ? `Return to ${who}` : prev.sub; }
        else {
          let label = t.text || (t.npc ? `Return to ${who || 'the giver'}` : 'Hand it in at the Research Desk');
          // [S1] the tracker's own marker already says "Mara – hand in" here: no second label (a count still shows)
          if (target && Math.hypot(target.x - pos.x, target.z - pos.z) < 1) label = '';
          const m = { key: 'turnin:' + def.id, type: 'quest', turnIn: true, rim: true, x: pos.x, z: pos.z, icon: 'quest', label, sub: def.name, count: 1 };
          turnIns.set(k, m);
          out.push(m);
        }
      }
    }
    if (!state?.tracked || (state.status !== 'active' && state.status !== 'complete')) continue;
    for (const row of objectiveRows(def, state)) {
      if (row.done) continue;
      const obj = def.objectives.find((o) => o.id === row.id);
      if (!obj || (obj.kind !== 'discover' && obj.kind !== 'talk')) continue;
      let pos = null;
      if (obj.kind === 'discover') {
        const loc = discovered[obj.target];
        const poi = poiList.get(obj.target);
        if (loc?.pos) pos = loc.pos;
        else if (poi && !poi.hidden && !isUnmarked(poi) && (homePlaces.has(poi.id) || isExplored?.(poi.pos.x, poi.pos.z))) pos = poi.pos;
      } else {
        const p = npcPos.get(obj.target);
        if (p && (marked.has(obj.target) || isExplored?.(p.x, p.z))) pos = p;
      }
      if (pos) out.push({ key: `quest:${def.id}:${obj.id}`, type: 'quest', x: pos.x, z: pos.z, icon: 'quest', label: obj.text, sub: def.name });
    }
    // [search-area hook] the place the quest points to (QuestState.area: a named circle, never a bird)
    const area = state.status === 'active' ? state.area : null;
    if (area && Number.isFinite(area.x) && Number.isFinite(area.z)) {
      out.push({ key: `quest:${def.id}:area`, type: 'quest', x: area.x, z: area.z, icon: 'quest', label: area.name ? area.name[0].toUpperCase() + area.name.slice(1) : def.name, sub: def.name, radius: area.radius || 0 });
    }
  }
  return out;
}

/** Group sampled trail points into segments to draw, skipping segments on unexplored ground. */
export function trailSegments(trail, isExplored, step = 1) {
  const segs = [];
  let cur = null;
  const pts = trail.points;
  for (let i = 0; i < pts.length; i += step) {
    const p = pts[i];
    if (isExplored(p.x, p.z)) {
      if (!cur) segs.push((cur = []));
      cur.push(p);
    } else cur = null;
  }
  return segs.filter((s) => s.length >= 2);
}

// [P7] people come before places: they are who the player is looking for
const LABEL_PRIORITY = { target: -1, quest: 0, home: 1, npc: 2, place: 3, unvisited: 4 }; // where to go next first ([S1] the tracker's person before all)

/**
 * Which marker labels to hide so that none overlap: greedy by priority (home, quest
 * markers, places, then people), labels drawn to the right of their icon. [P7] A label
 * also gives way to any other marker's icon, so no label runs under a pin.
 * items: [{key, type, x, y, label}] in screen px. Returns a Set of keys to quieten.
 */
export function quietLabels(items, { charW = 6.8, pad = 30, h = 18, icon = 13 } = {}) {
  const rank = (it) => LABEL_PRIORITY[it.unvisited ? 'unvisited' : it.type] ?? 9;
  const sorted = [...items].sort((a, b) => rank(a) - rank(b));
  const icons = items.map((it) => ({ key: it.key, x0: it.x - icon, x1: it.x + icon, y0: it.y - icon, y1: it.y + icon }));
  const boxes = [], quiet = new Set(), left = new Set();
  const hit = (a, b) => a.x0 < b.x1 && a.x1 > b.x0 && a.y0 < b.y1 && a.y1 > b.y0;
  for (const it of sorted) {
    const w = pad + String(it.label || '').length * charW;
    const box = { x0: it.x + icon - 2, x1: it.x + w, y0: it.y - h / 2, y1: it.y + h / 2 };
    // icons sharing this marker's spot (Mara on the cabin porch) do not block its label
    // a quest label (where to go next) is placed first and only ever yields to another label
    if (it.type === 'target') { boxes.push(box); continue; } // [S1] never quietened: it is where to go
    if (!it.label) { quiet.add(it.key); continue; } // [S1] a marker with nothing to say takes no room
    const blocked = (bx) => boxes.some((b) => hit(bx, b)) || (it.type !== 'quest' && icons.some((b) => b.key !== it.key && Math.abs(b.x0 + icon - it.x) + Math.abs(b.y0 + icon - it.y) > icon && hit(bx, b)));
    if (blocked(box)) {
      // [INT] round 8: Professor Alder's pin sat unlabelled beside Creekside. A label
      // with no room on the right tries the left of its icon before it goes quiet.
      // Not for a person whose spot a stronger marker already names (Mara on the cabin
      // porch: the cabin's label reads "Naturalist Cabin · Mara").
      const apart = !items.some((o) => o.key !== it.key && rank(o) < rank(it) && Math.abs(o.x - it.x) + Math.abs(o.y - it.y) <= icon);
      const lbox = { x0: it.x - w, x1: it.x - icon + 2, y0: box.y0, y1: box.y1 };
      if (it.type === 'npc' && apart && !blocked(lbox)) { boxes.push(lbox); left.add(it.key); continue; }
      quiet.add(it.key); continue;
    }
    boxes.push(box);
  }
  quiet.left = left; // [INT] keys whose label is drawn to the left of the icon
  return quiet;
}
