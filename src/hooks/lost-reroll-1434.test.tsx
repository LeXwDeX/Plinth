// @vitest-environment jsdom
import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../internal/catalog/default_catalog.json';
import { schemaText, type ProductSchema } from '@/lib/product-schema';
import { REROLL_REQUESTS_KEY } from '@/lib/workspace/reroll-request';
import type { TrackedTask } from '@/store/workspace-store';

const toasts = vi.hoisted(() => ({ success: vi.fn(), message: vi.fn(), error: vi.fn() }));
const state = vi.hoisted(() => ({ schema: undefined as unknown }));
const schema = defaultCatalog.application as unknown as ProductSchema;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({
  schema: state.schema, text: (key: string) => schemaText(state.schema as ProductSchema, key) }) }));
vi.mock('sonner', () => ({ toast: toasts }));

const task = { taskId: 't1', sessionId: 's1', capability: 'text-to-3d', prompt: 'p' } as TrackedTask;
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

/** The server's rule: one paid task per Idempotency-Key. */
let paid: Map<string, string>;
let lose: 'answer' | 'request' | null;
/** localStorage of the browser: it outlives the page. */
let disk: Map<string, string>;

/** Each click comes a second after the last one: the person has seen what the button says (#1441). */
let now = Date.now();

beforeEach(() => {
  vi.spyOn(Date, 'now').mockImplementation(() => now);
  state.schema = schema;
  paid = new Map(); lose = null; disk = new Map();
  vi.stubGlobal('localStorage', {
    getItem: (key: string) => disk.get(key) ?? null, setItem: (key: string, value: string) => { disk.set(key, value); },
    removeItem: (key: string) => { disk.delete(key); },
  });
  vi.stubGlobal('fetch', async (_: RequestInfo | URL, init?: RequestInit) => {
    const lost = lose;
    lose = null;
    if (lost === 'request') throw new TypeError('network');
    const key = new Headers(init?.headers).get('Idempotency-Key') ?? '';
    const replayed = paid.has(key);
    if (!replayed) paid.set(key, `new-${paid.size + 1}`);
    if (lost) throw new TypeError('network');
    return json(202, { status: 'submitted', task_id: paid.get(key), replayed });
  });
  Object.values(toasts).forEach((toast) => toast.mockReset());
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

/** A page load: nothing kept in memory survives it. */
async function load() {
  cleanup();
  vi.resetModules();
  const { useTaskReroll } = await import('./use-task-reroll');
  const { result } = renderHook(() => useTaskReroll());
  return { result, click: () => act(async () => { now += 1000; await result.current.rerollTask(task); }) };
}

describe('「再来一个」 whose answer was lost, after a reload (#1434)', () => {
  it('finds the task that was paid for instead of paying a second one, and one more click makes one more', async () => {
    lose = 'answer';
    await (await load()).click();
    expect(paid.size).toBe(1);

    const page = await load();
    await page.click();
    expect([...paid.values()]).toEqual(['new-1']);
    expect(toasts.success).toHaveBeenLastCalledWith(schemaText(schema, 'ui.workspace.tasks.reroll_found'));
    // The button is not taken away: the person may have meant one more.
    expect(page.result.current.rerolled.t1).toBeUndefined();
    await page.click();
    expect([...paid.values()]).toEqual(['new-1', 'new-2']);
    expect(toasts.success).toHaveBeenLastCalledWith(schemaText(schema, 'ui.workspace.tasks.reroll_started'));
    expect(page.result.current.rerolled.t1).toBe('new-2');
  });

  it('runs with one click when the lost request never arrived', async () => {
    lose = 'request';
    await (await load()).click();
    const page = await load();
    await page.click();
    expect(paid.size).toBe(1);
    expect(page.result.current.rerolled.t1).toBe('new-1');
  });

  it('is a new request after every answered one, also after a reload', async () => {
    for (let count = 1; count <= 3; count += 1) {
      await (await load()).click();
      expect(paid.size).toBe(count);
      expect(disk.has(REROLL_REQUESTS_KEY)).toBe(false);
    }
  });

  it('is a new request after the task it had made was deleted', async () => {
    lose = 'answer';
    const page = await load();
    await page.click();
    const deleted = [...paid.keys()][0];
    const answer = globalThis.fetch;
    vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => new Headers(init?.headers).get('Idempotency-Key') === deleted
      ? json(409, { code: 'reroll_task_deleted', detail: 'conflict' }) : answer(input, init));
    await page.click();
    expect(toasts.error).toHaveBeenLastCalledWith('conflict');
    await page.click();
    expect(page.result.current.rerolled.t1).toBe('new-2');
  });

  it('keeps the unanswered request of another tab when an older one is answered here', async () => {
    const stored = () => (JSON.parse(disk.get(REROLL_REQUESTS_KEY) ?? '[]') as Array<[string, string]>).find(([id]) => id === 't1')?.[1];
    const { forgetRerollRequest, rerollRequestKey } = await import('@/lib/workspace/reroll-request');
    rerollRequestKey('t1', () => 'older');
    disk.set(REROLL_REQUESTS_KEY, '[["t1","newer"]]');
    forgetRerollRequest('t1', 'older');
    expect(stored()).toBe('newer');
    expect(rerollRequestKey('t1', () => 'another')).toBe('newer');
    // Another card of this page confirms the older one now: the newer one still has no answer.
    forgetRerollRequest('t1', 'older');
    expect(rerollRequestKey('t1', () => 'another')).toBe('newer');
    forgetRerollRequest('t1', 'newer');
    expect(stored()).toBeUndefined();
  });

  it('works where storage is blocked, within the page', async () => {
    const blocked = () => { throw new Error('blocked'); };
    vi.stubGlobal('localStorage', { getItem: blocked, setItem: blocked, removeItem: blocked });
    const page = await load();
    lose = 'answer';
    await page.click();
    await page.click();
    expect(paid.size).toBe(1);
  });

  it('says the ordinary text with a custom Catalog that lacks the new one', async () => {
    const messages = Object.fromEntries(Object.entries(schema.content.messages).filter(([key]) => key !== 'ui.workspace.tasks.reroll_found'));
    state.schema = { ...schema, content: { ...schema.content, messages } };
    lose = 'answer';
    const page = await load();
    await page.click();
    await page.click();
    expect(toasts.success).toHaveBeenLastCalledWith(schemaText(schema, 'ui.workspace.tasks.reroll_started'));
  });
});
