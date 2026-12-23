// @vitest-environment jsdom

import React from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { SWRConfig } from 'swr';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import catalog from '../../../internal/catalog/default_catalog.json';
import { useCanvasStore, type CanvasNode } from '@/store/canvas-store';
import { useChatStore } from '@/store/chat-store';
import { resetProjectStore, useProjectStore } from '@/store/project-store';

const mock = vi.hoisted(() => {
  // The canvas store persists to localStorage; this environment has none.
  const memory = new Map<string, string>();
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: { getItem: (key: string) => memory.get(key) ?? null, setItem: (key: string, value: string) => { memory.set(key, value); }, removeItem: (key: string) => { memory.delete(key); } },
  });
  return { list: vi.fn(), promote: vi.fn() };
});
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: catalog.application }) }));
vi.mock('@/lib/chat/browser-client', () => ({ createChatBrowserClient: () => ({ listUnavailableCanvasLayers: mock.list }) }));
vi.mock('@/lib/projects/browser-client', () => ({ createProjectBrowserClient: () => ({ promoteAsset: mock.promote }) }));
import { CanvasUnavailablePictures } from './canvas-unavailable-pictures';

const messages = catalog.application.content.messages as Record<string, string>;
const node = (id: string, extra: Partial<CanvasNode> = {}): CanvasNode => ({
  id, type: 'image', imageUrl: `/api/v1/tasks/task-${id}/assets/asset-${id}`, taskId: `task-${id}`, x: 0, y: 0, width: 10, height: 10, zIndex: 1, ...extra,
});
const show = () => render(<SWRConfig value={{ provider: () => new Map() }}><CanvasUnavailablePictures sessionId="s" /></SWRConfig>);
const layers = () => useCanvasStore.getState().nodesBySession.s.map((item) => item.id);
function open(projectId: string, nodes: CanvasNode[]) {
  useChatStore.setState({ sessions: [{ id: 's', title: 's', projectId }] as never });
  useCanvasStore.setState({ nodesBySession: { s: nodes }, _savedRevisionBySession: { s: 1 } });
}

beforeEach(() => { mock.list.mockReset(); mock.promote.mockReset(); resetProjectStore(); });
afterEach(cleanup);

describe('CanvasUnavailablePictures (#1300)', () => {
  it('shows nothing while every picture reaches the Agent, or when the read fails', async () => {
    open('prj', [node('a')]);
    mock.list.mockResolvedValue([]);
    const first = show();
    await waitFor(() => expect(mock.list).toHaveBeenCalledWith('s'));
    expect(screen.queryByTestId('canvas-unavailable-pictures')).toBeNull();
    first.unmount();
    mock.list.mockRejectedValue(new Error('offline'));
    show();
    await waitFor(() => expect(mock.list).toHaveBeenCalledTimes(2));
    expect(screen.queryByTestId('canvas-unavailable-pictures')).toBeNull();
  });

  it('puts the picture back in the project in one step and reads the board again', async () => {
    open('prj', [node('a'), node('b')]);
    mock.list.mockResolvedValueOnce(['b']).mockResolvedValue([]);
    mock.promote.mockResolvedValue({ id: 'asset' });
    show();
    await screen.findByTestId('canvas-unavailable-pictures');
    expect(screen.getAllByTestId('canvas-unavailable-picture')).toHaveLength(1);
    expect(screen.getByTestId('canvas-unavailable-pictures').textContent).toContain(messages['ui.canvas.unavailable.title'].replace('{count}', '1'));
    fireEvent.click(screen.getByTestId('canvas-unavailable-join'));
    fireEvent.change(await screen.findByTestId('promote-asset-name'), { target: { value: 'Role B' } });
    fireEvent.click(screen.getByTestId('promote-asset-confirm'));
    await waitFor(() => expect(screen.queryByTestId('canvas-unavailable-pictures')).toBeNull());
    expect(mock.promote).toHaveBeenCalledWith('prj', expect.objectContaining({ source: { task_id: 'task-b', asset_id: 'asset-b' }, name: 'Role B' }));
    expect(layers()).toEqual(['a', 'b']);
  });

  it('takes the picture off the board, which the person can undo; a locked layer is not removed', async () => {
    open('', [node('a'), node('b', { locked: true })]);
    mock.list.mockResolvedValue(['a', 'b']);
    show();
    await screen.findByTestId('canvas-unavailable-pictures');
    expect(screen.queryByTestId('canvas-unavailable-join')).toBeNull();
    expect(screen.getByTestId('canvas-unavailable-pictures').textContent).toContain(messages['ui.canvas.unavailable.no_project']);
    expect(screen.getAllByTestId('canvas-unavailable-remove')).toHaveLength(1);
    fireEvent.click(screen.getByTestId('canvas-unavailable-remove'));
    expect(layers()).toEqual(['b']);
    act(() => { useCanvasStore.getState().undo('s'); });
    expect(layers()).toEqual(['a', 'b']);
  });

  it('stays closed once dismissed, until another picture joins the list', async () => {
    open('prj', [node('a'), node('b')]);
    mock.list.mockResolvedValueOnce(['a']).mockResolvedValue(['a', 'b']);
    const first = show();
    fireEvent.click(await screen.findByTestId('canvas-unavailable-dismiss'));
    expect(screen.queryByTestId('canvas-unavailable-pictures')).toBeNull();
    // The board unmounts while a 3D model is on the stage; coming back does not show the notice again.
    first.unmount();
    mock.list.mockResolvedValueOnce(['a']);
    show();
    await waitFor(() => expect(mock.list).toHaveBeenCalledTimes(2));
    await act(async () => { await Promise.resolve(); });
    expect(screen.queryByTestId('canvas-unavailable-pictures')).toBeNull();
    act(() => { useCanvasStore.setState({ _savedRevisionBySession: { s: 2 } }); });
    await screen.findByTestId('canvas-unavailable-pictures');
  });

  it('comes back when a dismissed picture was usable again and is then lost again', async () => {
    open('prj', [node('c')]);
    mock.list.mockResolvedValueOnce(['c']).mockResolvedValueOnce([]).mockResolvedValue(['c']);
    show();
    fireEvent.click(await screen.findByTestId('canvas-unavailable-dismiss'));
    act(() => { useProjectStore.getState().notePicturesChanged(); });
    await waitFor(() => expect(mock.list).toHaveBeenCalledTimes(2));
    await act(async () => { await Promise.resolve(); });
    expect(screen.queryByTestId('canvas-unavailable-pictures')).toBeNull();
    act(() => { useProjectStore.getState().notePicturesChanged(); });
    await screen.findByTestId('canvas-unavailable-pictures');
  });

  it('stays closed when the answer about an older board arrives after it was dismissed', async () => {
    let answer: (ids: string[]) => void = () => undefined;
    open('prj', [node('d'), node('e')]);
    mock.list.mockReturnValueOnce(new Promise((resolve) => { answer = resolve; })).mockResolvedValue(['d', 'e']);
    show();
    await waitFor(() => expect(mock.list).toHaveBeenCalledTimes(1));
    act(() => { useCanvasStore.setState({ _savedRevisionBySession: { s: 2 } }); });
    fireEvent.click(await screen.findByTestId('canvas-unavailable-dismiss'));
    await act(async () => { answer(['d']); });
    act(() => { useCanvasStore.setState({ nodesBySession: { s: [node('d'), node('e', { x: 5 })] } }); });
    expect(screen.queryByTestId('canvas-unavailable-pictures')).toBeNull();
  });
});
