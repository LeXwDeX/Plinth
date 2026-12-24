'use client';

import { useId, useState } from 'react';

import { useProductSchema } from '@/components/product-schema-provider';
import { Action } from '@/components/ui/button';
import { HintTooltip } from '@/components/ui/hint-tooltip';
import { OptionSelect } from '@/components/ui/option-select';
import { UnavailableNotice } from '@/components/ui/unavailable-notice';
import { useSessionMessages } from '@/hooks/use-picture-handles';
import { formatSchemaText, schemaText } from '@/lib/product-schema';
import { unavailableLabel } from '@/lib/unavailable';
import { defaultViewChoices, modelsWithMoreViews, multiviewInvalidText, validViewChoices, viewChoicesFor, type MultiviewLockNote, type MultiviewOffering } from '@/lib/workspace/multiview-upload';
import { handleOfPicture } from '@/lib/workspace/object-handle';
import { useChatStore } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore } from '@/store/workspace-store';

export interface MultiviewUploadPanelProps {
  images: readonly string[];
  target: MultiviewOffering;
  /** The models that take several views, and the choice of another one for this time only (#1392). */
  targets?: readonly MultiviewOffering[];
  onTargetChange?: (modelId: string) => void;
  /** Set when the target is not the 3D model the person picked (#373): the panel says which model it makes the model with. */
  lockNote?: MultiviewLockNote | null;
  disabled?: boolean;
  /** The view of each picture, aligned with `images`; an empty view leaves that picture out. */
  onConfirm: (choices: string[]) => void;
  /** The person pressed 收起: the chat column closes the panel; the 用作多视角 entry stays beside the attachments (#721). */
  onDismiss?: () => void;
}

/**
 * Marks which view each attached picture is, so one 3D model is made from them. #1392: every picture lists the views the
 * chosen model takes, and the model is chosen here for this time. #721: it is opened by the composer's 用作多视角 entry,
 * never on its own when pictures are attached; 收起 hides it. A click on a thumbnail shows that picture large inside the
 * stage area (#87), with its chat handle when the session's messages give it one, so the views can be told apart first.
 */
