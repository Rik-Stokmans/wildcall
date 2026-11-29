// Phase 3 (P3): the camera, optics and stance rules match what the player sees and is told.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  wheelZoom, swayAmplitude, frameFov, FRAME_SHARE, isBraced, BRACE_STILL, braceSources, bracedStats,
  CAMERA_ZOOM_STEP, ZOOM_STEP, opticStats,
} from './optics.js';
import { buildPhoto, apparentScaleFor, outOfFilmText } from './field.js';
import { badgeStance, STANCE_WORDS } from './stanceBadge.js';

const stats = { camZoom: 3, camStability: 0.4, binoStability: 0.35, longLens: 0, binoZoom: 6, binoFov: 48, binoWeight: 0.6 };

test('the camera zooms in a few notches; binoculars keep their fine step', () => {
  let z = 1;
  let notches = 0;
  while (z < 3 && notches < 10) { z = wheelZoom('camera', z, -100, stats); notches++; }
  assert.ok(notches <= 4, `1x to 3x took ${notches} notches`);
  assert.ok(Math.abs(CAMERA_ZOOM_STEP - ZOOM_STEP ** 3) < 1e-9);
  assert.ok(Math.abs(wheelZoom('binoculars', 4, -100, stats) - 4 * ZOOM_STEP) < 1e-9);
  // Six notches (the reviewer's test) reach the end of the starter's range.
  let s = 1;
  for (let i = 0; i < 6; i++) s = wheelZoom('camera', s, -100, stats);
  assert.equal(s, 3);
});

test('the photo is the viewfinder frame: narrower fov, same aspect', () => {
  const f = frameFov(70);
  assert.ok(f < 70 && f > 55);
  assert.ok(Math.abs(Math.tan((f * Math.PI) / 360) - FRAME_SHARE * Math.tan((70 * Math.PI) / 360)) < 1e-9);
  assert.equal(FRAME_SHARE, 0.82); // css/tools.css .tool-cam-frame inset 9vh 9vw
});

test('the tripod helps only once set up: walking sway equals no-tripod sway', () => {
  const tripodMods = { camStability: 0.25, binoStability: 0.2, longLens: 0.2, camReady: 0.25, moveSpeed: -0.03 };
  const profile = { inventory: [{ item: 'tripod', qty: 1 }], equipped: { camera: 'starter_camera', optics: 'basic_binoculars' } };
  const items = { tripod: { mods: tripodMods } };
  const engine = { ...stats, camStability: 0.65, binoStability: 0.55, longLens: 0.2 }; // the engine always adds it
  const src = braceSources(profile, items);
  assert.equal(src.length, 1);
  const walking = { speed: 2.3, stillTime: 0 };
  assert.equal(isBraced(walking), false);
  const walk = swayAmplitude('camera', 3, bracedStats(engine, src, false), walking);
  const bare = swayAmplitude('camera', 3, stats, walking);
  assert.ok(Math.abs(walk - bare) < 1e-9, `${walk} vs ${bare}`);
  assert.ok(Math.abs(swayAmplitude('binoculars', 6, bracedStats(engine, src, false), walking) - swayAmplitude('binoculars', 6, stats, walking)) < 1e-9);
  // Still for 1.5 s, sitting or prone: the tripod is set up.
  assert.equal(isBraced({ speed: 0, stillTime: BRACE_STILL - 0.1 }), false);
  assert.equal(isBraced({ speed: 0, stillTime: BRACE_STILL }), true);
  assert.equal(isBraced({ sitting: true, speed: 0 }), true);
  assert.equal(isBraced({ prone: true, speed: 0.5 }), true);
  const still = { speed: 0, stillTime: 3 };
  assert.ok(swayAmplitude('camera', 3, bracedStats(engine, src, true), still) < swayAmplitude('camera', 3, stats, still));
  // No tripod, nothing to take out.
  assert.deepEqual(braceSources({ inventory: [], equipped: {} }, items), []);
  assert.equal(bracedStats(engine, [], false), engine);
});

test('the spotting scope is steady only when planted', () => {
  const items = { spotting_scope: { mods: { binoStability: 0.3, binoWeight: 1.8 } } };
  const src = braceSources({ inventory: [], equipped: { optics: 'spotting_scope' } }, items);
  assert.equal(src.length, 1);
  const s = { ...stats, binoZoom: 22, binoStability: 0.65, binoWeight: 2.4 };
  const held = swayAmplitude('binoculars', 22, bracedStats(s, src, false), { speed: 0, stillTime: 0 });
  const planted = swayAmplitude('binoculars', 22, bracedStats(s, src, true), { speed: 0, stillTime: 3 });
  assert.ok(held > planted * 1.5, `${held} vs ${planted}`);
  assert.ok(Math.abs(opticStats(bracedStats(s, src, false)).binoStability - 0.35) < 1e-9);
});

test('photo payload carries the apparent scale only when a bird was in the frame', () => {
  const p = buildPhoto({ eye: { x: 0, y: 1, z: 0 }, yaw: 0, pitch: 0, fov: 50, aspect: 1.7, sharp: 1, shake: 0, img: '', apparentScale: 2.2 });
  assert.equal(p.apparentScale, 2.2);
  assert.equal('apparentScale' in buildPhoto({ eye: { x: 0, y: 1, z: 0 }, fov: 50, aspect: 1.7, apparentScale: 0 }), false);
  assert.equal(buildPhoto({ eye: { x: 0, y: 1, z: 0 }, fov: 50, aspect: 1.7, apparentScale: 9 }).apparentScale, 3);
});

test('apparent scale comes from the bird nearest the middle of the frame', () => {
  const eye = { x: 0, y: 1.6, z: 0 };
  const birds = [
    { sp: 1, pos: { x: 0.3, y: 1.6, z: -12 } },  // near the centre
    { sp: 2, pos: { x: 4, y: 1.6, z: -12 } },    // off to the side, still in frame at 60°
    { sp: 3, pos: { x: 0, y: 1.6, z: 12 } },     // behind
  ];
  const scale = { 1: 2.1, 2: 1.4, 3: 3 };
  assert.equal(apparentScaleFor(eye, 0, 0, 60, 1.6, birds, (sp) => scale[sp]), 2.1);
  // Narrow frame: the side bird is out; nothing in frame → 0.
  assert.equal(apparentScaleFor(eye, Math.PI / 2, 0, 10, 1.6, birds, (sp) => scale[sp]), 0);
});

test('tool messages name the keys that exist', () => {
  assert.match(outOfFilmText({ inventory: [{ item: 'film_roll', qty: 1 }] }), /pack \(E\)/);
});

test('stance badge: one icon and a word per stance', () => {
  assert.equal(badgeStance('crouch'), 'crouch');
  assert.equal(badgeStance('bogus'), 'stand');
  assert.equal(STANCE_WORDS.crouch, 'Crouched');
  assert.equal(STANCE_WORDS.prone, 'Lying down');
  assert.equal(STANCE_WORDS.sit, 'Sitting');
});
