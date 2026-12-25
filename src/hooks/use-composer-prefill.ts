import { useCallback, useEffect, useRef, type Dispatch, type SetStateAction } from 'react';
import { toast } from 'sonner';

import { draftFromState, loadDraft, saveDraft } from '@/lib/chat/composer-draft';
import { captureSessionScope, isCurrentSessionScope } from '@/lib/workspace/session-scope';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore, type QueuedChatAttachment } from '@/store/workspace-store';

/** Numbers the notices; the store's own `seq` starts over once a prefill is taken. */
let offerCount = 0;

export interface ComposerContent {
  text: string;
  images: QueuedChatAttachment[];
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
  onFill: () => void;
}

interface Offer<Editing> {
  id: string;
  /** `images` and `editing` are absent when only the words were replaced: the pictures are then left alone. */
  draft: { text: string; images?: QueuedChatAttachment[]; editing?: Editing };
  /** What took the draft's place; absent for a message that was never put into the box. */
  filled: { text?: string; images?: string[] };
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
 * `putBack` returns a message that was not sent: false means the box holds other words and the notice offers it.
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

  const offer = useCallback((text: string, { id, draft, filled }: Offer<Editing>) => {
    const scope = captureSessionScope();
    const bringBack = () => {
      if (!isCurrentSessionScope(scope)) return;
      const now = box.current;
      const untouched = now.text === filled.text;
      // Words written since stay too, after the restored ones; so do pictures added since.
      now.setText(untouched ? draft.text : joined(draft.text, now.text));
      if (!draft.images) return;
      const kept = filled.images && sameImages(now.images, filled.images) ? [] : now.images;
      now.setImages(kept);
      useWorkspaceStore.getState().queueChatAttachments(draft.images.filter((image) => !kept.includes(image.url)));
      if (untouched && draft.editing !== undefined) now.setEditing(draft.editing);
    };
    offered.current.add(id);
    toast.message(text, { id, closeButton: true, duration: Number.POSITIVE_INFINITY, action: { label: box.current.restore, onClick: bringBack } });
  }, []);

  const fill = useCallback((next: { text: string; images?: QueuedChatAttachment[] }) => {
    const { sessionId, text, images, editing, notice, restore, setText, setImages, onFill } = box.current;
    const previous = last.current;
    const untouched = previous && text === previous.filled.text
      && (!next.images || !previous.filled.images || sameImages(images, previous.filled.images)) ? previous : null;
    // A prefill that waited for the column (asked for on another page) runs before the stored draft is in the box.
    const draft = untouched ? { ...untouched.draft } : { text: text || (sessionId ? loadDraft(sessionId)?.text ?? '' : '') } as Offer<Editing>['draft'];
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
    const { sessionId: open, text, setText, held } = box.current;
    if (open !== sessionId) {
      // The person is in another session: the message waits in the draft of its own.
      const stored = loadDraft(sessionId);
      saveDraft(sessionId, draftFromState({
        text: joined(content.text, stored?.text ?? ''),
        images: [...new Set([...content.images.map((image) => image.url), ...(stored?.images ?? [])])],
        sources: { ...stored?.sources, ...Object.fromEntries(content.images.map(({ url, ...source }) => [url, source])) },
      }));
      return true;
    }
    if (text.trim() !== '') {
      offer(held, { id: `composer-message-held:${(offerCount += 1)}`, draft: content, filled: {} });
      return false;
    }
    setText(content.text);
    useWorkspaceStore.getState().queueChatAttachments(content.images);
    return true;
  }, [offer]);

  // The offer belongs to this visit of the session: its setter does nothing in another one.
  const { setText } = state;
  useEffect(() => {
    const ids = offered.current;
    return () => {
      ids.forEach((id) => toast.dismiss(id));
      ids.clear();
      last.current = null;
    };
  }, [setText]);

  return { replaceDraft: fill, putBack };
}
