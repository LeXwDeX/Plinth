// @vitest-environment jsdom

import React from 'react';
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { ModelFormatsPanel, ModelFormatsView, type FormatsResume } from '@/components/workspace/model-formats';
import type { ProductSchema } from '@/lib/product-schema';
import { formatsFooter, parseModelFormatCoverage, type FormatRefetch, type ModelFormatCoverage, type ModelFormatStep } from '@/lib/workspace/model-formats';

const application = defaultCatalog.application as unknown as ProductSchema;
const messages = (defaultCatalog.application as { content: { messages: Record<string, string> } }).content.messages;
const english = (defaultCatalog.application as unknown as { localization: { bundles: { en: { messages: Record<string, string> } } } }).localization.bundles.en.messages;
const englishSchema = {
  ...application, content: { ...application.content, messages: { ...messages, ...english } },
  localization: { ...application.localization!, active_locale: 'en' },
} as ProductSchema;

const mock = vi.hoisted(() => ({ coverage: undefined as unknown, registerTask: vi.fn(), resume: { step: null, label: '', busy: false, error: '' } as object }));
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application }) }));
vi.mock('@/store/workspace-store', () => ({ useWorkspaceStore: (select: (state: object) => unknown) => select({ registerTask: mock.registerTask }) }));
vi.mock('@/hooks/use-model-format-coverage', () => ({ useModelFormatCoverage: () => ({ data: mock.coverage, mutate: vi.fn() }) }));
vi.mock('@/hooks/use-processing-plan-resume', () => ({ useProcessingPlanResume: () => mock.resume }));

const key = (name: string) => `ui.workspace.model_formats.${name}`;
const meshy = { provider_id: 'meshy', provider_name: 'Meshy AI', estimated_credits: 1, credits_metered: true };
const local = { provider_id: 'local', provider_name: '格式转换', provider_short_label: '本地', estimated_credits: 0 };
const amount = { unit: 'meshy.credit', unit_label: 'Meshy credits', amount: '1' };
const row = (id: string, last_run?: object, conversion: object = meshy) => ({ id, label: id.toUpperCase(), status: 'obtainable', conversion, ...(last_run ? { last_run } : {}) });
const step = (more: object = {}) => ({ offering_id: 'meshy/processing/convert', capability: 'format-conversion', provider_id: 'meshy', provider_name: 'Meshy AI', formats: ['fbx', 'obj'], estimated_credits: 1, state: '', ...more });
const failed = { state: 'FAILED', plan_id: 'p1', plan_version: 2, result_task_id: 'convert-failed' };
const coverage = (formats: object[], steps: object[], more: object = {}): ModelFormatCoverage => parseModelFormatCoverage({ task_id: 't1', applicable: true, formats, steps, ...more })!;

function show(value: ModelFormatCoverage, { schema = application, resume }: { schema?: ProductSchema; resume?: FormatsResume } = {}) {
  const onRefetch = vi.fn<(from: ModelFormatStep, refetch: FormatRefetch) => void>();
  render(<ModelFormatsView schema={schema} coverage={value} busy={false} error="" onComplete={() => {}} onRetry={() => {}} onConvert={() => {}} onRefetch={onRefetch} resume={resume} />);
  return { onRefetch, row: (id: string) => screen.getByTestId(`model-format-${id}`), button: (id: string) => screen.queryByTestId(`model-format-action-${id}`) };
}

afterEach(() => { cleanup(); mock.registerTask.mockReset(); });

