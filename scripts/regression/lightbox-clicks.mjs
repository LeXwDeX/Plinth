// #1272、#1284 大图窗口与项目缩略图的点击回归（dev-test，fake 上游，零费用；浏览器 Chromium 1440×900）。
//
// 覆盖与期望：
//   A  大图窗口（#1272）：点图片不关闭；双击图片放大、再双击还原；放大后拖动平移且不关闭；点图片外的背景、按 Esc 都关闭。
//   B  缩略图（#1284）：单击只开大图、不改画板；第二下落在大图刚打开之后（间隔约 350ms）时关闭大图并只放入这一张；
//      间隔约 700ms 的第二下不算双击，大图保持打开、画板不变；快双击只放入一张且不开大图；单击后立刻点「放入画板」、
//      单击后立刻切换会话，大图都不再弹出。
//   C  触屏：点按开大图；点图片不关闭；放大后单指拖动平移且不关闭；两次点按间隔约 350ms 时只放入一张。
//
// 用法（地址与 Agent 专用账号由 release-env.py 注入）：
//   python3 scripts/release-env.py smoke dev-test -- node scripts/regression/lightbox-clicks.mjs
// 环境变量：OUT 截图与 results.json 目录（默认系统临时目录）；PLAYWRIGHT_MODULE_PATH。
// 造数：Agent 专用账号下标题带 rg-<时间戳> 的 1 个项目与若干会话，fake 2D 1 张。目标不是 fake 形态时退出码 2。
// 最后一行 `=== lightbox-clicks: PASS=n FAIL=n ===`；有 FAIL 时退出码 1。
import { requireFake, launch, newContext, helpers, reporter, outDir, sleep, tag } from './lib.mjs';

requireFake();
const dir = outDir('lightbox-clicks');
const { rec, finish } = reporter('lightbox-clicks');
const browser = await launch();

const must = ([status, body], label) => { if (status >= 300) throw new Error(`${label}: HTTP ${status}`); return body; };
let count = 0;

/** Opens a new session (an empty board) of the project on its 项目 tab; `h` decides the page. */
async function openProjectTab(h, page, project) {
  const session = must(await h.api('POST', '/api/chat/sessions', { title: `${tag} lightbox ${++count}`, project_id: project }), 'session');
  await h.openSession(session.id);
  await page.locator('#right-panel-tab-project').click();
  await thumbOf(h).waitFor({ timeout: 20000 });
  await thumbOf(h).scrollIntoViewIfNeeded();
  await sleep(800);
  return session.id;
}
const thumbOf = (h) => h.tid('project-asset-list').locator('[data-testid=project-picture-thumb]').first();
const centre = async (locator) => { const b = await locator.boundingBox(); return { x: b.x + b.width / 2, y: b.y + b.height / 2 }; };
const isOpen = async (h) => (await h.tid('lightbox-image').count()) > 0;
const styleOf = (h) => h.tid('lightbox-image').evaluate((e) => e.style.transform);
const scaleOf = async (h) => Number(/scale\(([\d.]+)\)/.exec(await styleOf(h))?.[1]);
const pictures = async (h, session) => {
  const board = must(await h.api('POST', '/api/canvas/projects', { sessionId: session }), 'board');
  const { nodes } = must(await h.api('GET', `/api/canvas/projects/${board.id}`), 'nodes');
  return nodes.filter((node) => node.type === 'image').length;
};
const inserted = async (h, session) => { await h.waitFor(async () => (await pictures(h, session)) > 0, 8, 500); await sleep(1500); return pictures(h, session); };
/** Opens the large view with one click and lets the time of a double click pass. */
const openLarge = async (h) => { await thumbOf(h).click(); await h.tid('lightbox-image').waitFor({ timeout: 5000 }); await sleep(900); };

