import test from 'node:test';
import assert from 'node:assert/strict';
import {
  nameColor, jacketColor, skinColor, hashName, hexNum, HAT_COLORS, JACKET_COLORS, angleDelta, cleanPlayer, createInterp,
  INTERP_DELAY, MAX_EXTRAPOLATE, tagOpacity, TAG_FULL, TAG_HIDE, terrainBlocks, stanceTarget, approach, gait, relativeText, stanceWord,
} from './logic.js';

const P = (o) => ({ x: 0, y: 0, z: 0, yaw: 0, pitch: 0, speed: 0, stance: 'stand', move: 'still', tool: 'none', raised: false, ...o });

test('a name always wears the same hat, whatever its case or spacing', () => {
  assert.equal(nameColor('Sam'), nameColor('  sam '));
  assert.equal(nameColor('Mara  Vos'), nameColor('mara vos'));
  assert.ok(HAT_COLORS.includes(nameColor('Sam')));
  assert.ok(HAT_COLORS.includes(nameColor('')));
  // a spread of names uses many colours, not one
  const used = new Set(['Sam', 'Rik', 'Anna', 'Joost', 'Lotte', 'Bram', 'Eva', 'Tim', 'Noor', 'Daan', 'Fleur', 'Ruben'].map(nameColor));
  assert.ok(used.size >= 6, `only ${used.size} colours`);
  assert.equal(hashName('a'), hashName('a'));
  assert.notEqual(hashName('a'), hashName('b'));
});

test('jacket and skin are picked by id and stable', () => {
  assert.equal(jacketColor(3), jacketColor(3));
  assert.ok(JACKET_COLORS.includes(jacketColor(1)));
  assert.ok(JACKET_COLORS.includes(jacketColor(-7)));
  assert.equal(typeof skinColor(2), 'string');
  assert.equal(hexNum('#C2703D'), 0xc2703d);
  assert.equal(hexNum('nope'), 0x888888);
});

test('angles go the short way round', () => {
  assert.ok(Math.abs(angleDelta(3.0, -3.0) - (2 * Math.PI - 6)) < 1e-9);
  assert.ok(Math.abs(angleDelta(0.1, 0.3) - 0.2) < 1e-9);
  assert.ok(Math.abs(angleDelta(-3.0, 3.0) + (2 * Math.PI - 6)) < 1e-9);
});

test('wire players are made safe', () => {
  assert.equal(cleanPlayer(null), null);
  assert.equal(cleanPlayer({ id: 1, x: NaN, y: 0, z: 0 }), null);
  assert.equal(cleanPlayer({ id: 0, x: 0, y: 0, z: 0 }), null);
  const p = cleanPlayer({ id: 2, name: 'Sam', x: 1, y: 2, z: 3, yaw: 1, pitch: 9, speed: 99, stance: 'flying', tool: 'gun', raised: 1 });
  assert.deepEqual(p, { id: 2, name: 'Sam', x: 1, y: 2, z: 3, yaw: 1, pitch: 1.5, speed: 12, stance: 'stand', move: '', tool: 'none', raised: true });
});

test('interpolation glides between 10 Hz samples a little behind, with no popping', () => {
  const it = createInterp();
  assert.equal(it.sample(0), null);
  it.push(0.0, P({ x: 0 }));
  assert.equal(it.sample(0.05).x, 0); // one sample: stand there
  it.push(0.1, P({ x: 1, speed: 10 }));
  it.push(0.2, P({ x: 2, speed: 10 }));
  // drawn INTERP_DELAY behind: at 0.27 the pose is that of 0.15 → x = 1.5
  const s = it.sample(0.15 + INTERP_DELAY);
  assert.ok(Math.abs(s.x - 1.5) < 1e-6, String(s.x));
  // the motion is continuous: small time steps give small position steps
  let prev = it.sample(0.1 + INTERP_DELAY).x;
  for (let t = 0.1; t <= 0.2 + 1e-9; t += 0.01) {
    const x = it.sample(t + INTERP_DELAY).x;
    assert.ok(Math.abs(x - prev) <= 0.11, `jump ${prev} → ${x}`);
    prev = x;
  }
  // past the newest: runs on at 10 m/s, for at most MAX_EXTRAPOLATE, then holds
  const run = it.sample(0.25 + INTERP_DELAY).x;
  assert.ok(Math.abs(run - 2.5) < 1e-6, String(run));
  const held = it.sample(5).x;
  assert.ok(Math.abs(held - (2 + 10 * MAX_EXTRAPOLATE)) < 1e-6, String(held));
});

