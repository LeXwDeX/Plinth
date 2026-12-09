// node --test scripts/acceptance/prod-long-run-lib.test.mjs（#633）
import assert from 'node:assert/strict';
import test from 'node:test';

import { approvalGuard, declarationArguments, minimumWaitMs, needsDeclaration, quoteOf, skillRowIndex } from './prod-long-run-lib.mjs';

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
  assert.equal(needsDeclaration({ shape: 'live', decision: 'approve', domain: 'model' }), true);
  // an unreadable or unknown kind is not known to be 2D: fail closed
  assert.equal(needsDeclaration({ shape: 'live', decision: 'approve', domain: '' }), true);
  assert.equal(needsDeclaration({ shape: 'live', decision: 'approve' }), true);
  assert.equal(needsDeclaration({ shape: 'unknown', decision: 'approve', domain: 'model' }), true);
  assert.equal(needsDeclaration({ shape: 'live', decision: 'approve', domain: 'image' }), false);
  assert.equal(needsDeclaration({ shape: 'live', decision: 'deny', domain: 'model' }), false);
  assert.equal(needsDeclaration({ shape: 'fake', decision: 'approve', domain: 'model' }), false);
  assert.equal(needsDeclaration({ shape: 'mixed', decision: 'approve', domain: 'model' }), false);
});

test('declarationArguments carries the Issue and every register entry from the command line', () => {
  assert.deepEqual(declarationArguments(['say', '--live', '--live-issue', '1020', '--live-register', 'a/b', '--live-register=c/d', '--text', 'x']),
    ['--live-issue=1020', '--live-register=a/b', '--live-register=c/d']);
  assert.deepEqual(declarationArguments(['approve', '--max-credits', '9']), []);
  // a flag without a value stays out; the guard then reports the missing declaration
  assert.deepEqual(declarationArguments(['approve', '--live-issue']), []);
  assert.deepEqual(declarationArguments(['approve', '--live-issue', '--live-register', 'a/b']), ['--live-register=a/b']);
});

const live3D = { shape: 'live', decision: 'approve', domain: 'model', argv: ['approve', '--live', '--live-issue', '1020', '--live-register', 'tripo-v3/p-series-face-limit'], env: {} };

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
  for (const given of [{ domain: 'image' }, { decision: 'deny' }, { shape: 'fake' }, { shape: 'mixed' }]) {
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
  assert.equal(approvalGuard({ shape: 'live', decision: 'approve', domain: 'image', argv: ['approve', '--live'], env }).allowed, true);
});
