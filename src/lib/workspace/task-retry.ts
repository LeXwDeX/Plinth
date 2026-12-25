import { formatNativePrice, parseNativeQuote, type NativeQuote } from '@/lib/pricing';
import { formatSchemaText, schemaText, type ProductSchema } from '@/lib/product-schema';
import type { TrackedTaskFailure } from '@/lib/workspace/task-projection';
import { withRequestReference } from '@/lib/problem-reference';

/**
 * 失败任务的"重试"。服务端从原任务的冻结输入重新走一遍准备、批准与提交；
 * 这里只判断入口是否出现，并解析服务端的两种答复：已提交，或还需要人确认。
 */

/** #1358：等待确认的重试或再次生成此刻的价格；changed 表示它与用户上次知道的价格不同。 */
export interface AwaitedPrice { nativeQuote?: NativeQuote; credits?: number; changed?: boolean }

export type RetryOutcome =
  | { status: 'submitted'; taskId: string; replayed?: boolean }
  | { status: 'awaiting_decision'; preparedInputId: string; requestId: string; key: string; price?: AwaitedPrice };

/** 服务端把"上游账户余额不足"归为这个失败类别：同一个模型再试一次还是同样的结果。 */
export const INSUFFICIENT_BALANCE_CLASS = 'insufficient_balance';

export function isBalanceFailure(failure: Pick<TrackedTaskFailure, 'failureClass'> | null | undefined): boolean {
  return failure?.failureClass === INSUFFICIENT_BALANCE_CLASS;
}

/**
 * 终态、带失败信息、用户可重试（服务端 user_retryable，或系统可重试）且不是"结果不明"（上游可能已接单）的任务才能重试（#758）。
 * 余额不足不给"重试"：钱没补上之前重试只会再失败一次，该换一个模型。
 * 服务端给了重试去向时以它为准（#1348）：这一步属于某个流程，或结果已经交付，就不给。
 */
export function canRetryTask(task: { terminal: boolean; notFound?: boolean; failure: TrackedTaskFailure | null }): boolean {
  return task.terminal && !task.notFound && task.failure !== null && !task.failure.ambiguous
    && (task.failure.retryable || task.failure.userRetryable === true) && !isBalanceFailure(task.failure)
    && (!task.failure.retryOutlook || task.failure.retryOutlook.retry === 'allowed');
}

/**
 * 重试卡要写明"可能再次计费"：供应商出错、系统没有自动重提（retryable 为假）而用户可以一步重试的失败（#758）。
 * 原任务是否已计费不明，重试是一个新的付费步骤。
 */
export function retryMayChargeAgain(task: { terminal: boolean; notFound?: boolean; failure: TrackedTaskFailure | null }): boolean {
  return canRetryTask(task) && task.failure !== null && !task.failure.retryable;
}

interface OfferingChoice { id: string; model_id: string; model_name: string; capability: string; available: boolean; recommended?: boolean; priority?: number }

/**
 * 余额不足后可以换的模型：同一个能力下另一个可用的 Offering（不同的模型）。
 * 没有别的可用 Offering（比如换贴图只有一家）就返回 null，界面不显示"换个模型"。
 */
export function alternativeOffering<T extends OfferingChoice>(
  offerings: readonly T[] | undefined,
  task: { capability: string; offeringId?: string; modelId?: string },
): T | null {
  const others = (offerings ?? []).filter((item) => item.available && item.capability === task.capability
    && item.id !== task.offeringId && item.model_id !== task.modelId);
  if (others.length === 0) return null;
  const rank = (item: T) => (item.recommended ? 0 : 1);
  return [...others].sort((left, right) => rank(left) - rank(right) || (right.priority ?? 0) - (left.priority ?? 0))[0];
}

export function retryRoute(schema: ProductSchema, taskId: string): string | null {
  const template = schema.runtime.http.routes.task_retry;
  return template ? template.replace('{taskID}', encodeURIComponent(taskId)) : null;
}

