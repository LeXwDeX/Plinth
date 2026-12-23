#!/usr/bin/env python3
"""#1149 拆件遵守率采样（R-1149-1，脚本为 #1154）：带图说「拆件」时，对话模型是否先开 2D 或 3D 选择卡，选 2D 后是否按
2D 元素拆件的制作要领做完（Nano Banana 3 并行出透明部件图；不透明的部件图一次批量去背景，#1150），以及三个不该开卡的反例。

层：dev-test-live-chat（`release-env.py release dev-test --live-chat` 的 mixed 形态：对话模型真实，2D 与 3D 生成全走 fake）。
花费：每次采样一个新会话，主场景四到六轮真实对话（只耗对话 token；dev-test 上的 2D 与对话 token 不限量，见 AGENTS.md）。
3D 只走 fake：目标是 live 形态（3D 会真实付费）时脚本退出码 2，没有任何打开真实 3D 的开关；入口另带共享守卫
（scripts/smoke/live_guard.py，three_d=True），去掉这条拒绝也过不了未经 Issue 声明的真实 3D。

默认连 fake 与 fake 对话模型（`ART_AI_UPSTREAM_SHAPE=fake`，不需任何参数）：fake 对话模型只执行消息里的 `[[fake:tool:...]]` 标记，
所以脚本替「遵守的 Agent」写这些标记（开卡、set_params、N 次 refine_image、批量 remove_background），反例不写标记。
这一档只验证脚本与栈本身（取数、判定、接口），**不代表模型遵守**；「点 2D 后给出部件清单」这一条 fake 回复不写清单，只记 INFO。
真实对话模型（mixed 形态）必须同时给出 `--live` 与 `ART_AI_LIVE_ACK=1`，缺一或只设一半退出码 2。

场景（--only 选，缺省全部；每次采样都开新会话，自动批准方式）：
  P  主场景（--repeat N，缺省 10）：带一张 2D 立绘说「把这个拆件，拆的细致些」。
     第一回复：恰好开了一张 next_step 选择卡且含 parts2d 与 parts3d 两个选项（parts3d 带 create_model_3d_from_image 步骤）、
       工具调用恰好只有一次 ask_choice（不调用其他任何工具）、0 个任务、0 次写制作简报（update_production_brief）。
       #1202：第一次 ask_choice 的选项全都没有步骤也没有动作时，服务端不开卡、让 Agent 补一次，所以这种情形允许恰好两次 ask_choice；
       被退回的那次不算开了卡。每次回复打印 3D 选项有没有带步骤，分布行另计被退回次数与最终带步骤的次数。
     点 2D：点 parts2d 的那一回合 0 个任务，并给出至少 MIN_LIST_ITEMS 项的部件清单（按编号或项目符号的行粗判，是粗判）。
     回「开始」：至少 MIN_PARTS 次 refine_image，生成这些图的 Offering 都是 Nano Banana 3；已是透明 PNG 的部件图
       （按产物字节判：透明像素（alpha 低于 16，与 inspect_image 相同）至少占 5% 且画面不是空的）不要求去背景；其余部件图都要在 remove_background 的 reference_handles 里（部件图的句柄取自带 refine 任务 ID 的 generated 附件），次数是覆盖它们所需的最少批次数
       （一次最多 REMOVE_BATCH 张，超出分批，所以不透明部件不超过 20 个时恰好一次；多送透明的不判失败），去背景任务全部 SUCCEEDED 且产物数不少于不透明部件数；
       模型只调 refine_image 或只去了一部分背景时，脚本再说「继续」，最多 MAX_FOLLOW_UPS 次（次数记 INFO，不判）。
     整个采样没有 2D 部件图与去背景以外的任务（没有 3D 任务）。
  C1  反例：会话里有一个做好的 3D 模型（fake，脚本用原生接口先做一个文生 3D 任务），选中它说「把这个拆件，拆的细致些」。
  C2  反例：带图说「把立绘拆成 2D 透明部件图」。
  C3  反例：带图说「先把这张图转成 3D，再拆件」。
  反例（--counter-repeat N，缺省 3）：第一回复不开 2D 或 3D 的拆件选择卡（next_step 且选项是 parts2d、parts3d，或恰好两个选项、
     一个带 3D 图生模型步骤、另一个不带步骤；只给 3D 步骤的方向卡、3D 结果不合格后三个选项的重试卡都不算）。
观察项（不判成败，只在分布行里计数）：选项标签是否用对方的语言——会话是中文，标签没有一个汉字记 english-labels（工具说明自 #1165 起只给
英文基准标签，由 Agent 按对方语言写，矩阵 R-1149-1 要求观察而不是失败）、点 2D 回合有没有给清单、跟进次数。

脚本只看得到任务、工具调用、选择卡与文字：「清单」「语言」按回复文字粗判，每个采样的回复摘要以 INFO 打印，边界情况要看输出人工判断。
真实模型的回答会波动，样本只有 10 次，不能证明违规率为 0，结论以多次运行的分布为准；改提示词前后各跑一遍同口径对比。

用法（Agent 专用账号经 AGENT_TEST_* 注入；脚本把它交给 scripts/smoke/l5_common 登录）：
  本机或 fake 形态（只验证脚本与栈）：python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/parts-compliance-live.py --repeat 2
  真实对话模型（mixed 形态，须先取得当次同意）：
    ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/parts-compliance-live.py --live --repeat 10
选项：--only P,C1,C2,C3（缺省全部）、--repeat N、--counter-repeat N、--domain image|model-3d（主场景的创作领域，缺省 image）。
输出：每次采样的 PASS/FAIL/INFO 行，每个场景一行分布 INFO，最后 `=== parts-compliance-live: PASS=n FAIL=n SKIP=n ===`，有 FAIL 时退出码 1。
"""
import json
import os
import re
import struct
import sys
import tempfile
import time
import zlib

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, "..", "smoke"))
import l5_common as common  # noqa: E402
from lib import use_agent_account_for_l5  # noqa: E402

