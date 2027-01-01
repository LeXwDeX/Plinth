/**
 * 原生 Offering 目录线协议（GET /api/v1/offerings，路由由 Product Schema
 * runtime.http.routes.offerings 声明）。harness 面板据此渲染所选 Offering
 * 的请求参数，并映射为 SchemaParameters 可消费的 ParamSchema。
 */

import type { ModelInputLimits, ProductSchema } from './product-schema';
import type { NativeQuote } from './pricing';
import type {
  ParamCondition,
  ParamForcedValue,
  ParamNotice,
  ParamOption,
  ParamSchema,
} from './providers/types';

/** Schema `image_size`: the bounds of a custom width×height output size (internal/schema ImageSizeConstraint). */
export interface ImageSizeConstraintWire {
  min_pixels: number;
  max_pixels: number;
  max_edge?: number;
  multiple?: number;
  max_ratio: number;
}

export interface OfferingParameterWire {
  name: string;
  label: string;
  type: string;
  required?: boolean;
  default?: unknown;
  options?: ParamOption[];
  minimum?: number;
  maximum?: number;
  /** Schema `maximum_when`: conditional upper bounds of a number input; `also_when` must match too. */
  maximum_when?: Array<{ when: ParamCondition; also_when?: ParamCondition[]; maximum: number }>;
  max_length?: number;
  min_items?: number;
  max_items?: number;
  media_types?: string[];
  extensions?: string[];
  max_bytes?: number;
  uploaded_model?: { native_only?: boolean; profile_id: string; profile_revision?: string; profile_limits?: ModelInputLimits; require_textures?: boolean;
    require_single_base_color_texture?: boolean; requirements?: string };
  /**
   * #949: a parameter that takes the raw file of a model import (semantic `import-source`): one upload the person made
   * with the Schema's import purpose, never a Task output, and never judged as a static GLB. The formats and byte
   * ceiling it names are `extensions` and `max_bytes` above; `asset_type` is the stored type (`model_import.asset_type`).
   */
  import_source?: { asset_type: string; requirements?: string };
  task_capabilities?: string[];
  task_source_kind?: 'upstream_job' | 'assets';
  /** Schema: past this age (seconds since the source Task was created) the Provider no longer keeps the referenced job (#325). */
  upstream_job_max_age_seconds?: number;
  task_offerings?: string[];
  same_provider?: boolean;
  integer?: boolean;
  /** The custom pixel sizes the parameter accepts besides its options (#272: the canvas output-size rule reads it). */
  image_size?: ImageSizeConstraintWire;
  description?: string;
  omit_when?: ParamCondition[];
  forced_when?: ParamForcedValue[];
  presentation?: {
    surface?: string;
    control?: string;
    step?: number;
    disabled_when?: ParamCondition[];
    visible_when?: ParamCondition[];
    notices?: ParamNotice[];
    /** The value the session purpose gives the parameter applies until the person picks one (#292). */
    follows_purpose?: boolean;
  };
  semantic?: string;
  /** Schema: the backend always sets this parameter to its default; no one chooses it. */
  fixed?: boolean;
  adjustment_policy?: 'advised';
  adjustment_reason?: string;
}

/**
 * #752: an Offering's normalized multiview shape as /api/v1/offerings projects it. `labelled` reads the view of each
 * picture; `ordered` reads the first picture as the required view. `first_view_only` marks a declared ordered model,
 * whose other pictures go in any order; an ordered model without it is one the server read from a Catalog that
 * declares no multiview (Legacy), which takes only a contiguous prefix of `views` (#797 review). `marked` (Rodin,
 * #1392) takes the side each picture shows: a view may repeat, none is required (`required_view` is empty), and
 * `default_views` are what its pictures start with, by position.
 */
export interface OfferingMultiviewWire {
  mode: 'labelled' | 'ordered' | 'marked';
  views: { value: string; label: string }[];
  required_view: string;
  min_items: number;
  max_items: number;
  first_view_only?: boolean;
  default_views?: string[];
}

/** Whether `chosen` is a contiguous prefix of the views, in their order: what a Legacy ordered model takes (#797 review). */
export function viewPrefix(chosen: readonly string[], views: readonly { value: string }[]): boolean {
  return chosen.length > 0 && chosen.length <= views.length && chosen.every((view, index) => views[index].value === view);
}