test('a standing player is not extrapolated, yaw turns the short way, stance follows the samples', () => {
  const it = createInterp();
  it.push(0, P({ yaw: 3.0, stance: 'stand' }));
  it.push(0.1, P({ x: 0.01, yaw: -3.0, stance: 'crouch' }));
  const mid = it.sample(0.05 + INTERP_DELAY);
  assert.ok(Math.abs(mid.yaw) > 3.0, `went the long way: ${mid.yaw}`);
  assert.equal(it.sample(0.09 + INTERP_DELAY).stance, 'crouch');
  assert.equal(it.sample(0.01 + INTERP_DELAY).stance, 'stand');
  assert.equal(it.sample(9).x, 0.01); // speed 0: holds
});

test('a teleport snaps instead of gliding across the map', () => {
  const it = createInterp();
  it.push(0, P({ x: 0 }));
  it.push(0.1, P({ x: 0.5 }));
  it.push(0.2, P({ x: 500 }));
  assert.equal(it.size, 1);
  assert.equal(it.sample(0.2 + INTERP_DELAY).x, 500);
});

test('arrival times never run backwards and the buffer stays small', () => {
  const it = createInterp();
  for (let i = 0; i < 100; i++) it.push(i % 2 ? 1 : 0.5, P({ x: i * 0.01 }));
  assert.ok(it.size <= 24);
  const s = it.sample(100);
  assert.ok(Number.isFinite(s.x));
});

test('name tags fade with distance and vanish at 150 m', () => {
  assert.equal(tagOpacity(5), 1);
  assert.equal(tagOpacity(TAG_FULL), 1);
  assert.ok(Math.abs(tagOpacity((TAG_FULL + TAG_HIDE) / 2) - 0.5) < 1e-9);
  assert.equal(tagOpacity(TAG_HIDE), 0);
  assert.equal(tagOpacity(400), 0);
  assert.equal(tagOpacity(NaN), 0);
});

test('a hill between you and a friend hides the tag; flat ground does not', () => {
  const flat = () => 0;
  const hill = (x) => (x > 20 && x < 30 ? 10 : 0);
  const eye = { x: 0, y: 1.6, z: 0 }, head = { x: 50, y: 1.7, z: 0 };
  assert.equal(terrainBlocks(eye, head, flat), false);
  assert.equal(terrainBlocks(eye, head, hill), true);
  assert.equal(terrainBlocks(eye, { x: 1, y: 1.7, z: 0 }, hill), false); // too close to test
  assert.equal(terrainBlocks(eye, head, null), false);
  // ground right under the feet of either end never counts
  const bumps = (x) => (x < 0.9 || x > 49.1 ? 5 : 0);
  assert.equal(terrainBlocks(eye, head, bumps), false);
});

test('stances have their own pose; raised optics lift the arms', () => {
  assert.ok(stanceTarget('crouch').hip < stanceTarget('stand').hip);
  assert.ok(stanceTarget('sit').hip < stanceTarget('crouch').hip);
  assert.equal(stanceTarget('prone').lie, 1);
  assert.equal(stanceTarget('stand').lie, 0);
  assert.ok(stanceTarget('crouch').split > 0 && stanceTarget('stand').split === 0); // down on one knee
  assert.ok(stanceTarget('stand', true, 'binoculars').arms > 1);
  assert.equal(stanceTarget('stand', true, 'none').arms, stanceTarget('stand').arms);
  assert.equal(stanceTarget('weird').hip, stanceTarget('stand').hip);
  const a = approach(0, 1, 10, 1 / 60);
  assert.ok(a > 0 && a < 1);
  assert.ok(Math.abs(approach(0, 1, 10, 5) - 1) < 1e-6);
});

test('the walk cycle: still has no swing, faster swings more', () => {
  assert.deepEqual(gait(0), { rate: 0, swing: 0, bob: 0 });
  const walk = gait(1.4), run = gait(4);
  assert.ok(walk.rate > 0 && run.rate > walk.rate);
  assert.ok(run.swing > walk.swing && run.swing <= 0.75);
});

test('the player list says how far and which way', () => {
  assert.equal(relativeText({ x: 0, z: 0 }, { x: 3, z: 0 }), 'right beside you');
  assert.equal(relativeText({ x: 0, z: 0 }, { x: 0, z: -120 }), '120 m · N');
  assert.equal(relativeText({ x: 0, z: 0 }, { x: 100, z: 100 }), '140 m · SE');
  assert.equal(relativeText({ x: 0, z: 0 }, { x: -2400, z: 0 }), '2.4 km · W');
  assert.equal(relativeText(null, { x: 0, z: 0 }), '');
  assert.equal(stanceWord('prone'), 'lying low');
  assert.equal(stanceWord('crouch', 'crouch'), 'creeping');
  assert.equal(stanceWord('stand', 'walk'), 'walking');
  assert.equal(stanceWord('stand', 'still'), '');
});
