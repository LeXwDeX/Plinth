import { useCallback, useEffect, useRef, type Dispatch, type SetStateAction } from 'react';
import { toast } from 'sonner';

import { draftFromState, heldMessages, holdMessage, loadDraft, releasedElsewhere, releaseHeldMessage, saveDraft, withoutSending } from '@/lib/chat/composer-draft';
import { captureSessionScope, isCurrentSessionScope } from '@/lib/workspace/session-scope';
import { useChatStore } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore, type QueuedChatAttachment } from '@/store/workspace-store';

/** Numbers the notices; the store's own `seq` starts over once a prefill is taken. */
let offerCount = 0;

/** `putBack` of the column on the page: a send started by an earlier column (the person left the page and came back) ends here. */
let openPutBack: ((sessionId: string, content: ComposerContent) => boolean) | null = null;

export interface ComposerContent {
  text: string;
  images: QueuedChatAttachment[];
  /** The Skill a queued message was frozen with (#1447): picked again with the message, at once or when a held one is brought back. */
  skillId?: string;
}

interface ComposerPrefillState<Editing> {
  sessionId: string | null;
  text: string;
  /** Scoped to one visit of the session, like the other setters: a new visit has a new one. */
  setText: Dispatch<SetStateAction<string>>;
  images: string[];
  setImages: (images: string[]) => void;
  /** Whether the box edits the last round: it belongs to the words it was set with and comes back with them. */
  editing: Editing;
  setEditing: (editing: Editing) => void;
  /** Schema text of the notice that a draft was replaced, and of the restore button; without them there is no notice. */
  notice: string;
  restore: string;
  /** Schema text of the notice that a message was not sent and not put back, because the box holds other words. */
  held: string;
  /** The message of this session that the server has not taken yet: its words in the stored draft are not unsent ones. */
  sending: (sessionId: string) => { text: string; images: readonly string[] } | null;
  onFill: () => void;
  /** Picks the Skill of a message again once the message is back; always asked of the column that took it back. */
  onSkill?: (sessionId: string, skillId: string) => void;
}

interface Offer<Editing> {
  id: string;
  /** `images` and `editing` are absent when only the words were replaced: the pictures are then left alone. */
  draft: { text: string; images?: QueuedChatAttachment[]; editing?: Editing };
  /** What took the draft's place; absent for a message that was never put into the box. */
  filled: { text?: string; images?: string[] };
  /** Runs once the person took the draft back or closed the notice, not when the notice goes with the visit. */
  settled?: () => void;
  /** Runs only when the person took it back. */
  taken?: () => void;
}

const sameImages = (left: readonly string[], right: readonly string[]) => left.length === right.length && left.every((url, index) => url === right[index]);
const joined = (first: string, then: string) => [first, then].filter((text) => text.trim() !== '').join('\n');

/** The pictures with the sources they have now: a send forgets the sources of its pictures. */
function withSources(images: readonly string[]): QueuedChatAttachment[] {
  const { attachmentSources } = useWorkspaceStore.getState();
  return images.map((url) => ({ url, ...attachmentSources[url] }));
}

/**
 * 起步卡片、「再次生成」和「重新发起」只把文字放进输入框，让用户确认后自己发送；「编辑」和「复制到输入框」连附图一起放（`replaceDraft`）。
 * #1331/#1334: what the person had not sent is replaced, so a notice that stays until it is used or closed offers it
 * back in one step. A fill nobody touched is not a draft: another one still offers what was there before it.
 * `putBack` returns a message that was not sent: false means the box holds other words and the notice offers it, or
 * that its session was deleted. An offered message is also stored with its session until it is used or closed, and
 * offered again on every visit (#1441).
 */
