import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ParamSchema } from '@/lib/providers/types';
import { isBooleanChoice, SchemaParameters, schemaParameterValues } from './schema-parameters';

vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => key }),
}));
afterEach(() => vi.unstubAllGlobals());

it('renders a newly declared numeric parameter and editable size presets without model-specific code', () => {
  vi.stubGlobal('React', React);
  const parameters: ParamSchema[] = [
    { name: 'future', label: '新增参数', type: 'number', min: 1, max: 10, validation: { type: 'number', integer: true } },
    { name: 'size', label: '尺寸', type: 'text', options: [{ value: '1024x1024', label: '正方形' }] },
  ];
  const values = { future: '3', size: '2048x1152', unknown: 'ignored' };
  const html = renderToStaticMarkup(<SchemaParameters parameters={parameters} values={values} onChange={() => {}} />);
  expect(html).toContain('新增参数');
  expect(html).toContain('type="number"');
  expect(html).toContain('step="1"');
  expect(html).toContain('<datalist');
  expect(html).toContain('value="2048x1152"');
  expect(schemaParameterValues(parameters, values)).toEqual({ future: 3, size: '2048x1152' });
});

it('omits disabled parameters while preserving false and zero', () => {
  const parameters: ParamSchema[] = [
    { name: 'multi_view', label: '多视图', type: 'boolean' },
    { name: 'aspect_ratio', label: '比例', type: 'select', disabled_when: [{ parameter: 'multi_view', operator: 'equals', value: true }] },
    { name: 'watermark', label: '水印', type: 'boolean' },
    { name: 'compression', label: '压缩', type: 'number' },
  ];
  expect(schemaParameterValues(parameters, { multi_view: true, aspect_ratio: '16:9', watermark: false, compression: 0 })).toEqual({ multi_view: true, watermark: false, compression: 0 });
});

it.each(['text-to-image', 'image-to-image'])('renders Gemini %s aspect options; image_size remains advised readonly', (capability) => {
  vi.stubGlobal('React', React);
  const offering = defaultCatalog.offerings.find(item =>
    item.model_id === 'gemini-nano-banana-3' && item.capability === capability && item.enabled);
  expect(offering).toBeDefined();
  const imageSize = offering!.parameters.find(parameter => parameter.name === 'image_size') as
    ParamSchema & { fixed?: boolean; adjustment_policy?: 'advised'; presentation?: { surface?: string } };
  // 最高分辨率仍为默认：用户只读，Agent 调整须走建议理由与冻结批准。
  expect(imageSize.default).toBe('4K');
  expect(imageSize.fixed).not.toBe(true);
  expect(imageSize.adjustment_policy).toBe('advised');
  expect(imageSize.presentation?.surface).toBe('readonly');
  const parameters = offering!.parameters.filter(parameter => parameter.name === 'aspect_ratio') as ParamSchema[];
  expect(parameters[0].default).toBe('1:1');
  expect(parameters[0].options?.map(option => option.value)).toEqual([
    '1:1', '2:3', '3:2', '3:4', '4:3', '4:5', '5:4', '9:16', '16:9', '21:9',
  ]);
  const values = { aspect_ratio: '16:9', size: 'unsupported' };
  const html = renderToStaticMarkup(<SchemaParameters parameters={parameters} values={values} onChange={() => {}} />);
  // The project's own dropdown, not a native select: the trigger shows the chosen label.
  expect(html).not.toContain('<select');
  expect(html).toMatch(/role="combobox"[^>]*>(?:(?!<\/button>).)*>16:9<\/span>/);
  expect(html).toContain('value="16:9"');
  expect(schemaParameterValues(parameters, values)).toEqual({ aspect_ratio: '16:9' });
});