/** Public Offering self-description (#249): the three quality statements a person reads. */
export interface OfferingKnowledgeWire {
  strengths?: string[];
  weaknesses?: string[];
  limitations?: string[];
}

export interface OfferingWire {
  id: string;
  revision: string;
  provider_id: string;
  provider_name: string;
  /** Schema `knowledge` public projection; prompt craft, reference use and sources stay private. */
  knowledge?: OfferingKnowledgeWire;
  /** The vendor's short name declared by the Product Schema (such as "GPT"), for compact controls. */
  provider_short_label?: string;
  /** Schema `provider_order`: the vendor's rank in the model tables (ascending); absent when undeclared. */
  provider_order?: number;
  model_id: string;
  model_name: string;
  capability: string;
  available: boolean;
  /** Native provider pricing is a separate contract; legacy credit fields are never used for it. */
  price_mode?: 'legacy' | 'native';
  default_native_quote?: NativeQuote;
  upper_native_quote?: NativeQuote;
  recommended?: boolean;
  /** The capability's default Offering (#810): with `recommended`, the server's `PreferredOffering` rule. */
  default?: boolean;
  priority?: number;
  estimated_credits?: number;
  /** 该 Offering 的 Provider 按积分计费（Product Schema 声明）；缺省则不向用户展示积分。 */
  credits_metered?: boolean;
  /** 按该数值参数的值乘算预计积分（如生成数量 n）；未声明则按次计价。 */
  estimated_credits_unit_parameter?: string;
  /** Empty/omitted preserves legacy selection; preserve forbids view rewriting and truncation. */
  reference_selection_policy?: 'preserve';
  /** 存在可选计费选项时服务端派生的最高估算；不含任何成本声明。 */
  maximum_estimated_credits?: number;
  /** 承载"同意额外积分消耗"的布尔参数名；只公开参数名，不公开金额。 */
  extra_credit_consent_parameter?: string;
  parameters: OfferingParameterWire[];
  /** forbidden_when (#277): the rule is broken when every condition holds; `message` is the Schema's reason. */
  input_rules?: Array<{ parameters: string[]; minimum: number; maximum: number; forbidden_when?: ParamCondition[]; message?: string }>;
  outputs?: unknown[];
  /** The most triangles this step takes from its source model (#93); the server rechecks it. */
  source_model_limit?: { max_triangles: number; count_basis: string; max_bytes?: number; quad_parameter?: string };
  /**
   * How this step's face budget turns into delivered triangles (Remesh's target and topology, #93). The factor per topology
   * may be a decimal (#304: Rodin's Quad face is 2.2 triangles); only processing steps use it in the client.
   */
  output_triangles?: { count_parameter: string; topology_parameter: string; triangles_per_face: Record<string, number> };
  /** #1107: a masked result is composed back onto its first picture, so a canvas turn with a selection keeps the canvas size. */
  mask_composite?: boolean;
  /** #1483: also for a picture over the largest output size: the answer, at the largest legal size of its shape, is enlarged onto it. */
  mask_enlarge?: boolean;
  /** #752: present only on an Offering that takes several views of one object; the one source the client reads. */
  multiview?: OfferingMultiviewWire;
}

/** Projections already warned about, so a list fetched again does not repeat the same warning (#796 review). */
const warnedMultiview = new Set<string>();

function warnMultiview(reason: string, projected: unknown): void {
  const key = `${reason} ${JSON.stringify(projected)}`;
  if (warnedMultiview.has(key)) return;
  warnedMultiview.add(key);
  console.warn(`offerings: unusable multiview projection (${reason})`, projected);
}

/**
 * The multiview shape an Offering projects, or null when it takes no several views or the projection is unusable
 * (no mode, no views, or a required view that is not among them); an unusable one is warned about once. A projection
 * without a required view reads its first view as the required one rather than losing the model (#796 review).
 */
