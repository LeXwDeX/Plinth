// @vitest-environment jsdom
import React from 'react';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ProcessingPlan } from '@/lib/workspace/processing-plan';
import { useStudioStore } from '@/store/studio-store';
import { ModelProcessingPanel } from './model-processing-panel';

const mock = vi.hoisted(() => ({ plans: [] as unknown[], fetchPlans: null as null | ((route: string) => Promise<unknown>), reload: vi.fn() }));
const messages: Record<string, string> = defaultCatalog.application.content.messages;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application }) }));
vi.mock('@/store/chat-store', () => ({ useChatStore: (select: (state: object) => unknown) => select({ activeSessionId: 'session', sessions: [], sessionListRevision: 0 }) }));
vi.mock('@/hooks/use-model-processing-capabilities', () => ({ useModelProcessingCapabilities: () => ({
  available: [], offerings: { remesh: [{ id: 'remesh', capability: 'remesh', revision: 'v2', available: true, estimated_credits: 12, credits_metered: true }] },
  refresh: async () => ({ remesh: [{ id: 'remesh', capability: 'remesh', revision: 'v2', available: true }] }),
}) }));
vi.mock('swr', () => ({ default: (key: string | unknown[], fetcher: (route: string) => Promise<unknown>) => {
  if (Array.isArray(key)) return { data: { id: 'source', session_id: 'session', provider_id: 'meshy', state: 'SUCCEEDED', assets: [{ id: 'asset', kind: 'model' }] } };
  if (key?.startsWith('/api/v1/processing-plans')) mock.fetchPlans = fetcher;
  return { data: mock.plans, mutate: mock.reload };
} }));

const plan = (id: string, state: string, retryable: boolean, source = 'source'): ProcessingPlan => ({ id, source_task_id: source, source_asset_id: 'asset', state, version: 3,
  failure: state === 'FAILED' ? 'plan_task_failed' : undefined,
  steps: [{ capability: 'remesh', offering_id: 'remesh', revision: 'v2', state, retryable, task_id: `${id}-task`, ...(state === 'FAILED' ? { failure: 'plan_task_failed' } : {}) }] });
const selection = { kind: 'model' as const, taskId: 'source', assetId: 'asset', url: '/model.glb', sessionId: 'session' };
const fetched = vi.fn();
const open = (id: string, taskId = 'source') => useStudioStore.getState().showProcessPlan({ id, taskId, assetId: 'asset' });

