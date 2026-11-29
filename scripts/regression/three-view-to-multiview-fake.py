#!/usr/bin/env python3
"""#738 三视图 → 多视图 3D 回归（dev-test，fake 上游，零费用；只走 API）。

多视图 Offering 现场从 /api/v1/offerings 选出：capability 为 image-to-3d 的可用 Offering 里，有 semantic 为
reference-views 参数的（与前端 multiviewModelOf 相同，当前是 Tripo v3.1 / P2 多视图），加上 Meshy 7.1 多视图
（它的多视角声明在私有 provider_options，公开投影看不到，按 ID 里的 -multiview/ 认出）。每个 Offering 一个会话
（auto 方式），锁定该 3D 模型，Agent 先出一张 fake 源图，再用 create_three_view 出三视图（正面、左侧、背面），
然后走两条入口：
  card   用户在三视图卡片上点「用三视图生成 3D」：发 Schema 文案 ui.studio.three_view.multiview_turn，带结构化
         多视图请求（chat.api.fields.multiview：group、model、已完成视角的 asset_id/task_id，与前端
         groupMultiview 相同）；fake 对话模型按标记调用 create_model_3d_from_views，图片与视角由服务端按请求绑定。
         卡片只给有 reference-views 参数的模型，所以 Meshy 7.1 多视图跳过这一条（只记 INFO）。
  agent  Agent 自己用三视图组：create_model_3d_from_views 只带 three_view_group（组的 run_id），服务端取组里
         已完成的视角。
期望：
  T   三视图组 complete，front、left、back 都 succeeded 且各有 output_asset_id。
  N   每条入口恰好新建 1 个 image-to-3d 任务，offering_id 为所选多视图 Offering；auto 方式下没有待批准卡。
  V   Offering 声明了 reference_views 时，冻结输入的 reference_views 等于组里已完成的视角（front、left、back）。
  L   血缘（chat_session_lineage）里该 3D 任务恰好有 3 条参考来源，能认出的都是三个视角任务。fake 的三张视角图
      字节相同，血缘按字节找来源时有多个候选而记为 unknown（#720 的已知限制），unknown 只记 INFO。
  S   任务 SUCCEEDED。
  D   产物逐个下载、字节数与 sha256 一致（check_delivery）；Offering outputs 里无条件必需的每个槽位
      （delivery 为 required 或缺省、没有 required_when，按 role 与 variant / variant_prefix 匹配）至少有 minimum 个
      required 产物；resources 里 delivery 为 required（或缺省）的资源都是 ready。
  G   必需的 model/gltf-binary 产物是可解析的 GLB（glTF 头与 JSON 块），贴图数只记 INFO（fake 与真实的贴图数
      差异见 docs/fake-register.md，本脚本不断言）。
  on-demand 格式（Tripo 混合路径 #462 的成功后转换）只记 INFO，不要求在 SUCCEEDED 时就绪。

用法（地址与 Agent 专用账号由 release-env.py 注入）：
  python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/three-view-to-multiview-fake.py [--offering <id> ...] [--only card,agent]
造数：每个 Offering 一个标题带 rg-738 的会话，1 张 fake 源图、3 张 fake 视角图与每条入口 1 个 fake 多视图 3D 任务；
全部 Offering 约 5–10 分钟。目标不是 fake 形态或给了 --live 时退出码 2。
最后一行 `=== three-view-to-multiview-fake: PASS=n FAIL=n ===`；有 FAIL 时退出码 1。
"""
import argparse
import json
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import (SOURCE_PICTURE, Api, Report, check_delivery, glb_counts, last_assistant, log,  # noqa: E402
                 new_session, offerings, pending, require_fake, set_mode, slot_states, slots_of, tasks,
                 three_view_marker, turn, wait_group, wait_task)

VIEWS = ("front", "left", "back")
PATHS = ("card", "agent")


def card_offers(offering):
    """The card's multiview model (src/lib/workspace/three-view.ts multiviewModelOf): a reference-views parameter."""
    return any(p.get("semantic") == "reference-views" and p.get("options") for p in offering.get("parameters") or [])


def select(api, wanted):
    # Meshy 7.1 多视图把多视角声明在私有 provider_options（endpoint multi-image-to-3d），公开投影里看不到，
    # 只能按 Offering ID 认出；它只走 agent 入口（卡片不提供，见 card_offers）。
    found = {oid: o for oid, o in offerings(api).items()
             if o.get("capability") == "image-to-3d" and o.get("available") and (card_offers(o) or "-multiview/" in oid)}
    return {k: v for k, v in sorted(found.items()) if not wanted or k in wanted}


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


