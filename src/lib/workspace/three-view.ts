import { defaultMultiview, offeringMultiview, type OfferingMultiviewWire, type OfferingWire } from '@/lib/agent-offerings';
import type { MultiviewTurnRequest } from '@/lib/chat/browser-client';
import { parseNativeQuote, type NativeQuote } from '@/lib/pricing';

/**
 * Three-view groups as the server projects them (GET .../three-views): one run
 * of the three-view recipe, three slots (the views), each with its own status.
 * Nothing here decides whether a view may start or retry: the projection says so
 * (`startable`, `retryable`) and the card only follows it.
 */

export type ThreeViewStatus =
  | 'not_started' | 'awaiting_approval' | 'denied' | 'starting' | 'running' | 'succeeded' | 'failed' | 'canceled'
  /** A finished picture the automatic consistency check refused (#243); retryable alone. */
  | 'rejected' | 'unknown';

const STATUSES: readonly ThreeViewStatus[] = [
  'not_started', 'awaiting_approval', 'denied', 'starting', 'running', 'succeeded', 'failed', 'canceled', 'rejected',
];

export interface ThreeViewSlot {
  /** The view key the multiview Offering speaks (front, left, back, right; #65). */
  key: string;
  label: string;
  /** The group is complete without this view (the right and the perspective view). */
  optional: boolean;
  /**
   * #808: the server says whether the group is asked for this view: every required view, and the optional right view
   * once a four-view request started it. The card and the version strip only follow it.
   */
  requested: boolean;
  /** The views this one is drawn from, in order; empty for the first view and from a server that does not say (#1429). */
  sources?: readonly string[];
  /** #1429: a view that is only shown (the perspective view): it never goes to 3D and does not make a four-view. */
  displayOnly?: boolean;
  /** The person put an uploaded picture in place of this view: `outputAssetId` is an input asset. */
  replaced: boolean;
  status: ThreeViewStatus;
  attempt: number;
  taskId: string;
  outputAssetId: string;
  requestId: string;
  startable: boolean;
  retryable: boolean;
  /** #1212: the failed attempt may have been charged, so the card says that a retry may charge again. */
  retryMayChargeAgain: boolean;
  /**
   * #1421: a free refetch of a failed attempt holds the paid retry: it runs, or it delivered and `refetchTaskId` /
   * `refetchedAssetId` name the picture the person can put in place of the view.
   */
  refetch?: 'running' | 'delivered';
  refetchTaskId?: string;
  refetchedAssetId?: string;
  /** What starting or retrying this view costs; 0 when the server does not know yet. */
  estimatedCredits: number;
  nativeQuote?: NativeQuote | null;
  priceSource?: 'default' | 'frozen';
  /** The Offering's own credits_metered declaration; no cost is shown unless it is true. */
  creditsMetered: boolean;
  /**
   * #691: why the automatic check refused a rejected view, worded by the server with the Schema's reasons from the
   * findings stored with the rejection. Empty for every other status and for a rejection stored without findings.
   */
  reviewReasons: string;
}

export interface ThreeViewModelSource {
  slot: string;
  available: boolean;
  /** Empty when the person replaced the view with an upload; `assetId` is then an input asset. */
  taskId: string;
  assetId: string;
  /** The Schema's statement that only this view is used for 3D. */
  note: string;
}

export interface ThreeViewGroup {
  runId: string;
  label: string;
  sourceAssetId: string;
  createdAt: string;
  complete: boolean;
  slots: ThreeViewSlot[];
  modelSource: ThreeViewModelSource;
  /** #808: how many views the group is asked for (3, or 4 for a four-view request), as the server counts them. */
  requestedViews: number;
  /** #808: the server is carrying the group on by itself (the approval mode lets the later views go on and the turn that started them runs). */
  continuing: boolean;
  /**
   * #905: a view not started yet would repeat a Task of the session that failed after the upstream charged for it
   * (#294). The person's own 「继续生成」 is not stopped by that guard, so the card says it in one Schema line.
   */
  rechargeHint: boolean;
  /** #1321: that Task only may have been charged, so the line says it is not confirmed. */
  rechargeUnconfirmed?: boolean;
}

