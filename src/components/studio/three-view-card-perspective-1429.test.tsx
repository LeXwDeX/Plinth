// @vitest-environment jsdom

import React from 'react';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { ThreeViewCardView, type ThreeViewCardViewProps } from '@/components/studio/three-view-card';
import { formatSchemaText, type ProductSchema } from '@/lib/product-schema';
import { groupMultiview, parseThreeViews, type MultiviewModel, type ThreeViewGroup } from '@/lib/workspace/three-view';

const schema = defaultCatalog.application as unknown as ProductSchema;
const messages = (defaultCatalog.application as { content: { messages: Record<string, string> } }).content.messages;
const words = (key: string) => messages[`ui.studio.three_view.${key}`];

vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => messages[key] ?? '' }),
}));

afterEach(cleanup);

const LABELS: Record<string, string> = { front: '正面', left: '左侧', back: '背面', right: '右侧', perspective: '透视图' };
const model: MultiviewModel = { modelId: 'rodin', modelName: 'Rodin', views: ['front', 'left', 'back', 'right'].map((value) => ({ value, label: LABELS[value] })), mode: 'marked', firstViewOnly: false, requiredView: 'front', minimumViews: 2, mediaTypes: [] };

/** The group as the server projects it; `overrides` are the slots that differ from a finished three-view. */
function groupWith(overrides: Record<string, Record<string, unknown>> = {}): ThreeViewGroup {
  const slots = Object.keys(LABELS).map((key, index) => {
    const optional = key === 'right' || key === 'perspective';
    return {
      key, label: LABELS[key], optional, requested: !optional, attempt: optional ? 0 : 1,
      sources: key === 'front' ? [] : key === 'perspective' ? ['front', 'left'] : ['front'], display_only: key === 'perspective',
      ...(optional ? { status: 'not_started', startable: true, estimated_credits: 9, credits_metered: true }
        : { status: 'succeeded', task_id: `t${index}`, output_asset_id: `x${index}` }),
      ...overrides[key],
    };
  });
  return parseThreeViews({ items: [{
    run_id: 'run1', label: '三视图', source_asset_id: 'a0', created_at: '2026-12-25T10:00:00Z', complete: slots[1].status === 'succeeded',
    requested_views: slots.filter((slot) => slot.requested).length, slots,
    model_source: { slot: 'front', available: true, task_id: 't0', asset_id: 'x0', note: 'n' },
  }] })[0];
}
const made = { status: 'succeeded', task_id: 't9', output_asset_id: 'x9', requested: true, startable: false };
const card = (group: ThreeViewGroup, props: Partial<ThreeViewCardViewProps> = {}) => render(
  <ThreeViewCardView schema={schema} group={group} busy={null} queued={new Set()} thumbnail={() => ''} onAdvance={() => {}} onView={() => {}}
    onToThreeD={() => true} model={model} onMultiview={() => true} onReplace={() => {}} {...props} />,
);
const inSlot = (key: string, testId: string) => document.querySelector(`[data-slot="${key}"] [data-testid="${testId}"]`);

describe('#1429: the perspective view on the three-view card', () => {
  it('is an add-on with its own words, started by its own button', () => {
    const onAdvance = vi.fn();
    card(groupWith(), { onAdvance });
    const button = inSlot('perspective', 'three-view-start') as HTMLButtonElement;
    expect(button.textContent).toBe('加做透视图（可选，约 9 积分）');
    expect(inSlot('perspective', 'three-view-optional-hint')?.textContent).toBe(words('display_only_hint'));
    expect(inSlot('right', 'three-view-optional-hint')?.textContent).toBe(words('optional_hint'));
    expect(screen.getByTestId('three-view-progress').textContent).toBe(words('complete'));
    fireEvent.click(button);
    expect(onAdvance).toHaveBeenCalledWith(expect.objectContaining({ key: 'perspective' }));
  });

  it('has no button and says which view it waits for until the left view is done', () => {
    card(groupWith({ left: { status: 'running', output_asset_id: '' }, perspective: { startable: false } }));
    expect(inSlot('perspective', 'three-view-start')).toBeNull();
    expect(inSlot('perspective', 'three-view-waiting-source')?.textContent).toBe(formatSchemaText(words('source_wait'), { view: '透视图', views: '左侧' }));
    expect(inSlot('right', 'three-view-start')).not.toBeNull();
    expect(inSlot('right', 'three-view-waiting-source')).toBeNull();
  });

  it('keeps the three-view title and counts itself; only the right view makes a four-view', () => {
    card(groupWith({ perspective: { ...made, status: 'running' } }));
    expect(screen.getByTestId('three-view-card').getAttribute('aria-label')).toBe('三视图');
    expect(screen.getByTestId('three-view-progress').textContent).toBe(formatSchemaText(words('progress'), { done: 3, total: 4 }));
    cleanup();
    card(groupWith({ right: made, perspective: made }));
    expect(screen.getByTestId('three-view-card').getAttribute('aria-label')).toBe(words('title_four'));
    expect(screen.getByTestId('three-view-progress').textContent).toBe(words('complete'));
  });

  it('is not among the views a 3D step uses', () => {
    const group = groupWith({ perspective: made });
    expect(groupMultiview(group, model).request.views.map((view) => view.view)).toEqual(['front', 'left', 'back']);
    const early = groupWith({ left: { status: 'failed' }, back: { status: 'not_started' }, perspective: made });
    expect(groupMultiview(early, model).ready).toBe(false);
    card(group);
    expect(screen.getByTestId('three-view-multiview-views').textContent).not.toContain('透视图');
  });

  it('says that replacing the left view leaves the perspective view made from the old one', () => {
    card(groupWith({ perspective: made }));
    expect(inSlot('left', 'three-view-replace')?.getAttribute('aria-description')).toBe(formatSchemaText(words('replace_source_hint'), { view: '左侧', dependents: '透视图' }));
    expect(inSlot('back', 'three-view-replace')?.getAttribute('aria-description')).toBe(words('replace_hint'));
    cleanup();
    card(groupWith());
    expect(inSlot('left', 'three-view-replace')?.getAttribute('aria-description')).toBe(words('replace_hint'));
  });
});
