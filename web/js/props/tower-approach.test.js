// [R5] The Old Watchtower's way up, walked with the same rules the player controller
// uses: blockers (world/collision.js), walkable prop surfaces with a step-up limit
// (props/logic.js platformHeightAt) and push-to-climb (player/mantle.js findLedge).
// A player who walks at the stair foot from any side, or into the side of the low
// flight, ends up on the platform; nobody walks under the low flight.
import test from 'node:test';
import assert from 'node:assert/strict';
import { towerLayout, platformHeightAt, surfaceReach, TOWER_STAIR } from './logic.js';
import { Collision } from '../world/collision.js';
import { findLedge, pushClimb } from '../player/mantle.js';

const RADIUS = 0.35, SPEED = 1.6, DT = 1 / 30;

function towerWorld(id) {
  const T = towerLayout(id);
  const set = { x: 0, z: 0, yaw: 0, base: 0, surfaces: T.surfaces, reach: surfaceReach(T.surfaces) };
  const col = new Collision();
  const foot = T.half + T.splay;
  for (const [sx, sz] of [[-1, -1], [1, -1], [1, 1], [-1, 1]]) col.addBlocker({ x: sx * foot, z: sz * foot, r: 0.35 });
  for (const g of T.guards) col.addBlocker({ x: g.lx, z: g.lz, r: g.r, y0: g.ly0, y1: g.ly1, baseOf: () => 0 });
  const support = (x, z, y) => Math.max(0, platformHeightAt([set], x, z, y) ?? 0);
  return { T, col, support };
}

/** Walks through waypoints; returns the feet and the lowest clearance under treads. */
function walk(w, start, waypoints, maxT = 60) {
  const feet = { x: start[0], y: 0, z: start[1] };
  let pushT = 0, wp = 0, t = 0, underTreads = false;
  while (t < maxT && wp < waypoints.length) {
    const [tx, tz] = waypoints[wp];
    const dx = tx - feet.x, dz = tz - feet.z, d = Math.hypot(dx, dz);
    if (d < 0.3) { wp++; continue; }
    const dir = { x: dx / d, z: dz / d };
    const probe = { x: feet.x + dir.x * SPEED * DT, y: feet.y, z: feet.z + dir.z * SPEED * DT };
    w.col.collide(probe, RADIUS);
    const moved = Math.hypot(probe.x - feet.x, probe.z - feet.z);
    feet.x = probe.x; feet.z = probe.z;
    const h = w.support(feet.x, feet.z, feet.y);
    feet.y = h; // steps up to STEP_UP, else drops to what is below
    const pc = pushClimb(pushT, 1, moved / DT, true, DT);
    pushT = pc.pushT;
    if (pc.go) {
      const to = findLedge(feet, dir, w.support);
      if (to) { feet.x = to.x; feet.y = to.y; feet.z = to.z; }
      pushT = 0;
    }
    // the eye (1.65 m) must never be inside the flight: treads above the feet within
    // eye height while standing on the ground
    const above = platformHeightAt([{ x: 0, z: 0, yaw: 0, base: 0, surfaces: [w.T.surfaces[1]], reach: 99 }], feet.x, feet.z, 99);
    if (above !== null && feet.y < 0.05 && above > 0.6 && above < 1.75) underTreads = true;
    t += DT;
  }
  return { feet, done: wp >= waypoints.length, underTreads };
}

