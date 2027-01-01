import { useEffect } from 'react';
import { toast } from 'sonner';

import { ChatBrowserError, type ChatBrowserClient } from '@/lib/chat/browser-client';
import { startSessionReadRetry } from '@/lib/chat/session-read-retry';
import { latestOtherSession, resolveInitialSession, sessionFromAddress } from '@/lib/chat/session-url';
import { schemaText, type ProductSchema } from '@/lib/product-schema';
import { useChatStore } from '@/store/chat-store';
import { useProjectStore } from '@/store/project-store';

const RETRY_TOAST = 'initial-session-retry';

/**
 * A named session is the task: on page load the one the address names is opened, else the latest, else a new one.
 * #1446: when that read fails for a passing reason the address stays, a notice says so and the read is made again
 * (bounded, then on focus, reconnect or the notice's button). Opening another session meanwhile ends it; the notice has
 * a button for the latest one, which opens only when the person presses it (#1490).
 */
export function useInitialSession(client: ChatBrowserClient, schema: ProductSchema): void {
  const activeSessionId = useChatStore((state) => state.activeSessionId);
  const sessionsLoaded = useChatStore((state) => state.sessionsLoaded);
  useEffect(() => {
    if (sessionsLoaded) return;
    if (activeSessionId) {
      // Opened from the menu while the first read kept failing: page load is over, so deleting this session later does
      // not start it again beside the menu's own next or new session.
      useChatStore.getState().setSessionsLoaded(true);
      return;
    }
    const requested = sessionFromAddress();
    const failedText = schemaText(schema, 'ui.workspace.agent.session_failed');
    const latestText = requested ? schemaText(schema, 'ui.chat.toast.open_session_latest') : '';
    let failed = false;
    let openingLatest = false;
    const leaving = new AbortController();
    let noticeId = RETRY_TOAST;
    let presses = 0;
    const showNotice = (message: string) => {
      const id = noticeId;
      // sonner takes a pressed notice away a moment later, with whatever was shown under its id meanwhile: an answer
      // that fails at once would be lost, so the notice after a press has its own id.
      const press = (act: () => void) => () => {
        if (noticeId === id) noticeId = `${RETRY_TOAST}-${presses += 1}`;
        act();
      };
      toast.error(message, {
        id,
        duration: Infinity,
        action: { label: schemaText(schema, 'ui.chat.toast.reply_stalled.retry'), onClick: press(() => reads.retry()) },
        // Two buttons leave the text no room beside them: they go under it.
        ...(latestText ? {
          cancel: { label: latestText, onClick: press(() => void openLatest()) },
          style: { flexWrap: 'wrap' as const }, classNames: { content: 'flex-1 basis-[80%]' },
        } : {}),
      });
    };
    const openLatest = async () => {
      if (!requested || openingLatest) return;
      openingLatest = true;
      try {
        const session = await latestOtherSession(client, requested, leaving.signal)
          ?? (leaving.signal.aborted ? null : await client.createSession('', useProjectStore.getState().activeProjectId ?? ''));
        // The named one may have opened meanwhile: it stays.
        if (!session || leaving.signal.aborted) return;
        const store = useChatStore.getState();
        store.setSessions([session]);
        store.setActiveSession(session.id);
      } catch {
        if (!leaving.signal.aborted) showNotice(schemaText(schema, 'ui.chat.toast.open_session_latest_failed') || failedText);
      } finally { openingLatest = false; }
    };
    const reads = startSessionReadRetry({
      read: async (signal) => {
        let found: Awaited<ReturnType<typeof resolveInitialSession>>;
        try {
          found = await resolveInitialSession(client, requested, signal);
        } catch (error) {
          if (!signal.aborted) {
            failed = true;
            // The login ended: the connectivity banner says so, and only a new login helps. Read again on focus only.
            if (error instanceof ChatBrowserError && error.serverAnswered && error.status === 401) {
              toast.dismiss(noticeId);
              return;
            }
            showNotice((requested && schemaText(schema, 'ui.chat.toast.open_session_retrying')) || failedText);
          }
          throw error;
        }
        if (signal.aborted) return;
        failed = false;
        toast.dismiss(noticeId);
        const store = useChatStore.getState();
        if (found.session) {
          store.setSessions(found.sessions);
          store.setActiveSession(found.session.id);
          return;
        }
        // Creating is not repeated by itself: a lost answer may have made the session.
        try {
          const session = await client.createSession('', useProjectStore.getState().activeProjectId ?? '');
          if (signal.aborted) return;
          store.setSessions([]);
          store.addSession(session);
        } catch {
          if (!signal.aborted) toast.error(failedText);
        }
      },
      failed: () => failed,
      policy: schema.runtime.frontend.session_read_retry,
    });
    return () => {
      leaving.abort();
      reads.stop();
      toast.dismiss(noticeId);
    };
  }, [activeSessionId, sessionsLoaded, client, schema]);
}