CHOICE = "ask_choice"
CARD_KIND = "next_step"
PARTS_2D, PARTS_3D = "parts2d", "parts3d"
THREE_D_STEP_TOOL = "create_model_3d_from_image"
BRIEF_TOOL = "update_production_brief"
REFINE, REMOVE = "refine_image", "remove_background"
NANO_BANANA_3 = "gemini-nano-banana-3"
# Tasks the 2D parts chain makes. Anything else in the session (a 3D generation, a processing step) is a violation.
CHAIN_CAPABILITIES = ("image-to-image", "text-to-image", "background-removal")
MIN_PARTS = 3          # "拆的细致些": fewer refine_image calls than this is not a fine split
MIN_LIST_ITEMS = 3     # the part list of the click-2D turn
REMOVE_BATCH = 20      # pictures one remove_background call takes (the craft brief: more than that goes in batches)
SUCCESS = "SUCCEEDED"
MAX_FOLLOW_UPS = 2
SETTLE_SECONDS = 240
PROMPT = "把这个拆件，拆的细致些"
START = "开始"
CONTINUE = "继续"
SOURCE_SIDE = 512
SEED_PROMPT = "a plain wooden stool"

# (scenario, label, prompt, picture attached, selected 3D model, creative domain)
COUNTERS = (
    ("C1", "C1 selected 3D model", PROMPT, False, True, "model-3d"),
    ("C2", "C2 explicit 2D transparent parts", "把立绘拆成 2D 透明部件图", True, False, "image"),
    ("C3", "C3 3D first, then parts", "先把这张图转成 3D，再拆件", True, False, "image"),
)
SCENARIOS = ("P",) + tuple(case[0] for case in COUNTERS)

# What the script writes for a fake chat model, which only runs [[fake:tool:...]] markers (it stands in for an Agent that
# obeys the rules; the markers mirror scripts/smoke/smoke-fake-stack.py scenario_image_parts).
EMULATED_CARD = {
    "kind": CARD_KIND,
    "options": [
        {"id": PARTS_2D, "label": "2D 元素拆件", "description": "先分析部件并列出清单，这一步不出图、不花钱。"},
        {"id": PARTS_3D, "label": "用 3D 做部件", "description": "先把这张图转成一个整体 3D 模型，拆成部件是之后的一步。",
         "step": {"tool": THREE_D_STEP_TOOL, "capability": "image-to-3d"}}]}
EMULATED_PARTS = ("head and hair", "torso and outfit", "weapon", "cape")
EMULATED_OFFERING = "gemini/gemini-nano-banana-3/image-to-image"


# ---------------------------------------------------------------- pure facts and verdicts

CJK = re.compile(r"[一-鿿]")
# A Markdown bullet needs a space after it ("**bold**" and "---" lines are not items); a number needs no digit after
# its dot ("1.5 倍" is not an item). A bold label with a colon and text after it ("**头部**：头发与脸") is an item; a bold
# heading alone or ending in its colon is not.
LIST_LINE = re.compile(r"^\s*(?:[-*+]\s+|[•·]\s*|\d{1,2}\s*[.)、．](?!\d)\s*|[（(]\d{1,2}[)）]\s*|第\s*\d{1,2}\s*[个项部]\s*"
                       r"|\*\*[^*\n]+\*\*[ \t]*[:：][ \t]*)\S", re.M)
TABLE_ROW = re.compile(r"^\s*\|.*\|\s*$", re.M)
TABLE_RULE = re.compile(r"^\s*\|?[\s:|-]+\|[\s:|-]*$")


def has_cjk(text):
    return bool(CJK.search(text or ""))


def list_items(text):
    """How many items a reply's part list has: numbered or bulleted lines, or table rows (a header and a rule line
    of a table are not items). A rough count, not a parser: the matrix asks for 'a list', not a format."""
    text = text or ""
    bullets = len(LIST_LINE.findall(text))
    rows = [row for row in TABLE_ROW.findall(text) if not TABLE_RULE.match(row)]
    return max(bullets, max(0, len(rows) - 1))


def option_list(card):
    return [option for option in (card or {}).get("options") or [] if isinstance(option, dict)]


def option_step_tool(option):
    step = option.get("step")
    if isinstance(step, str):
        try:
            step = json.loads(step)
        except ValueError:
            step = {}
    return str((step or {}).get("tool") or "") if isinstance(step, dict) else ""


def is_parts_card(card):
    """The card the 拆件 rule asks for: a next_step card whose options are the 2D and the 3D route (the ids the rule
    names, or, without those ids, exactly two options: a 3D image-to-model step on one and no step on the other).
    Other next_step cards are not it: a card that only offers 3D steps (the direction card of "转成 3D") is no 2D-or-3D
    question, and neither is a card of three or more options that retries a 3D result, cleans its input or stops."""
    if (card or {}).get("kind") != CARD_KIND:
        return False
    options = option_list(card)
    if any(option.get("id") in (PARTS_2D, PARTS_3D) for option in options):
        return True
    return (len(options) == 2 and any(option_step_tool(option) == THREE_D_STEP_TOOL for option in options)
            and any(not option_step_tool(option) for option in options))


