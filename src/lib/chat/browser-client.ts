import type { ProductSchema } from '@/lib/product-schema';
import { isApprovalMode } from '@/lib/chat/approval-modes';
import { IDEMPOTENCY_REFUSAL_CODES } from '@/lib/chat/send-error-codes';
import { parseLineage, type LineageGraph } from '@/lib/workspace/lineage';
import { parseThreeViewGroup, parseThreeViews, type ThreeViewAction, type ThreeViewGroup } from '@/lib/workspace/three-view';
import {
  decodeAttachments,
  decodePick,
  encodeAttachmentClaims,
  encodeMentions,
  type ChatAttachmentClaim,
  type ChatMentionClaim,
} from '@/lib/chat/attachments';
import type { AttachmentPurpose } from '@/lib/chat/attachment-purpose';
import type {
  ApprovalMode,
  ChatImage,
  ChatMessage,
  ChatAttachment,
  ChatPaidStep,
  ChatSession,
  ChatToolCall,
  ChatUsedSkill,
} from '@/store/chat-store';
import { parseProductionBrief, type ProductionBrief } from '@/lib/chat/production-brief';
import { parsePreferences, type ChatPreference, type PreferenceSignal } from '@/lib/chat/preferences';
import { parseSelfChecks, type SelfCheckRecord } from '@/lib/chat/self-check';
import { parseSessionBudget } from '@/lib/chat/budget';
import { parseNativeQuote, parsePriceTotals, type NativeQuote } from '@/lib/pricing';
import { sessionPickField } from '@/lib/workspace/session-models';
import { problemRequestId, responseRequestId, withRequestReference } from '@/lib/problem-reference';

/**
 * #65: the person's structured request to make one 3D model from several views of one object. The three-view
 * card names its group and the exact picture of each view it shows; labelled uploads name no group. The server
 * binds the pictures and views itself; the Agent only names the tool.
 */
export interface MultiviewTurnRequest {
  group?: string;
  model: string;
  views: { view: string; taskId?: string; assetId: string }[];
}

export interface ChatTurnOptions {
	creativeDomain?: 'image' | 'model-3d';
  /** 其他工作区域各自已选的模型；Agent 工具跨域调用时按域取用。 */
  domainModels?: Record<string, string>;
  imageURLs?: string[];
  /** #154: the person's one-turn style-lock exemption; frozen with the turn. */
  styleLockSkipped?: boolean;
  aspectRatio?: string;
  poseMode?: string;
  model?: string;
  size?: string;
  imageSize?: string;
  parameters?: Record<string, unknown>;
  skill?: {
    id: string;
    name: string;
  };
  referenceImageIndices?: number[];
  /** 对 imageURLs 中图片的声明（截图来源等），服务端逐项校验。 */
  attachments?: ChatAttachmentClaim[];
  /**
   * @deprecated #697: the composer no longer asks what an attached picture is for, and this field is no longer
   * sent. It stays only so older callers still type-check; the server keeps reading the wire field for older clients.
   */
  attachmentPurposes?: { imageSlot: number; purpose: AttachmentPurpose }[];
  /** 本轮发送时工作区正选中的图片或 3D 模型，服务端逐项校验。 */
  selection?: ChatAttachmentClaim[];
  /** Schema `chat.context.canvas_input_source` when `selection` is the artboard snapshot the person sent (#266). */
  inputSource?: string;
  /**
   * #244: the selection mask painted on the artboard snapshot of this canvas turn. The server measures and freezes
   * it with the turn; refine_image binds it into the Offering's mask parameter instead of redrawing the whole image.
   */
  selectionMask?: { maskAssetId: string };
  /** `@` references written in the text; the server verifies them, gives the pictures handles and rewrites the tokens. */
  mentions?: ChatMentionClaim[];
  /** #321: the answer to an in-chat choice card; the server checks it against the card. */
  choiceAnswer?: { choiceId: string; optionId?: string; useDefault?: boolean };
  /** #65: a structured multiview request (Schema `chat.api.fields.multiview`). */
  multiview?: MultiviewTurnRequest;
  /**
   * #665: the send's Idempotency-Key. A repeat with the same key and the same request is answered with the turn the
   * key started; the client itself repeats a keyed send once when the network failed before any answer arrived.
   */
  idempotencyKey?: string;
}

/** One page of a conversation, oldest first; `nextCursor` reads the page before it ('' when none). */
export interface ChatMessagePage {
  messages: ChatMessage[];
  nextCursor: string;
}

export interface AcceptedChatTurn {
  assistantMessageID: string;
  sessionID: string;
}

export interface ChatSkill {
  id: string;
  name: string;
  displayName: string;
  category: string;
  recommendedSize: string;
  thumbnailPath: string;
  rawImageURL: string;
  prompt: string;
  imageToImageTemplate?: string;
  tags?: string[];
  /** Set on a Schema system Skill: the Agent tool it directs the turn to. */
  tool?: string;
  /** The turn needs a picture (stage selection or attachment) to be sent. */
  requiresImage?: boolean;
  /** Sent as the message text when the composer is empty. */
  defaultMessage?: string;
  /** The selection returns to none once the server accepted the message that used it. */
  oneShot?: boolean;
  /** #548: the standard name, the description (derived when none was written) and whether it was derived. */
  slug?: string;
  description?: string;
  descriptionDerived?: boolean;
  /** #1447: how a Skill without a tool takes effect, `generation-prompt` (style) or `instruction`; absent from an older Catalog. */
  apply?: string;
}

export interface ChatSkillCatalog {
  revision: string;
  skills: ChatSkill[];
}

export type ChatSemanticEvent =
  | { type: 'text'; content: string }
  | { type: 'status'; content: string }
  | { type: 'thinking'; content: string }
  | { type: 'progress'; percent: number }
  | { type: 'images'; taskID: string; urls: string[] }
  | { type: 'messageCreated'; messageID: string }
  | { type: 'title'; content: string }
  | { type: 'error'; content: string }
  | {
      type: 'taskRegistered';
      taskID: string;
      capability: string;
      prompt?: string;
      model?: string;
      sessionID?: string;
      estimatedCredits?: number;
      nativeQuote?: NativeQuote | null;
      approvedByPolicy?: boolean;
    }
  | {
      type: 'taskUpdate';
      taskID: string;
      finalTaskID?: string;
      status?: string;
      progress?: number;
      result?: { imageURLs?: string[] };
      error?: string;
    }
  | { type: 'done' };

/** Preserve native unknown as evidence; never let a missing legacy amount hide it. */
export function paidStepFromTaskRegistered(event: Extract<ChatSemanticEvent, { type: 'taskRegistered' }>): ChatPaidStep | null {
  if (event.nativeQuote === undefined && event.estimatedCredits === undefined) return null;
  return { taskId: event.taskID, credits: event.nativeQuote !== undefined ? 0 : event.estimatedCredits!,
    approvedByPolicy: event.approvedByPolicy === true,
    ...(event.nativeQuote !== undefined ? { nativeQuote: event.nativeQuote } : {}) };
}

/** #322: the session's thinking level, as the server stores it for the chat model in use. */
export interface ChatReasoning {
  /** The level the next turn sends; '' when the model offers none. */
  effort: string;
  /** The model's own level values, shown verbatim; empty when it offers none. */
  levels: string[];
  defaultLevel: string;
}

/** #322: one chat model the administrator offers: its id (the connection) and upstream model name. */
export interface ChatModelOption {
  id: string;
  model: string;
}

/** #322: the session's chat model as the server resolves it. */
export interface ChatModelChoice {
  /** The model the next turn uses. */
  selected: string;
  /** The session's own choice; '' when it follows the administrator's default. */
  chosen: string;
  defaultId: string;
  /** The chosen model is no longer offered, so the default is used. */
  fallback: boolean;
  options: ChatModelOption[];
}

/** #322: one compaction of the session's context. A display record only, never a chat message. */
export interface ChatContextCompaction {
  id: string;
  /** RFC 3339 time of the compaction. */
  createdAt: string;
  trigger: 'manual' | 'auto';
  /** How many rounds the summary replaced. */
  rounds: number;
  throughMessageId: string;
}

/** #322: the session's context usage. The token count and window are as the upstream reported them; the #247 vision members are declared estimates. */
export interface ChatContextUsage {
  tokens: number | null;
  /** #247: the declared estimate of the request's vision tokens; null while unknown, absent on older Schemas. */
  visionTokens?: number | null;
  /** #247: the effective per-request vision token bound for the session's model; null when undeclared. */
  visionTokenBudget?: number | null;
  /** #247: the effective number of picture places for the session's model; null when undeclared. */
  visionBudget?: number | null;
  window: number | null;
  /** Oldest first. */
  compactions: ChatContextCompaction[];
}

/** 会话的批准方式与累计估算积分（估算值，不是结算值）。 */
export interface ChatApproval {
  approvalMode: ApprovalMode;
  estimatedCredits?: number;
  priceTotals?: import('@/lib/pricing').PriceTotal[];
}

/** #240: the three-state style source declared by the Schema. */
export type ChatStyleLockSource = 'project' | 'session' | 'off';

/** #154: the owner-scoped style lock stored on one chat session. */
export interface ChatStyleLock {
  enabled: boolean;
  text: string;
  /** Input or generated image asset IDs, kept in the user's order. */
  references: string[];
  /** #240: project inherits the session's project, session uses this lock, off injects nothing. */
  source?: ChatStyleLockSource;
}

