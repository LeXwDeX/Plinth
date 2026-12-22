'use client';

import { useEffect, useMemo } from 'react';
import useSWR from 'swr';
import { useProductSchema } from '@/components/product-schema-provider';
import { activeLocale } from '@/lib/i18n/locale';
import { projectProviderStatus, type ProviderStatus } from '@/lib/workspace/provider-status';
import { useAuth } from './use-auth';

const fetcher = async ([route]: readonly [string, string, string]): Promise<unknown> => {
  const response = await fetch(route);
  if (!response.ok) throw new Error(`HTTP ${response.status}`);
  return response.json();
};

/**
 * #1263: the providers' status. Reads at once when `open` turns true, then at the Schema's open interval; at the slower
 * interval while closed. A hidden tab does not read (the page's SWR configuration, src/lib/polling.ts). `declared` is
 * false on a server without the route; then nothing is read.
 */
export function useProviderStatus(open: boolean): { declared: boolean; status: ProviderStatus | null; failed: boolean } {
  const { schema } = useProductSchema();
  const { user } = useAuth();
  const route = schema.runtime.http.routes.provider_status;
  const intervals = schema.provider_status;
  const declared = Boolean(route && intervals);
  const { data, error, mutate } = useSWR<unknown>(
    // The names come in the request's language, so a language change is another reading.
    declared && user?.id ? [route!, user.id, activeLocale(schema)] as const : null,
    fetcher,
    { refreshInterval: (open ? intervals?.open_refresh_milliseconds : intervals?.refresh_milliseconds) ?? 0 },
  );
  useEffect(() => {
    // The hook reports a failure through `error`; the promise must not be left rejected.
    if (open) void mutate().catch(() => undefined);
  }, [open, mutate]);
  const status = useMemo(() => projectProviderStatus(data), [data]);
  return { declared, status, failed: Boolean(error) || (data !== undefined && !status) };
}
