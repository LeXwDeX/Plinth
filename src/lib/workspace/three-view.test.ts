import { describe, expect, it } from 'vitest';

import type { OfferingWire } from '@/lib/agent-offerings';

import {
  finishedDependents, fourViewRequested, groupIsActive, groupMultiview, groupProgress, groupTileStatus, interleaveGroups, multiviewModelOf, multiviewPickState, multiviewWaitKey, parseThreeViewGroup, parseThreeViews, pendingSources, pickMultiviewModel,
  remainingSlots, slotAction, succeededCount, threeViewAutoContinuing, viewLabelOfTask, type ThreeViewGroup,
} from './three-view';

const wire = (statuses: Array<[string, Record<string, unknown>]>, extra: Record<string, unknown> = {}) => ({
  run_id: 'run-1', kind: 'three_view', label: '三视图', source_asset_id: 'a0', created_at: '2026-10-08T10:00:00Z', complete: false,
  slots: statuses.map(([status, rest], index) => ({ key: ['front', 'side', 'back'][index], label: ['正面', '侧面', '背面'][index], status, attempt: 1, startable: false, retryable: false, ...rest })),
  model_source: { slot: 'front', available: false, note: '只用正面图' },
  ...extra,
});

const parse = (statuses: Array<[string, Record<string, unknown>]>): ThreeViewGroup => parseThreeViews({ items: [wire(statuses)] })[0];

describe('parseThreeViews', () => {
  it('reads the projection and drops what is not a group', () => {
    const groups = parseThreeViews({ items: [wire([['succeeded', { task_id: 't1', output_asset_id: 'x1' }], ['not_started', { startable: true }], ['not_started', { startable: true }]]), { nope: true }, null] });
    expect(groups).toHaveLength(1);
    expect(groups[0].label).toBe('三视图');
    expect(groups[0].slots.map((slot) => slot.key)).toEqual(['front', 'side', 'back']);
    expect(groups[0].slots[0]).toMatchObject({ taskId: 't1', outputAssetId: 'x1', status: 'succeeded' });
    expect(groups[0].modelSource).toMatchObject({ slot: 'front', available: false, note: '只用正面图' });
    expect(parseThreeViews(null)).toEqual([]);
    expect(parseThreeViews({ items: 'x' })).toEqual([]);
  });

  it('#691: reads why a rejected view was refused, and nothing when the projection says nothing', () => {
    const group = parse([['succeeded', {}], ['rejected', { retryable: true, review: 'rejected', review_reasons: '主色分布与正面图不一致' }], ['rejected', { retryable: true }]]);
    expect(group.slots[1].reviewReasons).toBe('主色分布与正面图不一致');
    expect(group.slots[2].reviewReasons).toBe('');
    expect(group.slots[0].reviewReasons).toBe('');
  });

  it('keeps an unrecognised status as unknown instead of guessing', () => {
    const group = parse([['teleporting', {}], ['succeeded', {}], ['failed', {}]]);
    expect(group.slots[0].status).toBe('unknown');
    expect(slotAction(group.slots[0])).toBeNull();
  });
});

describe('estimated credits', () => {
  it('reads what starting or retrying a view costs, and 0 when the server does not say', () => {
    const group = parse([['succeeded', {}], ['not_started', { startable: true, estimated_credits: 6 }], ['not_started', { startable: true, estimated_credits: -3 }]]);
    expect(group.slots.map((slot) => slot.estimatedCredits)).toEqual([0, 6, 0]);
  });
});

