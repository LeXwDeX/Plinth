import { describe, expect, it, vi } from 'vitest';
import type { ProductSchema } from '@/lib/product-schema';
import { ModelInputUploadError, modelInputAccept, uploadModelInputSource } from './model-input-upload';

const schema = { runtime: { input_assets: { upload_field_name: 'sourceFile', upload_max_bytes: 20, api: { fields: { id: 'nativeID' } }, model_profile: { id: 'declared-profile', revision: '7', label: 'Declared model', description: 'Bounded profile', asset_type: 'model', extensions: ['.CUSTOM'], media_types: ['model/custom'], upload_media_type: 'model/custom', limits: { max_bytes: 12 } } }, http: { routes: { assets: '/configured/assets', asset_item: '/configured/assets/{assetID}' } } } } as unknown as ProductSchema;
const file = () => new File(['valid-bytes'], 'Character.CUSTOM', { type: '' });
const current = () => true;

describe('owned model input upload', () => {
  it('uses the declared profile, original bytes and native upload route, returning an asset-only reference', async () => {
    const fetcher = vi.fn(async () => new Response(JSON.stringify({ nativeID: 'asset/a b', media_type: 'model/custom', size: 11 }), { status: 201 }));
    const signal = new AbortController().signal;
    const result = await uploadModelInputSource(schema, file(), 'model_bytes', { isCurrent: current, signal }, fetcher);
    expect(result?.source).toEqual({ kind: 'input_asset', parameter: 'model_bytes', asset_id: 'asset/a b' });
    expect(result?.source).not.toHaveProperty('task_id');
    expect(result?.view).toMatchObject({ asset_id: 'asset/a b', original_filename: 'Character.CUSTOM', profile_id: 'declared-profile', state: 'ready' });
    expect(result?.url).toBe('/configured/assets/asset%2Fa%20b');
    const [url, options] = fetcher.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe('/configured/assets'); expect(options.method).toBe('POST'); expect(options.signal).toBe(signal);
    const uploaded = (options.body as FormData).get('sourceFile') as File;
    expect(uploaded.name).toBe('Character.CUSTOM'); expect(uploaded.type).toBe('model/custom'); expect(await uploaded.text()).toBe('valid-bytes');
    expect(modelInputAccept(schema.runtime.input_assets.model_profile!)).toBe('.CUSTOM,model/custom');
    expect(fetcher).toHaveBeenCalledOnce();
  });
  it('names the Offering parameter the file is for, with the Schema-declared query names (#1013)', async () => {
    const declared = structuredClone(schema); Object.assign(declared.runtime.input_assets.model_profile!, { target_offering_parameter: 'for_offering', target_parameter: 'for_parameter' });
    const fetcher = vi.fn(async () => new Response(JSON.stringify({ nativeID: 'a' }), { status: 201 }));
    await uploadModelInputSource(declared, file(), 'source asset', { isCurrent: current, offeringId: 'meshy/processing/remesh' }, fetcher);
    expect((fetcher.mock.calls[0] as unknown as [string])[0]).toBe('/configured/assets?for_offering=meshy%2Fprocessing%2Fremesh&for_parameter=source+asset');
    // Without an Offering, or when the Schema declares no query names, the upload is a general one.
    await uploadModelInputSource(declared, file(), 'source', { isCurrent: current }, fetcher);
    await uploadModelInputSource(schema, file(), 'source', { isCurrent: current, offeringId: 'meshy/processing/remesh' }, fetcher);
    expect(fetcher.mock.calls.slice(1).map(call => (call as unknown as [string])[0])).toEqual(['/configured/assets', '/configured/assets']);
  });
  it('does not invent a GLB whitelist when the declared extension changes', async () => {
    const fetcher = vi.fn();
    await expect(uploadModelInputSource(schema, new File(['x'], 'a.glb'), 'source', { isCurrent: current }, fetcher)).rejects.toMatchObject({ code: 'extension', message: 'ui.harness.upload.format_unsupported' });
    expect(fetcher).not.toHaveBeenCalled();
  });
  it('checks the profile byte limit before any request', async () => {
    const fetcher = vi.fn();
    await expect(uploadModelInputSource(schema, new File([new Uint8Array(13)], 'a.custom'), 'source', { isCurrent: current }, fetcher)).rejects.toMatchObject({ code: 'size', message: 'ui.harness.upload.file_too_large' });
    expect(fetcher).not.toHaveBeenCalled();
  });
  it('does not hold a model to the picture upload ceiling (#952)', async () => {
    const changed = structuredClone(schema); changed.runtime.input_assets.upload_max_bytes = 8;
    const fetcher = vi.fn(async () => new Response(JSON.stringify({ nativeID: 'big' }), { status: 201 }));
    const result = await uploadModelInputSource(changed, new File([new Uint8Array(12)], 'a.custom'), 'source', { isCurrent: current }, fetcher);
    expect(result?.source).toMatchObject({ asset_id: 'big' }); expect(fetcher).toHaveBeenCalledOnce();
  });
  it.each([
    [{ error: { code: 'model_unsupported_profile', message: 'error.model_unsupported_profile' } }, 'model_unsupported_profile', 'error.model_unsupported_profile'],
    [{ error: { code: 'model_invalid', message: '文件结构不合法' } }, 'model_invalid', '文件结构不合法'],
    [{ code: 'invalid_input', detail: 'error.legacy_validation' }, 'invalid_input', 'error.legacy_validation'],
  ])('preserves a structured safe server reason instead of replacing it with HTTP status', async (body, code, message) => {
    const fetcher = vi.fn(async () => new Response(JSON.stringify(body), { status: 422 }));
    await expect(uploadModelInputSource(schema, file(), 'source', { isCurrent: current }, fetcher)).rejects.toMatchObject({ name: 'ModelInputUploadError', code, message, status: 422 });
  });
  it('discards a late response after owner/session/selection scope changes without creating a Task', async () => {
    let resolve!: (response: Response) => void; let stillCurrent = true;
    const fetcher = vi.fn((_input: RequestInfo | URL, _options?: RequestInit) => new Promise<Response>(yes => { resolve = yes; }));
    const pending = uploadModelInputSource(schema, file(), 'source', { isCurrent: () => stillCurrent }, fetcher);
    stillCurrent = false; resolve(new Response(JSON.stringify({ nativeID: 'old-owner-asset' }), { status: 201 }));
    await expect(pending).resolves.toBeNull();
    expect(fetcher).toHaveBeenCalledOnce(); expect(fetcher.mock.calls[0][0]).toBe('/configured/assets');
  });
  it('does not upload an already-obsolete or aborted selection', async () => {
    const fetcher = vi.fn(); const controller = new AbortController(); controller.abort();
    await expect(uploadModelInputSource(schema, file(), 'source', { isCurrent: () => false }, fetcher)).resolves.toBeNull();
    await expect(uploadModelInputSource(schema, file(), 'source', { isCurrent: current, signal: controller.signal }, fetcher)).resolves.toBeNull();
    expect(fetcher).not.toHaveBeenCalled();
  });
  it('rejects a response without the native asset identity', async () => {
    await expect(uploadModelInputSource(schema, file(), 'source', { isCurrent: current }, async () => new Response(JSON.stringify({ asset_id: 'legacy-only' }), { status: 201 }))).rejects.toBeInstanceOf(ModelInputUploadError);
  });
});
