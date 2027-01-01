import { offeringShowsCredits, type OfferingWire } from '@/lib/agent-offerings';
import { approvalDecisionBody } from '@/lib/approval-decision';
import { schemaText, type ProductSchema } from '@/lib/product-schema';
import { formatNativePrice, parseNativeQuote, type NativeQuote } from '@/lib/pricing';
import { withRequestReference } from '@/lib/problem-reference';

/**
 * The processing plan as the server's list and item routes return it, and the one way to continue a paused
 * step of it. The 加工 tab and the 格式 tab both resume a plan through `resumeProcessingPlan`, so the consent
 * grant, the revision checks and the request body exist once.
 */
/** #251: one frozen acceptance check of a processing checkpoint. */
export interface ProcessingPlanCheck {
  check: string;
  minimum?: number;
  maximum?: number;
  maximum_ratio?: number;
  required?: boolean;
}

/** #251: the server's judgement of one checkpoint check. */
export interface ProcessingPlanCheckpointResult {
  check: string;
  status: string;
  actual?: unknown;
  detail?: string;
}

/** #251: the server-evaluated checkpoint after a step. It lives in steps_json. */
export interface ProcessingPlanCheckpoint {
  checks?: ProcessingPlanCheck[];
  results?: ProcessingPlanCheckpointResult[];
  state: string;
  resolution?: string;
  attempts?: number;
  evaluated_at?: string;
}

export interface ProcessingPlanStep {
  capability: string;
  offering_id: string;
  revision: string;
  estimated_credits?: number;
  native_quote?: NativeQuote | null;
  state: string;
  task_id?: string;
  failure?: string;
  retryable?: boolean;
  resumable?: boolean;
  submission_uncertain?: boolean;
  prepared_input_id?: string;
  prepared_input_hash?: string;
  plan_step_id?: string;
  idempotency_key?: string;
  /** 进行中任务已满而排队：到这个时间（RFC3339）后台自动重提，提交成功后清空。 */
  queued_until?: string;
  /** #251: the server-evaluated acceptance check after this step. */
  checkpoint?: ProcessingPlanCheckpoint;
  /** #251: a step inserted or replaced by an Agent revision. */
  contingency_id?: string;
  revision_operation?: string;
  revision_reason?: string;
  /** #251: the Agent-actionable failure classification, when this step failed. */
  failure_category?: string;
  next_action?: string;
  failure_advice?: string;
}

export interface ProcessingPlan {
  id: string;
  source_task_id: string;
  source_asset_id: string;
  state: string;
  version: number;
  steps: ProcessingPlanStep[];
  failure?: string;
  /** Who started it: `browser`, `agent`, or `delivery` for a format conversion the platform started by itself. */
  origin?: string;
}

/** The paused step a person may continue; none while the plan is not paused or its pause cannot be continued. */
export function pausedResumableStep(plan: ProcessingPlan | null | undefined): ProcessingPlanStep | undefined {
  return plan?.state === 'PAUSED' ? plan.steps.find((step) => step.state === 'PAUSED' && step.resumable) : undefined;
}

/** The failed step a person may retry; none while the plan has not failed. */
export function retryableFailedStep(plan: ProcessingPlan | null | undefined): ProcessingPlanStep | undefined {
  return plan?.state === 'FAILED' ? plan.steps.find((step) => step.state === 'FAILED' && step.retryable) : undefined;
}

/**
 * #251: the step whose checkpoint failure stopped the plan. While one exists
 * the plan is paused before the next step; the person may continue past it
 * (the check is recorded as waived) or the Agent may revise the plan.
 */
export function failedCheckpointStep(plan: ProcessingPlan | null | undefined): ProcessingPlanStep | undefined {
  return plan?.state === 'PAUSED' && plan.failure === 'plan_checkpoint_failed'
    ? plan.steps.find((step) => step.checkpoint?.state === 'failed')
    : undefined;
}

/** A plan stopped by a failed checkpoint, with the step that carries it. */
export function checkpointStopsPlan(plan: ProcessingPlan | null | undefined): boolean {
  return failedCheckpointStep(plan) !== undefined;
}

/**
 * Pauses that only wait for the person to confirm one step at its price: nothing was submitted, and the server freezes
 * the step again on the saved file (#326) or at today's price (#1358) before anything runs. A free refetch of the
 * step's earlier attempt may hold the confirmation back for a while (#1356); it holds the model no more than that.
 */
