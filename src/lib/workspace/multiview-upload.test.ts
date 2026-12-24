import { describe, expect, it } from 'vitest';

import type { OfferingParameterWire, OfferingWire } from '@/lib/agent-offerings';
import { assetFromURL, buildMultiviewRequest, chosenViewLabels, defaultViewChoices, multiviewEntryOffered, multiviewLockNote, multiviewOffering, multiviewOfferings, validViewChoices, viewChoicesFor } from '@/lib/workspace/multiview-upload';

const routes = { asset_item: '/api/v1/assets/{assetID}', task_asset: '/api/v1/tasks/{taskID}/assets/{assetID}' };
const views = [{ value: 'front', label: '正面' }, { value: 'left', label: '左侧' }, { value: 'back', label: '背面' }, { value: 'right', label: '右侧' }];

// #752: the public multiview projection of /api/v1/offerings, the one place a multiview model is read from.
const labelled = { mode: 'labelled', views, required_view: 'front', min_items: 2, max_items: 4 };
const ordered = { mode: 'ordered', views, required_view: 'front', min_items: 1, max_items: 4, first_view_only: true };
// An ordered model from an external or old Catalog that declares no multiview: the server reads it from its endpoint
// (Legacy), projects no first_view_only, raises min_items to two and takes only a contiguous prefix of the views.
const legacy = { mode: 'ordered', views, required_view: 'front', min_items: 2, max_items: 4 };
// #1392: Rodin takes the side of each picture: more views, no required one, repeats, up to five pictures.
const rodinViews = [...views, ...['top', 'bottom', 'front_left', 'front_right', 'back_left', 'back_right', 'unknown'].map((value) => ({ value, label: value }))];
const marked = { mode: 'marked', views: rodinViews, min_items: 1, max_items: 5, default_views: ['front', 'left', 'back', 'right', 'unknown'] };
function offering(modelId: string, parameters: OfferingParameterWire[], available = true, multiview?: object): OfferingWire {
  return { id: modelId, model_id: modelId, model_name: modelId, available, parameters, ...(multiview ? { multiview } : {}) } as unknown as OfferingWire;
}
const multi = (modelId: string, available = true) => offering(modelId, [
  { name: 'reference_assets', label: 'r', type: 'asset-array', semantic: 'reference-image', min_items: 2, max_items: 4 },
  { name: 'views', label: 'v', type: 'string-array', semantic: 'reference-views', options: views },
], available, labelled);
const meshy = (available = true) => offering('meshy-7.1-multiview', [
  { name: 'reference_assets', label: 'r', type: 'asset-array', semantic: 'reference-image', min_items: 1, max_items: 4 },
], available, ordered);
const legacyMulti = () => offering('legacy-multi', [
  { name: 'reference_assets', label: 'r', type: 'asset-array', semantic: 'reference-image', min_items: 2, max_items: 4 },
], true, legacy);
const single = offering('single', [{ name: 'reference_assets', label: 'r', type: 'asset-array', semantic: 'reference-image' }]);
const named = (modelId: string, modelName: string, parameters: OfferingParameterWire[], available = true): OfferingWire => (
  { ...offering(modelId, parameters, available), model_name: modelName } as OfferingWire
);

// #721: the 用作多视角 entry shows for 2–4 attached pictures with a multiview model and outside editing; never for one.
describe('multiviewEntryOffered', () => {
  const target = multiviewOfferings([multi('tripo-h3')]);
  it('offers the entry for two to four pictures', () => {
    expect([0, 1, 2, 3, 4, 5].map((count) => multiviewEntryOffered(target, count, false))).toEqual([false, false, true, true, true, false]);
  });
  it('still starts at two pictures for an ordered model that takes one (#752: one picture is sent as it is)', () => {
    const ordered = multiviewOfferings([meshy()]);
    expect(ordered[0].minPictures).toBe(1);
    expect([0, 1, 2, 3, 4, 5].map((count) => multiviewEntryOffered(ordered, count, false))).toEqual([false, false, true, true, true, false]);
  });
  it('does not offer it without a multiview model or while editing a sent message', () => {
    expect(multiviewEntryOffered([], 2, false)).toBe(false);
    expect(multiviewEntryOffered(target, 2, true)).toBe(false);
  });
  it('goes up to the most any multiview model takes, whichever is the target (#1392)', () => {
    const targets = multiviewOfferings([multi('tripo-h3'), offering('rodin', [], true, marked)]);
    expect([4, 5, 6].map((count) => multiviewEntryOffered(targets, count, false))).toEqual([true, true, false]);
  });
});

