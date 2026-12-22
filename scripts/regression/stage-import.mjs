// #950 舞台「导入模型」一步入口回归（本机 Mock 栈或 dev-test，fake 上游，零费用；Chromium 与 WebKit 各一轮，1440×900）。
//
// 期望（每个引擎）：
//   EMPTY   空画板舞台头就有「导入模型」按钮（Schema 舞台动作 import_model），悬停说明写出 Schema 的格式与上限；
//           点击后弹出文件选择，其 accept 取自 Schema 的格式（不写死 .glb）；选择框取消（无文件）不出提示、不上传。
//   PICK    选一个 .glb：同一条提示更新、导入 Task 成功、舞台打开该模型（3D 模式）、成功提示写“已在画板中打开”；
//           版本条里导入时的原文件是只读的“导入的原文件”（点它不换舞台、悬停说明写原因）；模型舞台头也有该按钮，
//           再选带骨骼与动画的 .glb 提示“已忽略骨骼与动画”，最后一个成功的成为当前对象；
//           没有出现批准卡（人的点击就是批准）。
//   FAIL    选内容不合法的 .glb：失败提示点名文件、写出具体原因（不是通用的“输入无效”、不含原因码）、不自动消失并带
//           「重新选择文件」；点它再次弹出选择框，选合法文件一步导入成功；失败的导入不在版本条里留下“导入的原文件”。
//   PROGRESS 上传期间（页面里把上传请求扣住）同一条提示写“正在上传 … N%”并带「取消」；取消后提示变为已取消、请求被中止、没有新的导入 Task；
//           之后再选一个文件照常导入（一步继续）。
//   BIG     超过 Schema 体积上限的文件：写明上限与格式、不上传，提示带「重新选择文件」。
// 文件由 Playwright 的 filechooser 事件提供，不替代人工在真实浏览器里选一次文件。
//
// 用法（地址与 Agent 专用账号由 release-env.py 注入；本机 Mock 栈自行设置 BASE、AGENT_TEST_USERNAME、AGENT_TEST_PASSWORD、ART_AI_UPSTREAM_SHAPE=fake）：
//   python3 scripts/release-env.py smoke dev-test -- node scripts/regression/stage-import.mjs
// 环境变量：ENGINES=chromium,webkit（默认两个）；OUT；PLAYWRIGHT_MODULE_PATH。
// 造数：Agent 专用账号下标题带 rg-<时间戳> 的会话；只提交免费的本地导入 Task，不提交任何生成。目标不是 fake 形态时退出码 2。
// 最后一行 `=== stage-import: PASS=n FAIL=n ===`；有 FAIL 时退出码 1。
import { requireFake, launch, newContext, helpers, reporter, outDir, sleep, tag } from './lib.mjs';

