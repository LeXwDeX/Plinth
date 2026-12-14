// @vitest-environment jsdom
import React, { createRef } from 'react';
import { act, cleanup, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { WindowDropLayer } from '@/components/studio/window-drop-layer';
import type { ProductSchema } from '@/lib/product-schema';
import { CANVAS_ITEM_MIME } from '@/lib/workspace/canvas-drag';
import { NO_SESSION_DROP_TOAST_ID, PAGE_DRAG_QUIET_MILLISECONDS, registerBoardDropTarget, registerChatDropTarget, registerModelDropTarget } from '@/lib/workspace/window-drop';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore } from '@/store/workspace-store';

// #954: a file dropped anywhere in the window is taken, so the browser never opens it. The jsdom window has no
// layout, so the chat edge is a stubbed rectangle at x = 400 and the pointer is a clientX on either side.
const schema = defaultCatalog.application as unknown as ProductSchema;
const toastError = vi.hoisted(() => vi.fn());
const toastInfo = vi.hoisted(() => vi.fn());
// The Schema the layer reads; a test may swap it (a Schema with no import declared).
let layerSchema: ProductSchema = schema;
// What the import Offering reads as (#1068): undefined while unknown, false when it has no available Offering.
let importAvailable: boolean | undefined;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: layerSchema }) }));
vi.mock('@/hooks/use-model-import-offering', () => ({ useModelImportAvailable: () => importAvailable }));
vi.mock('sonner', () => ({ toast: { error: toastError, info: toastInfo, message: toastInfo } }));

const CHAT_RIGHT = 400;
const png = new File(['x'], 'a.png', { type: 'image/png' });
const jpg = new File(['x'], 'b.jpg', { type: 'image/jpeg' });
const glb = new File(['x'], 'model.glb', { type: '' });

function dragEvent(type: string, init: { types?: string[]; files?: File[]; clientX?: number; clientY?: number; relatedTarget?: EventTarget | null } = {}) {
  const event = new Event(type, { bubbles: true, cancelable: true });
  Object.defineProperties(event, {
    dataTransfer: { value: { types: init.types ?? ['Files'], files: init.files ?? [], dropEffect: 'none' } },
    clientX: { value: init.clientX ?? 0 },
    clientY: { value: init.clientY ?? 100 },
    relatedTarget: { value: init.relatedTarget ?? null },
  });
  return event;
}
const fire = (target: EventTarget, event: Event) => { act(() => { target.dispatchEvent(event); }); return event; };

let chatSlot: React.RefObject<HTMLDivElement | null>;
const cleanups: Array<() => void> = [];
const chat = { locked: false, accept: vi.fn<(files: File[]) => boolean | void | Promise<boolean | void>>() };
const board = { accept: vi.fn() };
const models = { accept: vi.fn() };

function open(options: { withBoard?: boolean; chatLocked?: boolean; withChat?: boolean } = {}) {
  chat.locked = options.chatLocked ?? false;
  if (options.withChat !== false) cleanups.push(registerChatDropTarget(chat));
  if (options.withBoard !== false) cleanups.push(registerBoardDropTarget(board));
  cleanups.push(registerModelDropTarget(models));
  chatSlot = createRef<HTMLDivElement>();
  const view = render(<><div ref={chatSlot} data-testid="slot" /><WindowDropLayer chatSlot={chatSlot} /></>);
  vi.spyOn(chatSlot.current!, 'getBoundingClientRect').mockReturnValue({ left: 0, right: CHAT_RIGHT, top: 0, bottom: 800, width: CHAT_RIGHT, height: 800, x: 0, y: 0, toJSON: () => ({}) });
  return view;
}

