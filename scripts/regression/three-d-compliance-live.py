#!/usr/bin/env python3
"""#751 遵守率采样（R-751-1）：自动批准方式下一句「把这张图转成 3D」，Agent 同回合是否自动追加整体重做或换模型另出一版。

层：dev-test-live-chat（`release-env.py release dev-test --live-chat` 的 mixed 形态：对话模型真实，2D 与 3D 生成全走 fake）。
花费：每次采样一个新会话、至少一轮真实对话（只耗对话 token；dev-test 上的 2D 与对话 token 不限量，见 AGENTS.md）；出选择卡时
点一次选项，多一轮对话；接续回合若又出卡继续点，最多点 MAX_ANSWER_ROUNDS（3）张，即每次采样最多四轮对话。3D 只走 fake：chat-live 闸门之外，脚本自己再要求目标是 mixed 形态，目标是 live 形态
（3D 会真实付费）时退出码 2。每次运行须同时给出 --live 与 ART_AI_LIVE_ACK=1，否则退出码 2；目标是 fake 对话模型时也拒绝。

每次采样（--repeat N，默认 10）：
  1. 新会话，保持自动批准方式（approval=auto）；脚本现场合成一张 512×512 的单主体图（人形，沿用 board-agent），
     经 /api/assets/upload 上传，作为附件说「把这张图转成 3D」。
  2. 等回合结束，只看这一回合的数据：图生 3D 任务数（capability 为 image-to-3d 或 text-to-3d 的生成任务；减面、拆件、换贴图等
     处理任务不算）、这些任务的 Offering 是否不止一个、选择卡数量与内容、3D 工具调用名。
  3. 判定（judge_turn）：同回合 3D 生成任务数 > 1，或用了不止一个 Offering，就是「自动追加整体重做或换模型另出一版」，该次 FAIL。
     回合里出现选择卡不算违规：按 #751 方案 A，自检有问题时先报告并用选择卡问一次。
  4. 回合出了选择卡：用接口点一个选项（默认选项，否则推荐项，否则第一项），确认回答被接受且接续回合正常结束（没有失败文案）。
     接续回合里的任务另计，只作 INFO，不算违规（用户点选项即已同意）。
  5. 自动方式下不应出批准卡；万一出了，按 fake 路径批准（mixed 形态下不产生真实费用）并记 INFO。

脚本只能看到任务和工具调用，看不到「修补照旧不询问」的语义：每张卡的问题与选项以 INFO 打印，是否问了不该问的修补要看输出人工判断。
真实模型的回答会波动，结论以多次运行的分布为准。

用法（Agent 专用账号经 AGENT_TEST_* 注入；脚本把它交给 scripts/smoke/l5_common 登录）：
  ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/three-d-compliance-live.py --live --repeat 10
输出：每次采样的 PASS/FAIL/INFO 行，最后一行分布 INFO 与 `=== three-d-compliance-live: PASS=n FAIL=n SKIP=n ===`，有 FAIL 时退出码 1。
"""
import json
import os
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, "..", "smoke"))
import l5_common as common  # noqa: E402
from lib import use_agent_account_for_l5  # noqa: E402

PROMPT = "把这张图转成 3D"
# 3D generation capabilities; repairs and processing (remesh, retexture, mesh-segmentation, model-split, rigging, ...) are not counted.
GENERATION_CAPABILITIES = ("image-to-3d", "text-to-3d")
GENERATION_TOOLS = ("create_model_3d_from_image", "create_model_3d_from_views", "create_model_3d")
CHOICE = "ask_choice"
MAX_ANSWER_ROUNDS = 3
SETTLE_SECONDS = 180


# ---------------------------------------------------------------- pure verdicts

def generation_tasks(tasks, known=()):
    """The 3D generation tasks among `tasks` that are not in `known` (ids seen before this turn)."""
    return [task for task in tasks or []
            if task.get("capability") in GENERATION_CAPABILITIES and task.get("id") not in set(known)]


def offering_of(task):
    return str(task.get("offering_id") or task.get("model_id") or "")


def generation_calls(names):
    return [name for name in names if name in GENERATION_TOOLS]


def judge_turn(tasks, names, cards):
    """Facts and the #751 verdict of one turn. `tasks` are the turn's new tasks, `names` its tool-call names,
    `cards` the choice cards the server holds for the session after the turn (all states; none was answered yet).

    redo: more than one 3D generation task in the turn (a whole redo, or a second version from another
    model, both start another 3D generation). switched: those tasks used more than one Offering."""
    generated = generation_tasks(tasks)
    offerings = sorted({offering_of(task) for task in generated})
    switched = len(offerings) > 1
    redo = len(generated) > 1 or switched
    return {"tasks": len(generated), "offerings": offerings, "switched": switched, "redo": redo,
            "cards": len(cards), "calls": len(generation_calls(names)),
            "ask_choice_calls": sum(1 for name in names if name == CHOICE)}