def lineage_sources(api, sid, task_id):
    """(source task IDs, number of unknown sources) of the task's incoming reference edges, or None."""
    _, body = api.json("GET", f"/api/v1/chat/sessions/{sid}/lineage")
    nodes = {n["id"]: n for n in body.get("nodes") or []}
    target = next((n["id"] for n in nodes.values() if n.get("task_id") == task_id), None)
    if target is None:
        return None
    edges = [e for e in body.get("edges") or [] if e.get("to") == target and e.get("kind") == "reference"]
    known = sorted((nodes.get(e["from"]) or {}).get("task_id") for e in edges if e.get("evidence") != "unknown")
    return known, sum(1 for e in edges if e.get("evidence") == "unknown")


def new_3d_tasks(api, sid, before, seconds=90):
    end, found = time.time() + seconds, []
    while time.time() < end:
        found = [t for t in tasks(api, sid) if t["id"] not in before and t.get("capability") == "image-to-3d"]
        if found:
            time.sleep(2)  # a second task from the same turn would show up by now
            return [t for t in tasks(api, sid) if t["id"] not in before and t.get("capability") == "image-to-3d"]
        time.sleep(1)
    return found


def check_task(api, r, sid, oid, offering, label, created, views):
    if not r.check(f"{oid} {label} N 恰好新建 1 个 image-to-3d 任务，Offering 为所选多视图模型",
                   len(created) == 1 and created[0].get("offering_id") == oid,
                   str([(t.get("offering_id"), t.get("state")) for t in created]) + f"; reply: {last_assistant(api, sid)[:120]!r}"):
        return
    r.check(f"{oid} {label} N auto 方式下没有待批准卡", not pending(api, sid), f"cards={len(pending(api, sid))}")
    task = wait_task(api, created[0]["id"], 180)
    if "reference_views" in {p["name"] for p in offering.get("parameters") or []}:
        frozen = ((task.get("input") or {}).get("parameters") or {}).get("reference_views")
        r.check(f"{oid} {label} V 冻结 reference_views 为组里已完成的视角", frozen == [v["view"] for v in views], str(frozen))
    sources = lineage_sources(api, sid, task.get("id"))
    known, unknown = sources if sources else (None, 0)
    view_tasks = {v["task_id"] for v in views}
    r.check(f"{oid} {label} L 血缘有 {len(views)} 条参考来源，已知的都是视角任务",
            sources is not None and len(known) + unknown == len(views) and set(known) <= view_tasks,
            f"known={known} unknown={unknown}")
    if unknown:
        # fake 的三张视角图字节相同，血缘按字节找来源时多于一个候选而记为 unknown（#720 的已知限制）。
        log(f"INFO {oid} {label} lineage: {unknown} reference source(s) unknown (fake views share bytes, #720)")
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
    done = [{"view": key, "asset_id": slot.get("output_asset_id"), "task_id": slot.get("task_id")}
            for key, slot in slots_of(group).items() if slot.get("status") == "succeeded" and slot.get("output_asset_id")]
    if not r.check(f"{oid} T 三视图组 complete，正面、左侧、背面 succeeded",
                   bool(group) and group.get("complete") and [v["view"] for v in done] == list(VIEWS), str(states)):
        return
    labels = schema_text(schema, "ui.studio.three_view.view_separator") or "、"
    labels = labels.join(slots_of(group)[v["view"]].get("label") or v["view"] for v in done)
    field = (((schema.get("chat") or {}).get("api") or {}).get("fields") or {}).get("multiview")
    for path in paths:
        before = {t["id"] for t in tasks(api, sid)}
        if path == "card" and not card_offers(offering):
            log(f"INFO {oid} card: skipped, the three-view card does not offer this model (no reference-views parameter)")
            continue
        if path == "card":
            text = (schema_text(schema, "ui.studio.three_view.multiview_turn") or "用这组三视图的 {views} 视图生成 3D 模型").replace("{views}", labels)
            mark = '[[fake:tool:create_model_3d_from_views {"model":"%s"}]]' % offering["model_id"]
            request = {"group": group["run_id"], "model": offering["model_id"], "views": done}
            if not r.check(f"{oid} card Schema 声明结构化多视图字段", bool(field), str(field)):
                continue
            ok, why = turn(api, sid, text + " " + mark, seconds=200, creative_domain="model-3d", **{field: request})
        else:
            mark = '[[fake:tool:create_model_3d_from_views {"three_view_group":"%s"}]]' % group["run_id"]
            ok, why = turn(api, sid, "用三视图生成 3D " + mark, seconds=200, creative_domain="model-3d")
        if not r.check(f"{oid} {path} 回合完成", ok, why):
            continue
        check_task(api, r, sid, oid, offering, path, new_3d_tasks(api, sid, before), done)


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
        except Exception as error:  # a crash is a failure, never a silent pass
            report.check(f"{oid}: script error", False, f"{type(error).__name__}: {str(error)[:160]}")
    return report.finish()


if __name__ == "__main__":
    sys.exit(main())