async function partA(h, page, project) {
  await openProjectTab(h, page, project);
  await openLarge(h);
  const at = await centre(h.tid('lightbox-image'));
  await page.mouse.click(at.x, at.y); await sleep(700);
  rec(await isOpen(h), 'A1 点图片不关闭大图');
  if (!await isOpen(h)) await openLarge(h);
  await page.mouse.dblclick(at.x, at.y); await sleep(500);
  rec(await isOpen(h) && await scaleOf(h) > 1, 'A2 双击图片放大', await isOpen(h) ? await styleOf(h) : '已关闭');
  if (await isOpen(h)) {
    const before = await styleOf(h);
    await page.mouse.move(at.x, at.y); await page.mouse.down(); await page.mouse.move(at.x + 60, at.y + 30, { steps: 5 }); await page.mouse.up(); await sleep(300);
    rec(await isOpen(h) && await styleOf(h) !== before, 'A3 放大后拖动平移、不关闭', await isOpen(h) ? await styleOf(h) : '已关闭');
  } else rec(false, 'A3 放大后拖动平移、不关闭', '没有放大');
  await sleep(600);
  if (await isOpen(h)) { await page.mouse.dblclick(at.x, at.y); await sleep(500); }
  rec(await isOpen(h) && await scaleOf(h) === 1, 'A4 再双击还原', await isOpen(h) ? await styleOf(h) : '已关闭');
  if (!await isOpen(h)) await openLarge(h);
  await h.shot('a-large');
  // A 16:9 picture fills the 1440×900 window; a lower window leaves backdrop beside it.
  await page.setViewportSize({ width: 1440, height: 700 }); await sleep(400);
  const box = await h.tid('lightbox-image').boundingBox();
  await page.mouse.click(box.x / 2, box.y + box.height / 2); await sleep(700);
  rec(box.x > 20 && !await isOpen(h), 'A5 点背景关闭', `背景宽 ${Math.round(box.x)}px`);
  await page.setViewportSize({ width: 1440, height: 900 }); await sleep(400);
  if (!await isOpen(h)) await openLarge(h);
  await page.keyboard.press('Escape'); await sleep(700);
  rec(!await isOpen(h), 'A6 Esc 关闭');
}

async function partB(h, page, project) {
  let session = await openProjectTab(h, page, project);
  const started = Date.now();
  await thumbOf(h).click(); await h.tid('lightbox-image').waitFor({ timeout: 5000 });
  const took = Date.now() - started;
  await sleep(1500);
  rec(await isOpen(h) && await pictures(h, session) === 0, 'B1 单击只开大图、画板不变', `约 ${took}ms 打开`);
  await h.tid('lightbox-close').click(); await sleep(600);

  /** Two presses on the thumbnail's place, `gap` ms between the first release and the second press. */
  const twoClicks = async (gap) => {
    const at = await centre(thumbOf(h));
    await page.mouse.move(at.x, at.y); await sleep(100);
    await page.mouse.down(); await page.mouse.up(); await sleep(gap);
    const large = await isOpen(h);
    // The browser counts a second press within its double-click time; Playwright has to be told.
    const clickCount = gap < 500 ? 2 : 1;
    await page.mouse.down({ clickCount }); await page.mouse.up({ clickCount }); await sleep(700);
    return large;
  };
  const late = await twoClicks(700);
  rec(late && await isOpen(h) && await pictures(h, session) === 0, 'B2 间隔 700ms：不算双击，大图保持打开、画板不变');
  if (await isOpen(h)) { await h.tid('lightbox-close').click(); await sleep(600); }
  const slow = await twoClicks(350);
  const slowCount = await inserted(h, session);
  rec(slow && !await isOpen(h) && slowCount === 1, 'B3 间隔 350ms：关闭大图、只放入这一张', `第二下时大图已打开=${slow} 仍打开=${await isOpen(h)} 图层=${slowCount}`);
  await h.shot('b3-slow-double-click');

  session = await openProjectTab(h, page, project);
  await twoClicks(80);
  const fastCount = await inserted(h, session);
  rec(!await isOpen(h) && fastCount === 1, 'B4 间隔 80ms：只放入这一张、不开大图', `图层=${fastCount}`);

  session = await openProjectTab(h, page, project);
  const button = await centre(h.tid('project-asset-list').locator('[data-testid=project-picture-insert]').first());
  const picture = await centre(thumbOf(h));
  await page.mouse.click(picture.x, picture.y); await page.mouse.click(button.x, button.y); await sleep(1200);
  const buttonOpen = await isOpen(h); const buttonCount = await inserted(h, session);
  rec(!buttonOpen && buttonCount === 1, 'B5 单击后立刻点「放入画板」：放入一张、大图不再弹出', `大图=${buttonOpen} 图层=${buttonCount}`);

  await openProjectTab(h, page, project);
  await h.tid('studio-session-menu').first().click(); await sleep(1200);
  // Both clicks in one page task: the switch lands well inside the wait of the thumbnail's click.
  const switched = await page.evaluate(() => {
    const thumb = document.querySelector('[data-testid=project-asset-list] [data-testid=project-picture-thumb]');
    const other = [...document.querySelectorAll('[data-testid=studio-session-row] button:first-child')].find((b) => !b.hasAttribute('aria-current') && b.querySelector('[data-testid=studio-session-time]'));
    if (!thumb || !other) return false;
    window.__lightboxSeen = 0;
    new MutationObserver(() => { if (document.querySelector('[data-testid=lightbox-image]')) window.__lightboxSeen += 1; }).observe(document.body, { childList: true, subtree: true });
    window.__thumb = thumb;
    thumb.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, detail: 1 }));
    other.click();
    return true;
  });
  await sleep(1500);
  const seen = await page.evaluate(() => ({ seen: window.__lightboxSeen, kept: !!window.__thumb?.isConnected }));
  rec(switched && !seen.seen && !await isOpen(h), 'B6 单击后立刻切换会话：大图不再弹出', JSON.stringify({ switched, ...seen }));
}

