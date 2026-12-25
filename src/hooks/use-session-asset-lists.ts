'use client';

import { useCallback, useEffect, useMemo, useRef } from 'react';
import useSWR from 'swr';

import { useProductSchema } from '@/components/product-schema-provider';
import { assetListClient, type AssetListSummary } from '@/lib/asset-lists/client';

const NO_LISTS: AssetListSummary[] = [];

/**
 * #327: the production lists proposed in one chat session, read from the
 * server so the list card looks the same after a reload or in another session
 * switch. Read again when the window regains focus; an earlier session's
 * answer is never kept on screen after a switch.
 *
 * #1430: the Agent proposes a list during its turn, so the end of the open
 * session's turn (`turnRunning` turns false) reads the lists once. No polling.
 */
export function useSessionAssetLists(sessionId: string | null, turnRunning = false) {
  const { schema } = useProductSchema();
  const client = useMemo(() => assetListClient(schema), [schema]);
  const enabled = Boolean(sessionId && schema.runtime.http.routes.chat_session_asset_lists);
  const { data, error, isLoading, mutate } = useSWR<AssetListSummary[]>(
    enabled ? ['session-asset-lists', sessionId] : null,
    ([, id]: readonly [string, string]) => client.listSessionLists(id),
    { revalidateOnFocus: true, keepPreviousData: false },
  );
  const refresh = useCallback(async () => { await mutate(); }, [mutate]);
  const runningSession = useRef<string | null>(null);
  useEffect(() => {
    const ended = !turnRunning && sessionId !== null && runningSession.current === sessionId;
    runningSession.current = turnRunning ? sessionId : null;
    if (ended) void refresh();
  }, [refresh, sessionId, turnRunning]);
  return {
    lists: enabled ? data ?? NO_LISTS : NO_LISTS,
    loading: enabled && isLoading,
    error: enabled ? error : undefined,
    refresh,
  };
}