export function offeringMultiview(offering: Pick<OfferingWire, 'multiview'>): OfferingMultiviewWire | null {
  const projected = offering.multiview;
  if (!projected) return null;
  const marked = projected.mode === 'marked';
  if (projected.mode !== 'labelled' && projected.mode !== 'ordered' && !marked) {
    warnMultiview('mode', projected);
    return null;
  }
  const views = (Array.isArray(projected.views) ? projected.views : [])
    .filter((view) => typeof view?.value === 'string' && view.value !== '')
    .map((view) => ({ value: view.value, label: view.label || view.value }));
  if (views.length === 0) {
    warnMultiview('views', projected);
    return null;
  }
  let required = projected.required_view;
  if (marked) {
    required = '';
  } else if (!required) {
    warnMultiview('required_view missing, first view used', projected);
    required = views[0].value;
  } else if (!views.some((view) => view.value === required)) {
    warnMultiview('required_view not among the views', projected);
    return null;
  }
  const minimum = Number.isInteger(projected.min_items) && projected.min_items > 0 ? projected.min_items : 1;
  const maximum = Number.isInteger(projected.max_items) && projected.max_items >= minimum ? projected.max_items : Math.max(minimum, views.length);
  return {
    mode: projected.mode, views, required_view: required, min_items: minimum, max_items: maximum,
    ...(projected.mode === 'ordered' && projected.first_view_only === true ? { first_view_only: true } : {}),
    ...(marked && Array.isArray(projected.default_views) ? { default_views: projected.default_views } : {}),
  };
}

/**
 * The multiview model used when the person picked none (or picked one that takes no several views): the first one
 * that reads view labels, else the first one. #752: the server lists Meshy 7.5 multiview (ordered) ahead of the Tripo
 * multiview models, and an ordered model ignores every label but the front, so it is not the default the card and the
 * upload panel offer; the person can still pick it. #1392: a marked model (Rodin) comes after both; the server never defaults to it.
 */
export function defaultMultiview<T>(items: readonly T[], mode: (item: T) => OfferingMultiviewWire['mode']): T | null {
  return items.find((item) => mode(item) === 'labelled') ?? items.find((item) => mode(item) !== 'marked') ?? items[0] ?? null;
}

/** What stands where credits would be for an Offering whose provider does not bill in credits. */
export const NO_CREDITS = '/';

/** The Schema marks this Offering's provider as billing in credits; without it no credits are shown. */
export function offeringShowsCredits(offering: Pick<OfferingWire, 'credits_metered'>): boolean {
  return offering.credits_metered === true;
}

export function offeringUsesNativePricing(offering: Pick<OfferingWire, 'price_mode'> | undefined): boolean {
  return offering?.price_mode === 'native';
}

const RENDERABLE_TYPES = new Set<ParamSchema['type']>([
  'select',
  'text',
  'boolean',
  'number',
  'slider',
  'asset',
  'string-array',
  'multi-select',
]);

function mapParameterType(wire: OfferingParameterWire): ParamSchema['type'] {
  if (wire.type === 'asset-array') return 'asset';
  return RENDERABLE_TYPES.has(wire.type as ParamSchema['type'])
    ? (wire.type as ParamSchema['type'])
    : 'text';
}

function buildValidation(
  wire: OfferingParameterWire,
): ParamSchema['validation'] {
  const validation: NonNullable<ParamSchema['validation']> = {
    type: wire.type,
  };
  if (wire.max_length !== undefined) validation.max_length = wire.max_length;
  if (wire.max_bytes !== undefined) validation.max_bytes = wire.max_bytes;
  if (wire.media_types !== undefined) validation.media_types = wire.media_types;
  if (wire.min_items !== undefined) validation.min_items = wire.min_items;
  if (wire.max_items !== undefined) validation.max_items = wire.max_items;
  if (wire.integer !== undefined) validation.integer = wire.integer;
  return validation;
}

/**
 * A parameter nobody chooses: only the Schema `fixed` flag decides it.
 * Returns its fixed value, or undefined when the parameter is a real choice.
 */
export function fixedParameterValue(wire: OfferingParameterWire): { value: unknown } | undefined {
  if (wire.fixed !== true || wire.default === undefined) return undefined;
  return { value: wire.default };
}

/** Values of the parameters no form shows; every request still carries them. */
export function offeringFixedValues(offering: Pick<OfferingWire, 'parameters'>): Record<string, unknown> {
  const result: Record<string, unknown> = {};
  for (const wire of offering.parameters ?? []) {
    const fixed = fixedParameterValue(wire);
    if (fixed) result[wire.name] = fixed.value;
  }
  return result;
}

