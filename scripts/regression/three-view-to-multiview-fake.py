#!/usr/bin/env python3
"""#738 三视图 → 多视图 3D 回归（dev-test，fake 上游，零费用；只走 API）。

多视图 Offering 现场从 /api/v1/offerings 选出：capability 为 image-to-3d 的可用 Offering 里，投影带 multiview 的
（#752 公开多视角声明：mode、views、required_view、min_items、max_items；与前端 multiviewModelOf 相同）；当前是 Tripo v3.1 / P2 多视图（labelled）与 Meshy 7.5 多视图（ordered）。每个 Offering 一个会话
（auto 方式），锁定该 3D 模型，Agent 先出一张 fake 源图，再用 create_three_view 出三视图（正面、左侧、背面），
然后走两条入口：
  card   用户在三视图卡片上点「用三视图生成 3D」：发 Schema 文案 ui.studio.three_view.multiview_turn，带结构化
         多视图请求（chat.api.fields.multiview：group、model、已完成视角的 asset_id/task_id，与前端
         groupMultiview 相同）；fake 对话模型按标记调用 create_model_3d_from_views，图片与视角由服务端按请求绑定。
         #752 PR3 起卡片也给顺序型模型（Meshy 7.5 多视图），它在正面完成后就可点、只发已完成的视角，所以顺序型
         另跑 card-1：同一个按钮只带正面 1 张（服务端只读请求里点名的视角，等价于其余视角还没完成时点下）。
  agent  Agent 自己用三视图组：create_model_3d_from_views 只带 three_view_group（组的 run_id），服务端取组里
         已完成的视角（3 张）。顺序型多视图（Meshy 7.5 多视图，判定见 O）另走 handles 路径（#752）：每种张数一个新会话，
         一个回合附上颜色不同的小 PNG（新会话里依次是 @img1、@img2、@img3），用 reference_handles 调用：
           handles-1  只附正面 1 张（ordered 的下限取 Offering 自己的 min_items，Meshy 为 1）；
           handles-2  附背面、正面 2 张（正面在第二位，带 reference_views 让服务端认出正面并挪到第一位）；
           handles-3  附左侧、正面、背面 3 张（正面居中，同样带 reference_views；#752 审查，PR #795）。
         handles 路径不查血缘（参考来源是上传图，不是任务），只查 N、S、D、G、O。
期望：
  T   三视图组 complete，front、left、back 都 succeeded 且各有 output_asset_id。
  N   每条入口恰好新建 1 个 image-to-3d 任务，offering_id 为所选多视图 Offering；auto 方式下没有待批准卡。
  V   Offering 声明了 reference_views 时，冻结输入的 reference_views 等于组里已完成的视角（front、left、back）。
  L   血缘（chat_session_lineage）里该 3D 任务恰好有 3 条参考来源，每条都是：三个视角任务之一；或 unknown（fake 的
      三张视角图字节相同，血缘按字节找来源时有多个候选，#720 的已知限制，只记 INFO）；或者只在 O 路径上，是替换该视角
      的那张上传图（kind 为 upload 且持有该资产；card 入口按前端写法只给被替换视角带 asset_id）。来源节点不存在、是别的任务或别的节点一律 FAIL。
  O   （R-752-4，#752）Meshy 7.5 多视图（provider meshy、ID 带 -multiview/；图片没有视角标签，按顺序送）的 card、
      card-1 与 agent 入口：先用免费的 replace 动作把左侧、背面换成两张颜色不同的小 PNG，让三张视角图字节各不相同（handles-1/2/3
      本来就附不同字节的图，张数分别是 1、2、3）；提交后读 fake 的
      测试控制路由 /fake/control/meshy-multi-image-requests（只记顺序、sha256 与 ai_model，不改 wire），断言该任务
      恰好对应 1 条新的创建记录；记录的 ai_model 是 meshy-7.5、meshy-7.1 或 latest（没写按 latest）时，再断言张数等于发出的图数（card 3、card-1 1、agent 3、handles-1/2/3 为 1、2、3）、
      第一张的 sha256 等于正面视角图（官方：这两种模型把第一张当正面，其余顺序无所谓；别的模型官方未写，只记 INFO）。
      控制路由地址由环境变量 FAKE_CONTROL_ORIGIN 给出（fake 上游的 http 源，例如本机 fake 栈的 127.0.0.1 端口）：
        - 没设：打印「INFO ... O 正面第一：顺序未覆盖」，不计 PASS 也不计 FAIL（dev-test 的 fake 上游只在 Compose
          网络内监听、不发布主机端口，从 dev-test 跑时就是这样）；
        - 设了却不可用（不是 http 源、连不上、404、应答不是 {"requests": [...]}，创建前或创建后任一次）：FAIL。
  S   任务 SUCCEEDED。
  D   产物逐个下载、字节数与 sha256 一致（check_delivery）；Offering outputs 里无条件必需的每个槽位
      （delivery 为 required 或缺省、没有 required_when，按 role 与 variant / variant_prefix 匹配）至少有 minimum 个
      required 产物；resources 里 delivery 为 required（或缺省）的资源都是 ready。
  G   必需的 model/gltf-binary 产物是可解析的 GLB（glTF 头与 JSON 块），贴图数只记 INFO（fake 与真实的贴图数
      差异见 docs/fake-register.md，本脚本不断言）。
  on-demand 格式（Tripo 混合路径 #462 的成功后转换）只记 INFO，不要求在 SUCCEEDED 时就绪。

用法（地址与 Agent 专用账号由 release-env.py 注入）：
  python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/three-view-to-multiview-fake.py [--offering <id> ...] [--only card,agent]
  本机 fake 栈上跑 O：见 scripts/regression/README.md「R-752-4」（设 FAKE_CONTROL_ORIGIN=http://127.0.0.1:<fake 端口>）。
造数：每个 Offering 一个标题带 rg-738 的会话，1 张 fake 源图、3 张 fake 视角图与每条入口 1 个 fake 多视图 3D 任务（顺序型的卡片入口 card、card-1 共 2 个）；
顺序型多视图另上传 2 张小 PNG 替换左侧、背面，另建 3 个标题带 rg-752 的会话（handles-1/2/3），共附 6 张小 PNG、建 3 个 fake 3D 任务；
全部 Offering 约 5–10 分钟。目标不是 fake 形态或给了 --live 时退出码 2。
最后一行 `=== three-view-to-multiview-fake: PASS=n FAIL=n ===`；有 FAIL 时退出码 1。
"""
import argparse
import hashlib
import json
import os
import sys
import time
import urllib.error
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import (SOURCE_PICTURE, Api, Report, base_problem, check_delivery, glb_counts, groups,  # noqa: E402
                 last_assistant, log, make_png, new_session, offerings, pending, require_fake, set_mode, slot_states,
                 slots_of, tasks, three_view_marker, turn, turn_with_pictures, upload, wait_group, wait_task)

