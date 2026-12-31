// node --test scripts/acceptance/prod-long-run-lib.test.mjs（#633）
import assert from 'node:assert/strict';
import test from 'node:test';

import fs from 'node:fs';
import { agentTurnRefusal, approvalCardIsTwoD, approvalGuard, declarationArguments, isThreeDUpstream, minimumWaitMs, needsClickDeclaration, needsDeclaration, quoteOf, skillRowIndex, startsAgentTurn, startsThreeD, taskStartsThreeD, unreadableProviderHint } from './prod-long-run-lib.mjs';

test('skillRowIndex picks the row named 四视图, not the 三视图 row whose description mentions it', () => {
  const names = ['三视图', '四视图', '角色设定'];
  assert.equal(skillRowIndex(names, '四视图'), 1);
  assert.equal(skillRowIndex(names, '三视图'), 0);
  assert.equal(skillRowIndex([' 四视图 ', '三视图'], '四视图'), 0);
  // a row whose name starts with the wanted one, when none is equal
  assert.equal(skillRowIndex(['三视图', '四视图（含右侧）'], '四视图'), 1);
  // no substring fallback: 「视图」 is neither a name nor the start of one
  assert.equal(skillRowIndex(names, '视图'), -1);
  assert.equal(skillRowIndex(names, ''), -1);
});

test('quoteOf reads legacy credits and provider-native quotes', () => {
  assert.deepEqual(quoteOf('约 12 积分'), { amount: 12, unit: '积分' });
  assert.deepEqual(quoteOf('12'), { amount: 12, unit: '' });
  assert.deepEqual(quoteOf('已冻结估算：50 Tripo credits'), { amount: 50, unit: 'Tripo credits' });
  assert.deepEqual(quoteOf('Frozen estimate: 1,234.5 Meshy credits'), { amount: 1234.5, unit: 'Meshy credits' });
  assert.ok(Number.isNaN(quoteOf('已冻结估算：未知').amount));
  assert.ok(Number.isNaN(quoteOf('').amount));
});

test('minimumWaitMs waits longer after a clicked button or a chosen option', () => {
  assert.equal(minimumWaitMs({}), 4000);
  assert.equal(minimumWaitMs({ clickButton: '继续生成' }), 45000);
  assert.equal(minimumWaitMs({ choose: '正面' }), 45000);
  assert.equal(minimumWaitMs({ clickButton: '继续生成', 'min-wait': '90' }), 90000);
  assert.equal(minimumWaitMs({ 'min-wait': true }), 4000);
});

// #1020: approving a 3D approval card in a real target is the call that starts a real 3D generation; it needs the
// Issue declaration of scripts/smoke/live_guard.py (checked by that script, not here). 2D cards and fake or mixed
// targets are not asked.
test('needsDeclaration asks only for an approval of a card that is not positively 2D on a target with real 3D', () => {
  const card2D = { domain: 'image', provider: 'openai', capability: 'text-to-image' };
  assert.equal(needsDeclaration({ shape: 'live', decision: 'approve', domain: 'model', provider: 'tripo', capability: 'text-to-3d' }), true);
  // an unreadable or unknown kind is not known to be 2D: fail closed
  assert.equal(needsDeclaration({ shape: 'live', decision: 'approve', domain: '' }), true);
  assert.equal(needsDeclaration({ shape: 'live', decision: 'approve' }), true);
  assert.equal(needsDeclaration({ shape: 'unknown', decision: 'approve', ...card2D, domain: 'model' }), true);
  assert.equal(needsDeclaration({ shape: 'live', decision: 'approve', ...card2D }), false);
  assert.equal(needsDeclaration({ shape: 'live', decision: 'deny', domain: 'model' }), false);
  assert.equal(needsDeclaration({ shape: 'fake', decision: 'approve', domain: 'model' }), false);
  assert.equal(needsDeclaration({ shape: 'mixed', decision: 'approve', domain: 'model' }), false);
});