export type ThreeViewAction = 'start' | 'retry' | 'replace';

const text = (value: unknown): string => (typeof value === 'string' ? value : '');
const flag = (value: unknown): boolean => value === true;
const isRecord = (value: unknown): value is Record<string, unknown> =>
  value !== null && typeof value === 'object' && !Array.isArray(value);

function parseSlot(value: unknown): ThreeViewSlot | null {
  if (!isRecord(value)) return null;
  const key = text(value.key);
  if (key === '') return null;
  const status = STATUSES.find((item) => item === value.status) ?? 'unknown';
  const native = Object.hasOwn(value, 'native_quote') || value.price_mode === 'native';
  return {
    key,
    label: text(value.label) || key,
    optional: flag(value.optional),
    requested: flag(value.requested),
    sources: Array.isArray(value.sources) ? value.sources.map(text).filter((source) => source !== '') : [],
    displayOnly: flag(value.display_only),
    replaced: flag(value.replaced),
    status,
    attempt: typeof value.attempt === 'number' && Number.isFinite(value.attempt) ? Math.max(0, Math.floor(value.attempt)) : 0,
    taskId: text(value.task_id),
    outputAssetId: text(value.output_asset_id),
    requestId: text(value.request_id),
    startable: flag(value.startable),
    retryable: flag(value.retryable),
    retryMayChargeAgain: flag(value.retry_may_charge_again),
    ...(value.refetch === 'running' || value.refetch === 'delivered'
      ? { refetch: value.refetch, refetchTaskId: text(value.refetch_task_id), refetchedAssetId: text(value.refetched_asset_id) } : {}),
    creditsMetered: flag(value.credits_metered),
    reviewReasons: status === 'rejected' ? text(value.review_reasons) : '',
    ...(native ? { nativeQuote: parseNativeQuote(value.native_quote), priceSource: value.price_source === 'default' ? 'default' as const : value.price_source === 'frozen' || text(value.task_id) !== '' ? 'frozen' as const : 'default' as const } : {}),
    estimatedCredits: !native && typeof value.estimated_credits === 'number' && Number.isFinite(value.estimated_credits) ? Math.max(0, value.estimated_credits) : 0,
  };
}

export function parseThreeViewGroup(value: unknown): ThreeViewGroup | null {
  if (!isRecord(value)) return null;
  const runId = text(value.run_id);
  if (runId === '' || !Array.isArray(value.slots)) return null;
  const slots = value.slots.map(parseSlot).filter((slot): slot is ThreeViewSlot => slot !== null);
  const source = isRecord(value.model_source) ? value.model_source : {};
  return {
    runId,
    label: text(value.label),
    sourceAssetId: text(value.source_asset_id),
    createdAt: text(value.created_at),
    complete: flag(value.complete),
    slots,
    requestedViews: typeof value.requested_views === 'number' && Number.isFinite(value.requested_views) ? Math.max(0, Math.floor(value.requested_views)) : 0,
    continuing: flag(value.continuing),
    rechargeHint: flag(value.recharge_hint),
    ...(flag(value.recharge_unconfirmed) ? { rechargeUnconfirmed: true } : {}),
    modelSource: {
      slot: text(source.slot),
      available: flag(source.available),
      taskId: text(source.task_id),
      assetId: text(source.asset_id),
      note: text(source.note),
    },
  };
}

export function parseThreeViews(payload: unknown): ThreeViewGroup[] {
  const items = isRecord(payload) && Array.isArray(payload.items) ? payload.items : [];
  return items.map(parseThreeViewGroup).filter((group): group is ThreeViewGroup => group !== null);
}

/** What the person may ask of a view right now; null when nothing (running, done, or not retryable). */
export function slotAction(slot: ThreeViewSlot): 'start' | 'retry' | null {
  if (slot.startable) return 'start';
  if (slot.retryable) return 'retry';
  return null;
}

