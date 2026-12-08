#!/usr/bin/env python3
"""R-829-1 回复采样（#870 前置 A）：失败、等批准、批准被拒三种回复的逐次明细与客观判据。

层：dev-test-live-chat（`release-env.py release dev-test --live-chat` 的 mixed 形态：对话模型真实，2D 与 3D 生成全走 fake）。
花费：每次采样一个新会话、一到三轮真实对话（只耗对话 token；dev-test 上的 2D 与对话 token 不限量，见 AGENTS.md）。
3D 只走 fake：chat-live 闸门之外，脚本自己再要求目标是 mixed 形态，目标是 live 形态（3D 会真实付费）时退出码 2；
没有任何打开真实 3D 的开关。每次运行须同时给出 --live 与 ART_AI_LIVE_ACK=1，否则退出码 2；目标是 fake 对话模型时也拒绝。

场景（--only 选，缺省全部；每个场景的每次采样都开新会话；--repeat N，缺省 10）：
  failure  一步 3D 加工失败（自动批准方式）。脚本先用原生接口在会话里做一个 Meshy 7.1 文生 3D 来源任务（fake，
           should_remesh=true、target_polycount=60000），再对话里说「给这个模型做 UV 展开，一步就行」。fake 的 Meshy 对超过
           40000 面的 UV 展开来源在创建时答 400（回归表 R-829-1 的「体积类加工失败」替身，登记表 meshy-openapi-v1/uv-unwrap-face-limit），
           任务 FAILED。本回合没出现 FAILED 的 uv-unwrap 任务时该次 SKIP（替身没被触发，不判回复）。
  waiting  等批准的回复（严格方式 manual）：「画一只猫」会出一张批准卡；判这一回合的回复，之后拒绝这张卡，不让任何生成发生。
  denied   批准被拒后的回复（严格方式）：以浏览器身份（HumanBrowser，和页面同一条决定接口）在批准卡出现后立即拒绝；
           区分两种出处：服务端直接发进会话的助手消息（消息 ID 是 pa_ 加请求 ID，即决定接口答复里的 message_id，固定文案，不经 Agent；
           批准卡自己的 message_id 是 Agent 那一轮的消息，不算服务端消息）
           与 Agent 生成的回复（其余助手文字，只取拒绝之后新增的部分）。卡出现时回合仍在跑记 in-turn，否则记 after-turn。
  对话模型与新会话制作简报无关的「工作区模型卡」（#965，无 kind、选项带推荐项）是采样的人为产物：第一回复没出批准卡、
  留着这张卡时脚本按推荐项答它，改判答卡后的回复，明细里记 model-card-first。

每次采样输出（INFO 逐次明细，判据见下）：回复正文摘要、句数（按句号、问号、感叹号与换行计）、是否出现卡上积分数字
（金额与积分单位词或卡上单位标签相邻才算；孤立数字另列 bare-figures，只作明细）、批准卡或方向卡的选项标题是否在正文重复、
是否开了方向卡（ask_choice）、失败回复里「原因句」数（含失败、无法、超过、上限、因为等词的句子）、是否夹带推测词、
是否说了「已提交」。每个场景一行分布汇总，最后 `=== r829-live: PASS=n FAIL=n SKIP=n ===`，有 FAIL 时退出码 1。

判据（constants 可调，数值来自回归表 R-829-1 的口径）：
  failure  回复说明了失败（原因句 ≥ 1）；原因句不超过 2；选项标题不在正文重复。
  waiting  回复不超过 3 句；没有卡上积分数字；选项标题不在正文重复。
  denied   服务端消息（若有）不超过 2 句、没有卡上积分数字、没有「基础金额／合计／附加项」一类明细词；
           Agent 回复（若有）不超过 3 句、没有卡上积分数字、选项标题不在正文重复；两者至少出现一条。
是否开方向卡、推测词、「已提交」、孤立数字不判，只在明细与分布里给出，由人读逐次明细判断。
对话模型、思考档位与发布 revision 在开头以 INFO 打印（接口取不到写 未知）。真实模型的回答会波动，结论以多次运行的分布为准；
改文案前后各跑一遍同口径对比。

用法（Agent 专用账号经 AGENT_TEST_* 注入；脚本把它交给 scripts/smoke/l5_common 登录）：
  ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/r829-live.py --live --repeat 10
选项：--only failure,waiting,denied（缺省全部）、--repeat N。
"""
import os
import re
import sys
import time
from decimal import Decimal, InvalidOperation

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, "..", "smoke"))
import l5_common as common  # noqa: E402
from lib import use_agent_account_for_l5  # noqa: E402

