// v1.9.7 四个界面修复的浏览器验收（dev-test，fake 上游，零费用；Chromium 1440×900）。每个场景一个新会话。
//
// 期望：
//   A  #721 多视角入口不打断：0 张、1 张附图时没有「用作多视角」入口；附 2 张后输入区上方没有询问面板
//      （studio-multiview-upload），附件卡片行（composer-chip-cards）里有入口按钮 composer-multiview-entry
//      （原生按钮、能聚焦、带 aria-label）；点它打开面板，点「收起」关闭；不点时发普通消息，messages 请求体里
//      没有 Schema `chat.api.fields.multiview` 字段、也没有任何 multiview 字样。
//   B  #719 批准卡：严格方式（manual）下 Agent 的图生图（refine_image，参考图是输入框上传的图）出卡，Offering 不按积分
//      计费时「预计消耗」等于 Schema 文案 ui.studio.approval.card.credits_unmetered、没有余额行、类型 data-domain=image；
//      Agent 的抠图（remove_background）出卡，data-domain=image（不是 model）。两张卡都点「不批准」，不建任务。
//   C  #722 面板估算：设置里「生成模型」选 Tripo H3 v3.1（锁定会话 3D 模型），「生成参数」3D 一栏为文生 3D 时
//      「默认估算」等于 Offering 默认报价并列出纹理组件；
//      关掉「生成纹理」、等 PUT /api/v1/agent/params 应答后估算变为 GET 同一接口 native_quote 的总额（v1.9.6 实测 60）、
//      不再列出 texture* 组件；再打开纹理，估算回到默认。
//   D  #720 血缘：先出一张 2D，再用 @img1 图生图一次：lineage 接口没有 upload 节点、第二张的来源边直接指向第一张的任务；
//      版本条没有上传格（data-key 以 u: 开头）；「全部产出」张数等于成功任务数；第二次生成过程中页面不出现「来源未知」。
//      第三次连续图生图在 fake 上可能显示「来源未知」（fake 同尺寸同字节，已记在 #720），只打 INFO、不断言。
//
// 用法（地址与 Agent 专用账号由 release-env.py 注入，脚本不打印凭据）：
//   python3 scripts/release-env.py smoke dev-test -- node scripts/regression/ui-fixes-1-9-7.mjs
//   node scripts/regression/ui-fixes-1-9-7.mjs --help
// 环境变量：UI_PARTS=a,b,c,d 只跑其中几段；OUT 截图与 results.json 目录（默认系统临时目录）；PLAYWRIGHT_MODULE_PATH。
// 造数：Agent 专用账号下标题带 rg-<时间戳> 的 4 个会话，fake 2D 3 张、两张批准卡都拒绝，不建 3D 任务。
// 目标不是 fake 形态或给了 --live 时退出码 2。失败时截图写进输出目录并打印路径（截图里可能有账号名，不要提交）。
// 最后一行 `=== ui-fixes-1-9-7: PASS=n FAIL=n ===`；有 FAIL 时退出码 1。
import fs from 'node:fs';
import path from 'node:path';
import { requireFake, launch, newContext, helpers, reporter, outDir, sleep, tag } from './lib.mjs';
import { makePng } from '../acceptance/browser_matrix/fixtures.mjs';

if (process.argv.includes('--help') || process.argv.includes('-h')) {
  console.log('usage: python3 scripts/release-env.py smoke dev-test -- node scripts/regression/ui-fixes-1-9-7.mjs\n'
    + 'scenes: a (#721 multiview entry), b (#719 approval card), c (#722 params estimate), d (#720 lineage); UI_PARTS=a,b,c,d\n'
    + 'fake-only and free: refuses (exit 2) unless ART_AI_UPSTREAM_SHAPE=fake; --live is not accepted');
  process.exit(0);
}
requireFake();
const PARTS = (process.env.UI_PARTS || 'a,b,c,d').split(',').map((p) => p.trim().toLowerCase());
const dir = outDir('ui-fixes-1-9-7');
const { rec, finish } = reporter('ui-fixes-1-9-7');
const browser = await launch();
const ctx = await newContext(browser);
const page = await ctx.newPage();
const h = helpers(ctx, page, dir);

