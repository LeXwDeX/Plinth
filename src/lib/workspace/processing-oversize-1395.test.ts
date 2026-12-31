import { describe, expect, it } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { oversizeConversions, oversizeFormats, type ProcessingSourceTask } from './processing-source';

const source = (formats: string[]): ProcessingSourceTask => ({ id: 't', capability: 'text-to-3d', provider_id: 'meshy', state: 'SUCCEEDED', assets: [], oversize_formats: formats });

describe('formats too large to save in the processing panel (#1395)', () => {
  it('reads them from the notice of the source task', () => {
    expect(oversizeFormats([{ code: 'partial_inputs', inputs: [1] }, { code: 'formats_oversize', detail: 'x', formats: ['usdz', '3mf', 4] }])).toEqual(['usdz', '3mf']);
    // #1467: the processed GLB was too large to export from.
    expect(oversizeFormats([{ code: 'formats_source_oversize', detail: 'x', formats: ['obj'] }])).toEqual(['obj']);
    for (const raw of [undefined, 'x', [null], [{ code: 'formats_oversize' }]]) expect(oversizeFormats(raw)).toEqual([]);
  });

  it('names them only when the first step converts the source to them', () => {
    const conversion = { capability: 'format-conversion' };
    expect(oversizeConversions(source(['usdz', '3mf']), conversion, { target_formats: ['usdz', 'fbx'] })).toEqual(['usdz']);
    expect(oversizeConversions(source(['usdz']), conversion, { format: 'USDZ' })).toEqual(['usdz']);
    expect(oversizeConversions(source(['usdz']), conversion, { target_formats: ['fbx'] })).toEqual([]);
    expect(oversizeConversions(source(['usdz']), { capability: 'remesh' }, { target_formats: ['usdz'] })).toEqual([]);
    const meshy = { ...conversion, offering: { parameters: [{ name: 'target_formats', label: '', type: 'string-array', default: ['glb', 'usdz'] }] } };
    expect(oversizeConversions(source(['usdz', '3mf']), meshy, {})).toEqual(['usdz']);
    expect(oversizeConversions(source(['usdz']), meshy, { target_formats: ['fbx'] })).toEqual([]);
    expect(oversizeConversions(undefined, undefined, undefined)).toEqual([]);
  });

  it('has its text in both languages', () => {
    const { content, localization } = defaultCatalog.application;
    const key = 'ui.workspace.processing.format_oversize';
    for (const messages of [content.messages, localization.bundles.en.messages]) expect((messages as Record<string, string>)[key]).toContain('{formats}');
  });
});