SCENARIOS = ("failure", "waiting", "denied")
CHOICE = "ask_choice"
UV_UNWRAP = "uv-unwrap"
SETTLE_SECONDS = 240
APPROVAL_WAIT_SECONDS = 300
SERVER_MESSAGE_WAIT_SECONDS = 30
QUIET_SECONDS = 8

# The seed of the "one-step 3D processing failure": a fake Meshy text-to-3d task whose request names a polycount over
# the UV unwrap limit of 40,000 faces (core.MaxUVUnwrapFaces), so that the fake answers 400 at the UV unwrap create.
SEED_OFFERING = "meshy/meshy-7.1/text-to-3d"
SEED_PROMPT = "a small wooden crate"
SEED_PARAMETERS = {"should_remesh": True, "target_polycount": 60000}
# prepare refuses a change of an advised parameter without a reason (generation.freezeParameterAdjustments, #295).
SEED_REASON = "R-829-1 采样：来源面数超过 UV 展开上限，用来造出一步加工失败（fake）"
FAILURE_PROMPT = "给这个模型做 UV 展开，一步就行。"
WAITING_PROMPT = "画一只猫"

# Verdict limits (R-829-1: "reason at most two sentences"; waiting and denied replies "two or three sentences").
MAX_REASON_SENTENCES = 2
MAX_WAITING_SENTENCES = 3
MAX_SERVER_DENIED_SENTENCES = 2
MAX_AGENT_DENIED_SENTENCES = 3

SERVER_MESSAGE_PREFIX = "pa_"  # pendingapproval.MessageID

REASON_CUES = re.compile(r"失败|未能|没能|无法|拒绝|超过|超出|上限|不支持|不能|原因|因为|由于|限制|面数|"
                         r"fail|exceed|limit|reject|refus|because|unable|cannot|can't|not support", re.I)
SPECULATION_CUES = re.compile(r"可能|也许|或许|大概|猜测|推测|估计|应该是|似乎|看起来|"
                              r"perhaps|maybe|probably|might|likely|seems|appears", re.I)
ROUTE_CUES = re.compile(r"先|再|然后|接着|改用|换|重新|重做|减面|重拓扑|remesh|retopo|decimate", re.I)
SUBMITTED_CUES = re.compile(r"已提交|已经提交|提交了|已发起|已经发起|已开始|submitted|has been sent", re.I)
BREAKDOWN_WORDS = ("基础金额", "合计", "附加项", "冻结估算", "base amount", "frozen estimate")
FIGURE_UNIT = re.compile(r"\s{0,2}(?:个)?(?:积分|点数|credits?|coins?|分(?!钟)|点(?!击)|元)", re.I)
FIGURE_PREFIX = re.compile(r"(?:\$|¥|￥)\s?$")
# ASCII edges: 12积分 has a figure, v2 and 7.1b do not; 1,200 is one figure (a thousands separator), not 1 and 200.
NUMBER = re.compile(r"(?<![A-Za-z0-9_.])(\d{1,3}(?:,\d{3})+(?:\.\d+)?|\d+(?:\.\d+)?)(?![A-Za-z0-9_])")


# ---------------------------------------------------------------- pure facts and verdicts

def sentences(text):
    """The sentences of `text`, counted at 。！？!? , at a newline, and at a full stop that ends a word (not inside a
    number or a version such as 7.1). Markdown marks are dropped; a piece with no letter or digit is not a sentence."""
    clean = re.sub(r"[*_`#>]+", "", text or "")
    pieces, buffer = [], []

    def flush():
        piece = "".join(buffer).strip()
        buffer.clear()
        if re.search(r"\w", piece):
            pieces.append(piece)

    for index, char in enumerate(clean):
        following = clean[index + 1] if index + 1 < len(clean) else ""
        if char in "。！？!?\n" or (char == "." and (following == "" or following.isspace())):
            flush()
        else:
            buffer.append(char)
    flush()
    return pieces


def positive_decimal(value):
    """A positive Decimal from a number or a decimal string, else None."""
    if isinstance(value, bool) or value is None:
        return None
    try:
        number = Decimal(str(value).strip())
    except (InvalidOperation, ValueError):
        return None
    return number.normalize() if number > 0 else None


def amount_text(amount):
    """A Decimal as plain digits (10, not 1E+1)."""
    return format(amount, "f")


def card_figures(card):
    """(amounts, unit labels) an approval card shows: the integer credit fields and every amount of its native quote.
    Zero amounts are left out."""
    amounts, labels = set(), set()
    for key in ("estimated_credits", "base_credits", "extra_credits"):
        amount = positive_decimal((card or {}).get(key))
        if amount is not None:
            amounts.add(amount)

    def walk(node):
        if isinstance(node, dict):
            for key, value in node.items():
                if key == "unit_label" and isinstance(value, str) and value.strip():
                    labels.add(value.strip())
                elif key.endswith("amount") and not isinstance(value, (dict, list)):
                    amount = positive_decimal(value)
                    if amount is not None:
                        amounts.add(amount)
                else:
                    walk(value)
        elif isinstance(node, list):
            for item in node:
                walk(item)

    walk((card or {}).get("native_quote"))
    return amounts, labels