it('matting sensitivity 由 Catalog 声明驱动：slider 控件 + mask_refine 条件可见', () => {
  vi.stubGlobal('React', React);
  const offering = defaultCatalog.offerings.find(item =>
    item.id === 'matting/default/background-removal');
  expect(offering).toBeDefined();
  const raw = offering!.parameters.find(parameter => parameter.name === 'sensitivity') as
    ParamSchema & {
      minimum?: number;
      maximum?: number;
      presentation?: { control?: string; visible_when?: ParamSchema['visible_when']; step?: number };
    };
  // 声明真源：slider 控件 + visible_when（mask_refine truthy）+ 数值边界
  expect(raw.presentation?.control).toBe('slider');
  expect(raw.presentation?.visible_when).toEqual([
    { parameter: 'mask_refine', operator: 'truthy' },
  ]);
  const parameters: ParamSchema[] = [
    { name: 'mask_refine', label: 'Mask 精炼', type: 'boolean' },
    {
      name: 'sensitivity',
      label: raw.label,
      type: raw.presentation!.control as ParamSchema['type'],
      min: raw.minimum,
      max: raw.maximum,
      step: raw.presentation!.step,
      default: raw.default,
      visible_when: raw.presentation!.visible_when,
    },
  ];

  // mask_refine 开启：渲染 range 控件，边界与步长来自声明
  const visible = renderToStaticMarkup(
    <SchemaParameters parameters={parameters} values={{ mask_refine: true, sensitivity: 0.3 }} onChange={() => {}} />,
  );
  expect(visible).toContain('type="range"');
  expect(visible).toContain('min="0"');
  expect(visible).toContain('max="1"');
  expect(visible).toContain('step="0.01"');
  expect(visible).toContain('0.3');

  // mask_refine 关闭：控件不渲染（visible_when 条件改变渲染面）
  const hidden = renderToStaticMarkup(
    <SchemaParameters parameters={parameters} values={{ mask_refine: false, sensitivity: 0.3 }} onChange={() => {}} />,
  );
  expect(hidden).not.toContain('type="range"');
  expect(hidden).not.toContain('精炼灵敏度');
  expect(hidden).toContain('Mask 精炼');
});

it('required 属性透传 select 控件；隐藏/禁用值不进入提交', () => {
  vi.stubGlobal('React', React);
  const parameters: ParamSchema[] = [
    { name: 'style', label: '风格', type: 'select', required: true, options: [{ value: 'a', label: 'A' }] },
    { name: 'hidden_field', label: '隐藏项', type: 'text', visible_when: [{ parameter: 'style', operator: 'equals', value: 'z' }] },
    { name: 'disabled_field', label: '禁用项', type: 'text', disabled_when: [{ parameter: 'style', operator: 'truthy' }] },
  ];
  const html = renderToStaticMarkup(
    <SchemaParameters parameters={parameters} values={{ style: 'a', hidden_field: 'x', disabled_field: 'y' }} onChange={() => {}} />,
  );
  expect(html).toContain('required=""');
  expect(html).not.toContain('隐藏项');
  expect(html).toContain('禁用项');
  // 锁定参数不再渲染可操作控件：值直接以文本显示（用户反馈的空心复选框问题）。
  expect(html).not.toContain('disabled=""');
  expect(html).toContain('data-testid="parameter-locked-value">y<');
  expect(schemaParameterValues(parameters, { style: 'a', hidden_field: 'x', disabled_field: 'y' })).toEqual({ style: 'a' });
});

it('shows every locked parameter type as plain values instead of controls', () => {
  vi.stubGlobal('React', React);
  const parameters: ParamSchema[] = [
    { name: 'views', label: '参考图视角', type: 'string-array', options: [{ value: 'front', label: '正面' }, { value: 'back', label: '背面' }] },
    { name: 'flag', label: '生成纹理', type: 'boolean', default: true },
    { name: 'mode', label: '模式', type: 'select', options: [{ value: 'a', label: '甲' }, { value: 'b', label: '乙' }] },
    { name: 'strength', label: '强度', type: 'slider', min: 0, max: 1, step: 0.1, default: 0.3 },
    { name: 'empty', label: '附加', type: 'multi-select', options: [{ value: 'x', label: ' X ' }] },
  ];
  const html = renderToStaticMarkup(
    <SchemaParameters parameters={parameters} values={{ views: ['front', 'back'], mode: 'b' }} onChange={() => {}} disabled />,
  );
  expect(html).not.toContain('type="checkbox"');
  expect(html).not.toContain('type="range"');
  expect(html).not.toContain('role="combobox"');
  expect(html).toContain('正面、背面');
  expect(html).toContain('>开<');
  expect(html).toContain('>乙<');
  expect(html).toContain('0.3');
  expect(html).toContain('未设置');
});

