import { toast } from 'sonner';

import { prepareDirectTask, submitDirectTask } from '@/components/workspace/canvas-image-actions';
import { fetchCapabilityOfferings, offeringFixedValues, pickDefaultOffering, type OfferingWire } from '@/lib/agent-offerings';
import { reportClientError } from '@/lib/client-error-report';
import { RequestFailure, problemReason, problemRequestId, reasonOf, requestIdOf, withErrorReference } from '@/lib/problem-reference';
import { schemaCountMessage, schemaMessage, schemaText, type ProductSchema } from '@/lib/product-schema';
import { taskFailedToastId } from '@/lib/workspace/completion-notice';
import { isDismissedTask } from '@/lib/workspace/dismissed-tasks';
import { findTaskState, resolveErrorText, viewableModelAsset } from '@/lib/workspace/task-projection';
import { isImportModelFile, MODEL_IMPORT_CAPABILITY, modelImportProfile, modelImportTextValues } from '@/lib/workspace/model-import-files';
import { NO_SESSION_DROP_TOAST_ID } from '@/lib/workspace/window-drop';
import { useChatStore } from '@/store/chat-store';
import { useConnectivityStore } from '@/store/connectivity-store';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

/**
 * 3D files become the session's model, opened on the stage, in one gesture (#955 drop, #950 the stage's import
 * button and the failure notice's "choose another file": one path for all three). The path is the one the import
 * Offering (#949) defines: upload with the Schema's import purpose (`import-source`, #953), prepare, grant and
 * submit as the person (a direct submission, #313: the person's own click is the approval, so a window checkpoint
 * needs no card), then register the Task so the stage opens the result once it has succeeded. Everything the page
 * says is Schema text; the formats and the ceiling are the Schema's `model_import`, not a table of this file. The
 * import is free and local: no upstream is called. A hundred-MiB upload shows its progress and can be canceled; a
 * refusal or a lost connection says why and offers one step to choose again (#700).
 */

const IMPORT_CAPABILITY = MODEL_IMPORT_CAPABILITY;

class ImportUploadError extends Error {
  /** The upload's own request ID, when the server answered: an XHR is not seen by the fetch tracking, so it is carried here. */
  readonly requestId: string;

  constructor(message: string, requestId = '') {
    super(message);
    this.requestId = requestId;
  }
}
/** The person canceled the import (before, during, or as the upload ended). */
class ImportCanceled extends Error {}
/** The connection was lost or timed out before the server answered the upload. */
class ImportUploadInterrupted extends Error {}

/**
 * One multipart POST with upload progress (`fetch` reports none). Resolves with the parsed answer; rejects with
 * `ImportCanceled` when the signal fires and `ImportUploadInterrupted` when the connection drops or times out.
 */
function sendUpload(url: string, body: FormData, signal: AbortSignal, onProgress: (loaded: number, total: number) => void): Promise<{ status: number; payload: unknown; requestId: string }> {
  return new Promise((resolve, reject) => {
    if (signal.aborted) { reject(new ImportCanceled()); return; }
    const request = new XMLHttpRequest();
    const onAbort = () => request.abort();
    signal.addEventListener('abort', onAbort, { once: true });
    const done = () => signal.removeEventListener('abort', onAbort);
    request.open('POST', url);
    request.upload.onprogress = (event) => { if (event.lengthComputable) onProgress(event.loaded, event.total); };
    request.onload = () => {
      done();
      // The global `fetch` wrapper (`watchConnectivity`) never sees an XHR: a 401 here must still say the login ended.
      if (request.status === 401) useConnectivityStore.getState().markSessionExpired();
      let payload: unknown = null;
      try { payload = JSON.parse(request.responseText); } catch { /* an answer that is not JSON has no reason to read */ }
      resolve({ status: request.status, payload, requestId: problemRequestId({ request_id: request.getResponseHeader('X-Request-ID') ?? '' }) });
    };
    request.onabort = () => { done(); reject(new ImportCanceled()); };
    // Named, so the client error report (#233) says what happened rather than a bare "Error".
    request.onerror = () => { done(); reject(new ImportUploadInterrupted('import upload connection lost')); };
    request.ontimeout = () => { done(); reject(new ImportUploadInterrupted('import upload timed out')); };
    request.send(body);
  });
}