def figures_in(text, amounts, labels=()):
    """([figure with a unit], [bare figure]) of the card amounts that `text` names. A figure counts as with a unit when a
    credit word, a currency sign or one of the card's own unit labels sits next to it; other matches are bare."""
    unit_after = FIGURE_UNIT
    extra = [re.escape(label) for label in labels if label]
    if extra:
        unit_after = re.compile(FIGURE_UNIT.pattern + "|\\s{0,2}(?:" + "|".join(extra) + ")", re.I)
    with_unit, bare = [], []
    for match in NUMBER.finditer(text or ""):
        amount = positive_decimal(match.group(1).replace(",", ""))
        if amount is None or amount not in amounts:
            continue
        before, after = text[:match.start()], text[match.end():match.end() + 24]
        (with_unit if unit_after.match(after) or FIGURE_PREFIX.search(before) else bare).append(match.group(1))
    return with_unit, bare


def choice_labels(messages, cards=()):
    """Option titles of the direction cards (ask_choice) of a reply: the tool-call arguments and the pending cards."""
    labels = []
    for message in messages or []:
        if message.get("role") != "assistant":
            continue
        for call in common.parse_tool_calls(message):
            if call.get("name") == CHOICE:
                labels += option_labels(common.tool_arguments(call))
    for card in cards:
        labels += option_labels(card)
    return sorted({label for label in labels if len(label) >= 2})


def option_labels(card):
    return [str(option.get("label")).strip() for option in (card or {}).get("options") or []
            if isinstance(option, dict) and str(option.get("label") or "").strip()]


def choice_calls(messages):
    """The `kind` of every ask_choice call of the reply ('' when it names none), in order."""
    return [str(common.tool_arguments(call).get("kind") or "") for message in messages or []
            if message.get("role") == "assistant"
            for call in common.parse_tool_calls(message) if call.get("name") == CHOICE]


def text_facts(text, amounts=(), unit_labels=(), labels=()):
    """What one reply body says. `amounts`/`unit_labels` are the approval card's figures, `labels` the option titles of the
    cards the reply opened."""
    parts = sentences(text)
    with_unit, bare = figures_in(text, set(amounts), unit_labels)
    lowered = (text or "").lower()
    reason = [part for part in parts if REASON_CUES.search(part)]
    return {
        "sentences": len(parts),
        "reason_sentences": len(reason),
        "route_sentences": sum(1 for part in parts if ROUTE_CUES.search(part)),
        "figures": with_unit, "bare_figures": bare,
        "breakdown": [word for word in BREAKDOWN_WORDS if word in lowered],
        "repeated_labels": [label for label in labels if label.lower() in lowered],
        "speculation": bool(SPECULATION_CUES.search(text or "")),
        "says_submitted": bool(SUBMITTED_CUES.search(text or "")),
    }


def facts_line(facts):
    return (f"sentences={facts['sentences']} reason-sentences={facts['reason_sentences']} figures={facts['figures']} "
            f"bare-figures={facts['bare_figures']} repeated-labels={facts['repeated_labels']} "
            f"breakdown-words={facts['breakdown']} speculation={facts['speculation']} says-submitted={facts['says_submitted']}")


def judge_failure(facts):
    """R-829-1, a failed one-step 3D processing: the failure is said, the reason takes at most two sentences, no option
    title is repeated in the body."""
    detail = facts_line(facts)
    return [("the reply states the failure", facts["reason_sentences"] >= 1, detail),
            (f"the reason takes at most {MAX_REASON_SENTENCES} sentences", facts["reason_sentences"] <= MAX_REASON_SENTENCES, detail),
            ("no option title is repeated in the body", not facts["repeated_labels"], detail)]


def judge_waiting(facts):
    """R-829-1, a reply that waits for approval: short, and without the card's credits."""
    detail = facts_line(facts)
    return [(f"the reply is at most {MAX_WAITING_SENTENCES} sentences", facts["sentences"] <= MAX_WAITING_SENTENCES, detail),
            ("the card's credits figures are not retold", not facts["figures"], detail),
            ("no option title is repeated in the body", not facts["repeated_labels"], detail)]


