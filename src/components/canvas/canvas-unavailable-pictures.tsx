'use client';

import { useMemo, useState } from 'react';
import useSWR from 'swr';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { Action } from '@/components/ui/button';
import { PromoteAssetDialog } from '@/components/workspace/promote-asset-dialog';
import { useAssetURLRewriter } from '@/hooks/use-asset-url-rewriter';
import { createChatBrowserClient } from '@/lib/chat/browser-client';
import { createProjectBrowserClient, type ProjectReference } from '@/lib/projects/browser-client';
import { schemaCountMessage, schemaMessage, schemaText } from '@/lib/product-schema';
import { cn } from '@/lib/utils';
import { assetFromURL } from '@/lib/workspace/multiview-upload';
import { useCanvasStore, type CanvasNode } from '@/store/canvas-store';
import { useChatStore } from '@/store/chat-store';
import { useProjectStore } from '@/store/project-store';

const NO_NODES: CanvasNode[] = [];
const NONE: ReadonlySet<string> = new Set();
/** The pictures of each session whose notice was closed in this page: the board unmounts while a 3D model is on the stage. */
const dismissedBySession = new Map<string, ReadonlySet<string>>();

/** Forgets the closed pictures that left the list, so one that becomes unavailable again is shown again. */
function keepDismissed(sessionId: string, unavailable: readonly string[]): void {
  const dismissed = dismissedBySession.get(sessionId);
  if (dismissed) dismissedBySession.set(sessionId, new Set(unavailable.filter((id) => dismissed.has(id))));
}

/**
 * #1300: the pictures on the board the Agent does not receive on their own, because the project no longer registers
 * them, the session moved to another project, or they are gone. The server decides (the rule a turn applies); this
 * only says so and offers the two ways on: put the picture in the session's project, or take it off the board (an
 * ordinary removal the person can undo). Nothing is blocked, and closing the notice hides it until another picture
 * joins the list. A read that fails shows nothing.
 */
export function CanvasUnavailablePictures({ sessionId, className }: { sessionId: string; className?: string }) {
  const { schema } = useProductSchema();
  const { previewAssetUrl } = useAssetURLRewriter();
  const chat = useMemo(() => createChatBrowserClient(schema), [schema]);
  const projects = useMemo(() => createProjectBrowserClient(schema), [schema]);
  const nodes = useCanvasStore((state) => state.nodesBySession[sessionId] ?? NO_NODES);
  const savedRevision = useCanvasStore((state) => state._savedRevisionBySession[sessionId]);
  const projectId = useChatStore((state) => state.sessions?.find((session) => session.id === sessionId)?.projectId ?? '');
  const picturesRevision = useProjectStore((state) => state.picturesRevision);
  const [, redraw] = useState(0);
  const dismissed = dismissedBySession.get(sessionId) ?? NONE;
  const [joining, setJoining] = useState<{ source: ProjectReference; url: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const hasPicture = nodes.some((node) => node.type === 'image' && node.imageUrl !== '');
  // The server reads the saved board, so the answer is read again after each save, and when the project changes.
  const { data } = useSWR(
    schema.runtime.http.routes.chat_session_canvas_unavailable && hasPicture && savedRevision !== undefined
      ? ['canvas-unavailable', sessionId, projectId, savedRevision, picturesRevision] as const : null,
    ([, id]) => chat.listUnavailableCanvasLayers(id),
    // onSuccess runs only for the current key: a late answer about an older board must not forget a closed picture.
    { keepPreviousData: true, shouldRetryOnError: false, onSuccess: (layers) => keepDismissed(sessionId, layers) },
  );

  const unavailable = hasPicture ? nodes.filter((node) => node.type === 'image' && data?.includes(node.id)) : [];
  const text = (key: string) => schemaText(schema, `ui.canvas.unavailable.${key}`);
  const sourceOf = (node: CanvasNode): ProjectReference | null => {
    const asset = assetFromURL(schema.runtime.http.routes, node.imageUrl);
    return asset?.taskId ? { task_id: asset.taskId, asset_id: asset.assetId } : null;
  };
  const join = async (input: { kind: string; name: string; description: string }) => {
    if (!joining || busy) return;
    setBusy(true);
    setError('');
    try {
      await projects.promoteAsset(projectId, { source: joining.source, kind: input.kind, name: input.name, description: input.description || undefined });
      useProjectStore.getState().notePicturesChanged();
      setJoining(null);
      toast.success(schemaText(schema, 'ui.project.promotion_saved'));
    } catch (failure) {
      setError(failure instanceof Error && failure.message ? failure.message : schemaText(schema, 'ui.project.promote_failed'));
    } finally {
      setBusy(false);
    }
  };

  if (unavailable.length === 0 || unavailable.every((node) => dismissed.has(node.id))) return null;
  return (
    <section role="status" data-testid="canvas-unavailable-pictures"
      className={cn('flex flex-col gap-1.5 rounded-md border border-reminder/40 bg-reminder/10 px-2 py-1.5 text-[11px] leading-4 text-foreground', className)}>
      <div className="flex items-start gap-2">
        <p className="min-w-0 flex-1 [overflow-wrap:anywhere]">
          {schemaCountMessage(schema, 'ui.canvas.unavailable.title', unavailable.length, { count: unavailable.length })}
          {projectId ? null : ` ${text('no_project')}`}
        </p>
        <Action type="button" variant="ghost" size="xs" data-testid="canvas-unavailable-dismiss"
          onClick={() => {
            dismissedBySession.set(sessionId, new Set([...dismissed, ...unavailable.map((node) => node.id)]));
            redraw((count) => count + 1);
          }}>{text('dismiss')}</Action>
      </div>
      <ul className="flex max-h-32 flex-col gap-1 overflow-y-auto">
        {unavailable.map((node, index) => {
          const source = projectId ? sourceOf(node) : null;
          return (
            <li key={node.id} className="flex items-center gap-2" data-testid="canvas-unavailable-picture">
              <img src={previewAssetUrl(node.imageUrl)} alt={schemaMessage(schema, 'ui.canvas.unavailable.picture', { index: index + 1 })}
                className="size-8 shrink-0 rounded border border-border bg-muted object-contain" />
              {source ? (
                <Action type="button" variant="outline" size="xs" data-testid="canvas-unavailable-join"
                  onClick={() => { setError(''); setJoining({ source, url: node.imageUrl }); }}>{text('rejoin')}</Action>
              ) : null}
              {node.locked ? <span className="text-muted-foreground">{text('locked')}</span> : (
                <Action type="button" variant="ghost" size="xs" data-testid="canvas-unavailable-remove"
                  onClick={() => useCanvasStore.getState().removeNode(sessionId, node.id)}>{text('remove')}</Action>
              )}
            </li>
          );
        })}
      </ul>
      <PromoteAssetDialog open={joining !== null} source={joining?.source ?? null} previewURL={joining ? previewAssetUrl(joining.url) : undefined}
        busy={busy} error={error} onCancel={() => setJoining(null)} onConfirm={(input) => void join(input)} />
    </section>
  );
}