const WAITING_FOR_PERSON = new Set(['plan_consent_required', 'plan_offering_changed', 'plan_resume_saved_file', 'plan_retry_refetching']);

/**
 * Whether a plan holds its model in the 加工 panel, so no other plan can be started there: while it is queued
 * or running, and while it is paused with paid work possibly outstanding. A plan that only waits for the person
 * to confirm a step holds nothing (#326 P): they may continue it or start another plan instead. A paused plan the
 * server judged unable to continue is shown FAILED and holds nothing either.
 */
export function planHoldsModel(plan: ProcessingPlan | null | undefined): boolean {
  if (!plan) return false;
  if (plan.state === 'PENDING' || plan.state === 'RUNNING') return true;
  if (plan.state !== 'PAUSED') return false;
  return !plan.steps.some((step) => step.state === 'PAUSED' && WAITING_FOR_PERSON.has(step.failure ?? ''));
}

/** Whether a stopped plan only waits: for the person to continue, retry or check a step, or for a free refetch to end. */
export function planCanGoOn(plan: ProcessingPlan | null | undefined): boolean {
  return Boolean(pausedResumableStep(plan) ?? retryableFailedStep(plan) ?? unreconciledStep(plan) ?? failedCheckpointStep(plan))
    || plan?.failure === 'plan_retry_refetching';
}

/**
 * The plan a model shows by itself: its newest one, but a format conversion the platform started does not take the
 * place of a plan of the person that still runs or waits (#1455). One that is paused with paid work possibly
 * outstanding needs the person and holds the model, so it does, unless their own plan holds the model too.
 * `plans` are the model's own, newest first.
 */
export function leadingPlan(plans: readonly ProcessingPlan[] | undefined): ProcessingPlan | undefined {
  const own = plans?.find((plan) => plan.origin !== 'delivery');
  if (planHoldsModel(own)) return own;
  const newest = plans?.[0];
  const needsPerson = newest?.state === 'PAUSED' && planHoldsModel(newest);
  return planCanGoOn(own) && !needsPerson ? own : newest;
}

/**
 * The person may end a paused plan instead of continuing it, also while its service is off (#1432). One stopped by a
 * failed check may end too (#1490) while steps are left and none of them has started; with none left, continuing
 * finishes the plan for free. The server decides.
 */
export function planCanEnd(plan: ProcessingPlan | null | undefined): boolean {
  if (failedCheckpointStep(plan)) {
    const left = plan!.steps.filter((step) => step.state !== 'SUCCEEDED' && step.state !== 'SKIPPED');
    return left.length > 0 && left.every((step) => step.state === 'PENDING' && !step.task_id && !step.prepared_input_id && !isSubmissionUnknown(step));
  }
  return pausedResumableStep(plan) !== undefined && planHoldsModel(plan);
}

/** A locked submission can only be resolved through the read-only reconcile endpoint. */
export function unreconciledStep(plan: ProcessingPlan | null | undefined): ProcessingPlanStep | undefined {
  return plan?.state === 'PAUSED' ? plan.steps.find((step) => step.state === 'PAUSED' && step.failure === 'plan_submit_unreconciled') : undefined;
}

/** Reconciliation never prepares, approves or submits a Task. The returned plan is the persisted result. */
export async function reconcileProcessingPlan(schema: ProductSchema, plan: ProcessingPlan, fetcher: typeof fetch = (input, init) => fetch(input, init)): Promise<ProcessingPlan> {
  const route = schema.runtime.http.routes.processing_plan_reconcile;
  const undetermined = () => new Error(schemaText(schema, 'ui.workspace.processing.plan_reconcile_undetermined'));
  if (!route) throw undetermined();
  let response: Response;
  try {
    response = await fetcher(route.replace('{planID}', encodeURIComponent(plan.id)), {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ expected_plan_version: plan.version }),
    });
  } catch { throw undetermined(); }
  if (!response.ok) {
    const body: { detail?: string } = await response.json().catch(() => ({}));
    throw typeof body?.detail === 'string' && body.detail ? new Error(withRequestReference(body.detail, body)) : undetermined();
  }
  const updated: unknown = await response.json().catch(() => undefined);
  if (!updated || typeof updated !== 'object' || (updated as ProcessingPlan).id !== plan.id
    || typeof (updated as ProcessingPlan).version !== 'number' || !Array.isArray((updated as ProcessingPlan).steps)) throw undetermined();
  return updated as ProcessingPlan;
}

