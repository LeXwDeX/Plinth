// @vitest-environment jsdom
import React from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { SWRConfig } from 'swr';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ProductSchema } from '@/lib/product-schema';
import { useChatStore, type ChatSession } from '@/store/chat-store';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

const schema = defaultCatalog.application as unknown as ProductSchema;

const fake = vi.hoisted(() => ({
  listSessionPage: vi.fn(),
  markSessionViewed: vi.fn(),
  getSession: vi.fn(),
}));

vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema: defaultCatalog.application }),
}));
vi.mock('@/lib/chat/browser-client', async (importOriginal) => {
  const original = await importOriginal<typeof import('@/lib/chat/browser-client')>();
  return { ...original, createChatBrowserClient: () => fake };
});

import { SessionMenu, SessionUnreadMarker } from './session-menu';

const session = (id: string, extra: Partial<ChatSession> = {}): ChatSession => ({
  id,
  title: `title-${id}`,
  createdAt: '2026-12-14T00:00:00Z',
  updatedAt: '2026-12-14T00:00:00Z',
  ...extra,
});

const page = (sessions: ChatSession[], unreadSessions = 0) => ({ sessions, nextCursor: '', total: sessions.length, unreadSessions });
const triggerDot = () => screen.queryByTestId('studio-session-menu-unread');

function mount() {
  return render(
    <SWRConfig value={{ provider: () => new Map(), dedupingInterval: 0 }}>
      <SessionMenu />
    </SWRConfig>,
  );
}

beforeEach(() => {
  // jsdom has no element scrolling; the list scrolls itself to the top on each page.
  Element.prototype.scrollTo = () => undefined;
  fake.markSessionViewed.mockReset().mockResolvedValue(undefined);
  fake.listSessionPage.mockReset().mockResolvedValue(page([], 0));
  fake.getSession.mockReset();
  useWorkspaceStore.setState({ trackedTasks: [] });
  useChatStore.setState({ sessions: [session('a'), session('b')], activeSessionId: 'a' });
});
afterEach(() => cleanup());

describe('unread marker on a session row (#1174)', () => {
  it('shows nothing without unread news and a named dot with it, from Schema text', () => {
    const { container, rerender } = render(<SessionUnreadMarker schema={schema} count={0} />);
    expect(container.firstChild).toBeNull();
    rerender(<SessionUnreadMarker schema={schema} count={3} />);
    expect(screen.getByRole('img').getAttribute('aria-label')).toBe('有 3 项新进展未查看');
  });
});

