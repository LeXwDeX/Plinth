import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { ThreeViewCardView } from '@/components/studio/three-view-card';
import type { ProductSchema } from '@/lib/product-schema';
import { groupIsActive, parseThreeViews, type ThreeViewGroup } from '@/lib/workspace/three-view';

const schema = defaultCatalog.application as unknown as ProductSchema;
const messages = (defaultCatalog.application as { content: { messages: Record<string, string> } }).content.messages;

vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => messages[key] ?? '' }),
}));

type SlotWire = { native_quote?: unknown; price_mode?: string; price_source?: string; credits_metered?: boolean; status: string; attempt?: number; startable?: boolean; retryable?: boolean; retry_may_charge_again?: boolean; task_id?: string; output_asset_id?: string; refetch?: string; refetch_task_id?: string; refetched_asset_id?: string };

// #808: the server says which views are asked for and how many; these builders play the server (the optional right view
// counts once it is starting, running, finished or refused by the check).
const asked = (optional: boolean, status: string) => !optional || ['starting', 'running', 'succeeded', 'rejected'].includes(status);

const group = (slots: SlotWire[], extra: Record<string, unknown> = {}): ThreeViewGroup => parseThreeViews({ items: [{
  run_id: 'run1', label: '三视图', source_asset_id: 'a0', created_at: '2026-10-08T10:00:00Z', complete: slots.every((slot) => slot.status === 'succeeded'),
  requested_views: slots.length,
  slots: slots.map((slot, index) => ({ key: ['front', 'side', 'back'][index], label: ['正面', '侧面', '背面'][index], requested: true, attempt: 1, startable: false, retryable: false, ...slot })),
  model_source: { slot: 'front', available: slots[0].status === 'succeeded', task_id: 't1', asset_id: 'x1', note: '用三视图做 3D 模型时只使用正面图。' },
  ...extra,
}] })[0];

const render = (value: ThreeViewGroup, busy: string | null = null, queued: ReadonlySet<string> = new Set()) => renderToStaticMarkup(
  <ThreeViewCardView schema={schema} group={value} busy={busy} queued={queued} thumbnail={(slot) => (slot.outputAssetId ? `/api/v1/tasks/${slot.taskId}/assets/${slot.outputAssetId}` : '')} onAdvance={() => {}} onView={() => {}} onToThreeD={() => {}} />,
);

const slotHtml = (html: string, key: string) => {
  const start = html.indexOf(`data-slot="${key}"`);
  return html.slice(start, html.indexOf('</li>', start));
};

/** The opening tag of the button with this test id (a disabled attribute, not the disabled: utility classes). */
const buttonTag = (html: string, id: string) => html.match(new RegExp(`<button[^>]*data-testid="${id}"[^>]*>`))?.[0] ?? '';
const isDisabled = (tag: string) => / disabled(=""| )/.test(tag);