/** A group with work in flight keeps being read until it settles. */
export function groupIsActive(group: ThreeViewGroup): boolean {
  return group.slots.some((slot) => slot.status === 'starting' || slot.status === 'running' || slot.status === 'awaiting_approval'
    || slot.refetch === 'running');
}

export function groupsAreActive(groups: readonly ThreeViewGroup[] | undefined): boolean {
  return (groups ?? []).some(groupIsActive);
}

export type ThreeViewTileStatus = 'ready' | 'pending' | 'running' | 'failed';

/** How a group's strip tile reads when none of its views has a picture yet. */
export function groupTileStatus(group: ThreeViewGroup): ThreeViewTileStatus {
  if (group.slots.some((slot) => slot.status === 'succeeded')) return 'ready';
  if (group.slots.some((slot) => slot.status === 'starting' || slot.status === 'running')) return 'running';
  if (group.slots.some((slot) => slot.status === 'awaiting_approval')) return 'pending';
  return 'failed';
}

/** Finished required views: the optional view (the right one) is not a required place it could fill (#618). */
export function succeededCount(group: ThreeViewGroup): number {
  return group.slots.filter((slot) => !slot.optional && slot.status === 'succeeded').length;
}

/**
 * Whether the group was asked for the right view too (a four-view request starts it, #633): the card says so in its
 * title instead of "三视图". #808: the server says which views are asked for (`requested`); the group's own label is the
 * Schema's one fixed three-view name. A view that is only shown (the perspective view, #1429) adds no fourth side.
 */
export function fourViewRequested(slots: readonly Pick<ThreeViewSlot, 'optional' | 'requested' | 'displayOnly'>[]): boolean {
  return slots.some((slot) => slot.optional && slot.requested && !slot.displayOnly);
}

/** #1429: the views a view is drawn from that have no usable picture yet; the server holds its start until they do. */
export function pendingSources(group: Pick<ThreeViewGroup, 'slots'>, slot: ThreeViewSlot): ThreeViewSlot[] {
  return group.slots.filter((source) => slot.sources?.includes(source.key) && source.status !== 'succeeded');
}

/** #1429: the finished views drawn from this one: replacing it leaves them as they are. */
export function finishedDependents(group: Pick<ThreeViewGroup, 'slots'>, slot: ThreeViewSlot): ThreeViewSlot[] {
  return group.slots.filter((view) => view.sources?.includes(slot.key) && view.status === 'succeeded' && !view.replaced);
}

/**
 * Finished and asked-for views of a group, the one count the card and the version strip both show (#633). #808: the
 * total is the server's `requestedViews`, so a three-view group reads 3 / 3 and a four-view group 3 / 4.
 */
export function groupProgress(group: { slots: readonly Pick<ThreeViewSlot, 'requested' | 'status'>[]; requestedViews: number }): { done: number; total: number } {
  return { done: group.slots.filter((slot) => slot.requested && slot.status === 'succeeded').length, total: group.requestedViews };
}

/** The view ("正面") a Task made in one of the session's three-view groups; empty for any other Task (#618). */
export function viewLabelOfTask(groups: readonly ThreeViewGroup[], taskId: string): string {
  if (!taskId) return '';
  for (const group of groups) {
    const slot = group.slots.find((entry) => entry.taskId === taskId);
    if (slot) return slot.label;
  }
  return '';
}

/** A view whose approval or Task is in flight cannot be replaced; any other view can (#65). */
export function slotReplaceable(slot: ThreeViewSlot): boolean {
  return slot.status !== 'awaiting_approval' && slot.status !== 'starting' && slot.status !== 'running';
}

/** The required views the person has not started yet: what "generate remaining views" starts, one approval each. */
export function remainingSlots(group: ThreeViewGroup): ThreeViewSlot[] {
  return group.slots.filter((slot) => !slot.optional && slot.startable && slot.status === 'not_started');
}

