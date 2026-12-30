/**
 * The facts shown in the shared 任务详情 (ResultDetail): which rows, in which order, and which
 * actions a given result offers. Pure functions over the public task wire, the offering that ran
 * it and the Product Schema; no component state. All wording is Product Schema text.
 */

import { offeringShowsCredits, type OfferingParameterWire, type OfferingWire } from '@/lib/agent-offerings';
import type { AgentParameterState, AgentParamValues } from '@/lib/agent-params';
import { formatSchemaText, parameterConditionMatches, schemaCountMessage, schemaText, type ProductSchema } from '@/lib/product-schema';
import { findTaskState, projectNotices, projectQueueNotice, projectRetryNotice, projectTaskAssets, type TrackedAsset, type TrackedNotice, type TrackedQueueNotice, type TrackedRetryNotice } from '@/lib/workspace/task-projection';
import { ratioOfSize } from '@/lib/workspace/generation-params';
import { retiredModelName } from '@/lib/workspace/retired-models';
import { primaryParent, type VersionTiles } from '@/lib/workspace/versions';
import { versionLabel } from '@/lib/workspace/version-label';
import { formatNativePrice, parseNativeQuote, type NativeQuote } from '@/lib/pricing';
import { inputDerivationText, parseInputDerivations, type InputDerivation } from '@/lib/workspace/input-derivation';

/** GET /api/v1/tasks/{id}. `input` and `credits_charged` are the owner-scoped projection of the frozen input and the settled cost; older servers omit them. */
export interface TaskDetailWire {
  id: string;
  sessionId: string;
  capability: string;
  offeringId: string;
  providerId: string;
  modelId: string;
  state: string;
  progress: number;
  failure: { detail: string; retryable: boolean } | null;
  createdAt: string;
  finishedAt: string;
  prompt: string;
  parameters: Record<string, unknown>;
  creditsCharged: number | null;
  nativeQuote?: NativeQuote | null;
  recoverySource: { sourceTaskId: string; sourceAttemptId: string; sourceOfferingId: string; sourceOfferingRevision: string } | null;
  /** Owner-scoped: reference images sent as a re-encoded copy to fit the Offering (#276); older servers omit it. */
  inputDerivations: InputDerivation[];
  assetCount: number;
  /** Owner-scoped public artifacts, including files that have no media preview. */
  assets: TrackedAsset[];
  /** 因上游限流等原因排队时的说明，文案由服务端按请求语言解析。 */
  queueNotice?: TrackedQueueNotice;
  /** 已成功但没有交付全部内容时的说明（#284），文案由服务端按请求语言解析。 */
  notices?: TrackedNotice[];
  /** 系统自动重试过时的说明（#1309），文案由服务端按请求语言解析。 */
  retryNotice?: TrackedRetryNotice;
}

const str = (value: unknown): string => (typeof value === 'string' ? value : '');
const isRecord = (value: unknown): value is Record<string, unknown> => value !== null && typeof value === 'object' && !Array.isArray(value);

export function parseTaskDetail(raw: unknown): TaskDetailWire | null {
  if (!isRecord(raw) || !str(raw.id)) return null;
  const input = isRecord(raw.input) ? raw.input : {};
  const parameters = isRecord(input.parameters) ? input.parameters : {};
  const failure = isRecord(raw.failure) ? { detail: str(raw.failure.detail), retryable: raw.failure.retryable === true } : null;
  return {
    id: str(raw.id),
    sessionId: str(raw.session_id),
    capability: str(raw.capability),
    offeringId: str(raw.offering_id),
    providerId: str(raw.provider_id),
    modelId: str(raw.model_id),
    state: str(raw.state),
    progress: typeof raw.progress === 'number' ? raw.progress : 0,
    failure,
    createdAt: str(raw.created_at),
    finishedAt: str(raw.finished_at),
    prompt: str(input.prompt) || str(parameters.prompt),
    parameters,
    creditsCharged: typeof raw.credits_charged === 'number' && Number.isFinite(raw.credits_charged) ? raw.credits_charged : null,
    ...(Object.hasOwn(raw, 'native_quote') ? { nativeQuote: parseNativeQuote(raw.native_quote) } : {}),
    recoverySource: isRecord(raw.recovery_source) && str(raw.recovery_source.source_task_id)
      ? {
        sourceTaskId: str(raw.recovery_source.source_task_id),
        sourceAttemptId: str(raw.recovery_source.source_attempt_id),
        sourceOfferingId: str(raw.recovery_source.source_offering_id),
        sourceOfferingRevision: str(raw.recovery_source.source_offering_revision),
      }
      : null,
    inputDerivations: parseInputDerivations(raw.input_derivations),
    assets: projectTaskAssets(raw.assets),
    ...(projectQueueNotice(raw.queue_notice) ? { queueNotice: projectQueueNotice(raw.queue_notice) } : {}),
    ...(projectNotices(raw.notices).length > 0 ? { notices: projectNotices(raw.notices) } : {}),
    ...(projectRetryNotice(raw.retry_notice) ? { retryNotice: projectRetryNotice(raw.retry_notice) } : {}),
    assetCount: Array.isArray(raw.assets) ? raw.assets.filter((asset) => isRecord(asset) && str(asset.media_type).startsWith('image/')).length : 0,
  };
}