describe('slotAction', () => {
  it('follows the projection: start when startable, retry when retryable, nothing otherwise', () => {
    const group = parse([
      ['succeeded', {}],
      ['not_started', { startable: true }],
      ['failed', { retryable: true }],
    ]);
    expect(slotAction(group.slots[0])).toBeNull();
    expect(slotAction(group.slots[1])).toBe('start');
    expect(slotAction(group.slots[2])).toBe('retry');
    const stuck = parse([['failed', { retryable: false }], ['running', {}], ['awaiting_approval', {}]]);
    expect(stuck.slots.map(slotAction)).toEqual([null, null, null]);
    const denied = parse([['denied', { retryable: true }], ['canceled', { retryable: true }], ['starting', {}]]);
    expect(denied.slots.map(slotAction)).toEqual(['retry', 'retry', null]);
    const rejected = parse([['rejected', { retryable: true }], ['rejected', { retryable: false }], ['succeeded', {}]]);
    expect(rejected.slots.map((slot) => slot.status)).toEqual(['rejected', 'rejected', 'succeeded']);
    expect(rejected.slots.map(slotAction)).toEqual(['retry', null, null]);
    expect(groupIsActive(rejected)).toBe(false);
  });
});

describe('group state', () => {
  it('is active while a view is starting, running or waiting for approval', () => {
    expect(groupIsActive(parse([['succeeded', {}], ['running', {}], ['not_started', {}]]))).toBe(true);
    expect(groupIsActive(parse([['succeeded', {}], ['awaiting_approval', {}], ['not_started', {}]]))).toBe(true);
    expect(groupIsActive(parse([['succeeded', {}], ['failed', {}], ['not_started', {}]]))).toBe(false);
  });

  it('gives the strip tile a status when no view has a picture yet', () => {
    expect(groupTileStatus(parse([['succeeded', {}], ['not_started', {}], ['not_started', {}]]))).toBe('ready');
    expect(groupTileStatus(parse([['running', {}], ['not_started', {}], ['not_started', {}]]))).toBe('running');
    expect(groupTileStatus(parse([['awaiting_approval', {}], ['not_started', {}], ['not_started', {}]]))).toBe('pending');
    expect(groupTileStatus(parse([['failed', {}], ['not_started', {}], ['not_started', {}]]))).toBe('failed');
    expect(succeededCount(parse([['succeeded', {}], ['succeeded', {}], ['failed', {}]]))).toBe(2);
  });

  // #618: the optional right view is not part of "done of required"; counting it read 3 / 3 with left not started.
  it('counts finished required views only', () => {
    const group = parseThreeViews({ items: [{
      ...wire([]),
      slots: [
        { key: 'front', label: '正面', status: 'succeeded', task_id: 't1' },
        { key: 'left', label: '左侧', status: 'not_started', startable: true },
        { key: 'back', label: '背面', status: 'succeeded', task_id: 't3' },
        { key: 'right', label: '右侧', status: 'succeeded', task_id: 't4', optional: true },
      ],
    }] })[0];
    expect(succeededCount(group)).toBe(2);
  });

  // #633, #808: the card and the version strip share one count, and the server says it: the right view joins it once
  // it was asked for, so the client only follows `requested` and `requested_views`.
  it('counts the views the server says the group is asked for', () => {
    const slot = (status: string, requested: boolean) => ({ status, requested }) as { status: ThreeViewGroup['slots'][number]['status']; requested: boolean };
    expect(groupProgress({ slots: [slot('succeeded', true), slot('succeeded', true), slot('succeeded', true), slot('not_started', false)], requestedViews: 3 })).toEqual({ done: 3, total: 3 });
    expect(groupProgress({ slots: [slot('succeeded', true), slot('succeeded', true), slot('succeeded', true), slot('running', true)], requestedViews: 4 })).toEqual({ done: 3, total: 4 });
    expect(groupProgress({ slots: [slot('succeeded', true), slot('not_started', true), slot('succeeded', true), slot('succeeded', true)], requestedViews: 4 })).toEqual({ done: 3, total: 4 });
    // A finished view that was not asked for does not count as done.
    expect(groupProgress({ slots: [slot('succeeded', true), slot('succeeded', false)], requestedViews: 1 })).toEqual({ done: 1, total: 1 });
  });

  it('reads the server\'s slot flag and count from the projection', () => {
    const group = parseThreeViews({ items: [{
      ...wire([]), requested_views: 4, continuing: true, recharge_hint: true,
      slots: [
        { key: 'front', label: '正面', status: 'succeeded', requested: true },
        { key: 'right', label: '右侧', status: 'running', optional: true, requested: true },
        { key: 'back', label: '背面', status: 'not_started', optional: true },
      ],
    }] })[0];
    expect(group.requestedViews).toBe(4);
    expect(group.continuing).toBe(true);
    expect(group.rechargeHint).toBe(true);
    expect(group.slots.map((slot) => slot.requested)).toEqual([true, true, false]);
    // A projection that does not say counts nothing and does not continue.
    const bare = parse([['succeeded', {}]]);
    expect(bare.requestedViews).toBe(0);
    expect(bare.continuing).toBe(false);
    expect(bare.rechargeHint).toBe(false);
  });

  // #633: a four-view request names itself; a three-view group whose right view nobody started stays a three-view.
  it('says whether the right view was asked for', () => {
    const slot = (requested: boolean, optional = false) => ({ requested, optional });
    expect(fourViewRequested([slot(true), slot(true), slot(true), slot(false, true)])).toBe(false);
    expect(fourViewRequested([slot(true), slot(true), slot(true)])).toBe(false);
    expect(fourViewRequested([slot(true), slot(true), slot(true), slot(true, true)])).toBe(true);
    // #1429: the perspective view is only shown; it adds no fourth side.
    expect(fourViewRequested([slot(true), slot(true), slot(true), slot(false, true), { ...slot(true, true), displayOnly: true }])).toBe(false);
  });

  // #1429: what the perspective view is drawn from, as the projection says it.
  it('knows which source views a view waits for and which finished views follow one', () => {
    const group = (left: string, perspective: string) => parse([['succeeded', { sources: [] }],
      [left, { key: 'left', sources: ['front'] }], [perspective, { key: 'perspective', optional: true, display_only: true, sources: ['front', 'left'] }]]);
    const waiting = group('running', 'not_started');
    expect(waiting.slots[2]).toMatchObject({ displayOnly: true, sources: ['front', 'left'] });
    expect(pendingSources(waiting, waiting.slots[2]).map((slot) => slot.key)).toEqual(['left']);
    expect(finishedDependents(waiting, waiting.slots[1])).toEqual([]);
    const done = group('succeeded', 'succeeded');
    expect(pendingSources(done, done.slots[2])).toEqual([]);
    expect(finishedDependents(done, done.slots[1]).map((slot) => slot.key)).toEqual(['perspective']);
    // A server that does not say the sources is read as before.
    const old = parse([['succeeded', {}], ['not_started', {}]]);
    expect(old.slots[1]).toMatchObject({ displayOnly: false, sources: [] });
    expect(pendingSources(old, old.slots[1])).toEqual([]);
  });
});

