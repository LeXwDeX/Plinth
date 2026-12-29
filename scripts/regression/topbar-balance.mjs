// #1275、#1280 工作台顶栏与余额入口的浏览器回归（fake 上游，零费用；Chromium）。
//
// 期望：
//   LAYOUT  视口宽 360、768、900、1024、1280、1440、1536、1920，中英文，平时与「最挤」两种状态：顶栏里每个可见控件都在视口内、互不重叠，
//           顶栏不横向溢出；余额入口的中心点命中它自己，点开弹框；弹框完整落在视口内、在入口下方不盖住顶栏（#1460），内容能滚到底，状态表最后一行
//           可见，每一列都不超出弹框。视口高 480，弹框一定要滚动。
//           「最挤」：用 page.route 改写响应，给会话加预算与会话积分（各三个计价单位）、改成严格批准方式，给项目加清单进度，让一个供应商异常，余额用长金额；
//           两种状态都给品牌加版本号。只改浏览器读到的 JSON，不写服务端。
//   FOCUS   在对话输入框打字时鼠标划过入口：弹框打开、移开后自动关闭，焦点始终在输入框，打的字一个不少；
//           鼠标点击打开时 Esc 关闭后焦点回到入口，键盘 Tab 到入口打开时相同；打开后点输入框，焦点留在输入框。
//
// 用法（地址与 Agent 专用账号由 release-env.py 注入，脚本不打印凭据）：
//   python3 scripts/release-env.py smoke dev-test -- node scripts/regression/topbar-balance.mjs
// 环境变量：OUT 截图与 results.json 目录（默认系统临时目录）；PLAYWRIGHT_MODULE_PATH。
// 造数：账号下标题带 rg-<时间戳> 的一个项目与一个会话；不发消息、不建任务。
// 目标不是 fake 形态或给了 --live 时退出码 2。最后一行 `=== topbar-balance: PASS=n FAIL=n ===`；有 FAIL 时退出码 1。
import { requireFake, launch, newContext, helpers, reporter, outDir, sleep, tag, base } from './lib.mjs';

requireFake();
const dir = outDir('topbar-balance');
const { rec, finish } = reporter('topbar-balance');
const WIDTHS = [360, 768, 900, 1024, 1280, 1440, 1536, 1920];
const browser = await launch();
let code = 1;
let failShot = async () => '';

// A session that used every 3D provider: the budget and the session's credits grow with each unit.
const UNITS = [['meshy.credit', 'Meshy credits'], ['tripo.credit', 'Tripo credits'], ['hyper3d.credit', 'Hyper3D credits']];
const budget = {
  id: 'rg-budget', state: 'active', created_at: '2026-01-01T00:00:00Z', decided_at: '2026-01-01T00:00:00Z',
  plan: { summary: tag, steps: [{ capability: 'text-to-3d', purpose: tag }] },
  units: UNITS.map(([unit, unit_label]) => ({ unit, unit_label, limit: '1200', spent: '350', reserved: '0', remaining: '850' })),
};
const priceTotals = UNITS.map(([unit, unit_label]) => ({ unit, unit_label, amount: '350' }));
const list = (projectId) => ({
  id: 'rg-list', project_id: projectId, title: tag, status: 'confirmed', effective_status: 'confirmed', item_count: 12,
  planned_step_count: 12, planned_model3d_step_count: 12, expires_at: '2099-01-01T00:00:00Z', created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  run: { status: 'paused', pause_reason: 'presence', version: '1', item_counts: { todo: 3, working: 2, review: 2, accepted: 3, returned: 1, failed: 1, skipped: 0 } },
});

/** Changes a JSON answer on its way to the browser. */
const rewriter = (page) => (pattern, change) => page.route(pattern, async (route) => {
  if (route.request().method() !== 'GET') return route.continue();
  const response = await route.fetch();
  if (!response.ok()) return route.fulfill({ response });
  const body = await response.json();
  change(body);
  return route.fulfill({ response, json: body });
});

/** Rewrites what the browser reads so that every optional control of the top bar shows, at its widest. */
async function crowd(page, sessionId, projectId) {
  const rewrite = rewriter(page);
  const dress = (node) => {
    if (Array.isArray(node)) node.forEach(dress);
    else if (node && typeof node === 'object') {
      if (node.id === sessionId) Object.assign(node, { budget, approvalMode: 'manual', price_totals: priceTotals });
      Object.values(node).forEach(dress);
    }
  };
  await rewrite(/\/api\/(v1\/)?chat\/sessions(\/[^/?]+)?(\?.*)?$/, dress);
  // Strict has the longest name of the approval modes.
  await rewrite(/\/api\/v1\/chat\/sessions\/[^/]+\/approval$/, (body) => { Object.assign(body, { approvalMode: 'manual', price_totals: priceTotals }); });
  await rewrite(/\/api\/v1\/provider-status$/, (body) => { body.providers[0].state = 'abnormal'; });
  // A long amount, answered here: the environment's accounts may fail, or answer only after the bar has been measured.
  await page.route(/\/api\/meshy\/balance(\?.*)?$/, (route) => route.fulfill({ json: {
    accounts: [{ provider: 'meshy', price_mode: 'native', native_balance: { unit: 'meshy.credit', unit_label: 'Meshy credits', amount: '1234567' } }],
  } }));
  await page.route(`**/api/v1/projects/${projectId}/asset-lists`, (route) => route.fulfill({ json: { data: [list(projectId)] } }));
}

