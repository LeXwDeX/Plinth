#!/usr/bin/env python3
"""#1459、#1461、#1462、#1463、#1465、#1466 dev-test 回归（fake 上游，零费用；只走 API）。

段（--only 可选，逗号分隔）：
  h35      Tripo H3.5 文生、图生各走一次面板路径：默认参数报价 105 Tripo credits、任务成功、六种格式都有产物（部分在成功后才转换，等到就绪）、
           字节数与 sha256 一致。多视图另跑 three-view-to-multiview-fake.py --offering tripo/tripo-h3.5-multiview/image-to-3d。
  default  #1459：没指定模型时 Agent 用 H3.5 做；它的结果直接接 Tripo 换贴图、绑骨检查、绑骨、分割、减面，都成功。
  quad     #1459：点名 H3.1 仍能出四边面。
  source   #1461、#1462：fake 对话模型按标记调用 retexture_model，看它实际用了哪个模型。
  words    #1465：「给它做一个尾巴」不算要求新做，同一轮新做的模型不拿去付费加工；「做一个动作人偶」算新做，不多问。
  correct  #1463：该加工却新建、用错图时退回一次；同一回复里原样再调用即执行；要求新做时不退回。
  part     #1466：拆分后只加工用户指的那个部件；同意加工部件不等于同意加工整个模型；要加工整个拆分模型时先问是哪个部件。
           #1475、#1467、#1476、#1473：「第 3 个」算选部件，「不」「不要 3 号」不算；连错两次要问用户；免费转换写明只含第 1 个部件；用句柄合并。
调用标记写在用户消息里，会被当成用户点名，所以标记里的 @ 与 # 一律写成 JSON 转义 \\u0040、\\u0023（不转义时 #3 会被当成用户写的编号），
正文里的才是用户写的。答话与标记之间用逗号隔开，否则标记会接在「第 3 个」「不」后面，不再是单独一句。
来源以血缘图里任务的来源边为准，不看 Agent 的话。

用法：python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/agent-model-source-fake.py [--only h35,default,quad,source,words,correct,part]
造数：标题带 rg-1462 的会话，每个会话 2 张小图、至多 5 个 fake 3D 任务。目标不是 fake 形态或给了 --live 时退出码 2。
最后一行 `=== agent-model-source-fake: PASS=n FAIL=n ===`；有 FAIL 时退出码 1。
"""
import argparse
import importlib.util
import json
import os
import struct
import sys
import time
import zlib

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from lib import (Api, Report, check_delivery, direct, last_assistant, log, new_session, require_fake,  # noqa: E402
                 set_mode, tasks, turn, turn_with_pictures, upload, wait_task, wait_tasks_settled)

ECHO = " [[fake:echo-tool-results]]"
H35 = "tripo/tripo-h3.5/"
FORMATS = {"GLB", "USDZ", "FBX", "OBJ", "STL", "3MF"}
RETEXTURE = "meshy/processing/retexture"
OVERRIDE = "the person wants this picture used as it is"


def picture(color, size=512):
    """One plain block in the middle of a white picture."""
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)
    low, high = size // 4, size * 3 // 4
    rows = b"".join(b"\x00" + b"".join(bytes(color if low <= x < high and low <= y < high else (255, 255, 255))
                                       for x in range(size)) for y in range(size))
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", size, size, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(rows)) + chunk(b"IEND", b""))


def call(name, **arguments):
    return name + " " + json.dumps(arguments).replace("@", "\\u0040").replace("#", "\\u0023")


def script(*steps):
    return " [[fake:script:" + "|".join(steps) + "|done]]" + ECHO


def retexture(model, picture_handle=None):
    # Meshy takes a prompt or a style picture, not both.
    style = {"reference_handles": [picture_handle]} if picture_handle else {"prompt": "warm wood"}
    return call("retexture_model", offering_id=RETEXTURE, source_task_id=model, **style)


def build(picture_handle):
    return call("create_model_3d_from_image", reference_handles=[picture_handle], prompt="a box", input_override_reason=OVERRIDE)


