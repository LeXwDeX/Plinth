// prod-long-run.mjs 的纯函数（#633）：不碰浏览器，`node --test scripts/acceptance/prod-long-run-lib.test.mjs` 可单测。
import { spawnSync } from 'node:child_process';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const GUARD = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', 'smoke', 'live_guard.py');

/**
 * 在 Skills 页的行名里找要手选的 Skill：先找名字完全相同的行，再找以它开头的行；不按子串匹配。
 * 三视图的说明里写着「说四视图、四个视角时用 four-view」，按整行子串找「四视图」会先点中三视图（#633）。
 * 返回行下标，找不到返回 -1。
 */
export function skillRowIndex(names, wanted) {
  const target = String(wanted || '').trim();
  if (!target) return -1;
  const clean = names.map((name) => String(name || '').replace(/\s+/g, ' ').trim());
  const exact = clean.indexOf(target);
  if (exact >= 0) return exact;
  return clean.findIndex((name) => name.startsWith(target));
}

/**
 * 批准卡上读得出的报价：历史积分卡是「约 12 积分」，原生计价卡是「已冻结估算：50 Tripo credits」这类带单位的金额
 * （#633：原生卡没有 studio-approval-credits，旧逻辑读不出数而一律拒绝）。返回 { amount, unit }，读不出时 amount 为 NaN。
 * 金额里的千位逗号去掉；冒号之后的第一个数字才是金额，前面的标签不参与。
 */
