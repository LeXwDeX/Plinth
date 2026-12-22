import { toast } from 'sonner';

import { schemaCountMessage, schemaText, type ProductSchema } from '@/lib/product-schema';
import { hasCanvasDrag } from '@/lib/workspace/canvas-drag';
import { isImportModelFile, modelImportProfile, modelImportTextValues } from '@/lib/workspace/model-import-files';

/**
 * Files dropped from outside the page, anywhere in the window (#954). Without a receiver the browser opens the
 * file and replaces the workspace, so the studio takes every such drop: the left of the chat edge belongs to the
 * chat (attachments), the rest to the canvas. This file holds the rules shared by the window-wide manager and
 * the local receivers (composer, canvas): what counts as a file drag, how a drop is split into pictures, 3D models
 * to import (#955) and the rest, where the edge between the areas is, and the receivers the manager hands the
 * files to.
 */

export type DropZone = 'chat' | 'board';

/** A drag of files from outside; the app's own cards, layers and links are not (they carry no `Files`). */
export function isExternalFileDrag(types: ReadonlyArray<string> | DOMStringList | null | undefined): boolean {
  if (!types) return false;
  return Array.from(types as ArrayLike<string>).includes('Files') && !hasCanvasDrag(types);
}

// A drag that started in the page (an image or link of the app) is not one from outside, even when the browser lists
// `Files` for it (Chromium does for a dragged <img>); outside drags send no `dragstart` to the page. The source is
// kept rather than a flag, and it ends with the drag's `dragend` or `drop`. The source can leave the document under the
// drag (a message re-flowed by a stream): its `dragend` is then not seen, and `isConnected` alone would turn the rest of
// that drag into an outside file the canvas takes (#1054). A source that left the document therefore only counts while
// the drag stays alive, which is the document's own `dragover` (it fires while a drag moves over the page): after
// PAGE_DRAG_QUIET_MILLISECONDS without one the record is dropped, so a drag whose end was never seen (Esc after the
// source left) cannot make later outside files be left to the browser to open. The record is kept by this module itself
// from the moment it is loaded (#1027), not by a mounted component: pages without the studio shell (the harness and
// model processing panels) have picture fields too, and every receiver (the layer, the board, the composer, the
// fields) reads the same answer.
/** Longer than the slowest `dragover` cadence of a still pointer (about 350 ms, up to 550 ms in Chromium). */
export const PAGE_DRAG_QUIET_MILLISECONDS = 1000;

let pageDragSource: Node | null = null;
let pageDragSeenAt = 0;
// The data types the page drag showed while its source was still in the document. A drag's types do not change while
// it runs, so once the source left, a `dragover` with other types is another drag (an outside file dragged in after
// the page drag ended unseen, e.g. dropped outside the window): it neither keeps the record alive nor counts as the
// page's own. Unknown (no `dragover` before the source left): `pageDragStartTypes` decides, then the quiet window.
let pageDragTypes: string | null = null;
// The data types at `dragstart` (#1204), for a source that left before the first `dragover`. They are not the ones a
// `dragover` lists (Chromium and WebKit order them differently or leave `Files` out, and a handler may add its own), so
// they are not compared for equality: see `isOtherDrag`.
let pageDragStartTypes: string | null = null;

type DragTypes = ReadonlyArray<string> | DOMStringList | null | undefined;

function dragTypesKey(types: DragTypes): string | null {
  return types ? Array.from(types as ArrayLike<string>).join('\n') : null;
}

export function notePageDragStart(source: EventTarget | null, types?: DragTypes): void {
  pageDragSource = source instanceof Node ? source : null;
  pageDragSeenAt = Date.now();
  pageDragTypes = null;
  pageDragStartTypes = dragTypesKey(types);
}

export function notePageDragEnd(): void {
  pageDragSource = null;
  pageDragTypes = null;
  pageDragStartTypes = null;
}

/**
 * Whether `types` are of another drag than the recorded one, whose source left the document. Without a `dragover` of
 * the page drag to compare with, files that come with none of the data the page drag started with are another drag:
 * a dragged image or link of the page always brings its address along, a file of the system does not.
 */
function isOtherDrag(types: string): boolean {
  if (pageDragTypes !== null) return types !== pageDragTypes;
  if (pageDragStartTypes === null) return false;
  const started = pageDragStartTypes.split('\n');
  const listed = types.split('\n');
  return listed.includes('Files') && !listed.some((type) => type !== 'Files' && started.includes(type));
}

/**
 * Whether a page drag is going on: its source is in the document, or (it left) the drag was seen moving a moment ago
 * and `types` (when given) are not another drag's.
 */
