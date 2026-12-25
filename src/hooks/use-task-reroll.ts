'use client';

import { useCallback, useRef, useState } from 'react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { submitDirectTask, type PendingDirectTask } from '@/components/workspace/canvas-image-actions';
import { createPressPause } from '@/hooks/use-press-pause';
import { reasonOf } from '@/lib/problem-reference';
import { awaitingPriceText } from '@/lib/workspace/task-retry';
import { forgetRerollRequest, rerollRequestKey } from '@/lib/workspace/reroll-request';
import { requestReroll, RerollRefused, taskRerollKey } from '@/lib/workspace/task-reroll';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

/**
 * 「再来一个」 (#242) of a succeeded task, shared by the chat result cards. The
 * first click asks the server for a new execution; a manual-approval session
 * answers "awaiting_decision" and the second click confirms that paid step.
 * Each new request uses its own Idempotency-Key, kept from before it is sent
 * until its task starts, the person declined it or its task was deleted: after a lost answer or a
 * refused confirmation the next click asks as the same request (#1358), also
 * after a reload (#1434), so a submission that did go through is found, not paid
 * twice. When that is what the click found, it says so and the button stays: the
 * person may have wanted one more, and the next click is a new request. A press
 * right after the button changed to another step is not that click (#1441).
 */
export function useTaskReroll() {
  const { schema, text } = useProductSchema();
  const registerTask = useWorkspaceStore((state) => state.registerTask);
  const [rerolling, setRerolling] = useState<Record<string, boolean>>({});
  const [awaiting, setAwaiting] = useState<Record<string, PendingDirectTask>>({});
  const [rerolled, setRerolled] = useState<Record<string, string>>({});
  const [pause] = useState(createPressPause);
  // The key this card last asked with: its confirmation answers that request, not one another card made since.
  const requested = useRef<Record<string, string>>({});

  const rerollTask = useCallback(async (task: TrackedTask, clicks = 1) => {
    if (rerolling[task.taskId] || !task.sessionId || pause.tooSoon(task.taskId)) return;
    const waiting = awaiting[task.taskId];
    if (waiting && clicks > 1) return; // the second half of a slow double click confirms no price
    setRerolling((current) => ({ ...current, [task.taskId]: true }));
    const forget = () => setAwaiting((current) => { const next = { ...current }; delete next[task.taskId]; return next; });
    const started = (taskId: string, found = false) => {
      forgetRerollRequest(task.taskId, requested.current[task.taskId] ?? '');
      registerTask({
        taskId, sessionId: task.sessionId, capability: task.capability, prompt: task.prompt,
        progressMaximum: schema.runtime.frontend.percentage_multiplier, autoPreview: false,
      });
      forget();
      const foundText = found ? text('ui.workspace.tasks.reroll_found') : '';
      if (found) pause.changed(task.taskId);
      else setRerolled((current) => ({ ...current, [task.taskId]: taskId }));
      toast.success(foundText || text('ui.workspace.tasks.reroll_started'));
    };
    try {
      if (waiting) {
        started(await submitDirectTask(schema, waiting));
        return;
      }
      const key = rerollRequestKey(task.taskId, taskRerollKey);
      requested.current[task.taskId] = key;
      const outcome = await requestReroll(schema, task.taskId, key, text('ui.workspace.tasks.reroll_failed'));
      if (outcome.status === 'submitted') {
        started(outcome.taskId, outcome.replayed);
        return;
      }
      pause.changed(task.taskId);
      setAwaiting((current) => ({
        ...current,
        [task.taskId]: {
          preparedInputId: outcome.preparedInputId, requestId: outcome.requestId, key: outcome.key,
          sessionId: task.sessionId ?? '', offeringId: '', prompt: task.prompt, price: outcome.price,
        },
      }));
      toast.message(awaitingPriceText(schema, 'ui.workspace.tasks.reroll_awaiting', outcome.price));
    } catch (cause) {
      if (waiting) {
        pause.changed(task.taskId);
        forget();
      }
      if (cause instanceof RerollRefused && cause.over) forgetRerollRequest(task.taskId, requested.current[task.taskId] ?? '');
      toast.error(cause instanceof RerollRefused ? cause.message : reasonOf(cause) || text('ui.workspace.tasks.reroll_failed'));
    } finally {
      setRerolling((current) => {
        const next = { ...current };
        delete next[task.taskId];
        return next;
      });
    }
  }, [awaiting, pause, registerTask, rerolling, schema, text]);

  return { rerolling, awaiting, rerolled, rerollTask };
}