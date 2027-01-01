import { describe, expect, it, vi } from 'vitest';
import defaultCatalog from '../../internal/catalog/default_catalog.json';
import { createAccountAccessKeysClient, opencodeConfig } from './account-access-keys';
import type { ProductSchema } from '@/lib/product-schema';

const schema = defaultCatalog.application as unknown as ProductSchema;
const answering = (body: unknown, status = 200) => {
  const fetcher = vi.fn(async () => Response.json(body, { status }));
  return { fetcher, client: createAccountAccessKeysClient(schema, fetcher)! };
};

describe('account access keys client (#1496)', () => {
  it.each([
    [{ data: [] }, { enabled: false, url: null }],
    [{ data: [], mcp: { enabled: false, url: null } }, { enabled: false, url: null }],
    [{ data: [], mcp: { enabled: true, url: null } }, { enabled: true, url: null }],
    [{ data: [], mcp: { enabled: true, url: 'https://host.test/mcp' } }, { enabled: true, url: 'https://host.test/mcp' }],
  ])('reads the MCP endpoint of %j', async (body, mcp) => {
    expect(await answering(body).client.list()).toEqual({ keys: [], mcp });
  });

  it('keeps the detail and request ID of a refusal', async () => {
    await expect(answering({ detail: 'too many', request_id: 'req_0123abcd' }, 409).client.create({ name: 'a', scope: 'read', ttlDays: 9 }))
      .rejects.toMatchObject({ message: 'too many', requestId: 'req_0123abcd' });
  });

  it('is absent when the server declares no key route', () => {
    const older = structuredClone(schema);
    delete older.runtime.http.routes.account_access_keys;
    expect(createAccountAccessKeysClient(older)).toBeNull();
  });
});

describe('opencode configuration', () => {
  it('lists the server under mcp.servers in V2 and under mcp in V1', () => {
    const url = 'https://host.test/mcp';
    const headers = { Authorization: 'Bearer plk_a_b' };
    expect(JSON.parse(opencodeConfig('v2', url, 'plk_a_b'))).toEqual({
      $schema: 'https://opencode.ai/config.json',
      mcp: { servers: { plinth: { type: 'remote', url, protocol: '2026-07-28', oauth: false, headers } } },
    });
    expect(JSON.parse(opencodeConfig('v1', url, 'plk_a_b'))).toEqual({
      $schema: 'https://opencode.ai/config.json',
      mcp: { plinth: { type: 'remote', url, enabled: true, oauth: false, headers } },
    });
  });
});