it('says a delegated parameter is filled by the Agent instead of showing an empty control', () => {
  vi.stubGlobal('React', React);
  const views: ParamSchema = {
    name: 'reference_views', label: '参考图视角', type: 'string-array',
    options: [{ value: 'front', label: '正面' }, { value: 'left', label: '左侧' }, { value: 'back', label: '背面' }, { value: 'right', label: '右侧' }],
  };
  const html = renderToStaticMarkup(
    <SchemaParameters parameters={[views]} values={{}} onChange={() => {}} readOnly lockedHint="由 Agent 结合对话补充" />,
  );
  expect(html).not.toContain('type="checkbox"');
  expect(html).toContain('由 Agent 结合对话补充');
});

it('connects Schema help to a control and groups multiple options', () => {
  const parameters: ParamSchema[] = [
    { name: 'quality', label: '质量', description: '选择画质', type: 'select', options: [{ value: 'high', label: '高' }] },
    { name: 'actions', label: '动作', type: 'multi-select', options: [{ value: 'run', label: '跑步' }] },
  ];
  const html = renderToStaticMarkup(
    <SchemaParameters parameters={parameters} values={{ quality: 'high', actions: ['run'] }} onChange={() => {}} />,
  );
  const selectId = html.match(/<label for="([^"]+)"[^>]*>质量<\/label>/)?.[1];
  expect(selectId).toBeDefined();
  expect(html).toContain(`id="${selectId}"`);
  expect(html).toContain(`aria-describedby="${selectId}-help"`);
  expect(html).toContain(`<div id="${selectId}-help"`);
  expect(html).toContain('<fieldset');
  expect(html).toContain('动作</legend>');
});

it('renders a boolean with false/true options as two chips and writes a real boolean; a plain boolean stays a checkbox', () => {
  vi.stubGlobal('React', React);
  const mode: ParamSchema = { name: 'mode', label: '生成模式', type: 'boolean', default: false, options: [{ value: 'false', label: '常规' }, { value: 'true', label: '分部件' }] };
  const plain: ParamSchema = { name: 'flag', label: '开关', type: 'boolean' };
  expect(isBooleanChoice(mode)).toBe(true);
  expect(isBooleanChoice(plain)).toBe(false);
  expect(isBooleanChoice({ ...mode, options: [{ value: 'true', label: '开' }] })).toBe(false);
  const html = renderToStaticMarkup(<SchemaParameters parameters={[mode, plain]} values={{ mode: true, flag: true }} onChange={() => {}} />);
  expect(html).toContain('role="radiogroup"');
  expect(html).toMatch(/aria-checked="true"[^>]*>分部件/);
  expect(html).toMatch(/aria-checked="false"[^>]*>常规/);
  expect(html.match(/type="checkbox"/g)).toHaveLength(1);
});

// #112: the parameter source of a plain checkbox no longer sits inside the control row; it follows the label.
it('shows the parameter source of a plain boolean after its checkbox and label, before its help', () => {
  vi.stubGlobal('React', React);
  const flag: ParamSchema = { name: 'auto_size', label: '自动真实尺寸', type: 'boolean', default: false, description: '自动缩放至真实世界尺寸' };
  const html = renderToStaticMarkup(<SchemaParameters parameters={[flag]} values={{ auto_size: false }} onChange={() => {}} parameterMeta={() => <span data-testid="meta" />} />);
  const meta = html.indexOf('data-testid="meta"');
  expect(meta).toBeGreaterThan(html.indexOf('type="checkbox"'));
  expect(meta).toBeGreaterThan(html.indexOf('<label'));
  expect(meta).toBeLessThan(html.indexOf('自动缩放至真实世界尺寸'));
});

