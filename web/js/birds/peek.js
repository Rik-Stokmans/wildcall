// [R3] The one-bird depth probe behind "it is right there but hidden" (peekLogic.js has
// the rules). The visibility audit's test (audit.js), made cheap enough for a few times
// a second: only the small square of the view around ONE bird is rendered, into a 32×32
// target, through a copy of the camera narrowed to that square (setViewOffset):
//   1. the scene without birds, for its depth (leaf windows and grass lines included,
//      exactly what the player sees);
//   2. the core of the bird (70 % of its drawn size) against that depth, inside an
//      occlusion query: does any of it show?
// The answer arrives a frame or two later (no read-back, which stalls the frame on some
// GPUs). Never per frame, never for every bird.
import * as THREE from 'three';

const RES = 32;
/** The core of the bird that must show (its drawn size × this, about the feet). */
const CORE = 0.7;

export function createPeekProbe({ renderer, scene, camera, root }) {
  let rt = null;
  const cam = new THREE.PerspectiveCamera();
  const mat = new THREE.MeshBasicMaterial({ color: 0xff0000, fog: false, toneMapped: false });
  const v = new THREE.Vector3();
  const prevClear = new THREE.Color();
  const gl = renderer?.getContext?.() || null;
  let query = null, pendingId = 0;
  const dbg = { skipScene: false };
  /** The latest finished measurement: { id, frac (1 = some of its core shows, 0 = hidden), seq }. */
  const latest = { id: 0, frac: NaN, seq: 0 };

  /** Collect a finished query (call every frame; never waits). */
  function poll() {
    if (!query || !pendingId || !gl) return;
    if (!gl.getQueryParameter(query, gl.QUERY_RESULT_AVAILABLE)) return;
    const any = gl.getQueryParameter(query, gl.QUERY_RESULT);
    latest.id = pendingId; latest.frac = any ? 1 : 0; latest.seq++;
    pendingId = 0;
  }

  /**
   * Start measuring whether the core of bird `id` (view root `object`, body centre
   * `centre`, drawn length `len` m) shows on screen. The answer lands in `latest` a frame
   * or two later (poll). Returns false when nothing started (one at a time).
   */
  function measure(id, object, centre, len) {
    if (!renderer || !gl || !object || pendingId) return false;
    camera.updateMatrixWorld();
    v.copy(centre).project(camera);
    if (!(v.z < 1 && v.z > -1)) return false;
    const W = 1280, H = 720;
    const sx = (v.x * 0.5 + 0.5) * W, sy = (1 - (v.y * 0.5 + 0.5)) * H;
    const dist = centre.distanceTo(v.setFromMatrixPosition(camera.matrixWorld));
    const pxPerM = H / (2 * Math.tan((camera.fov * Math.PI) / 360) * Math.max(dist, 0.05));
    const side = Math.max(10, len * pxPerM * 1.6);
    if (!rt) rt = new THREE.WebGLRenderTarget(RES, RES, { depthBuffer: true, samples: 0 });
    if (!query) query = gl.createQuery();
    cam.position.setFromMatrixPosition(camera.matrixWorld);
    cam.quaternion.setFromRotationMatrix(camera.matrixWorld);
    // Nothing beyond the bird can hide it: the far plane just behind it culls the rest.
    cam.fov = camera.fov; cam.near = camera.near; cam.far = Math.max(camera.near * 2, dist + Math.max(1, len * 2)); cam.aspect = W / H;
    cam.setViewOffset(W, H, sx - side / 2, sy - side / 2, side, side);
    cam.updateMatrixWorld(true);

    const prevTarget = renderer.getRenderTarget();
    const prevAuto = renderer.autoClear;
    renderer.getClearColor(prevClear);
    const prevAlpha = renderer.getClearAlpha();
    const prevShadow = renderer.shadowMap.autoUpdate;
    const vis = scene.children.map((o) => o.visible);
    const sub = object.children.map((o) => o.visible);
    const camKids = camera.children.map((o) => o.visible);
    const objMat = object.material;
    const objVis = object.visible;
    const sc = object.scale.x;
    let started = false;
    try {
      renderer.shadowMap.autoUpdate = false;
      renderer.autoClear = false;
      renderer.setRenderTarget(rt);
      renderer.setClearColor(0x000000, 0);
      // 1. depth of the world as drawn (birds and their effects hidden).
      root.visible = false;
      for (const o of scene.children) if (o.name === 'birds-fx' || o.name === 'songsight') o.visible = false;
      for (const o of camera.children) o.visible = false; // the held tool
      renderer.clear(true, true, true);
      if (!dbg.skipScene) renderer.render(scene, cam);
      // 2. the bird's core alone against that depth, counted by an occlusion query
      //    (no read-back: a read-back stalls the frame on some GPUs).
      root.visible = true;
      for (const o of object.children) o.visible = false; // outline shells
      object.visible = true;
      object.material = mat;
      object.scale.setScalar(sc * CORE);
      object.updateMatrixWorld(true);
      gl.beginQuery(gl.ANY_SAMPLES_PASSED, query);
      renderer.render(object, cam);
      gl.endQuery(gl.ANY_SAMPLES_PASSED);
      pendingId = id; started = true;
    } finally {
      object.scale.setScalar(sc);
      object.updateMatrixWorld(true);
      object.material = objMat;
      object.visible = objVis;
      object.children.forEach((o, i) => { o.visible = sub[i]; });
      camera.children.forEach((o, i) => { o.visible = camKids[i]; });
      scene.children.forEach((o, i) => { o.visible = vis[i]; });
      root.visible = true;
      renderer.setRenderTarget(prevTarget);
      renderer.autoClear = prevAuto;
      renderer.setClearColor(prevClear, prevAlpha);
      renderer.shadowMap.autoUpdate = prevShadow;
    }
    return started;
  }

  return { measure, poll, latest, dbg, dispose() { rt?.dispose(); mat.dispose(); if (query && gl) gl.deleteQuery(query); } };
}