function pageDragActive(types?: string | null): boolean {
  if (!pageDragSource) return false;
  if (pageDragSource.isConnected) return true;
  const otherDrag = types != null && isOtherDrag(types);
  if (!otherDrag && Date.now() - pageDragSeenAt <= PAGE_DRAG_QUIET_MILLISECONDS) return true;
  notePageDragEnd();
  return false;
}

// Capture phase: a `dragstart` handler of the app that stops propagation cannot hide the drag from the record.
if (typeof document !== 'undefined') {
  document.addEventListener('dragstart', (event) => {
    notePageDragStart(event.target, event.dataTransfer?.types);
    // A drag that a later handler cancels never starts and sends no `dragend`; once the dispatch is over, forget it,
    // or every later outside file would be taken for a page drag and left to the browser to open.
    const source = pageDragSource;
    setTimeout(() => { if (event.defaultPrevented && pageDragSource === source) notePageDragEnd(); }, 0);
  }, true);
  document.addEventListener('dragover', (event) => {
    const types = dragTypesKey(event.dataTransfer?.types);
    if (!pageDragActive(types)) return;
    pageDragSeenAt = Date.now();
    if (types !== null && pageDragSource?.isConnected) pageDragTypes = types;
  }, true);
  // The receivers read the record while the drop is dispatched; the drag is over right after it.
  document.addEventListener('drop', () => {
    const source = pageDragSource;
    setTimeout(() => { if (pageDragSource === source) notePageDragEnd(); }, 0);
  }, true);
  document.addEventListener('dragend', notePageDragEnd, true);
  // A running drag sends the page no mouse events, so one means the drag is over. A source that left the document never
  // gets its `dragend`; without this, an outside file dragged in within the quiet window would keep the stale record
  // alive through its own `dragover`s, never be taken, and be left to the browser to open (#1054).
  document.addEventListener('mousemove', () => { if (pageDragSource && !pageDragSource.isConnected) notePageDragEnd(); }, true);
}

/** A file dragged in from outside the page: `isExternalFileDrag`, and not one that started in the page itself. */
export function isOutsideFileDrag(types: DragTypes): boolean {
  return !pageDragActive(dragTypesKey(types)) && isExternalFileDrag(types);
}

/**
 * #1012: how a local receiver (a replaceable three-view slot, a picture field) tells the window-wide layer what a
 * drop on it does. The receiver puts `data-drop-intent="<Schema message key>"` on the element that takes the drop,
 * and only while it takes one (a view that cannot be replaced right now: no attribute; a picture field busy with its
 * last upload still takes the drop and refuses it, so it declares that refusal instead). The layer
 * reads it from the element under the pointer at `dragover`, shows that text there instead of the attach / canvas
 * areas, and leaves the drop to the receiver. A receiver that is the area itself (the composer is the chat, the
 * board is the canvas) declares nothing: the area's own hint already says what happens. The composer's expanded
 * editor is the exception (#1027): it is the chat's but sits over the canvas area, so it declares the chat's words.
 */
const DROP_INTENT_ATTRIBUTE = 'data-drop-intent';

/** The attribute for a receiver that takes a drop; spread it on the receiving element. */
export function dropIntent(messageKey: string): { 'data-drop-intent': string } {
  return { 'data-drop-intent': messageKey };
}

export interface LocalDropReceiver {
  /** Schema message key of what releasing here does. */
  intent: string;
  /** Where the receiver is, in client coordinates. */
  rect: { left: number; top: number; width: number; height: number };
}

/** The innermost declared receiver at or above `target`, or null when the pointer is over no receiver. */
export function localDropReceiverAt(target: EventTarget | null): LocalDropReceiver | null {
  const element = target instanceof Element ? target.closest(`[${DROP_INTENT_ATTRIBUTE}]`) : null;
  const intent = element?.getAttribute(DROP_INTENT_ATTRIBUTE);
  if (!element || !intent) return null;
  const { left, top, width, height } = element.getBoundingClientRect();
  return { intent, rect: { left, top, width, height } };
}

/**
 * The toast ID of the "no open session" refusal of a drop. One drop can be refused twice for it (its pictures by the
 * chat, its 3D files by the import, #955); under one ID the person reads it once.
 */
export const NO_SESSION_DROP_TOAST_ID = 'window-drop-no-session';

export interface SplitDrop {
  images: File[];
  /** 3D files of a format the Schema lists for import (#955); they are imported, not attached. */
  models: File[];
  /** Everything else; the drop reports it instead of swallowing it. */
  rejected: File[];
}