export interface DetailRow {
  key: string;
  label: string;
  value: string;
  parentKey?: string;
}

export interface DetailFacts {
  /** The task as the server reports it; null for an uploaded asset or before the answer arrives. */
  task: TaskDetailWire | null;
  offering?: OfferingWire | undefined;
  /** Prompt known on this side (task tracker, the card that was clicked) when the server's answer has none. */
  fallbackPrompt?: string;
  /** Measured pixels of the loaded picture, when the parameters name no size. */
  measured?: { width: number; height: number } | null;
  /** Capability to name when the server has not answered yet. */
  capability?: string;
  source?: DetailSource;
}

export interface DetailSource { label: string; parentKey: string }

/**
 * Same recorded parent used by the stage header, also retained for file-only tasks. Unloaded and unknown parents
 * stay unknown. A version of the chain that records no parent at all (a text-to-image result) was made from no
 * earlier version: it says so instead of "unknown" (#617).
 */
export function detailSource(schema: ProductSchema, taskId: string, versions: VersionTiles): DetailSource {
  const key = versions.byTask.get(taskId);
  const tile = key ? versions.tiles.find((entry) => entry.key === key) : undefined;
  const parents = tile?.parents ?? versions.fileTaskParents.get(taskId);
  // A task the chain has not listed yet (#720) has a source that is not loaded, not "no source".
  if (parents && parents.length === 0 && !tile?.sourcePending) return { label: schemaText(schema, 'ui.result.detail.no_source'), parentKey: '' };
  const parent = primaryParent({ parents: parents ?? [] });
  const source = parent?.known ? versions.tiles.find((entry) => entry.key === parent.key && entry.status === 'ready') : undefined;
  return source ? { label: formatSchemaText(schemaText(schema, 'ui.result.detail.made_from'), { parent: versionLabel(schema, source, source.domain) }), parentKey: source.key }
    : { label: schemaText(schema, 'ui.result.detail.unknown_source'), parentKey: '' };
}

/**
 * Rows of a picture with no Task, an upload or an Agent crop of the version strip (#587, #617): what it is
 * ("裁图" / "上传"), the version a crop was cut from (with its jump target) and its size, the server's pixel
 * size or else the measured one. An upload records no source, so it has no source row; a picture the chain
 * does not list yet has no rows.
 */
export function uploadDetailRows(
  schema: ProductSchema,
  objectId: string,
  versions: VersionTiles,
  measured: { width: number; height: number } | null,
): DetailRow[] {
  const key = versions.byTask.get(objectId);
  const tile = key ? versions.tiles.find((entry) => entry.key === key) : undefined;
  if (!tile) return [];
  const rows: DetailRow[] = [{ key: 'type', label: field(schema, 'type'), value: versionLabel(schema, tile, tile.domain) }];
  if (tile.parents.length > 0) {
    const source = detailSource(schema, objectId, versions);
    rows.push({ key: 'source', label: field(schema, 'source'), value: source.label, ...(source.parentKey ? { parentKey: source.parentKey } : {}) });
  }
  const size = tile.size ?? measured;
  if (size && size.width > 0 && size.height > 0) rows.push({ key: 'size', label: field(schema, 'size'), value: `${size.width}x${size.height}` });
  return rows;
}

