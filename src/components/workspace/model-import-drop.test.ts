// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { importDroppedModels, pickModelFiles } from '@/components/workspace/model-import-drop';
import { configureErrorReference } from '@/lib/problem-reference';
import { formatSizeLimit } from '@/lib/size-text';
import { taskFailedToastId } from '@/lib/workspace/completion-notice';
import { NO_SESSION_DROP_TOAST_ID } from '@/lib/workspace/window-drop';
import type { ProductSchema } from '@/lib/product-schema';
import type { TrackedTaskProjection } from '@/lib/workspace/task-projection';
import { useChatStore } from '@/store/chat-store';
import { useConnectivityStore } from '@/store/connectivity-store';
import { useWorkspaceStore } from '@/store/workspace-store';

// #955/#950: the import path against the real routes of the Schema, with the server faked at `fetch` and (for the
// upload, which reports progress) `XMLHttpRequest`: upload with the import purpose, prepare, grant, submit, then the
// stage opens the model once the Task has succeeded. The stage's button and the failure notice use the same path.
const schema = defaultCatalog.application as unknown as ProductSchema;
const messages = schema.content.messages;
const toast = vi.hoisted(() => ({
  loading: vi.fn((..._args: unknown[]) => 'toast-id'), success: vi.fn(), error: vi.fn(), info: vi.fn(), dismiss: vi.fn(), message: vi.fn(),
}));
vi.mock('sonner', () => ({ toast }));
const reportClientError = vi.hoisted(() => vi.fn());
vi.mock('@/lib/client-error-report', () => ({ reportClientError }));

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
/** `hold`: an upload stays open until a test ends it, so progress and a cancel can be exercised in the middle. */
let uploadMode: 'respond' | 'hold' | 'disconnect';
let uploads: FakeXHR[];
/** The `X-Request-ID` the server answers the upload with. */
let uploadRequestId: string | null;
/** When set, the Offering read waits for it and then finds no Offering. */
let offeringsGate: Promise<void> | null;
let grantStatus: { status: string; approved_by_policy: boolean };
// Task IDs a test dismisses stay remembered for the whole run (#651), so such a test gets IDs of its own.
let taskPrefix: string;

/** The upload as a browser reports it: progress events while sending, then load, error or abort. */
class FakeXHR {
  upload: { onprogress: ((event: { lengthComputable: boolean; loaded: number; total: number }) => void) | null } = { onprogress: null };
  onload: (() => void) | null = null;
  onerror: (() => void) | null = null;
  onabort: (() => void) | null = null;
  ontimeout: (() => void) | null = null;
  status = 0;
  responseText = '';
  aborted = false;
  method = '';
  url = '';
  open(method: string, url: string) { this.method = method; this.url = url; }
  getResponseHeader(name: string): string | null { return name.toLowerCase() === 'x-request-id' ? uploadRequestId : null; }
  send(body: unknown) {
    server.calls.push({ method: this.method, url: this.url, body });
    uploads.push(this);
    if (uploadMode === 'hold') return;
    queueMicrotask(() => { if (uploadMode === 'disconnect') this.onerror?.(); else this.respond(); });
  }
  respond() {
    const answer = uploadFailure
      ? uploadFailure
      : { status: 201, body: { [fields.id]: `asset-${server.calls.length}`, ...(uploadedType === undefined ? {} : { [fields.asset_type]: uploadedType }) } };
    this.status = answer.status;
    this.responseText = JSON.stringify(answer.body);
    this.onload?.();
  }
  abort() { this.aborted = true; this.onabort?.(); }
  progress(loaded: number, total: number) { this.upload.onprogress?.({ lengthComputable: true, loaded, total }); }
}

