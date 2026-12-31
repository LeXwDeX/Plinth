// @vitest-environment jsdom
import React from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { SWRConfig } from 'swr';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ProcessingPlan } from '@/lib/workspace/processing-plan';
import { useStudioStore } from '@/store/studio-store';
import { ModelProcessingPanel } from './model-processing-panel';

// #1449: retexture is estimated at 15 (8K); 2K costs 10. The server answers the quote, the page adds nothing up itself.
const quote = (total: string, extra = '0') => ({ version: 1, unit: 'meshy.credit', unit_label: 'Meshy credits', base_amount: String(Number(total) - Number(extra)), extra_amount: extra, total_amount: total,
  ...(extra === '0' ? {} : { components: [{ id: 'texture_8k', label: '8K', amount: extra }] }) });
const mock = vi.hoisted(() => ({ offerings: {} as Record<string, unknown[]> }));
const messages: Record<string, string> = defaultCatalog.application.content.messages;
const text = (key: string) => messages[`ui.workspace.processing.${key}`];
const label = (id: string) => defaultCatalog.application.capabilities.find((item) => item.id === id)!.label_cn;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => messages[key] }) }));
vi.mock('@/store/chat-store', () => ({ useChatStore: (select: (state: object) => unknown) => select({ activeSessionId: 'session', sessions: [], sessionListRevision: 0 }) }));
vi.mock('@/hooks/use-model-processing-capabilities', () => ({ useModelProcessingCapabilities: () => ({
  available: defaultCatalog.application.capabilities.filter((item) => ['retexture', 'remesh'].includes(item.id)), offerings: mock.offerings, refresh: async () => mock.offerings }) }));
vi.mock('@/components/ui/option-select', () => ({ OptionSelect: ({ value, options, onValueChange, id }: { value: string; id?: string; options: { value: string; label: string }[]; onValueChange: (value: string) => void }) =>
  <select id={id} value={value} onChange={(event) => onValueChange(event.target.value)}>{options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}</select> }));
vi.mock('@/lib/workspace/task-projection', async (original) => ({ ...await original<object>(), projectNativeTaskDetail: () => ({ offeringId: 'source-offering', state: 'SUCCEEDED',
  downloadables: [{ id: 'asset', kind: 'model', url: '/model.glb', format: 'glb', mediaType: 'model/gltf-binary', size: 10, role: 'model' }] }) }));

const declared = (id: string) => defaultCatalog.offerings.find((offering) => offering.id === id)!;
const wire = (id: string, extra: object) => ({ ...declared(id), provider_id: 'meshy', provider_name: 'Meshy AI', model_name: id, available: true, price_mode: 'native', ...extra });
const selection = { kind: 'model' as const, taskId: 'source', assetId: 'asset', url: '/model.glb', sessionId: 'session' };

let plan: ProcessingPlan | null;
let price: (input: Record<string, unknown>, offering: string) => unknown;
let created: { status: number; body: unknown };
const posted = vi.fn();
beforeEach(() => {
  plan = null;
  created = { status: 201, body: {} };
  price = (input, offering) => ({ native_quote: offering.endsWith('retexture') ? (input.texture_resolution === '2k' ? quote('10') : quote('15', '5')) : quote('5') });
  mock.offerings = {
    retexture: [wire('meshy/processing/retexture', { default_native_quote: quote('15', '5'), extra_credit_consent_parameter: 'authorize_extra_credits' })],
    remesh: [wire('meshy/processing/remesh', { default_native_quote: quote('5') })],
  };
  posted.mockReset();
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: { method?: string; body?: string }) => {
    const answer = (status: number, body: unknown) => ({ ok: status < 300, status, json: async () => body });
    if (url.endsWith('/quote')) {
      const body = JSON.parse(init!.body!) as { steps: { offering_id: string; input: Record<string, unknown> }[] };
      const quotes = await Promise.all(body.steps.map((step) => price(step.input, step.offering_id)));
      return answer(200, { quotes });
    }
    if (init?.method === 'POST') { posted(url, JSON.parse(init.body!)); return answer(created.status, created.body); }
    if (url.includes('/processing-plans')) return answer(200, { plans: plan ? [plan] : [] });
    return answer(200, { id: 'source', session_id: 'session', provider_id: 'meshy', capability: 'text-to-3d' });
  }));
  useStudioStore.setState({ processPreset: null, processPlan: null, stageParts: null });
});
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const panel = () => <SWRConfig value={{ provider: () => new Map(), dedupingInterval: 0, shouldRetryOnError: false }}><ModelProcessingPanel selection={selection} /></SWRConfig>;
const footer = () => document.querySelector('footer')!;
const confirm = () => within(footer()).getByRole('button', { name: text('plan_confirm') }) as HTMLButtonElement;
const choose = async (...capabilities: string[]) => {
  render(panel());
  for (const capability of capabilities) await act(async () => { fireEvent.click(await screen.findByLabelText(label(capability))); });
};
const resolution = (value: string) => fireEvent.change(screen.getByLabelText('纹理分辨率'), { target: { value } });
const prompt = () => fireEvent.change(screen.getByLabelText(/纹理提示词/), { target: { value: 'walnut' } });

