// @vitest-environment jsdom

import React from 'react';
import { act, cleanup, render, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { DBNodeRecord } from '@/lib/canvas/node-persistence';
import type { ProductSchema, TaskStateSchema } from '@/lib/product-schema';
import { parseLineage } from '@/lib/workspace/lineage';
import { projectNativeTaskDetail } from '@/lib/workspace/task-projection';
import { blankTile, buildVersionTiles, type VersionTile } from '@/lib/workspace/versions';
import { configureCanvasFrontend, useCanvasStore } from '@/store/canvas-store';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore, type CurrentObject } from '@/store/workspace-store';

vi.hoisted(() => {
  const memory = new Map<string, string>();
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    value: {
      getItem: (key: string) => memory.get(key) ?? null, setItem: (key: string, value: string) => { memory.set(key, value); },
      removeItem: (key: string) => { memory.delete(key); }, clear: () => memory.clear(),
    },
  });
});
const board = vi.hoisted(() => ({
  tiles: [] as unknown[],
  project: {} as Record<string, unknown>,
  saved: [] as Array<{ id: string; data: string }>[],
}));
const application = defaultCatalog.application;

vi.mock('@/components/product-schema-provider', () => {
  const value = { schema: defaultCatalog.application, text: (key: string) => key };
  return { useProductSchema: () => value };
});
vi.mock('@/components/canvas/canvas-board', () => ({ CanvasBoard: () => <div data-testid="board" /> }));
vi.mock('@/components/canvas/canvas-size-notice', () => ({ CanvasSizeNotice: () => null }));
vi.mock('@/components/canvas/canvas-unavailable-pictures', () => ({ CanvasUnavailablePictures: () => null }));
vi.mock('@/components/workspace/canvas-image-actions', () => ({
  BackgroundRemovalDialog: () => null, CanvasImageActionBar: () => null, InpaintDialog: () => null,
}));
vi.mock('@/hooks/use-asset-url-rewriter', () => {
  const value = { proxyAssetUrl: (url: string) => url, previewAssetUrl: (url: string) => url };
  return { useAssetURLRewriter: () => value };
});
vi.mock('@/hooks/use-stage-viewer', () => ({ useStageViewer: () => ({ openStageLightbox: () => {}, current: null }) }));
vi.mock('@/hooks/use-workspace-offerings', () => ({ useWorkspaceOfferings: () => ({ offeringsByCapability: {} }) }));
vi.mock('@/hooks/use-three-views', () => ({ useNodeViews: () => new Map() }));
vi.mock('@/hooks/use-session-versions', () => ({ useSessionVersions: () => ({ tiles: board.tiles, isLoading: false }) }));
vi.mock('@/hooks/use-canvas-artboard', () => {
  const size = { width: 1024, height: 1024 };
  const value = { artboard: { x: 0, y: 0, ...size }, pixels: size, initial: size, settled: true };
  return { useCanvasArtboard: () => value };
});
vi.mock('@/lib/canvas/browser-client', async (original) => ({
  ...(await original<typeof import('@/lib/canvas/browser-client')>()),
  createCanvasBrowserClient: () => ({
    createProject: async () => board.project,
    getProject: async () => board.project,
    replaceNodes: async (_id: string, nodes: DBNodeRecord[]) => {
      board.saved.push(nodes);
      return { ok: true, count: nodes.length };
    },
    updateProject: async () => board.project,
  }),
}));

const view = (task: string): VersionTile => blankTile({
  key: `t:${task}`, taskId: task, domain: 'image', status: 'ready', createdAt: '2026-12-24T10:00:00Z',
  assets: [{ id: `${task}-a`, kind: 'image', url: `/${task}.png` }] as VersionTile['assets'],
});
/** The versions of a chain as the server sends it. */
const chain = (tasks: Array<{ task: string; person?: boolean }>): VersionTile[] => buildVersionTiles({
  schema: defaultCatalog.application as unknown as ProductSchema, tracked: [], sessionId: 's',
  graph: parseLineage({ nodes: tasks.map(({ task, person }) => ({
    id: task, kind: 'task', task_id: task, capability: 'background-removal', created_at: '2026-12-24T10:00:00Z', state: 'SUCCEEDED',
    ...(person ? { started_by_person: true } : {}),
    assets: [{ id: `${task}-a`, role: 'image', media_type: 'image/png', url: `/${task}.png` }],
  })), edges: [] }),
}).tiles;
const object = (task: string, extra: Partial<CurrentObject> = {}): CurrentObject => ({
  taskId: task, kind: 'image', url: `/${task}.png`, assetId: `${task}-a`, sessionId: 's', ...extra,
});
const layers = () => useCanvasStore.getState().getNodes('s');
const layer = (task: string) => layers().find((node) => node.imageUrl === `/${task}.png`);

