// @vitest-environment jsdom
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { SWRConfig } from 'swr';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { swrPollingConfig } from '@/lib/polling';
import { schemaText, type ProductSchema } from '@/lib/product-schema';
import { useConnectivityStore } from '@/store/connectivity-store';
import { WorkspaceBalance } from './workspace-balance';

const base = defaultCatalog.application as unknown as ProductSchema;
const current = vi.hoisted(() => ({ schema: undefined as unknown as ProductSchema }));
vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema: current.schema, text: (key: string) => schemaText(current.schema, key) }),
}));
vi.mock('@/hooks/use-auth', () => ({ useAuth: () => ({ user: { id: 'owner1' } }) }));

// jsdom's PointerEvent is not exposed here, and the hover reads pointerType.
class MousePointerEvent extends MouseEvent {
  readonly pointerType = 'mouse';
}

const row = (provider: string, name: string, state = 'normal', queued = 0, running = 0, failure_rate: number | null = null) =>
  ({ provider, name, state, queued, running, failure_rate });

let visibility: DocumentVisibilityState = 'visible';
let statusBody: unknown;
let statusCode = 200;
let balanceBody: unknown;
let statusReads = 0;

beforeEach(() => {
  current.schema = structuredClone(base);
  visibility = 'visible';
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
  useConnectivityStore.setState({ online: true, sessionExpired: false, reconnectTick: 0 });
  vi.stubGlobal('PointerEvent', MousePointerEvent);
  statusReads = 0;
  statusCode = 200;
  statusBody = { window_seconds: 600, providers: [row('meshy', 'Meshy AI'), row('openai', 'OpenAI', 'normal', 1200, 5, 0.03)] };
  balanceBody = { accounts: [{ provider: 'meshy', price_mode: 'native', native_balance: { unit: 'meshy.credit', unit_label: 'credits', amount: '42' } }] };
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
    if (String(input) === '/api/v1/provider-status') {
      statusReads += 1;
      return new Response(JSON.stringify(statusBody), { status: statusCode });
    }
    return new Response(JSON.stringify(balanceBody), { status: 200 });
  }));
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const show = () => render(
  <SWRConfig value={{ ...swrPollingConfig, provider: () => new Map(), dedupingInterval: 0, shouldRetryOnError: false }}>
    <WorkspaceBalance />
  </SWRConfig>,
);
// The open popover adds focus guards that are buttons too.
const trigger = () => document.querySelector<HTMLElement>('button[aria-haspopup="dialog"]')!;
const cells = (provider: string) => {
  const line = document.querySelector(`tr[data-provider="${provider}"]`)!;
  return [...line.children].map((cell) => cell.textContent);
};

