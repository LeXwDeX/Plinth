'use client';

import { useCallback, useEffect, useMemo, useRef } from 'react';
import useSWR from 'swr';

import { useProductSchema } from '@/components/product-schema-provider';
import { createChatBrowserClient } from '@/lib/chat/browser-client';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore } from '@/store/workspace-store';

const UNREAD_KEY = 'studio-session-unread';

/**
 * #1174: the read state of the session list, kept on the server per owner so it is the same on every device.
 *
 * - Viewing a session (it becomes the active one, one of its tasks reaches a terminal state while it is shown, and
 *   again when the person leaves it) tells the server it was seen, so what finishes while the person is in it
 *   never turns into an unread marker.
 * - The number of OTHER sessions with unread news comes from one list read of a single row; it is read again
 *   where the list already refreshes (session changes, a finished task of the open session, the window coming
 *   back into focus) — there is no polling.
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

  // Opening a session reads it; leaving it reads it again, because news that arrived while it was shown (a
  // finished task, an approval request) was seen there.
  useEffect(() => {
    if (!activeSessionId) return;
    void markViewedAndRefresh(activeSessionId);
    return () => { void markViewed(activeSessionId); };
  }, [activeSessionId, markViewed, markViewedAndRefresh]);

  // Closing or reloading the page also leaves the session, but runs no effect cleanup: report it on pagehide with a
  // keepalive request, so an approval request that arrived while the session was shown does not turn into a marker.
  useEffect(() => {
    if (!activeSessionId || typeof window === 'undefined') return;
    const onPageHide = () => { void chat.markSessionViewed(activeSessionId, { keepalive: true }).catch(() => undefined); };
    window.addEventListener('pagehide', onPageHide);
    return () => window.removeEventListener('pagehide', onPageHide);
  }, [activeSessionId, chat]);

  // A task of the shown session reaching a terminal state is seen as it happens.
  const finished = useWorkspaceStore((state) => activeSessionId === null
    ? 0
    : state.trackedTasks.filter((task) => task.sessionId === activeSessionId && task.terminal).length);
  // The baseline belongs to one session: switching starts a new one (opening already reported the view), so another
  // session's count never reads as "a task just finished here".
  const seenFinished = useRef({ sessionId: activeSessionId, count: finished });
  useEffect(() => {
    const seen = seenFinished.current;
    if (seen.sessionId === activeSessionId && finished > seen.count && activeSessionId) void markViewedAndRefresh(activeSessionId);
    seenFinished.current = { sessionId: activeSessionId, count: finished };
  }, [finished, activeSessionId, markViewedAndRefresh]);

  return data?.unreadSessions ?? 0;
}
