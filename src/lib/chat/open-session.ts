import { useChatStore, type ChatSession } from '@/store/chat-store';
import { useWorkspaceStore } from '@/store/workspace-store';

/**
 * Show another session: the one switch behind the session menu and the notice of another session's task. Ended tasks
 * are let go (the opened session's recent ones are read again from the server); running ones stay followed.
 * `outdated`: `session` comes from an earlier read that is being made again, so the model picks this page holds for it
 * may be newer and stay (#1452).
 */
export function openSession(session: ChatSession, outdated = false): void {
  const state = useChatStore.getState();
  if (session.id === state.activeSessionId) return;
  useWorkspaceStore.getState().forgetEndedTasks();
  if (state.sessions.some((item) => item.id === session.id)) {
    state.setSessions(state.sessions.map((item) => item.id === session.id ? { ...item, ...session, ...(outdated ? { explicitModels: item.explicitModels } : {}) } : item));
    state.setActiveSession(session.id);
  }
  else state.addSession(session);
}