export interface ChatSubscriptionOptions {
  fromID?: number;
  onEvent(event: ChatSemanticEvent): void;
  onDone?(): void;
  onError?(error: Error): void;
}

export interface EventSourceAdapter {
  /**
   * `event.lastEventId` is the id of the newest `id:` line the stream has sent (empty before the
   * first one) and keeps its value across frames that carry no id, like the visible heartbeat;
   * `subscribe` reconnects from it (#375).
   */
  onmessage: ((event: MessageEvent<string>) => void) | null;
  onerror: ((event?: Event) => void) | null;
  close(): void;
}

/** #241: the editable fields of one preference record; an absent field is left as it is. */
export interface ChatPreferenceEdit {
  direction?: string;
  reasonPreset?: string;
  reasonText?: string;
  active?: boolean;
}

export interface ChatBrowserClient {
  generationCapability(referenceImageCount: number): string;
  enhancePrompt(
    prompt: string,
    capability: string,
    model?: string,
    signal?: AbortSignal,
  ): Promise<string>;
  enhancePromptResult(
    prompt: string,
    capability: string,
    model?: string,
    signal?: AbortSignal,
  ): Promise<PromptEnhanceResult>;
  listSkills(signal?: AbortSignal): Promise<ChatSkillCatalog>;
  createSession(title?: string, projectID?: string): Promise<ChatSession>;
  branchSession(sessionID: string, messageID: string): Promise<{ session: ChatSession; canvasCopied: boolean; sceneCopied: boolean; capturesCopied: boolean }>;
  renameSession(sessionID: string, title: string): Promise<ChatSession>;
  deleteSession(sessionID: string): Promise<boolean>;
  getSession(sessionID: string, signal?: AbortSignal): Promise<ChatSession>;
  listSessions(signal?: AbortSignal): Promise<ChatSession[]>;
  /**
   * `excludeSession` leaves one session out of `unreadSessions` (#1174): the session being viewed never counts as
   * "other sessions have news".
   */
  listSessionPage(query: { search: string; cursor?: string; limit: number; excludeSession?: string }, signal?: AbortSignal): Promise<{ sessions: ChatSession[]; nextCursor: string; total: number; unreadSessions?: number }>;
  /**
   * #1174: tell the server the session was opened now, so its unread marker is cleared on every device. A server
   * that declares no route for it keeps no read state and this does nothing. `keepalive` lets the report sent while
   * the page is going away (closed or reloaded) outlive it.
   */
  markSessionViewed(sessionID: string, options?: { keepalive?: boolean }): Promise<void>;
  /**
   * #645: `lastTurn`, when given, names the messages of the last turn still to delete (this one included); the
   * server deletes only while they are exactly its last turn and answers 409 otherwise.
   */
  deleteMessage(
    sessionID: string,
    messageID: string,
    lastTurn?: readonly string[],
  ): Promise<boolean>;
  /**
   * One page of the conversation, oldest first: the newest `limit` messages, or those just before
   * `before` (the `nextCursor` of an earlier page). An empty `nextCursor` means nothing is older.
   */
  listMessagePage(
    sessionID: string,
    query: { before?: string; limit: number },
    signal?: AbortSignal,
  ): Promise<ChatMessagePage>;
  startTurn(
    sessionID: string,
    content: string,
    options: ChatTurnOptions,
    signal?: AbortSignal,
  ): Promise<AcceptedChatTurn>;
  // cancelTurn 请求服务端停止当前轮次（中断 LLM 与工具执行并尽力
  // 取消已绑定的生成任务），返回是否有轮次被中断；服务端拒绝时抛出 ChatBrowserError（#665）。
  cancelTurn(sessionID: string, signal?: AbortSignal): Promise<boolean>;
  /**
   * #137: whether the session's waiting turn may stop waiting while its Task keeps running. False
   * when the deployment does not declare the route, or the read fails.
   */
  turnBackgroundAvailable(sessionID: string, signal?: AbortSignal): Promise<boolean>;
  /**
   * #137: end the waiting turn without cancelling its Task. A refusal throws ChatBrowserError with
   * the server's Schema reason; the turn then keeps waiting.
   */
  continueTurnInBackground(sessionID: string, signal?: AbortSignal): Promise<void>;
  getApproval(sessionID: string, signal?: AbortSignal): Promise<ChatApproval>;
  setApprovalMode(sessionID: string, mode: ApprovalMode): Promise<ChatApproval>;
  /** #103: the session's production brief (an empty object when none is stored). */
  getBrief(sessionID: string, signal?: AbortSignal): Promise<ProductionBrief>;
  /** #103: replace the whole production brief; an empty object clears it. */
  setBrief(sessionID: string, brief: ProductionBrief): Promise<ProductionBrief>;
  /** #103: 记录或清除本会话明确选定的 3D 模型；它只锁定后续 3D 步骤，不提交任务。 */
  setExplicitModel3D(sessionID: string, model: string): Promise<string>;
  /** #239: 记录或清除本会话明确选定的 2D 模型；它只锁定后续 2D 步骤，不提交任务。 */
  setExplicitModelImage(sessionID: string, model: string): Promise<string>;
  /** #322: the session's thinking level and the levels the chat model offers. */
  getReasoning(sessionID: string, signal?: AbortSignal): Promise<ChatReasoning>;
  setReasoning(sessionID: string, level: string): Promise<ChatReasoning>;
  /** #322: the session's context usage and compaction records. */
  getContext(sessionID: string, signal?: AbortSignal): Promise<ChatContextUsage>;
  /** #322: the session's chat model and the models the administrator offers. */
  getChatModel(sessionID: string, signal?: AbortSignal): Promise<ChatModelChoice>;
  /** #322: pick the session's chat model ('' follows the default); later turns use it. */
  setChatModel(sessionID: string, model: string): Promise<ChatModelChoice>;
  /**
   * #322: compact the session's context now. A refusal throws a ChatBrowserError with the server's
   * text (empty when it gave none) and the HTTP status.
   */
  compactContext(sessionID: string): Promise<ChatContextUsage>;
  /** 会话设定摘要：Agent 每轮都能看到，用户可查看和修改。 */
  getNotes(sessionID: string, signal?: AbortSignal): Promise<string>;
  setNotes(sessionID: string, notes: string): Promise<string>;
  /** #246: the session's persisted 3D self-check records (empty when none). */
  getSelfChecks(sessionID: string, signal?: AbortSignal): Promise<SelfCheckRecord[]>;
  /** #154: the session-level style lock and its ordered image asset IDs. */
  getStyleLock(sessionID: string, signal?: AbortSignal): Promise<ChatStyleLock>;
  setStyleLock(sessionID: string, lock: ChatStyleLock): Promise<ChatStyleLock>;
  /** #240: assign (or clear, with '') the session's project; returns the session wire. */
  setSessionProject(sessionID: string, projectID: string): Promise<ChatSession>;
  /** #1300: the picture layers of the session's saved board that the Agent would not receive. */
  listUnavailableCanvasLayers(sessionID: string, signal?: AbortSignal): Promise<string[]>;
  /** 会话选用的候选图（后续步骤默认以它为准）；没有则为 null。 */
  getPick(sessionID: string, signal?: AbortSignal): Promise<ChatAttachment | null>;
  setPick(sessionID: string, claim: ChatAttachmentClaim): Promise<ChatAttachment | null>;
  clearPick(sessionID: string): Promise<void>;
  /**
   * #241: the session's active preference records. An undeclared preference route yields an empty list, so the
   * sidebar section simply stays hidden on an older server.
   */
  listPreferences(sessionID: string, signal?: AbortSignal): Promise<ChatPreference[]>;
  /** Say "not this one" about a generated 2D candidate, with a declared reason preset and/or free text. */
  rejectCandidate(sessionID: string, claim: ChatAttachmentClaim, reasonPreset: string, reasonText: string): Promise<ChatPreference[]>;
  /** Report a weak redo signal (regenerate / repaint / prompt edit) about the given objects. */
  recordPreferenceSignal(sessionID: string, signal: PreferenceSignal, claims: readonly ChatAttachmentClaim[]): Promise<ChatPreference[]>;
  updatePreference(sessionID: string, preferenceID: string, edit: ChatPreferenceEdit): Promise<ChatPreference>;
  deletePreference(sessionID: string, preferenceID: string): Promise<void>;
  /** 会话版本链（2D/3D 版本及其来源）；只读，来源无法确认时保持未知。 */
  getLineage(sessionID: string, signal?: AbortSignal): Promise<LineageGraph>;
  getLineagePage(sessionID: string, cursor?: string, signal?: AbortSignal): Promise<LineageGraph>;
  /** 本会话的三视图分组（每组三个视图的状态）；只读投影。 */
  listThreeViews(sessionID: string, signal?: AbortSignal): Promise<ThreeViewGroup[]>;
  /** 开始或重试某一组里的某一个视图；返回这一组现在的样子。 */
  advanceThreeView(
    sessionID: string,
    runID: string,
    viewKey: string,
    action: Exclude<ThreeViewAction, 'replace'>,
    attempt: number,
  ): Promise<ThreeViewGroup>;
  /** #65: puts an uploaded input asset in place of one view; spends nothing. Returns the group as it stands. */
  replaceThreeView(sessionID: string, runID: string, viewKey: string, assetID: string): Promise<ThreeViewGroup>;
  subscribe(
    sessionID: string,
    options: ChatSubscriptionOptions,
  ): () => void;
}

export interface PromptEnhanceResult {
  prompt: string;
  negativePrompt: string;
}

