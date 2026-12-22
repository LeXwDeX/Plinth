import { describe, expect, it } from 'vitest';

import catalog from '../../../internal/catalog/default_catalog.json';
import type { ProductSchema } from '@/lib/product-schema';
import { parseLineage } from '@/lib/workspace/lineage';
import { startedOutsideChain } from '@/lib/workspace/lineage-refresh';
import { handleOfInput, inputsByTask, inputSourceText, uniqueInputs } from '@/lib/workspace/step-inputs';
import { versionLabel } from '@/lib/workspace/version-label';
import { buildVersionTiles } from '@/lib/workspace/versions';

const schema = catalog.application as unknown as ProductSchema;
const board = { asset_id: 'layer', source: 'upload', from_board: true, url: '/api/v1/assets/layer' };
const made = { asset_id: 'a1', task_id: 'img1', source: 'task', url: '/api/v1/tasks/img1/assets/a1' };
const node = (id: string, extra: object) => ({ id, kind: 'task', task_id: id, created_at: `2026-01-01T00:00:0${id.length}Z`, assets: [], ...extra });

describe('#1214: the pictures a step used', () => {
  it('reads what the server lists, for a step that is still running too, and never works out the board mark itself', () => {
    const graph = parseLineage({ nodes: [
      node('mdl1', { state: 'RUNNING', capability: 'image-to-3d', inputs: [board, made] }),
      node('old', { inputs: undefined }),
      node('odd', { inputs: [null, 'x', { asset_id: 'no-address', source: 'task' }, { ...made, source: 'something-new', from_board: 'yes' }] }),
    ], edges: [] });
    const inputs = inputsByTask(graph);
    expect(inputs.get('mdl1')).toEqual([
      { assetId: 'layer', taskId: '', source: 'upload', fromBoard: true, url: '/api/v1/assets/layer' },
      { assetId: 'a1', taskId: 'img1', source: 'task', fromBoard: false, url: '/api/v1/tasks/img1/assets/a1' },
    ]);
    // Rows from before the field: nothing is shown and nothing is guessed.
    expect(inputs.has('old')).toBe(false);
    expect(inputs.get('odd')).toEqual([{ assetId: 'a1', taskId: 'img1', source: 'unknown', fromBoard: false, url: made.url }]);
    const { tiles } = buildVersionTiles({ schema, graph, tracked: [], sessionId: 's' });
    expect(tiles.find((tile) => tile.taskId === 'mdl1')).toMatchObject({ status: 'running', inputs: [{ assetId: 'layer', fromBoard: true }, { assetId: 'a1' }] });
  });

  it('names an upload by what it is, whatever steps used it from the board and whichever are loaded (#1264)', () => {
    const upload = { id: 'up', kind: 'upload', created_at: '2026-01-01T00:00:00Z', assets: [{ id: 'layer', role: 'image', media_type: 'image/png', ordinal: 0, url: board.url }] };
    const sent = { ...board, from_board: undefined };
    const build = (...inputs: object[]) => {
      const graph = parseLineage({ nodes: [upload, ...inputs.map((input, index) => node(`mdl${index}`, { state: 'RUNNING', capability: 'image-to-3d', inputs: [input] }))], edges: [] });
      return buildVersionTiles({ schema, graph, tracked: [], sessionId: 's' }).tiles;
    };
    // The newest page alone lists the use from the board; an older page adds the one sent in the chat.
    for (const inputs of [[], [board], [sent], [board, sent]]) {
      expect(versionLabel(schema, build(...inputs).find((tile) => tile.origin === 'upload') ?? null, 'image')).toBe('上传');
    }
    // Each step still says for itself where its picture came from.
    const steps = build(board, sent).filter((tile) => tile.origin === 'task');
    expect(steps.map((tile) => tile.inputs?.map((input) => inputSourceText(schema, input)))).toEqual([['来自画板'], ['上传']]);
  });

  it('gives a three-view tile the picture its views were drawn from, not the views themselves', () => {
    const image = (id: string) => [{ id: `${id}-a`, role: 'image', media_type: 'image/png', ordinal: 0, url: `/api/v1/tasks/${id}/assets/${id}-a` }];
    const front = { asset_id: 'front-a', task_id: 'front', source: 'task', url: '/api/v1/tasks/front/assets/front-a' };
    const graph = parseLineage({
      nodes: [node('front', { group: 'g', slot: 'front', assets: image('front'), inputs: [board] }), node('back', { group: 'g', slot: 'back', assets: image('back'), inputs: [front, board] })],
      edges: [], groups: [{ id: 'g', label: '三视图', complete: true, source_slot: 'front', members: [{ slot: 'front', label: '正面', task_id: 'front' }, { slot: 'back', label: '背面', task_id: 'back' }] }],
    });
    const { tiles } = buildVersionTiles({ schema, graph, tracked: [], sessionId: 's' });
    expect(tiles).toHaveLength(1);
    expect(tiles[0].inputs?.map((input) => input.assetId)).toEqual(['layer']);
  });

  it('lists a picture once and keeps its board mark', () => {
    const input = { assetId: 'x', taskId: '', source: 'upload' as const, fromBoard: false, url: '/x' };
    expect(uniqueInputs([input, { ...input, fromBoard: true }, { ...input, assetId: 'y' }]).map((entry) => [entry.assetId, entry.fromBoard])).toEqual([['x', true], ['y', false]]);
  });

  it('names the real source, and 来自画板 only where the server says so', () => {
    const word = (source: Parameters<typeof inputSourceText>[1]['source'], fromBoard = false) => inputSourceText(schema, { source, fromBoard });
    expect([word('upload'), word('task'), word('capture'), word('crop'), word('unknown')]).toEqual(['上传', '对话里的图', '3D 视角截图', '裁图', '来源未知']);
    expect([word('upload', true), word('task', true)]).toEqual(['来自画板', '来自画板']);
  });

  it('uses the durable chat handle of the picture, and none when no message has it', () => {
    const messages = [
      { id: 'u', role: 'user', content: '', createdAt: 1, attachments: [{ handle: '@img1', kind: 'image', role: 'reference', url: '/api/v1/assets/other-address', assetId: 'up' }] },
      { id: 'a', role: 'assistant', content: '', createdAt: 2, attachments: [{ handle: '@img2', kind: 'image', role: 'generated', taskId: 'img1', assetId: 'a1' }] },
    ] as unknown as Parameters<typeof handleOfInput>[0];
    const input = { assetId: 'up', taskId: '', source: 'upload' as const, fromBoard: false, url: '/api/v1/assets/up' };
    expect(handleOfInput(messages, input)).toBe('@img1');
    expect(handleOfInput(messages, { ...input, assetId: 'a1', taskId: 'img1', source: 'task', url: made.url })).toBe('@img2');
    expect(handleOfInput(messages, { ...input, assetId: 'layer', url: '/api/v1/assets/layer' })).toBe('');
  });

  it('reads the chain once for a step that just started, and not for one it already lists', () => {
    const graph = parseLineage({ nodes: [node('known', { state: 'RUNNING' })], edges: [], conversions: [{ task_id: 'fbx', source_task_id: 'known' }] });
    expect(startedOutsideChain(['new'], undefined)).toBe('');
    expect(startedOutsideChain(['known', 'fbx'], graph)).toBe('');
    expect(startedOutsideChain(['new', 'known'], graph)).toBe('started:new');
  });
});