async function partC(project, state) {
  const ctx = await browser.newContext({ viewport: { width: 1366, height: 1024 }, locale: 'zh-CN', serviceWorkers: 'block', hasTouch: true, storageState: state });
  const page = await ctx.newPage(); const h = helpers(ctx, page, dir);
  const session = await openProjectTab(h, page, project);
  await thumbOf(h).tap(); await sleep(1200);
  rec(await isOpen(h) && await pictures(h, session) === 0, 'C1 点按只开大图、画板不变');
  const at = await centre(h.tid('lightbox-image'));
  await page.touchscreen.tap(at.x, at.y); await sleep(700);
  rec(await isOpen(h), 'C2 触屏点图片不关闭');
  if (!await isOpen(h)) { await thumbOf(h).tap(); await sleep(1200); }
  const zoom = h.tid('studio-lightbox').locator('header [role=group] button').nth(1);
  await zoom.tap(); await zoom.tap(); await zoom.tap(); await sleep(300);
  const before = await styleOf(h);
  const cdp = await ctx.newCDPSession(page);
  const touch = (type, x, y) => cdp.send('Input.dispatchTouchEvent', { type, touchPoints: type === 'touchEnd' ? [] : [{ x, y }] });
  await touch('touchStart', at.x, at.y);
  for (let i = 1; i <= 6; i++) { await touch('touchMove', at.x + i * 12, at.y + i * 6); await sleep(16); }
  await touch('touchEnd'); await sleep(400);
  rec(await isOpen(h) && await styleOf(h) !== before && await scaleOf(h) > 1, 'C3 放大后单指拖动平移、不关闭', await isOpen(h) ? `${before} -> ${await styleOf(h)}` : '已关闭');
  if (await isOpen(h)) { await h.tid('lightbox-close').tap(); await sleep(700); }
  const spot = await centre(thumbOf(h));
  await page.touchscreen.tap(spot.x, spot.y); await sleep(340); await page.touchscreen.tap(spot.x, spot.y); await sleep(700);
  const layers = await inserted(h, session);
  rec(!await isOpen(h) && layers === 1, 'C4 两次点按间隔约 350ms：只放入一张', `大图=${await isOpen(h)} 图层=${layers}`);
  await ctx.close();
}

try {
  const ctx = await newContext(browser);
  const page = await ctx.newPage(); const h = helpers(ctx, page, dir);
  const project = must(await h.api('POST', '/api/v1/projects', { name: `${tag} lightbox` }), 'project').id;
  const source = must(await h.api('POST', '/api/chat/sessions', { title: `${tag} lightbox source`, project_id: project }), 'session').id;
  await h.sendTurn(source, `画一张 [[fake:tool:refine_image ${JSON.stringify({ prompt: `${tag} cube` })}]]`);
  const task = await h.waitFor(async () => (await h.tasksOf(source)).find((t) => t.state === 'SUCCEEDED'), 90);
  must(await h.api('POST', `/api/v1/projects/${project}/promote`, { source: { task_id: task.id || task.task_id, asset_id: task.assets[0].id }, kind: 'character', name: 'cube' }), 'promote');
  const run = async (label, part) => { try { await part(); } catch (error) { rec(false, `${label} 段中断`, String(error.message).split('\n')[0]); await h.shot(`error-${label}`); } };
  await run('A', () => partA(h, page, project));
  await run('B', () => partB(h, page, project));
  await run('C', async () => partC(project, await ctx.storageState()));
} catch (error) {
  rec(false, '准备数据', String(error.message).split('\n')[0]);
} finally {
  await browser.close();
}
process.exit(finish(dir));
