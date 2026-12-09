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

vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema: defaultCatalog.application, text: (key: string) => messages[key] ?? '' }),
}));
vi.mock('@/components/workspace/model-import-drop', () => ({ pickModelFiles: pick }));

afterEach(() => { cleanup(); pick.mockClear(); });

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
});
