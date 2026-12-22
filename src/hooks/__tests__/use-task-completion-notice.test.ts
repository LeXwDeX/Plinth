import { readFileSync } from 'node:fs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { requestPermissionFromGesture } from '@/lib/workspace/completion-notice';
import { useChatStore, type ChatSession } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore } from '@/store/workspace-store';

const application = defaultCatalog.application as unknown as { content: { messages: Record<string, string> }; capabilities: unknown[]; runtime: { frontend: { percentage_multiplier: number; toaster: { duration_milliseconds: number } } } };
const englishMessages = (defaultCatalog.application as unknown as {
  localization: { bundles: { en: { messages: Record<string, string> } } };
}).localization.bundles.en.messages;
const englishApplication = {
  ...application,
  localization: { ...(defaultCatalog.application as unknown as { localization: object }).localization, active_locale: 'en' },
  content: {
    ...application.content,
    messages: {
      ...application.content.messages,
      'ui.workspace.notice.tab_title': englishMessages['ui.workspace.notice.tab_title'],
      'ui.workspace.notice.tab_title_one': englishMessages['ui.workspace.notice.tab_title_one'],
    },
  },
};

const schemaState = vi.hoisted(() => ({ current: null as unknown }));
const toastError = vi.hoisted(() => vi.fn());
const shownToasts = vi.hoisted(() => ({ current: [] as Array<{ id: string }> }));
const getSession = vi.hoisted(() => vi.fn());
vi.mock('sonner', () => ({ toast: { error: toastError, success: vi.fn(), getToasts: () => shownToasts.current } }));
vi.mock('@/lib/chat/browser-client', () => ({ createChatBrowserClient: () => ({ getSession }) }));
vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({
    schema: schemaState.current,
    text: (key: string) => (schemaState.current as typeof application).content.messages[key] ?? '',
  }),
}));
// The hook is one effect; run it directly instead of mounting a component.
let cleanup: (() => void) | undefined;
vi.mock('react', async (original) => ({
  ...(await original<typeof import('react')>()),
  useEffect: (effect: () => (() => void) | void) => { cleanup = effect() ?? undefined; },
}));

import { useTaskCompletionNotice } from '@/hooks/use-task-completion-notice';

class FakeNotification {
  static permission: NotificationPermission = 'granted';
  static requested = 0;
  static created: Array<{ title: string; options: NotificationOptions }> = [];
  static instances: FakeNotification[] = [];
  static requestPermission() { FakeNotification.requested += 1; return Promise.resolve(FakeNotification.permission); }
  onclick: (() => void) | null = null;
  onclose: (() => void) | null = null;
  constructor(title: string, options: NotificationOptions) { FakeNotification.created.push({ title, options }); FakeNotification.instances.push(this); }
  close() {}
}

const listeners = new Map<string, () => void>();
const storage = new Map<string, string>();
const doc = { title: '画板', visibilityState: 'hidden' as DocumentVisibilityState };

function install(desktop: boolean) {
  vi.stubGlobal('window', {
    matchMedia: () => ({ matches: desktop }),
    localStorage: { getItem: (key: string) => storage.get(key) ?? null, setItem: (key: string, value: string) => { storage.set(key, value); } },
    focus: () => {},
  });
  vi.stubGlobal('document', {
    get title() { return doc.title; }, set title(value: string) { doc.title = value; },
    get visibilityState() { return doc.visibilityState; },
    addEventListener: (name: string, fn: () => void) => { listeners.set(name, fn); },
    removeEventListener: (name: string) => { listeners.delete(name); },
  });
  vi.stubGlobal('Notification', FakeNotification);
}