const [, schemaBody] = await h.api('GET', '/api/v1/schema');
const schema = schemaBody.schema || schemaBody;
const msg = (key) => schema?.content?.messages?.[key] ?? '';
const fields = schema?.chat?.api?.fields || {};
const [, offeringBody] = await h.api('GET', '/api/v1/offerings');
const offerings = offeringBody.offerings || [];
const offering = (id) => offerings.find((o) => o.id === id);

const pngA = path.join(dir, 'ui-a.png'); fs.writeFileSync(pngA, makePng(96, 96));
const pngB = path.join(dir, 'ui-b.png'); fs.writeFileSync(pngB, makePng(96, 96, [40, 180, 60], [240, 220, 40]));

let shotN = 0;
const check = async (ok, label, detail = '') => {
  if (!rec(ok, label, detail)) console.log(`  screenshot: ${await h.shot(`fail-${String(++shotN).padStart(2, '0')}-${label.split(' ')[0]}`)}`);
  return !!ok;
};
const info = (line) => console.log(`INFO ${line}`);
const composer = () => h.tid('studio-composer').first();
const chips = () => composer().locator('[data-testid=composer-attachment-chip]');
const fileInput = () => composer().locator('input[type=file]').first();
const newSession = async (label, mode = 'auto') => {
  const [, s] = await h.api('POST', '/api/chat/sessions', { title: `${tag} ${label}` });
  await h.api('PUT', `/api/v1/chat/sessions/${s.id}/approval`, { [fields.approval_mode || 'approvalMode']: mode });
  return s.id;
};
const attach = async (files, expected) => {
  await fileInput().setInputFiles(files);
  return h.waitFor(async () => (await chips().count()) === expected, 30, 300);
};
/** Send from the box and wait for the Agent's final reply (approval cards are left to the caller). */
const sendFromBox = async (sid, text, seconds = 120) => {
  const before = await h.finalReplies(sid);
  await composer().locator('textarea').first().fill(text);
  await h.waitFor(async () => h.tid('composer-send').first().isEnabled(), 30, 300);
  await h.tid('composer-send').first().click();
  return h.waitFor(async () => (await h.finalReplies(sid)) > before, seconds, 1000);
};
const pending = async (sid) => ((await h.api('GET', `/api/v1/chat/sessions/${sid}/pending-approvals`))[1].items || []).filter((i) => i.status === 'pending');