const measure = (page) => page.evaluate(() => {
  const header = document.querySelector('[data-testid="studio-topbar"]');
  const boxes = [...header.querySelectorAll('a, button, [data-testid="studio-session-credits"], [data-testid="studio-session-name"]')]
    .map((node) => ({ name: node.dataset.testid || node.getAttribute('aria-label') || node.textContent, box: node.getBoundingClientRect() }))
    .filter(({ box }) => box.width > 0 && box.height > 0)
    .map(({ name, box }) => ({ name: name.slice(0, 32), left: box.left, right: box.right }))
    .sort((a, b) => a.left - b.left);
  const outside = boxes.filter((item) => item.left < 0 || item.right > innerWidth + 0.5).map((item) => item.name);
  const overlaps = boxes.slice(1).filter((item, i) => item.left < boxes[i].right - 0.5).map((item) => item.name);
  // A label wider than its own button paints over the next control even when the buttons themselves do not touch.
  const spills = [...header.querySelectorAll('button')].filter((node) => node.getClientRects().length && node.scrollWidth > node.clientWidth + 1).map((node) => node.dataset.testid || node.textContent);
  return { outside, overlaps, spills, overflow: header.scrollWidth - header.clientWidth, names: boxes.map((item) => item.name) };
});
const problems = (m) => [m.outside.length && `outside: ${m.outside}`, m.overlaps.length && `overlap: ${m.overlaps}`, m.spills.length && `spill: ${m.spills}`, m.overflow > 0 && `overflow ${m.overflow}px`].filter(Boolean).join('; ');

