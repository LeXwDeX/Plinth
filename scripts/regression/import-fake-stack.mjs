// #951 导入模型的浏览器整栈回归（本机 fake 栈或 dev-test 的 fake 形态，零费用；Chromium 与 WebKit 各一轮，1440×900）。
//
// 与 API 层的互补：scripts/smoke/smoke-fake-stack.py 的 import-model 组负责 Task、产物、血缘、门禁、上限与服务端渲染；
// 本脚本负责浏览器里才看得见的部分，并且只补 stage-import.mjs（#950）与 window-drop.mjs（#954/#955）没有覆盖的空缺，
// 不重复它们已有的断言（空画板入口、选择框取消、进度与取消、失败重选、画布模式下 .glb 落画板与输入区、混合拖入、
// 两个 .glb 依次导入、.3mf/.usdz 与超限文案）。
//
// 期望（每个引擎）：
//   FORMATS  每种格式各一次「舞台导入」（选择框）：OBJ、STL、PLY、自包含 glTF、FBX、GLB 都导入成功、舞台打开（3D 模式），
//            成功提示是 Schema 的“已在画板中打开”；没有批准卡（严格批准会话里同样不出现，导入不是人工批准的能力）。
//   MOTION   带骨骼与动画的 GLB、二进制与 ASCII 的骨骼动画 FBX：导入成功、提示 Schema 的“已忽略骨骼与动画”、舞台打开；
//            舞台的「转 2D」截图入口登记 model_captures（201）并成为输入区的截图附件；再由 Agent 以该截图重绘，
//            image-to-image Task 成功（fake）。
//   DROP     3D 模式（没有画板）下的三个落点 × 三种载荷：输入区、消息列表空白处、舞台右侧（原画板位置）；
//            载荷为 3D 文件、图片、混合。每个落点都被接管（不跳转）、不出现“不是图片/不支持”类提示；
//            3D 文件导入并打开；右侧落点的图片：提示层写 Schema 的“没有画板，松开改为加入对话附件”，松开后图片成为附件并提示
//            Schema 的“舞台上是 3D 模型，没有画板，图片已加入对话附件”；输入区被占用（附件上传被扣住）时再拖入文件：
//            出现 Schema 的“输入区正在上传或准备”提示，放行后再拖一次一步继续。
//   BIG      约 100 MiB 的 GLB（FIXTURE_DIR 里的 large-100mib.glb）：导入、舞台打开、舞台截图（model_captures）各一次，记录用时与（Chromium）JS 堆。
//
// 用法：
//   本机：python3 scripts/smoke/smoke-fake-stack.py --only import-model --import-browser chromium,webkit（栈、账号与夹具由它准备）
//   单独：python3 scripts/release-env.py smoke dev-test -- node scripts/regression/import-fake-stack.mjs
//        （夹具由脚本调 scripts/smoke/import_model_fixtures.py 写到临时目录，结束删除；需要 python3，FBX 另需 Go）
// 环境变量：BASE、AGENT_TEST_USERNAME、AGENT_TEST_PASSWORD、ART_AI_UPSTREAM_SHAPE=fake（目标不是 fake 形态时退出码 2）、
//   FIXTURE_DIR（可选，已有夹具目录；缺省现场生成）、ENGINES=chromium,webkit（默认两个）、PARTS=formats,motion,drop,big（默认全部）、OUT、PLAYWRIGHT_MODULE_PATH、
//   BIG_TIMEOUT（BIG 段每一步的等待秒数，默认 240）。
// 造数：账号下标题带 rg-<时间戳> 的会话；只提交免费的本地导入 Task 与 fake 的 2D 重绘，不提交任何真实生成。
// 最后一行 `=== import-fake-stack: PASS=n FAIL=n ===`；有 FAIL 时退出码 1。
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { requireFake, launch, newContext, helpers, reporter, outDir, sleep, tag } from './lib.mjs';