export function useComposerPrefill<Editing>(state: ComposerPrefillState<Editing>): {
  replaceDraft: (next: ComposerContent) => void;
  putBack: (sessionId: string, content: ComposerContent) => boolean;
} {
  const prefill = useStudioStore((store) => store.composerPrefill);
  const clearPrefill = useStudioStore((store) => store.clearComposerPrefill);
  const box = useRef(state);
  box.current = state;
  const last = useRef<Offer<Editing> | null>(null);
  const offered = useRef(new Set<string>());
  /** The notice of each held message offered in this visit, by the id the message is stored under. */
  const heldNotices = useRef(new Map<string, string>());
  const mounted = useRef(false);

  const offer = useCallback((text: string, { id, draft, filled, settled, taken }: Offer<Editing>) => {
    const scope = captureSessionScope();
    const bringBack = () => {
      if (!isCurrentSessionScope(scope)) return;
      settled?.();
      taken?.();
      const now = box.current;
      const untouched = now.text === filled.text;
      const emptied = now.text.trim() === '';
      // Words written since stay too, after the restored ones; so do pictures added since.
      now.setText(untouched ? draft.text : joined(draft.text, now.text));
      if (!draft.images) return;
      // The pictures that came with the fill go only when its words go too; those added since stay.
      const gone = untouched || emptied ? filled.images ?? [] : [];
      const kept = now.images.filter((url) => !gone.includes(url));
      now.setImages(kept);
      useWorkspaceStore.getState().queueChatAttachments(draft.images.filter((image) => !kept.includes(image.url)));
      // Only the draft is in the box then. An edit it had is not taken up again once the fill is gone: its round may be replaced already.
      if (draft.editing !== undefined && (untouched || (emptied && !draft.editing))) now.setEditing(draft.editing);
    };
    offered.current.add(id);
    toast.message(text, { id, closeButton: true, duration: Number.POSITIVE_INFINITY, action: { label: box.current.restore, onClick: bringBack },
      // Sonner also calls this for the `dismiss` at the end of the visit; the id is no longer offered then.
      ...(settled ? { onDismiss: () => { if (offered.current.has(id)) settled(); } } : {}) });
  }, []);

  const offerHeld = useCallback((sessionId: string, heldId: string, draft: ComposerContent) => {
    const id = `composer-message-held:${(offerCount += 1)}`;
    heldNotices.current.set(heldId, id);
    offer(box.current.held, { id, draft, filled: {}, settled: () => releaseHeldMessage(sessionId, heldId),
      taken: () => { if (draft.skillId) box.current.onSkill?.(sessionId, draft.skillId); } });
  }, [offer]);

  const fill = useCallback((next: { text: string; images?: QueuedChatAttachment[] }) => {
    const { sessionId, text, images, editing, notice, restore, setText, setImages, sending, onFill } = box.current;
    const previous = last.current;
    const untouched = previous && text === previous.filled.text
      && (!next.images || !previous.filled.images || sameImages(images, previous.filled.images)) ? previous : null;
    // A prefill that waited for the column (asked for on another page) runs before the stored draft is in the box.
    const draft = untouched ? { ...untouched.draft } : { text: text || (sessionId ? withoutSending(loadDraft(sessionId), sending(sessionId))?.text ?? '' : '') } as Offer<Editing>['draft'];
    if (next.images && !draft.images) Object.assign(draft, { images: withSources(images), editing });
    const nextImages = next.images?.map((image) => image.url);
    const current: Offer<Editing> = {
      id: untouched?.id ?? `composer-draft-replaced:${(offerCount += 1)}`,
      draft,
      filled: { text: next.text, images: nextImages ?? untouched?.filled.images },
    };
    last.current = current;
    setText(next.text);
    if (next.images) {
      setImages([]);
      useWorkspaceStore.getState().queueChatAttachments(next.images);
    }
    const lost = (draft.text.trim() !== '' && draft.text !== next.text)
      || (draft.images ?? []).some((image) => !(current.filled.images ?? []).includes(image.url));
    if (notice && restore && lost) offer(notice, current);
    onFill();
  }, [offer]);

  useEffect(() => {
    if (!prefill) return;
    clearPrefill();
    fill({ text: prefill.text });
  }, [prefill, clearPrefill, fill]);

  const putBack = useCallback((sessionId: string, content: ComposerContent) => {
    if (!mounted.current && openPutBack) return openPutBack(sessionId, content);
    const { sessionId: open, text, images, editing, setText, held, restore } = box.current;
    if (open !== sessionId || !mounted.current) {
      // A deleted session took its draft with it: nothing is written for it again.
      if (!useChatStore.getState().sessions.some((session) => session.id === sessionId)) return false;
      // The person is in another session or on another page: the message waits in the draft of its own.
      // A draft that still has the message (the person came back and left again before the send failed) has it once.
      const stored = withoutSending(loadDraft(sessionId), { text: content.text, images: content.images.map((image) => image.url) });
      const next = draftFromState({
        text: joined(content.text, stored?.text ?? ''),
        images: [...new Set([...content.images.map((image) => image.url), ...(stored?.images ?? [])])],
        sources: { ...stored?.sources, ...Object.fromEntries(content.images.map(({ url, ...source }) => [url, source])) },
      });
      // The local pictures that draft could not keep are still to be said on the next visit.
      saveDraft(sessionId, { ...next, dropped: next.dropped + (stored?.dropped ?? 0) });
      if (content.skillId) box.current.onSkill?.(sessionId, content.skillId);
      return true;
    }
    // Without the texts of the notice (a custom Catalog) nobody could bring it back: it joins the words in the box.
    // A box that edits the last round is taken too, also without words: the message sent from there would replace that round.
    // The same words are the message itself (a column opened since restored them from the draft): it is back already.
    const there = text === content.text;
    if (((text.trim() !== '' && !there) || editing) && held && restore) {
      const stored = draftFromState({ text: content.text, images: content.images.map((image) => image.url),
        sources: Object.fromEntries(content.images.map(({ url, ...source }) => [url, source])) });
      offerHeld(sessionId, holdMessage(sessionId, { ...stored, ...(content.skillId ? { skillId: content.skillId } : {}) }), content);
      return false;
    }
    if (!there) setText(joined(content.text, text));
    // A picture attached again meanwhile is there once.
    useWorkspaceStore.getState().queueChatAttachments(content.images.filter((image) => !images.includes(image.url)));
    if (content.skillId) box.current.onSkill?.(sessionId, content.skillId);
    return true;
  }, [offerHeld]);

  useEffect(() => {
    mounted.current = true;
    openPutBack = putBack;
    return () => {
      mounted.current = false;
      if (openPutBack === putBack) openPutBack = null;
    };
  }, [putBack]);

  // The offer belongs to this visit of the session: its setter does nothing in another one.
  const { setText } = state;
  useEffect(() => {
    const ids = offered.current;
    const notices = heldNotices.current;
    const { sessionId, held, restore } = box.current;
    // Messages an earlier visit (or page) did not put back are offered again; the box is left as it is.
    if (sessionId && held && restore) {
      for (const { id, text, images, sources, skillId } of heldMessages(sessionId)) {
        offerHeld(sessionId, id, { text, images: images.map((url) => ({ url, ...sources[url] })), skillId });
      }
    }
    // Brought back or closed in another tab: it may be sent there already, so it is not offered here any more.
    const onStorage = (event: StorageEvent) => {
      for (const heldId of releasedElsewhere(sessionId ?? '', event)) {
        const id = notices.get(heldId);
        if (!id) continue;
        notices.delete(heldId);
        ids.delete(id);
        toast.dismiss(id);
      }
    };
    window.addEventListener('storage', onStorage);
    return () => {
      window.removeEventListener('storage', onStorage);
      const gone = [...ids];
      ids.clear();
      notices.clear();
      gone.forEach((id) => toast.dismiss(id));
      last.current = null;
    };
  }, [setText, offerHeld]);

  return { replaceDraft: fill, putBack };
}
