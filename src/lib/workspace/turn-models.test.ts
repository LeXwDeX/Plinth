import { describe, expect, it } from 'vitest';
import { turnModels } from './turn-models';

describe('the models a turn carries (#810, #1083)', () => {
  it('sends the stage domain pick as the model and the other picks as domain models', () => {
    expect(turnModels('image', { image: 'gpt-image', 'model-3d': 'meshy' })).toEqual({
      model: 'gpt-image', domainModels: { 'model-3d': 'meshy' },
    });
  });

  it('sends the 3D pick as the model while the stage shows a 3D model', () => {
    expect(turnModels('model-3d', { image: null, 'model-3d': 'meshy' })).toEqual({
      model: 'meshy', domainModels: {},
    });
  });

  it('sends no model when nothing is picked', () => {
    expect(turnModels('model-3d', { image: null, 'model-3d': null })).toEqual({ model: undefined, domainModels: {} });
  });
});
