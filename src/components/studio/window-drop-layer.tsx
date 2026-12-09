'use client';

import { ImagePlus, Paperclip } from 'lucide-react';
import { useEffect, useRef, useState, useSyncExternalStore, type RefObject } from 'react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { schemaText } from '@/lib/product-schema';
import { cn } from '@/lib/utils';
import {
  dropZoneAt, getBoardDropTarget, getChatDropTarget, isExternalFileDrag, routeDroppedFiles, subscribeDropTargets,
  unsupportedDropText, type DropZone,
} from '@/lib/workspace/window-drop';

/**
 * Browsers send no `dragover` once a drag is cancelled outside the page (Esc, or released over another app), and
 * the `dragleave` of a drag that left the window is not reliable in Safari. The layer therefore also goes when
 * the dragover stream stops; a drag that is still over the page sends one every few hundred milliseconds.
 */
const DRAGOVER_IDLE_MILLISECONDS = 1200;

/** `dragleave` with no related target and the pointer on the window edge (or at 0,0 as Safari reports it). */
function leftWindow(event: DragEvent): boolean {
  if (event.relatedTarget) return false;
  const { clientX: x, clientY: y } = event;
  return (x === 0 && y === 0) || x <= 0 || y <= 0 || x >= window.innerWidth - 1 || y >= window.innerHeight - 1;
}

/** The two receivers' state as one comparable string: the chat locked, and whether a canvas is mounted. */
function targetsSnapshot(): string {
  return `${getChatDropTarget()?.locked ? 'locked' : 'open'}|${getBoardDropTarget() ? 'board' : 'none'}`;
}

/**
 * #954: takes every file dragged in from outside, anywhere in the window, so the browser never opens it in place
 * of the workspace. While one is dragged over, two areas are marked and say what releasing does: the left of
 * the chat's edge is the chat (attachments), the rest the canvas; the one under the pointer is emphasised.
 *
 * It listens on `document` in the bubble phase, after the local receivers (composer, canvas, three-view cards,
 * image upload fields): a drop one of them already took is `defaultPrevented` and is left alone, so nothing is
 * dispatched twice. Only the drops it takes itself are split here, pictures to the receiver of the area under
 * the pointer and the rest reported. Pointer events of the app are untouched (the layer is `pointer-events-none`).
 */