/**
 * The options a person can actually pick: an option the parameter's own forced_when always replaces (when the
 * parameter equals that option) never takes effect, so it is not offered. Seedream 4.5 (removed from the Schema
 * in #933) kept its low tiers and forced each to the same ratio's highest one (#267); listing them made the
 * picker show 2048x2048 while the canvas said the model outputs 4096x4096. Seedream 5.5 declares only its
 * top-resolution sizes and no such rule, so today the filter only matters for a Schema (or external catalog)
 * that declares one. The Schema and server keep every declaration.
 */
export function selectableOptions(wire: OfferingParameterWire): NonNullable<OfferingParameterWire['options']> {
  const forcedAway = new Set((wire.forced_when ?? [])
    .filter((rule) => rule.when.parameter === wire.name && rule.when.operator === 'equals' && String(rule.when.value) !== String(rule.value))
    .map((rule) => String(rule.when.value)));
  return (wire.options ?? []).filter((option) => !forcedAway.has(String(option.value)));
}

/**
 * Offering 线参数 → 前端渲染 ParamSchema。
 * presentation.surface=hidden、task 引用参数与固定值参数（见
 * fixedParameterValue）不进入表单（由服务端 / Agent 工具裁决）。
 */
export function offeringParamSchemas(
  offering: OfferingWire,
): ParamSchema[] {
  const result: ParamSchema[] = [];
  for (const wire of offering.parameters ?? []) {
    const surface = wire.presentation?.surface ?? 'provider';
    if (surface === 'hidden' || surface === 'readonly' || wire.type === 'task' || fixedParameterValue(wire)) continue;
    const schema: ParamSchema = {
      name: wire.name,
      label: wire.label,
      type: mapParameterType(wire),
      validation: buildValidation(wire),
    };
    if (surface === 'canvas') schema.surface = 'canvas';
    if (wire.options !== undefined) schema.options = selectableOptions(wire);
    if (wire.default !== undefined) schema.default = wire.default;
    if (wire.required !== undefined) schema.required = wire.required;
    if (wire.minimum !== undefined) schema.min = wire.minimum;
    if (wire.maximum !== undefined) schema.max = wire.maximum;
    if (wire.presentation?.step !== undefined) {
      schema.step = wire.presentation.step;
    }
    if (wire.description !== undefined) schema.description = wire.description;
    if (wire.presentation?.disabled_when !== undefined) {
      schema.disabled_when = wire.presentation.disabled_when;
    }
    if (wire.presentation?.visible_when !== undefined) {
      schema.visible_when = wire.presentation.visible_when;
    }
    if (wire.presentation?.notices !== undefined) {
      schema.notices = wire.presentation.notices;
    }
    if (wire.presentation?.follows_purpose === true) schema.follows_purpose = true;
    if (wire.forced_when !== undefined) schema.forced_when = wire.forced_when;
    result.push(schema);
  }
  return result;
}

/** 默认选中，与服务端 chat.PreferredOffering 同一规则（#810）：默认的可用 Offering，其次推荐的，再其次第一个。 */
export function pickDefaultOffering(
  offerings: OfferingWire[],
): OfferingWire | null {
  const available = offerings.filter((item) => item.available);
  if (available.length === 0) return null;
  return available.find((item) => item.default) ?? available.find((item) => item.recommended) ?? available[0];
}

export async function fetchCapabilityOfferings(
  schema: ProductSchema,
  capability: string,
  fetcher: typeof fetch = fetch,
  signal?: AbortSignal,
): Promise<OfferingWire[]> {
  const route = schema.runtime.http.routes.offerings;
  const url = `${route}?capability=${encodeURIComponent(capability)}`;
  const response = await fetcher(url, { signal });
  if (!response.ok) {
    throw new Error(`offerings ${response.status}`);
  }
  const payload: unknown = await response.json();
  const offerings =
    payload !== null && typeof payload === 'object' && !Array.isArray(payload)
      ? (payload as Record<string, unknown>).offerings
      : undefined;
  return Array.isArray(offerings) ? (offerings as OfferingWire[]) : [];
}
