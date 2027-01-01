import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { OfferingWire } from '@/lib/agent-offerings';
import { actionParameter, actionValue, chooseProcessingSource, faceBudgetDefaults, chooseProjectedProcessingSource, prerequisiteRefusal, processingPrerequisite, processingSourceSteps, sourceRefusals, inputImageParameter, isActionParameter, isSourceParameter, sourceParameterRole, consentField, panelFields, visibleOfferingFields, type ProcessingSourceTask } from './processing-source';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ProductSchema } from '@/lib/product-schema';
const states = (defaultCatalog.application as unknown as ProductSchema).task_states;

const asset = { id: 'asset-a', role: 'model', variant: 'glb', delivery: 'required', ordinal: 0, mediaType: 'model/gltf-binary', size: 100, url: '/assets/a', kind: 'model' as const };
const task: ProcessingSourceTask = { id: 'task-a', capability: 'text-to-3d', provider_id: 'provider-a', state: 'SUCCEEDED', assets: [asset] };
const offering = (parameters: OfferingWire['parameters']): OfferingWire => ({ id: 'processing', revision: '1', provider_id: 'provider-b', provider_name: 'B', model_id: 'model', model_name: 'Model', capability: 'remesh', available: true, parameters });

describe('chooseProcessingSource', () => {
  it('passes the owned local asset across providers', () => {
    expect(chooseProcessingSource(states, offering([{ name: 'source_asset', label: 'model', type: 'asset', max_bytes: 100 }]), task, asset)).toEqual({ sourceRole: 'source_asset', value: 'asset-a' });
  });
  it('takes only a task whose state the Schema task_states call a success (#665)', () => {
    const parameters: OfferingWire['parameters'] = [{ name: 'source_asset', label: 'model', type: 'asset', max_bytes: 100 }];
    expect(chooseProcessingSource(states, offering(parameters), { ...task, state: 'RUNNING' }, asset)).toBeNull();
    expect(chooseProcessingSource(states, offering(parameters), { ...task, state: 'FAILED' }, asset)).toBeNull();
    const renamed = states.map((state) => (state.outcome === 'success' ? { ...state, internal_state: 'DONE', public_state: 'DONE' } : state));
    expect(chooseProcessingSource(renamed, offering(parameters), { ...task, state: 'DONE' }, asset)).toEqual({ sourceRole: 'source_asset', value: 'asset-a' });
    expect(chooseProcessingSource(renamed, offering(parameters), task, asset)).toBeNull();
  });
  it('rejects an incompatible asset and a cross-provider task reference', () => {
    expect(chooseProcessingSource(states, offering([
      { name: 'source_asset', label: 'model', type: 'asset', max_bytes: 99 },
      { name: 'source_task', label: 'task', type: 'task', same_provider: true },
    ]), task, asset)).toBeNull();
  });
  it('permits only the declared same-provider task capability', () => {
    const animation = { ...offering([{ name: 'source_task', label: 'task', type: 'task', same_provider: true, task_capabilities: ['rigging'] }]), provider_id: 'provider-a' };
    expect(chooseProcessingSource(states, animation, task, asset)).toBeNull();
    expect(chooseProcessingSource(states, animation, { ...task, capability: 'rigging' }, asset)).toEqual({ sourceRole: 'source_task', value: 'task-a' });
  });
  it('prefers a declared same-provider task over its output asset', () => {
    const sameProvider = { ...offering([
      { name: 'source_asset', label: 'model', type: 'asset' },
      { name: 'source_task', label: 'task', type: 'task', same_provider: true, task_capabilities: ['text-to-3d'] },
    ]), provider_id: 'provider-a' };
    expect(chooseProcessingSource(states, sameProvider, task, asset)).toEqual({ sourceRole: 'source_task', value: 'task-a' });
    expect(chooseProcessingSource(states, sameProvider, { ...task, provider_id: 'provider-c' }, asset)).toEqual({ sourceRole: 'source_asset', value: 'asset-a' });
  });
  it('never uses unfinished tasks or unsaved assets', () => {
    const remesh = offering([{ name: 'source_asset', label: 'model', type: 'asset' }]);
    expect(chooseProcessingSource(states, remesh, { ...task, state: 'MATERIALIZING' }, asset)).toBeNull();
    expect(chooseProcessingSource(states, remesh, task, { ...asset, id: '' })).toBeNull();
  });
  it('resolves semantically declared sources with arbitrary parameter names', () => {
    const renamed = offering([
      { name: 'input_model', label: 'model', type: 'asset', semantic: 'source-asset' },
      { name: 'input_task', label: 'task', type: 'task', semantic: 'source-task', same_provider: true, task_capabilities: ['text-to-3d'] },
    ]);
    expect(chooseProcessingSource(states, { ...renamed, provider_id: 'provider-a' }, task, asset)).toEqual({ sourceRole: 'source_task', value: 'task-a' });
    expect(chooseProcessingSource(states, renamed, { ...task, provider_id: 'provider-c' }, asset)).toEqual({ sourceRole: 'source_asset', value: 'asset-a' });
  });
  it('declared non-source semantics override legacy name fallback', () => {
    expect(sourceParameterRole({ name: 'source_assets', label: '图片', type: 'asset-array', semantic: 'reference-image' })).toBeNull();
    expect(isSourceParameter({ name: 'source_assets', label: '图片', type: 'asset-array' })).toBe(true);
    expect(isSourceParameter({ name: 'topology', label: '拓扑', type: 'select' })).toBe(false);
  });
  it('locates the action parameter by semantic with name fallback', () => {
    const wire = { ...offering([]) };
    expect(actionParameter({ ...wire, parameters: [{ name: 'action_id', label: '动作', type: 'number', semantic: 'action' }] })?.name).toBe('action_id');
    expect(actionParameter({ ...wire, parameters: [{ name: 'action_id', label: '动作', type: 'number' }] })?.name).toBe('action_id');
    expect(actionParameter({ ...wire, parameters: [{ name: 'topology', label: '拓扑', type: 'select' }] })).toBeUndefined();
    expect(actionParameter({ ...wire, parameters: [{ name: 'action_id', label: '动作', type: 'number' }, { name: 'move', label: '动作', type: 'number', semantic: 'action' }] })?.name).toBe('move');
  });
  it('submits a numeric action as a number and a named preset as the string it is (#277)', () => {
    expect(actionValue({ type: 'number' }, '14')).toBe(14);
    expect(actionValue({ type: 'select' }, 'preset:quadruped:walk')).toBe('preset:quadruped:walk');
    expect(actionValue({ type: 'select' }, 'preset:walk')).toBe('preset:walk');
  });
});

