import { describe, expect, it } from 'vitest';

import { groupWorkspaceModels } from './model-choices';
import { pickedModelID, restorableSessionModels } from './session-models';

describe('restorableSessionModels (#318)', () => {
  const choices = { image: ['img-a', 'img-b'], 'model-3d': ['m3-a'] };

  it('fills only domains this browser has not chosen', () => {
    expect(
      restorableSessionModels({ image: null, 'model-3d': 'm3-a' }, { image: 'img-b', 'model-3d': 'm3-old' }, choices),
    ).toEqual({ image: 'img-b' });
  });

  it('ignores models that are no longer offered and unknown domains', () => {
    expect(
      restorableSessionModels({ image: null, 'model-3d': null }, { image: 'retired', 'model-3d': 'm3-a', video: 'v' }, choices),
    ).toEqual({ 'model-3d': 'm3-a' });
  });

  it('waits for a domain whose choices have not loaded', () => {
    expect(
      restorableSessionModels({ image: null, 'model-3d': null }, { image: 'img-a', 'model-3d': 'm3-a' }, { image: undefined, 'model-3d': ['m3-a'] }),
    ).toEqual({ 'model-3d': 'm3-a' });
  });

  it('does nothing for a session without recorded models', () => {
    expect(restorableSessionModels({ image: null, 'model-3d': null }, undefined, choices)).toEqual({});
  });

  it('restores the successor of a retired model the session used (#329)', () => {
    const retired = [{ provider_id: 'meshy', model_id: 'meshy-7', model_name: 'Meshy 7', successor_model_id: 'meshy-7.5' }];
    expect(
      restorableSessionModels({ image: null, 'model-3d': null }, { 'model-3d': 'meshy-7' }, { image: [], 'model-3d': ['meshy-7.5'] }, retired),
    ).toEqual({ 'model-3d': 'meshy-7.5' });
    expect(
      restorableSessionModels({ image: null, 'model-3d': null }, { 'model-3d': 'meshy-7' }, { image: [], 'model-3d': ['meshy-t2.5'] }, retired),
    ).toEqual({});
  });
});

describe('pickedModelID (#1452)', () => {
  const offering = (id: string, model: string) => ({ id, provider_id: 'openai', model_id: model, capability: id, available: true });
  const choices = groupWorkspaceModels({
    text: [offering('openai/a/text-to-image', 'a')], image: [offering('openai/a/image-to-image', 'a'), offering('openai/b/image-to-image', 'b')],
  } as unknown as Parameters<typeof groupWorkspaceModels>[0]);

  it('names the model of a pick stored as any of its Offering IDs or as provider/model', () => {
    expect(['openai/a/text-to-image', 'openai/a/image-to-image', 'openai/a', 'openai/b/image-to-image'].map((pick) => pickedModelID(pick, choices)))
      .toEqual(['a', 'a', 'a', 'b']);
  });

  it('leaves a model ID, no pick, and a pick nothing on offer matches alone', () => {
    expect(['a', null, '', 'openai/gone', 'gone'].map((pick) => pickedModelID(pick, choices))).toEqual(Array(5).fill(undefined));
    expect(pickedModelID('openai/a', [])).toBeUndefined();
  });
});
