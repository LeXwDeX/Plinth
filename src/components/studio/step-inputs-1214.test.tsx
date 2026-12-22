// @vitest-environment jsdom
import React from 'react';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import catalog from '../../../internal/catalog/default_catalog.json';
import { ImageResultCard, ModelResultCard } from '@/components/chat/result-card';
import { ObjectDetails } from '@/components/studio/object-details';
import { StepInputs, StepInputsContext } from '@/components/studio/step-inputs';
import { TaskStatusCards } from '@/components/studio/task-status-cards';
import { VersionStrip } from '@/components/studio/version-strip';
import type { LineageInput } from '@/lib/workspace/lineage';
import { blankTile, type VersionTile } from '@/lib/workspace/versions';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

const chain = vi.hoisted(() => ({ tiles: [] as unknown[], inputs: new Map<string, unknown>() }));
const words = (catalog.application as { content: { messages: Record<string, string> } }).content.messages;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: catalog.application, text: (key: string) => words[key] ?? '' }) }));
vi.mock('@/hooks/use-asset-url-rewriter', () => ({ useAssetURLRewriter: () => ({ proxyAssetUrl: (url: string) => url, previewAssetUrl: (url: string) => url }) }));
vi.mock('@/hooks/use-session-versions', async (original) => ({
  ...(await original<typeof import('@/hooks/use-session-versions')>()),
  useSessionVersions: () => ({ tiles: chain.tiles, inputs: chain.inputs, byTask: new Map([['mdl1', 'n:mdl1']]), byCapture: new Map() }),
}));
vi.mock('@/hooks/use-image-size', () => ({ useImageSize: () => null }));
vi.mock('@/hooks/use-session-pick', () => ({ useSessionPick: () => ({ pick: null }) }));

const board: LineageInput = { assetId: 'layer', taskId: '', source: 'upload', fromBoard: true, url: '/api/v1/assets/layer' };
const plain: LineageInput = { assetId: 'a1', taskId: 'img1', source: 'task', fromBoard: false, url: '/api/v1/tasks/img1/assets/a1' };
const uploads = (count: number): LineageInput[] => Array.from({ length: count }, (_, index) => ({ assetId: `u${index}`, taskId: '', source: 'upload', fromBoard: false, url: `/api/v1/assets/u${index}` }));
const inChat = (inputs: Record<string, LineageInput[]>, node: React.ReactNode) => render(<StepInputsContext.Provider value={new Map(Object.entries(inputs))}>{node}</StepInputsContext.Provider>);
const model = () => blankTile({ key: 'n:mdl1', taskId: 'mdl1', taskIds: ['mdl1'], domain: 'model', status: 'ready', version: 1,
  assets: [{ id: 'm', kind: 'model', url: '/api/v1/tasks/mdl1/assets/m', role: 'model', variant: '', mediaType: 'model/gltf-binary', ordinal: 0 }] });

beforeEach(() => {
  chain.tiles = []; chain.inputs = new Map();
  useChatStore.setState({ activeSessionId: 's', messagesBySession: { s: [
    { id: 'm1', role: 'assistant', content: '', createdAt: 1, attachments: [{ handle: '@img4', kind: 'image', role: 'generated', taskId: 'img1', assetId: 'a1', url: plain.url }] },
  ] } as never });
  useWorkspaceStore.setState({ trackedTasks: [], currentObject: null });
});
afterEach(cleanup);

