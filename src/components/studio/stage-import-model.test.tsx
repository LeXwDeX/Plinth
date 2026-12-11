// @vitest-environment jsdom
import React from 'react';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ProductSchema } from '@/lib/product-schema';
import { stageActionViews } from '@/lib/workspace/stage-actions';
import { StageImportModelAction } from './stage-import-model';

// #950: the stage's one-step import button. Its texts and the formats and ceiling in its hint are the Schema's.
const schema = defaultCatalog.application as unknown as ProductSchema;
const messages = schema.content.messages;
const pick = vi.hoisted(() => vi.fn());
const available = vi.hoisted(() => ({ value: undefined as boolean | undefined }));
const shown = vi.hoisted(() => ({ props: [] as Array<{ disabled?: boolean; disabledReason?: string }> }));

vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => messages[key] ?? '' }),
}));
vi.mock('@/components/workspace/model-import-drop', () => ({ pickModelFiles: pick }));
vi.mock('@/components/studio/action-button', async (original) => {
  const actual = await original<typeof import('@/components/studio/action-button')>();
  return { ...actual, ActionButton: (props: Parameters<typeof actual.ActionButton>[0]) => { shown.props.push(props); return actual.ActionButton(props); } };
});
vi.mock('@/hooks/use-model-import-offering', () => ({ useModelImportAvailable: () => available.value }));

afterEach(() => { cleanup(); pick.mockClear(); available.value = undefined; shown.props = []; });

describe('the stage import button (#950)', () => {
  it('is declared by the Schema for an empty board, a picture and a model, in the produce group, free and without the model mark', () => {
    for (const kind of ['board', 'image', 'model'] as const) {
      const view = stageActionViews(schema, kind, 'produce').find((item) => item.id === 'import_model');
      expect(view, kind).toMatchObject({ testId: 'stage-import-model', callsModel: false, icon: 'import', label: messages['ui.studio.stage.action.import_model'] });
    }
  });

  it('one click opens the picker for the Schema formats, in that click', () => {
    const view = stageActionViews(schema, 'board', 'produce').find((item) => item.id === 'import_model')!;
    render(<StageImportModelAction view={view} />);
    const button = screen.getByTestId('stage-import-model');
    expect(button.getAttribute('aria-label')).toBe('导入模型');
    expect(button.getAttribute('data-ai')).toBe('false');
    fireEvent.click(button);
    expect(pick).toHaveBeenCalledTimes(1);
    expect(pick).toHaveBeenCalledWith(defaultCatalog.application);
  });

  // #1068: with no available import Offering the button is greyed and says why (Schema text), instead of letting a
  // file be chosen and refused afterwards; an unknown state (loading, offerings unreadable) leaves it usable.
  it('is greyed with the Schema reason while the import Offering is known to be unavailable, and does not open the picker', () => {
    available.value = false;
    const view = stageActionViews(schema, 'board', 'produce').find((item) => item.id === 'import_model')!;
    render(<StageImportModelAction view={view} />);
    const button = screen.getByTestId('stage-import-model') as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    // The hover hint writes the reason first: the Schema's text, not a string of the front end.
    expect(shown.props.at(-1)).toMatchObject({ disabled: true, disabledReason: messages['ui.unavailable.reason.stage.import_unavailable'] });
    expect(shown.props.at(-1)?.disabledReason).toBeTruthy();
    fireEvent.click(button);
    expect(pick).not.toHaveBeenCalled();
  });

  it.each([true, undefined])('stays usable when the import Offering is available or not known yet (%s)', (known) => {
    available.value = known;
    const view = stageActionViews(schema, 'board', 'produce').find((item) => item.id === 'import_model')!;
    render(<StageImportModelAction view={view} />);
    const button = screen.getByTestId('stage-import-model') as HTMLButtonElement;
    expect(button.disabled).toBe(false);
    expect(shown.props.at(-1)?.disabledReason).toBeUndefined();
    fireEvent.click(button);
    expect(pick).toHaveBeenCalledTimes(1);
  });
});