export interface ChatBrowserClientDependencies {
  fetcher?: typeof fetch;
  eventSourceFactory?: (url: string) => EventSourceAdapter;
}

/**
 * #665: whether a failed response is the API's own chat error, not a gateway's or proxy's JSON error page. The API
 * answers a chat error with the Schema's error field and the request's ID (`request_id`, in the server's format), the
 * same ID its `X-Request-ID` header names; a body that only has an `error` string proves nothing.
 */
export function apiErrorAnswer(response: Response, payload: Record<string, unknown>, errorField: string): boolean {
  if (typeof payload[errorField] !== 'string') return false;
  const id = problemRequestId(payload);
  // A proxy that adds its own X-Request-ID makes `get` join both values with commas: any one of them may be the API's.
  const header = response.headers?.get?.('X-Request-ID');
  return id !== '' && typeof header === 'string' && header.split(',').some((value) => value.trim() === id);
}

export class ChatBrowserError extends Error {
  readonly status: number;
  /** The server's request ID, shown after the message as the error reference (#240). */
  readonly requestId: string;
  /** 429 时服务端 `Retry-After` 给出的等待秒数；缺失、非法或不大于 0 时不设置。 */
  readonly retryAfterSeconds?: number;
  /**
   * #665: the failure carried the API's own error body, so the status is the server's answer rather than a gateway's
   * or proxy's (a 404 page during a deploy). Set by the reads that need to tell them apart.
   */
  serverAnswered = false;
  /** #665: the problem code of the server's refusal, when it answered with one (see send-error-codes.ts); else ''. */
  code = '';

  constructor(message: string, status: number, requestId = '', retryAfterSeconds?: number) {
    super(message);
    this.name = 'ChatBrowserError';
    this.status = status;
    this.requestId = requestId;
    if (retryAfterSeconds !== undefined) this.retryAfterSeconds = retryAfterSeconds;
  }
}

function route(
  template: string,
  parameters: Record<string, string>,
): string {
  return template.replace(/\{([^{}]+)\}/g, (placeholder, name: string) => {
    const value = parameters[name];
    return value === undefined ? placeholder : encodeURIComponent(value);
  });
}

function approvalError(schema: ProductSchema, payload: unknown, status: number): ChatBrowserError {
  const message = record(payload)[schema.chat.api.response_fields.error];
  return new ChatBrowserError(
    typeof message === 'string' ? message : schema.chat.presentation.messages.internal_error,
    status,
  );
}

/** What the server says about a refused request (400), in the person's words; '' for any other failure (#1300). */
export function refusalText(error: unknown): string {
  return error instanceof ChatBrowserError && error.status === 400 ? error.message : '';
}

function sessionRoute(schema: ProductSchema, template: string | undefined, sessionID: string): string {
  if (!template) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
  return route(template, { sessionID });
}

/**
 * A refusal with the server's own text; empty when it gave none, so the caller words it. A rate limit (429) also
 * carries the seconds the server asked to wait, so a caller that reads again can wait for it (#314).
 */
function serverError(schema: ProductSchema, response: Response, payload: unknown): ChatBrowserError {
  const message = record(payload)[schema.chat.api.response_fields.error];
  return new ChatBrowserError(
    typeof message === 'string' ? message : '',
    response.status,
    responseRequestId(response, payload),
    response.status === 429 ? retryAfterSecondsOf(response) : undefined,
  );
}

function stringList(value: unknown): string[] {
  return Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string' && item !== '') : [];
}

function reasoningOf(schema: ProductSchema, payload: unknown): ChatReasoning {
  const source = record(payload);
  const fields = schema.chat.api.response_fields;
  const text = (name: string | undefined) => {
    const value = name ? source[name] : undefined;
    return typeof value === 'string' ? value : '';
  };
  return {
    effort: text(fields.reasoning_effort),
    levels: stringList(fields.reasoning_levels ? source[fields.reasoning_levels] : undefined),
    defaultLevel: text(fields.reasoning_default),
  };
}

function chatModelOf(schema: ProductSchema, payload: unknown): ChatModelChoice {
  const source = record(payload);
  const fields = schema.chat.api.response_fields;
  const text = (item: Record<string, unknown>, name: string | undefined) => {
    const value = name ? item[name] : undefined;
    return typeof value === 'string' ? value : '';
  };
  const list = fields.chat_models ? source[fields.chat_models] : undefined;
  const options = (Array.isArray(list) ? list : []).map(record)
    .map((item): ChatModelOption => ({ id: text(item, fields.id), model: text(item, fields.chat_model_name) }))
    .filter((option) => option.model !== '');
  return {
    selected: text(source, fields.chat_model),
    chosen: text(source, fields.chat_model_chosen),
    defaultId: text(source, fields.chat_model_default),
    fallback: Boolean(fields.chat_model_fallback && source[fields.chat_model_fallback] === true),
    options,
  };
}

function tokenCount(value: unknown): number | null {
  return typeof value === 'number' && Number.isFinite(value) && value >= 0 ? value : null;
}

function contextOf(schema: ProductSchema, payload: unknown): ChatContextUsage {
  const source = record(payload);
  const fields = schema.chat.api.response_fields;
  const member = (item: Record<string, unknown>, name: string | undefined) => (name ? item[name] : undefined);
  const compactions = (Array.isArray(member(source, fields.compactions)) ? member(source, fields.compactions) as unknown[] : [])
    .map(record)
    .map((item): ChatContextCompaction => {
      const rounds = member(item, fields.compacted_rounds);
      return {
        id: String(item[fields.id] ?? ''),
        createdAt: String(item[fields.created_at] ?? ''),
        trigger: member(item, fields.compaction_trigger) === 'auto' ? 'auto' : 'manual',
        rounds: typeof rounds === 'number' && Number.isFinite(rounds) ? rounds : 0,
        throughMessageId: String(member(item, fields.through_message_id) ?? ''),
      };
    });
  return {
    tokens: tokenCount(member(source, fields.context_tokens)),
    visionTokens: tokenCount(member(source, fields.context_vision_tokens)),
    visionTokenBudget: tokenCount(member(source, fields.context_vision_token_budget)),
    visionBudget: tokenCount(member(source, fields.context_vision_budget)),
    window: tokenCount(member(source, fields.context_window)),
    compactions,
  };
}

function notesRoute(schema: ProductSchema, sessionID: string): string {
  const template = schema.runtime.http.routes.chat_session_notes;
  if (!template) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
  return route(template, { sessionID });
}

function notesOf(schema: ProductSchema, payload: unknown): string {
  const value = record(payload)[schema.chat.api.response_fields.notes];
  return typeof value === 'string' ? value : '';
}

function styleLockRoute(schema: ProductSchema, sessionID: string): string {
  return sessionRoute(schema, schema.runtime.http.routes.chat_session_style_lock, sessionID);
}

function styleLockOf(schema: ProductSchema, payload: unknown): ChatStyleLock {
  const response = record(payload);
  const member = schema.chat.api.response_fields.style_lock;
  const nested = member ? record(response[member]) : {};
  const source = Object.keys(nested).length > 0 ? nested : response;
  const fields = schema.chat.api.style_lock;
  const sourceValue = fields.source ? source[fields.source] : undefined;
  return {
    enabled: source[fields.enabled] === true,
    text: typeof source[fields.text] === 'string' ? source[fields.text] as string : '',
    references: array(source[fields.references]).filter((item): item is string => typeof item === 'string' && item !== ''),
    ...(sourceValue === 'project' || sourceValue === 'session' || sourceValue === 'off'
      ? { source: sourceValue }
      : {}),
  };
}

function styleLockError(schema: ProductSchema, response: Response, payload: unknown): ChatBrowserError {
  const source = record(payload);
  const detail = source.detail;
  const error = source[schema.chat.api.response_fields.error];
  return new ChatBrowserError(
    typeof detail === 'string' && detail ? detail : typeof error === 'string' ? error : schema.chat.presentation.messages.internal_error,
    response.status,
    responseRequestId(response, payload),
  );
}

function pickRoute(schema: ProductSchema, sessionID: string): string {
  const template = schema.runtime.http.routes.chat_session_pick;
  if (!template) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
  return route(template, { sessionID });
}

function preferencesRoute(schema: ProductSchema, sessionID: string): string {
  const template = schema.runtime.http.routes.chat_session_preferences;
  if (!template) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
  return route(template, { sessionID });
}

function preferenceItemRoute(schema: ProductSchema, sessionID: string, preferenceID: string): string {
  const template = schema.runtime.http.routes.chat_session_preference_item;
  if (!template) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
  return route(template, { sessionID, preferenceID });
}

function lineageRoute(schema: ProductSchema, sessionID: string): string {
  const template = schema.runtime.http.routes.chat_session_lineage;
  if (!template) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
  return route(template, { sessionID });
}

function threeViewsRoute(schema: ProductSchema, sessionID: string): string {
  const template = schema.runtime.http.routes.chat_session_three_views;
  if (!template) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
  return route(template, { sessionID });
}

function threeViewItemRoute(schema: ProductSchema, sessionID: string, runID: string, viewKey: string): string {
  const template = schema.runtime.http.routes.chat_session_three_view_item;
  if (!template) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
  return route(template, { sessionID, runID, viewKey });
}

/** The three-view routes answer failures as { code, detail } with the Schema's message in detail. */
function problemError(schema: ProductSchema, payload: unknown, status: number): ChatBrowserError {
  const detail = record(payload).detail;
  return new ChatBrowserError(
    withRequestReference(typeof detail === 'string' && detail !== '' ? detail : schema.chat.presentation.messages.internal_error, payload),
    status,
  );
}

