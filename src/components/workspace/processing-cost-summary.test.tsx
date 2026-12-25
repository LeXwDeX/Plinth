import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { OfferingWire } from '@/lib/agent-offerings';
import { ProcessingCostSummary } from './processing-cost-summary';

const messages = defaultCatalog.application.content.messages;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application }) }));

const label = (id: string) => defaultCatalog.application.capabilities.find((item) => item.id === id)!.label_cn;
const quote = { version: 1, unit: 'hyper3d.credits', unit_label: 'Hyper3D credits', base_amount: '2', extra_amount: '0', total_amount: '2' };
const hyper3dTexture = { id: 'hyper3d/texture/local-model', capability: 'retexture', available: true, price_mode: 'native', default_native_quote: quote } as unknown as OfferingWire;
const bang = { id: 'hyper3d/bang/local-model', capability: 'mesh-segmentation', available: true, price_mode: 'native', default_native_quote: { ...quote, base_amount: '0.5', total_amount: '0.5' } } as unknown as OfferingWire;
const meshyRemesh = { id: 'meshy/processing/remesh', capability: 'remesh', available: true, credits_metered: true, estimated_credits: 5 } as unknown as OfferingWire;
const meshyRigging = { id: 'meshy/processing/rigging', capability: 'rigging', available: true, credits_metered: true, estimated_credits: 5, maximum_estimated_credits: 15 } as unknown as OfferingWire;
const runs = { kind: 'task' };
const native = (total: string) => ({ native_quote: { ...quote, version: 1 as const, base_amount: total, total_amount: total } });
const render = (steps: Parameters<typeof ProcessingCostSummary>[0]['steps']) => renderToStaticMarkup(<ProcessingCostSummary steps={steps} />)
  .replace(/<!-- -->/g, '');

// #335: Meshy and Hyper3D chosen together. A step priced in its provider's own unit used to replace the
// credit total, and steps that cannot run were listed among the native estimates.
describe('ProcessingCostSummary (#335)', () => {
  it('shows the Hyper3D estimate and the Meshy credit total together', () => {
    const html = render([{ capability: 'retexture', offering: hyper3dTexture, route: runs, quote: native('2') }, { capability: 'remesh', offering: meshyRemesh, route: runs, quote: { estimated_credits: 5 } }]);
    expect(html).toContain('data-testid="processing-cost-native"');
    expect(html).toContain(messages['ui.pricing.totals_heading']);
    expect(html).toContain(`${label('retexture')}: 2 Hyper3D credits`);
    expect(html).not.toContain(`${label('remesh')}: `);
    expect(html).toMatch(/data-testid="processing-cost" data-kind="total"/);
    expect(html).toContain(messages['ui.studio.processing.cost_total'].replace('{credits}', '5'));
  });

  it('shows the credit price of the chosen extras, not a range, beside the native prices', () => {
    const html = render([{ capability: 'mesh-segmentation', offering: bang, route: runs, quote: native('0.5') }, { capability: 'rigging', offering: meshyRigging, route: runs, quote: { estimated_credits: 15 } }]);
    expect(html).toContain(`${label('mesh-segmentation')}: 0.5 Hyper3D credits`);
    expect(html).toContain(messages['ui.studio.processing.cost_total'].replace('{credits}', '15'));
  });

  it('lists no native estimate for a step that cannot run, and totals the rest', () => {
    const html = render([
      { capability: 'retexture', offering: hyper3dTexture, route: null, quote: native('2') },
      { capability: 'mesh-segmentation', offering: bang, route: null, quote: native('0.5'), blocked: true },
      { capability: 'remesh', offering: meshyRemesh, route: runs, quote: { estimated_credits: 5 } },
    ]);
    expect(html).not.toContain('data-testid="processing-cost-native"');
    expect(html).not.toContain(label('retexture'));
    expect(html).toContain(messages['ui.studio.processing.cost_total'].replace('{credits}', '5'));
  });

  it('says nothing is priced when no chosen step can run, even a native one', () => {
    const html = render([{ capability: 'retexture', offering: hyper3dTexture, route: null, quote: native('2') }, { capability: 'remesh', offering: meshyRemesh, route: null, quote: { estimated_credits: 5 } }]);
    expect(html).not.toContain('data-testid="processing-cost-native"');
    expect(html).toMatch(/data-testid="processing-cost" data-kind="none"/);
    expect(html).toContain(messages['ui.studio.processing.cost_none']);
    // The state is the shared notice (#94): icon and a few words inline, the full sentence in the hint.
    expect(html).toContain('data-testid="unavailable-icon"');
    expect(html).toContain('无法使用，所选步骤无法执行');
  });

  it('shows no unavailable notice while some chosen step can run', () => {
    const html = render([{ capability: 'remesh', offering: meshyRemesh, route: runs, quote: { estimated_credits: 5 } }]);
    expect(html).not.toContain('unavailable-icon');
  });

  it('shows only the native estimates when every step that can run is native-priced', () => {
    const html = render([{ capability: 'retexture', offering: hyper3dTexture, route: runs, quote: native('2') }]);
    expect(html).toContain(`${label('retexture')}: 2 Hyper3D credits`);
    expect(html).not.toContain('data-testid="processing-cost"');
  });

  it('asks for a step when none is chosen', () => {
    expect(render([])).toContain(messages['ui.studio.processing.cost_empty']);
  });

  it('is the only price the 加工 panel footer shows', async () => {
    const { readFileSync } = await import('node:fs');
    const panel = readFileSync(new URL('./model-processing-panel.tsx', import.meta.url), 'utf8');
    const footer = panel.slice(panel.indexOf('<footer'), panel.indexOf('</footer>'));
    expect(footer).toContain('<ProcessingCostSummary steps={pricedSteps} />');
    expect(footer).not.toContain('price_mode');
    expect(footer).not.toContain('processing-cost');
  });
});
