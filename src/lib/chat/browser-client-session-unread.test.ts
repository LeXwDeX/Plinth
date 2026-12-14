// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ProductSchema } from '@/lib/product-schema';
import { createChatBrowserClient } from '@/lib/chat/browser-client';

function schemaFixture(): ProductSchema {
  return structuredClone(defaultCatalog.application) as unknown as ProductSchema;
}

describe('ChatBrowserClient session read state (#1174)', () => {
  it('reads the unread count of a listed session and leaves it absent when there is none', async () => {
    const schema = schemaFixture();
    const fields = schema.chat.api.response_fields;
    expect(fields.unread_task_count).toBeTruthy();
    const client = createChatBrowserClient(schema, {
      fetcher: async () => Response.json({
        sessions: [
          { [fields.id]: 'a', [fields.title]: 'A', [fields.has_unread!]: true, [fields.unread_task_count!]: 2 },
          { [fields.id]: 'b', [fields.title]: 'B', [fields.has_unread!]: false },
        ],
        next_cursor: '',
        total: 2,
        unread_sessions: 1,
      }),
    });
    const page = await client.listSessionPage({ search: '', limit: 10 });
    expect(page.sessions.map((session) => session.unreadTaskCount)).toEqual([2, undefined]);
    expect(page.unreadSessions).toBe(1);
  });

  it('asks for the unread sessions other than the shown one with exclude_session', async () => {
    const schema = schemaFixture();
    const urls: string[] = [];
    const client = createChatBrowserClient(schema, {
      fetcher: async (input) => {
        urls.push(String(input));
        return Response.json({ sessions: [], next_cursor: '', total: 0 });
      },
    });
    const page = await client.listSessionPage({ search: '', limit: 1, excludeSession: 'sess one' });
    expect(new URL(urls[0], 'http://localhost').searchParams.get('exclude_session')).toBe('sess one');
    expect(page.unreadSessions).toBe(0);
    await client.listSessionPage({ search: '', limit: 1 });
    expect(new URL(urls[1], 'http://localhost').searchParams.has('exclude_session')).toBe(false);
  });

  it('posts the viewed time to the Schema route and tolerates a deleted session', async () => {
    const schema = schemaFixture();
    const calls: { url: string; method: string | undefined }[] = [];
    let status = 204;
    const client = createChatBrowserClient(schema, {
      fetcher: async (input, init) => {
        calls.push({ url: String(input), method: init?.method });
        return new Response(null, { status });
      },
    });
    await client.markSessionViewed('s 1');
    expect(calls).toEqual([{ url: '/api/v1/chat/sessions/s%201/viewed', method: 'POST' }]);
    status = 404;
    await expect(client.markSessionViewed('s1')).resolves.toBeUndefined();
    status = 500;
    await expect(client.markSessionViewed('s1')).rejects.toMatchObject({ status: 500 });
  });

  it('asks for a keepalive request only when told the page is going away', async () => {
    const schema = schemaFixture();
    const inits: (RequestInit | undefined)[] = [];
    const client = createChatBrowserClient(schema, {
      fetcher: async (_input, init) => {
        inits.push(init);
        return new Response(null, { status: 204 });
      },
    });
    await client.markSessionViewed('s1', { keepalive: true });
    await client.markSessionViewed('s1');
    expect(inits.map((init) => init?.keepalive)).toEqual([true, undefined]);
  });

  it('does nothing when the server declares no viewed route', async () => {
    const schema = schemaFixture();
    delete schema.runtime.http.routes.chat_session_viewed;
    let called = false;
    const client = createChatBrowserClient(schema, { fetcher: async () => { called = true; return new Response(null, { status: 204 }); } });
    await client.markSessionViewed('s1');
    expect(called).toBe(false);
  });
});
