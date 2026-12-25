/**
 * The unsent part of a session's composer, kept in the browser so that switching session, a refresh or an
 * expired login does not lose it. Only what can be rebuilt is kept: text and pictures that are server assets
 * (addressed by URL with their platform IDs). A picture read from the person's disk lives in memory as a data
 * address and is dropped; the count is kept so the next visit can say so. A draft stored before #697 may still
 * carry `purpose`/`purposes`; they are ignored on read and never written again.
 */
export interface ComposerDraftSource {
  assetId?: string;
  taskId?: string;
  captureId?: string;
}

export interface ComposerDraft {
  text: string;
  images: string[];
  sources: Record<string, ComposerDraftSource>;
  /** Local pictures that could not be kept. */
  dropped: number;
}

export const DRAFT_KEY_PREFIX = 'artai.composer.draft.';

type DraftStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;

function defaultStorage(): DraftStorage | null {
  try {
    return typeof window === 'undefined' ? null : window.localStorage;
  } catch {
    return null;
  }
}

/** A picture that only exists in this tab's memory. */
export function isLocalOnlyImage(url: string): boolean {
  return url.startsWith('data:') || url.startsWith('blob:');
}

export function draftKey(sessionId: string): string {
  return `${DRAFT_KEY_PREFIX}${sessionId}`;
}

export function isEmptyDraft(draft: Pick<ComposerDraft, 'text' | 'images' | 'dropped'>): boolean {
  return draft.text.trim() === '' && draft.images.length === 0 && draft.dropped === 0;
}

/** Keeps the persistable part of the live composer state. */
export function draftFromState(state: {
  text: string;
  images: readonly string[];
  sources: Readonly<Record<string, ComposerDraftSource | undefined>>;
}): ComposerDraft {
  const images = state.images.filter((url) => !isLocalOnlyImage(url));
  const sources: Record<string, ComposerDraftSource> = {};
  for (const url of images) {
    const source = state.sources[url];
    if (source) sources[url] = { ...(source.assetId ? { assetId: source.assetId } : {}), ...(source.taskId ? { taskId: source.taskId } : {}), ...(source.captureId ? { captureId: source.captureId } : {}) };
  }
  return {
    text: state.text,
    images,
    sources,
    dropped: state.images.length - images.length,
  };
}

export function saveDraft(sessionId: string, draft: ComposerDraft, storage: DraftStorage | null = defaultStorage()): void {
  if (!storage || !sessionId) return;
  try {
    if (isEmptyDraft(draft)) storage.removeItem(draftKey(sessionId));
    else storage.setItem(draftKey(sessionId), JSON.stringify(draft));
  } catch {
    // Storage may be full or blocked: the draft then lives in memory only.
  }
}

export function clearDraft(sessionId: string, storage: DraftStorage | null = defaultStorage()): void {
  if (!storage || !sessionId) return;
  try { storage.removeItem(draftKey(sessionId)); } catch { /* see saveDraft */ }
}

/** A message left the box: its words and pictures leave the stored draft, as they leave the box; other words and pictures stay. */
export function spendDraft(sessionId: string, text: string, images: readonly string[]): void {
  const draft = loadDraft(sessionId);
  if (!draft) return;
  const left = withoutSending(draft, { text, images }) ?? draft;
  saveDraft(sessionId, { ...left, images: left.images.filter((url) => !images.includes(url)) });
}

/** Whether the stored draft still has a message that was in the box; a later visit of the session may have overwritten it. */
export function draftHolds(sessionId: string, message: { text: string; images: readonly string[] }): boolean {
  const draft = loadDraft(sessionId);
  return (draft?.text ?? '') === message.text && message.images.every((url) => isLocalOnlyImage(url) || draft?.images.includes(url));
}

/** #1334: a stored draft without the message still on its way to the server, so a new visit does not show it as unsent. */
export function withoutSending(draft: ComposerDraft | null, sending: { text: string; images: readonly string[] } | null): ComposerDraft | null {
  if (!draft || !sending || draft.text !== sending.text) return draft;
  return {
    ...draft,
    text: '',
    images: draft.images.filter((url) => !sending.images.includes(url)),
    dropped: Math.max(0, draft.dropped - sending.images.filter(isLocalOnlyImage).length),
  };
}

