import type { ProductSchema } from '@/lib/product-schema';
import { RequestFailure, responseRequestId } from '@/lib/problem-reference';

/** One personal access key as `GET /api/v1/account/access-keys` lists it: never the key itself. */
export interface AccountAccessKey {
  id: string;
  name: string;
  prefix: string;
  scopes: string[];
  created_at: string;
  last_used_at: string | null;
  expires_at: string | null;
  revoked_at: string | null;
  active: boolean;
}

/** Whether the external MCP listener is on, and the public address the administrator gave it (#1496). */
export interface McpEndpoint {
  enabled: boolean;
  url: string | null;
}

export interface AccountAccessKeyList {
  keys: AccountAccessKey[];
  mcp: McpEndpoint;
}

export interface AccountAccessKeyRequest {
  name: string;
  scope: string;
  ttlDays: number;
}

type Fetcher = (input: RequestInfo | URL, init?: RequestInit) => Promise<Response>;

export interface AccountAccessKeysClient {
  list(): Promise<AccountAccessKeyList>;
  /** Issues a key and returns its plaintext, which the server sends this once. */
  create(request: AccountAccessKeyRequest): Promise<string>;
  revoke(id: string): Promise<void>;
}

/** Null when the server does not declare the key routes. A failure's message is the server's detail, '' without one. */
export function createAccountAccessKeysClient(
  schema: ProductSchema,
  fetcher: Fetcher = (input, init) => fetch(input, init),
): AccountAccessKeysClient | null {
  const { account_access_keys: collection, account_access_key: item } = schema.runtime.http.routes;
  if (!collection || !item || !schema.access_keys) return null;

  const request = async (url: string, init: RequestInit): Promise<Record<string, unknown>> => {
    const response = await fetcher(url, init);
    const body = record(response.status === 204 ? null : await response.json().catch(() => null));
    if (!response.ok) {
      throw new RequestFailure(typeof body.detail === 'string' ? body.detail : '', responseRequestId(response, body));
    }
    return body;
  };

  return {
    async list() {
      const body = await request(collection, { method: 'GET' });
      if (!Array.isArray(body.data)) throw new RequestFailure('');
      // An older server sends no `mcp`: it reads as not enabled.
      const mcp = record(body.mcp);
      return {
        keys: body.data as AccountAccessKey[],
        mcp: { enabled: mcp.enabled === true, url: typeof mcp.url === 'string' && mcp.url ? mcp.url : null },
      };
    },
    async create({ name, scope, ttlDays }) {
      const body = await request(collection, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name, scopes: [scope], ttl_days: ttlDays }),
      });
      if (typeof body.key !== 'string' || !body.key) throw new RequestFailure('');
      return body.key;
    },
    async revoke(id) {
      await request(item.replace('{id}', encodeURIComponent(id)), { method: 'DELETE' });
    },
  };
}

function record(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {};
}

export type OpencodeVersion = 'v2' | 'v1';

/**
 * The opencode configuration for this server. V2 lists servers under `mcp.servers`, V1 directly under `mcp`.
 * The listener speaks this one revision only, and opencode V2 before 2.4 opens with the older handshake unless told.
 */
export function opencodeConfig(version: OpencodeVersion, url: string, key: string): string {
  const connection = { oauth: false, headers: { Authorization: `Bearer ${key}` } };
  const mcp = version === 'v2'
    ? { servers: { plinth: { type: 'remote', url, protocol: '2026-07-28', ...connection } } }
    : { plinth: { type: 'remote', url, enabled: true, ...connection } };
  return JSON.stringify({ $schema: 'https://opencode.ai/config.json', mcp }, null, 2);
}