describe('#1214: which picture a submitted step used', () => {
  it('a model result shows the board picture with its thumbnail and 来自画板, never 上传', () => {
    inChat({ mdl1: [board] }, <ModelResultCard taskId="mdl1" result={null} cover={null} sessionId="s" />);
    const input = screen.getByTestId('step-input');
    expect(input.dataset.board).toBe('true');
    expect(within(input).getByRole('img').getAttribute('src')).toBe(board.url);
    expect(within(input).getByRole('img').getAttribute('alt')).toBe('用到的图：来自画板');
    expect(within(input).getByTestId('step-input-board').textContent).toBe('来自画板');
    expect(input.textContent).not.toContain('上传');
  });

  it('an image result shows the handle of a picture of the chat and no board mark', () => {
    inChat({ img9: [plain] }, <ImageResultCard candidates={[{ image: { url: '/api/v1/tasks/img9/assets/x', taskId: 'img9' }, index: 0 }]} sessionId="s" onPreview={() => undefined} labelPrefix="生成图片" />);
    expect(screen.getByTestId('step-input-handle').textContent).toBe('@img4');
    expect(screen.getByTestId('step-input-source').textContent).toBe('对话里的图');
    expect(screen.queryByTestId('step-input-board')).toBeNull();
  });

  it('a step still running shows it already, and a step with no known picture shows nothing', () => {
    const running = (taskId: string): TrackedTask => ({ taskId, sessionId: 's', capability: 'image-to-3d', prompt: '', state: 'RUNNING', progress: 5, progressMaximum: 100,
      terminal: false, failure: null, liveError: '', assets: [], downloadables: [], resources: [], resourcesPending: false, notFound: false, updatedAt: Date.now() });
    useWorkspaceStore.setState({ trackedTasks: [running('mdl1'), running('old')] });
    inChat({ mdl1: [board] }, <TaskStatusCards part="running" />);
    expect(screen.getAllByTestId('chat-task-progress')).toHaveLength(2);
    expect(screen.getAllByTestId('step-inputs')).toHaveLength(1);
    expect(screen.getByTestId('step-input-board')).toBeTruthy();
  });

  it('the details list it; a screenshot of the model does not borrow the model\'s picture', () => {
    chain.tiles = [model()]; chain.inputs = new Map([['mdl1', [board]]]);
    const object = { kind: 'model' as const, taskId: 'mdl1', assetId: 'm', url: '/api/v1/tasks/mdl1/assets/m', sessionId: 's' };
    const { rerender } = render(<ObjectDetails object={object as never} />);
    expect(within(screen.getByTestId('inspector-details')).getByTestId('step-input-board').textContent).toBe('来自画板');
    rerender(<ObjectDetails object={{ ...object, kind: 'image', captureId: 'c1' } as never} />);
    expect(screen.queryByTestId('step-inputs')).toBeNull();
  });

  it('folds many pictures behind +N, which a press opens in place', () => {
    render(<StepInputs inputs={uploads(7)} />);
    expect(screen.getAllByTestId('step-input')).toHaveLength(3);
    const more = screen.getByRole('button', { name: '再显示 4 张用到的图' });
    expect(more.textContent).toBe('+4');
    fireEvent.click(more);
    expect(screen.getAllByTestId('step-input')).toHaveLength(7);
    expect(screen.queryByTestId('step-inputs-more')).toBeNull();
    cleanup();
    render(<StepInputs inputs={uploads(4)} />);
    expect(screen.getAllByTestId('step-input')).toHaveLength(4);
  });
});

