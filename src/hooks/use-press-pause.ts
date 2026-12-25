import { useLayoutEffect, useRef, useState } from 'react';

/** How long after the content under a button changed a press is still about the old content. */
export const PRESS_PAUSE_MS = 500;

export interface PressPause {
  /** What the button of `key` does or costs has just changed. */
  changed: (key?: string) => void;
  /**
   * Whether this press came too soon after that to be an answer to the new content: the second half of a double click
   * or double tap, Enter pressed twice or held. Each such press starts the pause again.
   */
  tooSoon: (key?: string) => boolean;
}

/** #1437, #1441: a button whose content is replaced in place takes no press for a moment, one pause per key. */
export function createPressPause(): PressPause {
  const changedAt = new Map<string, number>();
  const changed = (key = '') => { changedAt.set(key, Date.now()); };
  return {
    changed,
    tooSoon: (key = '') => {
      const at = changedAt.get(key);
      if (at === undefined || Date.now() - at >= PRESS_PAUSE_MS) return false;
      changed(key);
      return true;
    },
  };
}

/** The pause of one button whose content is known while it renders; it starts whenever other content takes its place (undefined: no button). */
export function usePressPause<T>(content: T | undefined): PressPause & { /** The person's own action led to this content: no pause for it. */ seen: (content: T) => void } {
  const [pause] = useState(createPressPause);
  const last = useRef(content);
  useLayoutEffect(() => {
    if (content === undefined || last.current === content) return;
    if (last.current !== undefined) pause.changed();
    last.current = content;
  }, [content, pause]);
  const [seen] = useState(() => (next: T) => { last.current = next; });
  return { ...pause, seen };
}
