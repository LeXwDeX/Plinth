'use client';

import { useRef, useState, type DragEvent } from 'react';
import { Box, Check, Image as ImageIcon, Layers, RotateCcw, TriangleAlert, Upload } from 'lucide-react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { Action } from '@/components/ui/button';
import { TaskStepInputs } from '@/components/studio/step-inputs';
import { HintTooltip } from '@/components/ui/hint-tooltip';
import { UnavailableNotice } from '@/components/ui/unavailable-notice';
import { useAssetURLRewriter } from '@/hooks/use-asset-url-rewriter';
import { useObjectActions } from '@/hooks/use-object-actions';
import { useThreeViews } from '@/hooks/use-three-views';
import { safeAssetURL } from '@/lib/core/tasks/asset-url-rewriter';
import { formatSchemaText, schemaCountMessage, schemaText, type ProductSchema } from '@/lib/product-schema';
import { unavailableLabel } from '@/lib/unavailable';
import { taskAssetRoute } from '@/lib/workspace/model-formats';
import { dropIntent, isOutsideFileDrag, routeDroppedFiles, unsupportedDropText } from '@/lib/workspace/window-drop';
import {
  finishedDependents, fourViewRequested, groupMultiview, groupProgress, multiviewPickState, multiviewWaitKey, pendingSources, pickMultiviewModel, remainingCredits, remainingSlots, slotAction, slotReplaceable, threeViewAutoContinuing,
  type MultiviewModel, type ThreeViewGroup, type ThreeViewSlot,
} from '@/lib/workspace/three-view';
import { cn } from '@/lib/utils';
import { formatNativePrice } from '@/lib/pricing';
import { useChatStore } from '@/store/chat-store';
import { stageTurnPending, useStudioStore } from '@/store/studio-store';
import { useWorkspaceOfferings } from '@/hooks/use-workspace-offerings';
import { useWorkspaceStore } from '@/store/workspace-store';
import type { CurrentObject } from '@/store/workspace-store';

const text = (schema: ProductSchema, key: string) => schemaText(schema, `ui.studio.three_view.${key}`);

/**
 * #618: a view's buttons fill their own column and wrap their words there. Buttons keep to one line by default, so
 * a long 「继续生成（约 9 积分）」 in a narrow column ran over the next view's 「查看」.
 */
const SLOT_BUTTON = 'h-auto min-h-6 w-full min-w-0 whitespace-normal py-0.5 text-center leading-4';

function SlotThumb({ src, status, label, onDropFiles }: {
  src: string;
  status: ThreeViewSlot['status'];
  label: string;
  /**
   * Set while the view may be replaced: files dropped on the thumbnail replace it (#65). It gets everything the drop
   * carried (#996), so nothing is dropped unseen; the card splits it the way the whole window does (#954).
   */
  onDropFiles?: (files: File[]) => void;
}) {
  const [failed, setFailed] = useState(false);
  const [over, setOver] = useState(false);
  const working = status === 'starting' || status === 'running';
  // #1012: only a file dragged in from outside is answered (an in-app card or text drag is neither highlighted nor
  // taken), and the window-wide layer is told what releasing here does (`dropIntent`) so its hint matches the result.
  const drop = onDropFiles ? {
    ...dropIntent('ui.studio.three_view.drop_replace_intent'),
    onDragOver: (event: DragEvent) => {
      if (!isOutsideFileDrag(event.dataTransfer?.types)) return;
      event.preventDefault();
      setOver(true);
    },
    onDragLeave: () => setOver(false),
    onDrop: (event: DragEvent) => {
      setOver(false);
      if (!isOutsideFileDrag(event.dataTransfer?.types)) return;
      event.preventDefault();
      // The drop is taken here (preventDefault), so the window-wide layer leaves it alone: everything it carried is answered below.
      const files = Array.from(event.dataTransfer.files ?? []);
      if (files.length > 0) onDropFiles(files);
    },
  } : {};
  return (
    <span
      className={cn('relative flex aspect-square w-full items-center justify-center overflow-hidden rounded-md bg-muted', over && 'ring-2 ring-primary')}
      data-testid="three-view-thumb"
      data-state={src && !failed ? 'image' : 'placeholder'}
      {...drop}
    >
      {src && !failed
        ? <img src={src} alt={label} onError={() => setFailed(true)} className="size-full object-contain" />
        : <ImageIcon aria-hidden className="size-5 text-muted-foreground" />}
      {working ? <span className="absolute inset-0 animate-pulse bg-primary/10" aria-hidden /> : null}
      {status === 'failed' || status === 'denied' || status === 'rejected' ? (
        <span className="absolute inset-0 flex items-center justify-center bg-destructive/15"><TriangleAlert aria-hidden className="size-4 text-destructive" /></span>
      ) : null}
    </span>
  );
}

