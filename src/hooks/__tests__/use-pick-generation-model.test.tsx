// @vitest-environment jsdom
import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { explicitModelWrite, usePickGenerationModel } from '@/hooks/use-pick-generation-model';
import { flushExplicitModelImage, resetExplicitModel } from '@/lib/chat/explicit-model';
import { openSession } from '@/lib/chat/open-session';
import { useChatStore, type ChatSession } from '@/store/chat-store';
import { useWorkspaceStore } from '@/store/workspace-store';

const fake = vi.hoisted(() => ({ setExplicitModelImage: vi.fn(), setExplicitModel3D: vi.fn(), toast: vi.fn() }));
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application }) }));
vi.mock('@/lib/chat/browser-client', () => ({ createChatBrowserClient: () => fake }));
vi.mock('sonner', () => ({ toast: { error: fake.toast } }));

const session = (id: string, image: string | null = null): ChatSession => ({
  id, title: id, createdAt: '', updatedAt: '', explicitModels: { image, 'model-3d': null },
});
const shown = () => useWorkspaceStore.getState().modelByDomain.image;
const chat = () => useChatStore.getState();

beforeEach(() => {
  resetExplicitModel();
  fake.toast.mockReset();
  fake.setExplicitModelImage.mockReset().mockImplementation(async (_id: string, model: string) => model);
  useWorkspaceStore.setState({ modelByDomain: { image: null, 'model-3d': null } });
  useChatStore.setState({ sessions: [], activeSessionId: null });
});
afterEach(cleanup);

describe('picking a model (#1440)', () => {
  it('stores the pick on the session, and puts the accepted one back with a notice when that fails', async () => {
    chat().addSession(session('a', 'old'));
    const { result } = renderHook(() => usePickGenerationModel());
    act(() => result.current('image', 'masked'));
    expect(shown()).toBe('masked');
    await waitFor(() => expect(chat().sessions[0].explicitModels?.image).toBe('masked'));
    expect(fake.setExplicitModelImage).toHaveBeenCalledWith('a', 'masked');

    fake.setExplicitModelImage.mockRejectedValue(new Error('offline'));
    act(() => result.current('image', 'other'));
    await waitFor(() => expect(shown()).toBe('masked'));
    expect(fake.toast).toHaveBeenCalledWith('模型锁定失败，请重试。');
  });
});

describe('the model shown belongs to the open session (#1452)', () => {
  it('shows none in a new session, and each session its own', async () => {
    chat().addSession(session('a'));
    const { result } = renderHook(() => usePickGenerationModel());
    act(() => result.current('image', 'seedream'));
    await waitFor(() => expect(chat().sessions[0].explicitModels?.image).toBe('seedream'));
    chat().addSession(session('new'));
    expect(shown()).toBeNull();
    openSession(session('b', 'gpt'));
    expect(shown()).toBe('gpt');
    // What this page holds is current too: the notice of another session's task opens it without a read.
    openSession(chat().sessions.find((item) => item.id === 'a')!);
    expect(shown()).toBe('seedream');
  });

  it('shows a pick still being stored, and leaves the open session alone when it fails later', async () => {
    chat().addSession(session('a', 'old'));
    let fail: (error: Error) => void = () => undefined;
    fake.setExplicitModelImage.mockImplementation(() => new Promise((_resolve, reject) => { fail = reject; }));
    const { result } = renderHook(() => usePickGenerationModel());
    act(() => result.current('image', 'next'));
    openSession(session('b', 'gpt'));
    openSession(session('a', 'old'));
    expect(shown()).toBe('next');
    openSession(session('b', 'gpt'));
    fail(new Error('offline'));
    await waitFor(() => expect(fake.toast).toHaveBeenCalled());
    expect(shown()).toBe('gpt');
    openSession(session('a', 'old'));
    expect(shown()).toBe('old');
  });

  it('writes a model again that another tab replaced meanwhile', async () => {
    chat().addSession(session('a'));
    const { result } = renderHook(() => usePickGenerationModel());
    act(() => result.current('image', 'seedream'));
    await waitFor(() => expect(chat().sessions[0].explicitModels?.image).toBe('seedream'));
    openSession(session('b'));
    openSession(session('a', 'gpt'));
    expect(shown()).toBe('gpt');
    act(() => result.current('image', 'seedream'));
    await waitFor(() => expect(fake.setExplicitModelImage).toHaveBeenCalledTimes(2));
  });

  it('keeps a pick made before any session was open and gives it to the one that sends', async () => {
    const { result } = renderHook(() => usePickGenerationModel());
    act(() => result.current('image', 'early'));
    chat().addSession(session('a', 'old'));
    expect(shown()).toBe('early');
    await flushExplicitModelImage('a', explicitModelWrite(fake, 'image'));
    expect(chat().sessions[0].explicitModels?.image).toBe('early');
  });

  it('sends the pick made in the open session, not an older one made before any session was open', async () => {
    const { result } = renderHook(() => usePickGenerationModel());
    act(() => result.current('image', 'early'));
    chat().addSession(session('a', 'old'));
    act(() => result.current('image', 'later'));
    await flushExplicitModelImage('a', explicitModelWrite(fake, 'image'));
    expect(fake.setExplicitModelImage.mock.calls).toEqual([['a', 'later']]);
    openSession(session('b', 'gpt'));
    expect(shown()).toBe('gpt');
  });

  it('puts back the model of the session a failed early pick was sent in, and only while that one is open', async () => {
    useWorkspaceStore.getState().setModel('image', 'of-another-session');
    const { result } = renderHook(() => usePickGenerationModel());
    act(() => result.current('image', 'early'));
    chat().addSession(session('a', 'old'));
    fake.setExplicitModelImage.mockRejectedValue(new Error('offline'));
    await expect(flushExplicitModelImage('a', explicitModelWrite(fake, 'image'))).rejects.toThrow();
    expect(shown()).toBe('old');

    let fail: (error: Error) => void = () => undefined;
    fake.setExplicitModelImage.mockImplementation(() => new Promise((_resolve, reject) => { fail = reject; }));
    act(() => useChatStore.setState({ activeSessionId: null }));
    act(() => result.current('image', 'early'));
    openSession(session('a', 'old'));
    const sending = flushExplicitModelImage('a', explicitModelWrite(fake, 'image'));
    openSession(session('b', 'gpt'));
    fail(new Error('offline'));
    await expect(sending).rejects.toThrow();
    expect(shown()).toBe('gpt');
  });

  it('leaves the shown model alone for a server that keeps no picks per session', () => {
    useWorkspaceStore.getState().setModel('image', 'local');
    chat().addSession({ id: 'a', title: 'a', createdAt: '', updatedAt: '' });
    expect(shown()).toBe('local');
  });
});
