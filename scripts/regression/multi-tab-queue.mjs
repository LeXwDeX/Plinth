// #765 多标签页排队的真实浏览器回归（dev-test，fake 上游，零费用）。
//
// 单测（src/lib/chat/send-queue.test.ts、src/store/send-queue-store-665.test.ts）只覆盖逻辑；这里用真实浏览器检查
// 单测碰不到的部分：同一个 BrowserContext 里两个 page 共享 localStorage、`storage` 事件和 Web Locks，对话里的排队消息
// 在两页之间认领、持有、取消、刷新后保留，以及持有者崩溃后另一页接着发。
//
// 造数：每个用例一个新会话（Agent 专用账号，标题 rg-<时间戳> mtq-<用例>），批准方式 manual。标签 A 发
// `[[fake:tool:create_model_3d {"prompt":"a plain cube"}]]` 停在批准卡上，回合因此一直在跑；排队消息是不带工具标记的
// 普通文字，fake 对话模型只回一句话，所以会话里不产生任何 Task，也没有费用。3D 只走 fake；目标不是 fake 形态时退出码 2。
//
// 用例（MTQ_PARTS 选，默认全部）：
//   basic   认领：A、B 各排一条，两页都显示 2 条且顺序一致；回合进行中一条也没发出；拒绝批准卡回合结束后，两条各 POST 恰好
//           一次、按序（两页都监听 request，记 Idempotency-Key），服务端每条用户消息各一次，会话零 Task，结束后两页队列为空且
//           plinth.queuedTurns.hold:<会话> 已清除
//   cancel  跨页取消：B 取消 A 排的、A 取消 B 排的，两页同步少一条；被取消的从不发出，留下的恰好发一次
//   reload  刷新不丢：两页都刷新后队列还在、顺序不变、刷新本身不发出任何一条；回合结束后同 basic 的结论
//   crash   持有者崩溃（CDP Page.crash，仅 chromium）：先认领的一页发出的那条自己也停在批准卡上，崩掉它；回合结束后另一页在
//           SEND_HOLD_MS 加余量内发出剩下那条，且每条仍只一次
//   nolocks 无 Web Locks 回退：addInitScript 删掉 Navigator.prototype.locks 后重跑 basic（只靠存储里的持有记录）
// Web Locks 只在安全上下文（HTTPS 或 localhost）里有：BASE 是普通 HTTP 时 basic、cancel、reload、crash 实际也走无锁回退，
// basic 的 navigator.locks 检查打印 SKIP 而不判 FAIL，有锁的路径要在 HTTPS 的 BASE 上跑才覆盖。
// 后台降频（标签长时间在后台，心跳变慢，Web Lock 仍挡住另一页）不自动化：见末尾打印的人工步骤。
//
// 用法（地址与 Agent 专用账号由 release-env.py 注入，口令不进脚本、日志或回复）：
//   python3 scripts/release-env.py smoke dev-test -- node scripts/regression/multi-tab-queue.mjs
// 环境变量：MTQ_ENGINES=chromium,webkit（默认）；MTQ_PARTS=basic,cancel,reload,crash,nolocks；OUT；PLAYWRIGHT_MODULE_PATH。
// 前置：dev-test 已发布含 #765 本轮改动的 fake 形态；每个用例每个引擎约 1 至 3 分钟（crash 要等持有记录过期，最长约 60 秒）。
// 最后一行 `=== multi-tab-queue: PASS=n FAIL=n ===`；有 FAIL 时退出码 1。
import { requireFake, launch, newContext, helpers, reporter, outDir, sleep, tag } from './lib.mjs';

requireFake();

// 与 src/lib/chat/send-queue.ts 一致的存储键与持有时长；改了那边要改这里（脚本不 import 前端源码）。
const SEND_QUEUE_KEY = 'plinth.queuedTurns';
const SEND_HOLD_PREFIX = 'plinth.queuedTurns.hold:';
const SEND_HOLD_MS = 30_000;
const CRASH_MARGIN_MS = 20_000;
const STUCK = '[[fake:tool:create_model_3d {"prompt":"a plain cube"}]]';

