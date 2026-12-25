// @vitest-environment jsdom
import React from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { schemaText, type ProductSchema } from '@/lib/product-schema';

const context = vi.hoisted(() => ({ schema: null as unknown }));
const schema = structuredClone(defaultCatalog.application) as unknown as ProductSchema;
schema.runtime.frontend.task_polling_interval_milliseconds = 20;
context.schema = schema;
const text = (key: string) => schemaText(schema, key);
vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema: context.schema, text: (key: string) => schemaText(context.schema as ProductSchema, key) }),
}));
vi.mock('@/hooks/use-three-views', () => ({ useThreeViews: () => ({ groups: [] }) }));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), message: vi.fn(), error: vi.fn(), info: vi.fn() } }));

import { startRefetch } from '@/lib/workspace/task-refetch';
import { TaskDrawer } from './task-center';
import { TaskStatusCards } from './task-status-cards';
import { useTaskTracker } from '@/hooks/use-task-tracker';
import { useTaskRetryStore } from '@/hooks/use-task-retry';
import { useChatStore } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

const NATIVE = { unit: 'meshy_credit', unit_label: 'Meshy credits', amount: '5' };
const places = ['chat-task', 'workspace-task'];
const json = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
const requests: string[] = [];
let source: Record<string, unknown>;
let posted: () => Response = () => json({});

const base = { id: 'source-1', capability: 'model-format-conversion', session_id: 's1', progress: 0, assets: [], resources: [] };
const failed = (outlook: Record<string, unknown>) => ({
  ...base, state: 'FAILED',
  failure: {
    class: 'integrity_failure', detail: 'x', retryable: true, user_retryable: outlook.retry === 'allowed', ambiguous: false,
    retry_outlook: { source_task_id: 'source-1', refetchable: true, charged_amount: NATIVE, ...outlook },
  },
});
const refetching = failed({ retry: 'refetching', refetch_task_id: 'refetch-1' });

function Page() {
  useTaskTracker();
  return <><TaskStatusCards part="failed" /><TaskDrawer /></>;
}

/** The page after a reload: the source ended long ago and nothing in the page remembers the refetch. */
async function open() {
  useWorkspaceStore.getState().registerTask({ taskId: 'source-1', sessionId: 's1', capability: 'model-format-conversion', prompt: '', progressMaximum: 100, autoPreview: false });
  render(<Page />);
  for (const place of places) await waitFor(() => expect(screen.getByTestId(`${place}-retry-actions`)).toBeTruthy());
}

/** The clock of the page runs ahead of the real one: a retry just asked for takes no press for a moment (#1441). */
const realNow = Date.now;
let ahead = 0;

beforeEach(() => {
  ahead += 1000;
  vi.spyOn(Date, 'now').mockImplementation(() => realNow() + ahead);
  requests.length = 0;
  useWorkspaceStore.setState({ trackedTasks: [] as TrackedTask[] });
  useTaskRetryStore.setState({ retrying: {}, awaiting: {}, retried: {}, refetched: {} });
  useChatStore.setState({ activeSessionId: 's1' });
  useStudioStore.setState({ taskDrawerOpen: true, resultDetail: null });
  window.matchMedia ??= ((query: string) => ({ matches: false, media: query, addEventListener: () => undefined, removeEventListener: () => undefined })) as unknown as typeof window.matchMedia;
  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
    requests.push(`${init?.method ?? 'GET'} ${String(input)}`);
    if (init?.method === 'POST') return posted();
    return String(input) === '/api/v1/tasks/source-1' ? json(source) : json({ tasks: [] });
  });
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

