import { schemaCountMessage, schemaMessage, type ProductSchema } from '@/lib/product-schema';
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