/**
 * #251: the person continues past a failed checkpoint. The server records the
 * check as waived for this person and advances the plan; the failed result
 * stays visible. No new Task is submitted by this call, and each later step
 * keeps its own approval rules.
 */
export async function continuePastCheckpoint(
  schema: ProductSchema, plan: ProcessingPlan, fetcher: typeof fetch = (input, init) => fetch(input, init),
): Promise<ProcessingPlan> {
  return settlePausedPlan(schema, plan, failedCheckpointStep(plan), 'ui.workspace.processing.plan_continue_checkpoint_failed', {}, fetcher);
}

/**
 * Ends a paused plan (#1432). It never submits: the server refuses, with its reason, when the step may still have a
 * running paid Task. The returned plan is the persisted result.
 */
export async function endProcessingPlan(
  schema: ProductSchema, plan: ProcessingPlan, fetcher: typeof fetch = (input, init) => fetch(input, init),
): Promise<ProcessingPlan> {
  return settlePausedPlan(schema, plan, failedCheckpointStep(plan) ?? pausedResumableStep(plan), 'ui.workspace.processing.submit_failed', { end_plan: true }, fetcher);
}

async function settlePausedPlan(
  schema: ProductSchema, plan: ProcessingPlan, step: ProcessingPlanStep | undefined, failed: string, extra: object, fetcher: typeof fetch,
): Promise<ProcessingPlan> {
  const route = schema.runtime.http.routes.processing_plan_resume;
  if (!route || !step) throw new Error(schemaText(schema, failed));
  let response: Response;
  try {
    response = await fetcher(route.replace('{planID}', encodeURIComponent(plan.id)), {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ expected_plan_version: plan.version, expected_offering_revision: step.revision, ...extra }),
    });
  } catch { throw new Error(schemaText(schema, failed)); }
  if (!response.ok) {
    const body: { detail?: string } = await response.json().catch(() => ({}));
    throw new Error(body?.detail ? withRequestReference(body.detail, body)
      : schemaText(schema, failed));
  }
  const updated: unknown = await response.json().catch(() => undefined);
  if (!updated || typeof updated !== 'object' || (updated as ProcessingPlan).id !== plan.id
    || typeof (updated as ProcessingPlan).version !== 'number' || !Array.isArray((updated as ProcessingPlan).steps)) {
    throw new Error(schemaText(schema, failed));
  }
  return updated as ProcessingPlan;
}

/** The earlier submission may have been accepted upstream: continuing reconciles it instead of re-checking the Offering. */
export function isSubmissionUnknown(step: ProcessingPlanStep): boolean {
  return step.submission_uncertain === true || step.failure === 'plan_submit_unknown';
}

/** A step that waits for the person's consent to this one paid step before it may run. */
export function needsStepConsent(step: ProcessingPlanStep): boolean {
  return step.failure === 'plan_consent_required';
}

/**
 * The consent grant made for one step and the plan version it was made against. It is kept between the two
 * clicks (prepare, then confirm) and dropped when the plan or the step changed under it.
 */
export interface PendingStepGrant {
  requestId: string;
  planVersion: number;
  preparedInputId: string;
  planStepId: string;
  approvedByPolicy?: boolean;
}

/** The price a plan step carries: what its button names and what its paid click sends back as `expected_price`. */
export interface StepPrice {
  estimated_credits?: number;
  native_quote?: NativeQuote;
}

/**
 * The price of a failed or paused step, extras included: the server shows such a step at the price a click would
 * freeze now, or, while it waits for consent, at the price it froze (#324). The server checks a retry or a continue
 * against the same object, so a button cannot name another price than the one that is checked (#1434).
 */
export function stepPrice(step: ProcessingPlanStep): StepPrice | undefined {
  if (step.native_quote) return { native_quote: step.native_quote };
  return step.native_quote === undefined && step.estimated_credits !== undefined ? { estimated_credits: step.estimated_credits } : undefined;
}

/**
 * An Offering that bills in credits and costs zero declares no price, it is not free (#1450); the quote before the plan
 * says the same (`Service.Quote`).
 */
function undeclaredPrice(offering: OfferingWire | undefined, step: ProcessingPlanStep): boolean {
  return offering !== undefined && offeringShowsCredits(offering) && step.estimated_credits === 0;
}

