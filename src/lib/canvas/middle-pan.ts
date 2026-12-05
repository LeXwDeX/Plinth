/**
 * Middle-button (wheel-button) drag pans the canvas view, on any tool, with the same result as Space + drag (#858).
 * It only moves the viewport: no layer, brush stroke, selection or history entry is touched, and the press never
 * reaches the Stage, so a layer under the pointer does not start a drag and a single click changes nothing (#681).
 */
import type { CanvasViewport } from '@/store/canvas-store';

export const MIDDLE_MOUSE_BUTTON = 1;
/** `MouseEvent.buttons` bit for the middle button. */
const MIDDLE_BUTTONS_BIT = 4;

type Point = { x: number; y: number };
type Pan = Pick<CanvasViewport, 'panX' | 'panY'>;
type Listenable = Pick<EventTarget, 'addEventListener' | 'removeEventListener'>;

export type MiddlePanHandlers = {
  /** The view's current offset, read when the press lands. */
  current: () => Pan;
  /** Called for every move with the offset that keeps the content under the pointer. */
  pan: (next: Pan) => void;
  /** True from the press to the release (the board shows its pan cursor meanwhile). */
  active: (on: boolean) => void;
};

/** The offset after the pointer moved from `origin` to `pointer`: the content follows the pointer one to one. */
export function dragPanOffset(start: Pan, origin: Point, pointer: Point): Pan {
  return { panX: start.panX + pointer.x - origin.x, panY: start.panY + pointer.y - origin.y };
}

/**
 * Listens on the Stage container (capture phase, before Konva sees the press). A middle press is claimed: the
 * default is cancelled, which stops the browser's auto-scroll, and propagation is stopped so no layer drag or
 * tool starts. Moves and the release are followed on `win`, so a drag that leaves the canvas still ends cleanly.
 * `win` also ends the pan when the window loses focus. Returns the function that stops listening.
 */
export function bindMiddleButtonPan(element: Listenable, win: Listenable, handlers: MiddlePanHandlers): () => void {
  let drag: { start: Pan; origin: Point } | null = null;
  const finish = () => {
    if (!drag) return;
    drag = null;
    handlers.active(false);
  };
  const down = (event: Event) => {
    const mouse = event as MouseEvent;
    if (mouse.button !== MIDDLE_MOUSE_BUTTON) return;
    mouse.preventDefault();
    mouse.stopPropagation();
    drag = { start: handlers.current(), origin: { x: mouse.clientX, y: mouse.clientY } };
    handlers.active(true);
  };
  const move = (event: Event) => {
    if (!drag) return;
    const mouse = event as MouseEvent;
    // A release outside the window (or a lost mouseup) ends the pan instead of leaving the view stuck to the pointer.
    if ((mouse.buttons & MIDDLE_BUTTONS_BIT) === 0) {
      finish();
      return;
    }
    handlers.pan(dragPanOffset(drag.start, drag.origin, { x: mouse.clientX, y: mouse.clientY }));
  };
  const up = (event: Event) => {
    if (drag && (event as MouseEvent).button === MIDDLE_MOUSE_BUTTON) finish();
  };
  // Some platforms paste the selection or open links on the middle release; the pan owns the button.
  const aux = (event: Event) => {
    if ((event as MouseEvent).button === MIDDLE_MOUSE_BUTTON) event.preventDefault();
  };
  element.addEventListener('mousedown', down, true);
  element.addEventListener('auxclick', aux, true);
  win.addEventListener('mousemove', move);
  win.addEventListener('mouseup', up);
  win.addEventListener('blur', finish);
  return () => {
    element.removeEventListener('mousedown', down, true);
    element.removeEventListener('auxclick', aux, true);
    win.removeEventListener('mousemove', move);
    win.removeEventListener('mouseup', up);
    win.removeEventListener('blur', finish);
    finish();
  };
}
