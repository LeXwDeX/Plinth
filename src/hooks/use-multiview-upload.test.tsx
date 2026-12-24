// @vitest-environment jsdom
import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import type { OfferingWire } from '@/lib/agent-offerings';

import { useMultiviewUpload } from './use-multiview-upload';

const views = ['front', 'left', 'back', 'right'].map((value) => ({ value, label: value }));
const offering = (modelId: string, multiview?: object) => ({
  model_id: modelId, model_name: modelId.toUpperCase(), available: true, parameters: [], ...(multiview ? { multiview } : {}),
}) as unknown as OfferingWire;
const offerings = { 'image-to-3d': [
  offering('rodin', { mode: 'marked', views: [...views, { value: 'unknown', label: 'unknown' }], min_items: 1, max_items: 5, default_views: ['front', 'left', 'back', 'right', 'unknown'] }),
  offering('tripo', { mode: 'labelled', views, required_view: 'front', min_items: 2, max_items: 4 }),
  offering('single'),
] };
const pictures = ['/a', '/b'];

afterEach(cleanup);

describe('useMultiviewUpload (#1392)', () => {
  it('uses the model chosen on the panel for these pictures only, and never touches the picked one', () => {
    const view = renderHook(({ picked, images }) => useMultiviewUpload(offerings, picked, images, false), { initialProps: { picked: 'single', images: pictures } });
    expect(view.result.current).toMatchObject({ offered: true, open: false, target: { offering: { model_id: 'tripo' } } });
    expect(view.result.current.targets.map((item) => item.offering.model_id)).toEqual(['rodin', 'tripo']);
    act(() => view.result.current.toggle());
    act(() => view.result.current.chooseModel('rodin'));
    expect(view.result.current).toMatchObject({ open: true, target: { offering: { model_id: 'rodin' } }, note: { locked: 'SINGLE', model: 'RODIN' } });
    // Other pictures close the panel and drop the choice; so does closing it.
    view.rerender({ picked: 'single', images: ['/a', '/c'] });
    expect(view.result.current).toMatchObject({ open: false, target: { offering: { model_id: 'tripo' } } });
    view.rerender({ picked: 'single', images: pictures });
    act(() => view.result.current.close());
    act(() => view.result.current.toggle());
    expect(view.result.current).toMatchObject({ open: true, target: { offering: { model_id: 'tripo' } } });
  });

  it('is offered up to five pictures even when the target takes four, and starts from the picked model', () => {
    const five = ['/1', '/2', '/3', '/4', '/5'];
    const view = renderHook(({ images }) => useMultiviewUpload(offerings, 'tripo', images, false), { initialProps: { images: five } });
    expect(view.result.current).toMatchObject({ offered: true, note: null, target: { offering: { model_id: 'tripo' } } });
    view.rerender({ images: [...five, '/6'] });
    expect(view.result.current.offered).toBe(false);
    view.rerender({ images: ['/1'] });
    expect(view.result.current.offered).toBe(false);
  });
});
