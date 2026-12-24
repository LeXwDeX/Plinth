// @vitest-environment jsdom

import React from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { AssetListDetail, AssetListSummary } from '@/lib/asset-lists/client';
import type { ProductSchema } from '@/lib/product-schema';
import { toast } from 'sonner';
import { useCanvasStore } from '@/store/canvas-store';
import { useComposerReferenceStore } from '@/store/composer-reference-store';
import { useProjectStore } from '@/store/project-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore } from '@/store/workspace-store';
import { imagesToPlace } from '@/lib/workspace/canvas-placement';
import { ProjectPanel } from './project-panel';

const schema = defaultCatalog.application as unknown as ProductSchema;
const messages = schema.content.messages;
const runVersion = '2026-11-18T01:00:00.123456789Z';
const toastMock = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }));
vi.mock('sonner', () => ({ toast: toastMock }));
const mock = vi.hoisted(() => {
  const getStyleGuide = vi.fn();
  const setStyleGuide = vi.fn();
  const getConventions = vi.fn();
  const setConventions = vi.fn();
  const listAssets = vi.fn();
  const deleteAsset = vi.fn();
  const promoteAsset = vi.fn();
  return {
    activeProjectId: 'prj_1' as string | null,
    activeProject: { id: 'prj_1', name: 'Star Harbor', createdAt: '', updatedAt: '' } as { id: string; name: string; createdAt: string; updatedAt: string } | null,
    guide: {
      projectId: 'prj_1', enabled: true, text: 'warm ink', palette: ['#ffffff'],
      references: [{ input_asset_id: 'style-1' }], updatedAt: 'u',
    },
    conventions: { projectId: 'prj_1', brief: { purpose: 'character' }, texts: { naming: 'hero_' }, updatedAt: 'u' },
    assets: [{
      id: 'a1', projectId: 'prj_1', kind: 'character', name: 'Role A', description: 'red coat',
      images: [{ task_id: 't1', asset_id: 'i1' }], models: [], createdAt: 'c', updatedAt: 'u',
    }],
    getStyleGuide, setStyleGuide, getConventions, setConventions, listAssets, deleteAsset, promoteAsset,
    client: { getStyleGuide, setStyleGuide, getConventions, setConventions, listAssets, deleteAsset, promoteAsset },
  };
});

const chat = vi.hoisted(() => ({ sessionId: 's1', messages: [] as object[] }));
/** One finished assistant message with one picture of a task. */
const pictureMessage = (id: string, assetId: string, handle: string) => ({
  id, role: 'assistant', content: 'done', createdAt: 1,
  images: [{ url: `/api/v1/tasks/t1/assets/${assetId}` }],
  attachments: [{ handle, kind: 'image', role: 'generated', taskId: 't1', assetId, imageSlot: 1 }],
});

const assetLists = vi.hoisted(() => {
  const listProjectLists = vi.fn();
  const getList = vi.fn();
  const decide = vi.fn();
  const controlRun = vi.fn();
  const skipItem = vi.fn();
  const listSessionLists = vi.fn();
  return {
    listProjectLists, getList, decide, controlRun, skipItem, listSessionLists,
    client: { listProjectLists, getList, decide, controlRun, skipItem, listSessionLists },
  };
});
vi.mock('@/lib/asset-lists/client', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/asset-lists/client')>();
  return { ...actual, assetListClient: () => assetLists.client };
});

vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema }) }));
vi.mock('@/hooks/use-asset-url-rewriter', () => ({ useAssetURLRewriter: () => ({ previewAssetUrl: (url: string) => url }) }));
vi.mock('@/hooks/use-projects', () => ({
  useProjects: () => ({
    projects: mock.activeProject ? [mock.activeProject] : [],
    loaded: true, loading: false, failed: false,
    activeProjectId: mock.activeProjectId, activeProject: mock.activeProject,
    client: mock.client,
  }),
}));
vi.mock('@/hooks/use-style-lock', () => ({
  useStyleLock: () => ({
    lock: { enabled: true, text: 'session ink', references: ['upload-9'], source: 'session' },
    busy: false, failed: false, saveError: null, refresh: vi.fn(), save: vi.fn(),
  }),
}));
vi.mock('@/lib/chat/browser-client', () => ({ createChatBrowserClient: () => ({}) }));
vi.mock('@/store/chat-store', () => {
  const state = () => ({ activeSessionId: chat.sessionId, messagesBySession: { s1: chat.messages } });
  return { useChatStore: Object.assign((selector: (value: object) => unknown) => selector(state()), { getState: state }) };
});
vi.mock('@/hooks/use-workspace-offerings', () => ({ useWorkspaceOfferings: () => ({ offeringsByCapability: {} }) }));

