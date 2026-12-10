// [MP] Pure logic for drawing the other players (docs/contract.md MP.8): colours from
// names and ids, smooth interpolation of the 10 Hz pose stream, the name tag's fade and
// its terrain test, and the target pose per stance. No THREE, no DOM: unit-tested.

/** Most figures drawn at once (proto.LinkMaxPlayers). */
export const MAX_FIGURES = 16;
/** Seconds the drawn pose runs behind the newest sample (two 10 Hz samples of slack). */
export const INTERP_DELAY = 0.12;
/** Seconds a figure may run on past its newest sample before it holds still. */
export const MAX_EXTRAPOLATE = 0.25;
/** A jump larger than this (m) between two samples is a teleport: snap, do not glide. */
export const SNAP_DIST = 25;
/** Name tags: full until TAG_FULL m, fading to nothing at TAG_HIDE m. */
export const TAG_FULL = 60;
export const TAG_HIDE = 150;

/** Hat colours: warm, painterly, each easy to tell apart on a cream tag and in the forest. */
export const HAT_COLORS = Object.freeze([
  '#C2703D', // rust orange
  '#B5443A', // poppy red
  '#3F6FA0', // lake blue
  '#D9A93A', // mustard
  '#7A4E8C', // heather
  '#2F7D6B', // teal
  '#C4566F', // rose
  '#5E8F3A', // fern green
  '#8C5A3C', // chestnut
  '#E07F4F', // apricot
]);

/** Muted field-jacket colours (picked by player id). */
export const JACKET_COLORS = Object.freeze([
  '#6B7A4F', // olive
  '#7C6A50', // khaki brown
  '#55705E', // spruce
  '#8A7A5A', // sand
  '#6F765E', // lichen
  '#76604A', // tobacco
  '#64755A', // sage
  '#6E5E66', // dusk
]);

/** Skin tones (picked by id, so a friend always looks the same). */
export const SKIN_COLORS = Object.freeze(['#EFC9A4', '#E0B090', '#C99272', '#A8744F', '#8A5A3C', '#F3D3B8']);

/** The warm ink of a player's dot on the maps (not a quest colour). */
export const MAP_INK = '#5A3A28';