// #1028: the card's data-domain comes from the front end's model_processing_capabilities and marks some 3D upstream steps
// `image`; the Provider and capability the card exposes settle it, with the same rule as the 3D ledger and the guards.
test('approvalCardIsTwoD is the 3D ledger rule on the card Provider and capability, not data-domain alone (#1028)', () => {
  // the gaps of #1028: cards the front end marks image that are still real 3D Provider calls
  for (const [provider, capability] of [['tripo', 'image-to-multiview'], ['tripo', 'edit-multiview'], ['meshy', 'repair-printability'], ['meshy', 'creative-lab-prototype']]) {
    assert.equal(approvalCardIsTwoD({ domain: 'image', provider, capability }), false, `${provider} ${capability}`);
    assert.equal(needsDeclaration({ shape: 'live', decision: 'approve', domain: 'image', provider, capability }), true, `${provider} ${capability}`);
  }
  // 2D cards stay free, including the 2D picture steps of the 3D Providers and background removal
  for (const [provider, capability] of [['meshy', 'text-to-image'], ['meshy', 'image-to-image'], ['openai', 'text-to-image'], ['gemini', 'image-to-image'],
    ['jimeng', 'text-to-image'], ['matting', 'background-removal']]) {
    assert.equal(approvalCardIsTwoD({ domain: 'image', provider, capability }), true, `${provider} ${capability}`);
    assert.equal(needsDeclaration({ shape: 'live', decision: 'approve', domain: 'image', provider, capability }), false, `${provider} ${capability}`);
  }
  // a Provider that cannot be read is not known to be 2D, even when the card says image
  assert.equal(approvalCardIsTwoD({ domain: 'image', provider: '', capability: 'text-to-image' }), false);
  assert.equal(approvalCardIsTwoD({ domain: 'image', capability: 'text-to-image' }), false);
  // a card the front end marks 3D keeps needing the declaration whatever its Provider says
  assert.equal(approvalCardIsTwoD({ domain: 'model', provider: 'openai', capability: 'text-to-image' }), false);
  assert.equal(approvalCardIsTwoD({ domain: 'model', provider: 'local', capability: 'format-conversion' }), false);
  // names compare as written in the Schema, lower case
  assert.equal(approvalCardIsTwoD({ domain: 'image', provider: 'Tripo', capability: 'image-to-multiview' }), false);
});

test('isThreeDUpstream: a 3D Provider and a capability that is not its 2D picture step', () => {
  assert.equal(isThreeDUpstream({ provider: 'meshy', capability: 'repair-printability' }), true);
  assert.equal(isThreeDUpstream({ provider: 'tripo', capability: 'image-to-multiview' }), true);
  assert.equal(isThreeDUpstream({ provider: 'hyper3d', capability: 'text-to-3d' }), true);
  assert.equal(isThreeDUpstream({ provider: 'meshy', capability: 'text-to-image' }), false);
  assert.equal(isThreeDUpstream({ provider: 'local', capability: 'format-conversion' }), false);
  assert.equal(isThreeDUpstream({ provider: '', capability: 'text-to-3d' }), false);
});

// The lists live in three places (this lib, live_guard.py, the catalog); a change in one must show up in the others.
test('the 3D Provider and 2D capability lists match live_guard.py, and the catalog Offerings classify as the 3D ledger does (#1028)', () => {
  const guard = fs.readFileSync(new URL('../smoke/live_guard.py', import.meta.url), 'utf8');
  const listOf = (name) => (guard.match(new RegExp(`^${name} = \\(([^)]*)\\)`, 'm')) || [, ''])[1].match(/"([^"]+)"/g)?.map((item) => item.slice(1, -1)) ?? [];
  assert.deepEqual(listOf('THREE_D_PROVIDERS'), ['meshy', 'tripo', 'hyper3d']);
  assert.deepEqual(listOf('TWO_D_CAPABILITIES'), ['text-to-image', 'image-to-image']);
  for (const provider of listOf('THREE_D_PROVIDERS')) assert.equal(isThreeDUpstream({ provider, capability: 'text-to-3d' }), true, provider);
  for (const capability of listOf('TWO_D_CAPABILITIES')) assert.equal(isThreeDUpstream({ provider: 'meshy', capability }), false, capability);

  const catalog = JSON.parse(fs.readFileSync(new URL('../../internal/catalog/default_catalog.json', import.meta.url), 'utf8'));
  const known2D = new Set(['gemini', 'jimeng', 'openai', 'bailian', 'matting', 'local']); // providers that are not 3D upstreams
  for (const offering of catalog.offerings) {
    const { provider_id: provider, capability, id } = offering;
    const threeD = isThreeDUpstream({ provider, capability });
    assert.ok(listOf('THREE_D_PROVIDERS').includes(provider) || known2D.has(provider), `${id}: provider ${provider} is neither a 3D Provider of the guards nor a known non-3D one; classify it`);
    // whatever data-domain the front end shows, the Offering's card needs the declaration exactly when it is a 3D upstream call
    assert.equal(approvalCardIsTwoD({ domain: 'image', provider, capability }), !threeD, id);
  }
});