describe('multiviewOffering', () => {
  it('detects by the public multiview projection only, among available offerings', () => {
    expect(multiviewOffering([single])).toBeNull();
    // #752: a reference-views parameter without the projection is not read.
    expect(multiviewOffering([offering('bare', multi('bare').parameters)])).toBeNull();
    expect(multiviewOffering([multi('m1', false)])).toBeNull();
    expect(multiviewOffering([single, multi('m1')])?.offering.model_id).toBe('m1');
  });
  it('prefers the picked model and reads the picture limits', () => {
    const found = multiviewOffering([multi('m1'), multi('m2')], 'm2')!;
    expect(found.offering.model_id).toBe('m2');
    expect([found.minPictures, found.maxPictures]).toEqual([2, 4]);
    expect(multiviewOffering([multi('m1'), multi('m2')], 'single')?.offering.model_id).toBe('m1');
  });
  it('reads an ordered model from its projection: its own views, front and lower bound (#752)', () => {
    const found = multiviewOffering([meshy()], 'meshy-7.1-multiview')!;
    expect(found).toMatchObject({ mode: 'ordered', requiredView: 'front', minPictures: 1, maxPictures: 4 });
    expect(found.views.map((view) => view.value)).toEqual(['front', 'left', 'back', 'right']);
  });
  it('without a pick prefers a labelled model over an ordered one listed first', () => {
    expect(multiviewOffering([meshy(), multi('tripo-p2-multiview')])?.offering.model_id).toBe('tripo-p2-multiview');
    expect(multiviewOffering([meshy(), multi('tripo-p2-multiview')], 'meshy-7.1-multiview')?.offering.model_id).toBe('meshy-7.1-multiview');
    expect(multiviewOffering([meshy()])?.offering.model_id).toBe('meshy-7.1-multiview');
  });
  it('takes a marked model only when picked or alone, and lists every available one (#1392)', () => {
    const rodin = offering('rodin', [], true, marked);
    expect(multiviewOffering([rodin, meshy()])?.offering.model_id).toBe('meshy-7.1-multiview');
    expect(multiviewOffering([rodin, meshy()], 'rodin')?.offering.model_id).toBe('rodin');
    expect(multiviewOffering([rodin])?.offering.model_id).toBe('rodin');
    expect(multiviewOfferings([single, rodin, meshy(), multi('m1', false), multi('m2')]).map((item) => item.offering.model_id)).toEqual(['rodin', 'meshy-7.1-multiview', 'm2']);
  });
});

