import { useEffect, useRef, type Dispatch, type SetStateAction } from 'react';
import { toast } from 'sonner';

import { loadDraft } from '@/lib/chat/composer-draft';
import { useStudioStore } from '@/store/studio-store';

/** Numbers the notices; the store's own `seq` starts over once a prefill is taken. */
let offerCount = 0;

interface ComposerPrefillState {
  sessionId: string | null;
  text: string;
  /** Scoped to one visit of the session: a new visit has a new setter. */
  setText: Dispatch<SetStateAction<string>>;
  /** Schema text of the notice that a draft was replaced, and of its restore button; without them there is no notice. */
  notice: string;
  restore: string;
  onFill: () => void;
}

/**
 * 起步卡片、「再次生成」和「重新发起」只把文字放进输入框，让用户确认后自己发送。
 * #1331: words the person had not sent are replaced, so a notice that stays until it is used or closed offers them
 * back in one step. A prefill nobody touched is not a draft: another prefill still offers the words before it.
 */
export function useComposerPrefill({ sessionId, text, setText, notice, restore, onFill }: ComposerPrefillState): void {
  const prefill = useStudioStore((state) => state.composerPrefill);
  const clearPrefill = useStudioStore((state) => state.clearComposerPrefill);
  const last = useRef<{ filled: string; draft: string; id: string } | null>(null);
  const offered = useRef(new Set<string>());

  useEffect(() => {
    if (!prefill) return;
    const filled = prefill.text;
    const previous = last.current;
    // A prefill that waited for the column (asked for on another page) runs before the stored draft is in the box.
    const kept = previous && text === previous.filled ? previous
      : { draft: text || (sessionId ? loadDraft(sessionId)?.text ?? '' : ''), id: `composer-draft-replaced:${(offerCount += 1)}` };
    last.current = { filled, draft: kept.draft, id: kept.id };
    setText(filled);
    clearPrefill();
    if (notice && restore && kept.draft.trim() !== '' && kept.draft !== filled) {
      offered.current.add(kept.id);
      toast.message(notice, {
        id: kept.id,
        closeButton: true,
        duration: Number.POSITIVE_INFINITY,
        // Words written since stay too, after the restored ones.
        action: { label: restore, onClick: () => setText((current) => (current === '' || current === filled ? kept.draft : `${kept.draft}\n${current}`)) },
      });
    }
    onFill();
  }, [prefill, clearPrefill, sessionId, text, setText, notice, restore, onFill]);

  // The offer belongs to this visit of the session: its setter does nothing in another one.
  useEffect(() => {
    const ids = offered.current;
    return () => {
      ids.forEach((id) => toast.dismiss(id));
      ids.clear();
      last.current = null;
    };
  }, [setText]);
}