afterEach(cleanup);
beforeEach(() => {
  chat.sessionId = 's1';
  chat.messages = [pictureMessage('m1', 'i1', '@img1')];
  useStudioStore.setState({ lightbox: null });
  useWorkspaceStore.setState({ currentObject: null });
  mock.activeProjectId = 'prj_1';
  mock.activeProject = { id: 'prj_1', name: 'Star Harbor', createdAt: '', updatedAt: '' };
  mock.getStyleGuide.mockResolvedValue(mock.guide);
  mock.getConventions.mockResolvedValue(mock.conventions);
  mock.listAssets.mockResolvedValue(mock.assets);
  mock.setStyleGuide.mockResolvedValue(mock.guide);
  mock.setConventions.mockResolvedValue(mock.conventions);
  mock.deleteAsset.mockResolvedValue(undefined);
  mock.promoteAsset.mockResolvedValue({ ...mock.assets[0], id: 'a2', name: 'Role B' });
  assetLists.listProjectLists.mockResolvedValue([]);
  assetLists.getList.mockRejectedValue(new Error('unexpected list read'));
  assetLists.decide.mockResolvedValue({});
  assetLists.controlRun.mockResolvedValue({
    status: 'paused',
    pause_reason: 'user',
    version: runVersion,
    item_counts: { todo: 1, working: 0, review: 0, accepted: 0, returned: 0, failed: 0, skipped: 0 },
  });
  assetLists.skipItem.mockResolvedValue({});
  assetLists.listSessionLists.mockResolvedValue([]);
  for (const fn of [mock.getStyleGuide, mock.setStyleGuide, mock.getConventions, mock.setConventions, mock.listAssets, mock.deleteAsset, mock.promoteAsset, assetLists.listProjectLists, assetLists.getList, assetLists.decide, assetLists.controlRun, assetLists.skipItem, assetLists.listSessionLists]) fn.mockClear();
  toastMock.success.mockClear();
  toastMock.error.mockClear();
});

function listSummary(overrides: Partial<AssetListSummary> = {}): AssetListSummary {
  return {
    id: 'list_1',
    project_id: 'prj_1',
    title: 'Hero set',
    status: 'draft',
    effective_status: 'draft',
    item_count: 1,
    planned_step_count: 1,
    planned_model3d_step_count: 0,
    expires_at: '2026-11-25T00:00:00Z',
    created_at: '2026-11-18T00:00:00Z',
    updated_at: '2026-11-18T00:00:00Z',
    ...overrides,
  };
}

function listDetail(overrides: Partial<AssetListDetail> = {}): AssetListDetail {
  return {
    ...listSummary(),
    version: 1,
    brief: {},
    items: [],
    ...overrides,
  };
}

