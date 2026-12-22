// @vitest-environment jsdom

import React from 'react';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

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

it('closes on a later click on the backdrop', () => {
  now += 150;
  press();
  now += 1000;
  press();
  expect(useStudioStore.getState().lightbox).toBeNull();
});