requireFake();
// 夹具目录：FIXTURE_DIR（smoke-fake-stack.py 的 import-model 组已写好），否则由 import_model_fixtures.py 现场写到临时目录（FBX 需要 Go，
// 没有 Go 时只缺 FBX 与它们的用例）。脚本不提交任何二进制。
const PARTS = new Set((process.env.PARTS || 'formats,motion,drop,big').split(',').map((item) => item.trim()));
let FIXTURES = process.env.FIXTURE_DIR || '';
let ownFixtures = false;
if (!FIXTURES) {
  FIXTURES = fs.mkdtempSync(path.join(os.tmpdir(), 'import-fixtures-'));
  ownFixtures = true;
  const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
  // 不跑 BIG 段时不生成约 100 MiB 的夹具（写盘与内存都不小）。
  const fixtureArgs = PARTS.has('big') ? [] : ['--no-large'];
  const made = spawnSync('python3', [path.join(root, 'scripts', 'smoke', 'import_model_fixtures.py'), FIXTURES, ...fixtureArgs], { cwd: root, encoding: 'utf8' });
  if (made.status !== 0) {
    console.error(`cannot write the fixtures: ${(made.stderr || '').slice(-300)}`);
    fs.rmSync(FIXTURES, { recursive: true, force: true }); // 半成品可能含 100 MiB 的模型，不留在临时目录
    process.exit(2);
  }
}
const ENGINES = (process.env.ENGINES || 'chromium,webkit').split(',').map((item) => item.trim()).filter(Boolean);
const BIG_TIMEOUT = Number(process.env.BIG_TIMEOUT || 240);
const dir = outDir('import-fake-stack');
const { rec, finish } = reporter('import-fake-stack');
const file = (name) => path.join(FIXTURES, name);
// 没有 Go 时夹具里只缺 FBX：缺的文件只跳过它自己的用例（打一行 SKIP），不让选择框抛错中断整个引擎的其余部分。
const present = (name) => { if (fs.existsSync(file(name))) return true; console.log(`SKIP: ${name} 不在夹具目录（FBX 需要 Go）`); return false; };
const fill = (template, values) => template.replace(/\{(\w+)\}/g, (_match, key) => String(values[key] ?? ''));
// 模型的 refine_image 标记驱动 fake 的 2D 重绘。reference_image_indices 从会话第一张图数起：本会话在截图之前只导入过模型，
// 截图就是第 1 张（API 层的会话里有几条链，所以那边不写序号，用本轮附图作隐式参考）。
const REDRAW = '[[fake:tool:refine_image {"prompt":"redraw the model view as a clean illustration","reference_image_indices":[1]}]]';

// 引擎中途抛错也要关浏览器：不然失败的那个引擎的 Chromium/WebKit 进程会一直挂着，拖住后面的引擎和调用方。
async function run(engine) {
  const browser = await launch(engine);
  try {
    await runIn(engine, browser);
  } finally {
    await browser.close().catch(() => {});
  }
}

