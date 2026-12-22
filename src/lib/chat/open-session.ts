import { useChatStore, type ChatSession } from '@/store/chat-store';
import { useWorkspaceStore } from '@/store/workspace-store';

/**
 * Show another session: the one switch behind the session menu and the notice of another session's task. Ended tasks
 * are let go (the opened session's recent ones are read again from the server); running ones stay followed.
 */
export function openSession(session: ChatSession): void {
  const state = useChatStore.getState();
  if (session.id === state.activeSessionId) return;
  useWorkspaceStore.getState().forgetEndedTasks();
  if (state.sessions.some((item) => item.id === session.id)) {
    state.setSessions(state.sessions.map((item) => item.id === session.id ? { ...item, ...session } : item));
    state.setActiveSession(session.id);
  }
  else state.addSession(session);
}
