// @vitest-environment jsdom
import React from 'react';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { useStudioStore } from '@/store/studio-store';
import { ModelProcessingPanel } from './model-processing-panel';

// #1434: a step with an extra (a new texture for 10, 8K for 5 more) whose Offering is estimated at 10.
const mock = vi.hoisted(() => ({ step: {} as Record<string, unknown>, state: 'FAILED', native: false }));
const messages: Record<string, string> = defaultCatalog.application.content.messages;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application }) }));
vi.mock('@/store/chat-store', () => ({ useChatStore: (select: (state: object) => unknown) => select({ activeSessionId: 'session', sessions: [], sessionListRevision: 0 }) }));
const quote = (total: string, extra: string) => ({ version: 1, unit: 'meshy.credit', unit_label: 'Meshy credits', base_amount: '10', extra_amount: extra, total_amount: total,
  ...(extra === '0' ? {} : { components: [{ id: 'texture-8k', label: '8K', amount: extra }] }) });
const offerings = () => ({ retexture: [{ id: 'retexture', capability: 'retexture', revision: 'v2', available: true, credits_metered: true,
  ...(mock.native ? { price_mode: 'native', default_native_quote: quote('10', '0') } : { estimated_credits: 10 }) }] });
vi.mock('@/hooks/use-model-processing-capabilities', () => ({ useModelProcessingCapabilities: () => ({ available: [], offerings: offerings(), refresh: async () => offerings() }) }));
vi.mock('swr', () => ({ default: (key: string | unknown[]) => Array.isArray(key)
  ? { data: { id: 'source', session_id: 'session', provider_id: 'meshy', state: 'SUCCEEDED', assets: [{ id: 'asset', kind: 'model' }] } }
  : { data: [{ id: 'plan', source_task_id: 'source', source_asset_id: 'asset', state: mock.state, version: 3, failure: mock.step.failure,
    steps: [{ capability: 'retexture', offering_id: 'retexture', revision: 'v1', state: mock.state, ...mock.step }] }], mutate: vi.fn() } }));

const selection = { kind: 'model' as const, taskId: 'source', assetId: 'asset', url: '/model.glb', sessionId: 'session' };
const fetched = vi.fn();
beforeEach(() => {
  fetched.mockReset().mockResolvedValue({ ok: true, json: async () => ({}) });
  vi.stubGlobal('fetch', fetched);
  useStudioStore.setState({ processPreset: null, processPlan: null, stageParts: null });
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const buttons = [
  { action: 'retry', state: 'FAILED', step: { failure: 'plan_task_failed', retryable: true, task_id: 'failed' }, label: 'ui.workspace.processing.plan_retry' },
  { action: 'resume', state: 'PAUSED', step: { failure: 'plan_task_canceled', resumable: true }, label: 'ui.workspace.processing.plan_resume' },
];

describe('the price on the paid buttons of a plan (#1434)', () => {
  for (const { action, state, step, label } of buttons) {
    for (const native of [false, true]) {
      it(`${action}, ${native ? 'native' : 'credits'}: names the price with its extras and sends that very price`, async () => {
        const price = native ? { native_quote: quote('15', '5') } : { estimated_credits: 15 };
        Object.assign(mock, { state, native, step: { ...step, ...price } });
        render(<ModelProcessingPanel selection={selection} />);
        const button = screen.getByText(new RegExp(`^${messages[label]}`));
        expect(button.textContent).toMatch(native ? /· 15 Meshy credits$/ : /· 15$/);
        await act(async () => { fireEvent.click(button); });
        expect(fetched).toHaveBeenCalledOnce();
        const [url, init] = fetched.mock.calls[0] as [string, { body: string }];
        expect(url).toBe(`/api/v1/processing-plans/plan/${action}`);
        expect(JSON.parse(init.body)).toEqual({ expected_plan_version: 3, expected_offering_revision: 'v2', expected_price: price });
      });
    }
  }
});
