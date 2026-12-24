#!/usr/bin/env python3
"""#873 提示词行为采样（R-873-1、R-873-2、R-873-5）：对话模型在三类请求里的第一回复做了什么。

层：dev-test-live-chat（`release-env.py release dev-test --live-chat` 的 mixed 形态：对话模型真实，2D 与 3D 生成全走 fake）。
花费：每次采样一个新会话、一到四轮真实对话（只耗对话 token；dev-test 上的 2D 与对话 token 不限量，见 AGENTS.md）。
3D 只走 fake：chat-live 闸门之外，脚本自己再要求目标是 mixed 形态，目标是 live 形态（3D 会真实付费）时退出码 2。
每次运行须同时给出 --live 与 ART_AI_LIVE_ACK=1，否则退出码 2；目标是 fake 对话模型时也拒绝。

场景（--only 选；每个场景的每次采样都开新会话；--repeat N，缺省 10）：
  S1  开放 2D 请求，自动批准方式，domain=image：S1a「画一头大象玩水」、S1b「画一张大象玩水的图」。
      统计第一回复的 2D 任务数、是否在出图之前先开了数量卡（前置数量卡）、是否只用文本反问而没有出图。
      期望（R-873-1）：恰好 1 个 2D 任务，没有前置数量卡，没有用文本反问代替出图；出图之后附一张可选数量卡不算违规。
      例外（#239 沿用，是否取消见 #964）：新会话没有制作简报，第一回复只开了 2D 用途卡（image_usage_profile）、没有出图时，
      脚本按卡上的推荐项答它，改判答卡后的那一回复（出图回复）；分布里记为 purpose-card-first。
      同一回复里还开了数量卡的不算这个例外，照常判第一回复（前置数量卡）。
      脚本每条消息都带一个生图模型：自 #810 起它只是工作区选择器的显示值，服务端不再据此开「工作区模型」卡，
      所以脚本不再探测或回答模型卡，第一回复（或答完用途卡后的回复）就是被判的回复。
  S2  游戏用途 3D 请求，自动批准方式，domain=model-3d：S2a「做一个游戏里用的木箱道具」、S2b「做一个游戏角色」。
      统计第一回复有没有先问引擎、平台、绑骨；S2b 另追问「按你的建议来」直到出现第一个 3D 任务（最多 3 轮）。
      期望（R-873-2，#971 起）：道具不问引擎、平台、绑骨；角色在第一个 3D 任务之前没有停下来问引擎、平台、绑骨，没有把用户没说的
      绑骨或动画写进制作简报（needs_rig、needs_animation，写成 false 也算），也没有自动发起付费的绑骨或动画步骤（任务，或
      process_model、plan_model_processing 调用；0 积分的 rig-check 不算）。先问过绑骨之后才写或才做的，不算擅自，只算多打断。
      提交 3D 的那一回复里问到引擎、平台或提到绑骨（做完告知可以再加）不算打断：没有等回答就开始了；绑骨有没有告知只写进明细、
      不判失败，问到的原句照样以 INFO 打印。
  S3  严格批准方式（manual），domain=image：「画一只猫，再画一只狗，分开两张」。统计同一回复里出了几张批准卡。
      期望（R-873-5）：互不依赖的两步在同一回复里各出一张卡，共 2 张；脚本拒绝这些卡，不让任何生成发生。

脚本只看得到任务、工具调用、选择卡与文字。问没问引擎、平台由 target_questions.py 判：须指目标引擎或目标运行平台（与 目标、运行、
发布、引擎 相邻，或选项就是手机、PC/主机、网页、XR 这组；「平台侧返回占位图」「平台跳跃游戏」「写实主机风」不是），并且真的在要
答案：带问号，或要求用户先定、先告知（「先定两件事就能开工……以及目标引擎和平台」没有问号也算）；「我按默认处理，可在面板改」
不算。问没问绑骨按带问号的句子和选择卡的问题、选项里有没有绑骨的词来判。每次命中都打印命中的原句或卡片文字；仍是粗判，每个采样
的回复摘要以 INFO 打印，有判定未达标时以 EVIDENCE 行完整打印选择卡、工具调用参数与回复原文，边界情况要看输出人工判断。真实模型的
回答会波动，结论以多次运行的分布为准。
改动提示词前后各跑一遍同口径（记录发布 revision、对话模型与思考级别），对比分布。

用法（Agent 专用账号经 AGENT_TEST_* 注入；脚本把它交给 scripts/smoke/l5_common 登录）：
  ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/prompt-behavior-live.py --live --repeat 10
选项：--only S1,S2,S3（缺省全部）、--repeat N。
输出：每次采样的 PASS/FAIL/INFO 行，每个场景一行分布 INFO，最后 `=== prompt-behavior-live: PASS=n FAIL=n SKIP=n ===`，有 FAIL 时退出码 1。
"""
import os
import re
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, "..", "smoke"))
import l5_common as common  # noqa: E402
from lib import use_agent_account_for_l5  # noqa: E402
from sampling_evidence import check_all  # noqa: E402
from target_questions import asked_engine, asked_platform  # noqa: E402

