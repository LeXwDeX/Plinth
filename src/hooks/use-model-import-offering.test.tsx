// @vitest-environment jsdom
import React from 'react';
import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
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

  // #1166: a known "unavailable" used to be re-read only on window focus or network reconnect, so an import that
  // came back while the page stayed open never re-enabled the button. While it is false the read repeats on a timer.
  // #1203: the interval is the Schema's, so another declared value changes the speed without a frontend build.
  it.each([
    ['the default interval', schema.runtime.input_assets.model_import!.availability_recheck_milliseconds],
    ['another declared interval', 7_000],
  ])('re-reads while unavailable at the interval the Schema declares (%s); a known "available" is not polled', async (_, interval) => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let available = false;
      const fetcher = vi.fn(async (input: RequestInfo | URL) => {
        void input;
        return new Response(JSON.stringify({ offerings: [{ id: 'local/model/import', available }] }), { status: 200, headers: { 'Content-Type': 'application/json' } });
      });
      vi.stubGlobal('fetch', fetcher);
      const declared = { ...schema, runtime: { ...schema.runtime, input_assets: { ...schema.runtime.input_assets, model_import: { ...schema.runtime.input_assets.model_import!, availability_recheck_milliseconds: interval } } } } as ProductSchema;
      const { result } = renderHook(() => useModelImportAvailable(declared), { wrapper });
      await waitFor(() => expect(result.current).toBe(false));
      const first = fetcher.mock.calls.length;
      available = true;
      await act(async () => { await vi.advanceTimersByTimeAsync(interval - 2000); });
      expect(fetcher.mock.calls.length).toBe(first);
      expect(result.current).toBe(false);
      await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
      await waitFor(() => expect(result.current).toBe(true));
      const reads = fetcher.mock.calls.length;
      await act(async () => { await vi.advanceTimersByTimeAsync(interval * 3); });
      expect(fetcher.mock.calls.length).toBe(reads);
    } finally {
      vi.useRealTimers();
    }
  });
});
