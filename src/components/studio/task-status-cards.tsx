'use client';

import { useEffect, useMemo, useRef, useState } from 'react';
import { AlertTriangle, Ban, RotateCw, X } from 'lucide-react';

import { useProductSchema } from '@/components/product-schema-provider';
import { Action } from '@/components/ui/button';
import { RetryOutlookActions } from '@/components/studio/retry-outlook-actions';
import { TaskStepInputs } from '@/components/studio/step-inputs';
import { HintTooltip } from '@/components/ui/hint-tooltip';
import { formatSchemaText, taskStatePresentation } from '@/lib/product-schema';
import { useTaskRetry } from '@/hooks/use-task-retry';
import { isCanceledTask } from '@/lib/workspace/task-filter';
import { awaitingPriceText, canRetryTask, retryMayChargeAgain } from '@/lib/workspace/task-retry';
import { resolveErrorText } from '@/lib/workspace/task-projection';
import {
  chatTaskCards, elapsedClockNeeded, elapsedSeconds, forgetUntrackedTasks, formatElapsed, nextSessionTaskBatches, progressPercent, taskBatchProgress,
} from '@/lib/workspace/task-progress';
import { cn } from '@/lib/utils';
import { useChatStore } from '@/store/chat-store';
import { useWorkspaceStore, type TrackedTask } from '@/store/workspace-store';

const CLOCK_MILLISECONDS = 1000;
const NO_BATCH: ReadonlySet<string> = new Set();

/**
 * 对话里的任务进度：每个进行中的任务一条进度（百分比和已用时间，3D 这样的长任务
 * 也能看出还在走），本页看着它跑、后来失败的任务一张失败说明。余额不足只说明
 * 原因并请联系管理员，不给重试：钱没补上之前重试只会再失败一次。
 * 被取消的任务也留一张说明（可能已扣费等原因要看得到），但用中性样式和 Schema 的
 * 状态标签，不算失败（#1256）。
 *
 * `part` 选择渲染哪一部分（#244）：进行中的卡悬浮在消息区底部、不参与消息滚动；
 * 失败说明留在消息流里。两部分各自观察同一组任务，失败只报给本页看着跑过的任务。
 *
 * #546：进行中的部分不再是悬浮在消息区底部的卡片，而是对话内容里的一块轻量进度：由最后一条助手消息
 * 放在正文之后、积分说明之上，随消息滚动。块标题「任务进行中 x/y」只写一次（x 为本批已结束数，y 为本批
 * 总数），每个进行中的任务一条细进度条，本批已结束的任务收成一行文字结果。
 */