VIEWS = ("front", "left", "back")
PATHS = ("card", "agent")
# #752: the fake's test-only record of the picture order of each accepted Meshy multi-image create.
FAKE_CONTROL_ENV = "FAKE_CONTROL_ORIGIN"
MULTI_IMAGE_REQUESTS = "/fake/control/meshy-multi-image-requests"
# Two distinct small pictures put in place of the left and back views (the front stays generated).
REPLACEMENT_COLORS = {"left": (40, 120, 220), "back": (40, 180, 90)}
# #752: the handles cases of an ordered model, as (label, attached views in order); the front is not always first.
# handles-3 (#752 review, PR #795): three pictures with the front in the middle (left, front, back).
HANDLE_CASES = (("handles-1", ("front",)), ("handles-2", ("back", "front")), ("handles-3", ("left", "front", "back")))
HANDLE_COLORS = {"front": (200, 60, 60), "back": (40, 180, 90), "left": (60, 90, 200)}
# The Multi Image to 3D page (read 2026-12-24): Meshy uses the first image as the front view. The older page said so for
# meshy-7.1 and latest only, so the older models are not checked. A create without ai_model runs on latest.
FRONT_FIRST_MODELS = ("meshy-7.5", "meshy-7.1", "latest")
DEFAULT_MODEL = "latest"


def card_offers(offering):
    """The card's multiview model (src/lib/workspace/three-view.ts multiviewModelOf): the public multiview projection
    (#752 PR3; Meshy 7.5 multiview included)."""
    return bool(offering.get("multiview"))