describe('project panel', () => {
  it('asks for a project when the session is unassigned', () => {
    mock.activeProjectId = null;
    mock.activeProject = null;
    render(<ProjectPanel sessionId="s1" />);
    expect(screen.getByTestId('project-panel-empty').textContent).toBe(messages['ui.project.no_project_hint']);
  });

  // #668: the free-form convention texts show their declared label, not the field name.
  it('labels the convention texts with the Schema copy instead of the field names', async () => {
    render(<ProjectPanel sessionId="s1" />);
    const input = await screen.findByTestId('project-conventions-text-naming');
    const label = input.closest('label')?.textContent ?? '';
    expect(label).toContain(messages['ui.project.convention.naming']);
    expect(label).not.toMatch(/naming/);
    for (const name of ['pipeline', 'coordinates']) {
      const text = screen.getByTestId(`project-conventions-text-${name}`).closest('label')?.textContent ?? '';
      expect(text).toContain(messages[`ui.project.convention.${name}`]);
      expect(text).not.toContain(name);
    }
  });

  // #670: the button after a failed read reads the project again, so it says retry, not save.
  it('offers a retry, not a save, after the project failed to load', async () => {
    mock.getStyleGuide.mockRejectedValueOnce(new Error('offline'));
    render(<ProjectPanel sessionId="s1" />);
    const alert = await screen.findByRole('alert');
    const button = alert.querySelector('button');
    expect(button?.textContent).toBe(messages['ui.project.retry']);
    expect(button?.textContent).not.toBe(messages['ui.project.save']);
    fireEvent.click(button!);
    await waitFor(() => expect(mock.getStyleGuide).toHaveBeenCalledTimes(2));
  });

  // #670: one project asset reads in the singular ("1 asset", not "1 assets").
  it('counts a single project asset with the singular copy', async () => {
    const localization = schema.localization as { active_locale?: string };
    const previousLocale = localization.active_locale;
    const previousOne = messages['ui.project.asset_count_one'];
    localization.active_locale = 'en';
    (messages as Record<string, string>)['ui.project.asset_count_one'] = '{count} asset';
    try {
      render(<ProjectPanel sessionId="s1" />);
      await screen.findByTestId('project-asset-a1');
      const section = screen.getByTestId('project-assets-section');
      expect(section.textContent).toContain('1 asset');
      expect(section.textContent).not.toContain(messages['ui.project.asset_count'].replace('{count}', '1'));
    } finally {
      localization.active_locale = previousLocale;
      (messages as Record<string, string>)['ui.project.asset_count_one'] = previousOne;
    }
  });

  // The palette counter belongs to the palette; the reference line counts references.
  it('counts palette colours on the palette row and references on the reference row', async () => {
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-style-text');
    const maxPalette = (schema as unknown as { project: { style_guide: { maximum_palette_colors: number; maximum_references: number } } }).project.style_guide;
    expect(screen.getByTestId('project-style-palette-count').textContent).toBe(`1/${maxPalette.maximum_palette_colors}`);
    expect(screen.getByTestId('project-style-reference-count').textContent).toBe(`1/${maxPalette.maximum_references}`);
  });

  it('loads the style guide, conventions and assets and saves only a changed guide', async () => {
    render(<ProjectPanel sessionId="s1" />);
    const textarea = await screen.findByTestId('project-style-text') as HTMLTextAreaElement;
    expect(textarea.value).toBe('warm ink');
    expect((screen.getByTestId('project-style-save') as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByTestId('project-asset-a1').textContent).toContain('Role A');
    expect((screen.getByTestId('project-conventions-text-naming') as HTMLInputElement).value).toBe('hero_');
    fireEvent.change(textarea, { target: { value: 'cool ink' } });
    fireEvent.click(screen.getByTestId('project-style-save'));
    await waitFor(() => expect(mock.setStyleGuide).toHaveBeenCalledWith('prj_1', expect.objectContaining({ text: 'cool ink', enabled: true })));
  });

  it('confirms an asset deletion before sending it', async () => {
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-asset-a1');
    fireEvent.click(screen.getByTestId('project-asset-delete-a1'));
    expect(mock.deleteAsset).not.toHaveBeenCalled();
    expect(screen.getByTestId('project-asset-delete-confirm-a1')).toBeTruthy();
    fireEvent.click(screen.getByTestId('project-asset-delete-confirm-button-a1'));
    await waitFor(() => expect(mock.deleteAsset).toHaveBeenCalledWith('prj_1', 'a1'));
  });

  it('promotes a finished session picture only after the dialog confirms', async () => {
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-promote-picture-1');
    fireEvent.click(screen.getByTestId('project-promote-picture-1'));
    expect(mock.promoteAsset).not.toHaveBeenCalled();
    fireEvent.change(screen.getByTestId('promote-asset-name'), { target: { value: 'Role B' } });
    fireEvent.click(screen.getByTestId('promote-asset-confirm'));
    await waitFor(() => expect(mock.promoteAsset).toHaveBeenCalledWith('prj_1', expect.objectContaining({
      source: { task_id: 't1', asset_id: 'i1' }, kind: 'character', name: 'Role B',
    })));
  });

  it('promotes the session style lock into the project guide after confirmation', async () => {
    render(<ProjectPanel sessionId="s1" />);
    await waitFor(() => expect((screen.getByTestId('project-promote-style') as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByTestId('project-promote-style'));
    expect(mock.setStyleGuide).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId('project-promote-style-confirm'));
    await waitFor(() => expect(mock.setStyleGuide).toHaveBeenCalledWith('prj_1', expect.objectContaining({
      enabled: true, text: 'session ink', references: [{ input_asset_id: 'upload-9' }],
      palette: ['#ffffff'],
    })));
  });

  it('does not promote the style lock before the project guide is loaded', async () => {
    let resolveGuide!: (value: typeof mock.guide) => void;
    mock.getStyleGuide.mockReturnValue(new Promise((resolve) => { resolveGuide = resolve; }));
    render(<ProjectPanel sessionId="s1" />);
    const button = screen.getByTestId('project-promote-style') as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    fireEvent.click(button);
    expect(screen.queryByTestId('project-promote-style-confirm-dialog')).toBeNull();
    expect(mock.setStyleGuide).not.toHaveBeenCalled();

    await act(async () => { resolveGuide(mock.guide); });
    await waitFor(() => expect((screen.getByTestId('project-promote-style') as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByTestId('project-promote-style'));
    fireEvent.click(screen.getByTestId('project-promote-style-confirm'));
    await waitFor(() => expect(mock.setStyleGuide).toHaveBeenCalledWith('prj_1', expect.objectContaining({
      palette: ['#ffffff'],
    })));
  });

  it('reports the server reason when a guide save fails', async () => {
    mock.setStyleGuide.mockRejectedValue(new Error('风格说明不能超过 2000 个字符。'));
    render(<ProjectPanel sessionId="s1" />);
    const textarea = await screen.findByTestId('project-style-text') as HTMLTextAreaElement;
    fireEvent.change(textarea, { target: { value: 'cool ink' } });
    fireEvent.click(screen.getByTestId('project-style-save'));
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('风格说明不能超过 2000 个字符。'));
    expect(toast.error).not.toHaveBeenCalledWith(messages['ui.project.load_failed']);
  });

  it('shows the asset list section and its empty state', async () => {
    render(<ProjectPanel sessionId="s1" />);
    expect(screen.getByTestId('project-asset-lists-section')).toBeTruthy();
    await waitFor(() => expect(screen.getByTestId('project-asset-lists-empty').textContent).toBe(messages['ui.asset_list.empty']));
  });

  it('shows a draft list as a card with its decisions', async () => {
    assetLists.listProjectLists.mockResolvedValue([listSummary({ id: 'list_draft' })]);
    assetLists.getList.mockResolvedValue(listDetail({ id: 'list_draft' }));
    render(<ProjectPanel sessionId="s1" />);
    const card = await screen.findByTestId('asset-list-card');
    expect(card.getAttribute('data-variant')).toBe('panel');
    expect(screen.getByTestId('asset-list-confirm')).toBeTruthy();
    expect(screen.getByTestId('asset-list-reject')).toBeTruthy();
    expect(screen.queryByTestId('project-asset-lists-empty')).toBeNull();
  });

  it('shows a confirmed list\'s run and sends its controls from the panel card', async () => {
    const run = {
      status: 'running',
      pause_reason: '',
      version: runVersion,
      item_counts: { todo: 1, working: 1, review: 0, accepted: 0, returned: 0, failed: 0, skipped: 0 },
    };
    assetLists.listProjectLists.mockResolvedValue([
      listSummary({ id: 'list_confirmed', status: 'confirmed', effective_status: 'confirmed', run }),
    ]);
    assetLists.getList.mockResolvedValue(listDetail({
      id: 'list_confirmed', status: 'confirmed', effective_status: 'confirmed', version: 2, run,
    }));
    render(<ProjectPanel sessionId="s1" />);

    const card = await screen.findByTestId('asset-list-card');
    expect(card.textContent).toContain(messages['ui.asset_list.run_running']);
    expect(screen.getByTestId('asset-list-run-progress')).toBeTruthy();

    fireEvent.click(screen.getByTestId('asset-list-run-pause'));
    await waitFor(() => expect(assetLists.controlRun).toHaveBeenCalledWith(
      'prj_1', 'list_confirmed', 'pause', runVersion,
    ));
    // The run change re-reads the project list and the card's own detail.
    await waitFor(() => expect(assetLists.listProjectLists).toHaveBeenCalledTimes(2));
  });

  it('shows a decided or expired list as a light row', async () => {
    const states = schema.asset_list?.states ?? [];
    assetLists.listProjectLists.mockResolvedValue([
      listSummary({ id: 'list_rejected', title: 'Rejected set', status: 'rejected', effective_status: 'rejected' }),
      listSummary({ id: 'list_expired', title: 'Expired set', status: 'confirmed', effective_status: 'expired' }),
    ]);
    render(<ProjectPanel sessionId="s1" />);
    const rejected = await screen.findByTestId('project-asset-list-list_rejected');
    expect(rejected.textContent).toContain('Rejected set');
    expect(rejected.textContent).toContain(states.find((state) => state.id === 'rejected')?.label);
    const expired = screen.getByTestId('project-asset-list-list_expired');
    expect(expired.textContent).toContain('Expired set');
    expect(expired.textContent).toContain(messages['ui.asset_list.expired']);
    expect(screen.queryByTestId('asset-list-card')).toBeNull();
  });

  it('keeps the other sections when the list read fails', async () => {
    assetLists.listProjectLists.mockRejectedValue(new Error('offline'));
    render(<ProjectPanel sessionId="s1" />);
    const failed = await screen.findByTestId('project-asset-lists-failed');
    expect(failed.textContent).toContain(messages['ui.asset_list.load_failed']);
    expect(screen.getByTestId('project-asset-a1').textContent).toContain('Role A');
    assetLists.listProjectLists.mockResolvedValue([]);
    fireEvent.click(failed.querySelector('button')!);
    await screen.findByTestId('project-asset-lists-empty');
    expect(mock.listAssets).toHaveBeenCalledTimes(1);
  });
});

// #1385: every part of the project is read and shown on its own.
describe('project panel with a part that cannot be read (#1385)', () => {
  const offline = () => Promise.reject(new Error('offline'));

  it.each([
    ['guide', 'project-style-text', mock.getStyleGuide, mock.getConventions, 'ui.project.style_section'],
    ['conventions', 'project-conventions-brief', mock.getConventions, mock.getStyleGuide, 'ui.project.conventions_section'],
  ] as const)('shows the pictures while the %s fails, and reads only that part again', async (part, field, broken, other, section) => {
    broken.mockImplementationOnce(offline);
    render(<ProjectPanel sessionId="s1" />);
    const alert = await screen.findByTestId(`project-${part}-failed`);
    expect(alert.textContent).toContain(messages['ui.project.load_failed']);
    expect(screen.getAllByRole('alert')).toHaveLength(1);
    expect((await screen.findByTestId('project-asset-a1')).textContent).toContain('Role A');
    expect(screen.queryByTestId(field)).toBeNull(); // not an empty form that looks like an empty project
    const retry = alert.querySelector('button')!;
    expect(retry.getAttribute('aria-label')).toBe(`${messages['ui.project.retry']} ${messages[section]}`);
    fireEvent.click(retry);
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());
    expect(screen.getByTestId(field)).toBeTruthy();
    expect(broken).toHaveBeenCalledTimes(2);
    expect(other).toHaveBeenCalledTimes(1);
    expect(mock.listAssets).toHaveBeenCalledTimes(1);
  });

  it('does not call the project empty when its pictures cannot be read', async () => {
    mock.listAssets.mockImplementationOnce(offline);
    render(<ProjectPanel sessionId="s1" />);
    const alert = await screen.findByTestId('project-assets-failed');
    const section = screen.getByTestId('project-assets-section');
    expect(section.textContent).not.toContain(messages['ui.project.asset_empty']);
    expect(section.textContent).not.toContain(messages['ui.project.asset_count'].replace('{count}', '0'));
    // A draft typed meanwhile survives the retry of the pictures.
    fireEvent.change(await screen.findByTestId('project-style-text'), { target: { value: 'unsaved words' } });
    fireEvent.click(alert.querySelector('button')!);
    await screen.findByTestId('project-asset-a1');
    expect((screen.getByTestId('project-style-text') as HTMLTextAreaElement).value).toBe('unsaved words');
  });

  const promoteFirstPicture = () => {
    fireEvent.click(screen.getByTestId('project-promote-picture-1'));
    fireEvent.change(screen.getByTestId('promote-asset-name'), { target: { value: 'Role B' } });
    fireEvent.click(screen.getByTestId('promote-asset-confirm'));
  };
  const roleB = { ...mock.assets[0], id: 'a2', name: 'Role B' };

  it('shows a picture promoted while the asset list could not be read', async () => {
    mock.listAssets.mockImplementationOnce(offline);
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-assets-failed');
    mock.listAssets.mockResolvedValue([roleB, ...mock.assets]);
    promoteFirstPicture();
    await screen.findByTestId('project-asset-a2');
    expect(screen.getByTestId('project-asset-a1')).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(mock.listAssets).toHaveBeenCalledTimes(2);
  });

  it('shows a picture promoted before the first asset list answers, whatever order the answers come in', async () => {
    let answer: (assets: unknown[]) => void = () => undefined;
    mock.listAssets.mockReturnValueOnce(new Promise((resolve) => { answer = resolve; })).mockResolvedValue([roleB, ...mock.assets]);
    render(<ProjectPanel sessionId="s1" />);
    promoteFirstPicture();
    await screen.findByTestId('project-asset-a2');
    await act(async () => { answer([...mock.assets]); });
    expect(screen.getByTestId('project-asset-a2')).toBeTruthy();
  });

  it('does not hide a promoted picture when the read after it fails and the first asset list answers last', async () => {
    let answer: (assets: unknown[]) => void = () => undefined;
    mock.listAssets.mockReturnValueOnce(new Promise((resolve) => { answer = resolve; }))
      .mockImplementationOnce(offline)
      .mockResolvedValue([roleB, ...mock.assets]);
    render(<ProjectPanel sessionId="s1" />);
    promoteFirstPicture();
    await screen.findByTestId('project-assets-failed');
    await act(async () => { answer([...mock.assets]); });
    await screen.findByTestId('project-asset-a2');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  /** Opens the panel with one running list, types drafts, then pauses the list, which reads the lists and assets again. */
  const pauseListWithDrafts = async () => {
    const run = {
      status: 'running' as const, pause_reason: '' as const, version: runVersion,
      item_counts: { todo: 1, working: 1, review: 0, accepted: 0, returned: 0, failed: 0, skipped: 0 },
    };
    const confirmed = { id: 'list_confirmed', status: 'confirmed' as const, effective_status: 'confirmed' as const, run };
    assetLists.listProjectLists.mockResolvedValue([listSummary(confirmed)]);
    assetLists.getList.mockResolvedValue(listDetail({ ...confirmed, version: 2 }));
    render(<ProjectPanel sessionId="s1" />);
    const pause = await screen.findByTestId('asset-list-run-pause');
    await screen.findByTestId('project-asset-a1');
    fireEvent.change(screen.getByTestId('project-style-text'), { target: { value: 'unsaved words' } });
    fireEvent.change(screen.getByTestId('project-conventions-text-naming'), { target: { value: 'unsaved_' } });
    fireEvent.click(pause);
    await waitFor(() => expect(mock.listAssets).toHaveBeenCalledTimes(2));
  };

  it('keeps the unsaved drafts when an asset list changes', async () => {
    await pauseListWithDrafts();
    await act(async () => undefined);
    expect(assetLists.listProjectLists).toHaveBeenCalledTimes(2);
    expect((screen.getByTestId('project-style-text') as HTMLTextAreaElement).value).toBe('unsaved words');
    expect((screen.getByTestId('project-conventions-text-naming') as HTMLInputElement).value).toBe('unsaved_');
    expect(mock.getStyleGuide).toHaveBeenCalledTimes(1);
    expect(mock.getConventions).toHaveBeenCalledTimes(1);
  });

  it('does not bring back a deleted asset when a list asked for before the deletion answers after it', async () => {
    let answer: (assets: unknown[]) => void = () => undefined;
    mock.listAssets.mockResolvedValueOnce(mock.assets)
      .mockReturnValueOnce(new Promise((resolve) => { answer = resolve; }))
      .mockResolvedValue([]);
    await pauseListWithDrafts();
    fireEvent.click(screen.getByTestId('project-asset-delete-a1'));
    fireEvent.click(screen.getByTestId('project-asset-delete-confirm-button-a1'));
    await waitFor(() => expect(screen.queryByTestId('project-asset-a1')).toBeNull());
    await act(async () => { answer([...mock.assets]); });
    expect(screen.queryByTestId('project-asset-a1')).toBeNull();
    expect(mock.listAssets).toHaveBeenCalledTimes(3);
  });

  it('shows what was read before a slower part answers', async () => {
    mock.getStyleGuide.mockReturnValueOnce(new Promise(() => undefined));
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-asset-a1');
  });

  it('says once that the project cannot be read, and reads all of it again', async () => {
    for (const read of [mock.getStyleGuide, mock.getConventions, mock.listAssets]) read.mockImplementationOnce(offline);
    render(<ProjectPanel sessionId="s1" />);
    const alert = await screen.findByTestId('project-failed');
    expect(alert.textContent).toContain(messages['ui.project.load_failed']);
    expect(screen.getAllByRole('alert')).toHaveLength(1);
    expect(screen.getByTestId('project-assets-section').textContent).not.toContain(messages['ui.project.asset_empty']);
    fireEvent.click(alert.querySelector('button')!);
    await screen.findByTestId('project-asset-a1');
    expect(screen.queryByRole('alert')).toBeNull();
    expect((screen.getByTestId('project-style-text') as HTMLTextAreaElement).value).toBe('warm ink');
  });

  it('never writes an answer of the project shown before into the one shown now', async () => {
    mock.listAssets.mockImplementationOnce(offline);
    const view = render(<ProjectPanel sessionId="s1" />);
    const alert = await screen.findByTestId('project-assets-failed');
    let answer: (assets: unknown[]) => void = () => undefined;
    mock.listAssets.mockReturnValueOnce(new Promise((resolve) => { answer = resolve; }));
    fireEvent.click(alert.querySelector('button')!);
    mock.activeProjectId = 'prj_2';
    mock.activeProject = { id: 'prj_2', name: 'Harbor Two', createdAt: '', updatedAt: '' };
    mock.getStyleGuide.mockImplementationOnce(offline);
    mock.listAssets.mockResolvedValue([{ ...mock.assets[0], id: 'b1', projectId: 'prj_2', name: 'Role of two' }]);
    view.rerender(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-asset-b1');
    await screen.findByTestId('project-guide-failed');
    expect(document.body.textContent).not.toContain('warm ink'); // nor does the other project's guide stay
    await act(async () => { answer([...mock.assets]); });
    expect(screen.queryByTestId('project-asset-a1')).toBeNull();
    expect(screen.getByTestId('project-asset-b1')).toBeTruthy();
  });
});

// #1257: a thumbnail shows the whole picture, says which picture of the chat it is, and opens large.
describe('project panel pictures (#1257)', () => {
  const cells = () => screen.getAllByTestId('project-session-picture');

  it('shows each session picture with its chat handle, the newest one of a picture sent again', async () => {
    chat.messages = [
      pictureMessage('m1', 'i1', '@img1'),
      pictureMessage('m2', 'i2', '@img4'),
      { id: 'm3', role: 'user', content: '', createdAt: 2, attachments: [{ handle: '@img7', kind: 'image', role: 'reference', taskId: 't1', assetId: 'i1' }] },
    ];
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-asset-a1');
    expect(cells().map((cell) => cell.querySelector('[data-testid="project-picture-handle"]')?.textContent)).toEqual(['@img7', '@img4']);
  });

  it('shows no handle and makes up no number for a picture without one', async () => {
    chat.messages = [pictureMessage('m1', 'i1', '')];
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-asset-a1');
    const [cell] = cells();
    expect(cell.querySelector('[data-testid="project-picture-handle"]')).toBeNull();
    expect(cell.textContent).toBe('');
    expect(cell.querySelector('img')?.getAttribute('alt')).toBe(messages['ui.project.session_images']);
    fireEvent.click(screen.getByTestId('project-promote-picture-1'));
    expect(screen.getByTestId('promote-asset-source').textContent).toBe(messages['ui.project.promotion_source']);
  });

  it('fits whole pictures in every thumbnail and keeps the promote button off them', async () => {
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-asset-a1');
    const thumbs = screen.getAllByTestId('project-picture-thumb');
    // The style reference, the project asset and the session picture.
    expect(thumbs).toHaveLength(3);
    for (const thumb of thumbs) {
      const image = thumb.querySelector('img')!;
      expect(image.className).toContain('object-contain');
      expect(image.className).not.toContain('object-cover');
      expect(thumb.children).toHaveLength(1);
    }
    const promote = screen.getByTestId('project-promote-picture-1');
    expect(promote.closest('[data-testid="project-picture-thumb"]')).toBeNull();
    expect(promote.className).not.toMatch(/\babsolute\b/);
    expect(promote.getAttribute('aria-label')).toBe(`${messages['ui.project.promote']} @img1`);
  });

  it('opens the original picture large on a click and changes neither the board nor the stage', async () => {
    const board = useCanvasStore.getState();
    const stage = useWorkspaceStore.getState();
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-asset-a1');
    const [reference, asset, session] = screen.getAllByTestId('project-picture-thumb');
    for (const [thumb, url, label] of [
      [reference, '/api/v1/assets/style-1', messages['ui.project.references']],
      [asset, '/api/v1/tasks/t1/assets/i1', 'Role A'],
      [session, '/api/v1/tasks/t1/assets/i1', '@img1'],
    ] as const) {
      expect(thumb.getAttribute('aria-label')).toBe(messages['ui.project.view_large'].replace('{name}', label));
      fireEvent.click(thumb);
      expect(useStudioStore.getState().lightbox).toEqual({ index: 0, items: [{ key: url, url, label, downloadUrl: url }] });
      act(() => useStudioStore.getState().closeLightbox());
    }
    expect(useCanvasStore.getState()).toBe(board);
    expect(useWorkspaceStore.getState()).toBe(stage);
  });

  /** What the board's placement effect would add for the current object (a fresh event each time). */
  const placedNow = () => imagesToPlace(useWorkspaceStore.getState().currentObject, 's1', new WeakSet());
  /** Each source with the object that reaches the board, in the order the tab shows them. */
  const sources = [
    { source: 'style reference', index: 0, name: messages['ui.project.references'], url: '/api/v1/assets/style-1', taskId: 'upload:style-1', assetId: 'style-1' },
    { source: 'project asset', index: 1, name: 'Role A', url: '/api/v1/tasks/t9/assets/i9', taskId: 't9', assetId: 'i9' },
    { source: 'session picture', index: 2, name: '@img1', url: '/api/v1/tasks/t1/assets/i1', taskId: 't1', assetId: 'i1' },
  ];
  const renderSources = async () => {
    mock.listAssets.mockResolvedValue([{ ...mock.assets[0], images: [{ task_id: 't9', asset_id: 'i9' }] }]);
    const view = render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-asset-a1');
    return view;
  };

  it.each(sources)('a double click on a $source puts only that picture on the board and never opens it large (#681)', async ({ index, url, taskId, assetId }) => {
    await renderSources();
    const openLightbox = vi.spyOn(useStudioStore.getState(), 'openLightbox');
    const thumb = screen.getAllByTestId('project-picture-thumb')[index];
    vi.useFakeTimers();
    try {
      fireEvent.pointerDown(thumb);
      fireEvent.click(thumb, { detail: 1 });
      act(() => { vi.advanceTimersByTime(200); });
      fireEvent.pointerDown(thumb);
      // A slow second press: the wait of the first click would run out before the button is let go.
      act(() => { vi.advanceTimersByTime(100); });
      fireEvent.click(thumb, { detail: 2 });
      fireEvent.doubleClick(thumb);
      act(() => { vi.advanceTimersByTime(1000); });
      expect(openLightbox).not.toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
      openLightbox.mockRestore();
    }
    expect(useWorkspaceStore.getState().currentObject).toMatchObject({ sessionId: 's1', taskId, assetId, url, placement: 'insert' });
    expect(placedNow()).toEqual([url]);
  });

  it.each(sources)('the button of a $source does the same without a double click (#681)', async ({ index, name, url }) => {
    await renderSources();
    const button = screen.getAllByTestId('project-picture-insert')[index];
    // A native button with its own name: the keyboard reaches it and presses it as a click.
    expect(button.tagName).toBe('BUTTON');
    expect(button.getAttribute('aria-label')).toBe(`${messages['ui.studio.result.insert_canvas']} ${name}`);
    expect(button.closest('[data-testid="project-picture-thumb"]')).toBeNull();
    fireEvent.click(button);
    expect(placedNow()).toEqual([url]);
    expect(useStudioStore.getState().lightbox).toBeNull();
  });

  it('a single pointer click opens the picture large once no second click came, and puts nothing on the board', async () => {
    await renderSources();
    const thumb = screen.getAllByTestId('project-picture-thumb')[2];
    vi.useFakeTimers();
    try {
      fireEvent.click(thumb, { detail: 1 });
      expect(useStudioStore.getState().lightbox).toBeNull();
      act(() => { vi.advanceTimersByTime(250); });
    } finally {
      vi.useRealTimers();
    }
    expect(useStudioStore.getState().lightbox?.items[0].url).toBe('/api/v1/tasks/t1/assets/i1');
    expect(useWorkspaceStore.getState().currentObject).toBeNull();
  });

  it.each(sources)('hands the large view of a $source the second click of a slow double click, which closes it and puts one picture on the board (#1284)', async ({ index, url }) => {
    await renderSources();
    const thumb = screen.getAllByTestId('project-picture-thumb')[index];
    vi.useFakeTimers();
    try {
      const clicked = performance.now();
      fireEvent.click(thumb, { detail: 1 });
      act(() => { vi.advanceTimersByTime(250); });
      const { secondClick } = useStudioStore.getState().lightbox!;
      expect(secondClick!.until - clicked).toBe(500);
      act(() => secondClick!.run());
    } finally {
      vi.useRealTimers();
    }
    expect(useStudioStore.getState().lightbox).toBeNull();
    expect(placedNow()).toEqual([url]);
  });

  it.each(['the button', 'another session'])('a click followed at once by %s opens nothing later (#1284)', async (next) => {
    const view = await renderSources();
    const thumb = screen.getAllByTestId('project-picture-thumb')[0];
    vi.useFakeTimers();
    try {
      fireEvent.click(thumb, { detail: 1 });
      act(() => { vi.advanceTimersByTime(100); });
      if (next === 'the button') fireEvent.click(screen.getAllByTestId('project-picture-insert')[0]);
      else {
        chat.sessionId = 's2';
        view.rerender(<ProjectPanel sessionId="s2" />);
      }
      expect(thumb.isConnected).toBe(true);
      act(() => { vi.advanceTimersByTime(1000); });
    } finally {
      vi.useRealTimers();
    }
    expect(useStudioStore.getState().lightbox).toBeNull();
    expect(placedNow()).toEqual(next === 'the button' ? ['/api/v1/assets/style-1'] : []);
  });

  it('offers neither the button nor the double click without a session to insert into', async () => {
    render(<ProjectPanel sessionId={null} />);
    await screen.findByTestId('project-asset-a1');
    expect(screen.queryByTestId('project-picture-insert')).toBeNull();
    const thumb = screen.getAllByTestId('project-picture-thumb')[0];
    // Nothing to wait for: the first click opens it at once.
    fireEvent.click(thumb, { detail: 1 });
    expect(useStudioStore.getState().lightbox).not.toBeNull();
    fireEvent.doubleClick(thumb);
    expect(useWorkspaceStore.getState().currentObject).toBeNull();
  });

  it('tells the buttons of several style references apart', async () => {
    mock.getStyleGuide.mockResolvedValue({ ...mock.guide, references: [{ input_asset_id: 'style-1' }, { input_asset_id: 'style-2' }] });
    render(<ProjectPanel sessionId="s1" />);
    const list = await screen.findByTestId('project-style-references');
    const names = [...list.querySelectorAll('button')].map((button) => button.getAttribute('aria-label'));
    expect(new Set(names).size).toBe(4);
  });

  it('uses the chat handle tag: a click brings the picture into the next message', async () => {
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-asset-a1');
    fireEvent.click(screen.getByTestId('project-picture-handle'));
    expect(useComposerReferenceStore.getState().request).toMatchObject({ handle: '@img1', taskId: 't1', assetId: 'i1' });
  });

  it('shows a picture the board added to the project, keeps the draft, and does not read again after its own change (#1300)', async () => {
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-asset-a1');
    const draft = screen.getByTestId('project-style-text') as HTMLTextAreaElement;
    fireEvent.change(draft, { target: { value: 'unsaved words' } });
    mock.listAssets.mockResolvedValue([...mock.assets, { ...mock.assets[0], id: 'a9', name: 'From the board' }]);
    act(() => { useProjectStore.getState().notePicturesChanged(); });
    await screen.findByTestId('project-asset-a9');
    expect(draft.value).toBe('unsaved words');
    expect(mock.listAssets).toHaveBeenCalledTimes(2);
    fireEvent.click(screen.getByTestId('project-style-save'));
    await waitFor(() => expect(toastMock.success).toHaveBeenCalled());
    expect(mock.listAssets).toHaveBeenCalledTimes(2);
  });

  it('still shows the picture of the board when the panel saves its own change before that read answers (#1300)', async () => {
    render(<ProjectPanel sessionId="s1" />);
    await screen.findByTestId('project-asset-a1');
    fireEvent.change(screen.getByTestId('project-style-text'), { target: { value: 'new words' } });
    mock.listAssets.mockReturnValueOnce(new Promise(() => undefined))
      .mockResolvedValue([...mock.assets, { ...mock.assets[0], id: 'a9', name: 'From the board' }]);
    act(() => { useProjectStore.getState().notePicturesChanged(); });
    await waitFor(() => expect(mock.listAssets).toHaveBeenCalledTimes(2));
    fireEvent.click(screen.getByTestId('project-style-save'));
    await screen.findByTestId('project-asset-a9');
    expect(mock.listAssets).toHaveBeenCalledTimes(3);
  });

  it('does not let the slower first load replace a newer asset list (#1300)', async () => {
    let answer: (assets: unknown[]) => void = () => undefined;
    const board = { ...mock.assets[0], id: 'a9', name: 'From the board' };
    mock.listAssets.mockReturnValueOnce(new Promise((resolve) => { answer = resolve; })).mockResolvedValue([...mock.assets, board]);
    render(<ProjectPanel sessionId="s1" />);
    await waitFor(() => expect(mock.listAssets).toHaveBeenCalledTimes(1));
    act(() => { useProjectStore.getState().notePicturesChanged(); });
    await waitFor(() => expect(mock.listAssets).toHaveBeenCalledTimes(2));
    await act(async () => { answer([...mock.assets]); });
    await screen.findByTestId('project-asset-a9');
  });

  it('names the picture being promoted in the dialog', async () => {
    render(<ProjectPanel sessionId="s1" />);
    fireEvent.click(await screen.findByTestId('project-promote-picture-1'));
    expect(screen.getByTestId('promote-asset-source').textContent).toBe(messages['ui.project.promotion_source_handle'].replace('{handle}', '@img1'));
    const image = screen.getByTestId('promote-asset-preview').querySelector('img')!;
    expect(image.getAttribute('src')).toBe('/api/v1/tasks/t1/assets/i1');
    expect(image.className).toContain('object-contain');
  });
});
