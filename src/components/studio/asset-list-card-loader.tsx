'use client';

import { useCallback, useEffect, useRef, useSyncExternalStore } from 'react';
import useSWR from 'swr';

import { AssetListCard } from '@/components/studio/asset-list-card';
import { usePolledListRun } from '@/hooks/use-asset-list-run';
import type { AssetListClient, AssetListDetail, AssetListSummary } from '@/lib/asset-lists/client';
import { schemaText, type ProductSchema } from '@/lib/product-schema';

export interface AssetListCardLoaderProps {
  /** The list as the session or project listing showed it; the card reads the detail itself. */
  summary: AssetListSummary;
  schema: ProductSchema;
  client: AssetListClient;
  variant?: 'chat' | 'panel';
  /** A decision succeeded; the parent re-reads its own listing in addition to this detail. */
  onDecided?: () => void;
  /** #328: a run control or a skip succeeded; re-read this detail and the parent's listing. */
  onRunChanged?: () => void;
  /** #331: an edit succeeded; the returned detail replaces the cached one and the parent may refresh its listing. */
  onEdited?: (detail: AssetListDetail) => void;
  /** #331: the list changed under the editor or a decision (409 or a status change); re-read this detail and let the parent refresh its summary. */
  onStale?: () => void;
}

/** What a listing and the detail both say about the list's own state and content. */
const listState = (list: AssetListSummary) => [list.status, list.effective_status, list.updated_at].join(' ');

/**
 * #1437: the lists with an open draft, and in how many cards. The conversation and the project panel can show the same
 * list and share its detail, so the card without the draft must not replace the detail under the other one.
 */
const openDrafts = new Map<string, number>();
const draftListeners = new Set<() => void>();
const subscribeDrafts = (listener: () => void) => {
  draftListeners.add(listener);
  return () => { draftListeners.delete(listener); };
};
const countDraft = (listID: string, open: boolean) => {
  const count = (openDrafts.get(listID) ?? 0) + (open ? 1 : -1);
  if (count > 0) openDrafts.set(listID, count);
  else openDrafts.delete(listID);
  draftListeners.forEach((listener) => listener());
};

/**
 * #327: a list card whose detail is read on demand. The conversation and the
 * project panel know a list's summary first; the item rows, brief and version
 * come from the single-list route like the card's decision does.
 */
export function AssetListCardLoader({
  summary, schema, client, variant = 'chat', onDecided, onRunChanged, onEdited, onStale,
}: AssetListCardLoaderProps) {
  // #1437: a read may end an open draft, so no read starts by itself (focus, reconnect, a second card of the list, the
  // two effects below) while one is open. A conflict on saving still reads the list.
  const editing = useSyncExternalStore(subscribeDrafts, () => openDrafts.has(summary.id), () => false);
  const onEditingChange = useCallback((open: boolean) => countDraft(summary.id, open), [summary.id]);
  const { data, error, isLoading, mutate } = useSWR<AssetListDetail>(
    ['asset-list-detail', summary.project_id, summary.id] as const,
    ([, projectID, listID]: readonly [string, string, string]) => client.getList(projectID, listID),
    { revalidateOnFocus: !editing, revalidateOnReconnect: !editing, revalidateIfStale: !editing },
  );
  // #1430: the runner pauses or finishes a list on its own. When the page's poll shows a run the card does not, the
  // detail is read again; a detail newer than the poll costs one more read and then stays.
  const polled = usePolledListRun(summary.project_id, summary.id, client);
  const polledRun = polled ? JSON.stringify(polled) : '';
  const shownRun = data ? JSON.stringify(data.run ?? null) : '';
  useEffect(() => {
    if (!editing && polledRun && shownRun && polledRun !== shownRun) void mutate();
  }, [editing, mutate, polledRun, shownRun]);
  // #1437: the list may be decided or edited in another tab. A listing that is not older than the detail and differs
  // from it costs one read per listing state; an open draft is left alone until its editing ends.
  const listed = listState(summary);
  const behind = data !== undefined && listState(data) !== listed
    && !(Date.parse(summary.updated_at) < Date.parse(data.updated_at));
  // The page may have come back to the front or online while a draft held that read back. The project panel does not read
  // its listing then, so nothing else says the detail is old, and a decision on it would be refused: the read is made up
  // for when the draft ends. A card that mounts under an open draft (of the other card, or of the one it replaces) skips its
  // first read the same way.
  const heldBack = useRef(editing);
  useEffect(() => {
    if (!editing) return;
    const holdBack = () => { if (document.visibilityState !== 'hidden') heldBack.current = true; };
    window.addEventListener('focus', holdBack);
    window.addEventListener('online', holdBack);
    document.addEventListener('visibilitychange', holdBack);
    return () => {
      window.removeEventListener('focus', holdBack);
      window.removeEventListener('online', holdBack);
      document.removeEventListener('visibilitychange', holdBack);
    };
  }, [editing]);
  useEffect(() => {
    if (editing || !(behind || heldBack.current)) return;
    heldBack.current = false;
    void mutate();
  }, [behind, editing, listed, mutate]);
  if (error && !data) {
    return (
      <div
        className="flex flex-col gap-1.5 rounded-lg border border-destructive/40 p-3 text-xs"
        data-testid="asset-list-load-failed"
      >
        <p className="text-destructive" data-testid="asset-list-load-failed-text">
          {schemaText(schema, 'ui.asset_list.load_failed')}
        </p>
        <button
          type="button"
          className="self-start rounded px-1.5 py-0.5 text-[11px] font-medium underline hover:bg-muted"
          onClick={() => void mutate()}
          data-testid="asset-list-retry"
        >
          {schemaText(schema, 'ui.workspace.model_formats.retry')}
        </button>
      </div>
    );
  }
  if (isLoading || !data) {
    return (
      <div
        aria-hidden
        className="h-16 animate-pulse rounded-lg border border-border bg-muted/40"
        data-testid="asset-list-loading"
      />
    );
  }
  return (
    <AssetListCard
      detail={data}
      schema={schema}
      projectId={summary.project_id}
      client={client}
      variant={variant}
      onEditingChange={onEditingChange}
      onDecided={() => {
        void mutate();
        onDecided?.();
      }}
      onRunChanged={() => {
        void mutate();
        onRunChanged?.();
      }}
      onEdited={(updated) => {
        // The server already returned the stored list: show it without a
        // second read, then let the parent refresh its own listing.
        void mutate(updated, { revalidate: false });
        onEdited?.(updated);
      }}
      onStale={() => {
        // A concurrent edit (409 on a save or a decision) or a status change is
        // re-read; a card with a draft keeps it, and the parent refreshes the
        // summary it listed.
        void mutate();
        onStale?.();
      }}
    />
  );
}