/** The stored draft, or null when there is none or it is not readable. Stored data is untrusted. */
export function loadDraft(sessionId: string, storage: DraftStorage | null = defaultStorage()): ComposerDraft | null {
  if (!storage || !sessionId) return null;
  try {
    const raw = storage.getItem(draftKey(sessionId));
    if (!raw) return null;
    return parseDraft(JSON.parse(raw));
  } catch {
    return null;
  }
}

function parseDraft(stored: unknown): ComposerDraft | null {
  if (!stored || typeof stored !== 'object') return null;
  const value = stored as Partial<ComposerDraft>;
  const images = Array.isArray(value.images) ? value.images.filter((url): url is string => typeof url === 'string' && url !== '' && !isLocalOnlyImage(url)) : [];
  const sources: Record<string, ComposerDraftSource> = {};
  for (const url of images) {
    const source = value.sources?.[url];
    if (!source || typeof source !== 'object') continue;
    const entry: ComposerDraftSource = {};
    if (typeof source.assetId === 'string') entry.assetId = source.assetId;
    if (typeof source.taskId === 'string') entry.taskId = source.taskId;
    if (typeof source.captureId === 'string') entry.captureId = source.captureId;
    sources[url] = entry;
  }
  // An older draft's `purpose`/`purposes` (#697) are left unread.
  const draft: ComposerDraft = {
    text: typeof value.text === 'string' ? value.text : '',
    images,
    sources,
    dropped: typeof value.dropped === 'number' && value.dropped > 0 ? Math.floor(value.dropped) : 0,
  };
  return isEmptyDraft(draft) ? null : draft;
}

/** A message that was not sent and not put back, because the box held something else (#1441). */
export interface HeldMessage extends ComposerDraft {
  id: string;
  /** The Skill the message was queued with (#1447). */
  skillId?: string;
}

/** Beside the draft, which is rewritten with every key typed; under its prefix, so signing out clears both. */
export function heldKey(sessionId: string): string {
  return `${DRAFT_KEY_PREFIX}held.${sessionId}`;
}

export function heldMessages(sessionId: string, storage: DraftStorage | null = defaultStorage()): HeldMessage[] {
  if (!storage || !sessionId) return [];
  try {
    return parseHeld(storage.getItem(heldKey(sessionId)));
  } catch {
    return [];
  }
}

/** The ids another tab released with this change of the stored messages: they were brought back or closed there. */
export function releasedElsewhere(sessionId: string, change: Pick<StorageEvent, 'key' | 'oldValue' | 'newValue'>): string[] {
  if (!sessionId || change.key !== heldKey(sessionId)) return [];
  const left = new Set(parseHeld(change.newValue).map(({ id }) => id));
  return parseHeld(change.oldValue).map(({ id }) => id).filter((id) => !left.has(id));
}

function parseHeld(raw: string | null): HeldMessage[] {
  try {
    const stored: unknown = JSON.parse(raw ?? '[]');
    if (!Array.isArray(stored)) return [];
    return stored.flatMap((entry: unknown) => {
      const draft = parseDraft(entry);
      const { id, skillId } = (entry ?? {}) as { id?: unknown; skillId?: unknown };
      return draft && typeof id === 'string' ? [{ ...draft, id, ...(typeof skillId === 'string' ? { skillId } : {}) }] : [];
    });
  } catch {
    return [];
  }
}

function saveHeld(sessionId: string, messages: HeldMessage[], storage: DraftStorage | null): void {
  if (!storage || !sessionId) return;
  try {
    if (messages.length === 0) storage.removeItem(heldKey(sessionId));
    else storage.setItem(heldKey(sessionId), JSON.stringify(messages));
  } catch { /* see saveDraft */ }
}

/** Keeps the message until it is brought back or its notice is closed; returns the id to release it by. */
export function holdMessage(sessionId: string, draft: Omit<HeldMessage, 'id'>, storage: DraftStorage | null = defaultStorage()): string {
  const id = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
  saveHeld(sessionId, [...heldMessages(sessionId, storage), { ...draft, id }], storage);
  return id;
}

export function releaseHeldMessage(sessionId: string, id: string, storage: DraftStorage | null = defaultStorage()): void {
  saveHeld(sessionId, heldMessages(sessionId, storage).filter((message) => message.id !== id), storage);
}

export function clearHeldMessages(sessionId: string, storage: DraftStorage | null = defaultStorage()): void {
  saveHeld(sessionId, [], storage);
}
