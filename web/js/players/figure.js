// [MP] One other player, drawn as a simple stylised walker in the props' painterly
// style (docs/contract.md MP.8): a soft-shaded field jacket, a round head, a hat in the
// colour of their name, and the tool they hold as a small dark shape when it is raised.
// Built from the props' vertex-coloured kit (props/mesh.js: one shared material), split
// into a few groups so it animates with transforms only: legs swing, the body leans
// and lowers with the stance, the whole figure lies down when prone.
//
// Frame: origin at the feet, front = -Z (like the NPCs); the group turns by -yaw.
import * as THREE from 'three';
import { Shape, solidMesh } from '../props/mesh.js';
import { shadeHex, mixHex } from '../props/logic.js';
import { nameColor, jacketColor, skinColor, hexNum, stanceTarget, approach, gait, hashName } from './logic.js';

const TROUSERS = 0x4a463e;
const BOOTS = 0x45311f;
const TOOL_DARK = 0x2b2a28;
const STRAP = 0x3a2a1e;

const LEG = 0.7;        // hip to ankle
const TORSO = 0.6;      // hip to shoulders
const HEAD_R = 0.155;
const SHOULDER = 0.2;   // half the shoulder width
const ARM = 0.54;

/**
 * @param {{id:number, name:string}} who
 * @returns {{group: THREE.Group, update(dt:number, pose:object, t:number):void,
 *   headWorld(out:THREE.Vector3):THREE.Vector3, name:string, dispose():void}}
 */
