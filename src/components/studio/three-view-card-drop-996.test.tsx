// @vitest-environment jsdom

import React, { createRef } from 'react';
import { cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { ThreeViewCardView } from '@/components/studio/three-view-card';
import { WindowDropLayer } from '@/components/studio/window-drop-layer';
import type { ProductSchema } from '@/lib/product-schema';
import { parseThreeViews, type ThreeViewGroup } from '@/lib/workspace/three-view';
import { registerBoardDropTarget, registerChatDropTarget, unsupportedDropText } from '@/lib/workspace/window-drop';

// #996: a drop on a three-view slot goes through the same split as the rest of the window (#954): the first picture
// replaces the view, every other file is said (a Schema text) instead of dropped silently, and the window-wide layer
// does not answer the same drop a second time.
const schema = defaultCatalog.application as unknown as ProductSchema;
const messages = (defaultCatalog.application as { content: { messages: Record<string, string> } }).content.messages;
const toastError = vi.hoisted(() => vi.fn());
const toastInfo = vi.hoisted(() => vi.fn());
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => messages[key] ?? '' }) }));
vi.mock('sonner', () => ({ toast: { error: toastError, info: toastInfo, message: toastInfo } }));

const png = (name: string) => new File(['x'], name, { type: 'image/png' });
const jpg = (name: string) => new File(['x'], name, { type: 'image/jpeg' });
const pdf = (name: string) => new File(['x'], name, { type: 'application/pdf' });
const glb = new File(['x'], 'model.glb', { type: '' });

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

function open({ withLayer = false, busy = null }: { withLayer?: boolean; busy?: string | null } = {}) {
  const slot = createRef<HTMLDivElement>();
  render(
    <>
      <div ref={slot} />
      {withLayer ? <WindowDropLayer chatSlot={slot} /> : null}
      <ThreeViewCardView schema={schema} group={group} busy={busy} queued={new Set()} thumbnail={() => ''} onAdvance={() => {}} onView={() => {}}
        onToThreeD={() => true} onReplace={onReplace} />
    </>,
  );
  return document.querySelector('[data-slot="front"] [data-testid="three-view-thumb"]') as HTMLElement;
}
const dropOn = (target: Element, files: File[]) => fireEvent.drop(target, { dataTransfer: { files, types: ['Files'] } });

beforeEach(() => {
  vi.stubGlobal('React', React);
  onReplace.mockClear(); toastError.mockClear(); toastInfo.mockClear(); chat.accept.mockReset(); board.accept.mockClear();
});
afterEach(() => { cleanup(); cleanups.splice(0).forEach((undo) => undo()); });