async function sceneA() {
  const sid = await newSession('721-multiview');
  const bodies = [];
  page.on('request', (request) => {
    if (request.method() === 'POST' && request.url().includes(`/sessions/${sid}/messages`)) bodies.push(request.postData() || '');
  });
  await h.openSession(sid);
  const entry = () => h.tid('composer-multiview-entry');
  const panel = () => h.tid('studio-multiview-upload');
  await check(await entry().count() === 0, 'A1 0 张附图时没有「用作多视角」入口');
  await check(await attach([pngA], 1), 'A2 输入框文件选择上传 1 张', `chips=${await chips().count()}`);
  await sleep(800);
  await check(await entry().count() === 0, 'A3 1 张附图时没有入口', `entry=${await entry().count()}`);
  await check(await attach([pngB], 2), 'A4 再上传 1 张、共 2 张附件卡片', `chips=${await chips().count()}`);
  await sleep(1200);
  await check(await panel().count() === 0, 'A5 附 2 张后输入区上方没有询问面板', `panel=${await panel().count()}`);
  const facts = await entry().first().evaluate((el) => {
    el.focus();
    return { tag: el.tagName, label: el.getAttribute('aria-label') || '', expanded: el.getAttribute('aria-expanded'),
      inCards: Boolean(el.closest('[data-testid="composer-chip-cards"]')), focused: document.activeElement === el,
      text: el.textContent || '' };
  }).catch((error) => ({ error: error.message.slice(0, 120) }));
  const hint = msg('ui.studio.multiview_upload.entry_hint').split('{model}')[0];
  await check(facts.tag === 'BUTTON' && facts.inCards && facts.focused && facts.label && (!hint || facts.label.startsWith(hint))
    && facts.text.includes(msg('ui.studio.multiview_upload.entry')) && facts.expanded === 'false',
  'A6 附件卡片行里有入口按钮（原生按钮、可聚焦、aria-label 来自 Schema）', JSON.stringify(facts));
  await entry().first().click();
  const opened = await h.waitFor(async () => (await panel().count()) > 0, 10, 300);
  await check(opened && (await entry().first().getAttribute('aria-expanded')) === 'true', 'A7 点入口后多视角面板打开', `panel=${await panel().count()}`);
  const dismiss = panel().locator('[data-testid=studio-multiview-upload-dismiss]');
  await check((await dismiss.innerText().catch(() => '')).trim() === msg('ui.studio.multiview_upload.dismiss'), 'A8 面板「收起」按钮文案来自 Schema', await dismiss.innerText().catch(() => ''));
  await dismiss.click().catch(() => {});
  const closed = await h.waitFor(async () => (await panel().count()) === 0, 10, 300);
  await check(closed && (await entry().first().getAttribute('aria-expanded')) === 'false', 'A9 点「收起」后面板关闭', `panel=${await panel().count()}`);
  const replied = await sendFromBox(sid, `${tag} 这两张是参考图，先聊聊配色`, 120);
  await check(Boolean(replied), 'A10 附 2 张发普通消息，回合正常结束（无打断）');
  const field = fields.multiview || 'multiview';
  const sent = bodies.map((b) => { try { return JSON.parse(b); } catch { return {}; } });
  const withImages = sent.filter((b) => JSON.stringify(b).includes('/api/'));
  await check(sent.length >= 1 && sent.every((b) => !(field in b)) && bodies.every((b) => !/multiview/i.test(b)),
    'A11 messages 请求体不带多视角声明', `posts=${sent.length} with-images=${withImages.length} keys=${JSON.stringify(Object.keys(sent[0] || {}))}`);
  await check(await panel().count() === 0 && await entry().count() === 0, 'A12 发送后附件清空、没有面板也没有入口');
}

async function sceneB() {
  const sid = await newSession('719-approval', 'manual');
  const image2d = 'openai/gpt-image-2/image-to-image';
  const [pin] = await h.api('PUT', `/api/v1/chat/sessions/${sid}/model2d`, { explicit_model_2d: image2d });
  info(`B 2D 模型锁定 ${image2d}: HTTP ${pin}`);
  await h.openSession(sid);
  await check(await attach([pngA], 1), 'B1 输入框上传参考图');
  const unmetered = msg('ui.studio.approval.card.credits_unmetered');
  const openCards = () => page.locator('[data-testid=studio-approval-card]').filter({ has: page.locator('[data-testid=studio-approval-deny]') });
  const cardCheck = async (step, directive, expectDomain) => {
    const before = new Set((await pending(sid)).map((i) => i.request_id));
    await sendFromBox(sid, `${tag} ${step} ${directive}`, 90);
    const fresh = await h.waitFor(async () => (await pending(sid)).filter((i) => !before.has(i.request_id)), 30, 500);
    const item = (fresh || []).slice(-1)[0] || {};
    const appeared = Boolean(fresh?.length) && await h.waitFor(async () => (await openCards().count()) > 0, 15, 300);
    // pending-approvals carries provider, model and capability, not the Offering ID.
    const oid = offerings.find((o) => o.provider_id === item.provider_id && o.capability === item.capability
      && [o.model_id, o.model_name].includes(item.model))?.id || '';
    info(`B ${step} new-pending=${fresh?.length || 0} capability=${item.capability || '?'} offering=${oid || `? (${item.provider_id}/${item.model})`} credits_metered=${offering(oid)?.credits_metered === true}`);
    if (!(await check(appeared, `B ${step} 出批准卡`, `open-cards=${await openCards().count()} new-pending=${fresh?.length || 0}`))) return null;
    const card = openCards().last();
    const credits = (await card.locator('[data-testid=studio-approval-credits]').first().innerText().catch(() => '')).trim();
    const balance = await card.locator('[data-testid=studio-approval-balance]').count();
    const domain = await card.locator('[data-testid=studio-approval-kind]').first().getAttribute('data-domain').catch(() => null);
    await check(domain === expectDomain, `B ${step} 批准卡类型 data-domain=${expectDomain}`, `data-domain=${domain}`);
    if (!oid) {
      await check(false, `B ${step} 在 /api/v1/offerings 里找到批准卡的 Offering`, `${item.provider_id}/${item.model}/${item.capability}`);
    } else if (offering(oid).credits_metered === true) {
      info(`B ${step} Offering ${oid} 计积分：预计消耗「${credits}」、余额行 ${balance}，不断言不计费文案`);
    } else {
      await check(credits === unmetered, `B ${step} 预计消耗等于 Schema「${unmetered}」`, `「${credits}」`);
      await check(balance === 0, `B ${step} 不显示余额行`, `balance=${balance}`);
    }
    await card.locator('[data-testid=studio-approval-deny]').click().catch(() => {});
    await h.waitFor(async () => (await pending(sid)).length === 0 && (await openCards().count()) === 0, 20, 500);
    return item;
  };
  await cardCheck('图生图', '按这张图改成蓝色 [[fake:tool:refine_image {"prompt":"the same picture in blue","reference_handles":["@img1"]}]]', 'image');
  await cardCheck('抠图', '把这张图去背景 [[fake:tool:remove_background {"reference_handles":["@img1"]}]]', 'image');
  await check((await h.tasksOf(sid)).length === 0, 'B5 两张卡都不批准，没有建任务', `tasks=${(await h.tasksOf(sid)).length}`);
}