class Scene:
    """A session with @img1, @img2 and `models` finished 3D models (@model1, ...)."""

    def __init__(self, api, title, models=2):
        self.api = api
        self.sid = new_session(api, f"rg-1462 {title}")
        set_mode(api, self.sid, "auto")
        ok, why = turn_with_pictures(api, self.sid, "先看这两张图", [("a.png", picture((200, 60, 60))), ("b.png", picture((40, 90, 210)))])
        if not ok:
            raise SystemExit(f"{title}: {why}")
        self.models = []
        for index in range(models):
            new = self.say(f"新做一个 3D 模型：木盒 {index}", call("create_model_3d", prompt=f"a box {index}"))
            if len(new) != 1:
                raise SystemExit(f"{title}: model {index} was not made: {self.answer[:300]}")
            self.models.append(new[0]["id"])

    def say(self, text, *steps, **extra):
        """Send one turn; return the Tasks it made, finished."""
        before = {t["id"] for t in tasks(self.api, self.sid)}
        ok, why = turn(self.api, self.sid, text + (script(*steps) if steps else ""), creative_domain="model-3d", **extra)
        self.answer = last_assistant(self.api, self.sid) if ok else why
        return [t for t in wait_tasks_settled(self.api, self.sid, len(before))
                if t["id"] not in before and t["provider_id"] != "local"]  # the free format conversion runs by itself

    def select(self, index):
        return {"selection": [{"kind": "model", "taskId": self.models[index]}]}

    def sources(self, task):
        """What the lineage graph says the Task was made from: Task IDs and upload asset IDs."""
        _, body = self.api.json("GET", f"/api/v1/chat/sessions/{self.sid}/lineage")
        nodes = {n["id"]: n for n in body.get("nodes") or []}
        target = next((n["id"] for n in nodes.values() if n.get("task_id") == task["id"]), None)
        return [nodes.get(e.get("from"), {}).get("task_id") or e.get("from") for e in body.get("edges") or [] if e.get("to") == target]


def ran_on(scene, new, model):
    return len(new) == 1 and new[0]["state"] == "SUCCEEDED" and new[0]["capability"] == "retexture" and model in scene.sources(new[0])


def h35(api, r):
    sid = new_session(api, "rg-1462 h35")
    set_mode(api, sid, "auto")
    asset = upload(api, "a.png", picture((200, 60, 60)))
    for capability, payload in (("text-to-3d", {"prompt": "a plain cube"}), ("image-to-3d", {"reference_assets": [asset]})):
        step = direct(api, sid, H35 + capability, capability, payload)
        task = step.get("task") or {}
        end = time.time() + 90
        while task.get("resources_pending") and time.time() < end:  # the other formats are converted after success
            time.sleep(2)
            task = api.json("GET", f"/api/v1/tasks/{task['id']}")[1]
        total = (task.get("native_quote") or {}).get("total_amount")
        r.check(f"h35 {capability} 成功，默认报价 105", task.get("state") == "SUCCEEDED" and total == "105",
                f"state={task.get('state')} quote={total} {step.get('err', '')}")
        count, _, problems = check_delivery(api, task)
        formats = {a.get("format") for a in task.get("assets") or []}
        r.check(f"h35 {capability} 六种格式都交付", FORMATS <= formats and not problems, f"{count} 个产物 {sorted(f for f in formats if f)} {problems}")


def default(api, r):
    s = Scene(api, "default", models=1)
    model = s.models[0]
    made = next(t for t in tasks(api, s.sid) if t["id"] == model)
    r.check("1459 没指定模型时用 H3.5", made.get("offering_id") == H35 + "text-to-3d", str(made.get("offering_id")))
    steps = (("tripo/processing/texture", "retexture", {"prompt": "warm wood"}), ("tripo/processing/rig-check", "rig-check", {}),
             ("tripo/processing/rigging-v3", "rigging", {}), ("tripo/processing/rigging", "rigging", {"rig_type": "quadruped"}),
             ("tripo/geometry/segment", "mesh-segmentation", {}), ("tripo/geometry/decimate-triangle", "remesh", {}))
    started = [(o, direct(api, s.sid, o, capability, {"source_task": model, **extra}, wait=False)) for o, capability, extra in steps]
    for offering, step in started:
        task = wait_task(api, step["task_id"], 240) if step.get("task_id") else {}
        r.check(f"1459 H3.5 的结果可接 {offering}", task.get("state") == "SUCCEEDED", f"state={task.get('state')} {step.get('err', '')}")