describe('visibleOfferingFields', () => {
  it('hides source and action parameters from the generic parameter form', () => {
    const animation = offering([
      { name: 'input_task', label: 'task', type: 'task', semantic: 'source-task', same_provider: true },
      { name: 'action_id', label: 'action', type: 'number', semantic: 'action' },
      { name: 'quality', label: 'quality', type: 'select' },
    ]);
    expect(visibleOfferingFields(animation).map((parameter) => parameter.name)).toEqual(['quality']);
  });
  it('hides every declared action parameter, not only the first match', () => {
    expect(visibleOfferingFields(offering([
      { name: 'first_action', label: 'a', type: 'number', semantic: 'action' },
      { name: 'second_action', label: 'b', type: 'number', semantic: 'action' },
      { name: 'quality', label: 'q', type: 'select' },
    ])).map((parameter) => parameter.name)).toEqual(['quality']);
    expect(isActionParameter({ name: 'action_id', label: 'a', type: 'number' })).toBe(true);
    expect(isActionParameter({ name: 'action_id', label: 'a', type: 'number', semantic: 'reference-image' })).toBe(false);
  });
  it('hides the legacy action parameter by name fallback', () => {
    const legacy = offering([
      { name: 'source_asset', label: 'model', type: 'asset' },
      { name: 'action_id', label: 'action', type: 'number' },
    ]);
    expect(visibleOfferingFields(legacy).map((parameter) => parameter.name)).toEqual([]);
  });
  it('does not hide a declared non-source parameter that merely looks like a source', () => {
    expect(visibleOfferingFields(offering([
      { name: 'source_assets', label: '图片', type: 'asset-array', semantic: 'reference-image' },
      { name: 'expand', label: '扩展', type: 'number' },
    ])).map((parameter) => parameter.name)).toEqual(['source_assets', 'expand']);
  });
});

describe('inputImageParameter', () => {
  it('resolves the declared input image parameter with either asset arity', () => {
    expect(inputImageParameter(offering([
      { name: 'source_assets', label: '图片', type: 'asset-array', semantic: 'reference-image' },
    ]))?.name).toBe('source_assets');
    expect(inputImageParameter(offering([
      { name: 'input_image', label: '图片', type: 'asset', semantic: 'reference-image' },
    ]))?.name).toBe('input_image');
  });
  it('refuses to guess when the declaration is missing or ambiguous', () => {
    expect(inputImageParameter(offering([{ name: 'format', label: '格式', type: 'select' }]))).toBeUndefined();
    expect(inputImageParameter(offering([
      { name: 'first', label: '图', type: 'asset', semantic: 'reference-image' },
      { name: 'second', label: '图', type: 'asset', semantic: 'reference-image' },
    ]))).toBeUndefined();
  });
});

describe('inputImageParameter arity guard', () => {
  it('refuses offerings that require more than one input image', () => {
    expect(inputImageParameter(offering([
      { name: 'source_assets', label: '图片', type: 'asset-array', semantic: 'reference-image', min_items: 2 },
    ]))).toBeUndefined();
    expect(inputImageParameter(offering([
      { name: 'source_assets', label: '图片', type: 'asset-array', semantic: 'reference-image', min_items: 1 },
    ]))?.name).toBe('source_assets');
  });
});

describe('the extra-credit consent of the processing panel', () => {
  const hiddenConsent = { name: 'authorize_extra_credits', label: '同意额外积分消耗', type: 'boolean', presentation: { surface: 'hidden', control: 'boolean' } };
  const conversion = {
    ...offering([
      { name: 'source_asset', label: 'model', type: 'asset' },
      { name: 'quad', label: '四边面', type: 'boolean', presentation: { surface: 'provider', control: 'boolean' } },
      hiddenConsent,
    ]),
    extra_credit_consent_parameter: 'authorize_extra_credits',
  };

  it('keeps the flag out of the generic form, which the Agent and session settings share', () => {
    expect(visibleOfferingFields(conversion).map((parameter) => parameter.name)).toEqual(['quad']);
  });

  it('still gives the panel its own checkbox, so a direct submission is never silently charged', () => {
    expect(consentField(conversion)).toMatchObject({ name: 'authorize_extra_credits', label: '同意额外积分消耗', type: 'boolean' });
    expect(panelFields(conversion).map((parameter) => parameter.name)).toEqual(['quad', 'authorize_extra_credits']);
  });

  it('adds nothing for an Offering without a consent flag, and never twice', () => {
    expect(consentField(offering([{ name: 'quality', label: 'q', type: 'select' }]))).toBeNull();
    const shown = { ...conversion, parameters: conversion.parameters.map((parameter) => parameter.name === 'authorize_extra_credits'
      ? { ...parameter, presentation: { surface: 'provider', control: 'boolean' } } : parameter) };
    expect(panelFields(shown).filter((parameter) => parameter.name === 'authorize_extra_credits')).toHaveLength(1);
  });
});