def select(api, wanted):
    # #752: /api/v1/offerings 给每个多视图 Offering 投影 multiview（mode、views、min_items、max_items）。
    # #752 PR3 起卡片按这份投影给出，Meshy 7.5 多视图（ordered）也走卡片入口（见 card_offers）。
    found = {oid: o for oid, o in offerings(api).items()
             if o.get("capability") == "image-to-3d" and o.get("available") and (o.get("multiview") or card_offers(o))}
    return {k: v for k, v in sorted(found.items()) if not wanted or k in wanted}


def ordered(offering):
    """Meshy 7.5 多视图: Meshy's multiview Offering, whose pictures carry no view labels and go in order."""
    # #752 PR3: the card offers it too (card_offers reads the public multiview projection), so that is no test here.
    return offering.get("provider_id") == "meshy" and "-multiview/" in str(offering.get("id") or "")


def fake_control_origin(environ=None):
    """(configured, origin, problem): whether FAKE_CONTROL_ORIGIN is set, the usable origin, or why it is not."""
    environ = os.environ if environ is None else environ
    origin = str(environ.get(FAKE_CONTROL_ENV, "")).strip().rstrip("/")
    if not origin:
        return False, None, None
    problem = base_problem(origin)
    return (True, None, f"{FAKE_CONTROL_ENV}: {problem}") if problem else (True, origin, None)


def multi_image_records(origin, opener=urllib.request.urlopen):
    """(records, None) from the fake's multi-image record, or (None, why not). Never a real upstream."""
    try:
        with opener(origin + MULTI_IMAGE_REQUESTS, timeout=10) as response:
            body = json.loads(response.read())
    except (urllib.error.URLError, OSError, ValueError) as error:
        return None, f"读不到 {MULTI_IMAGE_REQUESTS}：{type(error).__name__} {str(error)[:80]}"
    records = body.get("requests") if isinstance(body, dict) else None
    if not isinstance(records, list) or not all(isinstance(x, dict) for x in records):
        return None, f"{MULTI_IMAGE_REQUESTS} 的应答不是 {{\"requests\": [...]}}"
    return records, None


def finished_views(group):
    """The finished views as the card sends them (src/lib/workspace/three-view.ts groupMultiview): a view the person
    replaced with an upload carries no task_id, only its input asset."""
    views = []
    for key, slot in slots_of(group).items():
        if slot.get("status") != "succeeded" or not slot.get("output_asset_id"):
            continue
        view = {"view": key, "asset_id": slot.get("output_asset_id")}
        if slot.get("task_id") and not slot.get("replaced"):
            view["task_id"] = slot["task_id"]
        views.append(view)
    return views


def picture_digest(api, task_id, asset_id):
    status, raw = api.raw("GET", f"/api/v1/tasks/{task_id}/assets/{asset_id}")
    return hashlib.sha256(raw).hexdigest() if status == 200 and raw else None


def distinct_views(api, r, sid, oid, group):
    """Replace the left and back views by two distinct uploads.

    Returns (group, {view: sha256}, {replacing asset IDs}) or (None, {}, set())."""
    run = group["run_id"]
    front = slots_of(group)["front"]
    digests = {"front": picture_digest(api, front.get("task_id"), front.get("output_asset_id"))}
    for view, color in REPLACEMENT_COLORS.items():
        picture = make_png(color=color)
        asset = upload(api, f"rg-752-{view}.png", picture)
        status, _ = api.json("POST", f"/api/v1/chat/sessions/{sid}/three-views/{run}/views/{view}",
                             {"action": "replace", "asset_id": asset}) if asset else (0, {})
        if not r.check(f"{oid} agent O 用上传图替换 {view} 视角（免费 replace）", status == 200, f"asset={bool(asset)} HTTP {status}"):
            return None, {}, set()
        digests[view] = hashlib.sha256(picture).hexdigest()
    group = next((g for g in groups(api, sid) if g.get("run_id") == run), None)
    replaced = {key: slot.get("output_asset_id") for key, slot in slots_of(group).items()}
    ok = bool(digests["front"]) and len(set(digests.values())) == len(VIEWS) and all(replaced.get(v) for v in VIEWS)
    if not r.check(f"{oid} agent O 三张视角图字节各不相同", ok, json.dumps({k: (v or "")[:12] for k, v in digests.items()})):
        return None, {}, set()
    return group, digests, {replaced[v] for v in REPLACEMENT_COLORS}