describe('the price before a plan starts (#1449)', () => {
  it('follows the parameters of every chosen step, in the step and at the foot', async () => {
    await choose('retexture', 'remesh');
    await waitFor(() => expect(footer().textContent).toContain(`${label('retexture')}: 15 Meshy credits`));
    await act(async () => { resolution('2k'); });
    await waitFor(() => expect(footer().textContent).toContain(`${label('retexture')}: 10 Meshy credits`));
    expect(footer().textContent).toContain(`${label('remesh')}: 5 Meshy credits`);
    expect(footer().textContent).not.toContain('15');
    expect(screen.getByTestId('processing-quote-retexture').textContent).toContain('10 Meshy credits');
  });

  it('shows no earlier price while the new one is read, and does not confirm before it is there', async () => {
    await choose('retexture');
    await act(async () => { prompt(); });
    await waitFor(() => expect(confirm().disabled).toBe(false));
    let answer = (_: unknown) => {};
    price = () => new Promise((resolve) => { answer = resolve; });
    await act(async () => { resolution('2k'); });
    expect(footer().textContent).not.toContain('15');
    expect(confirm().disabled).toBe(true);
    await act(async () => { answer({ native_quote: quote('10') }); });
    await waitFor(() => expect(confirm().disabled).toBe(false));
    expect(footer().textContent).toContain('10 Meshy credits');
  });

  it('says the price is unknown when the server cannot tell it, not the default estimate, and does not hold the person back', async () => {
    price = () => null;
    await choose('retexture');
    await act(async () => { prompt(); });
    await waitFor(() => expect(footer().textContent).toContain(`${label('retexture')}: ${messages['ui.pricing.unknown']}`));
    expect(footer().textContent).not.toContain('15');
    expect(confirm().disabled).toBe(false);
  });

  it('keeps the words and the picture in the page', async () => {
    const seen: Record<string, unknown>[] = [];
    price = (input) => { seen.push(input); return { native_quote: quote('15', '5') }; };
    await choose('retexture');
    await act(async () => { prompt(); });
    await waitFor(() => expect(seen.some((input) => input.prompt)).toBe(true));
    expect(JSON.stringify(seen)).not.toContain('walnut');
  });
});

