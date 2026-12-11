#!/usr/bin/env node
/**
 * Local measurement for #952: can the browser viewer the product uses (the
 * <model-viewer> element the workspace embeds) load a static GLB of about
 * 100 MiB and take a high-resolution picture of it, in Chromium and WebKit?
 * Not a gate: it prints one JSON line per engine (load time, snapshot time,
 * whether the page survived, JS heap where the engine exposes it) and exits
 * non-zero only when the harness itself cannot run. No server, no login, no
 * upstream: the model is generated here and served from a loopback port.
 *
 *   node scripts/measure-large-model-viewer.mjs
 *
 * Optional env: GRID (vertices per side of the generated grid, default 1360,
 * which is about 103.5 MB: 1.85M vertices and 3.7M triangles, the geometry the
 * 100 MiB static profile can hold), ENGINES (comma list, default
 * chromium,webkit), SNAPSHOT (square snapshot size in pixels, default 2048),
 * PLAYWRIGHT_MODULE_PATH (a package.json whose node_modules hold playwright and
 * @google/model-viewer when this worktree has no node_modules).
 */
import { createRequire } from 'node:module';
import { createServer } from 'node:http';
import { existsSync, readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('..', import.meta.url));
const anchors = [process.env.PLAYWRIGHT_MODULE_PATH, path.join(root, 'package.json'), path.join(process.cwd(), 'package.json')].filter(Boolean);
function resolveFrom(request) {
  for (const anchor of anchors) {
    try { return createRequire(anchor).resolve(request); } catch { /* try the next place */ }
  }
  throw new Error(`cannot resolve ${request}: set PLAYWRIGHT_MODULE_PATH to a package.json next to a node_modules that has it`);
}
const pw = createRequire(resolveFrom('playwright/package.json'))('playwright');
const viewerScript = readFileSync(resolveFrom('@google/model-viewer/dist/model-viewer-umd.min.js'));

const GRID = Number(process.env.GRID || 1360);
const SNAPSHOT = Number(process.env.SNAPSHOT || 2048);
const ENGINES = (process.env.ENGINES || 'chromium,webkit').split(',').map(name => name.trim()).filter(Boolean);

// A gently rippled grid with positions, normals, UVs and uint32 indices, the
// same shape as modelinputtest.Large except for the ripple. The POSITION
// accessor's min and max are measured from the float32 values written, since the
// server's static-glb-v1 check compares them exactly (#1077): a hand-written
// bound is not exact for a rippled surface and the server would refuse the file.
// The normals stay +Z, which is only right for the viewer measurement; use
// modelinputtest.Large for a file that must go through an upload.
function buildGlb(side) {
  const vertices = side * side;
  const triangles = 2 * (side - 1) * (side - 1);
  const positions = new Float32Array(vertices * 3);
  const normals = new Float32Array(vertices * 3);
  const uvs = new Float32Array(vertices * 2);
  const lowest = [Infinity, Infinity, Infinity];
  const highest = [-Infinity, -Infinity, -Infinity];
  for (let y = 0; y < side; y++) {
    for (let x = 0; x < side; x++) {
      const i = y * side + x;
      const u = x / (side - 1);
      const v = y / (side - 1);
      positions.set([u, v, 0.05 * Math.sin(u * 20) * Math.cos(v * 20)], i * 3);
      for (let axis = 0; axis < 3; axis++) {
        const value = positions[i * 3 + axis];
        if (value < lowest[axis]) lowest[axis] = value;
        if (value > highest[axis]) highest[axis] = value;
      }
      normals.set([0, 0, 1], i * 3);
      uvs.set([u, v], i * 2);
    }
  }
  const indices = new Uint32Array(triangles * 3);
  let k = 0;
  for (let y = 0; y < side - 1; y++) {
    for (let x = 0; x < side - 1; x++) {
      const a = y * side + x;
      const b = a + 1;
      const c = a + side;
      const d = c + 1;
      indices.set([a, b, c, b, d, c], k);
      k += 6;
    }
  }
  const parts = [positions, normals, uvs, indices].map(array => Buffer.from(array.buffer, array.byteOffset, array.byteLength));
  const offsets = [];
  let offset = 0;
  for (const part of parts) { offsets.push(offset); offset += part.length; }
  const json = {
    asset: { version: '2.0', generator: 'measure-large-model-viewer' },
    scene: 0, scenes: [{ nodes: [0] }], nodes: [{ mesh: 0 }],
    meshes: [{ primitives: [{ attributes: { POSITION: 0, NORMAL: 1, TEXCOORD_0: 2 }, indices: 3, mode: 4 }] }],
    buffers: [{ byteLength: offset }],
    bufferViews: parts.map((part, index) => ({ buffer: 0, byteOffset: offsets[index], byteLength: part.length, target: index === 3 ? 34963 : 34962 })),
    accessors: [
      { bufferView: 0, componentType: 5126, count: vertices, type: 'VEC3', min: lowest, max: highest },
      { bufferView: 1, componentType: 5126, count: vertices, type: 'VEC3' },
      { bufferView: 2, componentType: 5126, count: vertices, type: 'VEC2' },
      { bufferView: 3, componentType: 5125, count: triangles * 3, type: 'SCALAR' },
    ],
  };
  let jsonBytes = Buffer.from(JSON.stringify(json));
  jsonBytes = Buffer.concat([jsonBytes, Buffer.alloc((4 - (jsonBytes.length % 4)) % 4, 0x20)]);
  const bin = Buffer.concat(parts);
  const header = Buffer.alloc(12);
  header.write('glTF', 0, 'ascii');
  header.writeUInt32LE(2, 4);
  header.writeUInt32LE(12 + 8 + jsonBytes.length + 8 + bin.length, 8);
  const jsonHeader = Buffer.alloc(8);
  jsonHeader.writeUInt32LE(jsonBytes.length, 0);
  jsonHeader.write('JSON', 4, 'ascii');
  const binHeader = Buffer.alloc(8);
  binHeader.writeUInt32LE(bin.length, 0);
  binHeader.write('BIN\0', 4, 'latin1');
  return Buffer.concat([header, jsonHeader, jsonBytes, binHeader, bin]);
}