export interface ThreeViewCardViewProps {
  schema: ProductSchema;
  group: ThreeViewGroup;
  /** `${runId}:${slotKey}` of the view being asked right now. */
  busy: string | null;
  /** `${runId}:${slotKey}` of views queued behind the in-flight limit; they resubmit by themselves. */
  queued?: ReadonlySet<string>;
  thumbnail: (slot: ThreeViewSlot) => string;
  onAdvance: (slot: ThreeViewSlot) => void;
  onView: (slot: ThreeViewSlot) => void;
  /** 只用正面转 3D: the front view alone. False when nothing was asked (the button stays usable). */
  onToThreeD: () => boolean | void;
  /** The multiview model the card offers (#65); null or absent when no available Offering takes several views. */
  model?: MultiviewModel | null;
  /**
   * #691: how the person's 3D pick stands to the multiview model: `picked` runs it, `none` asks first (the press
   * still calls onMultiview), `single` (a pick that takes one picture) keeps the button off with the reason.
   */
  multiviewState?: 'picked' | 'none' | 'single';
  /** 用三视图生成 3D: the structured request of the group's finished views. False when nothing was asked. */
  onMultiview?: () => boolean | void;
  /** The session's turn is running: the two buttons that ask for a turn wait for it (#691: no double turns). */
  turnRunning?: boolean;
  /**
   * #691: a turn a stage action asked for is not sent yet or is still being sent, or the 3D model confirmation is open
   * (`useTurnButtonsPending`). The two turn buttons wait for it too; nothing else keeps them off.
   */
  turnPending?: boolean;
  /**
   * #693: the server is carrying the group on by itself (an automatic-approval session whose turn or views are in
   * flight): the required views not started yet say they come later, and no manual start is offered for them.
   */
  autoContinuing?: boolean;
  /** 生成剩余视图: starts each required view not started yet, one approval each. */
  onStartRemaining?: () => void;
  /** A picture the person chose or dropped replaces one view. */
  onReplace?: (slot: ThreeViewSlot, picture: File) => void;
  /** #1421: puts the picture a free refetch brought back in place of the view. */
  onUseRefetched?: (slot: ThreeViewSlot) => void;
}

/**
 * 三视图卡片：一组视图（正 / 左 / 背，右与只供展示的透视图可选，视角键与多视图模型一致，#65），每个视图有自己的状态、第几次尝试、
 * 按钮，并可拖入或上传图片替换。能不能开始 / 重试由服务端的 startable / retryable 决定，这里只照着画。
 * 「用三视图生成 3D」把已完成视图按视角交给 Schema 声明了多视角输入的模型；「只用正面转 3D」沿用单图转 3D。
 */