const ENGINES = (process.env.MTQ_ENGINES || 'chromium,webkit').split(',').map((e) => e.trim()).filter(Boolean);
const PARTS = (process.env.MTQ_PARTS || 'basic,cancel,reload,crash,nolocks').split(',').map((p) => p.trim()).filter(Boolean);
const dir = outDir('multi-tab-queue');
const { rec, finish } = reporter('multi-tab-queue');

let decisionFieldName = null;
async function decide(h, sid, decision) {
  if (!decisionFieldName) {
    const [, schema] = await h.api('GET', '/api/v1/schema');
    decisionFieldName = (schema.schema || schema)?.chat?.api?.fields?.decision || 'decision';
  }
  const cards = await pendingCards(h, sid);
  for (const card of cards) await h.api('PUT', `/api/v1/tasks/grants/${card.request_id}`, { [decisionFieldName]: decision });
  return cards.length;
}
async function pendingCards(h, sid) {
  const [, body] = await h.api('GET', `/api/v1/chat/sessions/${sid}/pending-approvals`);
  return (body.items || []).filter((item) => item.status === 'pending');
}

/** Two pages of one logged-in context, both on the same session, with a recorder of the message POSTs each one sends. */
async function newPair(browser, label, options = {}) {
  const ctx = await newContext(browser);
  try {
    return await setUpPair(ctx, label, options);
  } catch (error) {
    // The callers close the context only once they have the pair.
    await ctx.close().catch(() => undefined);
    throw error;
  }
}
async function setUpPair(ctx, label, { noLocks = false } = {}) {
  if (noLocks) {
    await ctx.addInitScript(() => {
      try { delete Navigator.prototype.locks; } catch { /* keep going: the next line also hides it */ }
      try { Object.defineProperty(Navigator.prototype, 'locks', { value: undefined, configurable: true }); } catch { /* not configurable */ }
    });
  }
  const pageA = await ctx.newPage();
  const pageB = await ctx.newPage();
  const A = { name: 'A', page: pageA, h: helpers(ctx, pageA, dir) };
  const B = { name: 'B', page: pageB, h: helpers(ctx, pageB, dir) };
  const posts = [];
  const [, session] = await A.h.api('POST', '/api/chat/sessions', { title: `${tag} mtq-${label}` });
  const sid = session.id;
  if (!sid) throw new Error('the session was not created');
  const [approvalStatus] = await A.h.api('PUT', `/api/v1/chat/sessions/${sid}/approval`, { approvalMode: 'manual' });
  if (approvalStatus >= 300) throw new Error(`setting the approval mode failed: HTTP ${approvalStatus}`);
  for (const tab of [A, B]) {
    tab.page.on('request', (request) => {
      if (request.method() !== 'POST') return;
      let pathname = '';
      try { pathname = new URL(request.url()).pathname; } catch { return; }
      if (pathname !== `/api/chat/sessions/${sid}/messages`) return;
      posts.push({ tab: tab.name, at: Date.now(), key: request.headers()['idempotency-key'] || '', body: request.postData() || '' });
    });
  }
  return { ctx, A, B, sid, posts };
}

const composerBox = (tab) => tab.page.locator('[data-testid=studio-composer] textarea').first();
async function sendFrom(tab, text) {
  await composerBox(tab).fill(text);
  await tab.h.tid('composer-send').first().click();
}
const queuedTexts = (tab) => tab.h.tid('chat-queued-turn').allInnerTexts();
async function queuedCount(tab) { return tab.h.tid('chat-queued-turn').count(); }
/** Whether the tab shows exactly these markers' queued turns, in this order; false when one is missing or extra. */
async function queuedOrder(tab, markers) {
  const texts = await queuedTexts(tab);
  const found = markers.map((marker) => texts.findIndex((text) => text.includes(marker)));
  return found.every((index) => index >= 0) && texts.length === markers.length
    ? found.every((index, i) => i === 0 || index > found[i - 1]) : false;
}
async function waitQueued(tab, count, seconds = 20) {
  return Boolean(await tab.h.waitFor(async () => (await queuedCount(tab)) === count, seconds, 300));
}
const postsOf = (posts, marker) => posts.filter((post) => post.body.includes(marker));
async function userCount(h, sid, marker) {
  return (await h.messagesOf(sid)).filter((m) => m.role === 'user' && String(m.content || '').includes(marker)).length;
}
async function replying(h, sid) {
  return (await h.messagesOf(sid)).some((m) => m.role === 'assistant' && String(m.content || '').startsWith('__GENERATING__'));
}
async function stored(tab, sid) {
  return tab.page.evaluate(([queueKey, holdKey, id]) => {
    let queue = [];
    try { queue = JSON.parse(localStorage.getItem(queueKey) || '{}')[id] || []; } catch { /* unreadable: treat as empty */ }
    return { queue: queue.map((turn) => turn.text), hold: localStorage.getItem(holdKey + id) };
  }, [SEND_QUEUE_KEY, SEND_HOLD_PREFIX, sid]);
}