// 最小的静态 GLB（一个四边形）与带骨骼和动画的 GLB，与 window-drop.mjs 相同，由 internal/assets/modelimport 的测试夹具导出。
const PLAIN_GLB = 'Z2xURgIAAAD0AgAAbAIAAEpTT057ImFjY2Vzc29ycyI6W3siYnVmZmVyVmlldyI6MCwiY29tcG9uZW50VHlwZSI6NTEyNiwiY291bnQiOjQsIm1heCI6WzEsMSwwXSwibWluIjpbMCwwLDBdLCJ0eXBlIjoiVkVDMyJ9LHsiYnVmZmVyVmlldyI6MSwiY29tcG9uZW50VHlwZSI6NTEyNiwiY291bnQiOjQsInR5cGUiOiJWRUMzIn0seyJidWZmZXJWaWV3IjoyLCJjb21wb25lbnRUeXBlIjo1MTIzLCJjb3VudCI6NiwidHlwZSI6IlNDQUxBUiJ9XSwiYXNzZXQiOnsidmVyc2lvbiI6IjIuMCJ9LCJidWZmZXJWaWV3cyI6W3siYnVmZmVyIjowLCJieXRlTGVuZ3RoIjo0OCwiYnl0ZU9mZnNldCI6MCwidGFyZ2V0IjozNDk2Mn0seyJidWZmZXIiOjAsImJ5dGVMZW5ndGgiOjQ4LCJieXRlT2Zmc2V0Ijo0OCwidGFyZ2V0IjozNDk2Mn0seyJidWZmZXIiOjAsImJ5dGVMZW5ndGgiOjEyLCJieXRlT2Zmc2V0Ijo5NiwidGFyZ2V0IjozNDk2M31dLCJidWZmZXJzIjpbeyJieXRlTGVuZ3RoIjoxMDh9XSwibWVzaGVzIjpbeyJwcmltaXRpdmVzIjpbeyJhdHRyaWJ1dGVzIjp7Ik5PUk1BTCI6MSwiUE9TSVRJT04iOjB9LCJpbmRpY2VzIjoyfV19XSwibm9kZXMiOlt7Im1lc2giOjB9XSwic2NlbmUiOjAsInNjZW5lcyI6W3sibm9kZXMiOlswXX1dfWwAAABCSU4AAAAAAAAAAAAAAAAAAACAPwAAAAAAAAAAAACAPwAAgD8AAAAAAAAAAAAAgD8AAAAAAAAAAAAAAAAAAIA/AAAAAAAAAAAAAIA/AAAAAAAAAAAAAIA/AAAAAAAAAAAAAIA/AAABAAIAAAACAAMA';
const RIGGED_GLB = 'Z2xURgIAAACwBwAAMAYAAEpTT057ImFjY2Vzc29ycyI6W3siYnVmZmVyVmlldyI6MCwiY29tcG9uZW50VHlwZSI6NTEyNiwiY291bnQiOjQsIm1heCI6WzUwLDE3MCwwXSwibWluIjpbLTUwLDAsMF0sInR5cGUiOiJWRUMzIn0seyJidWZmZXJWaWV3IjoxLCJjb21wb25lbnRUeXBlIjo1MTI2LCJjb3VudCI6NCwidHlwZSI6IlZFQzMifSx7ImJ1ZmZlclZpZXciOjIsImNvbXBvbmVudFR5cGUiOjUxMjEsImNvdW50Ijo0LCJ0eXBlIjoiVkVDNCJ9LHsiYnVmZmVyVmlldyI6MywiY29tcG9uZW50VHlwZSI6NTEyNiwiY291bnQiOjQsInR5cGUiOiJWRUM0In0seyJidWZmZXJWaWV3Ijo0LCJjb21wb25lbnRUeXBlIjo1MTI2LCJjb3VudCI6MiwidHlwZSI6Ik1BVDQifSx7ImJ1ZmZlclZpZXciOjUsImNvbXBvbmVudFR5cGUiOjUxMjYsImNvdW50IjoyLCJtYXgiOlsxXSwibWluIjpbMF0sInR5cGUiOiJTQ0FMQVIifSx7ImJ1ZmZlclZpZXciOjYsImNvbXBvbmVudFR5cGUiOjUxMjYsImNvdW50IjoyLCJ0eXBlIjoiVkVDNCJ9LHsiYnVmZmVyVmlldyI6NywiY29tcG9uZW50VHlwZSI6NTEyMywiY291bnQiOjYsInR5cGUiOiJTQ0FMQVIifV0sImFuaW1hdGlvbnMiOlt7ImNoYW5uZWxzIjpbeyJzYW1wbGVyIjowLCJ0YXJnZXQiOnsibm9kZSI6MiwicGF0aCI6InJvdGF0aW9uIn19XSwic2FtcGxlcnMiOlt7ImlucHV0Ijo1LCJvdXRwdXQiOjZ9XX1dLCJhc3NldCI6eyJ2ZXJzaW9uIjoiMi4wIn0sImJ1ZmZlclZpZXdzIjpbeyJidWZmZXIiOjAsImJ5dGVMZW5ndGgiOjQ4LCJieXRlT2Zmc2V0IjowLCJ0YXJnZXQiOjM0OTYyfSx7ImJ1ZmZlciI6MCwiYnl0ZUxlbmd0aCI6NDgsImJ5dGVPZmZzZXQiOjQ4LCJ0YXJnZXQiOjM0OTYyfSx7ImJ1ZmZlciI6MCwiYnl0ZUxlbmd0aCI6MTYsImJ5dGVPZmZzZXQiOjk2LCJ0YXJnZXQiOjM0OTYyfSx7ImJ1ZmZlciI6MCwiYnl0ZUxlbmd0aCI6NjQsImJ5dGVPZmZzZXQiOjExMiwidGFyZ2V0IjozNDk2Mn0seyJidWZmZXIiOjAsImJ5dGVMZW5ndGgiOjEyOCwiYnl0ZU9mZnNldCI6MTc2fSx7ImJ1ZmZlciI6MCwiYnl0ZUxlbmd0aCI6OCwiYnl0ZU9mZnNldCI6MzA0fSx7ImJ1ZmZlciI6MCwiYnl0ZUxlbmd0aCI6MzIsImJ5dGVPZmZzZXQiOjMxMn0seyJidWZmZXIiOjAsImJ5dGVMZW5ndGgiOjEyLCJieXRlT2Zmc2V0IjozNDQsInRhcmdldCI6MzQ5NjN9XSwiYnVmZmVycyI6W3siYnl0ZUxlbmd0aCI6MzU2fV0sIm1lc2hlcyI6W3sicHJpbWl0aXZlcyI6W3siYXR0cmlidXRlcyI6eyJKT0lOVFNfMCI6MiwiTk9STUFMIjoxLCJQT1NJVElPTiI6MCwiV0VJR0hUU18wIjozfSwiaW5kaWNlcyI6N31dfV0sIm5vZGVzIjpbeyJjaGlsZHJlbiI6WzFdLCJuYW1lIjoiQXJtYXR1cmUiLCJzY2FsZSI6WzAuMDEsMC4wMSwwLjAxXX0seyJjaGlsZHJlbiI6WzJdLCJuYW1lIjoiSGlwcyJ9LHsibmFtZSI6IkhlYWQiLCJ0cmFuc2xhdGlvbiI6WzAsMTAwLDBdfSx7Im1lc2giOjAsIm5hbWUiOiJCb2R5Iiwic2tpbiI6MH1dLCJzY2VuZSI6MCwic2NlbmVzIjpbeyJub2RlcyI6WzAsM119XSwic2tpbnMiOlt7ImludmVyc2VCaW5kTWF0cmljZXMiOjQsImpvaW50cyI6WzEsMl0sInNrZWxldG9uIjoxfV19ICBkAQAAQklOAAAASMIAAAAAAAAAAAAASEIAAAAAAAAAAAAASEIAACpDAAAAAAAASMIAACpDAAAAAAAAAAAAAAAAAACAPwAAAAAAAAAAAACAPwAAAAAAAAAAAACAPwAAAAAAAAAAAACAPwAAAAAAAAAAAQAAAAEAAAAAAIA/AAAAAAAAAAAAAAAAAACAPwAAAAAAAAAAAAAAAAAAgD8AAAAAAAAAAAAAAAAAAIA/AAAAAAAAAAAAAAAAAACAPwAAAAAAAAAAAAAAAAAAAAAAAIA/AAAAAAAAAAAAAAAAAAAAAAAAgD8AAAAAAAAAAAAAAAAAAAAAAACAPwAAgD8AAAAAAAAAAAAAAAAAAAAAAACAPwAAAAAAAAAAAAAAAAAAAAAAAIA/AAAAAAAAAAAAAMjCAAAAAAAAgD8AAAAAAACAPwAAAAAAAAAAAAAAAAAAgD8AAAAAAAAAAPQENT/0BDU/AAABAAIAAAACAAMA';