describe('asset-backed task sources', () => {
  const gltf = { ...asset, id: 'converted', variant: 'gltf', mediaType: 'model/gltf+json' };
  const local: ProcessingSourceTask = { ...task, capability: 'format-conversion', offering_id: 'local/forward', assets: [gltf] };
  const reverse = offering([{ name: 'source_task', label: 'source', type: 'task', semantic: 'source-task', task_source_kind: 'assets', task_offerings: ['local/forward'], task_capabilities: ['format-conversion'], media_types: ['model/gltf+json'], extensions: ['.gltf'], max_bytes: 100 }]);
  it('permits the unique declared asset across providers without an upstream job', () => {
    expect(chooseProcessingSource(states, reverse, local, gltf)).toEqual({ sourceRole: 'source_task', value: local.id });
  });
  it.each(['offering', 'capability', 'provider', 'multiple', 'size', 'media', 'extension', 'chosen'] as const)('rejects an incompatible %s without falling back', (reason) => {
    let source = local;
    let selected = gltf;
    let target = reverse;
    if (reason === 'offering') source = { ...local, offering_id: 'unrelated' };
    if (reason === 'capability') source = { ...local, capability: 'text-to-3d' };
    if (reason === 'provider') target = { ...reverse, parameters: [{ ...reverse.parameters[0], same_provider: true }] };
    if (reason === 'multiple') source = { ...local, assets: [gltf, { ...gltf, id: 'another' }] };
    if (reason === 'size') source = { ...local, assets: [{ ...gltf, size: 101 }] };
    if (reason === 'media') source = { ...local, assets: [{ ...gltf, mediaType: 'model/gltf-binary' }] };
    if (reason === 'extension') target = { ...reverse, parameters: [{ ...reverse.parameters[0], extensions: ['.fbx'] }] };
    if (reason === 'chosen') selected = { ...gltf, id: 'another' };
    expect(chooseProcessingSource(states, target, source, selected)).toBeNull();
  });
  it('ignores unrelated output files while requiring the same unique model', () => {
    expect(chooseProcessingSource(states, reverse, { ...local, assets: [gltf, { ...asset, id: 'binary' }] }, gltf)).toEqual({ sourceRole: 'source_task', value: local.id });
  });
  it('keeps the existing upstream-job provider boundary', () => {
    expect(chooseProcessingSource(states, { ...reverse, parameters: [{ ...reverse.parameters[0], task_source_kind: 'upstream_job' }] }, local, gltf)).toBeNull();
  });
});

 it('keeps native-upload-only routes unavailable for Task assets', () => {
  const target = offering([{ name: 'source_asset', type: 'asset', label: 'upload', uploaded_model: {profile_id: 'static-glb-v1', native_only: true} }]);
  expect(chooseProcessingSource(states, target, task, asset)).toBeNull();
 });

