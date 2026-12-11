'use client';

import { Ban, ImagePlus, Paperclip, Replace } from 'lucide-react';
import { useEffect, useRef, useState, useSyncExternalStore, type RefObject } from 'react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { useModelImportAvailable } from '@/hooks/use-model-import-offering';
import { schemaText } from '@/lib/product-schema';
import { cn } from '@/lib/utils';
import { modelImportProfile } from '@/lib/workspace/model-import-files';
import { selectionForSession } from '@/lib/workspace/session-scope';
import {
  deliverDroppedModels, dropZoneAt, getBoardDropTarget, getChatDropTarget, isOutsideFileDrag, localDropReceiverAt, notePageDragEnd,
  NO_SESSION_DROP_TOAST_ID, routeDroppedFiles, subscribeDropTargets, unsupportedDropText, type DropZone, type LocalDropReceiver,
} from '@/lib/workspace/window-drop';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore, type CurrentObject } from '@/store/workspace-store';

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

/**
 * Whether the stage really shows a 3D model, read the way the stage itself picks its view. A missing board
 * receiver alone does not say so: the canvas is also absent while it loads or switches sessions.
 */
function stageShowsModel(currentObject: CurrentObject | null, sessionId: string | null): boolean {
  return selectionForSession(currentObject, sessionId)?.kind === 'model';
}

// The icon of a declared intent: replacing a view, refusing (a field or the composer that cannot take the drop), the
// attachment of the composer's expanded editor, else filling a picture field.
const INTENT_ICONS: Record<string, typeof Paperclip> = {
  'ui.studio.three_view.drop_replace_intent': Replace,
  'ui.studio.window_drop.chat_hint': Paperclip,
  'ui.studio.window_drop.field_disabled_intent': Ban,
  'ui.studio.window_drop.no_session': Ban,
  'ui.studio.window_drop.locked': Ban,
};

// #1027: the intents that say the drop will not be taken. They are drawn weaker (muted outline, no emphasis) than one
// that does something, so a refusal does not look like an invitation.
const UNAVAILABLE_INTENTS = new Set(['ui.studio.window_drop.field_disabled_intent', 'ui.studio.window_drop.no_session', 'ui.studio.window_drop.locked']);

function sameReceiver(a: LocalDropReceiver | null, b: LocalDropReceiver | null): boolean {
  if (a === null || b === null) return a === b;
  return a.intent === b.intent && a.rect.left === b.rect.left && a.rect.top === b.rect.top && a.rect.width === b.rect.width && a.rect.height === b.rect.height;
}

