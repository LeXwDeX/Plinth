import { useState } from 'react';
import { Box, Image as ImageIcon } from 'lucide-react';

import { cn } from '@/lib/utils';

/**
 * Small thumbnail of a step's input (the approval card, and a submitted step, #1214); a neutral placeholder (a cube
 * for a model) stands in when there is no picture or it fails to load.
 */
export function InputThumbnail({ src, alt, model = false, checkerboard = false, testId, className }: {
  src: string;
  alt: string;
  model?: boolean;
  checkerboard?: boolean;
  testId: string;
  className?: string;
}) {
  const [failed, setFailed] = useState(false);
  return (
    <span className={cn('flex size-8 shrink-0 items-center justify-center overflow-hidden rounded-sm bg-muted', className)} data-testid={testId} data-state={src && !failed ? 'image' : 'placeholder'}
      data-checkerboard={checkerboard || undefined}
      style={checkerboard ? { backgroundImage: 'repeating-conic-gradient(#d4d4d4 0% 25%, #ffffff 0% 50%)', backgroundSize: '8px 8px' } : undefined}>
      {src && !failed
        ? <img src={src} alt={alt} loading="lazy" decoding="async" onError={() => setFailed(true)} className="size-full object-cover" />
        : model ? <Box aria-hidden className="size-3.5 text-muted-foreground" /> : <ImageIcon aria-hidden className="size-3.5 text-muted-foreground" />}
    </span>
  );
}
