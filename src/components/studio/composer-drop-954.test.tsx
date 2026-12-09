// @vitest-environment jsdom
import React from 'react';
import { cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { Composer, type ComposerProps } from '@/components/studio/composer';
import type { ProductSchema } from '@/lib/product-schema';
import { CANVAS_ITEM_MIME } from '@/lib/workspace/canvas-drag';
import { NO_SESSION_DROP_TOAST_ID, registerModelDropTarget } from '@/lib/workspace/window-drop';
import { useChatStore } from '@/store/chat-store';
import { useSessionContextStore } from '@/store/session-context-store';

// #954: the composer is a local receiver of the window-wide drop. It takes pictures only, reports what it cannot take
// (a 3D file or a PDF used to reach the picture check as a failing attachment), and answers a drop while locked.
const schema = { ...(defaultCatalog.application as unknown as ProductSchema) };
const toastError = vi.hoisted(() => vi.fn());

vi.mock('sonner', () => ({ toast: { error: toastError, info: vi.fn(), message: vi.fn() } }));
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema }) }));
vi.mock('@/hooks/use-auth', () => ({ useAuth: () => ({ user: { id: 'owner' } }) }));
vi.mock('@/hooks/use-session-harness', () => ({ useSessionHarness: () => ({ view: null, busy: false, error: null }) }));
vi.mock('@/components/workspace/harness-summary', () => ({ HarnessSummary: () => null }));
vi.mock('@/components/result/result-card-parts', () => ({ openResultDetail: vi.fn() }));
vi.mock('@/components/ui/hint-tooltip', () => ({ HintTooltip: ({ children }: { children: React.ReactNode }) => <>{children}</> }));
// The settings dialog is portaled out of the composer's box but stays in its React tree (#1012).
vi.mock('@/components/studio/composer-settings', async () => {
  const { createPortal } = await import('react-dom');
  return { ComposerSettings: () => createPortal(<div data-testid="portaled-settings" />, document.body) };
});
vi.mock('@/components/studio/model-picker', () => ({ GenerationModelNotice: () => null }));
vi.mock('@/components/studio/chat-model-picker', () => ({ ChatModelNotice: () => null }));

const noop = () => undefined;
const onFiles = vi.fn();
const props: ComposerProps = {
  value: '', onChange: noop, onSend: noop, onStop: noop, streaming: false, locked: false, canSend: true,
  chip: null, onDeselectChip: noop, images: [], onRemoveImage: noop, pinnedImage: null, onUnpin: noop,
  acceptedImages: undefined, onFiles, onPasteImages: noop, editing: false, onCancelEdit: noop, sendCredits: null, mentions: [],
  params: {} as ComposerProps['params'],
  skill: { sessionId: 's1', catalog: null, effective: null, selectedId: null, unavailable: false, loading: false, failed: false, disabled: false, onSelect: noop, onCreated: noop },
};
const png = new File(['x'], 'a.png', { type: 'image/png' });
const glb = new File(['x'], 'model.glb', { type: '' });
const pdf = new File(['x'], 'paper.pdf', { type: 'application/pdf' });
const fbx = new File(['x'], 'rig.fbx', { type: '' });
const importModels = vi.fn();

function drop(view: ReturnType<typeof render>, files: File[], types = ['Files']) {
  const event = new Event('drop', { bubbles: true, cancelable: true });
  Object.defineProperty(event, 'dataTransfer', { value: { types, files, getData: () => '' } });
  view.getByTestId('studio-composer').dispatchEvent(event);
  return event;
}

beforeEach(() => {
  vi.stubGlobal('React', React);
  useChatStore.setState({ activeSessionId: 's1', streamingBuffers: {} });
  useSessionContextStore.setState({ context: {}, compacting: {} });
  onFiles.mockClear(); toastError.mockClear(); importModels.mockClear();
  forgetImport = registerModelDropTarget({ accept: importModels });
});
let forgetImport = () => undefined as void;
afterEach(() => { forgetImport(); cleanup(); useChatStore.setState({ activeSessionId: null, streamingBuffers: {} }); });

