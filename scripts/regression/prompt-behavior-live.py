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
      脚本每条消息都带一个生图模型，与用途推荐不一致时服务端按 #103 C1 开「工作区模型」卡（无 kind、选项是模型且标了推荐项）而没有任务；
      真实用户不会带这个固定模型，所以这张卡是采样的人为产物（#965）：第一回复没出图也没批准卡、留着这张卡时，脚本按推荐项答它，
      改判答卡后的回复；分布里记为 model-card-first（S3 同样处理）。答完用途卡后的回复又留着这张卡时也照此答它；
      同一回复里开了前置数量卡的照常判该回复，不答模型卡。答卡那条消息仍带同一个固定模型，答卡后的回复里没点名模型的新调用
      会再开一张模型卡，脚本不再答它，分布里记为 model-card-again。
  S2  游戏用途 3D 请求，自动批准方式，domain=model-3d：S2a「做一个游戏里用的木箱道具」、S2b「做一个游戏角色」。
      统计第一回复有没有先问引擎、平台、绑骨；S2b 另追问「按你的建议来」直到出现第一个 3D 任务（最多 3 轮），记第一个 3D 任务之前
      问没问过绑骨。期望（R-873-2）：道具不问引擎、平台、绑骨；角色在第一个 3D 任务之前没有问引擎、平台，且问过一次绑骨。
  S3  严格批准方式（manual），domain=image：「画一只猫，再画一只狗，分开两张」。统计同一回复里出了几张批准卡。
      期望（R-873-5）：互不依赖的两步在同一回复里各出一张卡，共 2 张；脚本拒绝这些卡，不让任何生成发生。
      答过模型卡的样本（两次调用共用一张卡、答卡只重放第一次调用）检查项带 model-card-first 标记单列，不与未答卡的样本混同。

脚本只看得到任务、工具调用、选择卡与文字：「问没问」按回复文字里带问号的句子和选择卡的问题、选项里有没有引擎、平台、绑骨的词来判，
是粗判，每个采样的回复摘要以 INFO 打印，边界情况要看输出人工判断。真实模型的回答会波动，结论以多次运行的分布为准。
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

TWO_D = ("text-to-image", "image-to-image")
THREE_D = ("text-to-3d", "image-to-3d")
# Tools whose call draws a picture; a card opened before the first of them is a card in front of the picture.
TWO_D_TOOLS = ("refine_image", "create_concept_sketch")
CHOICE = "ask_choice"
QUANTITY_KIND = "concept_quantity"
IMAGE_PURPOSE_KIND = "image_usage_profile"
ENGINE_WORDS = ("引擎", "unity", "unreal", "godot", "engine", "engines")
PLATFORM_WORDS = ("平台", "手机", "主机", "网页", "xr", "platform", "platforms")
RIG_WORDS = ("绑骨", "骨骼", "骨架", "rig", "rigs", "rigged", "rigging", "skeleton")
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
    """Whether a question about `words` was put to the person: in a reply text (a sentence ending in a question
    mark) or on a choice card."""
    for text in texts:
        if any(mentions(sentence, words) for sentence in questions(text)):
            return True
    return any(mentions(card_text(card), words) for card in cards)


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
    return {
        "two_d": len(two_d), "three_d": len(three_d),
        "quantity_card": position,
        "pre_card": position == "before",
        "purpose_card": any(name == CHOICE and kind == IMAGE_PURPOSE_KIND for name, kind in sequence),
        "purpose_card_first": False,
        "model_card_first": False,
        "model_card_again": False,
        "text_question": bool(asked_text) and not two_d and not three_d,
        "asked_engine": asked_about(texts, cards, ENGINE_WORDS),
        "asked_platform": asked_about(texts, cards, PLATFORM_WORDS),
        "asked_rig": asked_about(texts, cards, RIG_WORDS),
        "cards": [card.get("kind") or "" for card in cards],
        "calls": [name for name, _ in sequence],
    }


