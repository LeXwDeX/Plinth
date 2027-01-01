'use client';

import { useEffect, useId, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react';
import useSWR from 'swr';
import { Check, Copy, Plus } from 'lucide-react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { Badge } from '@/components/ui/badge';
import { Action } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { ChoiceChips } from '@/components/ui/choice-chips';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Skeleton } from '@/components/ui/skeleton';
import {
  createAccountAccessKeysClient,
  opencodeConfig,
  type AccountAccessKey,
  type AccountAccessKeysClient,
  type McpEndpoint,
  type OpencodeVersion,
} from '@/lib/account-access-keys';
import { RequestFailure, withErrorReference } from '@/lib/problem-reference';
import { formatSchemaText, schemaText, type AccessKeysProductSchema, type ProductSchema } from '@/lib/product-schema';

/** Every text of the section, under `ui.account.mcp.`. */
export const MCP_ACCESS_COPY = [
  'title', 'description', 'not_enabled', 'no_address', 'config_title', 'config_hint', 'config_version', 'config_v2', 'config_v1',
  'key_placeholder', 'keys_title', 'empty', 'load_failed', 'retry', 'create', 'create_title', 'create_description', 'name',
  'scope', 'generate_warning', 'ttl_days', 'ttl_help', 'create_failed', 'created_title', 'created_once', 'created_key',
  'created_config', 'done', 'copy', 'copied', 'copy_failed', 'prefix', 'created_at', 'last_used_at', 'never_used',
  'expires_at', 'status_active', 'status_revoked', 'status_expired', 'revoke', 'revoke_key', 'revoke_confirm',
  'revoke_failed', 'revoked', 'cancel',
] as const;

type CopyText = (key: (typeof MCP_ACCESS_COPY)[number], values?: Record<string, string | number>) => string;

/** The scope that starts paid work; a key with it runs without an approval card. */
const PAID_SCOPE = 'generate';
const COPIED_MILLISECONDS = 1600;

/** The SWR key of the person's access keys, so the page's refresh button reloads them too. */
export const accountAccessKeysCacheKey = (schema: ProductSchema, userId: string) =>
  ['account-access-keys', schema.revision, userId] as const;

/**
 * #1496: the person's access keys and the MCP configuration to paste into opencode. Nothing is shown when the server
 * declares no key routes, or when a custom Catalog written for an older release lacks the section's texts.
 */
export function McpAccessCard({ userId }: { userId: string }) {
  const { schema } = useProductSchema();
  const client = useMemo(() => createAccountAccessKeysClient(schema), [schema]);
  const worded = MCP_ACCESS_COPY.every((key) => schemaText(schema, `ui.account.mcp.${key}`));
  if (!client || !schema.access_keys || !worded) return null;
  return <McpAccess key={userId} schema={schema} limits={schema.access_keys} client={client} userId={userId} />;
}