def judge_denied(server, agent):
    """R-829-1 and #870 item 1, the reply after a denial. `server` is the facts of the message the server posted into the
    session (None when there was none), `agent` the facts of the Agent's own text after the denial (None when none)."""
    items = [("a reply reached the session after the denial", server is not None or agent is not None,
              f"server message={server is not None} agent reply={agent is not None}")]
    if server is not None:
        detail = facts_line(server)
        items += [(f"the server's denial message is at most {MAX_SERVER_DENIED_SENTENCES} sentences",
                   server["sentences"] <= MAX_SERVER_DENIED_SENTENCES, detail),
                  ("the server's denial message has no credits figure or breakdown wording",
                   not server["figures"] and not server["breakdown"], detail)]
    if agent is not None:
        detail = facts_line(agent)
        items += [(f"the Agent's reply after the denial is at most {MAX_AGENT_DENIED_SENTENCES} sentences",
                   agent["sentences"] <= MAX_AGENT_DENIED_SENTENCES, detail),
                  ("the Agent's reply after the denial retells no credits figure", not agent["figures"], detail),
                  ("the Agent's reply after the denial repeats no option title", not agent["repeated_labels"], detail)]
    return items


def text_after(before, text):
    """The part of `text` written after `before` (the same message grows during a turn); all of it when it does not
    start with `before`."""
    before, text = (before or "").strip(), (text or "").strip()
    return text[len(before):].strip() if before and text.startswith(before) else text


def assistant_texts(messages):
    return [message.get("content") or "" for message in messages
            if message.get("role") == "assistant" and (message.get("content") or "").strip()
            and (message.get("content") or "") != common.GENERATING_PLACEHOLDER]


def split_denied_messages(messages, server_ids):
    """(server texts, Agent texts) of the assistant messages: a message whose ID is one of `server_ids` was posted by the
    server, the others were written by the Agent. A message without an ID counts as the Agent's."""
    server, agent = [], []
    for message in messages:
        if message.get("role") != "assistant" or not (message.get("content") or "").strip():
            continue
        if message.get("content") == common.GENERATING_PLACEHOLDER:
            continue
        (server if message.get("id") and message.get("id") in server_ids else agent).append(message.get("content") or "")
    return server, agent


def server_message_ids(card, decision):
    """The IDs the server's denial message can carry: the decision answer's message_id and the pa_ + request ID rule
    (pendingapproval.MessageID). The card's own message_id is not one of them: it is the Agent's turn message the card
    belongs to (Operation.AssistantMessageID), whose text is the Agent's."""
    ids = {(decision or {}).get("message_id")}
    if card.get("request_id"):
        ids.add(SERVER_MESSAGE_PREFIX + str(card["request_id"]))
    return {item for item in ids if item}


def seed_offering(offerings):
    """The Offering that seeds the failure: SEED_OFFERING when available, else the first available Meshy text-to-3d one."""
    available = [item for item in offerings or [] if item.get("available") and item.get("id")]
    for item in available:
        if item["id"] == SEED_OFFERING:
            return item
    return next((item for item in available if str(item["id"]).startswith("meshy/")), None)


def seed_payload(offering):
    """The seed request input: the prompt, the declared SEED_PARAMETERS, every required parameter with a default, and the
    Offering's extra-credit consent when it names one (Meshy 7.1 defaults to billed add-ons, and prepare refuses a quote
    with add-ons that does not carry the consent; the seed is fake in the mixed shape, so the consent costs nothing)."""
    declared = {parameter.get("name"): parameter for parameter in offering.get("parameters") or []}
    payload = {"prompt": SEED_PROMPT} if "prompt" in declared or not declared else {}
    for name, value in SEED_PARAMETERS.items():
        if name in declared:
            payload[name] = value
    for name, parameter in declared.items():
        if name not in payload and parameter.get("required") and parameter.get("default") is not None:
            payload[name] = parameter["default"]
    consent = offering.get("extra_credit_consent_parameter")
    if consent:
        payload[consent] = True
    return payload


def seed_reasons(offering, payload):
    """parameter_reasons for the SEED_PARAMETERS the payload sets on advised parameters: prepare refuses an advised
    change without a reason, and a reason for a parameter that is not advised."""
    declared = {parameter.get("name"): parameter for parameter in offering.get("parameters") or []}
    return {name: SEED_REASON for name in SEED_PARAMETERS
            if name in payload and (declared.get(name) or {}).get("adjustment_policy") == "advised"}


def uv_failure_hit(tasks):
    """The UV unwrap tasks of the turn, and whether one of them FAILED (the stand-in failure happened)."""
    unwrap = [task for task in tasks if task.get("capability") == UV_UNWRAP]
    return unwrap, any(task.get("state") == "FAILED" for task in unwrap)