def check_order(r, oid, records, before, created, digests, views, label="agent"):
    """The front-first check on the records the fake listed after the create (records read by the caller)."""
    new = [x for x in records if x.get("sequence", 0) > before]
    if not r.check(f"{oid} {label} O fake 恰好收到 1 次新的多图创建", len(new) == 1 and len(created) == 1,
                   f"new records={len(new)}"):
        return
    images = new[0].get("images") or []
    names = {digest: view for view, digest in digests.items()}
    order = [names.get(i.get("sha256"), "?") for i in images]
    model = new[0].get("ai_model") or DEFAULT_MODEL
    log(f"INFO {oid} {label} O fake 收到的图片顺序 {order}（ai_model {model}）")
    if model not in FRONT_FIRST_MODELS:
        log(f"INFO {oid} {label} O 正面第一：不断言（官方只对 {'/'.join(FRONT_FIRST_MODELS)} 写了首张是正面）")
        return
    r.check(f"{oid} {label} O 收到 {len(views)} 张图，第一张是正面视角图（ai_model {model}）",
            len(images) == len(views) and images[0].get("sha256") == digests["front"], str(order))


def schema_text(schema, key):
    messages = (schema.get("content") or {}).get("messages") or {}
    if key in messages:
        return messages[key]
    node = messages
    for part in key.split("."):
        node = node.get(part) if isinstance(node, dict) else None
    return node if isinstance(node, str) else ""


def matches(declared, asset):
    if asset.get("role") != declared.get("role"):
        return False
    if declared.get("variant"):
        return asset.get("variant") == declared["variant"]
    if declared.get("variant_prefix"):
        return str(asset.get("variant") or "").startswith(declared["variant_prefix"])
    return True


def required_slots(offering):
    return [o for o in offering.get("outputs") or []
            if o.get("delivery", "required") == "required" and not o.get("required_when") and (o.get("minimum") or 0) > 0]


def slot_name(declared):
    return declared["role"] + "/" + (declared.get("variant") or declared.get("variant_prefix") or "*")


def lineage_verdict(body, task_id, view_tasks, replaced, count):
    """(ok, facts) of the task's incoming reference edges in a lineage body.

    Every edge is unknown (#720), a view task, or, for a view replaced by an upload (replaced: the replacing
    asset IDs), an upload node holding that asset; an edge to a missing node or any other node fails."""
    nodes = {n.get("id"): n for n in body.get("nodes") or []}
    target = next((n["id"] for n in nodes.values() if task_id and n.get("task_id") == task_id), None)
    if target is None:
        return False, {"bad": ["3D 任务不在血缘图里"]}
    edges = [e for e in body.get("edges") or [] if e.get("to") == target and e.get("kind") == "reference"]
    facts = {"known": [], "unknown": 0, "uploads": [], "bad": []}
    for edge in edges:
        if edge.get("evidence") == "unknown":
            facts["unknown"] += 1
            continue
        node = nodes.get(edge.get("from"))
        if node is None:
            facts["bad"].append(f"{edge.get('from')}: 节点不存在")
        elif node.get("task_id"):
            facts["known"].append(node["task_id"])
        elif node.get("kind") == "upload" and {a.get("id") for a in node.get("assets") or []} & replaced:
            facts["uploads"].extend(sorted({a.get("id") for a in node.get("assets") or []} & replaced))
        else:
            facts["bad"].append(f"{edge.get('from')}: {node.get('kind')} 不是视角任务，也不是替换视角的上传图")
    ok = (not facts["bad"] and set(facts["known"]) <= view_tasks and sorted(facts["uploads"]) == sorted(replaced)
          and len(facts["known"]) + facts["unknown"] + len(facts["uploads"]) == count)
    return ok, facts


