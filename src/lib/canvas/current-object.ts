/**
 * Rules about the current picture and the dashed artboard. The artboard never decides by itself what a turn
 * sends: the board is a turn's input only through an explicit action (#644, board-mode.ts). What lives here is
 * how a picture is recognised among the board's layers, the snapshot claim of an explicit canvas turn, and
 * whether the artboard still holds just the picture's own untouched layer.
 * Pure rules; the caller rasterises and uploads.
 */
import { artboardContent } from './export-canvas';
import type { ChatAttachmentClaim } from '@/lib/chat/attachments';
import type { CanvasNode } from '@/store/canvas-store';

interface ArtboardRect { x: number; y: number; width: number; height: number }

/** A picture node that still shows the original picture as it was generated or uploaded. */
export function untouchedPicture(node: CanvasNode): boolean {
  return node.type === 'image' && node.crop === undefined && !node.rotation && (node.opacity ?? 1) === 1;
}

/** The current object as the board rules read it. */
export interface BoardObject { kind: string; url: string; taskId: string; captureId?: string }

/** Maps an object's address to the one its board layer stores (the proxied asset URL). */
export type LayerUrl = (url: string, taskId: string) => string | null | undefined;

/**
 * Whether a board layer shows the current picture: the same address, a layer of the same Task (a brush-baked
 * copy keeps the Task while its address changes), or the same 3D capture. A `canvas:` ID names no Task (a
 * picture made on the board, shared by several layers), so only the address counts for it.
 */
export function showsObject(node: CanvasNode, object: BoardObject, resolveUrl: LayerUrl): boolean {
  if (node.type !== 'image' || object.kind !== 'image') return false;
  const url = resolveUrl(object.url, object.taskId) ?? object.url;
  if (url && node.imageUrl === url) return true;
  // A capture names the model it was taken from as its Task: another capture of that model is not this one.
  if (object.captureId) return node.captureId === object.captureId;
  return object.taskId !== '' && !object.taskId.startsWith('canvas:') && node.taskId === object.taskId;
}

/**
 * The selection claim of the artboard snapshot a turn sends (#272): the uploaded picture and how many visible
 * layers were flattened into it (the same artboardContent rule the rasteriser uses). The server measures the
 * picture's size itself and gives it the canvas role on a canvas turn; the count only tells the Agent how many
 * layers the layout holds.
 */
export function canvasSnapshotClaim(
  url: string,
  nodes: readonly CanvasNode[],
  artboard: ArtboardRect,
): ChatAttachmentClaim {
  const content = artboardContent(nodes, artboard);
  const sources = snapshotSources(content);
  return {
    kind: 'image', url,
    ...(content.length > 0 ? { canvasLayers: content.length } : {}),
    ...(sources.length > 0 ? { canvasSources: sources } : {}),
  };
}

/**
 * #189: the generated pictures the snapshot flattens (each once), so a tool that takes a source Task — the
 * Creative Lab build — can resolve the snapshot back to the preview it shows. Uploads, pasted pictures and 3D
 * captures name no source Task. The server verifies every URL for the owner and session before using it.
 */
function snapshotSources(content: readonly CanvasNode[]): string[] {
  const sources: string[] = [];
  for (const node of content) {
    if (node.type !== 'image' || !node.taskId || node.captureId || !node.imageUrl || node.imageUrl.startsWith('data:')) continue;
    if (!sources.includes(node.imageUrl)) sources.push(node.imageUrl);
  }
  return sources;
}

/**
 * Whether the artboard holds more than the object's own untouched picture (a second picture, a drawing, a
 * crop, a hand-painted change). Only decides whether "merge as a new version" is offered; it never decides
 * whether a turn sends the board.
 */
export function artboardDiffersFromObject(
  nodes: readonly CanvasNode[],
  artboard: ArtboardRect,
  object: { url: string },
  resolveUrl: (url: string) => string,
): boolean {
  const content = artboardContent(nodes, artboard);
  if (content.length !== 1) return content.length > 1;
  const [only] = content;
  return !untouchedPicture(only) || only.imageUrl !== resolveUrl(object.url);
}
