'use client';

import { useState } from 'react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { openResultDetail } from '@/components/result/result-card-parts';
import { Action } from '@/components/ui/button';
import { useObjectActions } from '@/hooks/use-object-actions';
import { useTaskRetry, useTaskRetryStore } from '@/hooks/use-task-retry';
import { useThreeViews } from '@/hooks/use-three-views';
import { schemaMessage } from '@/lib/product-schema';
import { chargedText } from '@/lib/workspace/charged-text';
import { fetchProcessingPlan } from '@/lib/workspace/processing-plan';
import { objectOfTarget, targetOfTaskAssets } from '@/lib/workspace/result-target';
import { startRefetch } from '@/lib/workspace/task-refetch';
import { readTask } from '@/lib/workspace/task-read';
import { canRetryTask } from '@/lib/workspace/task-retry';
import { fourViewRequested } from '@/lib/workspace/three-view';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

/** The three-view card of the conversation, brought into view: it holds the retry of each of its views. */
function showThreeViewCard(runId: string) {
  useStudioStore.getState().setChatCollapsed(false);
  useStudioStore.getState().setTaskDrawerOpen(false);
  requestAnimationFrame(() => {
    const card = [...document.querySelectorAll<HTMLElement>('[data-testid="three-view-card"]')].find((node) => node.dataset.run === runId);
    card?.scrollIntoView({ block: 'center' });
  });
}

/**
 * Where the person goes on after a failed free refetch, a flow's step or a charged task (#1348), the same on the chat's
 * failure card and in the task center. The server judges it by the rules of the task behind it (failure.retryOutlook):
 * fetch again for free while that is open, retry a standalone task (which says that it charges again), or go on where
 * the step belongs.
 */