const register = (taskId: string, sessionId = 's1') => useWorkspaceStore.getState().registerTask({ taskId, sessionId, capability: 'text-to-image', prompt: `prompt ${taskId}`, progressMaximum: 100 });
const finish = (taskId: string, outcome: 'done' | 'failed') => useWorkspaceStore.setState((state) => ({
  trackedTasks: state.trackedTasks.map((task) => task.taskId !== taskId ? task : {
    ...task, terminal: true,
    failure: outcome === 'failed' ? { failureClass: 'rejected', detail: 'x', retryable: false, ambiguous: false } : null,
    downloadables: outcome === 'done' ? [{ id: 'a', kind: 'image', role: 'image', variant: '', url: '/x.png', mediaType: 'image/png' } as never] : [],
  }),
}));

const chat = (id: string, title: string): ChatSession => ({ id, title, createdAt: '2026-12-22T00:00:00Z', updatedAt: '2026-12-22T00:00:00Z' });
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

beforeEach(() => {
  schemaState.current = application;
  toastError.mockReset();
  FakeNotification.permission = 'granted'; FakeNotification.requested = 0; FakeNotification.created = []; FakeNotification.instances = [];
  storage.clear(); listeners.clear(); doc.title = '画板'; doc.visibilityState = 'hidden';
  useWorkspaceStore.setState({ trackedTasks: [] });
  getSession.mockReset();
  shownToasts.current = [];
  useChatStore.setState({ sessions: [chat('s1', '当前'), chat('s2', '木箱')], activeSessionId: 's1' });
  useStudioStore.getState().setTaskDrawerOpen(false);
});
afterEach(() => { cleanup?.(); cleanup = undefined; vi.unstubAllGlobals(); });

describe('task completion notice', () => {
  it('updates the tab title and notifies when a task ends while the tab is hidden', () => {
    install(true);
    useTaskCompletionNotice();
    register('t1');
    finish('t1', 'done');
    expect(doc.title).toBe(application.content.messages['ui.workspace.notice.tab_title'].replace('{count}', '1').replace('{title}', '画板'));
    expect(FakeNotification.created).toHaveLength(1);
    expect(FakeNotification.created[0].title).toBe(application.content.messages['ui.workspace.notice.done']);
    expect(FakeNotification.created[0].options.body).toBe('prompt t1');
    // Coming back to the tab restores the title.
    doc.visibilityState = 'visible';
    listeners.get('visibilitychange')?.();
    expect(doc.title).toBe('画板');
  });

  it('uses the English singular tab title for one finished task', () => {
    schemaState.current = englishApplication;
    install(true);
    useTaskCompletionNotice();
    register('t1');
    finish('t1', 'done');
    expect(doc.title).toBe('(1) Task finished · 画板');
  });

  it('shows one toast for a failure while the tab is in view, kept for the Schema toaster duration (#651)', () => {
    install(true);
    doc.visibilityState = 'visible';
    useTaskCompletionNotice();
    register('t1');
    finish('t1', 'failed');
    expect(doc.title).toBe('画板');
    expect(FakeNotification.created).toHaveLength(0);
    expect(toastError).toHaveBeenCalledTimes(1);
    const [title, options] = toastError.mock.calls[0];
    expect(title).toBe(application.content.messages['ui.workspace.notice.failed']);
    expect(options).toMatchObject({
      id: 'task-failed-t1',
      duration: application.runtime.frontend.toaster.duration_milliseconds,
      closeButton: true,
      description: 'prompt t1 · x',
    });
    expect(options.action.label).toBe(application.content.messages['ui.workspace.tasks.open']);
  });

  it('never asks for permission when a task starts or finishes', () => {
    install(true);
    FakeNotification.permission = 'default';
    useTaskCompletionNotice();
    register('t1');
    expect(FakeNotification.requested).toBe(0);
    register('t2');
    finish('t2', 'done');
    expect(FakeNotification.requested).toBe(0);

    cleanup?.();
    FakeNotification.permission = 'denied';
    storage.clear();
    useWorkspaceStore.setState({ trackedTasks: [] });
    useTaskCompletionNotice();
    register('t3');
    finish('t3', 'failed');
    expect(FakeNotification.requested).toBe(0);
    // A refusal still leaves the quiet tab title, but never a popup.
    expect(FakeNotification.created).toHaveLength(0);
    expect(doc.title).toContain('画板');
  });

  it('lets the explicit gesture request run even when the retired asked marker is present', async () => {
    install(true);
    FakeNotification.permission = 'default';
    storage.set('task-notice-permission-asked', '1');
    const events: string[] = [];
    const result = requestPermissionFromGesture(
      () => ({ desktop: true, supported: true, permission: 'default' }),
      () => events.push('pending'),
      () => Notification.requestPermission(),
    );
    events.push('after-call');
    expect(FakeNotification.requested).toBe(1);
    expect(events).toEqual(['pending', 'after-call']);
    await expect(result).resolves.toBe('default');
  });

  it('does nothing on phones and tablets', () => {
    install(false);
    FakeNotification.permission = 'default';
    useTaskCompletionNotice();
    register('t1');
    finish('t1', 'done');
    expect(FakeNotification.requested).toBe(0);
    expect(FakeNotification.created).toHaveLength(0);
  });

  it('ignores cancelled tasks and tasks first seen already finished', () => {
    install(true);
    useWorkspaceStore.setState({ trackedTasks: [{ taskId: 'old', terminal: true, failure: null, downloadables: [], notFound: false, prompt: '', capability: 'text-to-image' } as never] });
    useTaskCompletionNotice();
    register('t1');
    finish('t1', 'done');
    useWorkspaceStore.setState((state) => ({ trackedTasks: state.trackedTasks.map((task) => task.taskId === 't1' ? task : { ...task, terminal: true }) }));
    expect(FakeNotification.created).toHaveLength(1);
  });

  it('does not request permission for terminal tasks restored from history', () => {
    install(true);
    FakeNotification.permission = 'default';
    useWorkspaceStore.setState({ trackedTasks: [{ taskId: 'old', terminal: true, failure: null, downloadables: [], notFound: false, prompt: '', capability: 'text-to-image' } as never] });
    useTaskCompletionNotice();
    expect(FakeNotification.requested).toBe(0);
  });
});