requireFake();
const ENGINES = (process.env.ENGINES || 'chromium,webkit').split(',').map((item) => item.trim()).filter(Boolean);
const dir = outDir('stage-import');
const { rec, finish } = reporter('stage-import');
const bytes = (base64) => Buffer.from(base64, 'base64');

async function run(engine) {
  const browser = await launch(engine);
  const ctx = await newContext(browser);
  const page = await ctx.newPage();
  const h = helpers(ctx, page, dir);
  const label = (text) => `${engine}: ${text}`;
  const [, session] = await h.api('POST', '/api/chat/sessions', { title: `${tag} stage-import-${engine}` });
  await h.openSession(session.id);

  const [, schemaBody] = await h.api('GET', '/api/v1/schema');
  const schema = schemaBody.schema || schemaBody;
  const profile = schema.runtime.input_assets.model_import;
  const extensions = profile.formats.flatMap((format) => format.extensions || [format.extension]).filter(Boolean);
  const toasts = () => page.locator('[data-sonner-toast]').allInnerTexts();
  const toastNow = async (needles, seconds = 30) => (await h.waitFor(async () => (await toasts()).find((line) => [].concat(needles).every((needle) => line.includes(needle))), seconds, 400)) || '';
  const imports = async () => (await h.tasksOf(session.id)).filter((task) => task.capability === 'model-import');
  const succeeded = async () => (await imports()).filter((task) => task.state === 'SUCCEEDED');
  const button = h.tid('stage-import-model');
  const approvalCards = () => page.locator('[data-testid^="approval-card"], [data-testid="generation-approval-card"]').count();
  const choose = async (files) => {
    const chooser = page.waitForEvent('filechooser', { timeout: 10000 });
    await button.click();
    const picked = await chooser;
    if (files) await picked.setFiles(files);
    return picked;
  };
  const file = (name, data, mimeType = '') => ({ name, mimeType, buffer: data });

  // EMPTY
  rec(await h.waitFor(async () => (await button.count()) === 1, 15), label('EMPTY 空画板舞台头有「导入模型」按钮'));
  const hint = (await button.getAttribute('title').catch(() => '')) || (await button.getAttribute('aria-label').catch(() => '')) || '';
  await button.hover();
  await sleep(700);
  const tip = (await page.locator('[role="tooltip"], [data-slot="tooltip-content"]').allInnerTexts().catch(() => [])).join(' ');
  const hintText = `${hint} ${tip}`;
  rec(/GLB/i.test(hintText) && /MB|MiB/.test(hintText) && !hintText.includes('{'), label('EMPTY 悬停说明写出 Schema 的格式与上限（占位已替换）'), hintText.trim().slice(0, 160));
  await h.shot(`stage-import-empty-${engine}`);
  const cancelled = await choose(null);
  const accept = await cancelled.element().getAttribute('accept');
  rec(extensions.length > 0 && extensions.every((extension) => (accept || '').split(',').includes(extension.startsWith('.') ? extension : `.${extension}`)), label('EMPTY 选择框的 accept 取自 Schema 的格式'), `${accept} vs ${extensions.join(',')}`);
  await cancelled.setFiles([]);
  await sleep(1200);
  rec((await imports()).length === 0 && !(await toasts()).some((line) => /导入|上传/.test(line)), label('EMPTY 选择框里没选文件：不出提示、不导入'));

  // PICK
  await choose(file('model.glb', bytes(PLAIN_GLB)));
  const opened = await toastNow(['已在画板中打开', 'model.glb']);
  rec(opened !== '', label('PICK 选择 .glb 后导入成功并提示“已在画板中打开”'), opened);
  rec(await h.waitFor(async () => (await h.tid('stage-3d').count()) > 0, 20), label('PICK 舞台打开该模型（3D 模式）'));
  const afterPick = await imports();
  rec(afterPick.length === 1 && afterPick[0].state === 'SUCCEEDED', label('PICK 恰有一个导入 Task 且已成功'), JSON.stringify(afterPick.map((task) => task.state)));
  rec(await approvalCards() === 0, label('PICK 没有出现批准卡（人的点击就是批准）'));
  await h.shot(`stage-import-picked-${engine}`);
  // The raw file the import was made from is a read-only record in the version strip.
  const rawTile = page.locator('[data-testid="version-strip"] button, [data-testid="version-strip"] [role="button"]').filter({ hasText: '导入的原文件' });
  const rawTiles = await rawTile.count();
  rec(rawTiles === 1, label('PICK 版本条里导入的原文件恰有一格，且标为“导入的原文件”'), `tiles=${rawTiles}`);
  if (rawTiles === 1) {
    const stageBefore = await h.tid('stage-version').innerText().catch(() => '');
    await rawTile.first().click({ force: true }).catch(() => {});
    await sleep(600);
    rec((await h.tid('stage-version').innerText().catch(() => '')) === stageBefore && (await h.tid('stage-3d').count()) > 0, label('PICK 点导入的原文件不换舞台对象'));
    rec((await rawTile.first().getAttribute('disabled')) !== null || (await rawTile.first().getAttribute('aria-disabled')) === 'true', label('PICK 导入的原文件是不可用状态（只读）'));
  }
  // The stage is a model now: the button is there too, and a second pick (rigged) keeps going.
  rec((await button.count()) === 1, label('PICK 3D 模型舞台头也有「导入模型」按钮'));
  await choose(file('rigged.glb', bytes(RIGGED_GLB), 'model/gltf-binary'));
  rec(await toastNow(['已在画板中打开', 'rigged.glb']) !== '', label('PICK 带骨骼与动画的 .glb 从模型舞台再选也导入成功'));
  rec(await h.waitFor(async () => (await toasts()).some((line) => line.includes('已忽略骨骼与动画')), 20, 400), label('PICK 提示“已忽略骨骼与动画”'));
  const both = await h.waitFor(async () => { const list = await succeeded(); return list.length === 2 ? list : null; }, 20);
  rec(!!both, label('PICK 两个导入 Task 都成功'));
  if (both) {
    const latest = [...both].sort((x, y) => new Date(x.created_at) - new Date(y.created_at)).pop();
    const current = await page.evaluate((sessionId) => {
      const key = Object.keys(localStorage).find((name) => name.endsWith(sessionId) && name.includes('last-object'));
      return key ? JSON.parse(localStorage.getItem(key)).taskId : null;
    }, session.id);
    rec(current === latest.id, label('PICK 最后一个成功的成为当前对象'), `${current} vs ${latest.id}`);
  }

  // FAIL
  const okBefore = (await succeeded()).length;
  await choose(file('broken.glb', Buffer.from('glTF')));
  const failed = await toastNow(['没有导入', 'broken.glb'], 30);
  rec(failed !== '', label('FAIL 内容不合法的 .glb 给出点名文件的失败提示'), failed);
  rec(!/model_import\.|import_[a-z_]+|输入无效/.test(failed) && failed.replace(/\s+/g, '').length > 30, label('FAIL 失败提示写具体原因，不含原因码、不是通用文案'), failed.replace(/\s+/g, ' '));
  await sleep(5000);
  const stillThere = (await toasts()).some((line) => line.includes('broken.glb') && line.includes('没有导入'));
  rec(stillThere, label('FAIL 失败提示不自动消失（5 秒后仍在）'));
  const reselect = page.locator('[data-sonner-toast]').filter({ hasText: 'broken.glb' }).getByRole('button', { name: '重新选择文件' });
  rec(await reselect.count() === 1, label('FAIL 失败提示带「重新选择文件」'));
  await h.shot(`stage-import-failed-${engine}`);
  const rechooser = page.waitForEvent('filechooser', { timeout: 10000 });
  await reselect.click();
  const reopened = await rechooser;
  await reopened.setFiles(file('again.glb', bytes(PLAIN_GLB)));
  rec(await h.waitFor(async () => (await succeeded()).length === okBefore + 1, 30), label('FAIL 点「重新选择文件」再选合法文件，一步导入成功'));
  const failedImports = (await imports()).filter((task) => task.state === 'FAILED');
  // Every upload is an asset of its own, also with the same bytes, so model, rigged and again have one record each.
  // The strip reads the chain a moment after the import has ended: wait for the third one, then see that no fourth comes.
  await h.waitFor(async () => (await rawTile.count()) >= 3, 15);
  await sleep(3000);
  const rawAfterFail = await rawTile.count();
  rec(failedImports.length <= 1 && rawAfterFail === 3, label('FAIL 被拒绝的上传不在版本条里留“导入的原文件”（只有导入成功的 model、rigged、again 三格）'), `failed tasks=${failedImports.length} raw tiles=${rawAfterFail}`);
  await page.locator('[data-sonner-toast] [data-close-button]').first().click().catch(() => {});

  // PROGRESS 把上传请求扣住：进度提示与「取消」；取消后请求被中止、没有新 Task
  let release = null;
  const held = new Promise((resolve) => { release = resolve; });
  let heldUploads = 0;
  await page.route(/\/api\/v1\/assets\?.*purpose=model_import|\/api\/v1\/assets.*purpose=model_import/, async (route) => {
    heldUploads += 1;
    await held;
    await route.abort().catch(() => {});
  });
  const importsBefore = (await imports()).length;
  await choose(file('slow.glb', bytes(PLAIN_GLB)));
  const progress = await toastNow(['slow.glb', '%'], 15);
  rec(/正在上传/.test(progress) && /\d+%/.test(progress), label('PROGRESS 上传期间提示写“正在上传 … N%”'), progress.replace(/\s+/g, ' '));
  const cancel = page.locator('[data-sonner-toast]').filter({ hasText: 'slow.glb' }).getByRole('button', { name: '取消' });
  rec(await cancel.count() === 1, label('PROGRESS 提示带「取消」'));
  await h.shot(`stage-import-progress-${engine}`);
  await cancel.click();
  // Chromium delivers the abort of a request Playwright is holding once the hold ends, so let it go right after the click.
  release();
  const canceledToast = await toastNow(['已取消导入', 'slow.glb'], 10);
  rec(canceledToast !== '' && !/正在上传/.test(canceledToast) && await h.waitFor(async () => (await page.locator('[data-sonner-toast]').filter({ hasText: '正在上传' }).count()) === 0, 5, 200), label('PROGRESS 取消后提示变为已取消'), `${canceledToast.replace(/\s+/g, ' ')} | ${(await toasts()).join(' / ').replace(/\s+/g, ' ')}`);
  await page.unroute(/\/api\/v1\/assets\?.*purpose=model_import|\/api\/v1\/assets.*purpose=model_import/).catch(() => {});
  await sleep(1500);
  rec(heldUploads >= 1 && (await imports()).length === importsBefore, label('PROGRESS 取消后没有新的导入 Task'));
  const afterCancel = (await succeeded()).length;
  await choose(file('after-cancel.glb', bytes(PLAIN_GLB)));
  rec(await h.waitFor(async () => (await succeeded()).length === afterCancel + 1, 30), label('PROGRESS 取消后再选一个文件照常导入'));

  // BIG 超过 Schema 上限：写明上限与格式，不上传，带「重新选择文件」
  let uploads = 0;
  page.on('request', (request) => { if (request.method() === 'POST' && request.url().includes('purpose=model_import')) uploads += 1; });
  // The page reads the file's size: report `limit + 1` for one name, so no 100 MiB is held (the upload is never reached).
  await page.evaluate((limit) => {
    const original = Object.getOwnPropertyDescriptor(Blob.prototype, 'size');
    Object.defineProperty(Blob.prototype, 'size', { configurable: true, get() { return this.name === 'huge.glb' ? limit + 1 : original.get.call(this); } });
  }, profile.max_bytes);
  const uploadsBefore = uploads;
  await choose(file('huge.glb', Buffer.from('x')));
  const hugeToast = await toastNow(['huge.glb', 'MB'], 10);
  rec(hugeToast.includes('GLB') && uploads === uploadsBefore, label('BIG 超限文件写明上限与格式、不上传'), hugeToast.replace(/\s+/g, ' '));
  rec(await page.locator('[data-sonner-toast]').filter({ hasText: 'huge.glb' }).getByRole('button', { name: '重新选择文件' }).count() === 1, label('BIG 超限提示带「重新选择文件」'));

  await ctx.close();
  await browser.close();
}

for (const engine of ENGINES) {
  try { await run(engine); } catch (error) { rec(false, `${engine}: 脚本异常`, String(error?.message || error).slice(0, 300)); }
}
process.exit(finish(dir, { engines: ENGINES }));