export function RetryOutlookActions({ task, testId, className }: { task: TrackedTask; testId: string; className?: string }) {
  const { schema, text } = useProductSchema();
  const { retrying, awaiting, retried, retryTask } = useTaskRetry();
  const refetched = useTaskRetryStore((state) => state.refetched);
  const registerTask = useWorkspaceStore((state) => state.registerTask);
  const { viewOnStage } = useObjectActions();
  const { groups } = useThreeViews();
  const [busy, setBusy] = useState(false);

  const outlook = task.failure?.retryOutlook;
  if (!outlook || retried[task.taskId]) return null;
  // Put away while a newer refetch started here takes over; that one's own card goes on when it fails too.
  const newer = refetched[outlook.sourceTaskId];
  if (newer && newer !== task.taskId) return null;
  const waiting = Boolean(awaiting[task.taskId]);
  const retryable = canRetryTask(task);
  const recovery = schema.task_history.asset_recovery;

  const openTask = (taskId: string, capability: string) => openResultDetail({
    taskId, ...(task.sessionId ? { sessionId: task.sessionId } : {}), capability, kind: 'model', url: '',
    title: text('ui.result.detail.title'), status: 'pending',
  });

  const refetch = async () => {
    if (!task.sessionId) return;
    setBusy(true);
    try {
      const result = await startRefetch(schema, outlook.sourceTaskId);
      if (!result.taskId) { // the source's detail explains why
        openTask(outlook.sourceTaskId, task.capability);
        return;
      }
      registerTask({
        taskId: result.taskId, sessionId: task.sessionId, capability: task.capability, prompt: task.prompt,
        progressMaximum: schema.runtime.frontend.percentage_multiplier, autoPreview: false, ...(task.formatOf ? { formatOf: task.formatOf } : {}),
      });
      useTaskRetryStore.setState((state) => ({ refetched: { ...state.refetched, [outlook.sourceTaskId]: result.taskId ?? '' } }));
      toast.success(text('ui.task.refetch.started'));
    } catch (cause) {
      toast.error(schemaMessage(schema, 'ui.task.refetch.start_failed', { reason: cause instanceof Error ? cause.message : '' }));
    } finally {
      setBusy(false);
    }
  };

  // The plan's retry sits with the model it processes: a conversion in the model's format list, any other step in
  // the 加工 tab. A plan that cannot be read opens the source task.
  const openPlan = async () => {
    setBusy(true);
    try {
      const plan = await fetchProcessingPlan(schema, outlook.planId ?? '');
      if (!outlook.conversion) {
        const read = await readTask(plan.source_task_id, {
          route: schema.runtime.http.routes.task_item, taskStates: schema.task_states,
          progressMaximum: schema.runtime.frontend.percentage_multiplier,
          timeoutMilliseconds: schema.runtime.frontend.task_read_timeout_milliseconds,
        });
        const assets = read.kind === 'detail' ? read.projection.downloadables.filter((asset) => asset.id === plan.source_asset_id) : [];
        const object = objectOfTarget(targetOfTaskAssets({ taskId: plan.source_task_id, sessionId: task.sessionId, title: '' }, assets));
        if (object && viewOnStage(object)) {
          useStudioStore.getState().setPanelTab('model', 'process');
          useStudioStore.getState().setTaskDrawerOpen(false);
          return;
        }
      }
      openTask(plan.source_task_id, '');
    } catch {
      openTask(outlook.sourceTaskId, task.capability);
    } finally {
      setBusy(false);
    }
  };

  let note = '';
  let open: { label: string; run: () => void } | null = null;
  const sourceLabel = recovery?.open_source_task || text('ui.task.refetch.open');
  if (outlook.retry === 'plan_step') {
    const group = groups.find((item) => item.slots.some((slot) => slot.taskId === outlook.sourceTaskId));
    if (outlook.planId) {
      open = { label: text(outlook.conversion ? 'ui.workspace.model_formats.title' : 'ui.workspace.processing.open'), run: () => void openPlan() };
    } else if (group) {
      open = {
        label: fourViewRequested(group.slots) ? text('ui.studio.three_view.title_four') : group.label || text('ui.studio.three_view.title'),
        run: () => showThreeViewCard(group.runId),
      };
    } else if (outlook.sourceTaskId !== task.taskId) {
      open = { label: sourceLabel, run: () => openTask(outlook.sourceTaskId, task.capability) };
    } else if (!outlook.refetchable) {
      return null; // its flow went on without this attempt
    }
    note = open ? text('ui.task.refetch.plan_step') : '';
  } else if (outlook.retry === 'delivered') {
    const result = outlook.resultTaskId || outlook.sourceTaskId;
    note = text('ui.task.refetch.succeeded');
    open = { label: result === outlook.sourceTaskId ? sourceLabel : text('ui.task.refetch.open'), run: () => openTask(result, task.capability) };
  } else if (!retryable && !outlook.refetchable) {
    return null;
  }
  const charged = outlook.retry === 'delivered' ? '' : outlook.refetchable
    ? chargedText(schema, 'ui.workspace.model_formats.refetch_hint', outlook) || text('ui.task.refetch.description')
    : chargedText(schema, 'ui.task.refetch.charged', outlook);
  const retryLabel = waiting ? 'ui.workspace.tasks.retry_confirm' : outlook.chargesAgain ? 'ui.workspace.model_formats.retry_charged' : 'ui.workspace.tasks.retry';

  return (
    <div className="mt-2 flex flex-col items-start gap-1 text-xs" data-testid={`${testId}-retry-actions`} data-retry={outlook.retry}>
      {charged ? <p className="text-muted-foreground" data-testid={`${testId}-refetch-charged`}>{charged}</p> : null}
      {note ? <p className="text-muted-foreground" data-testid={`${testId}-refetch-note`}>{note}</p> : null}
      {waiting ? <p className="text-muted-foreground">{text('ui.workspace.tasks.retry_awaiting')}</p> : null}
      <span className="flex flex-wrap gap-1.5">
        {outlook.refetchable ? (
          <Action type="button" size="xs" className={className} disabled={busy} onClick={() => void refetch()} data-testid={`${testId}-refetch`}>
            {text('ui.workspace.model_formats.refetch')}
          </Action>
        ) : null}
        {open ? (
          <Action type="button" variant="outline" size="xs" className={className} disabled={busy} onClick={open.run} data-testid={`${testId}-refetch-open`}>
            {open.label}
          </Action>
        ) : null}
        {retryable ? (
          <Action type="button" variant="outline" size="xs" className={className} disabled={busy || retrying[task.taskId] === true} onClick={() => void retryTask(task)} data-testid={`${testId}-retry`}>
            {text(retryLabel)}
          </Action>
        ) : null}
      </span>
    </div>
  );
}
