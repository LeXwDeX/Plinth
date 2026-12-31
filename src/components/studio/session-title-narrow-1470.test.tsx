// @vitest-environment jsdom

import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { schemaText, type ProductSchema } from '@/lib/product-schema';
import type { ChatSession } from '@/store/chat-store';
import { SessionTitle } from './session-menu';

const schema = defaultCatalog.application as unknown as ProductSchema;
vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema, text: (key: string) => schemaText(schema, key), refreshing: false }),
}));

afterEach(cleanup);

// jsdom has no layout, so the widths are checked in a browser; this holds the classes that give the title its room.
describe('session title below 360px (#1470)', () => {
  it('drops the pencil icon, not the rename button, which covers the title', () => {
    render(<SessionTitle session={{ id: 's', title: '北境女猎手' } as ChatSession} />);
    const rename = screen.getByTestId('studio-session-rename');
    expect(rename.className).toContain('max-[360px]:size-full');
    expect(rename.querySelector('svg')?.getAttribute('class')).toContain('max-[360px]:hidden');
    expect(rename.closest('.max-\\[360px\\]\\:absolute')?.parentElement?.className).toContain('relative');
    fireEvent.click(rename);
    expect((screen.getByRole('textbox') as HTMLInputElement).value).toBe('北境女猎手');
  });
});