async function runIn(engine, browser) {
  const ctx = await newContext(browser);
  const page = await ctx.newPage();
  const h = helpers(ctx, page, dir);
  const label = (text) => `${engine}: ${text}`;
  const [, session] = await h.api('POST', '/api/chat/sessions', { title: `${tag} import-fake-stack-${engine}` });
  await h.api('PUT', `/api/v1/chat/sessions/${session.id}/approval`, { approvalMode: 'manual' });
  await h.openSession(session.id);
  await page.evaluate(() => { window.__navigations = 0; window.addEventListener('beforeunload', () => { window.__navigations += 1; }); });
  const startUrl = page.url();

  const [, schemaBody] = await h.api('GET', '/api/v1/schema');
  const schema = schemaBody.schema || schemaBody;
  const messages = schema.content.messages;
  // 缺失的 Schema 文案键不能回空串：空串让 includes('') 与 replace('', '') 一类断言恒真。缺键记一条 FAIL（每个键一次），
  // 返回一个不会出现在页面上的占位串，依赖它的断言随之失败而不是通过。
  const missingKeys = new Set();
  const text = (key) => {
    const value = messages[key];
    if (typeof value === 'string' && value !== '') return value;
    if (!missingKeys.has(key)) { missingKeys.add(key); rec(false, label(`Schema 文案键 ${key} 存在且非空`)); }
    return `⟦缺失的文案键 ${key}⟧`;
  };
  const opened = (name) => fill(text('ui.studio.window_drop.model_opened'), { filename: name });
  const toasts = () => page.locator('[data-sonner-toast]').allInnerTexts();
  const toastNow = async (needles, seconds = 40) => (await h.waitFor(async () => (await toasts()).find((line) => [].concat(needles).every((needle) => line.includes(needle))), seconds, 400)) || '';
  const imports = async () => (await h.tasksOf(session.id)).filter((task) => task.capability === 'model-import');
  const succeeded = async () => (await imports()).filter((task) => task.state === 'SUCCEEDED');
  const cards = () => page.locator('[data-testid^="approval-card"], [data-testid="generation-approval-card"]').count();
  const button = h.tid('stage-import-model');
  const chips = () => h.tid('composer-attachment-chip').count();
  // 输入区的附件有上限，逐格清空，让每个落点的断言从 0 个附件开始。
  const clearChips = async () => {
    for (let i = 0; i < 12 && (await chips()) > 0; i++) {
      await page.locator('[data-testid="composer-attachment-chip"] button:not([data-testid="composer-attachment-open"])').first().click({ timeout: 3000 }).catch(() => {});
      await sleep(200);
    }
  };
  const choose = async (target, seconds = 15) => {
    const [chooser] = await Promise.all([page.waitForEvent('filechooser', { timeout: seconds * 1000 }), button.first().click()]);
    await chooser.setFiles(target);
  };
  const importByButton = async (name, opts = {}) => {
    const before = (await succeeded()).length;
    await choose(file(name));
    const seconds = opts.seconds || 60;
    const toast = await toastNow([opened(name)], seconds);
    const grown = await h.waitFor(async () => (await succeeded()).length === before + 1, seconds);
    return { toast, ok: !!grown && toast !== '' };
  };
  const stageOpens = async () => !!(await h.waitFor(async () => (await h.tid('stage-3d').count()) > 0, 20));
  const noImageToast = async () => !(await toasts()).some((line) => /不是图片|不支持|校验|unsupported|not a picture/i.test(line.replace(text('ui.studio.window_drop.model_hint'), '')));

  // FORMATS
  if (PARTS.has('formats')) {
    for (const name of ['cube.obj', 'tetra.stl', 'tetra.ply', 'triangle.gltf', 'plain.fbx', 'sphere.glb'].filter(present)) {
      const { ok, toast } = await importByButton(name);
      rec(ok, label(`FORMATS ${name}：舞台导入成功并提示“已在画板中打开”`), toast.replace(/\s+/g, ' ').slice(0, 120));
      rec(await stageOpens(), label(`FORMATS ${name}：舞台打开模型（3D 模式）`));
      await page.locator('[data-sonner-toast] [data-close-button]').first().click({ timeout: 1000 }).catch(() => {});
    }
    rec((await cards()) === 0, label('FORMATS 严格批准的会话里导入也没有批准卡（导入不是人工批准的能力，人的点击就是批准）'));
    await h.shot(`import-formats-${engine}`);
  }

  // MOTION
  if (PARTS.has('motion')) {
    const motionText = text('task.notice.import_ignored_motion');
    for (const name of ['motion.glb', 'motion.fbx', 'motion-ascii.fbx'].filter(present)) {
      const { ok } = await importByButton(name);
      rec(ok, label(`MOTION ${name}：导入成功并打开`));
      // 提示必须在这个文件自己的成功提示里（同一条 toast 带文件名与说明），上一个文件留下的提示不算。
      rec(await toastNow([opened(name), motionText], 20) !== '', label(`MOTION ${name}：提示 Schema 的“已忽略骨骼与动画”`), motionText);
      rec(await stageOpens(), label(`MOTION ${name}：舞台打开静态模型`));
      await page.locator('[data-sonner-toast] [data-close-button]').first().click({ timeout: 1000 }).catch(() => {});
    }
    // 截图入口：舞台头的「转 2D」，随后以截图重绘。
    const offerings = (await h.api('GET', '/api/v1/offerings'))[1].offerings;
    const redraw = offerings.find((item) => item.id === 'openai/gpt-image-2/image-to-image');
    if (redraw) await h.api('PUT', `/api/v1/chat/sessions/${session.id}/model2d`, { explicit_model_2d: redraw.id });
    const capture = h.tid('stage-capture');
    const have = await h.waitFor(async () => (await capture.count()) > 0, 20);
    rec(!!have, label('MOTION 舞台头有「转 2D」截图入口'));
    if (have) {
      const chipsBefore = await chips();
      const registered = page.waitForResponse((response) => /\/api\/v1\/model-captures$/.test(response.url()) && response.request().method() === 'POST', { timeout: 60000 }).catch(() => null);
      await capture.first().click();
      const response = await registered;
      rec(response && response.status() === 201, label('MOTION 舞台截图登记 model_captures（201）'), String(response && response.status()));
      rec(await h.waitFor(async () => (await chips()) === chipsBefore + 1, 30), label('MOTION 截图成为输入区的附件'));
      const known = new Set((await h.tasksOf(session.id)).map((task) => task.id));
      await page.locator('[data-testid=studio-composer] textarea').first().fill(`重绘这张截图 ${REDRAW}`);
      await h.waitFor(async () => h.tid('composer-send').first().isEnabled(), 30, 300);
      await h.tid('composer-send').first().click();
      const redrawn = await h.waitFor(async () => {
        await h.approvePending(session.id);
        return (await h.tasksOf(session.id)).find((task) => !known.has(task.id) && task.capability === 'image-to-image' && task.state === 'SUCCEEDED');
      }, 90);
      rec(!!redrawn, label('MOTION Agent 以截图重绘：image-to-image Task 成功'));
      await h.shot(`import-motion-capture-${engine}`);
    }
  }

  // DROP：此时舞台是 3D 模型（没有画板）。
  if (PARTS.has('drop')) {
    // 单独跑 PARTS=drop 时前面没有导入过模型：先导入一个，让舞台处于 3D 模式（没有画板），落点的期望才成立。
    if ((await h.tid('stage-3d').count()) === 0) {
      const { ok } = await importByButton('sphere.glb');
      rec(ok && await stageOpens(), label('DROP 前置：舞台打开一个 3D 模型（没有画板）'));
    }
    const glbB64 = fs.readFileSync(file('sphere.glb')).toString('base64');
    let serial = 0;
    // 图片每次现画一张不同颜色的 PNG：输入区按内容去重，同一张图第二次拖入不会再成为附件。
    const transfer = (kind) => page.evaluateHandle(async ([kind, glb, n]) => {
      const dt = new DataTransfer();
      if (kind !== 'glb') {
        const canvas = document.createElement('canvas'); canvas.width = 64; canvas.height = 48;
        const context = canvas.getContext('2d'); context.fillStyle = `rgb(${(n * 37) % 256},${(n * 91) % 256},${(n * 53) % 256})`; context.fillRect(0, 0, 64, 48);
        const blob = await new Promise((resolve) => canvas.toBlob(resolve, 'image/png'));
        dt.items.add(new File([blob], `drop-${n}.png`, { type: 'image/png' }));
      }
      if (kind !== 'png') dt.items.add(new File([Uint8Array.from(atob(glb), (char) => char.charCodeAt(0))], 'sphere.glb', { type: 'model/gltf-binary' }));
      return dt;
    }, [kind, glbB64, (serial += 1)]);
    const fire = (type, x, y, dt) => page.evaluate(([type, x, y, dt]) => {
      const event = new DragEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y, dataTransfer: dt });
      (document.elementFromPoint(x, y) || document.body).dispatchEvent(event);
      return event.defaultPrevented;
    }, [type, x, y, dt]);
    const box = async (testId) => { const rect = await h.tid(testId).first().boundingBox(); return rect ? [Math.round(rect.x + rect.width / 2), Math.round(rect.y + rect.height / 2)] : null; };
    const composer = (await box('studio-composer')) || [300, 800];
    const points = { composer, list: [200, 300], stage: [1250, 400] };
    const ZONE = 'window-drop-zone-board';
    for (const [pointName, [x, y]] of Object.entries(points)) {
      for (const kind of ['glb', 'png', 'mixed']) {
        const name = `${pointName} × ${kind}`;
        await clearChips();
        const importsBefore = (await succeeded()).length;
        const chipsBefore = await chips();
        const over = await fire('dragover', x, y, await transfer(kind));
        rec(over, label(`DROP ${name}：dragover 被接管（不会被浏览器当作导航）`));
        if (pointName === 'stage' && kind === 'png') {
          const zoneText = await h.tid(ZONE).innerText().catch(() => '');
          rec(zoneText.includes(text('ui.studio.window_drop.board_unavailable_hint')), label('DROP stage × png：3D 模式下提示层写“没有画板，松开改为加入对话附件”（Schema 文案）'), zoneText.replace(/\s+/g, ' '));
        }
        const dropped = await fire('drop', x, y, await transfer(kind));
        rec(dropped, label(`DROP ${name}：drop 被接管`));
        if (kind !== 'png') rec(!!(await h.waitFor(async () => (await succeeded()).length === importsBefore + 1, 40)), label(`DROP ${name}：3D 文件导入成功`));
        if (kind !== 'glb') rec(!!(await h.waitFor(async () => (await chips()) === chipsBefore + 1, 20)), label(`DROP ${name}：图片成为输入区附件（3D 模式没有画板）`));
        if (pointName === 'stage' && kind !== 'glb') {
          rec(await toastNow([text('ui.studio.window_drop.board_fallback')], 10) !== '', label(`DROP ${name}：提示 Schema 的“舞台上是 3D 模型，没有画板，图片已加入对话附件”`));
        }
        await sleep(400);
        rec(await noImageToast(), label(`DROP ${name}：没有“图片不支持”类提示`), (await toasts()).join(' / ').slice(0, 200));
        rec((await page.evaluate(() => window.__navigations)) === 0 && page.url() === startUrl, label(`DROP ${name}：页面没有跳转`));
        rec(await stageOpens(), label(`DROP ${name}：舞台仍是 3D 模型`));
        await page.locator('[data-sonner-toast] [data-close-button]').first().click({ timeout: 1000 }).catch(() => {});
      }
    }
    await h.shot(`import-drop-${engine}`);

    // 输入区被占用：发送一条带图片附件的消息，并扣住它的附件上传（普通上传，不是导入用途）；上传期间输入区是“上传中”，
    // 此时再拖入文件应得到 Schema 的 locked 提示；放行后，那条消息照常发出，再拖一次一步加入附件。
    await clearChips();
    await fire('drop', ...points.list, await transfer('png'));
    await h.waitFor(async () => (await chips()) === 1, 20);
    const held = [];
    let release = null;
    const gate = new Promise((resolve) => { release = resolve; });
    const holdPattern = /\/api\/v1\/assets(\?(?!.*purpose=model_import).*)?$/;
    await page.route(holdPattern, async (route) => {
      if (route.request().method() !== 'POST') { await route.continue(); return; }
      held.push(route);
      await gate;
      await route.continue();
    });
    const repliesBefore = await h.finalReplies(session.id);
    await page.locator('[data-testid=studio-composer] textarea').first().fill('看一下这张图');
    await h.waitFor(async () => h.tid('composer-send').first().isEnabled(), 30, 300);
    await h.tid('composer-send').first().click();
    const sawUpload = await h.waitFor(async () => held.length > 0, 20);
    rec(!!sawUpload, label('DROP locked：发送带图片的消息，附件上传被扣住（输入区上传中）'));
    const lockedText = text('ui.studio.window_drop.locked');
    const chipsHeld = await chips();
    await fire('drop', ...points.composer, await transfer('png'));
    rec(await toastNow([lockedText], 10) !== '', label('DROP locked：输入区占用时再拖入文件有可见反馈（Schema 的“输入区正在上传或准备”）'), lockedText);
    await sleep(500);
    rec((await chips()) <= chipsHeld, label('DROP locked：这次拖入没有加入附件（提示里写明再拖一次即可）'));
    release();
    rec(!!(await h.waitFor(async () => (await h.finalReplies(session.id)) > repliesBefore, 90)), label('DROP locked：放行后那条消息照常发出并得到回复'));
    await page.unroute(holdPattern);
    await h.waitFor(async () => (await h.tid('composer-send').first().isEnabled().catch(() => true)), 20, 300);
    await clearChips();
    await fire('drop', ...points.list, await transfer('png'));
    rec(!!(await h.waitFor(async () => (await chips()) === 1, 30)), label('DROP locked：放行后再拖一次，一步加入附件'));
  }

  // BIG
  if (PARTS.has('big') && !fs.existsSync(file('large-100mib.glb'))) {
    rec(false, label('BIG 夹具目录里有 large-100mib.glb'), FIXTURES);
  } else if (PARTS.has('big')) {
    const heap = () => page.evaluate(() => (performance.memory ? Math.round(performance.memory.usedJSHeapSize / 1048576) : null)).catch(() => null);
    const started = Date.now();
    const before = (await succeeded()).length;
    await choose(file('large-100mib.glb'), 30);
    const done = await h.waitFor(async () => (await succeeded()).length === before + 1, BIG_TIMEOUT);
    const importedIn = Math.round((Date.now() - started) / 1000);
    rec(!!done, label(`BIG 约 100 MiB 的 GLB 上传并导入成功（${importedIn} 秒，含上传）`));
    const openedAt = Date.now();
    const toast = await toastNow([opened('large-100mib.glb')], BIG_TIMEOUT);
    rec(toast !== '' && await stageOpens(), label(`BIG 舞台打开该模型（${Math.round((Date.now() - openedAt) / 1000)} 秒后提示）`), toast.replace(/\s+/g, ' ').slice(0, 100));
    const stageUp = Date.now();
    const viewerReady = await h.waitFor(async () => page.evaluate(() => {
      const viewer = document.querySelector('[data-testid="stage-3d"] model-viewer');
      return !!viewer && !!viewer.loaded;
    }), BIG_TIMEOUT, 500);
    rec(!!viewerReady, label(`BIG 查看器加载完成（${Math.round((Date.now() - stageUp) / 1000)} 秒，JS 堆 ${await heap()} MiB）`));
    const capture = h.tid('stage-capture');
    const shotStart = Date.now();
    const registered = page.waitForResponse((response) => /\/api\/v1\/model-captures$/.test(response.url()) && response.request().method() === 'POST', { timeout: BIG_TIMEOUT * 1000 }).catch(() => null);
    await capture.first().click();
    const response = await registered;
    rec(response && response.status() === 201, label(`BIG 舞台截图登记 model_captures（${Math.round((Date.now() - shotStart) / 1000)} 秒，JS 堆 ${await heap()} MiB）`), String(response && response.status()));
    rec(await noImageToast(), label('BIG 没有错误提示'));
    await h.shot(`import-big-${engine}`);
  }
  await ctx.close();
}

for (const engine of ENGINES) {
  try { await run(engine); } catch (error) { rec(false, `${engine}: 脚本异常`, String(error && error.message || error).slice(0, 300)); }
}
if (ownFixtures) fs.rmSync(FIXTURES, { recursive: true, force: true });
process.exit(finish(dir));
