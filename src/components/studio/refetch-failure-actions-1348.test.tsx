// @vitest-environment jsdom
import React from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { schemaText, type ProductSchema } from '@/lib/product-schema';

const context = vi.hoisted(() => ({ schema: null as unknown }));
const schema = defaultCatalog.application as unknown as ProductSchema;
context.schema = schema;
const text = (key: string) => schemaText(context.schema as ProductSchema, key);
vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema: context.schema, text: (key: string) => schemaText(context.schema as ProductSchema, key) }),
}));
vi.mock('sonner', () => ({ toast: { success: vi.fn(), message: vi.fn(), error: vi.fn(), info: vi.fn() } }));

import { TaskDrawer } from './task-center';
import { TaskStatusCards } from './task-status-cards';
import { projectNativeTaskDetail } from '@/lib/workspace/task-projection';
import { useTaskRetryStore } from '@/hooks/use-task-retry';
import { useChatStore } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

const NATIVE = { unit: 'meshy_credit', unit_label: 'Meshy credits', amount: '5' };
const requests: Array<{ method: string; url: string }> = [];
const posts = () => requests.filter((request) => request.method === 'POST').map((request) => request.url);
let answers: Record<string, () => Response> = {};
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

/** The refetch Task as the server publishes it, seen running first so the chat announces its failure. */
function show(refetch: Record<string, unknown> | null, failure: Record<string, unknown> = {}) {
  const base = { id: 'refetch-1', capability: 'model-format-conversion', session_id: 's1', progress: 0, assets: [], resources: [] };
  useWorkspaceStore.getState().registerTask({ taskId: 'refetch-1', sessionId: 's1', capability: 'model-format-conversion', prompt: '', progressMaximum: 100, autoPreview: false });
  const view = render(<><TaskStatusCards part="failed" /><TaskDrawer /></>);
  const projection = projectNativeTaskDetail({
    ...base, state: 'FAILED',
    failure: { class: 'integrity_failure', detail: 'x', retryable: true, user_retryable: refetch?.retry === 'allowed' || !refetch, ambiguous: false, ...(refetch ? { refetch } : {}), ...failure },
  }, schema.task_states, 100);
  if (!projection) throw new Error('projection');
  act(() => useWorkspaceStore.getState().applyTaskDetail('refetch-1', projection, 's1'));
  return view;
}
const outlook = (patch: Record<string, unknown>) => ({ source_task_id: 'source-1', refetchable: false, retry: 'allowed', ...patch });
const places = ['chat-task', 'workspace-task'];

