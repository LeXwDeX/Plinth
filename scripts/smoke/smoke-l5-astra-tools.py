#!/usr/bin/env python3
"""L5: one real gpt-astra Agent turn with a read-only tool (#417, #401).

The Responses Adapter for the dev-test chat model gpt-astra had never run a
whole Agent turn with tools against the real upstream (#401). This script
selects the model on a fresh session, sends a question that needs the read-only
"list offerings" tool and asserts:

  * the model is offered by this deployment and the session reads it back after
    PUT /api/v1/chat/sessions/{id}/model;
  * the turn ends (the chat stream's done event and a final reply) without a
    failure text and without a tool error;
  * the reply's toolCalls include list_offerings (the read-only tool the
    question needs);
  * the session created zero generation Tasks (chat tokens only).

If the deployment does not offer gpt-astra the run is SKIP, with the offered
model ids. If the model is offered but the turn fails, the failure text (with
its error reference) is recorded so the upstream error can be followed up.
The session is created in manual approval mode and the script never approves a card (#1022): the 3D model it selects
for the turn only sets the creative domain, and an Agent that ignores the read-only prompt would otherwise start an
undeclared real 3D generation in the old auto mode. Any approval card the turn leaves pending is denied (a plan card
too), is reported as a failed check and is never approved; the script has no 3D declaration of its own to need. When the
pending list cannot be read (any answer but 200) no card could be denied: that is a failed check ("pending approvals
readable", the exit code is non-zero), the evidence file is still written with approval_cards_unreadable when the
later reads (messages, tasks) answer (one that fails too ends the run as a script error, without evidence), and the
operator denies the cards by hand (#1037).
When the turn times out (wait_reply gives None) it may still be running and raise a card later: the cards pending then are
denied, the script waits up to TURN_SETTLE_TIMEOUT seconds for the turn to really end, denies once more and re-checks
"no approval card left pending"; a card that stays undenied is evidence (denied=false) and a failed run, and so is a turn
still running after the wait (turn_settled=false; a card raised later is denied by hand) (#1047).
Needs both --live and ART_AI_LIVE_ACK=1 and a live release; see README.md (L5).
"""
import json
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import l5_common as common  # noqa: E402

PROMPT = ("查一下当前可用的 3D 模型，告诉我其中最便宜的是哪一个。"
          "只查资料回答，不要生成图片或 3D 模型，也不要调用任何生成工具。")
READ_ONLY_TOOL = "list_offerings"
APPROVAL_MODE = "manual"
# #1047: seconds to keep waiting for the Agent turn to really end after wait_reply timed out (--turn-timeout), before
# the pending cards are denied once more and "no approval card left pending" is checked again. 0 skips the wait.
TURN_SETTLE_TIMEOUT = 120
CARDS_CHECK = "no approval card left pending (every one denied, none approved)"


def extra_arguments(parser):
    parser.add_argument("--chat-model", default=os.environ.get("L5_ASTRA_MODEL", "gpt-astra"),
                        help="chat model to select on the session (default gpt-astra)")


def offered_models(live, session):
    status, data = live.client.call("GET", f"/api/v1/chat/sessions/{session}/model")
    if status != 200:
        return None, [], data
    return data.get("chatModel"), [item.get("id") for item in data.get("chatModels") or [] if item.get("id")], data


def deny_pending_cards(live, session, seen=None):
    """Deny every approval card the session has pending (a step card on the grant route, a plan card on the budget
    route); nothing is ever approved here. Returns ([{kind, capability, denied}], unreadable) for the evidence:
    `unreadable` is None, or why the pending list could not be read (any answer but 200): then no card was seen or
    denied in this pass (the cards of earlier passes are still returned), and the caller records a failed check
    (#1037) instead of the run crashing before its evidence is written.
    A card whose decision route cannot be read (the Schema read fails) is recorded as not denied, for the same reason.
    `seen` ({(kind, request id): entry}) carries the cards of an earlier pass (#1047): a card listed again is the same
    entry with the latest outcome, not a second one; the returned list holds every card of every pass. A card without
    a request id cannot be denied and is keyed by its kind, capability and place in the list, so a later pass that
    lists it again does not add a second entry."""
    seen = {} if seen is None else seen
    try:
        pending = live.pending_approvals(session)
    except RuntimeError as error:
        return list(seen.values()), str(error)
    for index, card in enumerate(pending):
        request_id = card.get("request_id") or card.get("requestId") or card.get("id")
        kind = card.get("kind") or "step"
        try:
            if common.plan_cards([card]):
                status, _ = live.decide_plan(session, request_id, approve=False)
            else:
                status, _ = live.decide_grant(request_id, approve=False)
        except RuntimeError:  # the Schema naming the decision route could not be read: not denied, evidence still kept
            status = 0
        key = (kind, request_id) if request_id else (kind, None, card.get("capability"), index)
        seen[key] = {"kind": kind, "capability": card.get("capability"), "denied": 200 <= status < 300}
    return list(seen.values()), None


def check_cards(report, cards, unreadable):
    if not unreadable:  # an unreadable list is already a failed check; "none pending" would be a claim nobody verified
        report.check(CARDS_CHECK, not cards,
                     ", ".join(f"{card['kind']}:{card['capability']} denied={card['denied']}" for card in cards) or "none")