describe('what an earlier conversion may have cost (#1398)', () => {
  it.each([
    ['unknown outcome', { charge: 'possible' }, 'retry_possible', messages[key('retry_possible_hint')]],
    ['canceled, maybe charged', { canceled: true, charge: 'possible' }, 'retry_possible', messages[key('retry_canceled_possible_hint')]],
    ['canceled, charged', { canceled: true, charge: 'charged', amount }, 'retry_charged', messages[key('retry_canceled_hint_native')].replace('{amount}', '1 Meshy credits')],
    ['failed, charged', { charge: 'charged', amount }, 'retry_charged', messages[key('retry_charged_hint_native')].replace('{amount}', '1 Meshy credits')],
  ])('%s: the row says it and one click continues; the format converted with it warns on its button only', (_name, run, button, hint) => {
    const view = show(coverage([row('fbx', run), row('obj')], [step()], { can_complete: true, completion_charge: run.charge }));
    expect(view.button('fbx')?.textContent).toBe(messages[key(button)]);
    expect(screen.getByTestId('model-format-hint-fbx').textContent).toBe(hint);
    if (run.charge === 'possible') expect(view.row('fbx').textContent).not.toContain('上次已扣');
    const again = run.charge === 'possible' ? '可能再次计费' : '再次计费';
    expect(view.button('obj')?.textContent).toBe(`${messages[key('convert')]} · ${again}`);
    expect(view.row('obj').textContent).not.toContain('已扣');
    const total = screen.getByTestId('model-formats-complete').textContent ?? '';
    expect(total.endsWith(run.charge === 'possible' ? '可能再次计费' : '· 再次计费')).toBe(true);
  });

  it('the retry of an uncharged format warns when it repeats a charged one, and stays plain when it runs alone', () => {
    const charged = { charge: 'charged', amount, refetch_task_id: 'run-a', refetch_formats: ['fbx'] };
    const view = show(coverage([row('fbx', charged), row('obj')], [step(failed)]));
    expect(view.button('fbx')?.textContent).toBe(messages[key('refetch')]);
    expect(view.button('obj')?.textContent).toBe(`${messages[key('retry')]} · 再次计费`);
    expect(view.row('obj').textContent).not.toContain('已扣');
    cleanup();
    const alone = show(coverage([row('fbx', charged), row('obj')], [step({ formats: ['fbx'] }), step({ ...failed, formats: ['obj'] })]));
    expect(alone.button('obj')?.textContent).toBe(messages[key('retry')]);
  });

  it('says it in English', () => {
    const view = show(coverage([row('fbx', { charge: 'possible' })], [step()]), { schema: englishSchema });
    expect(view.button('fbx')?.textContent).toBe('Retry (may be charged again)');
    expect(screen.getByTestId('model-format-hint-fbx').textContent).toContain('may have been charged');
  });

  it('says it on the button that continues a canceled plan', () => {
    show(coverage([], [step({ state: 'PAUSED', plan_id: 'p1', canceled_run: { canceled: true, charge: 'possible' } })]),
      { resume: { label: '继续', disabled: false, busy: false, onResume: () => {} } });
    expect(screen.getByTestId('model-formats-resume').textContent).toBe('继续 · 可能再次计费');
  });

  it('speaks of the plan the button continues, not of another paused one', () => {
    show(coverage([], [step({ state: 'PAUSED', plan_id: 'p1', formats: ['obj'] }), step({ state: 'PAUSED', plan_id: 'p2', canceled_run: { canceled: true, charge: 'possible' } })]),
      { resume: { label: '继续', disabled: false, busy: false, onResume: () => {} } });
    expect(screen.getByTestId('model-formats-resume').textContent).toBe('继续');
  });

  it('does not continue at a price that took the place of another under a double click (#1441)', async () => {
    let now = Date.now();
    const clock = vi.spyOn(Date, 'now').mockImplementation(() => now);
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: false, status: 503 })));
    const idle = mock.resume;
    const resume = vi.fn();
    const at = (credits: number) => ({ step: { capability: 'format-conversion', offering_id: 'o', state: 'PAUSED', estimated_credits: credits },
      offering: { credits_metered: true }, available: true, label: `继续 · ${credits}`, busy: false, error: '', resume });
    mock.coverage = coverage([], [step({ state: 'PAUSED', plan_id: 'p1' })]);
    const panel = () => <ModelFormatsPanel taskId="t1" sessionId="s1" />;
    const press = () => act(async () => { fireEvent.click(screen.getByTestId('model-formats-resume')); });
    mock.resume = at(1);
    const { rerender } = render(panel());
    await press();
    expect(resume).toHaveBeenCalledTimes(1);
    mock.resume = at(5);
    rerender(panel());
    for (const later of [100, 400]) { // each press starts the pause again
      now += later;
      await press();
    }
    expect(resume).toHaveBeenCalledTimes(1);
    now += 600;
    await press();
    expect(resume).toHaveBeenCalledTimes(2);
    // #1449: other words for the same price are no change; a button that named no price has shown none.
    const words = at(5);
    mock.resume = { ...words, step: { ...words.step, failure: 'plan_consent_required' }, label: '准备 · 5' };
    rerender(panel());
    await press();
    expect(resume).toHaveBeenCalledTimes(3);
    mock.resume = { ...words, step: { ...words.step, failure: 'plan_submit_unknown' }, label: '核对' };
    rerender(panel());
    now += 600;
    mock.resume = words;
    rerender(panel());
    await press();
    expect(resume).toHaveBeenCalledTimes(3);
    mock.resume = idle;
    clock.mockRestore();
    vi.unstubAllGlobals();
  });

  it('shows the whole note instead of cutting it off', () => {
    show(coverage([row('fbx', { charge: 'possible' })], [step()]));
    expect(screen.getByTestId('model-format-hint-fbx').closest('.truncate')).toBeNull();
  });

  it('names the charged format in the group of a failed step', () => {
    show(coverage([row('fbx', { charge: 'charged', amount }), row('obj', {})], [step(failed)]));
    const group = screen.getByTestId('model-formats-failed-step');
    expect(within(group).getByTestId('model-formats-charged').textContent).toBe('FBX：上次已扣 1 Meshy credits，但交付失败。');
    expect(within(group).getByRole('button').textContent).toBe('重试 FBX、OBJ（再次计费）');
  });
});

