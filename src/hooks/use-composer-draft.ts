import { useCallback, useEffect, useRef } from 'react';
import { toast } from 'sonner';

import { draftFromState, loadDraft, saveDraft, withoutSending, type ComposerDraftSource } from '@/lib/chat/composer-draft';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore } from '@/store/workspace-store';

interface ComposerDraftState {
  sessionId: string | null;
  text: string;
  setText: (value: string) => void;
  images: readonly string[];
  sources: Readonly<Record<string, ComposerDraftSource | undefined>>;
  /** Schema text for the note shown when local pictures could not be kept. */
  droppedNote: (count: number) => string;
  /** The message of this session that the server has not taken yet, as it was in the box. */
  sending: (sessionId: string) => { text: string; images: readonly string[] } | null;
}

/**
 * Keeps the unsent composer of the active session in the browser: restored when the session comes back (after
 * a switch, a refresh or a new login), rewritten as it changes, and gone once it is sent (an empty draft is
 * removed). The first pass of a visit only restores, so the empty state a visit starts with never overwrites it.
 * Returns `keepOpenDraft`: a message sent in an earlier visit was taken and left the stored draft, which may be this
 * visit's already, with the same words or pictures again; what is in the open box is stored again (#1334).
 */
export function useComposerDraft(state: ComposerDraftState): (sessionId: string) => void {
  const revision = useChatStore((store) => store.activeSessionRevision);
  const { sessionId, text, setText, images, sources, droppedNote, sending } = state;
  const visit = sessionId ? `${sessionId}#${revision}` : '';
  const restoredVisit = useRef('');
  const skipSave = useRef(false);
  const box = useRef(state);
  box.current = state;

  useEffect(() => {
    if (!sessionId || restoredVisit.current === visit) return;
    restoredVisit.current = visit;
    const draft = withoutSending(loadDraft(sessionId), sending(sessionId));
    if (!draft) return;
    // The pass that restores still sees the empty state a visit starts with; it must not erase the draft.
    skipSave.current = true;
    if (draft.text) setText(draft.text);
    if (draft.images.length > 0) {
      useWorkspaceStore.getState().queueChatAttachments(draft.images.map((url) => ({ url, ...draft.sources[url] })));
    }
    if (draft.dropped > 0) {
      toast.message(droppedNote(draft.dropped));
      // Said once: the stored draft forgets the count.
      saveDraft(sessionId, { ...draft, dropped: 0 });
    }
  }, [visit, sessionId, setText, droppedNote, sending]);

  useEffect(() => {
    if (!sessionId || restoredVisit.current !== visit) return;
    if (skipSave.current) { skipSave.current = false; return; }
    saveDraft(sessionId, draftFromState({ text, images, sources }));
  }, [visit, sessionId, text, images, sources]);

  return useCallback((id: string) => {
    // Also false in a column that is gone: its box is not the open one.
    if (box.current.sessionId !== id || restoredVisit.current !== `${id}#${useChatStore.getState().activeSessionRevision}`) return;
    saveDraft(id, draftFromState(box.current));
  }, []);
}
