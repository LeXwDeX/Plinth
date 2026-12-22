// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';

import { composerDragKind } from '@/lib/chat/composer-input';
import { CANVAS_ITEM_MIME } from './canvas-drag';
import { isOutsideFileDrag, notePageDragEnd, PAGE_DRAG_QUIET_MILLISECONDS } from './window-drop';

// #1027: the record of a drag that started in the page does not depend on any component being mounted. A page with
// no studio shell (the harness panel, the model processing panel) has picture fields too, and a dragged <img> of
// the page lists `Files` in Chromium there as well.
afterEach(() => { vi.useRealTimers(); document.body.innerHTML = ''; notePageDragEnd(); });

const start = (target: Element) => target.dispatchEvent(new Event('dragstart', { bubbles: true }));
const end = (target: Element) => target.dispatchEvent(new Event('dragend', { bubbles: true }));

describe('page drag tracking without a mounted layer (#1027)', () => {
  it('a dragstart in the page makes a Files drag not an outside one, until its dragend', () => {
    document.body.innerHTML = '<img id="a"><img id="b">';
    const a = document.getElementById('a')!;
    expect(isOutsideFileDrag(['Files'])).toBe(true);
    start(a);
    expect(isOutsideFileDrag(['Files'])).toBe(false);
    end(a);
    expect(isOutsideFileDrag(['Files'])).toBe(true);
  });

  it('consecutive drags each start and finish cleanly, whatever element they come from', () => {
    document.body.innerHTML = '<div><img id="a"></div><a id="link" href="/x">x</a>';
    const a = document.getElementById('a')!;
    const link = document.getElementById('link')!;
    for (const source of [a, link, a, a]) {
      start(source);
      expect(isOutsideFileDrag(['Files'])).toBe(false);
      end(source);
      expect(isOutsideFileDrag(['Files'])).toBe(true);
    }
  });

  it('a drag from outside the page sends no dragstart to it, so it stays an outside drag', () => {
    document.body.innerHTML = '<img id="a">';
    start(document.getElementById('a')!);
    end(document.getElementById('a')!);
    expect(isOutsideFileDrag(['Files'])).toBe(true);
  });

  // #1054: a source replaced under the drag (a streaming message re-flowed) is still the page's own drag while the
  // drag goes on; it is no longer an outside file the canvas would take.
  it('a source that left the document under a running drag is still a page drag while the drag keeps moving', () => {
    vi.useFakeTimers();
    document.body.innerHTML = '<img id="a">';
    const a = document.getElementById('a')!;
    start(a);
    document.body.innerHTML = '<img id="a2">';
    expect(isOutsideFileDrag(['Files'])).toBe(false);
    // Longer than the quiet window in all, but never quiet for that long: each dragover keeps the record.
    for (let step = 0; step < 5; step += 1) {
      vi.advanceTimersByTime(PAGE_DRAG_QUIET_MILLISECONDS - 100);
      document.body.dispatchEvent(new Event('dragover', { bubbles: true }));
      expect(isOutsideFileDrag(['Files'])).toBe(false);
    }
  });

  it('a source that left the document with no dragend stops blocking once the drag has been quiet', () => {
    vi.useFakeTimers();
    document.body.innerHTML = '<img id="a">';
    start(document.getElementById('a')!);
    document.body.innerHTML = '';
    expect(isOutsideFileDrag(['Files'])).toBe(false);
    vi.advanceTimersByTime(PAGE_DRAG_QUIET_MILLISECONDS + 1);
    expect(isOutsideFileDrag(['Files'])).toBe(true);
    // The record is gone for good: a later dragover does not bring it back.
    document.body.dispatchEvent(new Event('dragover', { bubbles: true }));
    expect(isOutsideFileDrag(['Files'])).toBe(true);
  });

  it('a mouse move after a page drag whose source left the document ends it at once', () => {
    vi.useFakeTimers();
    document.body.innerHTML = '<img id="a">';
    start(document.getElementById('a')!);
    document.body.innerHTML = '';
    expect(isOutsideFileDrag(['Files'])).toBe(false);
    // The drag was released (no drop, no dragend seen); the pointer moves again before the quiet window ran out.
    document.body.dispatchEvent(new Event('mousemove', { bubbles: true }));
    // A new outside drag's dragover cannot keep the old record alive.
    document.body.dispatchEvent(new Event('dragover', { bubbles: true }));
    expect(isOutsideFileDrag(['Files'])).toBe(true);
  });

  it('a mouse move does not end a page drag whose source is still in the document', () => {
    document.body.innerHTML = '<img id="a">';
    start(document.getElementById('a')!);
    document.body.dispatchEvent(new Event('mousemove', { bubbles: true }));
    expect(isOutsideFileDrag(['Files'])).toBe(false);
  });

  it('a drop ends the page drag even when its source left the document', async () => {
    document.body.innerHTML = '<img id="a">';
    start(document.getElementById('a')!);
    document.body.innerHTML = '';
    expect(isOutsideFileDrag(['Files'])).toBe(false);
    document.body.dispatchEvent(new Event('drop', { bubbles: true }));
    // Still the page's during the drop dispatch, so the receivers do not take it; over right after.
    expect(isOutsideFileDrag(['Files'])).toBe(false);
    await new Promise((resolve) => { setTimeout(resolve, 0); });
    expect(isOutsideFileDrag(['Files'])).toBe(true);
  });

  it('a drag with other types than the page drag showed is another drag once its source left (#1054)', () => {
    document.body.innerHTML = '<img id="a">';
    start(document.getElementById('a')!);
    // The page drag shows its types while its source is still in the document.
    const over = (types: string[]) => {
      const event = new Event('dragover', { bubbles: true });
      Object.defineProperty(event, 'dataTransfer', { value: { types } });
      document.body.dispatchEvent(event);
    };
    over(['text/uri-list', 'text/html', 'Files']);
    document.body.innerHTML = '';
    // The same drag goes on after its source left: still the page's.
    over(['text/uri-list', 'text/html', 'Files']);
    expect(isOutsideFileDrag(['text/uri-list', 'text/html', 'Files'])).toBe(false);
    // Its end was never seen (dropped outside the window, no mouse move here); a file dragged in at once from the
    // system cannot keep the stale record alive with its own dragovers, and is taken.
    over(['Files']);
    expect(isOutsideFileDrag(['Files'])).toBe(true);
    over(['text/uri-list', 'text/html', 'Files']);
    expect(isOutsideFileDrag(['text/uri-list', 'text/html', 'Files'])).toBe(true);
  });

  // #1204: the source left before the first dragover, so only the types of the dragstart are known. The lists are the ones
  // Chromium and WebKit give for a page image (they differ between dragstart and dragover) and for a file of the system.
  const fire = (type: string, types: string[], target: Element = document.body) => {
    const event = new Event(type, { bubbles: true });
    Object.defineProperty(event, 'dataTransfer', { value: { types } });
    target.dispatchEvent(event);
  };

  it.each([
    ['Chromium', ['text/uri-list', 'text/html', 'Files']],
    ['WebKit', ['Files', 'text/html', 'text/uri-list']],
  ])('a file of the system is another drag when the source left before the first dragover (%s, #1204)', (_engine, started) => {
    vi.useFakeTimers();
    document.body.innerHTML = '<img id="a">';
    fire('dragstart', started, document.getElementById('a')!);
    document.body.innerHTML = '';
    fire('dragover', ['Files']);
    expect(isOutsideFileDrag(['Files'])).toBe(true);
    // Its own dragovers do not bring the old record back.
    vi.advanceTimersByTime(PAGE_DRAG_QUIET_MILLISECONDS - 100);
    fire('dragover', ['Files']);
    expect(isOutsideFileDrag(['Files'])).toBe(true);
  });

  it.each([
    ['in another order', ['text/html', 'text/uri-list', 'Files']],
    ['with a type a handler added', ['Files', 'text/uri-list', 'text/plain']],
  ])('the same drag goes on when its source left before the first dragover and it lists its types %s (#1204)', (_how, listed) => {
    vi.useFakeTimers();
    document.body.innerHTML = '<img id="a">';
    fire('dragstart', ['text/uri-list', 'text/html', 'Files'], document.getElementById('a')!);
    document.body.innerHTML = '<img id="a2">';
    for (let step = 0; step < 3; step += 1) {
      fire('dragover', listed);
      expect(isOutsideFileDrag(listed)).toBe(false);
      vi.advanceTimersByTime(PAGE_DRAG_QUIET_MILLISECONDS - 100);
    }
  });

  it.each([
    ['without Files (Chromium)', ['text/uri-list', 'text/html']],
    ['with no types at all (WebKit)', []],
  ])('the same drag stays recorded when its dragover comes %s (#1204)', (_how, listed) => {
    document.body.innerHTML = '<img id="a">';
    fire('dragstart', ['text/uri-list', 'text/html', 'Files'], document.getElementById('a')!);
    document.body.innerHTML = '';
    fire('dragover', listed);
    // The record is still there: the drag that lists what it started with is the page's own.
    expect(isOutsideFileDrag(['text/uri-list', 'text/html', 'Files'])).toBe(false);
  });

  it('a dragstart that a handler cancelled (no drag, no dragend) does not block later outside drags', async () => {
    document.body.innerHTML = '<img id="a">';
    const a = document.getElementById('a')!;
    a.addEventListener('dragstart', (event) => event.preventDefault());
    a.dispatchEvent(new Event('dragstart', { bubbles: true, cancelable: true }));
    await new Promise((resolve) => { setTimeout(resolve, 0); });
    expect(isOutsideFileDrag(['Files'])).toBe(true);
  });

  it('the composer reads the same answer: a picture of the page is not files from the system, a card still is a card', () => {
    document.body.innerHTML = '<img id="a">';
    const a = document.getElementById('a')!;
    expect(composerDragKind(['Files', 'text/uri-list'])).toBe('files');
    start(a);
    expect(composerDragKind(['Files', 'text/uri-list'])).toBeNull();
    expect(composerDragKind([CANVAS_ITEM_MIME, 'Files'])).toBe('card');
    end(a);
    expect(composerDragKind(['Files', 'text/uri-list'])).toBe('files');
  });
});
