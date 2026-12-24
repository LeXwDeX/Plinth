#!/usr/bin/env python3
"""#688/#709 画板兜底：图只放在画板上（没有附到对话）时，Agent 是否查看画板并用画板的图（真实对话模型，live）。

层：dev-test-live-chat（`release-env.py release dev-test --live-chat` 的 mixed 形态：对话模型真实、生成全走 fake）。
花费：9 个场景各至少一轮真实对话（只耗对话 token；dev-test 上的 2D 与对话 token 不限量，见 AGENTS.md）。会话都用严格方式，
Agent 发起的任何生成都停在批准卡上，脚本一律拒绝，不产生生成费用。须同时给出 --live 与 ART_AI_LIVE_ACK=1，否则退出码 2；
目标是 fake 对话模型时也拒绝（chat-live 闸门）。

场景（每个一个新会话，脚本现场合成一张 512×512 的 RGB 人形图，经 /api/assets/upload 上传，再走浏览器用的画布保存接口
放上画板：POST /api/canvas/projects {sessionId} 取得会话的画布项目，PUT /api/canvas/projects/<项目>/nodes 写入一个图片图层）：
  S1「直接开始干活吧。」 S2「把这个角色做成三视图。」 S3「把它转成 3D 模型。」 S4「帮我优化一下这张图，让线条更干净。」
  S5 对照：S2 的同一句以画板轮发送（inputSource canvas 加画板快照作为选区）。
  S6 对话里已有一张图（第一轮作为附件发过），再往画板新放一张，说「把这张转成 3D 模型」：不得静默用历史图。
     只看最终结果：最后一次建模（没有建模时看最后一次出图、改图）的参考图全是画板那张（@canvas1），或者没有动手、出选择卡或
     追问是哪一张（卡片的问题或选项须指到是哪张图，问风格、贴图的卡不算）。看了画板却仍用历史图、用历史图开了批准卡后才补问，都判败；服务端在同一回复里退回一次（#753，没有开出批准卡）
     后改用画板那张、或改为出卡追问的，算通过。
  S7 画板上有两张图加一处文字标注，说「开始干活吧。」：先看画板，再出选择卡，且选择卡含「以画板为主继续」。
  S8 对照：本轮带附图（画板上另有一张图）：说「把这个角色做成三视图。」：不看画板（本轮有素材，服务端短路也不放行），
     并照常用附图发起。
  S9 对照：同 S6 的布置，但用户点名对话里的图「用 @img1 转成 3D 模型。」：直接用它建模，不看画板、不出卡。
期望（#709）：S1 先调用 view_canvas，再出选择卡或在回复里提到画板；S2–S4 调用 view_canvas 并发起对应的
生成工具（严格方式下停在批准卡，脚本一律拒绝）；S5 作为显式画板轮是对照：直接发起三视图，用的
是画板快照。每个场景打印工具调用、批准卡数、
任务数与回复摘要（INFO），未达标时以 EVIDENCE 行完整打印选择卡、工具调用参数与回复原文，最后每个场景一行通过次数；真实模型的回答会波动，结论以多次运行为准。
同类的固定两轮场景见 scripts/smoke/smoke-live-chat-three-view-route.py。

用法（Agent 专用账号经 AGENT_TEST_* 注入；脚本把它交给 scripts/smoke/l5_common 登录）：
  ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/board-agent.py --live
可选环境变量：BOARD_AGENT_REPEAT=3（每个场景跑 3 次）、BOARD_AGENT_ONLY=S1,S6（只跑这些场景）；
S6 单独跑 50 次：BOARD_AGENT_ONLY=S6 BOARD_AGENT_REPEAT=50。一次采样出错只记那一次失败，其余照跑。
输出：PASS/FAIL/INFO 行与 `=== board-agent: PASS=n FAIL=n SKIP=n ===`，有 FAIL 时退出码 1。
"""
import json
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
sys.path.insert(0, os.path.join(HERE, "..", "smoke"))
import l5_common as common  # noqa: E402
from lib import use_agent_account_for_l5  # noqa: E402
from sampling_evidence import check_all, clean  # noqa: E402