/**
 * What a retry, resume or confirm button names for the step: its own price, never the Offering's default estimate,
 * which leaves the step's extras out (#1434). Nothing for a provider that does not bill in credits.
 */
export function stepPriceSuffix(schema: ProductSchema, offering: OfferingWire | undefined, step: ProcessingPlanStep): string {
  if (Object.hasOwn(step, 'native_quote') || offering?.price_mode === 'native') {
    const quote = parseNativeQuote(step.native_quote);
    const amount = quote ? formatNativePrice(quote.total_amount, quote.unit_label) : undefined;
    if (!amount) return ` · ${schemaText(schema, 'ui.pricing.unknown')}`;
    return ` · ${needsStepConsent(step) ? schemaText(schema, 'ui.pricing.frozen_estimate').replace('{amount}', amount) : amount}`;
  }
  if (offering && !offeringShowsCredits(offering)) return '';
  if (undeclaredPrice(offering, step)) return ` · ${schemaText(schema, 'ui.pricing.unknown')}`;
  return ` · ${(offering ? step.estimated_credits : undefined) ?? schemaText(schema, 'ui.workspace.processing.plan_credits_unknown')}`;
}

/** What a button that names no price shows as its price; a price that takes its place has not been seen. */
export const NO_SHOWN_PRICE = 'none';

/**
 * The price the retry, continue or confirm button of a step shows, to tell whether it changed (#1449): the amount and
 * its unit, however the button words it; an unknown price is one of its own.
 */
export function shownStepPrice(offering: OfferingWire | undefined, step: ProcessingPlanStep): string {
  if (isSubmissionUnknown(step)) return NO_SHOWN_PRICE;
  if (Object.hasOwn(step, 'native_quote') || offering?.price_mode === 'native') {
    const quote = parseNativeQuote(step.native_quote);
    return quote ? `${quote.total_amount} ${quote.unit}` : 'unknown';
  }
  if (offering && !offeringShowsCredits(offering)) return 'unmetered';
  return offering && step.estimated_credits !== undefined && !undeclaredPrice(offering, step) ? `${step.estimated_credits}` : 'unknown';
}

/** The words on the resume button for a paused step; `confirming` is true once its consent grant exists. */
export function resumeButtonLabel(schema: ProductSchema, step: ProcessingPlanStep, confirming: boolean, offering: OfferingWire | undefined): string {
  if (isSubmissionUnknown(step)) return schemaText(schema, 'ui.workspace.processing.plan_reconcile');
  const suffix = stepPriceSuffix(schema, offering, step);
  // A step that waits for consent names its price on both clicks, so the confirmation shows what it approves (#324).
  if (needsStepConsent(step)) {
    return `${schemaText(schema, confirming ? 'ui.workspace.processing.plan_confirm_step' : 'ui.workspace.processing.plan_prepare_step')}${suffix}`;
  }
  return `${schemaText(schema, 'ui.workspace.processing.plan_resume')}${suffix}`;
}

/** The pending consent grant no longer matches the plan or the step: the person has to start the confirmation again. */
export class StepChangedError extends Error {
  constructor() {
    super('processing step changed');
    this.name = 'StepChangedError';
  }
}

export interface ResumeRequest {
  schema: ProductSchema;
  plan: ProcessingPlan;
  /** The step to continue (`pausedResumableStep(plan)`). */
  step: ProcessingPlanStep;
  /** The step's Offering as the person saw it, when it can run now; not needed to reconcile an unknown submission. */
  offering: OfferingWire | undefined;
  pendingGrant: PendingStepGrant | null;
  /** Reads the Offerings again, so a resume confirms the cost against what the server offers now. */
  refreshOfferings: () => Promise<Record<string, OfferingWire[]> | undefined>;
  /** Called as soon as a consent grant exists, so the caller keeps it even when a later request fails. */
  onGrant?: (grant: PendingStepGrant) => void;
  fetcher?: typeof fetch;
}

export type ResumeOutcome =
  /** A consent grant was made but not yet approved: the person confirms with a second click. */
  | { kind: 'confirm'; grant: PendingStepGrant }
  | { kind: 'resumed' };

async function problem(response: Response): Promise<Error> {
  const body: { detail?: string } = await response.json().catch(() => ({}));
  return new Error(withRequestReference(body.detail || `HTTP ${response.status}`, body));
}

