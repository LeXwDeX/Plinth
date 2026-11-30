/**
 * Whether a 转 3D press on a picture converts the board instead of the picture (#610, #736). The one rule the stage
 * toolbar's label (将转画板) and the click itself (toThreeD) share, so the button never promises what the press
 * does not do: the board is converted only while a delivered dashed frame holds this picture's own layer.
 */
import { boardDeliveryOf, type BoardDelivery } from './board-delivery';
import { currentObjectSource, type BoardObject, type LayerUrl } from './current-object';
import type { CanvasNode } from '@/store/canvas-store';

/** The delivered frame that 转 3D converts for this picture, or null when the picture itself is converted. */
export function boardConvertedTo3D(
  object: (BoardObject & { sessionId?: string }) | null | undefined,
  nodesOf: (sessionId: string) => readonly CanvasNode[],
  resolveUrl: LayerUrl,
): BoardDelivery | null {
  if (!object || object.kind !== 'image' || !object.sessionId) return null;
  const delivery = boardDeliveryOf(object.sessionId);
  if (!delivery) return null;
  return currentObjectSource(nodesOf(object.sessionId), delivery.artboard, object, resolveUrl) === 'canvas' ? delivery : null;
}