beforeEach(() => {
  context.schema = schema;
  requests.length = 0;
  answers = {};
  useWorkspaceStore.setState({ trackedTasks: [] as TrackedTask[] });
  useTaskRetryStore.setState({ retrying: {}, awaiting: {}, retried: {}, refetched: {} });
  useChatStore.setState({ activeSessionId: 's1' });
  useStudioStore.setState({ taskDrawerOpen: true, resultDetail: null });
  window.matchMedia ??= ((query: string) => ({ matches: false, media: query, addEventListener: () => undefined, removeEventListener: () => undefined })) as unknown as typeof window.matchMedia;
  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    requests.push({ method: init?.method ?? 'GET', url });
    return (answers[url] ?? (() => json(404, {})))();
  });
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe('a failed free refetch in the chat and the task center (#1348)', () => {
  it('leaves an ordinary failure as it was', () => {
    show(null);
    for (const place of places) {
      expect(screen.getByTestId(`${place}-retry`).textContent).toBe(text('ui.workspace.tasks.retry'));
      expect(screen.queryByTestId(`${place}-refetch-actions`)).toBeNull();
    }
  });

  it('says before the click that a standalone retry charges again', async () => {
    show(outlook({ charges_again: true, charged_amount: NATIVE }));
    for (const place of places) {
      const actions = screen.getByTestId(`${place}-refetch-actions`);
      expect(actions.textContent).toMatch(/上次已扣 .+，但交付失败。/);
      expect(screen.getByTestId(`${place}-retry`).textContent).toBe(text('ui.workspace.model_formats.retry_charged'));
      expect(screen.queryByTestId(`${place}-refetch`)).toBeNull();
    }
    expect(posts()).toEqual([]);
    answers['/api/v1/tasks/refetch-1/retry'] = () => json(202, { status: 'submitted', task_id: 'paid-1' });
    await act(async () => { fireEvent.click(screen.getByTestId('chat-task-retry')); });
    expect(posts()).toEqual(['/api/v1/tasks/refetch-1/retry']);
    for (const place of places) expect(screen.queryByTestId(`${place}-retry`)).toBeNull();
  });

  it('does not claim a charge for a free step', () => {
    show(outlook({}));
    for (const place of places) expect(screen.getByTestId(`${place}-retry`).textContent).toBe(text('ui.workspace.tasks.retry'));
  });

  it('offers the free refetch first while it is still open, and hides the paid retry once it runs', async () => {
    show(outlook({ refetchable: true, charges_again: true, charged_amount: NATIVE }));
    for (const place of places) {
      const buttons = [...screen.getByTestId(`${place}-refetch-actions`).querySelectorAll('button')].map((button) => button.textContent);
      expect(buttons).toEqual([text('ui.workspace.model_formats.refetch'), text('ui.workspace.model_formats.retry_charged')]);
    }
    answers['/api/v1/tasks/source-1/refetch'] = () => json(202, { task_id: 'refetch-2', refetch: { source_task_id: 'source-1', eligible: true, refetch_task_id: 'refetch-2' } });
    await act(async () => { fireEvent.click(screen.getByTestId('workspace-task-refetch')); });
    expect(posts()).toEqual(['/api/v1/tasks/source-1/refetch']);
    expect(useWorkspaceStore.getState().trackedTasks.map((task) => task.taskId)).toContain('refetch-2');
    for (const place of places) expect(screen.queryByTestId(`${place}-refetch-actions`)).toBeNull();
    // It fails as well: its own cards offer the next step, the first one's stay put away.
    const again = projectNativeTaskDetail({
      id: 'refetch-2', capability: 'model-format-conversion', session_id: 's1', progress: 0, assets: [], resources: [], state: 'FAILED',
      failure: { class: 'integrity_failure', detail: 'x', retryable: true, user_retryable: true, ambiguous: false, refetch: outlook({ refetchable: true, charges_again: true }) },
    }, schema.task_states, 100);
    if (!again) throw new Error('projection');
    act(() => useWorkspaceStore.getState().applyTaskDetail('refetch-2', again, 's1'));
    for (const place of places) expect(screen.getAllByTestId(`${place}-retry`)).toHaveLength(1);
    expect(screen.getByTestId('chat-task-retry').closest('[data-task-id]')?.getAttribute('data-task-id')).toBe('refetch-2');
  });

  it('leads a conversion of a plan to the formats of its model, without a retry that would be refused', async () => {
    show(outlook({ retry: 'plan_step', plan_id: 'plan-1', conversion: true, charged_amount: NATIVE }));
    for (const place of places) {
      expect(screen.queryByTestId(`${place}-retry`)).toBeNull();
      expect(screen.getByTestId(`${place}-refetch-actions`).textContent).toContain(text('ui.task.refetch.plan_step'));
      expect(screen.getByTestId(`${place}-refetch-open`).textContent).toBe(text('ui.workspace.model_formats.title'));
    }
    answers['/api/v1/processing-plans/plan-1'] = () => json(200, { id: 'plan-1', source_task_id: 'model-1', source_asset_id: 'asset-1', state: 'FAILED', version: 1, steps: [] });
    await act(async () => { fireEvent.click(screen.getByTestId('chat-task-refetch-open')); });
    await waitFor(() => expect(useStudioStore.getState().resultDetail?.taskId).toBe('model-1'));
    expect(posts()).toEqual([]);
  });

  it('stages the model of any other plan step and opens the processing tab', async () => {
    show(outlook({ retry: 'plan_step', plan_id: 'plan-1' }));
    expect(screen.getByTestId('chat-task-refetch-open').textContent).toBe(text('ui.workspace.processing.open'));
    answers['/api/v1/processing-plans/plan-1'] = () => json(200, { id: 'plan-1', source_task_id: 'model-1', source_asset_id: 'asset-1', state: 'FAILED', version: 1, steps: [] });
    answers['/api/v1/tasks/model-1'] = () => json(200, {
      id: 'model-1', session_id: 's1', capability: 'text-to-3d', state: 'SUCCEEDED', progress: 100, resources: [],
      assets: [{ id: 'asset-1', task_id: 'model-1', role: 'model', variant: 'glb', ordinal: 0, media_type: 'model/gltf-binary', size: 1, url: '/api/v1/assets/asset-1/content', delivery_profile: '', format: 'glb' }],
    });
    await act(async () => { fireEvent.click(screen.getByTestId('chat-task-refetch-open')); });
    await waitFor(() => expect(useWorkspaceStore.getState().currentObject).toMatchObject({ taskId: 'model-1', assetId: 'asset-1', kind: 'model' }));
    expect(useStudioStore.getState()).toMatchObject({ panelTab3d: 'process', taskDrawerOpen: false, resultDetail: null });
  });

  it('opens the source when its step belongs to another flow or its plan cannot be read', async () => {
    show(outlook({ retry: 'plan_step' }));
    expect(screen.getByTestId('chat-task-refetch-open').textContent).toBe(schema.task_history.asset_recovery?.open_source_task);
    await act(async () => { fireEvent.click(screen.getByTestId('chat-task-refetch-open')); });
    expect(useStudioStore.getState().resultDetail?.taskId).toBe('source-1');
  });

  it('opens the delivered result instead of paying again', async () => {
    show(outlook({ retry: 'delivered', result_task_id: 'refetch-0' }));
    for (const place of places) {
      expect(screen.queryByTestId(`${place}-retry`)).toBeNull();
      expect(screen.getByTestId(`${place}-refetch-actions`).textContent).toContain(text('ui.task.refetch.succeeded'));
    }
    await act(async () => { fireEvent.click(screen.getByTestId('workspace-task-refetch-open')); });
    expect(useStudioStore.getState().resultDetail?.taskId).toBe('refetch-0');
    expect(posts()).toEqual([]);
  });

  it('still leads on with an older custom Catalog that has no text for the plan step', () => {
    const older = structuredClone(schema);
    delete older.content.messages['ui.task.refetch.plan_step'];
    context.schema = older;
    show(outlook({ retry: 'plan_step', plan_id: 'plan-1', conversion: true }));
    expect(screen.getByTestId('chat-task-refetch-open').textContent).toBe(text('ui.workspace.model_formats.title'));
    expect(screen.queryByTestId('chat-task-refetch-note')).toBeNull();
  });
});
