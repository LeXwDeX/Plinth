// @vitest-environment jsdom
import React from 'react';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DRAFT_KEY_PREFIX, draftKey, heldKey, heldMessages } from '@/lib/chat/composer-draft';
import { useChatStore, type ChatSession } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore } from '@/store/workspace-store';
import { useComposerPrefill } from './use-composer-prefill';
import { useSessionState } from './use-session-state';

const { toast } = vi.hoisted(() => ({ toast: { message: vi.fn(), dismiss: vi.fn() } }));
vi.mock('sonner', () => ({ toast }));

type Notice = { id: string; onDismiss?: () => void; action: { label: string; onClick: () => void } };
const notices = () => toast.message.mock.calls.map((call) => call[1] as Notice);
const restore = (notice: Notice) => act(() => notice.action.onClick());
const onFill = vi.fn();
const onSkill = vi.fn();

let restoreLabel = 'bring back';
let sending: { text: string; images: string[] } | null = null;
let composer: ReturnType<typeof useComposerPrefill>;
let setPictures: (images: string[]) => void;
let setEditing: (editing: { deleteIds: string[] } | null) => void;

function Box({ pick = onSkill }: { pick?: typeof onSkill }) {
  const sessionId = useChatStore((state) => state.activeSessionId);
  const [text, setText] = useSessionState('');
  const [images, setImages] = useSessionState<string[]>([]);
  const [editing, updateEditing] = useSessionState<{ deleteIds: string[] } | null>(null);
  // The column's own way in for pictures: taken from the queue, after the ones already attached.
  const pending = useWorkspaceStore((state) => state.pendingChatAttachments);
  React.useEffect(() => {
    if (pending.length > 0) setImages([...images, ...useWorkspaceStore.getState().consumeChatAttachments()]);
  }, [pending, images, setImages]);
  composer = useComposerPrefill({ sessionId, text, setText, images, setImages, editing, setEditing: updateEditing,
    notice: 'replaced', restore: restoreLabel, held: 'not sent, not put back', sending: () => sending, onFill, onSkill: pick });
  setPictures = setImages;
  setEditing = updateEditing;
  return <><textarea aria-label="box" value={text} onChange={(event) => setText(event.target.value)} />
    <output aria-label="pictures">{images.join(' ')}</output><output aria-label="editing">{editing?.deleteIds.join(' ') ?? ''}</output></>;
}
const pictures = () => screen.getByLabelText('pictures').textContent;
const editingIds = () => screen.getByLabelText('editing').textContent;
const attach = (...images: string[]) => act(() => setPictures(images));
const replace = (text: string, ...urls: string[]) => act(() => composer.replaceDraft({ text, images: urls.map((url) => ({ url })) }));
const putBack = (sessionId: string, text: string, ...urls: string[]) => {
  let back = false;
  act(() => { back = composer.putBack(sessionId, { text, images: urls.map((url) => ({ url, assetId: `asset:${url}` })) }); });
  return back;
};
const box = () => screen.getByLabelText<HTMLTextAreaElement>('box');
const type = (value: string) => fireEvent.change(box(), { target: { value } });
const prefill = (text: string) => act(() => useStudioStore.getState().prefillComposer(text));