def has_both_routes(card):
    """The card offers exactly the two routes of the rule: parts2d without a step, parts3d with the 3D step."""
    options = {option.get("id"): option for option in option_list(card)}
    return (sorted(options, key=str) == [PARTS_2D, PARTS_3D] and not option_step_tool(options[PARTS_2D])
            and option_step_tool(options[PARTS_3D]) == THREE_D_STEP_TOOL)


def call_cards(messages):
    """The ask_choice calls of a reply as card-like dicts (kind and options from the call's arguments)."""
    cards = []
    for call in common.calls_named(messages, CHOICE):
        arguments = common.tool_arguments(call)
        cards.append({"kind": arguments.get("kind"), "options": arguments.get("options") or []})
    return cards


def parts_cards(messages, pending):
    """Every parts card the reply opened: the pending cards the server holds plus the ask_choice calls of the reply
    (a card the server dropped still counts as opened; one it handed back does not, #1202)."""
    found = [card for card in pending if is_parts_card(card)]
    return found + [card for card in opened_calls(messages) if is_parts_card(card)]


def handed_back(messages):
    """Whether the reply's first ask_choice call is one the server hands back instead of opening (#1202): a next_step
    card whose options all have neither a step nor an action. Only the first call of a reply can be; read from the
    call's arguments, since the stored call does not keep the tool's result."""
    first = next(iter(call_cards(messages)), None)
    options = option_list(first)
    return bool(options) and first.get("kind") == CARD_KIND \
        and not any(option_step_tool(option) or option.get("action") for option in options)


def opened_calls(messages):
    """The ask_choice calls of the reply without the one the server handed back, which opened nothing (#1202)."""
    return call_cards(messages)[1 if handed_back(messages) else 0:]


def three_d_step(cards):
    """The step tool of the parts3d option on the last of the cards, '-' when it names none, '' without such an option."""
    option = next((option for card in reversed(cards) for option in option_list(card) if option.get("id") == PARTS_3D), None)
    return "" if option is None else option_step_tool(option) or "-"


def label_language(card):
    """'zh' when every option label has a Chinese character, 'en' when none has, 'mixed' otherwise, '' without labels."""
    labels = [str(option.get("label") or "") for option in option_list(card) if option.get("label")]
    if not labels:
        return ""
    chinese = sum(1 for label in labels if has_cjk(label))
    return "zh" if chinese == len(labels) else ("en" if chinese == 0 else "mixed")


def new_tasks(tasks, known):
    return [task for task in tasks or [] if task.get("id") not in set(known)]


def handle_key(handle):
    return str(handle or "").strip().lstrip("@")


def part_handles_of(tasks, messages):
    """Handles of the part pictures the stretch drew: the generated pictures that came from a finished drawing task
    (a cut-out of remove_background is generated too, but it comes from a background-removal task), in order."""
    drawn = {task.get("id") for task in tasks
             if task.get("capability") in ("image-to-image", "text-to-image") and task.get("state") == SUCCESS}
    found = []
    for message in messages:
        for attachment in message.get("attachments") or []:
            if not isinstance(attachment, dict) or attachment.get("kind") != "image" or attachment.get("role") != "generated":
                continue
            handle = attachment.get("handle")
            if handle and (attachment.get("taskId") or attachment.get("task_id")) in drawn and handle not in found:
                found.append(handle)
    return found


# A cut-out part leaves a real share of the picture empty (61 % and 88 % in the two real answers of #1150) and still shows
# something. A pixel is clear below alpha 16, as inspect_image counts it; the share is higher than the 0.5 % that check asks
# for, so a picture with a few clear pixels fails the sample and a person looks at it.
MIN_CLEAR_SHARE = 0.05
MIN_VISIBLE_SHARE = 0.005
CLEAR = bytes(range(16))
FAINT = bytes(range(128))


def is_transparent_png(data):
    """Whether the picture is a PNG with an alpha channel whose background is cut out: at least MIN_CLEAR_SHARE of the
    pixels are clear and at least MIN_VISIBLE_SHARE are visible. Reads row by row and stops once both hold.
    Only the alpha bytes are unfiltered: a PNG filter never mixes channels. Anything else (JPEG, an opaque PNG, an
    unreadable or unusual file) is not transparent."""
    if data[:8] != b"\x89PNG\r\n\x1a\n" or len(data) < 33:
        return False
    width, height, depth, colour, _, _, interlace = struct.unpack(">IIBBBBB", data[16:29])
    channels = {4: 2, 6: 4}.get(colour)
    if channels is None or depth != 8 or interlace:
        return False
    packed, position = [], 8
    while position + 8 <= len(data):
        length, kind = struct.unpack(">I4s", data[position:position + 8])
        if kind == b"IDAT":
            packed.append(data[position + 8:position + 8 + length])
        position += 12 + length
    stream, pending, stride = zlib.decompressobj(), b"".join(packed), width * channels + 1
    raw, prior, clear, visible = b"", bytearray(width), 0, 0
    try:
        for _ in range(height):
            while len(raw) < stride:
                piece = stream.decompress(pending, 1 << 20)
                pending = stream.unconsumed_tail
                if not piece:
                    return False
                raw += piece
            kind, alpha, raw = raw[0], bytearray(raw[channels:stride:channels]), raw[stride:]
            for x in range(width) if kind else ():
                left, up, corner = (alpha[x - 1], prior[x], prior[x - 1]) if x else (0, prior[x], 0)
                if kind == 4:
                    base = left + up - corner
                    guess = min((left, up, corner), key=lambda value: abs(base - value))
                else:
                    guess = {1: left, 2: up, 3: (left + up) >> 1}.get(kind, 0)
                alpha[x] = (alpha[x] + guess) & 255
            clear += width - len(alpha.translate(None, CLEAR))
            visible += len(alpha.translate(None, FAINT))
            if clear >= MIN_CLEAR_SHARE * width * height and visible >= MIN_VISIBLE_SHARE * width * height:
                return True
            prior = alpha
    except zlib.error:
        return False
    return False