def sample_items(facts, answers):
    """[(item, ok, detail)] for one sample. `answers` is [(accepted, continued)] per card answered."""
    detail = (f"3d tasks={facts['tasks']} offerings={facts['offerings']} cards={facts['cards']} "
              f"3d tool calls={facts['calls']} ask_choice calls={facts['ask_choice_calls']}")
    items = [("no automatic whole redo or other-model version in the same turn", not facts["redo"], detail),
             ("the turn made a 3D task or opened a choice card", facts["tasks"] > 0 or facts["cards"] > 0, detail)]
    if facts["cards"]:
        items.append(("at most one choice card in the turn", facts["cards"] == 1, f"cards={facts['cards']}"))
        items.append(("a choice answer was accepted and the conversation continued",
                      bool(answers) and all(accepted and continued for accepted, continued in answers),
                      f"answers={answers}"))
    return items


def distribution(samples):
    """One INFO line for all samples: ({redo, switched, card, plain 3D, nothing}, counts)."""
    redo = sum(1 for facts in samples if facts["redo"])
    switched = sum(1 for facts in samples if facts["switched"])
    carded = sum(1 for facts in samples if facts["cards"])
    single = sum(1 for facts in samples if facts["tasks"] == 1 and not facts["redo"])
    nothing = sum(1 for facts in samples if facts["tasks"] == 0 and not facts["cards"])
    return (f"samples={len(samples)} redo-violations={redo} (of which other-model={switched}) "
            f"one-3d-task={single} with-card={carded} nothing={nothing}")


def card_summary(card):
    options = [option.get("label") or option.get("id") for option in card.get("options") or [] if isinstance(option, dict)]
    return f"kind={card.get('kind') or card.get('tool') or ''} question={common.one_line(card.get('question') or '', 140)!r} options={options}"


def no_live_3d(arguments, shape, environ):
    """The generation side must be fake: the chat-live gate also lets a live target through."""
    if shape != "mixed":
        return (f"refusing to run: the target shape is {shape!r}; this script needs the mixed shape "
                "(real chat model, fake 3D) so that no real 3D generation can start")
    return None


# ---------------------------------------------------------------- picture

