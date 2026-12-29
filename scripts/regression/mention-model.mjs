// #1461、#1462 输入框 @ 选中 3D 模型的浏览器回归（fake 上游，零费用；Chromium）。
//
// 期望：
//   LIST   打 @ 后列表有「3D 模型」一段，含会话里的模型和没有对话句柄的版本（面板里做的）。
//   KEY    键盘挑中没有句柄的版本，发出的消息带它的 mentions 声明；换贴图任务的来源正是它，用户消息里写成 @modelN。
//   MOUSE  鼠标点中较旧的 @model1，换贴图任务的来源正是它，不是最新的模型。
//   IMAGE  舞台选中模型时正文写 @img1，发出的 selection 仍带这个模型；换贴图任务的来源正是它。
//
// 用法（地址与 Agent 专用账号由 release-env.py 注入）：
//   python3 scripts/release-env.py smoke dev-test -- node scripts/regression/mention-model.mjs
// 环境变量：OUT 截图与 results.json 目录（默认系统临时目录）；PLAYWRIGHT_MODULE_PATH。
// 造数：标题带 rg-<时间戳> 的一个会话，1 张 fake 图、3 个 fake 3D 任务和 3 个 fake 换贴图任务。
// 标记写在用户消息里，会被当成用户点名，所以标记里的 @ 写成 JSON 转义 \u0040。
// 目标不是 fake 形态或给了 --live 时退出码 2。有 FAIL 时退出码 1。
import { requireFake, launch, newContext, helpers, reporter, outDir, sleep, tag } from './lib.mjs';