def new_3d_tasks(api, sid, before, seconds=90):
    end, found = time.time() + seconds, []
    while time.time() < end:
        found = [t for t in tasks(api, sid) if t["id"] not in before and t.get("capability") == "image-to-3d"]
        if found:
            time.sleep(2)  # a second task from the same turn would show up by now
            return [t for t in tasks(api, sid) if t["id"] not in before and t.get("capability") == "image-to-3d"]
        time.sleep(1)
    return found


def check_task(api, r, sid, oid, offering, label, created, views, replaced=frozenset(), lineage=True):
    if not r.check(f"{oid} {label} N 恰好新建 1 个 image-to-3d 任务，Offering 为所选多视图模型",
                   len(created) == 1 and created[0].get("offering_id") == oid,
                   str([(t.get("offering_id"), t.get("state")) for t in created]) + f"; reply: {last_assistant(api, sid)[:120]!r}"):
        return
    r.check(f"{oid} {label} N auto 方式下没有待批准卡", not pending(api, sid), f"cards={len(pending(api, sid))}")
    task = wait_task(api, created[0]["id"], 180)
    if "reference_views" in {p["name"] for p in offering.get("parameters") or []}:
        frozen = ((task.get("input") or {}).get("parameters") or {}).get("reference_views")
        r.check(f"{oid} {label} V 冻结 reference_views 为组里已完成的视角", frozen == [v["view"] for v in views], str(frozen))
    if lineage:
        # The handles cases attach uploads, which are no task: their sources are not checked (lineage=False).
        _, body = api.json("GET", f"/api/v1/chat/sessions/{sid}/lineage")
        ok, facts = lineage_verdict(body if isinstance(body, dict) else {}, task.get("id"), {v.get("task_id") for v in views if v.get("task_id")},
                                    set(replaced), len(views))
        r.check(f"{oid} {label} L 血缘有 {len(views)} 条参考来源，都是视角任务、unknown"
                + ("或替换视角的上传图" if replaced else ""), ok, json.dumps(facts, ensure_ascii=False)[:300])
    else:
        facts = {}
    if facts.get("unknown"):
        # fake 的三张视角图字节相同，血缘按字节找来源时多于一个候选而记为 unknown（#720 的已知限制）。
        log(f"INFO {oid} {label} lineage: {facts['unknown']} reference source(s) unknown (fake views share bytes, #720)")
    if facts.get("uploads"):
        log(f"INFO {oid} {label} lineage: {len(facts['uploads'])} reference source(s) are the uploads that replaced views")
    if not r.check(f"{oid} {label} S SUCCEEDED", task.get("state") == "SUCCEEDED", str(task.get("state"))):
        return
    count, roles, problems = check_delivery(api, task)
    r.check(f"{oid} {label} D 产物逐个下载，字节数与 sha256 一致", count > 0 and not problems, f"assets={count} {problems[:3]}")
    assets = task.get("assets") or []
    for declared in required_slots(offering):
        have = [a for a in assets if a.get("required") and matches(declared, a)]
        r.check(f"{oid} {label} D 必需槽位 {slot_name(declared)} 至少 {declared['minimum']} 个", len(have) >= declared["minimum"],
                f"got {len(have)}")
    resources = task.get("resources") or []
    blocking = [x for x in resources if x.get("delivery", "required") == "required" and x.get("state") != "ready"]
    r.check(f"{oid} {label} D 必需资源都是 ready", not blocking, json.dumps(blocking, ensure_ascii=False)[:200])
    later = sorted(f"{x.get('variant')}={x.get('state')}" for x in resources if x.get("delivery") == "on-demand")
    if later:
        log(f"INFO {oid} {label} on-demand resources: {', '.join(later)} (resources_pending={task.get('resources_pending')})")
    glbs = [a for a in assets if a.get("required") and a.get("media_type") == "model/gltf-binary"]
    counts = None
    if glbs:
        status, raw = api.raw("GET", glbs[0]["url"])
        counts = glb_counts(raw) if status == 200 else {"error": f"HTTP {status}"}
    r.check(f"{oid} {label} G 必需的 GLB 可解析", bool(counts) and "error" not in counts, str(counts))
    log(f"INFO {oid} {label} GLB counts {counts}")