async function sceneC() {
  const oid = 'tripo/tripo-v3.1-full/text-to-3d';
  const wire = offering(oid);
  if (!(await check(wire?.available, 'C0 Tripo v3.1 full 文生 3D 可用', String(wire?.available)))) return;
  const sid = await newSession('722-estimate');
  const paramsPath = `/api/v1/agent/params?scope=${sid}&offering_id=${encodeURIComponent(oid)}`;
  const apiQuote = async () => (await h.api('GET', paramsPath))[1].native_quote || null;
  const defaults = wire.default_native_quote || {};
  const textureLabels = (defaults.components || []).filter((c) => /texture/.test(c.id)).map((c) => c.label).filter(Boolean);
  await h.openSession(sid);
  await h.tid('composer-settings-open').first().click();
  // The parameters tab follows the model picked on the 生成模型 tab, as a person would pick it.
  await h.tid('composer-settings-tab-models').first().click();
  const rows = page.locator('[data-testid=workspace-model-picker-model] [role=menuitemradio]');
  await h.waitFor(async () => (await rows.count()) > 0, 20, 500);
  const index = await rows.evaluateAll((els, name) => els.findIndex((e) => e.innerText.split('\n').map((t) => t.trim()).includes(name)), wire.model_name);
  const picked = index >= 0 && await Promise.all([
    page.waitForResponse((r) => /\/model3d$/.test(new URL(r.url()).pathname) && r.request().method() === 'PUT', { timeout: 15000 }).then((r) => r.status()).catch(() => 0),
    rows.nth(index).click(),
  ]).then(([status]) => status);
  await check(picked === 200, `C1 「生成模型」里选 ${wire.model_name}（锁定会话 3D 模型）`, `row=${index} PUT=${picked}`);
  await h.tid('composer-settings-tab-params').first().click();
  const section = page.locator('[data-testid=params-domain][data-offering^="tripo/tripo-v3.1-full/"]').first();
  await h.waitFor(async () => (await section.count()) > 0, 20, 500);
  if ((await section.getAttribute('data-offering').catch(() => null)) !== oid) {
    const label = schema.capabilities?.find((c) => c.id === 'text-to-3d')?.label_cn || '';
    await section.getByRole('combobox', { name: msg('ui.studio.params.capability') }).click().catch(() => {});
    await page.getByRole('option', { name: label, exact: true }).first().click().catch(() => {});
    await h.waitFor(async () => (await section.getAttribute('data-offering').catch(() => null)) === oid, 10, 300);
  }
  if (!(await check((await section.getAttribute('data-offering').catch(() => null)) === oid, 'C2 「生成参数」3D 一栏是 Tripo 文生 3D',
    JSON.stringify(await page.locator('[data-testid=params-domain]').evaluateAll((els) => els.map((e) => e.dataset.offering)))))) return;
  const [before, after] = msg('ui.pricing.default_estimate').split('{amount}');
  const estimate = async () => {
    const text = await section.locator('[data-testid=params-cost]').first().innerText().catch(() => '');
    const line = text.split('\n').find((l) => l.startsWith(before)) || '';
    const value = line.slice(before.length, after ? line.length - after.length : undefined).match(/\d+(?:\.\d+)?/);
    return { value: value ? value[0] : null, text };
  };
  const waitEstimate = async (want) => h.waitFor(async () => { const e = await estimate(); return e.value === want ? e : null; }, 15, 300);
  const first = await estimate();
  await check(first.value === String(defaults.total_amount), 'C3 打开时「默认估算」等于 Offering 默认报价', `${first.value} vs ${defaults.total_amount}`);
  await check(textureLabels.some((l) => first.text.includes(l)), 'C3b 打开时列出纹理组件（C7 的对照）', `texture components=${JSON.stringify(textureLabels)}`);
  const param = (wire.parameters || []).find((p) => p.name === 'texture');
  let toggle = section.getByLabel(param?.label || '生成纹理', { exact: true });
  if (!(await toggle.count())) {
    await section.getByRole('button', { name: msg('ui.studio.params.more') }).click().catch(() => {});
    toggle = section.getByLabel(param?.label || '生成纹理', { exact: true });
  }
  if (!(await check(await toggle.count() > 0, 'C4 找到「生成纹理」开关', `label=${param?.label}`))) return;
  const flip = async (checked) => {
    const saved = page.waitForResponse((r) => r.url().includes('/api/v1/agent/params') && r.request().method() === 'PUT', { timeout: 15000 });
    await toggle.first().setChecked(checked);
    return (await saved).status();
  };
  const off = await flip(false);
  const offQuote = await apiQuote();
  const offWant = offQuote?.total_amount != null ? String(offQuote.total_amount) : null;
  const offShown = (await waitEstimate(offWant)) || await estimate();
  await check(off === 200 && offWant !== null && offShown.value === offWant, 'C5 关纹理后估算等于 agent/params 的 native_quote 总额',
    `PUT ${off} shown=${offShown.value} api=${offWant}`);
  await check(offShown.value === '60', 'C6 关纹理后估算为 60', `shown=${offShown.value}`);
  await check(textureLabels.length > 0 && textureLabels.every((l) => !offShown.text.includes(l)), 'C7 关纹理后不再列出纹理组件',
    `texture components=${JSON.stringify(textureLabels)}`);
  const on = await flip(true);
  const onQuote = await apiQuote();
  const onShown = (await waitEstimate(String(defaults.total_amount))) || await estimate();
  await check(on === 200 && onShown.value === String(defaults.total_amount) && String(onQuote?.total_amount ?? defaults.total_amount) === onShown.value,
    'C8 再打开纹理，估算回到默认', `PUT ${on} shown=${onShown.value} api=${onQuote?.total_amount} default=${defaults.total_amount}`);
  await page.keyboard.press('Escape').catch(() => {});
}