/**
 * Continues a paused plan step. A step that waits for consent first gets a task grant (the policy may approve
 * it at once; otherwise this returns `confirm` and the next call approves it with the grant kept in
 * `pendingGrant`). Before the plan is resumed, the Offering is read again and must still be available at the
 * revision the person saw, so a delayed click cannot authorise another cost. Throws an Error whose message is
 * the server's reason; `StepChangedError` means the pending grant must be dropped.
 */
export async function resumeProcessingPlan(request: ResumeRequest): Promise<ResumeOutcome> {
  const { schema, plan, step, offering, refreshOfferings } = request;
  const fetcher = request.fetcher ?? ((input: RequestInfo | URL, init?: RequestInit) => fetch(input, init));
  const routes = schema.runtime.http.routes;
  const consentStep = needsStepConsent(step);
  const submissionUnknown = isSubmissionUnknown(step);
  let grant = request.pendingGrant;
  if (consentStep && (!step.prepared_input_id || !step.plan_step_id)) throw new Error('prepared step missing');
  if (consentStep && !grant) {
    const response = await fetcher(routes.task_grants, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ prepared_input_id: step.prepared_input_id, plan_id: plan.id, plan_step_id: step.plan_step_id }),
    });
    if (!response.ok) throw await problem(response);
    const created: { request_id: string; status?: string; approved_by_policy?: boolean } = await response.json();
    const approvedByPolicy = created.approved_by_policy === true && created.status === 'approved';
    grant = {
      requestId: created.request_id,
      planVersion: plan.version,
      preparedInputId: step.prepared_input_id!,
      planStepId: step.plan_step_id!,
      ...(approvedByPolicy ? { approvedByPolicy: true } : {}),
    };
    request.onGrant?.(grant);
    // A step the approval mode already approved needs no second click; otherwise the person confirms next.
    if (!approvedByPolicy) return { kind: 'confirm', grant };
  }
  if (consentStep && grant) {
    if (grant.planVersion !== plan.version || grant.preparedInputId !== step.prepared_input_id || grant.planStepId !== step.plan_step_id) {
      throw new StepChangedError();
    }
    if (!grant.approvedByPolicy) {
      const decisionRoute = routes.task_grant_decision.replace('{requestID}', encodeURIComponent(grant.requestId));
      const decision = await fetcher(decisionRoute, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(approvalDecisionBody(schema, true)),
      });
      if (!decision.ok) throw await problem(decision);
    }
  }
  if (!submissionUnknown) {
    const current = await refreshOfferings();
    if (!current?.[step.capability]?.some((candidate) =>
      candidate.id === offering?.id && candidate.available && candidate.revision === offering?.revision)) {
      throw new Error(schemaText(schema, 'ui.workspace.processing.plan_offering_changed'));
    }
  }
  const route = routes.processing_plan_resume.replace('{planID}', encodeURIComponent(plan.id));
  const response = await fetcher(route, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      expected_plan_version: plan.version,
      expected_offering_revision: offering?.revision ?? step.revision,
      authorization_request_id: consentStep ? grant?.requestId : undefined,
      // This step is shown at today's price: the server takes the continue only for that price (#1358). A consent
      // approves its frozen input, and an unknown submission may only be found again at the price it had.
      expected_price: consentStep || submissionUnknown ? undefined : stepPrice(step),
    }),
  });
  if (!response.ok) throw await problem(response);
  return { kind: 'resumed' };
}

/** The route of one plan (`GET`), for a caller that knows only the plan's id. */
export function processingPlanRoute(schema: ProductSchema, planId: string): string {
  return schema.runtime.http.routes.processing_plan_item.replace('{planID}', encodeURIComponent(planId));
}

/** The plan does not exist (any more); every other failed read may succeed later. */
export class PlanMissingError extends Error {}

/** Reads one plan by id; the item route returns the plan itself. */
export async function fetchProcessingPlan(schema: ProductSchema, planId: string, fetcher: typeof fetch = (input, init) => fetch(input, init)): Promise<ProcessingPlan> {
  const response = await fetcher(processingPlanRoute(schema, planId));
  if (response.status === 404) throw new PlanMissingError('plan 404');
  if (!response.ok) throw new Error(`plan ${response.status}`);
  const plan: unknown = await response.json();
  if (plan === null || typeof plan !== 'object' || typeof (plan as { id?: unknown }).id !== 'string' || !Array.isArray((plan as { steps?: unknown }).steps)) {
    throw new Error('invalid plan');
  }
  return plan as ProcessingPlan;
}