function text(value: unknown): string {
  return typeof value === 'string' ? value : '';
}

export function parseRetryOutcome(payload: unknown): RetryOutcome | null {
  if (!payload || typeof payload !== 'object') return null;
  const body = payload as Record<string, unknown>;
  if (body.status === 'submitted' && text(body.task_id)) return { status: 'submitted', taskId: text(body.task_id), ...(body.replayed === true ? { replayed: true } : {}) };
  if (body.status === 'awaiting_decision' && text(body.prepared_input_id) && text(body.request_id) && text(body.idempotency_key)) {
    const nativeQuote = parseNativeQuote(body.native_quote) ?? undefined;
    const credits = typeof body.estimated_credits === 'number' && body.estimated_credits > 0 ? body.estimated_credits : undefined;
    const changed = body.price_changed === true;
    return {
      status: 'awaiting_decision', preparedInputId: text(body.prepared_input_id), requestId: text(body.request_id), key: text(body.idempotency_key),
      ...(nativeQuote || credits || changed ? { price: { ...(nativeQuote ? { nativeQuote } : {}), ...(credits ? { credits } : {}), ...(changed ? { changed } : {}) } } : {}),
    };
  }
  return null;
}

/** 确认按钮上的价格；没有标价时为空，价格变了却读不出时写“报价未知”。 */
export function awaitedPriceAmount(schema: ProductSchema, price: AwaitedPrice | undefined): string {
  if (!price) return '';
  if (price.nativeQuote) return formatNativePrice(price.nativeQuote.total_amount, price.nativeQuote.unit_label) ?? schemaText(schema, 'ui.pricing.unknown');
  if (price.credits) return formatSchemaText(schemaText(schema, 'ui.workspace.tasks.price_credits'), { credits: price.credits }) || String(price.credits);
  return price.changed ? schemaText(schema, 'ui.pricing.unknown') : '';
}

/** 等待确认时的说明：原有文案，加上现价；价格变了就写明。自定义 Catalog 没有新文案时仍写出价格。 */
export function awaitingPriceText(schema: ProductSchema, awaitingKey: string, price: AwaitedPrice | undefined): string {
  const amount = awaitedPriceAmount(schema, price);
  if (!amount) return schemaText(schema, awaitingKey);
  const named = formatSchemaText(schemaText(schema, price?.changed ? 'ui.workspace.tasks.price_changed' : 'ui.workspace.tasks.price_current'), { price: amount });
  return `${named || amount} ${schemaText(schema, awaitingKey)}`;
}

/** 服务端对重试给出的拒绝文案（已是 Schema 文本）；没有就用兜底文案。 */
export async function retryProblemText(response: Response, fallback: string): Promise<string> {
  const problem: { detail?: unknown } = await response.json().catch(() => ({}));
  return withRequestReference(typeof problem.detail === 'string' && problem.detail !== '' ? problem.detail : fallback, problem);
}

/** 服务端拒绝重试（已是 Schema 文本）。 */
export class RetryRefused extends Error {}

/**
 * 请求重试。只发一个 POST：幂等键由服务端从原任务推出，重复点击得到同一结果。
 * 被拒绝时抛出 RetryRefused（带服务端的 Schema 文案），其余失败抛普通错误。
 */
export async function requestRetry(schema: ProductSchema, taskId: string, fallback: string): Promise<RetryOutcome> {
  const route = retryRoute(schema, taskId);
  if (!route) throw new Error('retry route unavailable');
  const response = await fetch(route, { method: 'POST' });
  if (!response.ok) {
    if (response.status === 409 || response.status === 404) throw new RetryRefused(await retryProblemText(response, fallback));
    throw new Error(`retry ${response.status}`);
  }
  const outcome = parseRetryOutcome(await response.json().catch(() => null));
  if (!outcome) throw new Error('retry response malformed');
  return outcome;
}