describe('predicted processing sources use declarations, never invented saved bytes', () => {
  const forward: OfferingWire = { ...offering([{ name: 'source_asset', label: 'source', type: 'asset', media_types: ['model/gltf-binary'], max_bytes: 100 }]), id: 'local/forward', capability: 'format-conversion',
    outputs: [{ role: 'model', variant: 'gltf', minimum: 1, media_types: ['model/gltf+json'], max_bytes: 200 }] };
  const reverse: OfferingWire = { ...offering([{ name: 'saved_model', label: 'source', type: 'task', semantic: 'source-task', task_source_kind: 'assets', task_offerings: ['local/forward'], task_capabilities: ['format-conversion'], media_types: ['model/gltf+json'], extensions: ['.gltf'], max_bytes: 200 }]), provider_id: 'other', capability: 'reverse' };

  it('predicts the exact declared cross-provider assets input without a Task or asset value', () => {
    expect(chooseProjectedProcessingSource(reverse, forward)).toEqual({ sourceRole: 'source_task', parameter: 'saved_model' });
  });

  it.each(['offering', 'capability', 'provider', 'multiple', 'optional', 'minimum', 'dynamic', 'variant', 'media', 'mixed-media', 'budget', 'unbounded', 'no-output'] as const)('rejects the incompatible %s declaration', (reason) => {
    let source = structuredClone(forward);
    let target = structuredClone(reverse);
    const output = source.outputs![0] as Record<string, unknown>;
    if (reason === 'offering') source.id = 'unrelated';
    if (reason === 'capability') source.capability = 'rigging';
    if (reason === 'provider') target.parameters[0].same_provider = true;
    if (reason === 'multiple') source.outputs!.push({ ...output });
    if (reason === 'optional') output.delivery = 'optional';
    if (reason === 'minimum') output.minimum = 2;
    if (reason === 'dynamic') output.variant_from = 'format';
    if (reason === 'variant') output.variant = 'fbx';
    if (reason === 'media') output.media_types = ['model/gltf-binary'];
    if (reason === 'mixed-media') output.media_types = ['model/gltf+json', 'model/gltf-binary'];
    if (reason === 'budget') output.max_bytes = 201;
    if (reason === 'unbounded') delete output.max_bytes;
    if (reason === 'no-output') source.outputs = [];
    expect(chooseProjectedProcessingSource(target, source)).toBeNull();
  });

  it('preserves legacy same-provider tasks and asset MIME selection without imposing task-assets budgets', () => {
    const source = { ...forward, outputs: [{ role: 'model', media_types: ['model/gltf+json'] }, { role: 'model', media_types: ['model/gltf-binary'] }] };
    const legacy = { ...reverse, provider_id: source.provider_id, parameters: [{ ...reverse.parameters[0], task_source_kind: 'upstream_job' as const }] };
    expect(chooseProjectedProcessingSource(legacy, source)?.sourceRole).toBe('source_task');
    expect(chooseProjectedProcessingSource({ ...legacy, provider_id: 'different' }, source)).toBeNull();
    const assetTarget = offering([{ name: 'model', label: 'source', type: 'asset', semantic: 'source-asset', media_types: ['model/gltf-binary'] }]);
    expect(chooseProjectedProcessingSource(assetTarget, source)).toEqual({ sourceRole: 'source_asset', parameter: 'model' });
    expect(chooseProjectedProcessingSource({ ...assetTarget, parameters: [{ ...assetTarget.parameters[0], uploaded_model: { profile_id: 'static', native_only: true } }] }, source)).toBeNull();
  });

  it('uses real bytes only for the first step and declarations thereafter', () => {
    const steps = processingSourceSteps(states, [{ id: 'format-conversion' }, { id: 'reverse' }], ['format-conversion', 'reverse'], { 'format-conversion': [forward], reverse: [reverse] }, task, asset);
    expect(steps.map((step) => step.route?.sourceRole)).toEqual(['source_asset', 'source_task']);
    expect(steps[1].route).not.toHaveProperty('value');
    expect(processingSourceSteps(states, [{ id: 'format-conversion' }], ['format-conversion'], { 'format-conversion': [forward] }, { ...task, state: 'RUNNING' }, asset)[0].route).toBeNull();
  });

  it('defaults to the first compatible Offering, as the Agent plan tool does, and lists only compatible ones (#321)', () => {
    const incompatible = { ...reverse, id: 'first', parameters: [{ ...reverse.parameters[0], task_offerings: ['unrelated'] }] };
    const unavailable = { ...reverse, id: 'off', available: false };
    const second = { ...reverse, id: 'second' };
    const steps = processingSourceSteps(states, [{ id: 'format-conversion' }, { id: 'reverse' }], ['format-conversion', 'reverse'], { 'format-conversion': [forward], reverse: [unavailable, incompatible, reverse, second] }, task, asset);
    expect(steps[1].offering.id).toBe(reverse.id);
    expect(steps[1].route).toEqual({ sourceRole: 'source_task', parameter: 'saved_model' });
    expect(steps[1].choices.map((choice) => choice.id)).toEqual([reverse.id, 'second']);
    expect(steps[0].choices.map((choice) => choice.id)).toEqual([forward.id]);
  });

  it('keeps the first available Offering with no route when none is compatible', () => {
    const incompatible = { ...reverse, id: 'first', parameters: [{ ...reverse.parameters[0], task_offerings: ['unrelated'] }] };
    const steps = processingSourceSteps(states, [{ id: 'format-conversion' }, { id: 'reverse' }], ['format-conversion', 'reverse'], { 'format-conversion': [forward], reverse: [{ ...reverse, available: false }, incompatible] }, task, asset);
    expect(steps[1].offering.id).toBe('first');
    expect(steps[1].route).toBeNull();
    expect(steps[1].choices).toEqual([]);
  });

  it('honours an explicit choice and binds the next step to the chosen Offering', () => {
    // Two compatible first steps; only the second one's declared output feeds the next step.
    const plainForward = { ...forward, id: 'local/plain', outputs: [{ role: 'model', variant: 'glb', minimum: 1, media_types: ['model/gltf-binary'], max_bytes: 200 }] };
    const offerings = { 'format-conversion': [plainForward, forward], reverse: [reverse] };
    const capabilities = [{ id: 'format-conversion' }, { id: 'reverse' }];
    const plain = processingSourceSteps(states, capabilities, ['format-conversion', 'reverse'], offerings, task, asset, { 'format-conversion': 'local/plain' });
    expect(plain[0].offering.id).toBe('local/plain');
    expect(plain[0].choices.map((choice) => choice.id)).toEqual(['local/plain', 'local/forward']);
    expect(plain[1].route).toBeNull();
    expect(plain[1].previous).toEqual({ capability: 'format-conversion', offering: plainForward, services: [forward] });
    const chosen = processingSourceSteps(states, capabilities, ['format-conversion', 'reverse'], offerings, task, asset, { 'format-conversion': 'local/forward' });
    expect(chosen[0].offering.id).toBe('local/forward');
    expect(chosen[1].offering.id).toBe(reverse.id);
    expect(chosen[1].route).toEqual({ sourceRole: 'source_task', parameter: 'saved_model' });
  });

  it('falls back to the default when the chosen Offering is unavailable or no longer compatible', () => {
    const second = { ...forward, id: 'local/second' };
    const offerings = { 'format-conversion': [forward, { ...second, available: false }] };
    expect(processingSourceSteps(states, [{ id: 'format-conversion' }], ['format-conversion'], offerings, task, asset, { 'format-conversion': 'local/second' })[0].offering.id).toBe(forward.id);
    expect(processingSourceSteps(states, [{ id: 'format-conversion' }], ['format-conversion'], offerings, task, asset, { 'format-conversion': 'missing' })[0].offering.id).toBe(forward.id);
  });
});