// #373: the panel makes the model the person picked for 3D when it takes several views, and otherwise the first
// multiview model; the request carries that target, whatever the session locked, and the panel says which.
describe('the multiview target against the picked 3D model', () => {
  const rodin = named('rodin', 'Rodin Gen-2.5', [{ name: 'reference_assets', label: 'r', type: 'asset-array', semantic: 'reference-image', max_items: 5 }]);
  const p2 = { ...named('p2-multiview', 'Tripo P2 多视图', [
    { name: 'reference_assets', label: 'r', type: 'asset-array', semantic: 'reference-image', min_items: 2, max_items: 4 },
    { name: 'views', label: 'v', type: 'string-array', semantic: 'reference-views', options: views },
  ]), multiview: labelled } as unknown as OfferingWire;
  const v31 = { ...p2, id: 'v31-multiview', model_id: 'v31-multiview', model_name: 'Tripo v3.1 多视图' } as OfferingWire;

  it('uses the picked model when it is a multiview model, with no note', () => {
    const offerings = [rodin, v31, p2];
    const target = multiviewOffering(offerings, 'p2-multiview')!;
    expect(target.offering.model_id).toBe('p2-multiview');
    expect(multiviewLockNote(offerings, target, 'p2-multiview')).toBeNull();
  });

  it('falls back to the first multiview model when the pick takes no views, and names both', () => {
    const offerings = [rodin, v31, p2];
    const target = multiviewOffering(offerings, 'rodin')!;
    expect(target.offering.model_id).toBe('v31-multiview');
    expect(multiviewLockNote(offerings, target, 'rodin')).toEqual({ locked: 'Rodin Gen-2.5', model: 'Tripo v3.1 多视图' });
    // The request the panel sends names the target, not the pick.
    const request = buildMultiviewRequest(routes, target.offering.model_id, ['/api/v1/assets/a1', '/api/v1/assets/a2'], ['front', 'left']);
    expect(request?.model).toBe('v31-multiview');
  });

  it('explains a picked multiview model that cannot run now by naming it', () => {
    const offerings = [{ ...p2, available: false } as OfferingWire, v31];
    const target = multiviewOffering(offerings, 'p2-multiview')!;
    expect(target.offering.model_id).toBe('v31-multiview');
    expect(multiviewLockNote(offerings, target, 'p2-multiview')).toEqual({ locked: 'Tripo P2 多视图', model: 'Tripo v3.1 多视图' });
  });

  it('says nothing without a pick and names a pick no service carries by its id', () => {
    const target = multiviewOffering([rodin, p2])!;
    expect(multiviewLockNote([rodin, p2], target, undefined)).toBeNull();
    expect(multiviewLockNote([rodin, p2], target, null)).toBeNull();
    expect(multiviewLockNote([rodin, p2], target, '')).toBeNull();
    expect(multiviewLockNote([rodin, p2], target, 'retired-model')).toEqual({ locked: 'retired-model', model: 'Tripo P2 多视图' });
  });
});

