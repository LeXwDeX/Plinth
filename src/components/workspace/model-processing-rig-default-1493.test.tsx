// @vitest-environment jsdom
import React from 'react';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { useStudioStore } from '@/store/studio-store';
import { ModelProcessingPanel } from './model-processing-panel';

// #1493, #1495: the built-in rigging and animation services, in the order the server lists them, on a Tripo model.

type Entry = Record<string, unknown> & { id: string; capability: string; priority?: number; recommended?: boolean };
const mock = vi.hoisted(() => ({ source: {} as Record<string, unknown>, without: [] as string[] }));
const services = (capability: string) => (defaultCatalog.offerings as unknown as Entry[])
  .filter((entry) => entry.capability === capability && /^(tripo|meshy)\/processing\//.test(entry.id) && !mock.without.includes(entry.id))
  .sort((a, b) => (b.priority ?? 0) - (a.priority ?? 0) || Number(b.recommended ?? false) - Number(a.recommended ?? false) || a.id.localeCompare(b.id))
  .map((entry) => ({ ...entry, available: true }));
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => (defaultCatalog.application.content.messages as Record<string, string>)[key] ?? '' }) }));
vi.mock('@/store/chat-store', () => ({ useChatStore: (select: (state: object) => unknown) => select({ activeSessionId: 'session', sessions: [], sessionListRevision: 0 }) }));
vi.mock('@/store/workspace-store', () => ({ useWorkspaceStore: (select: (state: object) => unknown) => select({ registerTask: vi.fn() }) }));
vi.mock('@/hooks/use-model-processing-capabilities', () => ({ useModelProcessingCapabilities: () => ({
  available: [{ id: 'rigging', label_cn: '绑骨' }, { id: 'animation', label_cn: '动画生成' }],
  offerings: { rigging: services('rigging'), animation: services('animation') },
  refresh: vi.fn(),
}) }));
vi.mock('swr', () => ({ default: (key: unknown) => (Array.isArray(key) ? { data: mock.source } : { data: [], mutate: vi.fn() }) }));

const selection = { kind: 'model' as const, taskId: 'source', assetId: 'asset', url: '/model.glb', sessionId: 'session' };
function open(triangles: number, step: string, size = 31_270_000) {
  mock.source = { id: 'source', session_id: 'session', capability: 'text-to-3d', provider_id: 'tripo', offering_id: 'tripo/tripo-v3.1-full/text-to-3d',
    state: 'SUCCEEDED', created_at: new Date().toISOString(),
    assets: [{ id: 'asset', role: 'model', variant: '', delivery: 'required', ordinal: 0, mediaType: 'model/gltf-binary', size, url: '/model.glb', kind: 'model' }] };
  useStudioStore.getState().setStageParts({ key: 'source:asset', parts: [{ id: 'mesh', name: '', triangles }] });
  render(<ModelProcessingPanel selection={selection} />);
  fireEvent.click(screen.getByLabelText(step));
}
const route = (capability: string) => screen.queryByTestId(`processing-route-${capability}`)?.textContent;

beforeEach(() => { mock.without = []; useStudioStore.getState().setStageParts(null); });
afterEach(cleanup);

describe('the rigging service the panel starts with', () => {
  it('feeds the animation, without a word about limits, up to the face limit (Meshy does not take this file)', () => {
    open(100_000, '动画生成', 80_000_000);
    expect(route('rigging')).toContain('Tripo');
    expect(route('animation')).toContain('Tripo');
    expect(screen.queryByTestId('processing-limited-rigging')).toBeNull();
  });
  it('is not one over its face limit, and the panel names the services left out with the numbers', () => {
    open(200_000, '动画生成');
    expect(route('rigging')).toBeTruthy();
    expect(route('rigging')).not.toContain('Tripo');
    expect(route('animation')).toContain('Meshy');
    const limited = screen.getByTestId('processing-limited-rigging').textContent!;
    for (const part of ['Tripo Rigging', '100,000', '200,000']) expect(limited).toContain(part);
  });
  it('says what is over the limit when no service takes the model', () => {
    open(2_000_000, '绑骨');
    const detail = screen.getByTestId('processing-refused-rigging').textContent!;
    for (const part of ['Tripo Rigging', '100,000', '380,000', '2,000,000']) expect(detail).toContain(part);
  });
  it('says why when no rig that takes the model feeds the animation', () => {
    mock.without = ['tripo/processing/rigging-v3', 'meshy/processing/rigging'];
    open(3000, '绑骨');
    fireEvent.click(screen.getByLabelText('动画生成'));
    expect(route('rigging')).toContain('Tripo');
    const detail = screen.getByTestId('processing-refused-animation').textContent!;
    expect(detail).toContain('前一步的结果接不上');
    expect(detail).toContain('能用于当前模型的「绑骨」服务，结果都接不了这一步。');
  });
});
