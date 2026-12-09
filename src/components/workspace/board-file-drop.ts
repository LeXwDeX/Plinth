import { toast } from 'sonner';

import type { ProductSchema } from '@/lib/product-schema';
import { deliverDroppedModels, isOutsideFileDrag, routeDroppedFiles, unsupportedDropText } from '@/lib/workspace/window-drop';

/**
 * The canvas board's receiver of files dragged in from outside the page (#954, #955). Only an outside file drag is
 * answered (#1027): a picture of the page dragged onto the board (Chromium lists `Files` for a dragged <img>) is
 * neither taken nor placed. The canvas changes only through an explicit put-in (double click or its button, #681),
 * so that drag does nothing here and nothing is said. Result cards have their own path in the board and never get here.
 */

/** Takes (`preventDefault`) a `dragover` of an outside file; false, and untouched, for anything else. */
export function takeBoardFileDragOver(event: DragEvent): boolean {
  if (!isOutsideFileDrag(event.dataTransfer?.types)) return false;
  event.preventDefault();
  return true;
}

/**
 * Takes the drop of an outside file (any file is taken, the browser would open it in place of the workspace): pictures
 * land where they were dropped, a 3D file is imported and opened on the stage, the rest is reported. False, and
 * untouched, for anything else.
 */
export function takeBoardFileDrop(
  event: DragEvent,
  { schema, place }: { schema: ProductSchema; place: (files: File[], point: { x: number; y: number }) => void },
): boolean {
  if (!isOutsideFileDrag(event.dataTransfer?.types)) return false;
  event.preventDefault();
  routeDroppedFiles(event.dataTransfer?.files, {
    images: (files) => place(files, { x: event.clientX, y: event.clientY }),
    // #955: a 3D file is imported and opened on the stage, not placed on the canvas; the drop is taken either way.
    models: (files) => { deliverDroppedModels(schema, files); },
    rejected: (files) => { toast.error(unsupportedDropText(schema, files, true)); },
  }, schema);
  return true;
}
