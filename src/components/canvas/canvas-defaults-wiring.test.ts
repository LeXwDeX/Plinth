import { existsSync, readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');
/** The source without comments, so the checks read only the code. */
const code = (path: string) => read(path).replace(/\/\*[\s\S]*?\*\//g, '').replace(/(^|[^:])\/\/.*$/gm, '$1');

/** #1002: no layer is created when a canvas opens, and nothing outside the dashed frame is dimmed. */
describe('canvas defaults (#1002)', () => {
  it('opens a new canvas empty: the resolved nodes go to the store as they are', () => {
    const workspace = code('../workspace/workspace-canvas-board.tsx');
    expect(workspace).not.toContain('initialCanvasNodes');
    expect(workspace).toContain('store.initializeCanvas(sessionID, resolved.nodes, resolved.size);');
  });

  it('creates the canvas layer on the first brush stroke, in the same step, and only through the stroke', () => {
    const board = code('./canvas-board.tsx');
    const press = board.indexOf('brushCreatesCanvasLayer(target.state, activeTool, world, artboard');
    expect(press).toBeGreaterThan(0);
    const created = board.slice(press, press + 900);
    expect(created).toContain('canvasLayerNode(generateId(), artboard, canvasSchema,');
    expect(created).toContain('addCanvasLayer(sessionId, layer)');
    expect(created).toContain('setBrushStroke({ nodeId: layer.id, erase: false');
    // One undo step for the layer and its first stroke: the commit does not record a second step.
    expect(created).toContain('createdLayer: true');
    expect(board).toMatch(/addStroke\(node, \{[\s\S]*?\}, \{ createdLayer: stroke\.createdLayer === true \}\)/);
    // The only caller that builds a canvas layer is the brush press.
    expect(board.split('canvasLayerNode(').length - 1).toBe(1);
  });

  it('dims nothing outside the frame: no veil, no reveal of a selected layer, no Schema setting', () => {
    for (const file of ['./canvas-board.tsx', '../workspace/workspace-canvas-board.tsx']) {
      expect(code(file), file).not.toMatch(/outsideDim|outside-dim|OutsideDim|revealSteps|revealSelected|reveal_selected/);
    }
    expect(existsSync(new URL('../../lib/canvas/outside-dim.ts', import.meta.url))).toBe(false);
    expect(existsSync(new URL('../../lib/canvas/outside-dim-painter.ts', import.meta.url))).toBe(false);
    expect(read('../../lib/product-schema.ts')).not.toContain('outside_dim');
  });

  it('keeps the dashed frame in a non-listening layer under the selection handles', () => {
    const board = code('./canvas-board.tsx');
    const frame = board.indexOf('strokeScaleEnabled={false}', board.indexOf('frame_stroke_width'));
    const handles = board.indexOf('ref={transformerRef}');
    const frameLayer = board.lastIndexOf('<Layer', frame);
    expect(board.slice(frameLayer, board.indexOf('>', frameLayer) + 1)).toBe('<Layer listening={false}>');
    expect(board.indexOf('</Layer>', frameLayer)).toBeLessThan(handles);
  });
});
