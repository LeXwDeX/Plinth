'use client';

import { createContext, useContext, useState } from 'react';
import { Popover } from '@base-ui/react/popover';

import { HandlePreview } from '@/components/chat/handle-preview';
import { HandleTag } from '@/components/chat/handle-tag';
import { useProductSchema } from '@/components/product-schema-provider';
import { InputThumbnail } from '@/components/studio/input-thumbnail';
import { anchoredPositionMethod, useAnchoredPositioner } from '@/components/ui/overlay';
import { useAssetURLRewriter } from '@/hooks/use-asset-url-rewriter';
import { useSessionMessages } from '@/hooks/use-picture-handles';
import type { ComposerReference } from '@/lib/chat/composer-reference';
import { formatSchemaText, schemaCountMessage, schemaText } from '@/lib/product-schema';
import type { LineageInput } from '@/lib/workspace/lineage';
import { handleOfInput, inputSourceText } from '@/lib/workspace/step-inputs';
import { cn } from '@/lib/utils';
import { useChatStore } from '@/store/chat-store';

/** How many pictures show before the rest fold behind 「+N」. */
const SHOWN = 4;

/** Every input with its handle (when a message gives one), where it came from and its preview address. */
function useInputViews(inputs: readonly LineageInput[]) {
  const { schema } = useProductSchema();
  const { previewAssetUrl } = useAssetURLRewriter();
  const messages = useSessionMessages(useChatStore((state) => state.activeSessionId));
  return inputs.map((input) => {
    const handle = handleOfInput(messages, input);
    const source = inputSourceText(schema, input);
    return { input, handle, source, src: previewAssetUrl(input.url), name: [handle, source].filter(Boolean).join(' · ') };
  });
}

/**
 * 「用到的图」 (#1214): the pictures one submitted step used, each with its thumbnail, its chat handle when it has one,
 * and where it came from (「来自画板」 for one taken from the board). Read-only: nothing here changes the board or
 * starts a step. Draws nothing for a step that used no picture.
 */
export function StepInputs({ inputs, references, title = true, className }: {
  inputs: readonly LineageInput[];
  /** The session's pictures by handle: a handle found here is a tag that attaches it to the next message. */
  references?: ReadonlyMap<string, ComposerReference>;
  /** The details name the row themselves. */
  title?: boolean;
  className?: string;
}) {
  const { schema } = useProductSchema();
  const [open, setOpen] = useState(false);
  const views = useInputViews(inputs);
  if (views.length === 0) return null;
  const label = schemaText(schema, 'ui.studio.step_inputs.label');
  const hidden = open || views.length <= SHOWN ? 0 : views.length - SHOWN + 1;
  return (
    <div className={cn('flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted-foreground', className)} data-testid="step-inputs" data-count={views.length}>
      {title ? <span className="shrink-0">{label}</span> : null}
      <ul aria-label={label} className="flex min-w-0 flex-wrap items-center gap-1.5">
        {views.slice(0, views.length - hidden).map(({ input, handle, source, src, name }) => {
          const reference = handle ? references?.get(handle) : undefined;
          return (
            <li key={`${input.taskId}/${input.assetId}`} className="flex min-w-0 max-w-full items-center gap-1.5" data-testid="step-input" data-source={input.source} data-board={input.fromBoard}>
              <HandlePreview handle={name} url={input.url} className="shrink-0">
                <InputThumbnail testId="step-input-thumb" src={src} alt={formatSchemaText(schemaText(schema, 'ui.studio.step_inputs.item_alt'), { name })} />
              </HandlePreview>
              <span className="flex min-w-0 flex-col items-start leading-4">
                {reference
                  ? <HandleTag reference={reference} testId="step-input-handle" className="px-0 py-0 font-mono text-xs leading-4 hover:text-foreground" />
                  : handle ? <span className="font-mono" data-testid="step-input-handle">{handle}</span> : null}
                <span className={cn('max-w-full truncate', input.fromBoard && 'font-medium text-foreground')} data-testid={input.fromBoard ? 'step-input-board' : 'step-input-source'}>{source}</span>
              </span>
            </li>
          );
        })}
        {hidden > 0 ? (
          <li>
            <button type="button" onClick={() => setOpen(true)} data-testid="step-inputs-more"
              aria-label={schemaCountMessage(schema, 'ui.studio.step_inputs.more_label', hidden, { count: hidden })}
              className="rounded-sm bg-muted px-1.5 py-1 tabular-nums hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring">
              +{hidden}
            </button>
          </li>
        ) : null}
      </ul>
    </div>
  );
}