async function sceneD() {
  const sid = await newSession('720-lineage');
  await h.openSession(sid);
  const unknownTexts = [msg('ui.studio.strip.link.unknown'), msg('ui.studio.stage.source_unknown'), msg('ui.result.detail.unknown_source')].filter(Boolean);
  const succeeded = async () => (await h.tasksOf(sid)).filter((t) => t.state === 'SUCCEEDED');
  const firstOk = await sendFromBox(sid, `${tag} 画一个方块 [[fake:tool:refine_image {"prompt":"a plain cube on white"}]]`, 120);
  await h.waitFor(async () => (await succeeded()).length >= 1, 60, 1000);
  await check(firstOk && (await succeeded()).length === 1, 'D1 第一张 2D 生成成功', `succeeded=${(await succeeded()).length}`);
  const sampleWhile = async (text, expected) => {
    await page.evaluate((needles) => {
      window.__unknown = []; window.__samples = 0;
      window.__timer = setInterval(() => {
        window.__samples += 1;
        const body = document.body.innerText;
        const attrs = [...document.querySelectorAll('[aria-label],[title]')].map((el) => `${el.getAttribute('aria-label') || ''} ${el.getAttribute('title') || ''}`).join('\n');
        const hit = needles.find((n) => body.includes(n) || attrs.includes(n));
        if (hit) window.__unknown.push(hit);
      }, 150);
    }, unknownTexts);
    const ok = await sendFromBox(sid, text, 120);
    await h.waitFor(async () => (await succeeded()).length >= expected, 60, 1000);
    await sleep(4000);
    return { ok, ...(await page.evaluate(() => { clearInterval(window.__timer); return { samples: window.__samples, unknown: window.__unknown.length, hit: window.__unknown[0] || '' }; })) };
  };
  const second = await sampleWhile(`${tag} 用 @img1 改成蓝色 [[fake:tool:refine_image {"prompt":"the same cube in blue","reference_handles":["@img1"]}]]`, 2);
  await check(second.ok && (await succeeded()).length === 2, 'D2 第二张图生图成功', `succeeded=${(await succeeded()).length}`);
  await check(second.samples > 0 && second.unknown === 0, 'D3 第二次生成过程中不出现「来源未知」', `samples=${second.samples} hits=${second.unknown} ${second.hit}`);
  const tasks = (await succeeded()).sort((a, b) => String(a.created_at || '').localeCompare(String(b.created_at || '')));
  const [, graph] = await h.api('GET', `/api/v1/chat/sessions/${sid}/lineage`);
  const nodes = graph.nodes || []; const edges = graph.edges || [];
  const nodeOf = (taskId) => nodes.find((n) => n.task_id === taskId);
  const uploads = nodes.filter((n) => n.kind === 'upload');
  await check(uploads.length === 0, 'D4 lineage 没有 upload 节点', `kinds=${JSON.stringify(nodes.map((n) => n.kind))}`);
  const [n1, n2] = [nodeOf(tasks[0]?.id), nodeOf(tasks[1]?.id)];
  const into2 = edges.filter((e) => n2 && e.to === n2.id);
  await check(n1 && n2 && into2.some((e) => e.from === n1.id && e.evidence !== 'unknown'), 'D5 第二张的来源边直接指向第一张的任务',
    `edges=${JSON.stringify(into2.map((e) => ({ from: e.from === n1?.id ? 'task1' : e.from, kind: e.kind, evidence: e.evidence })))}`);
  await h.openSession(sid);
  await h.waitFor(async () => (await h.tid('version-tile').count()) >= 2, 20, 500);
  const keys = await h.tid('version-tile').evaluateAll((els) => els.map((e) => e.dataset.key || ''));
  await check(keys.length >= 2 && keys.every((k) => !k.startsWith('u:')), 'D6 版本条没有「上传」格', JSON.stringify(keys));
  await h.tid('all-outputs-button').first().click().catch(() => {});
  await h.waitFor(async () => (await h.tid('all-outputs-tile').count()) > 0, 15, 500);
  const tiles = await h.tid('all-outputs-tile').count();
  await check(tiles === tasks.length, 'D7 「全部产出」没有重复的上传图（张数等于成功任务数）', `tiles=${tiles} tasks=${tasks.length}`);
  await page.keyboard.press('Escape').catch(() => {});
  await sleep(800);
  const third = await sampleWhile(`${tag} 用 @img2 再改成红色 [[fake:tool:refine_image {"prompt":"the same cube in red","reference_handles":["@img2"]}]]`, 3);
  const [, graph3] = await h.api('GET', `/api/v1/chat/sessions/${sid}/lineage`);
  info(`D 第三次图生图（fake 同字节，已知可能「来源未知」，不断言）：ok=${Boolean(third.ok)} samples=${third.samples} 来源未知命中=${third.unknown} upload 节点=${(graph3.nodes || []).filter((n) => n.kind === 'upload').length}`);
}

for (const [key, run] of [['a', sceneA], ['b', sceneB], ['c', sceneC], ['d', sceneD]]) {
  if (!PARTS.includes(key)) continue;
  try { await run(); } catch (error) { await check(false, `${key.toUpperCase()} 段脚本错误`, error.message.split('\n')[0].slice(0, 200)); }
}
await browser.close();
console.log(`output: ${dir}`);
process.exit(finish(dir));