export function buildFigure(who) {
  const id = who.id;
  const name = String(who.name || '');
  const hat = hexNum(nameColor(name));
  const coat = hexNum(jacketColor(id));
  const skin = hexNum(skinColor(id));
  let seed = hashName(`${id}:${name}`) || 1;
  const rand = () => { seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0; return seed / 4294967296; };

  const group = new THREE.Group();
  group.name = 'player:' + id;
  const rig = new THREE.Group(); // lies down for prone
  group.add(rig);
  const geos = [];
  const mesh = (shape, nm, smooth = true) => { const g = shape.build({ smooth }); geos.push(g); return solidMesh(g, nm); };

  // --- legs: one pivot per leg at the hip ------------------------------------------
  const legs = [];
  for (const sx of [-1, 1]) {
    const pivot = new THREE.Group();
    pivot.position.set(sx * 0.1, 0.74, 0);
    const s = new Shape(rand);
    s.cyl(0.07, 0.082, LEG - 0.06, TROUSERS, { y: -(LEG - 0.06) / 2, seg: 10 });
    s.ball(0.1, BOOTS, { y: -LEG + 0.02, z: -0.045, sx: 0.85, sy: 0.6, sz: 1.35 });
    pivot.add(mesh(s, 'pl-leg'));
    rig.add(pivot);
    legs.push(pivot);
  }

  // --- body: jacket, pack straps, collar (pivot at the hip) ----------------------------
  const body = new THREE.Group();
  body.position.y = 0.74;
  rig.add(body);
  const t = new Shape(rand);
  // a soft capsule: a flared hem, a round chest, shoulders that slope into the arms
  t.cyl(0.215, 0.235, TORSO * 0.72, coat, { y: TORSO * 0.38, seg: 16 });
  t.ball(0.225, coat, { y: TORSO * 0.74, sy: 0.72 });
  t.ball(0.235, shadeHex(coat, 0.93), { y: 0.02, sy: 0.45 });
  t.cyl(0.24, 0.24, 0.05, shadeHex(coat, 0.8), { y: TORSO * 0.2, seg: 16 }); // belt line
  for (const sx of [-1, 1]) t.box(0.09, 0.08, 0.02, shadeHex(coat, 0.86), { x: sx * 0.12, y: TORSO * 0.36, z: -0.22, ry: sx * 0.25 }); // pockets
  t.cyl(0.085, 0.16, 0.09, mixHex(coat, 0xe8dcc0, 0.25), { y: TORSO * 0.98, seg: 12 }); // collar
  t.cyl(0.05, 0.055, 0.08, skin, { y: TORSO + 0.03, seg: 10 }); // neck
  // a small day pack on the back, with straps over the shoulders
  t.ball(0.17, 0x6b5a40, { y: TORSO * 0.55, z: 0.22, sx: 1.0, sy: 1.2, sz: 0.55 });
  for (const sx of [-1, 1]) t.beam([sx * 0.1, TORSO * 0.95, 0.12], [sx * 0.11, TORSO * 0.55, -0.215], 0.03, STRAP);
  body.add(mesh(t, 'pl-torso'));

  // --- arms: pivot at the shoulders ----------------------------------------------------
  const arms = [];
  for (const sx of [-1, 1]) {
    const pivot = new THREE.Group();
    pivot.position.set(sx * SHOULDER, TORSO * 0.86, 0);
    const a = new Shape(rand);
    a.cyl(0.058, 0.066, ARM, coat, { y: -ARM / 2, seg: 10 });
    a.ball(0.058, skin, { y: -ARM - 0.035 });
    pivot.add(mesh(a, 'pl-arm'));
    body.add(pivot);
    arms.push(pivot);
  }

  // --- head: face, hat (pivot at the neck) ---------------------------------------------
  const head = new THREE.Group();
  head.position.y = TORSO + 0.07;
  body.add(head);
  const h = new Shape(rand);
  const hy = HEAD_R * 0.95;
  h.ball(HEAD_R, skin, { y: hy, sx: 0.95, sy: 1.04, round: true });
  h.ball(HEAD_R * 0.15, shadeHex(skin, 0.94), { y: hy - HEAD_R * 0.1, z: -HEAD_R * 0.94 }); // nose
  for (const sx of [-1, 1]) {
    h.ball(HEAD_R * 0.09, 0x2a211b, { x: sx * HEAD_R * 0.36, y: hy + HEAD_R * 0.08, z: -HEAD_R * 0.88, sy: 1.2, sz: 0.5 }); // eyes
    h.ball(HEAD_R * 0.16, mixHex(skin, 0xd77a6a, 0.3), { x: sx * HEAD_R * 0.55, y: hy - HEAD_R * 0.22, z: -HEAD_R * 0.74, sy: 0.6, sz: 0.5 }); // cheeks
    h.ball(HEAD_R * 0.2, skin, { x: sx * HEAD_R * 0.95, y: hy, sx: 0.45, sy: 0.6 }); // ears
  }
  head.add(mesh(h, 'pl-head'));
  // a wide-brimmed field hat in the name's colour (flat-shaded: crisp rims)
  const hs = new Shape(rand);
  const top = hy + HEAD_R * 0.78;
  hs.cyl(HEAD_R * 1.75, HEAD_R * 1.8, 0.035, shadeHex(hat, 0.86), { y: top - HEAD_R * 0.05, seg: 22 });
  hs.cyl(HEAD_R * 0.82, HEAD_R * 0.98, HEAD_R * 0.72, hat, { y: top + HEAD_R * 0.3, seg: 18 });
  hs.cyl(HEAD_R * 0.99, HEAD_R * 0.99, HEAD_R * 0.16, shadeHex(hat, 0.62), { y: top + HEAD_R * 0.04, seg: 18 }); // band
  head.add(mesh(hs, 'pl-hat', false));
  const headTop = top + HEAD_R * 0.7;

  // --- tools: shown in front of the face while raised ------------------------------------
  const tools = {};
  const bino = new Shape(rand);
  for (const sx of [-1, 1]) bino.cyl(0.032, 0.036, 0.13, TOOL_DARK, { x: sx * 0.045, y: hy + 0.01, z: -HEAD_R - 0.07, rx: Math.PI / 2, seg: 8 });
  bino.box(0.05, 0.03, 0.05, 0x3c3a36, { y: hy + 0.01, z: -HEAD_R - 0.06 });
  tools.binoculars = mesh(bino, 'pl-binoculars', false);
  const cam = new Shape(rand);
  cam.box(0.15, 0.1, 0.07, TOOL_DARK, { y: hy, z: -HEAD_R - 0.06 });
  cam.cyl(0.04, 0.045, 0.09, 0x3c3a36, { y: hy - 0.005, z: -HEAD_R - 0.14, rx: Math.PI / 2, seg: 10 });
  tools.camera = mesh(cam, 'pl-camera', false);
  const rec = new Shape(rand);
  rec.box(0.09, 0.14, 0.04, TOOL_DARK, { x: 0.02, y: hy - 0.16, z: -HEAD_R - 0.2, rx: -0.6 });
  rec.cyl(0.012, 0.012, 0.22, 0x55524c, { x: 0.02, y: hy - 0.02, z: -HEAD_R - 0.3, rx: -1.0, seg: 6 });
  rec.ball(0.03, 0x6a675f, { x: 0.02, y: hy + 0.06, z: -HEAD_R - 0.4 });
  tools.recorder = mesh(rec, 'pl-recorder', false);
  for (const m of Object.values(tools)) { m.visible = false; head.add(m); }

  // --- animation ---------------------------------------------------------------------
  const cur = { ...stanceTarget('stand') };
  let phase = rand() * Math.PI * 2;
  let swing = 0, bob = 0;
  let yaw = null;
  const breathe = rand() * 6.28;

  function update(dt, pose, time) {
    if (!pose) return;
    group.position.set(pose.x, pose.y, pose.z);
    // turn smoothly (the stream already glides; this hides a jittery heading)
    if (yaw === null) yaw = pose.yaw;
    else {
      let d = (pose.yaw - yaw) % (Math.PI * 2);
      if (d > Math.PI) d -= Math.PI * 2;
      if (d < -Math.PI) d += Math.PI * 2;
      yaw += d * (1 - Math.exp(-12 * dt));
    }
    group.rotation.y = -yaw;

    const target = stanceTarget(pose.stance, pose.raised, pose.tool);
    for (const k of ['hip', 'lean', 'legs', 'split', 'lie', 'arms']) cur[k] = approach(cur[k], target[k], k === 'lie' ? 5 : 8, dt);
    const g = gait(pose.speed);
    const crawl = pose.stance === 'prone' ? 0.35 : pose.stance === 'crouch' ? 0.6 : 1;
    swing = approach(swing, g.swing * crawl, 6, dt);
    bob = approach(bob, g.bob * crawl, 6, dt);
    if (g.rate > 0) phase += g.rate * dt;
    const s = Math.sin(phase);

    // lying down: the frame tips forward around the feet, then slides back so the head
    // is where the player looks from
    rig.rotation.x = -Math.PI / 2 * cur.lie;
    rig.position.set(0, 0.2 * cur.lie + bob * Math.abs(Math.cos(phase)) * (1 - cur.lie), 1.5 * cur.lie);

    body.position.y = cur.hip;
    for (const l of legs) l.position.y = cur.hip;
    legs[0].rotation.x = cur.legs - cur.split + swing * s; // the left knee down behind
    legs[1].rotation.x = cur.legs + cur.split - swing * s; // the right knee up in front
    body.rotation.x = -cur.lean - 0.04 * Math.min(1, pose.speed / 4) * (1 - cur.lie);
    const br = Math.sin(time * 1.6 + breathe);
    body.scale.set(1, 1 + 0.01 * br, 1 + 0.008 * br);

    const raised = pose.raised && pose.tool !== 'none';
    const armSwing = raised ? 0 : swing * 0.8;
    arms[0].rotation.x = cur.arms - armSwing * s;
    arms[1].rotation.x = cur.arms + armSwing * s;
    // straight arms cannot reach the face: holding an optic up, they read as bent
    const reach = approach(arms[0].scale.y, raised && pose.tool !== 'recorder' && pose.stance !== 'prone' ? 0.74 : 1, 8, dt);
    for (const a of arms) a.scale.y = reach;
    // at rest the arms hang a little out from the body (like the NPCs); raised, the
    // hands come in to the face (arms[0] is the left arm, at -x)
    arms[0].rotation.z = approach(arms[0].rotation.z, raised ? 0.38 : -0.1, 8, dt);
    arms[1].rotation.z = approach(arms[1].rotation.z, raised ? -0.38 : 0.1, 8, dt);
    for (const [k, m] of Object.entries(tools)) m.visible = raised && pose.tool === k;

    // the head follows the look: up/down with pitch, lifted to look ahead when prone
    const look = Math.max(-0.6, Math.min(0.6, pose.pitch || 0)) * (raised ? 0.9 : 0.6);
    head.rotation.x = approach(head.rotation.x, look + cur.lean * 0.6 + 1.3 * cur.lie, 10, dt);
  }

  return {
    group,
    name,
    update,
    /** World position of the top of the hat (for the name tag). */
    headWorld(out) {
      out.set(0, headTop + 0.12, 0);
      return head.localToWorld(out);
    },
    dispose() {
      group.removeFromParent();
      for (const g of geos) g.dispose();
    },
  };
}