/** Opens the session's empty board, whose watermark lets the results of this test join it. */
async function open(tiles: VersionTile[], project: Record<string, unknown> = {}) {
  board.tiles = tiles;
  board.project = {
    id: 'p', sessionId: 's', revision: 1, nodes: [], placedResults: ['since:2026-12-24T00:00:00Z'],
    frame: { width: 1024, height: 1024 }, coordinateVersion: application.canvas.defaults.coordinate_version, bgStyle: 'dots', ...project,
  };
  const { WorkspaceCanvasBoard } = await import('@/components/workspace/workspace-canvas-board');
  const rendered = render(<WorkspaceCanvasBoard />);
  await rendered.findByTestId('board');
}

describe('#1427: only a result that joined the board by itself says so', () => {
  beforeEach(() => {
    localStorage.clear();
    board.saved = [];
    configureCanvasFrontend(application.canvas.frontend as unknown as Parameters<typeof configureCanvasFrontend>[0]);
    vi.stubGlobal('Image', class {
      naturalWidth = 512;
      naturalHeight = 512;
      onload: (() => void) | null = null;
      set src(_url: string) { queueMicrotask(() => this.onload?.()); }
    });
    useCanvasStore.setState({
      nodesBySession: {}, selectedNodeIds: [], projectBySession: {}, placedResultsBySession: {}, canvasSizeBySession: {},
      _savedHashBySession: {}, _savedRevisionBySession: {}, _placedDirtyBySession: {}, _canvasSizeDirtyBySession: {},
      _undoStackBySession: {}, _redoStackBySession: {},
    });
    useChatStore.setState({ activeSessionId: 's' });
    useWorkspaceStore.setState({ currentObject: null, trackedTasks: [] });
  });
  afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

  it('marks a finished view the chain brings, and saves the mark with the layer', async () => {
    await open([view('left')]);
    await waitFor(() => expect(layer('left')?.autoJoined).toBe(true));
    await waitFor(() => expect(board.saved.length).toBeGreaterThan(0), { timeout: 5000 });
    expect(JSON.parse(board.saved.at(-1)![0].data)).toMatchObject({ imageUrl: '/left.png', autoJoined: true });
  });

  it('marks a finished result that takes the stage before the chain knows it', async () => {
    await open([]);
    act(() => useWorkspaceStore.getState().setCurrentObject(object('left')));
    await waitFor(() => expect(layer('left')?.autoJoined).toBe(true));
  });

  it('marks the picture a session shows when its board opens for the first time', async () => {
    // The watermark is past the result, so only the first opening can place it.
    await open([view('left')], { created: true, placedResults: ['since:2026-12-25T00:00:00Z'] });
    act(() => useWorkspaceStore.getState().setCurrentObject(object('left', { restored: true })));
    await waitFor(() => expect(layer('left')?.autoJoined).toBe(true));
  });

  it('does not mark a picture the person inserts, nor their 3D screenshot', async () => {
    await open([]);
    act(() => useWorkspaceStore.getState().setCurrentObject(object('left', { placement: 'insert' })));
    await waitFor(() => expect(layer('left')).toBeDefined());
    act(() => useWorkspaceStore.getState().setCurrentObject(object('shot', { captureId: 'c1' })));
    await waitFor(() => expect(layer('shot')).toBeDefined());
    expect(layers().map((node) => node.autoJoined)).toEqual([undefined, undefined]);
  });

  /**
   * #1430: who started a task is the server's to say. Each case leaves this page's task list as that moment really does,
   * then the chain brings the finished picture.
   */
  const known = (taskId: string) => ({ taskId, sessionId: 's', capability: 'background-removal', progressMaximum: 100 });
  const store = () => useWorkspaceStore.getState();
  const start = (taskId: string) => store().registerTask({ ...known(taskId), autoPreview: false });
  it.each<[string, string, () => void]>([
    ['the page that started it still follows it', 'followed', () => start('followed')],
    ['the page was reloaded after it finished', 'reloaded', () => {}],
    ['the person was in another session when it finished', 'away', () => {
      start('away');
      store().applyTaskLive('away', { terminal: true });
      store().forgetEndedTasks();
    }],
    ['another tab started it and this one read it from the running tasks', 'tab', () => store().registerTask({ ...known('tab'), listed: true })],
    ['the person cleared it with X', 'cleared', () => {
      start('cleared');
      store().dismissTask('cleared');
    }],
    // The server answers for a refetch as for its source (person_tasks_1430_test.go); the page only knows a new task.
    ['it is the free refetch of a task they started', 'refetch', () => start('refetch')],
    // The dialog keeps the prepared request; until it is confirmed again no task is registered here.
    ['the answer to its submission was lost', 'unanswered', () => {}],
  ])('does not mark the result of a task the person started when %s', async (_name, task, before) => {
    before();
    await open(chain([{ task, person: true }, { task: 'agent' }]));
    await waitFor(() => expect(layers()).toHaveLength(2));
    const marks = () => [layer(task)?.autoJoined, layer('agent')?.autoJoined];
    // The Agent runs the same capability; its result, like one of an older task no record speaks for, joined by itself.
    expect(marks()).toEqual([undefined, true]);
    // A confirmation answered only now registers the task after its picture has joined: nothing changes.
    act(() => start(task));
    expect(marks()).toEqual([undefined, true]);
  });

  it.each([true, false])('reads who started a result that takes the stage before the chain lists it: person %s', async (person) => {
    await open([]);
    act(() => {
      // After a reload the running task comes back from the server's list and its detail puts the result on the stage.
      store().registerTask({ ...known('cut'), listed: true });
      const detail = projectNativeTaskDetail({
        id: 'cut', state: 'SUCCEEDED', progress: 100, ...(person ? { started_by_person: true } : {}),
        assets: [{ id: 'cut-a', role: 'image', media_type: 'image/png', url: '/cut.png', ordinal: 0 }],
      }, defaultCatalog.application.task_states as unknown as TaskStateSchema[], 100);
      store().applyTaskDetail('cut', detail!, 's');
    });
    await waitFor(() => expect(layer('cut')).toBeDefined());
    expect(layer('cut')?.autoJoined).toBe(person ? undefined : true);
  });

  it('believes the task detail when the chain could not read who started the task', async () => {
    start('cut');
    const detail = projectNativeTaskDetail({
      id: 'cut', state: 'SUCCEEDED', progress: 100, started_by_person: true,
      assets: [{ id: 'cut-a', role: 'image', media_type: 'image/png', url: '/cut.png', ordinal: 0 }],
    }, defaultCatalog.application.task_states as unknown as TaskStateSchema[], 100);
    store().applyTaskDetail('cut', detail!, 's');
    await open(chain([{ task: 'cut' }]));
    await waitFor(() => expect(layer('cut')).toBeDefined());
    expect(layer('cut')?.autoJoined).toBeUndefined();
  });

  it('marks the picture a first opening restores even when the person made it: it may be old', async () => {
    await open(chain([{ task: 'cut', person: true }]), { created: true, placedResults: ['since:2026-12-25T00:00:00Z'] });
    act(() => store().setCurrentObject(object('cut', { restored: true })));
    await waitFor(() => expect(layer('cut')?.autoJoined).toBe(true));
  });

  it('makes a joined picture the person’s own when they insert it, without a second layer', async () => {
    await open([view('left')]);
    await waitFor(() => expect(layer('left')?.autoJoined).toBe(true));
    act(() => useWorkspaceStore.getState().setCurrentObject(object('left', { placement: 'view' })));
    expect(layer('left')?.autoJoined).toBe(true);
    act(() => useWorkspaceStore.getState().setCurrentObject(object('left', { placement: 'insert' })));
    await waitFor(() => expect(layer('left')?.autoJoined).toBeUndefined());
    expect(layers()).toHaveLength(1);
  });
});