// #329 follow-up B: the Meshy Retexture style picture allows 20,000,000 bytes; the upload hint states it the way
// every size is written (decimal MB, #327), not as an unrounded MiB figure ("19.073486328125MB").
it('states the Retexture style picture limit as 20 MB', () => {
  vi.stubGlobal('React', React);
  const offering = defaultCatalog.offerings.find(item => item.id === 'meshy/processing/retexture');
  const style = offering?.parameters.find(parameter => parameter.name === 'style_asset') as { max_bytes?: number; media_types?: string[] } | undefined;
  expect(style?.max_bytes).toBe(20_000_000);
  const parameters: ParamSchema[] = [{
    name: 'style_asset', label: '风格参考图', type: 'asset',
    validation: { type: 'asset', max_bytes: style!.max_bytes, media_types: style!.media_types },
  }];
  const html = renderToStaticMarkup(<SchemaParameters parameters={parameters} values={{}} onChange={() => {}} />);
  expect(html).toContain('20 MB');
  expect(html).not.toContain('19.07');
});

// #329 follow-up: the style picture hint lists only the formats the parameter declares (PNG/JPEG/WebP).
it('lists only the Retexture style picture formats the Schema declares', () => {
  vi.stubGlobal('React', React);
  const offering = defaultCatalog.offerings.find(item => item.id === 'meshy/processing/retexture');
  const style = offering?.parameters.find(parameter => parameter.name === 'style_asset') as { max_bytes?: number; media_types?: string[] } | undefined;
  expect(style?.media_types).toEqual(['image/png', 'image/jpeg', 'image/webp']);
  const parameters: ParamSchema[] = [{
    name: 'style_asset', label: '风格参考图', type: 'asset',
    validation: { type: 'asset', max_bytes: style!.max_bytes, media_types: style!.media_types },
  }];
  const html = renderToStaticMarkup(<SchemaParameters parameters={parameters} values={{}} onChange={() => {}} />);
  expect(html).toContain('支持 PNG、JPG、WebP，最大 20 MB');
  expect(html).not.toContain('GIF');
  expect(html).not.toContain('BMP');
});

it('shows the forced value of a parameter its condition locks, not a choice made before (#277)', () => {
  vi.stubGlobal('React', React);
  const parameters: ParamSchema[] = [
    { name: 'rig_type', label: '骨架类型', type: 'select', default: 'biped', options: [{ value: 'biped', label: '双足' }, { value: 'quadruped', label: '四足' }] },
    {
      name: 'spec', label: '骨架命名', type: 'select', default: 'tripo',
      options: [{ value: 'tripo', label: 'Tripo' }, { value: 'unreal', label: 'Unreal Engine' }],
      disabled_when: [{ parameter: 'rig_type', operator: 'not-equals', value: 'biped' }],
      forced_when: [{ when: { parameter: 'rig_type', operator: 'not-equals', value: 'biped' }, value: 'tripo' }],
    } as ParamSchema,
  ];
  // Unreal was chosen while the skeleton was a biped; a quadruped is rigged with Tripo naming.
  const quadruped = renderToStaticMarkup(<SchemaParameters parameters={parameters} values={{ rig_type: 'quadruped', spec: 'unreal' }} onChange={() => {}} />);
  expect(quadruped).toMatch(/data-testid="parameter-locked-value">Tripo</);
  expect(quadruped).not.toMatch(/data-testid="parameter-locked-value">Unreal Engine</);
  expect(schemaParameterValues(parameters, { rig_type: 'quadruped', spec: 'unreal' })).toEqual({ rig_type: 'quadruped' });
  const biped = renderToStaticMarkup(<SchemaParameters parameters={parameters} values={{ rig_type: 'biped', spec: 'unreal' }} onChange={() => {}} />);
  expect(biped).not.toContain('parameter-locked-value');
  expect(schemaParameterValues(parameters, { rig_type: 'biped', spec: 'unreal' })).toEqual({ rig_type: 'biped', spec: 'unreal' });
});

