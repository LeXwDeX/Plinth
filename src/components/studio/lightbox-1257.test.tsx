// @vitest-environment jsdom

import React from 'react';
import { act, cleanup, createEvent, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ProductSchema } from '@/lib/product-schema';
import { useStudioStore } from '@/store/studio-store';
import { Lightbox } from './lightbox';

const schema = defaultCatalog.application as unknown as ProductSchema;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema }) }));
vi.mock('@/hooks/use-object-actions', () => ({ useObjectActions: () => ({ openOnStage: vi.fn() }) }));
vi.mock('@/hooks/use-session-pick', () => ({ useSessionPick: () => ({ pick: null, busy: false, choose: vi.fn() }) }));
vi.mock('@/hooks/use-session-versions', () => ({ useSessionVersions: () => ({ tiles: [], byTask: new Map() }) }));

let now = 1000;
beforeEach(() => {
  now = 1000;
  // jsdom has no PointerEvent; without it the press carries no button.
  vi.stubGlobal('PointerEvent', MouseEvent);
  vi.spyOn(performance, 'now').mockImplementation(() => now);
  HTMLElement.prototype.setPointerCapture = vi.fn();
  HTMLElement.prototype.hasPointerCapture = vi.fn(() => false);
  render(<Lightbox />);
  act(() => useStudioStore.getState().openLightbox([{ key: 'a', url: '/api/v1/tasks/t1/assets/i1', label: '@img1' }]));
});
afterEach(() => {
  act(() => useStudioStore.getState().closeLightbox());
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const backdrop = () => screen.getByTestId('lightbox-image').parentElement!;
const press = () => {
  fireEvent.pointerDown(backdrop(), { button: 0, pointerId: 1 });
  fireEvent.pointerUp(backdrop(), { button: 0, pointerId: 1 });
};

// #1257: a thumbnail opens the large view on its first click, so the second press of a double click lands on the backdrop.
it('stays open and unzoomed when the double click that opened it ends on the backdrop', () => {
  now += 150;
  press();
  fireEvent.doubleClick(backdrop());
  expect(useStudioStore.getState().lightbox).not.toBeNull();
  expect(screen.getByTestId('lightbox-image').style.transform).toContain('scale(1)');
});

/** One press as a browser reports it: the box captures the pointer, so the release and the click name the box. */
const click = (on: Element, at = { clientX: 0, clientY: 0 }) => {
  fireEvent.pointerDown(on, { button: 0, pointerId: 1, ...at });
  fireEvent.pointerUp(backdrop(), { button: 0, pointerId: 1, ...at });
  fireEvent.click(backdrop(), { detail: 1, ...at });
};
const scale = () => screen.getByTestId('lightbox-image').style.transform;

// #1272: only the backdrop closes; before, a click on the picture closed too and a double click never got to zoom.
it('stays open on a click on the picture and zooms in and out with double clicks', () => {
  now += 1000;
  const image = screen.getByTestId('lightbox-image');
  for (const zoomed of ['scale(2.5)', 'scale(1)']) {
    click(image);
    expect(useStudioStore.getState().lightbox).not.toBeNull();
    click(image);
    fireEvent.doubleClick(backdrop());
    expect(scale()).toContain(zoomed);
  }
  press();
  expect(useStudioStore.getState().lightbox).toBeNull();
});

// #1284: the second click of a slow double click on a thumbnail lands on the large view its first click opened.
describe('second click of the thumbnail that opened it (#1284)', () => {
  const run = vi.fn();
  const inside = { clientX: 20, clientY: 20 };
  beforeEach(() => {
    run.mockClear();
    act(() => useStudioStore.getState().openLightbox([{ key: 'a', url: '/api/v1/tasks/t1/assets/i1', label: '@img1' }], 0,
      { until: now + 250, area: { left: 10, right: 60, top: 10, bottom: 60 }, run }));
  });

  it.each(['picture', 'backdrop'])('is handed back once when it lands on the %s', (place) => {
    now += 100;
    click(place === 'picture' ? screen.getByTestId('lightbox-image') : backdrop(), inside);
    expect(run).toHaveBeenCalledTimes(1);
  });

  it('is an ordinary click after the time of a double click', () => {
    now += 260;
    click(screen.getByTestId('lightbox-image'), inside);
    expect(run).not.toHaveBeenCalled();
    expect(useStudioStore.getState().lightbox).not.toBeNull();
  });

  it.each(['pointerMove', 'pointerCancel'] as const)('is not handed back when the press turns into a drag or is cancelled (%s)', (end) => {
    now += 100;
    const picture = screen.getByTestId('lightbox-image');
    fireEvent.pointerDown(picture, { button: 0, pointerId: 1, ...inside });
    fireEvent[end](picture, { pointerId: 1, clientX: 40, clientY: 20 });
    // Back where it was pressed: the way there still made it a drag.
    fireEvent.pointerUp(picture, { button: 0, pointerId: 1, ...inside });
    fireEvent.click(picture, { detail: 1, ...inside });
    expect(run).not.toHaveBeenCalled();
    expect(useStudioStore.getState().lightbox).not.toBeNull();
  });

  it('is handed back when a finger drifts within the tap', () => {
    now += 100;
    const picture = screen.getByTestId('lightbox-image');
    fireEvent.pointerDown(picture, { button: 0, pointerId: 1, ...inside });
    const move = createEvent.pointerMove(picture, { pointerId: 1, clientX: 25, clientY: 25 });
    // The MouseEvent that stands in for PointerEvent here has no pointer type.
    Object.defineProperty(move, 'pointerType', { value: 'touch' });
    fireEvent(picture, move);
    fireEvent.pointerUp(picture, { button: 0, pointerId: 1, clientX: 25, clientY: 25 });
    fireEvent.click(picture, { detail: 1, clientX: 25, clientY: 25 });
    expect(run).toHaveBeenCalledTimes(1);
  });

  it('is an ordinary click away from the thumbnail, and on a button', () => {
    now += 100;
    click(screen.getByTestId('lightbox-image'), { clientX: 200, clientY: 200 });
    const close = screen.getByTestId('lightbox-close');
    fireEvent.pointerDown(close, { button: 0, pointerId: 1, ...inside });
    fireEvent.click(close, { detail: 1, ...inside });
    expect(run).not.toHaveBeenCalled();
    expect(useStudioStore.getState().lightbox).toBeNull();
  });
});

it('closes on a later click on the backdrop', () => {
  now += 150;
  press();
  now += 1000;
  press();
  expect(useStudioStore.getState().lightbox).toBeNull();
});
