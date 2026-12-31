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
  createSession: vi.fn(),
}));
const provided = vi.hoisted(() => ({ schema: null as unknown }));

vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema: provided.schema ?? defaultCatalog.application }),
}));
vi.mock('@/lib/chat/browser-client', async (importOriginal) => {
  const original = await importOriginal<typeof import('@/lib/chat/browser-client')>();
  return { ...original, createChatBrowserClient: () => ({ ...fake }) };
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

  it('still opens another session while none is open because its read keeps failing (#1446)', async () => {
    useChatStore.setState({ sessions: [], activeSessionId: null });
    fake.listSessionPage.mockResolvedValue(page([session('b')]));
    mount();
    fireEvent.click(screen.getByTestId('studio-session-menu'));
    fireEvent.click(await screen.findByText('title-b'));
    expect(useChatStore.getState().activeSessionId).toBe('b');
  });

  it('does not take a model pick back when the rows on screen were read before it was stored (#1452)', async () => {
    const picks = (image: string | null) => ({ explicitModels: { image, 'model-3d': null } });
    const rows = [session('a', picks(null)), session('b', picks(null))];
    useChatStore.setState({ sessions: rows, activeSessionId: 'b' });
    fake.listSessionPage.mockImplementation(async (query: { excludeSession?: string }) => page(query.excludeSession ? [] : rows));
    mount();
    const open = async (id: string) => {
      fireEvent.click(screen.getByTestId('studio-session-menu'));
      fireEvent.click(await screen.findByRole('button', { name: new RegExp(`^title-${id}`) }));
      expect(useChatStore.getState().activeSessionId).toBe(id);
    };
    await open('a');
    act(() => useChatStore.getState().updateSessionModel('a', 'image', 'picked'));
    // From here on the list cannot be read (slow, or a rate limit): the rows of the last read stay on screen.
    fake.listSessionPage.mockImplementation(() => new Promise(() => undefined));
    await open('b');
    expect(useWorkspaceStore.getState().modelByDomain.image).toBeNull();
    await open('a');
    expect(useWorkspaceStore.getState().modelByDomain.image).toBe('picked');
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

describe('seen only while the page is visible, and the dot follows other sessions (#1205)', () => {
  let visibility: DocumentVisibilityState = 'visible';
  const show = (next: DocumentVisibilityState) => act(() => {
    visibility = next;
    document.dispatchEvent(new Event('visibilitychange'));
  });
  const task = (taskId: string, sessionId: string, terminal: boolean, extra: Partial<TrackedTask> = {}) => ({ taskId, sessionId, terminal, ...extra }) as unknown as TrackedTask;
  const track = (...tasks: TrackedTask[]) => act(() => useWorkspaceStore.setState({ trackedTasks: tasks }));
  const viewed = () => fake.markSessionViewed.mock.calls.map((call) => call[0]);
  // Gives a stray extra request the chance to land before checking there was none.
  const settle = () => act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); });

  beforeEach(() => {
    visibility = 'visible';
    Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => visibility });
  });
  afterEach(() => {
    Reflect.deleteProperty(document, 'visibilityState');
    provided.schema = null;
  });

  it('reports a task of the shown session that ended in a hidden page only once the page is visible again', async () => {
    mount();
    await waitFor(() => expect(viewed()).toEqual(['a']));
    track(task('t1', 'a', false));
    // Hiding the page reports what was seen up to now, once, in a request that outlives the page.
    show('hidden');
    expect(viewed()).toEqual(['a', 'a']);
    expect(fake.markSessionViewed).toHaveBeenLastCalledWith('a', { keepalive: true });
    track(task('t1', 'a', true));
    await settle();
    expect(viewed()).toEqual(['a', 'a']);
    show('visible');
    await waitFor(() => expect(viewed()).toEqual(['a', 'a', 'a']));
    // Nothing new ended: showing the page again reports nothing more.
    fake.markSessionViewed.mockClear();
    show('hidden');
    show('visible');
    await settle();
    expect(viewed()).toEqual(['a']);
  });

  it('does not report the result as seen when the page goes away, or leaves the session, without having been shown again', async () => {
    mount();
    await waitFor(() => expect(viewed()).toEqual(['a']));
    track(task('t1', 'a', false));
    show('hidden');
    track(task('t1', 'a', true));
    fake.markSessionViewed.mockClear();
    act(() => { window.dispatchEvent(new Event('pagehide')); });
    await settle();
    expect(viewed()).toEqual([]);
    act(() => useChatStore.getState().setActiveSession('b'));
    await waitFor(() => expect(viewed()).toEqual(['b']));
    show('visible');
    await settle();
    expect(viewed()).toEqual(['b']);
  });

  it('reports nothing when a hidden page is closed before a poll noticed that its task ended', async () => {
    mount();
    await waitFor(() => expect(viewed()).toEqual(['a']));
    track(task('t1', 'a', false));
    show('hidden');
    fake.markSessionViewed.mockClear();
    act(() => { window.dispatchEvent(new Event('pagehide')); });
    await settle();
    expect(viewed()).toEqual([]);
  });

  it('keeps the result unseen when the Schema is read again while the page is hidden', async () => {
    mount();
    await waitFor(() => expect(viewed()).toEqual(['a']));
    track(task('t1', 'a', false));
    show('hidden');
    fake.markSessionViewed.mockClear();
    const reread = async (title: string) => {
      provided.schema = { ...schema };
      act(() => useChatStore.setState({ sessions: [session('a', { title }), session('b')] }));
      await settle();
    };
    // Before a poll noticed the end, and after it.
    await reread('first');
    track(task('t1', 'a', true));
    await reread('second');
    expect(viewed()).toEqual([]);
    show('visible');
    await waitFor(() => expect(viewed()).toEqual(['a']));
  });

  it('lights the dot when a tracked task of another session ends, without marking that session viewed', async () => {
    mount();
    await waitFor(() => expect(viewed()).toEqual(['a']));
    track(task('t2', 'b', false));
    await settle();
    expect(triggerDot()).toBeNull();
    fake.listSessionPage.mockClear();
    fake.listSessionPage.mockResolvedValue(page([], 1));
    track(task('t2', 'b', true));
    await waitFor(() => expect(triggerDot()).not.toBeNull());
    expect(viewed()).toEqual(['a']);
    expect(fake.listSessionPage).toHaveBeenCalledTimes(1);
    // The delivered files of the ended task arriving later are not a second end.
    track(task('t2', 'b', true, { resourcesPending: false }));
    await settle();
    expect(fake.listSessionPage).toHaveBeenCalledTimes(1);
  });

  it('follows the task that ended, not how many ended: one ends while another leaves the list', async () => {
    mount();
    await waitFor(() => expect(viewed()).toEqual(['a']));
    track(task('old', 'a', true), task('t1', 'a', false));
    await settle();
    expect(viewed()).toEqual(['a']);
    track(task('t1', 'a', true));
    await waitFor(() => expect(viewed()).toEqual(['a', 'a']));
  });

  it('does not take restored history for a task that just ended, but does follow a restored task still running', async () => {
    mount();
    await waitFor(() => expect(viewed()).toEqual(['a']));
    await settle();
    fake.listSessionPage.mockClear();
    // use-task-tracker registers a history task as a placeholder and writes its detail right after.
    const store = useWorkspaceStore.getState();
    const ended = { state: 'SUCCEEDED', progress: 100, terminal: true, failure: null, assets: [], downloadables: [], resources: [], resourcesPending: false };
    const restore = (taskId: string, sessionId: string, detail: object) => act(() => {
      store.registerTask({ taskId, sessionId, capability: 'text-to-image', progressMaximum: 100, autoPreview: false, restored: true });
      store.applyTaskDetail(taskId, detail as Parameters<typeof store.applyTaskDetail>[1], 'a');
    });
    restore('h1', 'a', ended);
    restore('h2', 'b', ended);
    restore('h3', 'a', { ...ended, state: 'RUNNING', terminal: false });
    await settle();
    expect(viewed()).toEqual(['a']);
    expect(fake.listSessionPage).not.toHaveBeenCalled();
    act(() => store.applyTaskDetail('h3', ended as unknown as Parameters<typeof store.applyTaskDetail>[1], 'a'));
    await waitFor(() => expect(viewed()).toEqual(['a', 'a']));
  });

  // Through the menu, as a person does it: the menu decides which tracked tasks outlive the switch.
  it.each(['opening', 'creating'])('keeps following the running task of the session left by %s another in the menu', async (way) => {
    fake.createSession.mockReset().mockResolvedValue(session('c'));
    fake.listSessionPage.mockImplementation(async (query: { limit: number }) => query.limit === 1 ? page([], 0) : page([session('a'), session('b')]));
    mount();
    await waitFor(() => expect(viewed()).toEqual(['a']));
    track(task('run', 'a', false), task('old', 'a', true), task('gone', 'a', false, { notFound: true }));
    fireEvent.click(screen.getByTestId('studio-session-menu'));
    const rows = await screen.findAllByTestId('studio-session-row');
    fireEvent.click(way === 'opening' ? rows[1].querySelector('button')! : screen.getByTestId('studio-session-new'));
    const next = way === 'opening' ? 'b' : 'c';
    await waitFor(() => expect(viewed()).toEqual(['a', 'a', next]));
    expect(useWorkspaceStore.getState().trackedTasks.map((item) => item.taskId)).toEqual(['run']);
    await settle();
    expect(triggerDot()).toBeNull();
    fake.listSessionPage.mockResolvedValue(page([], 1));
    track(task('run', 'a', true));
    await waitFor(() => expect(triggerDot()).not.toBeNull());
    expect(viewed()).toEqual(['a', 'a', next]);
  });
});