export function ThreeViewCardView({
  schema, group, busy, queued, thumbnail, onAdvance, onView, onToThreeD, model, multiviewState = 'picked', onMultiview, onStartRemaining, onReplace, onUseRefetched,
  turnRunning = false, turnPending = false, autoContinuing = false,
}: ThreeViewCardViewProps) {
  // #633: the same count as the version strip; a started right view (a four-view request) is part of it.
  const { done, total } = groupProgress(group);
  // #633: a four-view request names itself; the group's label is the one fixed three-view name.
  const cardTitle = fourViewRequested(group.slots) ? text(schema, 'title_four') : group.label || text(schema, 'title');
  const front = group.slots.find((slot) => slot.key === group.modelSource.slot);
  const remaining = remainingSlots(group);
  const restCredits = remainingCredits(remaining);
  const multiview = model ? groupMultiview(group, model) : null;
  const separator = text(schema, 'view_separator');
  const usedViews = multiview?.slots.map((slot) => slot.label).join(separator) ?? '';
  // #796 review: the wait line follows the real reason; both of its Schema keys must exist for the ordered one.
  const waitKey = model && multiview
    ? multiviewWaitKey(model, multiview.slots, (key) => schemaText(schema, `ui.studio.three_view.${key}`) !== ''
      && schemaText(schema, `ui.unavailable.reason.three_view.${key}`) !== '')
    : 'multiview_wait';
  const picker = useRef<HTMLInputElement>(null);
  // #691: a press of 用三视图生成 3D or 只用正面转 3D asks for a turn; while that request waits, is sent or runs (or its
  // model confirmation is open) neither may be pressed again, so a double click never queues two paid turns. The
  // state is read from the request itself: a request dropped or refused before a turn started leaves them usable.
  const turnButtonsOff = turnPending || turnRunning;
  const askTurn = (run: () => boolean | void) => {
    if (turnButtonsOff) return;
    run();
  };
  const [replacing, setReplacing] = useState<ThreeViewSlot | null>(null);
  const accept = model?.mediaTypes.length ? model.mediaTypes.join(',') : 'image/png,image/jpeg';
  /** Whether the picture was handed on; a refused one has already said why. */
  const replaceWith = (slot: ThreeViewSlot, picture: File): boolean => {
    if (!onReplace) return false;
    if (!accept.split(',').includes(picture.type)) {
      toast.error(text(schema, 'replace_type'));
      return false;
    }
    onReplace(slot, picture);
    return true;
  };
  // #996: one slot takes one picture. The drop goes through the same split as the rest of the window (#954): the first
  // picture replaces the view, the other pictures and everything that is not a picture are said (Schema text), none is
  // dropped unseen. Nothing is refused: the person can drop again with the one they meant.
  const dropOnSlot = (slot: ThreeViewSlot, files: File[]) => {
    routeDroppedFiles(files, {
      images: ([first, ...extra]) => {
        // "The first one was used" is only said when it really was: a refused first picture already said why
        // (PNG or JPEG only), and the person drops again.
        if (replaceWith(slot, first) && extra.length > 0) {
          toast.info(schemaCountMessage(schema, 'ui.studio.three_view.drop_extra', extra.length, { count: extra.length, filename: first.name }));
        }
      },
      rejected: (rest) => { toast.error(unsupportedDropText(schema, rest)); },
    }, schema);
  };
  return (
    <article
      data-testid="three-view-card"
      data-run={group.runId}
      data-complete={group.complete}
      aria-label={cardTitle}
      className="flex flex-col gap-2 rounded-lg border border-border bg-panel-raised p-3 text-xs"
    >
      <header className="flex items-center gap-2">
        <Layers aria-hidden className="size-4 shrink-0 text-primary" />
        <span className="text-[13px] font-semibold">{cardTitle}</span>
        <span className="ml-auto text-muted-foreground" data-testid="three-view-progress">
          {group.complete && done === total ? text(schema, 'complete') : formatSchemaText(text(schema, 'progress'), { done, total })}
        </span>
      </header>
      {/* #1214: the picture the views are drawn from is the first view's own input. */}
      <TaskStepInputs taskId={group.slots.find((slot) => slot.taskId)?.taskId ?? ''} />
      {onReplace ? (
        <input
          ref={picker}
          type="file"
          accept={accept}
          className="hidden"
          data-testid="three-view-replace-input"
          onChange={(event) => {
            const picture = event.target.files?.[0];
            if (picture && replacing) replaceWith(replacing, picture);
            event.target.value = '';
            setReplacing(null);
          }}
        />
      ) : null}
      <ul className={cn('grid gap-2', group.slots.length === 4 ? 'grid-cols-4' : 'grid-cols-3')} aria-label={text(schema, 'slots')}>
        {group.slots.map((slot) => {
          // #693: a required view the automatic continuation will start has nothing to press.
          const autoLater = autoContinuing && !slot.optional && slot.status === 'not_started';
          const action = autoLater ? null : slotAction(slot);
          // #691: starting an optional view (right, perspective) has its own words and a quieter button: a three-view does not need it.
          const optionalStart = action === 'start' && slot.optional;
          const optionalHint = text(schema, slot.displayOnly ? 'display_only_hint' : 'optional_hint');
          // #1429: an optional view whose source views are not done has no button and says which ones it waits for.
          const waitingFor = slot.optional && slot.status === 'not_started' && !action ? pendingSources(group, slot) : [];
          const actionKey = optionalStart ? 'start_optional' : action;
          const actionText = !action || !actionKey ? ''
            : slot.nativeQuote === undefined && slot.creditsMetered && slot.estimatedCredits > 0
              ? formatSchemaText(text(schema, `${actionKey}_with_cost`), { credits: slot.estimatedCredits, view: slot.label })
              : formatSchemaText(text(schema, actionKey), { view: slot.label });
          // #691: a screen reader hears which view a button acts on.
          const named = (label: string) => [slot.label, label].join(' · ');
          // #1421: nothing is paid for this view again while, or after, its picture is fetched for free.
          const heldNote = slot.refetch === 'running' ? schemaText(schema, 'ui.workspace.processing.plan_retry_refetching')
            : slot.refetch === 'delivered' ? text(schema, 'refetch_delivered') : '';
          const isQueued = queued?.has(`${group.runId}:${slot.key}`) ?? false;
          const isBusy = busy === `${group.runId}:${slot.key}` || isQueued;
          const status = text(schema, `status.${slot.status}`);
          const native = slot.nativeQuote !== undefined;
          const nativeAmount = slot.nativeQuote ? formatNativePrice(slot.nativeQuote.total_amount, slot.nativeQuote.unit_label) : null;
          const nativePrice = formatSchemaText(schemaText(schema, slot.priceSource === 'default' ? 'ui.pricing.default_estimate' : 'ui.pricing.frozen_estimate'), { amount: nativeAmount ?? schemaText(schema, 'ui.pricing.unknown') });
          return (
            <li key={slot.key} className="flex min-w-0 flex-col gap-1" data-testid="three-view-slot" data-slot={slot.key} data-status={slot.status} data-replaced={slot.replaced}>
              <SlotThumb
                src={thumbnail(slot)}
                status={slot.status}
                label={slot.label}
                {...(onReplace && slotReplaceable(slot) && busy === null ? { onDropFiles: (files: File[]) => dropOnSlot(slot, files) } : {})}
              />
              <div className="flex min-w-0 items-center gap-1">
                <span className="truncate font-medium">{slot.label}</span>
                {!slot.requested ? (
                  <span className="shrink-0 rounded-sm bg-muted px-1 text-[10px] text-muted-foreground" data-testid="three-view-optional">{text(schema, 'optional')}</span>
                ) : null}
                {slot.replaced ? (
                  <span className="shrink-0 rounded-sm bg-muted px-1 text-[10px] text-muted-foreground" data-testid="three-view-replaced">{text(schema, 'replaced')}</span>
                ) : null}
                {slot.attempt > 1 ? (
                  <span className="shrink-0 rounded-sm bg-muted px-1 text-[10px] text-muted-foreground" data-testid="three-view-attempt">
                    {formatSchemaText(text(schema, 'attempt'), { attempt: slot.attempt })}
                  </span>
                ) : null}
              </div>
              <span
                className={cn(
                  'flex items-center gap-1 text-[11px]',
                  slot.status === 'failed' || slot.status === 'denied' || slot.status === 'rejected' ? 'text-destructive'
                    : slot.status === 'succeeded' ? 'text-success' : 'text-muted-foreground',
                )}
                data-testid="three-view-status"
              >
                {slot.status === 'succeeded' ? <Check aria-hidden className="size-3" /> : null}
                {status}
              </span>
              {slot.status === 'rejected' && slot.reviewReasons ? (
                // #691: why the check refused this view, as the server words it from the Schema; the retry below stays one press.
                <HintTooltip name={slot.reviewReasons} className="w-full min-w-0">
                  <span className="line-clamp-4 break-words text-[11px] leading-4 text-muted-foreground" data-testid="three-view-review-reasons">
                    {slot.reviewReasons}
                  </span>
                </HintTooltip>
              ) : null}
              {heldNote ? (
                <span className="text-[11px] leading-4 text-muted-foreground" data-testid="three-view-refetch-note">{heldNote}</span>
              ) : slot.status === 'awaiting_approval' ? (
                <span className="text-[11px] leading-4 text-muted-foreground">{text(schema, 'waiting_approval')}</span>
              ) : null}
              {isQueued ? (
                <span className="text-[11px] leading-4 text-muted-foreground" data-testid="three-view-queued">{text(schema, 'queued')}</span>
              ) : null}
              {autoLater ? (
                <span className="text-[11px] leading-4 text-muted-foreground" data-testid="three-view-auto-later">{text(schema, 'auto_later')}</span>
              ) : action ? (
                <HintTooltip
                  name={optionalStart ? formatSchemaText(text(schema, 'start_optional'), { view: slot.label }) : text(schema, action)}
                  reason={native && nativeAmount === null ? schemaText(schema, 'ui.unavailable.reason.three_view.price_unknown') : undefined}
                  hint={optionalStart ? optionalHint : undefined}
                  className="w-full min-w-0"
                >
                  <Action
                    type="button"
                    size="xs"
                    className={SLOT_BUTTON}
                    variant={action === 'start' && !optionalStart ? 'default' : 'outline'}
                    loading={isBusy}
                    disabled={busy !== null || isQueued || (native && nativeAmount === null)}
                    data-testid={action === 'start' ? 'three-view-start' : 'three-view-retry'}
                    data-optional={optionalStart ? 'true' : undefined}
                    aria-label={named(actionText)}
                    onClick={() => onAdvance(slot)}
                  >
                    {action === 'retry' ? <RotateCcw /> : null}
                    {actionText}
                  </Action>
                </HintTooltip>
              ) : slot.status === 'succeeded' ? (
                <Action type="button" size="xs" variant="ghost" className={SLOT_BUTTON} data-testid="three-view-open" aria-label={named(text(schema, 'view'))} onClick={() => onView(slot)}>
                  {text(schema, 'view')}
                </Action>
              ) : slot.status === 'failed' && !heldNote ? (
                <span className="text-[11px] leading-4 text-muted-foreground" data-testid="three-view-no-retry">{text(schema, 'no_retry')}</span>
              ) : null}
              {action === 'retry' && slot.retryMayChargeAgain ? (
                <span className="text-[11px] leading-4 text-muted-foreground" data-testid="three-view-retry-vendor-note">{schemaText(schema, 'ui.workspace.tasks.retry_vendor_note')}</span>
              ) : null}
              {optionalStart ? <span className="text-[11px] leading-4 text-muted-foreground" data-testid="three-view-optional-hint">{optionalHint}</span> : null}
              {waitingFor.length > 0 ? (
                <span className="text-[11px] leading-4 text-muted-foreground" data-testid="three-view-waiting-source">
                  {formatSchemaText(text(schema, 'source_wait'), { view: slot.label, views: waitingFor.map((source) => source.label).join(separator) })}
                </span>
              ) : null}
              {action && native ? <span className="text-[11px] leading-4 text-muted-foreground" data-testid="three-view-native-price" data-price-source={slot.priceSource}>{nativePrice}</span> : null}
              {onUseRefetched && slot.refetchedAssetId && slotReplaceable(slot) && text(schema, 'use_refetched') ? (
                <Action
                  type="button"
                  size="xs"
                  className={SLOT_BUTTON}
                  loading={isBusy}
                  disabled={busy !== null || isQueued}
                  aria-label={named(text(schema, 'use_refetched'))}
                  data-testid="three-view-use-refetched"
                  onClick={() => onUseRefetched(slot)}
                >
                  {text(schema, 'use_refetched')}
                </Action>
              ) : null}
              {onReplace && slotReplaceable(slot) ? (() => {
                // #691, #1429: replacing a view leaves the views already made from the old one as they are; the hint says so.
                const dependents = finishedDependents(group, slot);
                const replaceHint = slot.key === group.modelSource.slot ? text(schema, 'replace_front_hint')
                  : dependents.length > 0
                    ? formatSchemaText(text(schema, 'replace_source_hint'), { view: slot.label, dependents: dependents.map((view) => view.label).join(separator) })
                    : text(schema, 'replace_hint');
                return (
                  <HintTooltip name={text(schema, 'replace')} hint={replaceHint} className="w-full min-w-0">
                    <Action
                      type="button"
                      size="xs"
                      variant="ghost"
                      className={SLOT_BUTTON}
                      disabled={busy !== null || isQueued}
                      aria-label={named(text(schema, 'replace'))}
                      aria-description={replaceHint}
                      data-testid="three-view-replace"
                      onClick={() => { setReplacing(slot); picker.current?.click(); }}
                    >
                      <Upload />{text(schema, 'replace')}
                    </Action>
                  </HintTooltip>
                );
              })() : null}
            </li>
          );
        })}
      </ul>
      {group.rechargeHint && group.slots.some((slot) => !(autoContinuing && !slot.optional && slot.status === 'not_started') && slotAction(slot) !== null) ? (
        // #905: the person's own start is not held by the #294 recharge guard, so the card says what the start repeats;
        // #976, #978: the same for the 「重试」 of any view the person can try again (rejected, failed, canceled, denied): the
        // click spends again whatever the view's status, in step with the server's recharge_hint.
        <p className="text-[11px] leading-4 text-muted-foreground" data-testid="three-view-recharge-hint">{text(schema, group.rechargeUnconfirmed ? 'recharge_unconfirmed_hint' : 'recharge_hint')}</p>
      ) : null}
      <footer className="flex flex-col gap-1.5 border-t border-border pt-2">
        {onStartRemaining && remaining.length > 0 && !autoContinuing ? (
          <Action
            type="button"
            size="xs"
            variant="default"
            className="self-start"
            disabled={busy !== null || remaining.some((slot) => queued?.has(`${group.runId}:${slot.key}`))}
            data-testid="three-view-start-remaining"
            onClick={onStartRemaining}
          >
            {restCredits > 0 ? schemaCountMessage(schema, 'ui.studio.three_view.generate_rest_with_cost', restCredits, { credits: restCredits }) : text(schema, 'generate_rest')}
          </Action>
        ) : null}
        {model && multiview && onMultiview ? (
          <div className="flex flex-wrap items-center gap-2">
            <Action
              type="button"
              size="xs"
              variant="default"
              disabled={!multiview.ready || multiviewState === 'single' || turnButtonsOff}
              data-testid="three-view-multiview"
              onClick={() => askTurn(onMultiview)}
            >
              <Box />{formatSchemaText(text(schema, 'to_3d_multiview'), { model: model.modelName })}
            </Action>
            {multiviewState === 'single' ? (
              <UnavailableNotice
                testId="three-view-multiview-views"
                className="text-[11px]"
                label={unavailableLabel(schema, schemaText(schema, 'ui.unavailable.reason.three_view.multiview_single_model'))}
                detail={text(schema, 'multiview_single_model')}
              />
            ) : multiview.ready ? (
              <span className="text-[11px] text-muted-foreground" data-testid="three-view-multiview-views">
                {formatSchemaText(text(schema, 'multiview_uses'), { views: usedViews })}
              </span>
            ) : (
              <UnavailableNotice
                testId="three-view-multiview-views"
                className="text-[11px]"
                label={unavailableLabel(schema, schemaText(schema, `ui.unavailable.reason.three_view.${waitKey}`))}
                detail={text(schema, waitKey)}
              />
            )}
          </div>
        ) : null}
        <div className="flex items-center gap-2">
          <Action
            type="button"
            size="xs"
            variant="outline"
            disabled={!group.modelSource.available || !front || turnButtonsOff}
            data-testid="three-view-to-3d"
            onClick={() => askTurn(onToThreeD)}
          >
            <Box />{text(schema, 'to_3d_front_only')}
          </Action>
          {!group.modelSource.available || !front ? (
            <UnavailableNotice
              testId="three-view-to-3d-wait"
              className="text-[11px]"
              label={unavailableLabel(schema, schemaText(schema, 'ui.unavailable.reason.three_view.front_wait'))}
              detail={text(schema, 'to_3d_wait')}
            />
          ) : null}
        </div>
        {group.modelSource.note ? (
          <p className="text-[11px] leading-4 text-muted-foreground" data-testid="three-view-source-note">{group.modelSource.note}</p>
        ) : null}
      </footer>
    </article>
  );
}