beforeEach(() => {
  mock.reload.mockReset();
  fetched.mockReset();
  vi.stubGlobal('fetch', fetched);
  useStudioStore.setState({ processPreset: null, processPlan: null, stageParts: null });
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

describe('the 加工 panel opened from a step of an earlier plan (#1355)', () => {
  it('shows that plan and retries it, not the newest one', async () => {
    mock.plans = [plan('new', 'SUCCEEDED', false), plan('old', 'FAILED', true)];
    fetched.mockResolvedValue({ ok: true, json: async () => ({}) });
    open('old');
    render(<ModelProcessingPanel selection={selection} />);
    expect(screen.getByTestId('processing-plan-step-0').dataset.state).toBe('FAILED');
    expect(screen.queryByTestId('processing-plan-superseded')).toBeNull();
    await act(async () => { fireEvent.click(screen.getByText(new RegExp(messages['ui.workspace.processing.plan_retry']))); });
    expect(fetched).toHaveBeenCalledExactlyOnceWith('/api/v1/processing-plans/old/retry', expect.objectContaining({ method: 'POST' }));
  });

  it('says that a later plan replaced one that cannot go on, and leads to it', () => {
    mock.plans = [plan('new', 'RUNNING', false), plan('old', 'FAILED', false)];
    open('old');
    render(<ModelProcessingPanel selection={selection} />);
    expect(screen.getByTestId('processing-plan-superseded').textContent).toContain(messages['ui.workspace.processing.plan_superseded']);
    fireEvent.click(screen.getByText(messages['ui.workspace.processing.plan_show_latest']));
    expect(screen.getByTestId('processing-plan-step-0').dataset.state).toBe('RUNNING');
    expect(screen.queryByTestId('processing-plan-superseded')).toBeNull();
  });

  it('shows the newest plan when it is opened any other way, for another model, or again', () => {
    mock.plans = [plan('new', 'SUCCEEDED', false), plan('old', 'FAILED', true), plan('other', 'FAILED', true, 'another')];
    const state = () => screen.getByTestId('processing-plan-step-0').dataset.state;
    const first = render(<ModelProcessingPanel selection={selection} />);
    expect(state()).toBe('SUCCEEDED');
    act(() => open('old')); // the panel is already open
    expect(state()).toBe('FAILED');
    first.unmount();
    const second = render(<ModelProcessingPanel selection={selection} />);
    expect(state()).toBe('SUCCEEDED');
    second.unmount();
    open('other', 'another');
    render(<ModelProcessingPanel selection={selection} />);
    expect(state()).toBe('SUCCEEDED');
  });

  it('reads a plan the bounded list no longer names', async () => {
    mock.plans = [plan('new', 'SUCCEEDED', false)];
    open('old');
    render(<ModelProcessingPanel selection={selection} />);
    expect(mock.reload).toHaveBeenCalled();
    fetched.mockImplementation(async (url: string) => ({ ok: true, json: async () => (url.endsWith('/old') ? plan('old', 'FAILED', true) : { plans: mock.plans }) }));
    const read = await mock.fetchPlans!('/api/v1/processing-plans?session_id=session') as ProcessingPlan[];
    expect(read.map((item) => item.id)).toEqual(['new', 'old']);
  });

  it('keeps the opened plan when reading it again fails, and drops it only when it is gone', async () => {
    mock.plans = [plan('new', 'SUCCEEDED', false)];
    open('old');
    render(<ModelProcessingPanel selection={selection} />);
    let status = 200;
    fetched.mockImplementation(async (url: string) => (url.endsWith('/old')
      ? { ok: status === 200, status, json: async () => plan('old', 'FAILED', true) } : { ok: true, status: 200, json: async () => ({ plans: mock.plans }) }));
    const read = async () => (await mock.fetchPlans!('/api/v1/processing-plans?session_id=session') as ProcessingPlan[]).map((item) => item.id);
    expect(await read()).toEqual(['new', 'old']);
    status = 503;
    expect(await read()).toEqual(['new', 'old']);
    status = 404;
    expect(await read()).toEqual(['new']);
  });

  it('keeps an opened plan that leaves the list while reading it alone fails (#1458)', async () => {
    mock.plans = [plan('new', 'SUCCEEDED', false), plan('old', 'FAILED', true)];
    open('old');
    render(<ModelProcessingPanel selection={selection} />);
    fetched.mockImplementation(async (url: string) => (url.endsWith('/old') ? { ok: false, status: 503 } : { ok: true, status: 200, json: async () => ({ plans: mock.plans }) }));
    const read = async () => (await mock.fetchPlans!('/api/v1/processing-plans?session_id=session') as ProcessingPlan[]).map((item) => item.id);
    expect(await read()).toEqual(['new', 'old']);
    mock.plans = [plan('new', 'SUCCEEDED', false)];
    expect(await read()).toEqual(['new', 'old']);
  });

  it('shows the plan that waits, not a later conversion of the platform (#1455)', () => {
    const waiting: ProcessingPlan = { ...plan('own', 'PAUSED', false), failure: 'plan_consent_required', origin: 'browser', steps: [{
      ...plan('own', 'PAUSED', false).steps[0], failure: 'plan_consent_required', resumable: true, prepared_input_id: 'input', plan_step_id: '0:0' }] };
    mock.plans = [{ ...plan('auto', 'SUCCEEDED', false), origin: 'delivery' }, waiting];
    render(<ModelProcessingPanel selection={selection} />);
    expect(screen.getByTestId('processing-plan-step-0').dataset.state).toBe('PAUSED');
    expect(screen.getByText(new RegExp(messages['ui.workspace.processing.plan_prepare_step']))).toBeTruthy();
    expect(screen.queryByText(messages['ui.workspace.processing.plan_show_latest'])).toBeNull();
  });

  it('ends a plan whose service is off and frees the model (#1432)', async () => {
    const off: ProcessingPlan = { ...plan('own', 'PAUSED', false), failure: 'plan_offering_unavailable', steps: [{
      capability: 'gone', offering_id: 'gone', revision: 'v2', state: 'PAUSED', resumable: true, failure: 'plan_offering_unavailable' }] };
    const ended = { ...off, state: 'FAILED', version: 4, failure: 'plan_ended', steps: [{ ...off.steps[0], state: 'FAILED', resumable: false, failure: 'plan_ended' }] };
    mock.plans = [off];
    fetched.mockResolvedValue({ ok: true, json: async () => ended });
    const { rerender } = render(<ModelProcessingPanel selection={selection} />);
    await act(async () => { fireEvent.click(screen.getByText(messages['ui.workspace.processing.plan_end'])); });
    expect(fetched).toHaveBeenCalledExactlyOnceWith('/api/v1/processing-plans/own/resume', expect.objectContaining({ method: 'POST' }));
    expect(JSON.parse(fetched.mock.calls[0][1].body).end_plan).toBe(true);
    mock.plans = [ended];
    rerender(<ModelProcessingPanel selection={{ ...selection }} />);
    expect(screen.getByTestId('processing-plan-failure').textContent).toContain(messages['ui.unavailable.reason.processing.plan_ended']);
    expect(screen.queryByText(messages['ui.workspace.processing.plan_end'])).toBeNull();
  });

  it('ends a plan stopped by a failed check before a later paid step, and shows why the server refuses (#1490)', async () => {
    const [first] = plan('own', 'PAUSED', false).steps;
    const stopped: ProcessingPlan = { ...plan('own', 'PAUSED', false), failure: 'plan_checkpoint_failed', steps: [
      { ...first, state: 'SUCCEEDED', failure: 'plan_checkpoint_failed', resumable: false, checkpoint: { state: 'failed', results: [] } },
      { capability: 'retexture', offering_id: 'later', revision: 'v1', state: 'PENDING' }] };
    mock.plans = [stopped];
    render(<ModelProcessingPanel selection={selection} />);
    expect(screen.getByText(messages['ui.workspace.processing.plan_continue_checkpoint'])).toBeTruthy();
    mock.reload.mockResolvedValue(undefined);
    fetched.mockResolvedValue({ ok: false, status: 409, json: async () => ({ detail: 'the server says why' }) });
    await act(async () => { fireEvent.click(screen.getByText(messages['ui.workspace.processing.plan_end'])); });
    expect(JSON.parse(fetched.mock.calls[0][1].body).end_plan).toBe(true);
    expect(screen.getByRole('alert').textContent).toContain('the server says why');
  });

  it('keeps showing the plan it ended, not a later conversion, and drops an earlier refusal to continue (#1432)', async () => {
    const paused: ProcessingPlan = { ...plan('own', 'PAUSED', false), failure: 'plan_submit_unknown', origin: 'browser', steps: [{
      ...plan('own', 'PAUSED', false).steps[0], task_id: undefined, failure: 'plan_submit_unknown', resumable: true }] };
    const ended: ProcessingPlan = { ...paused, state: 'FAILED', version: 4, failure: 'plan_ended_unverified', steps: [{ ...paused.steps[0], state: 'FAILED', resumable: false, failure: 'plan_ended_unverified' }] };
    mock.plans = [{ ...plan('auto', 'SUCCEEDED', false), origin: 'delivery' }, paused];
    mock.reload.mockImplementation(async (update?: (plans: unknown[]) => unknown[]) => { if (update) mock.plans = update(mock.plans); });
    render(<ModelProcessingPanel selection={selection} />);
    fetched.mockResolvedValueOnce({ ok: false, status: 409, json: async () => ({ detail: 'cannot continue' }) });
    await act(async () => { fireEvent.click(screen.getByText(messages['ui.workspace.processing.plan_reconcile'])); });
    expect(screen.getByRole('alert').textContent).toContain('cannot continue');
    fetched.mockResolvedValue({ ok: true, json: async () => ended });
    await act(async () => { fireEvent.click(screen.getByText(messages['ui.workspace.processing.plan_end'])); });
    expect(screen.getByTestId('processing-plan-step-0').dataset.state).toBe('FAILED');
    expect(screen.getByTestId('processing-plan-failure').textContent).toContain(messages['ui.unavailable.reason.processing.plan_ended_unverified']);
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('asks once for a plan that is gone, not with every poll, and again when a card asks for it again (#1441)', async () => {
    mock.plans = [plan('new', 'SUCCEEDED', false)];
    open('old');
    render(<ModelProcessingPanel selection={selection} />);
    fetched.mockImplementation(async (url: string) => (url.endsWith('/old') ? { ok: false, status: 404 } : { ok: true, status: 200, json: async () => ({ plans: mock.plans }) }));
    const poll = () => act(async () => { await mock.fetchPlans!('/api/v1/processing-plans?session_id=session'); });
    const asked = () => fetched.mock.calls.filter(([url]) => String(url).endsWith('/old')).length;
    for (let count = 0; count < 3; count += 1) await poll();
    expect(asked()).toBe(1);
    expect(screen.getByTestId('processing-plan-step-0').dataset.state).toBe('SUCCEEDED');
    act(() => open('old'));
    for (let count = 0; count < 3; count += 1) await poll();
    expect(asked()).toBe(2);
  });

  it('does not continue at a price that took the place of the retry under a double click (#1441)', async () => {
    const at = (state: 'FAILED' | 'PAUSED', credits: number): ProcessingPlan => ({ ...plan('p', state, state === 'FAILED'), steps: [{
      ...plan('p', state, state === 'FAILED').steps[0], estimated_credits: credits, ...(state === 'PAUSED' ? { resumable: true, failure: 'plan_offering_changed' } : {}) }] });
    let now = Date.now();
    vi.spyOn(Date, 'now').mockImplementation(() => now);
    fetched.mockResolvedValue({ ok: true, json: async () => ({}) });
    mock.plans = [at('FAILED', 12)];
    const { rerender } = render(<ModelProcessingPanel selection={selection} />);
    const press = (key: string) => act(async () => { fireEvent.click(screen.getByText(new RegExp(messages[`ui.workspace.processing.${key}`]))); });
    await press('plan_retry');
    expect(fetched).toHaveBeenCalledTimes(1);
    mock.plans = [at('PAUSED', 20)];
    rerender(<ModelProcessingPanel selection={{ ...selection }} />);
    for (const later of [100, 400, 400]) { // each press starts the pause again
      now += later;
      await press('plan_resume');
    }
    expect(fetched).toHaveBeenCalledTimes(1);
    now += 600;
    await press('plan_resume');
    expect(fetched).toHaveBeenCalledTimes(2);
    expect(JSON.parse(fetched.mock.calls[1][1].body)).toMatchObject({ expected_price: { estimated_credits: 20 } });
  });

  it('does not carry the failure or the prepared confirmation of one plan to another', async () => {
    const waiting = (id: string): ProcessingPlan => ({ ...plan(id, 'PAUSED', false), failure: 'plan_consent_required', steps: [{
      capability: 'remesh', offering_id: 'remesh', revision: 'v2', state: 'PAUSED', resumable: true, failure: 'plan_consent_required',
      estimated_credits: 12, prepared_input_id: `${id}-input`, plan_step_id: '0:0' }] });
    mock.plans = [waiting('new'), waiting('old'), plan('older', 'FAILED', true)];
    const label = (key: string) => screen.queryByText(new RegExp(messages[`ui.workspace.processing.${key}`]));
    fetched.mockResolvedValue({ ok: true, json: async () => ({ request_id: 'grant', status: 'pending' }) });
    open('old');
    render(<ModelProcessingPanel selection={selection} />);
    await act(async () => { fireEvent.click(label('plan_prepare_step')!); });
    expect(label('plan_confirm_step')).not.toBeNull();
    fireEvent.click(screen.getByText(messages['ui.workspace.processing.plan_show_latest']));
    expect(label('plan_confirm_step')).toBeNull();
    expect(label('plan_prepare_step')).not.toBeNull();

    act(() => open('older'));
    fetched.mockResolvedValue({ ok: false, json: async () => ({ detail: 'refused' }) });
    const seen = Date.now() + 1000; // the person has seen the other button (#1441)
    vi.spyOn(Date, 'now').mockImplementation(() => seen);
    await act(async () => { fireEvent.click(screen.getByText(new RegExp(messages['ui.workspace.processing.plan_retry']))); });
    expect(screen.getByRole('alert').textContent).toContain('refused');
    fireEvent.click(screen.getByText(messages['ui.workspace.processing.plan_show_latest']));
    expect(screen.queryByRole('alert')).toBeNull();
  });
});