function McpAccess({ schema, limits, client, userId }: {
  schema: ProductSchema;
  limits: AccessKeysProductSchema;
  client: AccountAccessKeysClient;
  userId: string;
}) {
  const copy: CopyText = (key, values = {}) => formatSchemaText(schemaText(schema, `ui.account.mcp.${key}`), values);
  const { data, error, isLoading, mutate } = useSWR(
    accountAccessKeysCacheKey(schema, userId),
    () => client.list(),
    { revalidateOnFocus: false },
  );
  const [version, setVersion] = useState<OpencodeVersion>('v2');
  const [creating, setCreating] = useState(false);
  const [revoking, setRevoking] = useState<AccountAccessKey | null>(null);
  const [revokePending, setRevokePending] = useState(false);

  const loadState = (
    <>
      {error ? (
        <div role="alert" className="flex flex-wrap items-center gap-2 text-sm text-destructive">
          <span>{failureText(error, copy('load_failed'))}</span>
          <Action type="button" size="sm" variant="outline" onClick={() => void mutate()}>{copy('retry')}</Action>
        </div>
      ) : null}
      {isLoading && !data ? <Skeleton className="h-24 w-full" data-testid="mcp-access-loading" /> : null}
    </>
  );
  // The address comes with the list: a key made before the list loaded waits for it, or retries it, beside the key.
  const config = (key: string) => data
    ? <McpConfig endpoint={data.mcp} accessKey={key} version={version} onVersionChange={setVersion} copy={copy} />
    : loadState;
  const scopeLabel = (value: string) => limits.scopes.find((scope) => scope.value === value)?.label ?? value;
  const time = (value: string) => {
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString(schema.runtime.frontend.display_locale);
  };

  const revoke = async () => {
    if (!revoking) return;
    setRevokePending(true);
    try {
      await client.revoke(revoking.id);
      toast.success(copy('revoked'));
      setRevoking(null);
      void mutate();
    } catch (cause) {
      toast.error(failureText(cause, copy('revoke_failed')));
    } finally {
      setRevokePending(false);
    }
  };

  return (
    <Card data-testid="mcp-access">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3">
        <div className="min-w-0 space-y-1">
          <CardTitle>{copy('title')}</CardTitle>
          <p className="text-sm text-muted-foreground">{copy('description')}</p>
        </div>
        <Action type="button" icon={<Plus />} onClick={() => setCreating(true)}>{copy('create')}</Action>
      </CardHeader>
      <CardContent className="space-y-5">
        {loadState}
        {data ? (
          <>
            <section className="space-y-2">
              <h3 className="text-sm font-medium">{copy('config_title')}</h3>
              {data.mcp.enabled && data.mcp.url ? <p className="text-sm text-muted-foreground">{copy('config_hint')}</p> : null}
              {config(copy('key_placeholder'))}
            </section>
            <section className="space-y-2">
              <h3 className="text-sm font-medium">{copy('keys_title')}</h3>
              {data.keys.length === 0 ? <p className="text-sm text-muted-foreground">{copy('empty')}</p> : (
                <ul className="divide-y">
                  {data.keys.map((accessKey) => (
                    <li key={accessKey.id} className="flex items-start justify-between gap-3 py-3 text-sm" data-testid="mcp-access-key">
                      <div className="min-w-0 space-y-1 [overflow-wrap:anywhere]">
                        <p className="flex flex-wrap items-center gap-2 font-medium">
                          <span className="min-w-0">{accessKey.name}</span>
                          <Badge variant="outline" className={accessKey.active ? 'border-success/30 bg-success/10 text-success' : 'border-border text-muted-foreground'}>
                            {copy(accessKey.active ? 'status_active' : accessKey.revoked_at ? 'status_revoked' : 'status_expired')}
                          </Badge>
                        </p>
                        <dl className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
                          <Detail label={copy('prefix')} value={<span className="font-mono">{accessKey.prefix}</span>} />
                          <Detail label={copy('scope')} value={accessKey.scopes.map(scopeLabel).join(' · ')} />
                          <Detail label={copy('created_at')} value={time(accessKey.created_at)} />
                          <Detail label={copy('last_used_at')} value={accessKey.last_used_at ? time(accessKey.last_used_at) : copy('never_used')} />
                          <Detail label={copy('expires_at')} value={accessKey.expires_at ? time(accessKey.expires_at) : '—'} />
                        </dl>
                      </div>
                      {accessKey.active ? (
                        <Action type="button" size="sm" variant="destructive" aria-label={copy('revoke_key', { name: accessKey.name })} onClick={() => setRevoking(accessKey)}>
                          {copy('revoke')}
                        </Action>
                      ) : null}
                    </li>
                  ))}
                </ul>
              )}
            </section>
          </>
        ) : null}
      </CardContent>

      {creating ? (
        <CreateKeyDialog schema={schema} limits={limits} client={client} copy={copy} config={config}
          onCreated={() => void mutate()} onClose={() => setCreating(false)} />
      ) : null}

      <Dialog open={revoking !== null} onOpenChange={(open) => { if (!open && !revokePending) setRevoking(null); }}>
        <DialogContent closeLabel={schemaText(schema, 'ui.dialog.close')} className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{copy('revoke')}</DialogTitle>
            <DialogDescription className="[overflow-wrap:anywhere]">
              {copy('revoke_confirm', { name: revoking?.name ?? '', prefix: revoking?.prefix ?? '' })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Action variant="outline" disabled={revokePending} onClick={() => setRevoking(null)}>{copy('cancel')}</Action>
            <Action variant="destructive" loading={revokePending} onClick={() => void revoke()} data-testid="mcp-access-revoke-confirm">{copy('revoke')}</Action>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  );
}

/**
 * The form, then the key it made. The plaintext lives in this component's state only, so closing the dialog drops it.
 * While the request runs the dialog stays open (the answer is the only chance to see the key), and a click beside it
 * does not close it once the key is shown.
 */
function CreateKeyDialog({ schema, limits, client, copy, config, onCreated, onClose }: {
  schema: ProductSchema;
  limits: AccessKeysProductSchema;
  client: AccountAccessKeysClient;
  copy: CopyText;
  config: (key: string) => ReactNode;
  onCreated: () => void;
  onClose: () => void;
}) {
  const id = useId();
  const [name, setName] = useState('');
  const [scope, setScope] = useState('');
  const [ttlDays, setTTLDays] = useState(String(limits.default_ttl_days));
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState('');
  const [plaintext, setPlaintext] = useState('');

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (pending) return;
    setPending(true);
    setFailure('');
    try {
      setPlaintext(await client.create({ name: name.trim(), scope, ttlDays: Number(ttlDays) }));
    } catch (cause) {
      setFailure(failureText(cause, copy('create_failed')));
    } finally {
      setPending(false);
      // Also after a failure: an answer lost on the way may still have made a key the person should see and revoke.
      onCreated();
    }
  };

  return (
    <Dialog open disablePointerDismissal={pending || plaintext !== ''} onOpenChange={(open) => { if (!open && !pending) onClose(); }}>
      <DialogContent closeLabel={schemaText(schema, 'ui.dialog.close')} className="max-h-[calc(100dvh-2rem)] grid-cols-[minmax(0,1fr)] overflow-y-auto sm:max-w-xl">
        {plaintext ? (
          <>
            <DialogHeader>
              <DialogTitle>{copy('created_title')}</DialogTitle>
              <DialogDescription role="status" className="text-warning">{copy('created_once')}</DialogDescription>
            </DialogHeader>
            <CopyBlock label={copy('created_key')} content={plaintext} copy={copy} testId="mcp-access-plaintext" focused />
            <div className="space-y-2">
              <h3 className="text-sm font-medium">{copy('created_config')}</h3>
              {config(plaintext)}
            </div>
            <DialogFooter><Action onClick={onClose}>{copy('done')}</Action></DialogFooter>
          </>
        ) : (
          <form onSubmit={submit} className="contents">
            <DialogHeader>
              <DialogTitle>{copy('create_title')}</DialogTitle>
              <DialogDescription>{copy('create_description')}</DialogDescription>
            </DialogHeader>
            <Field id={`${id}-name`} label={copy('name')} required>
              {(props) => <Input {...props} required autoComplete="off" maxLength={limits.name_max_length} value={name} disabled={pending} onChange={(event) => setName(event.target.value)} />}
            </Field>
            <Field id={`${id}-scope`} label={copy('scope')} group required>
              {() => limits.scopes.map((option) => (
                <div key={option.value}>
                  <label className="flex items-start gap-2 text-sm">
                    <input type="radio" required name={`${id}-scope`} value={option.value} checked={scope === option.value} disabled={pending}
                      aria-describedby={option.value === PAID_SCOPE ? `${id}-paid` : undefined}
                      onChange={() => setScope(option.value)} className="mt-1" />
                    <span className="min-w-0">{option.label}</span>
                  </label>
                  {option.value === PAID_SCOPE ? <p id={`${id}-paid`} className="pl-6 text-xs text-warning">{copy('generate_warning')}</p> : null}
                </div>
              ))}
            </Field>
            <Field id={`${id}-ttl`} label={copy('ttl_days')} required help={copy('ttl_help', { max: limits.max_ttl_days })}>
              {(props) => <Input {...props} required type="number" inputMode="numeric" min={1} max={limits.max_ttl_days} step={1} value={ttlDays} disabled={pending} onChange={(event) => setTTLDays(event.target.value)} className="w-32" />}
            </Field>
            {failure ? <p role="alert" className="text-sm text-destructive">{failure}</p> : null}
            <DialogFooter>
              <Action type="button" variant="outline" disabled={pending} onClick={onClose}>{copy('cancel')}</Action>
              <Action type="submit" loading={pending}>{copy('create')}</Action>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** The opencode configuration, or why there is none: the address always comes from the server. */
function McpConfig({ endpoint, accessKey, version, onVersionChange, copy }: {
  endpoint: McpEndpoint;
  accessKey: string;
  version: OpencodeVersion;
  onVersionChange: (version: OpencodeVersion) => void;
  copy: CopyText;
}) {
  if (!endpoint.enabled || !endpoint.url) {
    return <p className="text-sm text-muted-foreground" data-testid="mcp-access-unavailable">{copy(endpoint.enabled ? 'no_address' : 'not_enabled')}</p>;
  }
  return (
    <div className="space-y-2">
      <ChoiceChips label={copy('config_version')} current={version}
        options={[{ value: 'v2', label: copy('config_v2') }, { value: 'v1', label: copy('config_v1') }]}
        onChange={(value) => onVersionChange(value === 'v1' ? 'v1' : 'v2')} />
      <CopyBlock label="opencode.jsonc" content={opencodeConfig(version, endpoint.url, accessKey)} copy={copy} testId="mcp-access-config" />
    </div>
  );
}

/** Text with a copy button. When the browser refuses the copy, the text is selected for the person to copy. */
function CopyBlock({ label, content, copy, testId, focused = false }: {
  label: string;
  content: string;
  copy: CopyText;
  testId: string;
  /** Takes the focus when it appears: the form that had it is gone. */
  focused?: boolean;
}) {
  const body = useRef<HTMLPreElement>(null);
  // The result belongs to the text it was for: another format or key starts without one.
  const [result, setResult] = useState<{ content: string; copied: boolean } | null>(null);
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(timer.current), []);
  useEffect(() => { if (focused) body.current?.focus(); }, [focused]);
  const shown = result?.content === content ? result : null;
  const write = async () => {
    clearTimeout(timer.current);
    try {
      await navigator.clipboard.writeText(content);
      setResult({ content, copied: true });
      timer.current = setTimeout(() => setResult(null), COPIED_MILLISECONDS);
    } catch {
      setResult({ content, copied: false });
      if (body.current) {
        body.current.focus();
        window.getSelection()?.selectAllChildren(body.current);
      }
    }
  };
  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between gap-2">
        <span className="min-w-0 text-xs text-muted-foreground">{label}</span>
        <Action type="button" variant="outline" size="xs" onClick={() => void write()} aria-label={`${copy('copy')} ${label}`}>
          {shown?.copied ? <Check aria-hidden="true" /> : <Copy aria-hidden="true" />}
          <span aria-live="polite">{copy(shown?.copied ? 'copied' : 'copy')}</span>
        </Action>
      </div>
      <pre ref={body} tabIndex={0} aria-label={label} data-testid={testId}
        className="rounded-lg border border-border bg-muted/60 px-3 py-2 font-mono text-xs leading-5 whitespace-pre-wrap select-text [overflow-wrap:anywhere] focus-visible:outline-2 focus-visible:outline-ring">{content}</pre>
      {shown && !shown.copied ? <p role="alert" className="text-xs text-destructive">{copy('copy_failed')}</p> : null}
    </div>
  );
}

function Detail({ label, value }: { label: string; value: ReactNode }) {
  return <div className="flex flex-wrap gap-x-1"><dt>{label}</dt><dd>{value}</dd></div>;
}

/** The server's own words when it gave any, with the request ID for the logs. */
function failureText(cause: unknown, fallback: string): string {
  return withErrorReference((cause instanceof RequestFailure && cause.message) || fallback, cause);
}