export function quoteOf(text) {
  const value = String(text || '').replace(/\s+/g, ' ').trim();
  const body = value.includes('：') || value.includes(':') ? value.slice(value.search(/[：:]/) + 1) : value;
  const match = body.replace(/(\d),(?=\d{3}\b)/g, '$1').match(/(\d+(?:\.\d+)?)\s*([^\d\s(（][^(（]*)?/);
  if (!match) return { amount: NaN, unit: '' };
  return { amount: Number(match[1]), unit: (match[2] || '').trim() };
}

/**
 * 点卡片按钮或选项之后要观察多久才可以判定“这一轮已经安静”：点按钮只是发起一个可能耗时的请求（准备、批准卡、
 * 开始生成），没有新的对话轮次在跑，旧逻辑约 8 秒就判定结束并关浏览器，把请求掐断（#633）。
 * 发消息沿用 4 秒；点按钮与选项缺省 45 秒，可用 --min-wait 改。
 */
export function minimumWaitMs(options = {}) {
  const given = Number(options['min-wait']);
  if (options['min-wait'] !== undefined && options['min-wait'] !== true && Number.isFinite(given) && given >= 0) return given * 1000;
  return options.clickButton || options.choose ? 45000 : 4000;
}

/**
 * 3D 上游的调用（#1028）：Provider 是 meshy、tripo、hyper3d 之一，且能力不是它们的 2D 出图（文生图、图生图）。与 3D 台账
 * （prod-long-run.mjs 的 isThreeDOffering）、`scripts/smoke/live_guard.py` 与端点链脚本同一口径；单测核对两处清单一致。
 * Provider 读不出（空）不算 3D 上游，由调用方按「读不出」另行处理。
 */
const THREE_D_PROVIDERS = new Set(['meshy', 'tripo', 'hyper3d']);
const TWO_D_CAPABILITIES = new Set(['text-to-image', 'image-to-image']);
export function isThreeDUpstream({ provider, capability } = {}) {
  return THREE_D_PROVIDERS.has(String(provider || '').toLowerCase()) && !TWO_D_CAPABILITIES.has(String(capability || ''));
}

/**
 * 一张批准卡是不是明确的 2D（#1028）：前端把卡片类别 `data-domain` 标成 image 还不够——它来自 Schema 的
 * `model_processing_capabilities`，Tripo 多视图、Meshy repair-printability、creative-lab-prototype 都标成 image，却是 3D Provider 的付费调用。
 * 所以 2D 要同时满足：类别是 image、卡片带出了 Provider（`data-provider`，读不出就不知道它是谁）、且 Provider 与能力
 * （`data-capability`）按 isThreeDUpstream 不是 3D 上游。类别不是 image（前端已标 3D）仍按 3D，不因 Provider 放行。
 */
export function approvalCardIsTwoD({ domain, provider, capability } = {}) {
  return domain === 'image' && String(provider || '') !== '' && !isThreeDUpstream({ provider, capability });
}

/**
 * 显示为 2D 的卡被按 3D 拒绝时的原因说明（#1028）：卡片没带出 Provider。#1028 之前的前端根本没有 `data-provider`，
 * 那里的每张 2D 卡在没有声明时都会被拒；拒绝时把这一点写在最前面（记录会截断），不只给一句 3D 拒绝。
 */
export function unreadableProviderHint({ domain, provider } = {}) {
  if (domain !== 'image' || String(provider || '') !== '') return '';
  return 'this card shows 2D (data-domain image) but exposes no Provider (data-provider): the front end predates #1028 or the card '
    + 'had not matched its Offering, so it counts as 3D; run against a front end with #1028, or decide such a card by hand.';
}

/**
 * 批准一张批准卡是否要先有「真实 3D 调用」声明（#1020，AGENTS.md「上游接口与 Fake」）：批准 3D 卡才会真正发起 3D 生成，
 * 所以守卫放在批准的动作上，而不是命令入口。只有真实目标（live，或形态未知）上的「批准」且卡片不是明确的 2D（approvalCardIsTwoD）
 * 才要声明：读不出、不是 image、或 Provider 与能力是 3D 上游，一律按 3D 处理；拒绝不花钱；
 * fake 与 mixed 形态的 3D 走 fake。对话没有批准卡，不经过这里。
 */
export function needsDeclaration({ shape, decision, domain, provider, capability }) {
  if (decision !== 'approve') return false;
  if (shape === 'fake' || shape === 'mixed') return false;
  return !approvalCardIsTwoD({ domain, provider, capability });
}

/**
 * 对话栏里「点了就发起 3D、且不再出批准卡」的控件（#1020）：三视图卡的多视图 3D 与「转 3D」、上传多视角面板的确认、
 * 制作计划卡的批准与继续、资产清单的开始制作与继续、对话结果卡的「转 3D」「转高斯点云」，以及下面 bypassesCard 的重抽与重试。
 * 三视图卡的「继续生成」做的是 2D 视角，不在其中。ancestors 是按钮自己到对话栏的 data-testid 链。
 */
const THREE_D_STARTS = ['three-view-multiview', 'three-view-to-3d', 'studio-multiview-upload-confirm', 'studio-plan-approve',
  'studio-plan-continue', 'asset-list-run-start', 'asset-list-run-resume', 'chat-result-to3d', 'chat-result-to-splat'];

/**
 * 重抽（#242）与失败任务的重试（#665）不走批准卡：手工会话里第一次点击只拿到 awaiting_decision、按钮变成「确认」，第二次
 * 点击直接提交，所以手工方式下也要声明。3D 结果里的重抽是 3D（同一个 testid 在 2D 图片结果里是 2D，要看祖先）；重试看失败
 * 任务本身（taskStartsThreeD，调用方传 retryThreeD），没传按 3D 处理。
 */
export function bypassesCard(ancestors = [], retryThreeD = true) {
  if (ancestors.includes('chat-result-reroll') && ancestors.includes('chat-model-results')) return true;
  return ancestors.includes('chat-task-retry') && retryThreeD !== false;
}

export function startsThreeD(ancestors = [], retryThreeD = true) {
  if (ancestors.some((id) => THREE_D_STARTS.includes(id))) return true;
  return bypassesCard(ancestors, retryThreeD);
}

/** 一个任务是不是 3D 上游的调用：Offering 的 Provider 与能力按 isThreeDUpstream 判；没有任务或读不出 Offering 时按 3D 处理。 */
export function taskStartsThreeD(task) {
  const provider = String(task?.offering_id || task?.offeringId || '').split('/')[0];
  if (!task || !provider) return true;
  return isThreeDUpstream({ provider, capability: task.capability });
}

/**
 * 点这类控件前是否要先有声明：手工批准会话里每个付费步骤（2D 也算）都等批准卡（docs/product.md「批准方式」），点击只会
 * 备好一张卡，批准那一步另有守卫；会话不是手工（自动、审批的制作计划）时，用户这一点就是发起，之后没有卡，所以点击本身
 * 要声明。重抽与重试的确认不经批准卡，不论批准方式都要声明。读不出批准方式按非手工处理；fake 与 mixed 形态的 3D 走 fake，不拦。
 */
export function needsClickDeclaration({ shape, ancestors, mode, retryThreeD = true }) {
  if (shape === 'fake' || shape === 'mixed') return false;
  if (bypassesCard(ancestors, retryThreeD)) return true;
  return startsThreeD(ancestors, retryThreeD) && mode !== 'manual';
}

/**
 * 这次动作会不会发起一轮 Agent（#1020）：say 与 choose 一定会；click 点到「重新生成」（`chat-regenerate`）或选择卡的
 * 「确认」「用默认」（`chat-choice-confirm`、`chat-choice-default`，与 choose 是同一个动作）才算，读不出按钮（ancestors 为 null）
 * 按会处理。ancestors 是按钮自己到对话栏的 data-testid 链。
 */
const AGENT_TURN_STARTS = ['chat-regenerate', 'chat-choice-confirm', 'chat-choice-default'];
export function startsAgentTurn({ clickButton = false, ancestors = [] } = {}) {
  if (!clickButton) return true;
  if (!Array.isArray(ancestors)) return true;
  return ancestors.some((id) => AGENT_TURN_STARTS.includes(id));
}

/**
 * 发起 Agent 轮次前的批准方式检查（#1020）：Agent 在一轮里自己选 Offering、准备付费步骤，非手工方式下这些步骤（3D 也在内）
 * 不出批准卡就提交，批准卡上的声明守卫拦不到。所以真实目标上（不是 fake 或 mixed）会话必须是手工批准：init 设手工失败、
 * 读不出批准方式或读出的不是 manual，都在发起前拒绝。这是验收脚本（操作者工具）的守卫，不限制产品用户；fake、mixed 不拦。
 * status 是 GET 批准方式的 HTTP 状态（请求没发出去传 0）。返回拒绝原因（含改用手工方式的一步办法），空串表示放行。
 */
export function agentTurnRefusal({ shape, status, mode, initFailed = false }) {
  if (shape === 'fake' || shape === 'mixed') return '';
  let reason = '';
  if (initFailed) reason = 'init could not set this session to manual approval';
  else if (status !== 200) reason = `the session's approval mode cannot be read (HTTP ${status || 'no response'})`;
  else if (mode !== 'manual') reason = `the session's approval mode is "${mode || 'unknown'}", not manual`;
  if (!reason) return '';
  const fix = initFailed ? 'run init again for a new manual-approval session'
    : 'switch this session to manual approval (the approval-mode menu in the chat column), or run init for a new manual-approval session';
  return `${reason}; on a real target an Agent turn (say, choose, regenerate) must run in a manual-approval session so every paid step `
    + `waits for an approval card — ${fix}, then rerun`;
}

/** 命令行里的 `--live-issue` 与 `--live-register`（可重复，`--k v` 与 `--k=v` 都认），按 live_guard.py 的写法转交；没有值的不转。 */
export function declarationArguments(argv) {
  const out = [];
  for (let i = 0; i < argv.length; i += 1) {
    const match = /^--(live-issue|live-register)(?:=(.*))?$/.exec(argv[i]);
    if (!match) continue;
    let value = match[2];
    if (value === undefined && argv[i + 1] !== undefined && !String(argv[i + 1]).startsWith('--')) { value = argv[i + 1]; i += 1; }
    if (value) out.push(`--${match[1]}=${value}`);
  }
  return out;
}

/**
 * 批准前的声明检查：只复用 scripts/smoke/live_guard.py（`require` 子命令，口径与其他入口一致，不在这里重写校验）。
 * 环境变量 ART_AI_LIVE_ISSUE、ART_AI_LIVE_REGISTER 由守卫自己从 env 读。浏览器里的 Agent 选哪个 Offering 不可预知，
 * 所以不传 --provider：和 Agent 驱动的冒烟脚本一样，声明是前置门票，范围靠声明条目与人工控制。
 * 返回 { allowed, message }；守卫跑不起来（没有 python3 等）按拒绝处理。
 */
export function approvalGuard({ shape, decision, domain, provider, capability, argv, env, run = spawnSync, guard = GUARD }) {
  if (!needsDeclaration({ shape, decision, domain, provider, capability })) return { allowed: true, message: '' };
  const result = run('python3', [guard, 'require', ...declarationArguments(argv)], { encoding: 'utf8', env, timeout: 90000 });
  const text = `${result.stderr || ''}`.trim();
  if (result.error) return { allowed: false, message: `refusing to approve: the real 3D declaration guard cannot run (${result.error.message}); ${guard}` };
  if (result.status !== 0) return { allowed: false, message: text || 'refusing to approve: the real 3D declaration guard refused (no declaration)' };
  return { allowed: true, message: text };
}
