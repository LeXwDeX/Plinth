import { schemaCountMessage, type ProductSchema } from '@/lib/product-schema';
import { hasCanvasDrag } from '@/lib/workspace/canvas-drag';

/**
 * Files dropped from outside the page, anywhere in the window (#954). Without a receiver the browser opens the
 * file and replaces the workspace, so the studio takes every such drop: the left of the chat edge belongs to the
 * chat (attachments), the rest to the canvas. This file holds the rules shared by the window-wide manager and
 * the local receivers (composer, canvas): what counts as a file drag, how a drop is split into pictures and the
 * rest, where the edge between the two areas is, and the two receivers the manager hands the files to.
 */

export type DropZone = 'chat' | 'board';

/** A drag of files from outside; the app's own cards, layers and links are not (they carry no `Files`). */
export function isExternalFileDrag(types: ReadonlyArray<string> | DOMStringList | null | undefined): boolean {
  if (!types) return false;
  return Array.from(types as ArrayLike<string>).includes('Files') && !hasCanvasDrag(types);
}

export interface SplitDrop {
  images: File[];
  /** Everything that is not a picture; the drop reports it instead of swallowing it. */
  rejected: File[];
}

type ImageConversions = ProductSchema['runtime']['frontend']['image_upload']['conversions'];

/**
 * A picture by its media type, or by a conversion rule's extension (a `.dib` or `.bmp` often arrives with no
 * media type, and the upload path converts it by name).
 */
function isDroppedPicture(file: File, conversions: ImageConversions | undefined): boolean {
  if (file.type.startsWith('image/')) return true;
  const name = file.name.toLowerCase();
  return (conversions ?? []).some((rule) => (rule.source_extensions ?? []).some((extension) => name.endsWith(extension.toLowerCase())));
}

/**
 * Pictures and the rest, order kept. `DataTransfer.files` is read-only, so one drop can only be split by
 * handing each part to its own receiver. Whether a picture is acceptable (type list, size, pixels) is the
 * upload path's check, not this one's.
 */
export function splitDroppedFiles(files: ArrayLike<File> | null | undefined, conversions?: ImageConversions): SplitDrop {
  const split: SplitDrop = { images: [], rejected: [] };
  for (const file of Array.from(files ?? [])) (isDroppedPicture(file, conversions) ? split.images : split.rejected).push(file);
  return split;
}

/** The side of the window a pointer is on: left of the chat's right edge is the chat, the rest the canvas. */
export function dropZoneAt(clientX: number, chatRight: number | null): DropZone {
  return chatRight !== null && clientX < chatRight ? 'chat' : 'board';
}

/** The one place a drop is split: pictures go to `images`, the rest to `rejected`; an empty part is not called. */
export function routeDroppedFiles(
  files: ArrayLike<File> | null | undefined,
  deliver: { images: (files: File[]) => void; rejected: (files: File[]) => void },
  conversions?: ImageConversions,
): void {
  const { images, rejected } = splitDroppedFiles(files, conversions);
  if (images.length > 0) deliver.images(images);
  if (rejected.length > 0) deliver.rejected(rejected);
}

/** The Schema text that says which dropped files were ignored; plural by the active locale. */
export function unsupportedDropText(schema: ProductSchema, rejected: readonly File[]): string {
  return schemaCountMessage(schema, 'ui.studio.window_drop.unsupported', rejected.length, {
    count: rejected.length,
    filename: rejected[0]?.name ?? '',
  });
}

export interface ChatDropTarget {
  /** The composer is uploading or preparing: it does not take files, and the drop says so. */
  locked: boolean;
  /**
   * Resolves `false` when no picture was attached (the receiver said why: limit reached, unreadable, session
   * changed); anything else means at least one was.
   */
  accept: (files: File[]) => boolean | void | Promise<boolean | void>;
}

export interface BoardDropTarget {
  /** `point` is where the pointer was, in client coordinates; the board places the pictures there. */
  accept: (files: File[], point: { x: number; y: number }) => void;
}

// One receiver per area, registered by the component that owns the state behind it. The board receiver is
// absent whenever no canvas is ready: a 3D model on the stage, but also a canvas still loading or switching
// sessions; the manager reads the stage itself before saying which.
let chatTarget: ChatDropTarget | null = null;
let boardTarget: BoardDropTarget | null = null;
const listeners = new Set<() => void>();
const notify = () => listeners.forEach((listener) => listener());

function register<T>(set: (value: T | null) => void, get: () => T | null, value: T): () => void {
  set(value);
  notify();
  // A cleanup that runs after a newer registration (effect re-run order) leaves the newer one alone.
  return () => {
    if (get() !== value) return;
    set(null);
    notify();
  };
}

export const registerChatDropTarget = (target: ChatDropTarget) => register((value) => { chatTarget = value; }, () => chatTarget, target);
export const registerBoardDropTarget = (target: BoardDropTarget) => register((value) => { boardTarget = value; }, () => boardTarget, target);
export const getChatDropTarget = (): ChatDropTarget | null => chatTarget;
export const getBoardDropTarget = (): BoardDropTarget | null => boardTarget;

/** For `useSyncExternalStore`: whether the board receiver exists is shown on the hint. */
export function subscribeDropTargets(listener: () => void): () => void {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}
