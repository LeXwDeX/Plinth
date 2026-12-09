import { toast } from 'sonner';

import { prepareDirectTask, submitDirectTask } from '@/components/workspace/canvas-image-actions';
import { fetchCapabilityOfferings, offeringFixedValues, pickDefaultOffering, type OfferingWire } from '@/lib/agent-offerings';
import { reportClientError } from '@/lib/client-error-report';
import { RequestFailure, problemReason, reasonOf, responseRequestId, withErrorReference } from '@/lib/problem-reference';
import { schemaCountMessage, schemaMessage, schemaText, type ProductSchema } from '@/lib/product-schema';
import { taskFailedToastId } from '@/lib/workspace/completion-notice';
import { isDismissedTask } from '@/lib/workspace/dismissed-tasks';
import { findTaskState, resolveErrorText, viewableModelAsset } from '@/lib/workspace/task-projection';
import { modelImportProfile, modelImportTextValues } from '@/lib/workspace/model-import-files';
import { NO_SESSION_DROP_TOAST_ID } from '@/lib/workspace/window-drop';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

/**
 * #955: 3D files dropped into the window become the session's model, opened on the stage, in one gesture. The
 * path is the one the import Offering (#949) defines: upload with the Schema's import purpose (`import-source`, #953),
 * prepare, grant and submit as the person (a direct submission, #313), then register the Task so the stage opens
 * the result once it has succeeded. Everything the page says is Schema text; the formats and the ceiling are the
 * Schema's `model_import`, not a table of this file. The import is free and local: no upstream is called.
 */

/** The import capability (Go `schema.ModelImport`): a stable identity, declared in the Schema's `capabilities`. */
const IMPORT_CAPABILITY = 'model-import';

class ImportUploadError extends Error {}

/** Uploads the file as an import source (`purpose=model_import`) and returns the asset ID the server stored it under. */
async function uploadImportSource(schema: ProductSchema, file: File): Promise<string> {
  const input = schema.runtime.input_assets;
  const profile = modelImportProfile(schema);
  if (!profile) throw new ImportUploadError('model import is not declared');
  const route = schema.runtime.http.routes.assets;
  const query = new URLSearchParams({ [profile.purpose_parameter]: profile.purpose }).toString();
  const body = new FormData();
  body.append(input.upload_field_name, file, file.name);
  const response = await fetch(`${route}${route.includes('?') ? '&' : '?'}${query}`, { method: 'POST', body });
  const payload: unknown = await response.json().catch(() => null);
  if (!response.ok) throw new RequestFailure(`import upload ${response.status}`, responseRequestId(response, payload), problemReason(payload));
  const fields = input.api.fields;
  const record = payload !== null && typeof payload === 'object' ? payload as Record<string, unknown> : {};
  const assetId = record[fields.id];
  if (typeof assetId !== 'string' || assetId === '') throw new ImportUploadError('import upload returned no asset ID');
  // When the response names the stored type (#950 adds it), anything but the import type means the purpose was not read.
  const stored = record[fields.asset_type];
  if (stored !== undefined && stored !== profile.asset_type) throw new ImportUploadError('import upload was not stored as an import source');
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
 * interrupted), or nowhere (no model the viewer can show). Leaving the session ends the wait before this (the task
 * list is cleared), so a model whose import was left behind is not opened when the person comes back.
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

/** Resolves with the Task once it ended, or null when it left the task list meanwhile (cleared, or the session was left). */
function untilTaskEnds(taskId: string): Promise<TrackedTask | null> {
  return new Promise((resolve) => {
    const check = (): boolean => {
      const task = useWorkspaceStore.getState().trackedTasks.find((item) => item.taskId === taskId);
      if (task && !task.terminal && !task.notFound) return false;
      stop();
      resolve(task ?? null);
      return true;
    };
    const stop = useWorkspaceStore.subscribe(() => { check(); });
    check();
  });
}

// One import runs at a time: the stage is opened by each success in turn, so the last one to succeed is the one on
// the stage, and no two imports race for it. The count is not limited (#700); the next drop waits behind this one.
let running: Promise<void> = Promise.resolve();
/** Batches queued or running; a drop made while one is, waits, and says so. */
let pendingBatches = 0;