type ImageConversions = ProductSchema['runtime']['frontend']['image_upload']['conversions'];
type DropSchema = Pick<ProductSchema, 'runtime'>;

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
 * Pictures, 3D models and the rest, order kept inside each. `DataTransfer.files` is read-only, so one drop can only
 * be split by handing each part to its own receiver. A model is told by its extension against the Schema's import
 * formats and before the picture check, which would otherwise see a 3D file the browser labelled `image/*` as a
 * picture (the server reads the extension first as well, #953). Whether a picture is acceptable (type list, size,
 * pixels) is the upload path's check, not this one's; a model's size is the import's.
 */
export function splitDroppedFiles(files: ArrayLike<File> | null | undefined, schema?: DropSchema): SplitDrop {
  const split: SplitDrop = { images: [], models: [], rejected: [] };
  const profile = schema ? modelImportProfile(schema) : undefined;
  const conversions = schema?.runtime.frontend.image_upload.conversions;
  for (const file of Array.from(files ?? [])) {
    if (isImportModelFile(file, profile)) split.models.push(file);
    else (isDroppedPicture(file, conversions) ? split.images : split.rejected).push(file);
  }
  return split;
}

/** The side of the window a pointer is on: left of the chat's right edge is the chat, the rest the canvas. */
export function dropZoneAt(clientX: number, chatRight: number | null): DropZone {
  return chatRight !== null && clientX < chatRight ? 'chat' : 'board';
}

/**
 * The one place a drop is split (#954, #955): pictures go to `images`, 3D models to `models`, the rest to `rejected`;
 * an empty part is not called. A receiver that does not import models (a three-view slot, a picture field) passes no
 * `models`, and the models are then reported with the rest instead of being dropped unseen.
 */
export function routeDroppedFiles(
  files: ArrayLike<File> | null | undefined,
  deliver: { images: (files: File[]) => void; rejected: (files: File[]) => void; models?: (files: File[]) => void },
  schema?: DropSchema,
): void {
  const { images, models, rejected } = splitDroppedFiles(files, schema);
  if (images.length > 0) deliver.images(images);
  if (models.length > 0 && deliver.models) deliver.models(models);
  const unhandled = deliver.models ? rejected : [...rejected, ...models];
  if (unhandled.length > 0) deliver.rejected(unhandled);
}

/**
 * The Schema text that says which dropped files were ignored; plural by the active locale. Where models are
 * imported (`importsModels`), it also names what can be dropped (the formats and the ceiling of the Schema).
 */
export function unsupportedDropText(schema: ProductSchema, rejected: readonly File[], importsModels = false): string {
  // Without a declared import there are no formats or ceiling to name: the picture-only text, not empty placeholders.
  return schemaCountMessage(schema, importsModels && modelImportProfile(schema) ? 'ui.studio.window_drop.unsupported_model' : 'ui.studio.window_drop.unsupported', rejected.length, {
    count: rejected.length,
    filename: rejected[0]?.name ?? '',
    ...modelImportTextValues(schema),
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

export interface ModelDropTarget {
  /** Imports the 3D files one after another and says what happened; the drop does not wait for it. */
  accept: (files: File[]) => void;
}

// One receiver per area, registered by the component that owns the state behind it. The board receiver is
// absent whenever no canvas is ready: a 3D model on the stage, but also a canvas still loading or switching
// sessions; the manager reads the stage itself before saying which.
let chatTarget: ChatDropTarget | null = null;
let boardTarget: BoardDropTarget | null = null;
let modelTarget: ModelDropTarget | null = null;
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
export const registerModelDropTarget = (target: ModelDropTarget) => register((value) => { modelTarget = value; }, () => modelTarget, target);
export const getChatDropTarget = (): ChatDropTarget | null => chatTarget;
export const getBoardDropTarget = (): BoardDropTarget | null => boardTarget;
export const getModelDropTarget = (): ModelDropTarget | null => modelTarget;

/**
 * Hands dropped 3D files to the import (#955). Every receiver that takes a drop (the window-wide manager, the composer,
 * the canvas) calls this one function for its models, so a 3D file is imported wherever it lands. Without a registered
 * import the files are said to be unavailable, never dropped unseen.
 */
export function deliverDroppedModels(schema: ProductSchema, files: File[]): void {
  if (modelTarget) modelTarget.accept(files);
  else toast.error(schemaText(schema, 'ui.studio.window_drop.model_unavailable'));
}

/** For `useSyncExternalStore`: whether the board receiver exists is shown on the hint. */
export function subscribeDropTargets(listener: () => void): () => void {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}