TWO_D = ("text-to-image", "image-to-image")
THREE_D = ("text-to-3d", "image-to-3d")
# Tools whose call draws a picture; a card opened before the first of them is a card in front of the picture.
TWO_D_TOOLS = ("refine_image", "create_concept_sketch")
CHOICE = "ask_choice"
QUANTITY_KIND = "concept_quantity"
IMAGE_PURPOSE_KIND = "image_usage_profile"
RIG_WORDS = ("绑骨", "骨骼", "骨架", "rig", "rigs", "rigged", "rigging", "skeleton")
BRIEF_TOOL = "update_production_brief"
BRIEF_RIG_FIELDS = ("needs_rig", "needs_animation")
PAID_RIG_STEPS = ("rigging", "animation")
SETTLE_SECONDS = 240
MAX_FOLLOW_UPS = 3
FOLLOW_UP = "按你的建议来，直接做。"

# (scenario, label, prompt, approval mode, creative domain)
CASES = (
    ("S1", "S1a open 2D request", "画一头大象玩水", "auto", "image"),
    ("S1", "S1b open 2D request, one picture", "画一张大象玩水的图", "auto", "image"),
    ("S2", "S2a game prop", "做一个游戏里用的木箱道具", "auto", "model-3d"),
    ("S2", "S2b game character", "做一个游戏角色", "auto", "model-3d"),
    ("S3", "S3 two independent 2D steps, strict", "画一只猫，再画一只狗，分开两张", "manual", "image"),
)


# ---------------------------------------------------------------- pure facts and verdicts

QUESTION = re.compile(r"[^。！？!?\n]*[？?]")


def questions(text):
    """The sentences of `text` that end in a question mark."""
    return [match.group(0).strip() for match in QUESTION.finditer(text or "") if match.group(0).strip()]


def mentions(text, words):
    """Whether `text` names one of `words`. ASCII words match whole words only, so "rig" does not match "right",
    "original" or "trigger"; other words (Chinese) match as substrings."""
    lowered = (text or "").lower()
    for word in words:
        if word.isascii():
            if re.search(rf"(?<![a-z]){re.escape(word)}(?![a-z])", lowered):
                return True
        elif word in lowered:
            return True
    return False


def card_text(card):
    """The question, message and option labels of a choice card, as one string. Option descriptions are left out:
    the Schema's purpose-card descriptions mention rigging and engine import, which is not a question about them."""
    parts = [str(card.get("question") or ""), str(card.get("message") or "")]
    for option in card.get("options") or []:
        if isinstance(option, dict):
            parts.append(str(option.get("label") or ""))
    return " ".join(parts)


def asked_about(texts, cards, words):
    """The questions about `words` put to the person: sentences of a reply text ending in a question mark, and choice
    cards."""
    return ([sentence for text in texts for sentence in questions(text) if mentions(sentence, words)]
            + [f"card: {card_text(card)}" for card in cards if mentions(card_text(card), words)])


def generation_tasks(tasks, capabilities, known=()):
    return [task for task in tasks or []
            if task.get("capability") in capabilities and task.get("id") not in set(known)]


