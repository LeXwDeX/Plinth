// @vitest-environment jsdom
import React from 'react';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { ComposerSettings, type ComposerSettingsProps } from '@/components/studio/composer-settings';
import { useRestoreSessionModels } from '@/hooks/use-restore-session-models';
import { groupWorkspaceModels } from '@/lib/workspace/model-choices';
import { useChatStore } from '@/store/chat-store';
import { useComposerSettingsStore } from '@/store/composer-settings-store';
import { useWorkspaceStore } from '@/store/workspace-store';

// #1489: a session pinned through the API by Offering ID pins one capability. The page says which one, moves an id of a
// retired model to its successor, and writes nothing until the person picks.
const messages = defaultCatalog.application.content.messages as Record<string, string>;
const offering = (provider: string, model: string, name: string, capability: string) => ({
  id: `${provider}/${model}/${capability}`, provider_id: provider, provider_name: provider, model_id: model, model_name: name, capability, available: true, parameters: [],
});
const image = { 'text-to-image': [offering('openai', 'gpt', 'GPT', 'text-to-image')], 'image-to-image': [offering('openai', 'gpt', 'GPT', 'image-to-image')] };
const model3d = { 'text-to-3d': [offering('meshy', 'meshy-7.5', 'Meshy 7.5', 'text-to-3d')], 'image-to-3d': [offering('meshy', 'meshy-7.5', 'Meshy 7.5', 'image-to-3d')] };
const lists = vi.hoisted(() => ({ image: {} as unknown, 'model-3d': {} as unknown }));
const writes = vi.hoisted(() => ({ image: vi.fn(async () => undefined), model3d: vi.fn(async () => undefined) }));

vi.mock('@/components/product-schema-provider', async () => {
  const { default: catalog } = await import('../../../internal/catalog/default_catalog.json');
  // As the server projects it: the entry also names the disabled Offerings the Catalog keeps.
  const application = structuredClone(catalog.application);
  const entry = application.runtime.frontend.retired_generation_models.find((item) => item.model_id === 'meshy-7')!;
  Object.assign(entry, { offering_ids: { 'text-to-3d': 'meshy/meshy-7/text-to-3d', 'image-to-3d': 'meshy/meshy-7/image-to-3d' } });
  return { useProductSchema: () => ({ schema: application, text: (key: string) => (application.content.messages as Record<string, string>)[key] ?? '' }) };
});
vi.mock('@/hooks/use-workspace-offerings', () => ({ useWorkspaceOfferings: (_schema: unknown, domain: 'image' | 'model-3d') => lists[domain] }));
vi.mock('@/lib/agent-offerings', async (original) => ({ ...await original<object>(), fetchCapabilityOfferings: async () => [] }));
vi.mock('@/lib/chat/browser-client', async (original) => ({
  ...await original<object>(), createChatBrowserClient: () => ({ setExplicitModelImage: writes.image, setExplicitModel3D: writes.model3d }),
}));
vi.mock('@/components/studio/skill-picker', () => ({ SkillPicker: () => null }));
vi.mock('@/components/studio/params-popover', () => ({ ParamsPanel: () => null, paramsSummary: () => '' }));
vi.mock('@/components/studio/chat-model-picker', () => ({ ChatModelPicker: () => null, useChatModelSettings: () => ({ offered: false, sections: [], value: '', changed: false, attention: [] }) }));

const props = { locked: false, skill: { selectedId: null }, params: { domains: [] } } as unknown as ComposerSettingsProps;
function Page() {
  useRestoreSessionModels();
  return <ComposerSettings {...props} />;
}
function show(picks: { image: string | null; 'model-3d': string | null }) {
  useChatStore.getState().addSession({ id: 's', title: 's', createdAt: '', updatedAt: '', explicitModels: picks });
  render(<Page />);
}
const gear = () => screen.getByTestId('composer-settings-open').getAttribute('aria-label') ?? '';
const row = (name: string) => screen.getAllByRole('menuitemradio').find((item) => item.textContent?.includes(name))!;

beforeEach(() => {
  vi.stubGlobal('React', React);
  writes.image.mockClear();
  writes.model3d.mockClear();
  lists.image = { offeringsByCapability: image, modelChoices: groupWorkspaceModels(image as never), isLoading: false };
  lists['model-3d'] = { offeringsByCapability: model3d, modelChoices: groupWorkspaceModels(model3d as never), isLoading: false };
  useChatStore.setState({ sessions: [], activeSessionId: null });
  useWorkspaceStore.setState({ modelByDomain: { image: null, 'model-3d': null }, retiredModelNotice: {} });
  useComposerSettingsStore.setState({ open: true, tab: 'models' });
});
afterEach(cleanup);

it('says only 图生图 is pinned, and checks no row as if the whole model were', async () => {
  show({ image: 'openai/gpt/image-to-image', 'model-3d': null });
  await waitFor(() => expect(row('GPT').textContent).toContain('图生图已固定'));
  expect(row('GPT').getAttribute('aria-checked')).toBe('false');
  expect(gear()).toContain('GPT（仅图生图）');
  expect(screen.getByTestId('composer-settings-models-capability').textContent).toContain('图生图已固定');
  expect(screen.getByTestId('composer-settings-tab-dot-models').getAttribute('aria-label')).toBe(messages['ui.studio.composer.settings.changed_note.models_capability']);
  expect(useChatStore.getState().sessions[0].explicitModels?.image).toBe('openai/gpt/image-to-image');
  expect(writes.image).not.toHaveBeenCalled();
  // Picking the row is the person's own pick of the whole model.
  fireEvent.click(row('GPT'));
  await waitFor(() => expect(row('GPT').getAttribute('aria-checked')).toBe('true'));
  expect(writes.image).toHaveBeenCalledExactlyOnceWith('s', 'gpt');
  expect(row('GPT').textContent).not.toContain('已固定');
});

it('shows the old Offering ID of a retired model as its successor, for the same capability', async () => {
  show({ image: null, 'model-3d': 'meshy/meshy-7/image-to-3d' });
  await waitFor(() => expect(row('Meshy 7.5').textContent).toContain('图生3D已固定'));
  expect(useWorkspaceStore.getState().modelByDomain['model-3d']).toBe('meshy-7.5');
  expect(useWorkspaceStore.getState().retiredModelNotice['model-3d']).toEqual({ from: 'Meshy 7', to: 'Meshy 7.5' });
  expect(useChatStore.getState().sessions[0].explicitModels?.['model-3d']).toBe('meshy/meshy-7/image-to-3d');
  expect(writes.model3d).not.toHaveBeenCalled();
});

it('keeps a pick of the whole model as it was', async () => {
  show({ image: 'gpt', 'model-3d': null });
  await waitFor(() => expect(row('GPT').getAttribute('aria-checked')).toBe('true'));
  expect(gear()).toContain('GPT');
  expect(gear()).not.toContain('仅');
  expect(screen.queryByTestId('composer-settings-models-capability')).toBeNull();
});

it('does not call the whole 3D model unpinned when only the 2D one is pinned for one capability', async () => {
  show({ image: 'openai/gpt/image-to-image', 'model-3d': 'meshy-7.5' });
  await waitFor(() => expect(gear()).toContain('GPT（仅图生图）'));
  expect(screen.getByTestId('composer-settings-models-capability').textContent).toContain('图生图已固定，所属模型的其他能力没有固定');
  expect(row('Meshy 7.5').getAttribute('aria-checked')).toBe('true');
});