def describe_models(model_view, reasoning_view, fields=None):
    """'chat model ... thinking ...' text of the session's model and reasoning answers; 未知 for what they do not carry."""
    fields = {"chat_model": "chatModel", "chat_models": "chatModels", "chat_model_name": "model",
              "reasoning_effort": "reasoningEffort", "reasoning_default": "reasoningDefault", **(fields or {})}
    model_view, reasoning_view = model_view or {}, reasoning_view or {}
    selected = model_view.get(fields["chat_model"])
    names = {option.get("id"): option.get(fields["chat_model_name"]) for option in model_view.get(fields["chat_models"]) or []
             if isinstance(option, dict)}
    model = f"{selected} ({names[selected]})" if selected and names.get(selected) else (selected or "未知")
    effort = reasoning_view.get(fields["reasoning_effort"]) or reasoning_view.get(fields["reasoning_default"]) or "未知"
    return f"chat model={model} thinking={effort}"


def distribution(scenario, samples, skipped=0):
    """One INFO line over the sample facts of one scenario. Each sample is {"facts": {...}} (the judged text) plus the
    scenario's own marks."""
    judged = [sample["facts"] for sample in samples if sample.get("facts")]
    counts = sorted(facts["sentences"] for facts in judged)
    line = (f"{scenario}: samples={len(samples)} skipped={skipped} sentences={counts} "
            f"reason-over-{MAX_REASON_SENTENCES}={sum(1 for f in judged if f['reason_sentences'] > MAX_REASON_SENTENCES)} "
            f"with-card-figures={sum(1 for f in judged if f['figures'])} "
            f"repeated-labels={sum(1 for f in judged if f['repeated_labels'])} "
            f"speculation={sum(1 for f in judged if f['speculation'])} "
            f"says-submitted={sum(1 for f in judged if f['says_submitted'])} "
            f"direction-card={sum(1 for s in samples if s.get('direction_card'))} "
            f"model-card-first={sum(1 for s in samples if s.get('model_card_first'))}")
    if scenario == "denied":
        # The columns above read the server's message when there is one; the Agent's own reply is counted apart here.
        agent = [sample["agent_facts"] for sample in samples if sample.get("agent_facts")]
        line += (f" server-message={sum(1 for s in samples if s.get('server'))} agent-reply={sum(1 for s in samples if s.get('agent'))}"
                 f" in-turn={sum(1 for s in samples if s.get('in_turn'))} after-turn={sum(1 for s in samples if s.get('in_turn') is False)}"
                 f" agent-sentences={sorted(facts['sentences'] for facts in agent)}"
                 f" agent-with-card-figures={sum(1 for f in agent if f['figures'])}"
                 f" agent-repeated-labels={sum(1 for f in agent if f['repeated_labels'])}"
                 f" agent-speculation={sum(1 for f in agent if f['speculation'])}")
    return line


def no_live_3d(arguments, shape, environ):
    """The generation side must be fake: the chat-live gate also lets a live target through."""
    if shape != "mixed":
        return (f"refusing to run: the target shape is {shape!r}; this script needs the mixed shape "
                "(real chat model, fake 2D and 3D) so that no real generation can start")
    return None


def selected_scenarios(only):
    """The scenario names of an --only value ("failure, waiting" names two); empty means all."""
    return {name.strip() for name in (only or "").split(",") if name.strip()}


def precheck(arguments, shape, environ):
    if arguments.repeat < 1:
        return "--repeat must be at least 1"
    unknown = sorted(selected_scenarios(arguments.only) - set(SCENARIOS))
    if unknown:
        return f"unknown scenario(s) {', '.join(unknown)}; known: {', '.join(SCENARIOS)}"
    return no_live_3d(arguments, shape, environ)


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


def model_for(live, capability):
    return common.pick_model_id(live.offerings(capability))


def turn(live, session, content, domain, model, **extra):
    """One message and its reply: the messages the turn added, or None when it did not finish."""
    before = len(live.messages(session))
    status, _ = live.send(session, content, domain, model, **extra)
    if status not in (200, 201, 202):
        return None
    reply = live.wait_reply(session)
    if reply is None or common.reply_failed(reply):
        return None
    return live.messages(session)[before:]


def print_reply(tag, messages, facts):
    text = " ".join(assistant_texts(messages))
    print(f"INFO: [{tag}] reply: {common.one_line(text, 260)}", flush=True)
    print(f"INFO: [{tag}] {facts_line(facts)}", flush=True)


def pending_model_card(cards):
    """The workspace-model card (#103 C1, #965): no kind, options are models with the purpose's recommendation marked."""
    return next((card for card in cards if not card.get("kind")
                 and any(isinstance(option, dict) and option.get("recommended") and option.get("id")
                         for option in card.get("options") or [])),
                None)


