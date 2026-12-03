'use client';

import { useEffect, useState } from 'react';

import { useProductSchema } from '@/components/product-schema-provider';
import { Action } from '@/components/ui/button';
import { HintTooltip } from '@/components/ui/hint-tooltip';
import { UnavailableNotice } from '@/components/ui/unavailable-notice';
import { useSessionMessages } from '@/hooks/use-picture-handles';
import { formatSchemaText, schemaText } from '@/lib/product-schema';
import { unavailableLabel } from '@/lib/unavailable';
import { defaultViewChoices, validViewChoices, type MultiviewLockNote, type MultiviewOffering } from '@/lib/workspace/multiview-upload';
import { handleOfPicture } from '@/lib/workspace/object-handle';
import { useChatStore } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';
import { useWorkspaceStore } from '@/store/workspace-store';

export interface MultiviewUploadPanelProps {
  images: readonly string[];
  target: MultiviewOffering;
  /** Set when the target is not the 3D model the person picked (#373): the panel says which model it makes the model with. */
  lockNote?: MultiviewLockNote | null;
  disabled?: boolean;
  /** The view of each picture, aligned with `images`; an empty view leaves that picture out. */
  onConfirm: (choices: string[]) => void;
  /** The person pressed 收起: the chat column closes the panel; the 用作多视角 entry stays beside the attachments (#721). */
  onDismiss?: () => void;
}

/**
 * Marks which view each of 2-4 attached pictures is, so one 3D model is made from them. #721: it is opened by the
 * composer's 用作多视角 entry, never on its own when pictures are attached; 收起 hides it. A click on a thumbnail shows that picture large inside the stage area (#87), with its
 * chat handle when the session's messages give it one, so the views can be told apart before labelling.
 */
export function MultiviewUploadPanel({ images, target, lockNote = null, disabled = false, onConfirm, onDismiss }: MultiviewUploadPanelProps) {
  const { schema } = useProductSchema();
  const signature = images.join('\n');
  const [choices, setChoices] = useState<string[]>(() => defaultViewChoices(images.length, target.views));
  const [dismissedFor, setDismissedFor] = useState<string | null>(null);
  // The target is re-derived from the offerings projection (a new views array each time, #752), so the labels the person
  // chose reset only when the view keys themselves change, not when the 3D pick changes to one with the same target.
  const viewsKey = target.views.map((view) => view.value).join('\n');
  // eslint-disable-next-line react-hooks/exhaustive-deps -- keyed by viewsKey, the value of target.views.
  useEffect(() => { setChoices(defaultViewChoices(images.length, target.views)); }, [signature, viewsKey, images.length]);
  const messages = useSessionMessages(useChatStore((state) => state.activeSessionId));
  const sources = useWorkspaceStore((state) => state.attachmentSources);
  const openStageImage = useStudioStore((state) => state.openStageImage);
  // Every hook runs before this return: leaving earlier made the dismissed render call fewer hooks than the one
  // before it, which is React error #300 and replaced the whole chat region with its error boundary (#387).
  if (dismissedFor === signature) return null;
  const valid = validViewChoices(choices, target);
  const none = schemaText(schema, 'ui.studio.multiview_upload.view_none');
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
      <p className="text-muted-foreground">{formatSchemaText(schemaText(schema, 'ui.studio.multiview_upload.hint'), { model: target.offering.model_name })}</p>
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
            <select
              value={choices[index] ?? ''} disabled={disabled} data-testid="studio-multiview-upload-view"
              aria-label={formatSchemaText(schemaText(schema, 'ui.studio.multiview_upload.view_label'), { index: index + 1 })}
              onChange={(event) => setChoices((current) => current.map((value, at) => (at === index ? event.target.value : value)))}
              className="h-7 rounded-md border border-border bg-surface px-1"
            >
              <option value="">{none}</option>
              {target.views.map((view) => <option key={view.value} value={view.value}>{view.label}</option>)}
            </select>
          </li>
        ))}
      </ul>
      {!valid ? (
        <UnavailableNotice
          testId="studio-multiview-upload-invalid"
          label={unavailableLabel(schema, schemaText(schema, 'ui.unavailable.reason.composer.multiview_invalid'))}
          detail={schemaText(schema, 'ui.studio.multiview_upload.invalid')}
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
