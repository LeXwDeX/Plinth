import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

function source(relative: string): string {
  return readFileSync(new URL(relative, import.meta.url), 'utf8');
}

const chat = source('./chat-column.tsx');
const composer = source('./composer.tsx');
const studioStore = source('../../store/studio-store.ts');
const objectActions = source('../../hooks/use-object-actions.ts');

describe('the composer while a turn runs', () => {
  it('stays open: only an upload or a Skill check locks it, and Send remains next to Stop', () => {
    expect(composer).toContain('const disabled = locked;');
    expect(composer).not.toContain('streaming || locked');
    expect(composer).toContain('data-testid="composer-stop"');
    expect(composer).toContain('data-testid="composer-send"');
    expect(chat).toContain('locked={uploading || preparing}');
  });

  it('queues a message sent during a turn, shows it as waiting and can cancel it', () => {
    expect(chat).toContain('const turnRunning = Boolean(useChatStore.getState().streamingBuffers[activeSessionId]);');
    expect(chat).toContain('enqueueTurn(current, sessionId');
    expect(chat).toContain('<QueuedTurns');
    expect(chat).toContain('cancelQueuedTurn(current, activeSessionId, id)');
  });

  it('sends the oldest queued message when the turn ends and puts the text back if it never started', () => {
    expect(chat).toContain('takeQueuedTurn(queue, activeSessionId)');
    expect(chat).toContain("'ui.studio.chat.queued_restored'");
    expect(chat).toContain('restoreAttachments(turn.images, turn.claims)');
  });

  it('waits for the ended turn to release the send lock before sending a queued message, so it is not refused and put back', () => {
    expect(chat).toContain('if (sendPreparation.current.has(activeSessionId)) return;');
    expect(chat).toContain('}).finally(() => setDrainTick((tick) => tick + 1));');
  });

  it('treats only a turn taken from the queue as queued: a stage action or choice answer that fails is not put in the box', () => {
    expect(chat).toContain('const queued = extra?.queued === true;');
    expect(chat).not.toContain('const queued = queuedSelection !== undefined;');
  });

  it('does not queue the same message twice while its turn is still starting, and restores a queued one whose start failed', () => {
    expect(chat).toContain('startingRef.current?.sessionId === sessionId && startingRef.current.text === text) return;');
    // #1334: words sent from the box are still in it or in the stored draft, unless a visit since then hid or overwrote them.
    expect(chat).toMatch(/const lost = !sent && \(starting\.box\s*\? !isCurrentSessionScope\(scope\) && \(useChatStore\.getState\(\)\.activeSessionId === sessionId \|\| !draftHolds\(sessionId, starting\.box\)\)\s*: \(replaced \|\| queued\) && !controller\.signal\.aborted\);/);
  });
});

describe('a late approval', () => {
  it('registers the submitted task at once and falls back to the session task list', () => {
    expect(chat).toMatch(/registerTask\(\{\s*taskId: result\.taskId,/);
    expect(chat).toContain('hydrateSessionTasks');
    expect(chat).toContain('LATE_TASK_HYDRATE_MILLISECONDS');
  });

  it('re-reads the messages when a watched task ends outside a turn, and the session credits whenever tasks change', () => {
    expect(chat).toContain('LATE_RESULT_RELOAD_MILLISECONDS');
    expect(chat).toMatch(/refreshApprovalRef\.current\(\);\s*\}, \[activeSessionId, settledKey, viewsKey\]/);
  });

  it('reads a decided plan again when a watched task ends, at the late result delays (#561)', () => {
    expect(chat).toContain('const budgetFollows = budgetFollowsTasks(schema, sessionBudget);');
    expect(chat).toContain('return followSettledBudget(chatClient, sessionId, {');
    expect(chat).toContain('delays: [0, ...LATE_RESULT_RELOAD_MILLISECONDS],');
    expect(chat).toContain('}, [activeSessionId, budgetFollows, chatClient, settledWatchedKey]);');
  });

  it('resets the card clock whenever the set of cards changes, so a fresh 24-hour card never reads 25 hours', () => {
    expect(chat).toContain("const pendingCardKey = pending.items.map((item) => item.requestId).join('\\n');");
    expect(chat).toMatch(/if \(pendingCardKey === ''\) return;\s*setNow\(Date\.now\(\)\);/);
    expect(chat).toContain('}, [pendingCardKey]);');
  });

  it('shows the server refusal on the card instead of a toast that vanishes', () => {
    expect(chat).toContain('error={decisionError[card.requestId] ?? null}');
    expect(chat).toContain("'ui.studio.approval.card.decide_error'");
  });
});

describe('the extra-credit consent', () => {
  it('is asked on the approval card in the chat, not in a checkbox card before the request is sent', () => {
    expect(objectActions).not.toContain('threeD');
    expect(studioStore).not.toContain('threeD');
    expect(chat).not.toContain('ExtraCreditConsentCard');
    expect(chat).not.toContain('confirmConsent');
    // #691: sent through sendStageRequest, which keeps the request pending until the send is over.
    expect(chat).toContain('send: () => sendRef.current(turnRequest.text, undefined, undefined, undefined, turnRequest.selection, undefined, undefined,');
    // #65: regenerating a turn sent from the three-view card sends its structured request again.
    expect(chat).toContain('payload.multiview ? { multiview: payload.multiview } : undefined');
    expect(chat).toContain('<ApprovalCard');
  });
});

describe('task progress in the chat', () => {
  it('draws progress and failure cards from the tracked tasks', () => {
    expect(chat).toContain('<TaskStatusCards part="failed" />');
    expect(chat).toContain('<TaskStatusCards part="running" />');
  });

  // #546 (replacing #244's float): the running tasks are part of the conversation, under the newest reply.
  it('draws the running tasks inside the message list, after the newest reply, never in a floating layer', () => {
    const messagesEnd = chat.indexOf('<div ref={messagesEndRef} />');
    const loose = chat.indexOf('{!progressMessageId && runningTaskCount > 0 ? <TaskStatusCards part="running" /> : null}');
    expect(loose).toBeGreaterThan(-1);
    expect(loose).toBeLessThan(messagesEnd);
    expect(chat).toContain('taskProgress={item.message.id === progressMessageId ? runningTaskBlock : undefined}');
    expect(chat).toContain('const runningTaskBlock = useMemo(() => <TaskStatusCards part="running" />, []);');
    expect(chat).not.toContain('chat-task-float');
    expect(chat).not.toContain('floatingHeight');
    // One expression of progress at a time: the "generating" bubble gives way to the task block.
    expect(chat).toContain('statusBubbleShown(isStreaming, statusText, runningTaskCount)');
  });
});
