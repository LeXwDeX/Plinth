// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ProductSchema } from '@/lib/product-schema';
import { CANVAS_ITEM_MIME } from '@/lib/workspace/canvas-drag';
import { notePageDragEnd, registerModelDropTarget } from '@/lib/workspace/window-drop';
import { takeBoardFileDrop, takeBoardFileDragOver } from './board-file-drop';

// #1027: the canvas board answers files dragged in from outside only. A picture of the page (Chromium lists `Files`
// for a dragged <img>) is neither taken nor placed: dragging it onto the canvas does nothing, because the canvas
// only changes through an explicit put-in (double click or its button, #681).
const schema = defaultCatalog.application as unknown as ProductSchema;
const toastError = vi.hoisted(() => vi.fn());
vi.mock('sonner', () => ({ toast: { error: toastError, info: vi.fn(), message: vi.fn() } }));

const png = new File(['x'], 'a.png', { type: 'image/png' });
const glb = new File(['x'], 'model.glb', { type: '' });
const pdf = new File(['x'], 'paper.pdf', { type: 'application/pdf' });
const place = vi.fn();
const importModels = vi.fn();
let forgetImport = () => undefined as void;

function dragEvent(type: 'dragover' | 'drop', types: string[], files: File[] = [], point = { clientX: 40, clientY: 50 }) {
  const event = new Event(type, { bubbles: true, cancelable: true }) as DragEvent;
  Object.defineProperty(event, 'dataTransfer', { value: { types, files, getData: () => '' } });
  Object.defineProperties(event, { clientX: { value: point.clientX }, clientY: { value: point.clientY } });
  return event;
}
const over = (types: string[], files: File[] = []) => { const event = dragEvent('dragover', types, files); return { taken: takeBoardFileDragOver(event), prevented: event.defaultPrevented }; };
const drop = (types: string[], files: File[] = []) => { const event = dragEvent('drop', types, files); return { taken: takeBoardFileDrop(event, { schema, place }), prevented: event.defaultPrevented }; };
const start = (source: Element) => source.dispatchEvent(new Event('dragstart', { bubbles: true }));
const end = (source: Element) => source.dispatchEvent(new Event('dragend', { bubbles: true }));

beforeEach(() => {
  place.mockClear(); toastError.mockClear(); importModels.mockClear();
  forgetImport = registerModelDropTarget({ accept: importModels });
  document.body.innerHTML = '<img id="in-page" alt="">';
});
afterEach(() => { forgetImport(); document.body.innerHTML = ''; notePageDragEnd(); });

describe('canvas board file drop (#1027)', () => {
  it('a file dragged in from outside is taken at dragover and its pictures are placed at the pointer on drop', () => {
    expect(over(['Files'], [png])).toEqual({ taken: true, prevented: true });
    expect(drop(['Files'], [png])).toEqual({ taken: true, prevented: true });
    expect(place).toHaveBeenCalledWith([png], { x: 40, y: 50 });
  });

  it('a 3D file is imported (not placed) and a non-picture is reported, the drop taken either way (#955)', () => {
    expect(drop(['Files'], [png, glb, pdf]).prevented).toBe(true);
    expect(place).toHaveBeenCalledWith([png], { x: 40, y: 50 });
    expect(importModels).toHaveBeenCalledWith([glb]);
    expect(toastError).toHaveBeenCalledTimes(1);
    expect(toastError.mock.calls[0][0]).toContain('paper.pdf');
  });

  it('a picture of the page dragged over the canvas is not taken: no preventDefault, nothing placed, nothing said', () => {
    start(document.getElementById('in-page')!);
    expect(over(['Files', 'text/uri-list', 'text/html'], [png])).toEqual({ taken: false, prevented: false });
    expect(drop(['Files', 'text/uri-list', 'text/html'], [png])).toEqual({ taken: false, prevented: false });
    expect(place).not.toHaveBeenCalled();
    expect(importModels).not.toHaveBeenCalled();
    expect(toastError).not.toHaveBeenCalled();
  });

  it('after the page drag ended (or was cancelled) the next file from outside is taken again', () => {
    const source = document.getElementById('in-page')!;
    start(source);
    expect(over(['Files'], [png]).taken).toBe(false);
    end(source);
    expect(over(['Files'], [png]).taken).toBe(true);
    expect(drop(['Files'], [png]).taken).toBe(true);
    expect(place).toHaveBeenCalledTimes(1);
  });

  it('page drags and outside drags alternate without leaking state', () => {
    const source = document.getElementById('in-page')!;
    for (let round = 0; round < 3; round += 1) {
      start(source);
      expect(drop(['Files'], [png]).taken).toBe(false);
      end(source);
      expect(drop(['Files'], [png]).taken).toBe(true);
    }
    expect(place).toHaveBeenCalledTimes(3);
  });

  it('a source that left the page (a list re-rendered under the drag, no dragend) does not block the next outside file', () => {
    start(document.getElementById('in-page')!);
    document.body.innerHTML = '';
    // That drag is over (released unseen); the pointer moves again before the next outside file comes in (#1054).
    document.body.dispatchEvent(new Event('mousemove', { bubbles: true }));
    expect(drop(['Files'], [png]).taken).toBe(true);
  });

  it('text drags and result cards are not the board file drop\'s (cards have their own path)', () => {
    expect(over(['text/plain'])).toEqual({ taken: false, prevented: false });
    expect(drop([CANVAS_ITEM_MIME, 'Files'], [png])).toEqual({ taken: false, prevented: false });
    expect(place).not.toHaveBeenCalled();
  });
});