describe('provider status in the balance popover (#1263)', () => {
  it('grows with its content and draws no scrollbar, while a short window can still scroll it (#1460)', async () => {
    show();
    fireEvent.click(trigger());
    await screen.findByRole('table');
    const classes = screen.getByRole('dialog').className.split(/\s+/);
    expect(classes.filter((name) => name.startsWith('max-h-'))).toEqual(['max-h-(--available-height)']);
    expect(classes).toEqual(expect.arrayContaining(['overflow-y-auto', '[scrollbar-width:none]', '[&::-webkit-scrollbar]:hidden']));
  });

  it('lists the balances first and then every provider, with no rate as a dash and not as 0%', async () => {
    show();
    fireEvent.click(trigger());
    const table = await screen.findByRole('table');
    expect(within(table).getAllByRole('columnheader').map((cell) => cell.textContent)).toEqual(['状态', '供应商', '队列任务', '执行中', '失败率']);
    expect(cells('meshy')).toEqual(['正常', 'Meshy AI', '0', '0', '—']);
    // OpenAI has no balance account and is listed all the same.
    expect(cells('openai')).toEqual(['正常', 'OpenAI', '1,200', '5', '3%']);
    expect(screen.getByText(/最近 10 分钟内结束的任务/)).toBeTruthy();
    const balance = screen.getByText('账户余额');
    expect(balance.compareDocumentPosition(table) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(screen.queryByTestId('provider-status-attention')).toBeNull();
    expect(trigger().textContent).toContain('42');
  });

  it('marks the closed control when a provider is abnormal, in words too', async () => {
    statusBody = { window_seconds: 600, providers: [row('meshy', 'Meshy AI', 'abnormal', 0, 0, 0.5)] };
    show();
    await screen.findByTestId('provider-status-attention');
    await waitFor(() => expect(trigger().textContent).toContain('42'));
    expect(screen.getByRole('button', { name: /42.*有供应商异常$/ })).toBe(trigger());
    fireEvent.click(trigger());
    await screen.findByRole('table');
    expect(cells('meshy')).toEqual(['异常', 'Meshy AI', '0', '0', '50%']);
  });

  it('shows an unavailable provider in the table only, without marking the control', async () => {
    statusBody = { window_seconds: 600, providers: [row('matting', '背景去除', 'unavailable', 0, 0, null)] };
    show();
    fireEvent.click(trigger());
    await screen.findByRole('table');
    expect(cells('matting')).toEqual(['不可用', '背景去除', '0', '0', '—']);
    expect(screen.queryByTestId('provider-status-attention')).toBeNull();
    expect(trigger().textContent).not.toContain('有供应商异常');
  });

  it('keeps the balances when the status cannot be read', async () => {
    statusCode = 500;
    show();
    fireEvent.click(trigger());
    expect(await screen.findByText('供应商状态读取失败，请稍后再看。')).toBeTruthy();
    expect(screen.queryByRole('table')).toBeNull();
    expect(trigger().textContent).toContain('42');
    expect(screen.getByText('Tripo')).toBeTruthy();
  });

  it('keeps the last numbers, and says so, when a refresh fails', async () => {
    statusBody = { window_seconds: 600, providers: [row('openai', 'OpenAI', 'abnormal', 1200, 5, 0.03)] };
    show();
    await screen.findByTestId('provider-status-attention');
    statusCode = 500;
    fireEvent.click(trigger());
    expect(await screen.findByText('供应商状态刷新失败，下面是上次读到的数据。')).toBeTruthy();
    expect(cells('openai')).toEqual(['异常', 'OpenAI', '1,200', '5', '3%']);
  });

  it('stays open when the mouse press follows the hover that opened it, and closes on the next press', async () => {
    show();
    fireEvent.pointerEnter(trigger());
    await screen.findByRole('table');
    fireEvent.click(trigger());
    expect(trigger().getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(trigger());
    expect(trigger().getAttribute('aria-expanded')).toBe('false');
  });

  it('closes on the first keyboard press while the mouse rests on the control', async () => {
    show();
    fireEvent.pointerEnter(trigger());
    await screen.findByRole('table');
    fireEvent.keyDown(trigger(), { key: 'Enter' });
    fireEvent.click(trigger());
    expect(trigger().getAttribute('aria-expanded')).toBe('false');
  });

  it('forgets the hover once the pointer has left, so the next press closes what the keyboard opened', async () => {
    show();
    fireEvent.pointerEnter(trigger());
    await screen.findByRole('table');
    fireEvent.pointerLeave(trigger());
    await waitFor(() => expect(trigger().getAttribute('aria-expanded')).toBe('false'));
    const matches = trigger().matches.bind(trigger());
    vi.spyOn(trigger(), 'matches').mockImplementation((selector) => selector === ':focus-visible' || matches(selector));
    fireEvent.keyDown(document.body, { key: 'Tab' });
    fireEvent.focus(trigger());
    expect(trigger().getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(trigger());
    expect(trigger().getAttribute('aria-expanded')).toBe('false');
  });

  it('stays closed when the focus comes back after the pointer has left, so the next hover starts afresh', async () => {
    show();
    fireEvent.pointerEnter(trigger());
    await screen.findByRole('table');
    // The press makes it the person's own popover, so closing hands the focus back (#1280: a mere hover does not).
    fireEvent.click(trigger());
    fireEvent.pointerLeave(trigger());
    await waitFor(() => expect(document.activeElement).toBe(trigger()));
    expect(trigger().getAttribute('aria-expanded')).toBe('false');
    fireEvent.pointerEnter(trigger());
    fireEvent.click(trigger());
    expect(trigger().getAttribute('aria-expanded')).toBe('true');
  });

  it('leaves the focus where the person is typing when the pointer only passes over it (#1280)', async () => {
    show();
    const field = document.body.appendChild(document.createElement('textarea'));
    try {
      field.focus();
      fireEvent.pointerEnter(trigger());
      await screen.findByRole('table');
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 50)); });
      expect(document.activeElement).toBe(field);
      fireEvent.pointerLeave(trigger());
      await waitFor(() => expect(screen.queryByRole('table')).toBeNull());
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 50)); });
      expect(document.activeElement).toBe(field);
      // Escape on a popover that only the hover opened leaves it there as well.
      fireEvent.pointerEnter(trigger());
      await screen.findByRole('table');
      fireEvent.keyDown(field, { key: 'Escape' });
      await waitFor(() => expect(screen.queryByRole('table')).toBeNull());
      expect(document.activeElement).toBe(field);
    } finally {
      field.remove();
    }
  });

  it('takes the focus when pressed and hands it back to the control on Escape (#1280)', async () => {
    show();
    fireEvent.click(trigger());
    const table = await screen.findByRole('table');
    await waitFor(() => expect(screen.getByRole('dialog').contains(document.activeElement)).toBe(true));
    fireEvent.keyDown(table, { key: 'Escape' });
    await waitFor(() => expect(document.activeElement).toBe(trigger()));
    expect(trigger().getAttribute('aria-expanded')).toBe('false');
  });

  it('stays named after the balance when the declared accounts cannot be read', async () => {
    balanceBody = null;
    show();
    fireEvent.click(trigger());
    await screen.findByRole('table');
    expect(trigger().textContent).toBe('余额暂无数据');
  });

  it('stays usable without any balance account', async () => {
    current.schema.runtime.http.legacy_provider_balance.accounts = [];
    show();
    expect(trigger().textContent).toBe('供应商状态');
    fireEvent.click(trigger());
    await screen.findByRole('table');
    expect(cells('openai')[1]).toBe('OpenAI');
  });

  it('shows the balance alone on a server without the status', async () => {
    delete current.schema.provider_status;
    delete current.schema.runtime.http.routes.provider_status;
    show();
    fireEvent.click(trigger());
    expect(await screen.findByText('账户余额')).toBeTruthy();
    expect(screen.queryByTestId('provider-status')).toBeNull();
    expect(statusReads).toBe(0);
  });

  it('reads on opening, often while open, seldom while closed and never in a hidden tab', async () => {
    vi.useFakeTimers();
    const advance = (milliseconds: number) => act(async () => { await vi.advanceTimersByTimeAsync(milliseconds); });
    const { refresh_milliseconds: closed, open_refresh_milliseconds: opened } = base.provider_status!;
    show();
    await advance(10);
    expect(statusReads).toBe(1);
    await advance(closed - 1000);
    expect(statusReads).toBe(1);
    await advance(1000);
    expect(statusReads).toBe(2);
    fireEvent.click(trigger());
    await advance(10);
    expect(statusReads).toBe(3);
    await advance(opened * 3);
    expect(statusReads).toBe(6);
    visibility = 'hidden';
    await act(async () => { document.dispatchEvent(new Event('visibilitychange')); });
    await advance(closed * 5);
    expect(statusReads).toBe(6);
  });
});