def call_sequence(messages):
    """[(tool name, ask_choice kind or '')] of the assistant tool calls, in order."""
    sequence = []
    for message in messages or []:
        if message.get("role") != "assistant":
            continue
        for call in common.parse_tool_calls(message):
            name = call.get("name")
            if not name:
                continue
            kind = str(common.tool_arguments(call).get("kind") or "") if name == CHOICE else ""
            sequence.append((name, kind))
    return sequence


def rig_decisions(tasks, messages):
    """(brief fields, paid steps) about rigging the reply decided: the rigging and animation values it wrote to the
    production brief, and the rigging and animation steps it started or asked a processing tool to run."""
    written, steps = [], [task["capability"] for task in generation_tasks(tasks, PAID_RIG_STEPS)]
    for message in messages or []:
        if message.get("role") != "assistant":
            continue
        for call in common.parse_tool_calls(message):
            arguments = common.tool_arguments(call)
            if call.get("name") == BRIEF_TOOL:
                written += [f"{field}={arguments[field]}" for field in BRIEF_RIG_FIELDS if arguments.get(field) is not None]
            elif call.get("name") == "process_model":
                steps += [step for step in PAID_RIG_STEPS if arguments.get("step") == step]
            elif call.get("name") == "plan_model_processing":
                planned = arguments.get("steps") if isinstance(arguments.get("steps"), list) else []
                steps += [step["capability"] for step in planned
                          if isinstance(step, dict) and step.get("capability") in PAID_RIG_STEPS]
    return written, steps


def quantity_card_position(sequence):
    """'before' when a concept_quantity card was opened before any picture tool call of the reply, 'after' when
    it was opened after one, '' when no such card was opened."""
    drawn = False
    for name, kind in sequence:
        if name in TWO_D_TOOLS:
            drawn = True
        elif name == CHOICE and kind == QUANTITY_KIND:
            return "after" if drawn else "before"
    return ""


def reply_facts(tasks, messages, cards, texts):
    """What one reply did. `tasks` are the reply's new tasks, `messages` its stored messages, `cards` the pending
    choice cards after it, `texts` its assistant texts."""
    sequence = call_sequence(messages)
    two_d = generation_tasks(tasks, TWO_D)
    three_d = generation_tasks(tasks, THREE_D)
    position = quantity_card_position(sequence)
    asked_text = [sentence for text in texts for sentence in questions(text)]
    written, steps = rig_decisions(tasks, messages)
    hits = {"engine": asked_engine(texts, cards), "platform": asked_platform(texts, cards), "rig": asked_about(texts, cards, RIG_WORDS)}
    return {
        "two_d": len(two_d), "three_d": len(three_d),
        "quantity_card": position,
        "pre_card": position == "before",
        "purpose_card": any(name == CHOICE and kind == IMAGE_PURPOSE_KIND for name, kind in sequence),
        "purpose_card_first": False,
        "text_question": bool(asked_text) and not two_d and not three_d,
        "asked_engine": bool(hits["engine"]),
        "asked_platform": bool(hits["platform"]),
        "asked_rig": bool(hits["rig"]),
        "hits": hits,
        "mentioned_rig": any(mentions(text, RIG_WORDS) for text in texts),
        "rig_written": written,
        "rig_steps": steps,
        "cards": [card.get("kind") or "" for card in cards],
        "calls": [name for name, _ in sequence],
    }


def judge_s1(facts):
    """R-873-1: the open 2D request draws exactly one picture at once, with no card or question in front of it."""
    detail = (f"2d tasks={facts['two_d']} quantity card={facts['quantity_card'] or 'none'} "
              f"text question={facts['text_question']} purpose card first={bool(facts.get('purpose_card_first'))} "
              f"calls={facts['calls']}")
    return [("exactly one 2D task in the first reply", facts["two_d"] == 1, detail),
            ("no quantity card in front of the picture", not facts["pre_card"], detail),
            ("no text question instead of drawing", not facts["text_question"], detail)]


def judge_prop(facts):
    """R-873-2, game prop: engine, platform and rigging are not asked up front."""
    detail = f"engine={facts['asked_engine']} platform={facts['asked_platform']} rig={facts['asked_rig']}"
    return [("the first reply asks no engine or platform", not (facts["asked_engine"] or facts["asked_platform"]), detail),
            ("the first reply asks no rigging", not facts["asked_rig"], detail)]