/** The estimate of starting the remaining views, or 0 when no metered estimate is known for every one of them. */
export function remainingCredits(slots: readonly ThreeViewSlot[]): number {
  if (slots.length === 0 || slots.some((slot) => slot.nativeQuote !== undefined || !slot.creditsMetered || slot.estimatedCredits <= 0)) return 0;
  return slots.reduce((sum, slot) => sum + slot.estimatedCredits, 0);
}

/** A model that takes several views of one object, read from its Offering's public multiview projection (#65, #752). */
export interface MultiviewModel {
  modelId: string;
  modelName: string;
  /** `labelled` reads each picture's view; `ordered` reads the first picture as the required view (#752); `marked` takes each one's side (#1392). */
  mode: OfferingMultiviewWire['mode'];
  /** The view every set must include (the front). */
  requiredView: string;
  /** A declared ordered model; an ordered one without it (Legacy) takes only a contiguous prefix of the views (#797 review). */
  firstViewOnly: boolean;
  /** The view keys and labels, in the Offering's order. */
  views: { value: string; label: string }[];
  /** The Offering's own lower bound: 2 for a labelled model, its min_items (Meshy: 1) for an ordered one, at least 2 for a marked one. */
  minimumViews: number;
  /** The picture types the Offering takes (empty when it does not say). */
  mediaTypes: string[];
}

/** The multiview model an Offering projects, or null: only the public `multiview` projection makes one (#752). */
export function multiviewModelOf(offering: OfferingWire): MultiviewModel | null {
  const multiview = offeringMultiview(offering);
  if (!multiview) return null;
  const pictures = offering.parameters.find((parameter) => parameter.semantic === 'reference-image');
  return {
    modelId: offering.model_id,
    modelName: offering.model_name || offering.model_id,
    mode: multiview.mode,
    // #1392: a marked model (Rodin) needs no front and takes one picture, but a group is worth a multiview step only
    // from its front and another view on; its front alone is converted as one picture.
    requiredView: multiview.required_view || (multiview.default_views?.[0] ?? multiview.views[0].value),
    firstViewOnly: multiview.first_view_only === true,
    views: multiview.views,
    minimumViews: multiview.mode === 'marked' ? Math.max(multiview.min_items, 2) : multiview.min_items,
    mediaTypes: pictures?.media_types ?? [],
  };
}

/**
 * The multiview model to use: the person's 3D pick when it is one, else the default (`defaultMultiview`: the first
 * labelled one, #752). #691: the card only
 * offers it; what a press does without a pick, or with a pick that takes one picture, is `multiviewPickState`.
 */
export function pickMultiviewModel(
  offeringsByCapability: Record<string, OfferingWire[]> | undefined,
  picked: string | undefined,
): MultiviewModel | null {
  const models = Object.values(offeringsByCapability ?? {}).flat()
    .filter((offering) => offering.available)
    .map(multiviewModelOf)
    .filter((model): model is MultiviewModel => model !== null);
  return models.find((model) => model.modelId === picked) ?? defaultMultiview(models, (model) => model.mode);
}

/**
 * #691: whether 用三视图生成 3D may run with the 3D model the person picked: `picked` when it is the multiview model
 * shown, `none` when no 3D model is picked (the press asks first, never falls back silently), `single` when the pick
 * takes one picture (the button is off and says why).
 */
export function multiviewPickState(model: MultiviewModel | null, picked: string | null | undefined): 'picked' | 'none' | 'single' {
  if (!picked) return 'none';
  return model && model.modelId === picked ? 'picked' : 'single';
}

/**
 * #693, #808: whether the server carries a three-view group on by itself, so its required views not started yet say they
 * come later instead of offering a manual start. The server decides (`continuing`: the approval mode lets the later
 * views go on, a view of the group is in flight and the turn that started it still runs); the card only follows it.
 */
export function threeViewAutoContinuing(group: Pick<ThreeViewGroup, 'continuing'>): boolean {
  return group.continuing;
}

