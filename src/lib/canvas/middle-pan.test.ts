import { describe, expect, it, vi } from 'vitest';
import catalog from '../../../internal/catalog/default_catalog.json';
import { bindMiddleButtonPan, dragPanOffset, MIDDLE_MOUSE_BUTTON } from './middle-pan';

function setup(start = { panX: 100, panY: 50 }) {
  const element = new EventTarget();
  const win = new EventTarget();
  const pan = vi.fn();
  const active = vi.fn();
  // The view follows the pan, as the store does: the next move reads the offset the last one wrote.
  let view = start;
  const current = vi.fn(() => view);
  pan.mockImplementation((next: { panX: number; panY: number }) => { view = next; });
  const setView = (next: { panX: number; panY: number }) => { view = next; };
  const cleanup = bindMiddleButtonPan(element, win, { current, pan, active });
  const fire = (target: EventTarget, type: string, values: Record<string, unknown> = {}) => {
    const event = Object.assign(new Event(type, { cancelable: true }), { button: 0, buttons: 0, clientX: 0, clientY: 0 }, values);
    target.dispatchEvent(event);
    return event;
  };
  return { element, win, pan, active, current, cleanup, fire, setView };
}

describe('middle-button pan (#858)', () => {
  it('moves the view by the pointer displacement, one to one', () => {
    expect(dragPanOffset({ panX: 100, panY: 50 }, { x: 10, y: 10 }, { x: 40, y: 5 })).toEqual({ panX: 130, panY: 45 });
  });

  it('pans while the middle button is held and stops on release', () => {
    const { element, win, pan, active, fire } = setup();
    fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4, clientX: 10, clientY: 10 });
    expect(active).toHaveBeenLastCalledWith(true);
    fire(win, 'mousemove', { buttons: 4, clientX: 40, clientY: 25 });
    expect(pan).toHaveBeenLastCalledWith({ panX: 130, panY: 65 });
    fire(win, 'mousemove', { buttons: 4, clientX: 0, clientY: 0 });
    expect(pan).toHaveBeenLastCalledWith({ panX: 90, panY: 40 });
    fire(win, 'mouseup', { button: MIDDLE_MOUSE_BUTTON });
    expect(active).toHaveBeenLastCalledWith(false);
    pan.mockClear();
    fire(win, 'mousemove', { buttons: 0, clientX: 200, clientY: 200 });
    expect(pan).not.toHaveBeenCalled();
  });

  it('claims the press: the default (browser auto-scroll) is cancelled and Konva never sees it', () => {
    const { element, fire } = setup();
    const event = fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    expect(event.defaultPrevented).toBe(true);
    // stopPropagation is real on a dispatched Event: the flag is what the browser honours.
    expect((event as Event & { cancelBubble: boolean }).cancelBubble).toBe(true);
  });

  it('leaves the left and right buttons alone', () => {
    const { element, win, pan, active, fire } = setup();
    for (const button of [0, 2]) {
      const event = fire(element, 'mousedown', { button, buttons: button === 0 ? 1 : 2, clientX: 5, clientY: 5 });
      expect(event.defaultPrevented).toBe(false);
      expect((event as Event & { cancelBubble: boolean }).cancelBubble).toBe(false);
      fire(win, 'mousemove', { buttons: 1, clientX: 50, clientY: 50 });
    }
    expect(active).not.toHaveBeenCalled();
    expect(pan).not.toHaveBeenCalled();
  });

  it('ends the pan when the button was released outside the window (a move with no middle button held)', () => {
    const { element, win, pan, active, fire } = setup();
    fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4, clientX: 0, clientY: 0 });
    fire(win, 'mousemove', { buttons: 0, clientX: 30, clientY: 30 });
    expect(active).toHaveBeenLastCalledWith(false);
    expect(pan).not.toHaveBeenCalled();
  });

  it('ends the pan when the window loses focus, and on cleanup', () => {
    const first = setup();
    first.fire(first.element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    first.fire(first.win, 'blur');
    expect(first.active).toHaveBeenLastCalledWith(false);

    const second = setup();
    second.fire(second.element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    second.cleanup();
    expect(second.active).toHaveBeenLastCalledWith(false);
    second.pan.mockClear();
    second.fire(second.win, 'mousemove', { buttons: 4, clientX: 99, clientY: 99 });
    expect(second.pan).not.toHaveBeenCalled();
  });

  it('cancels the middle release click so no platform paste or link opens, and ignores other releases mid-pan', () => {
    const { element, win, active, fire } = setup();
    // No claimed press: a middle click elsewhere (a link in the chat) keeps its default.
    expect(fire(win, 'auxclick', { button: MIDDLE_MOUSE_BUTTON }).defaultPrevented).toBe(false);
    fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    fire(win, 'mouseup', { button: 0 });
    expect(active).toHaveBeenCalledTimes(1);
    fire(win, 'mouseup', { button: MIDDLE_MOUSE_BUTTON });
    // The release click lands on the common ancestor (outside the canvas when the drag left it): cancelled on win.
    expect(fire(win, 'auxclick', { button: 2 }).defaultPrevented).toBe(false);
    expect(fire(win, 'auxclick', { button: MIDDLE_MOUSE_BUTTON }).defaultPrevented).toBe(true);
    expect(fire(win, 'auxclick', { button: MIDDLE_MOUSE_BUTTON }).defaultPrevented).toBe(false);
  });

  it('a new press anywhere forgets a claimed press whose release click never came', () => {
    const { element, win, fire } = setup();
    fire(win, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    fire(win, 'mouseup', { button: MIDDLE_MOUSE_BUTTON });
    fire(win, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    expect(fire(win, 'auxclick', { button: MIDDLE_MOUSE_BUTTON }).defaultPrevented).toBe(false);
  });

  it('keeps a zoom or recenter made during the drag: each move adds only its own displacement', () => {
    const { element, win, pan, fire, setView } = setup();
    fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4, clientX: 10, clientY: 10 });
    fire(win, 'mousemove', { buttons: 4, clientX: 20, clientY: 10 });
    expect(pan).toHaveBeenLastCalledWith({ panX: 110, panY: 50 });
    setView({ panX: -300, panY: 7 });
    fire(win, 'mousemove', { buttons: 4, clientX: 25, clientY: 12 });
    expect(pan).toHaveBeenLastCalledWith({ panX: -295, panY: 9 });
  });

  it('claims but does not pan a middle press made during another button gesture, and swallows presses mid-pan', () => {
    const { element, win, pan, active, fire } = setup();
    // Left held (a stroke or a selection in progress): the middle press must not reach Konva, nor move the view.
    const during = fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 5, clientX: 0, clientY: 0 });
    expect(during.defaultPrevented).toBe(true);
    expect((during as Event & { cancelBubble: boolean }).cancelBubble).toBe(true);
    fire(win, 'mousemove', { buttons: 5, clientX: 30, clientY: 30 });
    expect(active).not.toHaveBeenCalled();
    expect(pan).not.toHaveBeenCalled();
    fire(win, 'mouseup', { button: MIDDLE_MOUSE_BUTTON });

    fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4, clientX: 0, clientY: 0 });
    const left = fire(element, 'mousedown', { button: 0, buttons: 5, clientX: 0, clientY: 0 });
    expect(left.defaultPrevented).toBe(true);
    expect((left as Event & { cancelBubble: boolean }).cancelBubble).toBe(true);
    expect(active).toHaveBeenCalledTimes(1);
  });

  it('keeps the release click cancelled when another button is pressed mid-pan', () => {
    const { element, win, fire } = setup();
    fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    // The window capture listener sees every press first, as the browser dispatches it.
    fire(win, 'mousedown', { button: 0, buttons: 5 });
    fire(element, 'mousedown', { button: 0, buttons: 5 });
    fire(win, 'mouseup', { button: 0 });
    fire(win, 'mouseup', { button: MIDDLE_MOUSE_BUTTON });
    expect(fire(win, 'auxclick', { button: MIDDLE_MOUSE_BUTTON }).defaultPrevented).toBe(true);
  });

  it('keeps the context menu of a right press mid-pan from the board, and leaves it alone otherwise', () => {
    const { element, win, fire } = setup();
    const before = fire(element, 'contextmenu', { button: 2 });
    expect(before.defaultPrevented).toBe(false);
    expect((before as Event & { cancelBubble: boolean }).cancelBubble).toBe(false);
    fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    const during = fire(element, 'contextmenu', { button: 2 });
    expect(during.defaultPrevented).toBe(true);
    expect((during as Event & { cancelBubble: boolean }).cancelBubble).toBe(true);
    fire(win, 'mouseup', { button: MIDDLE_MOUSE_BUTTON });
    expect(fire(element, 'contextmenu', { button: 2 }).defaultPrevented).toBe(false);
  });

  it('cancels the middle mouseup itself after a claimed press (Linux primary paste runs on the mouseup)', () => {
    const { element, win, fire } = setup();
    expect(fire(win, 'mouseup', { button: MIDDLE_MOUSE_BUTTON }).defaultPrevented).toBe(false);
    fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    expect(fire(win, 'mouseup', { button: 0 }).defaultPrevented).toBe(false);
    expect(fire(win, 'mouseup', { button: MIDDLE_MOUSE_BUTTON }).defaultPrevented).toBe(true);
    fire(win, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    expect(fire(win, 'mouseup', { button: MIDDLE_MOUSE_BUTTON }).defaultPrevented).toBe(false);
  });

  it('keeps the context menu of a right press mid-pan away even when it comes after the pan ended (Windows)', () => {
    const { element, win, fire } = setup();
    fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    fire(win, 'mousedown', { button: 2, buttons: 6 });
    fire(element, 'mousedown', { button: 2, buttons: 6 });
    fire(win, 'mouseup', { button: MIDDLE_MOUSE_BUTTON });
    const late = fire(element, 'contextmenu', { button: 2 });
    expect(late.defaultPrevented).toBe(true);
    expect((late as Event & { cancelBubble: boolean }).cancelBubble).toBe(true);
    // Consumed: the next right click opens the menu as usual.
    fire(win, 'mousedown', { button: 2, buttons: 2 });
    expect(fire(element, 'contextmenu', { button: 2 }).defaultPrevented).toBe(false);
  });

  it('drops a stale pan whose release was lost instead of swallowing the next press', () => {
    const { element, active, fire } = setup();
    fire(element, 'mousedown', { button: MIDDLE_MOUSE_BUTTON, buttons: 4 });
    const left = fire(element, 'mousedown', { button: 0, buttons: 1 });
    expect(active).toHaveBeenLastCalledWith(false);
    expect(left.defaultPrevented).toBe(false);
    expect((left as Event & { cancelBubble: boolean }).cancelBubble).toBe(false);
  });
});

describe('middle-button pan hint (#858)', () => {
  it('tells users in both languages that Space or the middle button also pans, from the Product Schema', () => {
    const hints = JSON.stringify(catalog).match(/"ui\.canvas\.toolbar\.hand_hint":"[^"]*"/g) ?? [];
    expect(hints).toHaveLength(2);
    expect(hints.some((hint) => hint.includes('鼠标中键') && hint.includes('空格'))).toBe(true);
    expect(hints.some((hint) => hint.includes('middle mouse button') && hint.includes('Space'))).toBe(true);
  });
});
