import { schemaText, type ProductSchema } from '@/lib/product-schema';
import type { LineageGraph, LineageInput, LineageInputSource } from '@/lib/workspace/lineage';
import { handleOfPicture } from '@/lib/workspace/object-handle';
import type { ChatMessage } from '@/store/chat-store';

/**
 * #1214: which pictures a submitted step used, for its result card, the version strip and the details. The server
 * reads them from the step's frozen input with the version chain; this file only words and orders them.
 */

/** Each picture once; a picture taken from the board keeps its mark whichever of its uses carried it. */
export function uniqueInputs(inputs: readonly LineageInput[]): LineageInput[] {
  const byPicture = new Map<string, LineageInput>();
  for (const input of inputs) {
    const key = `${input.taskId}/${input.assetId}`;
    const known = byPicture.get(key);
    if (!known) byPicture.set(key, input);
    else if (input.fromBoard && !known.fromBoard) byPicture.set(key, input);
  }
  return [...byPicture.values()];
}

/** The inputs of every task the loaded chain lists, a running one included. */
export function inputsByTask(graph: LineageGraph | undefined): ReadonlyMap<string, LineageInput[]> {
  const result = new Map<string, LineageInput[]>();
  for (const node of graph?.nodes ?? []) if (node.taskId && node.inputs) result.set(node.taskId, node.inputs);
  return result;
}

type HandleMessages = Parameters<typeof handleOfPicture>[0];

/**
 * The chat handle of an input picture, '' when the loaded messages give it none. An upload is also matched by its
 * asset ID, because a message may hold it under another address of the same asset.
 */
export function handleOfInput(messages: HandleMessages, input: LineageInput): string {
  const exact = handleOfPicture(messages, { url: input.url, ...(input.taskId ? { taskId: input.taskId, assetId: input.assetId } : {}) });
  if (exact || input.taskId) return exact;
  let newest = '';
  for (const message of messages) {
    for (const attachment of (message as Pick<ChatMessage, 'attachments'>).attachments ?? []) {
      if (attachment.kind === 'image' && attachment.assetId === input.assetId && attachment.handle?.trim()) newest = attachment.handle;
    }
  }
  return newest;
}

const SOURCE_TEXT: Record<LineageInputSource, string> = {
  task: 'ui.studio.step_inputs.source.task',
  upload: 'ui.studio.composer.attachment.upload',
  capture: 'ui.studio.panel.details.capture_value',
  crop: 'ui.studio.version.crop',
  unknown: 'ui.studio.step_inputs.source.unknown',
};

/** Where the picture came from: 「来自画板」 for one taken from the board, else what it is. */
export function inputSourceText(schema: ProductSchema, input: Pick<LineageInput, 'source' | 'fromBoard'>): string {
  return schemaText(schema, input.fromBoard ? 'ui.studio.composer.attachment.from_board' : SOURCE_TEXT[input.source]);
}