describe('#1214: the version strip', () => {
  const strip = (inputs?: VersionTile['inputs']) => { chain.tiles = [{ ...model(), ...(inputs ? { inputs } : {}) }]; return render(<VersionStrip />); };

  it('shows the picture before a version that has no source version, as a button that opens the list', async () => {
    strip([board]);
    const trigger = screen.getByRole('button', { name: '用到的图：来自画板' });
    expect(within(trigger).getByTestId('version-input-thumb').querySelector('img')?.getAttribute('src')).toBe(board.url);
    expect(within(trigger).getByTestId('version-input-board').textContent).toBe('来自画板');
    fireEvent.click(trigger);
    expect(within(await screen.findByTestId('version-inputs-list')).getAllByTestId('step-input')).toHaveLength(1);
    // Looking at it changes nothing: neither the current object nor the board (#681).
    expect(useWorkspaceStore.getState().currentObject).toBeNull();
  });

  it('shows a placeholder for a picture that fails to load (#1264)', () => {
    strip([board, plain]);
    const [broken, fine] = screen.getAllByTestId('version-input-thumb');
    fireEvent.error(broken.querySelector('img')!);
    expect(broken.dataset.state).toBe('placeholder');
    expect(broken.querySelector('img')).toBeNull();
    expect(broken.querySelector('svg')).toBeTruthy();
    expect(fine.querySelector('img')?.getAttribute('src')).toBe(plain.url);
    // What the picture is stays readable.
    expect(screen.getByTestId('version-input-board').textContent).toBe('来自画板');
  });

  it('names the uploaded source on the link, unless the picture below already says it came from the board (#1264)', () => {
    const picture = (id: string) => [{ id, kind: 'image' as const, url: `/api/v1/assets/${id}`, role: 'image', variant: '', mediaType: 'image/png', ordinal: 0 }];
    const parent = { key: 'u:layer', known: true, kind: 'source_asset' as const, evidence: 'recorded' as const, link: 'crop' as const, step: '' };
    const layer = blankTile({ key: 'u:layer', taskId: 'upload:layer', taskIds: ['upload:layer'], domain: 'image', status: 'ready', origin: 'upload', assets: picture('layer'), createdAt: '2026-01-01T00:01:00Z' });
    const between = { ...model(), createdAt: '2026-01-01T00:02:00Z' };
    const child = blankTile({ key: 'u:crop', taskId: 'upload:crop', taskIds: ['upload:crop'], domain: 'image', status: 'ready', origin: 'upload', operation: 'crop', assets: picture('crop'), parents: [parent], createdAt: '2026-01-01T00:03:00Z' });
    for (const inputs of [undefined, [{ ...board, fromBoard: false }]]) {
      chain.tiles = [layer, between, { ...child, inputs }];
      render(<VersionStrip />);
      expect(screen.getByTestId('version-link-source').textContent).toBe('上传');
      cleanup();
    }
    chain.tiles = [layer, between, { ...child, inputs: [board] }];
    render(<VersionStrip />);
    expect(screen.queryByTestId('version-link-source')).toBeNull();
    expect(screen.getByTestId('version-input-board').textContent).toBe('来自画板');
  });

  it('leaves the bare 上传 of a board picture out of a link with several sources, and keeps the other names (#1264)', () => {
    const upload = (id: string) => blankTile({ key: `u:${id}`, taskId: `upload:${id}`, taskIds: [`upload:${id}`], domain: 'image', status: 'ready', origin: 'upload',
      assets: [{ id, kind: 'image', url: `/api/v1/assets/${id}`, role: 'image', variant: '', mediaType: 'image/png', ordinal: 0 }], createdAt: '2026-01-01T00:01:00Z' });
    const parents = ['layer', 'u0'].map((id) => ({ key: `u:${id}`, known: true, kind: 'source_asset' as const, evidence: 'recorded' as const, link: 'to_model' as const, step: '' }));
    const names = (inputs: LineageInput[]) => {
      chain.tiles = [upload('layer'), upload('u0'), { ...model(), parents, inputs, createdAt: '2026-01-01T00:03:00Z' }];
      render(<VersionStrip />);
      const result = screen.queryAllByTestId('version-source-name').map((name) => name.textContent);
      expect(screen.getByTestId('version-sources').dataset.count).toBe('2');
      cleanup();
      return result;
    };
    expect(names([board, ...uploads(1)])).toEqual(['上传']);
    expect(names([board, { ...uploads(1)[0], fromBoard: true }])).toEqual([]);
    expect(names([{ ...board, fromBoard: false }, ...uploads(1)])).toEqual(['上传', '上传']);
    // A picture that is also in the chat keeps its handle.
    useChatStore.setState({ activeSessionId: 's', messagesBySession: { s: [
      { id: 'm1', role: 'user', content: '', createdAt: 1, attachments: [{ handle: '@img5', kind: 'image', role: 'upload', assetId: 'layer', url: board.url }] },
    ] } as never });
    expect(names([board, ...uploads(1)])).toEqual(['@img5', '上传']);
  });

  it('keeps the name of a screenshot or a crop taken from the board (#1264)', () => {
    const assets = [{ id: 'layer', kind: 'image' as const, url: board.url, role: 'image', variant: '', mediaType: 'image/png', ordinal: 0 }];
    const between = { ...model(), createdAt: '2026-01-01T00:02:00Z' };
    for (const [source, input, name] of [
      [{ key: 'c:shot', taskId: 'mdl0', origin: 'capture', captureId: 'shot', version: 3 }, 'capture', '2D v3'],
      [{ key: 'u:layer', taskId: 'upload:layer', taskIds: ['upload:layer'], origin: 'upload', operation: 'crop' }, 'crop', '裁图'],
    ] as const) {
      const parent = { key: source.key, known: true, kind: 'source_asset' as const, evidence: 'recorded' as const, link: 'to_model' as const, step: '' };
      chain.tiles = [
        blankTile({ ...source, taskIds: 'taskIds' in source ? [...source.taskIds] : [], domain: 'image', status: 'ready', assets, createdAt: '2026-01-01T00:01:00Z' }),
        between,
        { ...model(), key: 'n:mdl2', taskId: 'mdl2', taskIds: ['mdl2'], version: 2, parents: [parent], inputs: [{ ...board, source: input }], createdAt: '2026-01-01T00:03:00Z' },
      ];
      render(<VersionStrip />);
      expect(screen.getByTestId('version-link-source').textContent).toBe(name);
      expect(screen.getByTestId('version-input-board').textContent).toBe('来自画板');
      cleanup();
    }
  });

  it('marks no board for other pictures, counts the rest, and shows nothing for old rows', () => {
    strip([plain]);
    expect(screen.getByTestId('version-inputs').textContent).toBe('@img4');
    expect(screen.queryByTestId('version-input-board')).toBeNull();
    cleanup();
    strip(uploads(5));
    expect(screen.getAllByTestId('version-input-thumb')).toHaveLength(2);
    expect(screen.getByTestId('version-inputs-more').textContent).toBe('+3');
    cleanup();
    strip();
    expect(screen.queryByTestId('version-inputs')).toBeNull();
  });
});
