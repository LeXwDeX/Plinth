import { defaultMultiview, offeringMultiview, viewPrefix, type OfferingMultiviewWire, type OfferingWire } from '@/lib/agent-offerings';
import type { MultiviewTurnRequest } from '@/lib/chat/browser-client';
import type { ParamOption } from '@/lib/providers/types';

/**
 * #721/#752: the 用作多视角 entry shows from two attached pictures, whatever the target's own lower bound: an ordered
 * model takes one picture (Meshy 7.1 multiview), but one attached picture is sent as it is, never asked about.
 */
const ENTRY_MIN_PICTURES = 2;

export interface MultiviewOffering {
  offering: OfferingWire;
  /** `labelled` reads each picture's view; `ordered` reads the first one as the required view (#752). */
  mode: OfferingMultiviewWire['mode'];
  /** The views the Offering accepts, in its order (the public multiview projection). */
  views: ParamOption[];
  /** The view every set must include (the front). */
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
    firstViewOnly: multiview.first_view_only === true,
    minPictures: multiview.min_items, maxPictures: multiview.max_items,
  };
}

/**
 * The available Offering that takes several views of one object, found only by its public `multiview` projection
 * (#752). The one the person picked wins when it qualifies; otherwise the default (`defaultMultiview`).
 */
export function multiviewOffering(offerings: readonly OfferingWire[], preferredModelId?: string): MultiviewOffering | null {
  const found = offerings.filter((offering) => offering.available).flatMap((offering) => describe(offering) ?? []);
  return found.find((item) => preferredModelId && item.offering.model_id === preferredModelId)
    ?? defaultMultiview(found, (item) => item.mode);
}

/**
 * #721: whether the composer shows its 用作多视角 entry beside the attachments: from two attached pictures up to the
 * target's maximum, a multiview model to make them with, and no sent message being edited. The entry asks nothing and
 * changes nothing until pressed.
 */
export function multiviewEntryOffered(target: MultiviewOffering | null, pictures: number, editing: boolean): boolean {
  return Boolean(target) && pictures >= ENTRY_MIN_PICTURES && pictures <= (target?.maxPictures ?? 0) && !editing;
}

/** The two models a panel names when it makes a model other than the one picked for 3D (#373). */
export interface MultiviewLockNote {
  /** The 3D model the person picked, which cannot make a model from several views right now. */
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

/** Image i gets the i-th view in the Offering's order; pictures beyond the views get none. */
export function defaultViewChoices(count: number, views: readonly ParamOption[]): string[] {
  return Array.from({ length: count }, (_, index) => views[index]?.value ?? '');
}

/**
 * Chosen views are unique, include the required view, and their count is within the Offering's picture limits. A
 * Legacy ordered model (ordered, not first_view_only) also takes them only as a contiguous prefix of its views in
 * picture order, as the server does (#797 review).
 */
export function validViewChoices(
  choices: readonly string[],
  target: Pick<MultiviewOffering, 'mode' | 'views' | 'firstViewOnly' | 'requiredView' | 'minPictures' | 'maxPictures'>,
): boolean {
  const chosen = choices.filter((view) => view !== '');
  return new Set(chosen).size === chosen.length
    && chosen.includes(target.requiredView)
    && chosen.length >= target.minPictures
    && chosen.length <= target.maxPictures
    && (target.mode !== 'ordered' || target.firstViewOnly || viewPrefix(chosen, target.views));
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