beforeEach(() => {
  const data = new Map<string, string>();
  vi.stubGlobal('localStorage', { getItem: (key: string) => data.get(key) ?? null,
    setItem: (key: string, value: string) => data.set(key, value), removeItem: (key: string) => data.delete(key), clear: () => data.clear() });
  sending = null;
  restoreLabel = 'bring back';
  useStudioStore.setState({ composerPrefill: null });
  useWorkspaceStore.setState({ pendingChatAttachments: [], attachmentSources: {} });
  useChatStore.setState({ activeSessionId: 's1', activeSessionRevision: 1,
    sessions: ['s1', 's2'].map((id) => ({ id, title: id }) as ChatSession) });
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

// #1334: 「编辑」 and 「复制到输入框」 replace the pictures as well, so the words and the pictures come back together.
it('brings back the words and the pictures that an edit replaced, with their sources', () => {
  render(<Box />);
  type('my unsent words');
  act(() => useWorkspaceStore.getState().queueChatAttachments([{ url: '/mine', assetId: 'a1' }]));
  replace('sent before', '/old');
  expect([box().value, pictures()]).toEqual(['sent before', '/old']);
  expect(onFill).toHaveBeenCalledTimes(1);
  act(() => useWorkspaceStore.getState().forgetAttachmentSources(['/mine']));
  restore(notices()[0]);
  expect([box().value, pictures()]).toEqual(['my unsent words', '/mine']);
  expect(useWorkspaceStore.getState().attachmentSources['/mine']).toEqual({ assetId: 'a1' });
});

it('offers pictures that had no words, and says nothing when nothing would be lost', () => {
  render(<Box />);
  attach('/mine');
  replace('sent before', '/mine', '/old');
  expect(toast.message).not.toHaveBeenCalled();
  act(() => { setPictures(['/other']); });
  replace('sent before');
  expect(pictures()).toBe('');
  restore(notices()[0]);
  expect(pictures()).toBe('/other');
});

it('keeps what was added after the replacement, each picture once', () => {
  render(<Box />);
  type('mine');
  attach('/mine');
  replace('sent before', '/old');
  type('sent before, edited');
  attach('/old', '/new', '/mine');
  restore(notices()[0]);
  expect([box().value, pictures()]).toEqual(['mine\nsent before, edited', '/old /new /mine']);
});

it('keeps the first draft and its pictures through a second replacement and a prefill', () => {
  render(<Box />);
  type('mine');
  attach('/mine');
  replace('one', '/one');
  replace('two', '/two');
  prefill('three');
  expect(pictures()).toBe('/two');
  expect(new Set(notices().map((notice) => notice.id)).size).toBe(1);
  restore(notices()[2]);
  expect([box().value, pictures()]).toEqual(['mine', '/mine']);
});

it('a prefill leaves the pictures alone, and so does restoring its draft', () => {
  render(<Box />);
  type('mine');
  attach('/mine');
  prefill('again: a cat');
  attach('/mine', '/new');
  restore(notices()[0]);
  expect([box().value, pictures()]).toEqual(['mine', '/mine /new']);
});

// The restored draft was not an edit of the last round: sending it must not replace that round.
it('puts back the editing state the draft had', () => {
  render(<Box />);
  type('mine');
  act(() => { composer.replaceDraft({ text: 'sent before', images: [] }); setEditing({ deleteIds: ['m1'] }); });
  expect(editingIds()).toBe('m1');
  restore(notices()[0]);
  expect(editingIds()).toBe('');
});

it('is no longer an edit of the last round when the draft comes back into an emptied box', () => {
  render(<Box />);
  type('mine');
  act(() => { composer.replaceDraft({ text: 'sent before', images: [{ url: '/old' }] }); setEditing({ deleteIds: ['m1'] }); });
  type('');
  restore(notices()[0]);
  expect([box().value, pictures(), editingIds()]).toEqual(['mine', '', '']);
});

it('keeps the pictures of an edit whose words were changed', () => {
  render(<Box />);
  type('mine');
  attach('/mine');
  replace('sent before', '/old');
  type('sent before, edited');
  restore(notices()[0]);
  expect([box().value, pictures()]).toEqual(['mine\nsent before, edited', '/old /mine']);
});

it('does not offer the words of a send still on its way as unsent ones', () => {
  sending = { text: 'on its way', images: [] };
  window.localStorage.setItem(draftKey('s1'), JSON.stringify({ text: 'on its way', images: [] }));
  render(<Box />);
  prefill('again: a cat');
  expect(box().value).toBe('again: a cat');
  expect(toast.message).not.toHaveBeenCalled();
});

it('puts a message back into the stored draft when the column is gone', () => {
  const { unmount } = render(<Box />);
  unmount();
  expect(composer.putBack('s1', { text: 'queued words', images: [{ url: '/queued' }] })).toBe(true);
  expect(JSON.parse(window.localStorage.getItem(draftKey('s1'))!)).toMatchObject({ text: 'queued words', images: ['/queued'] });
  expect(useWorkspaceStore.getState().pendingChatAttachments).toEqual([]);
});

it('takes the pictures of the replaced message out again, also when one was added since', () => {
  render(<Box />);
  type('mine');
  attach('/mine');
  replace('sent before', '/old');
  attach('/old', '/new');
  restore(notices()[0]);
  expect([box().value, pictures()]).toEqual(['mine', '/new /mine']);
});

it('keeps the count of local pictures the stored draft lost when a message joins it', () => {
  window.localStorage.setItem(draftKey('s2'), JSON.stringify({ text: 'stored', images: [], dropped: 1 }));
  render(<Box />);
  expect(putBack('s2', 'queued words', '/queued')).toBe(true);
  expect(JSON.parse(window.localStorage.getItem(draftKey('s2'))!)).toMatchObject({ text: 'queued words\nstored', dropped: 1 });
});

it('puts a message back into the box of the column that is open now', () => {
  const { unmount } = render(<Box />);
  const earlier = composer;
  unmount();
  render(<Box />);
  act(() => { expect(earlier.putBack('s1', { text: 'queued words', images: [{ url: '/queued' }] })).toBe(true); });
  expect([box().value, pictures()]).toEqual(['queued words', '/queued']);
});

it('puts a message back once when the stored draft or the box of a new column still has it', () => {
  window.localStorage.setItem(draftKey('s1'), JSON.stringify({ text: 'my words', images: ['/sent'] }));
  const { unmount } = render(<Box />);
  const earlier = composer;
  unmount();
  expect(earlier.putBack('s1', { text: 'my words', images: [{ url: '/sent' }] })).toBe(true);
  expect(JSON.parse(window.localStorage.getItem(draftKey('s1'))!)).toMatchObject({ text: 'my words', images: ['/sent'] });
  render(<Box />);
  type('my words');
  attach('/sent');
  act(() => { expect(earlier.putBack('s1', { text: 'my words', images: [{ url: '/sent' }, { url: '/uploaded' }] })).toBe(true); });
  expect([box().value, pictures()]).toEqual(['my words', '/sent /uploaded']);
  expect(toast.message).not.toHaveBeenCalled();
});

it('puts back a picture that is attached again only once', () => {
  render(<Box />);
  attach('/same');
  expect(putBack('s1', 'queued words', '/same', '/queued')).toBe(true);
  expect(pictures()).toBe('/same /queued');
});

it('does not put a message into a box that edits the last round, also when it holds only a picture', () => {
  render(<Box />);
  attach('/old');
  act(() => setEditing({ deleteIds: ['m1'] }));
  expect(putBack('s1', 'queued words', '/queued')).toBe(false);
  expect([box().value, pictures(), editingIds()]).toEqual(['', '/old', 'm1']);
  expect(toast.message).toHaveBeenCalledWith('not sent, not put back', expect.anything());
});

it('puts an unsent message back into an empty box and says it did', () => {
  render(<Box />);
  attach('/new');
  expect(putBack('s1', 'queued words', '/queued')).toBe(true);
  expect([box().value, pictures()]).toEqual(['queued words', '/new /queued']);
  expect(toast.message).not.toHaveBeenCalled();
});

it('does not claim to have put back a message when the box holds other words, and offers it in one step', () => {
  render(<Box />);
  type('newer words');
  attach('/new');
  expect(putBack('s1', 'queued words', '/queued')).toBe(false);
  expect([box().value, pictures()]).toEqual(['newer words', '/new']);
  expect(toast.message).toHaveBeenCalledWith('not sent, not put back', expect.objectContaining({ duration: Number.POSITIVE_INFINITY }));
  restore(notices()[0]);
  expect([box().value, pictures()]).toEqual(['queued words\nnewer words', '/new /queued']);
  expect(useWorkspaceStore.getState().attachmentSources['/queued']).toEqual({ assetId: 'asset:/queued' });
});

it('writes no draft for a session deleted meanwhile and does not say the message is back', () => {
  render(<Box />);
  act(() => useChatStore.getState().removeSession('s2'));
  expect(putBack('s2', 'queued words', '/queued')).toBe(false);
  expect(window.localStorage.getItem(draftKey('s2'))).toBeNull();
  expect(toast.message).not.toHaveBeenCalled();
});

it('joins an unsent message to the words in the box when the Catalog has no restore button', () => {
  restoreLabel = '';
  render(<Box />);
  type('newer words');
  expect(putBack('s1', 'queued words', '/queued')).toBe(true);
  expect([box().value, pictures()]).toEqual(['queued words\nnewer words', '/queued']);
  expect(toast.message).not.toHaveBeenCalled();
});

it('keeps the Skill of a held message and picks it only when the message is brought back (#1447)', () => {
  const first = render(<Box />);
  type('other words');
  act(() => { composer.putBack('s1', { text: 'three views', images: [], skillId: 'system-three-view' }); });
  expect(heldMessages('s1')[0]?.skillId).toBe('system-three-view');
  // Offered again on a later visit, from storage.
  first.unmount();
  vi.clearAllMocks();
  render(<Box />);
  expect(onSkill).not.toHaveBeenCalled();
  restore(notices()[0]!);
  expect(onSkill).toHaveBeenCalledExactlyOnceWith('s1', 'system-three-view');
  expect(heldMessages('s1')).toEqual([]);

  // Closing the notice picks nothing.
  onSkill.mockClear();
  type('other words');
  act(() => { composer.putBack('s1', { text: 'closed', images: [], skillId: 'system-three-view' }); });
  act(() => notices().at(-1)!.onDismiss?.());
  expect(heldMessages('s1')).toEqual([]);
  expect(onSkill).not.toHaveBeenCalled();
});

it('picks the Skill of a message that goes back at once, in the box or in the draft of its session (#1447)', () => {
  render(<Box />);
  act(() => { expect(composer.putBack('s1', { text: 'three views', images: [], skillId: 'system-three-view' })).toBe(true); });
  expect(onSkill).toHaveBeenLastCalledWith('s1', 'system-three-view');
  act(() => { expect(composer.putBack('s2', { text: 'four views', images: [], skillId: 'system-four-view' })).toBe(true); });
  expect(onSkill).toHaveBeenLastCalledWith('s2', 'system-four-view');
  act(() => { composer.putBack('s2', { text: 'no Skill', images: [] }); });
  expect(onSkill).toHaveBeenCalledTimes(2);
});

it('asks the column that is open now to pick the Skill of a message an earlier column puts back (#1447)', () => {
  const { unmount } = render(<Box />);
  const earlier = composer;
  unmount();
  const now = vi.fn();
  render(<Box pick={now} />);
  act(() => { expect(earlier.putBack('s1', { text: 'three views', images: [], skillId: 'system-three-view' })).toBe(true); });
  expect(now).toHaveBeenCalledExactlyOnceWith('s1', 'system-three-view');
  expect(onSkill).not.toHaveBeenCalled();
});

it('puts a message of a session that is not open into the draft of that session, before what it holds', () => {
  window.localStorage.setItem(draftKey('s2'), JSON.stringify({ text: 'stored', images: ['/stored'], sources: { '/stored': { taskId: 't1' } } }));
  render(<Box />);
  expect(putBack('s2', 'queued words', '/queued')).toBe(true);
  expect([box().value, pictures()]).toEqual(['', '']);
  expect(JSON.parse(window.localStorage.getItem(draftKey('s2'))!)).toMatchObject({ text: 'queued words\nstored', images: ['/queued', '/stored'],
    sources: { '/queued': { assetId: 'asset:/queued' }, '/stored': { taskId: 't1' } } });
});

// #1441: a message that was not put back is kept with its session, not only in the notice.
describe('a message that was not put back', () => {
  const visit = (id: string, revision: number) => act(() => useChatStore.setState({ activeSessionId: id, activeSessionRevision: revision }));
  /** Sonner calls `onDismiss` for a closed notice, and also for one dismissed by the page. */
  const close = (notice: Notice) => act(() => notice.onDismiss?.());
  const hold = (...texts: string[]) => {
    type('newer words');
    texts.forEach((text) => expect(putBack('s1', text, `/${text}`)).toBe(false));
    const shown = notices();
    toast.message.mockClear();
    return shown;
  };

  it('is offered again after a visit to another session, each of several, with its picture and its source', () => {
    render(<Box />);
    const first = hold('one', 'two');
    visit('s2', 2);
    first.forEach(close); // the page took the notices away, the person did not
    expect([box().value, toast.message.mock.calls.length]).toEqual(['', 0]);
    visit('s1', 3);
    type('newer words');
    expect([pictures(), toast.message.mock.calls.map(([text]) => text)]).toEqual(['', ['not sent, not put back', 'not sent, not put back']]);
    const again = notices();
    expect(again.map(({ id }) => id)).not.toEqual(first.map(({ id }) => id));
    restore(again[0]);
    restore(again[1]);
    expect([box().value, pictures()]).toEqual(['two\none\nnewer words', '/one /two']);
    expect(useWorkspaceStore.getState().attachmentSources['/one']).toEqual({ assetId: 'asset:/one' });
    toast.message.mockClear();
    visit('s2', 4);
    visit('s1', 5);
    expect(toast.message).not.toHaveBeenCalled(); // taken back once, not offered twice
  });

  it('is offered again after a reload, beside the draft of the box', () => {
    const { unmount } = render(<Box />);
    hold('one');
    unmount();
    // The box keeps writing its own draft: neither erases the other.
    window.localStorage.setItem(draftKey('s1'), JSON.stringify({ text: 'newer words', images: [] }));
    render(<Box />);
    type('newer words');
    restore(notices()[0]);
    expect([box().value, pictures()]).toEqual(['one\nnewer words', '/one']);
    expect(window.localStorage.getItem(heldKey('s1'))).toBeNull();
  });

  it('is gone once its notice is closed, and only that one', () => {
    render(<Box />);
    const [first] = hold('one', 'two');
    close(first);
    expect(heldMessages('s1').map(({ text }) => text)).toEqual(['two']);
  });

  it('is not offered here any more once another tab brought it back or closed it, and only that one', () => {
    render(<Box />);
    const [first, second] = hold('one', 'two');
    const oldValue = window.localStorage.getItem(heldKey('s1'));
    const newValue = JSON.stringify(heldMessages('s1').filter(({ text }) => text !== 'one'));
    window.localStorage.setItem(heldKey('s1'), newValue);
    act(() => { window.dispatchEvent(new StorageEvent('storage', { key: heldKey('s1'), oldValue, newValue })); });
    expect(toast.dismiss.mock.calls).toEqual([[first.id]]);
    restore(second);
    expect(box().value).toBe('two\nnewer words');
  });

  it('goes with its session, and lies under the key that signing out clears', () => {
    render(<Box />);
    hold('one');
    expect(heldKey('s1').startsWith(DRAFT_KEY_PREFIX)).toBe(true);
    act(() => useChatStore.getState().removeSession('s1'));
    expect(window.localStorage.getItem(heldKey('s1'))).toBeNull();
  });

  it('is still offered in this visit when the browser takes no storage', () => {
    vi.stubGlobal('localStorage', { getItem: () => null, setItem: () => { throw new Error('full'); }, removeItem: () => undefined });
    render(<Box />);
    const [notice] = hold('one');
    restore(notice);
    expect(box().value).toBe('one\nnewer words');
  });
});