function fakeFetch(): typeof fetch {
  return (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? 'GET';
    const body = typeof init?.body === 'string' ? JSON.parse(init.body) : init?.body;
    server.calls.push({ method, url, body });
    const json = (data: unknown, status = 200) => new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } });
    if (url.startsWith(routes.offerings)) {
      if (offeringsGate) { await offeringsGate; return json({ offerings: [] }); }
      return json({ offerings: [offering] });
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
  uploadMode = 'respond';
  uploads = [];
  uploadRequestId = null;
  offeringsGate = null;
  reportClientError.mockClear();
  grantStatus = { status: 'approved', approved_by_policy: true };
  taskPrefix = 'task-';
  vi.stubGlobal('fetch', fakeFetch());
  vi.stubGlobal('XMLHttpRequest', FakeXHR);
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
    expect(toast.loading.mock.calls[0][0]).toBe(messages['ui.studio.window_drop.model_uploading'].replace('{filename}', 'model.glb').replace('{percent}', '0'));
    expect(toast.loading.mock.calls[1][0]).toBe(messages['ui.studio.window_drop.model_queued'].replace('{filename}', 'second.glb'));
    await settle();
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(1);
    expect(calls((call) => call.url === routes.tasks)).toHaveLength(1);
    finish('task-1');
    await settle();
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(2);
    // Its turn: the same notice now says it is being imported (its upload has ended, so no cancel is offered).
    expect(toast.loading).toHaveBeenLastCalledWith(messages['ui.studio.window_drop.model_importing'].replace('{filename}', 'second.glb'), { id: 'toast-id', cancel: undefined });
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
    expect(toast.error.mock.calls[0][1]).toMatchObject({ id: 'toast-id' });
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
    expect(toast.error.mock.calls[0][1]).toMatchObject({ id: taskFailedToastId('task-1') });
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

  it('leaving the session while the import runs says where the import goes on, not nothing', async () => {
    const done = importDroppedModels(schema, [glb]);
    await settle();
    // What opening another session from the session menu does: running tasks stay tracked, the session changes.
    useWorkspaceStore.getState().forgetEndedTasks();
    useWorkspaceStore.getState().clearSessionContext();
    useChatStore.setState({ activeSessionId: 'session-other' });
    await done;
    expect(useWorkspaceStore.getState().trackedTasks.map((task) => task.taskId)).toEqual(['task-1']);
    // Back in the session, the import that was left behind does not take the stage when it ends.
    useChatStore.setState({ activeSessionId: 'session-955' });
    finish('task-1');
    await settle();
    expect(useWorkspaceStore.getState().currentObject).toBeNull();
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
    // Left during the upload, before the Task exists; leaving later ends the wait (the case above).
    useChatStore.setState({ activeSessionId: 'session-other' });
    await settle();
    finish('task-1', {}, 'session-other');
    await done;
    expect(toast.success.mock.calls[0][0]).toBe(messages['ui.studio.window_drop.model_imported_elsewhere'].replace('{filename}', 'model.glb'));
    // The stage of the other session is untouched.
    expect(useWorkspaceStore.getState().currentObject).toBeNull();
  });
});