describe('the rigging service chosen by default (#1493, #1495)', () => {
  const taskSource = (offerings: string[], capabilities: string[]) => ({ name: 'source_task', label: 'task', type: 'task' as const, semantic: 'source-task', same_provider: true,
    task_capabilities: capabilities, task_offerings: offerings });
  const service = (id: string, capability: string, parameters: OfferingWire['parameters'], limit?: number): OfferingWire => ({ id, revision: '1', provider_id: id.split('/')[0], provider_name: id.split('/')[0],
    model_id: id, model_name: id, capability, available: true, parameters, outputs: [{ role: 'model', media_types: ['model/gltf-binary'] }],
    ...(limit ? { source_model_limit: { max_triangles: limit, count_basis: 'triangles', max_bytes: 150_000_000 } } : {}) });
  const generated = taskSource(['tripo/gen'], ['text-to-3d']);
  const older = service('tripo/rigging', 'rigging', [generated], 100_000);
  const latest = service('tripo/rigging-v3', 'rigging', [generated], 100_000);
  const meshy = service('meshy/rigging', 'rigging', [{ name: 'source_asset', label: 'model', type: 'asset', semantic: 'source-asset', max_bytes: 73400320, media_types: ['model/gltf-binary'] }], 380_000);
  const tripoAnimation = service('tripo/animation', 'animation', [taskSource(['tripo/rigging-v3'], ['rigging'])]);
  const meshyAnimation = service('meshy/animation', 'animation', [taskSource(['meshy/rigging'], ['rigging'])]);
  const capabilities = [{ id: 'rigging' }, { id: 'animation' }];
  const offerings = { rigging: [older, latest, meshy], animation: [meshyAnimation, tripoAnimation] };
  const source: ProcessingSourceTask = { ...task, provider_id: 'tripo', capability: 'text-to-3d', offering_id: 'tripo/gen' };
  const plan = (selected: string[], triangles: number | undefined, chosen: Record<string, string> = {}, services = offerings) =>
    processingSourceSteps(states, capabilities, selected, services, source, { ...asset, triangles }, chosen);
  const ids = (steps: ReturnType<typeof plan>) => steps.map((step) => [step.offering.id, step.route !== null]);

  it('keeps the first service for rigging alone', () => {
    expect(ids(plan(['rigging'], 3000))).toEqual([['tripo/rigging', true]]);
  });
  it('takes the first rig the animation can use when animation follows', () => {
    expect(ids(plan(['rigging', 'animation'], 3000))).toEqual([['tripo/rigging-v3', true], ['tripo/animation', true]]);
    expect(ids(plan(['rigging', 'animation'], undefined))).toEqual([['tripo/rigging-v3', true], ['tripo/animation', true]]);
  });
  it('follows the animation service the person chose, and never changes a chosen rig', () => {
    expect(ids(plan(['rigging', 'animation'], 3000, { animation: 'meshy/animation' }))).toEqual([['meshy/rigging', true], ['meshy/animation', true]]);
    const kept = plan(['rigging', 'animation'], 3000, { rigging: 'tripo/rigging' });
    expect(ids(kept)).toEqual([['tripo/rigging', true], ['meshy/animation', false]]);
    expect(kept[1].previous?.services.map((choice) => choice.id)).toEqual(['tripo/rigging-v3', 'meshy/rigging']);
  });
  it('never picks a rig over its face limit, and the limit itself is allowed', () => {
    expect(ids(plan(['rigging', 'animation'], 100_001))).toEqual([['meshy/rigging', true], ['meshy/animation', true]]);
    expect(ids(plan(['rigging'], 100_001))).toEqual([['meshy/rigging', true]]);
    expect(ids(plan(['rigging'], 100_000))).toEqual([['tripo/rigging', true]]);
  });
  it('names the face limit only for a service that would take the model with fewer faces', () => {
    const kinds = (from: ProcessingSourceTask, triangles: number) =>
      sourceRefusals(states, offerings.rigging, from, { ...asset, triangles }).map((refusal) => [refusal.offering.id, refusal.kind]);
    expect(kinds(source, 200_000)).toEqual([['tripo/rigging', 'face_limit'], ['tripo/rigging-v3', 'face_limit']]);
    const other = { ...source, provider_id: 'meshy', offering_id: 'meshy/gen' };
    expect(kinds(other, 200_000)).toEqual([['tripo/rigging', 'needs_task'], ['tripo/rigging-v3', 'needs_task']]);
    expect(kinds(other, 400_000)).toEqual([['tripo/rigging', 'needs_task'], ['tripo/rigging-v3', 'needs_task'], ['meshy/rigging', 'face_limit']]);
  });
  it('blocks the animation when no rig takes the model, and says when none of them feeds it', () => {
    expect(plan(['rigging', 'animation'], 380_001).map((step) => [step.route, step.blocked])).toEqual([[null, undefined], [null, true]]);
    const none = plan(['rigging', 'animation'], 3000, {}, { rigging: [older], animation: [tripoAnimation] });
    expect(none[1].previous).toEqual({ capability: 'rigging', offering: older, services: [] });
  });
});

