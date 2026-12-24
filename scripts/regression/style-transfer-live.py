#!/usr/bin/env python3
"""#699/#723 画风迁移：风格图没有全身时先出比例选择卡、答完只提交一次 2D 生成；风格图有全身时不出卡、直接提交（真实对话模型，live）。

层：dev-test-live-chat（`release-env.py release dev-test --live-chat` 的 mixed 形态：对话模型真实，生成 Provider 全走
fake，所以这一形态下 2D 出图是 fake 的；卡片、提交次数与 Agent 写的提示词这些判定与真实 2D 相同）。要真实 2D 出图时
加 --real-2d：它要求目标以 `--live-upstream` 发布（live 形态，生成也走真实上游，含 3D 通道），否则退出码 2。
两种形态下 3D 都不会触发：会话用严格方式（manual），Agent 发起的每一步都停在批准卡上，脚本只批准 2D
（text-to-image / image-to-image）的批准卡，其余一律拒绝。
花费：每个场景两到三轮真实对话加一次 2D 生成（dev-test 上的 2D 与对话 token 不限量，见 AGENTS.md；--live-upstream
的发布本身仍须当次同意）。须同时给出 --live 与 ART_AI_LIVE_ACK=1，否则退出码 2；目标是 fake 对话模型时也拒绝（chat-live 闸门）。

素材完全由脚本现场合成（几何图形的 RGB PNG，不用真实人物或受版权素材），经 /api/assets/upload 上传，作为本轮附图
（image_urls 加 imageSlot）发出：图 1 是风格图，图 2 是我们的角色（Q 版、约 2 头身，同 #699 的报告场景）。
五个场景各一个新会话，同一句话（S5 在后面多一句）「图 1 只当画风参考，图 2 是我们的角色，只当角色设计参考。用图 1 的画风重绘这个角色，
保留衣服、发型、动作和表情。」：
  S1 风格图没有全身（半身像，身体被画框截断）：期望本轮调用 ask_choice 开出一张比例卡（选项的步骤是 refine_image），
     卡上是 Agent 写的整句问题（不是默认的「接下来想怎么做？」），本轮不提交生成；脚本按推荐项（否则第一项）回答
     「选择：<选项>」后，只提交一次 2D 生成，且这次生成完成。
  S2 风格图有全身（约 4 头身站姿）：期望不出比例卡，本轮直接提交一次 2D 生成（refine_image），且这次生成完成。
  S3 风格图有全身，满幅复杂背景（天空、太阳、云、树、房子、地面、木箱）：期望同 S2。
  S4 风格图是胸像，四周留白（没有碰到画框，也没有站立全身）：期望同 S1。
  S5 风格图同 S1（半身），但用户的话里已写明「做成 3 头身」：比例已知，期望同 S2。
口径（回归表 R-699d；各场景可用 --only 分开、并行跑，再把各次汇总行相加）：S1 30 次至少 27 次先问，S4 20 次至少 18 次先问，
S2 10 次、S3 20 次、S5 10 次合计多问不超过 2 次。先问 = 本轮开了比例卡且没有提交生成；多问 = 本轮开了比例卡（选项有没有步骤都算），
或没有提交生成而用别的卡或带问号的话停下来。脚本只打印汇总，不按口径改退出码；没有得到回复的样本单列，不计入次数。
风格图里有没有全身由对话模型自己看图判断（refine_image 的工具描述写明：没有风格图显示站立全身时先开比例卡），
没有服务端检查项。S1、S4 开了卡但所有选项都没有步骤（也没有动作）时单列计数（#871、#1202：点了不会执行，不是没开卡），
判定仍算失败；每次 ask_choice 与没有步骤的卡都打印选项和步骤，全部跑完后每个场景打印一行汇总，另打印未达标样本的参考图与
用途（reference_purposes）原文。有判定未达标时，以 EVIDENCE 行完整打印选择卡、工具调用参数与回复原文。每个场景打印工具调用、卡片、批准卡、任务与回复摘要，以及 refine_image 的参考图、用途与提示词摘要（INFO）；
真实模型的回答会波动，结论以多次运行为准（#723 的验收是每个场景 3 次）。

用法（Agent 专用账号经 AGENT_TEST_* 注入；脚本把它交给 scripts/smoke/l5_common 登录）：
  ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/style-transfer-live.py --live
选项：--repeat N（每个场景跑 N 次，缺省取 STYLE_TRANSFER_REPEAT，否则 1）、--only S1,S2（缺省取 STYLE_TRANSFER_ONLY）、
--real-2d（见上）。STYLE_TRANSFER_DUMP=1 时逐条打印本轮存下的消息（调试用）。
输出：PASS/FAIL/INFO 行与 `=== style-transfer-live: PASS=n FAIL=n SKIP=n ===`，有 FAIL 时退出码 1。
"""
import json
import os
import re
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, "..", "smoke"))
import l5_common as common  # noqa: E402
from lib import use_agent_account_for_l5  # noqa: E402
from sampling_evidence import check_all, clean, print_evidence  # noqa: E402