describe('composer as a receiver of the window-wide drop (#954)', () => {
  it('#1012: a drop a receiver inside already took (the settings dialog picture field, through the portal) attaches nothing', () => {
    const view = render(<Composer {...props} />);
    const event = new Event('drop', { bubbles: true, cancelable: true });
    Object.defineProperty(event, 'dataTransfer', { value: { types: ['Files'], files: [png], getData: () => '' } });
    event.preventDefault();
    view.getByTestId('studio-composer').dispatchEvent(event);
    expect(onFiles).not.toHaveBeenCalled();
    expect(toastError).not.toHaveBeenCalled();
  });

  it('#1012: a drag or drop on the portaled settings dialog outside any picture field is not the composer\'s', () => {
    const view = render(<Composer {...props} />);
    const settings = view.getByTestId('portaled-settings');
    const over = new Event('dragover', { bubbles: true, cancelable: true });
    Object.defineProperty(over, 'dataTransfer', { value: { types: ['Files'], files: [png], getData: () => '' } });
    settings.dispatchEvent(over);
    expect(over.defaultPrevented).toBe(false);
    expect(view.queryByTestId('composer-drop-hint')).toBeNull();
    const event = new Event('drop', { bubbles: true, cancelable: true });
    Object.defineProperty(event, 'dataTransfer', { value: { types: ['Files'], files: [png], getData: () => '' } });
    settings.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(false);
    expect(onFiles).not.toHaveBeenCalled();
  });

  it('#1012: the expanded editor, portaled too, is still the composer\'s own box: a drop on it attaches', async () => {
    const view = render(<Composer {...props} />);
    fireEvent.click(view.getByRole('button', { name: '展开编辑' }));
    const dialog = await view.findByRole('dialog');
    const input = dialog.querySelector('textarea')!;
    const over = new Event('dragover', { bubbles: true, cancelable: true });
    Object.defineProperty(over, 'dataTransfer', { value: { types: ['Files'], files: [png], getData: () => '' } });
    input.dispatchEvent(over);
    expect(over.defaultPrevented).toBe(true);
    const event = new Event('drop', { bubbles: true, cancelable: true });
    Object.defineProperty(event, 'dataTransfer', { value: { types: ['Files'], files: [png], getData: () => '' } });
    input.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(true);
    expect(onFiles).toHaveBeenCalledWith([png]);
  });

  it('attaches the pictures of a drop and takes the event', () => {
    const view = render(<Composer {...props} />);
    const event = drop(view, [png]);
    expect(event.defaultPrevented).toBe(true);
    expect(onFiles).toHaveBeenCalledWith([png]);
    expect(toastError).not.toHaveBeenCalled();
  });

  it('a 3D file is not an attachment: only the picture of a mixed drop is attached, the model is imported and the rest is reported (#955)', () => {
    const view = render(<Composer {...props} />);
    drop(view, [png, glb, pdf]);
    expect(onFiles).toHaveBeenCalledTimes(1);
    expect(onFiles).toHaveBeenCalledWith([png]);
    expect(importModels).toHaveBeenCalledWith([glb]);
    expect(toastError).toHaveBeenCalledTimes(1);
    expect(toastError.mock.calls[0][0]).toContain('paper.pdf');
    expect(toastError.mock.calls[0][0]).not.toContain('model.glb');
  });

  it('#955: a 3D file dropped on the input is handed to the import with no picture-check error, and the event is taken', () => {
    const view = render(<Composer {...props} />);
    const event = drop(view, [glb]);
    expect(event.defaultPrevented).toBe(true);
    expect(importModels).toHaveBeenCalledWith([glb]);
    expect(onFiles).not.toHaveBeenCalled();
    expect(toastError).not.toHaveBeenCalled();
  });

  it('#955: while the composer is locked a 3D file is still imported (the import is not the composer\'s), and a picture is refused as before', () => {
    const view = render(<Composer {...props} locked />);
    drop(view, [glb]);
    expect(importModels).toHaveBeenCalledWith([glb]);
    expect(toastError).not.toHaveBeenCalled();
    drop(view, [png, glb]);
    expect(onFiles).not.toHaveBeenCalled();
    expect(toastError).toHaveBeenCalledWith(schema.content.messages['ui.studio.window_drop.locked']);
  });

  it('#955: a format the Schema does not list (.fbx) is reported with the formats and the ceiling, and nothing is imported', () => {
    const view = render(<Composer {...props} />);
    drop(view, [fbx]);
    expect(importModels).not.toHaveBeenCalled();
    expect(onFiles).not.toHaveBeenCalled();
    const said = toastError.mock.calls[0][0] as string;
    expect(said).toContain('rig.fbx');
    expect(said).toContain('GLB');
    expect(said).toContain('104.85 MB');
  });

  it('a drop of only non-pictures attaches nothing, reports it, and still takes the event', () => {
    const view = render(<Composer {...props} />);
    const event = drop(view, [pdf]);
    expect(event.defaultPrevented).toBe(true);
    expect(onFiles).not.toHaveBeenCalled();
    expect(toastError).toHaveBeenCalledTimes(1);
  });

  it('while locked a dropped file is taken (not opened) and the person is told it was not added', () => {
    const view = render(<Composer {...props} locked />);
    const event = drop(view, [png]);
    expect(event.defaultPrevented).toBe(true);
    expect(onFiles).not.toHaveBeenCalled();
    expect(toastError).toHaveBeenCalledWith(schema.content.messages['ui.studio.window_drop.locked']);
  });

  it('while locked a drop of only non-pictures reports them as not pictures, not as locked', () => {
    const view = render(<Composer {...props} locked />);
    drop(view, [pdf]);
    expect(onFiles).not.toHaveBeenCalled();
    expect(toastError).toHaveBeenCalledTimes(1);
    expect(toastError.mock.calls[0][0]).toContain('paper.pdf');
  });

  it('with no open session a dropped picture is taken and the person is told to open a session', () => {
    useChatStore.setState({ activeSessionId: null });
    const view = render(<Composer {...props} />);
    const event = drop(view, [png]);
    expect(event.defaultPrevented).toBe(true);
    expect(onFiles).not.toHaveBeenCalled();
    expect(toastError).toHaveBeenCalledWith(schema.content.messages['ui.studio.window_drop.no_session'], { id: NO_SESSION_DROP_TOAST_ID });
  });

  it('a result card dropped while locked is still taken silently, as before', () => {
    const view = render(<Composer {...props} locked />);
    const event = drop(view, [], [CANVAS_ITEM_MIME]);
    expect(event.defaultPrevented).toBe(true);
    expect(toastError).not.toHaveBeenCalled();
  });
});