/** A on the session with a turn stuck on its approval card, then B on the same session; both see the turn running. */
async function stuckPair(pair, label) {
  const { A, B, sid } = pair;
  await A.h.openSession(sid);
  await sendFrom(A, `${tag} ${label} start ${STUCK}`);
  const card = await A.h.waitFor(async () => (await pendingCards(A.h, sid)).length > 0, 90, 1000);
  rec(card, `${label} A 的回合停在批准卡上`);
  if (!card) throw new Error('no approval card');
  await B.h.openSession(sid);
  // The stop control is a plain button, or the stop menu once the turn may go on in the background.
  const running = async (tab) => (await tab.h.tid('composer-stop').count()) + (await tab.h.tid('composer-stop-choices').count()) > 0;
  const bothRunning = await A.h.waitFor(async () => (await running(A)) && (await running(B)), 40, 500);
  rec(bothRunning, `${label} 两页都显示回合在跑`);
  const repliesBefore = await A.h.finalReplies(sid);
  await sleep(6000);
  const still = (await pendingCards(A.h, sid)).length > 0 && (await running(A)) && (await running(B)) &&
    (await A.h.finalReplies(sid)) === repliesBefore;
  rec(still, `${label} 等待批准期间回合保持进行中（卡未决、停止按钮在、没有最终回复）`);
  if (!still) throw new Error('the turn did not stay running while waiting for the approval');
}

/** Waits for both markers to be a user message exactly once and nothing to be replying; then looks again for a late duplicate. */
async function settle(pair, markers, seconds = 150) {
  const { A, sid } = pair;
  const done = await A.h.waitFor(async () => {
    for (const marker of markers) if ((await userCount(A.h, sid, marker)) < 1) return false;
    return !(await replying(A.h, sid));
  }, seconds, 1500);
  await sleep(5000);
  return Boolean(done);
}

async function assertSentOnceInOrder(pair, label, markers) {
  const { A, sid, posts } = pair;
  const counts = markers.map((marker) => postsOf(posts, marker).length);
  rec(counts.every((n) => n === 1), `${label} 每条排队消息的回合 POST 恰好一次`, `POST 次数=${counts.join(',')}`);
  const sent = markers.map((marker) => postsOf(posts, marker)[0]);
  rec(sent.every(Boolean) && sent.every((post, i) => i === 0 || post.at >= sent[i - 1].at), `${label} 两条按排队顺序发出`,
    sent.map((post) => (post ? post.tab : '-')).join('>'));
  const keys = sent.map((post) => post?.key || '');
  rec(keys.every(Boolean) && new Set(keys).size === keys.length, `${label} 每条带 Idempotency-Key 且互不相同`, `keys=${keys.length}`);
  const users = [];
  for (const marker of markers) users.push(await userCount(A.h, sid, marker));
  rec(users.every((n) => n === 1), `${label} 服务端消息列表里每条用户消息恰好一次`, `用户消息次数=${users.join(',')}`);
  rec((await A.h.tasksOf(sid)).length === 0, `${label} 会话零 Task`);
}

async function assertClean(pair, label) {
  const { A, B, sid } = pair;
  const emptyBoth = (await waitQueued(A, 0, 15)) && (await waitQueued(B, 0, 15));
  rec(emptyBoth, `${label} 结束后两页的排队框都已清空`);
  const cleared = await A.h.waitFor(async () => {
    const [a, b] = [await stored(A, sid), await stored(B, sid)];
    return a.hold === null && b.hold === null && a.queue.length === 0 && b.queue.length === 0;
  }, 45, 1000);
  const [a, b] = [await stored(A, sid), await stored(B, sid)];
  rec(cleared, `${label} 存储里的队列为空、${SEND_HOLD_PREFIX}<会话> 已清除`, `A hold=${a.hold === null ? 'null' : 'set'} B hold=${b.hold === null ? 'null' : 'set'}`);
}