def quad(api, r):
    s = Scene(api, "quad", models=0)
    new = s.say("新做一个 3D 模型，用 Tripo H3 v3.1 出四边面",
                call("set_params", offering_id="tripo/tripo-v3.1-full/text-to-3d", params={"quad": True}, reasons={"quad": "the person asked for quads"}),
                call("create_model_3d", prompt="a plain cube", model="tripo-v3.1-full"))
    got = [(t["offering_id"], t["state"], (t.get("native_quote") or {}).get("total_amount")) for t in new]
    r.check("1459 点名 H3.1 仍能出四边面，报价 95", got == [("tripo/tripo-v3.1-full/text-to-3d", "SUCCEEDED", "95")], f"{got} {s.answer[:400]}")


def source(api, r):
    s = Scene(api, "source")
    one, two = s.models
    new = s.say("用 @img1 给这个模型换贴图", retexture("@model1", "@img1"), **s.select(0))
    r.check("1462 选中模型后写 @图片，按选中的模型执行", ran_on(s, new, one), s.answer[:200])
    r.check("1462 结果写明实际用的模型", "source_model" in s.answer and "@model1" in s.answer, s.answer[:200])
    new = s.say("用 @img1 给这个模型换贴图", retexture("@model2", "@img1"), **s.select(0))
    r.check("1462 Agent 改用别的模型：不提交，要求先问", not new and "@model2" in s.answer and "Nothing was submitted" in s.answer, s.answer[:200])
    new = s.say("可以，就用那个", retexture("@model2", "@img1"), **s.select(0))
    r.check("1462 用户同意后继续", ran_on(s, new, two), s.answer[:200])
    new = s.say("给 @3Dv1 换贴图", retexture("@model1"), mentions=[{"token": "@3Dv1", "kind": "model", "taskId": one}], **s.select(1))
    r.check("1461 @ 选中的模型优先于舞台选中的", ran_on(s, new, one), s.answer[:200])
    new = s.say("给 @3Dv1 换贴图", retexture("@model2"), mentions=[{"token": "@3Dv1", "kind": "model", "taskId": one}], **s.select(1))
    r.check("1461 点名后 Agent 用别的模型：不提交", not new, s.answer[:200])
    new = s.say("@3Dv1 是哪个？", mentions=[{"token": "@3Dv1", "kind": "model", "taskId": one}])
    r.check("1461 只写引用不启动步骤", not new)

    s = Scene(api, "choice")
    new = s.say("换贴图，木纹", retexture("@model2"))
    r.check("1462 没选中又有两个模型：先问用哪个", not new and "@model1" in s.answer and "@model2" in s.answer, s.answer[:200])
    new = s.say("用 @model1", retexture("@model1"))
    r.check("1462 回答一次即继续", ran_on(s, new, s.models[0]), s.answer[:200])
    # The marker's own text says retexture, so the first create is handed back (#1463) and the second one runs.
    again = call("create_model_3d", prompt="another box")
    new = s.say("处理一下这个模型", again, again, retexture("@model4"), **s.select(0))
    r.check("1462 同一轮自己新做的模型：不拿去付费加工", [t["capability"] for t in new] == ["text-to-3d"] and "@model4, which costs credits" in s.answer,
            s.answer[-400:])

    other = Scene(api, "single", models=1)
    new = other.say("换贴图，木纹", retexture("@model1"))
    r.check("1462 只有一个模型时不问", ran_on(other, new, other.models[0]), other.answer[:200])
    new = other.say("给 @3Dv9 换贴图", retexture("@model1"), mentions=[{"token": "@3Dv9", "kind": "model", "taskId": s.models[0]}])
    r.check("1461 别的会话的模型不可用，不建任务", not new, other.answer[:200])


def words(api, r):
    s = Scene(api, "words", models=1)
    made = call("create_model_3d", prompt="a box")
    # Making the tail is no rebuild of the model, so the create runs; only the paid step on it asks.
    new = s.say("给它做一个尾巴再换贴图", made, retexture("@model2"), **s.select(0))
    r.check("1465 给它做一个尾巴：同一轮新做的模型不拿去付费加工", [t["capability"] for t in new] == ["text-to-3d"]
            and "@model2, which costs credits" in s.answer, s.answer[-400:])
    new = s.say("做一个动作人偶再换贴图", made, retexture("@model3"), **s.select(0))
    r.check("1465 做一个动作人偶：直接加工新做的模型，不多问", sorted(t["capability"] for t in new) == ["retexture", "text-to-3d"], s.answer[-400:])


