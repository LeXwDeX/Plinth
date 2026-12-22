'use client';

import { HandlePreview } from '@/components/chat/handle-preview';
import { useProductSchema } from '@/components/product-schema-provider';
import { useAssetURLRewriter } from '@/hooks/use-asset-url-rewriter';
import { safePreviewURL } from '@/lib/core/tasks/asset-url-rewriter';
import { formatSchemaText, schemaText } from '@/lib/product-schema';
import { cn } from '@/lib/utils';
import { useStudioStore } from '@/store/studio-store';

/**
 * #1257: a thumbnail of the 项目 tab. The whole picture always fits the frame, whatever its shape; resting the pointer
 * shows it larger and a click opens the original in the large view. Looking only: it changes neither the stage nor
 * the board (#681).
 */
export function ProjectPictureThumb({ url, name, className }: {
  /** The original's platform address; empty when the reference has none. */
  url: string;
  /** What the picture is called: its chat handle, or the name of the asset or section it belongs to. */
  name: string;
  /** The size of the frame. */
  className: string;
}) {
  const { schema } = useProductSchema();
  const { previewAssetUrl } = useAssetURLRewriter();
  const enlarged = useStudioStore((state) => state.lightbox !== null);
  const src = previewAssetUrl(url) || safePreviewURL(url);
  const frame = cn('block shrink-0 overflow-hidden rounded-md border border-border bg-muted', className);
  if (!src) return <span className={frame} />;
  return (
    // The hover preview stays closed under the large view, also when the click came before its delay ran out.
    <HandlePreview handle={name} url={url} open={enlarged ? false : undefined} className="flex shrink-0">
      <button
        type="button"
        aria-label={formatSchemaText(schemaText(schema, 'ui.project.view_large'), { name })}
        onClick={() => useStudioStore.getState().openLightbox([{ key: url, url, label: name, downloadUrl: url }])}
        className={cn(frame, 'cursor-zoom-in hover:border-primary focus-visible:outline-2 focus-visible:outline-ring')}
        data-testid="project-picture-thumb"
      >
        <img src={src} alt={name} loading="lazy" decoding="async" className="size-full object-contain" />
      </button>
    </HandlePreview>
  );
}
