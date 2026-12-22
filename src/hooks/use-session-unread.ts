'use client';

import { useCallback, useEffect, useMemo, useRef } from 'react';
import useSWR from 'swr';

import { useProductSchema } from '@/components/product-schema-provider';
import { createChatBrowserClient } from '@/lib/chat/browser-client';
import { seenRunning } from '@/lib/workspace/completion-notice';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

const UNREAD_KEY = 'studio-session-unread';

/**
 * #1174: the read state of the session list, kept on the server per owner so it is the same on every device.
 *
 * - Viewing a session (it becomes the active one, one of its tasks reaches a terminal state while it is shown, and
 *   again when the person leaves it or hides the page) tells the server it was seen, so what finishes while the
 *   person is in it never turns into an unread marker. A task that ends while the page is hidden was not seen: it is
 *   reported when the page is visible again, and not at all when the page goes away first (#1205).
 * - The number of OTHER sessions with unread news comes from one list read of a single row; it is read again
 *   where the list already refreshes (session changes, a tracked task of any session ending, the window coming back
 *   into focus) — there is no polling.
 *
 * The marker is only a hint: nothing here opens a dialog or blocks a switch. A failed read or write leaves the
 * markers as they were.
 */
export function useOtherSessionsUnread(): number {
  const { schema } = useProductSchema();
  const chat = useMemo(() => createChatBrowserClient(schema), [schema]);
  const activeSessionId = useChatStore((state) => state.activeSessionId);
  const revision = useChatStore((state) => state.sessionListRevision);
  // Reads and writes of the read state run one after another, so a read never overtakes the write before it.
  const queue = useRef<Promise<unknown>>(Promise.resolve());
  const enqueue = useCallback(<T,>(task: () => Promise<T>): Promise<T> => {
    const next = queue.current.then(task, task);
    queue.current = next.catch(() => undefined);
    return next;
  }, []);

  const { data, mutate } = useSWR(
    schema.runtime.http.routes.chat_session_viewed ? [UNREAD_KEY, activeSessionId ?? '', revision] : null,
    ([, exclude]) => enqueue(() => chat.listSessionPage({ search: '', limit: 1, excludeSession: exclude || undefined })),
    { revalidateOnFocus: true, keepPreviousData: true },
  );

  // The read of the dot is bound to its key; the effects below must not run again each time that key changes.
  const refresh = useRef(mutate);
  refresh.current = mutate;
  const markViewed = useCallback((sessionId: string) => enqueue(() => chat.markSessionViewed(sessionId)).catch(() => undefined), [chat, enqueue]);
  // The dot is read again once the write has landed; a read that cannot be made leaves the dot as it was.
  const markViewedAndRefresh = useCallback((sessionId: string) => markViewed(sessionId).then(() => refresh.current()).catch(() => undefined), [markViewed]);

  // The shown session when one of its tasks ended in a hidden page: nobody has seen that result yet (#1205).
  const unseen = useRef<string | null>(null);
  const opened = useRef<string | null>(null);

  // Opening a session reads it; leaving it reads it again, because news that arrived while it was shown (a
  // finished task, an approval request) was seen there. In a hidden page, hiding it already reported what was seen.
  // The effect also runs again when the Schema is read again; that is not opening the session.
  useEffect(() => {
    if (opened.current !== activeSessionId) {
      opened.current = activeSessionId;
      unseen.current = null;
      if (activeSessionId) void markViewedAndRefresh(activeSessionId);
    }
    if (!activeSessionId) return;
    return () => { if (document.visibilityState !== 'hidden') void markViewed(activeSessionId); };
  }, [activeSessionId, markViewed, markViewedAndRefresh]);

  // Hiding, closing or reloading the page also leaves the session, but runs no effect cleanup: report it with a
  // keepalive request, so an approval request that arrived while the session was shown does not turn into a marker.
  // A page closed while hidden reports nothing more: a task may have ended since, before a poll here noticed it.
  useEffect(() => {
    if (!activeSessionId || typeof window === 'undefined') return;
    const report = () => { void chat.markSessionViewed(activeSessionId, { keepalive: true }).catch(() => undefined); };
    const onHidden = () => { if (document.visibilityState === 'hidden') report(); };
    const onPageHide = () => { if (document.visibilityState !== 'hidden') report(); };
    document.addEventListener('visibilitychange', onHidden);
    window.addEventListener('pagehide', onPageHide);
    return () => {
      document.removeEventListener('visibilitychange', onHidden);
      window.removeEventListener('pagehide', onPageHide);
    };
  }, [activeSessionId, chat]);

  // A tracked task that this page saw running and that now ended (one task at a time, never a count: restored history
  // and a list that drops old tasks are not a task ending). Of the shown session it is seen as it happens, or, while
  // the page is hidden, once it is visible again. Of another session it is news there: only the dot is read again.
  const running = useRef<ReadonlySet<string>>(new Set());
  useEffect(() => {
    const runningOf = (tasks: readonly TrackedTask[]) => new Set(tasks.filter(seenRunning).map((task) => task.taskId));
    running.current = runningOf(useWorkspaceStore.getState().trackedTasks);
    return useWorkspaceStore.subscribe((state, previous) => {
      if (state.trackedTasks === previous.trackedTasks) return;
      const before = running.current;
      running.current = runningOf(state.trackedTasks);
      const ended = new Set(state.trackedTasks.filter((task) => task.terminal && before.has(task.taskId)).map((task) => task.sessionId));
      const shown = useChatStore.getState().activeSessionId;
      if (shown && ended.has(shown)) {
        if (document.visibilityState === 'hidden') unseen.current = shown;
        else void markViewedAndRefresh(shown);
      }
      if ([...ended].some((sessionId) => sessionId && sessionId !== shown)) void Promise.resolve(refresh.current()).catch(() => undefined);
    });
  }, [markViewedAndRefresh]);
  useEffect(() => {
    const onVisibility = () => {
      const sessionId = unseen.current;
      if (document.visibilityState === 'hidden' || !sessionId) return;
      unseen.current = null;
      void markViewedAndRefresh(sessionId);
    };
    document.addEventListener('visibilitychange', onVisibility);
    return () => document.removeEventListener('visibilitychange', onVisibility);
  }, [markViewedAndRefresh]);

  return data?.unreadSessions ?? 0;
}