describe('the source card while its free refetch runs, after a reload (#1356)', () => {
  it('says that the result is being fetched and offers no paid retry', async () => {
    source = refetching;
    await open();
    for (const place of places) {
      const actions = screen.getByTestId(`${place}-retry-actions`);
      expect(actions.textContent).toContain(text('ui.task.refetch.in_progress'));
      expect(actions.textContent).toMatch(/上次已扣 .+，但交付失败。/);
      expect(screen.queryByTestId(`${place}-retry`)).toBeNull();
      expect(screen.queryByTestId(`${place}-refetch`)).toBeNull();
      expect(screen.getByTestId(`${place}-refetch-open`).textContent).toBe(text('ui.task.refetch.open'));
    }
    fireEvent.click(screen.getByTestId('chat-task-refetch-open'));
    expect(useStudioStore.getState().resultDetail?.taskId).toBe('refetch-1');
    expect(requests.filter((request) => request.startsWith('POST'))).toEqual([]);
  });

  it('puts the paid retry away when the refetch starts outside of the card', async () => {
    source = failed({ retry: 'allowed', charges_again: true });
    await open();
    for (const place of places) await waitFor(() => expect(screen.getByTestId(`${place}-retry`)).toBeTruthy());
    source = refetching;
    posted = () => json({ task_id: 'refetch-1', refetch: { source_task_id: 'source-1', eligible: true, refetch_task_id: 'refetch-1' } });
    await act(async () => { await startRefetch(schema, 'source-1'); });
    for (const place of places) {
      await waitFor(() => expect(screen.getByTestId(`${place}-retry-actions`).textContent).toContain(text('ui.task.refetch.in_progress')));
      expect(screen.queryByTestId(`${place}-retry`)).toBeNull();
    }
  });

  it('shows the running refetch once the server refused the paid retry for it', async () => {
    source = failed({ retry: 'allowed', charges_again: true });
    await open();
    await waitFor(() => expect(screen.getByTestId('chat-task-retry')).toBeTruthy());
    source = refetching;
    posted = () => new Response(JSON.stringify({ code: 'task_not_retryable', detail: text('ui.task.refetch.in_progress') }), { status: 409 });
    await act(async () => { fireEvent.click(screen.getByTestId('chat-task-retry')); });
    for (const place of places) {
      await waitFor(() => expect(screen.getByTestId(`${place}-retry-actions`).textContent).toContain(text('ui.task.refetch.in_progress')));
      expect(screen.queryByTestId(`${place}-retry`)).toBeNull();
    }
  });

  it('shows the running refetch once the confirmation of a waiting paid retry was refused for it', async () => {
    source = failed({ retry: 'allowed', charges_again: true });
    await open();
    await waitFor(() => expect(screen.getByTestId('chat-task-retry')).toBeTruthy());
    posted = () => json({ status: 'awaiting_decision', prepared_input_id: 'p1', request_id: 'g1', idempotency_key: 'retry-1' });
    await act(async () => { fireEvent.click(screen.getByTestId('chat-task-retry')); });
    await waitFor(() => expect(screen.getByTestId('chat-task-retry').textContent).toContain(text('ui.workspace.tasks.retry_confirm')));
    ahead += 1000; // the person has read the confirmation (#1441)
    source = refetching;
    posted = () => new Response(JSON.stringify({ code: 'task_not_retryable', detail: text('ui.task.refetch.in_progress') }), { status: 409 });
    await act(async () => { fireEvent.click(screen.getByTestId('chat-task-retry')); });
    for (const place of places) {
      await waitFor(() => expect(screen.getByTestId(`${place}-retry-actions`).textContent).toContain(text('ui.task.refetch.in_progress')));
      expect(screen.queryByTestId(`${place}-retry`)).toBeNull();
    }
  });

  it('gives the actions back once the refetch failed or was canceled, and stops reading the source', async () => {
    source = refetching;
    await open();
    source = failed({ retry: 'allowed', charges_again: true });
    for (const place of places) {
      await waitFor(() => expect(screen.getByTestId(`${place}-retry`).textContent).toBe(text('ui.workspace.model_formats.retry_charged')));
      expect(screen.getByTestId(`${place}-refetch`)).toBeTruthy();
    }
    const reads = requests.length;
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 120)); });
    expect(requests.length).toBe(reads);
  });

  it('leads to the result once the refetch delivered', async () => {
    source = refetching;
    await open();
    source = failed({ retry: 'delivered', refetchable: false, result_task_id: 'refetch-1' });
    for (const place of places) {
      await waitFor(() => expect(screen.getByTestId(`${place}-retry-actions`).textContent).toContain(text('ui.task.refetch.succeeded')));
      expect(screen.queryByTestId(`${place}-retry`)).toBeNull();
    }
  });

  it('asks for no confirmation of a waiting paid retry once the refetch delivered', async () => {
    source = failed({ retry: 'allowed', charges_again: true });
    await open();
    await waitFor(() => expect(screen.getByTestId('chat-task-retry')).toBeTruthy());
    posted = () => json({ status: 'awaiting_decision', prepared_input_id: 'p1', request_id: 'g1', idempotency_key: 'retry-1', price_changed: true, estimated_credits: 9 });
    await act(async () => { fireEvent.click(screen.getByTestId('chat-task-retry')); });
    await waitFor(() => expect(screen.getByTestId('chat-task-retry-actions').textContent).toContain(text('ui.workspace.tasks.retry_awaiting')));
    expect(screen.getByTestId('chat-task-retry-actions').textContent).toContain('价格已变，现价：9 积分。'); // #1358
    source = failed({ retry: 'delivered', refetchable: false, result_task_id: 'refetch-1' });
    posted = () => json({ task_id: 'refetch-1', refetch: { source_task_id: 'source-1', eligible: false, reason: 'delivered', refetch_task_id: 'refetch-1' } });
    await act(async () => { await startRefetch(schema, 'source-1'); });
    for (const place of places) {
      await waitFor(() => expect(screen.getByTestId(`${place}-retry-actions`).textContent).toContain(text('ui.task.refetch.succeeded')));
      expect(screen.getByTestId(`${place}-retry-actions`).textContent).not.toContain(text('ui.workspace.tasks.retry_awaiting'));
    }
  });

  it('is no failure any more once the refetch completed the source itself', async () => {
    source = refetching;
    await open();
    source = { ...base, state: 'SUCCEEDED', progress: 100 };
    for (const place of places) await waitFor(() => expect(screen.queryByTestId(`${place}-retry-actions`)).toBeNull());
    expect(screen.queryByTestId('chat-task-failure')).toBeNull();
  });
});
