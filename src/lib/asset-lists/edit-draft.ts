import type { AssetListCrop, AssetListReference, CropInstruction } from '@/lib/asset-lists/client';

/** #331: one item while the card is editing. */
export interface DraftItem {
  /** React key and the identity merge keeps: a merged item keeps the first one. */
  key: string;
  kind: string;
  name: string;
  description: string;
  /** Empty on an item drawn by this editor: the server then picks the route. */
  routeID: string;
  references: AssetListReference[];
  state: string;
  /** The region the item's crop was cut from, when the browser resolved it. */
  origin?: AssetListCrop;
  /** An unsaved re-crop instruction to send with the edit. */
  crop?: CropInstruction;
}

/**
 * #331: the list as editing began. A save carries this snapshot's version,
 * title and brief, never the live detail's: a list that advanced under the
 * draft must not be overwritten with a version the person never edited.
 */
export interface EditBaseline {
  id: string;
  version: number;
  title: string;
  brief: Record<string, unknown>;
  status: string;
}

/** #1442: the unsaved changes of one list, kept in this tab so a session switch or a refresh does not lose them. */
export interface ListEditDraft {
  baseline: EditBaseline;
  items: DraftItem[];
}

const KEY_PREFIX = 'plinth.assetListDraft.';

/**
 * The card whose draft is the stored one, per list. The conversation and the project panel can show the same list; only
 * one of them restores and stores, so two open editors never overwrite each other here.
 */
const holders = new Map<string, object>();

/** Whether `card` is the one that restores and stores the list's draft; the first card to ask is, until it releases. */
export function holdListDraft(listID: string, card: object): boolean {
  const holder = holders.get(listID);
  if (holder && holder !== card) return false;
  holders.set(listID, card);
  return true;
}

/** The card is gone or shows another list; what it stored stays for the next one. */
export function releaseListDraft(listID: string, card: object): void {
  if (holders.get(listID) === card) holders.delete(listID);
}

function storage(): Storage | null {
  try {
    return typeof window === 'undefined' ? null : window.sessionStorage;
  } catch {
    return null;
  }
}

export function storeListDraft(draft: ListEditDraft): void {
  try {
    storage()?.setItem(KEY_PREFIX + draft.baseline.id, JSON.stringify(draft));
  } catch { /* Full or blocked storage: the draft then lives in the card only. */ }
}

/** The draft was saved, cancelled or can no longer be saved. A draft another card holds is not touched. */
export function dropListDraft(listID: string, card: object): void {
  const holder = holders.get(listID);
  if (holder && holder !== card) return;
  holders.delete(listID);
  try {
    storage()?.removeItem(KEY_PREFIX + listID);
  } catch { /* see storeListDraft */ }
}

/** The stored draft of the list, or null when there is none or it is not readable. */
export function storedListDraft(listID: string): ListEditDraft | null {
  try {
    const stored = JSON.parse(storage()?.getItem(KEY_PREFIX + listID) ?? 'null') as Partial<ListEditDraft> | null;
    const { baseline, items } = stored ?? {};
    if (baseline?.id !== listID || typeof baseline.version !== 'number' || typeof baseline.title !== 'string') return null;
    if (!Array.isArray(items) || items.length === 0) return null;
    const readable = items.every((item) => [item?.key, item?.kind, item?.name, item?.description, item?.routeID].every((value) => typeof value === 'string')
      && Array.isArray(item.references));
    return readable ? { baseline, items } : null;
  } catch {
    return null;
  }
}
