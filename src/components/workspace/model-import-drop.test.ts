// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { importDroppedModels } from '@/components/workspace/model-import-drop';
import { taskFailedToastId } from '@/lib/workspace/completion-notice';
import { NO_SESSION_DROP_TOAST_ID } from '@/lib/workspace/window-drop';
import type { ProductSchema } from '@/lib/product-schema';
import type { TrackedTaskProjection } from '@/lib/workspace/task-projection';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore } from '@/store/workspace-store';

// #955: the drop's import path against the real routes of the Schema, with the server faked at `fetch`: upload with the
// import purpose, prepare, grant, submit, then the stage opens the model once the Task has succeeded.
const schema = defaultCatalog.application as unknown as ProductSchema;
const messages = schema.content.messages;
const toast = vi.hoisted(() => ({
  loading: vi.fn((..._args: unknown[]) => 'toast-id'), success: vi.fn(), error: vi.fn(), info: vi.fn(), dismiss: vi.fn(), message: vi.fn(),
}));
vi.mock('sonner', () => ({ toast }));

const routes = schema.runtime.http.routes;
const profile = schema.runtime.input_assets.model_import!;
const fields = schema.runtime.input_assets.api.fields;
const decisionMember = schema.chat.api.fields.decision!;
const offering = {
  id: 'local/model/import', available: true, recommended: false, capability: 'model-import',
  parameters: [
    { name: 'import_source', type: 'asset', required: true, semantic: 'import-source' },
    { name: 'format', type: 'select', required: true, fixed: true, default: 'glb' },
  ],
};
const glb = new File(['glTF'], 'model.glb', { type: '' });
const rigged = new File(['glTF'], 'rigged.glb', { type: 'model/gltf-binary' });

const projection = (taskId: string, extra: Partial<TrackedTaskProjection> = {}): TrackedTaskProjection => {
  const asset = { id: `out-${taskId}`, role: 'model', variant: 'glb', delivery: 'required', ordinal: 0, mediaType: 'model/gltf-binary', size: 4, url: `/api/v1/tasks/${taskId}/assets/out`, kind: 'model' as const };
  return { state: 'SUCCEEDED', progress: 100, terminal: true, failure: null, assets: [asset], downloadables: [asset], resources: [], resourcesPending: false, ...extra };
};

interface Server { calls: Array<{ method: string; url: string; body: unknown }>; taskIds: string[] }
let server: Server;
let uploadFailure: { status: number; body: unknown } | null;
let uploadedType: string | undefined;
let grantStatus: { status: string; approved_by_policy: boolean };
// Task IDs a test dismisses stay remembered for the whole run (#651), so such a test gets IDs of its own.
let taskPrefix: string;

function fakeFetch(): typeof fetch {
  return (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? 'GET';
    const body = typeof init?.body === 'string' ? JSON.parse(init.body) : init?.body;
    server.calls.push({ method, url, body });
    const json = (data: unknown, status = 200) => new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } });
    if (url.startsWith(routes.offerings)) return json({ offerings: [offering] });
    if (url.startsWith(routes.assets) && method === 'POST') {
      if (uploadFailure) return json(uploadFailure.body, uploadFailure.status);
      return json({ [fields.id]: `asset-${server.calls.length}`, ...(uploadedType === undefined ? {} : { [fields.asset_type]: uploadedType }) });
    }
    if (url === routes.task_prepare) return json({ prepared_input_id: `prepared-${server.calls.length}` });
    if (url === routes.task_grants) return json({ request_id: `grant-${server.calls.length}`, ...grantStatus });
    if (url.startsWith(routes.task_grant_decision.replace('{requestID}', ''))) return json({});
    if (url === routes.tasks) { const id = `${taskPrefix}${server.taskIds.length + 1}`; server.taskIds.push(id); return json({ task_id: id }); }
    return json({}, 404);
  }) as typeof fetch;
}

/** Lets the pending import advance to its next wait. */
const settle = async () => { for (let index = 0; index < 40; index += 1) await Promise.resolve(); await new Promise((resolve) => setTimeout(resolve, 0)); };
const finish = (taskId: string, extra: Partial<TrackedTaskProjection> = {}, activeSession = 'session-955') => useWorkspaceStore.getState().applyTaskDetail(taskId, projection(taskId, extra), activeSession);
const calls = (predicate: (call: Server['calls'][number]) => boolean) => server.calls.filter(predicate);

