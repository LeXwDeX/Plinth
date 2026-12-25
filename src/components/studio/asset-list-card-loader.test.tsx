// @vitest-environment jsdom

import React from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { SWRConfig, useSWRConfig } from 'swr';
import { afterEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { AssetListCardLoader } from '@/components/studio/asset-list-card-loader';
import {
  AssetListError,
  type AssetListClient,
  type AssetListDetail,
  type AssetListItem,
  type AssetListSummary,
} from '@/lib/asset-lists/client';
import type { ProductSchema } from '@/lib/product-schema';

vi.mock('@/hooks/use-asset-url-rewriter', () => ({
  useAssetURLRewriter: () => ({ previewAssetUrl: (url: string) => url }),
}));

const schema = defaultCatalog.application as unknown as ProductSchema;
const messages = defaultCatalog.application.content.messages as Record<string, string>;

function item(overrides: Partial<AssetListItem> = {}): AssetListItem {
  return {
    id: 'item_1',
    kind: 'character',
    name: 'Role A',
    references: [],
    route_id: 'text-to-3d',
    route: [{ capability: 'text-to-3d', available: true }],
    planned_step_count: 1,
    planned_model3d_step_count: 1,
    state: 'todo',
    version: 1,
    round: 1,
    created_at: '2026-11-18T00:00:00Z',
    updated_at: '2026-11-18T00:00:00Z',
    ...overrides,
  };
}

function summary(overrides: Partial<AssetListSummary> = {}): AssetListSummary {
  return {
    id: 'list_1',
    project_id: 'prj_1',
    title: 'Hero set',
    status: 'draft',
    effective_status: 'draft',
    item_count: 1,
    planned_step_count: 1,
    planned_model3d_step_count: 0,
    expires_at: '2026-11-25T00:00:00Z',
    created_at: '2026-11-18T00:00:00Z',
    updated_at: '2026-11-18T00:00:00Z',
    ...overrides,
  };
}

function detail(overrides: Partial<AssetListDetail> = {}): AssetListDetail {
  return {
    ...summary(),
    version: 1,
    brief: {},
    items: [item()],
    ...overrides,
  };
}

function clientWith(getList: ReturnType<typeof vi.fn>): AssetListClient {
  return {
    listProjectLists: vi.fn(async () => []),
    getList: getList as unknown as AssetListClient['getList'],
    getBoard: vi.fn(async () => ({ list: { ...detail(), version: 1 }, items: [] })),
    review: vi.fn(async () => ({ list: detail(), items: [] })),
    downloadArchive: vi.fn(async () => ({ blob: new Blob(), filename: 'asset-list.zip' })),
    decide: vi.fn(async () => detail()),
    controlRun: vi.fn(async () => ({
      status: 'running',
      version: '2026-11-18T01:00:00.123456789Z',
      item_counts: { todo: 0, working: 0, review: 0, accepted: 1, returned: 0, failed: 0, skipped: 0 },
    })) as unknown as AssetListClient['controlRun'],
    skipItem: vi.fn(async () => item({ state: 'skipped' })) as unknown as AssetListClient['skipItem'],
    addItemSteps: vi.fn(async () => item()) as unknown as AssetListClient['addItemSteps'],
    listSessionLists: vi.fn(async () => []),
    presence: vi.fn(async () => {}),
    edit: vi.fn(async () => detail()) as unknown as AssetListClient['edit'],
  };
}

function renderLoader(
  client: AssetListClient,
  callbacks: {
    onDecided?: () => void;
    onEdited?: (updated: AssetListDetail) => void;
    onStale?: () => void;
  } = {},
) {
  return render(
    <SWRConfig value={{ provider: () => new Map(), dedupingInterval: 0, shouldRetryOnError: false }}>
      <AssetListCardLoader
        summary={summary()}
        schema={schema}
        client={client}
        variant="chat"
        onDecided={callbacks.onDecided}
        onEdited={callbacks.onEdited}
        onStale={callbacks.onStale}
      />
    </SWRConfig>,
  );
}

afterEach(cleanup);

describe('asset list card loader', () => {
  it('shows a placeholder while the detail is read', () => {
    const client = clientWith(vi.fn(() => new Promise<AssetListDetail>(() => {})));
    renderLoader(client);
    expect(screen.getByTestId('asset-list-loading')).toBeTruthy();
    expect(screen.queryByTestId('asset-list-card')).toBeNull();
  });

  it('renders the card once the detail arrives', async () => {
    const client = clientWith(vi.fn(async () => detail()));
    renderLoader(client);
    const card = await screen.findByTestId('asset-list-card');
    expect(card.getAttribute('data-variant')).toBe('chat');
    expect(card.textContent).toContain('Hero set');
    expect(client.getList).toHaveBeenCalledWith('prj_1', 'list_1');
  });

  it('reports a failed read and retries it on demand', async () => {
    const getList = vi.fn()
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce(detail());
    const client = clientWith(getList);
    renderLoader(client);
    const failed = await screen.findByTestId('asset-list-load-failed');
    expect(failed.textContent).toContain(messages['ui.asset_list.load_failed']);
    fireEvent.click(screen.getByTestId('asset-list-retry'));
    await waitFor(() => expect(screen.getByTestId('asset-list-card').textContent).toContain('Hero set'));
    expect(getList).toHaveBeenCalledTimes(2);
  });

  it('shows the detail an edit returned without a second read and tells the parent', async () => {
    const updated = detail({ version: 2, title: 'Hero set v2', items: [item({ name: 'Role B' })] });
    const client = clientWith(vi.fn(async () => detail()));
    client.edit = vi.fn(async () => updated) as unknown as AssetListClient['edit'];
    const onEdited = vi.fn();
    renderLoader(client, { onEdited });

    await screen.findByTestId('asset-list-card');
    fireEvent.click(screen.getByTestId('asset-list-edit'));
    fireEvent.click(screen.getByTestId('asset-list-save'));

    await waitFor(() => expect(onEdited).toHaveBeenCalledWith(updated));
    // The returned detail replaces the cached one; the loader does not re-read.
    await waitFor(() => expect(screen.getByTestId('asset-list-card').textContent).toContain('Hero set v2'));
    expect(client.getList).toHaveBeenCalledTimes(1);
  });

  it('re-reads the list on an edit conflict and locks the stale draft', async () => {
    const getList = vi.fn()
      .mockResolvedValueOnce(detail())
      .mockResolvedValue(detail({ version: 2, items: [item({ name: 'Server role' })] }));
    const client = clientWith(getList);
    client.edit = vi.fn().mockRejectedValue(
      new AssetListError('conflict', 409, { code: 'conflict', detail: 'error.conflict' }),
    ) as unknown as AssetListClient['edit'];
    const onStale = vi.fn();
    renderLoader(client, { onStale });

    await screen.findByTestId('asset-list-card');
    fireEvent.click(screen.getByTestId('asset-list-edit'));
    fireEvent.change(screen.getByTestId('asset-list-item-name-0'), { target: { value: 'Local role' } });
    fireEvent.click(screen.getByTestId('asset-list-save'));

    await waitFor(() => expect(screen.getByTestId('asset-list-error').textContent).toBe(
      messages['ui.asset_list.edit_conflict'],
    ));
    // The conflict re-reads the detail and tells the parent to refresh its
    // summary; the newer version locks the draft until the person explicitly
    // reloads, and the local edit is still there.
    await waitFor(() => expect(getList).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(onStale).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.getByTestId('asset-list-edit-stale')).toBeTruthy());
    expect((screen.getByTestId('asset-list-item-name-0') as HTMLInputElement).value).toBe('Local role');
    expect((screen.getByTestId('asset-list-save') as HTMLButtonElement).disabled).toBe(true);
  });

  // #1430: the top bar's poll already reads the project's run summaries. The card follows it instead of polling.
  it('reads the detail again when the polled run summary changes, and shows the pause', async () => {
    const run = (status: string, version: string, pause_reason = '') => ({
      status, version, pause_reason,
      item_counts: { todo: 1, working: 1, review: 0, accepted: 0, returned: 0, failed: 0, skipped: 0 },
    });
    const confirmed = { status: 'confirmed', effective_status: 'confirmed' };
    const running = run('running', '2026-11-18T01:00:00Z');
    const paused = run('paused', '2026-11-18T02:00:00Z', 'failure');
    const getList = vi.fn()
      .mockResolvedValueOnce(detail({ ...confirmed, run: running }))
      .mockResolvedValue(detail({ ...confirmed, run: paused }));
    const client = clientWith(getList);
    let poll: (lists: AssetListSummary[]) => Promise<unknown> = async () => undefined;
    function Poll() {
      const { mutate } = useSWRConfig();
      poll = (lists) => mutate(['asset-list-run', 'prj_1', ''], lists, { revalidate: false });
      return null;
    }
    render(
      <SWRConfig value={{ provider: () => new Map(), dedupingInterval: 0, shouldRetryOnError: false }}>
        <Poll />
        <AssetListCardLoader summary={summary(confirmed)} schema={schema} client={client} />
      </SWRConfig>,
    );
    await screen.findByTestId('asset-list-run-pause');
    await act(async () => { await poll([summary({ ...confirmed, run: running })]); });
    expect(getList).toHaveBeenCalledTimes(1);

    await act(async () => { await poll([summary({ ...confirmed, run: paused })]); });
    await screen.findByTestId('asset-list-run-resume');
    expect(screen.queryByTestId('asset-list-run-pause')).toBeNull();
    expect(getList).toHaveBeenCalledTimes(2);
    expect(client.listProjectLists).not.toHaveBeenCalled();
  });

  // #1437: another tab confirmed the list; this page learns it from the listing it reads when its turn ends.
  describe('a listing that differs from the detail', () => {
    const confirmed = { status: 'confirmed', effective_status: 'confirmed', updated_at: '2026-11-18T01:00:00Z' };
    const page = (client: AssetListClient, listed: AssetListSummary) => (
      <SWRConfig value={{ provider: () => cache, dedupingInterval: 0, shouldRetryOnError: false }}>
        <AssetListCardLoader summary={listed} schema={schema} client={client} />
      </SWRConfig>
    );
    let cache = new Map();
    // SWR starts a read of a mounting card on the next frame, so one frame and one task later every read has started and
    // its mocked answer is on screen; no length of time is assumed.
    const settle = () => act(async () => {
      await new Promise<void>((resolve) => { requestAnimationFrame(() => { setTimeout(resolve, 0); }); });
    });
    const open = async (getList: ReturnType<typeof vi.fn>) => {
      cache = new Map();
      const client = clientWith(getList);
      const view = render(page(client, summary()));
      await screen.findByTestId('asset-list-card');
      return async (listed: AssetListSummary) => { view.rerender(page(client, listed)); await settle(); };
    };

    it('reads the detail once and shows the confirmation', async () => {
      const getList = vi.fn().mockResolvedValueOnce(detail()).mockResolvedValue(detail({ ...confirmed, version: 2 }));
      const list = await open(getList);
      expect(screen.getByTestId('asset-list-confirm')).toBeTruthy();
      await list(summary(confirmed));
      expect(screen.queryByTestId('asset-list-confirm')).toBeNull();
      expect(screen.getByTestId('asset-list-status').textContent).toBe(
        schema.asset_list!.states.find((state) => state.id === 'confirmed')!.label,
      );
      await list(summary(confirmed));
      expect(getList).toHaveBeenCalledTimes(2);
    });

    it('does not repeat the read when the answer still differs, and ignores a listing older than the detail', async () => {
      const getList = vi.fn(async () => detail());
      const list = await open(getList);
      await list(summary(confirmed));
      await list(summary(confirmed));
      expect(getList).toHaveBeenCalledTimes(2);
      await list(summary({ status: 'rejected', effective_status: 'rejected', updated_at: '2026-11-17T00:00:00Z' }));
      expect(getList).toHaveBeenCalledTimes(2);
    });

    it('leaves an open draft alone and reads once its editing ends', async () => {
      const getList = vi.fn().mockResolvedValueOnce(detail()).mockResolvedValue(detail({ ...confirmed, version: 2 }));
      const list = await open(getList);
      fireEvent.click(screen.getByTestId('asset-list-edit'));
      fireEvent.change(screen.getByTestId('asset-list-item-name-0'), { target: { value: 'Local role' } });
      await list(summary(confirmed));
      expect(getList).toHaveBeenCalledTimes(1);
      expect((screen.getByTestId('asset-list-item-name-0') as HTMLInputElement).value).toBe('Local role');
      fireEvent.click(screen.getByTestId('asset-list-cancel'));
      await settle();
      expect(getList).toHaveBeenCalledTimes(2);
      expect(screen.queryByTestId('asset-list-edit')).toBeNull();
    });

    it('leaves a draft alone that is open in the other card of the same list', async () => {
      cache = new Map();
      const getList = vi.fn().mockResolvedValueOnce(detail()).mockResolvedValue(detail({ ...confirmed, version: 2 }));
      const client = clientWith(getList);
      const cards = (listed: AssetListSummary) => (
        <SWRConfig value={{ provider: () => cache, dedupingInterval: 60_000, shouldRetryOnError: false }}>
          <div data-testid="panel"><AssetListCardLoader summary={summary()} schema={schema} client={client} variant="panel" /></div>
          <div data-testid="chat"><AssetListCardLoader summary={listed} schema={schema} client={client} /></div>
        </SWRConfig>
      );
      const view = render(cards(summary()));
      const panel = within(screen.getByTestId('panel'));
      fireEvent.click(await panel.findByTestId('asset-list-edit'));
      fireEvent.change(panel.getByTestId('asset-list-item-name-0'), { target: { value: 'Local role' } });
      view.rerender(cards(summary(confirmed)));
      await settle();
      expect(getList).toHaveBeenCalledTimes(1);
      expect((panel.getByTestId('asset-list-item-name-0') as HTMLInputElement).value).toBe('Local role');
      fireEvent.click(panel.getByTestId('asset-list-cancel'));
      await settle();
      expect(getList).toHaveBeenCalledTimes(2);
      expect(screen.queryByTestId('asset-list-edit')).toBeNull();
    });

    it.each(['focus', 'online'])('makes up for the read a draft held back on %s, though the listing says nothing new', async (event) => {
      const getList = vi.fn().mockResolvedValueOnce(detail()).mockResolvedValue(detail({ ...confirmed, version: 2 }));
      await open(getList);
      fireEvent.click(screen.getByTestId('asset-list-edit'));
      await settle();
      act(() => { window.dispatchEvent(new Event(event)); });
      await settle();
      expect(getList).toHaveBeenCalledTimes(1);
      fireEvent.click(screen.getByTestId('asset-list-cancel'));
      await settle();
      expect(getList).toHaveBeenCalledTimes(2);
      expect(screen.queryByTestId('asset-list-confirm')).toBeNull();
    });

    it('counts a draft once in strict mode, however often it is opened, and reads again after each way out', async () => {
      cache = new Map();
      const getList = vi.fn(async () => detail());
      const edit = vi.fn(async () => detail());
      const client = { ...clientWith(getList), edit } as unknown as AssetListClient;
      const cards = (both: boolean) => (
        <React.StrictMode>
          <SWRConfig value={{ provider: () => cache, dedupingInterval: 0, focusThrottleInterval: 0, shouldRetryOnError: false }}>
            {both ? <div data-testid="chat"><AssetListCardLoader summary={summary()} schema={schema} client={client} /></div> : null}
            <div data-testid="panel"><AssetListCardLoader summary={summary()} schema={schema} client={client} variant="panel" /></div>
          </SWRConfig>
        </React.StrictMode>
      );
      const view = render(cards(true));
      const chat = within(screen.getByTestId('chat'));
      const panel = within(screen.getByTestId('panel'));
      await chat.findByTestId('asset-list-edit');
      const readsOnFocus = async () => {
        await settle();
        const before = getList.mock.calls.length;
        act(() => { window.dispatchEvent(new Event('focus')); });
        await settle();
        return getList.mock.calls.length > before;
      };
      for (let round = 0; round < 3; round += 1) {
        fireEvent.click(chat.getByTestId('asset-list-edit'));
        fireEvent.click(chat.getByTestId('asset-list-cancel'));
      }
      expect(await readsOnFocus()).toBe(true);

      fireEvent.click(chat.getByTestId('asset-list-edit'));
      fireEvent.click(panel.getByTestId('asset-list-edit'));
      expect(await readsOnFocus()).toBe(false);
      fireEvent.click(panel.getByTestId('asset-list-save'));
      await waitFor(() => expect(panel.queryByTestId('asset-list-save')).toBeNull());
      expect(edit).toHaveBeenCalledTimes(1);
      expect(await readsOnFocus()).toBe(false);

      view.rerender(cards(false));
      expect(await readsOnFocus()).toBe(true);
    });

    it('makes up for the first read of a card that opened while the other one had a draft', async () => {
      cache = new Map();
      const getList = vi.fn().mockResolvedValueOnce(detail()).mockResolvedValue(detail({ ...confirmed, version: 2 }));
      const client = clientWith(getList);
      const cards = (chat: boolean, panel: boolean) => (
        <SWRConfig value={{ provider: () => cache, dedupingInterval: 0, shouldRetryOnError: false }}>
          {chat ? <AssetListCardLoader summary={summary()} schema={schema} client={client} /> : null}
          {panel ? <AssetListCardLoader summary={summary()} schema={schema} client={client} variant="panel" /> : null}
        </SWRConfig>
      );
      const view = render(cards(true, false));
      fireEvent.click(await screen.findByTestId('asset-list-edit'));
      view.rerender(cards(false, true));
      await waitFor(() => expect(getList).toHaveBeenCalledTimes(2));
      await waitFor(() => expect(screen.queryByTestId('asset-list-confirm')).toBeNull());
    });

    // The project panel holds a draft, so the card in the conversation still shows version 1; another tab saved version 2.
    const staleCards = async (latest: AssetListDetail) => {
      cache = new Map();
      let stored = detail();
      const getList = vi.fn(async () => stored);
      const decide = vi.fn(async (_project: string, _list: string, _decision: string, version: number) => {
        if (version !== stored.version) throw new AssetListError('conflict', 409, { code: 'conflict' });
        stored = detail({ ...stored, ...confirmed, version: version + 1 });
        return stored;
      });
      const client = { ...clientWith(getList), decide } as unknown as AssetListClient;
      render(
        <SWRConfig value={{ provider: () => cache, dedupingInterval: 60_000, shouldRetryOnError: false }}>
          <div data-testid="panel"><AssetListCardLoader summary={summary()} schema={schema} client={client} variant="panel" /></div>
          <div data-testid="chat"><AssetListCardLoader summary={summary()} schema={schema} client={client} /></div>
        </SWRConfig>,
      );
      const panel = within(screen.getByTestId('panel'));
      const chat = within(screen.getByTestId('chat'));
      fireEvent.click(await panel.findByTestId('asset-list-edit'));
      fireEvent.change(panel.getByTestId('asset-list-item-name-0'), { target: { value: 'Local role' } });
      stored = latest;
      return { panel, chat, getList, decide };
    };

    it('shows what changed before a confirmation starts it, and keeps the draft of the other card', async () => {
      const { panel, chat, getList, decide } = await staleCards(detail({
        version: 2, updated_at: '2026-11-18T01:00:00Z', items: [item({ name: 'Role B' })],
      }));
      expect(chat.queryByText('Role B')).toBeNull();
      fireEvent.click(chat.getByTestId('asset-list-confirm'));
      await chat.findByText('Role B');
      expect(decide.mock.calls.map((call) => call[3])).toEqual([1]);
      expect(getList).toHaveBeenCalledTimes(2);
      expect(chat.getByTestId('asset-list-error').textContent).toBe(messages['ui.asset_list.decide_stale']);
      expect((panel.getByTestId('asset-list-item-name-0') as HTMLInputElement).value).toBe('Local role');
      expect(panel.getByTestId('asset-list-edit-stale')).toBeTruthy();

      // The person reads the new content before the next click.
      const now = vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 2000);
      fireEvent.click(chat.getByTestId('asset-list-confirm'));
      now.mockRestore();
      await waitFor(() => expect(chat.queryByTestId('asset-list-confirm')).toBeNull());
      expect(decide.mock.calls.map((call) => call[3])).toEqual([1, 2]);
      expect(chat.queryByTestId('asset-list-error')).toBeNull();
      // The confirmed list takes no edits any more: the draft ends, and its card says why.
      expect(panel.queryByTestId('asset-list-save')).toBeNull();
      expect(panel.getByTestId('asset-list-error').textContent).toBe(messages['ui.asset_list.edit_stale']);
    });

    it('confirms unchanged content with one request', async () => {
      const { chat, decide } = await staleCards(detail());
      fireEvent.click(chat.getByTestId('asset-list-confirm'));
      await waitFor(() => expect(chat.queryByTestId('asset-list-confirm')).toBeNull());
      expect(decide).toHaveBeenCalledTimes(1);
    });

    it('starts no read by itself while a draft is open: focus, reconnect, the polled run and a second card', async () => {
      cache = new Map();
      const getList = vi.fn().mockResolvedValueOnce(detail()).mockResolvedValue(detail({ ...confirmed, version: 2 }));
      const client = clientWith(getList);
      let poll: (lists: AssetListSummary[]) => Promise<unknown> = async () => undefined;
      function Poll() {
        const { mutate } = useSWRConfig();
        poll = (lists) => mutate(['asset-list-run', 'prj_1', ''], lists, { revalidate: false });
        return null;
      }
      const cards = (listed: AssetListSummary, second: boolean) => (
        <SWRConfig value={{ provider: () => cache, dedupingInterval: 0, focusThrottleInterval: 0, shouldRetryOnError: false }}>
          <Poll />
          <div data-testid="first"><AssetListCardLoader summary={listed} schema={schema} client={client} /></div>
          {second ? <AssetListCardLoader summary={listed} schema={schema} client={client} variant="panel" /> : null}
        </SWRConfig>
      );
      const view = render(cards(summary(), false));
      const first = within(screen.getByTestId('first'));
      fireEvent.click(await first.findByTestId('asset-list-edit'));
      fireEvent.change(first.getByTestId('asset-list-item-name-0'), { target: { value: 'Local role' } });
      await settle();
      act(() => { window.dispatchEvent(new Event('focus')); });
      await settle();
      act(() => { window.dispatchEvent(new Event('offline')); window.dispatchEvent(new Event('online')); });
      await settle();
      const run = { status: 'running', version: '2026-11-18T01:00:00Z', pause_reason: '', item_counts: { todo: 1 } };
      await act(async () => { await poll([summary({ ...confirmed, run } as Partial<AssetListSummary>)]); });
      view.rerender(cards(summary(), true));
      await settle();
      expect(getList).toHaveBeenCalledTimes(1);
      expect((first.getByTestId('asset-list-item-name-0') as HTMLInputElement).value).toBe('Local role');
      fireEvent.click(first.getByTestId('asset-list-cancel'));
      await settle();
      expect(screen.queryByTestId('asset-list-edit')).toBeNull();
      const reads = getList.mock.calls.length;
      expect(reads).toBeGreaterThan(1);
      act(() => { window.dispatchEvent(new Event('focus')); });
      await settle();
      expect(getList.mock.calls.length).toBeGreaterThan(reads);
    });
  });
});
