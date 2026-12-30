// @vitest-environment jsdom

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import HelpPage from '@/app/help/page';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { schemaText, type ProductSchema } from '@/lib/product-schema';
import { AppTopbar } from './app-topbar';

const base = defaultCatalog.application as unknown as ProductSchema;
const state = vi.hoisted(() => ({ schema: undefined as unknown }));
vi.mock('@/components/product-schema-provider', () => ({
  useProductSchema: () => ({ schema: state.schema, text: (key: string) => schemaText(state.schema as ProductSchema, key), refreshing: false }),
}));
vi.mock('@/hooks/use-auth', () => ({ useAuth: () => ({ user: { id: 'owner', name: 'Owner' }, isAdmin: false }) }));
vi.mock('@/components/workspace/workspace-balance', () => ({ WorkspaceBalance: () => null }));

beforeEach(() => {
  state.schema = structuredClone(base);
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => { cleanup(); window.history.replaceState(null, '', '/'); });

describe('user guide entry (#1470)', () => {
  it('sits between the brand and the page controls and opens a new tab', () => {
    render(<AppTopbar leading={<span data-testid="leading" />} />);
    const entry = screen.getByTestId('app-help-entry');
    expect(entry.getAttribute('href')).toBe('/help');
    expect(entry.getAttribute('target')).toBe('_blank');
    expect(entry.getAttribute('aria-label')).toBe('使用教程');
    const follows = (first: Element, second: Element) => Boolean(first.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING);
    expect(follows(screen.getByText(base.content.brand.title), entry)).toBe(true);
    expect(follows(entry, screen.getByTestId('leading'))).toBe(true);
  });

  it('is absent when the Catalog declares no help page', () => {
    delete (state.schema as ProductSchema).runtime.frontend.client_routes.help;
    render(<AppTopbar />);
    expect(screen.queryByTestId('app-help-entry')).toBeNull();
  });
});

describe('user guide page (#1470)', () => {
  it('shows the chapter of the address and follows a chapter link', () => {
    window.history.replaceState(null, '', '/help?chapter=04-model-3d');
    render(<HelpPage />);
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('04 纯 3D');
    expect(document.querySelector('[aria-current="page"]')?.textContent).toBe('04 纯 3D');
    for (const image of document.querySelectorAll('img')) expect(image.getAttribute('loading')).toBe('lazy');
    fireEvent.click(screen.getByRole('link', { name: '03 纯 2D' }));
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('03 纯 2D');
    expect(screen.queryByTestId('guide-language-note')).toBeNull();
  });

  it('goes to a heading again when its link is clicked a second time', () => {
    window.history.replaceState(null, '', '/help?chapter=04-model-3d');
    render(<HelpPage />);
    const link = screen.getByRole('link', { name: '4.2 文生 3D' });
    const heading = screen.getByRole('heading', { level: 2, name: '4.2 文生 3D' });
    const scrolled = vi.fn();
    heading.scrollIntoView = scrolled;
    fireEvent.click(link);
    expect(scrolled).toHaveBeenCalled();
    scrolled.mockClear();
    fireEvent.click(link);
    expect(scrolled).toHaveBeenCalled();
  });

  it('falls back to the introduction and says so, and tells other languages it is Chinese', () => {
    const localization = (state.schema as ProductSchema).localization!;
    localization.active_locale = 'en';
    window.history.replaceState(null, '', '/help?chapter=nope');
    render(<HelpPage />);
    expect(screen.getByRole('status').textContent).toBe('没有这一章，已显示导读');
    expect(screen.getByTestId('guide-language-note')).toBeTruthy();
  });

  it('copies a sentence and says so', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } });
    window.history.replaceState(null, '', '/help?chapter=appendix');
    render(<HelpPage />);
    const button = screen.getAllByTestId('guide-copy')[0];
    await act(async () => { fireEvent.click(button); });
    expect(writeText).toHaveBeenCalledWith('画 3 个不同方向的草图，先不要细化。');
    expect(button.textContent).toBe('已复制');
    vi.unstubAllGlobals();
  });
});
