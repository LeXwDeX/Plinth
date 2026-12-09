// @vitest-environment jsdom

import React, { createRef } from 'react';
import { act, cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { ImageUpload } from '@/components/form/image-upload';
import { WindowDropLayer } from '@/components/studio/window-drop-layer';
import { notePageDragEnd, registerBoardDropTarget, registerChatDropTarget } from '@/lib/workspace/window-drop';

// #1027: the picture field answers outside files only on a page that has no studio shell either, and the layer shows a
// receiver that will refuse the drop as unavailable (a weaker look than one that takes it).
const messages = (defaultCatalog.application as { content: { messages: Record<string, string> } }).content.messages;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => messages[key] ?? '' }) }));
vi.mock('sonner', () => ({ toast: { error: vi.fn(), info: vi.fn(), message: vi.fn() } }));

const png = new File(['x'], 'a.png', { type: 'image/png' });
const files = () => ({ dataTransfer: { files: [png], types: ['Files'] } });
const cleanups: Array<() => void> = [];

beforeEach(() => { vi.stubGlobal('React', React); });
afterEach(() => { cleanup(); cleanups.splice(0).forEach((undo) => undo()); notePageDragEnd(); document.body.innerHTML = ''; });

describe('a picture field on a page with no studio shell (#1027)', () => {
  it('does not take a picture of the page dragged over it, and takes outside files again once that drag ended', () => {
    const image = document.createElement('img');
    document.body.appendChild(image);
    const view = render(<ImageUpload onUpload={() => {}} />);
    const trigger = view.container.querySelector('button[type="button"]') as HTMLElement;
    fireEvent.dragStart(image);
    expect(fireEvent.dragOver(trigger, files())).toBe(true);
    expect(trigger.className).not.toContain('bg-primary/10');
    expect(fireEvent.drop(trigger, files())).toBe(true);
    fireEvent.dragEnd(image);
    expect(fireEvent.dragOver(trigger, files())).toBe(false);
  });
});

describe('the layer marks a receiver that will refuse the drop (#1027)', () => {
  const state = (intent: string) => {
    cleanups.push(registerChatDropTarget({ locked: false, accept: vi.fn() }), registerBoardDropTarget({ accept: vi.fn() }));
    render(<><div data-drop-intent={intent} data-testid="receiver" /><WindowDropLayer chatSlot={createRef<HTMLElement>()} /></>);
    act(() => { fireEvent.dragOver(document.querySelector('[data-testid="receiver"]')!, files()); });
    return document.querySelector('[data-testid="window-drop-intent-outline"]')?.getAttribute('data-state');
  };

  it('an intent that takes the drop is emphasised', () => {
    expect(state('ui.studio.window_drop.field_intent')).toBe('available');
  });

  it.each(['ui.studio.window_drop.field_disabled_intent', 'ui.studio.window_drop.locked', 'ui.studio.window_drop.no_session'])('%s is shown as unavailable', (intent) => {
    expect(state(intent)).toBe('unavailable');
  });
});
