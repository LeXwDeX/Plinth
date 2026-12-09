import { afterEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ProductSchema } from '@/lib/product-schema';
import { CANVAS_ITEM_MIME } from '@/lib/workspace/canvas-drag';
import {
  deliverDroppedModels, dropZoneAt, getBoardDropTarget, getChatDropTarget, getModelDropTarget, isExternalFileDrag, registerBoardDropTarget,
  registerChatDropTarget, registerModelDropTarget, routeDroppedFiles, splitDroppedFiles, unsupportedDropText,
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
    // Without a Schema nothing is known as a model: the 3D file is just a file that is not a picture.
    expect(splitDroppedFiles([png, glb, jpg, pdf])).toEqual({ images: [png, jpg], models: [], rejected: [glb, pdf] });
    expect(splitDroppedFiles([])).toEqual({ images: [], models: [], rejected: [] });
  });

  it('counts a file with no media type as a picture when a Schema conversion takes its extension', () => {
    const dib = new File(['x'], 'scan.DIB', { type: '' });
    expect(splitDroppedFiles([dib, pdf], schema)).toEqual({ images: [dib], models: [], rejected: [pdf] });
    expect(splitDroppedFiles([dib])).toEqual({ images: [], models: [], rejected: [dib] });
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

  describe('3D models to import (#955)', () => {
    const gltf = new File(['x'], 'scene.GLTF', { type: 'application/octet-stream' });
    const obj = new File(['x'], 'chair.obj', { type: '' });
    const fbx = new File(['x'], 'rig.fbx', { type: '' });
    const threeMF = new File(['x'], 'part.3mf', { type: '' });
    const usdz = new File(['x'], 'toy.usdz', { type: 'model/vnd.usdz+zip' });
    const asImage = new File(['x'], 'trick.glb', { type: 'image/png' });
    const profile = schema.runtime.input_assets.model_import!;

    it('tells a model by its extension against the Schema list, whatever the media type says', () => {
      expect(splitDroppedFiles([png, glb, gltf, obj, jpg, pdf], schema)).toEqual({ images: [png, jpg], models: [glb, gltf, obj], rejected: [pdf] });
      // A 3D file a browser labels image/png is still a model (the server reads the extension first, #953).
      expect(splitDroppedFiles([asImage], schema)).toEqual({ images: [], models: [asImage], rejected: [] });
    });

    it('takes the formats from the Schema: .3mf and .usdz are unsupported until the Schema lists them, then taken without a code change', () => {
      // .fbx is listed since #956.
      expect(profile.formats.map((format) => format.extension)).toContain('.fbx');
      expect(profile.formats.map((format) => format.extension)).not.toContain('.3mf');
      expect(splitDroppedFiles([fbx, threeMF, usdz], schema)).toEqual({ images: [], models: [fbx], rejected: [threeMF, usdz] });
      const with3MF = {
        runtime: { ...schema.runtime, input_assets: { ...schema.runtime.input_assets, model_import: { ...profile, formats: [...profile.formats, { id: '3mf', extension: '.3mf', media_type: 'model/3mf' }] } } },
      } as ProductSchema;
      expect(splitDroppedFiles([threeMF, usdz], with3MF)).toEqual({ images: [], models: [threeMF], rejected: [usdz] });
      // A Schema with no import declared knows no models at all.
      const noImport = { runtime: { ...schema.runtime, input_assets: { ...schema.runtime.input_assets, model_import: undefined } } } as ProductSchema;
      expect(splitDroppedFiles([glb], noImport).models).toEqual([]);
    });

    it('hands the models to their own receiver and everything else as before', () => {
      const images = vi.fn(); const models = vi.fn(); const rejected = vi.fn();
      routeDroppedFiles([png, glb, usdz, fbx, obj], { images, models, rejected }, schema);
      expect(images).toHaveBeenCalledWith([png]);
      expect(models).toHaveBeenCalledWith([glb, fbx, obj]);
      expect(rejected).toHaveBeenCalledWith([usdz]);
    });

    it('a receiver that imports no models (a slot, a picture field) reports them instead of dropping them unseen', () => {
      const images = vi.fn(); const rejected = vi.fn();
      routeDroppedFiles([png, glb, pdf], { images, rejected }, schema);
      expect(images).toHaveBeenCalledWith([png]);
      expect(rejected).toHaveBeenCalledWith([pdf, glb]);
    });

    it('says what can be dropped from the Schema: the formats it lists and its ceiling', () => {
      const text = unsupportedDropText(schema, [usdz], true);
      expect(text).toContain('toy.usdz');
      expect(text).toContain('GLB');
      expect(text).toContain('PLY');
      expect(text).toContain('104.85 MB');
      expect(text).not.toContain('{');
      expect(unsupportedDropText(schema, [threeMF, usdz], true)).toContain('2');
      // Picture-only receivers keep the picture-only text.
      expect(unsupportedDropText(schema, [usdz])).not.toContain('GLB');
    });

    it('a Schema that declares no import keeps the picture-only text, not empty formats and ceiling', () => {
      const noImport = { ...schema, runtime: { ...schema.runtime, input_assets: { ...schema.runtime.input_assets, model_import: undefined } } } as ProductSchema;
      expect(unsupportedDropText(noImport, [usdz], true)).toBe(unsupportedDropText(noImport, [usdz]));
    });

    it('delivers models to the registered import, and says so when none is registered', () => {
      const accept = vi.fn();
      const forget = registerModelDropTarget({ accept });
      deliverDroppedModels(schema, [glb]);
      expect(accept).toHaveBeenCalledWith([glb]);
      forget();
      expect(getModelDropTarget()).toBeNull();
    });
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
