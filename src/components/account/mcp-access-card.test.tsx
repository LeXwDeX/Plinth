// @vitest-environment jsdom
import React from 'react';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { SWRConfig } from 'swr';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import { opencodeConfig } from '@/lib/account-access-keys';
import type { ProductSchema } from '@/lib/product-schema';
import { MCP_ACCESS_COPY, McpAccessCard } from './mcp-access-card';

const base = defaultCatalog.application as unknown as ProductSchema;
const english = defaultCatalog.application.localization.bundles.en;
const state = vi.hoisted(() => ({ schema: null as unknown }));
vi.mock('@/components/product-schema-provider', () => ({ useProductSchema: () => ({ schema: state.schema }) }));
const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }));
vi.mock('sonner', () => ({ toast }));

const t = (key: (typeof MCP_ACCESS_COPY)[number]) => base.content.messages[`ui.account.mcp.${key}`];
const route = '/api/v1/account/access-keys';
const url = 'https://host.test/mcp';
const secret = 'plk_new_secretsecret';
const key = (id: string, extra: object = {}) => ({
  id, name: `name ${id}`, prefix: `plk_${id}`, scopes: ['read'], created_at: '2026-12-01T00:00:00Z',
  last_used_at: null, expires_at: '2027-03-01T00:00:00Z', revoked_at: null, active: true, ...extra,
});

let list: { data: unknown[]; mcp?: unknown };
let answers: Record<string, () => Response | Promise<Response>>;
const fetcher = vi.fn();
const writeText = vi.fn();
const store = vi.fn();

beforeEach(() => {
  state.schema = base;
  list = { data: [], mcp: { enabled: true, url } };
  answers = {
    GET: () => Response.json(list),
    POST: () => Response.json({ ...key('new'), key: secret }, { status: 201 }),
    DELETE: () => new Response(null, { status: 204 }),
  };
  fetcher.mockReset().mockImplementation(async (_url: string, init: RequestInit) => answers[init.method!]());
  writeText.mockReset().mockResolvedValue(undefined);
  vi.stubGlobal('fetch', fetcher);
  vi.stubGlobal('localStorage', { getItem: () => null, setItem: store });
  vi.stubGlobal('navigator', { ...navigator, userAgent: navigator.userAgent, clipboard: { writeText } });
});
afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.clearAllMocks(); });

const show = () => render(
  <SWRConfig value={{ provider: () => new Map(), dedupingInterval: 0, shouldRetryOnError: false }}><McpAccessCard userId="owner" /></SWRConfig>,
);
const calls = (method: string) => fetcher.mock.calls.filter(([, init]) => init.method === method);

async function fillForm(ready = t('empty')) {
  await screen.findByText(ready);
  fireEvent.click(screen.getByRole('button', { name: t('create') }));
  const dialog = await screen.findByRole('dialog');
  fireEvent.change(within(dialog).getByRole('textbox'), { target: { value: ' my laptop ' } });
  fireEvent.click(within(dialog).getByRole('radio', { name: /^生成/ }));
  fireEvent.change(within(dialog).getByRole('spinbutton'), { target: { value: '30' } });
  return dialog;
}
const submit = (dialog: HTMLElement) => fireEvent.click(within(dialog).getByRole('button', { name: t('create') }));

