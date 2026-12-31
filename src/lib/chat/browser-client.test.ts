import { afterEach, describe, expect, it, vi } from 'vitest';
import defaultCatalog from '../../../internal/catalog/default_catalog.json';
import type { ProductSchema } from '@/lib/product-schema';
import { createChatBrowserClient, type ChatSemanticEvent } from '@/lib/chat/browser-client';

function schemaFixture(): ProductSchema {
  return structuredClone(defaultCatalog.application) as ProductSchema;
}

describe('ChatBrowserClient', () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('branches through the configured route and keeps lineage and the canvas notice', async () => {
    const schema = schemaFixture();
    schema.runtime.http.routes.chat_session_branch = '/configured/{sessionID}/branch';
    const fetcher = vi.fn(async (_input, _init) => Response.json({ session: { id: 'new', title: 'New', createdAt: '', updatedAt: '', parent_session_id: 'old', parent_message_id: 'm', parent_title: 'Old', parent_deleted: false }, canvas_copied: true }, { status: 201 }));
    const client = createChatBrowserClient(schema, { fetcher });
    expect(await client.branchSession('old/1', 'm')).toMatchObject({ session: { id: 'new', parentSessionId: 'old', parentMessageId: 'm', parentTitle: 'Old', parentDeleted: false }, canvasCopied: true });
    expect(fetcher).toHaveBeenCalledWith('/configured/old%2F1/branch', expect.objectContaining({ method: 'POST', body: '{"messageId":"m"}' }));
  });

  it('returns the server branch refusal without creating a session', async () => {
    const client = createChatBrowserClient(schemaFixture(), { fetcher: async () => Response.json({ detail: 'not ready' }, { status: 409 }) });
    await expect(client.branchSession('s', 'm')).rejects.toMatchObject({ status: 409, message: 'not ready' });
  });

  it('preserves Gemini ratio and resolution from the Chat or Canvas controls', async () => {
    const schema = schemaFixture();
    let sent: Record<string, unknown> = {};
    const client = createChatBrowserClient(schema, {
      fetcher: async (_input, init) => {
        sent = JSON.parse(String(init?.body));
        return Response.json({
          [schema.chat.api.response_fields.message_id]: 'assistant',
          [schema.chat.api.response_fields.session_id]: 'session',
        });
      },
    });
    await client.startTurn('session', 'paint', {
      model: 'gemini-nano-banana-3', aspectRatio: '16:9', imageSize: '2K',
    }, new AbortController().signal);
    expect(sent).toMatchObject({ ai_model: 'gemini-nano-banana-3', aspect_ratio: '16:9', image_size: '2K' });
    expect(sent).not.toHaveProperty('eca_image_config');
  });

  it('reads and writes the session notes through the Schema route and member names', async () => {
    const schema = schemaFixture();
    schema.runtime.http.routes.chat_session_notes = '/configured/{sessionID}/summary';
    schema.chat.api.fields.notes = 'configured-notes-in';
    schema.chat.api.response_fields.notes = 'configured-notes-out';
    const calls: Array<{ url: string; method: string; body?: unknown }> = [];
    const client = createChatBrowserClient(schema, {
      fetcher: async (input, init) => {
        const method = init?.method ?? 'GET';
        calls.push({ url: String(input), method, body: init?.body ? JSON.parse(String(init.body)) : undefined });
        if (String(input).includes('missing')) return Response.json({ error: 'gone' }, { status: 404 });
        return Response.json({ id: 's', 'configured-notes-out': method === 'PUT' ? 'saved text' : 'stored' });
      },
    });
    expect(await client.getNotes('s/1')).toBe('stored');
    expect(await client.setNotes('s/1', 'new')).toBe('saved text');
    expect(calls).toEqual([
      { url: '/configured/s%2F1/summary', method: 'GET' },
      { url: '/configured/s%2F1/summary', method: 'PUT', body: { 'configured-notes-in': 'new' } },
    ]);
    await expect(client.getNotes('missing')).rejects.toMatchObject({ status: 404, message: 'gone' });
    delete schema.runtime.http.routes.chat_session_notes;
    await expect(createChatBrowserClient(schema).getNotes('s')).rejects.toBeInstanceOf(Error);
  });

  it('reads the session self-check records through the Schema route and field names (#246)', async () => {
    const schema = schemaFixture();
    schema.runtime.http.routes.chat_session_self_checks = '/configured/{sessionID}/self-checks';
    schema.chat.api.response_fields.self_checks = 'configured-self-checks';
    schema.chat.api.response_fields.task_id = 'configured-task';
    schema.chat.api.response_fields.status = 'configured-status';
    schema.chat.api.response_fields.rounds_used = 'configured-rounds';
    schema.chat.api.response_fields.checks = 'configured-checks';
    schema.chat.api.response_fields.conclusion = 'configured-conclusion';
    const calls: string[] = [];
    const client = createChatBrowserClient(schema, {
      fetcher: async (input) => {
        calls.push(String(input));
        if (String(input).includes('missing')) return Response.json({ error: 'gone' }, { status: 404 });
        return Response.json({
          id: 's',
          'configured-self-checks': [{
            'configured-task': 'task-a',
            'configured-status': 'passed',
            'configured-rounds': 2,
            'configured-checks': [{ round: 1, kind: 'reference', tool: 'compare_model_reference', views: ['front'], handles: ['@img1'], ok: true }],
            'configured-conclusion': { status: 'passed', summary: 'matches' },
          }],
        });
      },
    });
    const records = await client.getSelfChecks('s/1');
    expect(records).toHaveLength(1);
    expect(records[0]).toMatchObject({ taskId: 'task-a', status: 'passed', roundsUsed: 2 });
    expect(records[0].checks[0]).toMatchObject({ kind: 'reference', handles: ['@img1'] });
    expect(records[0].conclusion?.summary).toBe('matches');
    expect(calls).toEqual(['/configured/s%2F1/self-checks']);
    await expect(client.getSelfChecks('missing')).rejects.toMatchObject({ status: 404, message: 'gone' });
    delete schema.runtime.http.routes.chat_session_self_checks;
    await expect(createChatBrowserClient(schema).getSelfChecks('s')).rejects.toBeInstanceOf(Error);
  });

  it('reads and replaces the session style lock through Schema fields and keeps server detail', async () => {
    const schema = schemaFixture();
    schema.runtime.http.routes.chat_session_style_lock = '/configured/{sessionID}/style';
    schema.chat.api.response_fields.style_lock = 'configured-style-lock';
    schema.chat.api.style_lock.enabled = 'configured-enabled';
    schema.chat.api.style_lock.text = 'configured-text';
    schema.chat.api.style_lock.references = 'configured-references';
    const calls: Array<{ url: string; method: string; body?: unknown }> = [];
    const client = createChatBrowserClient(schema, {
      fetcher: async (input, init) => {
        const method = init?.method ?? 'GET';
        calls.push({ url: String(input), method, body: init?.body ? JSON.parse(String(init.body)) : undefined });
        if (method === 'PUT') {
          return Response.json({ configuredStyle: 'ignored', 'configured-style-lock': { 'configured-enabled': true, 'configured-text': 'saved', 'configured-references': ['a2', 'a1'] } });
        }
        return Response.json({ 'configured-style-lock': { 'configured-enabled': true, 'configured-text': 'ink', 'configured-references': ['a1', 'a2'] } });
      },
    });
    expect(await client.getStyleLock('s/1')).toEqual({ enabled: true, text: 'ink', references: ['a1', 'a2'] });
    expect(await client.setStyleLock('s/1', { enabled: false, text: 'new', references: ['a2'] })).toEqual({ enabled: true, text: 'saved', references: ['a2', 'a1'] });
    expect(calls).toEqual([
      { url: '/configured/s%2F1/style', method: 'GET' },
      { url: '/configured/s%2F1/style', method: 'PUT', body: { 'configured-enabled': false, 'configured-text': 'new', 'configured-references': ['a2'] } },
    ]);
    const failed = createChatBrowserClient(schema, { fetcher: async () => Response.json({ detail: 'reference rejected' }, { status: 400 }) });
    await expect(failed.setStyleLock('s', { enabled: true, text: '', references: ['bad'] })).rejects.toMatchObject({ status: 400, message: 'reference rejected' });
  });

  it('reads, sets and clears the session pick through the Schema route and member names', async () => {
    const schema = schemaFixture();
    schema.runtime.http.routes.chat_session_pick = '/configured/{sessionID}/chosen';
    schema.chat.api.response_fields.pick = 'configured-pick';
    schema.chat.api.attachment.asset_id = 'configuredAsset';
    const calls: Array<{ url: string; method: string; body?: unknown }> = [];
    const picked = { handle: '@img2', kind: 'image', role: 'generated', configuredAsset: 'a1', [schema.chat.api.attachment.task_id]: 't1' };
    const client = createChatBrowserClient(schema, {
      fetcher: async (input, init) => {
        const method = init?.method ?? 'GET';
        calls.push({ url: String(input), method, body: init?.body ? JSON.parse(String(init.body)) : undefined });
        if (String(input).includes('missing')) return Response.json({ error: 'gone' }, { status: 404 });
        return Response.json({ 'configured-pick': method === 'DELETE' || String(input).includes('empty') ? null : picked });
      },
    });
    expect(await client.getPick('s/1')).toMatchObject({ handle: '@img2', assetId: 'a1', taskId: 't1' });
    expect(await client.getPick('empty')).toBeNull();
    expect(await client.setPick('s/1', { kind: 'image', taskId: 't1', assetId: 'a1' })).toMatchObject({ assetId: 'a1' });
    await client.clearPick('s/1');
    expect(calls).toEqual([
      { url: '/configured/s%2F1/chosen', method: 'GET' },
      { url: '/configured/empty/chosen', method: 'GET' },
      { url: '/configured/s%2F1/chosen', method: 'PUT', body: { kind: 'image', configuredAsset: 'a1', [schema.chat.api.attachment.task_id]: 't1' } },
      { url: '/configured/s%2F1/chosen', method: 'DELETE' },
    ]);
    await expect(client.getPick('missing')).rejects.toMatchObject({ status: 404, message: 'gone' });
    await expect(client.setPick('missing', { kind: 'image', taskId: 't', assetId: 'a' })).rejects.toMatchObject({ status: 404 });
    delete schema.runtime.http.routes.chat_session_pick;
    await expect(createChatBrowserClient(schema).getPick('s')).rejects.toBeInstanceOf(Error);
  });

  it('keeps an accepted pick that has no handle and drops one of an unknown kind', async () => {
    const schema = schemaFixture();
    let body: unknown = { pick: { kind: 'image', assetId: 'a1', taskId: 't1' } };
    const client = createChatBrowserClient(schema, { fetcher: async () => Response.json(body) });
    // The server accepts a picture that has no handle (an older message, a model screenshot): it must not read as "nothing picked".
    expect(await client.getPick('s')).toMatchObject({ handle: '', kind: 'image', assetId: 'a1', taskId: 't1' });
    expect(await client.setPick('s', { kind: 'image', taskId: 't1', assetId: 'a1' })).toMatchObject({ handle: '', assetId: 'a1' });
    body = { pick: { kind: 'audio', taskId: 't1' } };
    expect(await client.getPick('s')).toBeNull();
    body = { pick: null };
    expect(await client.getPick('s')).toBeNull();
  });

  it('reads and replaces the production brief through the Schema route and member names (#103)', async () => {
    const schema = schemaFixture();
    schema.runtime.http.routes.chat_session_brief = '/configured/{sessionID}/brief';
    schema.chat.api.fields.brief = 'configured-brief-in';
    schema.chat.api.response_fields.brief = 'configured-brief-out';
    const calls: Array<{ url: string; method: string; body?: unknown }> = [];
    const client = createChatBrowserClient(schema, {
      fetcher: async (input, init) => {
        const method = init?.method ?? 'GET';
        calls.push({ url: String(input), method, body: init?.body ? JSON.parse(String(init.body)) : undefined });
        if (String(input).includes('missing')) return Response.json({ error: 'gone' }, { status: 404 });
        return Response.json({
          'configured-brief-out': method === 'PUT' ? { purpose: 'game_prop' } : { style: 'low poly', needs_rig: true },
        });
      },
    });
    expect(await client.getBrief('s/1')).toEqual({ style: 'low poly', needs_rig: true });
    expect(await client.setBrief('s/1', { purpose: 'game_prop' })).toEqual({ purpose: 'game_prop' });
    // An empty brief is sent as null: the server clears the stored brief.
    await client.setBrief('s/2', {});
    expect(calls).toEqual([
      { url: '/configured/s%2F1/brief', method: 'GET', body: undefined },
      { url: '/configured/s%2F1/brief', method: 'PUT', body: { 'configured-brief-in': { purpose: 'game_prop' } } },
      { url: '/configured/s%2F2/brief', method: 'PUT', body: { 'configured-brief-in': null } },
    ]);
    await expect(client.getBrief('missing')).rejects.toMatchObject({ status: 404, message: 'gone' });
    delete schema.runtime.http.routes.chat_session_brief;
    // Without a declared route there is no brief to read; saving one is a configuration error.
    await expect(createChatBrowserClient(schema).getBrief('s')).resolves.toEqual({});
    await expect(createChatBrowserClient(schema).setBrief('s', { style: 'x' })).rejects.toBeInstanceOf(Error);
  });

  it('reads the session brief and budget from the Schema response fields (#103)', async () => {
    const schema = schemaFixture();
    schema.runtime.http.legacy_routes.chat_sessions = '/configured/sessions';
    schema.chat.api.response_fields.brief = 'configured-brief';
    schema.chat.api.response_fields.budget = 'configured-budget';
    const client = createChatBrowserClient(schema, {
      fetcher: async () => Response.json({
        id: 's1', title: 'Session', created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:01Z',
        'configured-brief': { purpose: 'game_prop', style: 'low poly' },
        'configured-budget': {
          id: 'b1', state: 'active',
          units: [{ unit: 'tripo.credit', unit_label: 'Tripo credits', limit: '300', spent: '120', reserved: '10', remaining: '170' }],
          plan: { title: '制作计划', steps: [{ capability: 'text-to-3d', offering_id: 'tripo-v3',
            estimate: { unit: 'tripo.credit', unit_label: 'Tripo credits', amount: '100' } }] },
        },
      }),
    });
    const session = await client.createSession();
    expect(session.brief).toEqual({ purpose: 'game_prop', style: 'low poly' });
    expect(session.budget).toMatchObject({
      id: 'b1', state: 'active',
      units: [{ unit: 'tripo.credit', unitLabel: 'Tripo credits', limit: '300', spent: '120', reserved: '10', remaining: '170' }],
      plan: { steps: [{ capability: 'text-to-3d', offeringId: 'tripo-v3',
        estimate: { unit: 'tripo.credit', unit_label: 'Tripo credits', amount: '100' } }] },
    });
  });

  it('reads the session version chain through the Schema route', async () => {
    const schema = schemaFixture();
    schema.runtime.http.routes.chat_session_lineage = '/configured/{sessionID}/versions';
    const urls: string[] = [];
    const client = createChatBrowserClient(schema, {
      fetcher: async (input) => {
        urls.push(String(input));
        if (String(input).includes('missing')) return Response.json({ error: 'gone' }, { status: 404 });
        return Response.json({
          nodes: [{ id: 't1', kind: 'task', task_id: 't1', created_at: '2026-01-01T00:00:00Z', assets: [{ id: 'a1', role: 'image', media_type: 'image/png', ordinal: 0, url: '/api/v1/tasks/t1/assets/a1' }] }],
          edges: [], truncated: false,
        });
      },
    });
    expect((await client.getLineage('s/1')).nodes).toMatchObject([{ id: 't1', assets: [{ id: 'a1', kind: 'image' }] }]);
    expect(urls).toEqual(['/configured/s%2F1/versions']);
    await expect(client.getLineage('missing')).rejects.toMatchObject({ status: 404, message: 'gone' });
    delete schema.runtime.http.routes.chat_session_lineage;
    await expect(createChatBrowserClient(schema).getLineage('s')).rejects.toBeInstanceOf(Error);
  });

  it('sends the per-domain model choices under the Schema field name', async () => {
    const schema = schemaFixture();
    schema.chat.api.fields.domain_models = 'configured-domain-models';
    let sent: Record<string, unknown> = {};
    const client = createChatBrowserClient(schema, {
      fetcher: async (_input, init) => {
        sent = JSON.parse(String(init?.body));
        return Response.json({ messageId: 'assistant', sessionId: 'session' });
      },
    });
    await client.startTurn('session', 'hi', {
      creativeDomain: 'image', model: 'image-model', domainModels: { 'model-3d': 'three-model' },
    }, new AbortController().signal);
    expect(sent['configured-domain-models']).toEqual({ 'model-3d': 'three-model' });
    expect(sent).toMatchObject({ ai_model: 'image-model' });
    await client.startTurn('session', 'hi', { domainModels: {} }, new AbortController().signal);
    expect(sent).not.toHaveProperty('configured-domain-models');
  });

  it('sends attachment claims and the selection, and reads back verified attachments', async () => {
    const schema = schemaFixture();
    schema.chat.api.fields.attachments = 'configured-claims';
    schema.chat.api.fields.selection = 'configured-selected';
    schema.chat.api.fields.input_source = 'configured-source';
    schema.chat.api.fields.selection_mask = 'configured-mask-member';
    schema.chat.api.response_fields.attachments = 'configured-objects';
    schema.chat.api.attachment.asset_id = 'configured-asset';
    let sent: Record<string, unknown> = {};
    const client = createChatBrowserClient(schema, {
      fetcher: async (input, init) => {
        if (init?.method === 'POST') {
          sent = JSON.parse(String(init.body));
          return Response.json({ messageId: 'assistant', sessionId: 'session' });
        }
        expect(String(input)).toContain('session');
        return Response.json({ messages: [{
          id: 'm1', role: schema.chat.roles.user, content: 'hi', createdAt: '2026-01-01T00:00:00Z',
          'configured-objects': [{ handle: '@img1', kind: 'image', role: 'capture', 'configured-asset': 'shot', taskId: 'model-1', captureId: 'capture-1', imageSlot: 1 }],
        }], next_cursor: '' });
      },
    });
    await client.startTurn('session', 'hi', {
      imageURLs: ['/api/v1/assets/shot'],
      attachments: [{ kind: 'image', imageSlot: 1, assetId: 'shot', captureId: 'capture-1', taskId: 'model-1' }],
      selection: [{ kind: 'model', taskId: 'model-1' }],
      inputSource: 'canvas',
      selectionMask: { maskAssetId: 'mask-asset' },
    }, new AbortController().signal);
    // #266: the declared source travels under its Schema field name.
    expect(sent['configured-source']).toBe('canvas');
    expect(sent['configured-claims']).toEqual([
      { kind: 'image', 'configured-asset': 'shot', taskId: 'model-1', captureId: 'capture-1', imageSlot: 1 },
    ]);
    expect(sent['configured-selected']).toEqual([{ kind: 'model', taskId: 'model-1' }]);
    // #244: the mask asset travels as the frozen selectionMask member.
    expect(sent['configured-mask-member']).toEqual({ maskAssetId: 'mask-asset' });
    const { messages } = await client.listMessagePage('session', { limit: 50 });
    expect(messages[0].attachments).toEqual([
      expect.objectContaining({ handle: '@img1', kind: 'image', role: 'capture', assetId: 'shot', captureId: 'capture-1', imageSlot: 1 }),
    ]);
    // Without claims nothing is sent for them.
    await client.startTurn('session', 'plain', {}, new AbortController().signal);
    expect(sent).not.toHaveProperty('configured-claims');
    expect(sent).not.toHaveProperty('configured-selected');
    expect(sent).not.toHaveProperty('configured-source');
    expect(sent).not.toHaveProperty('configured-mask-member');
  });

  it('sends the answer to a choice card under its Schema field (#321)', async () => {
    const schema = schemaFixture();
    schema.chat.api.fields.choice_answer = 'configured-answer';
    let sent: Record<string, unknown> = {};
    const client = createChatBrowserClient(schema, {
      fetcher: async (_input, init) => {
        sent = JSON.parse(String(init?.body));
        return Response.json({ messageId: 'assistant', sessionId: 'session' });
      },
    });
    await client.startTurn('session', '选择', { choiceAnswer: { choiceId: 'choice_1', optionId: 'hyper3d/bang/rodin-task' } });
    expect(sent['configured-answer']).toEqual({ choice_id: 'choice_1', option_id: 'hyper3d/bang/rodin-task' });
    await client.startTurn('session', '默认', { choiceAnswer: { choiceId: 'choice_1', useDefault: true } });
    expect(sent['configured-answer']).toEqual({ choice_id: 'choice_1', use_default: true });
    await client.startTurn('session', 'plain', {});
    expect(sent).not.toHaveProperty('configured-answer');
  });

  it('resolves the Schema tool capability by reference-image presence', () => {
    const schema = schemaFixture();
    schema.chat.tools[0].capability = 'configured-with-reference';
    schema.chat.tools[0].fallback_capability =
      'configured-without-reference';
    const client = createChatBrowserClient(schema);

    expect(client.generationCapability(0)).toBe(
      'configured-without-reference',
    );
    expect(client.generationCapability(2)).toBe(
      'configured-with-reference',
    );
  });

  it('enhances a prompt through the Schema-configured API contract', async () => {
    const schema = schemaFixture();
    schema.runtime.http.legacy_routes.prompt_enhance =
      '/configured/prompt-enhance';
    schema.chat.api.prompt_enhance.prompt_field = 'configured-prompt';
    schema.chat.api.prompt_enhance.capability_field =
      'configured-capability';
    schema.chat.api.prompt_enhance.model_field = 'configured-model';
    schema.chat.api.prompt_enhance.result_field = 'configured-result';

    let requestedURL = '';
    let requestedBody: unknown;
    const client = createChatBrowserClient(schema, {
      fetcher: async (input, init) => {
        requestedURL = String(input);
        requestedBody = JSON.parse(String(init?.body));
        return Response.json({
          'configured-result': 'configured enhanced prompt',
        });
      },
    });

    const result = await client.enhancePrompt(
      'original prompt',
      'image-capability',
      'image-model',
    );

    expect(requestedURL).toBe('/configured/prompt-enhance');
    expect(requestedBody).toEqual({
      'configured-prompt': 'original prompt',
      'configured-capability': 'image-capability',
      'configured-model': 'image-model',
    });
    expect(result).toBe('configured enhanced prompt');
  });

  it('decodes workbench prompt fields from the Schema contract', async () => {
    const schema = schemaFixture();
    const contract = schema.chat.api.prompt_enhance;
    contract.prompt_result_field = 'configured-prompt-result';
    contract.negative_prompt_result_field =
      'configured-negative-result';
    const client = createChatBrowserClient(schema, {
      fetcher: async () =>
        Response.json({
          'configured-prompt-result': 'configured prompt',
          'configured-negative-result': 'configured negative',
        }),
    });

    const result = await client.enhancePromptResult(
      'original',
      'text-to-image',
      'gpt-image-2',
    );

    expect(result).toEqual({
      prompt: 'configured prompt',
      negativePrompt: 'configured negative',
    });
  });

  it('loads and normalizes the Schema-configured Skill Catalog', async () => {
    const schema = schemaFixture();
    schema.runtime.http.routes.chat_skills = '/configured/skill-schema';
    const fields = schema.chat.skills.fields;
    fields.revision = 'configured-revision';
    fields.skills = 'configured-items';
    fields.id = 'configured-id';
    fields.name = 'configured-name';
    fields.name_zh = 'configured-name-zh';
    fields.category = 'configured-category';
    fields.recommended_size = 'configured-size';
    fields.thumbnail_path = 'configured-thumbnail';
    fields.raw_image_url = 'configured-raw-image';
    fields.prompt = 'configured-prompt';
    fields.image_to_image_template = 'configured-i2i-template';
    fields.tags = 'configured-tags';
    fields.tool = 'configured-tool';
    fields.requires_image = 'configured-needs-image';
    fields.default_message = 'configured-default-text';
    fields.one_shot = 'configured-one-shot';
    fields.apply = 'configured-apply';

    let requestedURL = '';
    const client = createChatBrowserClient(schema, {
      fetcher: async (input) => {
        requestedURL = String(input);
        return Response.json({
          'configured-revision': 'catalog-revision',
          'configured-items': [
            {
              'configured-id': 'skill-a',
              'configured-name': 'Skill A',
              'configured-name-zh': '技能 A',
              'configured-category': 'configured-category-a',
              'configured-size': '1024x1024',
              'configured-thumbnail': '/configured-thumbnail.webp',
              'configured-raw-image': 'https://example.test/raw.png',
              'configured-prompt': 'configured prompt',
              'configured-i2i-template': 'configured template',
              'configured-tags': ['configured-tag'],
              'configured-apply': 'instruction',
            },
            {
              'configured-id': 'system-three-view',
              'configured-name': 'Three-view',
              'configured-name-zh': '三视图',
              'configured-category': '',
              'configured-size': '',
              'configured-thumbnail': '',
              'configured-raw-image': '',
              'configured-prompt': 'make three views',
              'configured-tool': 'create_three_view',
              'configured-needs-image': true,
              'configured-default-text': '用这张图生成三视图',
              'configured-one-shot': true,
            },
          ],
        });
      },
    });

    const catalog = await client.listSkills();

    expect(requestedURL).toBe('/configured/skill-schema');
    expect(catalog).toEqual({
      revision: 'catalog-revision',
      skills: [
        {
          id: 'skill-a',
          name: 'Skill A',
          displayName: '技能 A',
          category: 'configured-category-a',
          recommendedSize: '1024x1024',
          thumbnailPath: '/configured-thumbnail.webp',
          rawImageURL: 'https://example.test/raw.png',
          prompt: 'configured prompt',
          imageToImageTemplate: 'configured template',
          tags: ['configured-tag'],
          apply: 'instruction',
        },
        {
          id: 'system-three-view',
          name: 'Three-view',
          displayName: '三视图',
          category: '',
          recommendedSize: '',
          thumbnailPath: '',
          rawImageURL: '',
          prompt: 'make three views',
          tool: 'create_three_view',
          requiresImage: true,
          defaultMessage: '用这张图生成三视图',
          oneShot: true,
        },
      ],
    });
  });

  it('starts a turn using only Product Schema routes and wire fields', async () => {
    const schema = schemaFixture();
    schema.runtime.http.legacy_routes.chat_messages =
      '/configured/chat/{sessionID}/turns';
    schema.chat.api.fields.content = 'configured-content';
    schema.chat.api.fields.image_urls = 'configured-images';
    schema.chat.api.fields.aspect_ratio = 'configured-aspect';
    schema.chat.api.fields.pose_mode = 'configured-pose';
    schema.chat.api.fields.ai_model = 'configured-model';
    schema.chat.api.fields.size = 'configured-size';
    schema.chat.api.fields.image_size = 'configured-image-size';
    schema.chat.api.fields.parameters = 'configured-parameters';
    schema.chat.api.fields.skill = 'configured-skill';
    schema.chat.api.fields.skill_id = 'configured-skill-id';
    schema.chat.api.fields.skill_name = 'configured-skill-name';
    schema.chat.api.fields.reference_image_indices = 'configured-references';
    schema.chat.api.response_fields.message_id = 'configured-message-id';
    schema.chat.api.response_fields.session_id = 'configured-session-id';

    let requestedURL = '';
    let requestedBody: unknown;
    const client = createChatBrowserClient(schema, {
      fetcher: async (input, init) => {
        requestedURL = String(input);
        requestedBody = JSON.parse(String(init?.body));
        return Response.json({
          'configured-message-id': 'assistant-a',
          'configured-session-id': 'session-a',
        });
      },
    });

    const accepted = await client.startTurn(
      'session / a',
      'draw',
      {
        imageURLs: ['/configured/reference'],
        aspectRatio: '16:9',
        poseMode: 'configured-pose-value',
        model: 'configured-model-value',
        size: 'configured-size-value',
        imageSize: 'configured-image-size-value',
        parameters: { configuredQuality: 'xhigh' },
        skill: { id: 'skill-a', name: 'Configured Skill' },
        referenceImageIndices: [2, 4],
        styleLockSkipped: true,
      },
      new AbortController().signal,
    );

    expect(requestedURL).toBe('/configured/chat/session%20%2F%20a/turns');
    expect(requestedBody).toEqual({
      'configured-content': 'draw',
      'configured-images': ['/configured/reference'],
      'configured-aspect': '16:9',
      'configured-pose': 'configured-pose-value',
      'configured-model': 'configured-model-value',
      'configured-size': 'configured-size-value',
      'configured-image-size': 'configured-image-size-value',
      'configured-parameters': { configuredQuality: 'xhigh' },
      'configured-skill': {
        'configured-skill-id': 'skill-a',
        'configured-skill-name': 'Configured Skill',
      },
      'configured-references': [2, 4],
      styleLockSkipped: true,
    });
    expect(accepted).toEqual({
      assistantMessageID: 'assistant-a',
      sessionID: 'session-a',
    });
  });

  it('normalizes messages from Schema-configured response fields and roles', async () => {
    const schema = schemaFixture();
    schema.runtime.http.legacy_routes.chat_messages =
      '/configured/chat/{sessionID}/messages';
    schema.chat.api.response_fields.id = 'configured-id';
    schema.chat.api.response_fields.role = 'configured-role';
    schema.chat.api.response_fields.content = 'configured-content';
    schema.chat.api.response_fields.image_urls = 'configured-images';
    schema.chat.api.response_fields.tool_calls = 'configured-tools';
    schema.chat.api.response_fields.tool_name = 'configured-tool-name';
    schema.chat.api.response_fields.task_id = 'configured-task-id';
    schema.chat.api.response_fields.created_at = 'configured-created';
    schema.chat.roles.user = 'configured-user-role';
    schema.chat.roles.assistant = 'configured-assistant-role';
    schema.chat.state.pending_content = 'configured-pending-content';
    schema.chat.tools[0].name = 'configured-tool';
    schema.chat.tools[0].pending_capability = 'configured-capability';

    let requestedURL = '';
    const client = createChatBrowserClient(schema, {
      fetcher: async (input) => {
        requestedURL = String(input);
        return Response.json({ messages: [
          {
            'configured-id': 'message-a',
            'configured-role': 'configured-assistant-role',
            'configured-content': 'configured-pending-content',
            'configured-images': JSON.stringify(['/configured/image']),
            'configured-tools': JSON.stringify([
              {
                'configured-tool-name': 'configured-tool',
                'configured-task-id': 'task-a',
              },
            ]),
            'configured-created': '2026-07-26T10:00:00.000Z',
          },
        ], next_cursor: '' });
      },
    });

    const { messages } = await client.listMessagePage('session / a', { limit: 50 });

    expect(requestedURL).toBe(
      '/configured/chat/session%20%2F%20a/messages?limit=50',
    );
    expect(messages).toEqual([
      {
        id: 'message-a',
        role: 'assistant',
        content: '',
        images: [
          { url: '/configured/image', taskId: 'task-a' },
        ],
        isPending: true,
        pendingTaskTypes: ['configured-capability'],
        taskIds: ['task-a'],
        toolCalls: [{ name: 'configured-tool', taskId: 'task-a' }],
        toolCallCount: 1,
        createdAt: Date.parse('2026-07-26T10:00:00.000Z'),
      },
    ]);
  });

  it('counts the tool calls of an assistant message and leaves user messages without a count (#275)', async () => {
    const schema = schemaFixture();
    const fields = schema.chat.api.response_fields;
    const client = createChatBrowserClient(schema, {
      fetcher: async () => Response.json({ messages: [
        { [fields.id]: 'u1', [fields.role]: schema.chat.roles.user, [fields.content]: 'hi', [fields.created_at]: 1 },
        { [fields.id]: 'a0', [fields.role]: schema.chat.roles.assistant, [fields.content]: 'plain', [fields.created_at]: 2 },
        {
          [fields.id]: 'a1', [fields.role]: schema.chat.roles.assistant, [fields.content]: 'done', [fields.created_at]: 3,
          [fields.tool_calls]: JSON.stringify([{ [fields.tool_name]: 'a' }, { [fields.tool_name]: 'b' }, { [fields.tool_name]: 'c' }]),
        },
      ], next_cursor: '' }),
    });
    const { messages } = await client.listMessagePage('s', { limit: 50 });
    expect(messages.map((message) => message.toolCallCount)).toEqual([undefined, 0, 3]);
  });

  it('reads one page of messages with limit and before, oldest first, and reports errors', async () => {
    const schema = schemaFixture();
    const requested: string[] = [];
    let status = 200;
    const client = createChatBrowserClient(schema, {
      fetcher: async (input) => {
        requested.push(String(input));
        if (status !== 200) return Response.json({ error: 'configured bad page' }, { status });
        return Response.json({
          messages: [
            { id: 'older', role: schema.chat.roles.user, content: 'first', createdAt: '2026-10-12T09:00:00Z' },
            { id: 'newer', role: schema.chat.roles.assistant, content: 'second', createdAt: '2026-10-12T09:01:00Z' },
          ],
          next_cursor: 'cursor-1',
        });
      },
    });

    const newest = await client.listMessagePage('session / a', { limit: 2 });
    expect(newest.messages.map((message) => message.id)).toEqual(['older', 'newer']);
    expect(newest.nextCursor).toBe('cursor-1');
    await client.listMessagePage('session / a', { before: 'cursor-1', limit: 2 });
    expect(requested).toEqual([
      '/api/chat/sessions/session%20%2F%20a/messages?limit=2',
      '/api/chat/sessions/session%20%2F%20a/messages?limit=2&before=cursor-1',
    ]);
    status = 400;
    await expect(client.listMessagePage('s', { limit: 2 })).rejects.toMatchObject({ status: 400 });
  });

  it('gives each picture the task its attachment names, else the message\'s only task, else none', async () => {
    const schema = schemaFixture();
    const message = (id: string, extra: Record<string, unknown>) => ({
      id, role: schema.chat.roles.assistant, content: 'done', createdAt: '2026-01-01T00:00:00Z', ...extra,
    });
    const call = (taskId: string) => ({ name: 'tool', taskId });
    const client = createChatBrowserClient(schema, {
      fetcher: async () => Response.json({ messages: [
        // A 3D task's render (slot 1) and its pre-model picture (slot 2, an old image attachment) next to a 2D task's picture.
        message('m1', {
          imageUrls: ['/a', '/b', '/c'], toolCalls: [call('t-3d'), call('t-2d')],
          attachments: [
            { handle: '@model1', kind: 'model', taskId: 't-3d', imageSlot: 1 },
            { handle: '@img1', kind: 'image', taskId: 't-3d', imageSlot: 2 },
            { handle: '@img2', kind: 'image', taskId: 't-2d', imageSlot: 3 },
          ],
        }),
        // Two tasks and no attachment for slot 1: the picture is not guessed onto the first task.
        message('m2', {
          imageUrls: ['/a', '/b'], toolCalls: [call('t1'), call('t2')],
          attachments: [{ handle: '@img1', kind: 'image', taskId: 't2', imageSlot: 2 }],
        }),
        // One task, only slot 1 attached: the second picture belongs to that task too.
        message('m3', {
          imageUrls: ['/a', '/b'], toolCalls: [call('t1')],
          attachments: [{ handle: '@model1', kind: 'model', taskId: 't1', imageSlot: 1 }],
        }),
        // The same task called twice is still one task; no task at all is none.
        message('m4', { imageUrls: ['/a'], toolCalls: [call('t1'), call('t1')] }),
        message('m5', { imageUrls: ['/a'] }),
        // A new 3D message carries only the cover; the attachment names its task among several tool calls.
        message('m6', {
          imageUrls: ['/a'], toolCalls: [call('t-2d'), call('t-3d')],
          attachments: [{ handle: '@model1', kind: 'model', taskId: 't-3d', imageSlot: 1 }],
        }),
      ], next_cursor: '' }),
    });
    const { messages } = await client.listMessagePage('s', { limit: 50 });
    expect(messages.map((item) => item.images?.map((image) => image.taskId))).toEqual([
      ['t-3d', 't-3d', 't-2d'], ['', 't2'], ['t1', 't1'], ['t1'], [''], ['t-3d'],
    ]);
  });

  it('creates and normalizes a session from Product Schema', async () => {
    const schema = schemaFixture();
    schema.runtime.http.legacy_routes.chat_sessions =
      '/configured/chat/sessions';
    schema.chat.defaults.title = 'Configured default title';
    schema.chat.api.fields.title = 'configured-title-input';
    schema.chat.api.response_fields.id = 'configured-id';
    schema.chat.api.response_fields.title = 'configured-title';
    schema.chat.api.response_fields.created_at = 'configured-created';
    schema.chat.api.response_fields.updated_at = 'configured-updated';

    let requestedBody: unknown;
    const client = createChatBrowserClient(schema, {
      fetcher: async (_input, init) => {
        requestedBody = JSON.parse(String(init?.body));
        return Response.json({
          'configured-id': 'session-a',
          'configured-title': 'Configured default title',
          'configured-created': '2026-07-26T10:00:00.000Z',
          'configured-updated': '2026-07-26T10:01:00.000Z',
        });
      },
    });

    const session = await client.createSession();

    // The server applies the default title (in the reader's locale) and keeps the automatic title pending.
    expect(requestedBody).toEqual({
      'configured-title-input': '',
    });
    expect(session).toEqual({
      id: 'session-a',
      title: 'Configured default title',
      createdAt: '2026-07-26T10:00:00.000Z',
      updatedAt: '2026-07-26T10:01:00.000Z',
      // A payload without approval fields is a manual session with no credits yet.
      approvalMode: 'manual',
      estimatedCredits: 0,
      explicitModels: { image: null, 'model-3d': null },
    });
  });

  it('renames a stable session through Schema-configured routes and fields', async () => {
    const schema = schemaFixture();
    schema.runtime.http.legacy_routes.chat_session = '/configured/sessions/{sessionID}';
    schema.chat.api.fields.title = 'name';
    schema.chat.api.response_fields.title = 'name';
    schema.chat.api.response_fields.id = 'session';
    const fetcher = vi.fn(async () => Response.json({ session: 'a / b', name: 'Renamed' }));
    const client = createChatBrowserClient(schema, { fetcher });
    expect(await client.renameSession('a / b', 'Renamed')).toMatchObject({ id: 'a / b', title: 'Renamed' });
    expect(fetcher).toHaveBeenCalledWith('/configured/sessions/a%20%2F%20b', {
      method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: 'Renamed' }),
    });
  });

  it.each([400, 404, 500])('does not treat failed rename (%s) as saved', async (status) => {
    const schema = schemaFixture();
    schema.chat.api.response_fields.error = 'reason';
    const client = createChatBrowserClient(schema, {
      fetcher: async () => Response.json({ reason: 'Safe error' }, { status }),
    });
    await expect(client.renameSession('session-a', 'Name')).rejects.toMatchObject({ status, message: 'Safe error' });
  });

  it('lists sessions using Schema-configured response fields', async () => {
    const schema = schemaFixture();
    schema.runtime.http.legacy_routes.chat_sessions =
      '/configured/chat/sessions';
    schema.chat.api.response_fields.id = 'configured-id';
    schema.chat.api.response_fields.title = 'configured-title';
    schema.chat.api.response_fields.created_at = 'configured-created';
    schema.chat.api.response_fields.updated_at = 'configured-updated';
    const client = createChatBrowserClient(schema, {
      fetcher: async () => Response.json([
        {
          'configured-id': 'session-a',
          'configured-title': 'Configured title',
          'configured-created': 'configured-created-value',
          'configured-updated': 'configured-updated-value',
        },
      ]),
    });

    const sessions = await client.listSessions();

    expect(sessions).toEqual([
      {
        id: 'session-a',
        title: 'Configured title',
        createdAt: 'configured-created-value',
        updatedAt: 'configured-updated-value',
        approvalMode: 'manual',
        estimatedCredits: 0,
        explicitModels: { image: null, 'model-3d': null },
      },
    ]);
  });

  it('reads one session page with its cursor and owner-visible total', async () => {
    vi.stubGlobal('window', { location: { origin: 'http://localhost' } });
    const schema = schemaFixture();
    schema.runtime.http.legacy_routes.chat_sessions = '/configured/chat/sessions';
    const requested: string[] = [];
    let payload: Record<string, unknown> = {
      sessions: [{
        [schema.chat.api.response_fields.id]: 'session-a',
        [schema.chat.api.response_fields.title]: 'Cat',
        [schema.chat.api.response_fields.created_at]: '2026-01-01T00:00:00Z',
        [schema.chat.api.response_fields.updated_at]: '2026-01-01T00:00:00Z',
      }],
      next_cursor: 'c1',
      total: 16,
    };
    const client = createChatBrowserClient(schema, {
      fetcher: async (input) => {
        requested.push(String(input));
        return Response.json(payload);
      },
    });

    const page = await client.listSessionPage({ search: 'cat', cursor: 'c0', limit: 15 });

    expect(requested).toEqual(['/configured/chat/sessions?search=cat&limit=15&cursor=c0']);
    expect(page.total).toBe(16);
    expect(page.nextCursor).toBe('c1');
    expect(page.sessions.map((session) => session.id)).toEqual(['session-a']);

    // A missing or invalid total is a read failure, never a made-up zero.
    const invalidTotals = [undefined, null, -1, 1.5, Number.NaN, Number.POSITIVE_INFINITY, Number.MAX_SAFE_INTEGER + 1, '16'];
    for (const total of invalidTotals) {
      const invalid = createChatBrowserClient(schema, {
        fetcher: async () => ({
          ok: true,
          status: 200,
          json: async () => ({ sessions: [], next_cursor: '', total }),
        }) as Response,
      });
      await expect(invalid.listSessionPage({ search: 'cat', limit: 15 })).rejects.toMatchObject({
        name: 'ChatBrowserError',
        status: 200,
        message: schema.chat.presentation.messages.internal_error,
      });
    }
    const overflow = createChatBrowserClient(schema, {
      fetcher: async () => new Response('{"sessions":[],"next_cursor":"","total":1e999}', {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    });
    await expect(overflow.listSessionPage({ search: 'cat', limit: 15 })).rejects.toMatchObject({ status: 200 });
    payload = { sessions: [], next_cursor: '', total: 0 };
    expect((await client.listSessionPage({ search: 'cat', limit: 15 })).total).toBe(0);
  });

  it('decodes Schema-configured SSE wire events into semantic events', () => {
    const schema = schemaFixture();
    schema.runtime.http.legacy_routes.chat_stream =
      '/configured/chat/{sessionID}/events';
    schema.chat.api.fields.from_id = 'configured-from';
    schema.chat.stream.event_fields.type = 'configured-type';
    schema.chat.stream.event_fields.content = 'configured-content';
    schema.chat.stream.event_fields.task_id = 'configured-task';
    schema.chat.stream.event_fields.final_task_id = 'configured-final-task';
    schema.chat.stream.event_fields.status = 'configured-status';
    schema.chat.stream.event_fields.progress = 'configured-progress';
    schema.chat.stream.event_fields.result = 'configured-result';
    schema.chat.stream.event_fields.image_urls = 'configured-image-urls';
    schema.chat.stream.event_fields.error = 'configured-error';
    schema.chat.stream.event_types.text = 'configured-text-event';
    schema.chat.stream.event_types.task_update =
      'configured-task-update-event';
    schema.chat.stream.event_types.done = 'configured-done-event';

    const source = new FakeEventSource();
    let requestedURL = '';
    const client = createChatBrowserClient(schema, {
      eventSourceFactory: (url) => {
        requestedURL = url;
        return source;
      },
    });
    const events: unknown[] = [];
    let done = 0;
    client.subscribe('session / a', {
      fromID: 7,
      onEvent: (event) => events.push(event),
      onDone: () => { done++; },
    });

    source.emit({
      'configured-type': 'configured-text-event',
      'configured-content': 'delta',
    });
    source.emit({
      'configured-type': 'configured-task-update-event',
      'configured-task': 'task-a',
      'configured-final-task': 'task-b',
      'configured-status': 'SUCCEEDED',
      'configured-progress': 100,
      'configured-result': {
        'configured-image-urls': ['/configured/result'],
      },
      'configured-error': 'configured safe error',
    });
    source.emit({
      'configured-type': 'configured-done-event',
    });

    expect(requestedURL).toBe(
      '/configured/chat/session%20%2F%20a/events?configured-from=7',
    );
    expect(events).toEqual([
      { type: 'text', content: 'delta' },
      {
        type: 'taskUpdate',
        taskID: 'task-a',
        finalTaskID: 'task-b',
        status: 'SUCCEEDED',
        progress: 100,
        result: { imageURLs: ['/configured/result'] },
        error: 'configured safe error',
      },
      { type: 'done' },
    ]);
    expect(done).toBe(1);
    expect(source.closed).toBe(true);
  });

  it('deletes a message through the Schema-configured item route', async () => {
    const schema = schemaFixture();
    schema.runtime.http.legacy_routes.chat_message =
      '/configured/chat/{sessionID}/messages/{messageID}';
    let requestedURL = '';
    let requestedMethod = '';
    const client = createChatBrowserClient(schema, {
      fetcher: async (input, init) => {
        requestedURL = String(input);
        requestedMethod = String(init?.method);
        return new Response(null, { status: 204 });
      },
    });

    const deleted = await client.deleteMessage('session / a', 'message / a');

    expect(deleted).toBe(true);
    expect(requestedURL).toBe(
      '/configured/chat/session%20%2F%20a/messages/message%20%2F%20a',
    );
    expect(requestedMethod).toBe('DELETE');
  });

  // #645: replacing the last turn names the turn's messages still to delete in the Schema's repeated query member;
  // the server's 409 for a stale page reaches the caller with its words.
  it('names the last turn of a replacing deletion and surfaces the 409 of a stale page', async () => {
    const schema = schemaFixture();
    schema.chat.api.fields.last_turn = 'lastTurn';
    const requested: string[] = [];
    let status = 204;
    const client = createChatBrowserClient(schema, {
      fetcher: async (input) => {
        requested.push(String(input));
        return status === 204
          ? new Response(null, { status })
          : new Response(JSON.stringify({ [schema.chat.api.response_fields.error]: '对话已有更新，请刷新后再试' }), { status });
      },
    });

    await client.deleteMessage('s', 'reply-2', ['reply-2', 'user-2']);
    await client.deleteMessage('s', 'other');
    expect(requested[0]).toMatch(/\/messages\/reply-2\?lastTurn=reply-2&lastTurn=user-2$/);
    expect(requested[1]).toMatch(/\/messages\/other$/);

    status = 409;
    await expect(client.deleteMessage('s', 'reply-1', ['reply-1', 'user-1'])).rejects.toMatchObject({
      status: 409, message: '对话已有更新，请刷新后再试',
    });
  });

  it('deletes a session through the Schema-configured item route', async () => {
    const schema = schemaFixture();
    schema.runtime.http.legacy_routes.chat_session =
      '/configured/chat/sessions/{sessionID}';
    let requestedURL = '';
    const client = createChatBrowserClient(schema, {
      fetcher: async (input) => {
        requestedURL = String(input);
        return new Response(null, { status: 204 });
      },
    });

    const deleted = await client.deleteSession('session / a');

    expect(deleted).toBe(true);
    expect(requestedURL).toBe(
      '/configured/chat/sessions/session%20%2F%20a',
    );
  });

  it('fails an idle SSE connection at the Schema-configured timeout', () => {
    vi.useFakeTimers();
    const schema = schemaFixture();
    schema.chat.frontend.connection_timeout_milliseconds = 37;
    schema.chat.presentation.messages.sse_interrupted =
      'configured stream interruption';
    const source = new FakeEventSource();
    const client = createChatBrowserClient(schema, {
      eventSourceFactory: () => source,
    });
    const errors: string[] = [];
    client.subscribe('session-a', {
      onEvent: () => {},
      onError: (error) => errors.push(error.message),
    });

    vi.advanceTimersByTime(36);
    expect(errors).toEqual([]);
    vi.advanceTimersByTime(1);

    expect(errors).toEqual(['configured stream interruption']);
    expect(source.closed).toBe(true);
  });
});