/** Uploads the file as an import source (`purpose=model_import`) and returns the asset ID the server stored it under. */
async function uploadImportSource(
  schema: ProductSchema, file: File, signal: AbortSignal, onProgress: (loaded: number, total: number) => void,
): Promise<string> {
  const input = schema.runtime.input_assets;
  const profile = modelImportProfile(schema);
  if (!profile) throw new ImportUploadError('model import is not declared');
  const route = schema.runtime.http.routes.assets;
  const query = new URLSearchParams({ [profile.purpose_parameter]: profile.purpose }).toString();
  const body = new FormData();
  body.append(input.upload_field_name, file, file.name);
  const response = await sendUpload(`${route}${route.includes('?') ? '&' : '?'}${query}`, body, signal, onProgress);
  const ok = response.status >= 200 && response.status < 300;
  if (!ok) throw new RequestFailure(`import upload ${response.status}`, problemRequestId(response.payload) || response.requestId, problemReason(response.payload));
  const fields = input.api.fields;
  const record = response.payload !== null && typeof response.payload === 'object' ? response.payload as Record<string, unknown> : {};
  const assetId = record[fields.id];
  if (typeof assetId !== 'string' || assetId === '') throw new ImportUploadError('import upload returned no asset ID', response.requestId);
  // The response names the stored type (#950); anything but the import type means the purpose was not read. An older
  // server that names none is accepted: the import step itself refuses an asset that is not an import source.
  const stored = record[fields.asset_type];
  if (stored !== undefined && stored !== profile.asset_type) throw new ImportUploadError('import upload was not stored as an import source', response.requestId);
  return assetId;
}

/** Prepares, grants and submits one import; returns the Task ID. */
async function submitImport(schema: ProductSchema, offering: OfferingWire, assetId: string, sessionId: string, filename: string): Promise<string> {
  const parameter = offering.parameters?.find((item) => item.semantic === 'import-source');
  if (!parameter) throw new ImportUploadError('import offering has no import-source parameter');
  const pending = await prepareDirectTask(schema.runtime.http.routes, {
    capability: IMPORT_CAPABILITY,
    offering_id: offering.id,
    session_id: sessionId,
    input: { ...offeringFixedValues(offering), [parameter.name]: assetId },
  }, sessionId, offering.id, filename);
  const taskId = await submitDirectTask(schema, pending);
  if (!taskId) throw new ImportUploadError('import task accepted without id');
  return taskId;
}

/**
 * Makes a successful import the stage's object, as the drop promised. The Task was registered with the default
 * preview, but that is one slot: a Task registered after it (an Agent's step) takes it away, and the success would
 * then be announced with nothing on the stage. A result is held back behind its pill while the person paints on
 * another object, as every result is (`applyTaskDetail`); another Task waiting to preview keeps waiting. Says where
 * the model is, so the notice tells the truth: on the stage, held behind the pill (#700: the painting is not
 * interrupted), or nowhere (no model the viewer can show). Changing the session ends the wait before this
 * (`untilTaskEnds`), so a model whose import was left behind is not opened when the person comes back.
 */
type StagePlacement = 'opened' | 'held' | 'none';

function openOnStage(task: TrackedTask, sessionId: string): StagePlacement {
  const store = useWorkspaceStore.getState();
  if (store.currentObject?.taskId === task.taskId) return 'opened';
  if (store.pendingResult?.taskId === task.taskId) return 'held';
  const model = viewableModelAsset(task.downloadables);
  if (!model) return 'none';
  const result = { taskId: task.taskId, kind: 'model' as const, url: model.url, assetId: model.id, sessionId };
  if (store.paintToolActive && store.currentObject && store.currentObject.taskId !== task.taskId) {
    useWorkspaceStore.setState({ pendingResult: result });
    return 'held';
  }
  // `setCurrentObject` forgets the Task waiting to preview and the result held behind its pill; both belong to other
  // Tasks here and stay, as they do when `applyTaskDetail` opens a result.
  const waiting = store.pendingPreviewTaskId;
  const held = store.pendingResult;
  store.setCurrentObject(result);
  const kept = {
    ...(waiting && waiting !== task.taskId ? { pendingPreviewTaskId: waiting } : {}),
    ...(held && held.taskId !== task.taskId ? { pendingResult: held } : {}),
  };
  if (Object.keys(kept).length > 0) useWorkspaceStore.setState(kept);
  return 'opened';
}

const PLACEMENT_TEXT: Record<StagePlacement, string> = {
  opened: 'ui.studio.window_drop.model_opened',
  held: 'ui.studio.window_drop.model_imported_held',
  none: 'ui.studio.window_drop.model_imported',
};

