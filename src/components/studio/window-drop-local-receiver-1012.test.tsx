// @vitest-environment jsdom

import React, { createRef } from 'react';
import { act, cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { ImageUpload } from '@/components/form/image-upload';
import { ThreeViewCardView } from '@/components/studio/three-view-card';
import { WindowDropLayer } from '@/components/studio/window-drop-layer';
import type { ProductSchema } from '@/lib/product-schema';
import { parseThreeViews, type ThreeViewGroup } from '@/lib/workspace/three-view';
import { isOutsideFileDrag, notePageDragEnd, registerBoardDropTarget, registerChatDropTarget } from '@/lib/workspace/window-drop';

// #1012: while a file is dragged over a local receiver (a replaceable three-view slot, a picture field) the
// window-wide layer says what releasing there does instead of the "attach / place on the canvas" areas, and the
// receiver answers outside file drags only: an in-app card or text drag is neither highlighted nor taken.
const schema = defaultCatalog.application as unknown as ProductSchema;
const messages = (defaultCatalog.application as { content: { messages: Record<string, string> } }).content.messages;
const english = (defaultCatalog.application as unknown as { localization: { bundles: { en: { messages: Record<string, string> } } } }).localization.bundles.en.messages;
const toastError = vi.hoisted(() => vi.fn());
const toastInfo = vi.hoisted(() => vi.fn());
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => messages[key] ?? '' }) }));
vi.mock('sonner', () => ({ toast: { error: toastError, info: toastInfo, message: toastInfo } }));

const png = (name: string) => new File(['x'], name, { type: 'image/png' });