it('says why a parameter is locked by the current settings with the shared unavailable notice', () => {
  vi.stubGlobal('React', React);
  const parameters: ParamSchema[] = [
    { name: 'mode', label: '模式', type: 'text' },
    { name: 'count', label: '数量', type: 'number', disabled_when: [{ parameter: 'mode', operator: 'equals', value: 'fixed' }] } as ParamSchema,
  ];
  const locked = renderToStaticMarkup(<SchemaParameters parameters={parameters} values={{ mode: 'fixed' }} onChange={() => {}} />);
  expect(locked).toContain('data-testid="unavailable-icon"');
  expect(locked).toContain('data-testid="parameter-disabled-reason"');
  expect(locked).toContain('无法使用，');
  expect(locked).toMatch(/data-testid="unavailable-detail">[^<]*模式: fixed/);
  const free = renderToStaticMarkup(<SchemaParameters parameters={parameters} values={{ mode: 'free' }} onChange={() => {}} />);
  expect(free).not.toContain('parameter-disabled-reason');
});

// #292: a parameter that follows the session purpose has no value of its own until the person picks one, so the
// field says so instead of showing the Schema default the purpose may replace.
describe('a parameter that follows the session purpose (#292)', () => {
  const size: ParamSchema = {
    name: 'export_texture_size', label: '导出贴图尺寸', type: 'select', default: '8k', follows_purpose: true,
    options: [{ value: '2k', label: '2K（2048 像素）' }, { value: '8k', label: '8K（8192 像素）' }],
  };
  const followsText = 'ui.studio.params.follows_purpose'; // the mocked text() answers with the key
  const render = (values: Record<string, unknown>, disabled = false) => {
    vi.stubGlobal('React', React);
    return renderToStaticMarkup(<SchemaParameters parameters={[size]} values={values} onChange={() => {}} disabled={disabled} />);
  };

  it('shows the untouched select as following the purpose, not as its default', () => {
    const html = render({});
    expect(html).toContain(`>${followsText}</span>`);
    expect(html).not.toContain('8K');
  });
  it('shows what the person picked', () => {
    const html = render({ export_texture_size: '2k' });
    expect(html).toContain('>2K（2048 像素）</span>');
    expect(html).not.toContain(`>${followsText}</span>`);
  });
  it('says it follows the purpose while locked, and shows a picked value as that value', () => {
    // The locked text reads the Schema's own message, the control the mocked text() above.
    const message = (defaultCatalog.application.content.messages as Record<string, string>)[followsText];
    expect(message).toBeTruthy();
    expect(render({}, true)).toContain(`data-testid="parameter-locked-value">${message}<`);
    expect(render({ export_texture_size: '2k' }, true)).toContain('data-testid="parameter-locked-value">2K（2048 像素）<');
  });
  it('is submitted only once picked, and an empty choice gives it back to the purpose', () => {
    expect(schemaParameterValues([size], {})).toEqual({});
    expect(schemaParameterValues([size], { export_texture_size: '' })).toEqual({});
    expect(schemaParameterValues([size], { export_texture_size: '8k' })).toEqual({ export_texture_size: '8k' });
  });
  it('leaves an ordinary select with a default exactly as it was', () => {
    const plain = { ...size, follows_purpose: undefined };
    vi.stubGlobal('React', React);
    const html = renderToStaticMarkup(<SchemaParameters parameters={[plain]} values={{}} onChange={() => {}} />);
    expect(html).not.toContain(followsText);
  });
});