def handle_cases(api, r, oid, offering):
    """#752: an ordered model takes 1 to 3 attached pictures through reference_handles, each in a fresh session so
    the turn's pictures are @img1, @img2, @img3; the fake must receive the front picture first."""
    configured, origin, problem = fake_control_origin()
    if configured and not r.check(f"{oid} handles O {FAKE_CONTROL_ENV} 可用", origin, problem):
        return
    for label, views in HANDLE_CASES:
        sid = new_session(api, f"rg-752-{label}-{offering['model_id']}")
        set_mode(api, sid, "auto")
        status, _ = api.json("PUT", f"/api/v1/chat/sessions/{sid}/model3d", {"explicit_model_3d": oid})
        if not r.check(f"{oid} {label} 锁定 3D 模型", status == 200, f"HTTP {status}"):
            continue
        pictures = [(f"rg-752-{view}.png", make_png(color=HANDLE_COLORS[view])) for view in views]
        digests = {view: hashlib.sha256(data).hexdigest() for view, (_, data) in zip(views, pictures)}
        # The checkerboard placeholders fail the 3D input checklist (input_gate) that attached pictures go through;
        # the gate is not under test here, so the call carries the override reason like the fake stack smoke does.
        arguments = {"model": offering["model_id"], "reference_handles": [f"@img{i + 1}" for i in range(len(views))],
                     "input_override_reason": "regression placeholder pictures, not a real 3D input"}
        if views[0] != "front":
            # The front is not the first attached picture: the view names let the server move it first (#752 P2).
            arguments["reference_views"] = list(views)
        before_records = None
        if origin:
            records, why = multi_image_records(origin)
            if not r.check(f"{oid} {label} O 创建前读 fake 控制路由", records is not None, why or ""):
                continue
            before_records = max([x.get("sequence", 0) for x in records], default=0)
        before = {t["id"] for t in tasks(api, sid)}
        mark = "[[fake:tool:create_model_3d_from_views %s]]" % json.dumps(arguments, separators=(",", ":"))
        ok, problem = turn_with_pictures(api, sid, f"用这 {len(views)} 张图生成 3D " + mark, pictures,
                                         seconds=200, creative_domain="model-3d")
        if not r.check(f"{oid} {label} 回合完成", ok, problem):
            continue
        created = new_3d_tasks(api, sid, before)
        check_task(api, r, sid, oid, offering, label, created, [{"view": v, "task_id": None} for v in views],
                   lineage=False)
        if not origin:
            log(f"INFO {oid} {label} O 正面第一：顺序未覆盖（{FAKE_CONTROL_ENV} 未设置；dev-test 的 fake 上游不发布主机端口）")
            continue
        records, why = multi_image_records(origin)
        if r.check(f"{oid} {label} O 创建后读 fake 控制路由", records is not None, why or ""):
            check_order(r, oid, records, before_records, created, digests, [{"view": v} for v in views], label)