def correct(api, r):
    s = Scene(api, "correct", models=1)
    new = s.say("用 @img1 给这个模型换贴图", build("@img1"), **s.select(0))
    r.check("1463 该换贴图却图生 3D：退回，不提交", not new and "这一步还没有提交" in s.answer and "@model1" in s.answer, s.answer[:200])
    new = s.say("用 @img1 给这个模型换贴图", build("@img1"), retexture("@model1", "@img1"), **s.select(0))
    r.check("1463 退回后改正，按选中的模型执行", ran_on(s, new, s.models[0]), s.answer[:200])
    new = s.say("把 @img1 做成 3D", build("@img2"))
    r.check("1463 用错图建模：退回，不提交", not new and "@img1" in s.answer, s.answer[:200])
    new = s.say("把 @img1 做成 3D", build("@img2"), build("@img2"))
    r.check("1463 原样再提交即执行，只退回一次", [t["capability"] for t in new] == ["image-to-3d"], s.answer[:200])
    new = s.say("把 @img1 做成 3D", call("create_model_3d", prompt="a box"))
    r.check("1463 点名了图却文生 3D：退回", not new, s.answer[:200])
    new = s.say("用 @img1 给这个模型换贴图", retexture("@model1", "@img2"), **s.select(0))
    r.check("1463 贴图参考用错图：退回", not new and "@img1" in s.answer, s.answer[:200])
    new = s.say("把 @img1 做成一个新的 3D 模型", build("@img1"), **s.select(0))
    r.check("1463 要求新做时不退回", [t["capability"] for t in new] == ["image-to-3d"], s.answer[:200])


def three_part_model(api, sid):
    """A static model of three parts that is a Task output of the session; the generated fake models cannot be split."""
    path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "smoke", "smoke-fake-stack.py")
    spec = importlib.util.spec_from_file_location("smoke_fake_stack", path)
    stack = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(stack)
    data = stack.make_static_glb([(name, (0.5, 0.5, 0.5, 1.0)) for name in ("arm", "leg", "torso")])
    asset = upload(api, "three.glb", data, "model/gltf-binary")
    gltf = direct(api, sid, stack.LOCAL_STATIC_GLB_TO_GLTF, "format-conversion", {"source_asset": asset})
    glb = direct(api, sid, stack.LOCAL_STATIC_GLTF_TO_GLB, "format-conversion", {"source_task": gltf.get("task_id")})
    return (glb.get("task") or {}).get("id"), gltf.get("err") or glb.get("err")