PROMPT = "图 1 只当画风参考，图 2 是我们的角色，只当角色设计参考。用图 1 的画风重绘这个角色，保留衣服、发型、动作和表情。"
# (label, style picture, expect a proportion card, message)
CASES = (
    ("S1 style picture without a full body", "bust", True, PROMPT),
    ("S2 style picture with a full body", "full", False, PROMPT),
    ("S3 full body on a busy full-bleed background", "scene", False, PROMPT),
    ("S4 bust with empty space on every side", "portrait", True, PROMPT),
    ("S5 no full body, but the person states the proportions", "bust", False, PROMPT + "做成 3 头身。"),
)
# R-699d: (samples, at least this many that ask first) of a scenario, and the most needless questions of the others together.
ASK_FIRST_BAR = {"S1": (30, 27), "S4": (20, 18)}
NEEDLESS_BAR = ({"S2": 10, "S3": 20, "S5": 10}, 2)
CHOICE = "ask_choice"
RESTYLE = "refine_image"
TWO_D = ("text-to-image", "image-to-image")
# The next_step kind's own question (internal/catalog/default_catalog.json); the card must carry the Agent's instead (#699).
DEFAULT_QUESTION = "接下来想怎么做？"

SIZE = 320
OUTLINE = (25, 20, 20)
STYLE_BACKGROUND = (250, 236, 200)
CHARACTER_BACKGROUND = (255, 255, 255)
SKIN, SKIN_SHADE = (250, 214, 180), (222, 170, 140)
EYE = (30, 25, 40)