/**
 * The session's step inputs by task, for the cards of the conversation. The chat column already reads the version
 * chain; giving its map to the cards this way keeps the memoized messages from reading it again each (#291).
 */
export const StepInputsContext = createContext<ReadonlyMap<string, LineageInput[]> | undefined>(undefined);

/** The pictures a task of the conversation used, a running one included. */
export function TaskStepInputs({ taskId, references }: { taskId: string; references?: ReadonlyMap<string, ComposerReference> }) {
  const inputs = useContext(StepInputsContext)?.get(taskId);
  return inputs ? <StepInputs inputs={inputs} references={references} /> : null;
}

/** At most this many thumbnails side by side in the strip; the rest read 「+N」. */
const STRIP_SHOWN = 2;

/**
 * The same facts in the narrow space before a version of the strip: small thumbnails, the handle of a single one and
 * the board mark. A button, so the full list opens by pointer or keyboard.
 */
export function StripInputs({ inputs }: { inputs: readonly LineageInput[] }) {
  const { schema } = useProductSchema();
  const layer = useAnchoredPositioner();
  const views = useInputViews(inputs);
  if (views.length === 0) return null;
  const label = schemaText(schema, 'ui.studio.step_inputs.label');
  const title = formatSchemaText(schemaText(schema, 'ui.common.label_value'), { label, value: views.map((view) => view.name).join(schemaText(schema, 'ui.studio.list_separator')) });
  const shown = views.slice(0, STRIP_SHOWN);
  const hidden = views.length - shown.length;
  const board = views.find((view) => view.input.fromBoard);
  return (
    <Popover.Root>
      <Popover.Trigger aria-label={title} data-testid="version-inputs" data-count={views.length} data-board={Boolean(board)}
        className="flex w-full min-w-0 flex-col items-center gap-0.5 rounded-sm text-[9px] leading-3 text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring">
        <span className="flex items-center gap-0.5">
          {shown.map(({ input, src }) => (
            <span key={`${input.taskId}/${input.assetId}`} className="flex size-6 shrink-0 overflow-hidden rounded-sm border border-border bg-muted" data-testid="version-input-thumb">
              {src ? <img src={src} alt={''} loading="lazy" decoding="async" className="size-full object-cover" /> : null}
            </span>
          ))}
          {hidden > 0 ? <span className="tabular-nums" data-testid="version-inputs-more">+{hidden}</span> : null}
        </span>
        {views.length === 1 && views[0].handle ? <span className="max-w-full truncate font-mono">{views[0].handle}</span> : null}
        {board ? <span className="max-w-full truncate" data-testid="version-input-board">{board.source}</span> : null}
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Positioner positionMethod={anchoredPositionMethod} side="top" align="center" sideOffset={8} collisionPadding={12} className={layer}>
          <Popover.Popup className="flex max-h-96 w-64 max-w-(--available-width) flex-col gap-1.5 overflow-y-auto rounded-lg bg-popover p-2 text-popover-foreground shadow-xl outline-none ring-1 ring-foreground/10" data-testid="version-inputs-list">
            <Popover.Title className="text-xs font-semibold">{label}</Popover.Title>
            <StepInputs inputs={inputs} title={false} />
          </Popover.Popup>
        </Popover.Positioner>
      </Popover.Portal>
    </Popover.Root>
  );
}
