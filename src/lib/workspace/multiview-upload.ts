import { defaultMultiview, offeringMultiview, viewPrefix, type OfferingMultiviewWire, type OfferingWire } from '@/lib/agent-offerings';
import type { MultiviewTurnRequest } from '@/lib/chat/browser-client';
import { formatSchemaText, schemaText, type ProductSchema } from '@/lib/product-schema';
import type { ParamOption } from '@/lib/providers/types';

/**
 * #721/#752: the 用作多视角 entry shows from two attached pictures, whatever the target's own lower bound: an ordered
 * model takes one picture (Meshy 7.1 multiview), but one attached picture is sent as it is, never asked about.
 */
const ENTRY_MIN_PICTURES = 2;

export interface MultiviewOffering {
  offering: OfferingWire;
  /** `labelled` reads each picture's view; `ordered` reads the first one as the required view (#752); `marked` takes any side of each picture, repeats included (#1392). */
  mode: OfferingMultiviewWire['mode'];
  /** The views the Offering accepts, in its order (the public multiview projection). */
  views: ParamOption[];
  /** The views the pictures start with, by position: `views`, or a marked model's own list (#1392). */
  defaultViews: string[];
  /** The view every set must include (the front); empty for a marked model, which needs none. */
  requiredView: string;
  /** A declared ordered model; an ordered one without it (Legacy) takes only a contiguous prefix of the views (#797 review). */
  firstViewOnly: boolean;
  minPictures: number;
  maxPictures: number;
}

function describe(offering: OfferingWire): MultiviewOffering | null {
  const multiview = offeringMultiview(offering);
  if (!multiview) return null;
  return {
    offering, mode: multiview.mode, views: multiview.views, requiredView: multiview.required_view,
    defaultViews: multiview.default_views ?? multiview.views.map((view) => view.value),
    firstViewOnly: multiview.first_view_only === true,
    minPictures: multiview.min_items, maxPictures: multiview.max_items,
  };
}

/** Every available Offering that takes several views of one object, in the server's order (#1392). */
export function multiviewOfferings(offerings: readonly OfferingWire[]): MultiviewOffering[] {
  return offerings.filter((offering) => offering.available).flatMap((offering) => describe(offering) ?? []);
}

/**
 * The available Offering that takes several views of one object, found only by its public `multiview` projection
 * (#752). The one the person picked wins when it qualifies; otherwise the default (`defaultMultiview`).
 */
export function multiviewOffering(offerings: readonly OfferingWire[], preferredModelId?: string): MultiviewOffering | null {
  const found = multiviewOfferings(offerings);
  return found.find((item) => preferredModelId && item.offering.model_id === preferredModelId)
    ?? defaultMultiview(found, (item) => item.mode);
}

/**
 * #721: whether the composer shows its 用作多视角 entry beside the attachments: from two attached pictures up to the
 * most any multiview model takes (#1392: the panel lets the person change the model), and no sent message being
 * edited. The entry asks nothing and changes nothing until pressed.
 */
export function multiviewEntryOffered(targets: readonly MultiviewOffering[], pictures: number, editing: boolean): boolean {
  return pictures >= ENTRY_MIN_PICTURES && pictures <= Math.max(0, ...targets.map((target) => target.maxPictures)) && !editing;
}

/** The two models a panel names when it makes a model other than the one picked for 3D (#373). */
export interface MultiviewLockNote {
  /** The 3D model the person picked: one that cannot make a model from several views now, or not the one chosen on the panel (#1392). */
  locked: string;
  /** The multiview model this panel makes the model with. */
  model: string;
}

/**
 * The note for a target that is not the 3D model the person picked: the request carries the target and the
 * server runs it for this turn without touching the session's pick. Null when nothing is picked or the pick
 * is the target. A pick no service carries (a retired model) is named by its id.
 */
export function multiviewLockNote(offerings: readonly OfferingWire[], target: MultiviewOffering, pickedModelId?: string | null): MultiviewLockNote | null {
  if (!pickedModelId || pickedModelId === target.offering.model_id) return null;
  const picked = offerings.find((offering) => offering.model_id === pickedModelId);
  return { locked: picked?.model_name || pickedModelId, model: target.offering.model_name };
}

/** The other models that take views the target has not, each with those views' labels (#1392): what the panel offers to switch to. */
export function modelsWithMoreViews(targets: readonly MultiviewOffering[], target: MultiviewOffering): { modelId: string; model: string; views: string[] }[] {
  const has = new Set(target.views.map((view) => view.value));
  return targets.flatMap(({ offering, views }) => {
    const more = views.filter((view) => !has.has(view.value)).map((view) => view.label);
    return more.length ? [{ modelId: offering.model_id, model: offering.model_name, views: more }] : [];
  });
}