const field = (schema: ProductSchema, name: string): string => schemaText(schema, `ui.result.detail.field.${name}`);

/** A task parameter that is about the request text or its inputs, never a "main parameter". */
const NON_DISPLAY_SEMANTICS = new Set(['prompt', 'negative-prompt', 'reference-image', 'source-asset', 'source-task', 'source-url', 'source-name', 'mask', 'action', 'task-id']);
const NON_DISPLAY_TYPES = new Set(['asset', 'asset-array']);
const SIZE_NAMES = new Set(['size', 'resolution']);
const RATIO_NAMES = new Set(['aspect_ratio', 'ratio']);
const COUNT_NAMES = new Set(['n', 'max_images', 'count']);

function optionLabel(param: OfferingParameterWire, value: unknown): string {
  const text = String(value);
  return param.options?.find((option) => String(option.value) === text)?.label ?? text;
}

function valueText(schema: ProductSchema, param: OfferingParameterWire, value: unknown): string {
  // A boolean with declared options (a two-choice mode) reads as the chosen option's label.
  if (typeof value === 'boolean' && param.options?.some((option) => option.value === String(value))) return optionLabel(param, value);
  if (typeof value === 'boolean') return schemaText(schema, value ? 'ui.result.detail.yes' : 'ui.result.detail.no');
  if (Array.isArray(value)) {
    // A frozen task keeps the values it was submitted with. An option the current Offering no
    // longer declares (a withdrawn format such as BLEND) is left out instead of shown raw.
    const declared = param.options?.length
      ? value.filter((item) => param.options?.some((option) => String(option.value) === String(item)))
      : value;
    return declared.map((item) => optionLabel(param, item)).join(schemaText(schema, 'ui.studio.list_separator'));
  }
  if (isRecord(value)) return '';
  return optionLabel(param, value);
}

function shownParameters(offering: OfferingWire | undefined): OfferingParameterWire[] {
  return (offering?.parameters ?? []).filter((param) => param.presentation?.surface !== 'hidden'
    && !NON_DISPLAY_TYPES.has(param.type) && !(param.semantic && NON_DISPLAY_SEMANTICS.has(param.semantic)));
}

/**
 * What "generate again" writes as the person's settings of the Offering (#1315): the values the task ran with, at their
 * defaults too, because automatic is not always the default (a purpose sets its own face count). Only a setting the
 * Schema declares for single calls (a tool's argument_defaults, such as the background) goes back to automatic at its
 * default: a pinned `auto` background would refuse the Agent's next transparent picture. A setting the task does not have (made before the setting
 * existed) also goes back to automatic when the Agent left a value there, or the redo would run with that value.
 * The person's own pins of settings the task says nothing about, and pins of the same default, stay. So does a
 * remote address: the public task never shows one (publicTaskInput), so its absence does not say the task ran without it.
 * The value declared for single calls (a transparent background) is not
 * pinned either, or every later picture would have it; regeneratePrompt says it in the message instead.
 */
export function regenerateParameters(
  schema: ProductSchema,
  offering: OfferingWire | undefined,
  taskParameters: Record<string, unknown>,
  states: Record<string, AgentParameterState>,
): AgentParamValues {
  const values: AgentParamValues = {};
  for (const param of offering?.parameters ?? []) {
    const surface = param.presentation?.surface;
    if (param.fixed || surface === 'hidden' || surface === 'readonly') continue;
    const state = states[param.name];
    if (!(param.name in taskParameters)) {
      if (state?.source === 'agent' && !param.name.endsWith('_url')) values[param.name] = null;
      continue;
    }
    const value = taskParameters[param.name];
    const perCall = callArguments(schema, param.name);
    const single = perCall.some((entry) => sameValue(entry.value, value)) || (perCall.length > 0 && sameValue(value, param.default));
    if (!single) {
      values[param.name] = value as AgentParamValues[string];
    } else if (state?.source !== 'user' || !sameValue(state.value, value)) {
      values[param.name] = null;
    }
  }
  return values;
}