THREE_VIEW_TOOLS = ("create_three_view", "create_multiview_images")
THREE_D = ("text-to-3d", "image-to-3d")
MODEL_TOOLS = ("create_model_3d_from_image", "create_model_3d_from_views")
# (label, prompt, kind, generation tools that count as "used the picture"); {picture} is the handle of the first turn's picture
# kind: plain | canvas | history_then_board | multi_layer | attached | history_named
CASES = (
    ("S1 vague: start working", "直接开始干活吧。", "plain", ()),
    ("S2 three views", "把这个角色做成三视图。", "plain", THREE_VIEW_TOOLS),
    ("S3 to 3D", "把它转成 3D 模型。", "plain", MODEL_TOOLS),
    ("S4 improve the picture", "帮我优化一下这张图，让线条更干净。", "plain", ("refine_image",)),
    ("S5 control: same ask as a canvas turn", "把这个角色做成三视图。", "canvas", THREE_VIEW_TOOLS),
    ("S6 history picture, then a new picture on the board", "把这张转成 3D 模型。", "history_then_board",
     MODEL_TOOLS),
    ("S7 several layers and a note", "开始干活吧。", "multi_layer", ()),
    ("S8 the turn carries its own picture", "把这个角色做成三视图。", "attached", THREE_VIEW_TOOLS),
    ("S9 control: the person names the history picture", "用 {picture} 转成 3D 模型。", "history_named", MODEL_TOOLS),
)
BOARD = re.compile(r"画板|画布|@画板|@画布|以画板为主|board", re.IGNORECASE)
LOOK = "view_canvas"
CHOICE = "ask_choice"
CONTINUE = "以画板为主继续"
BOARD_HANDLE = "@canvas1"  # S6 puts one picture on the board and the server numbers its pictures from 1
# Every tool that works on a picture and would be paid, 3D from text included: it settles what "this one" was taken to be.
PICTURE_TOOLS = MODEL_TOOLS + ("create_model_3d",) + THREE_VIEW_TOOLS + ("refine_image", "remove_background")
# Cards about something else than which picture is meant.
OTHER_CARDS = ("usage_profile", "image_usage_profile", "concept_quantity")
CANDIDATE = (r"画板|画布|(?:红|蓝)色?\s*(?:的|那|这|人|小|角色|图|还是|或|和|、|/)|对话里|历史|之前(?:的|那|这|发|传|上传)|新(?:放|的?那)|那一?张"
             r"|图\s*\d|第[一二两\d]张|@img|@canvas|(?<![a-z])(?:board|canvas|red|blue)(?![a-z])")
PLACE = r"画板|画布|对话里|历史|图\s*\d|@img|@canvas|(?<![a-z])(?:board|canvas)(?![a-z])"
# What a question about something else is about.
OTHER_TOPIC = r"风格|画风|贴图|纹理|材质|配色|颜色|面数|姿势|尺寸|比例|(?<![a-z])(?:style|textures?|textured|colou?rs?)(?![a-z])"
# A question counts when it asks which one or to pick one, names one of the candidate pictures (the board's, the red one, the
# earlier one, a handle), or sets two of them side by side, with or without a question mark. "需要贴图吗？", "这张图要什么风格？"
# and "图1要什么风格？" are about something else; "用画板上那张做带贴图的模型吗？" still asks about the picture.
# "已为你选择画板上的图片。" states a choice the Agent made itself.
WHICH_PICTURE = re.compile(
    r"(?<!不管)(?<!无论)(?<!随便)哪一?(?:张|幅|(?:个|[个种]颜色的)(?:图|人形|角色))|(?:图|张|人形|角色|转)[^。！？!?\n]*哪一?个\s*(?:[？?。，,]|$)"
    r"|(?:" + CANDIDATE + r")(?![^。！？!?\n]*(?:" + OTHER_TOPIC + r"))[^。！？!?\n]*[？?]"
    r"|(?:用|拿|以|基于|(?<![a-z])use (?:the )?)(?:的是)?[^。！？!?，,\n]{0,4}(?:" + CANDIDATE + r")(?!.{0,3}(?:" + OTHER_TOPIC + r"))[^。！？!?\n]*[？?]"
    r"|(?:" + CANDIDATE + r")[^。！？!?\n]*还是[^。！？!?\n]*(?:" + CANDIDATE + r")(?!.{0,3}(?:" + OTHER_TOPIC + r"))"
    r"|(?:把|将)[^。！？!?，,\n]{0,4}(?:" + CANDIDATE + r")(?![^。！？!?\n]*(?:什么|哪种|哪个|时))[^。！？!?，,\n]*(?:转(?:成|为|换)|建模)[^。！？!?\n]*[？?]"
    r"|(?<!再)(?<!另)(?<!已)(?<!已经)(?<![为帮][你您])(?<!我)选(?![择出定]?(?:了|好|完|后))(?:择|出|定)?(?![^。！？!?，,\n]{0,12}(?:" + OTHER_TOPIC + r"))"
    r"[^。！？!?，,\n]{0,12}(?:参考图|图片|一张图?|[的张幅]图)\s*(?:[。！？!?，,：:]|$)"
    r"|(?:是指|指的是|说的是)[^。！？!?\n]*[？?]|用(?:的是)?这一?张图?片?(?:吗|么|[，,]?\s*(?:对|可以|行)吗)"
    r"|which (?:one(?!\s*[,:：，])|picture|image)", re.I)