describe('the free refetch comes first (#1398)', () => {
  const charged = (task: string, formats: string[]) => ({ charge: 'charged', amount, refetch_task_id: task, refetch_formats: formats });

  it('each format fetches its own run, also beside a failed step', () => {
    for (const state of [{}, failed]) {
      const { button, onRefetch } = show(coverage([row('fbx', charged('run-a', ['fbx'])), row('obj', charged('run-b', ['obj']))], [step(state)]));
      fireEvent.click(button('fbx')!);
      fireEvent.click(button('obj')!);
      expect(onRefetch.mock.calls.map(([, refetch]) => refetch.taskId)).toEqual(['run-a', 'run-b']);
      cleanup();
    }
  });

  it('a failed step offers every refetch, and the paid retry only while a format is left', () => {
    show(coverage([row('fbx', charged('run-a', ['fbx'])), row('obj', charged('run-b', ['obj']))], [step(failed)]));
    let buttons = within(screen.getByTestId('model-formats-failed-step')).getAllByRole('button');
    expect(buttons.map((button) => button.textContent)).toEqual(['免费取回 FBX', '免费取回 OBJ']);
    cleanup();
    show(coverage([row('fbx', charged('run-a', ['fbx'])), row('obj')], [step(failed)]));
    buttons = within(screen.getByTestId('model-formats-failed-step')).getAllByRole('button');
    expect(buttons.map((button) => button.textContent)).toEqual(['免费取回 FBX', '重试 FBX、OBJ（再次计费）']);
  });

  it('the total button counts only what it converts', () => {
    show(coverage([row('gltf', undefined, local), row('fbx', charged('run-a', ['fbx', 'obj'])), row('obj', charged('run-a', ['fbx', 'obj']))],
      [step({ offering_id: 'local', formats: ['gltf'], estimated_credits: 0 }), step()], { can_complete: true, completion_credits: 0 }));
    expect(screen.getByTestId('model-formats-complete').textContent).toBe(messages[key('complete_free')]);
  });

  it('does not say that nothing can be filled in while a row still can', () => {
    const value = coverage([row('fbx', charged('run-a', ['fbx'])), { id: 'stl', label: 'STL', status: 'unavailable' }], [step({ formats: ['fbx'] })]);
    expect(formatsFooter(value, value.formats)).toBe('none');
    const none = coverage([{ id: 'stl', label: 'STL', status: 'unavailable' }], []);
    expect(formatsFooter(none, none.formats)).toBe('no_route');
  });
});

it('registers a conversion that ended before the page opened as history, a running one as new (#1398)', () => {
  mock.coverage = coverage([row('fbx')], [step({ ...failed, formats: ['fbx'] }), step({ state: 'RUNNING', plan_id: 'p2', result_task_id: 'convert-running', formats: ['obj'] })]);
  render(<ModelFormatsPanel taskId="t1" sessionId="s1" />);
  expect(mock.registerTask.mock.calls.map(([input]) => [input.taskId, input.restored])).toEqual([['convert-failed', true], ['convert-running', false]]);
});

it('registers a conversion that ended between two reads as new when this page saw its plan going (#1398)', () => {
  mock.coverage = coverage([row('fbx')], [step({ state: 'PENDING', plan_id: 'p1', formats: ['fbx'] })]);
  const { rerender } = render(<ModelFormatsPanel taskId="t1" sessionId="s1" />);
  expect(mock.registerTask).not.toHaveBeenCalled();
  mock.coverage = coverage([row('fbx')], [step({ ...failed, formats: ['fbx'] })]);
  rerender(<ModelFormatsPanel taskId="t1" sessionId="s1" />);
  expect(mock.registerTask.mock.calls.map(([input]) => [input.taskId, input.restored])).toEqual([['convert-failed', false]]);
});
