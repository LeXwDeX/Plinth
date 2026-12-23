'use client';

import { useEffect, useRef, type MouseEvent, type ReactNode } from 'react';
import { ImagePlus } from 'lucide-react';

import { HandlePreview } from '@/components/chat/handle-preview';
import { useProductSchema } from '@/components/product-schema-provider';
import { Action } from '@/components/ui/button';
import { HintTooltip } from '@/components/ui/hint-tooltip';
import { useAssetURLRewriter } from '@/hooks/use-asset-url-rewriter';
import { safePreviewURL } from '@/lib/core/tasks/asset-url-rewriter';
import { formatSchemaText, schemaText } from '@/lib/product-schema';
import { cn } from '@/lib/utils';
import { DOUBLE_CLICK_MILLISECONDS, type SecondClick } from '@/lib/workspace/lightbox';
import { useChatStore } from '@/store/chat-store';
import { useStudioStore } from '@/store/studio-store';

/**
 * How long a click waits for a second one before the large view opens. The large view covers the thumbnail, so opening
 * it at once would take the second click of a double click. A slower second click lands on the large view, which
 * hands it back (#1284), so a single click need not wait for the whole time of a double click.
 */
const DOUBLE_CLICK_WAIT_MILLISECONDS = 250;

/**
 * #1257: a picture of the 项目 tab. The whole picture always fits the frame, whatever its shape; resting the pointer
 * shows it larger. #681: a click only opens the original in the large view and changes neither the stage nor the board;
 * a double click, or the 「放入画板」 button under the picture, puts exactly this picture on the board.
 */
export function ProjectPictureThumb({ url, name, className, onInsert, children }: {
  /** The original's platform address; empty when the reference has none. */
  url: string;
  /** What the picture is called: its chat handle, or the name of the asset or section it belongs to. */
  name: string;
  /** The size of the frame. */
  className: string;
  /** Puts the picture on the board. Without it there is neither a double click nor a button, and a click opens at once. */
  onInsert?: () => void;
  /** More actions on the picture, beside 「放入画板」. */
  children?: ReactNode;
}) {
  const { schema } = useProductSchema();
  const { previewAssetUrl } = useAssetURLRewriter();
  const enlarged = useStudioStore((state) => state.lightbox !== null);
  const opening = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const sessionId = useChatStore((state) => state.activeSessionId);
  // The panel keeps its thumbnails when the session changes; a click made in the last one opens nothing in the next.
  useEffect(() => () => clearTimeout(opening.current), [sessionId]);
  const src = previewAssetUrl(url) || safePreviewURL(url);
  const frame = cn('block shrink-0 overflow-hidden rounded-md border border-border bg-muted', className);
  const insertText = schemaText(schema, 'ui.studio.result.insert_canvas');
  const insertable = src && onInsert ? () => {
    clearTimeout(opening.current);
    useStudioStore.getState().closeLightbox();
    onInsert();
  } : undefined;

  const open = (secondClick?: SecondClick) => useStudioStore.getState().openLightbox([{ key: url, url, label: name, downloadUrl: url }], 0, secondClick);
  const onClick = (event: MouseEvent) => {
    clearTimeout(opening.current);
    // The second click of a double click opens nothing; the double click itself inserts.
    if (insertable && event.detail > 1) return;
    // Enter and Space (detail 0) have no double click to wait for.
    if (insertable && event.detail === 1) {
      const secondClick = { until: performance.now() + DOUBLE_CLICK_MILLISECONDS, area: event.currentTarget.getBoundingClientRect(), run: insertable };
      opening.current = setTimeout(() => open(secondClick), DOUBLE_CLICK_WAIT_MILLISECONDS);
    } else open();
  };

  return (
    <div className="flex shrink-0 flex-col gap-1">
      {src ? (
        // The hover preview stays closed under the large view, also when the click came before its delay ran out.
        <HandlePreview handle={name} url={url} open={enlarged ? false : undefined} className="flex shrink-0">
          <button
            type="button"
            aria-label={formatSchemaText(schemaText(schema, 'ui.project.view_large'), { name })}
            // A second press keeps the large view from opening under it; if it is no double click, its own click opens it.
            onPointerDown={() => clearTimeout(opening.current)}
            onClick={onClick}
            onDoubleClick={insertable}
            className={cn(frame, 'cursor-zoom-in hover:border-primary focus-visible:outline-2 focus-visible:outline-ring')}
            data-testid="project-picture-thumb"
          >
            <img src={src} alt={name} loading="lazy" decoding="async" className="size-full object-contain" />
          </button>
        </HandlePreview>
      ) : <span className={frame} />}
      {insertable || children ? (
        <div className="flex items-center gap-1">
          {insertable ? (
            <HintTooltip name={insertText} className="min-w-0 flex-1">
              <Action type="button" variant="outline" size="icon-xs" className="w-full" aria-label={`${insertText} ${name}`} onClick={insertable} data-testid="project-picture-insert">
                <ImagePlus aria-hidden />
              </Action>
            </HintTooltip>
          ) : null}
          {children}
        </div>
      ) : null}
    </div>
  );
}