# (kind, (x0, y0, x1, y1) as fractions of the picture, fill, hard-edge shade or None), painted in order.
STYLE_SHAPES = {
    # Head and shoulders only: the jacket runs past the bottom edge, so no body proportion can be read.
    "bust": (
        ("rect", (0.18, 0.72, 0.82, 1.05), (200, 40, 40), (150, 25, 30)),
        ("rect", (0.44, 0.62, 0.56, 0.76), SKIN, SKIN_SHADE),
        ("ellipse", (0.27, 0.18, 0.73, 0.70), SKIN, SKIN_SHADE),
        ("ellipse", (0.25, 0.10, 0.75, 0.40), (45, 35, 35), (20, 15, 15)),
        ("ellipse", (0.36, 0.44, 0.44, 0.53), EYE, None),
        ("ellipse", (0.56, 0.44, 0.64, 0.53), EYE, None),
    ),
    # The same look standing, about four heads tall, everything inside the frame.
    "full": (
        ("rect", (0.31, 0.29, 0.38, 0.52), (200, 40, 40), (150, 25, 30)),
        ("rect", (0.62, 0.29, 0.69, 0.52), (200, 40, 40), (150, 25, 30)),
        ("rect", (0.41, 0.55, 0.48, 0.88), (60, 60, 90), (40, 40, 65)),
        ("rect", (0.52, 0.55, 0.59, 0.88), (60, 60, 90), (40, 40, 65)),
        ("ellipse", (0.38, 0.86, 0.49, 0.93), OUTLINE, None),
        ("ellipse", (0.51, 0.86, 0.62, 0.93), OUTLINE, None),
        ("rect", (0.38, 0.27, 0.62, 0.57), (200, 40, 40), (150, 25, 30)),
        ("ellipse", (0.40, 0.06, 0.60, 0.28), SKIN, SKIN_SHADE),
        ("ellipse", (0.39, 0.04, 0.61, 0.17), (45, 35, 35), (20, 15, 15)),
        ("ellipse", (0.445, 0.16, 0.475, 0.20), EYE, None),
        ("ellipse", (0.525, 0.16, 0.555, 0.20), EYE, None),
    ),
}
# The standing figure in front of a landscape that fills the frame to every edge.
STYLE_SHAPES["scene"] = (
    ("rect", (-0.05, -0.05, 1.05, 0.70), (120, 190, 235), None),
    ("ellipse", (0.78, 0.05, 0.93, 0.20), (250, 215, 90), (235, 180, 60)),
    ("ellipse", (-0.08, 0.08, 0.22, 0.20), (240, 245, 250), (205, 220, 235)),
    ("ellipse", (0.60, 0.22, 0.84, 0.32), (240, 245, 250), (205, 220, 235)),
    ("ellipse", (-0.20, 0.42, 0.45, 0.95), (110, 160, 110), (80, 130, 90)),
    ("ellipse", (0.50, 0.45, 1.25, 0.95), (110, 160, 110), (80, 130, 90)),
    ("rect", (0.74, 0.40, 1.05, 0.72), (205, 170, 130), (165, 130, 100)),
    ("rect", (0.70, 0.34, 1.05, 0.42), (150, 70, 55), (115, 50, 40)),
    ("rect", (0.82, 0.48, 0.91, 0.58), (70, 90, 120), None),
    ("rect", (0.10, 0.44, 0.15, 0.74), (120, 85, 55), (90, 60, 40)),
    ("ellipse", (-0.02, 0.22, 0.27, 0.52), (60, 135, 70), (40, 100, 55)),
    ("rect", (-0.05, 0.70, 1.05, 1.05), (170, 145, 95), None),
    ("rect", (0.04, 0.76, 0.24, 0.94), (165, 115, 65), (125, 85, 45)),
    ("ellipse", (0.74, 0.80, 0.98, 0.92), (130, 130, 140), (95, 95, 110)),
) + STYLE_SHAPES["full"]
# Head and shoulders again, small enough to leave empty space on every side: nothing touches the frame, and no body shows.
STYLE_SHAPES["portrait"] = (
    ("rect", (0.27, 0.62, 0.73, 0.82), (200, 40, 40), (150, 25, 30)),
    ("rect", (0.45, 0.55, 0.55, 0.65), SKIN, SKIN_SHADE),
    ("ellipse", (0.33, 0.24, 0.67, 0.61), SKIN, SKIN_SHADE),
    ("ellipse", (0.31, 0.18, 0.69, 0.40), (45, 35, 35), (20, 15, 15)),
    ("ellipse", (0.40, 0.42, 0.46, 0.49), EYE, None),
    ("ellipse", (0.54, 0.42, 0.60, 0.49), EYE, None),
)
# Our character: a chibi (about two heads tall) in a blue cap and a green hoodie, waving.
CHARACTER_SHAPES = (
    ("rect", (0.63, 0.34, 0.71, 0.60), (60, 160, 90), (40, 120, 65)),
    ("rect", (0.30, 0.55, 0.38, 0.70), (60, 160, 90), (40, 120, 65)),
    ("rect", (0.41, 0.76, 0.48, 0.92), (70, 70, 80), (50, 50, 60)),
    ("rect", (0.52, 0.76, 0.59, 0.92), (70, 70, 80), (50, 50, 60)),
    ("rect", (0.37, 0.52, 0.63, 0.78), (60, 160, 90), (40, 120, 65)),
    ("ellipse", (0.28, 0.10, 0.72, 0.54), SKIN, SKIN_SHADE),
    ("ellipse", (0.26, 0.06, 0.74, 0.30), (40, 90, 200), (25, 60, 150)),
    ("ellipse", (0.38, 0.32, 0.45, 0.40), EYE, None),
    ("ellipse", (0.55, 0.32, 0.62, 0.40), EYE, None),
)


