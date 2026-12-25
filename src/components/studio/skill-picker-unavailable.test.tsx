// @vitest-environment jsdom
import React, { useState } from 'react';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { SkillPicker, type SkillPickerProps } from './skill-picker';

vi.mock('@/components/product-schema-provider', async () => {
  const catalog = await import('../../../internal/catalog/default_catalog.json');
  return { useProductSchema: () => ({ schema: catalog.default.application }) };
});
vi.mock('@/components/workspace/skill-creator', () => ({ SkillCreator: () => null }));

const zh = defaultCatalog.application.content.messages;
const skills = [
  { id: 'retouch', displayName: '修图', prompt: 'p', recommendedSize: '', apply: 'generation-prompt' },
  { id: 'howto', displayName: '步骤', prompt: 'q', recommendedSize: '', apply: 'instruction' },
];
// Made-up model names: the page may know none of its own.
const refused = {
  skills: [{ id: 'howto' }],
  unavailable_skills: [{ id: 'retouch', message: 'Model B 不能用：太短', switch_models: [{ model_id: 'a', name: 'Model A' }, { model_id: 'c', name: 'Model C' }] }],
  style_models: [
    { model_id: 'a', name: 'Model A', supported: true }, { model_id: 'c', name: 'Model C', supported: true },
    { model_id: 'b', name: 'Model B', supported: false, reason: '太短' },
  ],
} as never;
const usable = { ...(refused as object), skills: [{ id: 'howto' }, { id: 'retouch' }], unavailable_skills: [] } as never;

function picker(overrides: Partial<SkillPickerProps> = {}) {
  return <SkillPicker sessionId="s" catalog={{ revision: 'r', skills } as never} effective={refused} selectedId="retouch" unavailable
    loading={false} failed={false} disabled={false} onSelect={() => undefined} onCreated={() => undefined} onSwitchModel={() => undefined} {...overrides} />;
}
const table = () => within(screen.getByTestId('workspace-skill-picker-panel'));

afterEach(() => { document.body.innerHTML = ''; });

describe('unavailable Skill (#1447)', () => {
  it('writes the reason under the row, reads it to a screen reader and keeps the row unselectable', () => {
    const onSelect = vi.fn();
    render(picker({ onSelect }));
    const row = table().getByRole('menuitemradio', { name: '修图: Model B 不能用：太短' });
    expect(row.getAttribute('aria-disabled')).toBe('true');
    fireEvent.click(row);
    expect(onSelect).not.toHaveBeenCalled();
    expect(screen.getByTestId('workspace-skill-picker-section-note').textContent).toContain('Model B 不能用：太短');
    fireEvent.click(table().getByRole('menuitemradio', { name: /步骤/ }));
    expect(onSelect).toHaveBeenCalledWith('howto');
  });

  it('switches to the first model that takes the Skill in one step and returns the focus to the row', async () => {
    const picked: string[] = [];
    let arrive = () => undefined as void;
    function Host() {
      const [state, setState] = useState<'refused' | 'loading' | 'usable'>('refused');
      arrive = () => setState('usable');
      return picker({
        effective: state === 'refused' ? refused : state === 'loading' ? null : usable,
        loading: state === 'loading', unavailable: state !== 'usable',
        onSwitchModel: (id) => { picked.push(id); setState('loading'); },
      });
    }
    render(<Host />);
    const button = screen.getByRole('button', { name: '换用 Model A' });
    button.focus();
    fireEvent.click(button);
    expect(picked).toEqual(['a']);
    // The list of models stays while the configuration reloads.
    expect(screen.getByTestId('skill-scope').textContent).toContain('Model C');
    React.act(() => arrive());
    await waitFor(() => expect((document.activeElement as HTMLElement).dataset.rowKey).toBe('retouch'));
    expect(screen.queryByTestId('skill-switch-model')).toBeNull();
  });

  it('offers no switch when no model would help, and none while the table is off', () => {
    const stage = { ...(refused as object), unavailable_skills: [{ id: 'retouch', message: '舞台上是 3D', switch_models: [] }] } as never;
    const { rerender } = render(picker({ effective: stage }));
    expect(screen.queryByTestId('skill-switch-model')).toBeNull();
    expect(screen.getByTestId('workspace-skill-picker-section-note').textContent).toBe('舞台上是 3D');
    rerender(picker({ disabled: true }));
    expect(screen.getByTestId('skill-switch-model').hasAttribute('disabled')).toBe(true);
  });

  it('writes no reason under a row when no configuration was read, as without a session', () => {
    render(picker({ sessionId: null, effective: null, selectedId: null, unavailable: false }));
    expect(table().getAllByRole('menuitemradio')).toHaveLength(3);
    expect(screen.queryByTestId('workspace-skill-picker-section-note')).toBeNull();
  });

  it('says above the table which models take a style Skill, which do not and why, as declared', () => {
    const { rerender } = render(picker());
    const lines = () => Array.from(screen.getByTestId('skill-scope').querySelectorAll('p')).map((line) => line.textContent);
    expect(lines()).toEqual([
      zh['ui.workspace.skills.scope.style'].replace('{models}', `Model A${zh['ui.studio.list_separator']}Model C`),
      '不可用：Model B（太短）',
      zh['ui.workspace.skills.scope.instruction'],
    ]);
    // Another declaration, another page.
    rerender(picker({ effective: { skills: [], style_models: [{ model_id: 'b', name: 'Model B', supported: true }] } as never }));
    expect(lines()).toEqual([zh['ui.workspace.skills.scope.style'].replace('{models}', 'Model B'), zh['ui.workspace.skills.scope.instruction']]);
  });

  it('names the type of every Skill of the person', () => {
    render(picker());
    expect(table().getByRole('menuitemradio', { name: /步骤/ }).textContent).toContain('做法 · q');
    expect(table().getByRole('menuitemradio', { name: /修图/ }).textContent).toContain('画风 · p');
  });

  it('has every new text in both languages', () => {
    const en = defaultCatalog.application.localization.bundles.en.messages as Record<string, string>;
    const keys = Object.keys(zh).filter((key) => /^ui\.workspace\.skills\.(unavailable_|switch_model|scope\.|kind\.)/.test(key));
    expect(keys.length).toBe(11);
    for (const key of keys) {
      const holes = (text: string) => (text.match(/\{\w+\}/g) ?? []).sort();
      expect(en[key]).toBeTruthy();
      expect(holes(en[key])).toEqual(holes((zh as Record<string, string>)[key]));
    }
  });
});