describe('the stage import entry (#950)', () => {
  /** The notice's one-step "choose another file": its action must open the picker. */
  const reselectOf = (options: unknown) => (options as { action: { label: string; onClick: () => void } }).action;
  const pickers = () => Array.from(document.querySelectorAll<HTMLInputElement>('input[type=file][data-model-import-picker]'));
  afterEach(() => { pickers().forEach((input) => input.remove()); });

  it('the picker offers exactly the Schema formats and several files; the chosen files are imported', async () => {
    const click = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(() => undefined);
    pickModelFiles(schema);
    const [input] = pickers();
    expect(click).toHaveBeenCalledTimes(1);
    expect(input.accept).toBe(profile.formats.map((format) => format.extension).join(','));
    expect(input.multiple).toBe(true);
    // Not a table of this file: a format the Schema adds is taken at once.
    const extended = { ...schema, runtime: { ...schema.runtime, input_assets: { ...schema.runtime.input_assets, model_import: { ...profile, formats: [...profile.formats, { id: 'fbx', extension: '.fbx', media_type: 'model/fbx' }] } } } } as ProductSchema;
    pickModelFiles(extended);
    expect(pickers()).toHaveLength(1);
    expect(pickers()[0].accept).toBe(`${profile.formats.map((format) => format.extension).join(',')},.fbx`);
    pickers()[0].remove();
    pickModelFiles(schema);
    const chosen = pickers()[0];
    Object.defineProperty(chosen, 'files', { value: [glb] });
    chosen.dispatchEvent(new Event('change'));
    // The throwaway input is gone once it answered, and the import ran: upload, then the person-submitted Task.
    expect(pickers()).toHaveLength(0);
    await settle();
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(1);
    finish('task-1');
    await settle();
    expect(useWorkspaceStore.getState().currentObject).toMatchObject({ taskId: 'task-1', kind: 'model' });
    click.mockRestore();
  });

  it('a dismissed picker leaves nothing behind and imports nothing', () => {
    const click = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(() => undefined);
    pickModelFiles(schema);
    pickers()[0].dispatchEvent(new Event('cancel'));
    expect(pickers()).toHaveLength(0);
    expect(server.calls).toHaveLength(0);
    click.mockRestore();
  });

  it('a file over 50 MiB (the picture ceiling) but under the import ceiling is uploaded: the entry is not stopped by the old limit', async () => {
    const big = new File(['x'], 'big.glb', { type: '' });
    Object.defineProperty(big, 'size', { value: schema.runtime.input_assets.upload_max_bytes + 1024 });
    expect(big.size).toBeLessThan(profile.max_bytes);
    const done = importDroppedModels(schema, [big]);
    await settle();
    expect(toast.error).not.toHaveBeenCalled();
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(1);
    finish('task-1');
    await done;
  });

  it('shows the upload progress as a percentage of the bytes sent, and stops offering cancel once the bytes are with the server', async () => {
    uploadMode = 'hold';
    const done = importDroppedModels(schema, [glb]);
    await settle();
    expect(uploads).toHaveLength(1);
    uploads[0].progress(25, 100);
    uploads[0].progress(50, 200);
    uploads[0].progress(100, 200);
    const said = toast.loading.mock.calls.map((call) => call[0]);
    expect(said).toContain(messages['ui.studio.window_drop.model_uploading'].replace('{filename}', 'model.glb').replace('{percent}', '25'));
    expect(said).toContain(messages['ui.studio.window_drop.model_uploading'].replace('{filename}', 'model.glb').replace('{percent}', '50'));
    // The same notice is updated, not stacked; every update keeps the cancel while the upload runs.
    const progressUpdates = toast.loading.mock.calls.filter((call) => String(call[0]).includes('25%') || String(call[0]).includes('50%'));
    for (const call of progressUpdates) expect(call[1]).toMatchObject({ id: 'toast-id', cancel: { label: messages['ui.studio.window_drop.model_cancel'] } });
    uploads[0].respond();
    await settle();
    expect(toast.loading).toHaveBeenLastCalledWith(messages['ui.studio.window_drop.model_importing'].replace('{filename}', 'model.glb'), { id: 'toast-id', cancel: undefined });
    finish('task-1');
    await done;
  });

  it('canceling during the upload aborts it, creates no Task and lets the next file go on', async () => {
    uploadMode = 'hold';
    const done = importDroppedModels(schema, [glb, rigged]);
    await settle();
    const cancel = (toast.loading.mock.calls[0][1] as { cancel: { label: string; onClick: () => void } }).cancel;
    expect(cancel.label).toBe(messages['ui.studio.window_drop.model_cancel']);
    cancel.onClick();
    await settle();
    expect(uploads[0].aborted).toBe(true);
    expect(toast.info).toHaveBeenCalledWith(messages['ui.studio.window_drop.model_canceled'].replace('{filename}', 'model.glb'));
    // Not under the loading toast's ID: sonner deletes the toast whose cancel was pressed, by that ID, a moment later.
    expect(vi.mocked(toast.info).mock.calls.at(-1)?.[1]).toBeUndefined();
    expect(toast.error).not.toHaveBeenCalled();
    // The second file's upload has started on its own.
    expect(uploads).toHaveLength(2);
    expect(calls((call) => call.url === routes.task_prepare)).toHaveLength(0);
    uploads[1].respond();
    await settle();
    finish('task-1');
    await done;
    expect(calls((call) => call.url === routes.tasks)).toHaveLength(1);
    expect(useWorkspaceStore.getState().currentObject).toMatchObject({ taskId: 'task-1' });
  });

  it('a file canceled while it waits behind another import is never uploaded', async () => {
    const second = new File(['glTF'], 'second.glb', { type: '' });
    uploadMode = 'hold';
    const done = importDroppedModels(schema, [glb, second]);
    (toast.loading.mock.calls[1][1] as { cancel: { onClick: () => void } }).cancel.onClick();
    // Said at once, not when its turn comes (the first upload is still running).
    expect(toast.info).toHaveBeenCalledWith(messages['ui.studio.window_drop.model_canceled'].replace('{filename}', 'second.glb'));
    toast.info.mockClear();
    await settle();
    uploads[0].respond();
    await settle();
    finish('task-1');
    await done;
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(1);
    // And not said a second time when its turn comes.
    expect(toast.info).not.toHaveBeenCalled();
  });

  it('a cancel pressed as the upload ends (its button still on screen) is honored: no Task, one canceled notice', async () => {
    uploadMode = 'hold';
    const done = importDroppedModels(schema, [glb]);
    await settle();
    const cancel = (toast.loading.mock.calls[0][1] as { cancel: { onClick: () => void } }).cancel;
    // The server has answered; the person's click lands before the notice drops its cancel.
    uploads[0].respond();
    cancel.onClick();
    await done;
    expect(calls((call) => call.url === routes.task_prepare)).toHaveLength(0);
    expect(toast.info).toHaveBeenCalledTimes(1);
    expect(toast.info).toHaveBeenCalledWith(messages['ui.studio.window_drop.model_canceled'].replace('{filename}', 'model.glb'));
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('a cancel pressed as the server refuses the upload is honored too: one canceled notice, no failure', async () => {
    uploadMode = 'hold';
    uploadFailure = { status: 422, body: { detail: 'not a model', user_facing: true } };
    const done = importDroppedModels(schema, [glb]);
    await settle();
    const cancel = (toast.loading.mock.calls[0][1] as { cancel: { onClick: () => void } }).cancel;
    uploads[0].respond();
    cancel.onClick();
    await done;
    expect(calls((call) => call.url === routes.task_prepare)).toHaveLength(0);
    expect(toast.info).toHaveBeenCalledTimes(1);
    expect(toast.info).toHaveBeenCalledWith(messages['ui.studio.window_drop.model_canceled'].replace('{filename}', 'model.glb'));
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('a cancel pressed while the import Offering is read is the answer, not "import unavailable"', async () => {
    let release: () => void = () => undefined;
    offeringsGate = new Promise<void>((resolve) => { release = resolve; });
    const done = importDroppedModels(schema, [glb]);
    await settle();
    (toast.loading.mock.calls[0][1] as { cancel: { onClick: () => void } }).cancel.onClick();
    release();
    await done;
    expect(uploads).toHaveLength(0);
    expect(toast.info).toHaveBeenCalledTimes(1);
    expect(toast.info).toHaveBeenCalledWith(messages['ui.studio.window_drop.model_canceled'].replace('{filename}', 'model.glb'));
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('a failure found in the upload answer carries the upload\'s own request ID, in the notice and in the report', async () => {
    const reference = '（错误 ID：{id}）';
    configureErrorReference(reference);
    uploadRequestId = 'req_0123456789abcdef';
    uploadedType = 'not-an-import-source';
    try {
      await importDroppedModels(schema, [glb]);
    } finally {
      configureErrorReference(undefined);
    }
    expect(calls((call) => call.url === routes.task_prepare)).toHaveLength(0);
    expect(toast.error).toHaveBeenCalledTimes(1);
    expect(toast.error.mock.calls[0][0]).toContain(reference.replace('{id}', 'req_0123456789abcdef'));
    expect(reportClientError).toHaveBeenCalledTimes(1);
    expect(reportClientError).toHaveBeenCalledWith('model-import-drop', expect.any(Error), { requestId: 'req_0123456789abcdef' });
  });

  it('a lost upload is reported with what happened, not a bare Error', async () => {
    uploadMode = 'disconnect';
    await importDroppedModels(schema, [glb]);
    expect(reportClientError).toHaveBeenCalledTimes(1);
    expect((reportClientError.mock.calls[0][1] as Error).message).toBe('import upload connection lost');
  });

  it('an upload answered 401 marks the login as ended, as the global fetch watch does for every other API call', async () => {
    useConnectivityStore.setState({ sessionExpired: false });
    uploadFailure = { status: 401, body: { detail: 'unauthorized' } };
    await importDroppedModels(schema, [glb]);
    expect(useConnectivityStore.getState().sessionExpired).toBe(true);
    expect(calls((call) => call.url === routes.tasks)).toHaveLength(0);
    useConnectivityStore.setState({ sessionExpired: false });
  });

  it('a connection lost during the upload says so, creates no Task, and offers one step to choose again', async () => {
    uploadMode = 'disconnect';
    const click = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(() => undefined);
    await importDroppedModels(schema, [glb]);
    expect(calls((call) => call.url === routes.tasks)).toHaveLength(0);
    expect(toast.error).toHaveBeenCalledTimes(1);
    expect(toast.error.mock.calls[0][0]).toBe(messages['ui.studio.window_drop.model_upload_interrupted'].replace('{filename}', 'model.glb'));
    const action = reselectOf(toast.error.mock.calls[0][1]);
    expect(action.label).toBe(messages['ui.studio.window_drop.model_reselect']);
    action.onClick();
    expect(pickers()).toHaveLength(1);
    expect(click).toHaveBeenCalled();
    click.mockRestore();
  });

  it('every failure keeps its notice until closed and carries the one-step choose-again: the server refusal, the failed Task, a file over the ceiling', async () => {
    uploadFailure = { status: 413, body: { detail: '超过上限。', user_facing: true } };
    const huge = new File(['x'], 'huge.stl', { type: '' });
    Object.defineProperty(huge, 'size', { value: profile.max_bytes + 1 });
    await importDroppedModels(schema, [huge, glb]);
    for (const call of toast.error.mock.calls) {
      expect(reselectOf(call[1]).label).toBe(messages['ui.studio.window_drop.model_reselect']);
      expect(call[1]).toMatchObject({ closeButton: true, duration: Number.POSITIVE_INFINITY });
    }
    expect(toast.error).toHaveBeenCalledTimes(2);
    expect(toast.error.mock.calls[0][0]).toContain('huge.stl');
    expect(toast.error.mock.calls[1][0]).toContain('超过上限。');
    uploadFailure = null;
    toast.error.mockClear();
    const done = importDroppedModels(schema, [rigged]);
    await settle();
    finish('task-1', { state: 'FAILED', downloadables: [], assets: [], failure: { failureClass: 'invalid_input', detail: '这个文件无法导入。', retryable: false, ambiguous: false } });
    await done;
    expect(reselectOf(toast.error.mock.calls[0][1]).label).toBe(messages['ui.studio.window_drop.model_reselect']);
  });
});

// #1068: the three entry boundaries left by #950's review.
describe('the import entry boundaries (#1068)', () => {
  const reselectOf = (options: unknown) => (options as { action?: { label: string; onClick: () => void } }).action;
  const pickers = () => Array.from(document.querySelectorAll<HTMLInputElement>('input[type=file][data-model-import-picker]'));
  afterEach(() => { pickers().forEach((input) => input.remove()); });
  const choose = (files: File[]) => {
    pickModelFiles(schema);
    const [input] = pickers();
    Object.defineProperty(input, 'files', { value: files });
    input.dispatchEvent(new Event('change'));
  };

  it('takes the cancel away when the last byte is sent, before the server answers, so a cancel can no longer leave an asset nothing refers to', async () => {
    uploadMode = 'hold';
    const done = importDroppedModels(schema, [glb]);
    await settle();
    const uploadingCancel = (toast.loading.mock.calls[0][1] as { cancel: { onClick: () => void } }).cancel;
    uploads[0].progress(100, 200);
    expect(toast.loading.mock.calls.at(-1)?.[1]).toMatchObject({ cancel: { label: messages['ui.studio.window_drop.model_cancel'] } });
    // The whole file is sent; the server has not answered yet.
    uploads[0].progress(200, 200);
    expect(toast.loading).toHaveBeenLastCalledWith(messages['ui.studio.window_drop.model_importing'].replace('{filename}', 'model.glb'), { id: 'toast-id', cancel: undefined });
    // A late progress event does not bring the cancel back or write "100%".
    const before = toast.loading.mock.calls.length;
    uploads[0].progress(200, 200);
    uploads[0].progress(150, 200);
    expect(toast.loading.mock.calls).toHaveLength(before);
    expect(uploads[0].aborted).toBe(false);
    uploads[0].respond();
    await settle();
    // Nothing was aborted, so the import was submitted: the file the server stored is referenced.
    expect(calls((call) => call.url === routes.task_prepare)).toHaveLength(1);
    expect(uploadingCancel).toBeDefined();
    finish('task-1');
    await done;
    expect(toast.info).not.toHaveBeenCalled();
  });

  it('without an available import Offering the notice says so once, offers no "choose another file" that would meet the same refusal, and uploads nothing', async () => {
    offeringsGate = Promise.resolve();
    const second = new File(['glTF'], 'second.glb', { type: '' });
    await importDroppedModels(schema, [glb, second]);
    expect(uploads).toHaveLength(0);
    expect(toast.error).toHaveBeenCalledTimes(1);
    expect(toast.error).toHaveBeenCalledWith(messages['ui.studio.window_drop.model_unavailable'], expect.objectContaining({ closeButton: true, duration: Number.POSITIVE_INFINITY }));
    expect(reselectOf(toast.error.mock.calls[0][1])).toBeUndefined();
    // The second file's waiting notice is taken away rather than left spinning.
    expect(toast.dismiss).toHaveBeenCalledTimes(1);
  });

  it('the picker switched to "all files": a non-model is refused before any byte is uploaded, in words for the picker, with the one-step choose-again', async () => {
    const click = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(() => undefined);
    choose([new File(['x'], 'notes.txt', { type: 'text/plain' })]);
    await settle();
    expect(uploads).toHaveLength(0);
    expect(server.calls).toHaveLength(0);
    expect(toast.error).toHaveBeenCalledTimes(1);
    const formats = profile.formats.map((format) => format.extension.replace(/^\./, '').toUpperCase()).join(messages['ui.studio.window_drop.format_separator']);
    const text = toast.error.mock.calls[0][0] as string;
    expect(text).toBe(messages['ui.studio.window_drop.model_picker_unsupported']
      .replace('{count}', '1').replace('{filename}', 'notes.txt').replace('{formats}', formats).replace('{limit}', formatSizeLimit(profile.max_bytes)));
    // Not the drop's sentence, which sends people to drop pictures.
    expect(text).not.toContain('图片');
    expect(reselectOf(toast.error.mock.calls[0][1])?.label).toBe(messages['ui.studio.window_drop.model_reselect']);
    expect(toast.error.mock.calls[0][1]).toMatchObject({ closeButton: true, duration: Number.POSITIVE_INFINITY });
    click.mockRestore();
  });

  // #1166: the notice stays until closed, so choosing a wrong file again must replace it, not stack another one.
  it('choosing wrong files again replaces the picker notice: it carries one fixed ID', async () => {
    const click = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(() => undefined);
    choose([new File(['x'], 'notes.txt', { type: 'text/plain' })]);
    await settle();
    choose([new File(['x'], 'other.pdf', { type: 'application/pdf' })]);
    await settle();
    expect(toast.error).toHaveBeenCalledTimes(2);
    const ids = toast.error.mock.calls.map((call) => (call[1] as { id?: string | number }).id);
    expect(ids[0]).toBeDefined();
    expect(ids[1]).toBe(ids[0]);
    click.mockRestore();
  });

  it('a mixed choice imports the models and says once which files were left out; the count form is used for several', async () => {
    const click = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(() => undefined);
    choose([new File(['x'], 'a.pdf'), glb, new File(['x'], 'b.png')]);
    await settle();
    expect(toast.error).toHaveBeenCalledTimes(1);
    expect(toast.error.mock.calls[0][0]).toContain('有 2 个文件不是可导入的 3D 模型');
    expect(toast.error.mock.calls[0][0]).toContain('a.pdf');
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(1);
    finish('task-1');
    await settle();
    expect(useWorkspaceStore.getState().currentObject).toMatchObject({ taskId: 'task-1', kind: 'model' });
    click.mockRestore();
  });

  it('the extension decides, in any case; a model the Schema lists is never held back by the picker check', async () => {
    const click = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(() => undefined);
    choose([new File(['glTF'], 'SHOUT.GLB', { type: '' })]);
    await settle();
    expect(toast.error).not.toHaveBeenCalled();
    expect(calls((call) => call.method === 'POST' && call.url.startsWith(routes.assets))).toHaveLength(1);
    finish('task-1');
    await settle();
    click.mockRestore();
  });
});
