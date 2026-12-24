// @vitest-environment jsdom
import React from 'react';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { SWRConfig } from 'swr';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { formatSchemaText } from '@/lib/product-schema';
import { ModelProcessingPanel } from './model-processing-panel';

// #1395: the note comes from the notice of the source task as the server sends it, read by the panel's own request.

const messages = defaultCatalog.application.content.messages as Record<string, string>;
const offering = (id: string) => ({ ...(defaultCatalog.offerings as Array<Record<string, unknown>>).find((entry) => entry.id === id), available: true });
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => (defaultCatalog.application.content.messages as Record<string, string>)[key] ?? '' }) }));
vi.mock('@/store/chat-store', () => ({ useChatStore: (select: (state: object) => unknown) => select({ activeSessionId: 'session', sessions: [], sessionListRevision: 0 }) }));
vi.mock('@/store/workspace-store', () => ({ useWorkspaceStore: (select: (state: object) => unknown) => select({ registerTask: vi.fn() }) }));
vi.mock('@/hooks/use-purpose-parameters', () => ({ usePurposeParameters: () => ({}) }));
vi.mock('@/hooks/use-model-processing-capabilities', () => ({ useModelProcessingCapabilities: () => ({
  available: [{ id: 'remesh', label_cn: '重拓扑' }, { id: 'format-conversion', label_cn: '格式转换' }],
  offerings: { remesh: [offering('meshy/processing/remesh')], 'format-conversion': [offering('meshy/processing/convert')] },
  refresh: vi.fn(),
}) }));

const task = (formats: string[]) => ({ id: 'source', session_id: 'session', capability: 'text-to-3d', provider_id: 'meshy',
  offering_id: 'meshy/meshy-7.5/text-to-3d', state: 'SUCCEEDED', created_at: new Date().toISOString(),
  assets: [{ id: 'asset', role: 'model', variant: 'glb', delivery: 'required', ordinal: 0, media_type: 'model/gltf-binary', size: 1000, url: '/model.glb' }],
  notices: formats.length > 0 ? [{ code: 'formats_oversize', detail: 'x', formats }] : [] });

async function convert(formats: string[]) {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => ({ ok: true, json: async () => (url.includes('session_id=') ? { plans: [] } : task(formats)) })));
  render(<SWRConfig value={{ provider: () => new Map() }}>
    <ModelProcessingPanel selection={{ kind: 'model', taskId: 'source', assetId: 'asset', url: '/model.glb', sessionId: 'session' }} />
  </SWRConfig>);
  fireEvent.click(await screen.findByLabelText('格式转换'));
  await screen.findByTestId('processing-route-format-conversion');
}

beforeEach(() => { vi.stubGlobal('React', React); });
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe('converting a format that was too large to save (#1395)', () => {
  it('says so before the person confirms', async () => {
    // The panel shows no format field for Meshy Convert: it converts to all of them.
    await convert(['usdz', '3mf']);
    expect(screen.getByTestId('processing-format-oversize').textContent)
      .toBe(formatSchemaText(messages['ui.workspace.processing.format_oversize'], { formats: 'USDZ · 3MF' }));
  });

  it('says nothing when the source saved every format', async () => {
    await convert([]);
    expect(screen.queryByTestId('processing-format-oversize')).toBeNull();
  });
});
