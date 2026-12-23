// @vitest-environment jsdom
import React from 'react';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { draftKey } from '@/lib/chat/composer-draft';
import { useChatStore } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useComposerPrefill } from './use-composer-prefill';
import { useSessionState } from './use-session-state';

const { toast } = vi.hoisted(() => ({ toast: { message: vi.fn(), dismiss: vi.fn() } }));
vi.mock('sonner', () => ({ toast }));

type Notice = { id: string; action: { label: string; onClick: () => void } };
const notices = () => toast.message.mock.calls.map((call) => call[1] as Notice);
const restore = (notice: Notice) => act(() => notice.action.onClick());
const onFill = vi.fn();

function Box() {
  const sessionId = useChatStore((state) => state.activeSessionId);
  const [text, setText] = useSessionState('');
  useComposerPrefill({ sessionId, text, setText, notice: 'replaced', restore: 'bring back', onFill });
  return <textarea aria-label="box" value={text} onChange={(event) => setText(event.target.value)} />;
}
const box = () => screen.getByLabelText<HTMLTextAreaElement>('box');
const type = (value: string) => fireEvent.change(box(), { target: { value } });
const prefill = (text: string) => act(() => useStudioStore.getState().prefillComposer(text));

beforeEach(() => {
  const data = new Map<string, string>();
  vi.stubGlobal('localStorage', { getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => data.set(key, value), removeItem: (key: string) => data.delete(key), clear: () => data.clear() });
  useStudioStore.setState({ composerPrefill: null });
  useChatStore.setState({ activeSessionId: 's1', activeSessionRevision: 1 });
  vi.clearAllMocks();
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

// #1331: 「再次生成」 and 「重新发起」 put their words in the box; words not yet sent come back in one step.
it('offers the replaced draft back and one click restores it', () => {
  render(<Box />);
  type('my unsent words');
  prefill('again: a cat');
  expect(box().value).toBe('again: a cat');
  expect(onFill).toHaveBeenCalledTimes(1);
  expect(useStudioStore.getState().composerPrefill).toBeNull();
  expect(toast.message).toHaveBeenCalledWith('replaced', expect.objectContaining({ closeButton: true, duration: Number.POSITIVE_INFINITY }));
  expect(notices()[0].action.label).toBe('bring back');
  restore(notices()[0]);
  expect(box().value).toBe('my unsent words');
});

it('says nothing when the box was empty or blank, or already held the same words', () => {
  render(<Box />);
  prefill('again: a cat');
  type('  \n');
  prefill('again: a dog');
  type('same');
  prefill('same');
  expect(box().value).toBe('same');
  expect(toast.message).not.toHaveBeenCalled();
});

it('keeps the first draft through a second prefill, and does not call an untouched prefill a draft', () => {
  render(<Box />);
  type('my unsent words');
  prefill('first');
  prefill('second');
  expect(notices()[1].id).toBe(notices()[0].id);
  restore(notices()[1]);
  expect(box().value).toBe('my unsent words');
});

it('loses neither text when the prefill was edited: restoring joins them, a new prefill offers the edit', () => {
  render(<Box />);
  type('my unsent words');
  prefill('first');
  type('first, edited');
  prefill('second');
  expect(notices()[1].id).not.toBe(notices()[0].id);
  restore(notices()[1]);
  expect(box().value).toBe('first, edited');
  restore(notices()[0]);
  expect(box().value).toBe('my unsent words\nfirst, edited');
});

it('restores into an empty box after the prefill was sent', () => {
  render(<Box />);
  type('my unsent words');
  prefill('first');
  type('');
  restore(notices()[0]);
  expect(box().value).toBe('my unsent words');
});

// The library asks for the prefill before the studio is on screen: the stored draft is not back in the box yet.
it('offers the stored draft when the prefill was waiting for the column', () => {
  window.localStorage.setItem(draftKey('s1'), JSON.stringify({ text: 'stored words', images: [] }));
  useStudioStore.getState().prefillComposer('again: a cat');
  render(<Box />);
  expect(box().value).toBe('again: a cat');
  restore(notices()[0]);
  expect(box().value).toBe('stored words');
});

it('takes the offer away with the session it belongs to', () => {
  render(<Box />);
  type('my unsent words');
  prefill('first');
  expect(toast.dismiss).not.toHaveBeenCalled();
  act(() => useChatStore.setState({ activeSessionId: 's2', activeSessionRevision: 2 }));
  expect(toast.dismiss).toHaveBeenCalledWith(notices()[0].id);
});