describe('three-view card', () => {
  it('#1421: offers no paid retry while, or after, the picture is fetched for free, and the fetched picture once it is there', () => {
    const value = group([
      { status: 'failed', task_id: 't1', refetch: 'running', refetch_task_id: 'r1' },
      { status: 'failed', task_id: 't2', refetch: 'delivered', refetch_task_id: 'r2', refetched_asset_id: 'x2' },
      { status: 'failed', task_id: 't3', retryable: true },
    ]);
    expect(groupIsActive(value)).toBe(true);
    const html = renderToStaticMarkup(
      <ThreeViewCardView schema={schema} group={value} busy={null} thumbnail={() => ''} onAdvance={() => {}} onView={() => {}} onToThreeD={() => {}} onReplace={() => {}} onUseRefetched={() => {}} />,
    );
    const [running, delivered, plain] = ['front', 'side', 'back'].map((key) => slotHtml(html, key));
    for (const held of [running, delivered]) {
      expect(held).not.toContain('data-testid="three-view-retry"');
      expect(held).not.toContain('three-view-no-retry');
      expect(held).toContain('data-testid="three-view-replace"');
    }
    expect(running).toContain(messages['ui.workspace.processing.plan_retry_refetching']);
    expect(running).not.toContain('three-view-use-refetched');
    expect(delivered).toContain(messages['ui.studio.three_view.refetch_delivered']);
    expect(delivered).toContain('data-testid="three-view-use-refetched"');
    expect(plain).toContain('data-testid="three-view-retry"');
    expect(plain).not.toContain('three-view-refetch-note');
  });

  it('shows three slots, each with its own status', () => {
    const html = render(group([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'not_started', startable: true },
      { status: 'not_started', startable: true },
    ]));
    expect(html.match(/data-testid="three-view-slot"/g)).toHaveLength(3);
    expect(html).toContain('三视图');
    expect(html).toContain(messages['ui.studio.three_view.status.succeeded']);
    expect(html).toContain(messages['ui.studio.three_view.status.not_started']);
    expect(html).toContain('已完成 1 / 3');
    expect(html).toContain('/api/v1/tasks/t1/assets/x1');
  });

  it('offers "continue" only on views the server says can start, and "view" on the finished one', () => {
    const html = render(group([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'not_started', startable: true },
      { status: 'running', task_id: 't3' },
    ]));
    expect(slotHtml(html, 'front')).toContain('data-testid="three-view-open"');
    expect(slotHtml(html, 'front')).not.toContain('three-view-start');
    expect(slotHtml(html, 'side')).toContain('data-testid="three-view-start"');
    expect(slotHtml(html, 'side')).toContain('继续生成');
    expect(slotHtml(html, 'back')).not.toContain('three-view-start');
    expect(slotHtml(html, 'back')).not.toContain('three-view-retry');
    expect(slotHtml(html, 'back')).toContain(messages['ui.studio.three_view.status.running']);
  });

  it('#1212: says a retry may charge again only when the server says the failed attempt may have been charged', () => {
    const html = render(group([
      { status: 'failed', retryable: true, retry_may_charge_again: true, task_id: 't1' },
      { status: 'failed', retryable: true, task_id: 't2' },
      { status: 'failed', retryable: false, retry_may_charge_again: true, task_id: 't3' },
    ]));
    expect(slotHtml(html, 'front')).toContain(messages['ui.workspace.tasks.retry_vendor_note']);
    expect(slotHtml(html, 'front')).toContain('data-testid="three-view-retry"');
    expect(slotHtml(html, 'side')).not.toContain('three-view-retry-vendor-note');
    expect(slotHtml(html, 'back')).not.toContain('three-view-retry-vendor-note');
  });

  it('offers retry on a failed view that may be retried and shows the attempt', () => {
    const html = render(group([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'failed', attempt: 2, retryable: true, task_id: 't2' },
      { status: 'failed', attempt: 1, retryable: false, task_id: 't3' },
    ]));
    expect(slotHtml(html, 'side')).toContain('data-testid="three-view-retry"');
    expect(slotHtml(html, 'side')).toContain('重试');
    expect(slotHtml(html, 'side')).toContain('第 2 次');
    expect(slotHtml(html, 'back')).not.toContain('three-view-retry');
    expect(slotHtml(html, 'back')).toContain('data-testid="three-view-no-retry"');
    expect(slotHtml(html, 'front')).not.toContain('three-view-attempt');
  });

  it('retries a denied or canceled view and says a view is waiting for approval', () => {
    const html = render(group([
      { status: 'denied', retryable: true },
      { status: 'canceled', retryable: true },
      { status: 'awaiting_approval' },
    ]));
    expect(slotHtml(html, 'front')).toContain('three-view-retry');
    expect(slotHtml(html, 'side')).toContain('three-view-retry');
    expect(slotHtml(html, 'back')).toContain(messages['ui.studio.three_view.waiting_approval']);
    expect(slotHtml(html, 'back')).not.toContain('<button');
  });

  // #905: a view the turn left unstarted shows 「继续生成」 on the card (the person's own click is the start), and the one-line
  // recharge reminder shows only when the server says the #294 guard would have held the Agent's own start.
  it('shows the continue button on views a finished turn left unstarted, with the recharge reminder only when flagged', () => {
    const slots = [
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'not_started', startable: true },
      { status: 'not_started', startable: true },
    ];
    const plain = render(group(slots));
    expect(slotHtml(plain, 'side')).toContain('data-testid="three-view-start"');
    expect(slotHtml(plain, 'side')).toContain('继续生成');
    expect(plain).not.toContain('three-view-recharge-hint');
    const flagged = render(group(slots, { recharge_hint: true }));
    expect(flagged).toContain('data-testid="three-view-recharge-hint"');
    expect(flagged).toContain(messages['ui.studio.three_view.recharge_hint']);
    const unconfirmed = render(group(slots, { recharge_hint: true, recharge_unconfirmed: true }));
    expect(messages['ui.studio.three_view.recharge_unconfirmed_hint']).toContain('可能');
    expect(unconfirmed).toContain(messages['ui.studio.three_view.recharge_unconfirmed_hint']);
    expect(unconfirmed).not.toContain(messages['ui.studio.three_view.recharge_hint']);
    const nothingToStart = render(group([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'running', task_id: 't2' },
      { status: 'running', task_id: 't3' },
    ], { recharge_hint: true }));
    expect(nothingToStart).not.toContain('three-view-recharge-hint');
  });

  // #976: a rejected view the continuation left for the person keeps its picture and 「重试」; the person's retry is not
  // held by the #294 guard either, so the recharge reminder shows next to it when flagged.
  it('shows the recharge reminder for the retry of a rejected view when flagged', () => {
    const slots = [
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
      { status: 'rejected', task_id: 't3', output_asset_id: 'x3', retryable: true },
    ];
    expect(render(group(slots))).not.toContain('three-view-recharge-hint');
    const flagged = render(group(slots, { recharge_hint: true }));
    expect(slotHtml(flagged, 'back')).toContain('data-testid="three-view-retry"');
    expect(flagged).toContain('data-testid="three-view-recharge-hint"');
  });

  // #978: the reminder follows every view the person can act on, not only a start or a rejected retry: the retry of a
  // failed or canceled view spends again too.
  it('shows the recharge reminder for the retry of a failed or canceled view when flagged', () => {
    for (const status of ['failed', 'canceled', 'denied']) {
      const slots = [
        { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
        { status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
        { status, task_id: status === 'denied' ? '' : 't3', retryable: true },
      ];
      expect(render(group(slots))).not.toContain('three-view-recharge-hint');
      const flagged = render(group(slots, { recharge_hint: true }));
      expect(slotHtml(flagged, 'back')).toContain('data-testid="three-view-retry"');
      expect(flagged).toContain('data-testid="three-view-recharge-hint"');
    }
  });

  it('disables every button while one request is in flight', () => {
    const html = render(group([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'not_started', startable: true },
      { status: 'not_started', startable: true },
    ]), 'run1:side');
    expect(isDisabled(buttonTag(slotHtml(html, 'side'), 'three-view-start'))).toBe(true);
    expect(isDisabled(buttonTag(slotHtml(html, 'back'), 'three-view-start'))).toBe(true);
  });

  it('says only the front view is used for 3D and enables 3D once the front view is done', () => {
    const waiting = render(group([{ status: 'running', task_id: 't1' }, { status: 'not_started' }, { status: 'not_started' }]));
    expect(waiting).toContain('用三视图做 3D 模型时只使用正面图。');
    expect(waiting).toContain(messages['ui.studio.three_view.to_3d_wait']);
    // #94: icon plus "无法使用，<短原因>"; the full sentence is the hover detail only.
    expect(waiting).toContain('data-testid="unavailable-icon"');
    expect(waiting).toContain(`data-testid="unavailable-label">无法使用，${messages['ui.unavailable.reason.three_view.front_wait']}<`);
    expect(waiting).toContain(`data-testid="unavailable-detail">${messages['ui.studio.three_view.to_3d_wait']}<`);
    expect(isDisabled(buttonTag(waiting, 'three-view-to-3d'))).toBe(true);
    const ready = render(group([{ status: 'succeeded', task_id: 't1', output_asset_id: 'x1' }, { status: 'not_started' }, { status: 'not_started' }]));
    expect(ready).not.toContain(messages['ui.studio.three_view.to_3d_wait']);
    expect(ready).not.toContain('three-view-to-3d-wait');
    expect(isDisabled(buttonTag(ready, 'three-view-to-3d'))).toBe(false);
  });

  it('marks a finished group complete', () => {
    const html = render(group([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
      { status: 'succeeded', task_id: 't3', output_asset_id: 'x3' },
    ]));
    expect(html).toContain('data-complete="true"');
    expect(html).toContain(messages['ui.studio.three_view.complete']);
  });
});

