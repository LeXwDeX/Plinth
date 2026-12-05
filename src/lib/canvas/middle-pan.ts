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
  /** The view's current offset, read on every move so a zoom or recenter during the drag is kept. */
  current: () => Pan;
  /** Called for every move with the offset that keeps the content under the pointer. */
  pan: (next: Pan) => void;
  /** True from the press to the release (the board shows its pan cursor meanwhile). */
  active: (on: boolean) => void;
};

/** The offset after the pointer moved from `last` to `pointer`: the content follows the pointer one to one. */
export function dragPanOffset(current: Pan, last: Point, pointer: Point): Pan {
  return { panX: current.panX + pointer.x - last.x, panY: current.panY + pointer.y - last.y };
}

/**
 * Listens on the Stage container (capture phase, before Konva sees the press). A middle press is claimed: the
 * default is cancelled, which stops the browser's auto-scroll, and propagation is stopped so no layer drag or
 * tool starts. A middle press while another button is held (a stroke or selection in progress) is claimed too but
 * does not pan, and while a pan runs any other press (and its context menu) on the canvas is claimed, so two
 * gestures never overlap; the board's mouseup handlers ignore the middle release for the same reason.
 * Moves and the release are followed on `win`, so a drag that leaves the canvas still ends cleanly; the middle
 * release (and its click) after a claimed press is cancelled on `win`, wherever it lands. `win` also ends the pan when the
 * window loses focus. Returns the function that stops listening.
 */
export function bindMiddleButtonPan(element: Listenable, win: Listenable, handlers: MiddlePanHandlers): () => void {
  let last: Point | null = null;
  // The last middle press was taken by the canvas: its release click is cancelled (reset by the next press anywhere).
  let claimed = false;
  // A right press claimed during the pan whose context menu has not come yet (Windows opens it on the release,
  // which may come after the middle release ended the pan).
  let menuClaimed = false;
  const finish = () => {
    if (!last) return;
    last = null;
    handlers.active(false);
  };
  const claim = (mouse: MouseEvent) => {
    mouse.preventDefault();
    mouse.stopPropagation();
    if (mouse.button === MIDDLE_MOUSE_BUTTON) claimed = true;
    if (mouse.button === 2) menuClaimed = true;
  };
  const down = (event: Event) => {
    const mouse = event as MouseEvent;
    // A press without the middle button held means the pan already ended (its release and every move since were
    // lost): drop it, so a stale pan never swallows the canvas's presses.
    if (last && (mouse.buttons & MIDDLE_BUTTONS_BIT) === 0) finish();
    if (last) {
      claim(mouse);
      return;
    }
    if (mouse.button !== MIDDLE_MOUSE_BUTTON) return;
    claim(mouse);
    if ((mouse.buttons & ~MIDDLE_BUTTONS_BIT) !== 0) return;
    last = { x: mouse.clientX, y: mouse.clientY };
    handlers.active(true);
  };
  const move = (event: Event) => {
    if (!last) return;
    const mouse = event as MouseEvent;
    // A release outside the window (or a lost mouseup) ends the pan instead of leaving the view stuck to the pointer.
    if ((mouse.buttons & MIDDLE_BUTTONS_BIT) === 0) {
      finish();
      return;
    }
    const pointer = { x: mouse.clientX, y: mouse.clientY };
    handlers.pan(dragPanOffset(handlers.current(), last, pointer));
    last = pointer;
  };
  const up = (event: Event) => {
    if ((event as MouseEvent).button !== MIDDLE_MOUSE_BUTTON) return;
    // Chromium and Firefox paste the primary selection (Linux) on the middle mouseup itself, into the editable field
    // under the pointer when the drag left the canvas: cancelling only the release click is not enough.
    if (claimed) event.preventDefault();
    if (last) finish();
  };
  const pressAnywhere = () => {
    // A press during the pan (claimed on the canvas, or anywhere else) keeps the pan's release click cancelled.
    if (!last) {
      claimed = false;
      menuClaimed = false;
    }
  };
  // A right press during the pan is claimed, but its context menu is a separate event: keep it from the Stage's
  // selection change and the board's menu too, even when it comes on the right release after the pan ended.
  const menu = (event: Event) => {
    if (!last && !menuClaimed) return;
    menuClaimed = false;
    event.preventDefault();
    event.stopPropagation();
  };
  // Some platforms paste the selection or open links on the middle release; the pan owns the button. The release
  // click lands on the common ancestor of press and release, which is outside the canvas when the drag left it.
  const aux = (event: Event) => {
    if (!claimed || (event as MouseEvent).button !== MIDDLE_MOUSE_BUTTON) return;
    claimed = false;
    event.preventDefault();
  };
  element.addEventListener('mousedown', down, true);
  element.addEventListener('contextmenu', menu, true);
  win.addEventListener('mousedown', pressAnywhere, true);
  win.addEventListener('auxclick', aux, true);
  win.addEventListener('mousemove', move);
  win.addEventListener('mouseup', up);
  win.addEventListener('blur', finish);
  return () => {
    element.removeEventListener('mousedown', down, true);
    element.removeEventListener('contextmenu', menu, true);
    win.removeEventListener('mousedown', pressAnywhere, true);
    win.removeEventListener('auxclick', aux, true);
    win.removeEventListener('mousemove', move);
    win.removeEventListener('mouseup', up);
    win.removeEventListener('blur', finish);
    claimed = false;
    menuClaimed = false;
    finish();
  };
}