describe('session menu read state (#1174)', () => {
  it('shows the summary dot on the trigger when OTHER sessions have unread news, named from the Schema', async () => {
    fake.listSessionPage.mockResolvedValue(page([], 2));
    mount();
    const dot = await screen.findByTestId('studio-session-menu-unread');
    expect(dot.getAttribute('aria-label')).toBe('其他会话有未查看的新进展');
    // The trigger's own aria-label is its name, so the dot reaches assistive technology as its description.
    expect(screen.getByTestId('studio-session-menu').getAttribute('aria-describedby')).toBe(dot.id);
    expect(dot.id).toBeTruthy();
    // The read leaves the shown session out, so a finished task of it never lights the dot.
    expect(fake.listSessionPage).toHaveBeenCalledWith(expect.objectContaining({ excludeSession: 'a', limit: 1 }));
  });

  it('has no dot when nothing else is unread', async () => {
    mount();
    await waitFor(() => expect(fake.listSessionPage).toHaveBeenCalled());
    expect(triggerDot()).toBeNull();
    expect(screen.getByTestId('studio-session-menu').hasAttribute('aria-describedby')).toBe(false);
  });

  it('reports the shown session viewed with a keepalive request when the page goes away', async () => {
    mount();
    await waitFor(() => expect(fake.markSessionViewed).toHaveBeenCalledTimes(1));
    act(() => { window.dispatchEvent(new Event('pagehide')); });
    expect(fake.markSessionViewed).toHaveBeenLastCalledWith('a', { keepalive: true });
    // After a switch the listener reports the new session, not the one left.
    act(() => useChatStore.getState().setActiveSession('b'));
    await waitFor(() => expect(fake.markSessionViewed.mock.calls.map((call) => call[0])).toEqual(['a', 'a', 'a', 'b']));
    act(() => { window.dispatchEvent(new Event('pagehide')); });
    expect(fake.markSessionViewed).toHaveBeenLastCalledWith('b', { keepalive: true });
  });

  it('marks the shown session viewed on opening it and again on leaving it, then reads the dot again', async () => {
    fake.listSessionPage.mockResolvedValue(page([], 1));
    mount();
    await waitFor(() => expect(fake.markSessionViewed).toHaveBeenCalledWith('a'));
    expect(triggerDot()).not.toBeNull();
    fake.listSessionPage.mockResolvedValue(page([], 0));
    act(() => useChatStore.getState().setActiveSession('b'));
    await waitFor(() => expect(fake.markSessionViewed.mock.calls.map((call) => call[0])).toEqual(['a', 'a', 'b']));
    await waitFor(() => expect(triggerDot()).toBeNull());
    expect(fake.listSessionPage).toHaveBeenLastCalledWith(expect.objectContaining({ excludeSession: 'b' }));
  });

  it('marks the shown session viewed when one of its tasks reaches a terminal state, and not for another session', async () => {
    mount();
    await waitFor(() => expect(fake.markSessionViewed).toHaveBeenCalledTimes(1));
    const task = (taskId: string, sessionId: string, terminal: boolean) => ({ taskId, sessionId, terminal }) as unknown as TrackedTask;
    act(() => useWorkspaceStore.setState({ trackedTasks: [task('t1', 'a', false), task('t2', 'b', false)] }));
    expect(fake.markSessionViewed).toHaveBeenCalledTimes(1);
    act(() => useWorkspaceStore.setState({ trackedTasks: [task('t1', 'a', false), task('t2', 'b', true)] }));
    expect(fake.markSessionViewed).toHaveBeenCalledTimes(1);
    act(() => useWorkspaceStore.setState({ trackedTasks: [task('t1', 'a', true), task('t2', 'b', true)] }));
    await waitFor(() => expect(fake.markSessionViewed).toHaveBeenCalledTimes(2));
    expect(fake.markSessionViewed).toHaveBeenLastCalledWith('a');
  });

  it('does not read switching to a session with more finished tasks as a task just finishing there', async () => {
    const task = (taskId: string, sessionId: string) => ({ taskId, sessionId, terminal: true }) as unknown as TrackedTask;
    useWorkspaceStore.setState({ trackedTasks: [task('t1', 'b'), task('t2', 'b')] });
    mount();
    await waitFor(() => expect(fake.markSessionViewed).toHaveBeenCalledTimes(1));
    act(() => useChatStore.getState().setActiveSession('b'));
    await waitFor(() => expect(fake.markSessionViewed.mock.calls.map((call) => call[0])).toEqual(['a', 'a', 'b']));
    // Give a stray extra report the chance to land before checking there was none.
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); });
    expect(fake.markSessionViewed.mock.calls.map((call) => call[0])).toEqual(['a', 'a', 'b']);
  });

  it('marks unread rows in the open list, never the shown one, and a failed write only leaves things as they were', async () => {
    fake.markSessionViewed.mockRejectedValue(new Error('offline'));
    fake.listSessionPage.mockImplementation(async (query: { limit: number }) => query.limit === 1
      ? page([], 1)
      : page([session('a', { unreadTaskCount: 1 }), session('b', { unreadTaskCount: 2 }), session('c')], 1));
    mount();
    fireEvent.click(screen.getByTestId('studio-session-menu'));
    await screen.findAllByTestId('studio-session-row');
    const rows = screen.getAllByTestId('studio-session-row');
    expect(rows).toHaveLength(3);
    const marker = (row: HTMLElement) => row.querySelector('[data-testid="studio-session-unread"]');
    expect(marker(rows[0])).toBeNull();
    expect(marker(rows[1])?.getAttribute('aria-label')).toBe('有 2 项新进展未查看');
    expect(marker(rows[2])).toBeNull();
    // Only a hint: the failed write raised no alert, and the list stays usable.
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(screen.getByTestId('studio-session-new')).toBeTruthy();
  });
});