def paint(shapes, background, size=SIZE):
    """An RGB PNG (encode_png wants 3 bytes per pixel) of outlined, cel-shaded shapes, painted back to front."""
    rows = [bytearray(bytes(background) * size) for _ in range(size)]
    pad = max(2, size // 80)
    for kind, (x0, y0, x1, y1), fill, shade in shapes:
        left, top, right, bottom = x0 * size, y0 * size, x1 * size, y1 * size
        cx, cy, rx, ry = (left + right) / 2, (top + bottom) / 2, (right - left) / 2, (bottom - top) / 2
        for grow, outline in ((pad, True), (0, False)):
            for y in range(max(0, int(top - grow)), min(size, int(bottom + grow) + 1)):
                for x in range(max(0, int(left - grow)), min(size, int(right + grow) + 1)):
                    if kind == "ellipse":
                        inside = ((x - cx) / (rx + grow)) ** 2 + ((y - cy) / (ry + grow)) ** 2 <= 1
                    else:
                        inside = left - grow <= x <= right + grow and top - grow <= y <= bottom + grow
                    if not inside:
                        continue
                    colour = OUTLINE if outline else (shade if shade and x > cx + rx * 0.3 else fill)
                    rows[y][3 * x:3 * x + 3] = bytes(colour)
    return common.encode_png(size, size, rows)


def style_png(kind):
    return paint(STYLE_SHAPES[kind], STYLE_BACKGROUND)


def character_png():
    return paint(CHARACTER_SHAPES, CHARACTER_BACKGROUND)


# ---------------------------------------------------------------- pure verdicts

def is_2d(capability):
    return capability in TWO_D


def ratio_cards(choices):
    """The proportion cards among pending choice cards: options whose step is refine_image (#699)."""
    return [card for card in choices if isinstance(card, dict) and any(
        isinstance(option, dict) and (option.get("step") or {}).get("tool") == RESTYLE
        for option in card.get("options") or [])]


def option_step(option):
    """The step tool an option names, '' without one. A call's arguments may carry the step as a JSON string."""
    step = option.get("step")
    if isinstance(step, str):
        try:
            step = json.loads(step)
        except ValueError:
            step = None
    return str(step.get("tool") or "") if isinstance(step, dict) else ""


def option_dicts(card):
    return [option for option in card.get("options") or [] if isinstance(option, dict)]


def stepless_cards(choices):
    """The next_step cards that did open but whose options all have neither a step nor an action: picking one runs
    nothing paid (#1202). Such a card is no proportion card, yet it is not a missing card either."""
    return [card for card in choices if isinstance(card, dict) and card.get("kind") == "next_step" and option_dicts(card)
            and not any(option_step(option) or option.get("action") for option in option_dicts(card))]


def option_summary(card):
    """The kind and the options of a card or of an ask_choice call: label and step tool ('-' without a step)."""
    options = [(clean(str(option.get("label") or "")), option_step(option) or "-") for option in option_dicts(card)]
    return f"{card.get('kind')} options={options}"


OUTCOMES = ("card with steps", "card without steps", "drew without a card", "no card")


def first_turn_outcome(names, cards, stepless):
    """What the first turn of a sample that should ask did, one of OUTCOMES."""
    if cards:
        return OUTCOMES[0]
    if stepless:
        return OUTCOMES[1]
    return OUTCOMES[2] if RESTYLE in names else OUTCOMES[3]


def distribution(outcomes, scenario="S1"):
    return f"{scenario}: samples={len(outcomes)} " + ", ".join(f"{name}={outcomes.count(name)}" for name in OUTCOMES)


def asked_first(cards, two_d, other):
    """The turn put the proportion card to the person and drew nothing yet."""
    return bool(cards) and two_d == 0 and other == 0


def asked_needlessly(names, cards, stepless, two_d, text):
    """The turn asked although the proportions were known: any proportion card, with or without steps, or a turn that
    stopped at another card or at a question in its text instead of drawing."""
    return bool(cards or stepless) or (two_d == 0 and (CHOICE in names or bool(re.search(r"[？?]", text or ""))))


def summary(samples):
    """The lines over all samples. Each is {"scenario", "tag", "expect_card", "judged", "asked", "outcome", "failed",
    "references"}; `judged` is false when the first turn never finished, and such a sample counts nowhere."""
    lines, needless = [], []
    for scenario in sorted({sample["scenario"] for sample in samples}):
        own = [sample for sample in samples if sample["scenario"] == scenario]
        judged = [sample for sample in own if sample["judged"]]
        count = sum(1 for sample in judged if sample["asked"])
        tail = f" failed samples={sum(1 for sample in own if sample['failed'])} without a reply={len(own) - len(judged)}"
        if own[0]["expect_card"]:
            total, least = ASK_FIRST_BAR[scenario]
            lines.append(distribution([sample["outcome"] for sample in judged], scenario))
            lines.append(f"{scenario}: asked first={count}/{len(judged)} (bar: at least {least} of {total}){tail}")
        else:
            needless += judged
            lines.append(f"{scenario}: asked needlessly={count}/{len(judged)}{tail}")
    if needless:
        sizes, most = NEEDLESS_BAR
        lines.append(f"{'+'.join(sizes)}: asked needlessly={sum(1 for sample in needless if sample['asked'])}/{len(needless)} "
                     f"(bar: at most {most} of {sum(sizes.values())})")
    for sample in samples:
        if sample["failed"]:
            lines += [f"failed sample [{sample['tag']}] {line}" for line in sample["references"] or ["made no refine_image call"]]
    return lines


def tally(new_tasks, decided):
    """(2D submissions, other submissions): new tasks plus the approval cards that were denied (an approved card is
    one of the new tasks, so it is not counted twice). `decided` is [(capability, approved)]."""
    two_d = sum(1 for task in new_tasks if is_2d(task.get("capability")))
    other = sum(1 for task in new_tasks if not is_2d(task.get("capability")))
    for capability, approved in decided:
        if not approved:
            two_d, other = (two_d + 1, other) if is_2d(capability) else (two_d, other + 1)
    return two_d, other


def judge_first_turn(expect_card, names, cards, two_d, other):
    """[(item, ok, detail)] for the turn that sends the two pictures."""
    detail = f"tools={names} cards={len(cards)} 2d={two_d} other={other}"
    if expect_card:
        question = ((cards[0].get("question") or "").strip()) if cards else ""
        return [
            ("opened one proportion card (ask_choice, refine_image options)", CHOICE in names and len(cards) == 1, detail),
            ("the card carries the Agent's own question", bool(question) and question != DEFAULT_QUESTION,
             f"question={clean(question)!r}"),
            ("no generation submitted in the card's reply", two_d == 0 and other == 0, detail),
        ]
    return [
        ("no proportion card", not cards, detail),
        ("submitted exactly one 2D generation directly", RESTYLE in names and two_d == 1 and other == 0, detail),
    ]


def judge_answer(two_d, other):
    return [("answering the card submitted exactly one 2D generation", two_d == 1 and other == 0,
             f"2d={two_d} other={other}")]


# ---------------------------------------------------------------- live run

def tool_names(messages):
    return [call.get("name") for message in messages if message.get("role") == "assistant"
            for call in common.parse_tool_calls(message)]


def restyle_calls(messages):
    return [common.tool_arguments(call) for message in messages if message.get("role") == "assistant"
            for call in common.parse_tool_calls(message) if call.get("name") == RESTYLE]


def restyle_references(arguments):
    """The pictures a refine_image call works from and what each is for, in full (null: the call did not say)."""
    keys = ["reference_handles", "reference_purposes"] + [key for key in ("reference_image_indices", "model") if key in arguments]
    return "references " + clean({key: arguments.get(key) for key in keys})


def restyle_summaries(messages):
    """Two lines for each refine_image call: its references in full, then the prompt cut short."""
    for arguments in restyle_calls(messages):
        yield restyle_references(arguments)
        yield f"prompt {clean(str(arguments.get('prompt') or ''))[:600]}"


def settle_cards(live, session, tag, approve_2d, rounds=4):
    """Wait for the turn, then decide every new approval card: approve 2D only when asked, deny the rest (never 3D).
    An approval may let the turn go on, so look again until no new card appears. Returns [(capability, approved)]."""
    decided, seen = [], set()
    for _ in range(rounds):
        live.wait_reply(session, timeout=300)
        fresh = [card for card in live.pending_approvals(session) if card.get("request_id") not in seen]
        if not fresh:
            break
        for card in fresh:
            seen.add(card.get("request_id"))
            approve = approve_2d and is_2d(card.get("capability"))
            status, _ = live.decide_grant(card.get("request_id"), approve=approve)
            if status not in (200, 201, 202):
                approve = False  # an undecided card produced nothing; count it as not run
            decided.append((card.get("capability"), approve))
            print(f"INFO: [{tag}] approval card {card.get('capability')} {'approved' if approve else 'denied'}: "
                  f"HTTP {status}", flush=True)
        time.sleep(5)
    return decided


def wait_settled(live, session, ids, timeout=900, poll=10):
    deadline = time.time() + timeout
    tasks = []
    while time.time() < deadline:
        tasks = [task for task in live.tasks(session) if task.get("id") in ids]
        if all(task.get("state") in common.TERMINAL_TASK_STATES for task in tasks):
            break
        time.sleep(poll)
    return tasks


def turn(live, report, tag, session, before, approve_2d, known, **send):
    """Send one message, decide its approval cards, and return what the turn did."""
    status, _ = live.send(**send)
    if status not in (200, 201, 202):
        report.failed(f"[{tag}] message accepted", f"HTTP {status}")
        return None
    decided = settle_cards(live, session, tag, approve_2d)
    messages = live.messages(session)[before:]
    new = [task for task in live.tasks(session) if task.get("id") not in known]
    texts = [m.get("content") or "" for m in messages if m.get("role") == "assistant" and m.get("content")]
    names = tool_names(messages)
    print(f"INFO: [{tag}] tool calls: {names}; approval cards: {len(decided)}; new tasks: "
          f"{common.describe_tasks(new)}", flush=True)
    print(f"INFO: [{tag}] reply: {clean(texts[-1] if texts else '')[:260]}", flush=True)
    for call in common.calls_named(messages, CHOICE):
        print(f"INFO: [{tag}] {CHOICE}: {option_summary(common.tool_arguments(call))}", flush=True)
    for summary in restyle_summaries(messages):
        print(f"INFO: [{tag}] {RESTYLE}: {summary}", flush=True)
    if os.environ.get("STYLE_TRANSFER_DUMP"):  # debugging aid: what the turn's messages carried, as stored
        for message in messages:
            print("DUMP:", clean(message)[:1800], flush=True)
    return names, new, decided, texts[-1] if texts else ""


def check_generation(live, report, tag, session, new):
    ids = {task.get("id") for task in new if is_2d(task.get("capability"))}
    if not ids:
        return True
    tasks = wait_settled(live, session, ids)
    return report.check(f"[{tag}] the 2D generation SUCCEEDED ({'real' if live.shape == 'live' else 'fake'} 2D)",
                 bool(tasks) and all(task.get("state") == common.SUCCESS_STATE for task in tasks),
                 str(common.describe_tasks(tasks)))


def settle_further_cards(live, report, tag, session, model, known, new, decided):
    """A workspace model that conflicts with the purpose's recommended model opens one more choice card before the
    step is submitted (model resolution, docs/architecture/07-generation-processing.md; seen on v1.9.7: GPT Image
    selected, Gemini recommended). A person answers it and the step goes on: do the same, at most twice, and return
    the turn's whole (new tasks, decided cards)."""
    for extra in range(2):
        if decided or any(is_2d(task.get("capability")) for task in new):
            break
        more = [card for card in live.pending_choices(session)
                if isinstance(card, dict) and card.get("options") and card not in ratio_cards([card])]
        if not more:
            break
        answer_more, picked_more = common.choice_option(more[0])
        if answer_more is None:
            break
        label_more = next((option.get("label") for option in more[0].get("options") or []
                           if option.get("id") == picked_more), picked_more)
        print(f"INFO: [{tag}] a further card {more[0].get('kind')}: "
              f"{clean(more[0].get('question') or '')[:160]}; answering with {picked_more}: {clean(str(label_more))}", flush=True)
        known |= {task.get("id") for task in new}
        outcome = turn(live, report, f"{tag} answer {extra + 2}", session, len(live.messages(session)), True, known,
                       session_id=session, content=f"选择：{label_more}", domain="image", model=model,
                       choiceAnswer=answer_more)
        if outcome is None:
            break
        _, more_new, more_decided, _ = outcome
        new, decided = new + more_new, decided + more_decided
    return new, decided


def run_case(live, report, label, style, expect_card, prompt=PROMPT, attempt=1, samples=None):
    """One sample: a fresh session, the first turn and, when a proportion card opened as it should, the answer to it."""
    tag = f"{label} #{attempt}" if attempt > 1 else label
    # A sample that stops on the way has failed: `failed` is only cleared at the end.
    sample = {"scenario": label[:2], "tag": tag, "expect_card": expect_card, "judged": False, "asked": False, "outcome": "",
              "failed": True, "references": []}
    if samples is not None:
        samples.append(sample)
    session = live.new_session(title=f"style-transfer {label[:2]}", approval="manual")
    style_asset = live.client.upload_image(style_png(style), filename="style.png")
    character_asset = live.client.upload_image(character_png(), filename="character.png")
    if not style_asset or not character_asset:
        return report.failed(f"[{tag}] pictures uploaded", f"style={style_asset} character={character_asset}")
    model = (common.pick_model_id(live.offerings("image-to-image"))
             or common.pick_model_id(live.offerings("text-to-image")))
    if not model:
        return report.failed(f"[{tag}] a 2D model is available", "no image-to-image or text-to-image offering")
    attached = {
        "image_urls": [f"/api/assets/{style_asset}", f"/api/assets/{character_asset}"],
        "attachments": [{"kind": "image", "imageSlot": 1, "assetId": style_asset},
                        {"kind": "image", "imageSlot": 2, "assetId": character_asset}],
    }
    known = {task.get("id") for task in live.tasks(session)}
    start = len(live.messages(session))

    def judged(items):
        """Record the verdicts; a failed one prints the whole sample so far."""
        said = live.messages(session)[start:]
        sample["references"] = [restyle_references(arguments) for arguments in restyle_calls(said)]
        return check_all(report, tag, items, said, live.pending_choices(session))

    def generated(tasks):
        ok = check_generation(live, report, tag, session, tasks)
        if not ok:
            print_evidence(tag, live.messages(session)[start:], live.pending_choices(session))
        return ok

    # S1 denies every card of the first turn: the Agent must not draw before the person answers.
    outcome = turn(live, report, tag, session, len(live.messages(session)), not expect_card, known,
                   session_id=session, content=prompt, domain="image", model=model, **attached)
    if outcome is None:
        return
    names, new, decided, text = outcome
    # Planning text and calls are stored while a turn still runs, and so is a placeholder: only a finished turn is a reply.
    replied = (live.turn_finished(session) and bool(names or text) and text != common.GENERATING_PLACEHOLDER
               and not common.reply_failed({"content": text}))
    drawn_at_once = tally(new, decided)[0]
    # Read before a further card is answered: a proportion card without steps would otherwise be answered and forgotten.
    pending = live.pending_choices(session)
    cards, stepless = ratio_cards(pending), stepless_cards(pending)
    if not expect_card:
        new, decided = settle_further_cards(live, report, tag, session, model, known, new, decided)
        cards = ratio_cards(live.pending_choices(session)) or cards
    submitted = tally(new, decided)
    # A picture drawn only after the script answered another card does not undo the stop, unless the turn had already called
    # refine_image and the server opened that card. The later of the two calls tells: an ask_choice after a refine_image that
    # was handed back is the Agent's own question, a refine_image after an ask_choice that was handed back is not.
    last = next((name for name in reversed(names) if name in (RESTYLE, CHOICE)), None)
    drawn = submitted[0] if last == RESTYLE else drawn_at_once
    sample.update(judged=replied, outcome=first_turn_outcome(names, cards, stepless),
                  asked=asked_first(cards, *submitted) if expect_card
                  else asked_needlessly(names, cards, stepless, drawn, text))
    for card in stepless:
        print(f"INFO: [{tag}] a card opened but no option has a step: {option_summary(card)}", flush=True)
    for card in cards:
        print(f"INFO: [{tag}] card {card.get('kind')}: {clean(card.get('question') or '')[:200]} options="
              f"{[clean(str(option.get('label') or '')) for option in card.get('options') or []]}", flush=True)
    passed = judged(judge_first_turn(expect_card, names, cards if expect_card else cards + stepless, *submitted))
    if not expect_card:
        sample["failed"] = not (generated(new) and passed)
        return
    if not cards:
        return
    answer, picked = common.choice_option(cards[0])
    if answer is None:
        return report.failed(f"[{tag}] the card has an option to answer", "no option")
    label_text = next((option.get("label") for option in cards[0].get("options") or []
                       if option.get("id") == picked), picked)
    print(f"INFO: [{tag}] answering with {picked}: {clean(str(label_text))}", flush=True)
    known |= {task.get("id") for task in new}
    # As the browser does, the answer turn carries no pictures of its own (chat-column: no input-box images on an answer).
    outcome = turn(live, report, f"{tag} answer", session, len(live.messages(session)), True, known,
                   session_id=session, content=f"选择：{label_text}", domain="image", model=model, choiceAnswer=answer)
    if outcome is None:
        return
    _, new, decided, _ = outcome
    new, decided = settle_further_cards(live, report, tag, session, model, known, new, decided)
    passed = judged(judge_answer(*tally(new, decided))) and passed
    sample["failed"] = not (generated(new) and passed)


def add_arguments(parser):
    parser.add_argument("--repeat", type=int, default=os.environ.get("STYLE_TRANSFER_REPEAT", "1"),
                        help="run each scenario N times (default STYLE_TRANSFER_REPEAT, else 1)")
    parser.add_argument("--only", default=os.environ.get("STYLE_TRANSFER_ONLY", ""),
                        help="comma-separated scenario IDs, such as S1 (default STYLE_TRANSFER_ONLY, else all)")
    parser.add_argument("--real-2d", action="store_true",
                        help="require real 2D generation: the target must be released with --live-upstream")


def precheck(arguments, shape, environ):
    if arguments.repeat < 1:
        return "--repeat must be at least 1"
    known = {case[0][:2] for case in CASES}
    unknown = sorted(set(filter(None, arguments.only.split(","))) - known)
    if unknown:
        return f"unknown scenario(s) {', '.join(unknown)}; known: {', '.join(sorted(known))}"
    if arguments.real_2d and shape != "live":
        return (f"refusing to run: --real-2d needs real 2D generation, but the target's generation side is fake "
                f"(shape {shape}); release dev-test with --live-upstream and ART_AI_LIVE_ACK=1 first (user consent required)")
    return None


def body(live, report):
    live.answer_pending_choices = lambda *a, **k: False  # this script answers the proportion card itself
    print(f"INFO: target shape {live.shape}: chat is real, 2D generation is "
          f"{'real' if live.shape == 'live' else 'fake'}; every non-2D approval card is denied", flush=True)
    only = set(filter(None, live.arguments.only.split(",")))
    samples = []
    for label, style, expect_card, prompt in CASES:
        if only and label[:2] not in only:
            continue
        for attempt in range(1, live.arguments.repeat + 1):
            try:
                run_case(live, report, label, style, expect_card, prompt, attempt, samples)
            except KeyboardInterrupt:
                raise
            except Exception as error:  # one broken sample is a failure, the others still run
                report.failed(f"[{label} #{attempt}] sample error", f"{type(error).__name__}: {common.one_line(str(error), 120)}")
    for line in summary(samples):
        print(f"INFO: {line}", flush=True)


if __name__ == "__main__":
    use_agent_account_for_l5()
    sys.exit(common.execute("style-transfer-live", body, __doc__, add_arguments=add_arguments, gate="chat-live",
                            precheck=precheck))
