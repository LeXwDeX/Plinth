'use client';

import { useProductSchema } from '@/components/product-schema-provider';
import { NO_CREDITS, type OfferingWire } from '@/lib/agent-offerings';
import { schemaCountMessage, schemaText } from '@/lib/product-schema';
import { unavailableLabel } from '@/lib/unavailable';
import { UnavailableNotice } from '@/components/ui/unavailable-notice';
import { processingStepsCost, stepAmountText, type StepQuote } from '@/lib/workspace/processing-cost';
import { cn } from '@/lib/utils';

export interface ProcessingCostStep {
  capability: string;
  offering: OfferingWire;
  route: unknown;
  blocked?: boolean;
  quote: StepQuote;
}

/**
 * The price at the foot of the 加工 panel (#324, #335). Steps priced in their provider's own unit are
 * listed one by one; the credit-priced steps are totalled below them. Every price is the one of the values
 * in the forms (#1449). Only the steps that can run on the model count in either part.
 */
export function ProcessingCostSummary({ steps }: { steps: readonly ProcessingCostStep[] }) {
  const { schema } = useProductSchema();
  const { native, credits } = processingStepsCost(steps);
  const stepLabel = (capability: string) => schema.capabilities.find((item) => item.id === capability)?.label_cn ?? capability;
  return <>
    {native.length > 0 && <div className="mb-3 text-xs text-muted-foreground" data-testid="processing-cost-native">
      <p className="mb-1 font-medium">{schemaText(schema, 'ui.pricing.totals_heading')}</p>
      {native.map((step) => <p key={step.capability}>{stepLabel(step.capability)}: {stepAmountText(schema, step.offering, step.quote)}</p>)}
    </div>}
    {credits?.kind === 'none' && <p className="mb-3 text-xs" data-testid="processing-cost" data-kind="none">
      <UnavailableNotice label={unavailableLabel(schema, schemaText(schema, 'ui.unavailable.reason.processing.step_unrunnable'))}
        detail={schemaText(schema, 'ui.studio.processing.cost_none')} testId="processing-cost-none" />
    </p>}
    {credits && credits.kind !== 'none' && <p className={cn('mb-3', credits.kind === 'empty' && 'text-xs text-muted-foreground')} data-testid="processing-cost" data-kind={credits.kind}>{credits.kind === 'empty'
      ? schemaText(schema, 'ui.studio.processing.cost_empty')
      : credits.kind === 'unmetered'
          ? `${schemaText(schema, 'ui.workspace.harness.credits')}: ${NO_CREDITS}`
          : credits.kind === 'total'
            ? schemaCountMessage(schema, 'ui.studio.processing.cost_total', credits.credits, { credits: credits.credits })
            : schemaText(schema, credits.kind === 'loading' ? 'ui.common.loading' : 'ui.pricing.unknown')}</p>}
  </>;
}