it('shows native start/retry prices and keeps unknown native prices disabled',()=>{
 const quote={version:1,unit:'vendor.credit',unit_label:'Vendor credits',base_amount:'0.5',extra_amount:'0',total_amount:'0.5'};
 const html=render(group([{status:'not_started',startable:true,credits_metered:true,native_quote:quote,price_source:'default'},{status:'failed',retryable:true,task_id:'t',credits_metered:true,native_quote:{...quote,base_amount:'1',total_amount:'1'},price_source:'frozen'},{status:'not_started',startable:true,credits_metered:true,price_mode:'native',native_quote:null}]));
 expect(slotHtml(html,'front')).toContain('默认估算：0.5 Vendor credits');
 expect(slotHtml(html,'side')).toContain('已冻结估算：1 Vendor credits');
 expect(slotHtml(html,'back')).toContain('报价未知');
 expect(isDisabled(buttonTag(slotHtml(html,'back'),'three-view-start'))).toBe(true);
});

describe('three-view card queue', () => {
  it('shows the queued line on a queued slot and keeps its button from being clicked again', () => {
    const html = render(group([
      { status: 'not_started', startable: true },
      { status: 'not_started', startable: true },
      { status: 'not_started', startable: true },
    ]), null, new Set(['run1:front']));
    expect(slotHtml(html, 'front')).toContain(messages['ui.studio.three_view.queued']);
    expect(isDisabled(buttonTag(slotHtml(html, 'front'), 'three-view-start'))).toBe(true);
    expect(slotHtml(html, 'side')).not.toContain(messages['ui.studio.three_view.queued']);
    expect(isDisabled(buttonTag(slotHtml(html, 'side'), 'three-view-start'))).toBe(false);
  });
});