describe('a refused plan (#1449)', () => {
  const refused = '这一步包含需要额外积分的项目';
  it('says so beside the button and brings the missing consent there', async () => {
    created = { status: 400, body: { detail: refused } };
    await choose('retexture');
    await act(async () => { prompt(); });
    await waitFor(() => expect(confirm().disabled).toBe(false));
    await act(async () => { fireEvent.click(confirm()); });
    const alert = await within(footer()).findByRole('alert');
    expect(alert.textContent).toBe(refused);
    const consent = within(footer()).getByRole('checkbox') as HTMLInputElement;
    await act(async () => { fireEvent.click(consent); });
    created = { status: 201, body: {} };
    await waitFor(() => expect(confirm().disabled).toBe(false));
    await act(async () => { fireEvent.click(confirm()); });
    expect(posted.mock.calls.at(-1)![1].steps[0].input.authorize_extra_credits).toBe(true);
    await waitFor(() => expect(within(footer()).queryByRole('alert')).toBeNull());
    expect(within(footer()).queryByRole('checkbox')).toBeNull();
  });

  it('takes the consent away once the service or the values have nothing extra to agree to', async () => {
    const own = wire('meshy/processing/retexture', { id: 'other/processing/retexture', default_native_quote: quote('15'), extra_credit_consent_parameter: undefined });
    mock.offerings.retexture.push(own);
    created = { status: 400, body: { detail: refused } };
    await choose('retexture');
    await act(async () => { prompt(); });
    await waitFor(() => expect(confirm().disabled).toBe(false));
    await act(async () => { fireEvent.click(confirm()); });
    await within(footer()).findByTestId('processing-consent-retexture');
    await act(async () => { resolution('2k'); });
    await waitFor(() => expect(within(footer()).queryByTestId('processing-consent-retexture')).toBeNull());
    expect(within(footer()).queryByRole('alert')).toBeNull(); // #1454
    await act(async () => { resolution('8k'); });
    await within(footer()).findByTestId('processing-consent-retexture');
    const service = screen.getByLabelText(messages['ui.workspace.processing.offering']);
    await act(async () => { fireEvent.change(service, { target: { value: 'other/processing/retexture' } }); });
    await waitFor(() => expect(within(footer()).queryByTestId('processing-consent-retexture')).toBeNull());
  });

  it('asks for no consent a refusal cannot be about: nothing extra is charged', async () => {
    created = { status: 400, body: { detail: refused } };
    await choose('retexture');
    await act(async () => { prompt(); resolution('2k'); });
    await waitFor(() => expect(confirm().disabled).toBe(false));
    await act(async () => { fireEvent.click(confirm()); });
    await within(footer()).findByRole('alert');
    expect(within(footer()).queryByRole('checkbox')).toBeNull();
  });
});

describe('the same request again (#1442)', () => {
  const keys = () => vi.mocked(fetch).mock.calls.map(([, init]) => (init?.headers as Record<string, string> | undefined)?.['Idempotency-Key']).filter(Boolean);
  const submit = async () => {
    await waitFor(() => expect(confirm().disabled).toBe(false));
    await act(async () => { fireEvent.click(confirm()); });
  };
  const again = async () => {
    await act(async () => { fireEvent.click(screen.getByLabelText(label('remesh'))); });
    await submit();
  };
  const made = (state: string): ProcessingPlan => ({ id: 'made', source_task_id: 'source', source_asset_id: 'asset', state, version: 1,
    steps: [{ capability: 'remesh', offering_id: 'meshy/processing/remesh', revision: 'v1', state }] });

  it('makes another plan once the one it made is over, and only then', async () => {
    created = { status: 201, body: made('PENDING') };
    await choose('remesh');
    await submit();
    expect(keys()).toHaveLength(1);
    await again(); // the plan is not listed yet: the same key, so the server makes no second one
    expect(keys()).toHaveLength(2);
    expect(keys()[1]).toBe(keys()[0]);
    plan = made('SUCCEEDED');
    await again(); // the list this reads is still the old one, and brings the finished plan
    await screen.findByTestId('processing-plan-step-0');
    await again();
    expect(keys()[2]).toBe(keys()[0]);
    expect(keys()[3]).not.toBe(keys()[0]);
  });

  it('keeps the key while the plan it made waits for the person', async () => {
    created = { status: 201, body: made('PENDING') };
    await choose('remesh');
    await submit();
    plan = { ...made('PAUSED'), failure: 'plan_consent_required' };
    plan.steps[0] = { ...plan.steps[0], failure: 'plan_consent_required', resumable: true };
    await again();
    await screen.findByTestId('processing-plan-step-0');
    await again();
    expect(new Set(keys()).size).toBe(1);
  });

  it('keeps the key while the answer was lost', async () => {
    created = { status: 502, body: {} };
    await choose('remesh');
    await submit();
    await within(footer()).findByRole('alert');
    await submit();
    expect(keys()).toHaveLength(2);
    expect(keys()[1]).toBe(keys()[0]);
  });
});

