// #954 全窗口拖拽接管回归（dev-test，fake 上游，零费用；Chromium 与 WebKit 各一轮，1440×900）。
//
// 期望（每个引擎）：
//   LAYER   外部文件拖进窗口：任何位置的 dragover 都被接管（defaultPrevented），出现覆盖全窗口的提示层；
//           指针在对话一侧时对话区为强调态、画板区为待命态，移到右侧（含顶栏右半）后互换；
//           应用内拖动（只带 text/plain）不出现提示层；离开窗口（边缘 dragleave）与 Esc 后提示层消失。
//   CHAT    图片落在消息列表空白处：成为输入区附件，页面没有跳转（beforeunload 未触发）。
//   BOARD   图片落在右侧栏、顶栏右半：放入画板（图层数 +1）；图片加 .glb 混合：图片放入、.glb 给出 Schema 文案，
//           不出现图片校验报错；单独的 .glb 落在对话侧与画板侧都被接管并给出文案。
// 拖放事件由页面内构造的 DataTransfer 与 DragEvent 派发（Playwright 无法发起真实的操作系统拖拽），
// 所以它核对的是接管、分发与提示层的逻辑，不替代人工在真实浏览器里拖一次文件的验收。
//
// 用法（地址与 Agent 专用账号由 release-env.py 注入）：
//   python3 scripts/release-env.py smoke dev-test -- node scripts/regression/window-drop.mjs
// 环境变量：ENGINES=chromium,webkit（默认两个）；OUT；PLAYWRIGHT_MODULE_PATH。
// 造数：Agent 专用账号下标题带 rg-<时间戳> 的 1 个会话；不提交任何生成。目标不是 fake 形态时退出码 2。
// 最后一行 `=== window-drop: PASS=n FAIL=n ===`；有 FAIL 时退出码 1。
import { requireFake, launch, newContext, helpers, reporter, outDir, sleep, tag } from './lib.mjs';

requireFake();
const ENGINES = (process.env.ENGINES || 'chromium,webkit').split(',').map((item) => item.trim()).filter(Boolean);
const dir = outDir('window-drop');
const { rec, finish } = reporter('window-drop');

async function run(engine) {
  const browser = await launch(engine);
  const ctx = await newContext(browser);
  const page = await ctx.newPage();
  const h = helpers(ctx, page, dir);
  const [, session] = await h.api('POST', '/api/chat/sessions', { title: `${tag} window-drop-${engine}` });
  await h.openSession(session.id);
  await page.evaluate(() => { window.__navigations = 0; window.addEventListener('beforeunload', () => { window.__navigations += 1; }); });

  const transfer = (kinds) => page.evaluateHandle(async (kinds) => {
    const dt = new DataTransfer();
    if (kinds.includes('png')) {
      const canvas = document.createElement('canvas'); canvas.width = 64; canvas.height = 48;
      const context = canvas.getContext('2d'); context.fillStyle = '#3366cc'; context.fillRect(0, 0, 64, 48);
      const blob = await new Promise((resolve) => canvas.toBlob(resolve, 'image/png'));
      dt.items.add(new File([blob], 'blue.png', { type: 'image/png' }));
    }
    if (kinds.includes('glb')) dt.items.add(new File(['glTF'], 'model.glb', { type: '' }));
    if (kinds.includes('text')) dt.setData('text/plain', 'layer');
    return dt;
  }, kinds);
  const fire = (type, x, y, dt) => page.evaluate(([type, x, y, dt]) => {
    const event = new DragEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y, dataTransfer: dt });
    (document.elementFromPoint(x, y) || document.body).dispatchEvent(event);
    return event.defaultPrevented;
  }, [type, x, y, dt]);
  const state = (zone) => h.tid(`window-drop-zone-${zone}`).getAttribute('data-state').catch(() => null);
  const layerShown = async () => (await h.tid('window-drop-layer').count()) > 0;
  const layers = () => page.locator('[data-testid="canvas-layers-list"] li').count();
  const toasts = () => page.locator('[data-sonner-toast]').allInnerTexts();
  const label = (text) => `${engine}: ${text}`;

  // LAYER
  const files = await transfer(['png']);
  const taken = await fire('dragover', 100, 400, files);
  rec(taken && await layerShown(), label('LAYER 外部文件 dragover 被接管并出现提示层'));
  rec(await state('chat') === 'active' && await state('board') === 'standby', label('LAYER 指针在对话侧：对话强调、画板待命'));
  await fire('dragover', 1000, 20, files);
  rec(await state('board') === 'active' && await state('chat') === 'standby', label('LAYER 指针移到顶栏右半：画板强调、对话待命'));
  await h.shot(`window-drop-${engine}`);
  await page.keyboard.press('Escape');
  rec(!(await layerShown()), label('LAYER Esc 后提示层消失'));
  await fire('dragover', 100, 400, files);
  await fire('dragleave', 0, 0, await transfer(['png']));
  rec(!(await layerShown()), label('LAYER 拖出窗口边缘后提示层消失'));
  const text = await transfer(['text']);
  const inApp = await fire('dragover', 100, 400, text);
  rec(!inApp && !(await layerShown()), label('LAYER 应用内的文字拖动不触发提示层、不被接管'));

  // CHAT
  const attachedBefore = await h.tid('composer-attachment-chip').count();
  rec(await fire('drop', 200, 300, await transfer(['png'])), label('CHAT 图片落在消息列表空白处被接管'));
  await sleep(1500);
  rec(await h.tid('composer-attachment-chip').count() === attachedBefore + 1, label('CHAT 成为输入区附件'));

  // BOARD
  const before = await layers();
  await fire('drop', 1250, 400, await transfer(['png']));
  await sleep(2500);
  rec(await layers() === before + 1, label('BOARD 图片落在右侧栏：放入画板'));
  await fire('drop', 1000, 20, await transfer(['png', 'glb']));
  await sleep(2500);
  const mixed = await toasts();
  rec(await layers() === before + 2 && mixed.some((line) => line.includes('model.glb')) && !mixed.some((line) => /不支持|unsupported/i.test(line)),
    label('BOARD 图片加 .glb：图片放入，.glb 给出文案且无图片校验报错'), mixed.join(' / '));
  const onChat = await fire('drop', 200, 300, await transfer(['glb']));
  const onBoard = await fire('drop', 900, 400, await transfer(['glb']));
  rec(onChat && onBoard, label('BOARD 单独的 .glb 在对话侧与画板侧都被接管'));
  rec(await page.evaluate(() => window.__navigations) === 0, label('页面没有发生跳转'));
  await ctx.close();
  await browser.close();
}

for (const engine of ENGINES) {
  try { await run(engine); } catch (error) { rec(false, `${engine}: 脚本异常`, String(error?.message || error).slice(0, 200)); }
}
process.exit(finish(dir, { engines: ENGINES }));
