'use client';

import { useCallback, useRef, useState } from 'react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { submitDirectTask, type PendingDirectTask } from '@/components/workspace/canvas-image-actions';
import { reasonOf } from '@/lib/problem-reference';
import { requestReroll, RerollRefused, taskRerollKey } from '@/lib/workspace/task-reroll';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

/**
 * 「再来一个」 (#242) of a succeeded task, shared by the chat result cards. The
 * first click asks the server for a new execution; a manual-approval session
 * answers "awaiting_decision" and the second click confirms that paid step.
 * Each new request uses its own Idempotency-Key, kept until its task starts: a
 * refused confirmation is prepared again by the next click as the same request
 * (#1358), so a submission that did go through is found, not paid twice.
 */
export function useTaskReroll() {
  const { schema, text } = useProductSchema();
  const registerTask = useWorkspaceStore((state) => state.registerTask);
  const [rerolling, setRerolling] = useState<Record<string, boolean>>({});
  const [awaiting, setAwaiting] = useState<Record<string, PendingDirectTask>>({});
  const requestKeys = useRef<Record<string, string>>({});
  const [rerolled, setRerolled] = useState<Record<string, string>>({});

  const rerollTask = useCallback(async (task: TrackedTask) => {
    if (rerolling[task.taskId] || !task.sessionId) return;
    setRerolling((current) => ({ ...current, [task.taskId]: true }));
    const forget = () => setAwaiting((current) => { const next = { ...current }; delete next[task.taskId]; return next; });
    const started = (taskId: string) => {
      delete requestKeys.current[task.taskId];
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
      const key = requestKeys.current[task.taskId] ?? taskRerollKey();
      const outcome = await requestReroll(schema, task.taskId, key, text('ui.workspace.tasks.reroll_failed'));
      if (outcome.status === 'submitted') {
        started(outcome.taskId);
        return;
      }
      requestKeys.current[task.taskId] = key;
      setAwaiting((current) => ({
        ...current,
        [task.taskId]: {
          preparedInputId: outcome.preparedInputId, requestId: outcome.requestId, key: outcome.key,
          sessionId: task.sessionId ?? '', offeringId: '', prompt: task.prompt,
        },
      }));
      toast.message(text('ui.workspace.tasks.reroll_awaiting'));
    } catch (cause) {
      if (waiting) forget();
      if (cause instanceof RerollRefused && cause.declined) delete requestKeys.current[task.taskId];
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