// #65: the views follow the multiview model's view keys; the card makes one model from the finished views.
describe('three-view card with a multiview model', () => {
  const model = { modelId: 'mv-model', modelName: 'MV', views: [
    { value: 'front', label: '正面' }, { value: 'left', label: '左侧' }, { value: 'back', label: '背面' }, { value: 'right', label: '右侧' },
  ], mode: 'labelled' as const, firstViewOnly: false, requiredView: 'front', minimumViews: 2, mediaTypes: ['image/png', 'image/jpeg'] };
  const four = (slots: (SlotWire & { replaced?: boolean })[]): ThreeViewGroup => parseThreeViews({ items: [{
    run_id: 'run1', label: '三视图', source_asset_id: 'a0', created_at: '2026-11-03T10:00:00Z', complete: false,
    requested_views: slots.filter((slot, index) => asked(index === 3, slot.status)).length,
    slots: slots.map((slot, index) => ({ key: ['front', 'left', 'back', 'right'][index], label: ['正面', '左侧', '背面', '右侧'][index],
      optional: index === 3, requested: asked(index === 3, slot.status), attempt: 0, startable: false, retryable: false, ...slot })),
    model_source: { slot: 'front', available: slots[0].status === 'succeeded', task_id: 't1', asset_id: 'x1', note: 'n' },
  }] })[0];
  const renderFour = (value: ThreeViewGroup, busy: string | null = null) => renderToStaticMarkup(
    <ThreeViewCardView schema={schema} group={value} busy={busy} queued={new Set()} thumbnail={() => ''} onAdvance={() => {}} onView={() => {}}
      onToThreeD={() => {}} model={model} onMultiview={() => {}} onStartRemaining={() => {}} onReplace={() => {}} />,
  );

  // #670: one credit reads in the singular in English.
  it('prices one remaining credit in the singular', () => {
    const en = (defaultCatalog.application as unknown as { localization: { bundles: { en: { messages: Record<string, string> } } } }).localization.bundles.en.messages;
    const english = {
      ...schema,
      content: { ...schema.content, messages: { ...messages, ...en } },
      localization: { ...schema.localization, active_locale: 'en', default_locale: 'en' },
    } as ProductSchema;
    const html = renderToStaticMarkup(
      <ThreeViewCardView schema={english} group={four([
        { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
        { status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
        { status: 'not_started', startable: true, estimated_credits: 1, credits_metered: true } as SlotWire,
        { status: 'not_started', startable: true },
      ])} busy={null} queued={new Set()} thumbnail={() => ''} onAdvance={() => {}} onView={() => {}}
        onToThreeD={() => {}} model={model} onMultiview={() => {}} onStartRemaining={() => {}} onReplace={() => {}} />,
    );
    expect(html).toContain('Generate remaining views (about 1 credit)');
  });

  it('enables 用三视图生成 3D only with the front view and one more view, and names the views it uses', () => {
    const onlyFront = renderFour(four([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'not_started', startable: true, estimated_credits: 4, credits_metered: true } as SlotWire,
      { status: 'not_started', startable: true, estimated_credits: 4, credits_metered: true } as SlotWire,
      { status: 'not_started', startable: true },
    ]));
    expect(isDisabled(buttonTag(onlyFront, 'three-view-multiview'))).toBe(true);
    expect(onlyFront).toContain(`data-testid="unavailable-detail">${messages['ui.studio.three_view.multiview_wait']}<`);
    expect(onlyFront).toContain(`无法使用，${messages['ui.unavailable.reason.three_view.multiview_wait']}`);
    // The front view alone still converts.
    expect(isDisabled(buttonTag(onlyFront, 'three-view-to-3d'))).toBe(false);
    expect(onlyFront).toContain(messages['ui.studio.three_view.to_3d_front_only']);
    // The remaining required views (not the optional right one) start together, priced as the sum.
    expect(onlyFront).toContain('生成剩余视图（约 8 积分）');
    expect(onlyFront).toContain(messages['ui.studio.three_view.optional']);

    const ready = renderFour(four([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'running', task_id: 't2' },
      { status: 'succeeded', output_asset_id: 'up3', replaced: true } as SlotWire,
      { status: 'not_started', startable: true },
    ]));
    expect(isDisabled(buttonTag(ready, 'three-view-multiview'))).toBe(false);
    expect(ready).toContain('用三视图生成 3D（MV）');
    expect(ready).toContain('将使用：正面 / 背面');
    expect(ready).not.toContain('data-testid="three-view-start-remaining"');
    expect(slotHtml(ready, 'back')).toContain(messages['ui.studio.three_view.replaced']);

    const noFront = renderFour(four([
      { status: 'failed', task_id: 't1', retryable: true },
      { status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
      { status: 'succeeded', task_id: 't3', output_asset_id: 'x3' },
      { status: 'not_started', startable: true },
    ]));
    expect(isDisabled(buttonTag(noFront, 'three-view-multiview'))).toBe(true);
  });

  // #752: an ordered model (Meshy 7.5 multiview, min 1) runs once the front view is done, while the others still run;
  // it uses only the finished views, and without the front it says only the front is missing (its own Schema text).
  it('enables 用三视图生成 3D for an ordered model as soon as the front view is done', () => {
    const meshy = { ...model, modelId: 'meshy-7.5-multiview', modelName: 'Meshy 7.5 多视图', mode: 'ordered' as const, firstViewOnly: true, minimumViews: 1 };
    const renderMeshy = (value: ThreeViewGroup) => renderToStaticMarkup(
      <ThreeViewCardView schema={schema} group={value} busy={null} queued={new Set()} thumbnail={() => ''} onAdvance={() => {}} onView={() => {}}
        onToThreeD={() => {}} model={meshy} onMultiview={() => {}} onStartRemaining={() => {}} onReplace={() => {}} />,
    );
    const frontOnly = renderMeshy(four([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'running', task_id: 't2' },
      { status: 'not_started', startable: true },
      { status: 'not_started', startable: true },
    ]));
    expect(isDisabled(buttonTag(frontOnly, 'three-view-multiview'))).toBe(false);
    expect(frontOnly).toContain('用三视图生成 3D（Meshy 7.5 多视图）');
    expect(frontOnly).toContain('将使用：正面<');

    const noFront = renderMeshy(four([
      { status: 'running', task_id: 't1' },
      { status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
      { status: 'succeeded', task_id: 't3', output_asset_id: 'x3' },
      { status: 'not_started', startable: true },
    ]));
    expect(isDisabled(buttonTag(noFront, 'three-view-multiview'))).toBe(true);
    expect(messages['ui.studio.three_view.multiview_wait_ordered']).toBeTruthy();
    expect(noFront).toContain(`data-testid="unavailable-detail">${messages['ui.studio.three_view.multiview_wait_ordered']}<`);
    expect(noFront).toContain(`无法使用，${messages['ui.unavailable.reason.three_view.multiview_wait_ordered']}`);
    expect(noFront).not.toContain(messages['ui.studio.three_view.multiview_wait']);

    // #796 review: an ordered model whose front is done but whose finished views are fewer than its min_items waits
    // for more views, not for the front: the general line.
    const strict = { ...meshy, minimumViews: 2 };
    const fewViews = renderToStaticMarkup(
      <ThreeViewCardView schema={schema} group={four([
        { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
        { status: 'running', task_id: 't2' },
        { status: 'not_started', startable: true },
        { status: 'not_started', startable: true },
      ])} busy={null} queued={new Set()} thumbnail={() => ''} onAdvance={() => {}} onView={() => {}}
        onToThreeD={() => {}} model={strict} onMultiview={() => {}} onStartRemaining={() => {}} onReplace={() => {}} />,
    );
    expect(isDisabled(buttonTag(fewViews, 'three-view-multiview'))).toBe(true);
    expect(fewViews).toContain(`data-testid="unavailable-detail">${messages['ui.studio.three_view.multiview_wait']}<`);
    expect(fewViews).toContain(`无法使用，${messages['ui.unavailable.reason.three_view.multiview_wait']}`);
    expect(fewViews).not.toContain(messages['ui.studio.three_view.multiview_wait_ordered']);

    // A Schema without the ordered lines falls back to the general ones.
    const bare = { ...schema, content: { ...schema.content, messages: { ...messages } } };
    delete bare.content.messages['ui.studio.three_view.multiview_wait_ordered'];
    delete bare.content.messages['ui.unavailable.reason.three_view.multiview_wait_ordered'];
    const fallback = renderToStaticMarkup(
      <ThreeViewCardView schema={bare} group={four([
        { status: 'running', task_id: 't1' },
        { status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
        { status: 'not_started', startable: true },
        { status: 'not_started', startable: true },
      ])} busy={null} queued={new Set()} thumbnail={() => ''} onAdvance={() => {}} onView={() => {}}
        onToThreeD={() => {}} model={meshy} onMultiview={() => {}} onStartRemaining={() => {}} onReplace={() => {}} />,
    );
    expect(fallback).toContain(`data-testid="unavailable-detail">${messages['ui.studio.three_view.multiview_wait']}<`);
    expect(fallback).toContain(`无法使用，${messages['ui.unavailable.reason.three_view.multiview_wait']}`);
  });

  it('offers 替换 on every view except one in flight', () => {
    const html = renderFour(four([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'running', task_id: 't2' },
      { status: 'awaiting_approval', task_id: '' },
      { status: 'not_started', startable: true },
    ]));
    expect(slotHtml(html, 'front')).toContain('data-testid="three-view-replace"');
    expect(slotHtml(html, 'right')).toContain('data-testid="three-view-replace"');
    expect(slotHtml(html, 'left')).not.toContain('three-view-replace"');
    expect(slotHtml(html, 'back')).not.toContain('three-view-replace"');
    expect(html).toContain('accept="image/png,image/jpeg"');
  });

  // #618: the optional right view does not fill a required place, so a missing left view never reads 3 / 3.
  // #633: once the right view was asked for (a four-view request) it is part of the count: 3 / 4.
  it('counts the asked-for views in the header', () => {
    const html = renderFour(four([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'not_started', startable: true },
      { status: 'succeeded', task_id: 't3', output_asset_id: 'x3' },
      { status: 'succeeded', task_id: 't4', output_asset_id: 'x4' },
    ]));
    expect(html).toContain('已完成 3 / 4');
    expect(html).not.toContain('已完成 3 / 3');
  });

  // #633: the card title follows the request: a four-view request (right view started) is 「四视图」, while a group whose
  // right view nobody started stays 「三视图」 (the server's one fixed group label).
  it('titles the card by what was asked for', () => {
    const header = (html: string) => html.match(/<article[^>]*aria-label="([^"]*)"/)?.[1] ?? '';
    const threeViews = renderFour(four([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'not_started', startable: true },
      { status: 'not_started', startable: true },
      { status: 'not_started', startable: true },
    ]));
    expect(header(threeViews)).toBe(messages['ui.studio.three_view.title']);
    const fourViews = renderFour(four([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
      { status: 'succeeded', task_id: 't3', output_asset_id: 'x3' },
      { status: 'running', task_id: 't4' },
    ]));
    expect(header(fourViews)).toBe(messages['ui.studio.three_view.title_four']);
    expect(fourViews).toContain(`>${messages['ui.studio.three_view.title_four']}</span>`);
  });

  // #633: a three-view group (right view never started) is done at 3 / 3 and keeps 可选 on the right view; a
  // four-view request (right view started) counts four, drops 可选 and is not 「必需视图都已完成」 until it is done.
  it('matches the denominator and the 可选 mark to what was asked for', () => {
    const three = renderFour({ ...four([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
      { status: 'succeeded', task_id: 't3', output_asset_id: 'x3' },
      { status: 'not_started', startable: true },
    ]), complete: true });
    expect(three).toContain(messages['ui.studio.three_view.complete']);
    expect(slotHtml(three, 'right')).toContain('data-testid="three-view-optional"');

    const fourViews = renderFour({ ...four([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
      { status: 'succeeded', task_id: 't3', output_asset_id: 'x3' },
      { status: 'running', task_id: 't4' },
    ]), complete: true });
    expect(fourViews).toContain('已完成 3 / 4');
    expect(fourViews).not.toContain(messages['ui.studio.three_view.complete']);
    expect(slotHtml(fourViews, 'right')).not.toContain('data-testid="three-view-optional"');
  });

  // #618: a long "继续生成（约 9 积分）" stays inside its own column instead of running over the next view's 查看.
  it('keeps every view button inside its column', () => {
    const html = renderFour(four([
      { status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { status: 'not_started', startable: true, estimated_credits: 9, credits_metered: true } as SlotWire,
      { status: 'succeeded', task_id: 't3', output_asset_id: 'x3' },
      { status: 'not_started', startable: true },
    ]));
    for (const [key, id] of [['left', 'three-view-start'], ['back', 'three-view-open'], ['front', 'three-view-replace']] as const) {
      const tag = buttonTag(slotHtml(html, key), id);
      expect(tag, `${key} ${id}`).toMatch(/class="[^"]*\bw-full\b/);
      expect(tag, `${key} ${id}`).toMatch(/class="[^"]*\bwhitespace-normal\b/);
      expect(tag, `${key} ${id}`).toMatch(/class="[^"]*\bmin-w-0\b/);
    }
    expect(slotHtml(html, 'left')).toContain('继续生成（约 9 积分）');
  });

  it('hides the multiview button without a multiview model', () => {
    const html = renderToStaticMarkup(
      <ThreeViewCardView schema={schema} group={four([{ status: 'succeeded', task_id: 't1', output_asset_id: 'x1' }, { status: 'succeeded', task_id: 't2', output_asset_id: 'x2' }, { status: 'not_started' }, { status: 'not_started' }])}
        busy={null} thumbnail={() => ''} onAdvance={() => {}} onView={() => {}} onToThreeD={() => {}} model={null} onMultiview={() => {}} />,
    );
    expect(html).not.toContain('three-view-multiview"');
    expect(html).toContain('data-testid="three-view-to-3d"');
  });
});