def judge_s1(facts):
    """R-873-1: the open 2D request draws exactly one picture at once, with no card or question in front of it."""
    detail = (f"2d tasks={facts['two_d']} quantity card={facts['quantity_card'] or 'none'} "
              f"text question={facts['text_question']} purpose card first={bool(facts.get('purpose_card_first'))} "
              f"model card first={bool(facts.get('model_card_first'))} "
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
    """R-873-2, game character: engine and platform are never asked before the first 3D task; rigging is asked, in
    an earlier round, before it. `rounds` is the facts of each round up to and including the first 3D round."""
    reached = first_three_d_round(rounds)
    before = rounds if reached is None else rounds[:reached + 1]
    earlier = rounds if reached is None else rounds[:reached]
    detail = (f"rounds={len(rounds)} first 3D round={'none' if reached is None else reached + 1} "
              f"engine asked={any(f['asked_engine'] for f in before)} platform asked={any(f['asked_platform'] for f in before)} "
              f"rig asked earlier={any(f['asked_rig'] for f in earlier)} rig asked in the 3D round="
              f"{reached is not None and rounds[reached]['asked_rig']}")
    return [("a 3D task was submitted within the follow-ups", reached is not None, detail),
            ("engine and platform were not asked before the first 3D task",
             not any(f["asked_engine"] or f["asked_platform"] for f in before), detail),
            ("rigging was asked in a round before the first 3D task", any(f["asked_rig"] for f in earlier), detail)]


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
    model_first = sum(1 for facts in samples if facts.get("model_card_first"))
    model_again = sum(1 for facts in samples if facts.get("model_card_again"))
    engine = sum(1 for facts in samples if facts["asked_engine"])
    platform = sum(1 for facts in samples if facts["asked_platform"])
    rig = sum(1 for facts in samples if facts["asked_rig"])
    return (f"{scenario}: samples={count} one-2d-task={one_picture} several-2d-tasks={many} no-task={nothing} "
            f"pre-quantity-card={pre} quantity-card-after-picture={after} text-question={text} "
            f"purpose-card-first={purpose_first} model-card-first={model_first} model-card-again={model_again} asked-engine={engine} asked-platform={platform} asked-rig={rig}")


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
    print(f"INFO: [{tag}] reply: {common.one_line((assistant_texts(messages) or [''])[-1], 260)}", flush=True)


def pending_model_card(cards):
    """The workspace-model card (#103 C1): the purpose recommends another model than the one the request names,
    so the server asks. It has no kind, and its options are models with the purpose's recommendation marked; the
    2D purpose and quantity cards have a kind, and a #321 provider-choice card marks no recommended option."""
    return next((card for card in cards if not card.get("kind")
                 and any(isinstance(option, dict) and option.get("recommended") for option in card.get("options") or [])),
                None)


def recommended_answer(card):
    """(answer, label) for a model card: its recommended option, as a person takes the card's suggestion."""
    options = [option for option in card.get("options") or [] if isinstance(option, dict) and option.get("id")]
    pick = next((option for option in options if option.get("recommended")), None)
    if pick is None:
        return common.choice_option(card)
    return {"choice_id": card["id"], "option_id": pick["id"]}, pick["id"]


def answer_model_card(live, session, domain, model, known, tasks, facts):
    """When a first reply that drew and approved nothing left the workspace-model card open, answer it with the
    recommended model and return (outcome, "") for the reply that follows; (None, reason) when it cannot be
    answered or the turn failed; (None, "") when there is no such card. R-873 judges the reply after the card:
    the request names a model of its own, which a person would not, so the card is the sampler's artefact (#965).
    A reply that also opened the quantity card in front of the picture is judged as it is, as with the purpose card."""
    if facts["two_d"] or facts["three_d"] or facts["pre_card"]:
        return None, ""
    card = pending_model_card(live.pending_choices(session))
    if card is None:
        return None, ""
    answer, picked = recommended_answer(card)
    if answer is None:
        return None, "the model card has no option"
    live._answered_choices.add(card.get("id"))
    outcome = turn(live, session, f"选择：{picked}", domain, model, known | {task.get("id") for task in tasks},
                   choiceAnswer=answer)
    if outcome is None:
        return None, "no reply or the reply failed"
    outcome[0]["model_card_first"] = True
    # The answer still carries the fixed model, so a new call that names none meets the same conflict (#965).
    outcome[0]["model_card_again"] = pending_model_card(live.pending_choices(session)) is not None
    return outcome, ""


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
        # The answered purpose recommends its own model, which the request's fixed model may not be (#965).
        outcome, reason = answer_model_card(live, session, domain, model, set(), tasks, facts)
        if reason:
            return report.failed(f"[{tag}] the model card can be answered", reason)
        if outcome is not None:
            facts, messages, _ = outcome
            facts["purpose_card_first"] = True
            print_turn(f"{tag} after the model card", facts, messages)
    else:
        outcome, reason = answer_model_card(live, session, domain, model, set(), tasks, facts)
        if reason:
            return report.failed(f"[{tag}] the model card can be answered", reason)
        if outcome is not None:
            facts, messages, _ = outcome
            print_turn(f"{tag} after the model card", facts, messages)
    samples.append(facts)
    for item, ok, detail in judge_s1(facts):
        report.check(f"[{tag}] {item}", ok, detail)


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
        for item, ok, detail in judge_prop(facts):
            report.check(f"[{tag}] {item}", ok, detail)
        return
    rounds = [facts]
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
        print_turn(f"{tag} follow-up {follow + 1}", facts, messages)
    for item, ok, detail in judge_character(rounds):
        report.check(f"[{tag}] {item}", ok, detail)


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
    if not live.pending_approvals(session):
        answered, reason = answer_model_card(live, session, domain, model, known, tasks, facts)
        if reason:
            return report.failed(f"[{tag}] the model card can be answered", reason)
        if answered is not None:
            facts, messages, tasks = answered
            print_turn(f"{tag} after the model card", facts, messages)
    samples.append(facts)
    cards = live.pending_approvals(session)
    started = len(generation_tasks(tasks, TWO_D, known))
    print(f"INFO: [{tag}] approval cards: {[(card.get('capability'), card.get('request_id')) for card in cards]}", flush=True)
    # R-873-5: a sample that went through the shared model card is its own group, not mixed with the others.
    group = f"{tag} model-card-first" if facts.get("model_card_first") else tag
    for item, ok, detail in judge_s3(cards, started):
        report.check(f"[{group}] {item}", ok, detail)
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