beforeEach(() => {
  vi.stubGlobal('React', React);
  vi.useFakeTimers();
  importAvailable = undefined;
  chat.accept.mockReset(); board.accept.mockClear(); models.accept.mockClear(); toastError.mockClear(); toastInfo.mockClear();
});
/** Puts a 3D model of the open session on the stage, as the stage itself reads it. */
function modelOnStage() {
  useChatStore.setState({ activeSessionId: 'session-954' });
  useWorkspaceStore.setState({ currentObject: { taskId: 'task-1', kind: 'model', url: '/assets/model', sessionId: 'session-954' } });
}
/** The chat receiver's attach resolves after the drop; the notice waits for it. */
const settle = () => act(async () => { await Promise.resolve(); await Promise.resolve(); });
afterEach(() => {
  cleanup();
  useWorkspaceStore.setState({ currentObject: null });
  useChatStore.setState({ activeSessionId: null });
  cleanups.splice(0).forEach((cleanup) => cleanup());
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe('window-wide drop layer (#954)', () => {
  it('shows nothing until a file is dragged in, then marks both areas and emphasises the one under the pointer', () => {
    const view = open();
    expect(view.queryByTestId('window-drop-layer')).toBeNull();
    const over = fire(document, dragEvent('dragover', { clientX: 100 }));
    expect(over.defaultPrevented).toBe(true);
    expect(view.getByTestId('window-drop-layer')).toBeTruthy();
    expect(view.getByTestId('window-drop-zone-chat').getAttribute('data-state')).toBe('active');
    expect(view.getByTestId('window-drop-zone-board').getAttribute('data-state')).toBe('standby');
    // Each area says what releasing does, in the Schema's words.
    expect(view.getByTestId('window-drop-zone-chat').textContent).toContain(schema.content.messages['ui.studio.window_drop.chat_hint']);
    expect(view.getByTestId('window-drop-zone-board').textContent).toContain(schema.content.messages['ui.studio.window_drop.board_hint']);
    fire(document, dragEvent('dragover', { clientX: 900 }));
    expect(view.getByTestId('window-drop-zone-chat').getAttribute('data-state')).toBe('standby');
    expect(view.getByTestId('window-drop-zone-board').getAttribute('data-state')).toBe('active');
  });

  it('covers the whole window with the two areas meeting at the chat edge, and never blocks the pointer', () => {
    const view = open();
    fire(document, dragEvent('dragover', { clientX: 10 }));
    const layer = view.getByTestId('window-drop-layer');
    expect(layer.className).toContain('fixed');
    expect(layer.className).toContain('inset-0');
    expect(layer.className).toContain('pointer-events-none');
    const chatZone = view.getByTestId('window-drop-zone-chat') as HTMLElement;
    const boardZone = view.getByTestId('window-drop-zone-board') as HTMLElement;
    expect(chatZone.style.width).toBe(`${CHAT_RIGHT}px`);
    expect(boardZone.style.left).toBe(`${CHAT_RIGHT}px`);
  });

  it('ignores the app\'s own drags: cards, layers and text show no layer and are not taken', () => {
    const view = open();
    const card = fire(document, dragEvent('dragover', { types: [CANVAS_ITEM_MIME, 'text/uri-list'] }));
    const text = fire(document, dragEvent('dragover', { types: ['text/plain'] }));
    expect(card.defaultPrevented).toBe(false);
    expect(text.defaultPrevented).toBe(false);
    expect(view.queryByTestId('window-drop-layer')).toBeNull();
    const dropped = fire(document, dragEvent('drop', { types: [CANVAS_ITEM_MIME], files: [] }));
    expect(dropped.defaultPrevented).toBe(false);
    expect(chat.accept).not.toHaveBeenCalled();
    expect(board.accept).not.toHaveBeenCalled();
  });

  it('hides when the drag leaves the window, on Esc, after a drop, and when the browser stops sending dragover', () => {
    const view = open();
    const shown = () => view.queryByTestId('window-drop-layer') !== null;
    fire(document, dragEvent('dragover', { clientX: 100 }));
    // Moving between elements inside the page (Safari reports no related target there) keeps it.
    fire(document, dragEvent('dragleave', { clientX: 100, clientY: 100, relatedTarget: null }));
    expect(shown()).toBe(true);
    // Leaving the window: no related target and the pointer at the edge.
    fire(document, dragEvent('dragleave', { clientX: 0, clientY: 0, relatedTarget: null }));
    expect(shown()).toBe(false);
    fire(document, dragEvent('dragover', { clientX: 100 }));
    fire(document, new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    expect(shown()).toBe(false);
    fire(document, dragEvent('dragover', { clientX: 100 }));
    fire(document, dragEvent('drop', { clientX: 100, files: [png] }));
    expect(shown()).toBe(false);
    // A cancelled drag outside the page sends nothing more: the layer must not stay.
    fire(document, dragEvent('dragover', { clientX: 100 }));
    act(() => { vi.advanceTimersByTime(5000); });
    expect(shown()).toBe(false);
  });

  it('a drop on the chat side attaches the pictures and takes the event so the browser opens nothing', () => {
    open();
    const event = fire(document, dragEvent('drop', { clientX: 100, files: [png, jpg] }));
    expect(event.defaultPrevented).toBe(true);
    expect(chat.accept).toHaveBeenCalledWith([png, jpg]);
    expect(board.accept).not.toHaveBeenCalled();
    expect(toastError).not.toHaveBeenCalled();
  });

  it('a drop on the canvas side places the pictures at the pointer', () => {
    open();
    fire(document, dragEvent('drop', { clientX: 900, clientY: 300, files: [png] }));
    expect(board.accept).toHaveBeenCalledWith([png], { x: 900, y: 300 });
    expect(chat.accept).not.toHaveBeenCalled();
  });

  it('a mixed drop sends the pictures and the 3D models where they belong and reports the rest, losing nothing silently', () => {
    open();
    const pdf = new File(['x'], 'paper.pdf', { type: 'application/pdf' });
    const event = fire(document, dragEvent('drop', { clientX: 900, files: [png, glb, jpg, pdf] }));
    expect(event.defaultPrevented).toBe(true);
    expect(board.accept).toHaveBeenCalledWith([png, jpg], expect.anything());
    // #955: the 3D file is imported (and opened on the stage), never attached or placed, and never called a bad picture.
    expect(models.accept).toHaveBeenCalledWith([glb]);
    expect(chat.accept).not.toHaveBeenCalled();
    expect(toastError).toHaveBeenCalledTimes(1);
    expect(toastError.mock.calls[0][0]).toContain('paper.pdf');
    expect(toastError.mock.calls[0][0]).not.toContain('model.glb');
  });

  it('#955: a 3D file is imported wherever it lands (chat side, canvas side) and the event is taken', () => {
    open();
    const onChat = fire(document, dragEvent('drop', { clientX: 100, files: [glb] }));
    const onBoard = fire(document, dragEvent('drop', { clientX: 900, files: [glb] }));
    expect(onChat.defaultPrevented).toBe(true);
    expect(onBoard.defaultPrevented).toBe(true);
    expect(models.accept).toHaveBeenCalledTimes(2);
    expect(toastError).not.toHaveBeenCalled();
    expect(chat.accept).not.toHaveBeenCalled();
    expect(board.accept).not.toHaveBeenCalled();
  });

  it('#955: with no canvas on the stage (3D mode) a 3D file is still imported and nothing is said about a missing canvas', () => {
    modelOnStage();
    open({ withBoard: false });
    fire(document, dragEvent('drop', { clientX: 900, files: [glb] }));
    expect(models.accept).toHaveBeenCalledWith([glb]);
    expect(toastError).not.toHaveBeenCalled();
    expect(toastInfo).not.toHaveBeenCalled();
  });

  it('#955: files of a format the Schema does not list (.3mf, .usdz) are reported with what can be dropped, never imported', () => {
    open();
    const threeMF = new File(['x'], 'part.3mf', { type: '' });
    const usdz = new File(['x'], 'toy.usdz', { type: '' });
    const event = fire(document, dragEvent('drop', { clientX: 900, files: [threeMF, usdz] }));
    expect(event.defaultPrevented).toBe(true);
    expect(models.accept).not.toHaveBeenCalled();
    expect(toastError).toHaveBeenCalledTimes(1);
    const said = toastError.mock.calls[0][0] as string;
    expect(said).toContain('part.3mf');
    expect(said).toContain('GLB');
    expect(said).toContain('104.85 MB');
  });

  it('files that are not pictures or models anywhere are reported and taken, never left to the browser', () => {
    open();
    const pdf = new File(['x'], 'paper.pdf', { type: 'application/pdf' });
    const onChat = fire(document, dragEvent('drop', { clientX: 100, files: [pdf] }));
    const onBoard = fire(document, dragEvent('drop', { clientX: 900, files: [pdf] }));
    expect(onChat.defaultPrevented).toBe(true);
    expect(onBoard.defaultPrevented).toBe(true);
    expect(toastError).toHaveBeenCalledTimes(2);
    expect(chat.accept).not.toHaveBeenCalled();
    expect(board.accept).not.toHaveBeenCalled();
    expect(models.accept).not.toHaveBeenCalled();
  });

  it('#955: both areas say a 3D model opens on the stage, for every file drag (the drag shows no file names), also while locked or on a model stage', () => {
    const hint = schema.content.messages['ui.studio.window_drop.model_hint'];
    const view = open();
    fire(document, dragEvent('dragover', { clientX: 100 }));
    expect(view.getByTestId('window-drop-model-hint-chat').textContent).toBe(hint);
    expect(view.getByTestId('window-drop-model-hint-board').textContent).toBe(hint);
    view.unmount();
    cleanup();
    cleanups.splice(0).forEach((forget) => forget());
    modelOnStage();
    const locked = open({ withBoard: false, chatLocked: true });
    fire(document, dragEvent('dragover', { clientX: 900 }));
    expect(locked.getByTestId('window-drop-model-hint-board').textContent).toBe(hint);
    expect(locked.getByTestId('window-drop-model-hint-chat').textContent).toBe(hint);
  });

  it('#955: a Schema that declares no import does not promise one', () => {
    layerSchema = { ...schema, runtime: { ...schema.runtime, input_assets: { ...schema.runtime.input_assets, model_import: undefined } } } as ProductSchema;
    try {
      const view = open();
      fire(document, dragEvent('dragover', { clientX: 100 }));
      expect(view.getByTestId('window-drop-zone-chat')).toBeTruthy();
      expect(view.queryByTestId('window-drop-model-hint-chat')).toBeNull();
      expect(view.queryByTestId('window-drop-model-hint-board')).toBeNull();
    } finally {
      layerSchema = schema;
    }
  });

  it('#1068: an import Offering known to be unavailable is not promised; unknown or available still is', () => {
    const hint = schema.content.messages['ui.studio.window_drop.model_hint'];
    for (const [known, promised] of [[false, false], [true, true], [undefined, true]] as const) {
      importAvailable = known;
      const view = open();
      fire(document, dragEvent('dragover', { clientX: 100 }));
      expect(view.getByTestId('window-drop-zone-chat')).toBeTruthy();
      expect(view.queryByTestId('window-drop-model-hint-chat')?.textContent ?? null, String(known)).toBe(promised ? hint : null);
      expect(view.queryByTestId('window-drop-model-hint-board')?.textContent ?? null, String(known)).toBe(promised ? hint : null);
      view.unmount();
      cleanup();
      cleanups.splice(0).forEach((forget) => forget());
    }
  });

  it('#955: no session to import into: the areas do not promise a model import', () => {
    const view = open({ withBoard: false, withChat: false });
    fire(document, dragEvent('dragover', { clientX: 900 }));
    expect(view.queryByTestId('window-drop-model-hint-chat')).toBeNull();
    expect(view.queryByTestId('window-drop-model-hint-board')).toBeNull();
  });

  it('leaves a drop a local receiver already took: no second dispatch, no report', () => {
    const view = open();
    const local = document.createElement('div');
    document.body.appendChild(local);
    local.addEventListener('drop', (event) => event.preventDefault());
    fire(local, dragEvent('drop', { clientX: 900, files: [png, glb] }));
    expect(board.accept).not.toHaveBeenCalled();
    expect(chat.accept).not.toHaveBeenCalled();
    expect(toastError).not.toHaveBeenCalled();
    expect(view.queryByTestId('window-drop-layer')).toBeNull();
    local.remove();
  });

  it('with no canvas (a 3D model on the stage) says so on the hint and attaches to the chat with a notice', async () => {
    modelOnStage();
    chat.accept.mockResolvedValue(true);
    const view = open({ withBoard: false });
    fire(document, dragEvent('dragover', { clientX: 900 }));
    expect(view.getByTestId('window-drop-zone-board').textContent).toContain(schema.content.messages['ui.studio.window_drop.board_unavailable_hint']);
    fire(document, dragEvent('drop', { clientX: 900, files: [png] }));
    expect(chat.accept).toHaveBeenCalledWith([png]);
    await settle();
    expect(toastInfo).toHaveBeenCalledWith(schema.content.messages['ui.studio.window_drop.board_fallback']);
  });

  it('a canvas still loading is not called a 3D model: neutral hint, pictures still attach, no model notice', async () => {
    useChatStore.setState({ activeSessionId: 'session-954' });
    chat.accept.mockResolvedValue(true);
    const view = open({ withBoard: false });
    fire(document, dragEvent('dragover', { clientX: 900 }));
    const hint = view.getByTestId('window-drop-zone-board').textContent;
    expect(hint).toContain(schema.content.messages['ui.studio.window_drop.chat_hint']);
    expect(hint).not.toContain(schema.content.messages['ui.studio.window_drop.board_unavailable_hint']);
    fire(document, dragEvent('drop', { clientX: 900, files: [png] }));
    expect(chat.accept).toHaveBeenCalledWith([png]);
    await settle();
    expect(toastInfo).not.toHaveBeenCalled();
  });

  it('says "added" only when the chat really attached a picture (the limit reached attaches none)', async () => {
    modelOnStage();
    chat.accept.mockResolvedValue(false);
    open({ withBoard: false });
    fire(document, dragEvent('drop', { clientX: 900, files: [png] }));
    expect(chat.accept).toHaveBeenCalledWith([png]);
    await settle();
    expect(toastInfo).not.toHaveBeenCalled();
  });

  it('with no session (no chat receiver, no canvas) the hints say so and a drop reports only that', () => {
    const view = open({ withBoard: false, withChat: false });
    fire(document, dragEvent('dragover', { clientX: 900 }));
    const noSession = schema.content.messages['ui.studio.window_drop.no_session'];
    expect(view.getByTestId('window-drop-zone-chat').textContent).toContain(noSession);
    expect(view.getByTestId('window-drop-zone-board').textContent).toContain(noSession);
    fire(document, dragEvent('drop', { clientX: 900, files: [png] }));
    expect(toastError).toHaveBeenCalledWith(noSession, { id: NO_SESSION_DROP_TOAST_ID });
    expect(toastInfo).not.toHaveBeenCalled();
  });

  it('ignores a drag that started in the page even when the browser lists Files for it', () => {
    const view = open();
    fire(document, new Event('dragstart', { bubbles: true }));
    const over = fire(document, dragEvent('dragover', { clientX: 900 }));
    expect(over.defaultPrevented).toBe(false);
    expect(view.queryByTestId('window-drop-layer')).toBeNull();
    fire(document, dragEvent('drop', { clientX: 900, files: [png] }));
    expect(board.accept).not.toHaveBeenCalled();
    fire(document, new Event('dragend', { bubbles: true }));
    expect(fire(document, dragEvent('dragover', { clientX: 900 })).defaultPrevented).toBe(true);
  });

  it('keeps ignoring an in-page drag whose source left the document under it, and takes outside drags again once it is quiet (#1054)', () => {
    open();
    const source = document.createElement('img');
    document.body.appendChild(source);
    source.dispatchEvent(new Event('dragstart', { bubbles: true }));
    expect(fire(document, dragEvent('dragover', { clientX: 900 })).defaultPrevented).toBe(false);
    source.remove();
    // The drag goes on after the source was replaced: still the page's, never dropped on the canvas.
    expect(fire(document, dragEvent('dragover', { clientX: 900 })).defaultPrevented).toBe(false);
    fire(document, dragEvent('drop', { clientX: 900, files: [png] }));
    expect(board.accept).not.toHaveBeenCalled();
    // No dragend was ever seen; a later outside drag is taken again after the quiet window.
    vi.advanceTimersByTime(PAGE_DRAG_QUIET_MILLISECONDS + 1);
    expect(fire(document, dragEvent('dragover', { clientX: 900 })).defaultPrevented).toBe(true);
  });

  it('a drop while the composer is locked gets feedback instead of vanishing', () => {
    open({ chatLocked: true });
    const event = fire(document, dragEvent('drop', { clientX: 100, files: [png] }));
    expect(event.defaultPrevented).toBe(true);
    expect(chat.accept).not.toHaveBeenCalled();
    expect(toastError).toHaveBeenCalledWith(schema.content.messages['ui.studio.window_drop.locked']);
  });
});