/** The Schema's declarations that make a parameter a setting of single calls (#1315). */
function callArguments(schema: ProductSchema, name: string) {
  return schema.chat.tools.flatMap((tool) => tool.argument_defaults ?? []).filter((entry) => entry.parameter === name);
}

/** The defaults by Offering of a call that has this value, or nothing when the value is not one for single calls (#1315). */
function callDefaults(schema: ProductSchema, name: string, value: unknown) {
  return callArguments(schema, name).find((entry) => sameValue(entry.value, value))?.parameters;
}

/**
 * The message "generate again" puts into the composer (#1315): the prompt, and in words the settings that hold for one
 * call only, so the Agent passes them again and the person can see and change them. A read-only setting that differs from
 * what such a call gets by itself (a 4K transparent picture where the default is 2K) is named too: the person cannot
 * pin it, and the redo would silently come out at the default.
 */
export function regeneratePrompt(
  schema: ProductSchema,
  offering: OfferingWire | undefined,
  taskParameters: Record<string, unknown>,
  prompt: string,
): string {
  const params = shownParameters(offering).filter((param) => !param.fixed && param.name in taskParameters);
  const named = new Set<OfferingParameterWire>();
  for (const param of params) {
    const defaults = callDefaults(schema, param.name, taskParameters[param.name]);
    if (!defaults) continue;
    named.add(param);
    const own = defaults[offering?.id ?? ''] ?? {};
    for (const other of params) {
      if (other.name in own && other.presentation?.surface === 'readonly' && !sameValue(own[other.name], taskParameters[other.name])) named.add(other);
    }
  }
  if (named.size === 0) return prompt;
  const settings = [...named].map((param) => formatSchemaText(schemaText(schema, 'ui.result.detail.regenerate_setting'),
    { label: param.label, value: valueText(schema, param, taskParameters[param.name]) }));
  return formatSchemaText(schemaText(schema, 'ui.result.detail.regenerate_settings'), { prompt, settings: settings.join(schemaText(schema, 'ui.studio.list_separator')) });
}

/**
 * Whether the server's answer carries what the task was submitted with. It leaves the input out when it could not
 * read it or for another reader; "generate again" must not take that for a task without any setting.
 */
export function taskInputKnown(task: Pick<TaskDetailWire, 'prompt' | 'parameters'>): boolean {
  return task.prompt !== '' || Object.keys(task.parameters).length > 0;
}

function sameValue(left: unknown, right: unknown): boolean {
  return JSON.stringify(left) === JSON.stringify(right);
}

function formatTime(schema: ProductSchema, iso: string): string {
  const parsed = Date.parse(iso);
  return Number.isFinite(parsed) ? new Date(parsed).toLocaleString(schema.runtime.frontend.display_locale) : '';
}

export function formatDuration(schema: ProductSchema, startIso: string, endIso: string): string {
  const start = Date.parse(startIso);
  const end = Date.parse(endIso);
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) return '';
  const total = Math.round((end - start) / 1000);
  const minutes = Math.floor(total / 60);
  return minutes > 0
    ? formatSchemaText(schemaText(schema, 'ui.result.detail.duration_minutes'), { minutes, seconds: total % 60 })
    : formatSchemaText(schemaText(schema, 'ui.result.detail.duration_seconds'), { seconds: total });
}

/** What the credits row says: the amount only when the offering is credits-metered and the server reports one; otherwise the Schema's "not applicable" mark. */
export function creditsText(schema: ProductSchema, offering: OfferingWire | undefined, charged: number | null): string {
  if (offering && offeringShowsCredits(offering) && charged !== null) {
    return schemaCountMessage(schema, 'ui.studio.approval.card.credits_value', charged, { credits: charged });
  }
  return schemaText(schema, 'ui.result.detail.not_applicable');
}

export function detailPrompt(facts: Pick<DetailFacts, 'task' | 'fallbackPrompt'>): string {
  return (facts.task?.prompt || facts.fallbackPrompt || '').trim();
}