describe('a step the current model cannot feed (#321 E)', () => {
  // A Rodin result over the asset limits: Meshy services accept up to 60 MB, or their own tasks.
  const rodin: ProcessingSourceTask = { ...task, provider_id: 'hyper3d', capability: 'text-to-3d' };
  const big = { ...asset, size: 110 * 1024 * 1024 };
  const meshyAsset = (id: string, capability: string): OfferingWire => ({
    ...offering([
      { name: 'source_task', label: 'task', type: 'task', semantic: 'source-task', same_provider: true, task_capabilities: ['text-to-3d', 'image-to-3d', 'remesh', 'retexture'] },
      { name: 'source_asset', label: 'model', type: 'asset', semantic: 'source-asset', max_bytes: 62914560 },
    ]), id, capability, provider_id: 'meshy', provider_name: 'Meshy', model_name: id,
    outputs: [{ role: 'model', variant: 'glb', minimum: 1, media_types: ['model/gltf-binary'], max_bytes: 100 * 1024 * 1024 }],
  });
  const remesh = meshyAsset('meshy-remesh', 'remesh');
  const retexture = meshyAsset('meshy-retexture', 'retexture');
  const hyper3dTexture: OfferingWire = { ...offering([{ name: 'source_asset', label: 'model', type: 'asset', semantic: 'source-asset', max_bytes: 10485760, media_types: ['model/gltf-binary'] }]),
    id: 'hyper3d-texture', capability: 'retexture', provider_id: 'hyper3d', provider_name: 'Hyper3D', model_name: 'Texture' };
  const tripoTexture: OfferingWire = { ...offering([{ name: 'source_task', label: 'task', type: 'task', semantic: 'source-task', same_provider: true, task_capabilities: ['text-to-3d', 'image-to-3d'], task_source_kind: 'upstream_job' }]),
    id: 'tripo-texture', capability: 'retexture', provider_id: 'tripo', provider_name: 'Tripo3D', model_name: 'Texture' };
  const offerings = { remesh: [remesh], retexture: [retexture, hyper3dTexture, tripoTexture] };
  const capabilities = [{ id: 'remesh' }, { id: 'retexture' }];

  it('does not bring in a prerequisite step that cannot run on the model either', () => {
    expect(processingPrerequisite(states, 'retexture', capabilities, offerings, rodin, big)).toBeNull();
  });

  it('still brings in a prerequisite that runs on the model and feeds the step', () => {
    const rigging: OfferingWire = { ...offering([{ name: 'source_asset', label: 'model', type: 'asset', semantic: 'source-asset', max_bytes: 200 }]), id: 'rig', capability: 'rigging', provider_id: 'meshy',
      outputs: [{ role: 'model', variant: 'glb', minimum: 1, media_types: ['model/gltf-binary'], max_bytes: 100 }] };
    const animation: OfferingWire = { ...offering([{ name: 'source_task', label: 'task', type: 'task', semantic: 'source-task', same_provider: true, task_capabilities: ['rigging'] }]), id: 'anim', capability: 'animation', provider_id: 'meshy' };
    expect(processingPrerequisite(states, 'animation', [{ id: 'rigging' }, { id: 'animation' }], { rigging: [rigging], animation: [animation] }, task, asset)).toBe('rigging');
    // A step the model feeds directly needs none.
    expect(processingPrerequisite(states, 'rigging', [{ id: 'rigging' }, { id: 'animation' }], { rigging: [rigging], animation: [animation] }, task, asset)).toBeNull();
  });

  it('names why each available service refuses the model', () => {
    expect(sourceRefusals(states, [retexture, hyper3dTexture, tripoTexture, { ...retexture, id: 'off', available: false }], rodin, big)).toEqual([
      { offering: retexture, kind: 'too_large', limit: 62914560 },
      { offering: hyper3dTexture, kind: 'too_large', limit: 10485760 },
      { offering: tripoTexture, kind: 'needs_task', capabilities: ['text-to-3d', 'image-to-3d'] },
    ]);
    expect(sourceRefusals(states, [hyper3dTexture], rodin, { ...asset, mediaType: 'application/zip' })).toEqual([{ offering: hyper3dTexture, kind: 'media' }]);
  });

  // #326: an expired Meshy Rigging result whose rigged character (105 MB) is over Meshy Rigging's 60 MB: animating it
  // through "rig first" is not possible, so nothing is brought in, and the panel says why and what works.
  it('says why a prerequisite step cannot run on the model either', () => {
    const rigging: OfferingWire = { ...meshyAsset('meshy-rigging', 'rigging'),
      outputs: [{ role: 'model', variant: 'rigged_character_glb_url', minimum: 1, media_types: ['model/gltf-binary'], max_bytes: 100 }] };
    const animation: OfferingWire = { ...offering([{ name: 'source_task', label: 'task', type: 'task', semantic: 'source-task', same_provider: true, task_capabilities: ['rigging'], upstream_job_max_age_seconds: 172800 }]),
      id: 'meshy-animation', capability: 'animation', provider_id: 'meshy' };
    const rig: ProcessingSourceTask = { ...task, provider_id: 'meshy', capability: 'rigging', created_at: '2026-10-13T00:00:00Z' };
    const character = { ...asset, size: 105_271_888 };
    const all = { rigging: [rigging], animation: [animation] };
    const caps = [{ id: 'rigging' }, { id: 'animation' }];
    expect(processingPrerequisite(states, 'animation', caps, all, rig, character)).toBeNull();
    expect(prerequisiteRefusal(states, 'animation', caps, all, rig, character)).toEqual({
      capability: 'rigging', refusals: [{ offering: rigging, kind: 'too_large', limit: 62914560 }],
    });
    // A rigged character that fits is rigged again first, and there is nothing to explain.
    const small = { ...asset, size: 30_000_000 };
    expect(processingPrerequisite(states, 'animation', caps, all, rig, small)).toBe('rigging');
    expect(prerequisiteRefusal(states, 'animation', caps, all, rig, small)).toBeNull();
  });

  it('does not judge a step after one that cannot run by the first step\'s fallback', () => {
    const steps = processingSourceSteps(states, capabilities, ['remesh', 'retexture'], offerings, rodin, big);
    expect(steps[0].route).toBeNull();
    expect(steps[1].route).toBeNull();
    expect(steps[1].choices).toEqual([]);
    expect(steps[1].blocked).toBe(true);
    expect(steps[0].blocked).toBeFalsy();
  });
});

