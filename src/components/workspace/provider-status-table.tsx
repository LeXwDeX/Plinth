'use client';

import { useProductSchema } from '@/components/product-schema-provider';
import { Badge } from '@/components/ui/badge';
import { formatNumber } from '@/lib/i18n/format';
import { activeLocale } from '@/lib/i18n/locale';
import { formatSchemaText } from '@/lib/product-schema';
import type { ProviderState, ProviderStatus } from '@/lib/workspace/provider-status';

const BADGE: Record<ProviderState, 'secondary' | 'destructive' | 'outline'> = {
  normal: 'secondary',
  abnormal: 'destructive',
  unavailable: 'outline',
};

const NUMBER = 'px-0.5 py-1.5 text-right tabular-nums sm:px-2';

/** #1263: the providers' table of the balance popover. */
export function ProviderStatusTable({ status, failed }: { status: ProviderStatus | null; failed: boolean }) {
  const { schema, text } = useProductSchema();
  const label = (key: string) => text(`ui.workspace.provider_status.${key}`);
  const locale = activeLocale(schema);
  return (
    <section aria-label={label('title')} className="mt-1 border-t border-border pt-1 text-xs" data-testid="provider-status">
      <h3 className="px-2 py-1 font-medium text-muted-foreground">{label('title')}</h3>
      {failed || !status ? (
        <p role="status" className="px-2 py-1.5 text-muted-foreground">
          {label(!failed ? 'loading' : status ? 'stale' : 'failed')}
        </p>
      ) : null}
      {status ? (
        <>
          <table className="w-full border-collapse">
            <thead>
              <tr className="text-left text-[11px] text-muted-foreground [&>th]:font-normal">
                <th scope="col" className="whitespace-nowrap px-1 py-1 sm:px-2">{text('ui.workspace.provider_status.column.state')}</th>
                <th scope="col" className="w-full px-0.5 py-1 sm:px-2">{text('ui.workspace.provider_status.column.provider')}</th>
                <th scope="col" className="whitespace-nowrap px-0.5 py-1 text-right sm:px-2">{text('ui.workspace.provider_status.column.queued')}</th>
                <th scope="col" className="whitespace-nowrap px-0.5 py-1 text-right sm:px-2">{text('ui.workspace.provider_status.column.running')}</th>
                <th scope="col" className="whitespace-nowrap px-0.5 py-1 text-right sm:px-2">{text('ui.workspace.provider_status.column.failure_rate')}</th>
              </tr>
            </thead>
            <tbody>
              {status.rows.map((row) => (
                <tr key={row.provider} data-provider={row.provider}>
                  <td className="px-1 py-1.5 sm:px-2"><Badge variant={BADGE[row.state]}>{label(`state.${row.state}`)}</Badge></td>
                  <th scope="row" className="px-0.5 py-1.5 text-left font-normal break-words sm:px-2">{row.name}</th>
                  <td className={NUMBER}>{formatNumber(row.queued, locale)}</td>
                  <td className={NUMBER}>{formatNumber(row.running, locale)}</td>
                  <td className={NUMBER}>{row.failureRate === null
                    ? label('no_rate')
                    : formatNumber(row.failureRate, locale, { style: 'percent', maximumFractionDigits: 1 })}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="px-2 py-1.5 text-[11px] leading-snug text-muted-foreground">
            {formatSchemaText(label('note'), { minutes: formatNumber(status.windowSeconds / 60, locale, { maximumFractionDigits: 1 }) })}
          </p>
        </>
      ) : null}
    </section>
  );
}
