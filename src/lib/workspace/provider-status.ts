/** #1263: how each generation provider is doing, as the server sums it up for the whole platform. */

export const PROVIDER_STATES = ['normal', 'abnormal', 'unavailable'] as const;
export type ProviderState = (typeof PROVIDER_STATES)[number];

export interface ProviderStatusRow {
  provider: string;
  name: string;
  /** Decided by the server alone; the page only shows it. */
  state: ProviderState;
  queued: number;
  running: number;
  /** A fraction of one; null when no task ended in the window. */
  failureRate: number | null;
}

export interface ProviderStatus {
  windowSeconds: number;
  rows: ProviderStatusRow[];
}

const count = (value: unknown): value is number => typeof value === 'number' && Number.isInteger(value) && value >= 0;

/** Null for an answer that is not a provider status; a row it cannot read is left out. */
export function projectProviderStatus(response: unknown): ProviderStatus | null {
  const body = response as { window_seconds?: unknown; providers?: unknown } | null | undefined;
  if (typeof body?.window_seconds !== 'number' || !Array.isArray(body.providers)) return null;
  const rows: ProviderStatusRow[] = [];
  for (const raw of body.providers as Array<Record<string, unknown> | null>) {
    if (typeof raw?.provider !== 'string' || typeof raw.name !== 'string' || !count(raw.queued) || !count(raw.running)) continue;
    const state = PROVIDER_STATES.find((known) => known === raw.state);
    if (!state) continue;
    rows.push({
      provider: raw.provider,
      name: raw.name,
      state,
      queued: raw.queued,
      running: raw.running,
      failureRate: typeof raw.failure_rate === 'number' && Number.isFinite(raw.failure_rate) ? raw.failure_rate : null,
    });
  }
  return { windowSeconds: body.window_seconds, rows };
}
