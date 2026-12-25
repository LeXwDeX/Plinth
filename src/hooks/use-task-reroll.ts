'use client';

import { useCallback, useState } from 'react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { submitDirectTask, type PendingDirectTask } from '@/components/workspace/canvas-image-actions';
import { reasonOf } from '@/lib/problem-reference';
import { awaitingPriceText } from '@/lib/workspace/task-retry';
import { requestReroll, RerollRefused, taskRerollKey } from '@/lib/workspace/task-reroll';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

// The key of each task's request in progress. It outlives the card, which may be drawn again while an answer is lost.
const requestKeys = new Map<string, string>();

/**
 * 「再来一个」 (#242) of a succeeded task, shared by the chat result cards. The
 * first click asks the server for a new execution; a manual-approval session
 * answers "awaiting_decision" and the second click confirms that paid step.
 * Each new request uses its own Idempotency-Key, kept from before it is sent
 * until its task starts or the person declined it: after a lost answer or a
 * refused confirmation the next click asks as the same request (#1358), so a
 * submission that did go through is found, not paid twice.
 */
export function useTaskReroll() {
  const { schema, text } = useProductSchema();
  const registerTask = useWorkspaceStore((state) => state.registerTask);
  const [rerolling, setRerolling] = useState<Record<string, boolean>>({});
  const [awaiting, setAwaiting] = useState<Record<string, PendingDirectTask>>({});
  const [rerolled, setRerolled] = useState<Record<string, string>>({});

  const rerollTask = useCallback(async (task: TrackedTask) => {
    if (rerolling[task.taskId] || !task.sessionId) return;
    setRerolling((current) => ({ ...current, [task.taskId]: true }));
    const forget = () => setAwaiting((current) => { const next = { ...current }; delete next[task.taskId]; return next; });
    const started = (taskId: string) => {
      requestKeys.delete(task.taskId);
      registerTask({
        taskId, sessionId: task.sessionId, capability: task.capability, prompt: task.prompt,
        progressMaximum: schema.runtime.frontend.percentage_multiplier, autoPreview: false, startedByPerson: true,
      });
      forget();
      setRerolled((current) => ({ ...current, [task.taskId]: taskId }));
      toast.success(text('ui.workspace.tasks.reroll_started'));
    };
    const waiting = awaiting[task.taskId];
    try {
      if (waiting) {
        started(await submitDirectTask(schema, waiting));
        return;
      }
      const key = requestKeys.get(task.taskId) ?? taskRerollKey();
      requestKeys.set(task.taskId, key);
      const outcome = await requestReroll(schema, task.taskId, key, text('ui.workspace.tasks.reroll_failed'));
      if (outcome.status === 'submitted') {
        started(outcome.taskId);
        return;
      }
      setAwaiting((current) => ({
        ...current,
        [task.taskId]: {
          preparedInputId: outcome.preparedInputId, requestId: outcome.requestId, key: outcome.key,
          sessionId: task.sessionId ?? '', offeringId: '', prompt: task.prompt, price: outcome.price,
        },
      }));
      toast.message(awaitingPriceText(schema, 'ui.workspace.tasks.reroll_awaiting', outcome.price));
    } catch (cause) {
      if (waiting) forget();
      if (cause instanceof RerollRefused && cause.declined) requestKeys.delete(task.taskId);
      toast.error(cause instanceof RerollRefused ? cause.message : reasonOf(cause) || text('ui.workspace.tasks.reroll_failed'));
    } finally {
      setRerolling((current) => {
        const next = { ...current };
        delete next[task.taskId];
        return next;
      });
    }
  }, [awaiting, registerTask, rerolling, schema, text]);

  return { rerolling, awaiting, rerolled, rerollTask };
}