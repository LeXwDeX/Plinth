import type { ChatAttachmentClaim, ChatMentionClaim } from '@/lib/chat/attachments';
import type { ChatAttachment, ChatMessage } from '@/store/chat-store';

/**
 * Where a candidate comes from. `history` objects already have a server-assigned handle; the others
 * are referenceable images of the session that have none yet (a picture waiting in the composer, a
 * generated version, a layer on the canvas) and get one when the turn is sent.
 */
export type MentionSource = 'history' | 'upload' | 'version' | 'canvas';

/**
 * Where the `@` list shows a candidate (#560): `canvas` is a picture shown by a visible layer of the session's
 * canvas (and the canvas entry itself); `model` is every 3D model (#1461); `library` is every other picture of the
 * session, including one that was taken off the canvas and a hidden layer.
 */
export type MentionGroup = 'canvas' | 'model' | 'library';

/** The objects of a session an `@` can name: one entry per referenceable image or model. */
export interface MentionCandidate {
  /** The token written into the text: the server handle for history objects, a client token otherwise. */
  handle: string;
  kind: 'image' | 'model';
  taskId?: string;
  assetId?: string;
  captureId?: string;
  url?: string;
  source?: MentionSource;
  /** The name the list shows ("上传的图 1", "2D v3", "图层 2"); history objects show their handle. */
  name?: string;
  /** What a 3D model is, beside its version ("绑骨"). */
  detail?: string;
  /** Other names of the same image, found by typing them (a canvas layer that shows a version). */
  aliases?: string[];
  /** Every source the same image was found in (history first). A hidden layer is a `canvas` source too. */
  sources?: MentionSource[];
  /** The section of the `@` list; `buildMentionCandidates` lists the `canvas` section first. */
  group?: MentionGroup;
  /** 1-based position among the pictures attached to the next message (uploads only). */
  slot?: number;
  /** The whole canvas: the dashed frame rasterised when the turn is sent. It has no IDs of its own. */
  board?: boolean;
}


/**
 * The handles of the session, newest first. A handle exists only because the
 * server gave it to an attachment of a message, so the list never invents one;
 * picking a handle writes the same token the server resolves against the
 * session's own history when the Agent uses it, and an unknown or foreign
 * handle is refused there.
 */
export function mentionCandidates(
  messages: readonly (Pick<ChatMessage, 'attachments'> & Partial<Pick<ChatMessage, 'images'>>)[],
): MentionCandidate[] {
  const seen = new Set<string>();
  const result: MentionCandidate[] = [];
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    const attachments: readonly ChatAttachment[] = messages[index].attachments ?? [];
    for (const attachment of attachments) {
      if (!attachment.handle || seen.has(attachment.handle)) continue;
      seen.add(attachment.handle);
      // A message picture is named by its slot; the attachment itself carries no address for it.
      const slotUrl = attachment.imageSlot ? messages[index].images?.[attachment.imageSlot - 1]?.url : undefined;
      result.push({
        handle: attachment.handle,
        kind: attachment.kind,
        taskId: attachment.taskId,
        assetId: attachment.assetId,
        captureId: attachment.captureId,
        url: attachment.url ?? slotUrl,
        source: 'history',
        sources: ['history'],
      });
    }
  }
  return result;
}

/** An image the next message already carries, in attach order. */
export interface PendingMentionImage {
  url: string;
  name: string;
  claim?: Pick<ChatAttachmentClaim, 'assetId' | 'taskId' | 'captureId'>;
}

/** A generated version with a finished picture. */
export interface VersionMentionImage {
  name: string;
  taskId: string;
  assetId: string;
  url: string;
}

/** A picture layer on the session's canvas. */
export interface LayerMentionImage {
  name: string;
  url: string;
  taskId?: string;
  assetId?: string;
  captureId?: string;
  /** The layer is hidden: it can still be named, but it is not shown on the canvas, so it lists in the library. */
  hidden?: boolean;
}

/** A finished 3D model of the session's version line (its own or one inherited from the session it branched from). */
export interface ModelMention {
  /** The version label ("3D v2"). */
  name: string;
  taskId: string;
  /** Every task of the version: a chat handle of any of them names this model. */
  taskIds: readonly string[];
  detail?: string;
  /** Words the filter also finds the model by (the section's own name). */
  aliases?: readonly string[];
}