/** Imports 3D files dropped into the window, one after another; resolves when the whole batch is done. */
export function importDroppedModels(schema: ProductSchema, files: readonly File[]): Promise<void> {
  const sessionId = useChatStore.getState().activeSessionId;
  if (!sessionId) { toast.error(schemaText(schema, 'ui.studio.window_drop.no_session'), { id: NO_SESSION_DROP_TOAST_ID }); return Promise.resolve(); }
  const profile = modelImportProfile(schema);
  if (!profile) { toast.error(schemaText(schema, 'ui.studio.window_drop.model_unavailable')); return Promise.resolve(); }
  // Over the ceiling: said now, with the limit and the formats, and the rest of the drop goes on (one step to retry).
  const tooLarge = files.filter((file) => file.size > profile.max_bytes);
  if (tooLarge.length > 0) {
    toast.error(schemaCountMessage(schema, 'ui.studio.window_drop.model_too_large', tooLarge.length, {
      count: tooLarge.length, filename: tooLarge[0].name, ...modelImportTextValues(schema),
    }));
  }
  const batch = files.filter((file) => !tooLarge.includes(file));
  if (batch.length === 0) return Promise.resolve();

  // Every file is said at the drop, not when its turn comes: a file waiting behind an earlier import (of this drop or
  // of one before it) would otherwise show nothing, and the drop would read as ignored. A waiting file is said to be
  // waiting, and the same notice turns into "importing" when its turn comes.
  const busy = pendingBatches > 0;
  pendingBatches += 1;
  const toastIds = batch.map((file, index) => toast.loading(schemaMessage(
    schema, busy || index > 0 ? 'ui.studio.window_drop.model_queued' : 'ui.studio.window_drop.model_importing', { filename: file.name },
  )));
  const run = running.then(async () => {
    let offering: OfferingWire | null | undefined;
    for (const [index, file] of batch.entries()) {
      const toastId = toastIds[index];
      if (busy || index > 0) toast.loading(schemaMessage(schema, 'ui.studio.window_drop.model_importing', { filename: file.name }), { id: toastId });
      const failed = (reason: string, cause?: unknown, id: string | number = toastId) => {
        const text = reason
          ? schemaMessage(schema, 'ui.studio.window_drop.model_failed', { filename: file.name, reason })
          : schemaMessage(schema, 'ui.studio.window_drop.model_failed_plain', { filename: file.name });
        // Under the task's failure notice ID this updates that notice (sonner merges the options): its description
        // repeats the file name and the reason this text already says, so it is cleared.
        toast.error(withErrorReference(text, cause), { id, description: undefined });
      };
      try {
        offering ??= pickDefaultOffering(await fetchCapabilityOfferings(schema, IMPORT_CAPABILITY));
        if (!offering) { toast.error(schemaText(schema, 'ui.studio.window_drop.model_unavailable'), { id: toastId }); continue; }
        const assetId = await uploadImportSource(schema, file);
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
          // Cleared by the person (the X on its card): nothing more to say. Gone because the person left the session
          // (the list is the open session's): the import goes on there, and the person is told where to find it.
          if (isDismissedTask(taskId)) toast.dismiss(toastId);
          else toast.info(schemaMessage(schema, 'ui.studio.window_drop.model_continues_elsewhere', { filename: file.name }), { id: toastId });
          continue;
        }
        if (findTaskState(schema.task_states, task.state)?.outcome === 'canceled') { toast.dismiss(toastId); continue; }
        if (task.failure || task.notFound || task.downloadables.length === 0) {
          // A failure detail may be an `error.*` vocabulary key: resolved through the Schema like every other task failure.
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
        console.error('model import failed', cause);
        // A refused request is already in the server log under its request ID; a failure found here is reported there.
        if (!(cause instanceof RequestFailure)) reportClientError('model-import-drop', cause);
        // A refusal the server explains (unsupported content, over the ceiling) is shown as it says; anything else is plain.
        failed(reasonOf(cause), cause);
      }
    }
  }).finally(() => { pendingBatches -= 1; });
  // A batch that throws outside its own handling must not block the next drop.
  running = run.catch(() => undefined);
  return run;
}
