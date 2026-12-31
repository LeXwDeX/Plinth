import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

function source(relative: string): string {
  return readFileSync(new URL(relative, import.meta.url), 'utf8');
}

const agentDialog = source('./chat-column.tsx');
const composer = source('./composer.tsx');
const chatMessage = source('../../components/chat/chat-message.tsx');

describe('workspace chat message wiring', () => {
  it('shows the active session Harness summary before the input while retaining the model, Skill and parameter pickers behind the gear (#405)', () => {
    expect(composer).toContain('const activeSessionId = useChatStore((state) => state.activeSessionId);');
    expect(composer).toContain('<HarnessSummary sessionId={activeSessionId} />');
    expect(composer.indexOf('<HarnessSummary')).toBeLessThan(composer.indexOf('<textarea'));
    // #103: the Agent scope picker is gone; every session runs in auto mode.
    expect(composer).not.toContain('AgentScopePicker');
    // #405: the box carries one gear after the send button, and the pickers are the tabs of the dialog behind it.
    expect(composer).toContain('<ComposerSettings skill={skill} params={params} locked={disabled} />');
    expect(composer.indexOf('data-testid="composer-send"')).toBeLessThan(composer.indexOf('<ComposerSettings'));
    for (const picker of ['<ModelPicker', '<ParamsPopover', '<SkillPicker', '<ChatModelPicker']) expect(composer).not.toContain(picker);
    const settings = readFileSync(new URL('./composer-settings.tsx', import.meta.url), 'utf8');
    expect(settings).toContain('<ModelPicker image={image} model={model3d} />');
    expect(settings).toContain('<ParamsPanel {...params} disabled={locked} />');
    expect(settings).toContain('<SkillPicker {...skill} onSwitchModel={(id) => image.section.onPick(id)} />');
    expect(settings).toContain('<ChatModelPicker settings={chat} />');
  });

  it('keeps the picked Skill with a queued message, a message put back and a branch, and says why a send stopped (#1447)', () => {
    expect(agentDialog).toContain('sendSkillId(extra, sessionSkillId(skillBySession, activeSessionId))');
    expect(agentDialog).toMatch(/enqueueTurn\(current, sessionId, \{[\s\S]{0,900}?skillId: turnSkillId,/);
    expect(agentDialog).toContain('...(turn.skillId !== undefined ? { skillId: turn.skillId } : {})');
    expect(agentDialog).toMatch(/inherit: \(branch\) => \{[^\n]*selectSkill\(branch\.id, picked\);/);
    expect(agentDialog).toMatch(/skillUnavailableReason\(schema, selectedSkill, current\)[\s\S]{0,400}?openComposerSettings\('skills'\)/);
  });

  it('holds a queued message while the Skill catalog is read, then lets the server decide (#1447)', () => {
    const drain = agentDialog.slice(agentDialog.indexOf('const { turn } = takeQueuedTurn('));
    const wait = drain.indexOf('if (waitsForSkillCatalog(turn, selectedSkillId, skillCatalog.loading)) return;');
    expect(wait).toBeGreaterThan(0);
    // Before the claim, and run again once the read ends.
    expect(wait).toBeLessThan(drain.indexOf('.claim(sessionId, turn.id)'));
    expect(drain).toMatch(/putBack, uploading, selectedSkillId, skillCatalog\.loading\]\);/);
    expect(agentDialog).toContain('sentSkill = skillToSend(skillId, selectedSkill, current.skills, queuedSkill === true);');
    expect(agentDialog).toContain('...(sentSkill ? { skill: sentSkill } : {}),');
  });

  it('refreshes after editing a personal Skill without changing the selection (#152)', () => {
    const start = agentDialog.indexOf('onUpdated: () => {');
    const block = agentDialog.slice(start, start + 240);
    expect(start).toBeGreaterThan(0);
    expect(block).toContain('setSkillRefreshVersion((version) => version + 1);');
    expect(block).not.toContain('selectSkill');
  });

  it('takes the size of a new Skill from the creation result, as picking one in the list does (#1099)', () => {
    const start = agentDialog.indexOf('onCreated: (skill) => {');
    expect(start).toBeGreaterThan(0);
    const created = agentDialog.slice(start, agentDialog.indexOf('onUpdated: () => {', start));
    expect(created).toContain('selectSkill(activeSessionId, skill.id);');
    expect(created).toContain('applySkillSize(generation.nextTurn, skill.recommended_size);');
    // The list has not been read again when the Skill is created, so it cannot be looked up there.
    expect(created).not.toContain('skillCatalog');
    const selected = agentDialog.slice(agentDialog.indexOf('onSelect: (id) => {'), agentDialog.indexOf('onDeleted: (id) => {'));
    expect(selected).toContain('applySkillSize(generation.nextTurn, chosen.recommendedSize);');
  });

  it('opens the style lock through the panel store instead of reaching into the DOM (#180)', () => {
    expect(agentDialog).toContain('useStudioStore.getState().requestStyleLock();');
    expect(agentDialog).not.toContain("document.querySelector<HTMLElement>('[data-testid=\"style-lock-panel\"]')");
  });

  it('sends no Agent turn while the deployment has no Agent settings (#253)', () => {
    // Stage actions and queued turns go through send() too, not only the composer button.
    expect(agentDialog).toMatch(/const send = useCallback\([\s\S]*?if \(agentUnavailableReason\(schema\) !== null\) return;/);
    expect(composer).toContain('disabled={!canSend || locked || agentUnavailable !== null}');
  });

  it('uploads data-address pictures as input assets before a turn is sent or queued (#292)', () => {
    const send = agentDialog.slice(agentDialog.indexOf('const send = useCallback('), agentDialog.indexOf('const sendRef = useRef(send);'));
    const upload = send.indexOf('await uploadInlineImages(images, claims, {');
    expect(upload).toBeGreaterThan(0);
    // Every path that hands the pictures on comes after the upload: the queue, the streaming echo and the request.
    expect(upload).toBeLessThan(send.indexOf('if (turnRunning) {'));
    expect(upload).toBeLessThan(send.indexOf('setQueue((current) => enqueueTurn('));
    expect(upload).toBeLessThan(send.indexOf('initStreaming(sessionId, {'));
    expect(upload).toBeLessThan(send.indexOf('await sendUnderKey(uncertainSends, {'));
    expect(send).toContain('uploadWorkspaceInputAssetResult(schema, picture, inlineImageFilename(schema, picture))');
    expect(send).toContain('maximumBytes: schema.runtime.input_assets.upload_max_bytes');
    // A failure sends nothing and says why (with the request ID), like the board snapshot.
    expect(send).toMatch(/catch \(error\) \{\s*const message = reportInlineImageFailure\(schema, error\);\s*if \(isCurrentSessionScope\(scope\)\) toast\.error\(message\);\s*return;/);
    // Only the raster types the transcript can show and the asset upload takes are attached.
    expect(agentDialog).toContain("if (!safePreviewURL(picture)) throw new ImageUploadError('unsupported');");
  });

  it('stops text selection while the chat column is being resized, and turns it back on after', () => {
    expect(agentDialog).toMatch(/onPointerDown=\{\(event\) => \{[\s\S]*?event\.preventDefault\(\);[\s\S]*?setPageSelectable\(false\);/);
    expect(agentDialog).toContain("const value = selectable ? '' : 'none';");
    expect(agentDialog).toContain("onPointerUp={endDrag}");
    expect(agentDialog).toContain("onPointerCancel={endDrag}");
    expect(agentDialog).toContain("document.body.style.userSelect = value;");
    // Safari only honours the prefixed property.
    expect(agentDialog).toContain("document.body.style.setProperty('-webkit-user-select', value);");
  });

  it('gives every persisted message its image, copy-to-input and delete affordances', () => {
    // 这三个回调曾经定义在 ChatMessage 上却没有调用方：图片点击、复制到输入框、删除
    // 都在界面上不可达，而 Schema 早已备好对应文案。
    expect(agentDialog).toContain('onImageClick={openImageDetail}');
    expect(agentDialog).toContain('onCopyToInput={item.message.isPending || editable?.userId === item.message.id ? undefined : copyToInput}');
    expect(agentDialog).toContain('onDelete={item.message.isPending ? undefined');
  });

  it('sends the models chosen in the other domains and never narrows tools to the tab in view', () => {
    expect(agentDialog).toContain('domainModels: otherDomainModels');
    // The split itself (stage domain as `model`, the others as domain models) is turnModels, tested on its own.
    expect(agentDialog).toMatch(/domainModels: otherDomainModels \} = turnModels\(domain, workspace\.modelByDomain\)/);
  });

  it('has no one-turn model channel left (#1083): requestTurn, the queue and the send path carry no models', () => {
    expect(agentDialog).not.toContain('oneTurnModels');
    expect(agentDialog).not.toContain('extra?.domainModels');
    expect(agentDialog).not.toContain('turn.domainModels');
    expect(agentDialog).not.toContain('turnRequest.models');
    expect(readFileSync(new URL('../../store/studio-store.ts', import.meta.url), 'utf8')).not.toMatch(/models\??: Record<string, string>/);
    expect(readFileSync(new URL('../../lib/chat/send-queue.ts', import.meta.url), 'utf8')).not.toContain('domainModels');
  });

  it('opens chat pictures in the shared result detail instead of a private lightbox', () => {
    expect(agentDialog).not.toContain('ImageLightbox');
    expect(agentDialog).not.toContain('state.openLightbox');
    expect(agentDialog).toContain('state.openResultDetail');
  });

  it('regenerates from the original text and images instead of the current attachments', () => {
    expect(agentDialog).toContain('const payload = turnPayload(regenerate.user);');
    expect(agentDialog).toMatch(/void send\(payload\.text, payload\.images, payload\.claims, regenerate\.deleteIds, undefined, undefined, undefined,\s+payload\.multiview \? \{ multiview: payload\.multiview \} : undefined\);/);
  });

  it('restores the server message list when deletion fails', () => {
    expect(agentDialog).toMatch(
      /setMessages\(sessionId, restoreRemovedMessage\([\s\S]{0,200}ui\.chat\.toast\.delete_message_retry/,
    );
  });

  // #665: the stop, stage-request and stream-error behaviour is tested in src/lib/chat/turn-signals.test.ts, the
  // coalesced reads in src/lib/chat/coalesce.test.ts.

  it('keeps chat surfaces on the design tokens', () => {
    const hardcoded = chatMessage.match(
      /(?:bg|text|border|ring|from|to|via)-(?:indigo|zinc|red|blue|green|amber|gray|slate|neutral|stone|sky|violet|purple|pink|rose|yellow|orange)-?\d*/g,
    );
    expect(hardcoded ?? []).toEqual([]);
  });
});

// #665: the queue's drain across tabs is tested on its steps (nextDrainStep, holdsToRelease, the read gate and the
// pruning in src/lib/chat/send-queue.test.ts), the per-session holds and turn lock in
// src/store/send-queue-store-665.test.ts, and the read numbering in src/lib/chat/session-recovery.test.ts.
describe('the queue drain releases an idle hold after a claim fails (#665)', () => {
  it('bumps drainTick on a failed claim, and the hold release runs on drainTick', () => {
    const failed = agentDialog.indexOf("if (!(await useSendQueueStore.getState().claim(sessionId, turn.id))) {");
    expect(failed).toBeGreaterThan(0);
    const branch = agentDialog.slice(failed, agentDialog.indexOf('return;', failed));
    expect(branch).toContain('drainingRef.current = null;');
    expect(branch).toContain('setDrainTick((tick) => tick + 1);');
    const release = agentDialog.indexOf('holdsToRelease(store.heldSessions()');
    expect(release).toBeGreaterThan(failed);
    const dependencies = agentDialog.slice(agentDialog.indexOf('}, [', release), agentDialog.indexOf(']);', release));
    expect(dependencies).toContain('drainTick');
  });
});

describe('plan reload and explicit 3D lock wiring (#103)', () => {
  it('re-reads the session after a plan decision, retries, and offers a reload instead of a stale card', () => {
    expect(agentDialog).toContain('reloadSessionBudget(chatClient, sessionId)');
    expect(agentDialog).not.toContain('chatClient.getSession(sessionId).catch(() => null)');
    expect(agentDialog).toContain('ui.studio.plan.reload_failed');
    expect(agentDialog).toContain('<PlanReloadNotice');
    // #120: the waiting and shown checks are the Schema roles of the plan state, not state ids.
    expect(agentDialog).toContain('const budgetAwaiting = budgetAwaitsDecision(schema, sessionBudget);');
    expect(agentDialog).toContain('const budgetShown = budgetIsShown(schema, sessionBudget);');
    expect(agentDialog).toContain('planReloadError || budgetAwaiting');
    // #134: the turn the server starts for an approved plan is followed by re-running the session recovery.
    const decidePlan = agentDialog.slice(agentDialog.indexOf('const decidePlan = useCallback('), agentDialog.indexOf('// #321:', agentDialog.indexOf('const decidePlan = useCallback(')));
    expect(decidePlan).toMatch(/if \(result\.turnMessageId &&[\s\S]{0,120}\{\s*setServerTurnTick\(\(tick\) => tick \+ 1\);/);
    // The effect that runs the session recovery lists serverTurnTick among its dependencies, so a tick re-runs it,
    // however much else the effect grows to hold.
    const recovery = agentDialog.indexOf('recoverChatSession({');
    const effectStart = agentDialog.lastIndexOf('useEffect(() => {', recovery);
    const dependencies = agentDialog.indexOf('}, [', recovery);
    expect(recovery).toBeGreaterThan(0);
    expect(agentDialog.indexOf('useEffect(', effectStart + 1)).toBeGreaterThan(dependencies);
    const dependencyList = agentDialog.slice(dependencies + 4, agentDialog.indexOf(']);', dependencies));
    expect(dependencyList.split(',').map((name) => name.trim())).toContain('serverTurnTick');
    expect(agentDialog).not.toMatch(/sessionBudget\??\.state/);
    expect(agentDialog).toContain('onReload={reloadPlans}');
  });

  it('refuses a duplicate plan or step decision while the first one is in flight', () => {
    // #503: the claim and its release both come from `InFlightGuard.run`, never by hand.
    expect(agentDialog).toMatch(/const decidePlan = useCallback\([\s\S]{0,200}deciding\.current\.run\(budgetId, /);
    expect(agentDialog).toMatch(/const decideDetached = useCallback\([\s\S]{0,400}deciding\.current\.run\(requestId, /);
    expect(agentDialog).toMatch(/const continuePlan = useCallback\([\s\S]{0,200}continuePlanOnce\(deciding\.current, /);
    expect(agentDialog).not.toMatch(/deciding\.current\.(?:begin|end)\(/);
  });

  it('waits for the explicit 3D lock before the turn starts and sends nothing when it fails', () => {
    const send = agentDialog.slice(agentDialog.indexOf('const send = useCallback('), agentDialog.indexOf('const sendRef = useRef(send);'));
    const flush = send.indexOf('await flushExplicitModel3D(sessionId, explicitModelWrite(chatClient, \'model-3d\'));');
    expect(flush).toBeGreaterThan(0);
    expect(flush).toBeLessThan(send.indexOf('initStreaming(sessionId, {'));
    expect(flush).toBeLessThan(send.indexOf('await sendUnderKey(uncertainSends, {'));
    // The draft is spent only after the server took the turn; a failed lock returns first.
    expect(flush).toBeLessThan(send.indexOf('} else if (!queued) {'));
    expect(send).toMatch(/catch \{\s*if \(isCurrentSessionScope\(scope\)\) toast\.error\(schemaText\(schema, 'ui\.studio\.picker\.lock_failed'\)\);\s*return;/);
  });
});

describe('candidate pick wiring', () => {
  it('connects the carousel pick to the server-side session pick', () => {
    expect(agentDialog).toContain('useSessionPick(chatClient, activeSessionId)');
    expect(agentDialog).toContain('pick={sessionPick.pick}');
    // #291: one stable callback for every message, so the memoized messages are not redrawn by each chunk.
    expect(agentDialog).toContain('onPick={pickCandidate}');
    expect(agentDialog).toMatch(/const pickCandidate = useCallback\(async \(claim: ChatAttachmentClaim\) => \{[\s\S]{0,120}chooseCandidate\(claim\)/);
    expect(source('../chat/result-card.tsx')).toContain("schemaText(schema, 'ui.chat.image.pick')");
  });
});

describe('regenerate and edit-and-resend wiring', () => {
  it('offers them only on the last exchange and sends through the one turn path', () => {
    expect(agentDialog).toContain('onRegenerate={regenerate?.assistantId === item.message.id ? regenerateReply : undefined}');
    expect(agentDialog).toContain('onEdit={editable?.userId === item.message.id ? editLastMessage : undefined}');
    expect(agentDialog).toMatch(/void send\(payload\.text, payload\.images, payload\.claims, regenerate\.deleteIds, undefined, undefined, undefined,\s+payload\.multiview \? \{ multiview: payload\.multiview \} : undefined\);/);
    expect(agentDialog).toContain('onSend={(onAccepted) => {');
    expect(agentDialog).toContain('void send(input, undefined, undefined, editing?.deleteIds, undefined, undefined, undefined,');
    expect(agentDialog).toContain('onSent: () => { if (useChatStore.getState().activeSessionId === session) onAccepted(); }');
  });

  it('replaces the old round only after validation and keeps the text if the new turn never starts', () => {
    // Deletion sits after the model/skill checks and before the streaming placeholder.
    // #645: each deletion names the messages of the turn still to delete, so a stale page is refused (409).
    expect(agentDialog).toMatch(/for \(const \[index, id\] of replaceIds\.entries\(\)\) \{\s*await chatClient\.deleteMessage\(sessionId, id, replaceIds\.slice\(index\)\);/);
    expect(agentDialog).toMatch(/ui\.chat\.toast\.turn_replace_failed/);
    expect(agentDialog).toMatch(/restoreAttachments\(images, claims\)/);
    expect(chatMessage).toContain("'ui.chat.message.regenerate'");
    expect(chatMessage).toContain("'ui.chat.message.edit_resend'");
  });
});

describe('composer and approvals wiring', () => {
  it('does not send on the Enter that confirms an input-method candidate', () => {
    expect(composer).toContain('event.nativeEvent.isComposing');
    expect(composer).toContain('event.keyCode === 229');
    expect(composer).toMatch(/event\.shiftKey\) return;/);
  });

  it('shows approvals as cards in the conversation and never as a blocking dialog', () => {
    expect(agentDialog).toContain('<ApprovalCard');
    expect(agentDialog).toContain('cardFromPending');
    expect(agentDialog).not.toContain('ConsentDialog');
  });

  it('turns an expired approval into a prefilled composer instead of a silent re-request', () => {
    expect(agentDialog).toContain('prefillComposer(formatSchemaText(schemaText(schema, \'ui.studio.approval.card.rerequest_prefill\')');
  });
});

describe('the expanded editor closes once the send is accepted (#188)', () => {
  it('exposes one acceptance callback from the composer and uses it at all three send entrances', () => {
    expect(composer).toContain('onSend: (onAccepted: () => void) => void;');
    expect(composer).toContain('const submit = () => onSend(() => setExpanded(false));');
    expect(composer.match(/onClick=\{submit\}/g)).toHaveLength(2);
    // Handing `onSend` straight to a click would pass the MouseEvent as the acceptance callback.
    expect(composer).not.toContain('onClick={onSend}');
    expect(composer).toMatch(/event\.preventDefault\(\);\s*if \(agentUnavailable \|\| disabled\) return;\s*submit\(\);/);
  });

  it('passes the callback to send as extra.onSent and treats a queued turn as accepted', () => {
    expect(agentDialog).toContain('const session = activeSessionId;');
    expect(agentDialog).toContain('onSent: () => { if (useChatStore.getState().activeSessionId === session) onAccepted(); }');
    const send = agentDialog.slice(agentDialog.indexOf('const send = useCallback('), agentDialog.indexOf('const sendRef = useRef(send);'));
    // The server taking the turn is acceptance.
    expect(send).toMatch(/sent = true;\s*extra\?\.onSent\?\.\(\);/);
    const queued = send.slice(send.indexOf('if (turnRunning) {'), send.indexOf('const skillId = turnSkillId'));
    // The queue spends the box and the draft before it reports acceptance; a refused or failed send never does.
    expect(queued.indexOf('clearDraft(sessionId)')).toBeGreaterThan(0);
    // Only the words that were sent leave the box: a draft restored while the send or a queued turn was on its way stays (#1331).
    const spend = "setInput((current) => (current === content ? '' : current));";
    expect(send.split(spend)).toHaveLength(3);
    expect(send).not.toContain("setInput('')");
    expect(queued.indexOf(spend)).toBeGreaterThan(0);
    expect(queued.indexOf('extra?.onSent?.()')).toBeGreaterThan(queued.indexOf(spend));
    expect(queued.indexOf('extra?.onSent?.()')).toBeLessThan(queued.lastIndexOf('return;'));
  });

  it('spends only the pictures that went out, and a message from the queue leaves the box alone (#1334)', () => {
    const send = agentDialog.slice(agentDialog.indexOf('const send = useCallback('), agentDialog.indexOf('const sendRef = useRef(send);'));
    expect(send).not.toContain('setAttachedImages([])');
    expect(send.split('setAttachedImages((current) => current.filter((url) => !sentPictures.includes(url)));')).toHaveLength(3);
    const accepted = send.slice(send.indexOf('sent = true;'), send.indexOf('followed = await followTurnStream('));
    const box = accepted.indexOf('} else if (!queued) {');
    expect(box).toBeGreaterThan(0);
    for (const spent of ['forgetAttachmentSources(images)', 'draftEpoch.current += 1', 'spendDraft(sessionId, content, sentPictures)', 'setInput(', 'setAttachedImages(', 'setCanvasReference(null)']) {
      expect(accepted.indexOf(spent)).toBeGreaterThan(box);
    }
  });

  it('replaces the box only through the hook that offers the draft back (#1334)', () => {
    const edit = agentDialog.slice(agentDialog.indexOf('const editLastMessage = useCallback('), agentDialog.indexOf('const cancelEditing = useCallback('));
    expect(edit.split('replaceDraft({ text: message.content, images: editAttachments(message) });')).toHaveLength(3);
    expect(edit).not.toMatch(/setInput\(|setAttachedImages\(/);
  });

  it('says a queued message was put back only when it was (#1334)', () => {
    const drain = agentDialog.slice(agentDialog.indexOf('const sendRef = useRef(send);'));
    // #1441: whether it went out is judged by this very send (sendAndSettle), not by a count the whole page shares. A
    // message that waits in the queue again is taken too: put back as well, it would be sent twice.
    expect(drain).toMatch(/await sendAndSettle\(\(onTaken\) => sendRef\.current\([^\n]*queued: true, onTaken,[^\n]*\(taken\) => \{\s*drainingRef\.current = null;\s*if \(!taken\) \{\s*const back = putBack\(/);
    expect(agentDialog.split('extra?.onTaken?.();')).toHaveLength(3);
    expect(agentDialog).toMatch(/extra\?\.onTaken\?\.\(\);\s*const starting = /);
    expect(agentDialog.slice(agentDialog.indexOf('setQueue((current) => enqueueTurn('), agentDialog.indexOf('const skillId = turnSkillId'))).toContain('extra?.onTaken?.();');
    // Waiting again it keeps its own style lock exemption and leaves the box alone.
    expect(agentDialog).toContain('...((extra?.queued ? extra.styleLockSkipped : styleLockSkipped) ? { styleLockSkipped: true } : {}),');
    expect(agentDialog).toMatch(/extra\?\.onTaken\?\.\(\);\s*\/\/[^\n]*\s*if \(extra\?\.queued\) return;\s*useWorkspaceStore/);
    expect(drain).toMatch(/const back = putBack\(sessionId, \{ text: turn\.text, images: restoreAttachments\(turn\.images, turn\.claims\), \.\.\.\(turn\.skillId \? \{ skillId: turn\.skillId \} : \{\}\) \}\);/);
    expect(drain).toContain("if (back) toast.error(schemaText(schema, 'ui.studio.chat.queued_restored'));");
    expect(agentDialog).toContain('const held = lost && !putBack(sessionId, { text: content, images: restoreAttachments(images, claims), ...(queuedSkill && turnSkillId ? { skillId: turnSkillId } : {}) });');
    expect(agentDialog).toContain('onSkill: restoreSkill,');
    expect(agentDialog).toContain("if (!held) toast.info(schemaText(schema, 'ui.studio.chat.queued_other_tab'));");
    expect(agentDialog).toContain('} else if (!held || !queued) {');
  });
});

describe('the conversation is read a page at a time', () => {
  const column = readFileSync(new URL('./chat-column.tsx', import.meta.url), 'utf8');

  it('reads only the newest page on every refresh and merges it with earlier pages already shown', () => {
    expect(column).not.toContain('listMessages(');
    expect(column).toContain('const messagePageSize = schema.runtime.frontend.chat_message_page_size;');
    expect(column.match(/listMessagePage\(sessionId, \{ limit: messagePageSize \}\)/g)).toHaveLength(6);
    expect(column).toContain('pageSize: messagePageSize,');
    expect(column).not.toMatch(/setMessages\(sessionId, (data|await)/);
  });

  it('offers earlier messages at the top and keeps the reader where they were', () => {
    expect(column).toContain('data-testid="chat-load-earlier"');
    expect(column).toContain('{ before: olderCursor, limit: messagePageSize }');
    expect(column).toContain('applyOlderMessagePage(sessionId, page);');
    expect(column).toContain('container.scrollTop = container.scrollHeight - keepDistanceFromEnd.current;');
    // Following the newest message keys on its id, so a page put in front does not count as new content.
    expect(column).toMatch(/changeKey: \[\s*lastDisplayed\?\.id \?\? '', threeViews\.length/);
  });

  it('pins status changes without animating them, and follows the task block in the list (#177, #546)', () => {
    const keys = column.match(/changeKey: \[[^;]*?\]\.join/)?.[0] ?? '';
    expect(keys).not.toContain('statusText');
    // Streamed text grows the last message without a new id; the end follows it instead of catching up once.
    expect(keys).toContain('streamBuf?.textContent.length ?? 0');
    expect(keys).toContain('streamBuf?.images.length ?? 0');
    expect(column).toContain('pinKey: statusText,');
    // #546: no floating task cards any more; the task block is in the list and a task starting or ending moves the end.
    expect(column).not.toContain('floatingHeight');
    expect(keys).toContain('runningTaskCount');
  });

  it('swaps the stored turn in before ending the live buffer (#177)', () => {
    // Clearing the buffer first dropped the whole turn for a frame: the list shrank and the view jumped.
    expect(column).toContain('let settled = false;');
    // #665: the settle names its turn; a later turn's buffer is not touched by it.
    expect(column).toContain('if (!settleStreaming(sessionId, page, turn)) return;');
    expect(column).toContain('finishStreaming(sessionId, turn);');
    expect(column).toContain('STREAM_SETTLE_FALLBACK_MILLISECONDS');
    const settle = column.slice(column.indexOf('let settled = false;'), column.indexOf('void refreshApproval();', column.indexOf('let settled = false;')));
    expect(settle).not.toContain('finishStreaming(sessionId, turn);\n            chatClient');
  });

  it('routes every stream event through the one status slot and marks the thinking status (#285)', () => {
    expect(agentDialog).toContain('const next = nextStreamStatus(schema, current, event);');
    expect(agentDialog).toContain('updateStreamGenState(sessionId, next.statusText, next.progress, next.thinking);');
    expect(agentDialog).toContain('thinking={streamBuf?.genState?.thinking === true}');
    expect(chatMessage).toContain('data-testid="chat-status-bubble"');
    expect(chatMessage).toContain("data-thinking={thinking ? 'true' : undefined}");
  });

  it('sends every turn under an Idempotency-Key that a repeat of an unanswered send reuses (#665)', () => {
    expect(agentDialog).toContain("signature: sendSignature(sessionId, text, turnOptions, { locale, ...(queuedId ? { queuedId } : {}) }),");
    expect(agentDialog).toContain('(key) => chatClient.startTurn(sessionId, text, { ...turnOptions, idempotencyKey: key }, controller.signal), idempotencyRefused);');
    // Kept per session in the tab's sessionStorage (send-key-665.test.ts covers forgetting and reuse).
    expect(agentDialog).toContain('createUncertainSendStore(() => (typeof window === \'undefined\' ? undefined : window.sessionStorage))');
    // A queued send that met another tab's running turn is put back quietly, with its own text.
    expect(agentDialog).toContain("toast.info(schemaText(schema, 'ui.studio.chat.queued_other_tab'));");
    expect(agentDialog).toContain("toast.error(schemaText(schema, 'ui.studio.chat.send_key_refused'));");
    // A queued message is stored with its own key and goes out under it.
    expect(agentDialog).toContain('idempotencyKey: newSendKey(),');
    expect(agentDialog).toContain('idempotencyKey: turn.idempotencyKey ?? turn.id, queuedId: turn.id,');
  });
});

describe('session preference wiring (#241)', () => {
  const canvasActions = source('../workspace/canvas-image-actions.tsx');

  it('passes the rejected candidates and the rejection handler to every result card', () => {
    expect(agentDialog).toContain('const sessionPreferences = useSessionPreferences(chatClient, activeSessionId);');
    expect(agentDialog).toContain('rejectedAssets={rejectedAssets}');
    expect(agentDialog).toContain('onReject={rejectCandidate}');
    expect(chatMessage).toContain('rejectedAssets={rejectedAssets}');
    expect(chatMessage).toContain('onReject={onReject}');
  });

  it('refreshes the shared preference list after the pick recorded a selection', () => {
    // A pick writes a selected preference on the server; the cache the sidebar
    // and the result cards read must follow it instead of staying stale.
    const start = agentDialog.indexOf('const pickCandidate = useCallback');
    const block = agentDialog.slice(start, start + 520);
    expect(start).toBeGreaterThan(0);
    expect(block).toContain('void refreshSessionPreferences();');
  });

  it('reports the three weak signals: regenerate, prompt edit and canvas repaint', () => {
    expect(agentDialog).toMatch(/recordPreferenceSignal\('regenerate', generatedPictureClaims\(produced\)\)/);
    expect(agentDialog).toMatch(/recordPreferenceSignal\('prompt_edit', replaced\.flatMap\(generatedPictureClaims\)\)/);
    expect(canvasActions).toMatch(/recordPreferenceSignal\(sessionID, 'inpaint'/);
    // The signals are sent next to the action, never instead of it.
    expect(canvasActions.indexOf('recordInpaintSignal()')).toBeLessThan(canvasActions.indexOf('request.onSubmitted?.()'));
  });
});

describe('#691: a stage request is counted until its send is over', () => {
  it('sends it through sendStageRequest with the studio counter, so a dropped or refused request ends the wait', () => {
    expect(agentDialog).toMatch(/void sendStageRequest\(step, \{\s*clear: clearTurnRequest,\s*begin: studio\.beginStageTurn,\s*end: studio\.endStageTurn,/);
    expect(agentDialog).not.toMatch(/clearTurnRequest\(\);\s*if \(step === 'drop'\) return;/);
  });
});

describe('#709: the board is fresh on the server when a turn goes out, and only an explicit click sends it', () => {
  const board = source('../workspace/workspace-canvas-board.tsx');

  it('waits, bounded by the Schema, for the board saves inside the send lock of a turn that is not a canvas turn', () => {
    const lock = agentDialog.indexOf('await withSessionSendLock(sendPreparation.current, sessionId');
    const settle = agentDialog.indexOf('await settleBoardForTurn({');
    const started = agentDialog.indexOf('startingRef.current.set(sessionId, starting);');
    expect(lock).toBeGreaterThan(0);
    expect(settle).toBeGreaterThan(lock);
    expect(settle).toBeLessThan(started);
    const call = agentDialog.slice(settle, settle + 260);
    expect(call).toContain('sessionId, inputSource, canvasInputSource: schema.chat.context.canvas_input_source');
    expect(call).toContain('waitMilliseconds: schema.canvas.frontend.send_save_wait_milliseconds');
    // The wait is awaited and its outcome ignored: a slow or failed save sends anyway, with no toast or refusal.
    expect(agentDialog.match(/settleBoardForTurn\(/g)).toHaveLength(1);
    expect(agentDialog).not.toMatch(/=\s*await settleBoardForTurn/);
    // The canvas turn keeps its own snapshot path, which flushes the brush as before.
    expect(agentDialog).toContain('flush: () => flushPendingEdits(sessionId),');
  });

  it('registers the debounced node save and the uploads still running with the board', () => {
    expect(board).toContain('return registerBoardSave(sessionID, async () => {');
    expect(board).toContain('await Promise.allSettled([...uploadsInFlight.current]);');
    expect(board).toContain("return flushSave.current.sessionID === sessionID ? flushSave.current.flush() : true;");
  });

  it('sends continue_on_canvas once, as the canvas turn that answers the card, and refuses a plain turn instead', () => {
    expect(agentDialog).toContain('chosen: (fromBox && boardModeChosenRef.current) || canvasTurnAsked,');
    expect(agentDialog).toContain('if (canvasTurnAsked && canvasSelection === null) return;');
    // Only the card's send asks for it; no other path turns a canvas turn on by itself.
    expect(agentDialog.match(/canvasTurn: true/g)).toHaveLength(1);
    const start = agentDialog.indexOf('if (applied?.canvasTurnText) {');
    const block = agentDialog.slice(start, start + 520);
    expect(start).toBeGreaterThan(0);
    // No queued selection (undefined), so the snapshot path rasterises the board now; one send, then return.
    expect(block).toContain('await sendRef.current(applied.canvasTurnText, [], [], undefined, undefined, [], undefined, {');
    expect(block).toContain('choiceAnswer, canvasTurn: true, onSent: () => { accepted = true; },');
    expect(block).toMatch(/\}\);\s*return;/);
    expect(agentDialog).toContain('hasBoard: artboard !== null,');
  });
});

describe('the models an edited message names (#1479)', () => {
  it('are spent only when the message left the box, so a resend that fails twice still names them', () => {
    const send = agentDialog.slice(agentDialog.indexOf('const send = useCallback('), agentDialog.indexOf('const sendRef = useRef(send);'));
    // The only clearing in the send path is spendPicks: once queued, or once the server has the turn.
    expect(send.match(/pickedMentionsRef\.current = \{ scope, picks: \[\] \}/g)).toHaveLength(1);
    expect(send).toContain('const spendPicks = () => { if (fromBox && pickedMentionsRef.current === picksSent) pickedMentionsRef.current = { scope, picks: [] }; };');
    expect(send.match(/spendPicks\(\);/g)).toHaveLength(2);
    expect(send).toMatch(/if \(extra\?\.queued\) return;\s*useWorkspaceStore\.getState\(\)\.forgetAttachmentSources\(images\);\s*spendPicks\(\);/);
    expect(send).toMatch(/sent = true;\s*extra\?\.onSent\?\.\(\);\s*spendPicks\(\);/);
  });
});

describe('branching from a message (#1205)', () => {
  it('lets go of ended tasks only, and is refused while a task of this session runs', () => {
    expect(agentDialog).toContain('const forgetEndedTasks = useWorkspaceStore((state) => state.forgetEndedTasks);');
    const start = agentDialog.indexOf('await branchConversation(chatClient.branchSession, sessionId, message.id, {');
    expect(start).toBeGreaterThan(0);
    expect(agentDialog.slice(start, agentDialog.indexOf('});', start))).toContain('clear: forgetEndedTasks, select: addSession,');
    // Only this session's running tasks block it: the followed ones of other sessions do not.
    expect(agentDialog).toContain('() => trackedTasks.filter((task) => task.sessionId === activeSessionId && !task.notFound),');
    expect(agentDialog).toContain('running: isStreaming || preparing || uploading || sessionTasks.some((task) => !task.terminal),');
    expect(agentDialog).toContain('if (!sessionId || branchBusyRef.current || branchReasonKey) return;');
  });
});
