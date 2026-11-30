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
});