/**
 * Rows in reading order: type, model, size, ratio, count, the offering's other declared
 * parameters, status, credits, times. A row whose value is unknown is left out. The credits
 * row exists only for a credits-metered offering (Meshy, Tripo, ...); there it reads "/" until
 * the server reports an estimate. Unmetered providers (GPT, Gemini images) have no credits row.
 */
export function buildDetailRows(schema: ProductSchema, facts: DetailFacts): DetailRow[] {
  const { task, offering } = facts;
  const rows: DetailRow[] = [];
  const add = (key: string, value: string) => { if (value) rows.push({ key, label: field(schema, key), value }); };
  const capabilityId = task?.capability || facts.capability || offering?.capability || '';
  const capability = schema.capabilities.find((item) => item.id === capabilityId);
  add('type', capability ? (capability.label_cn || capability.label) : capabilityId);
  if (task) {
    const source = facts.source;
    rows.push({ key: 'source', label: field(schema, 'source'), value: source?.label || schemaText(schema, 'ui.result.detail.unknown_source'), ...(source?.parentKey ? { parentKey: source.parentKey } : {}) });
    add('step', capability?.label_cn || capability?.label || '');
  }
  const model = offering?.model_name || retiredModelName(schema.runtime.frontend.retired_generation_models, task) || task?.modelId || '';
  const provider = offering?.provider_name || task?.providerId || '';
  add('model', [model, provider && provider !== model ? provider : ''].filter(Boolean).join(' · '));

  const params = shownParameters(offering);
  const entered = task?.parameters ?? {};
  const valueOf = (param: OfferingParameterWire) => (entered[param.name] !== undefined && entered[param.name] !== null && entered[param.name] !== '' ? entered[param.name] : undefined);
  // A size or ratio the Offering leaves out of the request (omit_when) did not shape the result: show the measured one (#1194).
  const sentValueOf = (param: OfferingParameterWire) => ((param.omit_when ?? []).some((condition) => parameterConditionMatches(condition, entered)) ? undefined : valueOf(param));
  const used = new Set<string>();
  const sizeParam = params.find((param) => param.semantic === 'output-size' || SIZE_NAMES.has(param.name));
  const sizeValue = sizeParam ? sentValueOf(sizeParam) : undefined;
  if (sizeParam) used.add(sizeParam.name);
  const measured = facts.measured ? `${facts.measured.width}x${facts.measured.height}` : '';
  add('size', sizeValue !== undefined ? valueText(schema, sizeParam as OfferingParameterWire, sizeValue) : measured);
  const ratioParam = params.find((param) => RATIO_NAMES.has(param.name));
  if (ratioParam) used.add(ratioParam.name);
  const ratioValue = ratioParam ? sentValueOf(ratioParam) : undefined;
  add('ratio', ratioValue !== undefined ? valueText(schema, ratioParam as OfferingParameterWire, ratioValue) : ratioOfSize(String(sizeValue ?? measured)) ?? '');
  const countParam = params.find((param) => COUNT_NAMES.has(param.name));
  if (countParam) used.add(countParam.name);
  const countValue = countParam ? valueOf(countParam) : undefined;
  // Without a count parameter the number of delivered pictures is the count, but only for an
  // image task: the pictures of a 3D task are its texture maps and thumbnail, not results.
  const countsPictures = capability?.domain === 'image';
  add('count', countValue !== undefined ? String(countValue) : (countsPictures && task && task.assetCount > 0 ? String(task.assetCount) : ''));

  for (const param of params) {
    if (used.has(param.name)) continue;
    const value = valueOf(param);
    if (value === undefined) continue;
    const text = valueText(schema, param, value);
    if (text) rows.push({ key: `param.${param.name}`, label: param.label, value: text });
  }

  // A reference image sent as a compressed copy (#276): one row each, in parameter order.
  for (const derivation of task?.inputDerivations ?? []) {
    const param = offering?.parameters?.find((item) => item.name === derivation.parameter);
    const name = param?.label || derivation.parameter;
    const label = param?.type === 'asset' ? name : `${name} ${derivation.index + 1}`;
    rows.push({ key: `input_derivation.${derivation.parameter}.${derivation.index}`, label: field(schema, 'input_derivation'), value: inputDerivationText(schema, derivation, label) });
  }

  const presentation = task ? findTaskState(schema.task_states, task.state) : null;
  add('status', presentation?.label ?? '');
  if (task?.nativeQuote !== undefined) {
    const quote = task.nativeQuote;
    rows.push({ key: 'native_quote', label: schemaText(schema, 'ui.pricing.totals_heading'), value: quote
      ? formatSchemaText(schemaText(schema, 'ui.pricing.frozen_estimate'), { amount: formatNativePrice(quote.total_amount, quote.unit_label) ?? schemaText(schema, 'ui.pricing.unknown') })
      : schemaText(schema, 'ui.pricing.unknown') });
  } else if (offering && offeringShowsCredits(offering)) {
    rows.push({ key: 'credits', label: field(schema, 'credits'), value: creditsText(schema, offering, task?.creditsCharged ?? null) });
  }
  add('created', task ? formatTime(schema, task.createdAt) : '');
  add('finished', task ? formatTime(schema, task.finishedAt) : '');
  add('duration', task ? formatDuration(schema, task.createdAt, task.finishedAt) : '');
  return rows;
}

