// @vitest-environment jsdom
import { cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { useRestoreSessionModels } from '@/hooks/use-restore-session-models';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore } from '@/store/workspace-store';

const offered = vi.hoisted(() => ({ choices: [] as unknown[] }));
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application }) }));
vi.mock('@/hooks/use-workspace-offerings', () => ({
  useWorkspaceOfferings: (_schema: unknown, domain: string) => ({ modelChoices: domain === 'image' ? offered.choices : none, isLoading: false }),
}));
const none: unknown[] = [];

beforeEach(() => {
  offered.choices = [];
  useWorkspaceStore.setState({ modelByDomain: { image: null, 'model-3d': null } });
  useChatStore.setState({ sessions: [], activeSessionId: null });
});
afterEach(cleanup);

it('shows a session pinned by Offering ID through the API as that model, once the models have loaded (#1452)', async () => {
  const id = 'openai/gpt-image-2/image-to-image';
  useChatStore.getState().addSession({ id: 'a', title: 'a', createdAt: '', updatedAt: '', explicitModels: { image: id, 'model-3d': null } });
  const { rerender } = renderHook(() => useRestoreSessionModels());
  expect(useWorkspaceStore.getState().modelByDomain.image).toBe(id);
  offered.choices = [{ provider_id: 'openai', model_id: 'gpt-image-2', offerings: [{ id }] }];
  rerender();
  await waitFor(() => expect(useWorkspaceStore.getState().modelByDomain.image).toBe('gpt-image-2'));
});