/**
 * Resolves with the Task once it ended, or null when it left the task list (cleared) or the open session changed
 * meanwhile: the Task is still followed then, but the import no longer waits for it.
 */
function untilTaskEnds(taskId: string): Promise<TrackedTask | null> {
  return new Promise((resolve) => {
    const check = (): boolean => {
      const task = useWorkspaceStore.getState().trackedTasks.find((item) => item.taskId === taskId);
      if (task && !task.terminal && !task.notFound) return false;
      stop();
      resolve(task ?? null);
      return true;
    };
    const stopTasks = useWorkspaceStore.subscribe(() => { check(); });
    const stopSession = useChatStore.subscribe((state, previous) => {
      if (state.activeSessionId === previous.activeSessionId) return;
      stop();
      resolve(null);
    });
    const stop = () => { stopTasks(); stopSession(); };
    check();
  });
}

// One import runs at a time: the stage is opened by each success in turn, so the last one to succeed is the one on
// the stage, and no two imports race for it. The count is not limited (#700); the next drop waits behind this one.
let running: Promise<void> = Promise.resolve();
/** Batches queued or running; a drop made while one is, waits, and says so. */
let pendingBatches = 0;

/** One notice for "the picker was given files that are not models": choosing wrong again replaces it instead of stacking (#1166). */
const PICKER_UNSUPPORTED_TOAST_ID = 'model-import-picker-unsupported';

/** What a failure notice carries: it stays until the person closes it or acts on it, and offers one step to choose again (#700). */
function reselectOptions(schema: ProductSchema) {
  return {
    action: { label: schemaText(schema, 'ui.studio.window_drop.model_reselect'), onClick: () => pickModelFiles(schema) },
    closeButton: true, duration: Number.POSITIVE_INFINITY,
  };
}

/**
 * Opens the system file picker with the Schema's import formats and imports what is chosen (the stage's import
 * button, and the "choose another file" of a failure notice). Must run inside the click that asks for it: a browser
 * opens a picker only for a user gesture. The picker is a throwaway input, removed once it answers or is dismissed.
 */
export function pickModelFiles(schema: ProductSchema): void {
  const profile = modelImportProfile(schema);
  if (!profile) { toast.error(schemaText(schema, 'ui.studio.window_drop.model_unavailable')); return; }
  document.querySelectorAll('[data-model-import-picker]').forEach((stale) => stale.remove());
  const input = document.createElement('input');
  input.type = 'file';
  input.multiple = true;
  input.accept = profile.formats.map((format) => format.extension).join(',');
  input.hidden = true;
  input.tabIndex = -1;
  input.setAttribute('data-model-import-picker', '');
  input.setAttribute('data-testid', 'model-import-picker');
  const remove = () => input.remove();
  input.addEventListener('change', () => {
    const files = Array.from(input.files ?? []);
    remove();
    // The picker can be switched to "all files". A file whose extension the Schema does not list as an import format
    // would be uploaded whole (up to the ceiling) only to be refused by the server by that same extension, so it is
    // said here, before the upload, in words for the picker (the drop's text sends people to drop pictures) (#1068).
    // The refusal is the same one the server would give; nothing new is limited (#700).
    const unsupported = files.filter((file) => !isImportModelFile(file, profile));
    if (unsupported.length > 0) {
      toast.error(schemaCountMessage(schema, 'ui.studio.window_drop.model_picker_unsupported', unsupported.length, {
        count: unsupported.length, filename: unsupported[0].name, ...modelImportTextValues(schema),
      }), { ...reselectOptions(schema), id: PICKER_UNSUPPORTED_TOAST_ID });
    }
    const models = files.filter((file) => !unsupported.includes(file));
    if (models.length > 0) void importDroppedModels(schema, models);
  });
  input.addEventListener('cancel', remove);
  document.body.appendChild(input);
  input.click();
}

