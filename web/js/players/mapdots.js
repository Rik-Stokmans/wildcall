// [MP] The other players as small named dots on the minimap and the big map
// (docs/contract.md MP.8): a warm ink dot ringed in the colour of their hat, the name
// beside it. The minimap calls drawMinimapPlayers from its marker layer; the big map
// adds the layer from createMapPlayers over its canvas. Both read ctx.players.

import { el } from '../ui/kit.js';
import { worldToMini, rimClamp } from '../ui/minimap/mm-math.js';
import { nameColor, MAP_INK } from './logic.js';

/**
 * Minimap: draw every other player onto the marker canvas `g`, whose origin is the
 * centre of the disc. Players beyond the rim sit on it, unnamed and faint.
 * @param g     CanvasRenderingContext2D (translated to the disc centre)
 * @param list  [{id, name, x, z}]
 * @param o     {px, pz, yaw, rotate, scale, rim, font}
 */
export function drawMinimapPlayers(g, list, o) {
  if (!g || !list?.length) return;
  for (const p of list) {
    if (!Number.isFinite(p?.x) || !Number.isFinite(p?.z)) continue;
    const m = worldToMini(p.x - o.px, p.z - o.pz, o.yaw, o.rotate, o.scale);
    const c = rimClamp(m.x, m.y, o.rim);
    g.save();
    if (c.clamped) g.globalAlpha = 0.65;
    g.beginPath(); g.arc(c.x, c.y, c.clamped ? 3.6 : 4.4, 0, Math.PI * 2);
    g.fillStyle = MAP_INK; g.fill();
    g.lineWidth = 2; g.strokeStyle = nameColor(p.name); g.stroke();
    g.lineWidth = 0.9; g.strokeStyle = 'rgba(242,235,221,0.95)';
    g.beginPath(); g.arc(c.x, c.y, c.clamped ? 4.9 : 5.7, 0, Math.PI * 2); g.stroke();
    if (!c.clamped && p.name) {
      g.font = `600 8.5px ${o.font || 'sans-serif'}`;
      g.textAlign = 'center'; g.textBaseline = 'middle';
      g.lineWidth = 3; g.strokeStyle = 'rgba(242,235,221,0.92)'; g.strokeText(p.name, c.x, c.y - 11);
      g.fillStyle = MAP_INK; g.fillText(p.name, c.x, c.y - 11);
    }
    g.restore();
  }
}

/**
 * Big map: a layer of player dots placed with the map's own projection.
 * @param ctx
 * @param {{toScreen: (x:number, z:number) => {x:number, y:number}}} opts
 * @returns {{layer: HTMLElement, place(w:number, h:number): void}}
 */
export function createMapPlayers(ctx, { toScreen }) {
  const layer = el('div', { class: 'pl-map-layer', 'aria-hidden': 'true' });
  const nodes = new Map(); // id -> {node, name}
  function place(w, h) {
    const list = ctx.players?.list || [];
    const seen = new Set();
    for (const p of list) {
      if (!Number.isFinite(p?.x) || !Number.isFinite(p?.z)) continue;
      seen.add(p.id);
      let n = nodes.get(p.id);
      if (!n || n.name !== p.name) {
        n?.node.remove();
        const node = el('div', { class: 'pl-map-dot', title: p.name || 'A friend', style: { '--pl-hat': nameColor(p.name) } },
          el('span', { class: 'pl-map-dot-mark' }), el('span', { class: 'pl-map-dot-name' }, p.name || ''));
        layer.appendChild(node);
        n = { node, name: p.name };
        nodes.set(p.id, n);
      }
      const s = toScreen(p.x, p.z);
      const out = s.x < -30 || s.y < -30 || s.x > w + 30 || s.y > h + 30;
      n.node.style.display = out ? 'none' : '';
      if (!out) n.node.style.transform = `translate(${s.x.toFixed(1)}px, ${s.y.toFixed(1)}px)`;
    }
    for (const [id, n] of nodes) if (!seen.has(id)) { n.node.remove(); nodes.delete(id); }
  }
  return { layer, place };
}