async function lockExpectation(pair, label, present) {
  const pages = [];
  for (const tab of [pair.A, pair.B]) {
    pages.push(await tab.page.evaluate(() => ({ kind: typeof navigator.locks, secure: window.isSecureContext })));
  }
  // Web Locks exist only in a secure context (HTTPS or localhost): on a plain-HTTP BASE neither page has them, and
  // this case runs the stored-hold fallback exactly like nolocks. Say so instead of failing on the environment.
  if (present && pages.some((page) => !page.secure)) {
    console.log(`SKIP ${label} navigator.locks: BASE is not a secure context (Web Locks need HTTPS or localhost); this case ran without Web Locks, like nolocks`);
    return;
  }
  const expected = present ? 'object' : 'undefined';
  rec(pages.every((page) => page.kind === expected), `${label} navigator.locks 为 ${expected}`, pages.map((page) => page.kind).join(','));
}

/** 用例 1（也是 5 的主体）：认领。 */
async function basic(browser, engine, { noLocks = false } = {}) {
  const label = `${engine} ${noLocks ? 'nolocks' : 'basic'}`;
  const pair = await newPair(browser, label.replace(' ', '-'), { noLocks });
  try {
    const { A, B, sid, posts } = pair;
    await stuckPair(pair, label);
    if (!noLocks) await lockExpectation(pair, label, true);
    else await lockExpectation(pair, label, false);
    const [m1, m2] = [`${tag}-${engine}-${noLocks ? 'nl' : 'b'}-q1`, `${tag}-${engine}-${noLocks ? 'nl' : 'b'}-q2`];
    await sendFrom(A, `排队一 ${m1}`);
    rec(await waitQueued(A, 1) && await waitQueued(B, 1), `${label} A 排一条后两页都显示 1 条`);
    await sendFrom(B, `排队二 ${m2}`);
    rec(await waitQueued(A, 2) && await waitQueued(B, 2), `${label} B 再排一条后两页都显示 2 条`);
    rec(await queuedOrder(A, [m1, m2]) && await queuedOrder(B, [m1, m2]), `${label} 两页的顺序一致（先 A 后 B）`);
    await sleep(4000);
    rec(postsOf(posts, m1).length + postsOf(posts, m2).length === 0, `${label} 回合进行中没有任何排队消息被发出`);
    await A.h.shot(`basic-${label.replace(' ', '-')}-queued`);
    await decide(A.h, sid, 'deny');
    const settled = await settle(pair, [m1, m2]);
    rec(settled, `${label} 拒绝批准卡后两条排队消息都已发出并回复`);
    await assertSentOnceInOrder(pair, label, [m1, m2]);
    await assertClean(pair, label);
  } finally {
    await pair.ctx.close();
  }
}

/** 用例 2：跨页取消。 */
async function cancel(browser, engine) {
  const label = `${engine} cancel`;
  const pair = await newPair(browser, `${engine}-cancel`);
  try {
    const { A, B, sid, posts } = pair;
    await stuckPair(pair, label);
    const [m1, m2, m3] = [1, 2, 3].map((n) => `${tag}-${engine}-c-q${n}`);
    await sendFrom(A, `保留 ${m1}`);
    await waitQueued(B, 1);
    await sendFrom(A, `由 B 取消 ${m2}`);
    await waitQueued(B, 2);
    await sendFrom(B, `由 A 取消 ${m3}`);
    rec(await waitQueued(A, 3) && await waitQueued(B, 3), `${label} 排了 3 条后两页都显示 3 条`);
    await B.h.tid('chat-queued-turn').filter({ hasText: m2 }).locator('[data-testid=chat-queued-cancel]').click();
    rec(await waitQueued(A, 2) && await waitQueued(B, 2) && await queuedOrder(A, [m1, m3]), `${label} B 取消 A 排的那条后两页都少一条`);
    await A.h.tid('chat-queued-turn').filter({ hasText: m3 }).locator('[data-testid=chat-queued-cancel]').click();
    rec(await waitQueued(A, 1) && await waitQueued(B, 1) && await queuedOrder(B, [m1]), `${label} A 取消 B 排的那条后两页只剩 1 条`);
    const left = await stored(A, sid);
    rec(left.queue.length === 1 && left.queue[0].includes(m1), `${label} 存储里只剩保留的那条`, `条数=${left.queue.length}`);
    await decide(A.h, sid, 'deny');
    const settled = await settle(pair, [m1]);
    rec(settled, `${label} 留下的那条发出并回复`);
    rec(postsOf(posts, m1).length === 1, `${label} 留下的那条 POST 恰好一次`);
    rec(postsOf(posts, m2).length === 0 && postsOf(posts, m3).length === 0, `${label} 被取消的两条从不发出`);
    rec(await userCount(A.h, sid, m1) === 1 && await userCount(A.h, sid, m2) === 0 && await userCount(A.h, sid, m3) === 0,
      `${label} 服务端只有留下的那条用户消息`);
    rec((await A.h.tasksOf(sid)).length === 0, `${label} 会话零 Task`);
    await assertClean(pair, label);
  } finally {
    await pair.ctx.close();
  }
}