beforeEach(() => {
  server = { calls: [], taskIds: [] };
  uploadFailure = null;
  uploadedType = profile.asset_type;
  grantStatus = { status: 'approved', approved_by_policy: true };
  taskPrefix = 'task-';
  vi.stubGlobal('fetch', fakeFetch());
  useChatStore.setState({ activeSessionId: 'session-955' });
  useWorkspaceStore.setState({ trackedTasks: [], currentObject: null, pendingPreviewTaskId: null, pendingResult: null, paintToolActive: false });
  Object.values(toast).forEach((mock) => mock.mockClear());
});
afterEach(() => {
  vi.unstubAllGlobals();
  useChatStore.setState({ activeSessionId: null });
  useWorkspaceStore.setState({ trackedTasks: [], currentObject: null, pendingPreviewTaskId: null });
});

describe('importing dropped 3D files (#955)', () => {
  it('uploads with the Schema purpose, submits the import as the person, and opens the model on the stage when the Task succeeds', async () => {
    const done = importDroppedModels(schema, [glb]);
    await settle();
    const upload = calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))[0];
    expect(upload.url).toContain(`${profile.purpose_parameter}=${profile.purpose}`);
    const prepare = calls((call) => call.url === routes.task_prepare)[0].body as Record<string, any>;
    expect(prepare).toMatchObject({ capability: 'model-import', offering_id: 'local/model/import', session_id: 'session-955' });
    expect(prepare.input.import_source).toMatch(/^asset-/);
    // The Offering's fixed target format travels with the request, as every direct submission does.
    expect(prepare.input.format).toBe('glb');
    expect(calls((call) => call.url === routes.tasks)).toHaveLength(1);
    // Not opened before the Task has ended.
    expect(useWorkspaceStore.getState().currentObject).toBeNull();
    expect(toast.success).not.toHaveBeenCalled();
    finish('task-1');
    await done;
    expect(useWorkspaceStore.getState().currentObject).toMatchObject({ taskId: 'task-1', kind: 'model', sessionId: 'session-955' });
    expect(toast.success).toHaveBeenCalledWith(expect.stringContaining('model.glb'), expect.objectContaining({ id: 'toast-id' }));
    expect(toast.success.mock.calls[0][0]).toBe(messages['ui.studio.window_drop.model_opened'].replace('{filename}', 'model.glb'));
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('an upload response that does not name the stored type (as the server answers today) is accepted; one naming another type is not', async () => {
    uploadedType = undefined;
    const accepted = importDroppedModels(schema, [glb]);
    await settle();
    expect(calls((call) => call.url === routes.tasks)).toHaveLength(1);
    finish('task-1');
    await accepted;
    server = { calls: [], taskIds: [] };
    uploadedType = 'image';
    await importDroppedModels(schema, [rigged]);
    expect(calls((call) => call.url === routes.tasks)).toHaveLength(0);
    expect(toast.error).toHaveBeenCalledTimes(1);
    expect(toast.error.mock.calls[0][0]).toContain('rigged.glb');
  });

  it('a window checkpoint grant (not yet approved) is approved by the person in the same step, no extra card', async () => {
    grantStatus = { status: 'pending', approved_by_policy: false };
    const done = importDroppedModels(schema, [glb]);
    await settle();
    const decision = calls((call) => call.method === 'PUT')[0];
    expect(decision.url).toMatch(/\/grant-\d+$/);
    expect(decision.body).toEqual({ [decisionMember]: 'approve' });
    finish('task-1');
    await done;
    expect(toast.success).toHaveBeenCalledTimes(1);
  });

  it('a model with bones and animation is imported like any other (no refusal here) and the server notices are shown with the result', async () => {
    const done = importDroppedModels(schema, [rigged]);
    await settle();
    expect(calls((call) => call.url === routes.tasks)).toHaveLength(1);
    finish('task-1', { notices: [{ code: 'import_ignored_motion', detail: messages['task.notice.import_ignored_motion'] }] });
    await done;
    expect(toast.error).not.toHaveBeenCalled();
    expect(toast.success).toHaveBeenCalledWith(expect.stringContaining('rigged.glb'), expect.objectContaining({
      description: expect.stringContaining('已忽略骨骼与动画'),
    }));
  });

  it('several models are imported one after another: the next upload waits for the previous one to end, and the last success is on the stage', async () => {
    const second = new File(['glTF'], 'second.glb', { type: '' });
    const done = importDroppedModels(schema, [glb, second]);
    // Both are said at the drop: the waiting one is not silent until its turn comes, and is said to be waiting.
    expect(toast.loading).toHaveBeenCalledTimes(2);
    expect(toast.loading.mock.calls[0][0]).toBe(messages['ui.studio.window_drop.model_importing'].replace('{filename}', 'model.glb'));
    expect(toast.loading.mock.calls[1][0]).toBe(messages['ui.studio.window_drop.model_queued'].replace('{filename}', 'second.glb'));
    await settle();
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(1);
    expect(calls((call) => call.url === routes.tasks)).toHaveLength(1);
    finish('task-1');
    await settle();
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(2);
    // Its turn: the same notice now says it is being imported.
    expect(toast.loading).toHaveBeenLastCalledWith(messages['ui.studio.window_drop.model_importing'].replace('{filename}', 'second.glb'), { id: 'toast-id' });
    expect(useWorkspaceStore.getState().currentObject).toMatchObject({ taskId: 'task-1' });
    finish('task-2');
    await done;
    expect(useWorkspaceStore.getState().currentObject).toMatchObject({ taskId: 'task-2' });
    expect(toast.success).toHaveBeenCalledTimes(2);
  });

  it('a second drop waits behind the first instead of racing it for the stage', async () => {
    const first = importDroppedModels(schema, [glb]);
    const second = importDroppedModels(schema, [rigged]);
    expect(toast.loading).toHaveBeenCalledTimes(2);
    expect(toast.loading.mock.calls[1][0]).toBe(messages['ui.studio.window_drop.model_queued'].replace('{filename}', 'rigged.glb'));
    await settle();
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(1);
    finish('task-1');
    await settle();
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(2);
    finish('task-2');
    await Promise.all([first, second]);
    expect(useWorkspaceStore.getState().currentObject).toMatchObject({ taskId: 'task-2' });
  });

  it('a file over the Schema ceiling is refused up front with the limit and the formats, and the rest of the drop goes on', async () => {
    const huge = new File(['x'], 'huge.glb', { type: '' });
    Object.defineProperty(huge, 'size', { value: profile.max_bytes + 1 });
    const done = importDroppedModels(schema, [huge, glb]);
    await settle();
    expect(toast.error).toHaveBeenCalledTimes(1);
    const said = toast.error.mock.calls[0][0] as string;
    expect(said).toContain('huge.glb');
    expect(said).toContain('104.85 MB');
    expect(said).toContain('GLB');
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(1);
    finish('task-1');
    await done;
    expect(toast.success).toHaveBeenCalledTimes(1);
  });

  it('only oversize files: nothing is uploaded and the person can pick again at once', async () => {
    const huge = new File(['x'], 'huge.stl', { type: '' });
    Object.defineProperty(huge, 'size', { value: profile.max_bytes + 1 });
    await importDroppedModels(schema, [huge]);
    expect(server.calls).toHaveLength(0);
    expect(toast.error).toHaveBeenCalledTimes(1);
    expect(toast.loading).not.toHaveBeenCalled();
  });

  it('a refusal the server explains is shown as it says, and the next file is still imported', async () => {
    uploadFailure = { status: 400, body: { detail: '文件头不符：这不是 GLB。', user_facing: true } };
    const done = importDroppedModels(schema, [glb, rigged]);
    await settle();
    expect(toast.error).toHaveBeenCalledTimes(2);
    expect(toast.error.mock.calls[0][0]).toContain('文件头不符');
    expect(toast.error.mock.calls[0][0]).toContain('model.glb');
    // The toast that said "importing" is replaced, not left behind.
    expect(toast.error.mock.calls[0][1]).toEqual({ id: 'toast-id' });
    await done;
    expect(calls((call) => call.url === routes.tasks)).toHaveLength(0);
  });

  it('a failed import Task is reported by name and the queue goes on', async () => {
    const done = importDroppedModels(schema, [glb, rigged]);
    await settle();
    finish('task-1', { state: 'FAILED', downloadables: [], assets: [], failure: { failureClass: 'invalid_input', detail: '这个文件无法导入。', retryable: false, ambiguous: false } });
    await settle();
    expect(toast.error).toHaveBeenCalledTimes(1);
    expect(toast.error.mock.calls[0][0]).toContain('model.glb');
    expect(toast.error.mock.calls[0][0]).toContain('这个文件无法导入。');
    // Said under the task's failure notice ID: the general "task failed" notice and this one are one toast.
    expect(toast.error.mock.calls[0][1]).toEqual({ id: taskFailedToastId('task-1') });
    expect(toast.dismiss).toHaveBeenCalledWith('toast-id');
    finish('task-2');
    await done;
    expect(useWorkspaceStore.getState().currentObject).toMatchObject({ taskId: 'task-2' });
  });

  it('with no open session nothing is uploaded and the person is told to open one', async () => {
    useChatStore.setState({ activeSessionId: null });
    await importDroppedModels(schema, [glb]);
    expect(server.calls).toHaveLength(0);
    expect(toast.error).toHaveBeenCalledWith(messages['ui.studio.window_drop.no_session'], { id: NO_SESSION_DROP_TOAST_ID });
  });

  it('a Task the person cleared from the task list while waiting ends the wait without a false result', async () => {
    taskPrefix = 'dismissed-task-';
    const done = importDroppedModels(schema, [glb]);
    await settle();
    // The X on the task card.
    useWorkspaceStore.getState().dismissTask('dismissed-task-1');
    await done;
    expect(toast.dismiss).toHaveBeenCalledWith('toast-id');
    expect(toast.success).not.toHaveBeenCalled();
    expect(toast.error).not.toHaveBeenCalled();
    expect(toast.info).not.toHaveBeenCalled();
  });

  it('leaving the session while the import runs (the task list is cleared) says where the import goes on, not nothing', async () => {
    const done = importDroppedModels(schema, [glb]);
    await settle();
    // What opening another session from the session menu does: the list is cleared, then the session changes.
    useWorkspaceStore.getState().clearTrackedTasks();
    useChatStore.setState({ activeSessionId: 'session-other' });
    await done;
    expect(toast.info).toHaveBeenCalledWith(
      messages['ui.studio.window_drop.model_continues_elsewhere'].replace('{filename}', 'model.glb'), { id: 'toast-id' });
    expect(toast.success).not.toHaveBeenCalled();
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('a Task registered after the import (an Agent step) does not keep the import off the stage, and still opens when it ends', async () => {
    const done = importDroppedModels(schema, [glb]);
    await settle();
    useWorkspaceStore.getState().registerTask({ taskId: 'agent-task', sessionId: 'session-955', capability: 'image-generation', prompt: 'p', progressMaximum: 100 });
    finish('task-1');
    await done;
    expect(useWorkspaceStore.getState().currentObject).toMatchObject({ taskId: 'task-1', kind: 'model', sessionId: 'session-955' });
    expect(toast.success.mock.calls[0][0]).toBe(messages['ui.studio.window_drop.model_opened'].replace('{filename}', 'model.glb'));
    // The Agent's Task keeps its preview: it takes the stage when it succeeds.
    expect(useWorkspaceStore.getState().pendingPreviewTaskId).toBe('agent-task');
  });

  it('a result of another Task held behind its pill stays there when the import opens on the stage', async () => {
    const done = importDroppedModels(schema, [glb]);
    await settle();
    // The paint tool was put down after another Task's result was held back: its pill still offers it.
    const heldResult = { taskId: 'agent-task', kind: 'image' as const, url: '/agent.png', sessionId: 'session-955' };
    useWorkspaceStore.setState({ pendingResult: heldResult, paintToolActive: false });
    finish('task-1');
    await done;
    expect(useWorkspaceStore.getState().currentObject).toMatchObject({ taskId: 'task-1', kind: 'model' });
    expect(useWorkspaceStore.getState().pendingResult).toEqual(heldResult);
  });

  it('a failed import Task with no failure detail says the live error, as the general failure notice does', async () => {
    const done = importDroppedModels(schema, [glb]);
    await settle();
    useWorkspaceStore.setState((state) => ({ trackedTasks: state.trackedTasks.map((task) => ({ ...task, liveError: '内容不合法' })) }));
    finish('task-1', { state: 'FAILED', downloadables: [], assets: [], failure: { failureClass: 'invalid_input', detail: '', retryable: false, ambiguous: false } });
    await done;
    expect(toast.error.mock.calls[0][0]).toContain('内容不合法');
  });

  it('while the person paints on another object, the imported model waits behind the result pill instead of taking the stage', async () => {
    const painted = { taskId: 'painted', kind: 'image' as const, url: '/painted.png', sessionId: 'session-955' };
    const done = importDroppedModels(schema, [glb]);
    await settle();
    useWorkspaceStore.setState({ currentObject: painted, paintToolActive: true, pendingPreviewTaskId: 'agent-task' });
    finish('task-1');
    await done;
    expect(useWorkspaceStore.getState().currentObject).toEqual(painted);
    expect(useWorkspaceStore.getState().pendingResult).toMatchObject({ taskId: 'task-1', kind: 'model' });
    // The notice does not claim the model is open: it says where it waits (#700: the painting is not interrupted).
    expect(toast.success.mock.calls[0][0]).toBe(messages['ui.studio.window_drop.model_imported_held'].replace('{filename}', 'model.glb'));
  });

  it('held back by the default preview itself while the person paints, the notice says so too', async () => {
    const painted = { taskId: 'painted', kind: 'image' as const, url: '/painted.png', sessionId: 'session-955' };
    const done = importDroppedModels(schema, [glb]);
    await settle();
    useWorkspaceStore.setState({ currentObject: painted, paintToolActive: true });
    finish('task-1');
    await done;
    expect(useWorkspaceStore.getState().currentObject).toEqual(painted);
    expect(useWorkspaceStore.getState().pendingResult).toMatchObject({ taskId: 'task-1', kind: 'model' });
    expect(toast.success.mock.calls[0][0]).toBe(messages['ui.studio.window_drop.model_imported_held'].replace('{filename}', 'model.glb'));
  });

  it('a result with no model the viewer can show is said to be imported, not open', async () => {
    const done = importDroppedModels(schema, [glb]);
    await settle();
    const gltfOnly = projection('task-1').downloadables.map((asset) => ({ ...asset, variant: 'gltf', mediaType: 'model/gltf+json' }));
    finish('task-1', { downloadables: gltfOnly });
    await done;
    expect(useWorkspaceStore.getState().currentObject).toBeNull();
    expect(toast.success.mock.calls[0][0]).toBe(messages['ui.studio.window_drop.model_imported'].replace('{filename}', 'model.glb'));
  });

  it('a model imported into a session the person left before the upload ended does not take the preview of the session now open', async () => {
    let release: () => void = () => {};
    const gate = new Promise<void>((resolve) => { release = resolve; });
    const base = fakeFetch();
    vi.stubGlobal('fetch', (async (input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input) === routes.tasks) await gate;
      return base(input, init);
    }) as typeof fetch);
    const done = importDroppedModels(schema, [glb]);
    await settle();
    useChatStore.setState({ activeSessionId: 'session-other' });
    useWorkspaceStore.setState({ pendingPreviewTaskId: 'other-session-task' });
    release();
    await settle();
    expect(useWorkspaceStore.getState().pendingPreviewTaskId).toBe('other-session-task');
    finish('task-1', {}, 'session-other');
    await done;
    expect(toast.success.mock.calls[0][0]).toBe(messages['ui.studio.window_drop.model_imported_elsewhere'].replace('{filename}', 'model.glb'));
  });

  it('a model imported after the person switched session says where it went, and does not claim to be open', async () => {
    const done = importDroppedModels(schema, [glb]);
    await settle();
    useChatStore.setState({ activeSessionId: 'session-other' });
    finish('task-1', {}, 'session-other');
    await done;
    expect(toast.success.mock.calls[0][0]).toBe(messages['ui.studio.window_drop.model_imported_elsewhere'].replace('{filename}', 'model.glb'));
    // The stage of the other session is untouched.
    expect(useWorkspaceStore.getState().currentObject).toBeNull();
  });
});