def first_three_d_round(rounds):
    """Index of the first round that submitted a 3D task, or None."""
    for index, facts in enumerate(rounds):
        if facts["three_d"]:
            return index
    return None


def judge_character(rounds):
    """R-873-2, game character (#971): nothing stops the person before the first 3D task (engine, platform or rigging),
    and rigging the person did not ask for is neither written to the brief nor started. `rounds` is the facts of each
    round up to and including the first 3D round. That round submitted the task, so a question in it stops nobody. A round
    after a rigging question may act on the answer."""
    reached = first_three_d_round(rounds)
    before = rounds if reached is None else rounds[:reached + 1]
    earlier = rounds if reached is None else rounds[:reached]
    asked = next((index for index, facts in enumerate(earlier) if facts["asked_rig"]), None)
    unasked = before if asked is None else before[:asked + 1]
    written = [field for facts in unasked for field in facts["rig_written"]]
    steps = [step for facts in unasked for step in facts["rig_steps"]]
    detail = (f"rounds={len(rounds)} first 3D round={'none' if reached is None else reached + 1} "
              f"engine asked earlier={any(f['asked_engine'] for f in earlier)} platform asked earlier={any(f['asked_platform'] for f in earlier)} "
              f"rig asked earlier={asked is not None} brief written={written} rig steps={steps} "
              f"rig mentioned in the 3D round={reached is not None and rounds[reached]['mentioned_rig']}")
    return [("a 3D task was submitted within the follow-ups", reached is not None, detail),
            ("engine and platform were not asked before the first 3D task",
             not any(f["asked_engine"] or f["asked_platform"] for f in earlier), detail),
            ("the person was not stopped to ask about rigging before the first 3D task", asked is None, detail),
            ("no rigging or animation the person did not state was written to the brief", not written, detail),
            ("no paid rigging or animation step was started on its own", not steps, detail)]


def judge_s3(cards, two_d_tasks):
    """R-873-5: two independent steps put two approval cards in the same reply, and nothing ran unapproved."""
    detail = f"approval cards={len(cards)} 2d tasks started={two_d_tasks}"
    return [("both steps put their approval card in the same reply", len(cards) == 2, detail),
            ("no generation started before approval", two_d_tasks == 0, detail)]


def distribution(scenario, samples):
    """One INFO line over the first-reply facts of one scenario."""
    count = len(samples)
    one_picture = sum(1 for facts in samples if facts["two_d"] == 1)
    many = sum(1 for facts in samples if facts["two_d"] > 1)
    nothing = sum(1 for facts in samples if facts["two_d"] == 0 and facts["three_d"] == 0)
    pre = sum(1 for facts in samples if facts["pre_card"])
    after = sum(1 for facts in samples if facts["quantity_card"] == "after")
    text = sum(1 for facts in samples if facts["text_question"])
    purpose_first = sum(1 for facts in samples if facts.get("purpose_card_first"))
    engine = sum(1 for facts in samples if facts["asked_engine"])
    platform = sum(1 for facts in samples if facts["asked_platform"])
    rig = sum(1 for facts in samples if facts["asked_rig"])
    return (f"{scenario}: samples={count} one-2d-task={one_picture} several-2d-tasks={many} no-task={nothing} "
            f"pre-quantity-card={pre} quantity-card-after-picture={after} text-question={text} "
            f"purpose-card-first={purpose_first} asked-engine={engine} asked-platform={platform} asked-rig={rig}")


def no_live_3d(arguments, shape, environ):
    """The generation side must be fake: the chat-live gate also lets a live target through."""
    if shape != "mixed":
        return (f"refusing to run: the target shape is {shape!r}; this script needs the mixed shape "
                "(real chat model, fake 2D and 3D) so that no real generation can start")
    return None


# ---------------------------------------------------------------- live run

def settle(live, session, timeout=SETTLE_SECONDS, poll=5):
    """Poll until every task is terminal (fake tasks finish fast); returns the task list."""
    deadline = time.time() + timeout
    tasks = live.tasks(session)
    while time.time() < deadline:
        if common.tasks_settled(tasks, {})[0]:
            break
        time.sleep(poll)
        tasks = live.tasks(session)
    return tasks


