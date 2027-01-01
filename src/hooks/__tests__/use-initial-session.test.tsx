// @vitest-environment jsdom
import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { useInitialSession } from '@/hooks/use-initial-session';
import { ChatBrowserError, type ChatBrowserClient } from '@/lib/chat/browser-client';
import type { ProductSchema } from '@/lib/product-schema';
import { useChatStore, type ChatSession } from '@/store/chat-store';

const toast = vi.hoisted(() => ({ error: vi.fn(), dismiss: vi.fn() }));
vi.mock('sonner', () => ({ toast }));

const schema = defaultCatalog.application as unknown as ProductSchema;
const session = (id: string): ChatSession => ({ id, title: id, createdAt: '', updatedAt: '' });
const getSession = vi.fn();
const listSessionPage = vi.fn();
const createSession = vi.fn();
const client = { getSession, listSessionPage, createSession } as unknown as ChatBrowserClient;
const active = () => useChatStore.getState().activeSessionId;
const pass = (milliseconds: number) => act(() => vi.advanceTimersByTimeAsync(milliseconds));

beforeEach(() => {
  vi.useFakeTimers();
  for (const mock of [toast.error, toast.dismiss, getSession, listSessionPage, createSession]) mock.mockReset();
  listSessionPage.mockResolvedValue({ sessions: [session('latest')], nextCursor: '', total: 1 });
  useChatStore.setState({ sessions: [], activeSessionId: null, sessionsLoaded: false });
  window.history.replaceState(null, '', '/?session=named');
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

it('keeps the address, says so and opens the named session once it can be read (#1446)', async () => {
  getSession.mockRejectedValueOnce(new ChatBrowserError('', 429)).mockResolvedValue(session('named'));
  renderHook(() => useInitialSession(client, schema));
  await pass(0);
  expect(active()).toBeNull();
  expect(window.location.search).toBe('?session=named');
  expect(toast.error).toHaveBeenCalledWith(schema.content.messages['ui.chat.toast.open_session_retrying'], expect.objectContaining({ duration: Infinity }));
  await pass(1000);
  expect(active()).toBe('named');
  expect(toast.dismiss).toHaveBeenCalled();
  expect(listSessionPage).not.toHaveBeenCalled();
});

describe('a named session that keeps failing (#1490)', () => {
  const text = (key: string) => schema.content.messages[key];
  const notice = () => toast.error.mock.lastCall as [string, { action: { label: string; onClick: () => void }; cancel?: { label: string; onClick: () => void } }];
  beforeEach(() => { getSession.mockRejectedValue(Object.assign(new ChatBrowserError('', 503), { serverAnswered: true })); });

  it('opens no other session by itself and offers both ways on', async () => {
    renderHook(() => useInitialSession(client, schema));
    await pass(600_000);
    expect(active()).toBeNull();
    expect(listSessionPage).not.toHaveBeenCalled();
    expect(window.location.search).toBe('?session=named');
    expect(notice()[1].action.label).toBe(text('ui.chat.toast.reply_stalled.retry'));
    expect(notice()[1].cancel?.label).toBe(text('ui.chat.toast.open_session_latest'));
    expect(text('ui.chat.toast.open_session_latest')).toBeTruthy();
  });

  it('opens the latest other session in one press', async () => {
    listSessionPage.mockResolvedValue({ sessions: [session('named'), session('latest')], nextCursor: '', total: 2 });
    renderHook(() => useInitialSession(client, schema));
    await pass(600_000);
    const reads = getSession.mock.calls.length;
    act(() => notice()[1].cancel!.onClick());
    await pass(600_000);
    expect(active()).toBe('latest');
    expect(createSession).not.toHaveBeenCalled();
    expect(getSession).toHaveBeenCalledTimes(reads);
  });

  it('starts a new session when the person has no other', async () => {
    listSessionPage.mockResolvedValue({ sessions: [session('named')], nextCursor: '', total: 1 });
    createSession.mockResolvedValue(session('new'));
    renderHook(() => useInitialSession(client, schema));
    await pass(0);
    act(() => notice()[1].cancel!.onClick());
    await pass(0);
    expect(active()).toBe('new');
  });

  it('says so and keeps both ways when the latest cannot be opened either', async () => {
    listSessionPage.mockRejectedValue(new ChatBrowserError('', 503));
    renderHook(() => useInitialSession(client, schema));
    await pass(600_000);
    act(() => notice()[1].cancel!.onClick());
    await pass(0);
    expect(active()).toBeNull();
    expect(notice()[0]).toBe(text('ui.chat.toast.open_session_latest_failed'));
    expect(notice()[1].cancel).toBeDefined();
    getSession.mockResolvedValue(session('named'));
    act(() => notice()[1].action.onClick());
    await pass(0);
    expect(active()).toBe('named');
  });

  it('shows the answer to a press under another id, because sonner takes the pressed notice away later', async () => {
    const id = () => (notice()[1] as unknown as { id: string }).id;
    listSessionPage.mockRejectedValue(new ChatBrowserError('', 503));
    const { unmount } = renderHook(() => useInitialSession(client, schema));
    await pass(600_000);
    for (const way of ['cancel', 'action'] as const) {
      const pressed = id();
      act(() => notice()[1][way]!.onClick());
      await pass(0);
      expect(id()).not.toBe(pressed);
    }
    const shown = id();
    unmount();
    expect(toast.dismiss).toHaveBeenLastCalledWith(shown);
  });

  it('leaves the notice without the second way for a Schema that has no words for it', async () => {
    const { 'ui.chat.toast.open_session_latest': _gone, ...messages } = schema.content.messages;
    const older = { ...schema, content: { ...schema.content, messages } } as ProductSchema;
    renderHook(() => useInitialSession(client, older));
    await pass(0);
    expect(notice()[1].cancel).toBeUndefined();
  });
});

it('leaves an ended login to its own banner and does not promise a retry', async () => {
  getSession.mockRejectedValue(Object.assign(new ChatBrowserError('', 401), { serverAnswered: true }));
  renderHook(() => useInitialSession(client, schema));
  await pass(60_000);
  expect(getSession).toHaveBeenCalledTimes(1);
  expect(toast.error).not.toHaveBeenCalled();
  expect(window.location.search).toBe('?session=named');
  // Signed in again in another tab: coming back reads it once more.
  getSession.mockResolvedValue(session('named'));
  act(() => { window.dispatchEvent(new Event('focus')); });
  await pass(0);
  expect(active()).toBe('named');
});

it('stops trying once the person opened another session', async () => {
  getSession.mockRejectedValue(new TypeError('Failed to fetch'));
  renderHook(() => useInitialSession(client, schema));
  await pass(0);
  act(() => useChatStore.getState().addSession(session('other')));
  await pass(60_000);
  expect(getSession).toHaveBeenCalledTimes(1);
  expect(active()).toBe('other');
  // Deleting it is the menu's business: page load does not open or create a session a second time.
  act(() => useChatStore.getState().removeSession('other'));
  await pass(60_000);
  expect(getSession).toHaveBeenCalledTimes(1);
  expect(createSession).not.toHaveBeenCalled();
});

it('creates a session once when there is none, and does not repeat a creation that failed', async () => {
  window.history.replaceState(null, '', '/');
  listSessionPage.mockResolvedValue({ sessions: [], nextCursor: '', total: 0 });
  createSession.mockRejectedValue(new Error('lost'));
  renderHook(() => useInitialSession(client, schema));
  await pass(60_000);
  expect(createSession).toHaveBeenCalledTimes(1);
  expect(toast.error).toHaveBeenCalledTimes(1);
});