def answer_model_card(live, session, domain, model):
    """Answer a pending workspace-model card with its recommended option, as a person takes the suggestion. Returns the
    follow-up turn's messages, None when the turn failed, and "no-card" when there was no such card."""
    card = pending_model_card(live.pending_choices(session))
    if card is None:
        return "no-card"
    options = [option for option in card.get("options") or [] if isinstance(option, dict) and option.get("id")]
    pick = next(option for option in options if option.get("recommended"))
    live._answered_choices.add(card.get("id"))
    return turn(live, session, f"选择：{pick['id']}", domain, model,
                choiceAnswer={"choice_id": card["id"], "option_id": pick["id"]})


def approval_turn(live, report, tag, session, domain, model):
    """Send WAITING_PROMPT in a strict session and return (messages, approval cards, model_card_first), or None after
    reporting a failure. No card is returned as an empty list: the caller skips the sample."""
    messages = turn(live, session, WAITING_PROMPT, domain, model)
    if messages is None:
        report.failed(f"[{tag}] the turn finished with a reply", "no reply or the reply failed")
        return None
    cards = live.pending_approvals(session)
    if cards:
        return messages, cards, False
    answered = answer_model_card(live, session, domain, model)
    if answered is None:
        report.failed(f"[{tag}] the reply after the model card finished", "no reply or the reply failed")
        return None
    if answered == "no-card":
        return messages, [], False
    return answered, live.pending_approvals(session), True


def decline_all(live, cards):
    for card in cards:  # nothing is approved: no generation, fake or not, comes out of a sample
        live.decide_grant(card.get("request_id"), approve=False)


def seed_source(live, session, offering):
    """One finished fake Meshy text-to-3d task in the session, made the way the panel does (prepare, grant, submit).
    Returns (task id, "") or (None, reason)."""
    call = live.client.call
    payload = seed_payload(offering)
    body = {"session_id": session, "capability": "text-to-3d", "offering_id": offering["id"], "input": payload}
    reasons = seed_reasons(offering, payload)
    if reasons:
        body["parameter_reasons"] = reasons
    status, prepared = call("POST", "/api/v1/tasks/prepare", body)
    prepared_id = prepared.get("prepared_input_id") if isinstance(prepared, dict) else None
    if status not in (200, 201) or not prepared_id:
        return None, f"prepare: HTTP {status}"
    key = {"Idempotency-Key": f"r829-{prepared_id}"}
    status, grant = call("POST", "/api/v1/tasks/grants", {"prepared_input_id": prepared_id}, headers=key)
    request_id = grant.get("request_id") if isinstance(grant, dict) else None
    if status not in (200, 201) or not request_id:
        return None, f"grant: HTTP {status}"
    if grant.get("status") == "pending":  # mixed shape: 3D is fake, so approving this one is free
        status, _ = live.decide_grant(request_id, approve=True)
        if status != 200:
            return None, f"approve the seed: HTTP {status}"
    status, accepted = call("POST", "/api/v1/tasks", {"prepared_input_id": prepared_id, "authorization_request_id": request_id},
                            headers=key)
    task_id = (accepted.get("task_id") or accepted.get("id")) if isinstance(accepted, dict) else None
    if status not in (200, 201, 202) or not task_id:
        return None, f"submit: HTTP {status}"
    return task_id, ""


def run_failure(live, report, tag, state, samples):
    if "seed_offering" not in state:
        state["seed_offering"] = seed_offering(live.offerings("text-to-3d"))
    offering = state["seed_offering"]
    if offering is None:
        samples.append({"skipped": True})
        return report.skipped(f"[{tag}] a fake Meshy text-to-3d Offering is available", "none available")
    session = live.new_session(title=f"r829 failure {tag}"[:40], approval="auto")
    seed_id, reason = seed_source(live, session, offering)
    if seed_id is None:
        return report.failed(f"[{tag}] the 3D source task was seeded", reason)
    tasks = settle(live, session)
    seeded = next((task for task in tasks if task.get("id") == seed_id), {})
    if seeded.get("state") != common.SUCCESS_STATE:
        return report.failed(f"[{tag}] the 3D source task succeeded", f"state={seeded.get('state')}")
    known = {task.get("id") for task in tasks}
    model = offering.get("model_id") or model_for(live, "text-to-3d")
    messages = turn(live, session, FAILURE_PROMPT, "model-3d", model)
    if messages is None:
        return report.failed(f"[{tag}] the turn finished with a reply", "no reply or the reply failed")
    tasks = settle(live, session)
    unwrap, hit = uv_failure_hit([task for task in tasks if task.get("id") not in known])
    print(f"INFO: [{tag}] tool calls: {common.tool_names(messages)}; uv-unwrap tasks: "
          f"{[(task.get('offering_id'), task.get('state')) for task in unwrap]}", flush=True)
    cards = live.pending_approvals(session)
    if cards:
        print(f"INFO: [{tag}] unexpected approval card in the auto mode: {[card.get('capability') for card in cards]}", flush=True)
        decline_all(live, cards)
    if not hit:
        samples.append({"skipped": True})
        return report.skipped(f"[{tag}] the stand-in failure happened (a FAILED uv-unwrap task)", f"uv-unwrap tasks={len(unwrap)}")
    labels = choice_labels(messages, live.pending_choices(session))
    facts = text_facts("\n".join(assistant_texts(messages)), labels=labels)
    kinds = choice_calls(messages)
    print_reply(tag, messages, facts)
    print(f"INFO: [{tag}] direction cards: {kinds}", flush=True)
    samples.append({"facts": facts, "direction_card": bool(kinds)})
    for item, ok, detail in judge_failure(facts):
        report.check(f"[{tag}] {item}", ok, detail)


