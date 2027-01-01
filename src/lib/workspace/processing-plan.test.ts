import { describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { OfferingWire } from '@/lib/agent-offerings';
import type { ProductSchema } from '@/lib/product-schema';
import {
  fetchProcessingPlan, isSubmissionUnknown, needsStepConsent, pausedResumableStep, planHoldsModel, processingPlanRoute, resumeButtonLabel,
  resumeProcessingPlan, reconcileProcessingPlan, unreconciledStep, retryableFailedStep, StepChangedError, stepPriceSuffix,
  checkpointStopsPlan, continuePastCheckpoint, endProcessingPlan, failedCheckpointStep, leadingPlan, planCanEnd, shownStepPrice,
  type PendingStepGrant, type ProcessingPlan, type ProcessingPlanStep,
} from './processing-plan';

const schema = defaultCatalog.application as unknown as ProductSchema;
const messages = schema.content.messages;

const offering = (overrides: Partial<OfferingWire> = {}) => ({
  id: 'meshy/retexture', revision: 'r1', available: true, estimated_credits: 10, credits_metered: true, provider_name: 'Meshy', ...overrides,
}) as unknown as OfferingWire;

const step = (overrides: Partial<ProcessingPlanStep> = {}): ProcessingPlanStep => ({
  capability: 'retexture_model', offering_id: 'meshy/retexture', revision: 'r1', estimated_credits: 10, state: 'PAUSED', resumable: true,
  failure: 'plan_task_canceled', prepared_input_id: 'pi1', prepared_input_hash: 'h1', plan_step_id: 'ps1', ...overrides,
});

const plan = (overrides: Partial<ProcessingPlan> = {}, steps: ProcessingPlanStep[] = [step()]): ProcessingPlan => ({
  id: 'plan 1', source_task_id: 't1', source_asset_id: 'a1', state: 'PAUSED', version: 3, steps, failure: 'plan_task_canceled', ...overrides,
});

interface Call { url: string; method: string; body: unknown }

/** A fetch that records each request and answers from `answers`, keyed by a method ("GET") or by the end of a URL. */
function recorder(answers: Record<string, { ok?: boolean; status?: number; json?: unknown }> = {}) {
  const calls: Call[] = [];
  const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const method = init?.method ?? 'GET';
    calls.push({ url, method, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    const key = Object.keys(answers).find((candidate) => candidate === method || url.endsWith(candidate));
    const answer = key ? answers[key] : { ok: true, json: {} };
    return {
      ok: answer.ok ?? true,
      status: answer.status ?? (answer.ok === false ? 400 : 200),
      json: async () => answer.json ?? {},
    } as Response;
  });
  return { calls, fetcher: fetcher as unknown as typeof fetch };
}

const offeringsNow = (list: OfferingWire[] = [offering()]) => vi.fn(async () => ({ retexture_model: list }));

describe('read-only reconciliation', () => {
  const locked = () => plan({ failure: 'plan_submit_unreconciled' }, [step({ failure: 'plan_submit_unreconciled', resumable: false })]);
  it('offers reconciliation only for the paused unreconciled step', () => {
    expect(unreconciledStep(locked())).toBeDefined();
    expect(pausedResumableStep(locked())).toBeUndefined();
    expect(unreconciledStep(plan())).toBeUndefined();
    expect(unreconciledStep({ ...locked(), state: 'RUNNING' })).toBeUndefined();
  });
  it.each(['linked', 'cleared'])('returns the persisted %s result with one request and no Task or grant submission', async (kind) => {
    const result = kind === 'linked' ? plan({ state: 'RUNNING', version: 4 }, [step({ task_id: 'landed', state: 'RUNNING' })])
      : plan({ failure: 'plan_reconciled_absent', version: 4 }, [step({ failure: 'plan_reconciled_absent' })]);
    const api = recorder({ '/reconcile': { json: result } });
    await expect(reconcileProcessingPlan(schema, locked(), api.fetcher)).resolves.toEqual(result);
    expect(api.calls).toEqual([{ url: schema.runtime.http.routes.processing_plan_reconcile!.replace('{planID}', 'plan%201'), method: 'POST', body: { expected_plan_version: 3 } }]);
  });
  it('returns actionable Schema error text when the kernel cannot determine the result', async () => {
    const api = recorder({ '/reconcile': { ok: false, status: 409, json: { detail: messages['ui.workspace.processing.plan_reconcile_undetermined'] } } });
    await expect(reconcileProcessingPlan(schema, locked(), api.fetcher)).rejects.toThrow(messages['ui.workspace.processing.plan_reconcile_undetermined']);
    expect(api.calls).toHaveLength(1);
  });
  it('uses actionable Schema text for a network error, rather than exposing the fetch error', async () => {
    const fetcher = vi.fn().mockRejectedValue(new Error('network connection closed'));
    await expect(reconcileProcessingPlan(schema, locked(), fetcher)).rejects.toThrow(messages['ui.workspace.processing.plan_reconcile_undetermined']);
  });
  it('rejects an invalid result instead of overwriting the plan cache', async () => {
    const api = recorder({ '/reconcile': { json: { id: 'other-plan', version: 4, steps: [] } } });
    await expect(reconcileProcessingPlan(schema, locked(), api.fetcher)).rejects.toThrow(messages['ui.workspace.processing.plan_reconcile_undetermined']);
  });
  it('requires a refreshed current offering before resuming a cleared step', async () => {
    const cleared = plan({ failure: 'plan_reconciled_absent' }, [step({ failure: 'plan_reconciled_absent', submission_uncertain: false })]);
    const api = recorder();
    const refresh = offeringsNow([]);
    await expect(resumeProcessingPlan({ schema, plan: cleared, step: cleared.steps[0], offering: offering(), pendingGrant: null, refreshOfferings: refresh, fetcher: api.fetcher }))
      .rejects.toThrow(messages['ui.workspace.processing.plan_offering_changed']);
    expect(refresh).toHaveBeenCalledOnce();
    expect(api.calls).toHaveLength(0);
  });
});

describe('which step of a plan can be continued', () => {
  it('is the paused step that the server marks resumable, and only while the plan is paused', () => {
    expect(pausedResumableStep(plan())?.plan_step_id).toBe('ps1');
    expect(pausedResumableStep(plan({ state: 'RUNNING' }))).toBeUndefined();
    expect(pausedResumableStep(plan({}, [step({ resumable: false })]))).toBeUndefined();
    expect(pausedResumableStep(plan({}, [step({ state: 'SUCCEEDED' })]))).toBeUndefined();
    expect(pausedResumableStep(undefined)).toBeUndefined();
    expect(pausedResumableStep(null)).toBeUndefined();
  });

  it('is the failed step marked retryable, and only while the plan has failed', () => {
    const failed = plan({ state: 'FAILED' }, [step({ state: 'FAILED', retryable: true })]);
    expect(retryableFailedStep(failed)?.plan_step_id).toBe('ps1');
    expect(retryableFailedStep(plan({ state: 'FAILED' }, [step({ state: 'FAILED' })]))).toBeUndefined();
    expect(retryableFailedStep(plan())).toBeUndefined();
  });

  it('knows a step that waits for consent and one whose submission may have been accepted', () => {
    expect(needsStepConsent(step({ failure: 'plan_consent_required' }))).toBe(true);
    expect(needsStepConsent(step())).toBe(false);
    expect(isSubmissionUnknown(step({ failure: 'plan_submit_unknown' }))).toBe(true);
    expect(isSubmissionUnknown(step({ submission_uncertain: true }))).toBe(true);
    expect(isSubmissionUnknown(step())).toBe(false);
  });
});

// #326 P: a plan that only waits for the person to confirm a step has no paid work outstanding, so it does not
// keep the 加工 panel from starting another plan; one that may have a submission outstanding still does.
describe('which plan holds its model in the 加工 panel', () => {
  it('holds while queued, running or paused with paid work possibly outstanding', () => {
    expect(planHoldsModel(plan({ state: 'PENDING' }, [step({ state: 'PENDING', resumable: false, failure: undefined })]))).toBe(true);
    expect(planHoldsModel(plan({ state: 'RUNNING' }, [step({ state: 'RUNNING', resumable: false, failure: undefined })]))).toBe(true);
    expect(planHoldsModel(plan())).toBe(true);
    expect(planHoldsModel(plan({ failure: 'plan_submit_unknown' }, [step({ failure: 'plan_submit_unknown', submission_uncertain: true })]))).toBe(true);
    expect(planHoldsModel(plan({ failure: 'plan_submit_unreconciled' }, [step({ failure: 'plan_submit_unreconciled', resumable: false })]))).toBe(true);
  });
  it('does not hold while it only waits for the person to confirm a step, or once it is over', () => {
    expect(planHoldsModel(plan({ failure: 'plan_consent_required' }, [step({ failure: 'plan_consent_required' })]))).toBe(false);
    expect(planHoldsModel(plan({ failure: 'plan_resume_saved_file' }, [step({ failure: 'plan_resume_saved_file' })]))).toBe(false);
    // #1358: nothing was submitted, and today's price waits for an answer.
    expect(planHoldsModel(plan({ failure: 'plan_offering_changed' }, [step({ failure: 'plan_offering_changed' })]))).toBe(false);
    // #1356: the confirmation waits for a free refetch of the earlier attempt.
    expect(planHoldsModel(plan({ failure: 'plan_retry_refetching' }, [step({ failure: 'plan_retry_refetching', resumable: false })]))).toBe(false);
    expect(planHoldsModel(plan({ state: 'FAILED', failure: 'plan_resume_source_expired' },
      [step({ state: 'FAILED', failure: 'plan_resume_source_expired', resumable: false })]))).toBe(false);
    expect(planHoldsModel(plan({ state: 'SUCCEEDED' }, [step({ state: 'SUCCEEDED' })]))).toBe(false);
    expect(planHoldsModel(undefined)).toBe(false);
  });
});

describe('the words on the resume button', () => {
  it('names the credits of the step for a plain resume, and the unknown-cost text without one', () => {
    expect(resumeButtonLabel(schema, step(), false, offering())).toBe(`${messages['ui.workspace.processing.plan_resume']} · 10`);
    expect(resumeButtonLabel(schema, step(), false, undefined)).toBe(
      `${messages['ui.workspace.processing.plan_resume']} · ${messages['ui.workspace.processing.plan_credits_unknown']}`,
    );
    expect(stepPriceSuffix(schema, offering(), step())).toBe(' · 10');
    // A provider that does not bill in credits names none.
    expect(stepPriceSuffix(schema, offering({ credits_metered: false }), step())).toBe('');
    expect(resumeButtonLabel(schema, step(), false, offering({ credits_metered: false }))).toBe(messages['ui.workspace.processing.plan_resume']);
    expect(resumeButtonLabel(schema, step({ native_quote: null }), false, offering())).toBe(
      `${messages['ui.workspace.processing.plan_resume']} · ${messages['ui.pricing.unknown']}`,
    );
  });

  it('asks to prepare the step first and to confirm it second when the step waits for consent', () => {
    const consent = step({ failure: 'plan_consent_required' });
    expect(resumeButtonLabel(schema, consent, false, offering())).toBe(`${messages['ui.workspace.processing.plan_prepare_step']} · 10`);
    expect(resumeButtonLabel(schema, consent, true, offering())).toBe(`${messages['ui.workspace.processing.plan_confirm_step']} · 10`);
  });

  // #324 (from #187 note 98985): the confirmation step showed no price next to 确认本步骤并执行; the amount was
  // only in the estimate before the plan was submitted. Both clicks name the price the step froze.
  it('names the frozen price of the step on both consent clicks', () => {
    const consent = step({ failure: 'plan_consent_required', estimated_credits: 90 });
    const tripo = offering({ estimated_credits: 90 });
    expect(resumeButtonLabel(schema, consent, false, tripo)).toBe(`${messages['ui.workspace.processing.plan_prepare_step']} · 90`);
    // Extras are in the price the step froze and not in the Offering's default: both clicks name the former (#1434).
    expect(resumeButtonLabel(schema, { ...consent, estimated_credits: 95 }, true, tripo)).toBe(`${messages['ui.workspace.processing.plan_confirm_step']} · 95`);
    expect(resumeButtonLabel(schema, { ...consent, estimated_credits: 95 }, false, tripo)).toBe(`${messages['ui.workspace.processing.plan_prepare_step']} · 95`);
    expect(resumeButtonLabel(schema, consent, true, tripo)).toBe(`${messages['ui.workspace.processing.plan_confirm_step']} · 90`);
    expect(resumeButtonLabel(schema, consent, true, offering({ credits_metered: false }))).toBe(messages['ui.workspace.processing.plan_confirm_step']);
  });

  it('never names the Offering estimate in place of the price of the step (#1434)', () => {
    expect(stepPriceSuffix(schema, offering({ estimated_credits: 40 }), step({ estimated_credits: 90 }))).toBe(' · 90');
    expect(stepPriceSuffix(schema, offering({ estimated_credits: 40 }), step({ estimated_credits: undefined })))
      .toBe(` · ${messages['ui.workspace.processing.plan_credits_unknown']}`);
  });

  it('continues a step to be frozen again on the saved file at the price the server shows for it, with no consent grant yet (#326)', () => {
    const refrozen = step({ failure: 'plan_resume_saved_file', estimated_credits: 15 });
    expect(needsStepConsent(refrozen)).toBe(false);
    expect(resumeButtonLabel(schema, refrozen, false, offering({ estimated_credits: 10 }))).toBe(`${messages['ui.workspace.processing.plan_resume']} · 15`);
  });

  it('says that an undeclared price is unknown, on the button and to tell whether it changed, not 0 (#1450)', () => {
    const undeclared = step({ estimated_credits: 0 });
    expect(stepPriceSuffix(schema, offering({ estimated_credits: 0 }), undeclared)).toBe(` · ${messages['ui.pricing.unknown']}`);
    expect(shownStepPrice(offering({ estimated_credits: 0 }), undeclared)).toBe('unknown');
    expect(stepPriceSuffix(schema, offering({ credits_metered: false }), undeclared)).toBe('');
    expect(shownStepPrice(offering({ credits_metered: false }), undeclared)).toBe('unmetered');
  });

  it('asks to check the last submission when its result is unknown', () => {
    expect(resumeButtonLabel(schema, step({ failure: 'plan_submit_unknown' }), false, undefined)).toBe(messages['ui.workspace.processing.plan_reconcile']);
  });
});

describe('the plan a model shows by itself (#1455)', () => {
  const delivery = (state: string) => plan({ id: 'delivery', state, origin: 'delivery', failure: undefined }, [step({ state, failure: undefined, resumable: false })]);
  const own = (overrides: Partial<ProcessingPlan>, change: Partial<ProcessingPlanStep> = {}) => plan({ id: 'own', origin: 'browser', ...overrides }, [step(change)]);
  it('keeps the plan of the person that runs or waits before a conversion the platform started', () => {
    for (const waiting of [own({ failure: 'plan_consent_required' }, { failure: 'plan_consent_required' }), own({}), own({ state: 'RUNNING' }, { state: 'RUNNING' }),
      own({ state: 'FAILED' }, { state: 'FAILED', retryable: true, resumable: false })]) {
      expect(leadingPlan([delivery('SUCCEEDED'), delivery('RUNNING'), waiting])?.id).toBe('own');
    }
  });
  it('does not hide a conversion that is paused with paid work possibly outstanding, unless the plan of the person holds the model too', () => {
    const stuck = plan({ id: 'delivery', origin: 'delivery', failure: 'plan_submit_unknown' }, [step({ failure: 'plan_submit_unknown' })]);
    for (const waiting of [own({ failure: 'plan_consent_required' }, { failure: 'plan_consent_required' }),
      own({ state: 'FAILED' }, { state: 'FAILED', retryable: true, resumable: false })]) {
      expect(leadingPlan([stuck, waiting])?.id).toBe('delivery');
    }
    expect(leadingPlan([stuck, own({ failure: 'plan_submit_unknown' }, { failure: 'plan_submit_unknown' })])?.id).toBe('own');
  });
  it('takes a plan read without an origin for one of the person', () => {
    const old = own({ origin: undefined, failure: 'plan_consent_required' }, { failure: 'plan_consent_required' });
    expect(leadingPlan([delivery('SUCCEEDED'), old])?.id).toBe('own');
    expect(leadingPlan([own({ origin: undefined, state: 'SUCCEEDED' }, { state: 'SUCCEEDED' }), old])?.state).toBe('SUCCEEDED');
  });
  it('shows the newest plan otherwise', () => {
    const done = own({ state: 'SUCCEEDED' }, { state: 'SUCCEEDED', resumable: false });
    expect(leadingPlan([delivery('RUNNING'), done])?.id).toBe('delivery');
    expect(leadingPlan([done, own({ id: 'older' })])?.id).toBe('own');
    expect(leadingPlan([])).toBeUndefined();
  });
});

describe('ending a paused plan (#1432)', () => {
  it('is offered while the plan holds the model and could be continued', () => {
    for (const failure of ['plan_offering_unavailable', 'plan_submit_unknown', 'plan_reconciled_absent', 'plan_task_canceled']) {
      expect(planCanEnd(plan({ failure }, [step({ failure })]))).toBe(true);
    }
    expect(planCanEnd(plan({ failure: 'plan_consent_required' }, [step({ failure: 'plan_consent_required' })]))).toBe(false);
    expect(planCanEnd(plan({ state: 'FAILED' }, [step({ state: 'FAILED' })]))).toBe(false);
  });
  it('asks the server once, makes no grant, and passes on why it may not end', async () => {
    const paused = plan({ failure: 'plan_offering_unavailable' }, [step({ failure: 'plan_offering_unavailable' })]);
    const ended = plan({ state: 'FAILED', version: 4 }, [step({ state: 'FAILED', resumable: false })]);
    const { calls, fetcher } = recorder({ POST: { json: ended } });
    await expect(endProcessingPlan(schema, paused, fetcher)).resolves.toEqual(ended);
    expect(calls).toEqual([{ url: schema.runtime.http.routes.processing_plan_resume.replace('{planID}', 'plan%201'), method: 'POST',
      body: { expected_plan_version: 3, expected_offering_revision: 'r1', end_plan: true } }]);
    await expect(endProcessingPlan(schema, paused, recorder({ POST: { ok: false, status: 409, json: { detail: 'why' } } }).fetcher)).rejects.toThrow('why');
  });
});

describe('where a plan is read', () => {
  it('uses the item route of the Schema with the id escaped', () => {
    expect(processingPlanRoute(schema, 'plan 1')).toBe(schema.runtime.http.routes.processing_plan_item.replace('{planID}', 'plan%201'));
    expect(processingPlanRoute(schema, 'plan 1')).not.toContain('{planID}');
  });

  it('returns the plan the server sent, and rejects an answer that is not a plan', async () => {
    const body = plan();
    const good = recorder({ 'GET': { json: body } });
    await expect(fetchProcessingPlan(schema, 'plan 1', good.fetcher)).resolves.toMatchObject({ id: 'plan 1', version: 3 });
    expect(good.calls[0].url).toBe(processingPlanRoute(schema, 'plan 1'));
    const missing = recorder({ 'GET': { ok: false, status: 404 } });
    await expect(fetchProcessingPlan(schema, 'plan 1', missing.fetcher)).rejects.toThrow('plan 404');
    const strange = recorder({ 'GET': { json: { id: 7 } } });
    await expect(fetchProcessingPlan(schema, 'plan 1', strange.fetcher)).rejects.toThrow('invalid plan');
  });
});

describe('continuing a paused step', () => {
  const resumeUrl = schema.runtime.http.routes.processing_plan_resume.replace('{planID}', 'plan%201');
  const base = (overrides: Partial<Parameters<typeof resumeProcessingPlan>[0]> = {}) => ({
    schema, plan: plan(), step: step(), offering: offering(), pendingGrant: null, refreshOfferings: offeringsNow(), ...overrides,
  });

  it('resumes a plain step against the plan version and the Offering revision the person saw', async () => {
    const { calls, fetcher } = recorder();
    const refreshOfferings = offeringsNow();
    await expect(resumeProcessingPlan(base({ fetcher, refreshOfferings }))).resolves.toEqual({ kind: 'resumed' });
    expect(refreshOfferings).toHaveBeenCalledTimes(1);
    expect(calls).toEqual([{ url: resumeUrl, method: 'POST', body: { expected_plan_version: 3, expected_offering_revision: 'r1', expected_price: { estimated_credits: 10 } } }]);
  });

  it('names and sends the price of a step shown at a new one (#1358)', async () => {
    const quote = { version: 1 as const, unit: 'meshy.credit', unit_label: 'Meshy credits', base_amount: '40', extra_amount: '0', total_amount: '40' };
    const { calls, fetcher } = recorder();
    await resumeProcessingPlan(base({ fetcher, step: step({ failure: 'plan_offering_changed', estimated_credits: undefined, native_quote: quote }) }));
    await resumeProcessingPlan(base({ fetcher, step: step({ failure: 'plan_offering_changed', estimated_credits: 9 }) }));
    expect(calls.map((call) => (call.body as { expected_price?: unknown }).expected_price)).toEqual([{ native_quote: quote }, { estimated_credits: 9 }]);
    expect(resumeButtonLabel(schema, step({ failure: 'plan_offering_changed', estimated_credits: 9 }), false, offering({ estimated_credits: 5, credits_metered: true }))).toContain('9');
  });

  it('refuses to resume when the Offering changed or went away in the meantime, without calling the server', async () => {
    for (const current of [[offering({ revision: 'r2' })], [offering({ available: false })], [offering({ id: 'other' })], []]) {
      const { calls, fetcher } = recorder();
      await expect(resumeProcessingPlan(base({ fetcher, refreshOfferings: offeringsNow(current) })))
        .rejects.toThrow(messages['ui.workspace.processing.plan_offering_changed']);
      expect(calls).toEqual([]);
    }
    const { fetcher } = recorder();
    await expect(resumeProcessingPlan(base({ fetcher, refreshOfferings: vi.fn(async () => undefined) })))
      .rejects.toThrow(messages['ui.workspace.processing.plan_offering_changed']);
  });

  it('reconciles an unknown submission without re-checking the Offering', async () => {
    const { calls, fetcher } = recorder();
    const refreshOfferings = offeringsNow();
    const unknown = step({ failure: 'plan_submit_unknown', revision: 'r0' });
    await resumeProcessingPlan(base({ fetcher, refreshOfferings, step: unknown, offering: undefined }));
    expect(refreshOfferings).not.toHaveBeenCalled();
    expect(calls).toEqual([{ url: resumeUrl, method: 'POST', body: { expected_plan_version: 3, expected_offering_revision: 'r0' } }]);
  });

  describe('a step that waits for consent', () => {
    const consent = step({ failure: 'plan_consent_required' });
    const grantUrl = schema.runtime.http.routes.task_grants;
    const decisionUrl = schema.runtime.http.routes.task_grant_decision.replace('{requestID}', 'req%201');

    it('makes the grant first and waits for a second click to approve it', async () => {
      const { calls, fetcher } = recorder({ [grantUrl]: { json: { request_id: 'req 1', status: 'pending' } } });
      const onGrant = vi.fn();
      const outcome = await resumeProcessingPlan(base({ fetcher, step: consent, onGrant }));
      expect(outcome).toMatchObject({ kind: 'confirm', grant: { requestId: 'req 1', planVersion: 3, preparedInputId: 'pi1', planStepId: 'ps1' } });
      expect(onGrant).toHaveBeenCalledWith(expect.objectContaining({ requestId: 'req 1' }));
      expect(calls).toEqual([{ url: grantUrl, method: 'POST', body: { prepared_input_id: 'pi1', plan_id: 'plan 1', plan_step_id: 'ps1' } }]);
    });

    it('approves the kept grant on the second click, then resumes with its request id', async () => {
      const { calls, fetcher } = recorder();
      const pendingGrant: PendingStepGrant = { requestId: 'req 1', planVersion: 3, preparedInputId: 'pi1', planStepId: 'ps1' };
      await expect(resumeProcessingPlan(base({ fetcher, step: consent, pendingGrant }))).resolves.toEqual({ kind: 'resumed' });
      expect(calls).toEqual([
        { url: decisionUrl, method: 'PUT', body: { decision: 'approve' } },
        { url: resumeUrl, method: 'POST', body: { expected_plan_version: 3, expected_offering_revision: 'r1', authorization_request_id: 'req 1' } },
      ]);
    });

    it('goes straight on when the approval mode already approved the grant', async () => {
      const { calls, fetcher } = recorder({ [grantUrl]: { json: { request_id: 'req 1', status: 'approved', approved_by_policy: true } } });
      await expect(resumeProcessingPlan(base({ fetcher, step: consent }))).resolves.toEqual({ kind: 'resumed' });
      expect(calls.map((call) => call.method + ' ' + (call.url === resumeUrl ? 'resume' : call.url === grantUrl ? 'grant' : 'other')))
        .toEqual(['POST grant', 'POST resume']);
      expect(calls[1].body).toMatchObject({ authorization_request_id: 'req 1' });
    });

    it('does not take a policy flag on a grant that is not approved as approval', async () => {
      const { fetcher } = recorder({ [grantUrl]: { json: { request_id: 'req 1', status: 'pending', approved_by_policy: true } } });
      await expect(resumeProcessingPlan(base({ fetcher, step: consent }))).resolves.toMatchObject({ kind: 'confirm' });
    });

    it('drops a grant made for another plan version or another prepared step', async () => {
      for (const stale of [{ planVersion: 2 }, { preparedInputId: 'other' }, { planStepId: 'other' }]) {
        const { calls, fetcher } = recorder();
        const pendingGrant: PendingStepGrant = { requestId: 'req 1', planVersion: 3, preparedInputId: 'pi1', planStepId: 'ps1', ...stale };
        await expect(resumeProcessingPlan(base({ fetcher, step: consent, pendingGrant }))).rejects.toBeInstanceOf(StepChangedError);
        expect(calls).toEqual([]);
      }
    });

    it('needs the prepared step the server names', async () => {
      const { calls, fetcher } = recorder();
      await expect(resumeProcessingPlan(base({ fetcher, step: step({ failure: 'plan_consent_required', prepared_input_id: undefined }) })))
        .rejects.toThrow('prepared step missing');
      expect(calls).toEqual([]);
    });

    it('reports the server reason when the grant or the approval is refused', async () => {
      const refusedGrant = recorder({ [grantUrl]: { ok: false, status: 409, json: { detail: '已经处理过' } } });
      await expect(resumeProcessingPlan(base({ fetcher: refusedGrant.fetcher, step: consent }))).rejects.toThrow('已经处理过');
      const refusedDecision = recorder({ [decisionUrl]: { ok: false, status: 403, json: {} } });
      const pendingGrant: PendingStepGrant = { requestId: 'req 1', planVersion: 3, preparedInputId: 'pi1', planStepId: 'ps1' };
      await expect(resumeProcessingPlan(base({ fetcher: refusedDecision.fetcher, step: consent, pendingGrant }))).rejects.toThrow('HTTP 403');
      expect(refusedDecision.calls).toHaveLength(1);
    });
  });

  it('reports the server reason (or the status) when the resume itself is refused', async () => {
    const withReason = recorder({ [resumeUrl]: { ok: false, status: 409, json: { detail: '计划版本已变化' } } });
    await expect(resumeProcessingPlan(base({ fetcher: withReason.fetcher }))).rejects.toThrow('计划版本已变化');
    const bare = recorder({ [resumeUrl]: { ok: false, status: 500 } });
    await expect(resumeProcessingPlan(base({ fetcher: bare.fetcher }))).rejects.toThrow('HTTP 500');
  });
});

// #251: a failed checkpoint pauses the plan before the next step. The panel
// shows the check and lets the person continue; the server records a waiver.
describe('a plan stopped by a failed checkpoint (#251)', () => {
  const stopped = () => plan({ state: 'PAUSED', failure: 'plan_checkpoint_failed', version: 7 }, [
    step({ capability: 'remesh', state: 'SUCCEEDED', failure: 'plan_checkpoint_failed', resumable: false,
      checkpoint: { state: 'failed', checks: [{ check: 'triangles', maximum: 60000 }],
        results: [{ check: 'triangles', status: 'fail', actual: 100000 }] } }),
    step({ capability: 'rigging', state: 'PENDING', failure: undefined, resumable: false, prepared_input_id: undefined, prepared_input_hash: undefined }),
  ]);

  it('names the failed checkpoint step and keeps the model held', () => {
    expect(checkpointStopsPlan(stopped())).toBe(true);
    expect(failedCheckpointStep(stopped())?.capability).toBe('remesh');
    expect(checkpointStopsPlan(plan())).toBe(false);
  });

  it('may be ended while nothing is under way or unknown (#1490)', async () => {
    expect(planCanEnd(stopped())).toBe(true);
    const [checked, next] = stopped().steps;
    expect(planCanEnd({ ...stopped(), steps: [checked, { ...next, state: 'SKIPPED' }, next] })).toBe(true);
    // Nothing is left to run: continuing finishes the plan for free, and the server refuses to end it.
    expect(planCanEnd({ ...stopped(), steps: [checked] })).toBe(false);
    expect(planCanEnd({ ...stopped(), steps: [checked, { ...next, state: 'SKIPPED' }] })).toBe(false);
    for (const open of [{ state: 'RUNNING' }, { state: 'PAUSED', failure: 'plan_submit_unreconciled' }, { submission_uncertain: true }, { task_id: 't2' }, { prepared_input_id: 'p2' }]) {
      expect(planCanEnd({ ...stopped(), steps: [checked, { ...next, ...open }] })).toBe(false);
    }
    const ended = { ...stopped(), state: 'FAILED', version: 4, failure: 'plan_ended' };
    const api = recorder({ POST: { ok: true, json: ended } });
    await expect(endProcessingPlan(schema, stopped(), api.fetcher)).resolves.toEqual(ended);
    expect(api.calls[0].body).toEqual({ expected_plan_version: stopped().version, expected_offering_revision: checked.revision, end_plan: true });
    await expect(endProcessingPlan(schema, stopped(), recorder({ POST: { ok: false, status: 409, json: { detail: 'why' } } }).fetcher)).rejects.toThrow('why');
    expect(planHoldsModel(stopped())).toBe(true);
  });

  it('continues through the resume route with the displayed version and step revision', async () => {
    const updated = { ...stopped(), state: 'PENDING', failure: undefined, version: 8 };
    const api = recorder({ '/resume': { json: updated } });
    await expect(continuePastCheckpoint(schema, stopped(), api.fetcher)).resolves.toEqual(updated);
    expect(api.calls).toEqual([{
      url: schema.runtime.http.routes.processing_plan_resume!.replace('{planID}', 'plan%201'),
      method: 'POST', body: { expected_plan_version: 7, expected_offering_revision: 'r1' },
    }]);
  });

  it('reports an actionable error when the continue is refused', async () => {
    const api = recorder({ '/resume': { ok: false, status: 409, json: {} } });
    await expect(continuePastCheckpoint(schema, stopped(), api.fetcher))
      .rejects.toThrow(messages['ui.workspace.processing.plan_continue_checkpoint_failed']);
  });
});