const group: ThreeViewGroup = parseThreeViews({ items: [{
  run_id: 'run1', label: '三视图', source_asset_id: 'a0', created_at: '2026-12-09T10:00:00Z', complete: false, requested_views: 3,
  slots: [
    { key: 'front', label: '正面', requested: true, attempt: 1, startable: false, retryable: false, status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
    { key: 'left', label: '左侧', requested: true, attempt: 0, startable: true, retryable: false, status: 'not_started' },
    { key: 'back', label: '背面', requested: true, attempt: 0, startable: true, retryable: false, status: 'not_started' },
  ],
  model_source: { slot: 'front', available: true, task_id: 't1', asset_id: 'x1', note: 'n' },
}] })[0];

const onReplace = vi.fn();
const chat = { locked: false, accept: vi.fn() };
const board = { accept: vi.fn() };
const cleanups: Array<() => void> = [];

function open({ busy = null }: { busy?: string | null } = {}) {
  const slot = createRef<HTMLDivElement>();
  const view = render(
    <>
      <div ref={slot} />
      <p data-testid="elsewhere">elsewhere</p>
      <img data-testid="in-page-picture" alt="" src="/x.png" />
      <WindowDropLayer chatSlot={slot} />
      <ThreeViewCardView schema={schema} group={group} busy={busy} queued={new Set()} thumbnail={() => ''} onAdvance={() => {}} onView={() => {}}
        onToThreeD={() => true} onReplace={onReplace} />
    </>,
  );
  const thumb = document.querySelector('[data-slot="front"] [data-testid="three-view-thumb"]') as HTMLElement;
  return { view, thumb };
}
const files = (...list: File[]) => ({ dataTransfer: { files: list, types: ['Files'] } });
const over = (target: Element, init: object = files()) => act(() => fireEvent.dragOver(target, init));

beforeEach(() => {
  vi.stubGlobal('React', React);
  onReplace.mockClear(); toastError.mockClear(); toastInfo.mockClear(); chat.accept.mockReset(); board.accept.mockClear();
  cleanups.push(registerChatDropTarget(chat), registerBoardDropTarget(board));
});
afterEach(() => { cleanup(); cleanups.splice(0).forEach((undo) => undo()); notePageDragEnd(); });

describe('#1012: the window-wide layer names the local receiver under the pointer', () => {
  it('over a replaceable slot the layer says "replace this view" and no longer offers attach or canvas', () => {
    const { thumb } = open();
    vi.spyOn(thumb, 'getBoundingClientRect').mockReturnValue({ left: 30, top: 40, right: 110, bottom: 120, width: 80, height: 80, x: 30, y: 40, toJSON: () => ({}) });
    over(thumb);
    const intent = document.querySelector('[data-testid="window-drop-intent"]') as HTMLElement;
    expect(intent).not.toBeNull();
    expect(intent.textContent).toContain(messages['ui.studio.three_view.drop_replace_intent']);
    expect(intent.textContent).toBe(messages['ui.studio.three_view.drop_replace_intent']);
    // Outlines the receiver itself, where it is.
    const outline = document.querySelector('[data-testid="window-drop-intent-outline"]') as HTMLElement;
    expect(outline.style.left).toBe('30px');
    expect(outline.style.top).toBe('40px');
    expect(outline.style.width).toBe('80px');
    expect(outline.style.height).toBe('80px');
    expect(document.querySelector('[data-testid="window-drop-zone-chat"]')).toBeNull();
    expect(document.querySelector('[data-testid="window-drop-zone-board"]')).toBeNull();
    expect(document.body.textContent).not.toContain(messages['ui.studio.window_drop.chat_hint']);
    expect(document.body.textContent).not.toContain(messages['ui.studio.window_drop.board_hint']);
  });

  it('releasing on the slot replaces the view and nothing is attached or placed', () => {
    const { thumb } = open();
    over(thumb);
    const file = png('front.png');
    const notCancelled = fireEvent.drop(thumb, files(file));
    expect(notCancelled).toBe(false);
    expect(onReplace).toHaveBeenCalledTimes(1);
    expect(onReplace.mock.calls[0][1]).toBe(file);
    expect(chat.accept).not.toHaveBeenCalled();
    expect(board.accept).not.toHaveBeenCalled();
    expect(document.querySelector('[data-testid="window-drop-layer"]')).toBeNull();
  });

  it('moving off the slot brings the two areas back, and over a slot again the intent', () => {
    const { thumb } = open();
    over(thumb);
    expect(document.querySelector('[data-testid="window-drop-intent"]')).not.toBeNull();
    over(document.querySelector('[data-testid="elsewhere"]')!);
    expect(document.querySelector('[data-testid="window-drop-intent"]')).toBeNull();
    expect(document.querySelector('[data-testid="window-drop-zone-chat"]')).not.toBeNull();
    expect(document.querySelector('[data-testid="window-drop-zone-board"]')).not.toBeNull();
    over(thumb);
    expect(document.querySelector('[data-testid="window-drop-intent"]')).not.toBeNull();
    expect(document.querySelector('[data-testid="window-drop-zone-chat"]')).toBeNull();
  });

  it('anywhere else the layer is unchanged: two areas, the files still go where the hints said', () => {
    open();
    over(document.querySelector('[data-testid="elsewhere"]')!);
    expect(document.querySelector('[data-testid="window-drop-intent"]')).toBeNull();
    expect(document.querySelector('[data-testid="window-drop-zone-board"]')!.textContent).toContain(messages['ui.studio.window_drop.board_hint']);
    expect(document.querySelector('[data-testid="window-drop-zone-chat"]')!.textContent).toContain(messages['ui.studio.window_drop.chat_hint']);
    const file = png('a.png');
    fireEvent.drop(document.querySelector('[data-testid="elsewhere"]')!, { ...files(file), clientX: 900 });
    expect(board.accept).toHaveBeenCalledTimes(1);
    expect(onReplace).not.toHaveBeenCalled();
  });

  it('a slot that cannot be replaced right now declares nothing: the layer keeps its two areas there', () => {
    const { thumb } = open({ busy: 'run1:left' });
    expect(thumb.hasAttribute('data-drop-intent')).toBe(false);
    over(thumb);
    expect(document.querySelector('[data-testid="window-drop-intent"]')).toBeNull();
    expect(document.querySelector('[data-testid="window-drop-zone-board"]')).not.toBeNull();
  });
});

describe('#1012: a slot answers outside file drags only', () => {
  it('an in-app drag with no files (a card, text) is neither taken nor highlighted, and shows no layer', () => {
    const { thumb } = open();
    const notCancelled = fireEvent.dragOver(thumb, { dataTransfer: { files: [], types: ['text/plain'] } });
    expect(notCancelled).toBe(true);
    expect(thumb.className).not.toContain('ring-primary');
    expect(document.querySelector('[data-testid="window-drop-layer"]')).toBeNull();
  });

  it('an in-app card drag (the canvas item type) is left alone too, even though it may list Files', () => {
    const { thumb } = open();
    const notCancelled = fireEvent.dragOver(thumb, { dataTransfer: { files: [], types: ['Files', 'application/x-artai-canvas-item'] } });
    expect(notCancelled).toBe(true);
    expect(thumb.className).not.toContain('ring-primary');
  });

  it('a drag that started on a picture of the page (Chromium lists Files for it) is not an outside file', () => {
    const { thumb } = open();
    fireEvent.dragStart(document.querySelector('[data-testid="in-page-picture"]')!);
    const notCancelled = fireEvent.dragOver(thumb, files());
    expect(notCancelled).toBe(true);
    expect(thumb.className).not.toContain('ring-primary');
    expect(document.querySelector('[data-testid="window-drop-layer"]')).toBeNull();
    fireEvent.dragEnd(document.querySelector('[data-testid="in-page-picture"]')!);
    // After it ended an outside file is answered again.
    expect(fireEvent.dragOver(thumb, files())).toBe(false);
  });

  it('an outside file drag is taken and the slot outlines itself', () => {
    const { thumb } = open();
    expect(fireEvent.dragOver(thumb, files())).toBe(false);
    expect(thumb.className).toContain('ring-primary');
  });

  it('dropping an in-app item on the slot replaces nothing', () => {
    const { thumb } = open();
    fireEvent.drop(thumb, { dataTransfer: { files: [], types: ['text/plain'] } });
    expect(onReplace).not.toHaveBeenCalled();
    expect(toastError).not.toHaveBeenCalled();
  });
});

describe('#1012: other local receivers', () => {
  it('an enabled picture field names its own intent and answers outside file drags only', () => {
    const view = render(<><div /><WindowDropLayer chatSlot={createRef<HTMLElement>()} /><ImageUpload onUpload={() => {}} /></>);
    const trigger = view.container.querySelector('button[type="button"]') as HTMLElement;
    expect(trigger.getAttribute('data-drop-intent')).toBe('ui.studio.window_drop.field_intent');
    expect(fireEvent.dragOver(trigger, { dataTransfer: { files: [], types: ['text/plain'] } })).toBe(true);
    expect(trigger.className).not.toContain('bg-primary/10');
    act(() => { fireEvent.dragOver(trigger, files()); });
    expect(document.querySelector('[data-testid="window-drop-intent"]')!.textContent).toBe(messages['ui.studio.window_drop.field_intent']);
    expect(document.querySelector('[data-testid="window-drop-zone-chat"]')).toBeNull();
  });

  it('a picture field leaves an in-app drop an ancestor let through to that ancestor', () => {
    const onUpload = vi.fn();
    const view = render(<ImageUpload onUpload={onUpload} />);
    const trigger = view.container.querySelector('button[type="button"]') as HTMLElement;
    const notCancelled = fireEvent.drop(trigger, { dataTransfer: { files: [], types: ['Files', 'application/x-artai-canvas-item'] } });
    expect(notCancelled).toBe(true);
    expect(onUpload).not.toHaveBeenCalled();
  });

  it('a disabled picture field, which still takes the drop and refuses it, says so instead of the two areas', () => {
    render(<><div /><WindowDropLayer chatSlot={createRef<HTMLElement>()} /><ImageUpload onUpload={() => {}} disabled /></>);
    const trigger = document.querySelector('button[type="button"]') as HTMLElement;
    expect(trigger.getAttribute('data-drop-intent')).toBe('ui.studio.window_drop.field_disabled_intent');
    act(() => { fireEvent.dragOver(trigger, files()); });
    expect(document.querySelector('[data-testid="window-drop-intent"]')!.textContent).toBe(messages['ui.studio.window_drop.field_disabled_intent']);
    expect(document.querySelector('[data-testid="window-drop-zone-chat"]')).toBeNull();
  });
});

describe('#1012: the shared in-page drag source', () => {
  it('is recorded by the module, not by the layer: it still holds when no layer is mounted (#1027), until the dragend', () => {
    const source = document.createElement('img');
    document.body.appendChild(source);
    const view = render(<><div /><WindowDropLayer chatSlot={createRef<HTMLElement>()} /></>);
    fireEvent.dragStart(source);
    expect(isOutsideFileDrag(['Files'])).toBe(false);
    view.unmount();
    expect(isOutsideFileDrag(['Files'])).toBe(false);
    fireEvent.dragEnd(source);
    expect(isOutsideFileDrag(['Files'])).toBe(true);
    source.remove();
  });
});

describe('#1012: texts', () => {
  it('both intents are declared in both languages', () => {
    for (const key of ['ui.studio.three_view.drop_replace_intent', 'ui.studio.window_drop.field_intent', 'ui.studio.window_drop.field_disabled_intent']) {
      expect(messages[key], key).toBeTruthy();
      expect(english[key], key).toBeTruthy();
    }
  });
});
