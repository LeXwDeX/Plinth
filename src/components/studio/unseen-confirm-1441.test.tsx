// @vitest-environment jsdom
import React from 'react';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { schemaText, type ProductSchema } from '@/lib/product-schema';

const schema = defaultCatalog.application as unknown as ProductSchema;
const text = (key: string) => schemaText(schema, key);
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema, text: (key: string) => schemaText(schema, key) }) }));
vi.mock('@/hooks/use-three-views', () => ({ useThreeViews: () => ({ groups: [] }) }));
vi.mock('@/hooks/use-asset-url-rewriter', () => ({
  useAssetURLRewriter: () => ({ proxyAssetUrl: (url: string) => url, previewAssetUrl: (url: string) => url }),
}));
vi.mock('@/lib/workspace/task-read', async (original) => ({ ...await original<object>(), refreshFailedTasks: vi.fn() }));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), message: vi.fn(), error: vi.fn(), info: vi.fn() } }));

import { ImageResultCard, ModelResultCard } from '@/components/chat/result-card';
import { useTaskRetryStore } from '@/hooks/use-task-retry';
import { useChatStore } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';
import { TaskDrawer } from './task-center';
import { TaskStatusCards } from './task-status-cards';

const json = (body: unknown, status = 202) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
let asked = 0;
let paid = 0;
let refuse = false;
let replayed = false;
let now = Date.now();

/** A task of its own per case: the pause is kept per task. */
let count = 0;
function track(state: 'SUCCEEDED' | 'RUNNING' | 'FAILED', outlook = false, taskId = `task-${(count += 1)}`): string {
  useWorkspaceStore.setState({ trackedTasks: [{
    taskId, sessionId: 's1', capability: 'text-to-image', prompt: 'p', state, terminal: state !== 'RUNNING', progress: 100, updatedAt: 1, createdAt: 1, downloadables: [],
    ...(state === 'FAILED' ? { failure: {
      class: 'provider_unavailable', detail: 'x', retryable: true, userRetryable: true, ambiguous: false,
      ...(outlook ? { retryOutlook: { sourceTaskId: taskId, retry: 'allowed', refetchable: false, chargesAgain: true } } : {}),
    } } : {}),
  } as unknown as TrackedTask] });
  return taskId;
}

beforeEach(() => {
  asked = 0; paid = 0; refuse = false; replayed = false;
  vi.spyOn(Date, 'now').mockImplementation(() => now);
  window.matchMedia ??= ((query: string) => ({ matches: false, media: query, addEventListener: () => undefined, removeEventListener: () => undefined })) as unknown as typeof window.matchMedia;
  useTaskRetryStore.setState({ retrying: {}, awaiting: {}, retried: {}, refetched: {} });
  useChatStore.setState({ activeSessionId: 's1' });
  useStudioStore.setState({ taskDrawerOpen: true, resultDetail: null });
  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (/\/(retry|reroll)$/.test(url)) {
      asked += 1;
      if (replayed) return json({ status: 'submitted', task_id: `new-${asked}`, replayed: true });
      return json({ status: 'awaiting_decision', prepared_input_id: `p${asked}`, request_id: `r${asked}`, idempotency_key: `k${asked}`, price_changed: true, estimated_credits: 90 });
    }
    if (url.includes('/grants/')) return json({}, 200);
    if (init?.method === 'POST') {
      if (refuse) return json({ detail: 'changed' }, 409);
      paid += 1;
      return json({ task_id: `paid-${paid}` });
    }
    return json({ tasks: [], providers: [] }, 200);
  });
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const picture = (taskId: string) => ({ image: { url: `/api/v1/tasks/${taskId}/assets/a`, taskId }, index: 0 });
/** The chat announces the failure of a task it saw running. */
function watchFail(outlook = false) {
  const taskId = track('RUNNING');
  render(<TaskStatusCards part="failed" />);
  act(() => { track('FAILED', outlook, taskId); });
}

const places: Array<[string, string, () => void]> = [
  ['再来一个 on a picture', 'chat-result-reroll', () => {
    const taskId = track('SUCCEEDED');
    render(<ImageResultCard candidates={[picture(taskId)] as never} attachments={[]} sessionId="s1" onPreview={() => {}} labelPrefix="" />);
  }],
  ['再来一个 on a model', 'chat-result-reroll', () => { render(<ModelResultCard taskId={track('SUCCEEDED')} result={null} cover={null} sessionId="s1" />); }],
  ['重试 on the failure card', 'chat-task-retry', () => watchFail()],
  ['重试 in the task center', 'workspace-task-retry', () => { track('FAILED'); render(<TaskDrawer />); }],
  ['重试 of a charged task', 'chat-task-retry', () => watchFail(true)],
];

/** A click `after` milliseconds later; `detail` is the browser's click count, 0 for a key. */
const press = (button: string, after: number, detail: number) => act(async () => {
  now += after;
  fireEvent.click(screen.getByTestId(button), { detail });
});

describe.each(places)('a press right after the button became the confirmation: %s (#1441)', (_name, button, open) => {
  it.each([
    ['a double click', [[80, 2]]],
    ['a slow double click', [[700, 2]]],
    ['a double tap, which carries no count', [[80, 1]]],
    ['Enter pressed twice and then held', [[80, 0], [450, 0], [450, 0], [33, 0]]],
  ])('%s confirms nothing, one press after a look does', async (_kind, presses) => {
    open();
    await press(button, 1000, 1);
    expect(asked).toBe(1);
    for (const [after, detail] of presses) await press(button, after, detail);
    expect([asked, paid]).toEqual([1, 0]);
    await press(button, 500, 1);
    expect([asked, paid]).toEqual([1, 1]);
  });

  it('asks for no new price either when the confirmation was refused under the double click', async () => {
    refuse = true;
    open();
    await press(button, 1000, 1);
    await press(button, 1000, 1);
    await press(button, 80, 2);
    expect(asked).toBe(1);
    await press(button, 1000, 1);
    expect([asked, paid]).toEqual([2, 0]);
  });
});

it('does not order one more under a double click that found the earlier one (#1441)', async () => {
  replayed = true;
  places[0][2]();
  await press('chat-result-reroll', 1000, 1);
  await press('chat-result-reroll', 80, 2);
  expect(asked).toBe(1);
  expect(screen.getByTestId('chat-result-reroll').textContent).toBe(text('ui.workspace.tasks.reroll'));
  await press('chat-result-reroll', 600, 1);
  expect(asked).toBe(2);
});