export function TaskStatusCards({ part }: { part: 'running' | 'failed' }) {
  const { schema, text } = useProductSchema();
  const sessionId = useChatStore((state) => state.activeSessionId);
  const tracked = useWorkspaceStore((state) => state.trackedTasks);
  const { retrying, awaiting, retried, retryTask } = useTaskRetry();
  const [now, setNow] = useState(() => Date.now());
  const [dismissed, setDismissed] = useState<ReadonlySet<string>>(() => new Set());
  // When this page first saw each task running; a failure is only announced for a task it watched.
  const seen = useRef(new Map<string, number>());
  for (const task of tracked) {
    if (!task.terminal && !task.notFound && !seen.current.has(task.taskId)) seen.current.set(task.taskId, Date.now());
  }
  forgetUntrackedTasks(seen.current, tracked);
  const watched = useMemo(() => new Set(seen.current.keys()), [tracked]); // eslint-disable-line react-hooks/exhaustive-deps -- `seen` is filled above on every render
  const cards = useMemo(() => chatTaskCards(tracked, sessionId, watched, dismissed), [tracked, sessionId, watched, dismissed]);
  // The tasks the block counts as one "x/y": all seen running since none ran (nextTaskBatch); kept like `seen`, per
  // render, and per session (#565) so switching between two sessions that both run tasks keeps their batches apart.
  const batches = useRef<ReadonlyMap<string, ReadonlySet<string>>>(new Map());
  batches.current = nextSessionTaskBatches(batches.current, tracked);
  const batch = (sessionId && batches.current.get(sessionId)) || NO_BATCH;

  const clockNeeded = elapsedClockNeeded(part, cards);
  useEffect(() => {
    if (!clockNeeded) return;
    setNow(Date.now());
    const timer = window.setInterval(() => setNow(Date.now()), CLOCK_MILLISECONDS);
    return () => window.clearInterval(timer);
  }, [clockNeeded]);

  const capabilityLabel = (task: TrackedTask) => {
    const capability = schema.capabilities.find((item) => item.id === task.capability);
    return capability?.label_cn || capability?.label || task.capability;
  };
  const failureText = (task: TrackedTask) => {
    return resolveErrorText(schema.content.messages, task.failure?.detail || task.liveError, text('ui.workspace.tasks.error_title'));
  };
  const canceled = (task: TrackedTask) => isCanceledTask(task, (state) => taskStatePresentation(schema, state).outcome);
  /** A canceled task may come without a reason; the fallback text of a failure would then call it one. */
  const canceledText = (task: TrackedTask) => (task.failure?.detail || task.liveError ? failureText(task) : '');
  const endedResult = (task: TrackedTask) => {
    const label = taskStatePresentation(schema, task.state).label;
    if (!canceled(task)) return task.failure !== null || task.liveError !== '' ? failureText(task) : label;
    const detail = canceledText(task);
    return detail ? formatSchemaText(text('ui.common.parenthetical'), { text: label, detail }) : label;
  };
  const suffix = schema.runtime.frontend.percentage_suffix;

  if (part === 'running') {
    if (cards.running.length === 0) return null;
    const multiplier = schema.runtime.frontend.percentage_multiplier;
    const batchProgress = taskBatchProgress(batch, cards.running, multiplier);
    const runningIds = new Set(cards.running.map((task) => task.taskId));
    const ended = tracked.filter((task) => task.sessionId === sessionId && batch.has(task.taskId) && !runningIds.has(task.taskId));
    return (
      // #546: one light block in the conversation, right after the reply text and above its credit line: a single
      // "任务进行中 x/y" heading, then one thin bar per running task (name, percent, time used) and one line of text per
      // task of the batch that has ended. No card frame, no spinner of its own: it scrolls with the messages.
      <section aria-label={text('ui.studio.task.list')} className="flex flex-col gap-1.5 text-xs text-muted-foreground" data-testid="chat-task-running">
        <p className="font-medium tabular-nums" data-testid="chat-task-batch-title" data-done={batchProgress.done} data-total={batchProgress.total}>
          {formatSchemaText(text('ui.studio.task.batch_title'), { done: batchProgress.done, total: batchProgress.total })}
        </p>
        <ul className="flex flex-col gap-1.5">
          {cards.running.map((task) => {
            const percent = progressPercent(task, multiplier);
            const name = capabilityLabel(task);
            return (
              <li key={task.taskId} data-testid="chat-task-progress" data-task-id={task.taskId} className="flex flex-col gap-1">
                <span className="flex items-center gap-2">
                  <span className="min-w-0 flex-1 truncate">{name}</span>
                  {task.queueNotice ? null : <span className="tabular-nums" data-testid="chat-task-percent">{percent}{suffix}</span>}
                  <span className="tabular-nums" data-testid="chat-task-elapsed">
                    {formatSchemaText(text('ui.studio.task.elapsed'), { time: formatElapsed(elapsedSeconds(task, now, seen.current.get(task.taskId))) })}
                  </span>
                </span>
                {task.queueNotice ? (
                  // Waiting in the provider's queue: the reason instead of a bar that would not move.
                  <span data-testid="chat-task-queue-notice">{task.queueNotice.detail}</span>
                ) : (
                  <span
                    role="progressbar"
                    aria-label={formatSchemaText(text('ui.studio.task.progress_title'), { capability: name })}
                    aria-valuenow={percent}
                    aria-valuemin={0}
                    aria-valuemax={100}
                    className="block h-1.5 w-full overflow-hidden rounded-full bg-muted"
                  >
                    <span className="block h-full rounded-full bg-primary transition-[width]" style={{ width: `${percent}%` }} />
                  </span>
                )}
                {task.retryNotice ? <span data-testid="chat-task-retry-notice">{task.retryNotice.detail}</span> : null}
                {/* #1214: a wrong input picture is noticed while the step still runs. */}
                <TaskStepInputs taskId={task.taskId} />
              </li>
            );
          })}
          {/* #1437: the line may carry why a task ended (a possible charge), so it wraps and is never cut. */}
          {ended.map((task) => (
            <li key={task.taskId} data-testid="chat-task-ended" data-task-id={task.taskId} className="min-w-0 [overflow-wrap:anywhere]">
              {formatSchemaText(text('ui.studio.task.batch_ended'), {
                capability: capabilityLabel(task),
                result: endedResult(task),
              })}
            </li>
          ))}
        </ul>
      </section>
    );
  }
  if (cards.failed.length === 0) return null;
  return (
    <div className="mt-2 flex flex-col gap-2 px-1" data-testid="chat-task-cards">
      {cards.failed.map((task) => {
        const neutral = canceled(task);
        const detail = neutral ? canceledText(task) : failureText(task);
        const Icon = neutral ? Ban : AlertTriangle;
        return (
        <article
          key={task.taskId}
          role={neutral ? 'status' : 'alert'}
          data-testid={neutral ? 'chat-task-canceled' : 'chat-task-failure'}
          data-task-id={task.taskId}
          data-failure-class={task.failure?.failureClass ?? ''}
          className={cn('flex items-start gap-2 rounded-lg border bg-panel-raised p-3 text-xs', neutral ? 'border-border' : 'border-destructive/40')}
        >
          <Icon aria-hidden className={cn('mt-0.5 size-4 shrink-0', neutral ? 'text-muted-foreground' : 'text-destructive')} />
          <div className="min-w-0 flex-1">
            <p className="text-[13px] font-medium">
              {neutral
                ? formatSchemaText(text('ui.studio.task.batch_ended'), { capability: capabilityLabel(task), result: taskStatePresentation(schema, task.state).label })
                : formatSchemaText(text('ui.studio.task.failed_title'), { capability: capabilityLabel(task) })}
            </p>
            {detail ? <p className="mt-0.5 text-muted-foreground [overflow-wrap:anywhere]">{detail}</p> : null}
            {/* Retry re-runs the frozen input; never offered on insufficient balance (canRetryTask). */}
            {task.failure?.retryOutlook ? <RetryOutlookActions task={task} testId="chat-task" /> : canRetryTask(task) && !retried[task.taskId] ? (
              <div className="mt-2 flex flex-col items-start gap-1">
                {/* A vendor failure the system did not resend: the retry is a new paid step (#758). */}
                {retryMayChargeAgain(task) ? <p className="text-muted-foreground" data-testid="chat-task-retry-vendor-note">{text('ui.workspace.tasks.retry_vendor_note')}</p> : null}
                {awaiting[task.taskId] ? <p className="text-muted-foreground">{awaitingPriceText(schema, 'ui.workspace.tasks.retry_awaiting', awaiting[task.taskId].price)}</p> : null}
                <Action
                  type="button"
                  variant="outline"
                  size="xs"
                  disabled={retrying[task.taskId] === true}
                  onClick={(event) => void retryTask(task, event.detail)}
                  data-testid="chat-task-retry"
                >
                  <RotateCw aria-hidden />{awaiting[task.taskId] ? text('ui.workspace.tasks.retry_confirm') : text('ui.workspace.tasks.retry')}
                </Action>
              </div>
            ) : null}
          </div>
          <HintTooltip name={text('ui.workspace.tasks.dismiss')} className="shrink-0">
            <Action
              type="button"
              variant="ghost"
              size="icon-xs"
              aria-label={text('ui.workspace.tasks.dismiss')}
              onClick={() => setDismissed((current) => new Set(current).add(task.taskId))}
              className="text-muted-foreground"
            >
              <X className="size-3.5" />
            </Action>
          </HintTooltip>
        </article>
        );
      })}
    </div>
  );
}

