import { describe, expect, it } from 'vitest';

import {
  buildMentionCandidates, filterMentions, insertMention, mentionCandidates, mentionsForTurn, overridingHandle, type MentionSources,
} from './mentions';

// #1461: a 3D model of the session is picked with `@` like a picture, and the turn says which one it is.
const history = mentionCandidates([
  { attachments: [{ handle: '@img1', kind: 'image', taskId: 't1', assetId: 'a1' }, { handle: '@model1', kind: 'model', taskId: 'm1' }] },
]);
const sources: MentionSources = {
  history,
  uploads: [],
  versions: [{ name: '2D v2', taskId: 't2', assetId: 'a2', url: '/api/v1/tasks/t2/assets/a2' }],
  layers: [{ name: '图层 1', url: '/api/v1/tasks/t9/assets/a9', taskId: 't9' }],
  models: [
    { name: '3D v3', taskId: 'm3', taskIds: ['m3'], detail: '导入模型', aliases: ['3D 模型'] },
    { name: '3D v2', taskId: 'm2', taskIds: ['m2'], detail: '绑骨', aliases: ['3D 模型'] },
    { name: '3D v1', taskId: 'm1', taskIds: ['m1'], detail: '图生 3D', aliases: ['3D 模型'] },
  ],
};
const list = buildMentionCandidates(sources);
const of = (handle: string) => list.find((item) => item.handle === handle)!;

describe('3D models in the @ list (#1461)', () => {
  it('lists every model once in its own section, by version, and leaves the pictures as they were', () => {
    expect(list.map((item) => `${item.group}:${item.handle}`)).toEqual([
      'canvas:@图层1', 'model:@3Dv3', 'model:@3Dv2', 'model:@model1', 'library:@img1', 'library:@2Dv2',
    ]);
    expect(of('@model1')).toMatchObject({ name: '3D v1', detail: '图生 3D', source: 'history' });
    const pictures = (items: typeof list) => items.filter((item) => item.kind === 'image');
    expect(pictures(list)).toEqual(pictures(buildMentionCandidates({ ...sources, models: [] })));
  });

  it('finds a model by version, by what it is and by the section name', () => {
    const found = (query: string) => filterMentions(list, query).map((item) => item.handle);
    expect(found('3Dv2')).toEqual(['@3Dv2']);
    expect(found('绑骨')).toEqual(['@3Dv2']);
    expect(found('模型')).toEqual(['@3Dv3', '@3Dv2', '@model1']);
  });

  it('sends a model without a handle as a claim on its own task, and a handle as written', () => {
    const { value } = insertMention('给@', { start: 1, query: '' }, 2, '@3Dv2');
    expect(mentionsForTurn(`${value}换贴图，@model1 不动`, list)).toEqual([{ token: '@3Dv2', claim: { kind: 'model', taskId: 'm2' } }]);
  });

  it('tells several models apart', () => {
    expect(mentionsForTurn('@3Dv2 减面，@3Dv3 绑骨', list).map((item) => [item.token, item.claim.taskId]))
      .toEqual(expect.arrayContaining([['@3Dv2', 'm2'], ['@3Dv3', 'm3']]));
  });

  it('keeps meaning the picked model when the list was renumbered or no longer has it', () => {
    const picked = [of('@3Dv2')];
    const renumbered = buildMentionCandidates({ ...sources, models: [{ name: '3D v2', taskId: 'm3', taskIds: ['m3'] }] });
    expect(mentionsForTurn('@3Dv2 减面', renumbered, picked)).toEqual([{ token: '@3Dv2', claim: { kind: 'model', taskId: 'm2' } }]);
  });

  it('still reads a version name after the model got its handle', () => {
    const later = buildMentionCandidates({ ...sources, history: [...history, { handle: '@model4', kind: 'model', taskId: 'm2' }] });
    expect(later.some((item) => item.handle === '@3Dv2')).toBe(false);
    expect(mentionsForTurn('@3Dv2 减面', later)).toEqual([{ token: '@3Dv2', claim: { kind: 'model', taskId: 'm2' } }]);
    // It takes the turn from another selected object, and not from the model itself.
    expect(overridingHandle('@3Dv2 减面', '@model1', later, 'm1', 'model')).toBe('@3Dv2');
    expect(overridingHandle('@3Dv2 减面', '@img1', later, 't1')).toBe('@3Dv2');
    expect(overridingHandle('@3Dv2 减面', '@model4', later, 'm2', 'model')).toBe('');
    expect(overridingHandle('@3Dv2 减面', '@model4', later, '', 'model')).toBe('');
  });

  it('takes the turn from another selected object, not from the model itself', () => {
    expect(overridingHandle('@3Dv2 减面', '@model1', list, 'm1')).toBe('@3Dv2');
    expect(overridingHandle('@3Dv2 减面', '', list, 'm2')).toBe('');
    expect(overridingHandle('@model1 减面', '', list, 'm2')).toBe('@model1');
    expect(overridingHandle('@3Dv2 和 @model1', '@model1', list, 'm1')).toBe('');
    // A picture's client name does not count, as before.
    expect(overridingHandle('@2Dv2 去背景', '@img1', list, 't1')).toBe('');
  });
});