// #1028: on a front end before #1028 no card has data-provider, so every 2D card is refused; the refusal says why.
test('unreadableProviderHint explains a 2D-looking card refused for want of a Provider, and only that card', () => {
  assert.match(unreadableProviderHint({ domain: 'image', provider: '' }), /no Provider.*predates #1028/);
  assert.match(unreadableProviderHint({ domain: 'image' }), /predates #1028/);
  assert.equal(unreadableProviderHint({ domain: 'image', provider: 'tripo' }), '');
  assert.equal(unreadableProviderHint({ domain: 'model', provider: '' }), '');
  assert.equal(unreadableProviderHint({ domain: '', provider: '' }), '');
});

test('declarationArguments carries the Issue and every register entry from the command line', () => {
  assert.deepEqual(declarationArguments(['say', '--live', '--live-issue', '1020', '--live-register', 'a/b', '--live-register=c/d', '--text', 'x']),
    ['--live-issue=1020', '--live-register=a/b', '--live-register=c/d']);
  assert.deepEqual(declarationArguments(['approve', '--max-credits', '9']), []);
  // a flag without a value stays out; the guard then reports the missing declaration
  assert.deepEqual(declarationArguments(['approve', '--live-issue']), []);
  assert.deepEqual(declarationArguments(['approve', '--live-issue', '--live-register', 'a/b']), ['--live-register=a/b']);
});

const live3D = { shape: 'live', decision: 'approve', domain: 'model', provider: 'tripo', capability: 'text-to-3d', argv: ['approve', '--live', '--live-issue', '1020', '--live-register', 'tripo-v3/p-series-face-limit'], env: {} };

test('approvalGuard runs the shared guard for a 3D approval and passes its refusal on', () => {
  const calls = [];
  const refuse = (command, commandArgs) => { calls.push([command, commandArgs]); return { status: 2, stderr: 'refusing to run: a real 3D call needs a declaration. next step: declare it\n' }; };
  const result = approvalGuard({ ...live3D, run: refuse });
  assert.equal(result.allowed, false);
  assert.match(result.message, /needs a declaration/);
  assert.equal(calls.length, 1);
  assert.equal(calls[0][0], 'python3');
  const [script, verb, ...rest] = calls[0][1];
  assert.match(script, /scripts[\\/]smoke[\\/]live_guard\.py$/);
  assert.equal(verb, 'require');
  assert.deepEqual(rest, ['--live-issue=1020', '--live-register=tripo-v3/p-series-face-limit']);

  const pass = approvalGuard({ ...live3D, run: () => ({ status: 0, stdout: 'declared in Issue #1020: x\n', stderr: '# real 3D declaration: Issue #1020, x\n' }) });
  assert.equal(pass.allowed, true);
  assert.match(pass.message, /real 3D declaration/);
});

test('approvalGuard does not call the guard for 2D cards, denials, or targets without real 3D', () => {
  const never = () => { throw new Error('the guard must not run'); };
  for (const given of [{ domain: 'image', provider: 'openai', capability: 'text-to-image' }, { decision: 'deny' }, { shape: 'fake' }, { shape: 'mixed' }]) {
    const result = approvalGuard({ ...live3D, ...given, run: never });
    assert.equal(result.allowed, true, JSON.stringify(given));
  }
});

test('approvalGuard refuses when the guard cannot run', () => {
  const missing = approvalGuard({ ...live3D, run: () => ({ error: new Error('spawn python3 ENOENT'), status: null }) });
  assert.equal(missing.allowed, false);
  assert.match(missing.message, /python3|guard/);
  const silent = approvalGuard({ ...live3D, run: () => ({ status: 1, stderr: '' }) });
  assert.equal(silent.allowed, false);
  assert.match(silent.message, /declaration/);
});

// The real guard, no stand-in: without an Issue it refuses before it reads anything (no gh, no network).
test('the real guard refuses an approval with no declaration and names the next step', () => {
  const env = { ...process.env };
  delete env.ART_AI_LIVE_ISSUE;
  delete env.ART_AI_LIVE_REGISTER;
  const result = approvalGuard({ shape: 'live', decision: 'approve', domain: 'model', argv: ['approve', '--live'], env });
  assert.equal(result.allowed, false);
  assert.match(result.message, /real 3D call needs a declaration/);
  assert.match(result.message, /next step/);
  // a 2D card on the same command line goes through without a declaration
  assert.equal(approvalGuard({ shape: 'live', decision: 'approve', domain: 'image', provider: 'openai', capability: 'text-to-image', argv: ['approve', '--live'], env }).allowed, true);
  // #1028: a Tripo multiview card (data-domain image) is a 3D Provider call and is refused the same way
  const multiview = approvalGuard({ shape: 'live', decision: 'approve', domain: 'image', provider: 'tripo', capability: 'image-to-multiview', argv: ['approve', '--live'], env });
  assert.equal(multiview.allowed, false);
  assert.match(multiview.message, /real 3D call needs a declaration/);
});

// #1020: the buttons of the chat column. In a manual session every paid step, 2D included, waits on an approval card
// (docs/product.md 「批准方式」: strict approval), so a click only prepares a card and the approval is guarded. In a session
// that is not manual (automatic, or review mode with its production plan), the user's own click on a control that starts
// 3D is the start: no card follows, so the click itself needs the declaration. The three-view 「继续生成」 starts 2D
// views, which are the 2D exception, and is not one of these.
test('startsThreeD names the chat-column controls that start 3D without an approval card of their own', () => {
  for (const id of ['three-view-multiview', 'three-view-to-3d', 'studio-multiview-upload-confirm', 'studio-plan-approve', 'studio-plan-continue',
    'asset-list-run-start', 'asset-list-run-resume', 'chat-result-to3d', 'chat-result-to-splat', 'chat-task-retry']) {
    assert.equal(startsThreeD([id, 'studio-chat-column']), true, id);
  }
  // a re-roll is 3D only inside a 3D result; the 2D picture result's re-roll is not
  assert.equal(startsThreeD(['chat-result-reroll', 'chat-model-results', 'studio-chat-column']), true);
  assert.equal(startsThreeD(['chat-result-reroll', 'chat-image-result', 'studio-chat-column']), false);
  assert.equal(startsThreeD(['three-view-start-remaining', 'studio-chat-column']), false);
  assert.equal(startsThreeD(['studio-approval-approve']), false);
  assert.equal(startsThreeD([]), false);
});

test('needsClickDeclaration asks for a 3D-starting click only in a session that is not manual, on a target with real 3D', () => {
  const three = ['three-view-to-3d', 'studio-chat-column'];
  assert.equal(needsClickDeclaration({ shape: 'live', ancestors: three, mode: 'auto' }), true);
  assert.equal(needsClickDeclaration({ shape: 'live', ancestors: ['studio-plan-approve'], mode: 'budget' }), true);
  // the mode could not be read: fail closed
  assert.equal(needsClickDeclaration({ shape: 'unknown', ancestors: three, mode: '' }), true);
  assert.equal(needsClickDeclaration({ shape: 'live', ancestors: three }), true);
  // manual: the click prepares an approval card, whose approval is guarded
  assert.equal(needsClickDeclaration({ shape: 'live', ancestors: three, mode: 'manual' }), false);
  // 2D controls, fake and mixed targets are never asked
  assert.equal(needsClickDeclaration({ shape: 'live', ancestors: ['three-view-start-remaining'], mode: 'auto' }), false);
  assert.equal(needsClickDeclaration({ shape: 'fake', ancestors: three, mode: 'auto' }), false);
  assert.equal(needsClickDeclaration({ shape: 'mixed', ancestors: three, mode: 'auto' }), false);
});

// A re-roll (#242) and a failed task's retry (#665) answer awaiting_decision in a manual session and the second click
// submits without an approval card, so a 3D one is asked in every mode; a 2D retry is not.
test('needsClickDeclaration asks for a 3D re-roll or retry even in a manual session', () => {
  const reroll = ['chat-result-reroll', 'chat-model-results', 'studio-chat-column'];
  const retry = ['chat-task-retry', 'chat-task-failure', 'chat-task-cards', 'studio-chat-column'];
  assert.equal(needsClickDeclaration({ shape: 'live', ancestors: reroll, mode: 'manual' }), true);
  assert.equal(needsClickDeclaration({ shape: 'live', ancestors: retry, mode: 'manual' }), true);
  assert.equal(needsClickDeclaration({ shape: 'live', ancestors: retry, mode: 'manual', retryThreeD: false }), false);
  assert.equal(needsClickDeclaration({ shape: 'live', ancestors: retry, mode: 'auto', retryThreeD: false }), false);
  assert.equal(needsClickDeclaration({ shape: 'live', ancestors: ['chat-result-reroll', 'chat-image-result'], mode: 'manual' }), false);
  assert.equal(needsClickDeclaration({ shape: 'fake', ancestors: reroll, mode: 'manual' }), false);
  assert.equal(needsClickDeclaration({ shape: 'mixed', ancestors: retry, mode: 'auto' }), false);
});

test('taskStartsThreeD reads the Offering Provider and capability, and treats an unknown task as 3D', () => {
  assert.equal(taskStartsThreeD({ offering_id: 'tripo/v3.1/image-to-model', capability: 'image-to-3d' }), true);
  assert.equal(taskStartsThreeD({ offering_id: 'meshy/nano-banana-3/text-to-image', capability: 'text-to-image' }), false);
  assert.equal(taskStartsThreeD({ offering_id: 'openai/gpt-image-2/text-to-image', capability: 'text-to-image' }), false);
  assert.equal(taskStartsThreeD({ offering_id: 'matting/x/background-removal', capability: 'background-removal' }), false);
  assert.equal(taskStartsThreeD({ offering_id: 'tripo/v3.1/image-to-multiview', capability: 'image-to-multiview' }), true);
  assert.equal(taskStartsThreeD({ offering_id: 'meshy/processing/repair-printability', capability: 'repair-printability' }), true);
  assert.equal(taskStartsThreeD(undefined), true);
  assert.equal(taskStartsThreeD({ capability: 'text-to-image' }), true);
});

// #1020: on a real target an Agent turn (say, choose, 「重新生成」) only runs in a manual-approval session, where every paid
// step the Agent prepares waits for an approval card (and a 3D card's approval is guarded); fake and mixed are not checked.
test('startsAgentTurn: say and choose always, a click only on 「重新生成」, a choice card answer or an unreadable button', () => {
  assert.equal(startsAgentTurn({}), true);
  assert.equal(startsAgentTurn({ clickButton: false }), true);
  assert.equal(startsAgentTurn({ clickButton: true, ancestors: ['chat-regenerate', 'chat-message', 'studio-chat-column'] }), true);
  assert.equal(startsAgentTurn({ clickButton: true, ancestors: null }), true);
  // the choice card's 「确认」 and 「用默认」 buttons answer the card like `choose`: the Agent turn goes on
  assert.equal(startsAgentTurn({ clickButton: true, ancestors: ['chat-choice-confirm', 'chat-choice-card', 'studio-chat-column'] }), true);
  assert.equal(startsAgentTurn({ clickButton: true, ancestors: ['chat-choice-default', 'chat-choice-card', 'studio-chat-column'] }), true);
  assert.equal(startsAgentTurn({ clickButton: true, ancestors: [] }), false);
  assert.equal(startsAgentTurn({ clickButton: true, ancestors: ['three-view-continue', 'studio-chat-column'] }), false);
  assert.equal(startsAgentTurn({ clickButton: true, ancestors: ['chat-result-reroll', 'chat-model-results'] }), false);
});

test('agentTurnRefusal refuses a turn on a real target unless the session reads manual', () => {
  assert.equal(agentTurnRefusal({ shape: 'live', status: 200, mode: 'manual' }), '');
  assert.equal(agentTurnRefusal({ shape: 'unknown', status: 200, mode: 'manual' }), '');
  const auto = agentTurnRefusal({ shape: 'live', status: 200, mode: 'auto' });
  assert.match(auto, /approval mode is "auto", not manual/);
  assert.match(auto, /switch this session to manual approval/);
  assert.match(agentTurnRefusal({ shape: 'unknown', status: 200, mode: 'review' }), /"review", not manual/);
  assert.match(agentTurnRefusal({ shape: 'live', status: 200, mode: '' }), /"unknown", not manual/);
  assert.match(agentTurnRefusal({ shape: 'live', status: 404, mode: '' }), /cannot be read \(HTTP 404\)/);
  assert.match(agentTurnRefusal({ shape: 'live', status: 0, mode: '' }), /cannot be read \(HTTP no response\)/);
  // init could not set manual: refused even when the mode now reads manual; the fix is a new session
  const failed = agentTurnRefusal({ shape: 'live', status: 200, mode: 'manual', initFailed: true });
  assert.match(failed, /init could not set this session to manual approval/);
  assert.match(failed, /run init again for a new manual-approval session/);
});

test('agentTurnRefusal does not check fake or mixed targets', () => {
  for (const shape of ['fake', 'mixed']) {
    assert.equal(agentTurnRefusal({ shape, status: 200, mode: 'auto' }), '');
    assert.equal(agentTurnRefusal({ shape, status: 0, mode: '', initFailed: true }), '');
  }
});