// #325: the Provider keeps its own task only for the Schema's declared age; past it the saved file goes instead.
describe('an expired original task', () => {
  const now = Date.parse('2026-10-22T12:00:00Z');
  const created = (hours: number) => new Date(now - hours * 3600 * 1000).toISOString();
  const retexture = { ...offering([
    { name: 'source_task', label: 'task', type: 'task', semantic: 'source-task', same_provider: true, task_capabilities: ['text-to-3d', 'retexture'], upstream_job_max_age_seconds: 172800 },
    { name: 'source_asset', label: 'model', type: 'asset', semantic: 'source-asset', max_bytes: 1000 },
  ]), provider_id: 'provider-a', capability: 'retexture' };
  const animation = { ...offering([
    { name: 'source_task', label: 'task', type: 'task', semantic: 'source-task', same_provider: true, task_capabilities: ['rigging'], upstream_job_max_age_seconds: 172800 },
  ]), provider_id: 'provider-a', capability: 'animation' };

  it('keeps the original task while it is fresh', () => {
    expect(chooseProcessingSource(states, retexture, { ...task, created_at: created(47) }, asset, now)).toEqual({ sourceRole: 'source_task', value: 'task-a' });
    expect(chooseProcessingSource(states, retexture, task, asset, now)).toEqual({ sourceRole: 'source_task', value: 'task-a' });
  });
  it('uses the saved file once the original task is past its age, for generation and processing results alike', () => {
    for (const capability of ['text-to-3d', 'retexture']) {
      expect(chooseProcessingSource(states, retexture, { ...task, capability, created_at: created(48) }, asset, now))
        .toEqual({ sourceRole: 'source_asset', value: 'asset-a', taskExpired: true });
    }
  });
  // #326 N1: a recovered result's job is its failed source's, and a job the provider answered 404 for is gone.
  it('counts the age from the task that holds the job, and treats a gone job as expired', () => {
    const recovered = { ...task, created_at: created(30), upstream_job_created_at: created(60) };
    expect(chooseProcessingSource(states, retexture, recovered, asset, now)).toEqual({ sourceRole: 'source_asset', value: 'asset-a', taskExpired: true });
    const gone = { ...task, created_at: created(1), upstream_job_gone: true };
    expect(chooseProcessingSource(states, retexture, gone, asset, now)).toEqual({ sourceRole: 'source_asset', value: 'asset-a', taskExpired: true });
    expect(chooseProcessingSource(states, animation, { ...gone, capability: 'rigging' }, asset, now)).toBeNull();
  });
  it('refuses a service that takes only the original task and says the task expired', () => {
    const rig = { ...task, capability: 'rigging', created_at: created(120) };
    expect(chooseProcessingSource(states, animation, rig, asset, now)).toBeNull();
    expect(sourceRefusals(states, [animation], rig, asset, now)).toEqual([{ offering: animation, kind: 'expired' }]);
    expect(chooseProcessingSource(states, animation, { ...rig, created_at: created(1) }, asset, now)).toEqual({ sourceRole: 'source_task', value: 'task-a' });
  });
});