describe('a task of another session (#1205)', () => {
  const messages = application.content.messages;
  const useFailedTaskInView = (sessionId: string) => {
    install(true);
    doc.visibilityState = 'visible';
    useTaskCompletionNotice();
    register('t1', sessionId);
    finish('t1', 'failed');
  };

  it('names the session in the failure toast, and its button opens that session with its task list', () => {
    useFailedTaskInView('s2');
    register('running', 's1');
    expect(toastError).toHaveBeenCalledTimes(1);
    const [title, options] = toastError.mock.calls[0];
    expect(title).toBe('会话“木箱”里的任务失败');
    expect(options).toMatchObject({ id: 'task-failed-t1', description: 'prompt t1 · x', closeButton: true });
    expect(options.action.label).toBe(messages['ui.workspace.notice.open_session']);
    expect(getSession).not.toHaveBeenCalled();

    options.action.onClick();
    expect(useChatStore.getState().activeSessionId).toBe('s2');
    expect(useStudioStore.getState().taskDrawerOpen).toBe(true);
    // The menu's own switch: ended tasks are read again for the opened session, running ones stay followed.
    expect(useWorkspaceStore.getState().trackedTasks.map((task) => task.taskId)).toEqual(['running']);
  });

  it('leaves the notice of the shown session as it was', () => {
    useFailedTaskInView('s1');
    const [title, options] = toastError.mock.calls[0];
    expect(title).toBe(messages['ui.workspace.notice.failed']);
    expect(options.action.label).toBe(messages['ui.workspace.tasks.open']);
    options.action.onClick();
    expect(useChatStore.getState().activeSessionId).toBe('s1');
    expect(useStudioStore.getState().taskDrawerOpen).toBe(true);
    expect(getSession).not.toHaveBeenCalled();
  });

  it('says "another session" at once when the name is not at hand, and fills it in from one read', async () => {
    getSession.mockResolvedValue(chat('old', '旧会话'));
    toastError.mockImplementation((_title: string, options: { id: string }) => { shownToasts.current = [{ id: options.id }]; });
    useFailedTaskInView('old');
    expect(toastError.mock.calls.map((call) => call[0])).toEqual(['另一个会话里的任务失败']);
    await settle();
    expect(toastError.mock.calls.map((call) => call[0])).toEqual(['另一个会话里的任务失败', '会话“旧会话”里的任务失败']);
    expect(toastError.mock.calls[1][1].id).toBe('task-failed-t1');
    expect(getSession).toHaveBeenCalledTimes(1);
  });

  it('does not bring back a toast closed before the name arrived', async () => {
    getSession.mockResolvedValue(chat('old', '旧会话'));
    useFailedTaskInView('old');
    await settle();
    expect(toastError).toHaveBeenCalledTimes(1);
  });

  it('keeps the neutral words when the read fails, and says so when the session cannot be opened', async () => {
    getSession.mockRejectedValue(new Error('offline'));
    toastError.mockImplementation((_title: string, options?: { id: string }) => { if (options) shownToasts.current = [{ id: options.id }]; });
    useFailedTaskInView('old');
    await settle();
    expect(toastError.mock.calls.map((call) => call[0])).toEqual(['另一个会话里的任务失败']);
    toastError.mock.calls[0][1].action.onClick();
    await settle();
    expect(useChatStore.getState().activeSessionId).toBe('s1');
    expect(useStudioStore.getState().taskDrawerOpen).toBe(false);
    expect(toastError.mock.lastCall?.[0]).toBe(messages['ui.workspace.notice.open_session_failed']);
  });

  it('reads a session that is not loaded when its button is pressed, unless the person has moved on meanwhile', async () => {
    getSession.mockResolvedValue(chat('old', '旧会话'));
    useFailedTaskInView('old');
    const open = toastError.mock.calls[0][1].action.onClick;
    await settle();
    open();
    useChatStore.getState().setActiveSession('s2');
    await settle();
    expect(useChatStore.getState().activeSessionId).toBe('s2');
    open();
    await settle();
    expect(useChatStore.getState().activeSessionId).toBe('old');
    expect(useStudioStore.getState().taskDrawerOpen).toBe(true);
  });

  it('names the session in the browser notification, for a success and a failure', () => {
    install(true);
    useTaskCompletionNotice();
    register('t1', 's2'); finish('t1', 'done');
    register('t2', 's2'); finish('t2', 'failed');
    expect(FakeNotification.created.map((item) => item.title)).toEqual(['会话“木箱”里的任务已完成', '会话“木箱”里的任务失败']);
    // Pressing it only brings the page back, as for every other task.
    FakeNotification.instances[0].onclick?.();
    expect(useChatStore.getState().activeSessionId).toBe('s1');
  });

  it('replaces the neutral notification once the name is read, but not after it was closed', async () => {
    getSession.mockResolvedValue(chat('old', '旧会话'));
    install(true);
    useTaskCompletionNotice();
    register('t1', 'old'); finish('t1', 'done');
    await settle();
    expect(FakeNotification.created.map((item) => item.title)).toEqual(['另一个会话里的任务已完成', '会话“旧会话”里的任务已完成']);
    expect(FakeNotification.created[1].options.tag).toBe(FakeNotification.created[0].options.tag);
    register('t2', 'old'); finish('t2', 'done');
    FakeNotification.instances[2].onclose?.();
    await settle();
    expect(FakeNotification.created).toHaveLength(3);
  });
});

it('is mounted once by the workspace shell', () => {
  const page = readFileSync(new URL('../../components/studio/studio-shell.tsx', import.meta.url), 'utf8');
  expect(page.match(/useTaskCompletionNotice\(\);/g)).toHaveLength(1);
});
