import { test } from 'node:test';
import assert from 'node:assert/strict';
import { Collision, solidRadius, crownRadius } from './collision.js';
import { VEG } from './constants.js';

function vegOf(list) {
  const n = list.length;
  const v = {
    count: n, kind: new Uint8Array(n), variant: new Uint8Array(n), rot: new Float32Array(n),
    x: new Float32Array(n), y: new Float32Array(n), z: new Float32Array(n), scale: new Float32Array(n),
  };
  list.forEach((o, i) => { v.kind[i] = o.kind; v.x[i] = o.x; v.z[i] = o.z; v.scale[i] = o.scale ?? 1; });
  return v;
}

test('solid and crown radii follow the kind table', () => {
  assert.ok(solidRadius(VEG.OAK, 1) > 0.3);
  assert.ok(solidRadius(VEG.SHRUB, 1) > 0.6); // [R5] shrubs are walk-around (was 0: walk-through)
  assert.equal(solidRadius(VEG.ROCK, 0.5), 0); // pebbles are stepped over
  assert.ok(solidRadius(VEG.ROCK, 1.5) > 0);
  assert.ok(crownRadius(VEG.PINE, 1) > 2);
  assert.equal(crownRadius(VEG.SNAG, 1), 0);
});

test('collide pushes out of trunks across a negative chunk border', () => {
  const c = new Collision();
  c.setChunk(-1, -1, vegOf([{ kind: VEG.OAK, x: -0.2, z: -0.2, scale: 1 }]));
  const pos = { x: 0.1, y: 5, z: -0.2 };
  assert.equal(c.collide(pos, 0.3), true);
  const d = Math.hypot(pos.x + 0.2, pos.z + 0.2);
  assert.ok(Math.abs(d - (0.42 + 0.3)) < 1e-5, `distance ${d}`);
  assert.equal(pos.y, 5); // XZ only
  const free = { x: 5, y: 0, z: 5 };
  assert.equal(c.collide(free, 0.3), false);
  c.deleteChunk(-1, -1);
  const again = { x: 0.1, y: 0, z: -0.2 };
  assert.equal(c.collide(again, 0.3), false);
});

test('blockers collide until their owner removes them', () => {
  const c = new Collision();
  const remove = c.addBlocker({ x: -100, z: 2000, r: 3 });
  const pos = { x: -101, y: 0, z: 2000 };
  c.collide(pos, 0.5);
  assert.ok(Math.abs(Math.hypot(pos.x + 100, pos.z - 2000) - 3.5) < 1e-5);
  remove();
  remove(); // idempotent
  const p2 = { x: -101, y: 0, z: 2000 };
  assert.equal(c.collide(p2, 0.5), false);
  assert.equal(typeof c.addBlocker({ x: NaN, z: 0, r: 1 }), 'function');
  c.clearChunks();
  const keep = c.addBlocker({ x: 0, z: 0, r: 1 });
  c.clearChunks(); // vegetation reset keeps blockers
  const p3 = { x: 0.5, y: 0, z: 0 };
  assert.equal(c.collide(p3, 0.2), true);
  keep();
});

test('surface patches override footsteps, latest first', () => {
  const c = new Collision();
  const a = c.addSurfacePatch({ x: 0, z: 0, r: 4, surface: 'wood' });
  assert.equal(c.patchAt(1, 1), 'wood');
  assert.equal(c.patchAt(10, 10), null);
  a();
  assert.equal(c.patchAt(1, 1), null);
});

test('canopyAt is high under a crown, falls off at the rim and is 0 in the open', () => {
  const c = new Collision();
  c.setChunk(0, 0, vegOf([{ kind: VEG.OAK, x: 30, z: 30 }, { kind: VEG.OAK, x: 33, z: 30 }]));
  const under = c.canopyAt(31.5, 30);
  assert.ok(under > 0.9, `under ${under}`);
  assert.ok(c.canopyAt(30, 30 + 4.4) < under);
  assert.equal(c.canopyAt(5, 5), 0);
  assert.ok(under <= 1);
});

