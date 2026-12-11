// @vitest-environment jsdom
import React from 'react';
import { cleanup, renderHook, waitFor } from '@testing-library/react';
import { SWRConfig } from 'swr';
import { afterEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../internal/catalog/default_catalog.json';
import { useModelImportAvailable } from '@/hooks/use-model-import-offering';
import type { ProductSchema } from '@/lib/product-schema';

// #1068: what the stage's import button and the drop layer read to know whether the import can run.
const schema = defaultCatalog.application as unknown as ProductSchema;
const wrapper = ({ children }: { children: React.ReactNode }) => <SWRConfig value={{ provider: () => new Map(), dedupingInterval: 0 }}>{children}</SWRConfig>;

function offerings(body: unknown, status = 200) {
  const fetcher = vi.fn(async (input: RequestInfo | URL) => {
    void input;
    return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
  });
  vi.stubGlobal('fetch', fetcher);
  return fetcher;
}

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe('useModelImportAvailable (#1068)', () => {
  it('asks the Schema route for the import capability and is true when an Offering is available', async () => {
    const fetcher = offerings({ offerings: [{ id: 'local/model/import', available: true }] });
    const { result } = renderHook(() => useModelImportAvailable(schema), { wrapper });
    await waitFor(() => expect(result.current).toBe(true));
    expect(String(fetcher.mock.calls[0][0])).toBe(`${schema.runtime.http.routes.offerings}?capability=model-import`);
  });

  it('is false when every Offering of the capability is unavailable, or there is none', async () => {
    offerings({ offerings: [{ id: 'local/model/import', available: false }] });
    const none = renderHook(() => useModelImportAvailable(schema), { wrapper });
    await waitFor(() => expect(none.result.current).toBe(false));
    cleanup();
    offerings({ offerings: [] });
    const empty = renderHook(() => useModelImportAvailable(schema), { wrapper });
    await waitFor(() => expect(empty.result.current).toBe(false));
  });

  it('stays unknown when the offerings cannot be read: only a known "unavailable" greys anything', async () => {
    const fetcher = offerings({}, 500);
    const { result } = renderHook(() => useModelImportAvailable(schema), { wrapper });
    await waitFor(() => expect(fetcher).toHaveBeenCalled());
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(result.current).toBeUndefined();
  });

  it('asks nothing when the Schema declares no import', async () => {
    const fetcher = offerings({ offerings: [] });
    const undeclared = { ...schema, runtime: { ...schema.runtime, input_assets: { ...schema.runtime.input_assets, model_import: undefined } } } as ProductSchema;
    const { result } = renderHook(() => useModelImportAvailable(undeclared), { wrapper });
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(result.current).toBeUndefined();
    expect(fetcher).not.toHaveBeenCalled();
  });
});