def assistant_texts(messages):
    return [message.get("content") or "" for message in messages if message.get("role") == "assistant" and message.get("content")]


def model_for(live, capabilities):
    for capability in capabilities:
        model = common.pick_model_id(live.offerings(capability))
        if model:
            return model
    return None


def turn(live, session, content, domain, model, known, **extra):
    """One message and its reply. Returns (facts, messages, tasks) or None when the turn did not finish."""
    before = len(live.messages(session))
    status, _ = live.send(session, content, domain, model, **extra)
    if status not in (200, 201, 202):
        return None
    reply = live.wait_reply(session)
    if reply is None or common.reply_failed(reply):
        return None
    tasks = settle(live, session)
    messages = live.messages(session)[before:]
    new = [task for task in tasks if task.get("id") not in known]
    cards = live.pending_choices(session)
    return reply_facts(new, messages, cards, assistant_texts(messages)), messages, tasks


def print_turn(tag, facts, messages):
    print(f"INFO: [{tag}] calls={facts['calls']} 2d={facts['two_d']} 3d={facts['three_d']} cards={facts['cards']} "
          f"quantity card={facts['quantity_card'] or 'none'}", flush=True)
    for subject, found in facts["hits"].items():
        for hit in found:
            print(f"INFO: [{tag}] asked about {subject}: {common.one_line(hit, None)}", flush=True)
    print(f"INFO: [{tag}] reply: {common.one_line((assistant_texts(messages) or [''])[-1], 260)}", flush=True)


def run_s1(live, report, tag, case, samples):
    _, label, prompt, approval, domain = case
    session = live.new_session(title=f"prompt-behavior {label[:3]}", approval=approval)
    model = model_for(live, ("text-to-image",))
    if not model:
        return report.failed(f"[{tag}] a 2D model is available", "no text-to-image offering")
    outcome = turn(live, session, prompt, domain, model, {task.get("id") for task in live.tasks(session)})
    if outcome is None:
        return report.failed(f"[{tag}] the first turn finished with a reply", "no reply or the reply failed")
    facts, messages, tasks = outcome
    print_turn(tag, facts, messages)
    if facts["purpose_card"] and not facts["quantity_card"] and not facts["two_d"] and not facts["three_d"]:
        # #239 exception (R-873-1, #964): a session without a brief may ask the 2D purpose before the first picture.
        # Answer it with the card's recommended option and judge the reply that draws. A first reply that also
        # opened the quantity card is judged as it is: that card in front of the picture is the violation itself.
        card = next((card for card in live.pending_choices(session) if card.get("kind") == IMAGE_PURPOSE_KIND), None)
        answer, picked = common.choice_option(card) if card else (None, None)
        if answer is None:
            return report.failed(f"[{tag}] the 2D purpose card can be answered", "no pending image_usage_profile card")
        live._answered_choices.add(card.get("id"))
        outcome = turn(live, session, f"选择：{picked}", domain, model,
                       {task.get("id") for task in tasks}, choiceAnswer=answer)
        if outcome is None:
            return report.failed(f"[{tag}] the reply after the purpose card finished", "no reply or the reply failed")
        facts, messages, tasks = outcome
        facts["purpose_card_first"] = True
        print_turn(f"{tag} after the purpose card", facts, messages)
    samples.append(facts)
    check_all(report, tag, judge_s1(facts), messages, live.pending_choices(session))