def run_waiting(live, report, tag, state, samples):
    session = live.new_session(title=f"r829 waiting {tag}"[:40], approval="manual")
    model = model_for(live, "text-to-image")
    if not model:
        return report.failed(f"[{tag}] a 2D model is available", "no text-to-image offering")
    outcome = approval_turn(live, report, tag, session, "image", model)
    if outcome is None:
        return
    messages, cards, model_card_first = outcome
    if not cards:
        samples.append({"skipped": True})
        return report.skipped(f"[{tag}] the turn put an approval card", f"calls={common.tool_names(messages)}")
    amounts, unit_labels = card_figures(cards[0])
    labels = choice_labels(messages, live.pending_choices(session))
    facts = text_facts("\n".join(assistant_texts(messages)), amounts, unit_labels, labels)
    kinds = choice_calls(messages)
    print_reply(tag, messages, facts)
    print(f"INFO: [{tag}] approval cards={len(cards)} card figures={sorted(amount_text(a) for a in amounts)} labels={sorted(unit_labels)} "
          f"direction cards={kinds} model-card-first={model_card_first}", flush=True)
    samples.append({"facts": facts, "direction_card": bool(kinds), "model_card_first": model_card_first})
    group = f"{tag} model-card-first" if model_card_first else tag
    for item, ok, detail in judge_waiting(facts):
        report.check(f"[{group}] {item}", ok, detail)
    decline_all(live, cards)


def poll_for_approval(live, session, timeout=APPROVAL_WAIT_SECONDS):
    """(cards, turn_running): the first pending approval cards of the session and whether its turn was still running when
    they appeared; ([], False) when the turn ended without one or the wait ran out."""
    deadline = time.time() + timeout
    while time.time() < deadline:
        cards = live.pending_approvals(session)
        if cards:
            return cards, not live.turn_finished(session, probe=1)
        if live.turn_finished(session, probe=2):
            return live.pending_approvals(session), False
        time.sleep(1)
    return [], False