/** The two receivers' state as one comparable string: the chat absent (no session), locked or open, and whether a canvas is mounted. */
function targetsSnapshot(): string {
  const chat = getChatDropTarget();
  return `${chat ? (chat.locked ? 'locked' : 'open') : 'none'}|${getBoardDropTarget() ? 'board' : 'none'}`;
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
 *
 * #955: a 3D file (told by its extension against the Schema's import formats at the drop, not while dragging) is
 * imported wherever it lands and opened on the stage; both areas say so in one more line, and the picture receivers
 * only ever see pictures.
 *
 * #1012: a local receiver that takes a drop of its own (a replaceable three-view slot, a picture field) declares it
 * with `data-drop-intent` (see `window-drop.ts`). While the pointer is over one, the layer outlines it and says what
 * releasing there does instead of marking the two areas, so the hint never promises an attachment the receiver
 * will not make.
 */
export function WindowDropLayer({ chatSlot }: { chatSlot: RefObject<HTMLElement | null> }) {
  const { schema } = useProductSchema();
  // Known to have no available import Offering: the layer does not promise an import it cannot make (#1068).
  const importUnavailable = useModelImportAvailable(schema) === false;
  const [state, setState] = useState<{ zone: DropZone; chatRight: number | null; receiver: LocalDropReceiver | null } | null>(null);
  const targets = useSyncExternalStore(subscribeDropTargets, targetsSnapshot, targetsSnapshot);
  const sessionId = useChatStore((store) => store.activeSessionId);
  const stageModel = useWorkspaceStore((store) => stageShowsModel(store.currentObject, sessionId));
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

    // Which drags are outside files (and not an in-page drag the browser lists `Files` for) is shared with the local receivers.
    const external = (event: DragEvent) => isOutsideFileDrag(event.dataTransfer?.types);
    const onDragEnd = () => { hide(); };

    const onDragOver = (event: DragEvent) => {
      if (!external(event)) return;
      // Whether a drop here is useful is only known at the drop (the file names are hidden while dragging):
      // every point of the window is a valid target so the browser never navigates.
      event.preventDefault();
      if (event.dataTransfer) event.dataTransfer.dropEffect = 'copy';
      const chatRight = measure();
      const zone = dropZoneAt(event.clientX, chatRight);
      // #1012: over a receiver that says what a drop on it does (a replaceable view, a picture field), that is shown
      // instead of the two areas: the drop is theirs, so the hint must not promise the attachment or the canvas.
      const receiver = localDropReceiverAt(event.target);
      setState((current) => (current && current.zone === zone && current.chatRight === chatRight && sameReceiver(current.receiver, receiver)
        ? current : { zone, chatRight, receiver }));
      clearIdle();
      idle.current = window.setTimeout(hide, DRAGOVER_IDLE_MILLISECONDS);
    };
    const onDragLeave = (event: DragEvent) => {
      if (!external(event)) return;
      if (leftWindow(event)) hide();
    };
    const onKeyDown = (event: KeyboardEvent) => { if (event.key === 'Escape') hide(); };

    const onDrop = (event: DragEvent) => {
      hide();
      const fromOutside = external(event);
      notePageDragEnd();
      if (!fromOutside) return;
      // A local receiver took it (composer, canvas, a three-view slot, an image field): it is theirs.
      if (event.defaultPrevented) return;
      event.preventDefault();
      const zone = dropZoneAt(event.clientX, measure());
      const point = { x: event.clientX, y: event.clientY };
      // Resolves whether a picture was really attached; the refusals are said at once, before any wait.
      const attachToChat = async (files: File[]): Promise<boolean> => {
        const chat = getChatDropTarget();
        if (!chat) { toast.error(schemaText(schemaRef.current, 'ui.studio.window_drop.no_session'), { id: NO_SESSION_DROP_TOAST_ID }); return false; }
        if (chat.locked) { toast.error(schemaText(schemaRef.current, 'ui.studio.window_drop.locked')); return false; }
        return (await chat.accept(files)) !== false;
      };
      routeDroppedFiles(event.dataTransfer?.files, {
        images: (files) => {
          const board = zone === 'board' ? getBoardDropTarget() : null;
          if (board) { board.accept(files, point); return; }
          // The canvas side with a 3D model on the stage: say where the pictures went, once they are really there.
          // A canvas still loading is not named as a model; its hint said "add as an attachment" already.
          const onModel = zone === 'board' && stageShowsModel(useWorkspaceStore.getState().currentObject, useChatStore.getState().activeSessionId);
          void attachToChat(files).then((attached) => {
            if (attached && onModel) toast.info(schemaText(schemaRef.current, 'ui.studio.window_drop.board_fallback'));
          });
        },
        // #955: a 3D file is imported wherever it lands, and opened on the stage; the picture receivers never see it.
        models: (files) => { deliverDroppedModels(schemaRef.current, files); },
        rejected: (files) => { toast.error(unsupportedDropText(schemaRef.current, files, true)); },
      }, schemaRef.current);
    };

    document.addEventListener('dragenter', onDragOver);
    document.addEventListener('dragover', onDragOver);
    document.addEventListener('dragleave', onDragLeave);
    document.addEventListener('drop', onDrop);
    document.addEventListener('dragend', onDragEnd);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('dragenter', onDragOver);
      document.removeEventListener('dragover', onDragOver);
      document.removeEventListener('dragleave', onDragLeave);
      document.removeEventListener('drop', onDrop);
      document.removeEventListener('dragend', onDragEnd);
      document.removeEventListener('keydown', onKeyDown);
      clearIdle();
    };
  }, [chatSlot]);

  if (!state) return null;
  if (state.receiver) {
    const { intent, rect } = state.receiver;
    const IntentIcon = INTENT_ICONS[intent] ?? ImagePlus;
    const unavailable = UNAVAILABLE_INTENTS.has(intent);
    return (
      // A local receiver is under the pointer: outline it and say what releasing there does, nothing else.
      <div aria-hidden="true" data-testid="window-drop-layer" className="pointer-events-none fixed inset-0 z-blocking">
        <div
          data-testid="window-drop-intent-outline"
          data-state={unavailable ? 'unavailable' : 'available'}
          style={{ left: rect.left, top: rect.top, width: rect.width, height: rect.height }}
          className={cn('absolute box-border rounded-md border-2 border-dashed', unavailable ? 'border-muted-foreground/50 bg-muted/40' : 'border-primary bg-primary/20')}
        />
        <div
          data-testid="window-drop-intent"
          style={{ left: rect.left + rect.width / 2, top: rect.top + rect.height / 2 }}
          className={cn(
            'absolute flex -translate-x-1/2 -translate-y-1/2 items-center gap-1.5 whitespace-nowrap rounded-xl bg-popover px-3 py-1.5 text-xs text-popover-foreground shadow-lg ring-1',
            unavailable ? 'font-medium ring-foreground/10' : 'font-semibold ring-primary',
          )}
        >
          <IntentIcon aria-hidden className={cn('size-4', unavailable ? 'text-muted-foreground' : 'text-primary')} />
          {schemaText(schema, intent)}
        </div>
      </div>
    );
  }
  const [chatState, boardState] = targets.split('|');
  const boardMounted = boardState === 'board';
  // What a drop that ends up in the chat does: nothing without a session, nothing while locked, else it attaches.
  const chatRefusal = chatState === 'none' ? 'ui.studio.window_drop.no_session' : chatState === 'locked' ? 'ui.studio.window_drop.locked' : null;
  // No canvas ready: the 3D wording only when a model is really on the stage, else the plain attachment hint.
  const boardFallbackHint = stageModel ? 'ui.studio.window_drop.board_unavailable_hint' : 'ui.studio.window_drop.chat_hint';
  // #955: a 3D file is imported wherever it is released and opened on the stage, so both areas say so. The drag does not
  // show file names, so this is told for every file drag; it needs an open session to import into, and a Schema that
  // declares an import at all and whose import can run.
  const modelHint = chatState === 'none' || importUnavailable || !modelImportProfile(schema) ? null : schemaText(schema, 'ui.studio.window_drop.model_hint');
  const chatRight = state.chatRight ?? 0;
  const zones: Array<{ zone: DropZone; title: string; hint: string; icon: typeof Paperclip; style: { width: number } | { left: number } }> = [
    {
      zone: 'chat',
      title: schemaText(schema, 'ui.studio.window_drop.chat_title'),
      hint: schemaText(schema, chatRefusal ?? 'ui.studio.window_drop.chat_hint'),
      icon: Paperclip,
      style: { width: chatRight },
    },
    {
      zone: 'board',
      title: schemaText(schema, 'ui.studio.window_drop.board_title'),
      hint: schemaText(schema, boardMounted ? 'ui.studio.window_drop.board_hint' : chatRefusal ?? boardFallbackHint),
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
              {modelHint ? <span data-testid={`window-drop-model-hint-${zone}`} className="text-xs font-medium text-primary">{modelHint}</span> : null}
            </div>
          </div>
        );
      })}
    </div>
  );
}