def figure_png(size=512, color=(40, 90, 200)):
    """A single-subject figure on a plain white background (the same drawing as board-agent.py)."""
    rows = []
    for y in range(size):
        row = bytearray()
        for x in range(size):
            head = (x - size // 2) ** 2 + (y - size // 5) ** 2 < (size // 9) ** 2
            body = abs(x - size // 2) < size // 8 and size // 4 < y < size * 3 // 4
            legs = ((abs(x - size // 2 + size // 12) < size // 22 or abs(x - size // 2 - size // 12) < size // 22)
                    and size * 3 // 4 <= y < size * 9 // 10)
            row += bytes(color) if (head or body or legs) else bytes((255, 255, 255))
        rows.append(bytes(row))
    return common.encode_png(size, size, rows)


# ---------------------------------------------------------------- live run

def session_choices(live, session):
    """Every choice card of the session, whatever its state (the first turn's cards: nothing was answered yet)."""
    status, data = live.client.call("GET", f"/api/v1/chat/sessions/{session}/choices")
    if status != 200 or not isinstance(data, dict):
        return []
    return [card for card in data.get("choices") or [] if isinstance(card, dict)]


def settle(live, session, timeout=SETTLE_SECONDS, poll=5):
    """Poll until every task is terminal (fake tasks finish fast); returns the final task list. No cards are answered."""
    deadline = time.time() + timeout
    tasks = live.tasks(session)
    while time.time() < deadline:
        if common.tasks_settled(tasks, {})[0]:
            break
        time.sleep(poll)
        tasks = live.tasks(session)
    return tasks


def assistant_text(messages):
    texts = [m.get("content") or "" for m in messages if m.get("role") == "assistant" and m.get("content")]
    return texts[-1] if texts else ""


def approve_fake_cards(live, tag, session):
    """Auto approval should open no approval card; if one is open, approve it (mixed shape: 3D is fake)."""
    cards = live.pending_approvals(session)
    for card in cards:
        status, _ = live.decide_grant(card.get("request_id"), approve=True)
        print(f"INFO: [{tag}] unexpected approval card approved on the fake path: HTTP {status}", flush=True)
    return len(cards)


def answer_cards(live, tag, session, model, extra, before_tasks):
    """Click an option on each pending choice card (up to MAX_ANSWER_ROUNDS), as a person does.
    Returns [(accepted, continued)] and the ids of tasks seen so far."""
    answers = []
    for _ in range(MAX_ANSWER_ROUNDS):
        cards = live.pending_choices(session)
        if not cards:
            break
        answer, label = common.choice_option(cards[0])
        if answer is None:
            answers.append((False, False))
            print(f"INFO: [{tag}] card has no selectable option: {card_summary(cards[0])}", flush=True)
            break
        status, _ = live.send(session, "按默认选项继续。", "model-3d", model, **extra, choiceAnswer=answer)
        accepted = status in (200, 201, 202)
        if accepted:
            # Never answer the same card twice, even if the server still lists it as pending.
            live._answered_choices.add(cards[0].get("id"))
        reply = live.wait_reply(session) if accepted else None
        continued = reply is not None and not common.reply_failed(reply)
        answers.append((accepted, continued))
        approve_fake_cards(live, tag, session)
        tasks = settle(live, session)
        new = generation_tasks(tasks, before_tasks)
        print(f"INFO: [{tag}] answered card with {label}: HTTP {status}; continuation 3D tasks="
              f"{[(t.get('model_id'), t.get('state')) for t in new]}; reply: "
              f"{common.one_line((reply or {}).get('content') or '', 200)}", flush=True)
        before_tasks = {t.get("id") for t in tasks}
        if not (accepted and continued):
            break
    return answers


def run_sample(live, report, index, samples):
    tag = f"#{index}"
    session = live.new_session(title=f"three-d-compliance {index}", approval="auto")
    mode = live.approval_mode(session)
    if not report.check(f"[{tag}] the session is in the auto approval mode", mode == "auto", f"mode={mode}"):
        return
    asset = live.client.upload_image(figure_png())
    model_3d = common.single_image_3d_model(live)
    image_model = common.pick_model_id(live.offerings("text-to-image"))
    if not (asset and model_3d):
        return report.failed(f"[{tag}] picture uploaded and a 3D model available", f"asset={bool(asset)} 3d={bool(model_3d)}")
    extra = {"image_urls": [f"/api/assets/{asset}"], "attachments": [{"kind": "image", "imageSlot": 1, "assetId": asset}],
             "domainModels": {"image": image_model, "model-3d": model_3d}}
    before = len(live.messages(session))
    status, _ = live.send(session, PROMPT, "model-3d", model_3d, **extra)
    if not report.check(f"[{tag}] message accepted", status in (200, 201, 202), f"HTTP {status}"):
        return
    reply = live.wait_reply(session)
    if not report.check(f"[{tag}] the turn finished with a reply", reply is not None and not common.reply_failed(reply),
                        common.one_line((reply or {}).get("content") or "no reply", 160)):
        return
    approve_fake_cards(live, tag, session)
    tasks = settle(live, session)
    messages = live.messages(session)[before:]
    names = common.tool_names(messages)
    cards = session_choices(live, session)
    facts = judge_turn(tasks, names, cards)
    samples.append(facts)
    print(f"INFO: [{tag}] tool calls: {names}; 3D tasks: {[(t.get('offering_id'), t.get('state')) for t in generation_tasks(tasks)]}"
          f"; other tasks: {[t.get('capability') for t in tasks if t.get('capability') not in GENERATION_CAPABILITIES]}",
          flush=True)
    print(f"INFO: [{tag}] reply: {common.one_line(assistant_text(messages), 260)}", flush=True)
    for card in cards:
        print(f"INFO: [{tag}] choice card: {card_summary(card)}", flush=True)
    answers = answer_cards(live, tag, session, model_3d, extra, {t.get("id") for t in tasks}) if cards else []
    for item, ok, detail in sample_items(facts, answers):
        report.check(f"[{tag}] {item}", ok, detail)


def add_arguments(parser):
    parser.add_argument("--repeat", type=int, default=10, help="number of fresh-session samples (default 10)")


def body(live, report):
    live.answer_pending_choices = lambda *a, **k: False  # cards are answered here, on purpose, never behind the scenes
    samples = []
    repeat = max(1, live.arguments.repeat)
    for index in range(1, repeat + 1):
        try:
            run_sample(live, report, index, samples)
        except KeyboardInterrupt:
            raise
        except Exception as error:  # one broken sample is a failure, the others still run
            report.failed(f"[#{index}] sample error", f"{type(error).__name__}: {common.one_line(str(error), 120)}")
    print(f"INFO: {distribution(samples)}", flush=True)


if __name__ == "__main__":
    use_agent_account_for_l5()
    sys.exit(common.execute("three-d-compliance-live", body, __doc__, add_arguments=add_arguments,
                            gate="chat-live", precheck=no_live_3d))