describe('#996: dropping files on a three-view slot', () => {
  it('one picture replaces the view and says nothing', () => {
    const thumb = open();
    const file = png('front.png');
    dropOn(thumb, [file]);
    expect(onReplace).toHaveBeenCalledTimes(1);
    expect(onReplace.mock.calls[0][0]).toMatchObject({ key: 'front' });
    expect(onReplace.mock.calls[0][1]).toBe(file);
    expect(toastError).not.toHaveBeenCalled();
    expect(toastInfo).not.toHaveBeenCalled();
  });

  it('several pictures: only the first replaces the view and the rest are said, with a count and the file used', () => {
    const thumb = open();
    const first = png('one.png');
    dropOn(thumb, [first, jpg('two.jpg'), png('three.png')]);
    expect(onReplace).toHaveBeenCalledTimes(1);
    expect(onReplace.mock.calls[0][1]).toBe(first);
    expect(toastError).not.toHaveBeenCalled();
    expect(toastInfo).toHaveBeenCalledTimes(1);
    const said = toastInfo.mock.calls[0][0] as string;
    expect(said).toContain('2');
    expect(said).toContain('one.png');
    expect(said).not.toContain('{');
  });

  it('exactly one extra picture is counted as one, with no placeholder left', () => {
    const thumb = open();
    dropOn(thumb, [png('one.png'), png('two.png')]);
    expect(onReplace).toHaveBeenCalledTimes(1);
    expect(toastInfo).toHaveBeenCalledTimes(1);
    const said = toastInfo.mock.calls[0][0] as string;
    expect(said).toMatch(/1/);
    expect(said).toContain('one.png');
    expect(said).not.toContain('{');
  });

  it('files that are not pictures are said and replace nothing', () => {
    const thumb = open();
    dropOn(thumb, [pdf('notes.pdf')]);
    expect(onReplace).not.toHaveBeenCalled();
    expect(toastError).toHaveBeenCalledTimes(1);
    // The text #954 already gives a non-picture dropped anywhere else in the window.
    expect(toastError.mock.calls[0][0]).toBe(unsupportedDropText(schema, [pdf('notes.pdf')]));
    expect(toastError.mock.calls[0][0]).toContain('notes.pdf');
    expect(toastInfo).not.toHaveBeenCalled();
  });

  it('a mix: the first picture replaces the view, the non-pictures and the extra pictures are each said once', () => {
    const thumb = open();
    const first = jpg('b.jpg');
    dropOn(thumb, [glb, first, pdf('c.pdf'), png('d.png')]);
    expect(onReplace).toHaveBeenCalledTimes(1);
    expect(onReplace.mock.calls[0][1]).toBe(first);
    expect(toastError).toHaveBeenCalledTimes(1);
    expect(toastError.mock.calls[0][0]).toContain('2');
    expect(toastInfo).toHaveBeenCalledTimes(1);
    expect(toastInfo.mock.calls[0][0]).toContain('b.jpg');
  });

  it('a picture of a type the view cannot take still gets the existing type text, not silence', () => {
    const thumb = open();
    dropOn(thumb, [new File(['x'], 'a.gif', { type: 'image/gif' })]);
    expect(onReplace).not.toHaveBeenCalled();
    expect(toastError).toHaveBeenCalledWith(messages['ui.studio.three_view.replace_type']);
  });

  it('a refused first picture is not said to be used: only the type text, no "first one was used"', () => {
    const thumb = open();
    dropOn(thumb, [new File(['x'], 'a.gif', { type: 'image/gif' }), png('b.png')]);
    expect(onReplace).not.toHaveBeenCalled();
    expect(toastError).toHaveBeenCalledWith(messages['ui.studio.three_view.replace_type']);
    expect(toastInfo).not.toHaveBeenCalled();
  });

  it('declares the extra-picture text in both languages, keeping its placeholders', () => {
    const en = (defaultCatalog.application as unknown as { localization: { bundles: { en: { messages: Record<string, string> } } } }).localization.bundles.en.messages;
    for (const key of ['ui.studio.three_view.drop_extra', 'ui.studio.three_view.drop_extra_one']) {
      for (const bundle of [messages, en]) {
        expect(bundle[key], key).toBeTruthy();
        expect(bundle[key]).toContain('{count}');
        expect(bundle[key]).toContain('{filename}');
      }
    }
  });

  it('the drop is taken by the slot: the window layer does not dispatch or say it a second time', () => {
    cleanups.push(registerChatDropTarget(chat), registerBoardDropTarget(board));
    const thumb = open({ withLayer: true });
    const notCancelled = dropOn(thumb, [png('one.png'), pdf('notes.pdf'), png('two.png')]);
    // fireEvent returns false when the drop was cancelled, which is how the layer knows a local receiver took it.
    expect(notCancelled).toBe(false);
    expect(onReplace).toHaveBeenCalledTimes(1);
    expect(chat.accept).not.toHaveBeenCalled();
    expect(board.accept).not.toHaveBeenCalled();
    // One text for the non-picture and one for the extra picture: the layer added none of its own.
    expect(toastError).toHaveBeenCalledTimes(1);
    expect(toastInfo).toHaveBeenCalledTimes(1);
  });

  it('a view that cannot be replaced right now leaves the drop to the window layer (no double handling)', () => {
    cleanups.push(registerChatDropTarget(chat), registerBoardDropTarget(board));
    const thumb = open({ withLayer: true, busy: 'run1:left' });
    dropOn(thumb, [png('one.png')]);
    expect(onReplace).not.toHaveBeenCalled();
    expect(board.accept).toHaveBeenCalledTimes(1);
  });
});
