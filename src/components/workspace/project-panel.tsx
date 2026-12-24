'use client';

import { ClampHint } from '@/components/studio/clamp-hint';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { FolderUp, Loader2, Trash2 } from 'lucide-react';
import { toast } from 'sonner';

import { useProductSchema } from '@/components/product-schema-provider';
import { HandleTag } from '@/components/chat/handle-tag';
import { Action } from '@/components/ui/button';
import { HintTooltip } from '@/components/ui/hint-tooltip';
import { AssetListCardLoader } from '@/components/studio/asset-list-card-loader';
import { useAssetURLRewriter } from '@/hooks/use-asset-url-rewriter';
import { useObjectActions } from '@/hooks/use-object-actions';
import { useProjects } from '@/hooks/use-projects';
import { useStyleLock } from '@/hooks/use-style-lock';
import { assetListClient, type AssetListSummary } from '@/lib/asset-lists/client';
import { createChatBrowserClient } from '@/lib/chat/browser-client';
import { formatDateTime } from '@/lib/i18n/format';
import { activeLocale } from '@/lib/i18n/locale';
import type { ProjectAsset, ProjectConventions, ProjectReference, ProjectStyleGuide } from '@/lib/projects/browser-client';
import { safeAssetURL, safePreviewURL } from '@/lib/core/tasks/asset-url-rewriter';
import { withErrorReference } from '@/lib/problem-reference';
import { projectContract, schemaCountMessage, schemaText } from '@/lib/product-schema';
import { handleOfPicture } from '@/lib/workspace/object-handle';
import { uploadObjectId } from '@/lib/workspace/versions';
import { useChatStore, type ChatMessage } from '@/store/chat-store';
import { useProjectStore } from '@/store/project-store';
import { ProjectPictureThumb } from '@/components/workspace/project-picture-thumb';
import { PromoteAssetDialog } from '@/components/workspace/promote-asset-dialog';

const NO_MESSAGES: readonly ChatMessage[] = [];

interface SessionPicture {
  reference: ProjectReference;
  url: string;
  /** Its handle in the chat (@img5), given by the server; empty when it has none. */
  handle: string;
}

/** Finished assistant pictures of the session that can be promoted. */
function sessionPictures(messages: readonly ChatMessage[]): SessionPicture[] {
  const result: SessionPicture[] = [];
  const seen = new Set<string>();
  for (const message of messages) {
    if (message.role !== 'assistant' || message.isPending || message.isStreaming || !message.images) continue;
    for (const [index, image] of message.images.entries()) {
      const attachment = message.attachments?.find((item) => item.kind === 'image' && item.imageSlot === index + 1);
      const assetId = attachment?.assetId ?? '';
      if (!assetId || !image.url || seen.has(assetId)) continue;
      seen.add(assetId);
      result.push({
        reference: attachment?.taskId
          ? { task_id: attachment.taskId, asset_id: assetId }
          : { input_asset_id: assetId },
        url: image.url,
        handle: handleOfPicture(messages, { url: image.url, taskId: attachment?.taskId, assetId }),
      });
    }
  }
  return result;
}

function referenceURL(schema: ReturnType<typeof useProductSchema>['schema'], reference: ProjectReference): string {
  if (reference.input_asset_id) {
    const route = schema.runtime.http.routes.asset_item;
    return route ? route.replace('{assetID}', encodeURIComponent(reference.input_asset_id)) : '';
  }
  if (reference.task_id && reference.asset_id) {
    const template = schema.runtime.http.routes.task_asset;
    return template
      ? template.replace('{taskID}', encodeURIComponent(reference.task_id)).replace('{assetID}', encodeURIComponent(reference.asset_id))
      : '';
  }
  return '';
}

type ProjectPart = 'guide' | 'conventions' | 'assets' | 'lists';
type PartRead = 'loading' | 'read' | 'failed';