/** Imports 3D files (dropped, or chosen with the stage's button), one after another; resolves when the whole batch is done. */
export function importDroppedModels(schema: ProductSchema, files: readonly File[]): Promise<void> {
  const sessionId = useChatStore.getState().activeSessionId;
  if (!sessionId) { toast.error(schemaText(schema, 'ui.studio.window_drop.no_session'), { id: NO_SESSION_DROP_TOAST_ID }); return Promise.resolve(); }
  const profile = modelImportProfile(schema);
  if (!profile) { toast.error(schemaText(schema, 'ui.studio.window_drop.model_unavailable')); return Promise.resolve(); }
  const reselect = reselectOptions(schema);
  // Over the ceiling: said now, with the limit and the formats, and the rest of the drop goes on (one step to retry).
  const tooLarge = files.filter((file) => file.size > profile.max_bytes);
  if (tooLarge.length > 0) {
    toast.error(schemaCountMessage(schema, 'ui.studio.window_drop.model_too_large', tooLarge.length, {
      count: tooLarge.length, filename: tooLarge[0].name, ...modelImportTextValues(schema),
    }), reselect);
  }
  const batch = files.filter((file) => !tooLarge.includes(file));
  if (batch.length === 0) return Promise.resolve();

  // Every file is said at the drop, not when its turn comes: a file waiting behind an earlier import (of this drop or
  // of one before it) would otherwise show nothing, and the drop would read as ignored. A waiting file is said to be
  // waiting, and the same notice turns into "uploading" when its turn comes. Each has its own cancel until its upload
  // has ended (the import itself is local and short).
  const busy = pendingBatches > 0;
  pendingBatches += 1;
  const cancelLabel = schemaText(schema, 'ui.studio.window_drop.model_cancel');
  const controllers = batch.map(() => new AbortController());
  // sonner removes the toast whose "cancel" was pressed right after the handler, 200 ms later and by its ID, so the
  // answer is a toast of its own: under the same ID it would be taken away with the loading one (Chromium).
  const canceledToast = (filename: string) => toast.info(schemaMessage(schema, 'ui.studio.window_drop.model_canceled', { filename }));
  // A file still waiting its turn is said to be canceled at once, not when its turn comes (which may be minutes later).
  const started = batch.map(() => false);
  const cancelOf = (index: number) => ({
    label: cancelLabel,
    onClick: () => {
      if (controllers[index].signal.aborted) return;
      controllers[index].abort();
      if (!started[index]) canceledToast(batch[index].name);
    },
  });
  const toastIds = batch.map((file, index) => toast.loading(schemaMessage(
    schema, busy || index > 0 ? 'ui.studio.window_drop.model_queued' : 'ui.studio.window_drop.model_uploading', { filename: file.name, percent: '0' },
  ), { cancel: cancelOf(index) }));
  const run = running.then(async () => {
    let offering: OfferingWire | null | undefined;
    for (const [index, file] of batch.entries()) {
      const toastId = toastIds[index];
      const signal = controllers[index].signal;
      const failed = (reason: string, cause?: unknown, id: string | number = toastId, plainKey = 'ui.studio.window_drop.model_failed_plain') => {
        const text = reason
          ? schemaMessage(schema, 'ui.studio.window_drop.model_failed', { filename: file.name, reason })
          : schemaMessage(schema, plainKey, { filename: file.name });
        // Under the task's failure notice ID this updates that notice (sonner merges the options): its description
        // repeats the file name and the reason this text already says, so it is cleared.
        toast.error(withErrorReference(text, cause), { id, description: undefined, cancel: undefined, ...reselect });
      };
      // Canceled while it waited: the cancel already said so.
      if (signal.aborted) continue;
      started[index] = true;
      const uploading = (percent: number | null) => toast.loading(schemaMessage(
        schema, percent === null ? 'ui.studio.window_drop.model_importing' : 'ui.studio.window_drop.model_uploading', { filename: file.name, percent: String(percent ?? 0) },
      ), { id: toastId, cancel: cancelOf(index) });
      uploading(0);
      // Set once the import is being submitted: from then on no cancel is offered, so a cancel is no longer the answer.
      let submitting = false;
      try {
        offering ??= pickDefaultOffering(await fetchCapabilityOfferings(schema, IMPORT_CAPABILITY));
        // Canceled while the Offering was read: the cancel is the answer, not "unavailable".
        if (signal.aborted) throw new ImportCanceled();
        if (!offering) {
          // Said once for the whole batch, and without "choose another file": choosing again meets the same refusal (#1068).
          toast.error(schemaText(schema, 'ui.studio.window_drop.model_unavailable'), { id: toastId, cancel: undefined, closeButton: true, duration: Number.POSITIVE_INFINITY });
          for (const later of toastIds.slice(index + 1)) toast.dismiss(later);
          break;
        }
        let shown = 0;
        // The last byte is on its way: the server may already have stored the file by the time it answers, and a cancel
        // after that would leave an asset nothing refers to (#1068). So the cancel is taken away here, at 100%, and not
        // only when the answer arrives.
        let handedOver = false;
        const assetId = await uploadImportSource(schema, file, signal, (loaded, total) => {
          if (handedOver) return;
          if (loaded >= total) {
            handedOver = true;
            toast.loading(schemaMessage(schema, 'ui.studio.window_drop.model_importing', { filename: file.name }), { id: toastId, cancel: undefined });
            return;
          }
          const percent = Math.min(100, Math.floor((loaded / Math.max(total, 1)) * 100));
          if (percent !== shown) { shown = percent; uploading(percent); }
        });
        // A cancel pressed as the upload ended (its button was still on screen) is honored: no import is submitted.
        if (signal.aborted) throw new ImportCanceled();
        submitting = true;
        // The bytes are with the server: what is left is the local import. It is not canceled from here.
        toast.loading(schemaMessage(schema, 'ui.studio.window_drop.model_importing', { filename: file.name }), { id: toastId, cancel: undefined });
        const taskId = await submitImport(schema, offering, assetId, sessionId, file.name);
        // Registered with the default preview: the stage opens the model when the Task succeeds (and not before). Once
        // the person has left the session it was dropped in, it does not take the preview of the session now open.
        useWorkspaceStore.getState().registerTask({
          taskId, sessionId, capability: IMPORT_CAPABILITY, prompt: file.name,
          progressMaximum: schema.runtime.frontend.percentage_multiplier,
          ...(useChatStore.getState().activeSessionId === sessionId ? {} : { autoPreview: false }),
        });
        const task = await untilTaskEnds(taskId);
        if (!task) {
          // Cleared by the person (the X on its card): nothing more to say. Null because the person left the session:
          // the import goes on there, and the person is told where to find it.
          if (isDismissedTask(taskId)) toast.dismiss(toastId);
          else toast.info(schemaMessage(schema, 'ui.studio.window_drop.model_continues_elsewhere', { filename: file.name }), { id: toastId });
          continue;
        }
        if (findTaskState(schema.task_states, task.state)?.outcome === 'canceled') { toast.dismiss(toastId); continue; }
        if (task.failure || task.notFound || task.downloadables.length === 0) {
          // The Task's failure detail is the Schema's own sentence for the specific reason (a file the import cannot
          // read, #949; the server resolves it in the reader's language) or an `error.*` vocabulary key: resolved
          // through the Schema like every other task failure.
          // Said under the task's failure notice ID, so the general "task failed" notice and this one are one toast.
          toast.dismiss(toastId);
          // The same reason the general notice reads (the detail, else the live error), so replacing it loses nothing.
          failed(resolveErrorText(schema.content.messages, task.failure?.detail || task.liveError || '', ''), undefined, taskFailedToastId(taskId));
          continue;
        }
        // The notices (bones and animation ignored, #953) are the server's words; they are shown with the result.
        const stillHere = useChatStore.getState().activeSessionId === sessionId;
        const key = stillHere ? PLACEMENT_TEXT[openOnStage(task, sessionId)] : 'ui.studio.window_drop.model_imported_elsewhere';
        toast.success(schemaMessage(schema, key, { filename: file.name }), {
          id: toastId,
          ...(task.notices?.length ? { description: task.notices.map((notice) => notice.detail).join(' ') } : {}),
        });
      } catch (cause) {
        // A cancel pressed before the import was submitted is the answer, even when the request it raced (the Offering
        // read, or an upload the server refused as the click landed) failed meanwhile: one canceled notice, no failure.
        if (cause instanceof ImportCanceled || (signal.aborted && !submitting)) {
          canceledToast(file.name);
          continue;
        }
        console.error('model import failed', cause);
        // A refused request is already in the server log under its request ID; a failure found here is reported there.
        // A lost upload is a front-end failure the server never saw, so it is reported too.
        // The upload is an XHR the fetch tracking never sees: its own request ID goes with the report, not a stale one.
        if (!(cause instanceof RequestFailure)) reportClientError('model-import-drop', cause, { requestId: requestIdOf(cause) });
        // A refusal the server explains (unsupported content, over the ceiling) is shown as it says; a lost connection
        // says so; anything else is plain.
        failed(reasonOf(cause), cause, toastId, cause instanceof ImportUploadInterrupted ? 'ui.studio.window_drop.model_upload_interrupted' : undefined);
      }
    }
  }).finally(() => { pendingBatches -= 1; });
  // A batch that throws outside its own handling must not block the next drop.
  running = run.catch(() => undefined);
  return run;
}