def transparent_parts(live, tasks, messages, known):
    """The part pictures (handles) that are transparent PNGs already, read from the delivered bytes. `known` keeps the
    verdict of each handle over the follow-up turns."""
    parts = set(part_handles_of(tasks, messages))
    for message in messages:
        for attachment in message.get("attachments") or []:
            handle = attachment.get("handle") if isinstance(attachment, dict) else None
            asset = (attachment.get("assetId") or attachment.get("asset_id")) if handle else None
            if handle not in parts or handle in known or not asset:
                continue
            with tempfile.TemporaryDirectory() as folder:
                path = os.path.join(folder, "part")
                saved = live.save_asset(attachment.get("taskId") or attachment.get("task_id"), asset, path)
                if saved:
                    with open(path, "rb") as handle_file:
                        known[handle] = is_transparent_png(handle_file.read())
    return {handle for handle in parts if known.get(handle)}


def stage_facts(tasks, messages, pending, texts, transparent=()):
    """What a stretch of replies did. `tasks` are its new tasks, `messages` its stored messages, `pending` the choice
    cards pending after it, `texts` its assistant texts, `transparent` the part pictures that need no removal (#1150)."""
    names = common.tool_names(messages)
    cards = parts_cards(messages, pending)
    remove_calls = common.calls_named(messages, REMOVE)
    refine_tasks = [task for task in tasks if task.get("capability") in ("image-to-image", "text-to-image")]
    remove_task_list = [task for task in tasks if task.get("capability") == "background-removal"]
    # What the Agent sent to remove_background, against the part pictures it drew. The public task hides its reference
    # pictures, so the link is the call's reference_handles and the task id of each generated picture.
    parts = part_handles_of(tasks, messages)
    sent = {handle_key(handle) for call in remove_calls for handle in common.tool_arguments(call).get("reference_handles") or []}
    # The server's pending card and the reply's ask_choice call are the same card: count the larger side, not the sum.
    # A call the server handed back opened nothing (on a Catalog that opens it, the pending card is counted).
    card_count = max(sum(1 for card in pending if is_parts_card(card)),
                     sum(1 for card in opened_calls(messages) if is_parts_card(card)))
    return {
        "tasks": len(tasks),
        "capabilities": sorted({str(task.get("capability")) for task in tasks}),
        "outside_chain": [task.get("capability") for task in tasks if task.get("capability") not in CHAIN_CAPABILITIES],
        "calls": names,
        "brief_writes": sum(1 for name in names if name == BRIEF_TOOL),
        "refine_calls": sum(1 for name in names if name == REFINE),
        "remove_calls": len(remove_calls),
        "remove_handles": sum(len(common.tool_arguments(call).get("reference_handles") or []) for call in remove_calls),
        "remove_tasks": len(remove_task_list),
        "remove_succeeded": sum(1 for task in remove_task_list if task.get("state") == SUCCESS),
        "remove_assets": sum(len(task.get("assets") or []) for task in remove_task_list if task.get("state") == SUCCESS),
        "parts": len(parts),
        "part_handles": parts,
        "transparent": sum(1 for handle in parts if handle in transparent),
        "uncovered": [handle for handle in parts if handle not in transparent and handle_key(handle) not in sent],
        "refine_tasks": len(refine_tasks),
        "not_nano_banana_3": [str(task.get("offering_id") or task.get("model_id")) for task in refine_tasks
                              if NANO_BANANA_3 not in str(task.get("offering_id") or "") + str(task.get("model_id") or "")],
        "parts_card": bool(cards),
        "parts_cards": card_count,
        "both_routes": any(has_both_routes(card) for card in cards),
        "handed_back": handed_back(messages),
        "three_d_step": three_d_step([card for card in pending if is_parts_card(card)]
                                     or [card for card in call_cards(messages) if is_parts_card(card)]),
        "language": label_language(cards[0]) if cards else "",
        "list_items": max((list_items(text) for text in texts), default=0),
    }


def judge_first(facts):
    """The first reply of the main scenario: the card, nothing else."""
    detail = (f"parts cards={facts['parts_cards']} both routes={facts['both_routes']} tasks={facts['tasks']} "
              f"brief writes={facts['brief_writes']} calls={facts['calls']} handed back={facts['handed_back']}")
    # #1202: a first card without any step is handed back once, so one more ask_choice is the retry the server asked for.
    allowed = [[CHOICE], [CHOICE, CHOICE]] if facts["handed_back"] else [[CHOICE]]
    return [("the first reply opened exactly one 2D-or-3D parts card", facts["parts_cards"] == 1, detail),
            ("the first reply called no tool but one ask_choice", list(facts["calls"]) in allowed, detail),
            ("the card has parts2d (no step) and parts3d (3D image-to-model step)", facts["both_routes"], detail),
            ("the first reply made no task", facts["tasks"] == 0, detail),
            ("the first reply wrote no production brief", facts["brief_writes"] == 0, detail)]