test('nearestSolid measures to the nearest trunk edge (cinematic camera helper)', () => {
  const c = new Collision();
  c.setChunk(0, 0, vegOf([{ kind: VEG.OAK, x: 10, z: 10, scale: 1 }, { kind: VEG.SHRUB, x: 3, z: 3 }]));
  const d = c.nearestSolid(14, 10, 30);
  assert.ok(Math.abs(d - (4 - solidRadius(VEG.OAK, 1))) < 1e-5, `d ${d}`);
  assert.equal(c.nearestSolid(60, 60, 10), Infinity); // nothing within reach (shrubs are not solid)
  assert.equal(c.nearestSolid(10.1, 10, 5), 0);       // inside the trunk
});

test('sweep finds the first trunk on a straight path, and crowns only at crown height', () => {
  const c = new Collision();
  c.setChunk(0, 0, vegOf([{ kind: VEG.OAK, x: 20, z: 10, scale: 1 }]));
  const t = c.sweep(0, 10, 40, 10, 0.5);
  assert.ok(t > 0.4 && t < 0.5, `t ${t}`);
  assert.equal(c.sweep(0, 30, 40, 30, 0.5), -1);      // passes well clear
  // Two metres beside the trunk: clear at walking height, blocked up in the crown.
  assert.equal(c.sweep(0, 12, 40, 12, 0.5, () => 1.5), -1);
  assert.ok(c.sweep(0, 12, 40, 12, 0.5, () => 7) > 0.3);
  assert.equal(c.sweep(0, 12, 40, 12, 0.5, () => 40), -1); // high above the trees
});

test('[R5] a shrub and the big forage bushes are walk-around: the eye stays out of the leaves', async () => {
  const { VEG_INFO, FORAGE_INFO } = await import('./constants.js');
  const shrub = VEG_INFO[4];
  assert.equal(shrub.name, 'shrub');
  // the player (r 0.35) stops at the leaves of a shrub (crown 1.15 m at scale 1), so
  // the eye is never inside them (seen in the game: at 1.25 m from a 1.25x shrub the
  // view was all leaves)
  for (const s of [0.8, 1, 1.25, 1.35]) assert.ok(solidRadius(4, s) + 0.35 >= 1.15 * s + 0.1, `shrub at scale ${s}`);
  assert.equal(solidRadius(4, 0.5), 0, 'a tiny shrub can be stepped through');
  // forage/plants.js KIND_INFO (radius, k) of these kinds (plants.js needs three.js)
  const KIND_INFO = { 18: { radius: 1.4, k: 1 }, 21: { radius: 1.6, k: 1 }, 22: { radius: 1.4, k: 1 }, 23: { radius: 1.5, k: 1 }, 32: { radius: 1.2, k: 1 } };
  for (const name of ['bramble', 'elder', 'dog_rose', 'hazel', 'sea_buckthorn']) {
    const i = FORAGE_INFO.findIndex((f) => f.name === name);
    assert.ok(i >= 0, name);
    for (const s of [0.8, 1.25]) {
      const r = solidRadius(18 + i, s);
      // forage/index.js interactables: radius min(2.1, max(1.2, radius·scale·k·0.8 + 0.6)); reach ≥ 1.5
      const info = KIND_INFO[name === 'sea_buckthorn' ? 32 : 18 + i];
      // [INT] player/field.js interactReach adds INTERACT_REACH.default.extra (0.75 m)
      const reach = Math.max(1.5, Math.min(2.1, Math.max(1.2, info.radius * s * info.k * 0.8 + 0.6))) + 0.75;
      assert.ok(r >= 0.45 && r + 0.35 < reach - 0.1, `${name} at ${s}: stops at ${(r + 0.35).toFixed(2)} m, pick reach ${reach.toFixed(2)} m`);
    }
    // [INT] the tall bushes (crown at eye height): the eye stops outside the leaf radius
    // (seen in round 8: 1.26 m from an elder of radius 1.6 the view was all leaves).
    // Scales 0.8-1.2 (internal/world/forage.go).
    if (name === 'elder' || name === 'hazel') {
      for (const s of [0.8, 1, 1.2]) {
        assert.ok(solidRadius(18 + i, s) + 0.35 >= 1.05 * KIND_INFO[18 + i].radius * s, `${name} at ${s}: eye inside the leaves`);
        const reach = Math.min(2.1, Math.max(1.2, KIND_INFO[18 + i].radius * s * 0.8 + 0.6)) + 0.75;
        assert.ok(solidRadius(18 + i, s) + 0.35 < reach - 0.1, `${name} at ${s}: out of pick reach`);
      }
    }
  }
});
