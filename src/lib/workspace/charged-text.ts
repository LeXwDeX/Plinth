import { schemaCountMessage, schemaMessage, schemaText, type ProductSchema } from '@/lib/product-schema';
import { formatPriceTotal, type PriceTotal } from '@/lib/pricing';

/** What a failed delivery already cost: the supplier's own unit, or the credits of a task frozen before it (#1081). */
export interface FailedDeliveryCharge {
  chargedCredits?: number;
  chargedAmount?: PriceTotal | null;
}

/** Whether the failed delivery was charged. This, never whether a text exists, decides that a retry charges again. */
export function wasCharged(charge: FailedDeliveryCharge): boolean {
  return Boolean(charge.chargedAmount) || (charge.chargedCredits ?? 0) > 0;
}

/**
 * The Schema text naming that charge, '' when nothing was charged. `key` takes {credits}; its `_native` form
 * takes {amount}, the exact amount with its unit.
 */
export function chargedText(schema: ProductSchema, key: string, charge: FailedDeliveryCharge): string {
  const amount = charge.chargedAmount ? formatPriceTotal(charge.chargedAmount) : null;
  if (amount !== null) return schemaMessage(schema, `${key}_native`, { amount });
  const credits = charge.chargedCredits ?? 0;
  return credits > 0 ? schemaCountMessage(schema, key, credits, { credits }) : '';
}

/** An earlier conversion that did not deliver its format, and what the server knows about its charge (#1398). */
export interface EarlierRun extends FailedDeliveryCharge {
  canceled: boolean;
  /** `charged` names its price below; `possible` names none; '' when nothing was charged. */
  charge: 'charged' | 'possible' | '';
}

const FORMATS = 'ui.workspace.model_formats.';

/** The Schema text of what that run cost or may have cost, '' when nothing: a plain note, or the hint beside a retry. */
export function earlierRunText(schema: ProductSchema, run: EarlierRun | null | undefined, form: 'note' | 'retry_hint'): string {
  if (!run || run.charge === '') return '';
  if (run.charge === 'possible') {
    const key = run.canceled ? 'canceled_possible' : 'possible';
    return schemaText(schema, form === 'note' ? `${FORMATS}${key}_note` : `${FORMATS}retry_${key}_hint`);
  }
  const key = run.canceled ? 'canceled' : 'charged';
  return chargedText(schema, form === 'note' ? `${FORMATS}${key}_note` : `${FORMATS}retry_${key}_hint`, run);
}

/** The strongest charge among the runs an action repeats. */
export function repeatedCharge(runs: ReadonlyArray<EarlierRun | null | undefined>): EarlierRun['charge'] {
  if (runs.some((run) => run?.charge === 'charged')) return 'charged';
  return runs.some((run) => run?.charge === 'possible') ? 'possible' : '';
}

/** A button's words with 再次计费 or 可能再次计费 after them, when that is what clicking does. */
export function chargeAgainLabel(schema: ProductSchema, action: string, charge: EarlierRun['charge']): string {
  return (charge && schemaMessage(schema, `${FORMATS}action_${charge}`, { action })) || action;
}