for (const id of ['old_watchtower', 'watchtower@4,7', 'watchtower@-3,12']) {
  test(`[R5] ${id}: walking at the stair foot from eight directions ends on the platform`, () => {
    const w = towerWorld(id);
    const zb = w.T.flight.ramp.z1;
    const foot = [0, zb + TOWER_STAIR.stepDepth * 0.5];
    for (let k = 0; k < 8; k++) {
      const a = (k / 8) * Math.PI * 2;
      const start = [Math.sin(a) * 18, foot[1] + Math.cos(a) * 18];
      // from the tower's own side a player walks round it first (as anyone would)
      const behind = start[1] < zb - 1;
      const side = start[0] >= 0 ? 1 : -1;
      const route = behind ? [[side * 4.5, start[1]], [side * 4.5, zb + 3], foot] : [foot];
      const r = walk(w, start, [...route, [0, zb - 0.5], [0, 0]]);
      assert.ok(r.done, `${id} from ${k * 45}°: reached the platform centre (feet at ${r.feet.x.toFixed(1)}, ${r.feet.y.toFixed(1)}, ${r.feet.z.toFixed(1)})`);
      assert.ok(Math.abs(r.feet.y - w.T.height) < 0.05, `${id} from ${k * 45}°: on the platform`);
      assert.ok(!r.underTreads, `${id} from ${k * 45}°: never under the treads`);
    }
  });

  test(`[R5] ${id}: walking into the side of the low flight climbs onto it`, () => {
    const w = towerWorld(id);
    const { run } = w.T.flight;
    const zb = w.T.flight.ramp.z1;
    for (const y of [0.7, 0.9, 1.1]) {
      const lz = zb - (y * run) / w.T.height;
      for (const side of [-1, 1]) {
        // straight at the side, and at 45° to it
        for (const slant of [0, 0.7]) {
          const start = [side * 6, lz + slant * 6];
          const r = walk(w, start, [[-side * 0.3, lz]], 8);
          assert.ok(r.feet.y > 0.4, `${id}: side ${side}, ${y} m up, slant ${slant}: climbed on (feet ${r.feet.y.toFixed(2)})`);
          assert.ok(!r.underTreads, 'never under the treads');
        }
      }
    }
  });

  test(`[R5] ${id}: nobody walks under the low flight from the tower side`, () => {
    const w = towerWorld(id);
    const zb = w.T.flight.ramp.z1;
    const r = walk(w, [0, 0], [[0, zb + 3]], 20);
    assert.ok(!r.underTreads, 'stopped before the head-high treads');
  });
}

for (const id of ['old_watchtower', 'watchtower@4,7']) {
  test(`[R5] ${id}: walking straight at the foot from beside the flight slides along its side to the foot`, () => {
    const w = towerWorld(id);
    const zb = w.T.flight.ramp.z1;
    const foot = [0, zb + TOWER_STAIR.stepDepth * 0.5];
    // starts beside the tower end of the flight, both sides: the straight line to the
    // foot runs under the high treads (the friend's "walked between its legs")
    for (const side of [-1, 1]) {
      for (const lz of [w.T.half + 1.5, (w.T.half + zb) / 2]) {
        const start = [side * 2.2, lz];
        const r = walk(w, start, [foot, [0, zb - 0.5], [0, 0]], 40);
        assert.ok(r.done && Math.abs(r.feet.y - w.T.height) < 0.05, `${id} from (${start.map((v) => v.toFixed(1))}): on the platform (feet ${r.feet.x.toFixed(1)}, ${r.feet.y.toFixed(1)}, ${r.feet.z.toFixed(1)})`);
      }
    }
  });
}

test('[R5] nobody walks from between the tower legs into the space under the flight', () => {
  for (const id of ['old_watchtower', 'watchtower@4,7']) {
    const w = towerWorld(id);
    const r = walk(w, [0, -w.T.half - 3], [[0, w.T.flight.ramp.z1 - 1]], 20);
    assert.ok(r.feet.z < w.T.half + 0.5, `${id}: stopped at the braced end (z ${r.feet.z.toFixed(2)})`);
  }
});

test('[R5] no guard ever stops a player standing on the treads', () => {
  for (const id of ['old_watchtower', 'watchtower@4,7', 'watchtower@-3,12']) {
    const w = towerWorld(id);
    const { ramp, run } = w.T.flight;
    for (let lz = ramp.z0 + 0.05; lz < ramp.z1; lz += 0.05) {
      for (const x of [-0.9, -0.5, 0, 0.5, 0.9]) {
        const y = (w.T.height * (ramp.z1 - lz)) / run;
        const p = { x, y, z: lz };
        const moved = w.col.collide(p, RADIUS);
        assert.ok(!moved, `${id}: on the tread at (${x}, ${y.toFixed(2)}, ${lz.toFixed(2)}) a guard pushes the player`);
      }
    }
  }
});
