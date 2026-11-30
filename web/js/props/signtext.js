// [P7] Painted lettering on signpost arms (the planes come from small.js buildSign).
import * as THREE from 'three';

/**
 * [P7] Painted lettering for signpost arms: one canvas atlas (a row per arm), one mesh
 * with a quad on each face of each board. Returns null without a DOM (tests).
 */
export function signLetters(planes, ink) {
  if (typeof document === 'undefined' || !planes.length) return null;
  const rowH = 64, W = 512;
  const canvas = document.createElement('canvas');
  canvas.width = W; canvas.height = rowH * planes.length;
  const g = canvas.getContext('2d');
  if (!g) return null;
  const font = (getComputedStyle(document.documentElement).getPropertyValue('--font-journal') || 'serif').trim() || 'serif';
  g.fillStyle = '#' + ink.toString(16).padStart(6, '0');
  g.textBaseline = 'middle';
  g.textAlign = 'center';
  planes.forEach((p, i) => {
    let size = 40;
    g.font = `600 ${size}px ${font}`;
    while (size > 18 && g.measureText(p.name).width > W - 24) { size -= 2; g.font = `600 ${size}px ${font}`; }
    g.fillText(p.name, W / 2, rowH * i + rowH / 2 + 2);
  });
  const tex = new THREE.CanvasTexture(canvas);
  tex.colorSpace = THREE.SRGBColorSpace;
  tex.anisotropy = 4;
  const pos = [], uv = [], nor = [];
  const quad = (p, side, row) => {
    // board axis u = (cos a, 0, −sin a); face normal n = (sin a, 0, cos a) · side
    const ux = Math.cos(p.a), uz = -Math.sin(p.a);
    const nx = Math.sin(p.a) * side, nz = Math.cos(p.a) * side;
    // [R5] optional n0 (board centre off the axis, along +n) and d (half thickness)
    const n0 = +p.n0 || 0, d = Number.isFinite(p.d) ? p.d : 0.028;
    const cx = ux * p.mid + Math.sin(p.a) * n0 + nx * d, cz = uz * p.mid + Math.cos(p.a) * n0 + nz * d;
    // text reads along +u on the front face and along −u on the back face
    const rx = ux * side, rz = uz * side;
    const hw = p.w / 2, hh = p.h / 2;
    const v0 = 1 - (row + 1) / planes.length, v1 = 1 - row / planes.length;
    const corners = [[-hw, -hh, 0, v0], [hw, -hh, 1, v0], [hw, hh, 1, v1], [-hw, hh, 0, v1]];
    const pts = corners.map(([du, dv, tu, tv]) => [cx + rx * du, p.y + dv, cz + rz * du, tu, tv]);
    for (const k of [0, 1, 2, 0, 2, 3]) {
      const q = pts[k];
      pos.push(q[0], q[1], q[2]); uv.push(q[3], q[4]); nor.push(nx, 0, nz);
    }
  };
  planes.forEach((p, i) => { quad(p, 1, i); quad(p, -1, i); });
  const geo = new THREE.BufferGeometry();
  geo.setAttribute('position', new THREE.Float32BufferAttribute(pos, 3));
  geo.setAttribute('normal', new THREE.Float32BufferAttribute(nor, 3));
  geo.setAttribute('uv', new THREE.Float32BufferAttribute(uv, 2));
  const mat = new THREE.MeshLambertMaterial({ map: tex, transparent: true, alphaTest: 0.35, depthWrite: false });
  mat.name = 'props-sign-letters';
  const mesh = new THREE.Mesh(geo, mat);
  mesh.name = 'sign-letters';
  mesh.renderOrder = 2;
  return { mesh, dispose() { geo.dispose(); mat.dispose(); tex.dispose(); } };
}

