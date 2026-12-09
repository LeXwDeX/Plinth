// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';

import { composerDragKind } from '@/lib/chat/composer-input';
import { CANVAS_ITEM_MIME } from './canvas-drag';
import { isOutsideFileDrag, notePageDragEnd } from './window-drop';

// #1027: the record of a drag that started in the page does not depend on any component being mounted. A page with
// no studio shell (the harness panel, the model processing panel) has picture fields too, and a dragged <img> of
// the page lists `Files` in Chromium there as well.
afterEach(() => { document.body.innerHTML = ''; notePageDragEnd(); });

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

  it('a source that left the document without a dragend does not block later outside drags', () => {
    document.body.innerHTML = '<img id="a">';
    start(document.getElementById('a')!);
    document.body.innerHTML = '';
    expect(isOutsideFileDrag(['Files'])).toBe(true);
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