// #306: before the step is confirmed an untouched parameter that follows the session purpose says what the purpose
// gives it ("按会话用途：2K（2048 像素）"), with the label of the option the server's value names. The wording is the
// Schema's; what the person picked, and a parameter that does not follow a purpose, are shown as before.
describe('a parameter that follows the session purpose says what the purpose gives it (#306)', () => {
  const size: ParamSchema = {
    name: 'export_texture_size', label: '导出贴图尺寸', type: 'select', default: '8k', follows_purpose: true,
    options: [{ value: '2k', label: '2K（2048 像素）' }, { value: '4k', label: '4K（4096 像素）' }, { value: '8k', label: '8K（8192 像素）' }],
  };
  const messages = defaultCatalog.application.content.messages as Record<string, string>;
  const resolved = (label: string) => messages['ui.studio.params.follows_purpose_resolved'].replace('{value}', label);
  const render = (values: Record<string, unknown>, purposeValues?: Record<string, unknown>, options: { disabled?: boolean; parameter?: ParamSchema } = {}) => {
    vi.stubGlobal('React', React);
    return renderToStaticMarkup(<SchemaParameters parameters={[options.parameter ?? size]} values={values} purposeValues={purposeValues}
      onChange={() => {}} disabled={options.disabled} />);
  };

  it('is worded by the Schema with the value in it', () => {
    expect(messages['ui.studio.params.follows_purpose_resolved']).toContain('{value}');
    expect(resolved('2K（2048 像素）')).toBe('按会话用途：2K（2048 像素）');
  });

  it('names the value the purpose gives in the untouched select', () => {
    for (const [value, label] of [['2k', '2K（2048 像素）'], ['4k', '4K（4096 像素）'], ['8k', '8K（8192 像素）']]) {
      const html = render({}, { export_texture_size: value });
      expect(html).toContain(`>${resolved(label)}</span>`);
      expect(html).not.toContain('>ui.studio.params.follows_purpose</span>');
    }
  });

  it('names it in the locked text as well', () => {
    expect(render({}, { export_texture_size: '4k' }, { disabled: true })).toContain(`data-testid="parameter-locked-value">${resolved('4K（4096 像素）')}<`);
  });

  it('shows what the person picked, whatever the purpose gives', () => {
    const html = render({ export_texture_size: '8k' }, { export_texture_size: '2k' });
    expect(html).toContain('>8K（8192 像素）</span>');
    expect(html).not.toContain('按会话用途：');
    expect(render({ export_texture_size: '8k' }, { export_texture_size: '2k' }, { disabled: true })).toContain('data-testid="parameter-locked-value">8K（8192 像素）<');
  });

  it('says only that it follows the purpose while the value is not known, or is no option of the parameter', () => {
    const unknown = [undefined, {}, { other: '2k' }, { export_texture_size: '16k' }, { export_texture_size: null }, { export_texture_size: '' }];
    for (const purposeValues of unknown) {
      const html = render({}, purposeValues);
      expect(html).toContain('>ui.studio.params.follows_purpose</span>');
      expect(html).not.toContain('按会话用途：');
    }
    expect(render({}, { export_texture_size: '16k' }, { disabled: true })).toContain(`data-testid="parameter-locked-value">${messages['ui.studio.params.follows_purpose']}<`);
  });

  it('reads the value as the option is written when the Schema declares it as a number', () => {
    const numeric: ParamSchema = { ...size, options: [{ value: '2048', label: '2K' }, { value: '8192', label: '8K' }], default: '8192' };
    expect(render({}, { export_texture_size: 2048 }, { parameter: numeric })).toContain(`>${resolved('2K')}</span>`);
  });

  it('leaves a parameter that does not follow a purpose as it was', () => {
    const plain = { ...size, follows_purpose: undefined };
    const html = render({}, { export_texture_size: '2k' }, { parameter: plain });
    expect(html).not.toContain('按会话用途：');
    expect(html).not.toContain('ui.studio.params.follows_purpose');
  });
});
