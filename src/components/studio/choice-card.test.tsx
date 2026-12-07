import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { ChoiceCard } from '@/components/studio/choice-card';
import { parseChoiceCards, type ChoiceCardModel } from '@/lib/chat/choice-cards';

const messages = defaultCatalog.application.content.messages as Record<string, string>;
const swrKeys = vi.hoisted(() => [] as unknown[]);
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: defaultCatalog.application }) }));
vi.mock('swr', () => ({ default: (key: unknown) => { swrKeys.push(key); return { data: undefined, isLoading: false }; } }));

const base = parseChoiceCards({ choices: [{
  id: 'choice_1', assistant_message_id: 'a1', tool: 'process_model', capability: 'mesh-segmentation',
  options: [
    { id: 'tripo/geometry/smartsegment-model', provider_name: 'Tripo3D', model_name: 'Smart Segmentation', credits_metered: true, estimated_credits: 40 },
    { id: 'hyper3d/bang/rodin-task', provider_name: 'Hyper3D', model_name: 'Bang Rodin' },
  ],
  default_option_id: 'tripo/geometry/smartsegment-model', allow_default: true, state: 'pending', created_at: '2026-10-22T00:00:00Z',
}] })[0];
const render = (card: ChoiceCardModel, extra: { busy?: boolean; disabled?: boolean; error?: string } = {}) => renderToStaticMarkup(
  <ChoiceCard card={card} busy={extra.busy ?? false} disabled={extra.disabled ?? false} error={extra.error ?? null} onAnswer={() => {}} />,
);
const step = defaultCatalog.application.capabilities.find((item) => item.id === 'mesh-segmentation')!.label_cn;

