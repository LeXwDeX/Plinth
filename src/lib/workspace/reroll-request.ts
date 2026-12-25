/**
 * #1434: the Idempotency-Key of each task's 「再来一个」 that has no answer yet. It is written before the request
 * leaves and dropped once the server said what became of it, so a click after a lost answer, a reload or a closed tab
 * asks for the same request and finds the task that request may have paid for. The server cannot tell that click from
 * a wish for one more; the browser can, because it knows that no answer was seen.
 */
export const REROLL_REQUESTS_KEY = 'plinth.rerollRequests';

/** Old entries are dropped first; only a request that was never answered leaves one behind. */
const LIMIT = 200;

/** What this page asked, also where storage is blocked: such a browser loses the key with the page. */
const asked = new Map<string, string>();

function stored(): Array<[string, string]> {
  try {
    const value: unknown = JSON.parse(window.localStorage.getItem(REROLL_REQUESTS_KEY) ?? '[]');
    return Array.isArray(value)
      ? value.filter((item): item is [string, string] => Array.isArray(item) && typeof item[0] === 'string' && typeof item[1] === 'string' && item[1] !== '')
      : [];
  } catch {
    return [];
  }
}

function store(items: Array<[string, string]>): void {
  try {
    if (items.length === 0) window.localStorage.removeItem(REROLL_REQUESTS_KEY);
    else window.localStorage.setItem(REROLL_REQUESTS_KEY, JSON.stringify(items.slice(-LIMIT)));
  } catch { /* The page's own memory still has it. */ }
}

/** The key to ask with: that of the unanswered request, else `create()`, remembered before it is used. */
export function rerollRequestKey(taskId: string, create: () => string): string {
  const items = stored();
  const key = asked.get(taskId) ?? items.find(([id]) => id === taskId)?.[1] ?? create();
  asked.set(taskId, key);
  store([...items.filter(([id]) => id !== taskId), [taskId, key]]);
  return key;
}

/** The request was answered: its task is known, or the person declined it. One more is a new request. */
export function forgetRerollRequest(taskId: string): void {
  asked.delete(taskId);
  const items = stored();
  const rest = items.filter(([id]) => id !== taskId);
  if (rest.length !== items.length) store(rest);
}
