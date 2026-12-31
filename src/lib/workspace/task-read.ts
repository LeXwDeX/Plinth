import type { ProductSchema, TaskStateSchema } from '@/lib/product-schema';
import { projectNativeTaskDetail, type TrackedTaskProjection } from '@/lib/workspace/task-projection';
import { useWorkspaceStore } from '@/store/workspace-store';

/**
 * One read of a tracked task's native detail (runtime.http.routes.task_item). The task poller and the reads after a
 * turn's `done` (#605) share it, so one task has at most one read in flight: a caller that asks while a read runs
 * waits for that read. Each caller decides on its own whether the result is still wanted before writing it: a caller
 * that gives up only drops the result, since others may wait for the same read. The read bounds itself instead
 * (runtime.frontend.task_read_timeout_milliseconds): one that has not answered by then is cancelled and counts as
 * unavailable, so a request the network never answers does not hold every later read of the task.
 */

export type TaskRead =
  | { kind: 'detail'; projection: TrackedTaskProjection }
  | { kind: 'not-found' }
  | { kind: 'unavailable' };

export interface TaskReadOptions {
  /** runtime.http.routes.task_item, with `{taskID}`. */
  route: string;
  taskStates: TaskStateSchema[];
  progressMaximum: number;
  /** runtime.frontend.task_read_timeout_milliseconds. */
  timeoutMilliseconds: number;
}

const inFlight = new Map<string, Promise<TaskRead>>();

export function readTask(taskId: string, options: TaskReadOptions): Promise<TaskRead> {
  const running = inFlight.get(taskId);
  if (running) return running;
  const read = (async (): Promise<TaskRead> => {
    const request = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    // Settles the read at the timeout even if the request does not stop when cancelled.
    const timedOut = new Promise<never>((_, reject) => {
      timer = setTimeout(() => {
        request.abort();
        reject(new Error('task read timed out'));
      }, options.timeoutMilliseconds);
    });
    try {
      return await Promise.race([fetchTask(taskId, options, request.signal), timedOut]);
    } catch {
      // A passing network error or a read that timed out: the next read tries again.
      return { kind: 'unavailable' };
    } finally {
      clearTimeout(timer);
    }
  })().finally(() => {
    inFlight.delete(taskId);
  });
  inFlight.set(taskId, read);
  return read;
}

async function fetchTask(taskId: string, options: TaskReadOptions, signal: AbortSignal): Promise<TaskRead> {
  const response = await fetch(options.route.replace('{taskID}', encodeURIComponent(taskId)), { signal });
  if (response.status === 404) return { kind: 'not-found' };
  if (!response.ok) return { kind: 'unavailable' };
  const projection = projectNativeTaskDetail(await response.json(), options.taskStates, options.progressMaximum);
  return projection ? { kind: 'detail', projection } : { kind: 'unavailable' };
}

/** Writes a read into the store; a 404 ends the task. */
export function applyTaskRead(taskId: string, read: TaskRead, activeSessionId: string | null): void {
  if (read.kind === 'not-found') useWorkspaceStore.getState().markTaskNotFound(taskId);
  else if (read.kind === 'detail') useWorkspaceStore.getState().applyTaskDetail(taskId, read.projection, activeSessionId);
}

/**
 * #1356: reads the failed task and its failed refetches in the page again, after a refetch of it started or its retry was
 * refused: their cards still show the actions of before. So does the card of a later attempt that offered this result
 * (#1435). A read without a detail changes nothing.
 */
export async function refreshFailedTasks(schema: ProductSchema, sourceTaskId: string): Promise<void> {
  const failed = useWorkspaceStore.getState().trackedTasks.filter((task) => task.failure !== null && !task.notFound
    && (task.taskId === sourceTaskId || task.failure.retryOutlook?.sourceTaskId === sourceTaskId
      || task.failure.retryOutlook?.refetchSourceTaskId === sourceTaskId));
  await Promise.all(failed.map(async (task) => {
    const read = await readTask(task.taskId, {
      route: schema.runtime.http.routes.task_item, taskStates: schema.task_states,
      progressMaximum: schema.runtime.frontend.percentage_multiplier,
      timeoutMilliseconds: schema.runtime.frontend.task_read_timeout_milliseconds,
    });
    if (read.kind === 'detail') applyTaskRead(task.taskId, read, null);
  }));
}

const unended = (sessionId: string) =>
  useWorkspaceStore.getState().trackedTasks.filter((task) => task.sessionId === sessionId && !task.notFound && !task.terminal);

/**
 * #605: reads once each task of the session the page still tracks as running and writes what it finds, unless
 * `isCurrent` says the session is no longer the one shown (or a new turn of it started). Tasks already ended are not
 * read. True when a task of the session is still running afterwards.
 */
export async function refreshSessionTasks(
  sessionId: string,
  options: TaskReadOptions & { isCurrent: () => boolean },
): Promise<boolean> {
  const tasks = unended(sessionId);
  if (tasks.length === 0) return false;
  await Promise.all(tasks.map(async (task) => {
    const read = await readTask(task.taskId, options);
    if (options.isCurrent()) applyTaskRead(task.taskId, read, sessionId);
  }));
  return unended(sessionId).length > 0;
}