const model = buildGlb(GRID);
const page = `<!doctype html><meta charset="utf-8"><body style="margin:0"><script src="/viewer.js"></script>
<model-viewer id="viewer" src="/model.glb" camera-controls style="width:800px;height:600px"></model-viewer>`;
const server = createServer((request, response) => {
  if (request.url === '/model.glb') {
    response.writeHead(200, { 'Content-Type': 'model/gltf-binary', 'Content-Length': model.length });
    response.end(model);
  } else if (request.url === '/viewer.js') {
    response.writeHead(200, { 'Content-Type': 'text/javascript' });
    response.end(viewerScript);
  } else {
    response.writeHead(200, { 'Content-Type': 'text/html' });
    response.end(page);
  }
});
await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
const origin = `http://127.0.0.1:${server.address().port}`;

async function measure(engine) {
  const result = { engine, model_bytes: model.length, grid: GRID, snapshot: SNAPSHOT };
  const launcher = pw[engine];
  if (!launcher) return { ...result, error: 'unknown engine' };
  let browser;
  try {
    browser = await launcher.launch();
  } catch (error) {
    return { ...result, error: `cannot launch: ${String(error.message).split('\n')[0]}` };
  }
  try {
    const context = await browser.newContext({ viewport: { width: 800, height: 600 } });
    const tab = await context.newPage();
    const problems = [];
    tab.on('pageerror', error => problems.push(String(error.message).slice(0, 200)));
    tab.on('crash', () => problems.push('page crashed'));
    const started = Date.now();
    await tab.goto(origin, { waitUntil: 'domcontentloaded' });
    const loaded = await tab.evaluate(() => new Promise(resolve => {
      const viewer = document.getElementById('viewer');
      // The model may finish before this listener is attached (a fast engine or
      // a small GRID); model-viewer exposes that as its `loaded` property.
      if (viewer.loaded) { resolve({ ok: true }); return; }
      const timer = setTimeout(() => resolve({ ok: false, reason: 'no load event in 180 s' }), 180000);
      viewer.addEventListener('load', () => { clearTimeout(timer); resolve({ ok: true }); });
      viewer.addEventListener('error', event => { clearTimeout(timer); resolve({ ok: false, reason: String(event.detail?.sourceError?.message || 'error event') }); });
    }));
    result.load_ms = Date.now() - started;
    result.loaded = loaded.ok;
    if (!loaded.ok) result.reason = loaded.reason;
    if (loaded.ok) {
      const snapshotStarted = Date.now();
      const snapshot = await tab.evaluate(async size => {
        const viewer = document.getElementById('viewer');
        // The element's own size is the snapshot size: grow it, let it draw once, then capture.
        viewer.style.width = `${size}px`;
        viewer.style.height = `${size}px`;
        await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
        const blob = await viewer.toBlob({ mimeType: 'image/png', idealAspect: false });
        const bitmap = await createImageBitmap(blob);
        return { bytes: blob.size, width: bitmap.width, height: bitmap.height, requested: size };
      }, SNAPSHOT).catch(error => ({ error: String(error.message).slice(0, 200) }));
      result.snapshot_ms = Date.now() - snapshotStarted;
      result.snapshot_result = snapshot;
    }
    result.js_heap_mib = await tab.evaluate(() => performance.memory ? Math.round(performance.memory.usedJSHeapSize / 1048576) : null).catch(() => null);
    result.page_alive = await tab.evaluate(() => true).catch(() => false);
    result.problems = problems;
  } catch (error) {
    result.error = String(error.message).split('\n')[0];
  } finally {
    await browser.close().catch(() => {});
  }
  return result;
}

try {
  for (const engine of ENGINES) console.log(JSON.stringify(await measure(engine)));
} finally {
  server.close();
}
