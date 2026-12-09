// @vitest-environment jsdom
import React from 'react';
import { cleanup, fireEvent, render } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { ImageUpload } from './image-upload';

const toastError = vi.hoisted(() => vi.fn());
vi.mock('sonner', () => ({ toast: { error: toastError } }));
vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({
    schema: defaultCatalog.application,
    text: (key: string) => (defaultCatalog.application.content.messages as Record<string, string>)[key],
  }),
}));

beforeEach(() => { vi.stubGlobal('React', React); toastError.mockClear(); });
afterEach(() => cleanup());

// #954: a field that cannot take a file keeps the drop (the browser must not open it) and says so.
it('a drop on a disabled picture field is taken and answered, not swallowed', () => {
  const upload = vi.fn();
  const view = render(<ImageUpload onUpload={upload} disabled />);
  const file = new File(['x'], 'a.png', { type: 'image/png' });
  const trigger = view.container.querySelector('button[type="button"]') as HTMLElement;
  const event = fireEvent.drop(trigger, { dataTransfer: { files: [file], types: ['Files'] } });
  // fireEvent returns false when the event was cancelled.
  expect(event).toBe(false);
  expect(upload).not.toHaveBeenCalled();
  expect(toastError).toHaveBeenCalledWith(defaultCatalog.application.content.messages['ui.studio.window_drop.field_disabled']);
});