describe('view choices', () => {
  it('defaults to the views in order', () => {
    const tripo = multiviewOffering([multi('m1')])!;
    expect(defaultViewChoices(3, tripo)).toEqual(['front', 'left', 'back']);
    expect(defaultViewChoices(2, { ...tripo, defaultViews: ['front'] })).toEqual(['front', '']);
  });
  it('leaves out the pictures beyond the model\'s limit and starts Rodin\'s fifth as unknown (#1392)', () => {
    expect(defaultViewChoices(5, multiviewOffering([multi('m1')])!)).toEqual(['front', 'left', 'back', 'right', '']);
    // Meshy 7.5 also takes a top view: its fifth picture is over the limit, not a top view.
    const top = multiviewOffering([offering('meshy-7.5-multiview', [], true, { ...ordered, views: rodinViews.slice(0, 6) })])!;
    expect(defaultViewChoices(5, top)).toEqual(['front', 'left', 'back', 'right', '']);
    expect(defaultViewChoices(5, multiviewOffering([offering('rodin', [], true, marked)])!)).toEqual(['front', 'left', 'back', 'right', 'unknown']);
  });
  it('lets a marked model repeat views and go without a front, within its picture limits (#1392)', () => {
    const rodin = multiviewOffering([offering('rodin', [], true, marked)])!;
    expect(rodin).toMatchObject({ mode: 'marked', requiredView: '', minPictures: 1, maxPictures: 5 });
    expect(validViewChoices(['left', 'left', 'unknown', 'unknown', 'top'], rodin)).toBe(true);
    expect(validViewChoices(['', 'back'], rodin)).toBe(true);
    expect(validViewChoices(['', ''], rodin)).toBe(false);
    expect(validViewChoices(['left', 'left', 'left', 'left', 'left', 'left'], rodin)).toBe(false);
  });
  it('keeps the person\'s marks the new model takes when the model changes, and leaves out the rest (#1392)', () => {
    const tripo = multiviewOffering([multi('m1')])!;
    const rodin = multiviewOffering([offering('rodin', [], true, marked)])!;
    // Untouched pictures follow the new model's defaults, both ways.
    expect(viewChoicesFor(['front', 'left', 'back', 'right', ''], new Set(), rodin)).toEqual(['front', 'left', 'back', 'right', 'unknown']);
    expect(viewChoicesFor(['front', 'left', 'back', 'right', 'unknown'], new Set(), tripo)).toEqual(['front', 'left', 'back', 'right', '']);
    // A view the model has not, a repeat, and a picture over the limit are left out; a supported mark stays.
    expect(viewChoicesFor(['front', 'top', 'back'], new Set([1]), tripo)).toEqual(['front', '', 'back']);
    expect(viewChoicesFor(['left', 'left', 'front'], new Set([0, 1, 2]), tripo)).toEqual(['left', '', 'front']);
    // The person's marks go first: an untouched default gives way to them.
    expect(viewChoicesFor(['front', 'left', 'back', 'right', 'front'], new Set([4]), tripo)).toEqual(['', 'left', 'back', 'right', 'front']);
    expect(viewChoicesFor(['', 'left'], new Set([0]), rodin)).toEqual(['', 'left']);
  });
  it('validates the required view, uniqueness and count against the target', () => {
    const tripo = { mode: 'labelled' as const, views, firstViewOnly: false, requiredView: 'front', minPictures: 2, maxPictures: 4 };
    expect(validViewChoices(['front', 'left'], tripo)).toBe(true);
    expect(validViewChoices(['front', '', 'back'], tripo)).toBe(true);
    expect(validViewChoices(['left', 'back'], tripo)).toBe(false);
    expect(validViewChoices(['front', 'front'], tripo)).toBe(false);
    expect(validViewChoices(['front', '', ''], tripo)).toBe(false);
    expect(validViewChoices(['front', 'left', 'back'], { ...tripo, maxPictures: 2 })).toBe(false);
    // #752: the required view comes from the projection, and an ordered model's lower bound is its own (Meshy: 1).
    const ordered = multiviewOffering([meshy()])!;
    expect(validViewChoices(['front', ''], ordered)).toBe(true);
    expect(validViewChoices(['back', 'front'], ordered)).toBe(true);
    expect(validViewChoices(['left', 'back'], ordered)).toBe(false);
    expect(validViewChoices(['left', 'back'], { ...tripo, requiredView: 'left' })).toBe(true);
  });
  it('holds a Legacy ordered model to a contiguous prefix of its views and its own lower bound (#797 review)', () => {
    const old = multiviewOffering([legacyMulti()])!;
    expect(old).toMatchObject({ mode: 'ordered', firstViewOnly: false, minPictures: 2 });
    expect(validViewChoices(['front', 'left'], old)).toBe(true);
    expect(validViewChoices(['front', 'left', 'back'], old)).toBe(true);
    expect(validViewChoices(['front', '', 'left'], old)).toBe(true);
    expect(validViewChoices(['front', 'back'], old)).toBe(false);
    expect(validViewChoices(['left', 'front'], old)).toBe(false);
    expect(validViewChoices(['front', 'left', 'right'], old)).toBe(false);
    expect(validViewChoices(['front', ''], old)).toBe(false);
    // A declared ordered model (first_view_only) still takes any set with the front.
    const declared = multiviewOffering([meshy()])!;
    expect(declared.firstViewOnly).toBe(true);
    expect(validViewChoices(['front', 'back'], declared)).toBe(true);
  });
  it('words the chosen views in picture order', () => {
    expect(chosenViewLabels(['front', '', 'back'], views)).toEqual(['正面', '背面']);
  });
});

describe('asset addresses', () => {
  it('reads input assets and generated pictures, ignoring query strings and origins', () => {
    expect(assetFromURL(routes, '/api/v1/assets/a1?x=1')).toEqual({ assetId: 'a1' });
    expect(assetFromURL(routes, 'https://h/api/v1/tasks/t1/assets/a2')).toEqual({ assetId: 'a2', taskId: 't1' });
    expect(assetFromURL(routes, 'data:image/png;base64,AAAA')).toBeNull();
  });
  it('builds the request from chosen pictures only', () => {
    const urls = ['/api/v1/assets/a1', '/api/v1/tasks/t1/assets/a2', '/api/v1/assets/a3'];
    expect(buildMultiviewRequest(routes, 'm1', urls, ['front', 'left', ''])).toEqual({
      model: 'm1', views: [{ view: 'front', assetId: 'a1' }, { view: 'left', taskId: 't1', assetId: 'a2' }],
    });
    expect(buildMultiviewRequest(routes, 'm1', ['data:image/png;base64,AA', urls[0]], ['front', 'left'])).toBeNull();
  });
});