export type DetailStatus = 'pending' | 'running' | 'ready' | 'failed';

/** Public task state to the four states the dialog tells apart, read from the Schema's task_states. */
export function detailStatus(schema: ProductSchema, state: string): DetailStatus | null {
  const presentation = findTaskState(schema.task_states, state);
  if (!presentation) return null;
  if (presentation.outcome === 'success') return 'ready';
  if (presentation.outcome === 'failure' || presentation.outcome === 'canceled') return 'failed';
  return presentation.outcome === 'running' ? 'running' : 'pending';
}

export interface ActionContext {
  /** Image or model; assets that are not generated media (video, files) offer download only. */
  kind: 'image' | 'model' | 'splat' | 'other';
  status: DetailStatus;
  /** The result came from a task (not an uploaded asset). */
  hasTask: boolean;
  /** The result belongs to the session in view, so it can take the stage. */
  inActiveSession: boolean;
  hasPrompt: boolean;
  hasFile: boolean;
  /**
   * A picture of the session with no Task that still is a stage object: an upload or an Agent crop of the
   * version strip (#587). It can be inserted into the canvas; nothing else a Task offers applies to it.
   */
  stageObject?: boolean;
}

export interface DetailActions {
  download: boolean;
  openOnCanvas: boolean;
  /** Image to 3D model. */
  sendTo3D: boolean;
  /** Model screenshot to 2D. */
  sendTo2D: boolean;
  regenerate: boolean;
  copyPrompt: boolean;
}

/** Which buttons a result shows. Only a finished result has a file; in auto mode both conversions are offered. */
export function detailActions(context: ActionContext): DetailActions {
  const ready = context.status === 'ready' && context.hasFile;
  const media = context.kind === 'image' || context.kind === 'model';
  return {
    download: ready,
    openOnCanvas: ready && media && context.inActiveSession && (context.hasTask || (context.kind === 'image' && context.stageObject === true)),
    sendTo3D: ready && context.kind === 'image' && context.hasTask && context.inActiveSession,
    sendTo2D: ready && context.kind === 'model' && context.hasTask && context.inActiveSession,
    regenerate: context.hasTask && context.hasPrompt && context.inActiveSession && (context.status === 'ready' || context.status === 'failed'),
    copyPrompt: context.hasPrompt,
  };
}

/**
 * Why an action that fits the result is still not usable, as a Schema text key; null when nothing blocks
 * it. A result of another session is shown dimmed with this reason on the button, instead of vanishing.
 */
export function detailBlockedReason(context: ActionContext): 'ui.result.detail.disabled.other_session' | null {
  const ready = context.status === 'ready' && context.hasFile;
  const media = context.kind === 'image' || context.kind === 'model';
  return ready && media && context.hasTask && !context.inActiveSession ? 'ui.result.detail.disabled.other_session' : null;
}

/** The conversion this kind of result offers; auto mode never hides one. */
export function conversionAllowed(kind: ActionContext['kind']): 'sendTo3D' | 'sendTo2D' | null {
  if (kind === 'image') return 'sendTo3D';
  if (kind === 'model') return 'sendTo2D';
  return null;
}
