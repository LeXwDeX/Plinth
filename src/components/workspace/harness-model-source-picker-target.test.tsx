// @vitest-environment jsdom
import React from 'react';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import catalog from '../../../internal/catalog/default_catalog.json';
import type { OfferingWire } from '@/lib/agent-offerings';
import type { ProductSchema } from '@/lib/product-schema';

const mock = vi.hoisted(() => ({ schema: null as unknown as ProductSchema }));
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: mock.schema, text: (key: string) => key }) }));
vi.mock('@/hooks/use-session-versions', () => ({ useSessionVersions: () => ({ tiles: [], isLoading: false }) }));
vi.mock('@/hooks/use-owned-model-sources', () => ({ useOwnedModelSources: () => ({ assets: [], page: 1, hasNext: false, isLoading: false, refresh: vi.fn(async () => undefined), setPage: vi.fn() }) }));
vi.mock('@/store/chat-store', () => ({ useChatStore: (select: (state: unknown) => unknown) => select({ activeSessionRevision: 1 }) }));
import { HarnessModelSourcePicker } from './harness-model-source-picker';

const offering = { id: 'meshy/processing/remesh', revision: '1', provider_id: 'p', provider_name: 'Service', model_id: 'm', model_name: 'Model', capability: 'test', available: true, parameters: [{ name: 'source_asset', label: 'Source', type: 'asset', semantic: 'source-asset', uploaded_model: { profile_id: 'static-glb-v1' } }] } as unknown as OfferingWire;
beforeEach(() => { mock.schema = structuredClone(catalog.application) as unknown as ProductSchema; mock.schema.chat.harness!.source_kinds = [{ id: 'task_asset', label: 'Task', description: 'task' }, { id: 'input_asset', label: 'Upload', description: 'upload' }]; });
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

// #1013: the picker's upload says which Offering parameter the file is for, so
// the server can refuse a file over that parameter's budget at upload time.
it('uploads with the current Offering and source parameter named in the query', async () => {
  const fetcher = vi.fn(async () => new Response(JSON.stringify({ [mock.schema.runtime.input_assets.api.fields.id]: 'new-asset' }), { status: 201 }));
  vi.stubGlobal('fetch', fetcher);
  const onChange = vi.fn();
  render(<HarnessModelSourcePicker ownerId="owner" sessionId="session" object={null} offering={offering} source={{ kind: 'input_asset', parameter: 'source_asset', asset_id: 'old' }} sourceViews={[]} disabled={false} onChange={onChange} />);
  const input = screen.getByLabelText('ui.harness.upload.choose_file', { selector: 'input' });
  fireEvent.change(input, { target: { files: [new File(['glb'], 'model.glb')] } });
  await waitFor(() => expect(onChange).toHaveBeenCalledWith([{ kind: 'input_asset', parameter: 'source_asset', asset_id: 'new-asset' }]));
  const profile = mock.schema.runtime.input_assets.model_profile!;
  const url = new URL((fetcher.mock.calls[0] as unknown as [string])[0], 'http://localhost');
  expect(url.pathname).toBe(mock.schema.runtime.http.routes.assets);
  expect(url.searchParams.get(profile.target_offering_parameter!)).toBe('meshy/processing/remesh');
  expect(url.searchParams.get(profile.target_parameter!)).toBe('source_asset');
});
