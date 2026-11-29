// Region-type names for the map: the world is unbounded and the client only learns the
// region type of places it has actually been near (via ctx.world.regionAt) or discovered
// (LocEntry.region). Those samples are grouped into labelled patches over explored land.

export const SAMPLE_CELL = 128;    // metres per remembered sample
export const BLOCK_CELLS = 4;      // samples per block side (512 m) when joining patches into one label
export const MAX_SAMPLES = 4000;

export function sampleKey(x, z) { return `${Math.floor(x / SAMPLE_CELL)},${Math.floor(z / SAMPLE_CELL)}`; }

/** Points around (px, pz) worth sampling: the player's cell and a ring of neighbours. */
export function samplePoints(px, pz) {
  const out = [{ x: px, z: pz }];
  for (const r of [SAMPLE_CELL, SAMPLE_CELL * 2]) {
    for (let i = 0; i < 8; i++) {
      const a = (i / 8) * Math.PI * 2;
      out.push({ x: px + Math.cos(a) * r, z: pz + Math.sin(a) * r });
    }
  }
  return out;
}

/**
 * Remember region ids for points. `samples` is a Map<"cx,cz", regionId>. Region 255 (open
 * water / not loaded) is ignored. Returns true when anything changed.
 */
export function recordSamples(samples, points, regionAt) {
  let changed = false;
  for (const p of points) {
    const r = regionAt(p.x, p.z);
    if (r == null || r === 255 || r < 0) continue;
    const k = sampleKey(p.x, p.z);
    if (samples.get(k) !== r) {
      if (!samples.has(k) && samples.size >= MAX_SAMPLES) samples.delete(samples.keys().next().value);
      samples.set(k, r);
      changed = true;
    }
  }
  return changed;
}

/** Add the samples that discovered locations imply (they carry their region type). */
export function recordLocations(samples, locations) {
  let changed = false;
  for (const loc of Object.values(locations || {})) {
    if (!loc?.pos || loc.region == null || loc.region === 255) continue;
    const k = sampleKey(loc.pos.x, loc.pos.z);
    if (!samples.has(k)) { samples.set(k, loc.region); changed = true; }
  }
  return changed;
}

/**
 * Group samples that lie on explored land into labelled patches: 8-connected blocks of the
 * same region id form one patch, labelled at the sample nearest its centroid.
 * Returns [{region, x, z, cells}] (x, z = world centre of the label).
 */
export function regionLabels(samples, isExplored) {
  const blocks = new Map(); // "bx,bz,region" -> {region, bx, bz, pts:[{x,z}]}
  for (const [key, region] of samples) {
    const [cx, cz] = key.split(',').map(Number);
    const x = (cx + 0.5) * SAMPLE_CELL, z = (cz + 0.5) * SAMPLE_CELL;
    if (!isExplored(x, z)) continue;
    const bx = Math.floor(cx / BLOCK_CELLS), bz = Math.floor(cz / BLOCK_CELLS);
    const bk = `${bx},${bz},${region}`;
    let b = blocks.get(bk);
    if (!b) blocks.set(bk, (b = { region, bx, bz, pts: [] }));
    b.pts.push({ x, z });
  }
  const seen = new Set();
  const labels = [];
  for (const [bk, b] of blocks) {
    if (seen.has(bk)) continue;
    const pts = [];
    const stack = [b];
    seen.add(bk);
    while (stack.length) {
      const cur = stack.pop();
      pts.push(...cur.pts);
      for (let dz = -1; dz <= 1; dz++) {
        for (let dx = -1; dx <= 1; dx++) {
          const nk = `${cur.bx + dx},${cur.bz + dz},${cur.region}`;
          const nb = blocks.get(nk);
          if (nb && !seen.has(nk)) { seen.add(nk); stack.push(nb); }
        }
      }
    }
    let mx = 0, mz = 0;
    for (const p of pts) { mx += p.x; mz += p.z; }
    mx /= pts.length; mz /= pts.length;
    let best = pts[0], bd = Infinity;
    for (const p of pts) { const d = (p.x - mx) ** 2 + (p.z - mz) ** 2; if (d < bd) { bd = d; best = p; } }
    labels.push({ region: b.region, x: best.x, z: best.z, cells: pts.length });
  }
  return labels;
}

/** [P7] Patches smaller than this many samples get no name (a sliver is not a place). */
export const MIN_LABEL_CELLS = 2;

/**
 * [P7] Region-name layout: biggest patches first; a name whose box overlaps an earlier name
 * or any obstacle (marker icons and their labels) is skipped; a name near the edge is
 * nudged inside the viewport instead of being cut off.
 * items: [{key, cells, x, y, w, h}] (box centred on x, y in screen px);
 * obstacles: [{x0, y0, x1, y1}]. Returns the placed items with their final x.
 */
export function placeRegionLabels(items, obstacles, { w, h, margin = 8, minCells = MIN_LABEL_CELLS } = {}) {
  const sorted = [...items].filter((it) => (it.cells || 0) >= minCells).sort((a, b) => (b.cells || 0) - (a.cells || 0));
  const placed = [];
  const boxes = [...(obstacles || [])];
  for (const it of sorted) {
    let x = it.x;
    const hw = it.w / 2, hh = it.h / 2;
    if (x + hw < 0 || x - hw > w || it.y + hh < 0 || it.y - hh > h) continue; // off screen
    if (w > it.w + 2 * margin) x = Math.max(hw + margin, Math.min(w - hw - margin, x));
    // the patch centre first, then a little above or below it (a cluster of pins at
    // home should not cost the valley its name)
    for (const dy of [0, -1.6, 1.6, -3, 3]) {
      const y = Math.max(hh + margin, Math.min(h - hh - margin, it.y + dy * it.h));
      const box = { x0: x - hw, x1: x + hw, y0: y - hh, y1: y + hh };
      if (boxes.some((b) => box.x0 < b.x1 && box.x1 > b.x0 && box.y0 < b.y1 && box.y1 > b.y0)) continue;
      boxes.push(box);
      placed.push({ ...it, x, y });
      break;
    }
  }
  return placed;
}