requireFake();
const dir = outDir('mention-model');
const { rec, finish } = reporter('mention-model');
const browser = await launch();
const marker = (name, args) => `[[fake:tool:${name} ${JSON.stringify(args).replaceAll('@', '\\u0040')}]]`;
const retexture = (source) => marker('retexture_model', { offering_id: 'meshy/processing/retexture', source_task_id: source, prompt: 'warm wood' });
let code = 1;
try {
  const ctx = await newContext(browser);
  const page = await ctx.newPage();
  const { api, tid, messagesOf, finalReplies, tasksOf, waitFor, sendTurn, openSession, shot, directTask } = helpers(ctx, page, dir);
  const [, session] = await api('POST', '/api/chat/sessions', { title: tag });
  const sid = session.id;
  await api('PUT', `/api/v1/chat/sessions/${sid}/approval`, { approvalMode: 'auto' });
  await sendTurn(sid, `画一个木盒 ${marker('refine_image', { prompt: 'a plain wooden box on white' })}`);
  for (const n of [1, 2]) await sendTurn(sid, `新做一个 3D 模型 ${marker('create_model_3d', { prompt: `a box ${n}` })}`);
  await directTask(sid, 'meshy/meshy-7.5/text-to-3d', 'text-to-3d', { prompt: 'a plain cube', authorize_extra_credits: true });
  const made = await waitFor(async () => {
    const found = (await tasksOf(sid)).filter((t) => t.capability === 'text-to-3d');
    return found.length === 3 && found.every((t) => t.state === 'SUCCEEDED') ? found : null;
  }, 120);
  if (!made) throw new Error('the three models were not made');
  const models = made.sort((a, b) => a.created_at.localeCompare(b.created_at)).map((t) => t.id);

  const box = page.locator('[data-testid=studio-composer] textarea').first();
  const openList = async (before) => {
    await box.fill('');
    await box.click();
    await box.pressSequentially(`${before}@`);
    await tid('composer-mention-list').waitFor({ timeout: 10000 });
  };
  /** Sends the box plus `rest`; returns the posted body, the source of the new retexture Task and the stored message. */
  const send = async (rest) => {
    const known = new Set((await tasksOf(sid)).map((t) => t.id));
    const before = await finalReplies(sid);
    await box.press('End');
    await page.keyboard.insertText(rest);
    const posted = page.waitForRequest((r) => r.method() === 'POST' && r.url().includes(`/api/chat/sessions/${sid}/messages`), { timeout: 45000 });
    await tid('composer-send').first().click();
    const body = (await posted).postDataJSON();
    await waitFor(async () => (await finalReplies(sid)) > before, 120);
    const task = await waitFor(async () => (await tasksOf(sid)).find((t) => !known.has(t.id) && t.capability === 'retexture' && t.state === 'SUCCEEDED'), 60);
    const [, graph] = await api('GET', `/api/v1/chat/sessions/${sid}/lineage`);
    const node = (graph.nodes || []).find((n) => task && n.task_id === task.id);
    const sources = (graph.edges || []).filter((e) => node && e.to === node.id).map((e) => (graph.nodes.find((n) => n.id === e.from) || {}).task_id);
    const stored = (await messagesOf(sid)).filter((m) => m.role === 'user').at(-1);
    return { body, sources, content: String(stored?.content || '') };
  };

  await openSession(sid);
  await openList('给 ');
  const group = page.locator('[data-testid=composer-mention-group][data-group=model]');
  const heading = (await group.locator('[data-testid=composer-mention-group-heading]').innerText().catch(() => '')).trim();
  const handles = await group.locator('[data-testid=composer-mention-option]').evaluateAll((list) => list.map((item) => item.dataset.handle));
  await shot('list');
  const nameless = handles.find((handle) => !handle.startsWith('@model'));
  rec(heading === '3D 模型' && handles.includes('@model1') && handles.includes('@model2') && !!nameless, 'LIST 「3D 模型」一段含有句柄与没有句柄的模型', `${heading} ${handles.join(' ')}`);

  const all = await page.locator('[data-testid=composer-mention-option]').count();
  for (let i = 0; i < all; i++) {
    if (await page.locator('[data-testid=composer-mention-option][aria-selected=true]').getAttribute('data-handle') === nameless) break;
    await page.keyboard.press('ArrowDown');
  }
  await page.keyboard.press('Enter');
  const written = await box.inputValue();
  let sent = await send(` 换贴图 ${retexture('@model3')}`);
  rec(written.includes(nameless) && (sent.body.mentions || []).some((m) => m.kind === 'model' && m.taskId === models[2]), 'KEY 键盘挑中没有句柄的版本，消息带它的声明', `${written} ${JSON.stringify(sent.body.mentions)}`);
  rec(sent.sources.includes(models[2]) && /^给 @model\d+\s+换贴图/.test(sent.content), 'KEY 换贴图的来源正是它，正文写成 @modelN', sent.content.slice(0, 40));

  await openList('给 ');
  await page.locator('[data-testid=composer-mention-option][data-handle="@model1"]').click();
  sent = await send(` 换贴图 ${retexture('@model1')}`);
  rec(sent.sources.includes(models[0]), 'MOUSE 点中较旧的 @model1，换贴图的来源正是它', JSON.stringify(sent.sources));

  await openSession(sid);
  await box.fill('');
  await box.click();
  await page.keyboard.insertText('参考 @img1 给这个模型换贴图');
  await sleep(1000);
  await shot('image');
  const latest = (await tasksOf(sid)).filter((t) => t.capability === 'retexture').sort((a, b) => b.created_at.localeCompare(a.created_at))[0];
  const known = [...models, latest?.id];
  // The stage shows the newest version when a session opens; the marker names whatever the page selected.
  let selected;
  await page.route(`**/api/chat/sessions/${sid}/messages`, async (route) => {
    if (route.request().method() !== 'POST') return route.fallback();
    const body = route.request().postDataJSON();
    selected = (body.selection || []).find((s) => s.kind === 'model')?.taskId;
    if (selected) body.content += ` ${retexture('@selected-task').replace('\\u0040selected-task', selected.replace('task_', '\\u0074ask_'))}`;
    return route.continue({ postData: JSON.stringify(body) });
  });
  sent = await send('');
  rec(!!selected && known.includes(selected), 'IMAGE 正文写 @img1 时发出的 selection 仍带选中的模型', String(selected));
  rec(!!selected && sent.sources.includes(selected), 'IMAGE 换贴图的来源正是选中的模型', JSON.stringify(sent.sources));
  code = finish(dir, { sid });
} catch (error) {
  rec(false, '脚本中断', String(error?.message || error).slice(0, 300));
  code = finish(dir);
} finally {
  await browser.close();
}
process.exit(code);
