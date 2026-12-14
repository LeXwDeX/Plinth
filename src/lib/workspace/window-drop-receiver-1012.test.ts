// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';

import { dropIntent, isOutsideFileDrag, localDropReceiverAt, notePageDragEnd, notePageDragStart, PAGE_DRAG_QUIET_MILLISECONDS } from './window-drop';

// #1012: the protocol between the window-wide layer and the local receivers.
afterEach(() => { document.body.innerHTML = ''; notePageDragEnd(); });

describe('local drop receiver protocol (#1012)', () => {
  it('a receiver declares its intent as a Schema key on the element that takes the drop', () => {
    expect(dropIntent('ui.some.key')).toEqual({ 'data-drop-intent': 'ui.some.key' });
  });

  it('the pointer target resolves to the nearest declared receiver, with its place', () => {
    document.body.innerHTML = '<div data-drop-intent="outer"><span data-drop-intent="inner"><img id="deep"></span></div><p id="plain"></p>';
    const inner = document.querySelector('[data-drop-intent="inner"]') as HTMLElement;
    inner.getBoundingClientRect = () => ({ left: 5, top: 6, width: 7, height: 8, right: 12, bottom: 14, x: 5, y: 6, toJSON: () => ({}) });
    expect(localDropReceiverAt(document.getElementById('deep'))).toEqual({ intent: 'inner', rect: { left: 5, top: 6, width: 7, height: 8 } });
    expect(localDropReceiverAt(document.getElementById('plain'))).toBeNull();
  });

  it('no receiver for a target that is not an element, or a declaration with no key', () => {
    expect(localDropReceiverAt(null)).toBeNull();
    expect(localDropReceiverAt(document)).toBeNull();
    document.body.innerHTML = '<div data-drop-intent=""><b id="x"></b></div>';
    expect(localDropReceiverAt(document.getElementById('x'))).toBeNull();
  });

  it('an outside file drag is a file drag that did not start in the page', () => {
    expect(isOutsideFileDrag(['Files'])).toBe(true);
    expect(isOutsideFileDrag(['text/plain'])).toBe(false);
    document.body.innerHTML = '<img id="picture">';
    notePageDragStart(document.getElementById('picture'));
    expect(isOutsideFileDrag(['Files'])).toBe(false);
    notePageDragEnd();
    expect(isOutsideFileDrag(['Files'])).toBe(true);
  });

  it('a page drag whose source left the document stops blocking outside drags once it is quiet (#1054)', () => {
    vi.useFakeTimers();
    try {
      document.body.innerHTML = '<img id="picture">';
      notePageDragStart(document.getElementById('picture'));
      document.body.innerHTML = '';
      expect(isOutsideFileDrag(['Files'])).toBe(false);
      vi.advanceTimersByTime(PAGE_DRAG_QUIET_MILLISECONDS + 1);
      expect(isOutsideFileDrag(['Files'])).toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });
});
