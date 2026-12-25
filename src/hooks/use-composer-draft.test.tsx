// @vitest-environment jsdom
import React from 'react';
import { cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { useComposerDraft } from './use-composer-draft';
import { draftHolds, draftKey, spendDraft } from '@/lib/chat/composer-draft';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore } from '@/store/workspace-store';

beforeEach(() => {
  const data = new Map<string, string>();
  vi.stubGlobal('localStorage', { getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => data.set(key, value), removeItem: (key: string) => data.delete(key), clear: () => data.clear() });
  useWorkspaceStore.setState({ pendingChatAttachments: [], attachmentSources: {} });
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

// #697: an older draft's purposes are ignored; the pictures come back and the next save writes no purpose.
it('restores an older draft with purposes and saves it without them', () => {
  useChatStore.setState({ activeSessionId: 'draft-test', activeSessionRevision: 1 });
  window.localStorage.setItem(draftKey('draft-test'), JSON.stringify({ text: 'hi', images: ['/a', '/b'], purpose: 'style', purposes: { '/a': 'style', '/b': 'layout' } }));
  const setText = vi.fn();
  const state = { sessionId: 'draft-test', text: '', setText, images: [] as string[], sources: {}, droppedNote: () => '', sending: () => null };
  const { rerender } = renderHook((props) => useComposerDraft(props), { initialProps: state });
  expect(setText).toHaveBeenCalledWith('hi');
  expect(useWorkspaceStore.getState().pendingChatAttachments).toEqual(expect.arrayContaining(['/a', '/b']));
  rerender({ ...state, text: 'hi', images: ['/b'] });
  const stored = JSON.parse(window.localStorage.getItem(draftKey('draft-test'))!);
  expect(stored.images).toEqual(['/b']);
  expect(stored).not.toHaveProperty('purpose');
  expect(stored).not.toHaveProperty('purposes');
});

// #1334: back in the session before the server took the message: the words on their way are not a draft again.
it('does not bring back the words of a send still on its way, only what was added since', () => {
  useChatStore.setState({ activeSessionId: 'draft-test', activeSessionRevision: 2 });
  const draft = { text: 'hi', images: ['/sent', '/new'], dropped: 1 };
  window.localStorage.setItem(draftKey('draft-test'), JSON.stringify(draft));
  const state = { sessionId: 'draft-test', text: '', setText: vi.fn(), images: [] as string[], sources: {}, droppedNote: vi.fn(() => ''),
    sending: () => ({ text: 'hi', images: ['/sent', 'data:image/png;base64,AA=='] }) };
  renderHook((props) => useComposerDraft(props), { initialProps: state });
  expect(state.setText).not.toHaveBeenCalled();
  expect(state.droppedNote).not.toHaveBeenCalled();
  expect(useWorkspaceStore.getState().pendingChatAttachments).toEqual(['/new']);
  // Kept until the server answers: a refused send or a refresh loses nothing.
  expect(JSON.parse(window.localStorage.getItem(draftKey('draft-test'))!)).toEqual(draft);
});

it('brings back other words while a send is on its way, and the accepted send does not erase them', () => {
  useChatStore.setState({ activeSessionId: 'draft-test', activeSessionRevision: 3 });
  window.localStorage.setItem(draftKey('draft-test'), JSON.stringify({ text: 'newer', images: [] }));
  const setText = vi.fn();
  renderHook((props) => useComposerDraft(props), { initialProps: { sessionId: 'draft-test', text: '', setText, images: [], sources: {}, droppedNote: () => '',
    sending: () => ({ text: 'hi', images: [] }) } });
  expect(setText).toHaveBeenCalledWith('newer');
  spendDraft('draft-test', 'hi', []);
  expect(window.localStorage.getItem(draftKey('draft-test'))).not.toBeNull();
  spendDraft('draft-test', 'newer', []);
  expect(window.localStorage.getItem(draftKey('draft-test'))).toBeNull();
});

it('an accepted send leaves the pictures a later visit added in the stored draft', () => {
  window.localStorage.setItem(draftKey('draft-test'), JSON.stringify({ text: '', images: ['/new'], sources: { '/new': { assetId: 'a1' } } }));
  spendDraft('draft-test', 'hi', ['/sent']);
  expect(JSON.parse(window.localStorage.getItem(draftKey('draft-test'))!)).toMatchObject({ text: '', images: ['/new'], sources: { '/new': { assetId: 'a1' } } });
  window.localStorage.setItem(draftKey('draft-test'), JSON.stringify({ text: 'hi', images: ['/sent'], dropped: 1 }));
  spendDraft('draft-test', 'hi', ['/sent', 'data:image/png;base64,AA==']);
  expect(window.localStorage.getItem(draftKey('draft-test'))).toBeNull();
});

it('an accepted send takes its pictures out of the stored draft whose words are others', () => {
  window.localStorage.setItem(draftKey('draft-test'), JSON.stringify({ text: 'unsent', images: ['/sent', '/new'] }));
  spendDraft('draft-test', 'make it 3D', ['/sent']);
  expect(JSON.parse(window.localStorage.getItem(draftKey('draft-test'))!)).toMatchObject({ text: 'unsent', images: ['/new'] });
});

it('an accepted send leaves the same words and picture written again in a later visit', () => {
  useChatStore.setState({ activeSessionId: 'draft-test', activeSessionRevision: 4 });
  const state = { sessionId: 'draft-test', text: '', setText: vi.fn(), images: [] as string[], sources: {}, droppedNote: () => '',
    sending: () => ({ text: 'hi', images: ['/sent'] }) };
  const { result, rerender } = renderHook((props) => useComposerDraft(props), { initialProps: state });
  rerender({ ...state, text: 'hi', images: ['/sent'] });
  spendDraft('draft-test', 'hi', ['/sent']);
  result.current('draft-test');
  expect(JSON.parse(window.localStorage.getItem(draftKey('draft-test'))!)).toMatchObject({ text: 'hi', images: ['/sent'] });
  // Another session is open: this box is no longer the one of the draft.
  useChatStore.setState({ activeSessionId: 'other', activeSessionRevision: 5 });
  spendDraft('draft-test', 'hi', ['/sent']);
  result.current('draft-test');
  expect(window.localStorage.getItem(draftKey('draft-test'))).toBeNull();
});

it('knows when a later visit overwrote the stored words or pictures of a message', () => {
  window.localStorage.setItem(draftKey('draft-test'), JSON.stringify({ text: 'hi', images: ['/sent'], dropped: 1 }));
  expect(draftHolds('draft-test', { text: 'hi', images: ['/sent', 'data:image/png;base64,AA=='] })).toBe(true);
  expect(draftHolds('draft-test', { text: 'hi', images: ['/other'] })).toBe(false);
  window.localStorage.setItem(draftKey('draft-test'), JSON.stringify({ text: 'x', images: [] }));
  expect(draftHolds('draft-test', { text: 'hi', images: [] })).toBe(false);
  window.localStorage.removeItem(draftKey('draft-test'));
  expect(draftHolds('draft-test', { text: 'hi', images: [] })).toBe(false);
});