def body(live, report):
    started = time.time()
    model = live.arguments.chat_model
    session = live.new_session(f"l5-astra-{common.safe_name(model)}", approval=APPROVAL_MODE)
    if not report.check("session created", bool(session)):
        return
    current, models, raw = offered_models(live, session)
    if not models:
        report.failed("chat model list readable", f"HTTP response without chatModels: {sorted(raw)}")
        return
    if model not in models:
        report.skipped(f"chat model {model} offered by this deployment", f"offered: {', '.join(sorted(models))}")
        return
    status, _ = live.client.call("PUT", f"/api/v1/chat/sessions/{session}/model", {"chatModel": model})
    if not report.check(f"{model} selected on the session", 200 <= status < 300, f"HTTP {status}"):
        return
    current, models, _ = offered_models(live, session)
    if not report.check(f"{model} reads back from the session", current == model,
                        f"chatModel={current!r} (default before the PUT: {raw.get('chatModel')!r})"):
        return
    turn_model = (common.pick_model_id(live.offerings("image-to-3d"))
                  or common.pick_model_id(live.offerings("text-to-3d")) or "")
    status, _ = live.send(session, PROMPT, "model-3d", turn_model)
    if not report.check("message accepted", status in (200, 201, 202), f"HTTP {status}"):
        return
    reply = live.wait_reply(session)
    timed_out = reply is None
    # Deny first: a later read (messages, tasks) that raises must not leave a 3D card pending (#1037).
    seen = {}
    cards, unreadable = deny_pending_cards(live, session, seen)
    settled = not timed_out
    first_unreadable = None
    if timed_out and TURN_SETTLE_TIMEOUT > 0:
        # #1047: the turn may still be running and raise a card after this pass. Wait (bounded) until it really
        # ends, then deny once more and re-list; a card is never approved.
        try:
            reply = live.wait_reply(session, timeout=TURN_SETTLE_TIMEOUT)
        except RuntimeError:  # a read failing during the wait must not skip the last denial; it then ends the run
            deny_pending_cards(live, session, seen)
            raise
        # wait_reply also answers None for a turn that ended without a final message: ask the stream itself.
        settled = reply is not None or live.turn_finished(session)
        cards, again = deny_pending_cards(live, session, seen)
        # The last listing decides whether the pending cards are known; a failed first one is still a failed check.
        first_unreadable, unreadable = (unreadable if again is None else None), again
    if first_unreadable:
        report.failed("pending approvals readable",
                      f"{first_unreadable}; the first listing after the timeout failed, the listing after the "
                      "settle wait answered and its cards were denied (see approval_cards_denied)")
    if unreadable:
        report.failed("pending approvals readable", (
            f"{unreadable}; the cards the turn left pending could not be listed, so none was denied: deny them by hand"
            if not cards else  # an earlier pass listed (and denied) cards: say so, not "none was denied"
            f"{unreadable}; the listing after the settle wait failed, so a card raised since the first pass was not "
            "denied: deny it by hand (the first pass's cards are in approval_cards_denied)"))
    messages = live.messages(session)
    calls = [call for message in messages for call in common.parse_tool_calls(message)]
    names = [call.get("name") for call in calls if call.get("name")]
    tasks = live.tasks(session)
    content = (reply or {}).get("content") or ""
    evidence = {
        "chat_model": model,
        "session_id": session,
        "default_before": raw.get("chatModel"),
        "tool_calls": [{"name": call.get("name"),
                        "arguments": common.redact_url(str(call.get("arguments")))[:200],
                        "task_id": call.get("taskId")}
                       for call in calls],
        "final_reply": common.one_line(content, 240),
        "approval_mode": APPROVAL_MODE,
        "approval_cards_denied": cards,
        "turn_timed_out": timed_out,
        "turn_settled": settled,
        "tasks": [{"id": task.get("id"), "capability": task.get("capability"), "state": task.get("state")}
                  for task in tasks],
        "elapsed_ms": int((time.time() - started) * 1000),
    }
    if unreadable or first_unreadable:
        evidence["approval_cards_unreadable"] = unreadable or first_unreadable
    directory = live.arguments.report
    if directory:
        os.makedirs(directory, exist_ok=True)
        path = os.path.join(directory, "smoke-l5-astra-tools-evidence.json")
        with open(path, "w", encoding="utf-8") as handle:
            json.dump(evidence, handle, ensure_ascii=False, indent=2)
        print(f"# evidence: {path}", flush=True)
    if timed_out:
        if settled:
            # wait_reply also gives None for a turn that ended without a final message, possibly before the wait
            detail = (f"timed out waiting for the final reply (the turn had ended by the end of the "
                      f"{TURN_SETTLE_TIMEOUT}s settle wait, with or without a final message)")
        elif TURN_SETTLE_TIMEOUT > 0:
            detail = (f"timed out waiting for the final reply and the turn was still running after the "
                      f"{TURN_SETTLE_TIMEOUT}s settle wait: a card raised later stays pending, deny it by hand")
        else:
            detail = "timed out waiting for the final reply (no settle wait): a card raised later stays pending, deny it by hand"
        report.failed("turn finished", detail)
        report.check("no generation task created (zero generation cost)", not tasks, str(common.describe_tasks(tasks)))
        check_cards(report, cards, unreadable)
        return
    report.check("final reply without a failure text", common.reply_is_clean(reply),
                 common.one_line(content, 120) or "empty reply")
    tool_errors = common.tool_errors(messages)
    report.check("no tool error", not tool_errors, str(tool_errors) or "none")
    report.check(f"toolCalls include {READ_ONLY_TOOL}", READ_ONLY_TOOL in names, str(sorted(set(names))) or "none")
    report.check("no generation task created (zero generation cost)", not tasks, str(common.describe_tasks(tasks)))
    check_cards(report, cards, unreadable)
    cheapest = [str(item.get("model_id")) for item in live.offerings("image-to-3d")
                if item.get("available") and item.get("model_id") and str(item.get("model_id")) in content]
    report.record("INFO", "reply names an available 3D model", ", ".join(sorted(set(cheapest))) or "no model id found")


if __name__ == "__main__":
    sys.exit(common.execute("smoke-l5-astra-tools", body, __doc__, extra_arguments))