class FakeEventSource {
  onmessage: ((event: MessageEvent<string>) => void) | null = null;
  onerror: (() => void) | null = null;
  closed = false;
  readonly url: string;

  constructor(url = '') {
    this.url = url;
  }

  close(): void {
    this.closed = true;
  }

  /** One frame; `lastEventId` is what a real EventSource reports: the newest `id:` seen, '' before any. */
  emit(payload: unknown, lastEventId?: string): void {
    this.onmessage?.({
      data: JSON.stringify(payload),
      ...(lastEventId === undefined ? {} : { lastEventId }),
    } as MessageEvent<string>);
  }
}

describe('native task registration stream', () => {
  const quote = { version: 1, unit: 'vendor.credit', unit_label: 'Vendor credits', base_amount: '0.5', extra_amount: '0', total_amount: '0.5' };
  it.each([quote, null, { ...quote, total_amount: 'broken' }])('retains valid or unknown native quotes from SSE without a legacy fallback', (native_quote) => {
    const schema = schemaFixture();
    const source = new FakeEventSource();
    const events: Array<import('./browser-client').ChatSemanticEvent> = [];
    createChatBrowserClient(schema, { eventSourceFactory: () => source }).subscribe('s', { onEvent: event => events.push(event) });
    source.emit({ [schema.chat.stream.event_fields.type]: schema.chat.stream.event_types.task_registered,
      [schema.chat.stream.event_fields.task_id]: 'native-task', [schema.chat.stream.event_fields.estimated_credits]: 999, native_quote });
    expect(events[0]).toMatchObject({ type: 'taskRegistered', nativeQuote: native_quote === quote ? quote : null });
    expect(events[0]).not.toHaveProperty('estimatedCredits');
  });
});