describe('MCP access on the account page (#1496)', () => {
  it('has every text in Chinese and English', () => {
    for (const name of MCP_ACCESS_COPY) {
      expect(t(name), name).toBeTruthy();
      expect(JSON.stringify(english), name).toContain(`"ui.account.mcp.${name}":`);
    }
  });

  it('lists the keys with their state; only an active one can be revoked', async () => {
    list.data = [
      key('a', { scopes: ['generate'] }),
      key('b', { active: false, revoked_at: '2026-12-02T00:00:00Z', last_used_at: '2026-12-02T00:00:00Z' }),
      key('c', { active: false }),
    ];
    show();
    expect(screen.getByTestId('mcp-access-loading')).toBeTruthy();
    const rows = await screen.findAllByTestId('mcp-access-key');
    expect(rows[0].textContent).toContain('name a');
    expect(rows[0].textContent).toContain('plk_a');
    expect(rows[0].textContent).toContain(base.access_keys!.scopes[1].label);
    expect(rows[0].textContent).toContain(t('never_used'));
    expect(rows[1].textContent).not.toContain(t('never_used'));
    expect(rows.map((row) => [t('status_active'), t('status_revoked'), t('status_expired')].filter((word) => row.textContent!.includes(word))))
      .toEqual([[t('status_active')], [t('status_revoked')], [t('status_expired')]]);
    expect(rows.map((row) => within(row).queryAllByRole('button').length)).toEqual([1, 0, 0]);
  });

  it('shows the placeholder configuration, V2 first, and copies the chosen format', async () => {
    show();
    const shown = await screen.findByTestId('mcp-access-config');
    expect(shown.textContent).toBe(opencodeConfig('v2', url, t('key_placeholder')));
    fireEvent.click(screen.getByRole('radio', { name: t('config_v1') }));
    expect(shown.textContent).toBe(opencodeConfig('v1', url, t('key_placeholder')));
    fireEvent.click(screen.getByRole('button', { name: /opencode\.jsonc/ }));
    await screen.findByText(t('copied'));
    expect(writeText).toHaveBeenCalledWith(opencodeConfig('v1', url, t('key_placeholder')));
  });

  it('creates a key, shows it once with its configuration, and keeps it nowhere', async () => {
    show();
    const dialog = await fillForm();
    expect(within(dialog).getByRole('spinbutton').getAttribute('max')).toBe(String(base.access_keys!.max_ttl_days));
    expect(dialog.textContent).toContain(t('generate_warning'));
    submit(dialog);

    expect((await screen.findByTestId('mcp-access-plaintext')).textContent).toBe(secret);
    expect(document.activeElement).toBe(screen.getByTestId('mcp-access-plaintext'));
    expect(dialog.textContent).toContain(t('created_once'));
    expect(calls('POST')).toHaveLength(1);
    expect(calls('POST')[0][0]).toBe(route);
    expect(JSON.parse(calls('POST')[0][1].body)).toEqual({ name: 'my laptop', scopes: ['generate'], ttl_days: 30 });
    await waitFor(() => expect(calls('GET')).toHaveLength(2));

    fireEvent.click(within(dialog).getByRole('button', { name: new RegExp(t('created_key')) }));
    await waitFor(() => expect(writeText).toHaveBeenLastCalledWith(secret));
    fireEvent.click(within(dialog).getByRole('button', { name: /opencode\.jsonc/ }));
    await waitFor(() => expect(writeText).toHaveBeenLastCalledWith(opencodeConfig('v2', url, secret)));

    fireEvent.click(within(dialog).getByRole('button', { name: t('done') }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.body.innerHTML).not.toContain(secret);
    expect(store).not.toHaveBeenCalled();
    expect(location.href).not.toContain(secret);
    fireEvent.click(screen.getByRole('button', { name: t('create') }));
    expect((await screen.findByRole('dialog')).textContent).not.toContain(secret);
  });

  it('offers the retry beside a new key when the list did not load, then its configuration', async () => {
    answers.GET = () => Response.json({}, { status: 500 });
    show();
    const dialog = await fillForm(t('load_failed'));
    submit(dialog);
    await screen.findByTestId('mcp-access-plaintext');
    expect((await within(dialog).findByRole('alert')).textContent).toContain(t('load_failed'));
    await waitFor(() => expect(calls('GET')).toHaveLength(2));
    answers.GET = () => Response.json(list);
    fireEvent.click(within(dialog).getByRole('button', { name: t('retry') }));
    expect((await within(dialog).findByTestId('mcp-access-config')).textContent).toBe(opencodeConfig('v2', url, secret));
    expect(screen.getByTestId('mcp-access-plaintext').textContent).toBe(secret);
  });

  it('cannot be closed while the key is being made', async () => {
    let finish!: (response: Response) => void;
    answers.POST = () => new Promise((resolve) => { finish = resolve; });
    show();
    const dialog = await fillForm();
    submit(dialog);
    await waitFor(() => expect(calls('POST')).toHaveLength(1));
    fireEvent.keyDown(dialog, { key: 'Escape' });
    expect(within(dialog).getByRole('button', { name: t('cancel') }).hasAttribute('disabled')).toBe(true);
    finish(Response.json({ key: secret }, { status: 201 }));
    expect((await screen.findByTestId('mcp-access-plaintext')).textContent).toBe(secret);
  });

  it('shows the server\'s reason when it refuses, and keeps the form', async () => {
    answers.POST = () => Response.json({ detail: 'limit reached' }, { status: 409 });
    show();
    const dialog = await fillForm();
    submit(dialog);
    expect((await within(dialog).findByRole('alert')).textContent).toBe('limit reached');
    expect((within(dialog).getByRole('textbox') as HTMLInputElement).value).toBe(' my laptop ');
  });

  it('selects the text when the browser refuses to copy', async () => {
    writeText.mockRejectedValue(new Error('denied'));
    show();
    const shown = await screen.findByTestId('mcp-access-config');
    fireEvent.click(screen.getByRole('button', { name: /opencode\.jsonc/ }));
    expect((await screen.findByRole('alert')).textContent).toBe(t('copy_failed'));
    expect(window.getSelection()!.toString()).toBe(shown.textContent);
  });

  it.each([
    ['not enabled', { enabled: false, url: null }, 'not_enabled'],
    ['an older server', undefined, 'not_enabled'],
    ['no public address', { enabled: true, url: null }, 'no_address'],
  ] as const)('%s: says so, shows no configuration, still manages keys', async (_name, mcp, message) => {
    list = { data: [key('a')], ...(mcp ? { mcp } : {}) };
    show();
    expect((await screen.findByTestId('mcp-access-unavailable')).textContent).toBe(t(message));
    expect(screen.queryByTestId('mcp-access-config')).toBeNull();
    expect(screen.getByRole('button', { name: '吊销 name a' })).toBeTruthy();
  });

  it('revokes only after the confirmation, then reloads', async () => {
    list.data = [key('a/1')];
    show();
    fireEvent.click(await screen.findByRole('button', { name: '吊销 name a/1' }));
    const confirm = await screen.findByTestId('mcp-access-revoke-confirm');
    expect(calls('DELETE')).toHaveLength(0);
    list.data = [];
    fireEvent.click(confirm);
    await screen.findByText(t('empty'));
    expect(calls('DELETE').map(([target]) => target)).toEqual([`${route}/a%2F1`]);
    expect(toast.success).toHaveBeenCalledWith(t('revoked'));
  });

  it('reports a failed revoke and keeps the key', async () => {
    list.data = [key('a')];
    answers.DELETE = () => Response.json({}, { status: 500 });
    show();
    fireEvent.click(await screen.findByRole('button', { name: '吊销 name a' }));
    fireEvent.click(await screen.findByTestId('mcp-access-revoke-confirm'));
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith(t('revoke_failed')));
    expect(screen.getByTestId('mcp-access-key')).toBeTruthy();
  });

  it('reports a failed load without claiming MCP is off, and can retry', async () => {
    answers.GET = () => Response.json({ detail: 'internal' }, { status: 500 });
    show();
    expect((await screen.findByRole('alert')).textContent).toContain('internal');
    expect(screen.queryByTestId('mcp-access-unavailable')).toBeNull();
    answers.GET = () => Response.json(list);
    fireEvent.click(screen.getByRole('button', { name: t('retry') }));
    expect(await screen.findByText(t('empty'))).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('stays away, without a request, under a custom Catalog that lacks its texts', () => {
    const older = structuredClone(base);
    delete older.content.messages['ui.account.mcp.created_once'];
    state.schema = older;
    expect(show().container.innerHTML).toBe('');
    expect(fetcher).not.toHaveBeenCalled();
  });
});
