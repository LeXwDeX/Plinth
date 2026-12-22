'use client';

/**
 * 页面在后台时任务结束：标签页标题带上完成数，并（经用户同意）弹出浏览器通知。
 * 只在电脑端提醒；权限由 TaskDrawer 中的明确用户操作请求。
 * 判断见 lib/workspace/completion-notice，文案全部来自 Schema。
 */

import { useEffect } from 'react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { createChatBrowserClient } from '@/lib/chat/browser-client';
import { openSession } from '@/lib/chat/open-session';
import { formatSchemaText, schemaCountMessage, schemaText } from '@/lib/product-schema';
import {
  DESKTOP_QUERY,
  mayNotify,
  readNoticePermission,
  scanTasks,
  taskFailedToastId,
  type NoticeOutcome,
  type NoticeTask,
} from '@/lib/workspace/completion-notice';
import { resolveErrorText } from '@/lib/workspace/task-projection';
import { useChatStore } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore } from '@/store/workspace-store';

export function useTaskCompletionNotice(): void {
  const { schema } = useProductSchema();
  useEffect(() => {
    const text = (key: string) => schemaText(schema, key);
    const capabilityLabels = new Map(schema.capabilities.map((capability) => [capability.id, capability.label_cn || capability.label]));
    const desktopQuery = window.matchMedia(DESKTOP_QUERY);
    let previousActive = new Set<string>();
    let unseen = 0;
    let baseTitle = document.title;
    const open: Notification[] = [];

    const restore = () => {
      if (unseen > 0) document.title = baseTitle;
      unseen = 0;
      for (const notification of open.splice(0)) notification.close();
    };
    const onVisibility = () => {
      if (document.visibilityState === 'visible') restore();
    };
    // #1205: a running task stays followed after a switch, so what ended may belong to a session not on screen.
    const otherSession = (task: NoticeTask): string | null => {
      const active = useChatStore.getState().activeSessionId;
      return task.sessionId && active && task.sessionId !== active ? task.sessionId : null;
    };
    const knownSession = (sessionId: string) => useChatStore.getState().sessions.find((item) => item.id === sessionId);
    const readSession = (sessionId: string) => createChatBrowserClient(schema).getSession(sessionId);
    const label = (outcome: NoticeOutcome, other: string | null, name = other ? knownSession(other)?.title : undefined) => {
      if (!other) return text(`ui.workspace.notice.${outcome}`);
      return name?.trim()
        ? formatSchemaText(text(`ui.workspace.notice.${outcome}_in_session`), { session: name })
        : text(`ui.workspace.notice.${outcome}_elsewhere`);
    };
    // The notice never waits for the name: it is out already, and one read fills the name in while it still shows.
    const nameLater = (other: string | null, stillShown: () => boolean, rename: (name: string) => void) => {
      if (!other || knownSession(other)) return;
      readSession(other).then((session) => { if (session.title.trim() && stillShown()) rename(session.title); }).catch(() => {});
    };
    const showSession = async (sessionId: string) => {
      const from = useChatStore.getState().activeSessionId;
      try {
        const session = knownSession(sessionId) ?? await readSession(sessionId);
        // The person went elsewhere while it was read: their later choice stands.
        if (useChatStore.getState().activeSessionId !== from) return;
        openSession(session);
        useStudioStore.getState().setTaskDrawerOpen(true);
      } catch {
        toast.error(text('ui.workspace.notice.open_session_failed'));
      }
    };

    const unsubscribe = useWorkspaceStore.subscribe((state) => {
      const scan = scanTasks(previousActive, state.trackedTasks, schema.task_states);
      previousActive = scan.active;
      if (scan.finished.length === 0) return;
      // In view: failures surface once as a toast that stays as long as every other notice (Schema toaster duration, #651). Hidden: the tab title and, when allowed,
      // the browser notification below — never both for the same failure.
      if (document.visibilityState === 'visible') {
        for (const { task, outcome } of scan.finished) {
          if (outcome !== 'failed') continue;
          const failure = (task as { failure?: { detail?: string } | null }).failure;
          const liveError = (task as { liveError?: string }).liveError;
          const reason = resolveErrorText(schema.content.messages, failure?.detail || liveError || '', text('ui.workspace.tasks.error_title'));
          const capability = capabilityLabels.get(task.capability) ?? task.capability;
          const other = otherSession(task);
          const id = taskFailedToastId(task.taskId);
          const show = (title: string) => toast.error(title, {
            id,
            description: task.prompt ? `${task.prompt} · ${reason}` : `${capability} · ${reason}`,
            duration: schema.runtime.frontend.toaster.duration_milliseconds,
            closeButton: true,
            action: other
              ? { label: text('ui.workspace.notice.open_session'), onClick: () => void showSession(other) }
              : { label: text('ui.workspace.tasks.open'), onClick: () => useStudioStore.getState().setTaskDrawerOpen(true) },
          });
          show(label(outcome, other));
          nameLater(other, () => toast.getToasts().some((item) => item.id === id), (name) => show(label(outcome, other, name)));
        }
        return;
      }
      const desktop = desktopQuery.matches;
      if (unseen === 0) baseTitle = document.title;
      unseen += scan.finished.length;
      document.title = schemaCountMessage(schema, 'ui.workspace.notice.tab_title', unseen, { count: unseen, title: baseTitle });
      const permission = readNoticePermission();
      if (!mayNotify({ desktop, supported: permission !== 'unsupported', permission })) return;
      for (const { task, outcome } of scan.finished) {
        const other = otherSession(task);
        const notify = (title: string): Notification | null => {
          try {
            const notification = new Notification(title, {
              body: task.prompt !== '' ? task.prompt : formatSchemaText(text('ui.workspace.notice.body_fallback'), { capability: capabilityLabels.get(task.capability) ?? task.capability }),
              tag: `task-${task.taskId}`,
            });
            const forget = () => { const index = open.indexOf(notification); if (index >= 0) open.splice(index, 1); };
            notification.onclick = () => { window.focus(); notification.close(); forget(); };
            notification.onclose = forget;
            open.push(notification);
            return notification;
          } catch { return null; /* Some platforms refuse page-created notifications; the title still tells. */ }
        };
        const shown = notify(label(outcome, other));
        // The same tag replaces the first one in place.
        if (shown) nameLater(other, () => open.includes(shown), (name) => { notify(label(outcome, other, name)); });
      }
    });
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      unsubscribe();
      document.removeEventListener('visibilitychange', onVisibility);
      restore();
    };
  }, [schema]);
}