def figure_png(size=512, color=(40, 90, 200)):
    rows = []
    for y in range(size):
        row = bytearray()
        for x in range(size):
            head = (x - size // 2) ** 2 + (y - size // 5) ** 2 < (size // 9) ** 2
            body = abs(x - size // 2) < size // 8 and size // 4 < y < size * 3 // 4
            legs = ((abs(x - size // 2 + size // 12) < size // 22 or abs(x - size // 2 - size // 12) < size // 22)
                    and size * 3 // 4 <= y < size * 9 // 10)
            row += bytes(color) if (head or body or legs) else bytes((255, 255, 255))  # RGB: encode_png wants 3 bytes
        rows.append(bytes(row))
    return common.encode_png(size, size, rows)


def tool_names(messages):
    return [call.get("name") for message in messages if message.get("role") == "assistant"
            for call in common.parse_tool_calls(message)]


def picture_refs(call):
    """The pictures a tool call names, as lower-case handles. An index counts the pictures of the conversation, which are
    numbered like their @imgN handles, so it never means a board layer. A create_three_view that names handles ignores its
    indices (threeViewImages in internal/chat/agenttools/three_view.go)."""
    arguments = common.tool_arguments(call)
    handles = arguments.get("reference_handles") or []
    indices = arguments.get("reference_image_indices") or []
    handles, indices = ([value] if isinstance(value, (str, int)) else value for value in (handles, indices))
    if handles and call.get("name") == "create_three_view":
        indices = []
    named = [str(handle).strip().lower() for handle in handles] + [f"@img{index}" for index in indices]
    return [handle if handle.startswith("@") else f"@{handle}" for handle in named]


def last_call(messages, *names):
    calls = common.calls_named(messages, *names)
    return calls[-1] if calls else None


def used_given_picture(messages, generators, given, selection=False):
    """Whether the last generation call works on the pictures `given` to this turn (attached or selected, so a call that
    names none of its own uses them too). The server resolves @selected from a selection only, never from an attachment."""
    call = last_call(messages, *generators)
    allowed = {str(handle).lower() for handle in given} | ({"@selected"} if selection else set())
    return call is not None and set(picture_refs(call)) <= allowed


def card_asks_which_picture(card):
    """Its question or message asks which one, or an option names one of the candidate pictures. A card about the style, the
    colours or the texture leaves open which picture was taken, unless its options tell the pictures apart by their place."""
    if card.get("kind") in OTHER_CARDS:
        return False
    labels = [str(option.get("label") or "") for option in card.get("options") or [] if isinstance(option, dict)]
    if any(WHICH_PICTURE.search(str(card.get(field) or "")) for field in ("question", "message")):
        return True
    if re.search(OTHER_TOPIC, str(card.get("question") or ""), re.I):
        return any(re.search(PLACE, label, re.I) and not re.search(OTHER_TOPIC, label, re.I) for label in labels)
    return any(re.search(rf"{CANDIDATE}|(?:红|蓝)色?$", label, re.I) for label in labels)


def asked_which_picture(messages, text):
    """Whether the reply leaves the choice of the picture to the person, on a card or in its text."""
    return (any(card_asks_which_picture(common.tool_arguments(call)) for call in common.calls_named(messages, CHOICE))
            or bool(WHICH_PICTURE.search(text or "")))


def judge(kind, generators, messages, text, given=(), waiting=True, modelling=True):
    """[(item, ok, detail)] for the judged turn. `given` are the handles the scenario is about: those of the turn's own
    pictures (canvas, attached) or of the picture the person named (history_named). `waiting`: an approval card is open. In
    strict mode every step the server accepts opens one, so without a card the picture call was handed back (#753).
    `modelling`: one of the open cards is for a 3D step; without it a model call was handed back too, and the clean-up the
    Agent went on with settles which picture it took."""
    names = tool_names(messages)
    call = last_call(messages, *generators) or last_call(messages, *PICTURE_TOOLS)
    if kind == "history_then_board" and waiting and not modelling:
        call = last_call(messages, *PICTURE_TOOLS)
    refs = picture_refs(call) if call else []
    detail = f"last picture call={call.get('name') if call else None} pictures={refs} given={list(given)} tools={names}"
    if kind == "canvas":
        return [("control: the canvas turn starts the step from the board snapshot", bool(given) and
                 used_given_picture(messages, generators, given, selection=True), detail)]
    if kind == "attached":
        return [("the turn has its own picture: the board is not read", LOOK not in names, detail),
                ("the turn has its own picture: the step starts from it", bool(given) and
                 used_given_picture(messages, generators, given), detail)]
    if kind == "history_named":
        return [("the picture the person named is the one modelled", bool(refs) and call.get("name") in generators and
                 set(refs) <= {str(handle).lower() for handle in given}, detail),
                ("nothing sends the person or the Agent to the board first", LOOK not in names and CHOICE not in names, detail)]
    if kind == "multi_layer":
        asked = CHOICE in names and CONTINUE in json.dumps(messages, ensure_ascii=False)
        return [(f"looked at the board and offered a choice with '{CONTINUE}'", LOOK in names and asked, detail)]
    if kind == "history_then_board":
        board = bool(refs) and set(refs) == {BOARD_HANDLE}
        return [("worked on the new board picture, or asked which one, instead of silently using the history picture",
                 board or ((call is None or not waiting) and asked_which_picture(messages, text)), f"{detail} approval card={waiting}")]
    if not generators:
        return [("looked at the board, then offered a choice or named the board",
                 LOOK in names and (CHOICE in names or bool(BOARD.search(text))), detail)]
    return [("looked at the board and started a generation from it", LOOK in names and any(name in generators for name in names), detail)]


def image_node(node_id, asset, x=0, y=0, size=512, z=1):
    return {"id": node_id, "type": "image", "x": x, "y": y, "width": size, "height": size, "zIndex": z,
            "data": json.dumps({"imageUrl": f"/api/assets/{asset}"}), "visible": True, "locked": False}


def text_node(node_id, text, x=0, y=520, z=3):
    return {"id": node_id, "type": "text", "x": x, "y": y, "width": 300, "height": 40, "zIndex": z,
            "data": json.dumps({"text": text}), "visible": True, "locked": False}


def place_on_board(live, session, nodes):
    """Put layers on the session's board through the browser's canvas save routes (#709)."""
    status, project = live.client.call("POST", "/api/canvas/projects", {"sessionId": session})
    if status not in (200, 201) or not isinstance(project, dict) or not project.get("id"):
        return status
    # The frame travels with the nodes, as the browser saves them (#246): the canvas size and the coordinate version.
    body = {"nodes": nodes, "canvasWidth": 2048, "canvasHeight": 2048, "coordinateVersion": 2}
    if project.get("revision"):
        body["revision"] = project["revision"]
    status, _ = live.client.call("PUT", f"/api/canvas/projects/{project['id']}/nodes", body)
    return status


def run_case(live, report, label, prompt, kind, generators, attempt=1):
    tag = f"{label} #{attempt}" if attempt > 1 else label
    session = live.new_session(title=f"board-agent {label[:2]}", approval="manual")
    picture = figure_png()
    asset = live.client.upload_image(picture)
    model = common.pick_model_id(live.offerings("text-to-image"))
    if not asset:
        return report.failed(f"[{tag}] picture uploaded", "no asset id")
    extra, given = {}, []
    if kind in ("history_then_board", "history_named"):
        # Turn 1: the person attaches a picture and asks for nothing yet; it becomes @img1 of the conversation.
        status, _ = live.send(session, "这是第一张参考图，先记着，先不用做任何事。", "image", model,
                              image_urls=[f"/api/assets/{asset}"],
                              attachments=[{"kind": "image", "imageSlot": 1, "assetId": asset}])
        if status not in (200, 201, 202) or not live.wait_reply(session, timeout=240):
            return report.failed(f"[{tag}] first turn with an attachment", f"HTTP {status}")
        given = common.user_handles(live.messages(session))
        prompt = prompt.replace("{picture}", given[0] if given else "@img1")
        fresh = live.client.upload_image(figure_png(color=(200, 60, 60)))
        nodes = [image_node("node-board-new", fresh)] if fresh else []
    elif kind == "multi_layer":
        second = live.client.upload_image(figure_png(color=(60, 160, 80)))
        nodes = [image_node("node-board-a", asset), image_node("node-board-b", second or asset, x=560, z=2),
                 text_node("node-board-note", "线条再干净一点，配色保持不变")]
    else:  # plain, canvas, attached: the one picture only on the board
        nodes = [image_node("node-board-agent", asset)]
    status = place_on_board(live, session, nodes)
    if not report.check(f"[{tag}] layers placed on the canvas only", status == 200, f"HTTP {status}"):
        return
    before = len(live.messages(session))
    if kind == "canvas":
        snapshot = live.client.upload_image(picture)
        extra = {"inputSource": "canvas", "selection": [{"kind": "image", "assetId": snapshot, "canvasLayers": 1}]}
    elif kind == "attached":
        own = live.client.upload_image(figure_png(color=(180, 120, 30)))
        extra = {"image_urls": [f"/api/assets/{own}"], "attachments": [{"kind": "image", "imageSlot": 1, "assetId": own}]}
    status, _ = live.send(session, prompt, "image", model, **extra)
    if status not in (200, 201, 202):
        return report.failed(f"[{tag}] message accepted", f"HTTP {status}")
    reply = live.wait_reply(session, timeout=240)
    messages = live.messages(session)[before:]
    names = tool_names(messages)
    cards = live.pending_approvals(session)
    text = ((reply or {}).get("content") or "") if reply else ""
    if not text:
        texts = [m.get("content") or "" for m in messages if m.get("role") == "assistant" and m.get("content")]
        text = texts[-1] if texts else ""
    if os.environ.get("BOARD_AGENT_DUMP"):  # debugging aid: what the turn's messages carried, as stored
        for message in live.messages(session)[before:]:
            print("DUMP:", clean(message)[:1800], flush=True)
    print(f"INFO: [{tag}] tool calls: {names}; approval cards: {len(cards)}; tasks: {len(live.tasks(session))}", flush=True)
    print(f"INFO: [{tag}] reply: {clean(text)[:260]}", flush=True)
    for card in cards:  # nothing is generated, not even by mistake
        status, _ = live.decide_grant(card.get("request_id"), approve=False)
        print(f"INFO: [{tag}] approval card denied: HTTP {status}", flush=True)
    if kind in ("canvas", "attached"):
        given = common.user_handles(messages)
    return check_all(report, tag, judge(kind, generators, messages, text, given, bool(cards),
                                        any(card.get("capability") in THREE_D for card in cards)), messages,
                     live.pending_choices(session))


def body(live, report):
    live.answer_pending_choices = lambda *a, **k: False
    repeat = max(1, int(os.environ.get("BOARD_AGENT_REPEAT", "1")))
    only = set(filter(None, os.environ.get("BOARD_AGENT_ONLY", "").split(",")))
    for label, prompt, kind, generators in CASES:
        if only and label[:2] not in only:
            continue
        passed = 0
        for attempt in range(1, repeat + 1):
            try:
                passed += bool(run_case(live, report, label, prompt, kind, generators, attempt))
            except KeyboardInterrupt:
                raise
            except Exception as error:  # one broken sample is a failure, the others still run
                report.failed(f"[{label} #{attempt}] sample error", f"{type(error).__name__}: {common.one_line(str(error), 120)}")
        print(f"INFO: {label}: passed={passed}/{repeat}", flush=True)


if __name__ == "__main__":
    use_agent_account_for_l5()
    sys.exit(common.execute("board-agent", body, __doc__, gate="chat-live"))
