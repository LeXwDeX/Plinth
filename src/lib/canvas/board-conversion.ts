/**
 * Whether a 转 3D press on a picture converts the board instead of the picture (#736). The one place a picture's
 * layer in the frame still decides whether the board is sent: the stage toolbar's 转 3D, which the person presses
 * while looking at the board and which says 将转画板 beside the button. The label (stage-header) and the click
 * itself (toThreeD) share this rule, so the button never promises what the press does not do: the board is
 * converted only while a delivered dashed frame holds this picture's own layer. Conversation turns do not ask
 * (#644): a frame holding other pictures only, or none, converts the picture itself.
 */
import { boardDeliveryOf, type BoardDelivery } from './board-delivery';
import { artboardContent } from './export-canvas';
import { showsObject, type BoardObject, type LayerUrl } from './current-object';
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
  const holdsObject = artboardContent(nodesOf(object.sessionId), delivery.artboard).some((node) => showsObject(node, object, resolveUrl));
  return holdsObject ? delivery : null;
}
