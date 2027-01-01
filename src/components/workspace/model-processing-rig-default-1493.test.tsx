// @vitest-environment jsdom
import React from 'react';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { useStudioStore } from '@/store/studio-store';
import { ModelProcessingPanel } from './model-processing-panel';

// #1493, #1495: the built-in rigging and animation services, in the order the server lists them, on a Tripo model.

type Entry = Record<string, unknown> & { id: string; capability: string; priority?: number; recommended?: boolean };
const mock = vi.hoisted(() => ({ source: {} as Record<string, unknown>, without: [] as string[], remesh: false }));
const services = (capability: string) => (defaultCatalog.offerings as unknown as Entry[])
  .filter((entry) => entry.capability === capability && /^(tripo|meshy)\/processing\//.test(entry.id) && !mock.without.includes(entry.id))
  .sort((a, b) => (b.priority ?? 0) - (a.priority ?? 0) || Number(b.recommended ?? false) - Number(a.recommended ?? false) || a.id.localeCompare(b.id))
  .map((entry) => ({ ...entry, available: true }));
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => (defaultCatalog.application.content.messages as Record<string, string>)[key] ?? '' }) }));
vi.mock('@/store/chat-store', () => ({ useChatStore: (select: (state: object) => unknown) => select({ activeSessionId: 'session', sessions: [], sessionListRevision: 0 }) }));
vi.mock('@/store/workspace-store', () => ({ useWorkspaceStore: (select: (state: object) => unknown) => select({ registerTask: vi.fn() }) }));
vi.mock('@/hooks/use-model-processing-capabilities', () => ({ useModelProcessingCapabilities: () => ({
  available: [...(mock.remesh ? [{ id: 'remesh', label_cn: '重拓扑' }] : []), { id: 'rigging', label_cn: '绑骨' }, { id: 'animation', label_cn: '动画生成' }],
  offerings: { remesh: services('remesh'), rigging: services('rigging'), animation: services('animation') },
  refresh: vi.fn(),
}) }));
vi.mock('swr', () => ({ default: (key: unknown) => (Array.isArray(key) ? { data: mock.source } : { data: [], mutate: vi.fn() }) }));

const selection = { kind: 'model' as const, taskId: 'source', assetId: 'asset', url: '/model.glb', sessionId: 'session' };
function open(triangles: number, step: string, size = 31_270_000, offering = 'tripo/tripo-v3.1-full/text-to-3d', parameters: Record<string, unknown> | undefined = { quad: false }) {
  mock.source = { id: 'source', session_id: 'session', capability: 'text-to-3d', provider_id: offering.split('/')[0], offering_id: offering,
    state: 'SUCCEEDED', created_at: new Date().toISOString(), parameters,
    assets: [{ id: 'asset', role: 'model', variant: '', delivery: 'required', ordinal: 0, mediaType: 'model/gltf-binary', size, url: '/model.glb', kind: 'model' }] };
  useStudioStore.getState().setStageParts({ key: 'source:asset', parts: [{ id: 'mesh', name: '', triangles }] });
  render(<ModelProcessingPanel selection={selection} />);
  fireEvent.click(screen.getByLabelText(step));
}
const route = (capability: string) => screen.queryByTestId(`processing-route-${capability}`)?.textContent;

beforeEach(() => { mock.without = []; mock.remesh = false; useStudioStore.getState().setStageParts(null); });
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
  it('takes a quad mesh up to twice the triangles, and does not guess about a mesh it knows nothing of', () => {
    open(160_000, '绑骨', 80_000_000, undefined, { quad: true });
    expect(route('rigging')).toContain('Tripo');
    cleanup();
    open(160_000, '绑骨', 80_000_000, undefined, undefined);
    cleanup();
    open(200_001, '绑骨', 31_270_000, undefined, { quad: true });
    // Meshy rigs from the platform's file, so its route names the file and no provider.
    expect(route('rigging')).toBeTruthy();
    expect(route('rigging')).not.toContain('Tripo');
    expect(screen.getByTestId('processing-limited-rigging').textContent).toContain('200,000');
  });
  it('stays the one whose form was filled in when a later step would start with another', async () => {
    open(100_000, '绑骨', 80_000_000);
    fireEvent.click(screen.getByLabelText('骨架类型'));
    const option = await screen.findByRole('option', { name: '四足' });
    fireEvent.pointerEnter(option);
    fireEvent.mouseMove(option);
    fireEvent.pointerDown(option);
    fireEvent.click(option);
    await waitFor(() => expect(screen.getByLabelText('骨架类型').textContent).toContain('四足'));
    fireEvent.click(screen.getByLabelText('动画生成'));
    expect(screen.getByLabelText('骨架类型').textContent).toContain('四足');
    // The animation says that this rig does not feed it, and which service would.
    expect(screen.getByTestId('processing-refused-animation').textContent).toContain('Tripo Rigging v3.0');
  });
  it('does not name a face limit of Tripo for a Meshy model, which Tripo never takes', () => {
    open(200_000, '绑骨', 31_270_000, 'meshy/meshy-7.1/text-to-3d');
    expect(route('rigging')).toContain('Meshy');
    expect(screen.queryByTestId('processing-limited-rigging')).toBeNull();
  });
  it('says nothing about the current model when the step before is not the first', () => {
    mock.without = ['meshy/processing/animation'];
    mock.remesh = true;
    open(200_000, '重拓扑');
    fireEvent.click(screen.getByLabelText('绑骨'));
    fireEvent.click(screen.getByLabelText('动画生成'));
    expect(route('rigging')).toContain('Meshy');
    const detail = screen.getByTestId('processing-refused-animation').textContent!;
    expect(detail).toContain('结果都接不了这一步');
    expect(detail).not.toContain('100,000');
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