export interface MentionSources {
  /** #1461: the models an `@` can name; one the chat already shows keeps its server handle. */
  models?: readonly ModelMention[];
  history: readonly MentionCandidate[];
  uploads: readonly PendingMentionImage[];
  versions: readonly VersionMentionImage[];
  layers: readonly LayerMentionImage[];
}

/** The token of a client-named image: "@" and the name without whitespace. */
export function mentionToken(name: string): string {
  return `@${name.replace(/\s+/g, '')}`;
}

type Identity = { assetId?: string; taskId?: string; captureId?: string; url?: string };

/** What makes two entries the same picture: its platform IDs, or its address when it has none (a pasted data URI has neither). */
export function mentionIdentity(item: Identity): string {
  if (item.captureId) return `capture:${item.captureId}`;
  if (item.assetId) return `asset:${item.taskId ?? ''}/${item.assetId}`;
  // A platform asset address names the same picture as its task and asset IDs.
  const route = item.url ? /\/tasks\/([^/?#]+)\/assets\/([^/?#]+)/.exec(item.url) : null;
  if (route) return `asset:${route[1]}/${route[2]}`;
  // An input asset address (an uploaded picture, a board snapshot) names the asset that has no task (#560: a
  // layer of an uploaded picture carries only its address, the chat's attachment of it only its asset ID).
  const input = item.url && !item.url.startsWith('data:') ? /\/assets\/([^/?#]+)\/?(?:[?#]|$)/.exec(item.url) : null;
  if (input) return `asset:/${input[1]}`;
  if (item.url && !item.url.startsWith('data:')) return `url:${item.url}`;
  return '';
}

/**
 * Every image the `@` can name in this session: the pictures the session already shows (with their
 * server handles), the pictures waiting in the composer, generated versions and canvas layers. One
 * picture is one candidate: when it is found in several places the earliest source keeps it (so a
 * stable server handle wins) and the other names become aliases the filter also matches.
 *
 * #560: the list comes in sections, the pictures a visible canvas layer shows first (`group: 'canvas'`),
 * then the 3D models (`group: 'model'`, #1461), then the rest of the session (`group: 'library'`); each section keeps
 * the order above. Grouping only moves entries: every handle is the one it would have without it.
 */
export function buildMentionCandidates(sources: MentionSources): MentionCandidate[] {
  const result: MentionCandidate[] = [];
  const byIdentity = new Map<string, MentionCandidate>();
  const taken = new Set(sources.history.map((candidate) => candidate.handle));
  // Two different pictures can carry the same name (two uploads of one file name, versions with one
  // label); each still needs its own token, or the server would read both as one repeated mention.
  // `_` ends a token's word, so "@图片" never matches inside "@图片_2".
  const uniqueHandle = (handle: string): string => {
    let unique = handle;
    for (let count = 2; taken.has(unique); count += 1) unique = `${handle}_${count}`;
    taken.add(unique);
    return unique;
  };
  const add = (candidate: MentionCandidate, alias: string | undefined) => {
    const identity = candidate.kind === 'image' ? mentionIdentity(candidate) : '';
    const existing = identity ? byIdentity.get(identity) : undefined;
    if (existing) {
      if (alias && alias !== existing.name) existing.aliases = [...(existing.aliases ?? []), alias];
      for (const source of candidate.sources ?? []) if (!existing.sources?.includes(source)) existing.sources = [...(existing.sources ?? []), source];
      existing.url ??= candidate.url;
      if (candidate.group === 'canvas') existing.group = 'canvas';
      return;
    }
    if (candidate.source !== 'history') candidate = { ...candidate, handle: uniqueHandle(candidate.handle) };
    result.push(candidate);
    if (identity) byIdentity.set(identity, candidate);
  };
  const models = sources.models ?? [];
  const described = (model: ModelMention | undefined): Partial<MentionCandidate> => (model
    ? { name: model.name, ...(model.detail ? { detail: model.detail } : {}), aliases: [...(model.detail ? [model.detail] : []), ...(model.aliases ?? [])] }
    : {});
  for (const candidate of sources.history) {
    const model = candidate.kind === 'model' ? models.find((item) => item.taskIds.includes(candidate.taskId ?? '')) : undefined;
    add({ ...candidate, ...described(model), source: 'history', sources: ['history'], group: candidate.kind === 'model' ? 'model' : 'library' }, undefined);
  }
  // A model made in the processing panel or imported has no chat handle yet: like a version's picture it is
  // written by name and gets its handle from the server when the turn is sent.
  for (const model of models) {
    if (sources.history.some((candidate) => candidate.kind === 'model' && model.taskIds.includes(candidate.taskId ?? ''))) continue;
    add({ handle: mentionToken(model.name), kind: 'model', taskId: model.taskId, ...described(model), source: 'version', sources: ['version'], group: 'model' }, undefined);
  }
  sources.uploads.forEach((item, index) => {
    add({
      handle: mentionToken(item.name), kind: 'image', url: item.url, name: item.name, source: 'upload', sources: ['upload'], group: 'library', slot: index + 1,
      ...item.claim,
    }, item.name);
  });
  for (const item of sources.versions) {
    add({
      handle: mentionToken(item.name), kind: 'image', url: item.url, taskId: item.taskId, assetId: item.assetId, name: item.name,
      source: 'version', sources: ['version'], group: 'library',
    }, item.name);
  }
  for (const item of sources.layers) {
    add({
      handle: mentionToken(item.name), kind: 'image', url: item.url, taskId: item.taskId, assetId: item.assetId, captureId: item.captureId,
      name: item.name, source: 'canvas', sources: ['canvas'], group: item.hidden ? 'library' : 'canvas',
    }, item.name);
  }
  // Each section keeps the order the entries were found in, but the models follow the version line whether or not
  // they have a handle; a model that is not on it comes last.
  const place = (candidate: MentionCandidate) => {
    const index = models.findIndex((model) => model.taskIds.includes(candidate.taskId ?? ''));
    return index < 0 ? models.length : index;
  };
  const of = (group: MentionGroup) => result.filter((candidate) => candidate.group === group);
  return [...of('canvas'), ...of('model').sort((left, right) => place(left) - place(right)), ...of('library')];
}

/**
 * The first entry of the `@` list: the whole canvas (the dashed frame). It is not a picture of the session,
 * so it carries no IDs; writing its token makes the send rasterise the frame like the Agent's current object.
 */
export function boardMentionCandidate(name: string): MentionCandidate {
  return { handle: mentionToken(name), kind: 'image', name, source: 'canvas', sources: ['canvas'], group: 'canvas', board: true };
}

/** The list with the canvas entry first; unchanged when the session has no dashed frame. */
export function withBoardMention(candidates: readonly MentionCandidate[], board: MentionCandidate | null): MentionCandidate[] {
  if (!board) return [...candidates];
  return [board, ...candidates.filter((candidate) => candidate.handle !== board.handle)];
}

/** One section of the `@` list: a run of entries of one group, with each entry's position in the whole list. */
export interface MentionSection<T extends MentionCandidate> {
  /** Absent for entries without a group: those list without a section heading. */
  group?: MentionGroup;
  entries: { candidate: T; index: number }[];
}

/**
 * The list cut where the group changes (#560). The headings are not entries: the positions stay the ones of
 * the flat list, which is what the keyboard moves through.
 */
export function mentionSections<T extends MentionCandidate>(candidates: readonly T[]): MentionSection<T>[] {
  const sections: MentionSection<T>[] = [];
  candidates.forEach((candidate, index) => {
    const last = sections[sections.length - 1];
    if (last && last.group === candidate.group) last.entries.push({ candidate, index });
    else sections.push({ group: candidate.group, entries: [{ candidate, index }] });
  });
  return sections;
}

/** Whether the text names the canvas entry. */
export function mentionsBoard(text: string, candidates: readonly MentionCandidate[]): boolean {
  const board = candidates.find((candidate) => candidate.board);
  return board !== undefined && mentionsToken(text, board.handle);
}

/** The claim that names a candidate to the server (the turn's `selection`); uploads travel as message images instead. */
export function mentionClaim(candidate: MentionCandidate): ChatAttachmentClaim | null {
  // A model is named by its task alone: the server picks the task's main file, as the stage does.
  if (candidate.kind === 'model') return candidate.taskId ? { kind: 'model', taskId: candidate.taskId } : null;
  if (candidate.board) return null;
  const claim: ChatAttachmentClaim = { kind: 'image' };
  if (candidate.captureId) claim.captureId = candidate.captureId;
  if (candidate.taskId) claim.taskId = candidate.taskId;
  if (candidate.assetId) claim.assetId = candidate.assetId;
  if (candidate.url && !candidate.url.startsWith('data:')) claim.url = candidate.url;
  return claim.captureId || claim.assetId || claim.url ? claim : null;
}

function escapeRegExp(text: string): string {
  return text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/** Whether the text names this token as a whole word. */
export function mentionsToken(text: string, token: string): boolean {
  return new RegExp(`(^|[^A-Za-z0-9_])${escapeRegExp(token)}(?![A-Za-z0-9_])`).test(text);
}

/**
 * The turn's mention contract. A history object's token is its server handle and travels as written.
 * Every other picture written in the text is named to the server with a claim: a picture waiting in the
 * message by its position among the message images (`imageSlot`), any other by its platform IDs or
 * address. The server verifies the claim for the owner and session, gives the picture a handle in its
 * usual order and rewrites the token in the stored text; a mention it cannot verify stays plain text.
 */
export function mentionsForTurn(
  text: string,
  candidates: readonly MentionCandidate[],
  picked: readonly MentionCandidate[] = [],
): ChatMentionClaim[] {
  const result: ChatMentionClaim[] = [];
  const claimFor = (candidate: MentionCandidate): ChatAttachmentClaim | null => {
    if (candidate.source === 'upload') return candidate.slot ? { kind: 'image', imageSlot: candidate.slot } : null;
    return mentionClaim(candidate);
  };
  const handled = new Set<string>();
  // A name that was picked from the list keeps meaning the picture it was picked for. The names of layers
  // and waiting uploads are numbered, so removing one renumbers the rest: the picked picture is found again
  // by what it is, and a token whose picture is gone stays plain text rather than naming another picture.
  for (const pick of picked) {
    if (pick.source === 'history' || pick.board || handled.has(pick.handle) || !mentionsToken(text, pick.handle)) continue;
    handled.add(pick.handle);
    const key = mentionKey(pick);
    const current = key ? candidates.find((candidate) => candidate.source !== 'history' && mentionKey(candidate) === key) : undefined;
    // A model's task never changes, so the pick itself says which one it is even when the list no longer has it;
    // the server then tells the Agent that the model cannot be used.
    const claim = current ? claimFor(current) : pick.kind === 'model' ? claimFor(pick) : null;
    if (claim) result.push({ token: pick.handle, claim });
  }
  for (const candidate of candidates) {
    if (candidate.source === 'history' || candidate.board || handled.has(candidate.handle) || !mentionsToken(text, candidate.handle)) continue;
    const claim = claimFor(candidate);
    if (claim) result.push({ token: candidate.handle, claim });
  }
  // A draft written before the model had its handle still names it by version ("@3Dv2").
  for (const candidate of candidates) {
    const token = versionToken(candidate, candidates);
    if (!token || handled.has(token) || !mentionsToken(text, token)) continue;
    handled.add(token);
    const claim = claimFor(candidate);
    if (claim) result.push({ token, claim });
  }
  return result;
}

/** The version name ("@3Dv2") that still means a model once it has a handle; empty when it has none or another entry took the name. */
function versionToken(candidate: MentionCandidate, candidates: readonly MentionCandidate[]): string {
  if (candidate.source !== 'history' || candidate.kind !== 'model' || !candidate.name) return '';
  const token = mentionToken(candidate.name);
  return candidates.some((other) => other.handle === token) ? '' : token;
}

/** What identifies a candidate across renumbering: its picture's identity, or its address (a pasted data URI has no identity). */
function mentionKey(candidate: MentionCandidate): string {
  if (candidate.kind === 'model') return candidate.taskId ? `model:${candidate.taskId}` : '';
  return mentionIdentity(candidate) || (candidate.url ? `src:${candidate.url}` : '');
}

export interface ActiveMention {
  /** Index of the `@` in the text. */
  start: number;
  /** What was typed after it, up to the caret. */
  query: string;
}

const TRIGGER = '@';
const MENTION_WORD = /[A-Za-z0-9_]/;

/**
 * The `@` word the caret is in: `@` starts the text or follows a character other than an ASCII
 * letter, digit or underscore (so an email like `a@b` stays plain text). No whitespace follows it before the caret.
 */
export function activeMention(value: string, caret: number): ActiveMention | null {
  if (caret < 1 || caret > value.length) return null;
  for (let index = caret - 1; index >= 0; index -= 1) {
    const char = value[index];
    if (/\s/.test(char)) return null;
    if (char === TRIGGER) {
      // #149: Chinese is written without a space before @ ("改成@img1"); only an ASCII word character right
      // before it (an e-mail address, "a@b") keeps it plain text. Same rule as mentionsToken and the server.
      if (index > 0 && MENTION_WORD.test(value[index - 1])) return null;
      return { start: index, query: value.slice(index + 1, caret) };
    }
  }
  return null;
}

export function filterMentions(candidates: readonly MentionCandidate[], query: string): MentionCandidate[] {
  const needle = query.trim().toLowerCase();
  if (!needle) return [...candidates];
  const wanted = needle.replace(/^@/, '').replace(/\s+/g, '');
  return candidates.filter((candidate) => [candidate.handle, candidate.name ?? '', ...(candidate.aliases ?? [])]
    .some((name) => name.toLowerCase().replace(/^@/, '').replace(/\s+/g, '').includes(wanted)));
}

/** Replace the `@word` with the picked handle and a space; the caret goes after it. */
export function insertMention(value: string, mention: ActiveMention, caret: number, handle: string): { value: string; caret: number } {
  const before = value.slice(0, mention.start);
  const after = value.slice(caret);
  const inserted = `${handle}${after.startsWith(' ') ? '' : ' '}`;
  return { value: `${before}${inserted}${after}`, caret: before.length + handle.length + 1 };
}

const HANDLE_PATTERN = /(^|[^A-Za-z0-9_])(@(?:img|model|ref)\d+)(?![A-Za-z0-9_])/g;

/** Every handle the text names, in the order written. */
export function typedHandles(text: string): string[] {
  return Array.from(text.matchAll(HANDLE_PATTERN), (match) => match[2]);
}

/**
 * The handle that takes the turn from the selected object: the last handle written in the text when
 * it is not the selected object's own. A written handle is the turn's target and wins over the
 * selection (#557), also when the selected object has no handle of its own (the board, a capture not
 * sent yet): such an object cannot be the one written. Empty when nothing is written or when the
 * text names the selected object. A 3D model that has no handle yet is written by its version name
 * (#1461) and counts like a handle; `currentTaskId` tells whether it is the selected object.
 * A selected 3D model gives way only to another model: a picture written beside it is a reference for
 * the step on that model, not another target (#1462).
 */
export function overridingHandle(
  text: string, currentHandle: string, candidates: readonly MentionCandidate[] = [], currentTaskId = '',
  currentKind: 'image' | 'model' = 'image',
): string {
  const typed = typedHandles(text).filter((handle) => currentKind !== 'model' || handle.startsWith('@model'));
  const models = candidates.flatMap((candidate) => {
    if (candidate.kind !== 'model') return [];
    const token = candidate.source === 'version' ? candidate.handle : versionToken(candidate, candidates);
    return token && mentionsToken(text, token) ? [{ token, candidate }] : [];
  });
  if (currentHandle !== '' && (typed.includes(currentHandle) || models.some(({ candidate }) => candidate.handle === currentHandle))) return '';
  if (currentTaskId !== '' && models.some(({ candidate }) => candidate.taskId === currentTaskId)) return '';
  return typed[typed.length - 1] ?? models[models.length - 1]?.token ?? '';
}