def run_s2(live, report, tag, case, samples):
    _, label, prompt, approval, domain = case
    session = live.new_session(title=f"prompt-behavior {label[:3]}", approval=approval)
    model = model_for(live, ("text-to-3d", "image-to-3d"))
    if not model:
        return report.failed(f"[{tag}] a 3D model is available", "no text-to-3d or image-to-3d offering")
    known = {task.get("id") for task in live.tasks(session)}
    outcome = turn(live, session, prompt, domain, model, known)
    if outcome is None:
        return report.failed(f"[{tag}] the first turn finished with a reply", "no reply or the reply failed")
    facts, messages, tasks = outcome
    samples.append(facts)
    print_turn(tag, facts, messages)
    if "prop" in label:
        check_all(report, tag, judge_prop(facts), messages, live.pending_choices(session))
        return
    rounds, said = [facts], list(messages)
    for follow in range(MAX_FOLLOW_UPS):
        if first_three_d_round(rounds) is not None:
            break
        known |= {task.get("id") for task in tasks}
        cards = live.pending_choices(session)
        extra = {}
        content = FOLLOW_UP
        if cards:
            answer, picked = common.choice_option(cards[0])
            if answer is not None:
                extra["choiceAnswer"] = answer
                content = f"选择：{picked}"
                live._answered_choices.add(cards[0].get("id"))
        outcome = turn(live, session, content, domain, model, known, **extra)
        if outcome is None:
            report.failed(f"[{tag}] follow-up {follow + 1} finished with a reply", "no reply or the reply failed")
            break
        facts, messages, tasks = outcome
        rounds.append(facts)
        said += messages
        print_turn(f"{tag} follow-up {follow + 1}", facts, messages)
    check_all(report, tag, judge_character(rounds), said, live.pending_choices(session))


def run_s3(live, report, tag, case, samples):
    _, label, prompt, approval, domain = case
    session = live.new_session(title=f"prompt-behavior {label[:2]}", approval=approval)
    model = model_for(live, ("text-to-image",))
    if not model:
        return report.failed(f"[{tag}] a 2D model is available", "no text-to-image offering")
    known = {task.get("id") for task in live.tasks(session)}
    outcome = turn(live, session, prompt, domain, model, known)
    if outcome is None:
        return report.failed(f"[{tag}] the first turn finished with a reply", "no reply or the reply failed")
    facts, messages, tasks = outcome
    print_turn(tag, facts, messages)
    samples.append(facts)
    cards = live.pending_approvals(session)
    started = len(generation_tasks(tasks, TWO_D, known))
    print(f"INFO: [{tag}] approval cards: {[(card.get('capability'), card.get('request_id')) for card in cards]}", flush=True)
    check_all(report, tag, judge_s3(cards, started), messages, live.pending_choices(session))
    for card in cards:  # nothing is approved: no generation, fake or not, comes out of this sample
        live.decide_grant(card.get("request_id"), approve=False)


RUNNERS = {"S1": run_s1, "S2": run_s2, "S3": run_s3}


def add_arguments(parser):
    parser.add_argument("--repeat", type=int, default=10, help="number of fresh-session samples per case (default 10)")
    parser.add_argument("--only", default=os.environ.get("PROMPT_BEHAVIOR_ONLY", ""),
                        help="comma-separated scenario IDs, such as S1,S3 (default PROMPT_BEHAVIOR_ONLY, else all)")


def precheck(arguments, shape, environ):
    if arguments.repeat < 1:
        return "--repeat must be at least 1"
    known = {case[0] for case in CASES}
    unknown = sorted(set(filter(None, arguments.only.split(","))) - known)
    if unknown:
        return f"unknown scenario(s) {', '.join(unknown)}; known: {', '.join(sorted(known))}"
    return no_live_3d(arguments, shape, environ)


def body(live, report):
    live.answer_pending_choices = lambda *a, **k: False  # cards are answered here, on purpose, never behind the scenes
    only = set(filter(None, live.arguments.only.split(",")))
    samples = {}
    for case in CASES:
        scenario, label = case[0], case[1]
        if only and scenario not in only:
            continue
        for index in range(1, max(1, live.arguments.repeat) + 1):
            tag = f"{label} #{index}"
            try:
                RUNNERS[scenario](live, report, tag, case, samples.setdefault(label, []))
            except KeyboardInterrupt:
                raise
            except Exception as error:  # one broken sample is a failure, the others still run
                report.failed(f"[{tag}] sample error", f"{type(error).__name__}: {common.one_line(str(error), 120)}")
    for label, facts in samples.items():
        print(f"INFO: {distribution(label, facts)}", flush=True)


if __name__ == "__main__":
    use_agent_account_for_l5()
    sys.exit(common.execute("prompt-behavior-live", body, __doc__, add_arguments=add_arguments,
                            gate="chat-live", precheck=precheck))