/**
 * #691: what keeps the card's two turn buttons off besides a running turn: a stage request not sent yet or still
 * being sent (the chat column counts it until the send is over). #810: no 3D confirmation waits in between.
 */
export function useTurnButtonsPending(): boolean {
  return useStudioStore(stageTurnPending);
}

export function ThreeViewCard({ group }: { group: ThreeViewGroup }) {
  const { schema } = useProductSchema();
  const { busy, queued, advance, startRemaining, replace, turnRunning } = useThreeViews();
  // #693, #808: the server says whether it is carrying the group on by itself (the approval mode lets the later views
  // go on, a view of the group is in flight, and the turn that started it still runs); the card does not work it out.
  const autoContinuing = threeViewAutoContinuing(group);
  const turnPending = useTurnButtonsPending();
  const { viewOnStage, toThreeD, inputPictureToThreeD, multiviewToThreeD } = useObjectActions();
  const { proxyAssetUrl } = useAssetURLRewriter();
  const sessionId = useChatStore((state) => state.activeSessionId);
  const { offeringsByCapability } = useWorkspaceOfferings(schema, 'model-3d');
  const picked = useWorkspaceStore((state) => state.modelByDomain['model-3d']);
  const model = pickMultiviewModel(offeringsByCapability, picked ?? undefined);
  const multiviewState = multiviewPickState(model, picked);

  const urlOf = (taskId: string, assetId: string) => (taskId && assetId ? safeAssetURL(taskAssetRoute(schema, taskId, assetId)) : '');
  /** A view the person replaced is an input asset of theirs, with no Task. */
  const inputURL = (assetId: string) => (assetId ? safeAssetURL(schema.runtime.http.routes.asset_item.replace('{assetID}', encodeURIComponent(assetId))) : '');
  const report = (message: string | null) => { if (message) toast.error(message); };
  // #691: the address the stage and the board use for this picture (the stage header's front view does the same).
  const objectOf = (taskId: string, assetId: string): CurrentObject | null => {
    const url = taskId && assetId ? proxyAssetUrl(taskAssetRoute(schema, taskId, assetId), taskId) : '';
    return url && sessionId ? { taskId, kind: 'image', url, assetId, imageUrls: [url], sessionId } : null;
  };

  return (
    <ThreeViewCardView
      schema={schema}
      group={group}
      busy={busy}
      queued={queued}
      thumbnail={(slot) => (slot.replaced ? inputURL(slot.outputAssetId) : urlOf(slot.taskId, slot.outputAssetId))}
      model={model}
      multiviewState={multiviewState}
      turnRunning={turnRunning}
      turnPending={turnPending}
      autoContinuing={autoContinuing}
      onAdvance={(slot) => { void advance(group, slot).then(report); }}
      onStartRemaining={() => { void startRemaining(group).then(report); }}
      onReplace={(slot, picture) => { void replace(group, slot, picture).then(report); }}
      onUseRefetched={(slot) => { void replace(group, slot, urlOf(slot.refetchTaskId ?? '', slot.refetchedAssetId ?? '')).then(report); }}
      onMultiview={() => {
        // #691/#678: never a model the person did not pick: without a pick the person confirms this one first
        // (multiviewToThreeD asks); a single-picture pick is off.
        if (!model || multiviewState === 'single') return false;
        return multiviewToThreeD(group, model);
      }}
      onView={(slot) => {
        if (slot.replaced) {
          const url = inputURL(slot.outputAssetId);
          if (url) window.open(url, '_blank', 'noopener');
          return;
        }
        // #691: 查看 only looks at the view (#681): it never puts it on the board.
        const object = objectOf(slot.taskId, slot.outputAssetId);
        if (object) viewOnStage(object);
      }}
      onToThreeD={() => {
        // 只用正面转 3D: the front view alone; the card says so next to the button. A front view the person
        // replaced has no Task: its input asset is the turn's picture. #691: never the board, whatever it holds.
        if (!group.modelSource.taskId) {
          const url = inputURL(group.modelSource.assetId);
          if (!url) {
            toast.error(text(schema, 'replace_failed'));
            return false;
          }
          return inputPictureToThreeD(url);
        }
        const object = objectOf(group.modelSource.taskId, group.modelSource.assetId);
        return object ? toThreeD(object, { pictureOnly: true }) : false;
      }}
    />
  );
}