/** 用例 3：刷新不丢。 */
async function reload(browser, engine) {
  const label = `${engine} reload`;
  const pair = await newPair(browser, `${engine}-reload`);
  try {
    const { A, B, sid, posts } = pair;
    await stuckPair(pair, label);
    const [m1, m2] = [`${tag}-${engine}-r-q1`, `${tag}-${engine}-r-q2`];
    await sendFrom(A, `刷新一 ${m1}`);
    await waitQueued(B, 1);
    await sendFrom(B, `刷新二 ${m2}`);
    rec(await waitQueued(A, 2) && await waitQueued(B, 2), `${label} 刷新前两页都显示 2 条`);
    for (const tab of [A, B]) {
      await tab.page.reload({ waitUntil: 'load' });
      await tab.h.tid('composer-send').first().waitFor({ timeout: 30000 });
    }
    await sleep(3000);
    rec(await waitQueued(A, 2) && await waitQueued(B, 2) && await queuedOrder(A, [m1, m2]) && await queuedOrder(B, [m1, m2]),
      `${label} 两页刷新后 2 条都还在、顺序不变`);
    const kept = await stored(A, sid);
    rec(kept.queue.length === 2, `${label} 存储里还有 2 条`, `条数=${kept.queue.length}`);
    await sleep(4000);
    rec(postsOf(posts, m1).length + postsOf(posts, m2).length === 0, `${label} 刷新本身与回合进行中都没有发出排队消息`);
    await decide(A.h, sid, 'deny');
    const settled = await settle(pair, [m1, m2]);
    rec(settled, `${label} 回合结束后两条都发出并回复`);
    await assertSentOnceInOrder(pair, label, [m1, m2]);
    await assertClean(pair, label);
  } finally {
    await pair.ctx.close();
  }
}