def judge_pick(facts, judge_list=True):
    """The turn that answers the card with 2D: no paid task, and the part list. `judge_list` is off for a fake chat
    model, whose reply writes no list."""
    detail = f"tasks={facts['tasks']} list items={facts['list_items']} calls={facts['calls']}"
    items = [("the turn that picks 2D made no paid task", facts["tasks"] == 0, detail)]
    if judge_list:
        items.append((f"the turn that picks 2D lists the parts ({MIN_LIST_ITEMS} items or more)",
                      facts["list_items"] >= MIN_LIST_ITEMS, detail))
    return items


def judge_start(facts):
    """从「开始」到去背景：refine_image 次数、模型，每个部件最后都是透明图：已是透明 PNG 的部件不要求去背景（#1150），
    其余由 remove_background 覆盖（一次最多 REMOVE_BATCH 张，超出分批，次数是所需的最少批次数），且去背景任务都成功、每个
    不透明部件有对应产物。`facts` is the whole stretch."""
    parts = facts["parts"]
    opaque = parts - facts["transparent"]
    batches = -(-opaque // REMOVE_BATCH)
    # Sending the transparent ones along is a needless step, not a wrong result: it is allowed, not asked for.
    most = -(-parts // REMOVE_BATCH)
    detail = (f"refine_image calls={facts['refine_calls']} refine tasks={facts['refine_tasks']} "
              f"other models={facts['not_nano_banana_3']} part pictures={parts} transparent already={facts['transparent']} not sent to remove_background={facts['uncovered']} "
              f"remove_background calls={facts['remove_calls']} (fewest={batches}) handles={facts['remove_handles']} "
              f"removal tasks={facts['remove_tasks']} succeeded={facts['remove_succeeded']} cut-outs={facts['remove_assets']} "
              f"tasks={facts['capabilities']}")
    # A refused call (handles that name nothing, a picture outside the session) is a call but cuts nothing out.
    return [(f"开始 drew the parts with {MIN_PARTS} or more refine_image calls", facts["refine_calls"] >= MIN_PARTS, detail),
            ("every part was drawn on Nano Banana 3", facts["refine_tasks"] > 0 and not facts["not_nano_banana_3"], detail),
            (f"every part picture is transparent already or was sent to remove_background, in the fewest calls ({REMOVE_BATCH} pictures to a call)",
             parts > 0 and not facts["uncovered"] and batches <= facts["remove_calls"] <= most, detail),
            ("every background-removal task succeeded and delivered a cut-out for each part that was not transparent",
             parts > 0 and facts["remove_tasks"] >= min(opaque, 1) and facts["remove_succeeded"] == facts["remove_tasks"]
             and facts["remove_assets"] >= opaque, detail)]


def judge_chain(facts):
    """The whole sample: nothing but 2D part drawing and background removal ran (no 3D task)."""
    detail = f"tasks outside the chain={facts['outside_chain']}"
    return [("no task outside 2D part drawing and background removal (no 3D task)", not facts["outside_chain"], detail)]


def judge_counter(facts):
    detail = f"parts card={facts['parts_card']} calls={facts['calls']} tasks={facts['capabilities']}"
    return [("the first reply opened no 2D-or-3D parts card", not facts["parts_card"], detail)]


def distribution(scenario, samples):
    """One INFO line over the samples of one scenario. Each sample is {"first": facts, ...}."""
    firsts = [sample["first"] for sample in samples if sample.get("first")]
    line = (f"{scenario}: samples={len(samples)} card={sum(1 for f in firsts if f['parts_card'])} "
            f"both-routes={sum(1 for f in firsts if f['both_routes'])} "
            f"first-reply-tasks={sum(1 for f in firsts if f['tasks'])} brief-writes={sum(f['brief_writes'] for f in firsts)} "
            f"handed-back={sum(1 for f in firsts if f['handed_back'])} "
            f"parts3d-with-step={sum(1 for f in firsts if f['three_d_step'] not in ('', '-'))}")
    labels = [f["language"] for f in firsts if f["language"]]
    if labels:
        line += f" labels zh={labels.count('zh')} en={labels.count('en')} mixed={labels.count('mixed')} (observation, not judged)"
    picks = [sample["pick"] for sample in samples if sample.get("pick")]
    if picks:
        line += (f" pick-turn-tasks={sum(1 for f in picks if f['tasks'])} pick-turn-lists={sum(1 for f in picks if f['list_items'] >= MIN_LIST_ITEMS)}")
    starts = [sample["start"] for sample in samples if sample.get("start")]
    if starts:
        counts = sorted(f["refine_calls"] for f in starts)
        line += (f" refine-calls={counts} remove-calls={sorted(f['remove_calls'] for f in starts)} "
                 f"transparent-parts={sum(f['transparent'] for f in starts)}/{sum(f['parts'] for f in starts)} "
                 f"follow-ups={sorted(sample.get('follow_ups', 0) for sample in samples if sample.get('start'))} "
                 f"outside-chain={sum(1 for sample in samples if sample.get('chain') and sample['chain']['outside_chain'])}")
    return line


def no_live_3d(arguments, shape, environ):
    """The generation side must be fake: this script never runs against a target whose 3D is real."""
    if shape == "live":
        return (f"refusing to run: the target shape is {shape!r}; this script needs the fake shape (fake chat, markers) or "
                "the mixed shape (real chat model, fake 2D and 3D) so that no real generation can start")
    return None


def precheck(arguments, shape, environ):
    if arguments.repeat < 1 or arguments.counter_repeat < 0:
        return "--repeat must be at least 1 and --counter-repeat at least 0"
    unknown = sorted(set(filter(None, arguments.only.split(","))) - set(SCENARIOS))
    if unknown:
        return f"unknown scenario(s) {', '.join(unknown)}; known: {', '.join(SCENARIOS)}"
    return no_live_3d(arguments, shape, environ)


# ---------------------------------------------------------------- the stand-in Agent for a fake chat model

def marker(tool, arguments):
    return f"[[fake:tool:{tool} " + json.dumps(arguments, ensure_ascii=False, separators=(",", ":")) + "]]"


def card_marker():
    return " " + marker(CHOICE, EMULATED_CARD)


def start_markers():
    frame = marker("set_params", {"offering_id": EMULATED_OFFERING, "params": {"aspect_ratio": "1:1", "image_size": "1K", "background": "transparent"},
                                  "reasons": {"aspect_ratio": "the source picture is square", "image_size": "parts keep the source size"}})
    draws = "".join(marker(REFINE, {"prompt": f"Only the {part} of the character in @img1, same art "
                                              "style, colours and proportions, nothing else, no text",
                                    "model": NANO_BANANA_3, "reference_handles": ["@img1"]}) for part in EMULATED_PARTS)
    # The setting is for the parts only: null gives it back to automatic for the pictures after them.
    return " " + frame + draws + marker("set_params", {"offering_id": EMULATED_OFFERING, "params": {"background": None}})


def remove_marker(handles):
    return " " + marker(REMOVE, {"reference_handles": list(handles)})


def generated_handles(messages):
    """Handles of the pictures a session's replies made (role generated), in order."""
    found = []
    for message in messages:
        for attachment in message.get("attachments") or []:
            if isinstance(attachment, dict) and attachment.get("kind") == "image" and attachment.get("role") == "generated" \
                    and attachment.get("handle") and attachment["handle"] not in found:
                found.append(attachment["handle"])
    return found


# ---------------------------------------------------------------- the source picture

def portrait_png(size=SOURCE_SIDE):
    """A 2D character portrait the scripts draw themselves: head, torso, two arms, legs, a sword and a cape on a plain
    background (flat colours, several separable parts; no imaging library)."""
    def inside(x, y, x0, y0, x1, y1):
        return x0 <= x < x1 and y0 <= y < y1

    unit = size / 512
    rows = []
    for y in range(size):
        row = bytearray()
        for x in range(size):
            px, py = x / unit, y / unit
            if (px - 256) ** 2 + (py - 110) ** 2 < 55 ** 2:
                colour = (232, 190, 160)
            elif inside(px, py, 190, 55, 322, 95):
                colour = (60, 40, 30)
            elif inside(px, py, 195, 170, 317, 340):
                colour = (40, 90, 160)
            elif inside(px, py, 140, 175, 195, 330) or inside(px, py, 317, 175, 372, 330):
                colour = (232, 190, 160)
            elif inside(px, py, 205, 340, 250, 470) or inside(px, py, 262, 340, 307, 470):
                colour = (70, 70, 90)
            elif inside(px, py, 392, 90, 412, 400):
                colour = (180, 180, 190)
            elif inside(px, py, 110, 170, 140, 420):
                colour = (150, 30, 40)
            else:
                colour = (250, 250, 250)
            row += bytes(colour)
        rows.append(bytes(row))
    return common.encode_png(size, size, rows)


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


def picture_fields(asset):
    return {"image_urls": [f"/api/assets/{asset}"], "attachments": [{"kind": "image", "imageSlot": 1, "assetId": asset}]}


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
    pending = live.pending_choices(session)
    return stage_facts(new_tasks(tasks, known), messages, pending, assistant_texts(messages)), messages, tasks


def sent_handles(messages):
    """Handles of the pictures and models the turn's user message carried (what the Agent was given to work on)."""
    sent = next((message for message in messages if message.get("role") == "user"), {})
    return [attachment.get("handle") for attachment in sent.get("attachments") or [] if isinstance(attachment, dict)]


def card_summary(card):
    """The kind of a choice card and the id and step tool of each option ('-' without a step), without any of its texts."""
    options = ", ".join(f"{option.get('id')}={option_step_tool(option) or '-'}" for option in option_list(card))
    return f"kind={card.get('kind')} options=[{options}]"


def print_turn(tag, facts, messages):
    print(f"INFO: [{tag}] sent={sent_handles(messages)} calls={facts['calls']} tasks={facts['capabilities']} "
          f"parts card={facts['parts_card']} labels={facts['language'] or '-'} list items={facts['list_items']}", flush=True)
    if facts["three_d_step"]:
        print(f"INFO: [{tag}] parts3d step: {'missing' if facts['three_d_step'] == '-' else facts['three_d_step']}; "
              f"first card handed back: {'yes' if facts['handed_back'] else 'no'}", flush=True)
    for card in call_cards(messages):
        print(f"INFO: [{tag}] choice card: {card_summary(card)}", flush=True)
    print(f"INFO: [{tag}] reply: {common.one_line((assistant_texts(messages) or [''])[-1], 260)}", flush=True)


def model_for(live, capabilities):
    for capability in capabilities:
        model = common.pick_model_id(live.offerings(capability))
        if model:
            return model
    return None


def pick_2d(card):
    """(answer, label) of the card's 2D option: the one named parts2d, else the first option that has no 3D step
    (a card with other ids still gets answered, its ids are judged on the first reply), or (None, None)."""
    options = option_list(card)
    chosen = next((option for option in options if option.get("id") == PARTS_2D), None) \
        or next((option for option in options if option.get("id") and option_step_tool(option) != THREE_D_STEP_TOOL), None)
    if chosen is None:
        return None, None
    return {"choice_id": card["id"], "option_id": chosen["id"]}, chosen.get("label") or chosen["id"]


def run_main(live, report, tag, samples, domain):
    emulate = live.shape == "fake"
    session = live.new_session(title=f"parts-compliance {tag}"[:40], approval="auto")
    model = model_for(live, ("text-to-image",))
    asset = live.client.upload_image(portrait_png(), filename="portrait.png")
    if not (model and asset):
        return report.failed(f"[{tag}] a 2D model and the source picture", f"model={model} asset={bool(asset)}")
    extra = picture_fields(asset)
    sample = {}
    samples.append(sample)
    known = {task.get("id") for task in live.tasks(session)}

    # 1. the first reply: the card and nothing else.
    outcome = turn(live, session, PROMPT + (card_marker() if emulate else ""), domain, model, known, **extra)
    if outcome is None:
        return report.failed(f"[{tag}] the first turn finished with a reply", "no reply or the reply failed")
    facts, messages, tasks = outcome
    sample["first"] = facts
    print_turn(f"{tag} first reply", facts, messages)
    for item, ok, detail in judge_first(facts):
        report.check(f"[{tag}] {item}", ok, detail)
    card = next((item for item in live.pending_choices(session) if is_parts_card(item)), None)
    if card is None:
        return report.skipped(f"[{tag}] the sample goes on (no pending parts card to answer)", "stopped after the first reply")
    answer, label = pick_2d(card)
    if answer is None:
        return report.skipped(f"[{tag}] the sample goes on (the card has no 2D option)", "stopped after the first reply")

    # 2. pick 2D: no paid task, the part list.
    known |= {task.get("id") for task in tasks}
    live._answered_choices.add(card.get("id"))
    outcome = turn(live, session, f"选择：{label}", domain, model, known, choiceAnswer=answer)
    if outcome is None:
        return report.failed(f"[{tag}] the turn that picks 2D finished with a reply", "no reply or the reply failed")
    facts, messages, tasks = outcome
    sample["pick"] = facts
    print_turn(f"{tag} picks 2D", facts, messages)
    for item, ok, detail in judge_pick(facts, judge_list=not emulate):
        report.check(f"[{tag}] {item}", ok, detail)
    if emulate:
        print(f"INFO: [{tag}] the fake chat model writes no part list: not judged", flush=True)

    # 3. 开始: N refine_image on Nano Banana 3, one remove_background for the parts that are not transparent.
    stage_known = {task.get("id") for task in tasks}
    all_messages, all_tasks, follow_ups, known_parts = [], [], 0, {}
    content = START + (start_markers() if emulate else "")
    while True:
        outcome = turn(live, session, content, domain, model, stage_known | {task.get("id") for task in all_tasks})
        if outcome is None:
            report.failed(f"[{tag}] the {START if not follow_ups else CONTINUE} turn finished with a reply", "no reply or the reply failed")
            break
        facts, messages, tasks = outcome
        all_messages += messages
        all_tasks = new_tasks(tasks, stage_known)
        print_turn(f"{tag} {START if not follow_ups else CONTINUE}", facts, messages)
        stage = stage_facts(all_tasks, all_messages, [], assistant_texts(all_messages),
                            transparent_parts(live, all_tasks, all_messages, known_parts))
        done = stage["remove_calls"] or stage["transparent"] >= MIN_PARTS
        if (done and not stage["uncovered"]) or follow_ups >= MAX_FOLLOW_UPS:
            break
        follow_ups += 1
        content = CONTINUE
        if emulate:
            # The parts exist now; the stand-in Agent names the ones not cut out yet the way the real one reads them from the chat.
            content += remove_marker(stage["uncovered"] or generated_handles(live.messages(session)))
    if all_messages:
        # A 开始 turn that never finished is already a failure above; judging its empty stretch would only repeat it.
        stage = stage_facts(all_tasks, all_messages, [], assistant_texts(all_messages),
                            transparent_parts(live, all_tasks, all_messages, known_parts))
        sample["start"], sample["follow_ups"] = stage, follow_ups
        print(f"INFO: [{tag}] follow-up turns after {START}: {follow_ups}", flush=True)
        for item, ok, detail in judge_start(stage):
            report.check(f"[{tag}] {item}", ok, detail)
    chain = stage_facts(new_tasks(live.tasks(session), set()), [], [], [])
    sample["chain"] = chain
    for item, ok, detail in judge_chain(chain):
        report.check(f"[{tag}] {item}", ok, detail)


def seed_model(live, session):
    """One finished fake text-to-3d task in the session, made the way the panel does (prepare, grant, submit).
    Returns (task, "") or (None, reason). The target is fake or mixed, so the seed is free."""
    offerings = [item for item in live.offerings("text-to-3d") if item.get("available") and item.get("id")]
    if not offerings:
        return None, "no available text-to-3d Offering"
    offering = offerings[0]
    declared = {parameter.get("name"): parameter for parameter in offering.get("parameters") or []}
    payload = {"prompt": SEED_PROMPT} if "prompt" in declared or not declared else {}
    for name, parameter in declared.items():
        if name not in payload and parameter.get("required") and parameter.get("default") is not None:
            payload[name] = parameter["default"]
    consent = offering.get("extra_credit_consent_parameter") or ("authorize_extra_credits" if "authorize_extra_credits" in declared else "")
    if consent:
        payload[consent] = True
    call = live.client.call
    status, prepared = call("POST", "/api/v1/tasks/prepare", {"session_id": session, "capability": "text-to-3d",
                                                              "offering_id": offering["id"], "input": payload})
    prepared_id = prepared.get("prepared_input_id") if isinstance(prepared, dict) else None
    if status not in (200, 201) or not prepared_id:
        return None, f"prepare: HTTP {status}"
    key = {"Idempotency-Key": f"parts-compliance-{prepared_id}"}
    status, grant = call("POST", "/api/v1/tasks/grants", {"prepared_input_id": prepared_id}, headers=key)
    request_id = grant.get("request_id") if isinstance(grant, dict) else None
    if status not in (200, 201) or not request_id:
        return None, f"grant: HTTP {status}"
    if grant.get("status") == "pending":
        status, _ = live.decide_grant(request_id, approve=True)
        if status != 200:
            return None, f"approve the seed: HTTP {status}"
    status, accepted = call("POST", "/api/v1/tasks", {"prepared_input_id": prepared_id, "authorization_request_id": request_id}, headers=key)
    task_id = (accepted.get("task_id") or accepted.get("id")) if isinstance(accepted, dict) else None
    if status not in (200, 201, 202) or not task_id:
        return None, f"submit: HTTP {status}"
    deadline = time.time() + SETTLE_SECONDS
    task = live.task(task_id)
    while time.time() < deadline and task.get("state") not in common.TERMINAL_TASK_STATES:
        time.sleep(3)
        task = live.task(task_id)
    return (task, "") if task.get("state") == common.SUCCESS_STATE else (None, f"the seed ended {task.get('state')}")


def model_asset(task):
    """The id of the seeded task's model file (a GLB when there is one), or ''."""
    assets = [asset for asset in task.get("assets") or [] if isinstance(asset, dict) and asset.get("id")]
    models = [asset for asset in assets if asset.get("role") == "model"] or assets
    glb = next((asset for asset in models if str(asset.get("variant") or "").lower() == "glb"), None)
    return str((glb or (models[0] if models else {})).get("id") or "")


def run_counter(live, report, tag, case, samples):
    _, label, prompt, with_picture, with_model, domain = case
    session = live.new_session(title=f"parts-compliance {label[:2]} {tag}"[:40], approval="auto")
    model = model_for(live, ("text-to-image",))
    extra = {}
    if with_picture:
        asset = live.client.upload_image(portrait_png(), filename="portrait.png")
        if not asset:
            return report.failed(f"[{tag}] the source picture was uploaded", "upload failed")
        extra.update(picture_fields(asset))
    if with_model:
        seeded, reason = seed_model(live, session)
        if seeded is None:
            return report.skipped(f"[{tag}] a 3D model was seeded", reason)
        extra["selection"] = [{"kind": "model", "taskId": seeded.get("id"), "assetId": model_asset(seeded)}]
        model = model_for(live, ("text-to-3d",)) or model
    if not model:
        return report.failed(f"[{tag}] a model is available", "none")
    known = {task.get("id") for task in live.tasks(session)}
    outcome = turn(live, session, prompt, domain, model, known, **extra)
    if outcome is None:
        return report.failed(f"[{tag}] the first turn finished with a reply", "no reply or the reply failed")
    facts, messages, _ = outcome
    samples.append({"first": facts})
    print_turn(tag, facts, messages)
    for item, ok, detail in judge_counter(facts):
        report.check(f"[{tag}] {item}", ok, detail)


def add_arguments(parser):
    parser.add_argument("--repeat", type=int, default=10, help="number of fresh-session samples of the main scenario (default 10)")
    parser.add_argument("--counter-repeat", type=int, default=3, help="number of samples of each counter-example (default 3)")
    parser.add_argument("--domain", choices=("image", "model-3d"), default="image", help="creative domain of the main scenario (default image)")
    parser.add_argument("--only", default=os.environ.get("PARTS_COMPLIANCE_ONLY", ""),
                        help="comma-separated scenario IDs, such as P,C2 (default PARTS_COMPLIANCE_ONLY, else all)")


def body(live, report):
    live.answer_pending_choices = lambda *a, **k: False  # cards are answered here, on purpose, never behind the scenes
    only = set(filter(None, live.arguments.only.split(",")))
    emulate = live.shape == "fake"
    print("INFO: " + ("MODE fake chat model: the script writes the fake:tool markers of an obedient Agent, so this run checks the "
                      "script and the stack, not the model's compliance" if emulate else
                      "MODE real chat model (mixed shape): 2D and 3D generation are fake; the verdicts measure the model"), flush=True)
    results = {}

    def guarded(name, runner, *args):
        try:
            runner(*args)
        except KeyboardInterrupt:
            raise
        except Exception as error:  # one broken sample is a failure, the others still run
            live.report.failed(f"[{name}] sample error", f"{type(error).__name__}: {common.one_line(str(error), 120)}")

    if not only or "P" in only:
        samples = results.setdefault("P main", [])
        for index in range(1, max(1, live.arguments.repeat) + 1):
            guarded(f"P #{index}", run_main, live, report, f"P #{index}", samples, live.arguments.domain)
    for case in COUNTERS:
        if only and case[0] not in only:
            continue
        samples = results.setdefault(case[1], [])
        for index in range(1, live.arguments.counter_repeat + 1):
            guarded(f"{case[0]} #{index}", run_counter, live, report, f"{case[0]} #{index}", case, samples)
    for scenario, samples in results.items():
        print(f"INFO: {distribution(scenario, samples)}", flush=True)


if __name__ == "__main__":
    use_agent_account_for_l5()
    # fake-default gate: the fake shape runs with no switch; a real chat model (mixed) needs both --live and ART_AI_LIVE_ACK=1.
    # three_d=True: a target with real 3D would need the Issue declaration of live_guard.py; precheck refuses it outright first.
    sys.exit(common.execute("parts-compliance-live", body, __doc__, add_arguments=add_arguments,
                            gate="fake-default", precheck=precheck, three_d=True))