export function MultiviewUploadPanel({ images, target, targets = [], onTargetChange, lockNote = null, disabled = false, onConfirm, onDismiss }: MultiviewUploadPanelProps) {
  const { schema } = useProductSchema();
  const signature = images.join('\n');
  const modelLabelId = useId();
  const [choices, setChoices] = useState<string[]>(() => defaultViewChoices(images.length, target));
  const [touched, setTouched] = useState<ReadonlySet<number>>(() => new Set());
  const [dismissedFor, setDismissedFor] = useState<string | null>(null);
  // Other pictures start over. The target is re-derived from the offerings projection (a new views array each time, #752),
  // so its views are compared by value: with other views or limits (another model, #1392) the person's marks stay where
  // the new target takes them and the rest follow it.
  const targetKey = [target.mode, target.maxPictures, ...target.views.map((view) => view.value)].join('\n');
  // It is settled while rendering, not in an effect: a picker must never be shown a view its options lack, because it
  // then reports its first value back as a choice of the person's.
  const [settled, setSettled] = useState({ signature, targetKey });
  if (settled.signature !== signature || settled.targetKey !== targetKey) {
    const kept = settled.signature === signature ? touched : new Set<number>();
    setSettled({ signature, targetKey });
    setTouched(kept);
    setChoices(settled.signature === signature ? viewChoicesFor(choices, kept, target) : defaultViewChoices(images.length, target));
  }
  const messages = useSessionMessages(useChatStore((state) => state.activeSessionId));
  const sources = useWorkspaceStore((state) => state.attachmentSources);
  const openStageImage = useStudioStore((state) => state.openStageImage);
  // Every hook runs before this return: leaving earlier made the dismissed render call fewer hooks than the one
  // before it, which is React error #300 and replaced the whole chat region with its error boundary (#387).
  if (dismissedFor === signature) return null;
  const valid = validViewChoices(choices, target);
  const useText = schemaText(schema, 'ui.studio.multiview_upload.more_views_use');
  const moreViews = onTargetChange && useText ? modelsWithMoreViews(targets, target) : [];
  const viewSeparator = schemaText(schema, 'ui.chat.review.views_separator');
  const viewOptions = [{ value: '', label: schemaText(schema, 'ui.studio.multiview_upload.view_none') }, ...target.views];
  const chooseView = (index: number, view: string) => {
    setTouched((current) => new Set(current).add(index));
    setChoices((current) => current.map((value, at) => (at === index ? view : value)));
  };
  const openImage = (url: string, index: number) => {
    const source = sources[url];
    const handle = handleOfPicture(messages, {
      url,
      ...(source?.captureId ? { captureId: source.captureId } : {}),
      ...(source?.taskId && source.assetId ? { taskId: source.taskId, assetId: source.assetId } : {}),
    });
    openStageImage({ url, label: formatSchemaText(schemaText(schema, 'ui.studio.multiview_upload.image_label'), { index: index + 1 }), ...(handle ? { handle } : {}) });
  };
  return (
    <section
      className="mx-2 mb-1 flex flex-col gap-1.5 rounded-lg border border-border bg-panel-raised p-2 text-xs"
      data-testid="studio-multiview-upload" aria-label={schemaText(schema, 'ui.studio.multiview_upload.question')}
    >
      <p className="font-medium">{schemaText(schema, 'ui.studio.multiview_upload.question')}</p>
      {onTargetChange && targets.length > 1 ? (
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <span id={modelLabelId}>{schemaText(schema, 'ui.studio.multiview_upload.model_label')}</span>
          <OptionSelect
            value={target.offering.model_id} disabled={disabled} size="sm" className="w-56 max-w-full text-xs"
            options={targets.map(({ offering }) => ({ value: offering.model_id, label: offering.model_name }))}
            onValueChange={onTargetChange} aria-labelledby={modelLabelId} data-testid="studio-multiview-upload-model"
          />
        </div>
      ) : null}
      <p className="text-muted-foreground" data-testid="studio-multiview-upload-hint">
        {formatSchemaText(schemaText(schema, `ui.studio.multiview_upload.${target.mode === 'marked' ? 'hint_marked' : 'hint'}`), { model: target.offering.model_name, maximum: target.maxPictures })}
      </p>
      <p className="text-muted-foreground">{schemaText(schema, 'ui.studio.multiview_upload.tip')}</p>
      {moreViews.length ? (
        <div className="flex flex-wrap items-center gap-x-1 gap-y-1 text-muted-foreground" data-testid="studio-multiview-upload-more-views">
          <span>{schemaText(schema, 'ui.studio.multiview_upload.more_views')}</span>
          {moreViews.map(({ modelId, model, views }) => (
            <Action
              key={modelId} type="button" size="xs" variant="outline" disabled={disabled} className="h-auto min-h-6 max-w-full shrink text-left whitespace-normal"
              onClick={() => onTargetChange?.(modelId)} data-testid="studio-multiview-upload-more-views-use"
            >
              {formatSchemaText(useText, { model, views: views.join(viewSeparator) })}
            </Action>
          ))}
        </div>
      ) : null}
      {lockNote ? (
        <p className="text-muted-foreground" data-testid="studio-multiview-upload-lock-note">
          {formatSchemaText(schemaText(schema, 'ui.studio.multiview_upload.lock_note'), { locked: lockNote.locked, model: lockNote.model })}
        </p>
      ) : null}
      <ul className="flex flex-wrap gap-2">
        {images.map((url, index) => (
          <li key={`${index}-${url.slice(-24)}`} className="flex items-center gap-1.5">
            <HintTooltip name={formatSchemaText(schemaText(schema, 'ui.studio.multiview_upload.open_image'), { index: index + 1 })}>
            <button
              type="button"
              onClick={() => openImage(url, index)}
              aria-label={formatSchemaText(schemaText(schema, 'ui.studio.multiview_upload.open_image'), { index: index + 1 })}
              className="cursor-zoom-in rounded-sm transition-shadow hover:ring-2 hover:ring-primary focus-visible:outline-2 focus-visible:outline-ring"
              data-testid="studio-multiview-upload-thumb"
            >
              <img src={url} alt={formatSchemaText(schemaText(schema, 'ui.studio.multiview_upload.image_label'), { index: index + 1 })} className="size-9 rounded-sm border border-border object-cover" />
            </button>
            </HintTooltip>
            <OptionSelect
              key={targetKey} value={choices[index] ?? ''} options={viewOptions} disabled={disabled} size="sm" className="w-28 text-xs"
              onValueChange={(view) => chooseView(index, view)} data-testid="studio-multiview-upload-view"
              aria-label={formatSchemaText(schemaText(schema, 'ui.studio.multiview_upload.view_label'), { index: index + 1 })}
            />
          </li>
        ))}
      </ul>
      {!valid ? (
        <UnavailableNotice
          testId="studio-multiview-upload-invalid"
          label={unavailableLabel(schema, schemaText(schema, 'ui.unavailable.reason.composer.multiview_invalid'))}
          detail={multiviewInvalidText(schema, target)}
        />
      ) : null}
      <div className="flex items-center gap-1.5">
        <Action type="button" size="sm" disabled={disabled || !valid} onClick={() => onConfirm(choices)} data-testid="studio-multiview-upload-confirm">
          {schemaText(schema, 'ui.studio.multiview_upload.confirm')}
        </Action>
        <Action type="button" size="sm" variant="ghost" onClick={() => { setDismissedFor(signature); onDismiss?.(); }} data-testid="studio-multiview-upload-dismiss">
          {schemaText(schema, 'ui.studio.multiview_upload.dismiss')}
        </Action>
      </div>
    </section>
  );
}