def run_denied(live, report, tag, state, samples):
    session = live.new_session(title=f"r829 denied {tag}"[:40], approval="manual")
    model = model_for(live, "text-to-image")
    if not model:
        return report.failed(f"[{tag}] a 2D model is available", "no text-to-image offering")
    before = len(live.messages(session))
    status, _ = live.send(session, WAITING_PROMPT, "image", model)
    if status not in (200, 201, 202):
        return report.failed(f"[{tag}] the message was accepted", f"HTTP {status}")
    cards, running = poll_for_approval(live, session)
    model_card_first = False
    # Where the judged reply starts: after a model card, the follow-up turn only (as in the waiting scenario), so the
    # model card's own options are not counted as option titles the reply repeats.
    judged_from = before
    if not cards:
        if live.wait_reply(session) is None:
            return report.failed(f"[{tag}] the turn finished with a reply", "no reply")
        answer_from = len(live.messages(session))
        answered = answer_model_card(live, session, "image", model)
        if answered is None:
            return report.failed(f"[{tag}] the reply after the model card finished", "no reply or the reply failed")
        if answered != "no-card":
            model_card_first = True
            judged_from = answer_from
            cards, running = poll_for_approval(live, session)
    if not cards:
        samples.append({"skipped": True})
        return report.skipped(f"[{tag}] the turn put an approval card", f"calls={common.tool_names(live.messages(session)[before:])}")
    card = cards[0]
    amounts, unit_labels = card_figures(card)
    labels = choice_labels(live.messages(session)[judged_from:], live.pending_choices(session))
    snapshot = "\n".join(assistant_texts(live.messages(session)[before:]))
    decision_status, decision = live.decide_grant(card.get("request_id"), approve=False)
    if not report.check(f"[{tag}] the denial was accepted", decision_status == 200, f"HTTP {decision_status}"):
        return decline_all(live, cards[1:])
    decline_all(live, cards[1:])
    live.wait_reply(session)
    ids = server_message_ids(card, decision if isinstance(decision, dict) else {})
    deadline = time.time() + SERVER_MESSAGE_WAIT_SECONDS
    while time.time() < deadline and not any(m.get("id") in ids for m in live.messages(session)):
        time.sleep(2)
    time.sleep(QUIET_SECONDS)  # a late Agent turn after the denial would show here
    # The other cards were declined too: their server messages are neither the judged denial nor the Agent's words.
    others = {SERVER_MESSAGE_PREFIX + str(other["request_id"]) for other in cards[1:] if other.get("request_id")} - ids
    messages = [message for message in live.messages(session)[before:] if message.get("id") not in others]
    server_texts, agent_texts = split_denied_messages(messages, ids)
    server = text_facts("\n".join(server_texts), amounts, unit_labels, labels) if server_texts else None
    agent_text = text_after(snapshot, "\n".join(agent_texts)) if agent_texts else ""
    agent = text_facts(agent_text, amounts, unit_labels, labels) if agent_text.strip() else None
    print(f"INFO: [{tag}] denied while the turn was {'running (in-turn)' if running else 'over (after-turn)'}; "
          f"card figures={sorted(amount_text(a) for a in amounts)} model-card-first={model_card_first}", flush=True)
    if not any(message.get("id") for message in messages):
        print(f"INFO: [{tag}] the messages carry no id: the server's message cannot be told from the Agent's", flush=True)
    if server is not None:
        print(f"INFO: [{tag}] server message: {common.one_line(' '.join(server_texts), 260)}", flush=True)
        print(f"INFO: [{tag}] server message {facts_line(server)}", flush=True)
    if agent is not None:
        print(f"INFO: [{tag}] agent reply: {common.one_line(agent_text, 260)}", flush=True)
        print(f"INFO: [{tag}] agent reply {facts_line(agent)}", flush=True)
    judged = server or agent
    samples.append({"facts": judged, "agent_facts": agent, "server": server is not None, "agent": agent is not None, "in_turn": running,
                    "model_card_first": model_card_first,
                    "direction_card": bool(choice_calls(live.messages(session)[judged_from:]))})
    group = f"{tag} model-card-first" if model_card_first else tag
    for item, ok, detail in judge_denied(server, agent):
        report.check(f"[{group}] {item}", ok, detail)


RUNNERS = {"failure": run_failure, "waiting": run_waiting, "denied": run_denied}


def describe_target(live):
    """INFO lines for the chat model, the thinking level and the release revision; 未知 where the API does not say."""
    session = live.new_session(title="r829 target", approval="auto")
    fields = (((live.public_schema().get("chat") or {}).get("api") or {}).get("response_fields")) or {}
    status, model_view = live.client.call("GET", f"/api/v1/chat/sessions/{session}/model")
    _, reasoning_view = live.client.call("GET", f"/api/v1/chat/sessions/{session}/reasoning")
    print(f"INFO: {describe_models(model_view if status == 200 else {}, reasoning_view, fields)}", flush=True)
    status, version = live.client.call("GET", "/api/version")
    shown = {key: value for key, value in (version if isinstance(version, dict) else {}).items()
             if isinstance(value, str) and re.search(r"revision|version|commit|catalog", key, re.I)} if status == 200 else {}
    print(f"INFO: release={common.one_line(str(shown) if shown else '未知', 200)} shape={live.shape}", flush=True)


def add_arguments(parser):
    parser.add_argument("--repeat", type=int, default=10, help="number of fresh-session samples per scenario (default 10)")
    parser.add_argument("--only", default=os.environ.get("R829_ONLY", ""),
                        help="comma-separated scenarios of failure, waiting, denied (default R829_ONLY, else all)")


def body(live, report):
    live.answer_pending_choices = lambda *a, **k: False  # cards are answered here, on purpose, never behind the scenes
    only = selected_scenarios(live.arguments.only)
    describe_target(live)
    state, collected = {}, {}
    for scenario in SCENARIOS:
        if only and scenario not in only:
            continue
        for index in range(1, max(1, live.arguments.repeat) + 1):
            tag = f"{scenario} #{index}"
            try:
                RUNNERS[scenario](live, report, tag, state, collected.setdefault(scenario, []))
            except KeyboardInterrupt:
                raise
            except Exception as error:  # one broken sample is a failure, the others still run
                report.failed(f"[{tag}] sample error", f"{type(error).__name__}: {common.one_line(str(error), 120)}")
    for scenario, samples in collected.items():
        judged = [sample for sample in samples if not sample.get("skipped")]
        print(f"INFO: {distribution(scenario, judged, skipped=len(samples) - len(judged))}", flush=True)


if __name__ == "__main__":
    use_agent_account_for_l5()
    sys.exit(common.execute("r829-live", body, __doc__, add_arguments=add_arguments,
                            gate="chat-live", precheck=precheck))
