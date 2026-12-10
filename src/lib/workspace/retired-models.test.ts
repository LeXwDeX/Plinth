import { describe, expect, it } from 'vitest';

import catalog from '../../../internal/catalog/default_catalog.json';
import { retiredModelSwitch, type RetiredGenerationModel } from './retired-models';

const retired: RetiredGenerationModel[] = [
  { provider_id: 'meshy', model_id: 'meshy-7', model_name: 'Meshy 7', successor_model_id: 'meshy-7.1' },
];
const choices = [
  { model_id: 'meshy-7.1', model_name: 'Meshy 7.1' },
  { model_id: 'meshy-t2.5', model_name: 'Meshy T2.5 智能拓扑' },
];

describe('retiredModelSwitch (#329)', () => {
  it('moves a retired model to its offered successor and names both', () => {
    expect(retiredModelSwitch(retired, 'meshy-7', choices)).toEqual({ from: 'Meshy 7', to: 'meshy-7.1', toName: 'Meshy 7.1' });
  });

  it('leaves an offered or unknown model alone', () => {
    expect(retiredModelSwitch(retired, 'meshy-7.1', choices)).toBeNull();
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
    const offered = [{ model_id: 'gemini-nano-banana-3', model_name: 'Nano Banana 3 (最新)' }, { model_id: 'meshy-7.1', model_name: 'Meshy 7.1' }];
    expect(retiredModelSwitch(shipped, 'gemini-3-pro-image', offered)).toEqual({
      from: 'Gemini 3 Pro (高质量)', to: 'gemini-nano-banana-3', toName: 'Nano Banana 3 (最新)',
    });
    // Until Nano Banana 3 is offered (its connection has no address) nothing moves and nothing is picked silently.
    expect(retiredModelSwitch(shipped, 'gemini-3-pro-image', [{ model_id: 'meshy-7.1', model_name: 'Meshy 7.1' }])).toBeNull();
  });
});