/** Image i gets the target's i-th default view; pictures beyond them, or beyond the most it takes, get none. */
export function defaultViewChoices(count: number, target: Pick<MultiviewOffering, 'defaultViews' | 'maxPictures'>): string[] {
  return Array.from({ length: count }, (_, index) => (index < target.maxPictures ? target.defaultViews[index] ?? '' : ''));
}

/**
 * #1392: the choices when another model is chosen. A picture the person marked (`touched`) keeps its view while the
 * new model takes it; the others start with that model's defaults. What the model cannot take, a view it has not, one
 * it takes once and another picture has, or a picture over its limit, becomes "not used"; the person's own marks go first.
 */
export function viewChoicesFor(current: readonly string[], touched: ReadonlySet<number>, target: MultiviewOffering): string[] {
  const defaults = defaultViewChoices(current.length, target);
  const wanted = current.map((view, index) => (touched.has(index) ? view : defaults[index]));
  const order = [...wanted.keys()].sort((a, b) => Number(touched.has(b)) - Number(touched.has(a)));
  const next = wanted.map(() => '');
  const used = new Set<string>();
  for (const index of order) {
    const view = wanted[index];
    if (view === '' || !target.views.some((item) => item.value === view)) continue;
    if ((target.mode !== 'marked' && used.has(view)) || next.filter(Boolean).length >= target.maxPictures) continue;
    next[index] = view;
    used.add(view);
  }
  return next;
}

/**
 * Chosen views are unique, include the required view, and their count is within the Offering's picture limits. A
 * Legacy ordered model (ordered, not first_view_only) also takes them only as a contiguous prefix of its views in
 * picture order, as the server does (#797 review). A marked model only has its picture limits (#1392).
 */
export function validViewChoices(
  choices: readonly string[],
  target: Pick<MultiviewOffering, 'mode' | 'views' | 'firstViewOnly' | 'requiredView' | 'minPictures' | 'maxPictures'>,
): boolean {
  const chosen = choices.filter((view) => view !== '');
  if (target.mode === 'marked') return chosen.length >= target.minPictures && chosen.length <= target.maxPictures;
  return new Set(chosen).size === chosen.length
    && chosen.includes(target.requiredView)
    && chosen.length >= target.minPictures
    && chosen.length <= target.maxPictures
    && (target.mode !== 'ordered' || target.firstViewOnly || viewPrefix(chosen, target.views));
}

/** Why the choices cannot be sent, by the target's own rules (#1392). */
export function multiviewInvalidText(schema: ProductSchema, target: MultiviewOffering): string {
  return formatSchemaText(schemaText(schema, `ui.studio.multiview_upload.${target.mode === 'marked' ? 'invalid_marked' : 'invalid'}`),
    { model: target.offering.model_name, minimum: target.minPictures, maximum: target.maxPictures });
}

/** The chosen labels in picture order, for the turn's words. */
export function chosenViewLabels(choices: readonly string[], views: readonly ParamOption[]): string[] {
  return choices.flatMap((choice) => views.find((view) => view.value === choice)?.label ?? []);
}

export interface AssetRoutes {
  asset_item: string;
  task_asset: string;
}

/** Matches an address against a route template such as `/api/v1/tasks/{taskID}/assets/{assetID}`; returns its placeholders. */
function matchRoute(template: string, url: string): Record<string, string> | null {
  const names: string[] = [];
  const pattern = template.split(/\{(\w+)\}/).map((part, index) => {
    if (index % 2 === 1) { names.push(part); return '([^/?#]+)'; }
    return part.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  }).join('');
  const match = new RegExp(`${pattern}(?:[?#].*)?$`).exec(url);
  if (!match) return null;
  return Object.fromEntries(names.map((name, index) => {
    try { return [name, decodeURIComponent(match[index + 1])]; } catch { return [name, match[index + 1]]; }
  }));
}

/** The asset an uploaded-input or generated-picture address names; null for anything else. */
export function assetFromURL(routes: AssetRoutes, url: string): { assetId: string; taskId?: string } | null {
  const task = matchRoute(routes.task_asset, url);
  if (task?.assetID) return { assetId: task.assetID, ...(task.taskID ? { taskId: task.taskID } : {}) };
  const asset = matchRoute(routes.asset_item, url);
  return asset?.assetID ? { assetId: asset.assetID } : null;
}

/**
 * The turn's multiview request from the pictures' addresses (already uploaded) and each one's view;
 * pictures with an empty view are left out. Null when a chosen picture names no asset.
 */
export function buildMultiviewRequest(routes: AssetRoutes, model: string, urls: readonly string[], views: readonly string[]): MultiviewTurnRequest | null {
  const entries: MultiviewTurnRequest['views'] = [];
  for (const [index, url] of urls.entries()) {
    const view = views[index] ?? '';
    if (view === '') continue;
    const asset = assetFromURL(routes, url);
    if (!asset) return null;
    entries.push({ view, ...(asset.taskId ? { taskId: asset.taskId } : {}), assetId: asset.assetId });
  }
  return entries.length > 0 ? { model, views: entries } : null;
}