try {
  for (const locale of ['zh-CN', 'en-US']) {
    const ctx = await newContext(browser, 1280, 480);
    const page = await ctx.newPage();
    const h = helpers(ctx, page, dir);
    failShot = () => h.shot('failure').catch(() => '');
    const english = locale === 'en-US';
    const [, project] = await h.api('POST', '/api/v1/projects', { name: `${tag} 赛博朋克角色项目` });
    const projectId = project.id || project.project?.id;
    const [, session] = await h.api('POST', '/api/chat/sessions', { title: `${tag} 赛博朋克风格机械猫角色三视图与贴图方案讨论`, project_id: projectId });
    const trigger = page.locator('[data-testid="studio-topbar"] button[aria-haspopup="dialog"]', { has: page.locator('svg.lucide-coins') }).first();
    const popup = page.locator('[role="dialog"]', { has: page.locator('[data-testid="provider-status"]') });
    if (english) {
      await h.openSession(session.id);
      await h.tid('app-user-menu').click();
      await h.tid('locale-option-en').click();
      await page.waitForFunction(() => document.documentElement.lang.startsWith('en'), null, { timeout: 15000 });
    }
    // A deployed build shows its release next to the brand; a local build has none.
    await rewriter(page)(/\/api\/v1\/schema(\?.*)?$/, (body) => { (body.schema || body).content.service.release = 'v1.10.99'; });
    for (const crowded of [false, true]) {
      if (crowded) await crowd(page, session.id, projectId);
      await h.openSession(session.id);
      if (crowded) {
        const long = await trigger.filter({ hasText: '1,234,567' }).waitFor({ state: 'attached', timeout: 5000 }).then(() => true, () => false);
        rec(long, `${english ? 'en' : 'zh'} crowded: the balance entry has the long amount`);
      }
      for (const width of WIDTHS) {
        const label = `${english ? 'en' : 'zh'} ${crowded ? 'crowded' : 'plain'} ${width}`;
        await page.mouse.move(5, 300);
        await page.setViewportSize({ width, height: 480 });
        await sleep(300);
        const bar = await measure(page);
        if (crowded) rec(['studio-budget-badge', 'asset-list-progress-chip'].every((name) => bar.names.includes(name)), `${label}: the optional controls are shown`);
        rec(!problems(bar), `${label}: the top bar's controls fit and do not overlap`, problems(bar));
        await h.shot(`${label.replaceAll(' ', '-')}-bar`);
        await h.tid('studio-approval-menu').click();
        const credits = h.tid('studio-session-credits-folded');
        const read = await credits.waitFor({ timeout: 5000 }).then(() => credits.innerText(), () => '');
        rec(crowded ? UNITS.every(([, name]) => read.includes(name)) : read, `${label}: the approval popup shows the session's credits in full`, read);
        await page.keyboard.press('Escape');
        await credits.waitFor({ state: 'detached', timeout: 5000 }).catch(() => {});
        const box = await trigger.boundingBox();
        const hit = box && await trigger.evaluate((node) => {
          const r = node.getBoundingClientRect();
          const top = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
          return r.left >= 0 && r.right <= innerWidth && node.contains(top);
        });
        if (!rec(hit, `${label}: the balance entry is on screen and clickable`)) continue;
        await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
        const table = popup.locator('table');
        if (!rec(await table.waitFor({ timeout: 8000 }).then(() => true, () => false), `${label}: a click opens the provider status table`)) continue;
        await sleep(200);
        await h.shot(`${label.replaceAll(' ', '-')}-popup`);
        const shown = await popup.evaluate((node, entryBottom) => {
          const r = node.getBoundingClientRect();
          node.scrollTop = node.scrollHeight;
          const rows = [...node.querySelectorAll('tbody tr')];
          const last = rows.at(-1).getBoundingClientRect();
          const cells = [...node.querySelectorAll('th, td')].map((cell) => cell.getBoundingClientRect());
          return {
            inside: r.left >= 0 && r.top >= 0 && r.right <= innerWidth && r.bottom <= innerHeight,
            below: r.top >= entryBottom,
            last: last.top >= r.top - 0.5 && last.bottom <= r.bottom + 0.5,
            columns: cells.every((cell) => cell.left >= r.left - 0.5 && cell.right <= r.right + 0.5),
            scrolled: node.scrollTop > 0,
          };
        }, box.y + box.height);
        rec(shown.inside && shown.below && shown.last && shown.columns, `${label}: the popup is on screen, below the entry, and scrolls to the last provider`, JSON.stringify(shown));
        await page.keyboard.press('Escape');
        await popup.waitFor({ state: 'detached', timeout: 5000 }).catch(() => {});
      }
    }
    // Both languages: a poll still in a rewriting handler when the context closes would end the script without a result.
    await page.unrouteAll({ behavior: 'ignoreErrors' });
    if (!english) {
      await page.setViewportSize({ width: 1280, height: 800 });
      await h.openSession(session.id);
      const composer = page.locator('textarea').first();
      const focused = (locator) => locator.evaluate((node) => node === document.activeElement);
      const box = await trigger.boundingBox();
      // A pause first, like a person: a hover within a few milliseconds of the last key press can be lost by the browser or React.
      const over = async () => { await sleep(400); await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2); };
      const away = () => page.mouse.move(5, 400);
      const closed = () => popup.waitFor({ state: 'detached', timeout: 5000 }).then(() => true, () => false);

      await away();
      await composer.click();
      await page.keyboard.type('ab');
      await over();
      await popup.waitFor({ timeout: 5000 });
      await sleep(200);
      rec(await focused(composer), 'focus: the hover that opens the popup leaves the focus in the composer');
      await page.keyboard.type('cd');
      await away();
      rec(await closed(), 'focus: the popup closes after the pointer has left');
      await sleep(200);
      rec(await focused(composer), 'focus: closing by itself leaves the focus in the composer');
      await page.keyboard.type('ef');
      const typed = await composer.inputValue();
      rec(typed === 'abcdef', 'focus: no typed character is lost', typed);

      await over();
      await popup.waitFor({ timeout: 5000 });
      await page.mouse.down(); await page.mouse.up();
      await sleep(200);
      rec(await popup.isVisible(), 'focus: a click keeps the popup open');
      await page.keyboard.press('Escape');
      await closed();
      await sleep(200);
      rec(await focused(trigger), 'focus: Escape after a click returns the focus to the entry');

      await away();
      await over();
      await popup.waitFor({ timeout: 5000 });
      await page.mouse.down(); await page.mouse.up();
      await composer.click();
      await closed();
      await sleep(200);
      rec(await focused(composer), 'focus: pressing the composer while the popup is open keeps the focus there');

      await away();
      await h.tid('workspace-task-center').focus();
      await page.keyboard.press('Tab');
      rec(await popup.waitFor({ timeout: 5000 }).then(() => true, () => false), 'focus: reaching the entry by keyboard opens the popup');
      await sleep(200);
      await page.keyboard.press('Escape');
      await closed();
      await sleep(200);
      rec(await focused(trigger), 'focus: Escape after the keyboard returns the focus to the entry');
    }
    await ctx.close();
  }
} catch (error) {
  rec(false, 'the script finishes', String(error?.stack || error).split('\n').slice(0, 4).join(' | '));
  const shot = await failShot();
  if (shot) console.log(`INFO: screenshot ${shot}`);
} finally {
  await browser.close();
  code = finish(dir, { base: new URL(base).hostname });
}
process.exit(code);