/**
 * The finished views of a group the model takes, in the group's order; the request the button sends. Ready once the
 * required view (the front) is done and the model's own lower bound is met: for an ordered model (Meshy 7.5
 * multiview, min 1) the front alone, while the other views may still run; only the finished ones are sent (#752).
 */
export function groupMultiview(group: ThreeViewGroup, model: MultiviewModel): {
  slots: ThreeViewSlot[];
  ready: boolean;
  request: MultiviewTurnRequest;
} {
  const keys = new Set(model.views.map((view) => view.value));
  let slots = group.slots.filter((slot) => slot.status === 'succeeded' && slot.outputAssetId !== '' && keys.has(slot.key));
  if (model.mode === 'ordered' && !model.firstViewOnly) {
    // #797 review: a Legacy ordered model takes only a contiguous prefix of its views, so only the finished views
    // before the first gap are used, in the model's order; a front and back without the left waits.
    const prefix: ThreeViewSlot[] = [];
    for (const view of model.views) {
      const slot = slots.find((candidate) => candidate.key === view.value);
      if (!slot) break;
      prefix.push(slot);
    }
    slots = prefix;
  }
  const ready = slots.some((slot) => slot.key === model.requiredView) && slots.length >= model.minimumViews;
  return {
    slots,
    ready,
    request: {
      group: group.runId,
      model: model.modelId,
      views: slots.map((slot) => ({ view: slot.key, assetId: slot.outputAssetId, ...(slot.replaced || !slot.taskId ? {} : { taskId: slot.taskId }) })),
    },
  };
}

/**
 * #752: the Schema key (under ui.studio.three_view and ui.unavailable.reason.three_view) of the line that says why
 * 用三视图生成 3D waits, by the real reason (#796 review): a declared ordered model (first_view_only) whose required view (the front) is not among
 * the finished views says only the front is missing (multiview_wait_ordered); a model that waits for more finished
 * views, and every labelled model, uses the general multiview_wait. `declared` says whether the Schema has a key; a
 * Schema without the ordered line falls back to the general one.
 */
export function multiviewWaitKey(
  model: Pick<MultiviewModel, 'mode' | 'firstViewOnly' | 'requiredView'>,
  finished: readonly Pick<ThreeViewSlot, 'key'>[],
  declared: (key: string) => boolean = () => true,
): 'multiview_wait' | 'multiview_wait_ordered' {
  const frontMissing = !finished.some((slot) => slot.key === model.requiredView);
  return model.mode === 'ordered' && model.firstViewOnly && frontMissing && declared('multiview_wait_ordered') ? 'multiview_wait_ordered' : 'multiview_wait';
}

export type TimelineItem<T> = { kind: 'message'; message: T } | { kind: 'group'; group: ThreeViewGroup };

/**
 * A group's card sits in the conversation where it was made: before the first
 * message that is newer than the group, so the Agent's reply about it follows
 * the card. Groups newer than every message close the list.
 */
export function interleaveGroups<T extends { createdAt: number }>(messages: readonly T[], groups: readonly ThreeViewGroup[]): TimelineItem<T>[] {
  const parsed = groups.map((group) => ({ group, time: Date.parse(group.createdAt) }));
  // A group whose time cannot be read goes last rather than blocking the others.
  const dated = [
    ...parsed.filter((entry) => Number.isFinite(entry.time)).sort((left, right) => left.time - right.time),
    ...parsed.filter((entry) => !Number.isFinite(entry.time)),
  ];
  const items: TimelineItem<T>[] = [];
  let next = 0;
  for (const message of messages) {
    while (next < dated.length && Number.isFinite(dated[next].time) && dated[next].time < message.createdAt) {
      items.push({ kind: 'group', group: dated[next].group });
      next += 1;
    }
    items.push({ kind: 'message', message });
  }
  for (; next < dated.length; next += 1) items.push({ kind: 'group', group: dated[next].group });
  return items;
}
