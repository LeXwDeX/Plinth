import assert from 'node:assert/strict';
import { test } from 'node:test';

process.env.BASE = 'http://127.0.0.1:18765';
const { helpers, pastRateLimit } = await import('./lib.mjs');

const answer = (status, retryAfter, body = {}) => ({
  status: () => status, headers: () => (retryAfter === undefined ? {} : { 'retry-after': retryAfter }), json: async () => body,
});
const replay = (answers) => { const calls = []; return { calls, request: async () => { calls.push(1); return answers[Math.min(calls.length, answers.length) - 1]; } }; };
const waits = () => { const list = []; return { list, pause: async (ms) => { list.push(ms); } }; };

// #1106: one refused session creation used to stop the script.
test('waits what Retry-After says and tries again', async () => {
  const { calls, request } = replay([answer(429, '60'), answer(429), answer(201)]);
  const { list, pause } = waits();
  assert.equal((await pastRateLimit(request, { pause })).status(), 201);
  assert.equal(calls.length, 3);
  assert.deepEqual(list, [61000, 31000]);
});

test('gives up after a bounded number of tries and never waits longer than 65 seconds', async () => {
  const { calls, request } = replay([answer(429, '3600')]);
  const { list, pause } = waits();
  assert.equal((await pastRateLimit(request, { pause })).status(), 429);
  assert.equal(calls.length, 4);
  assert.deepEqual(list, [65000, 65000, 65000]);
});

test('any other answer comes back at once', async () => {
  for (const status of [200, 400, 409, 500]) {
    const { calls, request } = replay([answer(status)]);
    assert.equal((await pastRateLimit(request, { pause: () => assert.fail('waited') })).status(), status);
    assert.equal(calls.length, 1);
  }
});

test('the scripts create sessions through it', async () => {
  const answers = [answer(429, '0.001'), answer(201, undefined, { id: 's1' })];
  const sent = [];
  const ctx = { request: { fetch: async (url, options) => { sent.push([options.method, url]); return answers[sent.length - 1]; } } };
  const { api } = helpers(ctx, null, null);
  assert.deepEqual(await api('POST', '/api/chat/sessions', { title: 't' }), [201, { id: 's1' }]);
  assert.deepEqual(sent, Array(2).fill(['POST', `${process.env.BASE}/api/chat/sessions`]));
});