describe('ChoiceCard (#321)', () => {
  it('asks the Schema question with a labelled single-choice list, the default preselected and marked', () => {
    const html = render(base);
    const question = messages['ui.chat.choice.offering_question'].replace('{step}', step);
    expect(html).toContain(question);
    expect(html).toMatch(/role="radiogroup"[^>]*aria-labelledby="[^"]+"/);
    expect(html.match(/role="radio"/g)).toHaveLength(2);
    expect(html).toMatch(/role="radio" aria-checked="true" tabindex="0"[^>]*data-option-id="tripo\/geometry\/smartsegment-model"/);
    expect(html).toMatch(/role="radio" aria-checked="false" tabindex="-1"[^>]*data-option-id="hyper3d\/bang\/rodin-task"/);
    expect(html).toContain(messages['ui.chat.choice.default_badge']);
    expect(html).toContain('Hyper3D · Bang Rodin');
    expect(html).toContain(`${messages['ui.workspace.harness.credits']}: 40`);
    expect(html).toContain(`>${messages['ui.chat.choice.confirm']}<`);
    expect(html).toContain(messages['ui.chat.choice.use_default'].replace('{title}', 'Tripo3D · Smart Segmentation'));
  });

  it('keeps a long default button inside the card and shows its whole text on hover (#321 C)', () => {
    const title = 'Tripo Smart Segmentation · 模型（很长很长的服务名称用来撑满卡片宽度）';
    const long = { ...base, options: base.options.map((option, index) => (index === 0 ? { ...option, modelName: title } : option)) };
    const html = render(long);
    const text = messages['ui.chat.choice.use_default'].replace('{title}', `Tripo3D · ${title}`);
    // The whole text is the hover hint's name (HintTooltip wraps the button), not a native title.
    const wrapper = html.match(/<span class="([^"]*)"[^>]*>(?=<button[^>]*data-testid="chat-choice-default")/);
    expect((wrapper?.[1] ?? '').split(' ')).toEqual(expect.arrayContaining(['inline-flex', 'min-w-0', 'max-w-full']));
    const button = html.match(/<button[^>]*data-testid="chat-choice-default"[^>]*>(.*?)<\/button>/);
    expect(button?.[0]).not.toContain('title=');
    const classes = (button?.[0].match(/class="([^"]*)"/)?.[1] ?? '').split(' ');
    expect(classes).toEqual(expect.arrayContaining(['max-w-full', 'min-w-0', 'shrink']));
    expect(classes).not.toContain('shrink-0');
    expect(button?.[1]).toContain(`<span class="truncate">${text}</span>`);
  });

  it('renders an option tile grid when the card carries a label, description or recommendation (#103)', () => {
    const rich = {
      ...base,
      options: base.options.map((option, index) => index === 0
        ? { ...option, label: '快速草模', description: '几十秒出一个低面数草模，适合先看比例', recommended: true }
        : option),
    };
    const html = render(rich);
    expect(html).toMatch(/data-testid="chat-choice-options"[^>]*data-layout="grid"/);
    expect(html).toContain('快速草模');
    // The service's own name replaces provider · model, and the row keeps the quote.
    expect(html).toContain('data-testid="chat-choice-description"');
    expect(html).toContain('几十秒出一个低面数草模，适合先看比例');
    expect(html).toContain('data-testid="chat-choice-recommended-badge"');
    expect(html).toContain(messages['ui.chat.choice.recommended_badge']);
    expect(html).toContain('data-testid="chat-choice-default-badge"');
    expect(html).toContain(`${messages['ui.workspace.harness.credits']}: 40`);
    // A recommended option without a name or description stays a plain row.
    const recommendedOnly = render({ ...base, options: base.options.map((option, index) => index === 1 ? { ...option, recommended: true } : option) });
    expect(recommendedOnly).toMatch(/data-testid="chat-choice-options"[^>]*data-layout="grid"/);
    expect(recommendedOnly).not.toContain('data-testid="chat-choice-description"');
    expect(recommendedOnly).toContain('Hyper3D · Bang Rodin');
  });

  // #103/#171: a generic card's `capability` stores its kind, so pricing it as
  // an Offering capability sent an invalid request (400) and its title read
  // "usage_profile". It shows the Schema question and no service quote instead.
  it('shows the generic card question, no quote, and asks for no offerings', () => {
    const generic = parseChoiceCards({ choices: [{
      id: 'choice_usage', assistant_message_id: 'a2', tool: 'update_production_brief',
      kind: 'usage_profile', question: '这个 3D 模型主要用来做什么？', capability: 'usage_profile',
      options: [
        { id: 'game_character', label: '游戏/实时·角色', description: '控制面数并保留 UV，便于绑骨与动画。', recommended: true },
        { id: 'display', label: '展示/渲染' },
      ],
      default_option_id: 'game_character', allow_default: false, state: 'pending', created_at: '2026-11-07T00:00:00Z',
    }] })[0];
    swrKeys.length = 0;
    const html = render(generic);
    expect(html).toContain('这个 3D 模型主要用来做什么？');
    expect(html).not.toContain('usage_profile');
    expect(html).not.toContain('data-testid="chat-choice-quote"');
    expect(html).toContain('游戏/实时·角色');
    expect(html).toContain('控制面数并保留 UV，便于绑骨与动画。');
    expect(swrKeys.at(-1)).toBeNull();
  });

  // #374: the direction card shows the server's question, each option's own words, the recommended mark and, on an
  // option with an action, a marker in the Schema's words that picking it changes the function selection.
  it('renders a direction card with its question, a marker per action, no price and no default button', () => {
    const direction = parseChoiceCards({ choices: [{
      id: 'choice_next', assistant_message_id: 'a3', tool: '', kind: 'next_step', capability: 'next_step', question: '接下来想怎么做？',
      options: [
        { id: 'clear_and_draw', label: '清空功能选择，先出图', description: '回到自由模式，所有工具重新可用', recommended: true, action: { type: 'clear_operation' } },
        { id: 'switch_retexture', label: '改做换贴图', action: { type: 'switch_operation', operation_id: 'retexture' } },
        { id: 'keep', label: '保持当前功能' },
      ],
      default_option_id: '', allow_default: false, state: 'pending', created_at: '2026-11-19T00:00:00Z',
    }] })[0];
    swrKeys.length = 0;
    const html = render(direction);
    const retexture = defaultCatalog.application.chat.harness.operations.find((operation) => operation.id === 'retexture')!.label;
    expect(html).toContain('接下来想怎么做？');
    expect(html).toContain('清空功能选择，先出图');
    expect(html).toContain('回到自由模式，所有工具重新可用');
    expect(html).toContain('data-testid="chat-choice-recommended-badge"');
    // One marker per option with an action, and none on the option that only continues the conversation.
    expect(html.match(/data-testid="chat-choice-action-badge"/g)).toHaveLength(2);
    expect(html).toMatch(new RegExp(`data-testid="chat-choice-action-badge" data-action="clear_operation"[^>]*>${messages['ui.chat.choice.action_clear']}<`));
    expect(html).toMatch(new RegExp(`data-action="switch_operation"[^>]*>${messages['ui.chat.choice.action_switch'].replace('{operation}', retexture)}<`));
    const tiles = html.split('data-testid="chat-choice-option"').slice(1);
    expect(tiles.map((tile) => tile.includes('chat-choice-action-badge'))).toEqual([true, true, false]);
    expect(html).not.toContain('data-testid="chat-choice-quote"');
    expect(html).not.toContain('data-testid="chat-choice-default"');
    expect(html).not.toContain('next_step');
    expect(swrKeys.at(-1)).toBeNull();
    // A card without actions shows no marker.
    expect(render(base)).not.toContain('chat-choice-action-badge');
  });

  // #549: an option that runs one paid step shows the server's quote of that step; an option that runs none shows no price.
  it('quotes only the direction option that runs one paid step', () => {
    const direction = parseChoiceCards({ choices: [{
      id: 'choice_next', assistant_message_id: 'a4', tool: '', kind: 'next_step', capability: 'next_step', question: '接下来想怎么做？',
      options: [
        { id: 'balanced', label: '保轮廓：约 5,000 三角面', recommended: true, step: { tool: 'process_model', capability: 'remesh' },
          credits_metered: true, estimated_credits: 5 },
        { id: 'bake', label: '保留现在这套木纹', description: '我给你 Blender 的简化与烘焙步骤' },
      ],
      default_option_id: '', allow_default: false, state: 'pending', created_at: '2026-11-24T00:00:00Z',
    }] })[0];
    expect(direction.options[0].step).toEqual({ tool: 'process_model', capability: 'remesh' });
    expect(direction.options[1].step).toBeUndefined();
    swrKeys.length = 0;
    const html = render(direction);
    const tiles = html.split('data-testid="chat-choice-option"').slice(1);
    expect(tiles.map((tile) => tile.includes('data-testid="chat-choice-quote"'))).toEqual([true, false]);
    expect(tiles[0]).toContain(`${messages['ui.workspace.harness.credits']}: 5`);
    expect(swrKeys.at(-1)).toBeNull();
  });

  it('keeps the familiar single-column list for an older card without rich option fields (#103)', () => {
    const html = render(base);
    expect(html).toMatch(/data-testid="chat-choice-options"[^>]*data-layout="list"/);
    expect(html).not.toContain('data-testid="chat-choice-description"');
    expect(html).not.toContain('data-testid="chat-choice-recommended-badge"');
  });

  it('offers no default button when the card does not allow one, and disables the buttons while busy', () => {
    expect(render({ ...base, allowDefault: false })).not.toContain('data-testid="chat-choice-default"');
    expect(render(base, { busy: true })).toMatch(/<button[^>]*disabled=""[^>]*data-testid="chat-choice-confirm"/);
    expect(render(base, { disabled: true })).toMatch(/<button[^>]*disabled=""[^>]*data-testid="chat-choice-confirm"/);
    expect(render(base, { error: 'nope' })).toMatch(/role="alert"[^>]*>nope</);
  });

  // #335: an answer that did not reach the server says so on the card and can be sent again.
  it('shows the Schema failure words as an alert and leaves the card answerable', () => {
    const failed = messages['ui.chat.choice.failed'];
    const english = (defaultCatalog.application.localization.bundles.en.messages as Record<string, string>)['ui.chat.choice.failed'];
    expect(failed).toBeTruthy();
    expect(english).toBeTruthy();
    const html = render(base, { error: failed });
    expect(html).toMatch(new RegExp(`role="alert"[^>]*data-testid="chat-choice-error"[^>]*>${failed}<`));
    expect(html).not.toMatch(/<button[^>]*disabled=""[^>]*data-testid="chat-choice-confirm"/);
    expect(html).not.toMatch(/role="radiogroup"[^>]*aria-disabled="true"/);
  });

  // #335: 确认 pressed while the composer's pictures are still being read used to do nothing at all.
  it('says the answer waits for the pictures being read, and keeps the buttons locked meanwhile', () => {
    const waiting = renderToStaticMarkup(<ChoiceCard card={base} busy={false} waiting disabled={false} error={null} onAnswer={() => {}} />);
    expect(waiting).toMatch(new RegExp(`role="status"[^>]*data-testid="chat-choice-waiting"[^>]*>${messages['ui.chat.choice.waiting_attachments']}<`));
    expect(waiting).toMatch(/<button[^>]*disabled=""[^>]*data-testid="chat-choice-confirm"/);
    expect(waiting).toMatch(/<button[^>]*disabled=""[^>]*data-testid="chat-choice-default"/);
    expect(waiting).toMatch(/role="radiogroup"[^>]*aria-disabled="true"/);
    expect(render(base)).not.toContain('data-testid="chat-choice-waiting"');
  });

  it('shows an answered card read-only with its answer, and a superseded card as closed', () => {
    const answered = render({ ...base, state: 'answered', answer: { optionId: 'hyper3d/bang/rodin-task', useDefault: false, source: 'card' } });
    expect(answered).toContain(messages['ui.chat.choice.answered'].replace('{title}', 'Hyper3D · Bang Rodin'));
    expect(answered).not.toContain('data-testid="chat-choice-confirm"');
    expect(answered).not.toContain('data-testid="chat-choice-default"');
    expect(answered).toMatch(/role="radio" aria-checked="true"[^>]*aria-disabled="true"[^>]*data-option-id="hyper3d\/bang\/rodin-task"/);
    const closed = render({ ...base, state: 'superseded' });
    expect(closed).toContain(messages['ui.chat.choice.superseded']);
    expect(closed).not.toContain('data-testid="chat-choice-confirm"');
  });

  it('shows the explanation of a card that carries its own question and offers no default (#839)', () => {
    const explanation = '这个模型的来源供应商目前没有可用的同家服务来完成这一步，要改用下面的服务吗？';
    const explained = parseChoiceCards({ choices: [{
      id: 'choice_2', assistant_message_id: 'a1', tool: 'process_model', capability: 'rigging', question: explanation,
      options: [{ id: 'meshy/processing/rigging', provider_name: 'Meshy AI', model_name: 'Meshy Rigging' }],
      default_option_id: '', allow_default: false, state: 'pending', created_at: '2026-12-04T00:00:00Z',
    }] })[0];
    const html = render(explained);
    expect(html).toContain(explanation);
    expect(html).not.toContain(messages['ui.chat.choice.offering_question'].replace('{step}', ''));
    expect(html).toContain('Meshy AI · Meshy Rigging');
    expect(html).toContain(`>${messages['ui.chat.choice.confirm']}<`);
    expect(html).not.toContain('data-testid="chat-choice-default"');
    expect(html).not.toContain('data-testid="chat-choice-default-badge"');
  });
});
