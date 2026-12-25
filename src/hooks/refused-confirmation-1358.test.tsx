// @vitest-environment jsdom
import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../internal/catalog/default_catalog.json';
import { schemaText, type ProductSchema } from '@/lib/product-schema';
import { confirmRerollLabel } from '@/lib/workspace/task-reroll';
import { awaitingPriceText, parseRetryOutcome } from '@/lib/workspace/task-retry';
import type { TrackedTask } from '@/store/workspace-store';

const schema = defaultCatalog.application as unknown as ProductSchema;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema, text: (key: string) => schemaText(schema, key) }) }));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), message: vi.fn(), error: vi.fn() } }));
vi.mock('@/lib/workspace/task-read', () => ({ refreshFailedTasks: vi.fn() }));

import { useTaskReroll } from './use-task-reroll';
import { useTaskRetry } from './use-task-retry';

const task = { taskId: 't1', sessionId: 's1', capability: 'text-to-3d', prompt: 'p' } as TrackedTask;
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
let asked: Array<{ url: string; key: string | null }> = [];
let submits: Array<string | null> = [];

/** Each click comes a second after the last one: the person has seen what the button says (#1441). */
let now = Date.now();

beforeEach(() => {
  vi.spyOn(Date, 'now').mockImplementation(() => now);
  asked = []; submits = [];
  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const key = new Headers(init?.headers).get('Idempotency-Key');
    if (/\/(retry|reroll)$/.test(url)) {
      asked.push({ url, key });
      const n = asked.length;
      return json(202, { status: 'awaiting_decision', prepared_input_id: `p${n}`, request_id: `r${n}`, idempotency_key: `k${n}` });
    }
    if (url.includes('/grants/')) return json(200, {});
    submits.push(key);
    // The first input was frozen before the release: the server refuses it.
    return key === 'k1' ? json(409, { detail: 'changed' }) : json(202, { task_id: 'new-task' });
  });
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

// #1358: a confirmation the server refuses is asked for again, instead of confirming the same old input for ever.
describe('a refused confirmation', () => {
  it('is prepared again by the next click on 重试', async () => {
    const { result } = renderHook(() => useTaskRetry());
    for (let click = 0; click < 4; click += 1) await act(async () => { now += 1000; await result.current.retryTask(task); });
    expect(submits).toEqual(['k1', 'k2']);
    expect(result.current.retried.t1).toBe('new-task');
  });
  it('is prepared again by the next click on 再来一个, as the same request', async () => {
    const { result } = renderHook(() => useTaskReroll());
    for (let click = 0; click < 4; click += 1) await act(async () => { now += 1000; await result.current.rerollTask(task); });
    expect(submits).toEqual(['k1', 'k2']);
    // The same client key: a first submission that did go through is found again, not paid twice.
    expect(asked).toHaveLength(2);
    expect(asked[1].key).toBe(asked[0].key);
    expect(result.current.rerolled.t1).toBe('new-task');
  });
  it('asks as a new request once the person declined the earlier one, but not while it is still in progress', async () => {
    const seen: Array<string | null> = [];
    const answers = [
      json(202, { status: 'awaiting_decision', prepared_input_id: 'p1', request_id: 'r1', idempotency_key: 'k1' }),
      json(409, { code: 'reroll_in_progress', detail: 'busy' }),
      json(409, { code: 'reroll_declined', detail: 'declined' }),
      json(202, { status: 'awaiting_decision', prepared_input_id: 'p2', request_id: 'r2', idempotency_key: 'k2' }),
    ];
    vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
      if (!String(input).endsWith('/reroll')) return json(409, { detail: 'refused' });
      seen.push(new Headers(init?.headers).get('Idempotency-Key'));
      return answers[seen.length - 1];
    });
    const { result } = renderHook(() => useTaskReroll());
    for (let click = 0; click < 5; click += 1) await act(async () => { now += 1000; await result.current.rerollTask(task); });
    expect(seen).toHaveLength(4);
    expect(seen[1]).toBe(seen[0]);
    expect(seen[2]).toBe(seen[0]);
    expect(seen[3]).not.toBe(seen[0]);
  });
  it('asks again with the same key when the first answer was lost, also from a card drawn anew', async () => {
    const seen: Array<string | null> = [];
    vi.stubGlobal('fetch', async (_: RequestInfo | URL, init?: RequestInit) => {
      seen.push(new Headers(init?.headers).get('Idempotency-Key'));
      if (seen.length === 1) throw new TypeError('network');
      return json(202, { status: 'submitted', task_id: `new-${seen.length}` });
    });
    const lost = { ...task, taskId: 'lost' } as TrackedTask;
    const first = renderHook(() => useTaskReroll());
    await act(async () => { await first.result.current.rerollTask(lost); });
    first.unmount();
    const { result } = renderHook(() => useTaskReroll());
    await act(async () => { await result.current.rerollTask(lost); });
    expect(seen[0]).toBeTruthy();
    expect(seen[1]).toBe(seen[0]);
    expect(result.current.rerolled.lost).toBe('new-2');
    // Its task started: one more is a new request.
    await act(async () => { await result.current.rerollTask(lost); });
    expect(seen[2]).not.toBe(seen[0]);
  });
  it('keeps the price the next click pays', async () => {
    const quote = { version: 1, unit: 'meshy.credit', unit_label: 'Meshy credits', base_amount: '40', extra_amount: '0', total_amount: '40' };
    let sent = 0;
    vi.stubGlobal('fetch', async () => {
      sent += 1;
      return json(202, { status: 'awaiting_decision', prepared_input_id: 'p', request_id: 'r', idempotency_key: 'k', price_changed: true, native_quote: quote });
    });
    const reroll = renderHook(() => useTaskReroll());
    await act(async () => { await reroll.result.current.rerollTask({ ...task, taskId: 'price-1' } as TrackedTask); });
    const retry = renderHook(() => useTaskRetry());
    await act(async () => { await retry.result.current.retryTask({ ...task, taskId: 'price-2' } as TrackedTask); });
    expect(sent).toBe(2);
    expect(reroll.result.current.awaiting['price-1'].price).toMatchObject({ changed: true, nativeQuote: { total_amount: '40' } });
    expect(confirmRerollLabel(schema, reroll.result.current.awaiting['price-1'].price)).toBe('确认再来一个 · 40 Meshy credits');
    expect(awaitingPriceText(schema, 'ui.workspace.tasks.retry_awaiting', retry.result.current.awaiting['price-2'].price))
      .toContain('价格已变，现价：40 Meshy credits。');
  });
  it('words credits, and still names the price without the optional texts', () => {
    const outcome = parseRetryOutcome({ status: 'awaiting_decision', prepared_input_id: 'p', request_id: 'r', idempotency_key: 'k', price_changed: true, estimated_credits: 9 });
    const price = outcome?.status === 'awaiting_decision' ? outcome.price : undefined;
    expect(awaitingPriceText(schema, 'ui.workspace.tasks.retry_awaiting', price)).toContain('价格已变，现价：9 积分。');
    const messages = Object.fromEntries(Object.entries(schema.content.messages).filter(([key]) => !key.startsWith('ui.workspace.tasks.price_')));
    const older = { ...schema, content: { ...schema.content, messages } } as ProductSchema;
    expect(awaitingPriceText(older, 'ui.workspace.tasks.retry_awaiting', price)).toMatch(/^9 /);
    expect(awaitingPriceText(schema, 'ui.workspace.tasks.retry_awaiting', undefined)).toBe(schemaText(schema, 'ui.workspace.tasks.retry_awaiting'));
  });
});