describe('a stopped plan (#1449)', () => {
  const stopped = (state: 'FAILED' | 'PAUSED', failure: string, step: object = {}): ProcessingPlan => ({ id: 'plan', source_task_id: 'source', source_asset_id: 'asset', state, version: 3, failure,
    steps: [{ capability: 'retexture', offering_id: 'meshy/processing/retexture', revision: 'v1', state, failure, native_quote: quote('15', '5') as never, prepared_input_id: 'input', plan_step_id: '0:0', ...step }] });
  const show = async (value: ProcessingPlan) => { plan = value; const view = render(panel()); await screen.findByTestId('processing-plan-failure'); return view; };
  const unavailable = messages['ui.unavailable.label'].split('{')[0];

  it.each([
    ['PAUSED', 'plan_consent_required', { resumable: true }],
    ['PAUSED', 'plan_task_canceled', { resumable: true }],
    ['FAILED', 'plan_task_failed', { retryable: true }],
    ['PAUSED', 'plan_submit_unreconciled', {}],
    ['PAUSED', 'plan_retry_refetching', {}],
  ] as const)('%s %s says what it waits for, not that it is unavailable', async (state, failure, step) => {
    await show(stopped(state, failure, step));
    expect(screen.getByTestId('processing-plan-failure').textContent).toBe(text(failure));
  });

  it('is still unavailable when it cannot go on or its service cannot run now', async () => {
    const first = await show(stopped('FAILED', 'plan_retry_source_expired'));
    expect(screen.getByTestId('processing-plan-failure').textContent).toContain(unavailable);
    first.unmount();
    const second = await show(stopped('PAUSED', 'plan_offering_unavailable', { resumable: true }));
    expect(screen.getByTestId('processing-plan-failure').textContent).toContain(unavailable);
    second.unmount();
    mock.offerings = { retexture: [] };
    await show(stopped('PAUSED', 'plan_task_canceled', { resumable: true }));
    expect(screen.getByTestId('processing-plan-failure').textContent).toContain(unavailable);
  });

  it('wraps the words of the paid buttons and of confirm', async () => {
    await show(stopped('PAUSED', 'plan_consent_required', { resumable: true }));
    for (const button of [screen.getByRole('button', { name: /15 Meshy credits/ }), confirm()]) {
      expect(button.className).toContain('whitespace-normal');
      expect(button.className).not.toMatch(/whitespace-nowrap|(^| )h-\d/);
    }
  });

  // A press right after the button changed counts, unless what it shows as its price changed.
  const press = async (before: ProcessingPlan, after: ProcessingPlan) => {
    vi.spyOn(Date, 'now').mockReturnValue(1_000_000);
    plan = before;
    const button = () => within(screen.getByTestId('processing-plan-step-0').closest('ol')!.parentElement!).getAllByRole('button')[0];
    render(panel());
    await screen.findByTestId('processing-plan-step-0');
    created = { status: 200, body: after };
    plan = after;
    const old = button().textContent;
    await act(async () => { fireEvent.click(button()); });
    await waitFor(() => expect(button().textContent).not.toBe(old));
    await waitFor(() => expect((button() as HTMLButtonElement).disabled).toBe(false));
    const calls = posted.mock.calls.length;
    await act(async () => { fireEvent.click(button()); });
    return posted.mock.calls.length > calls;
  };
  it('takes the next press when only the words changed', async () => {
    expect(await press(stopped('PAUSED', 'plan_offering_changed', { resumable: true }), stopped('PAUSED', 'plan_consent_required', { resumable: true }))).toBe(true);
  });
  it('pauses when the amount changed, or an unknown price became one', async () => {
    const next = stopped('PAUSED', 'plan_consent_required', { resumable: true });
    expect(await press(stopped('PAUSED', 'plan_offering_changed', { resumable: true, native_quote: quote('10') }), next)).toBe(false);
    cleanup();
    expect(await press(stopped('PAUSED', 'plan_offering_changed', { resumable: true, native_quote: null }), next)).toBe(false);
  });
  it('pauses when a button that showed no price became a paid one', async () => {
    const next = stopped('PAUSED', 'plan_reconciled_absent', { resumable: true });
    expect(await press(stopped('PAUSED', 'plan_submit_unknown', { resumable: true }), next)).toBe(false);
    cleanup();
    expect(await press(stopped('PAUSED', 'plan_submit_unreconciled'), next)).toBe(false);
  });
});