def one(api, r, schema, oid, offering, paths):
    sid = new_session(api, f"rg-738-{offering['model_id']}")
    set_mode(api, sid, "auto")
    status, _ = api.json("PUT", f"/api/v1/chat/sessions/{sid}/model3d", {"explicit_model_3d": oid})
    r.check(f"{oid} 锁定 3D 模型", status == 200, f"HTTP {status}")
    turn(api, sid, "画一个角色 " + SOURCE_PICTURE, seconds=90)
    time.sleep(2)
    turn(api, sid, "做三视图 " + three_view_marker(), seconds=200)
    group = wait_group(api, sid, lambda g: g.get("complete"), 150)
    states = slot_states(group)
    done = finished_views(group)
    if not r.check(f"{oid} T 三视图组 complete，正面、左侧、背面 succeeded",
                   bool(group) and group.get("complete") and [v["view"] for v in done] == list(VIEWS), str(states)):
        return
    order = None
    if ordered(offering) and ("agent" in paths or "card" in paths):
        configured, origin, problem = fake_control_origin()
        if configured and not r.check(f"{oid} O {FAKE_CONTROL_ENV} 可用", origin, problem):
            return
        group, digests, _ = distinct_views(api, r, sid, oid, group)
        if group is None:
            return
        done = finished_views(group)
        order = {"origin": origin, "digests": digests}
    field = (((schema.get("chat") or {}).get("api") or {}).get("fields") or {}).get("multiview")
    entries = []
    for path in paths:
        if path == "card" and ordered(offering):
            # #752 PR3: an ordered model's card button works once the front view is done and sends only the finished
            # views; card-1 is that press with the front alone (the server reads only the views the request names).
            entries.append(("card-1", path, [v for v in done if v["view"] == "front"]))
        entries.append((path, path, done))
    for label, path, views in entries:
        before = {t["id"] for t in tasks(api, sid)}
        if path == "card" and not card_offers(offering):
            log(f"INFO {oid} card: skipped, the three-view card does not offer this model (no multiview projection)")
            continue
        before_records = None
        if order and order["origin"]:
            records, why = multi_image_records(order["origin"])
            if not r.check(f"{oid} {label} O 创建前读 fake 控制路由", records is not None, why or ""):
                continue
            before_records = max([x.get("sequence", 0) for x in records], default=0)
        if path == "card":
            names = (schema_text(schema, "ui.studio.three_view.view_separator") or "、").join(
                slots_of(group)[v["view"]].get("label") or v["view"] for v in views)
            text = (schema_text(schema, "ui.studio.three_view.multiview_turn") or "用这组三视图的 {views} 视图生成 3D 模型").replace("{views}", names)
            mark = '[[fake:tool:create_model_3d_from_views {"model":"%s"}]]' % offering["model_id"]
            request = {"group": group["run_id"], "model": offering["model_id"], "views": views}
            if not r.check(f"{oid} {label} Schema 声明结构化多视图字段", bool(field), str(field)):
                continue
            ok, why = turn(api, sid, text + " " + mark, seconds=200, creative_domain="model-3d", **{field: request})
        else:
            mark = '[[fake:tool:create_model_3d_from_views {"three_view_group":"%s"}]]' % group["run_id"]
            ok, why = turn(api, sid, "用三视图生成 3D " + mark, seconds=200, creative_domain="model-3d")
        if not r.check(f"{oid} {label} 回合完成", ok, why):
            continue
        created = new_3d_tasks(api, sid, before)
        # The uploads that replaced views (no task_id, as the card sends them) are lineage sources too (#752 PR1).
        replaced = frozenset(v["asset_id"] for v in views if not v.get("task_id")) if order else frozenset()
        check_task(api, r, sid, oid, offering, label, created, views, replaced)
        if order:
            if not order["origin"]:
                log(f"INFO {oid} {label} O 正面第一：顺序未覆盖（{FAKE_CONTROL_ENV} 未设置；dev-test 的 fake 上游不发布主机端口）")
                continue
            records, why = multi_image_records(order["origin"])
            if r.check(f"{oid} {label} O 创建后读 fake 控制路由", records is not None, why or ""):
                check_order(r, oid, records, before_records, created, order["digests"], views, label)


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--offering", action="append", default=[], help="only this multiview Offering id (repeatable)")
    parser.add_argument("--only", default=",".join(PATHS), help="comma-separated entry paths: " + ",".join(PATHS))
    parser.add_argument("--live", action="store_true", help=argparse.SUPPRESS)  # refused by require_fake()
    arguments = parser.parse_args()
    require_fake()
    api = Api().login()
    report = Report("three-view-to-multiview-fake")
    paths = [p.strip() for p in arguments.only.split(",") if p.strip()]
    for path in paths:
        if path not in PATHS:
            report.check(f"unknown path {path}", False)
    paths = [p for p in paths if p in PATHS]
    _, schema = api.json("GET", "/api/v1/schema")
    schema = schema.get("schema", schema)
    chosen = select(api, set(arguments.offering))
    report.check("找到可用的多视图 3D Offering", bool(chosen), json.dumps(sorted(chosen)))
    for oid, offering in chosen.items():
        log(f"--- {oid}")
        try:
            one(api, report, schema, oid, offering, paths)
            if "agent" in paths and ordered(offering):
                handle_cases(api, report, oid, offering)
        except Exception as error:  # a crash is a failure, never a silent pass
            report.check(f"{oid}: script error", False, f"{type(error).__name__}: {str(error)[:160]}")
    return report.finish()


if __name__ == "__main__":
    sys.exit(main())
