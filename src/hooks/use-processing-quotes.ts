'use client';

import useSWR from 'swr';

import { useProductSchema } from '@/components/product-schema-provider';
import type { OfferingWire } from '@/lib/agent-offerings';
import type { StepQuote } from '@/lib/workspace/processing-cost';

/** How long the price may take before it counts as unknown and no longer holds the confirm button back. */
const QUOTE_TIMEOUT_MS = 5000;

/** The form values a price can depend on: whether a file or a text is given, not the file or the words (they stay in the page). */
function quoteInput(offering: OfferingWire, input: Record<string, unknown>): Record<string, unknown> {
  const types = new Map(offering.parameters.map((parameter) => [parameter.name, parameter.options?.length ? '' : parameter.type]));
  return Object.fromEntries(Object.entries(input).map(([name, value]) => {
    const type = types.get(name);
    if (type === 'asset-array' && Array.isArray(value)) return [name, value.map(() => type)];
    return [name, value && (type === 'asset' || type === 'asset-array' || type === 'text') ? type : value];
  }));
}

/**
 * What each step costs with the values now in its form (#1449), asked of the server: it answers by the rule a plan of
 * these steps is priced with, the session purpose included, so the panel does no pricing of its own. An answer
 * belongs to exactly these values; for others the price is being read (undefined) until the server has said. When it
 * cannot say, the price is unknown (null), never the Offering's default estimate.
 */
export function useProcessingQuotes(
  sessionId: string | null, steps: readonly { offering: OfferingWire; input: Record<string, unknown> }[], purposeValues: unknown,
): StepQuote[] {
  const { schema } = useProductSchema();
  const body = JSON.stringify({ session_id: sessionId, steps: steps.map(({ offering, input }) => ({
    offering_id: offering.id, expected_offering_revision: offering.revision, input: quoteInput(offering, input) })) });
  const enabled = Boolean(sessionId && steps.length > 0);
  const { data, error } = useSWR<{ quotes?: StepQuote[] }>(
    // The purpose is not sent: the server reads it. It is in the key, so another purpose asks again.
    enabled ? ['processing-quotes', body, JSON.stringify(purposeValues)] : null,
    async () => {
      const response = await fetch(`${schema.runtime.http.routes.processing_plans}/quote`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body, signal: AbortSignal.timeout(QUOTE_TIMEOUT_MS) });
      if (!response.ok) throw new Error(`quote ${response.status}`);
      return await response.json() as { quotes?: StepQuote[] };
    }, { revalidateOnFocus: false });
  return steps.map((_, index) => (enabled && !data && !error ? undefined : (enabled && data?.quotes?.[index]) || null));
}