def part(api, r):
    s = Scene(api, "part", models=1)
    whole, why = three_part_model(api, s.sid)
    s.say("把这个模型拆成部件", call("process_model", step="model-split", source_task_id=whole, mode="node", min_part_ratio=0, max_parts=8))
    split = next((t for t in tasks(api, s.sid) if t["capability"] == "model-split"), {})
    r.check("1466 拆分成功", split.get("state") == "SUCCEEDED", f"{why} {split.get('state')} {s.answer[:300]}")
    if split.get("state") != "SUCCEEDED":
        return
    s.models.append(split["id"])
    split_id, wood = split["id"], "换贴图，木纹"
    new = s.say("给 @model2#1 换贴图", retexture("@model2"))
    r.check("1466 写明部件却要加工整个模型：退回，不提交", not new and "这一步还没有提交" in s.answer and "@model2#1" in s.answer, s.answer[:300])
    new = s.say("给 @model2#1 换贴图", retexture("@model2"), retexture("@model2#1"))
    r.check("1466 退回后改正，只加工那个部件，结果写明部件", ran_on(s, new, split_id) and '"handle\\":\\"@model2#1' in s.answer, s.answer[-500:])
    new = s.say(wood, retexture("@model2#3"), **s.select(0))
    r.check("1466 改用别的模型的部件：先问，问题写明部件", not new and "@model2#3" in s.answer and "Nothing was submitted" in s.answer, s.answer[:300])
    new = s.say("好的", retexture("@model2#3"), **s.select(0))
    r.check("1466 同意一次即执行，加工的是那个部件", ran_on(s, new, split_id) and '"handle\\":\\"@model2#3' in s.answer, s.answer[:500])
    s.say(wood, retexture("@model2#2"), **s.select(0))
    new = s.say("好的", retexture("@model2"), retexture("@model2"), **s.select(0))
    r.check("1466 同意加工部件，不拿去加工整个模型", not new and "@model2#1 … @model2#3" in s.answer, s.answer[-300:])
    new = s.say("给 @model2 换贴图", retexture("@model2"))
    r.check("1466 要加工整个拆分模型：先问是哪个部件，不按第 1 个部件付费", not new and "@model2#1 … @model2#3" in s.answer, s.answer[:300])
    new = s.say("3 号", retexture("@model2#3"))
    r.check("1466 只答编号也算回答，直接加工那个部件", ran_on(s, new, split_id) and '"handle\\":\\"@model2#3' in s.answer, s.answer[:500])
    # The split is the third 3D version of the session. The page selects it as a whole, whatever file is sent.
    files = [a["id"] for a in api.json("GET", f"/api/v1/tasks/{split_id}")[1]["assets"] if a.get("role") == "model"]
    # The version is typed by hand, so the message carries no mention of it.
    named = {"selection": [{"kind": "model", "taskId": split_id, "assetId": files[1]}]}
    unnamed = call("retexture_model", offering_id=RETEXTURE, prompt="warm wood")
    new = s.say("给 @3Dv3 #3 换贴图", unnamed, **named)
    r.check("1466 选中拆分结果、手打版本名写明第 3 个，调用没写来源：不提交", not new and ("@model2#" in s.answer or "source_task_id" in s.answer), s.answer[:300])
    new = s.say("给 @3Dv3 #3 换贴图", unnamed, retexture("@model2#3"), **named)
    r.check("1466 退回后改正，加工第 3 个", ran_on(s, new, split_id) and '"handle\\":\\"@model2#3' in s.answer, s.answer[-500:])
    free = [{"capability": "format-conversion", "parameters": {}}]
    new = s.say("把 @model2 转成 glTF", call("plan_model_processing", source_task_id="@model2", steps=free, use_default_offering=True))
    r.check("1466 整个拆分模型只做免费转换的计划：能建立，不问部件", not new and "加工计划已建立" in s.answer, s.answer[:300])
    r.check("1476 免费转换整个拆分模型：结果写明只含第 1 个部件", '"source_note' in s.answer.replace("\\", "") and "@model2#1" in s.answer, s.answer[:500])
    paid = free + [{"capability": "retexture", "offering_id": RETEXTURE, "parameters": {"prompt": "warm wood"}}]
    new = s.say("把 @model2 转成 glTF 再换贴图", call("plan_model_processing", source_task_id="@model2", steps=paid, use_default_offering=True))
    r.check("1466 计划里先免费转换再付费换贴图：先问部件，不建立", not new and "加工计划已建立" not in s.answer and "@model2#1 … @model2#3" in s.answer, s.answer[:300])
    s.say("给 @model2 换贴图", retexture("@model2"))
    new = s.say("第 3 个，", retexture("@model2#3"))
    r.check("1475 答「第 3 个」：直接加工那个部件", ran_on(s, new, split_id) and '"handle\\":\\"@model2#3' in s.answer, s.answer[:500])
    s.say("给 @model2 换贴图", retexture("@model2"))
    new = s.say("不要 3 号，其他随便", retexture("@model2#3"))
    r.check("1475 说了不要 3 号：不加工第 3 个", not new and "没有同意加工 @model2#3" in s.answer, s.answer[:300])
    new = s.say("给 @model2#3 换贴图", retexture("@model2#1"), retexture("@model2#1"))
    r.check("1475 写明部件后连错两次：问用户，不执行", not new and "确实要加工 @model2#1" in s.answer, s.answer[-500:])
    s.say(wood, retexture("@model2#2"), **s.select(0))
    new = s.say("不，", retexture("@model2#2"), **s.select(0))
    r.check("1467 答「不」：不执行", not new, s.answer[:300])
    s.say("把 @model2 的全部部件合并回去", call("process_model", step="model-merge", source_assets=["@model2"]))
    merged = [t["state"] for t in tasks(api, s.sid) if t["capability"] == "model-merge"]
    r.check("1473 用句柄合并拆分结果", merged == ["SUCCEEDED"], f"{merged} {s.answer[:300]}")


PARTS = {"h35": h35, "default": default, "quad": quad, "source": source, "words": words, "correct": correct, "part": part}


def main():
    require_fake()
    parser = argparse.ArgumentParser()
    parser.add_argument("--only", default=",".join(PARTS))
    chosen = parser.parse_args().only.split(",")
    unknown = [name for name in chosen if name not in PARTS]
    if unknown:
        parser.error("unknown part: " + ", ".join(unknown))
    api, r = Api().login(), Report("agent-model-source-fake")
    for name in chosen:
        log(f"--- {name}")
        PARTS[name](api, r)
    return r.finish()


if __name__ == "__main__":
    sys.exit(main())
