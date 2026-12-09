import { afterEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ProductSchema } from '@/lib/product-schema';
import { CANVAS_ITEM_MIME } from '@/lib/workspace/canvas-drag';
import {
  dropZoneAt, getBoardDropTarget, getChatDropTarget, isExternalFileDrag, registerBoardDropTarget, registerChatDropTarget,
  routeDroppedFiles, splitDroppedFiles, unsupportedDropText,
} from './window-drop';

const schema = defaultCatalog.application as unknown as ProductSchema;
const png = new File(['x'], 'a.png', { type: 'image/png' });
const jpg = new File(['x'], 'b.jpg', { type: 'image/jpeg' });
const glb = new File(['x'], 'model.glb', { type: '' });
const pdf = new File(['x'], 'paper.pdf', { type: 'application/pdf' });

describe('window-wide drop (#954)', () => {
  it('takes only files from outside the page', () => {
    expect(isExternalFileDrag(['Files'])).toBe(true);
    expect(isExternalFileDrag(['Files', 'text/uri-list'])).toBe(true);
    // The app's own result cards, layers and links are not files from outside.
    expect(isExternalFileDrag([CANVAS_ITEM_MIME, 'text/uri-list'])).toBe(false);
    expect(isExternalFileDrag(['Files', CANVAS_ITEM_MIME])).toBe(false);
    expect(isExternalFileDrag(['text/plain'])).toBe(false);
    expect(isExternalFileDrag(null)).toBe(false);
  });

  it('splits a mixed drop into pictures and files that are not pictures, keeping order', () => {
    expect(splitDroppedFiles([png, glb, jpg, pdf])).toEqual({ images: [png, jpg], rejected: [glb, pdf] });
    expect(splitDroppedFiles([])).toEqual({ images: [], rejected: [] });
  });

  it('counts a file with no media type as a picture when a Schema conversion takes its extension', () => {
    const dib = new File(['x'], 'scan.DIB', { type: '' });
    const conversions = schema.runtime.frontend.image_upload.conversions;
    expect(splitDroppedFiles([dib, glb], conversions)).toEqual({ images: [dib], rejected: [glb] });
    expect(splitDroppedFiles([dib])).toEqual({ images: [], rejected: [dib] });
  });

  it('owns the left of the chat edge for the chat and the rest for the board, with no gap', () => {
    expect(dropZoneAt(0, 440)).toBe('chat');
    expect(dropZoneAt(439.9, 440)).toBe('chat');
    expect(dropZoneAt(440, 440)).toBe('board');
    expect(dropZoneAt(1200, 440)).toBe('board');
    // No chat slot measured (not mounted): everything goes to the board side.
    expect(dropZoneAt(10, null)).toBe('board');
  });

  it('names the ignored files from the Schema, one or several', () => {
    const one = unsupportedDropText(schema, [glb]);
    expect(one).toContain('model.glb');
    expect(one).not.toContain('{');
    const several = unsupportedDropText(schema, [glb, pdf]);
    expect(several).toContain('2');
    expect(several).not.toContain('{');
    expect(several).not.toBe(one);
  });

  it('hands pictures on and reports the rest, in one place for every receiver', () => {
    const images = vi.fn();
    const rejected = vi.fn();
    routeDroppedFiles([png, glb, jpg], { images, rejected });
    expect(images).toHaveBeenCalledWith([png, jpg]);
    expect(rejected).toHaveBeenCalledWith([glb]);
    // Nothing of a kind: that handler is not called with an empty list.
    images.mockClear(); rejected.mockClear();
    routeDroppedFiles([glb], { images, rejected });
    expect(images).not.toHaveBeenCalled();
    expect(rejected).toHaveBeenCalledTimes(1);
  });

  describe('drop targets', () => {
    const cleanups: Array<() => void> = [];
    afterEach(() => { cleanups.splice(0).forEach((cleanup) => cleanup()); });

    it('registers the chat and the board receivers and forgets them on cleanup', () => {
      const chat = { locked: false, accept: vi.fn() };
      const board = { accept: vi.fn() };
      cleanups.push(registerChatDropTarget(chat), registerBoardDropTarget(board));
      expect(getChatDropTarget()).toBe(chat);
      expect(getBoardDropTarget()).toBe(board);
      cleanups.splice(0).forEach((cleanup) => cleanup());
      expect(getChatDropTarget()).toBeNull();
      expect(getBoardDropTarget()).toBeNull();
    });

    it('a stale cleanup does not remove a newer registration', () => {
      const first = { locked: false, accept: vi.fn() };
      const second = { locked: false, accept: vi.fn() };
      const forgetFirst = registerChatDropTarget(first);
      cleanups.push(registerChatDropTarget(second));
      forgetFirst();
      expect(getChatDropTarget()).toBe(second);
    });
  });
});
