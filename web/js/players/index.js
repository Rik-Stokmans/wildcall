// [MP] The other players on a world server (docs/contract.md MP.8).
//
// ctx.players = {
//   list,        // [{id, name, x, y, z, yaw, pitch, speed, stance, move, tool, raised}] as drawn (interpolated)
//   get(id),     // one of them, or null
//   count,       // how many others are present
//   figures,     // Map id -> figure (players/figure.js), for tests and the harness
// }
//
// Fed by the bus event 'players' {you, list} (web/js/link: every net:players, 10 Hz while
// someone else is present). Each player is a stylised walker drawn ~120 ms behind the
// stream so it glides between samples; a small cream name tag floats over the hat,
// fading beyond 60 m, gone beyond 150 m and whenever the ground stands between you
// (setting 'playerTags'). Figures are hidden in photographs (capture:before/after).
// Their footsteps are not played.

import * as THREE from 'three';
import { el } from '../ui/kit.js';
import { buildFigure } from './figure.js';
import { createInterp, cleanPlayer, tagOpacity, terrainBlocks, nameColor, MAX_FIGURES, TAG_HIDE } from './logic.js';
import { drawMinimapPlayers } from './mapdots.js';

/** Seconds without a sample before a figure is taken away (the link went quiet). */
const STALE_S = 5;
/** Seconds between two terrain checks of one name tag. */
const OCCLUDE_EVERY = 0.2;
/** Figures are not drawn beyond this (m): the forest's fog has them by then. */
const DRAW_RANGE = 700;

let tick = null;

export default {
  name: 'players',

  init(ctx) {
    const { bus, scene, state } = ctx;
    const root = new THREE.Group();
    root.name = 'players';
    scene.add(root);
    const tagLayer = el('div', { class: 'pl-tags', 'aria-hidden': 'true' });
    document.body.appendChild(tagLayer);

    /** id -> {id, name, interp, fig, tag, seen, occluded, occT, drawn} */
    const others = new Map();
    const nowS = () => performance.now() / 1000;

    function remove(id) {
      const o = others.get(id);
      if (!o) return;
      o.fig?.dispose();
      o.tag?.remove();
      others.delete(id);
    }
    function clearAll() { for (const id of [...others.keys()]) remove(id); }

    function makeTag(name) {
      return el('div', { class: 'pl-tag' },
        el('span', { class: 'pl-tag-dot', style: { background: nameColor(name) } }),
        el('span', { class: 'pl-tag-name' }, name || 'A friend'));
    }

    bus.on('players', (msg) => {
      const t = nowS();
      const seen = new Set();
      for (const raw of Array.isArray(msg?.list) ? msg.list : []) {
        const p = cleanPlayer(raw);
        if (!p || p.id === msg?.you || seen.has(p.id)) continue;
        seen.add(p.id);
        let o = others.get(p.id);
        if (o && o.name !== p.name && p.name) { remove(p.id); o = null; } // a new name: a new hat
        if (!o) {
          if (others.size >= MAX_FIGURES) continue;
          o = { id: p.id, name: p.name, interp: createInterp(), fig: null, tag: null, seen: t, occluded: false, occT: Math.random() * OCCLUDE_EVERY, drawn: null };
          others.set(p.id, o);
        }
        o.seen = t;
        o.interp.push(t, p);
      }
      // the list holds every present player: anyone missing has gone (or stepped away)
      for (const id of [...others.keys()]) if (!seen.has(id)) remove(id);
    });
    bus.on('player:left', (e) => remove(e?.id));
    bus.on('link:status', (s) => { if (s?.state === 'off' || s?.state === 'refused' || s?.state === 'failed') clearAll(); });
    bus.on('net:welcome', (w) => { if (!w?.linked) clearAll(); });
    // photographs show the world, not your friends' name tags or figures
    bus.on('capture:before', () => { root.visible = false; });
    bus.on('capture:after', () => { root.visible = true; });

    const view = (o) => {
      const d = o.drawn || o.interp.newest;
      return d ? { id: o.id, name: o.name, x: d.x, y: d.y, z: d.z, yaw: d.yaw, pitch: d.pitch, speed: d.speed, stance: d.stance, move: d.move, tool: d.tool, raised: d.raised } : null;
    };
    ctx.players = {
      get list() { return [...others.values()].map(view).filter(Boolean); },
      get(id) { const o = others.get(Number(id)); return o ? view(o) : null; },
      get count() { return others.size; },
      figures: new Map(),
      /** [MP hook target] the minimap's marker layer draws the dots through this. */
      drawMinimap(g, o) { if (others.size) drawMinimapPlayers(g, this.list, o); },
    };

    const head = new THREE.Vector3();
    const proj = new THREE.Vector3();
    tick = (dt) => {
      const t = nowS();
      const cam = ctx.camera;
      const eye = ctx.player?.pos;
      const heightAt = ctx.world?.heightAt;
      const tagsOn = state.settings?.playerTags !== false && state.mode === 'play' && !ctx.capturing && !document.hidden;
      const w = ctx.canvas?.clientWidth || window.innerWidth, h = ctx.canvas?.clientHeight || window.innerHeight;
      for (const o of [...others.values()]) {
        if (t - o.seen > STALE_S) { remove(o.id); continue; }
        const pose = o.interp.sample(t);
        if (!pose) continue;
        o.drawn = pose;
        if (!o.fig) {
          o.fig = buildFigure({ id: o.id, name: o.name });
          root.add(o.fig.group);
          ctx.players.figures.set(o.id, o.fig);
          o.tag = makeTag(o.name);
          tagLayer.appendChild(o.tag);
        }
        const dist = eye ? Math.hypot(pose.x - eye.x, pose.y - eye.y, pose.z - eye.z) : 0;
        o.fig.group.visible = dist < DRAW_RANGE;
        if (o.fig.group.visible) o.fig.update(dt, pose, ctx.time || 0);

        // the name tag
        let alpha = tagsOn && eye ? tagOpacity(dist) : 0;
        if (alpha > 0) {
          o.fig.headWorld(head);
          o.occT -= dt;
          if (o.occT <= 0) {
            o.occT = OCCLUDE_EVERY;
            o.occluded = dist < TAG_HIDE && terrainBlocks(eye, head, heightAt);
          }
          if (o.occluded) alpha = 0;
        }
        if (alpha > 0) {
          proj.copy(head).project(cam);
          if (proj.z < -1 || proj.z > 1 || Math.abs(proj.x) > 1.2 || Math.abs(proj.y) > 1.2) alpha = 0;
        }
        if (alpha <= 0) {
          if (o.tag.style.opacity !== '0') o.tag.style.opacity = '0';
          continue;
        }
        const sx = (proj.x + 1) / 2 * w, sy = (1 - proj.y) / 2 * h;
        const k = Math.max(0.78, Math.min(1, 1.08 - dist / 180));
        o.tag.style.opacity = alpha.toFixed(2);
        o.tag.style.transform = `translate(${sx.toFixed(1)}px, ${sy.toFixed(1)}px) translate(-50%, -100%) scale(${k.toFixed(3)})`;
      }
      // keep the map of figures in step (removed ones are gone)
      for (const id of [...ctx.players.figures.keys()]) if (!others.has(id)) ctx.players.figures.delete(id);
    };
  },

  update(dt) { tick?.(dt); },
};
