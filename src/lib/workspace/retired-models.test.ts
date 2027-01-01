import { describe, expect, it } from 'vitest';

import catalog from '../../../internal/catalog/default_catalog.json';
import { retiredModelSwitch, type RetiredGenerationModel } from './retired-models';

const retired: RetiredGenerationModel[] = [
  { provider_id: 'meshy', model_id: 'meshy-7', model_name: 'Meshy 7', successor_model_id: 'meshy-7.5' },
];
const choices = [
  { model_id: 'meshy-7.5', model_name: 'Meshy 7.5' },
  { model_id: 'meshy-t2.5', model_name: 'Meshy T2.5 智能拓扑' },
];

describe('retiredModelSwitch (#329)', () => {
  it('moves a retired model to its offered successor and names both', () => {
    expect(retiredModelSwitch(retired, 'meshy-7', choices)).toEqual({ from: 'Meshy 7', to: 'meshy-7.5', toName: 'Meshy 7.5' });
  });

  it('moves a pick stored through the API as provider/model or as an Offering ID of the retired model (#1489)', () => {
    const named = [{ ...retired[0], offering_ids: { 'text-to-3d': 'meshy/meshy-7/text-to-3d' } }];
    const moved = { from: 'Meshy 7', to: 'meshy-7.5', toName: 'Meshy 7.5' };
    expect(retiredModelSwitch(named, 'meshy/meshy-7/text-to-3d', choices)).toEqual(moved);
    expect(retiredModelSwitch(named, 'meshy/meshy-7', choices)).toEqual(moved);
    // The server moves only the ids the Schema names; any other is left, as the server leaves it.
    expect(retiredModelSwitch(named, 'meshy/meshy-7/rigging', choices)).toBeNull();
  });

  it('leaves an offered or unknown model alone', () => {
    expect(retiredModelSwitch(retired, 'meshy-7.5', choices)).toBeNull();
    expect(retiredModelSwitch(retired, 'meshy-3', choices)).toBeNull();
    expect(retiredModelSwitch(retired, null, choices)).toBeNull();
  });

  it('does not switch while the successor is not offered or the choices have not loaded', () => {
    expect(retiredModelSwitch(retired, 'meshy-7', [{ model_id: 'meshy-t2.5', model_name: 'T2.5' }])).toBeNull();
    expect(retiredModelSwitch(retired, 'meshy-7', undefined)).toBeNull();
    expect(retiredModelSwitch(undefined, 'meshy-7', choices)).toBeNull();
  });

  it('keeps a model the choices still offer even when the Schema lists it as retired', () => {
    expect(retiredModelSwitch(retired, 'meshy-7', [...choices, { model_id: 'meshy-7', model_name: 'Meshy 7' }])).toBeNull();
  });
});

// #1124: the Schema retires gemini-3-pro-image (taken down on the gateway) in favour of Nano Banana 3. The entry
// is read from the shipped Product Schema, so a saved pick of the removed model moves to Nano Banana 3 in the picker.
describe('the shipped retirement of Gemini 3 Pro Image (#1124)', () => {
  const shipped = catalog.application.runtime.frontend.retired_generation_models as RetiredGenerationModel[];

  it('names Nano Banana 3 as the successor and no Offering of the retired model is left in the Catalog', () => {
    expect(shipped.find((entry) => entry.model_id === 'gemini-3-pro-image')).toEqual({
      provider_id: 'gemini', model_id: 'gemini-3-pro-image', model_name: 'Gemini 3 Pro (高质量)', successor_model_id: 'gemini-nano-banana-3',
    });
    expect(catalog.offerings.some((offering) => offering.model_id === 'gemini-3-pro-image')).toBe(false);
  });

  it('moves a saved Gemini 3 Pro Image pick to the offered Nano Banana 3', () => {
    const offered = [{ model_id: 'gemini-nano-banana-3', model_name: 'Nano Banana 3 (最新)' }, { model_id: 'meshy-7.5', model_name: 'Meshy 7.5' }];
    expect(retiredModelSwitch(shipped, 'gemini-3-pro-image', offered)).toEqual({
      from: 'Gemini 3 Pro (高质量)', to: 'gemini-nano-banana-3', toName: 'Nano Banana 3 (最新)',
    });
    // Until Nano Banana 3 is offered (its connection has no address) nothing moves and nothing is picked silently.
    expect(retiredModelSwitch(shipped, 'gemini-3-pro-image', [{ model_id: 'meshy-7.5', model_name: 'Meshy 7.5' }])).toBeNull();
  });
});

// #1391: Meshy 7.5 takes the place of 7.1. A pick saved in this browser moves to the 7.5 model of the same shape, and one
// of Meshy 7 goes straight to 7.5 (7.1 is not offered any more).
describe('the shipped retirement of Meshy 7.1 (#1391)', () => {
  const shipped = catalog.application.runtime.frontend.retired_generation_models as RetiredGenerationModel[];
  const offered = catalog.offerings.filter((offering) => offering.enabled && offering.capability === 'image-to-3d');

  it.each([
    ['meshy-7.1', 'Meshy 7.1', 'meshy-7.5', 'Meshy 7.5'],
    ['meshy-7.1-multiview', 'Meshy 7.1 多视图', 'meshy-7.5-multiview', 'Meshy 7.5 多视图'],
    ['meshy-7', 'Meshy 7', 'meshy-7.5', 'Meshy 7.5'],
  ])('moves a saved %s pick to its offered successor', (model, from, to, toName) => {
    expect(retiredModelSwitch(shipped, model, offered)).toEqual({ from, to, toName });
  });
});

// #1471: Meshy's Nano Banana 3 takes the place of Nano Banana Pro and Nano Banana 2, whose Offerings left the Catalog.
describe('the shipped retirement of Nano Banana Pro and Nano Banana 2 (#1471)', () => {
  const shipped = catalog.application.runtime.frontend.retired_generation_models as RetiredGenerationModel[];

  it.each([
    ['nano-banana-pro', 'Nano Banana Pro (高质量)'],
    ['nano-banana-2', 'Nano Banana 2 (新版)'],
  ])('moves a saved %s pick to Nano Banana 3 of Meshy for both picture shapes', (model, from) => {
    for (const capability of ['text-to-image', 'image-to-image']) {
      const offered = catalog.offerings.filter((offering) => offering.enabled && offering.capability === capability);
      expect(offered.some((offering) => offering.model_id === model)).toBe(false);
      expect(retiredModelSwitch(shipped, model, offered)).toEqual({ from, to: 'nano-banana-3', toName: 'Nano Banana 3 (Meshy)' });
    }
  });
});