describe('session preferences (#241)', () => {
  const preference = (schema: ProductSchema) => ({
    [schema.chat.api.response_fields.id]: 'p1',
    [schema.chat.api.preference!.kind]: 'rejected',
    [schema.chat.api.preference!.source]: 'reject',
    [schema.chat.api.preference!.direction]: 'a photorealistic face',
    [schema.chat.api.preference!.reason_preset]: 'style',
    [schema.chat.api.preference!.reason_text]: 'too realistic',
    [schema.chat.api.preference!.active]: true,
    [schema.chat.api.preference!.explicit]: true,
    [schema.chat.api.preference!.user_edited]: false,
    [schema.chat.api.preference!.alternatives]: ['@img1'],
    [schema.chat.api.attachment.handle]: '@img2',
    [schema.chat.api.attachment.task_id]: 't1',
    [schema.chat.api.attachment.asset_id]: 'a2',
    [schema.chat.api.response_fields.created_at]: '2026-07-26T10:00:00Z',
  });

  it('lists, rejects, reports a signal, edits and deletes through the Schema routes and member names', async () => {
    const schema = schemaFixture();
    schema.runtime.http.routes.chat_session_preferences = '/configured/{sessionID}/prefs';
    schema.runtime.http.routes.chat_session_preference_item = '/configured/{sessionID}/prefs/{preferenceID}';
    schema.chat.api.preference!.reason_preset = 'configured-preset';
    schema.chat.api.preference!.reason_text = 'configured-reason';
    const calls: Array<{ url: string; method: string; body?: unknown }> = [];
    const client = createChatBrowserClient(schema, {
      fetcher: async (input, init) => {
        const method = init?.method ?? 'GET';
        calls.push({ url: String(input), method, body: init?.body ? JSON.parse(String(init.body)) : undefined });
        return Response.json({ [schema.chat.api.response_fields.preferences!]: [preference(schema)] });
      },
    });
    const listed = await client.listPreferences('s/1');
    expect(listed).toEqual([{
      id: 'p1', kind: 'rejected', source: 'reject', direction: 'a photorealistic face',
      reasonPreset: 'style', reasonText: 'too realistic', handle: '@img2', taskId: 't1', assetId: 'a2',
      alternatives: ['@img1'], explicit: true, active: true, userEdited: false, createdAt: '2026-07-26T10:00:00Z',
    }]);
    await client.rejectCandidate('s/1', { kind: 'image', taskId: 't1', assetId: 'a2' }, 'style', 'too realistic');
    await client.recordPreferenceSignal('s/1', 'regenerate', [{ kind: 'image', taskId: 't1', assetId: 'a2' }]);
    await client.updatePreference('s/1', 'p1/1', { direction: 'an ink-wash fox', reasonPreset: 'other', active: true });
    await client.deletePreference('s/1', 'p1/1');
    expect(calls).toEqual([
      { url: '/configured/s%2F1/prefs', method: 'GET' },
      { url: '/configured/s%2F1/prefs', method: 'POST', body: {
        kind: 'image', taskId: 't1', assetId: 'a2', 'configured-preset': 'style', 'configured-reason': 'too realistic',
      } },
      { url: '/configured/s%2F1/prefs', method: 'POST', body: {
        signal: 'regenerate', handles: [{ kind: 'image', taskId: 't1', assetId: 'a2' }],
      } },
      { url: '/configured/s%2F1/prefs/p1%2F1', method: 'PUT', body: {
        direction: 'an ink-wash fox', 'configured-preset': 'other', active: true,
      } },
      { url: '/configured/s%2F1/prefs/p1%2F1', method: 'DELETE' },
    ]);
  });

  it('reads an empty list without the route and refuses to edit without it', async () => {
    const schema = schemaFixture();
    delete schema.runtime.http.routes.chat_session_preferences;
    delete schema.runtime.http.routes.chat_session_preference_item;
    const client = createChatBrowserClient(schema, { fetcher: async () => { throw new Error('must not call'); } });
    expect(await client.listPreferences('s')).toEqual([]);
    await expect(client.updatePreference('s', 'p1', { direction: 'x' })).rejects.toBeInstanceOf(Error);
  });

  it('keeps the server refusal and does not echo the preference body', async () => {
    const schema = schemaFixture();
    const client = createChatBrowserClient(schema, {
      fetcher: async () => Response.json({ error: '生成参数格式无效' }, { status: 400 }),
    });
    await expect(client.rejectCandidate('s', { kind: 'image', taskId: 't1', assetId: 'a2' }, 'style', ''))
      .rejects.toMatchObject({ status: 400, message: '生成参数格式无效' });
  });
});