export function WindowDropLayer({ chatSlot }: { chatSlot: RefObject<HTMLElement | null> }) {
  const { schema } = useProductSchema();
  const [state, setState] = useState<{ zone: DropZone; chatRight: number | null } | null>(null);
  const targets = useSyncExternalStore(subscribeDropTargets, targetsSnapshot, targetsSnapshot);
  const idle = useRef<number | null>(null);
  const schemaRef = useRef(schema);
  schemaRef.current = schema;

  useEffect(() => {
    const clearIdle = () => {
      if (idle.current !== null) window.clearTimeout(idle.current);
      idle.current = null;
    };
    const hide = () => { clearIdle(); setState(null); };
    const measure = () => chatSlot.current?.getBoundingClientRect().right ?? null;

    const onDragOver = (event: DragEvent) => {
      if (!isExternalFileDrag(event.dataTransfer?.types)) return;
      // Whether a drop here is useful is only known at the drop (the file names are hidden while dragging):
      // every point of the window is a valid target so the browser never navigates.
      event.preventDefault();
      if (event.dataTransfer) event.dataTransfer.dropEffect = 'copy';
      const chatRight = measure();
      const zone = dropZoneAt(event.clientX, chatRight);
      setState((current) => (current && current.zone === zone && current.chatRight === chatRight ? current : { zone, chatRight }));
      clearIdle();
      idle.current = window.setTimeout(hide, DRAGOVER_IDLE_MILLISECONDS);
    };
    const onDragLeave = (event: DragEvent) => {
      if (!isExternalFileDrag(event.dataTransfer?.types)) return;
      if (leftWindow(event)) hide();
    };
    const onKeyDown = (event: KeyboardEvent) => { if (event.key === 'Escape') hide(); };

    const onDrop = (event: DragEvent) => {
      hide();
      if (!isExternalFileDrag(event.dataTransfer?.types)) return;
      // A local receiver took it (composer, canvas, a three-view slot, an image field): it is theirs.
      if (event.defaultPrevented) return;
      event.preventDefault();
      const zone = dropZoneAt(event.clientX, measure());
      const point = { x: event.clientX, y: event.clientY };
      const attachToChat = (files: File[]) => {
        const chat = getChatDropTarget();
        if (!chat) { toast.error(schemaText(schemaRef.current, 'ui.studio.window_drop.no_session')); return false; }
        if (chat.locked) { toast.error(schemaText(schemaRef.current, 'ui.studio.window_drop.locked')); return false; }
        chat.accept(files);
        return true;
      };
      routeDroppedFiles(event.dataTransfer?.files, {
        images: (files) => {
          const board = zone === 'board' ? getBoardDropTarget() : null;
          if (board) { board.accept(files, point); return; }
          const attached = attachToChat(files);
          // The canvas side with no canvas mounted (a 3D model on the stage): say where the pictures went.
          if (attached && zone === 'board') toast.info(schemaText(schemaRef.current, 'ui.studio.window_drop.board_fallback'));
        },
        rejected: (files) => { toast.error(unsupportedDropText(schemaRef.current, files)); },
      });
    };

    document.addEventListener('dragenter', onDragOver);
    document.addEventListener('dragover', onDragOver);
    document.addEventListener('dragleave', onDragLeave);
    document.addEventListener('drop', onDrop);
    document.addEventListener('dragend', hide);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('dragenter', onDragOver);
      document.removeEventListener('dragover', onDragOver);
      document.removeEventListener('dragleave', onDragLeave);
      document.removeEventListener('drop', onDrop);
      document.removeEventListener('dragend', hide);
      document.removeEventListener('keydown', onKeyDown);
      clearIdle();
    };
  }, [chatSlot]);

  if (!state) return null;
  const [chatLocked, boardMounted] = targets.split('|').map((part) => part === 'locked' || part === 'board');
  const chatRight = state.chatRight ?? 0;
  const zones: Array<{ zone: DropZone; title: string; hint: string; icon: typeof Paperclip; style: { width: number } | { left: number } }> = [
    {
      zone: 'chat',
      title: schemaText(schema, 'ui.studio.window_drop.chat_title'),
      hint: schemaText(schema, chatLocked ? 'ui.studio.window_drop.locked' : 'ui.studio.window_drop.chat_hint'),
      icon: Paperclip,
      style: { width: chatRight },
    },
    {
      zone: 'board',
      title: schemaText(schema, 'ui.studio.window_drop.board_title'),
      hint: schemaText(schema, boardMounted ? 'ui.studio.window_drop.board_hint' : 'ui.studio.window_drop.board_unavailable_hint'),
      icon: ImagePlus,
      style: { left: chatRight },
    },
  ];
  return (
    // Pure display: the two areas are told apart by outline, fill and icon (no motion), in both themes.
    <div aria-hidden="true" data-testid="window-drop-layer" className="pointer-events-none fixed inset-0 z-blocking">
      {zones.map(({ zone, title, hint, icon: Icon, style }) => {
        const active = state.zone === zone;
        return (
          <div
            key={zone}
            data-testid={`window-drop-zone-${zone}`}
            data-state={active ? 'active' : 'standby'}
            style={style}
            className={cn(
              'absolute inset-y-0 box-border flex flex-col items-center justify-center overflow-hidden border-2 border-dashed p-3 text-center',
              zone === 'chat' ? 'left-0' : 'right-0',
              active ? 'border-primary bg-primary/20' : 'border-primary/40 bg-primary/5',
            )}
          >
            {/* An opaque label, so the words stay readable over whatever the area covers. */}
            <div className={cn('flex max-w-72 flex-col items-center gap-1 rounded-xl bg-popover px-5 py-3 text-popover-foreground shadow-lg ring-1', active ? 'ring-primary' : 'ring-foreground/10')}>
              <Icon aria-hidden className={cn('size-7', active ? 'text-primary' : 'text-primary/60')} />
              <span className={cn('text-sm', active ? 'font-semibold' : 'font-medium')}>{title}</span>
              <span className="text-xs text-muted-foreground">{hint}</span>
            </div>
          </div>
        );
      })}
    </div>
  );
}