// #618: a picture of a three-view group goes by its view on the canvas, not as one more "图片".
describe('viewLabelOfTask', () => {
  const groups = parseThreeViews({ items: [{
    ...wire([]),
    slots: [
      { key: 'front', label: '正面', status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
      { key: 'left', label: '左侧', status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
      { key: 'back', label: '背面', status: 'succeeded', output_asset_id: 'up3', replaced: true },
      { key: 'right', label: '右侧', status: 'running', task_id: 't4', optional: true },
    ],
  }] });

  it('names the view a Task made and nothing else', () => {
    expect(viewLabelOfTask(groups, 't1')).toBe('正面');
    expect(viewLabelOfTask(groups, 't2')).toBe('左侧');
    expect(viewLabelOfTask(groups, 't4')).toBe('右侧');
    expect(viewLabelOfTask(groups, 'other')).toBe('');
    expect(viewLabelOfTask(groups, '')).toBe('');
    expect(viewLabelOfTask([], 't1')).toBe('');
  });
});

describe('interleaveGroups', () => {
  const messages = [
    { id: 'm1', createdAt: Date.parse('2026-10-08T09:59:00Z') },
    { id: 'm2', createdAt: Date.parse('2026-10-08T10:00:05Z') },
    { id: 'm3', createdAt: Date.parse('2026-10-08T10:05:00Z') },
  ];

  it('puts a group card before the first newer message', () => {
    const group = parse([['succeeded', {}], ['not_started', {}], ['not_started', {}]]);
    const items = interleaveGroups(messages, [group]);
    expect(items.map((item) => (item.kind === 'group' ? 'group' : item.message.id))).toEqual(['m1', 'group', 'm2', 'm3']);
  });

  it('closes the list with groups newer than every message, in time order', () => {
    const late = { ...parse([['running', {}], ['not_started', {}], ['not_started', {}]]), runId: 'late', createdAt: '2026-10-08T11:00:00Z' };
    const later = { ...late, runId: 'later', createdAt: '2026-10-08T12:00:00Z' };
    const items = interleaveGroups(messages, [later, late]);
    expect(items.slice(3).map((item) => (item.kind === 'group' ? item.group.runId : ''))).toEqual(['late', 'later']);
  });

  it('keeps a group with an unreadable time after the messages', () => {
    const odd = { ...parse([['running', {}], ['not_started', {}], ['not_started', {}]]), createdAt: 'nonsense' };
    expect(interleaveGroups(messages, [odd]).at(-1)?.kind).toBe('group');
  });
});

describe('native slot prices', () => {
 const quote={version:1,unit:'vendor.credit',unit_label:'Vendor credits',base_amount:'0.5',extra_amount:'0',total_amount:'0.5'};
 it('preserves the server quote and distinguishes estimates from frozen prices',()=>{
 const g=parse([['not_started',{startable:true,native_quote:quote,price_source:'default'}],['failed',{retryable:true,task_id:'t',native_quote:{...quote,base_amount:'1',total_amount:'1'},price_source:'frozen'}]]);
 expect(g.slots[0]).toMatchObject({nativeQuote:quote,priceSource:'default'});
 expect(g.slots[1]).toMatchObject({nativeQuote:{total_amount:'1'},priceSource:'frozen'});
 });
 it.each([null,{...quote,total_amount:'broken'},undefined])('keeps malformed or missing native prices unknown (%s)',q=>{
 const g=parse([['not_started',{startable:true,price_mode:'native',native_quote:q,estimated_credits:99}]]);
 expect(g.slots[0]).toMatchObject({nativeQuote:null});
 expect(g.slots[0].estimatedCredits).toBe(0);
 });
});

describe('multiview from a three-view group (#65)', () => {
  const offering = (parameters: unknown[], extra: Record<string, unknown> = {}) => ({
    id: 'o', revision: 'r', provider_id: 'p', provider_name: 'P', model_id: 'mv', model_name: 'MV', capability: 'image-to-3d', available: true,
    parameters, ...extra,
  }) as unknown as OfferingWire;
  const viewList = [{ value: 'front', label: '正面' }, { value: 'left', label: '左侧' }, { value: 'back', label: '背面' }, { value: 'right', label: '右侧' }];
  // #752: the public multiview projection of /api/v1/offerings; a labelled model reads its views from it too.
  const labelled = { multiview: { mode: 'labelled', views: viewList, required_view: 'front', min_items: 2, max_items: 4 } };
  const ordered = { multiview: { mode: 'ordered', views: viewList, required_view: 'front', min_items: 1, max_items: 4, first_view_only: true } };
  // #797 review: an ordered model from a Catalog that declares no multiview (Legacy): no first_view_only, min_items 2.
  const legacy = { multiview: { mode: 'ordered', views: viewList, required_view: 'front', min_items: 2, max_items: 4 } };
  const views = { name: 'reference_views', label: 'v', type: 'string-array', semantic: 'reference-views', options: viewList };
  const pictures = { name: 'reference_assets', label: 'p', type: 'asset-array', semantic: 'reference-image', min_items: 2, max_items: 4, media_types: ['image/png'] };

  it('reads a multiview model only from the public multiview projection and prefers the person\'s pick', () => {
    expect(multiviewModelOf(offering([pictures]))).toBeNull();
    // #752: a reference-views parameter alone is no longer read; the projection is the one source.
    expect(multiviewModelOf(offering([pictures, views]))).toBeNull();
    const model = multiviewModelOf(offering([pictures, views], labelled));
    expect(model).toMatchObject({ modelId: 'mv', mode: 'labelled', requiredView: 'front', minimumViews: 2, mediaTypes: ['image/png'] });
    expect(model?.views.map((view) => view.value)).toEqual(['front', 'left', 'back', 'right']);
    const other = offering([pictures, views], { ...labelled, model_id: 'other' });
    const unavailable = offering([pictures, views], { ...labelled, model_id: 'off', available: false });
    expect(pickMultiviewModel({ 'image-to-3d': [unavailable, offering([pictures, views], labelled), other] }, 'other')?.modelId).toBe('other');
    expect(pickMultiviewModel({ 'image-to-3d': [unavailable, other] }, 'single')?.modelId).toBe('other');
    expect(pickMultiviewModel({ 'image-to-3d': [offering([pictures])] }, undefined)).toBeNull();
  });

  it('reads an ordered model\'s own lower bound (#752): Meshy 7.5 multiview takes one picture', () => {
    const meshy = multiviewModelOf(offering([{ ...pictures, min_items: 1 }], { ...ordered, model_id: 'meshy-7.5-multiview' }));
    expect(meshy).toMatchObject({ modelId: 'meshy-7.5-multiview', mode: 'ordered', requiredView: 'front', minimumViews: 1 });
  });

  it('without a pick the first labelled model is the default, so an ordered model never becomes it by Catalog order', () => {
    // The server lists Meshy 7.5 multiview (priority 100) before the Tripo multiview models.
    const meshy = offering([pictures], { ...ordered, model_id: 'meshy-7.5-multiview' });
    const p2 = offering([pictures, views], { ...labelled, model_id: 'tripo-p2-multiview' });
    const v31 = offering([pictures, views], { ...labelled, model_id: 'tripo-v3.1-multiview' });
    expect(pickMultiviewModel({ 'image-to-3d': [meshy, p2, v31] }, undefined)?.modelId).toBe('tripo-p2-multiview');
    expect(pickMultiviewModel({ 'image-to-3d': [meshy, p2, v31] }, 'rodin')?.modelId).toBe('tripo-p2-multiview');
    // The person's pick still wins, and an ordered model is the default when it is the only one.
    expect(pickMultiviewModel({ 'image-to-3d': [meshy, p2] }, 'meshy-7.5-multiview')?.modelId).toBe('meshy-7.5-multiview');
    expect(pickMultiviewModel({ 'image-to-3d': [meshy] }, undefined)?.modelId).toBe('meshy-7.5-multiview');
    // #1392: Rodin is offered last, and a group needs its front and another view on it although it takes one picture.
    const rodin = offering([pictures], { model_id: 'rodin-gen-2.5',
      multiview: { mode: 'marked', views: viewList, min_items: 1, max_items: 5, default_views: viewList.map((view) => view.value) } });
    expect(pickMultiviewModel({ 'image-to-3d': [rodin, meshy] }, undefined)?.modelId).toBe('meshy-7.5-multiview');
    expect(pickMultiviewModel({ 'image-to-3d': [rodin, meshy] }, 'rodin-gen-2.5')).toMatchObject({ modelId: 'rodin-gen-2.5', requiredView: 'front', minimumViews: 2 });
  });

  it('builds the structured request from the finished views the model takes', () => {
    const model = multiviewModelOf(offering([pictures, views], labelled))!;
    const group = parseThreeViewGroup({
      run_id: 'run1', slots: [
        { key: 'front', label: '正面', status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
        { key: 'side', label: '侧面', status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
        { key: 'back', label: '背面', status: 'succeeded', task_id: 't3', output_asset_id: 'up3', replaced: true },
        { key: 'right', label: '右侧', status: 'not_started', optional: true, startable: true },
      ],
      model_source: { slot: 'front', available: true, task_id: 't1', asset_id: 'x1' },
    })!;
    const result = groupMultiview(group, model);
    expect(result.ready).toBe(true);
    expect(result.request).toEqual({ group: 'run1', model: 'mv', views: [
      { view: 'front', assetId: 'x1', taskId: 't1' }, { view: 'back', assetId: 'up3' },
    ] });
    // The optional right view is not part of "generate remaining views".
    expect(remainingSlots(group)).toEqual([]);
    const onlyFront = parseThreeViewGroup({ run_id: 'r', slots: [{ key: 'front', status: 'succeeded', task_id: 't', output_asset_id: 'x' }], model_source: { slot: 'front' } })!;
    expect(groupMultiview(onlyFront, model).ready).toBe(false);
  });

  it('an ordered model is ready once the front view is done and uses only the finished views (#752)', () => {
    const meshy = multiviewModelOf(offering([{ ...pictures, min_items: 1 }], { ...ordered, model_id: 'meshy-7.5-multiview' }))!;
    const running = parseThreeViewGroup({
      run_id: 'run2', slots: [
        { key: 'front', label: '正面', status: 'succeeded', task_id: 't1', output_asset_id: 'x1' },
        { key: 'left', label: '左侧', status: 'running', task_id: 't2' },
        { key: 'back', label: '背面', status: 'not_started', startable: true },
      ],
      model_source: { slot: 'front', available: true, task_id: 't1', asset_id: 'x1' },
    })!;
    const result = groupMultiview(running, meshy);
    expect(result.ready).toBe(true);
    expect(result.request).toEqual({ group: 'run2', model: 'meshy-7.5-multiview', views: [{ view: 'front', assetId: 'x1', taskId: 't1' }] });
    // Without the front view it waits, however many other views are done.
    const noFront = parseThreeViewGroup({
      run_id: 'run3', slots: [
        { key: 'front', label: '正面', status: 'running', task_id: 't1' },
        { key: 'left', label: '左侧', status: 'succeeded', task_id: 't2', output_asset_id: 'x2' },
        { key: 'back', label: '背面', status: 'succeeded', task_id: 't3', output_asset_id: 'x3' },
      ],
      model_source: { slot: 'front' },
    })!;
    expect(groupMultiview(noFront, meshy).ready).toBe(false);
  });

  it('a Legacy ordered model takes only a contiguous prefix of its views, in their order (#797 review)', () => {
    const old = multiviewModelOf(offering([pictures], { ...legacy, model_id: 'legacy-multi' }))!;
    expect(old).toMatchObject({ mode: 'ordered', firstViewOnly: false, minimumViews: 2 });
    const group = (done: string[]) => parseThreeViewGroup({
      run_id: 'run4', slots: ['front', 'left', 'back', 'right'].map((key, index) => (done.includes(key)
        ? { key, status: 'succeeded', task_id: `t${index}`, output_asset_id: `x${index}` }
        : { key, status: 'running', task_id: `t${index}` })),
      model_source: { slot: 'front' },
    })!;
    const frontBack = groupMultiview(group(['front', 'back']), old);
    expect(frontBack.ready).toBe(false);
    expect(frontBack.slots.map((slot) => slot.key)).toEqual(['front']);
    const frontLeft = groupMultiview(group(['front', 'left']), old);
    expect(frontLeft.ready).toBe(true);
    expect(frontLeft.request.views).toEqual([{ view: 'front', assetId: 'x0', taskId: 't0' }, { view: 'left', assetId: 'x1', taskId: 't1' }]);
    // The views after a gap are left out: front, left and right finished sends front and left.
    const gap = groupMultiview(group(['front', 'left', 'right']), old);
    expect(gap.ready).toBe(true);
    expect(gap.slots.map((slot) => slot.key)).toEqual(['front', 'left']);
    // A declared ordered model (first_view_only) still runs front and back.
    const meshy = multiviewModelOf(offering([pictures], { ...ordered, model_id: 'meshy-7.5-multiview' }))!;
    expect(meshy.firstViewOnly).toBe(true);
    const declared = groupMultiview(group(['front', 'back']), meshy);
    expect(declared.ready).toBe(true);
    expect(declared.slots.map((slot) => slot.key)).toEqual(['front', 'back']);
    // Only a declared ordered model words the wait as "only the front is missing", as the server does.
    expect(multiviewWaitKey(old, [{ key: 'left' }])).toBe('multiview_wait');
  });

  // #796 review: the wait line follows why the button waits. An ordered model says only the front is missing when the
  // front is not done; when the front is done but fewer views than its min_items are, it is the general line. A
  // labelled model always uses the general line, and a Schema without the ordered line falls back to it.
  it('picks the wait line by the real reason, not by the mode alone', () => {
    const meshy = multiviewModelOf(offering([pictures], { ...ordered, model_id: 'meshy-7.5-multiview' }))!;
    const strict = { ...meshy, minimumViews: 2 };
    const tripo = multiviewModelOf(offering([pictures, views], labelled))!;
    const slots = (keys: string[]) => keys.map((key) => ({ key }));
    expect(multiviewWaitKey(meshy, slots(['left', 'back']))).toBe('multiview_wait_ordered');
    expect(multiviewWaitKey(strict, slots(['front']))).toBe('multiview_wait');
    expect(multiviewWaitKey(strict, slots([]))).toBe('multiview_wait_ordered');
    expect(multiviewWaitKey(tripo, slots(['left']))).toBe('multiview_wait');
    expect(multiviewWaitKey(meshy, slots(['left']), () => false)).toBe('multiview_wait');
    expect(multiviewWaitKey(meshy, slots(['left']), (key) => key === 'multiview_wait_ordered')).toBe('multiview_wait_ordered');
  });

  it('reads an old /api/v1/offerings answer without any multiview field without failing', () => {
    const old = offering([pictures, views]);
    expect(multiviewModelOf(old)).toBeNull();
    expect(pickMultiviewModel({ 'image-to-3d': [old, offering([pictures])] }, undefined)).toBeNull();
    expect(pickMultiviewModel({}, 'mv')).toBeNull();
    expect(pickMultiviewModel(undefined, undefined)).toBeNull();
  });
});

describe('#691: which 3D model 用三视图生成 3D runs with', () => {
  const model = { modelId: 'mv', modelName: 'MV', mode: 'labelled' as const, firstViewOnly: false, requiredView: 'front', views: [], minimumViews: 2, mediaTypes: [] };
  it('runs only with the multiview model the person picked; no pick asks first, a single-picture pick is off', () => {
    expect(multiviewPickState(model, 'mv')).toBe('picked');
    expect(multiviewPickState(model, undefined)).toBe('none');
    expect(multiviewPickState(model, null)).toBe('none');
    expect(multiviewPickState(model, 'single-image-model')).toBe('single');
    expect(multiviewPickState(null, 'single-image-model')).toBe('single');
  });
});

// #693, #808: whether the server carries a group on by itself is the server's projection; the card follows `continuing`
// and no longer works it out from the approval mode and the turn.
describe('#693, #808: when the server carries a three-view group on by itself', () => {
  const shape: Array<[string, Record<string, unknown>]> = [['succeeded', { task_id: 't1', output_asset_id: 'x1' }], ['running', { task_id: 't2' }], ['not_started', { startable: true }]];
  const group = (continuing: boolean) => parseThreeViews({ items: [wire(shape, { continuing })] })[0];

  it('is what the projection says, whatever the approval mode', () => {
    expect(threeViewAutoContinuing(group(true))).toBe(true);
    expect(threeViewAutoContinuing(group(false))).toBe(false);
    // A projection that does not say is not a continuation: the manual starts stay in place.
    expect(threeViewAutoContinuing(parse(shape))).toBe(false);
  });
});