describe('chat stream silence watchdog (#375)', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  interface WatchOptions {
    configure?: (schema: ProductSchema) => void;
    fromID?: number;
    /** The factory throws once this many sources have been opened. */
    maxSources?: number;
  }

  /** Subscribes with short Schema thresholds (first frame 50 ms, silence 100 ms, 2 reconnects). */
  function watch({ configure, fromID = 3, maxSources = Number.POSITIVE_INFINITY }: WatchOptions = {}) {
    vi.useFakeTimers();
    const schema = schemaFixture();
    schema.chat.frontend.connection_timeout_milliseconds = 50;
    schema.chat.frontend.stream_silence_milliseconds = 100;
    schema.chat.frontend.stream_reconnect_attempts = 2;
    schema.chat.presentation.messages.sse_interrupted = 'configured stream interruption';
    configure?.(schema);
    const sources: FakeEventSource[] = [];
    const client = createChatBrowserClient(schema, {
      eventSourceFactory: (url) => {
        if (sources.length >= maxSources) throw new Error('cannot open');
        const source = new FakeEventSource(url);
        sources.push(source);
        return source;
      },
    });
    const events: ChatSemanticEvent[] = [];
    const errors: string[] = [];
    let doneCalls = 0;
    const unsubscribe = client.subscribe('session-a', {
      fromID,
      onEvent: (event) => events.push(event),
      onDone: () => { doneCalls += 1; },
      onError: (error) => errors.push(error.message),
    });
    const fields = schema.chat.stream.event_fields;
    const types = schema.chat.stream.event_types;
    const route = schema.runtime.http.legacy_routes.chat_stream.replace('{sessionID}', 'session-a');
    return {
      sources, events, errors, unsubscribe,
      doneCalls: () => doneCalls,
      fromIDField: schema.chat.api.fields.from_id,
      url: (cursor: number) => `${route}?${schema.chat.api.fields.from_id}=${cursor}`,
      text: (content: string) => ({ [fields.type]: types.text, [fields.content]: content }),
      heartbeat: { [fields.type]: types.heartbeat },
      done: { [fields.type]: types.done },
    };
  }

  it('reconnects from the event after the last one delivered once the stream is silent for the Schema window', () => {
    const watched = watch();
    expect(watched.sources.map((source) => source.url)).toEqual([watched.url(3)]);
    watched.sources[0].emit(watched.text('a'), '3');
    watched.sources[0].emit(watched.text('b'), '4');
    vi.advanceTimersByTime(99);
    expect(watched.sources).toHaveLength(1);
    vi.advanceTimersByTime(1);
    expect(watched.sources.map((source) => source.url)).toEqual([watched.url(3), watched.url(5)]);
    expect(watched.sources.map((source) => source.closed)).toEqual([true, false]);
    // A late frame of the closed source is dropped; the new one carries on.
    watched.sources[0].emit(watched.text('stale'), '9');
    watched.sources[1].emit(watched.text('c'), '5');
    expect(watched.events).toEqual([
      { type: 'text', content: 'a' }, { type: 'text', content: 'b' }, { type: 'text', content: 'c' },
    ]);
    expect(watched.errors).toEqual([]);
  });

  it('replays only the events the stream missed, never one twice', () => {
    const watched = watch();
    const log = [{ id: 3, content: 'a' }, { id: 4, content: 'b' }];
    // The server side: the events from the cursor in the URL on, like the stream route.
    const serve = (source: FakeEventSource) => {
      const cursor = Number(new URL(source.url, 'http://localhost').searchParams.get(watched.fromIDField));
      for (const entry of log.filter((item) => item.id >= cursor)) {
        source.emit(watched.text(entry.content), String(entry.id));
      }
    };
    serve(watched.sources[0]);
    // Written while the connection was dead: the client never saw them.
    log.push({ id: 5, content: 'c' }, { id: 6, content: 'd' });
    vi.advanceTimersByTime(100);
    serve(watched.sources[1]);
    expect(watched.events).toEqual(['a', 'b', 'c', 'd'].map((content) => ({ type: 'text', content })));
  });

  it('reconnects from the original cursor when no frame carried an event id', () => {
    const watched = watch();
    watched.sources[0].emit(watched.heartbeat, '');
    vi.advanceTimersByTime(100);
    expect(watched.sources.map((source) => source.url)).toEqual([watched.url(3), watched.url(3)]);
  });

  it('#665: a reconnect from the original cursor skips the events the stream already delivered', () => {
    const watched = watch();
    // Frames without an id line: the browser has no last event id to resume from.
    watched.sources[0].emit(watched.text('a'), '');
    watched.sources[0].emit(watched.text('b'), '');
    vi.advanceTimersByTime(100);
    expect(watched.sources.map((source) => source.url)).toEqual([watched.url(3), watched.url(3)]);
    // The server replays from the cursor: a and b again, then what the client never saw.
    for (const content of ['a', 'b', 'c']) watched.sources[1].emit(watched.text(content), '');
    expect(watched.events).toEqual(['a', 'b', 'c'].map((content) => ({ type: 'text', content })));
  });

  it('keeps a quiet stream open while visible heartbeats arrive and never delivers them', () => {
    const watched = watch();
    watched.sources[0].emit(watched.text('a'), '3');
    for (let beat = 0; beat < 6; beat += 1) {
      vi.advanceTimersByTime(60);
      // The heartbeat has no id line: the browser keeps reporting the last real one.
      watched.sources[0].emit(watched.heartbeat, '3');
    }
    expect(watched.sources).toHaveLength(1);
    expect(watched.errors).toEqual([]);
    expect(watched.events).toEqual([{ type: 'text', content: 'a' }]);
    // The beats stop: the cursor is still the last real event, not a heartbeat.
    vi.advanceTimersByTime(100);
    expect(watched.sources.map((source) => source.url)).toEqual([watched.url(3), watched.url(4)]);
  });

  it('reads the heartbeat event name from the Schema', () => {
    const watched = watch({
      configure: (schema) => {
        schema.chat.stream.event_types.heartbeat = 'configured-beat';
      },
    });
    watched.sources[0].emit(watched.heartbeat, '');
    watched.sources[0].emit(watched.text('a'), '3');
    expect(watched.heartbeat).toMatchObject({ type: 'configured-beat' });
    expect(watched.events).toEqual([{ type: 'text', content: 'a' }]);
  });

  it('arms no silence window when the Schema declares no visible heartbeat', () => {
    const watched = watch({
      configure: (schema) => {
        delete schema.chat.stream.event_types.heartbeat;
      },
    });
    watched.sources[0].emit(watched.text('a'), '3');
    // A quiet turn far past the silence window: the server's comment heartbeat is invisible,
    // so silence proves nothing and the stream is neither reopened nor reported.
    vi.advanceTimersByTime(10_000);
    expect(watched.sources).toHaveLength(1);
    expect(watched.sources[0].closed).toBe(false);
    expect(watched.errors).toEqual([]);
    watched.sources[0].emit(watched.done, '4');
    expect(watched.doneCalls()).toBe(1);
  });

  it('keeps the first-frame timeout when the Schema declares no visible heartbeat', () => {
    const watched = watch({
      configure: (schema) => {
        delete schema.chat.stream.event_types.heartbeat;
      },
    });
    vi.advanceTimersByTime(50);
    expect(watched.errors).toEqual(['configured stream interruption']);
  });

  it('reports the stream as interrupted after the Schema number of reconnects without a frame', () => {
    const watched = watch();
    watched.sources[0].emit(watched.text('a'), '3');
    vi.advanceTimersByTime(100);
    vi.advanceTimersByTime(100);
    expect(watched.sources).toHaveLength(3);
    expect(watched.errors).toEqual([]);
    vi.advanceTimersByTime(100);
    expect(watched.errors).toEqual(['configured stream interruption']);
    expect(watched.sources.map((source) => source.closed)).toEqual([true, true, true]);
    expect(vi.getTimerCount()).toBe(0);
    vi.advanceTimersByTime(1000);
    expect(watched.sources).toHaveLength(3);
    expect(watched.errors).toHaveLength(1);
    expect(watched.doneCalls()).toBe(0);
  });

  it('counts reconnects only until a frame arrives on the new connection', () => {
    const watched = watch({
      configure: (schema) => {
        schema.chat.frontend.stream_reconnect_attempts = 1;
      },
    });
    watched.sources[0].emit(watched.text('a'), '3');
    vi.advanceTimersByTime(100);
    expect(watched.sources).toHaveLength(2);
    watched.sources[1].emit(watched.heartbeat, '');
    vi.advanceTimersByTime(100);
    expect(watched.sources.map((source) => source.url)).toEqual([watched.url(3), watched.url(4), watched.url(4)]);
    expect(watched.errors).toEqual([]);
    vi.advanceTimersByTime(100);
    expect(watched.errors).toEqual(['configured stream interruption']);
    expect(watched.sources).toHaveLength(3);
  });

  it('reports the stream as interrupted when the reconnect cannot be opened', () => {
    const watched = watch({ maxSources: 1 });
    watched.sources[0].emit(watched.text('a'), '3');
    vi.advanceTimersByTime(100);
    expect(watched.errors).toEqual(['configured stream interruption']);
    expect(watched.sources.map((source) => source.closed)).toEqual([true]);
    expect(vi.getTimerCount()).toBe(0);
  });

  it('keeps the first-frame timeout: a connection without any frame fails without reconnecting', () => {
    const watched = watch();
    vi.advanceTimersByTime(49);
    expect(watched.errors).toEqual([]);
    vi.advanceTimersByTime(1);
    expect(watched.errors).toEqual(['configured stream interruption']);
    expect(watched.sources.map((source) => source.closed)).toEqual([true]);
    vi.advanceTimersByTime(1000);
    expect(watched.sources).toHaveLength(1);
  });

  it('ends on the done event without reconnecting', () => {
    const watched = watch();
    watched.sources[0].emit(watched.text('a'), '3');
    watched.sources[0].emit(watched.done, '4');
    expect(watched.doneCalls()).toBe(1);
    expect(watched.sources[0].closed).toBe(true);
    expect(vi.getTimerCount()).toBe(0);
    vi.advanceTimersByTime(1000);
    expect(watched.sources).toHaveLength(1);
    expect(watched.errors).toEqual([]);
  });

  it('still reports a connection error at once, and only for the current source', () => {
    const watched = watch();
    watched.sources[0].emit(watched.text('a'), '3');
    vi.advanceTimersByTime(100);
    watched.sources[0].onerror?.();
    expect(watched.errors).toEqual([]);
    watched.sources[1].onerror?.();
    expect(watched.errors).toEqual(['configured stream interruption']);
    expect(watched.sources[1].closed).toBe(true);
    expect(vi.getTimerCount()).toBe(0);
    vi.advanceTimersByTime(1000);
    expect(watched.sources).toHaveLength(2);
  });

  it('closes the current source and clears every timer when the subscriber leaves', () => {
    const watched = watch();
    watched.sources[0].emit(watched.text('a'), '3');
    vi.advanceTimersByTime(100);
    expect(watched.sources).toHaveLength(2);
    watched.unsubscribe();
    expect(watched.sources[1].closed).toBe(true);
    expect(vi.getTimerCount()).toBe(0);
    vi.advanceTimersByTime(1000);
    expect(watched.sources).toHaveLength(2);
    expect(watched.errors).toEqual([]);
    expect(watched.doneCalls()).toBe(0);
  });

  it('clears the first-frame timeout when the subscriber leaves before any frame', () => {
    const watched = watch();
    watched.unsubscribe();
    expect(watched.sources[0].closed).toBe(true);
    expect(vi.getTimerCount()).toBe(0);
    vi.advanceTimersByTime(1000);
    expect(watched.errors).toEqual([]);
    expect(watched.sources).toHaveLength(1);
  });
});