/** 解析 `Retry-After` 的秒数形式；缺失、非法或不大于 0 时返回 undefined。 */
function retryAfterSecondsOf(response: Response): number | undefined {
  const raw = response.headers.get('Retry-After')?.trim();
  if (!raw || !/^\d+(\.\d+)?$/.test(raw)) return undefined;
  const seconds = Number(raw);
  return Number.isFinite(seconds) && seconds > 0 ? seconds : undefined;
}

function pickOf(schema: ProductSchema, payload: unknown): ChatAttachment | null {
  return decodePick(schema, record(payload)[schema.chat.api.response_fields.pick]);
}

function assignIfDefined(
  target: Record<string, unknown>,
  field: string,
  value: unknown,
): void {
  if (value !== undefined) target[field] = value;
}

async function responseObject(response: Response): Promise<Record<string, unknown>> {
  const value = await response.json().catch(() => ({}));
  return value !== null && typeof value === 'object' && !Array.isArray(value)
    ? value as Record<string, unknown>
    : {};
}

async function responseValue(response: Response): Promise<unknown> {
  return response.json().catch(() => null);
}

function record(value: unknown): Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
    ? value as Record<string, unknown>
    : {};
}

function array(value: unknown): unknown[] {
  if (Array.isArray(value)) return value;
  if (typeof value !== 'string') return [];
  try {
    const parsed = JSON.parse(value) as unknown;
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

/** #548: the Skills an assistant reply used; an entry without an ID, a name or a known source is left out. */
export function parseUsedSkills(value: unknown): ChatUsedSkill[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((raw): ChatUsedSkill[] => {
    const item = record(raw);
    const id = typeof item.id === 'string' ? item.id : '';
    const displayName = typeof item.display_name === 'string' ? item.display_name : '';
    const source = item.source === 'user' || item.source === 'agent' ? item.source : null;
    if (!id || !displayName || !source) return [];
    return [{ id, displayName, source, applied: item.applied === true }];
  });
}

function normalizeMessage(
  schema: ProductSchema,
  value: unknown,
): ChatMessage {
  const source = record(value);
  const fields = schema.chat.api.response_fields;
  const content = String(source[fields.content] ?? '');
  // The placeholder is not words. A reply the server marks as pending (#403: its turn has not ended) can
  // already hold the real text and tool calls of an earlier round, and those are kept.
  const placeholder = content === schema.chat.state.pending_content;
  const pending = source[fields.is_pending] === true || placeholder;
  const imageURLs = array(source[fields.image_urls])
    .filter((item): item is string => typeof item === 'string');
  const toolCalls = array(source[fields.tool_calls]).map(record);
  // #103: the compact result of a read-only tool, shown as one line in the reply.
  const summaryField = fields.tool_summary;
  const chatToolCalls: ChatToolCall[] = toolCalls.flatMap((call) => {
    const name = typeof call[fields.tool_name] === 'string' ? call[fields.tool_name] as string : '';
    if (!name) return [];
    const taskId = optionalString(call, fields.task_id);
    return [{
      name,
      ...(typeof call[fields.tool_arguments] === 'string' ? { arguments: call[fields.tool_arguments] as string } : {}),
      ...(taskId ? { taskId } : {}),
      ...(summaryField && call[summaryField] !== undefined ? { summary: call[summaryField] } : {}),
    }];
  });
  const taskIds = toolCalls
    .map((call) => optionalString(call, fields.task_id))
    .filter((taskID): taskID is string => Boolean(taskID));
  // A message with exactly one task names it for every picture that has no attachment of its own.
  const soleTaskID = new Set(taskIds).size === 1 ? taskIds[0] : '';
  const paidSteps = toolCalls.flatMap((call): ChatPaidStep[] => {
    const callTaskID = optionalString(call, fields.task_id);
    const credits = optionalNumber(call, fields.estimated_credits);
    const hasNativeQuote = Object.hasOwn(call, 'native_quote');
    const usesNativePricing = call.price_mode === 'native' || hasNativeQuote;
    const nativeQuote = parseNativeQuote(call.native_quote);
    if (!callTaskID || (credits === undefined && !usesNativePricing)) return [];
    return [{
      taskId: callTaskID,
      credits: credits ?? 0,
      approvedByPolicy: call[fields.approval_source] === approvalSourcePolicy,
      ...(usesNativePricing ? { nativeQuote } : {}),
    }];
  });
  const usedSkills = fields.used_skills ? parseUsedSkills(source[fields.used_skills]) : [];
  const attachments = decodeAttachments(schema, source[fields.attachments]);
  const multiview = fields.multiview ? parseMultiviewRequest(source[fields.multiview]) : null;
  // One message can hold the pictures of several tasks, so a picture's task is the one its attachment
  // names; a picture with none belongs to the message's only task, or to no known task.
  const images: ChatImage[] = imageURLs.map((url, index) => ({
    url,
    taskId: attachments.find((item) => item.imageSlot === index + 1 && item.taskId)?.taskId ?? soleTaskID,
  }));
  const toolCapabilities = new Map(
    schema.chat.tools.map((tool) => [
      tool.name,
      tool.pending_capability,
    ]),
  );
  const pendingTaskTypes = pending
    ? toolCalls
      .map((item) => item[fields.tool_name])
      .filter((name): name is string => typeof name === 'string')
      .map((name) => toolCapabilities.get(name))
      .filter((capability): capability is string => Boolean(capability))
    : undefined;
  const wireRole = String(source[fields.role] ?? '');
  const created = source[fields.created_at];
  const createdAt = typeof created === 'number'
    ? created
    : Date.parse(String(created ?? ''));
  return {
    id: String(source[fields.id] ?? ''),
    role: wireRole === schema.chat.roles.user ? 'user' : 'assistant',
    content: placeholder ? '' : content,
    ...(images.length > 0 ? { images } : {}),
    ...(attachments.length > 0 ? { attachments } : {}),
    ...(multiview ? { multiview } : {}),
    ...(taskIds.length > 0 ? { taskIds } : {}),
    ...(paidSteps.length > 0 ? { paidSteps } : {}),
    ...(wireRole !== schema.chat.roles.user && chatToolCalls.length > 0 ? { toolCalls: chatToolCalls } : {}),
    ...(wireRole !== schema.chat.roles.user ? { toolCallCount: toolCalls.length } : {}),
    ...(wireRole !== schema.chat.roles.user && usedSkills.length > 0 ? { usedSkills } : {}),
    isPending: pending,
    ...(pendingTaskTypes && pendingTaskTypes.length > 0
      ? { pendingTaskTypes }
      : {}),
    createdAt: Number.isFinite(createdAt) ? createdAt : 0,
  };
}

/** #65: reads a stored multiview request back; anything malformed is no request. */
export function parseMultiviewRequest(value: unknown): MultiviewTurnRequest | null {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
  const item = value as Record<string, unknown>;
  if (typeof item.model !== 'string' || item.model === '' || !Array.isArray(item.views)) return null;
  const views = item.views.flatMap((view): MultiviewTurnRequest['views'] => {
    if (!view || typeof view !== 'object') return [];
    const entry = view as Record<string, unknown>;
    if (typeof entry.view !== 'string' || typeof entry.asset_id !== 'string' || entry.view === '' || entry.asset_id === '') return [];
    return [{ view: entry.view, assetId: entry.asset_id, ...(typeof entry.task_id === 'string' && entry.task_id ? { taskId: entry.task_id } : {}) }];
  });
  if (views.length !== item.views.length || views.length === 0) return null;
  return { ...(typeof item.group === 'string' && item.group ? { group: item.group } : {}), model: item.model, views };
}

// 服务端 approval_source 的取值：policy 表示由批准方式自动批准，不是用户点的批准。
const approvalSourcePolicy = 'policy';

function approvalModeOf(schema: ProductSchema, value: unknown): ApprovalMode {
  // 与服务端一致：Schema 没有声明的方式一律按严格（手工）处理。
  return isApprovalMode(value) && schema.chat.approval_policy.modes.includes(value)
    ? value
    : 'manual';
}

function normalizeApproval(schema: ProductSchema, source: Record<string, unknown>): ChatApproval {
  const fields = schema.chat.api.response_fields;
  const priceTotals = Object.hasOwn(source, 'price_totals') ? parsePriceTotals(source.price_totals) : undefined;
  return {
    approvalMode: approvalModeOf(schema, source[fields.approval_mode]),
    ...(priceTotals === undefined ? { estimatedCredits: optionalNumber(source, fields.estimated_credits) ?? 0 } : { priceTotals: priceTotals ?? [] }),
  };
}

function normalizeSession(
  schema: ProductSchema,
  value: unknown,
): ChatSession {
  const source = record(value);
  const fields = schema.chat.api.response_fields;
  const generationModels = sessionModels(fields.generation_models ? source[fields.generation_models] : undefined);
  const generationModelsRetired = sessionModels(fields.generation_models_retired ? source[fields.generation_models_retired] : undefined);
  const explicitModels = sessionPicks(schema, source);
  // #103: an answered brief is an object (possibly empty); responses without the member stay untouched.
  const briefField = fields.brief;
  const budgetField = fields.budget;
  const brief = briefField && Object.hasOwn(source, briefField) ? parseProductionBrief(source[briefField]) : null;
  const budget = budgetField ? parseSessionBudget(schema, source[budgetField]) : null;
  const parentSessionId = fields.parent_session_id ? optionalString(source, fields.parent_session_id) : undefined;
  const parentMessageId = fields.parent_message_id ? optionalString(source, fields.parent_message_id) : undefined;
  const parentTitle = fields.parent_title ? optionalString(source, fields.parent_title) : undefined;
  const projectId = fields.project_id ? optionalString(source, fields.project_id) : undefined;
  const sourceOf = fields.source ? optionalString(source, fields.source) : undefined;
  const styleLockSourceValue = fields.style_lock_source ? optionalString(source, fields.style_lock_source) : undefined;
  // #1174: the server's per-owner read state; an absent member means nothing is unread.
  const unreadTaskCount = fields.unread_task_count ? optionalNumber(source, fields.unread_task_count) ?? 0 : 0;
  return {
    ...(parentSessionId ? { parentSessionId, parentMessageId, parentTitle, parentDeleted: fields.parent_deleted ? source[fields.parent_deleted] === true : false } : {}),
    ...(projectId ? { projectId } : {}),
    ...(sourceOf ? { source: sourceOf } : {}),
    ...(styleLockSourceValue === 'project' || styleLockSourceValue === 'session' || styleLockSourceValue === 'off'
      ? { styleLockSource: styleLockSourceValue }
      : {}),
    ...(generationModels ? { generationModels } : {}),
    ...(generationModels && generationModelsRetired ? { generationModelsRetired } : {}),
    ...(explicitModels ? { explicitModels } : {}),
    ...(brief ? { brief } : {}),
    ...(budget ? { budget } : {}),
    ...(unreadTaskCount > 0 ? { unreadTaskCount } : {}),
    id: String(source[fields.id] ?? ''),
    title: String(source[fields.title] ?? ''),
    createdAt: String(source[fields.created_at] ?? ''),
    updatedAt: String(source[fields.updated_at] ?? ''),
    ...normalizeApproval(schema, source),
  };
}

/** #1452: the session's own picks, null for a domain without one; undefined when the server keeps none per session. */
function sessionPicks(schema: ProductSchema, source: Record<string, unknown>): ChatSession['explicitModels'] {
  const picks = (['image', 'model-3d'] as const).flatMap((domain) => {
    const field = sessionPickField(schema, domain);
    return field ? [[domain, optionalString(source, field) || null] as const] : [];
  });
  return picks.length > 0 ? Object.fromEntries(picks) : undefined;
}

/** #318: only plain string entries of the per-domain model map are kept. */
function sessionModels(value: unknown): Record<string, string> | undefined {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return undefined;
  const models = Object.fromEntries(
    Object.entries(value).filter((entry): entry is [string, string] => typeof entry[1] === 'string' && entry[1] !== ''),
  );
  return Object.keys(models).length > 0 ? models : undefined;
}

function optionalString(
  source: Record<string, unknown>,
  field: string,
): string | undefined {
  const value = source[field];
  return typeof value === 'string' && value !== '' ? value : undefined;
}

function optionalNumber(
  source: Record<string, unknown>,
  field: string,
): number | undefined {
  const value = source[field];
  return typeof value === 'number' && Number.isFinite(value)
    ? value
    : undefined;
}

function decodeEvent(
  schema: ProductSchema,
  value: unknown,
): ChatSemanticEvent | null {
  const source = record(value);
  const fields = schema.chat.stream.event_fields;
  const types = schema.chat.stream.event_types;
  const wireType = source[fields.type];
  // #375: the visible heartbeat only proves the stream is alive (subscribe re-arms its silence
  // timer on every frame); it is not a semantic event and never carries progress.
  if (types.heartbeat && wireType === types.heartbeat) return null;
  // #285: the thinking event carries only the Schema status text.
  if (types.thinking && wireType === types.thinking) {
    return {
      type: 'thinking',
      content: optionalString(source, fields.content) ??
        schema.chat.presentation.status.thinking ?? '',
    };
  }
  switch (wireType) {
    case types.text:
      return {
        type: 'text',
        content: optionalString(source, fields.content) ?? '',
      };
    case types.status:
      return {
        type: 'status',
        content: optionalString(source, fields.content) ?? '',
      };
    case types.progress:
      return {
        type: 'progress',
        percent: optionalNumber(source, fields.percent) ?? 0,
      };
    case types.images:
      return {
        type: 'images',
        taskID: optionalString(source, fields.task_id) ?? '',
        urls: array(source[fields.urls])
          .filter((url): url is string => typeof url === 'string'),
      };
    case types.message_created:
      return {
        type: 'messageCreated',
        messageID: optionalString(source, fields.message_id) ?? '',
      };
    case types.title:
      return {
        type: 'title',
        content: optionalString(source, fields.content) ?? '',
      };
    case types.error:
      return {
        type: 'error',
        content: optionalString(source, fields.content) ??
          optionalString(source, fields.error) ??
          schema.chat.presentation.messages.unknown_error,
      };
    case types.task_registered:
      return {
        type: 'taskRegistered',
        taskID: optionalString(source, fields.task_id) ?? '',
        capability: optionalString(source, fields.capability) ?? '',
        prompt: optionalString(source, fields.prompt),
        model: optionalString(source, fields.ai_model),
        sessionID: optionalString(source, fields.session_id),
        ...(Object.hasOwn(source, 'native_quote') || source.price_mode === 'native'
          ? { nativeQuote: parseNativeQuote(source.native_quote) }
          : { estimatedCredits: optionalNumber(source, fields.estimated_credits) }),
        approvedByPolicy: source[fields.approval_source] === approvalSourcePolicy,
      };
    case types.task_update: {
      const rawResult = record(source[fields.result]);
      const imageURLs = array(rawResult[fields.image_urls])
        .filter((url): url is string => typeof url === 'string');
      return {
        type: 'taskUpdate',
        taskID: optionalString(source, fields.task_id) ?? '',
        finalTaskID: optionalString(source, fields.final_task_id),
        status: optionalString(source, fields.status),
        progress: optionalNumber(source, fields.progress),
        ...(imageURLs.length > 0
          ? { result: { imageURLs } }
          : {}),
        error: optionalString(source, fields.error),
      };
    }
    case types.done:
      return { type: 'done' };
    default:
      return null;
  }
}

export function createChatBrowserClient(
  schema: ProductSchema,
  dependencies: ChatBrowserClientDependencies = {},
): ChatBrowserClient {
  const fetcher = dependencies.fetcher ?? fetch;
  const eventSourceFactory = dependencies.eventSourceFactory ??
    ((url: string) => new EventSource(url));
  const fields = schema.chat.api.fields;
  const responseFields = schema.chat.api.response_fields;
  const requestPromptEnhancement = async (
    prompt: string,
    capability: string,
    model?: string,
    signal?: AbortSignal,
  ): Promise<PromptEnhanceResult & { primary: string }> => {
    const contract = schema.chat.api.prompt_enhance;
    const body: Record<string, unknown> = {
      [contract.prompt_field]: prompt,
      [contract.capability_field]: capability,
    };
    assignIfDefined(body, contract.model_field, model);
    const response = await fetcher(
      schema.runtime.http.legacy_routes.prompt_enhance,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
        signal,
      },
    );
    const payload = await responseObject(response);
    if (!response.ok) {
      const message = payload[contract.error_field];
      throw new ChatBrowserError(
        typeof message === 'string'
          ? message
          : schema.chat.presentation.messages.internal_error,
        response.status,
      );
    }
    const primary = String(payload[contract.result_field] ?? '');
    return {
      primary,
      prompt: String(
        payload[contract.prompt_result_field] ?? primary,
      ),
      negativePrompt: String(
        payload[contract.negative_prompt_result_field] ?? '',
      ),
    };
  };

  return {
    generationCapability(referenceImageCount) {
      const tool = schema.chat.tools[0];
      return referenceImageCount > 0
        ? tool.capability
        : tool.fallback_capability;
    },
    async enhancePrompt(prompt, capability, model, signal) {
      return (
        await requestPromptEnhancement(
          prompt,
          capability,
          model,
          signal,
        )
      ).primary;
    },
    async enhancePromptResult(prompt, capability, model, signal) {
      const result = await requestPromptEnhancement(
        prompt,
        capability,
        model,
        signal,
      );
      return {
        prompt: result.prompt,
        negativePrompt: result.negativePrompt,
      };
    },
    async listSkills(signal) {
      const contract = schema.chat.skills.fields;
      const response = await fetcher(
        schema.runtime.http.routes.chat_skills,
        { signal },
      );
      const payload = await responseObject(response);
      if (!response.ok) {
        const message = payload[contract.error];
        throw new ChatBrowserError(
          typeof message === 'string'
            ? message
            : schema.chat.presentation.messages.internal_error,
          response.status,
        );
      }
      const skills = array(payload[contract.skills]).map((value) => {
        const source = record(value);
        const name = String(source[contract.name] ?? '');
        const nameZH = optionalString(source, contract.name_zh);
        const imageToImageTemplate = optionalString(
          source,
          contract.image_to_image_template,
        );
        const tool = optionalString(source, contract.tool);
        const defaultMessage = optionalString(source, contract.default_message);
        const slug = contract.slug ? optionalString(source, contract.slug) : undefined;
        const description = contract.description ? optionalString(source, contract.description) : undefined;
        const tags = array(source[contract.tags]).filter(
          (tag): tag is string => typeof tag === 'string',
        );
        return {
          id: String(source[contract.id] ?? ''),
          name,
          displayName: nameZH ?? name,
          category: String(source[contract.category] ?? ''),
          recommendedSize: String(
            source[contract.recommended_size] ?? '',
          ),
          thumbnailPath: String(source[contract.thumbnail_path] ?? ''),
          rawImageURL: String(source[contract.raw_image_url] ?? ''),
          prompt: String(source[contract.prompt] ?? ''),
          ...(imageToImageTemplate
            ? { imageToImageTemplate }
            : {}),
          ...(tags.length > 0 ? { tags } : {}),
          ...(slug ? { slug } : {}),
          ...(description
            ? { description, descriptionDerived: contract.description_derived ? source[contract.description_derived] === true : false }
            : {}),
          ...(contract.apply && typeof source[contract.apply] === 'string' ? { apply: source[contract.apply] as string } : {}),
          ...(tool
            ? {
                tool,
                requiresImage: source[contract.requires_image] === true,
                oneShot: source[contract.one_shot] === true,
                ...(defaultMessage ? { defaultMessage } : {}),
              }
            : {}),
        };
      });
      return {
        revision: String(payload[contract.revision] ?? ''),
        skills,
      };
    },
    // An empty title lets the server apply the Schema default and keep the
    // session waiting for its automatic title, whatever the UI locale.
    async branchSession(sessionID, messageID) {
      const response = await fetcher(sessionRoute(schema, schema.runtime.http.routes.chat_session_branch, sessionID), {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ messageId: messageID }),
      });
      const payload = record(await responseValue(response));
      if (!response.ok) {
        const error = payload[responseFields.error];
        const detail = payload.detail;
        throw new ChatBrowserError(typeof detail === 'string' && detail ? detail : typeof error === 'string' ? error : '', response.status, responseRequestId(response, payload));
      }
      const session = normalizeSession(schema, payload.session);
      if (!session.id) throw new ChatBrowserError('', response.status);
      const canvasField = responseFields.branch_canvas_copied;
      const sceneField = responseFields.branch_scene_copied;
      const capturesField = responseFields.branch_captures_copied;
      return {
        session,
        canvasCopied: Boolean(canvasField && payload[canvasField] === true),
        sceneCopied: Boolean(sceneField && payload[sceneField] === true),
        capturesCopied: Boolean(capturesField && payload[capturesField] === true),
      };
    },
    async createSession(title = '', projectID = '') {
      const response = await fetcher(
        schema.runtime.http.legacy_routes.chat_sessions,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            [fields.title]: title,
            ...(projectID && fields.project_id ? { [fields.project_id]: projectID } : {}),
          }),
        },
      );
      const payload = await responseValue(response);
      if (!response.ok) {
        const message = record(payload)[responseFields.error];
        throw new ChatBrowserError(
          typeof message === 'string'
            ? message
            : schema.chat.presentation.messages.internal_error,
          response.status,
        );
      }
      return normalizeSession(schema, payload);
    },
    async renameSession(sessionID, title) {
      const response = await fetcher(
        route(schema.runtime.http.legacy_routes.chat_session, { sessionID }),
        {
          method: 'PATCH',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ [fields.title]: title }),
        },
      );
      const payload = await responseValue(response);
      if (!response.ok) {
        const message = record(payload)[responseFields.error];
        throw new ChatBrowserError(
          typeof message === 'string' ? message : schema.chat.presentation.messages.internal_error,
          response.status,
        );
      }
      return normalizeSession(schema, payload);
    },
    async deleteSession(sessionID) {
      const response = await fetcher(
        route(schema.runtime.http.legacy_routes.chat_session, { sessionID }),
        { method: 'DELETE' },
      );
      if (response.status === 404) return false;
      if (!response.ok) {
        const payload = await responseObject(response);
        const message = payload[responseFields.error];
        throw new ChatBrowserError(
          typeof message === 'string'
            ? message
            : schema.chat.presentation.messages.internal_error,
          response.status,
        );
      }
      return true;
    },
    async listSessions(signal) {
      const response = await fetcher(
        schema.runtime.http.legacy_routes.chat_sessions,
        { signal },
      );
      const payload = await responseValue(response);
      if (!response.ok) {
        const message = record(payload)[responseFields.error];
        throw new ChatBrowserError(
          typeof message === 'string'
            ? message
            : schema.chat.presentation.messages.internal_error,
          response.status,
        );
      }
      return array(payload).map((session) => normalizeSession(schema, session));
    },
    async getSession(sessionID, signal) {
      const response = await fetcher(
        route(schema.runtime.http.legacy_routes.chat_session, { sessionID }),
        { signal },
      );
      const payload = record(await responseValue(response));
      if (!response.ok) {
        const message = payload[responseFields.error];
        const error = new ChatBrowserError(
          typeof message === 'string' ? message : schema.chat.presentation.messages.internal_error,
          response.status, '',
          response.status === 429 ? retryAfterSecondsOf(response) : undefined,
        );
        error.serverAnswered = apiErrorAnswer(response, payload, responseFields.error);
        throw error;
      }
      return normalizeSession(schema, payload);
    },
    async listSessionPage(query, signal) {
      const url = new URL(schema.runtime.http.legacy_routes.chat_sessions, window.location.origin);
      url.searchParams.set('search', query.search);
      url.searchParams.set('limit', String(query.limit));
      if (query.cursor) url.searchParams.set('cursor', query.cursor);
      if (query.excludeSession) url.searchParams.set('exclude_session', query.excludeSession);
      const response = await fetcher(url.pathname + url.search, { signal });
      const payload = record(await responseValue(response));
      if (!response.ok) {
        const message = payload[responseFields.error];
        throw new ChatBrowserError(
          typeof message === 'string' ? message : schema.chat.presentation.messages.internal_error,
          response.status,
        );
      }
      // `total` is an owner-visible fact: a missing or malformed value fails this read instead of
      // showing a made-up zero.
      const total = payload.total;
      if (typeof total !== 'number' || !Number.isSafeInteger(total) || total < 0) {
        throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, response.status);
      }
      return {
        sessions: array(payload.sessions).map((session) => normalizeSession(schema, session)),
        nextCursor: typeof payload.next_cursor === 'string' ? payload.next_cursor : '',
        total,
        unreadSessions: typeof payload.unread_sessions === 'number' && payload.unread_sessions > 0 ? payload.unread_sessions : 0,
      };
    },
    async markSessionViewed(sessionID, options) {
      const template = schema.runtime.http.routes.chat_session_viewed;
      if (!template) return;
      const response = await fetcher(route(template, { sessionID }), { method: 'POST', ...(options?.keepalive ? { keepalive: true } : {}) });
      // A session deleted meanwhile has nothing left to mark.
      if (response.ok || response.status === 404) return;
      throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, response.status);
    },
    async listUnavailableCanvasLayers(sessionID, signal) {
      const response = await fetcher(sessionRoute(schema, schema.runtime.http.routes.chat_session_canvas_unavailable, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return array(record(payload).layer_ids).filter((id): id is string => typeof id === 'string');
    },
    async deleteMessage(sessionID, messageID, lastTurn) {
      const path = route(schema.runtime.http.legacy_routes.chat_message, {
        sessionID,
        messageID,
      });
      const lastTurnField = schema.chat.api.fields.last_turn;
      const query = new URLSearchParams();
      if (lastTurnField && lastTurn && lastTurn.length > 0) {
        for (const id of lastTurn) query.append(lastTurnField, id);
      }
      const encoded = query.toString();
      const response = await fetcher(encoded ? `${path}?${encoded}` : path, { method: 'DELETE' });
      if (response.status === 404) return false;
      if (!response.ok) {
        const payload = await responseObject(response);
        const message = payload[responseFields.error];
        throw new ChatBrowserError(
          typeof message === 'string'
            ? message
            : schema.chat.presentation.messages.internal_error,
          response.status,
        );
      }
      return true;
    },
    async listMessagePage(sessionID, query, signal) {
      const params = new URLSearchParams({ limit: String(query.limit) });
      if (query.before) params.set('before', query.before);
      const response = await fetcher(
        `${route(schema.runtime.http.legacy_routes.chat_messages, { sessionID })}?${params}`,
        { signal },
      );
      const payload = record(await responseValue(response));
      if (!response.ok) {
        const message = payload[responseFields.error];
        throw new ChatBrowserError(
          typeof message === 'string' ? message : schema.chat.presentation.messages.internal_error,
          response.status,
        );
      }
      return {
        messages: array(payload.messages).map((message) => normalizeMessage(schema, message)),
        nextCursor: typeof payload.next_cursor === 'string' ? payload.next_cursor : '',
      };
    },
    async startTurn(sessionID, content, options, signal) {
      const body: Record<string, unknown> = {
        [fields.content]: content,
      };
      assignIfDefined(body, fields.image_urls, options.imageURLs);
      if (fields.style_lock_skipped) assignIfDefined(body, fields.style_lock_skipped, options.styleLockSkipped);
      assignIfDefined(body, fields.aspect_ratio, options.aspectRatio);
      assignIfDefined(body, fields.pose_mode, options.poseMode);
      assignIfDefined(body, fields.ai_model, options.model);
      assignIfDefined(body, fields.creative_domain, options.creativeDomain);
      if (options.domainModels && Object.keys(options.domainModels).length > 0) {
        body[fields.domain_models] = options.domainModels;
      }
      assignIfDefined(body, fields.size, options.size);
      assignIfDefined(body, fields.image_size, options.imageSize);
      assignIfDefined(body, fields.parameters, options.parameters);
      assignIfDefined(
        body,
        fields.reference_image_indices,
        options.referenceImageIndices,
      );
      if (options.attachments && options.attachments.length > 0) {
        body[fields.attachments] = encodeAttachmentClaims(schema, options.attachments);
      }
      if (options.selection && options.selection.length > 0) {
        body[fields.selection] = encodeAttachmentClaims(schema, options.selection);
      }
      if (options.mentions && options.mentions.length > 0) {
        body[fields.mentions] = encodeMentions(schema, options.mentions);
      }
      assignIfDefined(body, fields.input_source, options.inputSource);
      if (options.selectionMask && fields.selection_mask) {
        body[fields.selection_mask] = { maskAssetId: options.selectionMask.maskAssetId };
      }
      if (options.multiview && fields.multiview) {
        body[fields.multiview] = {
          ...(options.multiview.group ? { group: options.multiview.group } : {}),
          model: options.multiview.model,
          views: options.multiview.views.map((view) => ({
            view: view.view, asset_id: view.assetId, ...(view.taskId ? { task_id: view.taskId } : {}),
          })),
        };
      }
      if (options.choiceAnswer && fields.choice_answer) {
        body[fields.choice_answer] = options.choiceAnswer.useDefault
          ? { choice_id: options.choiceAnswer.choiceId, use_default: true }
          : { choice_id: options.choiceAnswer.choiceId, option_id: options.choiceAnswer.optionId ?? '' };
      }
      if (options.skill !== undefined) {
        body[fields.skill] = {
          [fields.skill_id]: options.skill.id,
          [fields.skill_name]: options.skill.name,
        };
      }
      const headers: Record<string, string> = { 'Content-Type': 'application/json' };
      if (options.idempotencyKey) headers['Idempotency-Key'] = options.idempotencyKey;
      const send = () => fetcher(
        route(schema.runtime.http.legacy_routes.chat_messages, { sessionID }),
        { method: 'POST', headers, body: JSON.stringify(body), signal },
      );
      let response: Response;
      try {
        response = await send();
      } catch (error) {
        // #665: no answer arrived, so the server may have started the turn. Only a keyed send is repeated: the key makes
        // the repeat answer that turn instead of starting another.
        if (!options.idempotencyKey || signal?.aborted || (error as Error)?.name === 'AbortError') throw error;
        response = await send();
      }
      const payload = await responseObject(response);
      if (!response.ok) {
        const code = typeof payload.code === 'string' ? payload.code : '';
        const problemError = code === 'attachment_purpose_invalid' || code === 'attachment_purpose_attachment_invalid' ||
          IDEMPOTENCY_REFUSAL_CODES.includes(code);
        const message = problemError ? payload.detail : payload[responseFields.error];
        const failure = new ChatBrowserError(
          typeof message === 'string'
            ? message
            : schema.chat.presentation.messages.internal_error,
          response.status,
          responseRequestId(response, payload),
        );
        // #665: a refusal of the Idempotency-Key is told apart by its code (the caller drops the key and sends anew).
        if (problemError) failure.code = code;
        throw failure;
      }
      return {
        assistantMessageID: String(
          payload[responseFields.message_id] ?? '',
        ),
        sessionID: String(payload[responseFields.session_id] ?? ''),
      };
    },
    async cancelTurn(sessionID, signal) {
      const response = await fetcher(
        route(schema.runtime.http.legacy_routes.chat_turn_cancel, {
          sessionID,
        }),
        { method: 'POST', signal },
      );
      // #665: a refused cancel is an error, not "nothing to cancel": the turn may still run.
      if (!response.ok) {
        throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, response.status, responseRequestId(response));
      }
      const payload = await responseObject(response);
      return payload[fields.turn_canceled] === true;
    },
    async turnBackgroundAvailable(sessionID, signal) {
      const path = schema.runtime.http.legacy_routes.chat_turn_background;
      const member = fields.turn_background_available;
      if (!path || !member) return false;
      try {
        const response = await fetcher(route(path, { sessionID }), { signal });
        if (!response.ok) return false;
        const payload = await responseObject(response);
        return payload[member] === true;
      } catch {
        return false;
      }
    },
    async continueTurnInBackground(sessionID, signal) {
      const path = schema.runtime.http.legacy_routes.chat_turn_background;
      const member = fields.turn_backgrounded;
      if (!path || !member) {
        throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
      }
      const response = await fetcher(route(path, { sessionID }), { method: 'POST', signal });
      const payload = await responseObject(response);
      if (!response.ok || payload[member] !== true) {
        const message = payload[responseFields.error];
        throw new ChatBrowserError(
          typeof message === 'string' ? message : schema.chat.presentation.messages.internal_error,
          response.status,
          responseRequestId(response, payload),
        );
      }
    },
    async getApproval(sessionID, signal) {
      const response = await fetcher(
        route(schema.runtime.http.routes.chat_session_approval, { sessionID }),
        { signal },
      );
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return normalizeApproval(schema, record(payload));
    },
    async setApprovalMode(sessionID, mode) {
      const response = await fetcher(
        route(schema.runtime.http.routes.chat_session_approval, { sessionID }),
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ [fields.approval_mode]: mode }),
        },
      );
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return normalizeApproval(schema, record(payload));
    },
    async getBrief(sessionID, signal) {
      const template = schema.runtime.http.routes.chat_session_brief;
      if (!template) return {};
      const response = await fetcher(sessionRoute(schema, template, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw serverError(schema, response, payload);
      return parseProductionBrief(record(payload)[responseFields.brief ?? fields.brief ?? 'brief']);
    },
    async setBrief(sessionID, brief) {
      const template = schema.runtime.http.routes.chat_session_brief;
      const member = fields.brief;
      if (!template || !member) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
      const response = await fetcher(sessionRoute(schema, template, sessionID), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        // A brief with no member left is cleared; the server stores null as "no brief".
        body: JSON.stringify({ [member]: Object.keys(brief).length > 0 ? brief : null }),
      });
      const payload = await responseValue(response);
      if (!response.ok) throw serverError(schema, response, payload);
      return parseProductionBrief(record(payload)[responseFields.brief ?? member]);
    },
    async setExplicitModel3D(sessionID, model) {
      const member = fields.explicit_model_3d;
      if (!member) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
      const response = await fetcher(
        sessionRoute(schema, schema.runtime.http.routes.chat_session_model3d, sessionID),
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ [member]: model }),
        },
      );
      const payload = await responseValue(response);
      if (!response.ok) throw serverError(schema, response, payload);
      return String(record(payload)[schema.chat.api.response_fields.explicit_model_3d ?? member] ?? '');
    },
    async setExplicitModelImage(sessionID, model) {
      const member = fields.explicit_model_2d;
      if (!member) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
      const response = await fetcher(
        sessionRoute(schema, schema.runtime.http.routes.chat_session_model2d, sessionID),
        {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ [member]: model }),
        },
      );
      const payload = await responseValue(response);
      if (!response.ok) throw serverError(schema, response, payload);
      return String(record(payload)[schema.chat.api.response_fields.explicit_model_2d ?? member] ?? '');
    },
    async getReasoning(sessionID, signal) {
      const response = await fetcher(sessionRoute(schema, schema.runtime.http.routes.chat_session_reasoning, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw serverError(schema, response, payload);
      return reasoningOf(schema, payload);
    },
    async setReasoning(sessionID, level) {
      const member = fields.reasoning_effort;
      if (!member) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
      const response = await fetcher(sessionRoute(schema, schema.runtime.http.routes.chat_session_reasoning, sessionID), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ [member]: level }),
      });
      const payload = await responseValue(response);
      if (!response.ok) throw serverError(schema, response, payload);
      return reasoningOf(schema, payload);
    },
    async getContext(sessionID, signal) {
      const response = await fetcher(sessionRoute(schema, schema.runtime.http.routes.chat_session_context, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw serverError(schema, response, payload);
      return contextOf(schema, payload);
    },
    async getChatModel(sessionID, signal) {
      const response = await fetcher(sessionRoute(schema, schema.runtime.http.routes.chat_session_model, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw serverError(schema, response, payload);
      return chatModelOf(schema, payload);
    },
    async setChatModel(sessionID, model) {
      const member = fields.chat_model;
      if (!member) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
      const response = await fetcher(sessionRoute(schema, schema.runtime.http.routes.chat_session_model, sessionID), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ [member]: model }),
      });
      const payload = await responseValue(response);
      if (!response.ok) throw serverError(schema, response, payload);
      return chatModelOf(schema, payload);
    },
    async compactContext(sessionID) {
      const response = await fetcher(
        sessionRoute(schema, schema.runtime.http.routes.chat_session_context_compaction, sessionID),
        { method: 'POST' },
      );
      const payload = await responseValue(response);
      if (!response.ok) throw serverError(schema, response, payload);
      return contextOf(schema, payload);
    },
    async getNotes(sessionID, signal) {
      const response = await fetcher(notesRoute(schema, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return notesOf(schema, payload);
    },
    async setNotes(sessionID, notes) {
      const response = await fetcher(notesRoute(schema, sessionID), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ [fields.notes]: notes }),
      });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return notesOf(schema, payload);
    },
    async getSelfChecks(sessionID, signal) {
      const response = await fetcher(sessionRoute(schema, schema.runtime.http.routes.chat_session_self_checks, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return parseSelfChecks(schema, payload);
    },
    async getStyleLock(sessionID, signal) {
      const response = await fetcher(styleLockRoute(schema, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw styleLockError(schema, response, payload);
      return styleLockOf(schema, payload);
    },
    async setStyleLock(sessionID, lock) {
      const names = schema.chat.api.style_lock;
      const response = await fetcher(styleLockRoute(schema, sessionID), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          [names.enabled]: lock.enabled,
          [names.text]: lock.text,
          [names.references]: lock.references,
          ...(names.source && lock.source ? { [names.source]: lock.source } : {}),
        }),
      });
      const payload = await responseValue(response);
      if (!response.ok) throw styleLockError(schema, response, payload);
      return styleLockOf(schema, payload);
    },
    async setSessionProject(sessionID, projectID) {
      const template = schema.runtime.http.routes.chat_session_project;
      if (!template) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
      const field = schema.chat.api.fields.project_id ?? 'project_id';
      const response = await fetcher(route(template, { sessionID }), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ [field]: projectID }),
      });
      const payload = await responseValue(response);
      if (!response.ok) throw styleLockError(schema, response, payload);
      const session = normalizeSession(schema, payload);
      if (!session.id) throw new ChatBrowserError('', response.status);
      return session;
    },
    async getPick(sessionID, signal) {
      const response = await fetcher(pickRoute(schema, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return pickOf(schema, payload);
    },
    async setPick(sessionID, claim) {
      const response = await fetcher(pickRoute(schema, sessionID), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(encodeAttachmentClaims(schema, [claim])[0]),
      });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return pickOf(schema, payload);
    },
    async getLineage(sessionID, signal) {
      const response = await fetcher(lineageRoute(schema, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return parseLineage(payload);
    },
    async getLineagePage(sessionID, cursor = '', signal) {
      const query = new URLSearchParams({ cursor });
      const response = await fetcher(`${lineageRoute(schema, sessionID)}?${query}`, { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return parseLineage(payload);
    },
    async listThreeViews(sessionID, signal) {
      const response = await fetcher(threeViewsRoute(schema, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw problemError(schema, payload, response.status);
      return parseThreeViews(payload);
    },
    async advanceThreeView(sessionID, runID, viewKey, action, attempt) {
      const response = await fetcher(threeViewItemRoute(schema, sessionID, runID, viewKey), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action, attempt }),
      });
      const payload = await responseValue(response);
      if (!response.ok) {
        const error = problemError(schema, payload, response.status);
        // 进行中任务已满时服务端回 429 + Retry-After，这次一定没有提交；把等待时间交给调用方排队重提。
        const retryAfter = response.status === 429 ? retryAfterSecondsOf(response) : undefined;
        throw retryAfter === undefined ? error
          : new ChatBrowserError(error.message, error.status, error.requestId, retryAfter);
      }
      const group = parseThreeViewGroup(record(payload).group);
      if (!group) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, response.status);
      return group;
    },
    async replaceThreeView(sessionID, runID, viewKey, assetID) {
      const response = await fetcher(threeViewItemRoute(schema, sessionID, runID, viewKey), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ action: 'replace', asset_id: assetID }),
      });
      const payload = await responseValue(response);
      if (!response.ok) throw problemError(schema, payload, response.status);
      const group = parseThreeViewGroup(record(payload).group);
      if (!group) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, response.status);
      return group;
    },
    async clearPick(sessionID) {
      const response = await fetcher(pickRoute(schema, sessionID), { method: 'DELETE' });
      if (!response.ok) throw approvalError(schema, await responseValue(response), response.status);
    },
    async listPreferences(sessionID, signal) {
      if (!schema.runtime.http.routes.chat_session_preferences) return [];
      const response = await fetcher(preferencesRoute(schema, sessionID), { signal });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return parsePreferences(schema, payload);
    },
    async rejectCandidate(sessionID, claim, reasonPreset, reasonText) {
      const names = schema.chat.api.preference;
      if (!names) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
      const body: Record<string, unknown> = { ...encodeAttachmentClaims(schema, [claim])[0] };
      if (reasonPreset) body[names.reason_preset] = reasonPreset;
      if (reasonText) body[names.reason_text] = reasonText;
      const response = await fetcher(preferencesRoute(schema, sessionID), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return parsePreferences(schema, payload);
    },
    async recordPreferenceSignal(sessionID, signal, claims) {
      const names = schema.chat.api.preference;
      if (!names || claims.length === 0) return [];
      const response = await fetcher(preferencesRoute(schema, sessionID), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          [names.signal]: signal,
          [names.handles]: encodeAttachmentClaims(schema, claims),
        }),
      });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      return parsePreferences(schema, payload);
    },
    async updatePreference(sessionID, preferenceID, edit) {
      const names = schema.chat.api.preference;
      if (!names) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, 0);
      const body: Record<string, unknown> = {};
      if (edit.direction !== undefined) body[names.direction] = edit.direction;
      if (edit.reasonPreset !== undefined) body[names.reason_preset] = edit.reasonPreset;
      if (edit.reasonText !== undefined) body[names.reason_text] = edit.reasonText;
      if (edit.active !== undefined) body[names.active] = edit.active;
      const response = await fetcher(preferenceItemRoute(schema, sessionID, preferenceID), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      const payload = await responseValue(response);
      if (!response.ok) throw approvalError(schema, payload, response.status);
      const preferences = parsePreferences(schema, payload);
      if (preferences.length === 0) throw new ChatBrowserError(schema.chat.presentation.messages.internal_error, response.status);
      return preferences[0];
    },
    async deletePreference(sessionID, preferenceID) {
      const response = await fetcher(preferenceItemRoute(schema, sessionID, preferenceID), { method: 'DELETE' });
      if (!response.ok) throw approvalError(schema, await responseValue(response), response.status);
    },
    subscribe(sessionID, options) {
      const fromID = options.fromID ?? 0;
      const baseURL = route(
        schema.runtime.http.legacy_routes.chat_stream,
        { sessionID },
      );
      const streamURL = (cursor: number): string => {
        const query = new URLSearchParams({ [fields.from_id]: String(cursor) });
        return `${baseURL}?${query.toString()}`;
      };
      const frontend = schema.chat.frontend;
      // #375: silence is only evidence of a stalled stream when the server sends a heartbeat the
      // browser can see. Without the Schema's heartbeat event a long quiet turn (a model thinking
      // past the window) would be taken for a dead connection, so no silence window is armed and
      // only the first-frame timeout and connection errors apply, as before.
      const watchdog = Boolean(schema.chat.stream.event_types.heartbeat);
      let finished = false;
      // #375: the newest event id the stream delivered, and how many reconnects in a row have
      // got no frame since. One timer is armed at a time: the first-frame timeout until the first
      // frame, then the silence window after every frame.
      let lastEventID: number | undefined;
      // #665: without any event id the reconnect starts again from the original cursor and the server replays what was
      // already delivered; that many events of the replay are skipped so no text or picture arrives twice.
      let delivered = 0;
      let replayed = 0;
      let reconnects = 0;
      let timer: ReturnType<typeof setTimeout> | undefined;
      type StreamSource = ReturnType<typeof eventSourceFactory>;
      let source: StreamSource;
      const arm = (milliseconds: number, expired: () => void): void => {
        clearTimeout(timer);
        timer = setTimeout(expired, milliseconds);
      };
      const fail = (): void => {
        if (finished) return;
        finished = true;
        clearTimeout(timer);
        source.close();
        options.onError?.(
          new Error(schema.chat.presentation.messages.sse_interrupted),
        );
      };
      const finish = (): void => {
        if (finished) return;
        finished = true;
        clearTimeout(timer);
        source.close();
        options.onDone?.();
      };
      const open = (cursor: number): StreamSource => {
        const opened = eventSourceFactory(streamURL(cursor));
        opened.onmessage = (message: MessageEvent<string>) => {
          // A source this subscription has already replaced or ended is ignored.
          if (finished || opened !== source) return;
          // Any frame proves the connection is alive, the visible heartbeat included, which
          // decodeEvent drops: re-arm before decoding. The id is the browser's last event id,
          // which keeps its value across frames without an id line.
          reconnects = 0;
          if (watchdog) arm(frontend.stream_silence_milliseconds, reconnect);
          else clearTimeout(timer);
          if (typeof message.lastEventId === 'string' && /^\d+$/.test(message.lastEventId)) {
            const id = Number(message.lastEventId);
            if (Number.isSafeInteger(id)) lastEventID = id;
          }
          let parsed: unknown;
          try {
            parsed = JSON.parse(message.data) as unknown;
          } catch {
            return;
          }
          const event = decodeEvent(schema, parsed);
          if (event === null) return;
          if (replayed > 0) {
            replayed -= 1;
            return;
          }
          delivered += 1;
          options.onEvent(event);
          if (event.type === 'done') finish();
        };
        opened.onerror = () => {
          if (opened === source) fail();
        };
        return opened;
      };
      // #375: a silent stream is closed and opened again from the event after the last one
      // delivered, so nothing is delivered twice. Past the Schema's number of reconnects in a
      // row without any frame it is reported as interrupted, the same as a connection error.
      const reconnect = (): void => {
        if (finished) return;
        if (reconnects >= frontend.stream_reconnect_attempts) {
          fail();
          return;
        }
        reconnects += 1;
        source.close();
        try {
          replayed = lastEventID === undefined ? delivered : 0;
          source = open(lastEventID === undefined ? fromID : lastEventID + 1);
        } catch {
          fail();
          return;
        }
        arm(frontend.stream_silence_milliseconds, reconnect);
      };
      source = open(fromID);
      arm(frontend.connection_timeout_milliseconds, fail);
      return () => {
        if (finished) return;
        finished = true;
        clearTimeout(timer);
        source.close();
      };
    },
  };
}