/** FNV-1a 32-bit hash of a string. */
export function hashName(s) {
  let h = 0x811c9dc5;
  for (const ch of String(s ?? '')) {
    h ^= ch.codePointAt(0);
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return h >>> 0;
}

/** The hat colour of a name: the same name always wears the same hat (case and spaces ignored). */
export function nameColor(name) {
  const key = String(name ?? '').trim().toLowerCase().replace(/\s+/g, ' ');
  return HAT_COLORS[hashName(key) % HAT_COLORS.length];
}

const pick = (list, id) => list[((Math.floor(Number(id) || 0) % list.length) + list.length) % list.length];
/** Jacket colour of a player id. */
export function jacketColor(id) { return pick(JACKET_COLORS, (Number(id) || 0) * 3 + 1); }
/** Skin tone of a player id. */
export function skinColor(id) { return pick(SKIN_COLORS, (Number(id) || 0) * 5 + 2); }

/** '#rrggbb' → 0xrrggbb (0x888888 for anything else). */
export function hexNum(css) {
  const m = /^#([0-9a-f]{6})$/i.exec(String(css || ''));
  return m ? parseInt(m[1], 16) : 0x888888;
}

/** Shortest signed angle from a to b (radians, -PI..PI). */
export function angleDelta(a, b) {
  let d = (b - a) % (Math.PI * 2);
  if (d > Math.PI) d -= Math.PI * 2;
  if (d < -Math.PI) d += Math.PI * 2;
  return d;
}

const STANCES = new Set(['stand', 'crouch', 'sit', 'prone']);
const TOOLS = new Set(['none', 'binoculars', 'camera', 'recorder']);

/** A LinkPlayer from the wire, made safe; null when it has no usable position. */
export function cleanPlayer(p) {
  if (!p || typeof p !== 'object') return null;
  const n = (v, d = 0) => (Number.isFinite(+v) ? +v : d);
  const x = +p.x, y = +p.y, z = +p.z;
  if (!Number.isFinite(x) || !Number.isFinite(y) || !Number.isFinite(z)) return null;
  const id = Math.floor(n(p.id));
  if (!(id > 0)) return null;
  return {
    id, name: String(p.name ?? ''), x, y, z,
    yaw: n(p.yaw), pitch: Math.max(-1.5, Math.min(1.5, n(p.pitch))), speed: Math.max(0, Math.min(12, n(p.speed))),
    stance: STANCES.has(p.stance) ? p.stance : 'stand',
    move: String(p.move ?? ''),
    tool: TOOLS.has(p.tool) ? p.tool : 'none',
    raised: !!p.raised,
  };
}

/**
 * Interpolation buffer for one player's pose stream. Samples are pushed with the time
 * they arrived (s); sample(now) draws the pose INTERP_DELAY behind, gliding between the
 * two samples around that moment (yaw the short way round), running on at the last
 * velocity for at most MAX_EXTRAPOLATE, and snapping on a teleport.
 */
export function createInterp(delay = INTERP_DELAY) {
  const buf = []; // {t, p}
  const out = { x: 0, y: 0, z: 0, yaw: 0, pitch: 0, speed: 0, stance: 'stand', move: '', tool: 'none', raised: false };
  return {
    get size() { return buf.length; },
    get newest() { return buf.length ? buf[buf.length - 1].p : null; },
    push(t, p) {
      const last = buf[buf.length - 1];
      if (last && Math.hypot(p.x - last.p.x, p.z - last.p.z, p.y - last.p.y) > SNAP_DIST) buf.length = 0;
      // arrival times never run backwards, and two in one frame are spread a little
      const at = last ? Math.max(t, last.t + 0.001) : t;
      buf.push({ t: at, p });
      while (buf.length > 24) buf.shift();
    },
    clear() { buf.length = 0; },
    /** The pose to draw at `now` (s), or null before the first sample. Reuses one object. */
    sample(now) {
      if (!buf.length) return null;
      const rt = now - delay;
      let a = buf[0], b = null;
      if (buf.length === 1 || rt <= a.t) return copy(out, a.p);
      for (let i = buf.length - 1; i >= 1; i--) {
        if (buf[i - 1].t <= rt) { a = buf[i - 1]; b = buf[i]; break; }
      }
      // drop samples that can no longer be needed
      while (buf.length > 2 && buf[1].t < rt - 0.5) buf.shift();
      if (rt >= buf[buf.length - 1].t) {
        // past the newest: run on at the last velocity, briefly
        const n = buf[buf.length - 1], m = buf[buf.length - 2];
        const dt = Math.max(1e-3, n.t - m.t);
        const ahead = Math.min(MAX_EXTRAPOLATE, rt - n.t);
        copy(out, n.p);
        if (n.p.speed > 0.05) {
          out.x += (n.p.x - m.p.x) / dt * ahead;
          out.y += (n.p.y - m.p.y) / dt * ahead;
          out.z += (n.p.z - m.p.z) / dt * ahead;
        }
        return out;
      }
      const k = Math.max(0, Math.min(1, (rt - a.t) / Math.max(1e-3, b.t - a.t)));
      copy(out, k < 0.5 ? a.p : b.p);
      out.x = a.p.x + (b.p.x - a.p.x) * k;
      out.y = a.p.y + (b.p.y - a.p.y) * k;
      out.z = a.p.z + (b.p.z - a.p.z) * k;
      out.yaw = a.p.yaw + angleDelta(a.p.yaw, b.p.yaw) * k;
      out.pitch = a.p.pitch + (b.p.pitch - a.p.pitch) * k;
      out.speed = a.p.speed + (b.p.speed - a.p.speed) * k;
      return out;
    },
  };
}

function copy(out, p) {
  out.x = p.x; out.y = p.y; out.z = p.z; out.yaw = p.yaw; out.pitch = p.pitch; out.speed = p.speed;
  out.stance = p.stance; out.move = p.move; out.tool = p.tool; out.raised = p.raised;
  return out;
}

/** Opacity of a name tag at a distance (m): full near, fading beyond TAG_FULL, gone at TAG_HIDE. */
export function tagOpacity(dist) {
  const d = Number(dist);
  if (!Number.isFinite(d) || d >= TAG_HIDE) return 0;
  if (d <= TAG_FULL) return 1;
  return 1 - (d - TAG_FULL) / (TAG_HIDE - TAG_FULL);
}

/**
 * Does the ground hide `to` from `from` ({x, y, z})? Samples the terrain along the
 * line every `step` m, skipping the first and last metre (the feet of both ends).
 */
export function terrainBlocks(from, to, heightAt, step = 2, margin = 0.15) {
  const dx = to.x - from.x, dy = to.y - from.y, dz = to.z - from.z;
  const len = Math.hypot(dx, dz);
  if (!(len > 2) || typeof heightAt !== 'function') return false;
  const n = Math.ceil(len / step);
  for (let i = 1; i < n; i++) {
    const t = i / n;
    if (t * len < 1 || (1 - t) * len < 1) continue;
    const h = Number(heightAt(from.x + dx * t, from.z + dz * t));
    if (Number.isFinite(h) && h > from.y + dy * t + margin) return true;
  }
  return false;
}

/**
 * The pose a figure moves towards for a stance (all in metres / radians, figure frame):
 *   hip   height of the hip above the feet (in the figure's own frame: prone lies the frame down)
 *   lean  forward tilt of the upper body
 *   legs  forward swing of both legs (sit: straight out in front)
 *   split one leg forward, one back by this much (crouch: down on one knee, like a birder)
 *   lie   1 when lying on the belly (prone), else 0
 *   arms  forward lift of both arms (raised optics bring the hands to the face)
 */
export function stanceTarget(stance, raised = false, tool = 'none') {
  let t;
  switch (stance) {
    case 'crouch': t = { hip: 0.52, lean: 0.3, legs: 0.05, split: 0.8, lie: 0, arms: 0.35 }; break;
    case 'sit': t = { hip: 0.17, lean: -0.08, legs: 1.45, split: 0, lie: 0, arms: 0.25 }; break;
    // prone: the whole figure lies down (lie), so in its own frame it stands straight with
    // the arms stretched ahead (over the head)
    case 'prone': t = { hip: 0.74, lean: 0, legs: 0, split: 0, lie: 1, arms: 2.5 }; break;
    default: t = { hip: 0.74, lean: 0, legs: 0, split: 0, lie: 0, arms: 0.08 }; break;
  }
  // raised optics: the hands come up to the face (the arms also shorten: bent elbows)
  if (raised && tool !== 'none' && stance !== 'prone') t.arms = tool === 'recorder' ? 0.9 : 2.3;
  return t;
}

/** Ease `cur` towards `target` at `rate` per second (frame-rate independent). */
export function approach(cur, target, rate, dt) {
  return cur + (target - cur) * (1 - Math.exp(-rate * Math.max(0, dt)));
}

/**
 * The walk cycle for a ground speed (m/s): stride phase advance per second and the
 * swing of the legs / arms and the bob of the body. Still → no swing.
 */
export function gait(speed) {
  const v = Math.max(0, Math.min(8, Number(speed) || 0));
  if (v < 0.15) return { rate: 0, swing: 0, bob: 0 };
  const stride = 1.1 + Math.min(0.9, v * 0.15); // metres per step pair grows a little with speed
  return { rate: (v / stride) * Math.PI * 2, swing: Math.min(0.75, 0.25 + v * 0.12), bob: Math.min(0.06, 0.015 + v * 0.008) };
}

/**
 * Where a player stands relative to you: distance and compass direction, for the
 * Esc menu's list ("35 m · NE", "right here").
 */
export function relativeText(me, p) {
  if (!me || !p || !Number.isFinite(me.x) || !Number.isFinite(p.x)) return '';
  const d = Math.hypot(p.x - me.x, p.z - me.z);
  if (d < 8) return 'right beside you';
  const h = Math.atan2(p.x - me.x, -(p.z - me.z)); // compass: 0 north, clockwise
  const names = ['N', 'NE', 'E', 'SE', 'S', 'SW', 'W', 'NW'];
  const dir = names[Math.round(((h + Math.PI * 2) % (Math.PI * 2)) / (Math.PI / 4)) % 8];
  const dist = d < 1000 ? `${Math.round(d / 5) * 5} m` : `${(d / 1000).toFixed(d < 10000 ? 1 : 0)} km`;
  return `${dist} · ${dir}`;
}

/** Stance in words for the player list ("crouching", "lying low"). */
export function stanceWord(stance, move) {
  if (stance === 'prone') return 'lying low';
  if (stance === 'sit') return 'sitting';
  if (stance === 'crouch') return move === 'still' || !move ? 'crouching' : 'creeping';
  if (move === 'run' || move === 'sprint') return 'hurrying';
  if (move === 'walk') return 'walking';
  return '';
}
