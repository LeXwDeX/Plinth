import { afterEach, describe, expect, it } from 'vitest';

import { publishBoardDelivery } from './board-delivery';
import { boardConvertedTo3D } from './board-conversion';
import type { CanvasNode } from '@/store/canvas-store';

const delivery = { artboard: { x: 0, y: 0, width: 512, height: 512 }, pixels: null };
const layer = (taskId: string, extra: Partial<CanvasNode> = {}): CanvasNode => ({
  id: `n-${taskId}`, type: 'image', imageUrl: `/a/${taskId}`, taskId, x: 10, y: 10, width: 100, height: 100, zIndex: 1, ...extra,
});
const picture = { kind: 'image', url: '/a/t1', taskId: 't1', sessionId: 's' };
const same = (url: string) => url;

afterEach(() => publishBoardDelivery('s', null));

describe('board conversion by 转 3D', () => {
  it('converts the board only while the delivered frame holds the picture\'s own layer', () => {
    publishBoardDelivery('s', delivery);
    expect(boardConvertedTo3D(picture, () => [layer('t1')], same)).toBe(delivery);
    // A version on the strip whose layer is not on the board, or only other pictures there: the picture itself.
    expect(boardConvertedTo3D(picture, () => [layer('t2')], same)).toBeNull();
    expect(boardConvertedTo3D(picture, () => [], same)).toBeNull();
  });

  it('never converts the board without a delivered frame, a session or a picture', () => {
    expect(boardConvertedTo3D(picture, () => [layer('t1')], same)).toBeNull();
    publishBoardDelivery('s', delivery);
    expect(boardConvertedTo3D({ ...picture, sessionId: undefined }, () => [layer('t1')], same)).toBeNull();
    expect(boardConvertedTo3D({ ...picture, kind: 'model' }, () => [layer('t1')], same)).toBeNull();
    expect(boardConvertedTo3D(null, () => [layer('t1')], same)).toBeNull();
  });

  // The rule moved here from currentObjectSource (#809): the layer is matched exactly as the board rules read it.
  it('matches the picture\'s layer wherever it sits in the frame and however it was edited', () => {
    publishBoardDelivery('s', delivery);
    const rectangle: CanvasNode = {
      id: 'r', type: 'shape', shapeType: 'rectangle', imageUrl: '', taskId: '', x: 20, y: 20, width: 50, height: 50, zIndex: 2,
    };
    expect(boardConvertedTo3D(picture, () => [layer('t1', { x: 0, y: 0, width: 512, height: 512 })], same)).toBe(delivery);
    expect(boardConvertedTo3D(picture, () => [layer('t1'), rectangle], same)).toBe(delivery);
    expect(boardConvertedTo3D(picture, () => [layer('t1', { rotation: 10 })], same)).toBe(delivery);
    // A brush-baked layer keeps the picture's task while its address changes: still the picture, edited on the board.
    expect(boardConvertedTo3D(picture, () => [layer('t1', { imageUrl: '/a/baked' })], same)).toBe(delivery);
    // Hidden or outside the frame the layer is not part of what the frame shows.
    expect(boardConvertedTo3D(picture, () => [layer('t1', { x: 2000 })], same)).toBeNull();
    expect(boardConvertedTo3D(picture, () => [layer('t1', { visible: false })], same)).toBeNull();
    // Another picture inside the frame while this one lies outside it: still the picture itself.
    expect(boardConvertedTo3D(picture, () => [layer('t2'), layer('t1', { x: 2000 })], same)).toBeNull();
    // Once the picture's layer is in the frame, the frame (the other picture included) is what is converted.
    expect(boardConvertedTo3D(picture, () => [layer('t2'), layer('t1', { x: 250 })], same)).toBe(delivery);
  });

  it('matches the layer by the address the board stores (the proxied URL)', () => {
    publishBoardDelivery('s', delivery);
    const proxied = (url: string) => `/proxy${url}`;
    const upload = { kind: 'image', url: '/raw/x', taskId: 'upload:x', sessionId: 's' };
    expect(boardConvertedTo3D(upload, () => [layer('x', { imageUrl: '/proxy/raw/x', taskId: 'upload' })], proxied)).toBe(delivery);
    expect(boardConvertedTo3D(upload, () => [layer('x', { imageUrl: '/raw/x', taskId: 'upload' })], proxied)).toBeNull();
  });
});
