import { describe, expect, it, vi } from 'vitest';
import { branchConversation, branchCopiedCurrentState, branchUnavailableReason } from './session-branch';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

describe('session branch', () => {
  it('gives a reason for busy, pending and compacting sessions but never for 3D', () => {
    expect(branchUnavailableReason({ running: true })).toBe('ui.unavailable.reason.branch.running');
    expect(branchUnavailableReason({ approval: true })).toBe('ui.unavailable.reason.branch.approval');
    expect(branchUnavailableReason({ compacting: true })).toBe('ui.unavailable.reason.branch.compacting');
    expect(branchUnavailableReason({ busy: true })).toBe('ui.unavailable.reason.branch.busy');
    expect(branchUnavailableReason({})).toBe('');
  });

  it('says the current state was copied when the canvas, scene or captures were copied', () => {
    expect(branchCopiedCurrentState({ canvasCopied: true, sceneCopied: false, capturesCopied: false })).toBe(true);
    expect(branchCopiedCurrentState({ canvasCopied: false, sceneCopied: true, capturesCopied: false })).toBe(true);
    expect(branchCopiedCurrentState({ canvasCopied: false, sceneCopied: false, capturesCopied: true })).toBe(true);
    expect(branchCopiedCurrentState({ canvasCopied: false, sceneCopied: false, capturesCopied: false })).toBe(false);
  });

  it('switches and refreshes on success, and leaves the current session on failure', async () => {
    const source = { id: 'source', title: 'Source', createdAt: '', updatedAt: '' };
    useChatStore.setState({ sessions: [source], activeSessionId: 'source', sessionListRevision: 0 });
    const select = useChatStore.getState().addSession;
    const clear = vi.fn();
    const done = vi.fn();
    const failed = vi.fn();
    const deps = { flush: async () => true, isCurrent: () => useChatStore.getState().activeSessionId === 'source', select, clear, remember: vi.fn(), done, failed };
    const branch = vi.fn(async () => ({
      session: { id: 'new', title: 'New', createdAt: '', updatedAt: '' },
      canvasCopied: true, sceneCopied: true, capturesCopied: false,
    }));
    await branchConversation(branch, 'source', 'message', deps);
    expect(useChatStore.getState().activeSessionId).toBe('new');
    expect(useChatStore.getState().sessionListRevision).toBe(1);
    expect(clear).toHaveBeenCalledOnce();
    expect(done).toHaveBeenCalledWith({ canvasCopied: true, sceneCopied: true, capturesCopied: false });
    useChatStore.getState().setActiveSession('source');
    await branchConversation(async () => { throw new Error('server refusal'); }, 'source', 'message', deps);
    expect(useChatStore.getState().activeSessionId).toBe('source');
    expect(useChatStore.getState().sessionListRevision).toBe(1);
    expect(failed).toHaveBeenCalledWith(expect.objectContaining({ message: 'server refusal' }));
  });

  it('hands the branch what the browser keeps for the source session before it is opened (#1447)', async () => {
    const steps: string[] = [];
    const deps = {
      flush: async () => true, isCurrent: () => true, clear: vi.fn(), remember: vi.fn(), done: vi.fn(), failed: vi.fn(),
      inherit: (session: { id: string }) => { steps.push(`inherit ${session.id}`); }, select: (session: { id: string }) => { steps.push(`select ${session.id}`); },
    };
    await branchConversation(async () => ({
      session: { id: 'new', title: '', createdAt: '', updatedAt: '' }, canvasCopied: false, sceneCopied: false, capturesCopied: false,
    }), 'source', 'message', deps);
    expect(steps).toEqual(['inherit new', 'select new']);
    await branchConversation(async () => { throw new Error('refused'); }, 'source', 'message', deps);
    expect(steps).toHaveLength(2);
  });

  it('keeps following the running tasks of other sessions after branching (#1205)', async () => {
    const task = (taskId: string, sessionId: string, terminal: boolean) => ({ taskId, sessionId, terminal, notFound: false }) as unknown as TrackedTask;
    useChatStore.setState({ sessions: [{ id: 'source', title: 'Source', createdAt: '', updatedAt: '' }], activeSessionId: 'source' });
    useWorkspaceStore.setState({ trackedTasks: [task('ended', 'source', true), task('elsewhere', 'other', false)] });
    await branchConversation(async () => ({
      session: { id: 'new', title: 'New', createdAt: '', updatedAt: '' }, canvasCopied: false, sceneCopied: false, capturesCopied: false,
    }), 'source', 'message', {
      flush: async () => true, isCurrent: () => true, clear: useWorkspaceStore.getState().forgetEndedTasks,
      select: useChatStore.getState().addSession, remember: vi.fn(), done: vi.fn(), failed: vi.fn(),
    });
    expect(useChatStore.getState().activeSessionId).toBe('new');
    expect(useWorkspaceStore.getState().trackedTasks.map((item) => item.taskId)).toEqual(['elsewhere']);
    useWorkspaceStore.setState({ trackedTasks: [] });
  });

  it('does not switch a session the person left while the request was running', async () => {
    const select = vi.fn();
    const clear = vi.fn();
    const remember = vi.fn();
    let current = true;
    await branchConversation(async () => {
      current = false;
      return {
        session: { id: 'new', title: '', createdAt: '', updatedAt: '' },
        canvasCopied: false, sceneCopied: false, capturesCopied: false,
      };
    }, 'source', 'message', { flush: async () => true, isCurrent: () => current, select, clear, remember, done: vi.fn(), failed: vi.fn() });
    expect(select).not.toHaveBeenCalled();
    expect(clear).not.toHaveBeenCalled();
    expect(remember).toHaveBeenCalledOnce();
  });
});