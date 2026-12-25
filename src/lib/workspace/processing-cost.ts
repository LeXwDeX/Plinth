import { NO_CREDITS, offeringShowsCredits, type OfferingWire } from '@/lib/agent-offerings';
import { formatNativePrice, parseNativeQuote } from '@/lib/pricing';
import { formatSchemaText, schemaText, type ProductSchema } from '@/lib/product-schema';
import { creditRange } from '@/lib/workspace/processing-inputs';
import type { StepPrice } from '@/lib/workspace/processing-plan';

/**
 * What the server says a step costs with the values now in its form (#1449): the price a plan would freeze. Null when
 * it could not say; undefined while it is asked.
 */
export type StepQuote = StepPrice | null | undefined;

export type ProcessingCostLine =
  | { kind: 'empty' }
  /** Steps are chosen but none of them can run on this model, so nothing is priced (#324). */
  | { kind: 'none' }
  | { kind: 'loading' }
  | { kind: 'unknown' }
  /** Every chosen step's provider bills without credits (credits_metered). */
  | { kind: 'unmetered' }
  | { kind: 'total'; credits: number };

type PricedStep = { offering: OfferingWire; route: unknown; blocked?: boolean; quote: StepQuote };

function stepRuns(step: PricedStep): boolean {
  return step.route !== null && step.route !== undefined && !step.blocked;
}

/**
 * The credit line for the chosen steps (#324). With no step chosen it says to choose one instead of reporting a total
 * of zero. Only a step that can run on the model is priced: one that has no input path (its route is null, e.g.
 * retexture on a model above every service's size limit) or waits on such a step costs nothing. Each step counts at
 * its quote for the values in its form, extras included; one step without a price leaves no total.
 */
export function processingStepsCostLine(steps: readonly PricedStep[]): ProcessingCostLine {
  if (steps.length === 0) return { kind: 'empty' };
  const runnable = steps.filter(stepRuns);
  if (runnable.length === 0) return { kind: 'none' };
  // Only steps whose provider bills in credits (Schema credits_metered) count toward the total.
  const metered = runnable.filter((step) => offeringShowsCredits(step.offering));
  if (metered.length === 0) return { kind: 'unmetered' };
  if (metered.some((step) => step.quote === undefined)) return { kind: 'loading' };
  let credits = 0;
  for (const step of metered) {
    if (step.quote?.estimated_credits === undefined) return { kind: 'unknown' };
    credits += step.quote.estimated_credits;
  }
  return { kind: 'total', credits };
}

/**
 * The processing footer when Offerings of both pricing kinds are chosen (#335): the steps priced in their
 * provider's own unit (`price_mode: native`, e.g. Hyper3D) are listed one by one, and the credit line
 * totals the rest (e.g. Meshy). Both parts count only the steps that can run on the model (#324), so a
 * native step without a route or behind a blocked step is neither listed nor hides the credit total.
 * `credits` is null when steps can run but all of them are native-priced.
 */
export function processingStepsCost<Step extends PricedStep>(steps: readonly Step[]): { native: Step[]; credits: ProcessingCostLine | null } {
  if (steps.length === 0) return { native: [], credits: { kind: 'empty' } };
  const runnable = steps.filter(stepRuns);
  if (runnable.length === 0) return { native: [], credits: { kind: 'none' } };
  const native = runnable.filter((step) => step.offering.price_mode === 'native');
  const others = runnable.filter((step) => step.offering.price_mode !== 'native');
  return { native, credits: others.length > 0 ? processingStepsCostLine(others) : null };
}

/**
 * One Offering's Schema quote in words: the native default estimate, its credits (a range
 * when optional extras can add more), "/" for a provider that does not bill in credits, or
 * that no price is declared. The services of a step that are not chosen say this (#321); the
 * chosen one is priced for the values in its form (`stepAmountText`).
 */
export function offeringQuoteText(schema: ProductSchema, offering: OfferingWire): string {
  if (offering.price_mode === 'native') {
    const quote = parseNativeQuote(offering.default_native_quote);
    const amount = quote ? formatNativePrice(quote.total_amount, quote.unit_label) : null;
    return quote
      ? formatSchemaText(schemaText(schema, 'ui.pricing.default_estimate'), { amount: amount ?? schemaText(schema, 'ui.pricing.unknown') })
      : schemaText(schema, 'ui.pricing.unknown');
  }
  if (!offeringShowsCredits(offering)) return `${schemaText(schema, 'ui.workspace.harness.credits')}: ${NO_CREDITS}`;
  const range = creditRange(offering);
  if (!range) return schemaText(schema, 'ui.workspace.harness.credits_unknown');
  return `${schemaText(schema, 'ui.workspace.harness.credits')}: ${range.high > range.low ? `${range.low}–${range.high}` : range.low}`;
}

/** The amount of a step's quote for the values in its form, alone: the footer and the chosen service name the step beside it. */
export function stepAmountText(schema: ProductSchema, offering: OfferingWire, quote: StepQuote): string {
  if (offering.price_mode !== 'native' && !offeringShowsCredits(offering)) return NO_CREDITS;
  if (quote === undefined) return schemaText(schema, 'ui.common.loading');
  const native = parseNativeQuote(quote?.native_quote);
  const amount = offering.price_mode === 'native'
    ? native && formatNativePrice(native.total_amount, native.unit_label)
    : quote?.estimated_credits?.toString();
  return amount ?? schemaText(schema, 'ui.pricing.unknown');
}

/** The price line of a step in the 加工 panel. */
export function stepQuoteText(schema: ProductSchema, offering: OfferingWire, quote: StepQuote): string {
  return `${schemaText(schema, 'ui.workspace.harness.credits')}: ${stepAmountText(schema, offering, quote)}`;
}
