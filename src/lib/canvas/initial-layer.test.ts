import { describe, expect, it } from 'vitest';
import type { CanvasNode } from '@/store/canvas-store';
import { artboardContent } from './export-canvas';
import { artboardIsFree, imageNodePlacement } from './image-placement';
import { brushTargetAt } from './brush-target';
import * as initialLayerModule from './initial-layer';
import { blankBitmapSize, blankLayerFill, brushCreatesCanvasLayer, canvasLayerNode, initialLayerNode, isBlankLayer } from './initial-layer';
import { nodeToRecord, recordToNode } from './node-persistence';
import { selectedImageLayer } from './selected-layer';
import catalog from '../../../internal/catalog/default_catalog.json';
import type { CanvasProductSchema } from '@/lib/product-schema';

const canvas = catalog.application.canvas as unknown as CanvasProductSchema;
const frame = { x: -424, y: -624, width: 2048, height: 2048 };
const options = { fill: 'transparent', name: '画布图层', taskId: 'upload' };

describe('blank bitmap layer (#246 phase 2, created on demand since #1002)', () => {
  it('is a normal, unlocked, visible picture layer covering the canvas, with no picture yet', () => {
    const layer = initialLayerNode('layer-1', frame, options, 'transparent');
    expect(layer).toMatchObject({ id: 'layer-1', type: 'image', imageUrl: '', blank: true, name: '画布图层', ...frame, zIndex: 0 });
    expect(layer.locked).toBeUndefined();
    expect(layer.visible).toBeUndefined();
    expect(isBlankLayer(layer)).toBe(true);
    expect(blankLayerFill(layer, 'transparent')).toBeNull();
    expect(blankLayerFill(initialLayerNode('l', frame, { ...options, fill: '#ffffff' }, 'transparent'), 'transparent')).toBe('#ffffff');
  });

  it('is never added to a canvas when it opens: a new empty canvas starts with no layer (#1002)', () => {
    // The opening-time helpers are gone; the layer only comes from the first brush stroke.
    expect('initialCanvasNodes' in initialLayerModule).toBe(false);
    expect('withInitialLayer' in initialLayerModule).toBe(false);
  });

  it('the first brush stroke on an empty canvas finds no layer and creates one in the same step (#1002)', () => {
    const inside = { x: 600, y: 400 };
    const target = brushTargetAt([], inside, () => true);
    expect(target).toEqual({ node: null, state: 'none' });
    expect(brushCreatesCanvasLayer(target.state, 'brush', inside, frame, canvas.frontend.initial_layer.enabled)).toBe(true);
    // The layer it creates is the same ordinary one as before: named, blank, covering the canvas, below everything.
    const layer = canvasLayerNode('first', frame, canvas, '画布图层');
    expect(layer).toMatchObject({ id: 'first', blank: true, name: '画布图层', ...frame, zIndex: 0 });
    // After the stroke lands on it, the same point resolves to that layer, so later strokes reuse it.
    expect(brushTargetAt([layer], inside, () => true)).toEqual({ node: layer, state: 'ready' });
  });

  it('caps the bitmap of a large canvas at the Schema maximum, keeping the ratio', () => {
    expect(blankBitmapSize({ width: 2048, height: 2048 }, canvas.frontend.initial_layer.maximum_bitmap_pixels)).toEqual({ width: 2048, height: 2048 });
    expect(blankBitmapSize({ width: 8192, height: 8192 }, 16_777_216)).toEqual({ width: 4096, height: 4096 });
    expect(blankBitmapSize({ width: 8192, height: 2048 }, 16_777_216)).toEqual({ width: 8192, height: 2048 });
    const wide = blankBitmapSize({ width: 8192, height: 4096 }, 16_777_216);
    expect(wide.width * wide.height).toBeLessThanOrEqual(16_777_216);
    expect(wide.width / wide.height).toBeCloseTo(2, 2);
  });

  it('survives a save and reload unchanged (persistence round trip)', () => {
    const layer = initialLayerNode('layer-1', frame, options, 'transparent');
    const record = nodeToRecord(layer);
    expect(JSON.parse(record.data)).toMatchObject({ blank: true, name: '画布图层' });
    expect(recordToNode(record)).toMatchObject({ blank: true, imageUrl: '', name: '画布图层' });
    // A painted layer (a real picture) is not blank any more.
    expect(recordToNode(nodeToRecord({ ...layer, blank: undefined, imageUrl: '/api/v1/assets/p' }))?.blank).toBeUndefined();
  });

  it('a transparent blank layer is not content: export, the frame-is-free rule and picture actions ignore it', () => {
    const layer = initialLayerNode('layer-1', frame, options, 'transparent');
    expect(artboardContent([layer], frame)).toEqual([]);
    expect(artboardIsFree([layer], frame)).toBe(true);
    // A result placed on a new canvas lands inside the frame, on top of the blank layer.
    expect(imageNodePlacement([layer], { width: 1024, height: 1024 }, canvas.frontend, frame)).toEqual({ x: 88, y: -112, width: 1024, height: 1024 });
    expect(selectedImageLayer([layer], ['layer-1'])).toBeNull();
    // A colour-filled blank layer is visible ink, so it counts as content.
    const white = initialLayerNode('w', frame, { ...options, fill: '#ffffff' }, 'transparent');
    expect(artboardContent([white], frame)).toEqual([white]);
  });

  it('the brush on a part of the canvas with no picture under it gets a canvas layer; nothing else does', () => {
    const inside = { x: 600, y: 400 };
    expect(brushCreatesCanvasLayer('none', 'brush', inside, frame, true)).toBe(true);
    // Outside the canvas, over a picture, over a locked or loading picture, with the eraser, or when the
    // Schema turns the initial layer off: the existing #245 behaviour.
    expect(brushCreatesCanvasLayer('none', 'brush', { x: -1000, y: 400 }, frame, true)).toBe(false);
    expect(brushCreatesCanvasLayer('ready', 'brush', inside, frame, true)).toBe(false);
    expect(brushCreatesCanvasLayer('locked', 'brush', inside, frame, true)).toBe(false);
    expect(brushCreatesCanvasLayer('loading', 'brush', inside, frame, true)).toBe(false);
    expect(brushCreatesCanvasLayer('none', 'eraser', inside, frame, true)).toBe(false);
    expect(brushCreatesCanvasLayer('none', 'brush', inside, null, true)).toBe(false);
    expect(brushCreatesCanvasLayer('none', 'brush', inside, frame, false)).toBe(false);
    expect(canvasLayerNode('new', frame, canvas, '画布图层')).toMatchObject({ id: 'new', blank: true, name: '画布图层', ...frame });
  });
});