/** Says that a part of the project could not be read, with the one step that reads it again (#1385). */
function ReadFailure({ message, retry, of, onRetry, testId }: { message: string; retry: string; of?: string; onRetry: () => void; testId?: string }) {
  return (
    <div role="alert" className="mt-1 flex items-center justify-between gap-2 rounded-md border border-destructive/40 px-2 py-1.5 text-xs" data-testid={testId}>
      <span>{message}</span>
      <Action type="button" variant="outline" size="xs" aria-label={of ? `${retry} ${of}` : undefined} onClick={onRetry}>{retry}</Action>
    </div>
  );
}

/** One panel per project: a read or a save of the project shown before cannot write into the one shown now (#1385). */
export function ProjectPanel({ sessionId }: { sessionId: string | null }) {
  const projects = useProjects(sessionId);
  return <ProjectSections key={projects.activeProjectId ?? ''} sessionId={sessionId} projects={projects} />;
}

/**
 * #240: the 项目 tab of the right panel. It reads the open session's project:
 * style guide and palette, production conventions and the asset list, with
 * save/delete confirmations and the promotion entry for finished session
 * pictures and the session style lock. All copy comes from content.messages.
 */
function ProjectSections({ sessionId, projects }: { sessionId: string | null; projects: ReturnType<typeof useProjects> }) {
  const { schema } = useProductSchema();
  const { previewAssetUrl } = useAssetURLRewriter();
  const { insertOnCanvas } = useObjectActions();
  const projectSchema = projectContract(schema);
  const chat = useMemo(() => createChatBrowserClient(schema), [schema]);
  const assetListsClient = useMemo(() => assetListClient(schema), [schema]);
  const lockState = useStyleLock(chat, sessionId);
  const messages = useChatStore((state) => (sessionId ? state.messagesBySession?.[sessionId] ?? NO_MESSAGES : NO_MESSAGES));
  const projectId = projects.activeProjectId;
  const text = (key: string) => schemaText(schema, `ui.project.${key}`);
  const [guide, setGuide] = useState<ProjectStyleGuide | null>(null);
  const [conventions, setConventions] = useState<ProjectConventions | null>(null);
  const [assets, setAssets] = useState<ProjectAsset[] | null>(null);
  const [assetLists, setAssetLists] = useState<AssetListSummary[] | null>(null);
  const [reads, setReads] = useState<Record<ProjectPart, PartRead>>({ guide: 'loading', conventions: 'loading', assets: 'loading', lists: 'loading' });
  // Style guide draft.
  const [draftEnabled, setDraftEnabled] = useState(false);
  const [draftText, setDraftText] = useState('');
  const [draftPalette, setDraftPalette] = useState('');
  // Conventions draft (the public projection names fields, not their labels).
  const [draftBrief, setDraftBrief] = useState('{}');
  const [draftTexts, setDraftTexts] = useState<Record<string, string>>({});
  const [savingGuide, setSavingGuide] = useState(false);
  const [savingConventions, setSavingConventions] = useState(false);
  const [deleting, setDeleting] = useState<string | null>(null);
  const [confirmingDelete, setConfirmingDelete] = useState<string | null>(null);
  const [promotion, setPromotion] = useState<SessionPicture | null>(null);
  const [promoting, setPromoting] = useState(false);
  const [promotionError, setPromotionError] = useState('');
  const [confirmStyle, setConfirmStyle] = useState(false);
  const [promotingStyle, setPromotingStyle] = useState(false);

  // Every part is read and shown on its own (#1385, #327): one that fails leaves the others standing. Reads of a part can
  // overlap; an answer never replaces the answer of a read that started later (#1300).
  const order = useRef<Record<ProjectPart, { started: number; shown: number }>>({
    guide: { started: 0, shown: 0 }, conventions: { started: 0, shown: 0 }, assets: { started: 0, shown: 0 }, lists: { started: 0, shown: 0 },
  });
  const beginRead = useCallback((part: ProjectPart) => {
    const mine = ++order.current[part].started;
    return (outcome: 'read' | 'failed', show?: () => void) => {
      if (mine < order.current[part].shown) return;
      if (outcome === 'read') order.current[part].shown = mine;
      show?.();
      setReads((current) => ({ ...current, [part]: outcome }));
    };
  }, []);

  // Counts the panel's own changes of the shown assets: a list asked for before such a change is read again instead of
  // undoing it on screen.
  const assetChanges = useRef(0);

  const loadPart = useCallback(async (part: ProjectPart, signal?: AbortSignal) => {
    if (!projectId) return;
    const end = beginRead(part);
    setReads((current) => ({ ...current, [part]: 'loading' }));
    const request = async (): Promise<() => void> => {
      if (part === 'guide') {
        const next = await projects.client.getStyleGuide(projectId, signal);
        return () => {
          setGuide(next);
          setDraftEnabled(next.enabled);
          setDraftText(next.text);
          setDraftPalette(next.palette.join(', '));
        };
      }
      if (part === 'conventions') {
        const next = await projects.client.getConventions(projectId, signal);
        return () => {
          setConventions(next);
          setDraftBrief(JSON.stringify(next.brief ?? {}, null, 2));
          setDraftTexts(next.texts ?? {});
        };
      }
      if (part === 'assets') {
        let next: ProjectAsset[];
        let changes: number;
        do {
          changes = assetChanges.current;
          next = await projects.client.listAssets(projectId, signal);
        } while (changes !== assetChanges.current && !signal?.aborted);
        return () => setAssets(next);
      }
      const next = schema.asset_list ? await assetListsClient.listProjectLists(projectId) : [];
      return () => setAssetLists(next);
    };
    try {
      const show = await request();
      if (!signal?.aborted) end('read', show);
    } catch {
      if (!signal?.aborted) end('failed');
    }
  }, [projectId, projects.client, assetListsClient, schema.asset_list, beginRead]);

  const load = useCallback(async (signal?: AbortSignal) => {
    await Promise.all((['guide', 'conventions', 'assets', 'lists'] as const).map((part) => loadPart(part, signal)));
  }, [loadPart]);

  // A decision, run or edit of an asset list never changes the style guide or the conventions: reading those again would
  // only drop the drafts typed there.
  const reloadLists = () => { void loadPart('lists'); void loadPart('assets'); };

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [load]);

  // #1300: the board can add a picture to the project while this tab is open. Only the asset list is read again, so
  // unsaved drafts stay. The panel's own changes are already shown, unless a read for the board has not answered yet:
  // the change cancels that read, so it has to run again.
  const picturesRevision = useProjectStore((state) => state.picturesRevision);
  const shownRevision = useRef(picturesRevision);
  const noteOwnChange = () => {
    if (shownRevision.current === useProjectStore.getState().picturesRevision) shownRevision.current += 1;
    useProjectStore.getState().notePicturesChanged();
  };
  useEffect(() => {
    if (shownRevision.current === picturesRevision) return;
    if (!projectId) { shownRevision.current = picturesRevision; return; }
    const controller = new AbortController();
    const end = beginRead('assets');
    projects.client.listAssets(projectId, controller.signal).then(
      (next) => {
        if (controller.signal.aborted) return;
        shownRevision.current = picturesRevision;
        end('read', () => setAssets(next));
      },
      () => undefined, // the list already shown stays
    );
    return () => controller.abort();
  }, [picturesRevision, projectId, projects.client, beginRead]);

  const maximumText = projectSchema?.style_guide.maximum_text_characters ?? 0;
  const maximumReferences = projectSchema?.style_guide.maximum_references ?? 0;
  const maximumPalette = projectSchema?.style_guide.maximum_palette_colors ?? 0;
  const dirtyGuide = guide !== null && (
    draftEnabled !== guide.enabled
    || draftText.trim() !== guide.text
    || draftPalette.split(',').map((color) => color.trim()).filter(Boolean).join(',') !== guide.palette.join(',')
  );
  const dirtyConventions = conventions !== null && (
    draftBrief !== JSON.stringify(conventions.brief ?? {}, null, 2)
    || Object.entries(draftTexts).some(([name, value]) => value !== (conventions.texts[name] ?? ''))
  );
  const pictures = useMemo(() => sessionPictures(messages), [messages]);
  if (!projectSchema) return null;
  if (!projectId) {
    return <p className="px-3 py-3 text-xs leading-5 text-muted-foreground" data-testid="project-panel-empty">{text('no_project_hint')}</p>;
  }

  const palette = draftPalette.split(',').map((color) => color.trim()).filter(Boolean);
  // A failed save reports the server's reason (the Schema copy for a refused
  // guide or conventions), falling back to a save-specific line instead of the
  // load failure text (#240 review).
  const saveFailure = (error: unknown, fallbackKey: string) => (
    error instanceof Error && error.message.trim()
      ? withErrorReference(error.message, error)
      : text(fallbackKey)
  );
  const saveGuide = async () => {
    if (!guide || !dirtyGuide || savingGuide || palette.length > maximumPalette || draftText.trim().length > maximumText) return;
    setSavingGuide(true);
    try {
      const saved = await projects.client.setStyleGuide(projectId, {
        enabled: draftEnabled, text: draftText.trim(), palette, references: guide.references,
      });
      noteOwnChange();
      setGuide(saved);
      setPaletteMirror(saved);
      toast.success(text('style_saved'));
    } catch (error) {
      toast.error(saveFailure(error, 'style_save_failed'));
    } finally {
      setSavingGuide(false);
    }
  };
  const setPaletteMirror = (saved: ProjectStyleGuide) => {
    setDraftEnabled(saved.enabled);
    setDraftText(saved.text);
    setDraftPalette(saved.palette.join(', '));
  };
  const saveConventions = async () => {
    if (!conventions || !dirtyConventions || savingConventions) return;
    let brief: Record<string, unknown>;
    try {
      const parsed = JSON.parse(draftBrief || '{}');
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error('invalid');
      brief = parsed as Record<string, unknown>;
    } catch {
      toast.error(text('conventions_save_failed'));
      return;
    }
    setSavingConventions(true);
    try {
      const saved = await projects.client.setConventions(projectId, { brief, texts: draftTexts });
      setConventions(saved);
      setDraftBrief(JSON.stringify(saved.brief ?? {}, null, 2));
      setDraftTexts(saved.texts ?? {});
      toast.success(text('conventions_saved'));
    } catch (error) {
      toast.error(saveFailure(error, 'conventions_save_failed'));
    } finally {
      setSavingConventions(false);
    }
  };
  const removeAsset = async (assetId: string) => {
    setDeleting(assetId);
    try {
      await projects.client.deleteAsset(projectId, assetId);
      noteOwnChange();
      assetChanges.current += 1;
      setAssets((current) => current?.filter((asset) => asset.id !== assetId) ?? null);
      setConfirmingDelete(null);
    } catch {
      toast.error(text('asset_delete_failed'));
    } finally {
      setDeleting(null);
    }
  };
  const promote = async (input: { kind: string; name: string; description: string }) => {
    if (!promotion) return;
    setPromoting(true);
    setPromotionError('');
    try {
      const created = await projects.client.promoteAsset(projectId, {
        source: promotion.reference, kind: input.kind, name: input.name, description: input.description || undefined,
      });
      noteOwnChange();
      if (assets) {
        assetChanges.current += 1;
        setAssets((current) => [created, ...(current ?? [])]);
      } else {
        // No list to add it to: read the list, or the picture just saved would stay out of sight (#1385).
        void loadPart('assets');
      }
      setPromotion(null);
      toast.success(text('promotion_saved'));
    } catch (error) {
      setPromotionError(error instanceof Error && error.message ? error.message : text('promote_failed'));
    } finally {
      setPromoting(false);
    }
  };
  const promoteStyle = async () => {
    // Without the loaded guide there is no palette to preserve; promoting
    // then would overwrite the project's guide with an empty palette (#240
    // review). The button stays disabled until the guide is readable.
    if (!lockState.lock || promotingStyle || !guide) return;
    setPromotingStyle(true);
    try {
      const references: ProjectReference[] = lockState.lock.references.map((assetID) => ({ input_asset_id: assetID }));
      const saved = await projects.client.setStyleGuide(projectId, {
        enabled: true,
        text: lockState.lock.text,
        palette: guide.palette,
        references: references.slice(0, maximumReferences),
      });
      noteOwnChange();
      setGuide(saved);
      setPaletteMirror(saved);
      setConfirmStyle(false);
      toast.success(text('style_saved'));
    } catch {
      toast.error(text('promote_style_failed'));
    } finally {
      setPromotingStyle(false);
    }
  };
  const styleSourceHint = lockState.lock.source === 'off'
    ? text('style_source_off_hint')
    : lockState.lock.source === 'session'
      ? text('style_source_session_hint')
      : text('inherit_hint').replace('{project}', projects.activeProject?.name ?? '');
  /**
   * #681: puts exactly this picture on the open session's board, the way a result card does; undefined without a session
   * or without the picture's identity. An input asset has no Task and goes by its upload object id (#587).
   */
  const insertionOf = (reference: ProjectReference, url: string, handle = ''): (() => void) | undefined => {
    const assetId = reference.input_asset_id ?? reference.asset_id;
    const taskId = reference.input_asset_id ? uploadObjectId(reference.input_asset_id) : reference.task_id;
    if (!sessionId || !assetId || !taskId || !safeAssetURL(url)) return undefined;
    return () => { insertOnCanvas({ sessionId, taskId, assetId, kind: 'image', url, ...(handle ? { handle } : {}) }); };
  };
  const labelOfKind = (kind: string) => {
    const declared = projectSchema?.assets.kinds.find((candidate) => candidate.id === kind);
    return declared ? schemaText(schema, declared.label_key) : kind;
  };
  // #327: draft and confirmed lists stay decidable, so they show the full card;
  // a rejected, expired or superseded list is history and shows one row.
  const listIsOpen = (list: AssetListSummary) =>
    (list.status === 'draft' || list.status === 'confirmed') && list.effective_status !== 'expired';
  const listStatusLabel = (list: AssetListSummary) => list.effective_status === 'expired'
    ? schemaText(schema, 'ui.asset_list.expired')
    : schema.asset_list?.states.find((state) => state.id === list.effective_status)?.label ?? list.effective_status;

  const loading = Object.values(reads).includes('loading');
  // The project itself cannot be read (gone, no access, offline): said once at the top instead of in every section.
  const failed = reads.guide === 'failed' && reads.conventions === 'failed' && reads.assets === 'failed';
  const partFailure = (part: ProjectPart, section: string) => (reads[part] === 'failed' && !failed ? (
    <ReadFailure message={text('load_failed')} retry={text('retry')} of={section} onRetry={() => void loadPart(part)} testId={`project-${part}-failed`} />
  ) : null);

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-3 py-3" data-testid="project-panel">
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <h2 className="truncate text-sm font-semibold">{projects.activeProject?.name ?? text('title')}</h2>
          <p className="mt-1 text-[11px] leading-4 text-muted-foreground">{styleSourceHint}</p>
        </div>
        {loading ? <Loader2 aria-hidden className="mt-0.5 size-3.5 shrink-0 animate-spin text-muted-foreground" /> : null}
      </div>
      {failed ? <ReadFailure message={text('load_failed')} retry={text('retry')} onRetry={() => void load()} testId="project-failed" /> : null}

      <section data-testid="project-style-section">
        <h3 className="text-xs font-semibold">{text('style_section')}</h3>
        {partFailure('guide', text('style_section'))}
        {guide === null && reads.guide === 'failed' ? null : (<>
          <label className="mt-2 flex items-center gap-2 text-xs font-medium">
            <input type="checkbox" checked={draftEnabled} disabled={reads.guide === 'loading' || savingGuide} onChange={(event) => setDraftEnabled(event.target.checked)} data-testid="project-style-enabled" />
            {text('style_enabled')}
          </label>
          <label className="mt-2 block text-xs font-medium" htmlFor="project-style-text">{text('style_text')}</label>
          <textarea id="project-style-text" value={draftText} maxLength={maximumText} disabled={reads.guide === 'loading' || savingGuide} rows={3} onChange={(event) => setDraftText(event.target.value)} className="mt-1 w-full resize-y rounded-md border border-border bg-background px-2 py-1.5 text-xs outline-none focus-visible:ring-1 focus-visible:ring-primary" data-testid="project-style-text" />
          <div className="mt-2 flex items-center justify-between gap-2 text-xs font-medium">
            <label htmlFor="project-style-palette">{text('palette')}</label>
            <span className="text-[11px] font-normal text-muted-foreground" data-testid="project-style-palette-count">{palette.length}/{maximumPalette}</span>
          </div>
          <input id="project-style-palette" value={draftPalette} disabled={reads.guide === 'loading' || savingGuide} onChange={(event) => setDraftPalette(event.target.value)} placeholder={text('palette_placeholder')} className="mt-1 w-full rounded-md border border-border bg-background px-2 py-1.5 text-xs outline-none focus-visible:ring-1 focus-visible:ring-primary" data-testid="project-style-palette" />
          <div className="mt-2 flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
            <span>{text('references')} · {schemaText(schema, 'ui.project.reference_limit').replace('{maximum}', String(maximumReferences))}</span>
            <span data-testid="project-style-reference-count">{guide?.references.length ?? 0}/{maximumReferences}</span>
          </div>
          {guide && guide.references.length > 0 ? (
            <ul className="mt-1.5 flex flex-wrap gap-1.5" data-testid="project-style-references">
              {guide.references.map((reference, index) => {
                const raw = referenceURL(schema, reference);
                // Several references share one name; their place tells their buttons apart.
                const name = guide.references.length > 1 ? `${text('references')} ${index + 1}` : text('references');
                return <li key={`${raw}-${index}`}><ProjectPictureThumb url={raw} name={name} className="size-14" onInsert={insertionOf(reference, raw)} /></li>;
              })}
            </ul>
          ) : null}
          <div className="mt-2 flex justify-end">
            <Action type="button" size="sm" disabled={reads.guide === 'loading' || savingGuide || !dirtyGuide || palette.length > maximumPalette || draftText.trim().length > maximumText} onClick={() => void saveGuide()} data-testid="project-style-save">{text('save')}</Action>
          </div>
          <div className="mt-2 flex flex-wrap items-center gap-1.5">
            <Action type="button" variant="ghost" size="xs" disabled={promotingStyle || !guide || !lockState.lock || (!lockState.lock.text.trim() && lockState.lock.references.length === 0)} onClick={() => setConfirmStyle(true)} data-testid="project-promote-style">{text('promote_style')}</Action>
          </div>
          {confirmStyle ? (
            <div className="mt-2 rounded-md border border-border p-2" data-testid="project-promote-style-confirm-dialog">
              <p className="text-xs leading-5 text-muted-foreground">{text('promote_style_confirm')}</p>
              <div className="mt-2 flex justify-end gap-1.5">
                <Action type="button" variant="ghost" size="xs" disabled={promotingStyle} onClick={() => setConfirmStyle(false)}>{text('cancel')}</Action>
                <Action type="button" size="xs" disabled={promotingStyle} onClick={() => void promoteStyle()} data-testid="project-promote-style-confirm">{text('confirm')}</Action>
              </div>
            </div>
          ) : null}
        </>)}
      </section>

      <section data-testid="project-conventions-section">
        <h3 className="text-xs font-semibold">{text('conventions_section')}</h3>
        {partFailure('conventions', text('conventions_section'))}
        {conventions === null && reads.conventions === 'failed' ? null : (<>
          <label className="mt-2 block text-xs font-medium" htmlFor="project-conventions-brief">{text('brief_json')}</label>
          <textarea id="project-conventions-brief" value={draftBrief} disabled={reads.conventions === 'loading' || savingConventions} rows={3} onChange={(event) => setDraftBrief(event.target.value)} className="mt-1 w-full resize-y rounded-md border border-border bg-background px-2 py-1.5 font-mono text-[11px] outline-none focus-visible:ring-1 focus-visible:ring-primary" data-testid="project-conventions-brief" />
          {(projectSchema?.conventions.texts ?? []).map((name) => (
            <label key={name} className="mt-1.5 block text-xs font-medium">
              {projectSchema?.conventions.textLabels[name] ? schemaText(schema, projectSchema.conventions.textLabels[name]) : name}
              <input value={draftTexts[name] ?? ''} disabled={reads.conventions === 'loading' || savingConventions} onChange={(event) => setDraftTexts((current) => ({ ...current, [name]: event.target.value }))} className="mt-1 w-full rounded-md border border-border bg-background px-2 py-1.5 text-xs outline-none focus-visible:ring-1 focus-visible:ring-primary" data-testid={`project-conventions-text-${name}`} />
            </label>
          ))}
          <div className="mt-2 flex justify-end">
            <Action type="button" size="sm" disabled={reads.conventions === 'loading' || savingConventions || !dirtyConventions} onClick={() => void saveConventions()} data-testid="project-conventions-save">{text('save')}</Action>
          </div>
        </>)}
      </section>

      <section data-testid="project-assets-section">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-xs font-semibold">{text('assets_section')}</h3>
          {assets ? <span className="text-[11px] text-muted-foreground">{schemaCountMessage(schema, 'ui.project.asset_count', assets.length, { count: assets.length })}</span> : null}
        </div>
        {partFailure('assets', text('assets_section'))}
        {!assets ? null : assets.length === 0 ? <p className="mt-1 text-xs text-muted-foreground">{text('asset_empty')}</p> : (
          <ul className="mt-2 flex flex-col gap-1.5" data-testid="project-asset-list">
            {assets.map((asset) => (
              <li key={asset.id} className="flex items-start gap-2 rounded-md border border-border p-1.5" data-testid={`project-asset-${asset.id}`}>
                {asset.images.length > 0 ? (
                  <ProjectPictureThumb
                    url={referenceURL(schema, asset.images[0])}
                    name={asset.name}
                    className="size-14"
                    onInsert={insertionOf(asset.images[0], referenceURL(schema, asset.images[0]))}
                  />
                ) : null}
                <div className="min-w-0 flex-1">
                  <p className="truncate text-xs font-medium">{asset.name} <span className="font-normal text-muted-foreground">· {labelOfKind(asset.kind)}</span></p>
                  {asset.description ? (
                    <ClampHint name={asset.name} hint={asset.description} className="mt-0.5 w-full">
                      <p data-clamp className="line-clamp-2 text-[11px] leading-4 text-muted-foreground">{asset.description}</p>
                    </ClampHint>
                  ) : null}
                  {asset.models.length > 0 ? <p className="mt-0.5 text-[11px] text-muted-foreground">{text('asset_models')} · {asset.models.length}</p> : null}
                </div>
                {confirmingDelete === asset.id ? (
                  <div className="flex shrink-0 flex-col items-end gap-1" data-testid={`project-asset-delete-confirm-${asset.id}`}>
                    <span className="max-w-40 text-[10px] leading-3 text-muted-foreground">{text('asset_delete_confirm')}</span>
                    <span className="flex gap-1">
                      <Action type="button" variant="ghost" size="xs" onClick={() => setConfirmingDelete(null)}>{text('cancel')}</Action>
                      <Action type="button" variant="outline" size="xs" disabled={deleting === asset.id} className="text-destructive" onClick={() => void removeAsset(asset.id)} data-testid={`project-asset-delete-confirm-button-${asset.id}`}>{text('delete_asset')}</Action>
                    </span>
                  </div>
                ) : (
                  <button type="button" aria-label={text('delete_asset')} className="shrink-0 rounded p-1 text-muted-foreground hover:bg-muted hover:text-destructive" onClick={() => setConfirmingDelete(asset.id)} data-testid={`project-asset-delete-${asset.id}`}>
                    <Trash2 aria-hidden className="size-3.5" />
                  </button>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>

      {schema.asset_list ? (
        <section data-testid="project-asset-lists-section">
          <h3 className="text-xs font-semibold">{schemaText(schema, 'ui.asset_list.section_title')}</h3>
          {reads.lists === 'failed' ? (
            <ReadFailure
              message={schemaText(schema, 'ui.asset_list.load_failed')}
              retry={text('retry')}
              of={schemaText(schema, 'ui.asset_list.section_title')}
              onRetry={() => void loadPart('lists')}
              testId="project-asset-lists-failed"
            />
          ) : null}
          {!assetLists ? null : assetLists.length === 0 ? (
            <p className="mt-1 text-xs text-muted-foreground" data-testid="project-asset-lists-empty">
              {schemaText(schema, 'ui.asset_list.empty')}
            </p>
          ) : (
            <ul className="mt-2 flex flex-col gap-1.5">
              {assetLists.map((list) => listIsOpen(list) ? (
                <li key={list.id}>
                  <AssetListCardLoader
                    summary={list}
                    schema={schema}
                    client={assetListsClient}
                    variant="panel"
                    onDecided={reloadLists}
                    onRunChanged={reloadLists}
                    onEdited={reloadLists}
                    onStale={reloadLists}
                  />
                </li>
              ) : (
                <li
                  key={list.id}
                  className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5 rounded-md border border-border px-1.5 py-1 text-xs"
                  data-testid={`project-asset-list-${list.id}`}
                >
                  <span className="min-w-0 font-medium [overflow-wrap:anywhere]">{list.title}</span>
                  <span className="text-muted-foreground" data-testid="project-asset-list-status">{listStatusLabel(list)}</span>
                  <span className="tabular-nums text-muted-foreground">
                    {schemaCountMessage(schema, 'ui.asset_list.items_count', list.item_count, { count: list.item_count })}
                  </span>
                  <time className="ml-auto text-[11px] text-muted-foreground" dateTime={list.updated_at}>
                    {formatDateTime(list.updated_at, activeLocale(schema))}
                  </time>
                </li>
              ))}
            </ul>
          )}
        </section>
      ) : null}

      <section data-testid="project-promotion-section">
        <h3 className="text-xs font-semibold">{text('session_images')}</h3>
        <p className="mt-1 text-[11px] leading-4 text-muted-foreground">{text('promote_confirm')}</p>
        {pictures.length === 0 ? <p className="mt-1 text-xs text-muted-foreground">{text('asset_empty')}</p> : (
          <ul className="mt-2 flex flex-wrap gap-1.5">
            {pictures.map((picture, index) => (
              <li key={`${picture.reference.input_asset_id ?? picture.reference.asset_id}-${index}`} className="flex w-20 flex-col gap-1" data-testid="project-session-picture">
                <ProjectPictureThumb
                  url={picture.url}
                  name={picture.handle || text('session_images')}
                  className="size-20"
                  onInsert={insertionOf(picture.reference, picture.url, picture.handle)}
                >
                  <HintTooltip name={text('promote')} className="ml-auto shrink-0">
                    <Action
                      type="button"
                      variant="outline"
                      size="icon-xs"
                      aria-label={[text('promote'), picture.handle].filter(Boolean).join(' ')}
                      onClick={() => { setPromotionError(''); setPromotion(picture); }}
                      data-testid={`project-promote-picture-${index + 1}`}
                    >
                      <FolderUp aria-hidden />
                    </Action>
                  </HintTooltip>
                </ProjectPictureThumb>
                {picture.handle ? (
                  <HandleTag
                    reference={{ handle: picture.handle, url: picture.url, assetId: picture.reference.asset_id ?? picture.reference.input_asset_id, taskId: picture.reference.task_id }}
                    testId="project-picture-handle"
                    wrapperClassName="min-w-0"
                    className="truncate px-0 font-mono text-[11px] text-muted-foreground hover:text-foreground"
                  />
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </section>

      <PromoteAssetDialog
        open={promotion !== null}
        source={promotion?.reference ?? null}
        handle={promotion?.handle}
        previewURL={promotion ? previewAssetUrl(promotion.url) || safePreviewURL(promotion.url) : undefined}
        busy={promoting}
        error={promotionError}
        onCancel={() => { setPromotion(null); setPromotionError(''); }}
        onConfirm={(input) => void promote(input)}
      />
    </div>
  );
}