describe('Meshy extension steps: task ID first, local file as fallback, Remesh before a face limit (#93)', () => {
  const meshyTask: ProcessingSourceTask = { ...task, provider_id: 'meshy', capability: 'image-to-3d', offering_id: 'meshy/meshy-7.1/image-to-3d', created_at: '2026-11-04T00:00:00Z' };
  const big = { ...asset, size: 31_270_000 };
  const sourceTask = { name: 'source_task', label: 'task', type: 'task' as const, semantic: 'source-task', same_provider: true, wire_name: 'input_task_id',
    upstream_job_max_age_seconds: 172800, task_capabilities: ['text-to-3d', 'image-to-3d', 'remesh', 'retexture'],
    task_offerings: ['meshy/meshy-7.1/image-to-3d', 'meshy/processing/remesh', 'meshy/processing/retexture'] };
  const sourceAsset = { name: 'source_asset', label: 'model', type: 'asset' as const, semantic: 'source-asset', max_bytes: 73400320, media_types: ['model/gltf-binary'] };
  const uv: OfferingWire = { id: 'meshy/processing/uv-unwrap', revision: '1', provider_id: 'meshy', provider_name: 'Meshy AI', model_id: 'uv', model_name: 'Meshy UV Unwrap',
    capability: 'uv-unwrap', available: true, parameters: [sourceTask, sourceAsset], source_model_limit: { max_triangles: 40000, count_basis: 'triangles' } };
  const remesh: OfferingWire = { id: 'meshy/processing/remesh', revision: '1', provider_id: 'meshy', provider_name: 'Meshy AI', model_id: 'remesh', model_name: 'Meshy Remesh',
    capability: 'remesh', available: true, parameters: [sourceTask, sourceAsset,
      { name: 'topology', label: 'topology', type: 'select', default: 'quad' },
      { name: 'target_polycount', label: 'faces', type: 'number', default: 300000, minimum: 100, maximum: 300000 }],
    output_triangles: { count_parameter: 'target_polycount', topology_parameter: 'topology', triangles_per_face: { quad: 2, triangle: 1 } } };
  const retexture: OfferingWire = { ...remesh, id: 'meshy/processing/retexture', capability: 'retexture', output_triangles: undefined };
  const capabilities = [{ id: 'remesh' }, { id: 'retexture' }, { id: 'uv-unwrap' }];
  const offerings = { remesh: [remesh], retexture: [retexture], 'uv-unwrap': [uv] };
  const now = Date.parse('2026-11-04T01:00:00Z');
  // #142: processingSourceSteps and processingPrerequisite read the clock themselves; pinned here, the
  // Meshy task stays inside its 48-hour retention whatever day the suite runs.
  beforeEach(() => { vi.useFakeTimers({ toFake: ['Date'] }); vi.setSystemTime(now); });
  afterEach(() => { vi.useRealTimers(); });

  it('names a same-connection Meshy task by its ID, whatever the file size', () => {
    expect(chooseProcessingSource(states, uv, meshyTask, big, now)).toEqual({ sourceRole: 'source_task', value: 'task-a' });
  });
  it('falls back to the saved file once the Meshy task is past its retention', () => {
    expect(chooseProcessingSource(states, uv, meshyTask, big, Date.parse('2026-11-07T00:00:00Z'))).toEqual({ sourceRole: 'source_asset', value: 'asset-a', taskExpired: true });
  });
  it('inlines another provider\'s model up to the declared 70 MiB', () => {
    expect(chooseProcessingSource(states, uv, { ...meshyTask, provider_id: 'tripo' }, big, now)).toEqual({ sourceRole: 'source_asset', value: 'asset-a' });
  });
  it('refuses a model over the face limit and brings in Remesh, not Retexture, first', () => {
    const dense = { ...big, triangles: 600000 };
    expect(chooseProcessingSource(states, uv, meshyTask, dense, now)).toBeNull();
    expect(sourceRefusals(states, [uv], meshyTask, dense, now)).toEqual([{ offering: uv, kind: 'face_limit', limit: 40000, faces: 600000 }]);
    expect(processingPrerequisite(states, 'uv-unwrap', capabilities, offerings, meshyTask, dense)).toBe('remesh');
    const steps = processingSourceSteps(states, capabilities, ['remesh', 'uv-unwrap'], offerings, meshyTask, dense);
    expect(steps.map((step) => [step.capability, step.route?.sourceRole])).toEqual([['remesh', 'source_task'], ['uv-unwrap', 'source_task']]);
  });
  it('an unmeasured model is never refused for faces; the server measures it', () => {
    expect(chooseProcessingSource(states, uv, meshyTask, big, now)).not.toBeNull();
  });
  it('starts Remesh at the most faces UV unwrap takes', () => {
    expect(faceBudgetDefaults(remesh, [uv], {})).toEqual({ target_polycount: 20000 });
    expect(faceBudgetDefaults(remesh, [uv], { topology: 'triangle' })).toEqual({ target_polycount: 40000 });
    expect(faceBudgetDefaults(remesh, [], {})).toEqual({});
    expect(faceBudgetDefaults(retexture, [uv], {})).toEqual({});
  });
  it('carries the face limit past a step that keeps the faces, and stops at one that sets its own', () => {
    expect(faceBudgetDefaults(remesh, [retexture, uv], {})).toEqual({ target_polycount: 20000 });
    expect(faceBudgetDefaults(remesh, [remesh, uv], {})).toEqual({});
  });
  it('divides by a decimal factor and keeps its binary noise from costing a face (#304)', () => {
    const decimal: OfferingWire = { ...remesh, output_triangles: { count_parameter: 'target_polycount', topology_parameter: 'topology', triangles_per_face: { quad: 2.2, triangle: 1 } } };
    const limitedTo = (maxTriangles: number): OfferingWire => ({ ...uv, source_model_limit: { max_triangles: maxTriangles, count_basis: 'triangles' } });
    expect(faceBudgetDefaults(decimal, [uv], {})).toEqual({ target_polycount: 18181 }); // 40000 / 2.2 = 18181.8
    expect(faceBudgetDefaults(decimal, [limitedTo(6600)], {})).toEqual({ target_polycount: 3000 }); // 6600 / 2.2 is 2999.9999999999995 in binary floating point
    expect(faceBudgetDefaults(decimal, [limitedTo(22000)], {})).toEqual({ target_polycount: 10000 });
    expect(faceBudgetDefaults(decimal, [uv], { topology: 'triangle' })).toEqual({ target_polycount: 40000 });
  });
});
