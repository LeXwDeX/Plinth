// @vitest-environment jsdom
import React from 'react';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import catalog from '../../../internal/catalog/default_catalog.json';
import type { GenerationParams } from '@/hooks/use-generation-params';
import type { OfferingWire } from '@/lib/agent-offerings';
import { schemaText, type ProductSchema } from '@/lib/product-schema';
import { buildGenerationParams, effectiveOfferingValues, estimateCredits } from '@/lib/workspace/generation-params';
const schema = catalog.application as unknown as ProductSchema;
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema, text: (key: string) => schemaText(schema, key) }) }));
import { ParamsDomainSection } from './params-popover';

afterEach(cleanup);

// #1480: the vendor forbids a transparent background together with consistent editing, so each locks the other.
describe('Qwen-Image 3.5: transparent background and consistent editing', () => {
  const shipped = (catalog.offerings as unknown as OfferingWire[]).find((entry) => entry.id === 'bailian/qwen-image-3.5/image-to-image')!;
  const wire = { ...shipped, available: true };
  const open = (entered: Record<string, unknown>) => {
    cleanup();
    const setValue = vi.fn();
    const model = buildGenerationParams([wire]);
    const values = effectiveOfferingValues(wire, entered);
    const turn = { offering: wire, model, values, estimate: estimateCredits(wire, values), setValue, flush: vi.fn(async () => {}) };
    const params: GenerationParams = { ...turn, domain: 'image', modelName: wire.model_name, ready: true, allowed: true, restrictedReason: '', failed: false, saveError: null, offerings: [wire], selectOffering: vi.fn(), nextTurn: turn,
      parameterStates: Object.fromEntries(Object.entries(entered).map(([name, value]) => [name, { source: 'user' as const, value }])) };
    render(<ParamsDomainSection params={params} hasSession skill={null} />);
    fireEvent.click(screen.getByRole('button', { name: schemaText(schema, 'ui.studio.params.more') }));
    return setValue;
  };
  const locked = () => screen.queryAllByTestId('parameter-locked-value');

  it('locks nothing by default and the other one, with the reason, once either is on', () => {
    open({});
    expect(locked()).toHaveLength(0);
    for (const entered of [{ background: 'transparent' }, { consistent_edit: true }]) {
      open(entered);
      expect(locked()).toHaveLength(1);
      expect(screen.queryAllByTestId('parameter-disabled-reason').length).toBeGreaterThan(0);
    }
  });

  it('leaves a way out when both were set', () => {
    const setValue = open({ background: 'transparent', consistent_edit: true });
    expect(locked()).toHaveLength(2);
    const resets = screen.getAllByTestId('parameter-reset-auto');
    expect(resets).toHaveLength(2);
    resets.forEach((button) => fireEvent.click(button));
    expect(setValue.mock.calls.map(([name, value]) => [name, value])).toEqual([['background', null], ['consistent_edit', null]]);
  });
});