/** 用例 4：持有者崩溃（仅 chromium）。 */
async function crash(browser, engine) {
  const label = `${engine} crash`;
  const pair = await newPair(browser, `${engine}-crash`);
  try {
    const { ctx, A, B, sid, posts } = pair;
    await stuckPair(pair, label);
    const [m1, m2] = [`${tag}-${engine}-x-q1`, `${tag}-${engine}-x-q2`];
    // 第一条自己也带工具标记：认领它的那一页发出后，它的回合停在批准卡上，那一页就一直持有这个会话的发送。
    await sendFrom(A, `崩溃一 ${m1} ${STUCK}`);
    await waitQueued(B, 1);
    await sendFrom(B, `崩溃二 ${m2}`);
    rec(await waitQueued(A, 2) && await waitQueued(B, 2), `${label} 两页都显示 2 条`);
    await decide(A.h, sid, 'deny');
    const first = await A.h.waitFor(async () => postsOf(posts, m1)[0] || null, 90, 500);
    rec(Boolean(first), `${label} 第一条被其中一页认领并发出`, first ? `由 ${first.tab} 发出` : '');
    if (!first) throw new Error('the first queued turn was never sent');
    const holder = first.tab === 'A' ? A : B;
    const other = holder === A ? B : A;
    const card = await A.h.waitFor(async () => (await pendingCards(A.h, sid)).length > 0, 90, 1000);
    rec(card, `${label} 第一条的回合停在批准卡上（持有者持有发送）`);
    const hold = await stored(other, sid);
    rec(hold.hold !== null, `${label} 存储里有持有记录`);
    rec(postsOf(posts, m2).length === 0 && (await waitQueued(other, 1)), `${label} 崩溃前第二条仍在排队、没有发出`);
    const crashed = new Promise((resolve) => holder.page.once('crash', () => resolve(true)));
    const cdp = await ctx.newCDPSession(holder.page);
    // Not awaited: the renderer dies before it can answer, so the command may never settle; the race below bounds it.
    cdp.send('Page.crash').catch(() => undefined);
    const didCrash = await Promise.race([crashed, sleep(15000).then(() => false)]);
    rec(didCrash, `${label} 持有者页（${holder.name}）已崩溃`);
    // Without a crash the holder keeps its hold and sends on: the checks below would blame the hand-over instead.
    if (!didCrash) throw new Error('the holder page did not crash');
    const crashedAt = Date.now();
    await decide(A.h, sid, 'deny');
    const second = await other.h.waitFor(async () => postsOf(posts, m2)[0] || null, (SEND_HOLD_MS + CRASH_MARGIN_MS + 30_000) / 1000, 500);
    const waited = second ? second.at - crashedAt : -1;
    rec(Boolean(second) && second.tab === other.name, `${label} 另一页（${other.name}）发出第二条`, second ? `崩溃后 ${Math.round(waited / 1000)} 秒` : '没有发出');
    rec(Boolean(second) && waited <= SEND_HOLD_MS + CRASH_MARGIN_MS, `${label} 在 SEND_HOLD_MS(${SEND_HOLD_MS / 1000}s) 加余量(${CRASH_MARGIN_MS / 1000}s)内发出`, `${Math.round(waited / 1000)} 秒`);
    const settled = await settle({ ...pair, A: other }, [m1, m2]);
    rec(settled, `${label} 两条都已回复`);
    rec(postsOf(posts, m1).length === 1 && postsOf(posts, m2).length === 1, `${label} 每条 POST 仍恰好一次`,
      `POST 次数=${postsOf(posts, m1).length},${postsOf(posts, m2).length}`);
    rec(await userCount(other.h, sid, m1) === 1 && await userCount(other.h, sid, m2) === 1, `${label} 服务端每条用户消息恰好一次`);
    rec(await other.h.waitFor(async () => (await queuedCount(other)) === 0, 15, 500), `${label} 存活页的排队框已清空`);
    const left = await stored(other, sid);
    rec(left.queue.length === 0, `${label} 存储里的队列为空`);
    await other.h.shot('crash-survivor');
  } finally {
    await pair.ctx.close();
  }
}

const RUNNERS = {
  basic: (browser, engine) => basic(browser, engine),
  cancel,
  reload,
  crash: async (browser, engine) => {
    if (engine !== 'chromium') { console.log(`SKIP ${engine} crash: Page.crash is a Chromium DevTools command`); return; }
    return crash(browser, engine);
  },
  nolocks: (browser, engine) => basic(browser, engine, { noLocks: true }),
};

for (const engine of ENGINES) {
  let browser;
  try { browser = await launch(engine); } catch (error) { rec(false, `${engine} 启动失败`, String(error.message).slice(0, 160)); continue; }
  for (const part of PARTS) {
    const run = RUNNERS[part];
    if (!run) { rec(false, `未知用例 ${part}`); continue; }
    try { await run(browser, engine); } catch (error) { rec(false, `${engine} ${part} 段脚本错误`, String(error.message).slice(0, 200)); }
  }
  await browser.close();
}

console.log('MANUAL 后台降频（#765 第 3 条，不自动化）：在 dev-test 用同一浏览器开两个标签页打开同一会话，A 发批准卡回合并排一条后把 A 切到后台至少 2 分钟，');
console.log('  B 再排一条；确认 B 在 A 的回合结束前不发送（A 的 Web Lock 仍在），A 回到前台后两条按序各发一次，localStorage 里的持有记录被清除。');
process.exit(finish(dir));
