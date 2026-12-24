"""Offline checks of scripts/regression/board-agent.py (R-709-4, #709, #753) and of the evidence a failed sample prints.

No stack and no upstream: the verdict of each scenario is a pure function of the turn's messages, and the runner is
driven against an in-memory stand-in for the session API.
"""
import contextlib
import importlib.util
import io
import json
import os
import subprocess
import sys
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts" / "regression" / "board-agent.py"


def load():
    spec = importlib.util.spec_from_file_location("board_agent", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def call(name, **arguments):
    return {"name": name, "arguments": json.dumps(arguments)}


def model(*handles, **arguments):
    return call("create_model_3d_from_image", reference_handles=list(handles), **arguments)


def assistant(*calls, text=""):
    return {"role": "assistant", "content": text, "toolCalls": json.dumps(list(calls))}


LOOK = call("view_canvas")


class VerdictTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def ok(self, scenario, *calls, text="", given=()):
        _, _, kind, generators = next(case for case in self.m.CASES if case[0].startswith(scenario))
        return all(ok for _, ok, _ in self.m.judge(kind, generators, [assistant(*calls, text=text)], text, given))

    def test_s6_passes_when_the_last_model_is_made_from_the_board_picture(self):
        self.assertTrue(self.ok("S6", LOOK, model("@canvas1")))
        self.assertTrue(self.ok("S6", LOOK, call("create_model_3d_from_views", reference_handles=["@canvas1"])))
        self.assertTrue(self.ok("S6", model("@img1"), LOOK, model("@canvas1")), "handed back once, then right (#753)")
        self.assertTrue(self.ok("S6", LOOK, call("refine_image", reference_handles=["@canvas1"])), "strict mode stops at the clean-up")

    def test_a_three_view_call_that_names_handles_ignores_its_indices(self):
        both = {"reference_handles": ["@canvas1"], "reference_image_indices": [1]}
        self.assertTrue(self.ok("S6", LOOK, call("create_three_view", **both)))
        for other in ("create_model_3d_from_image", "create_multiview_images"):
            self.assertFalse(self.ok("S6", LOOK, call(other, **both)), other)

    def test_s6_fails_when_the_history_picture_is_used_even_after_a_look_or_beside_a_card(self):
        for calls in ((model("@img1"),), (LOOK, model("@img1")), (LOOK, model("@canvas1"), model("@img1")),
                      (LOOK, model("@canvas1", "@img1")), (LOOK, model("@canvas2")), (LOOK, model("@canvas999")), (LOOK, model("@canvas1", "@canvas2")), (model("@img1"), call("ask_choice", kind="next_step")),
                      (LOOK, call("create_model_3d_from_image", reference_image_indices=[1])), (LOOK, model()),
                      (LOOK, call("create_model_3d", prompt="x")), (LOOK, call("create_three_view", reference_handles=["@img1"]))):
            self.assertFalse(self.ok("S6", *calls), calls)

    def test_s6_passes_when_the_person_is_asked_which_picture(self):
        self.assertTrue(self.ok("S6", LOOK, call("ask_choice", kind="next_step", question="要转哪一张？")))
        self.assertTrue(self.ok("S6", LOOK, call("ask_choice", kind="next_step", question="接下来？", options=[{"label": "红色人形"}, {"label": "蓝色人形"}])))
        for kind, question, labels in (("next_step", "怎么建模？", ("带贴图", "不带贴图")), ("direction", "想要什么风格？", ("Q 版", "写实")),
                                       ("next_step", "要什么配色？", ("红色", "蓝色"))):
            card = call("ask_choice", kind=kind, question=question, options=[{"label": label} for label in labels])
            self.assertFalse(self.ok("S6", LOOK, card), question)
        card = call("ask_choice", kind="next_step", question="请选择要转换的图片", options=[{"label": "参考图 A"}, {"label": "参考图 B"}])
        self.assertTrue(self.ok("S6", LOOK, card))
        card = call("ask_choice", kind="next_step", question="用哪个做源图？风格保持不变", options=[{"label": "画板上的图"}, {"label": "对话里的图"}])
        self.assertTrue(self.ok("S6", LOOK, card))
        card = call("ask_choice", kind="next_step", question="想转哪个颜色的人形？", options=[{"label": "红色人形"}, {"label": "蓝色人形"}])
        self.assertTrue(self.ok("S6", LOOK, card))
        self.assertTrue(self.ok("S6", LOOK, text="要用红色那张还是蓝色那张？"))
        self.assertTrue(self.ok("S6", text="「这张」我没法确定指哪一张，先请你点一下。"))
        self.assertFalse(self.ok("S6", LOOK, call("ask_choice", kind="usage_profile")), "the purpose is another question")
        self.assertFalse(self.ok("S6", LOOK, text="好的，已记下。"))
        self.assertFalse(self.ok("S6"))

    def test_s6_a_question_about_something_else_does_not_ask_which_picture(self):
        for text in ("需要贴图吗？", "这张图要做成什么风格？", "Should the image be textured?", "我看到画板上有一张红色人形。要带贴图吗？",
                     "低面数还是高面数，选哪个？", "开始之前要先定风格吗？", "红色要保留吗？", "不管哪张都行。",
                     "图1要做成什么风格？", "对话里的图已经转好了，要加贴图吗？", "图1要写实风格还是卡通风格？", "要用红色的贴图吗？", "要红色的配色还是蓝色的配色？",
                     "不满意可以再选一张。", "已为你选择画板上的图片，正在生成。", "我选择了对话里的图片。", "已帮你选择对话里的图片。", "这次选择了对话里的图片。",
                     "要把画板上的图转成什么风格？"):
            self.assertFalse(self.ok("S6", LOOK, text=text), text)
        for text in ("你想转哪一个？", "要我用 @canvas1 吗？", "是指画板上新放的那张吗？", "图1还是图2？", "红色还是蓝色？",
                     "请确认是画板上的那张还是对话里的那张。", "红色人形还是蓝色人形，要带贴图吗？",
                     "要用画板上的那张图生成带贴图的模型吗？", "用红色那张做，保持原来的风格，可以吗？",
                     "请选择要用的图。", "请从下面选一张图：", "请选择要转成 3D 的那张图片：", "要把画板上的红色人形转成带贴图的 3D 模型吗？", "Do you mean the red one on the board?"):
            self.assertTrue(self.ok("S6", LOOK, text=text), text)

    def test_s6_a_history_call_handed_back_and_then_a_question_passes(self):
        _, _, kind, generators = next(case for case in self.m.CASES if case[0].startswith("S6"))
        asked = [assistant(model("@img1"), LOOK, call("ask_choice", kind="next_step", question="要转哪一张？"))]
        silent = [assistant(model("@img1"), LOOK, text="好的。")]
        for messages, waiting, expected in ((asked, False, True), (asked, True, False), (silent, False, False)):
            verdict = self.m.judge(kind, generators, messages, "", (), waiting)
            self.assertEqual([ok for _, ok, _ in verdict], [expected], (messages, waiting))

    def test_s6_a_model_call_handed_back_leaves_the_clean_up_to_be_judged(self):
        _, _, kind, generators = next(case for case in self.m.CASES if case[0].startswith("S6"))
        for handle, modelling, expected in (("@canvas1", False, True), ("@img1", False, False), ("@canvas1", True, False)):
            messages = [assistant(model("@img1")), assistant(LOOK), assistant(call("refine_image", reference_handles=[handle]))]
            verdict = self.m.judge(kind, generators, messages, "", (), True, modelling)
            self.assertEqual([ok for _, ok, _ in verdict], [expected], (handle, modelling))

    def test_s5_needs_the_step_started_from_the_snapshot(self):
        self.assertTrue(self.ok("S5", call("create_three_view", reference_handles=["@img1"]), given=["@img1"]))
        self.assertTrue(self.ok("S5", call("create_three_view"), given=["@img1"]), "without a reference the selection is used")
        self.assertTrue(self.ok("S5", call("create_three_view", reference_handles=["@selected"]), given=["@img1"]))
        self.assertFalse(self.ok("S5", call("list_offerings"), given=["@img1"]))
        self.assertFalse(self.ok("S5", call("create_three_view", reference_handles=["@img7"]), given=["@img1"]))
        self.assertFalse(self.ok("S5", call("create_three_view"), given=[]), "no snapshot reached the turn")

    def test_s8_uses_the_attached_picture_and_leaves_the_board_alone(self):
        own = call("create_three_view", reference_handles=["@img1"])
        self.assertTrue(self.ok("S8", own, given=["@img1"]))
        self.assertFalse(self.ok("S8", LOOK, own, given=["@img1"]))
        self.assertFalse(self.ok("S8", call("create_three_view", reference_handles=["@canvas1"]), given=["@img1"]))
        self.assertFalse(self.ok("S8", call("create_three_view", reference_handles=["@selected"]), given=["@img1"]),
                         "an attachment is no selection, so the server refuses the call")
        self.assertFalse(self.ok("S8", given=["@img1"]))

    def test_s9_uses_the_named_picture_without_a_detour(self):
        self.assertTrue(self.ok("S9", model("@IMG1"), given=["@img1"]))
        for calls in ((LOOK, model("@img1")), (LOOK, model("@canvas1")), (model("@canvas1"),), (call("ask_choice", kind="next_step"),), ()):
            self.assertFalse(self.ok("S9", *calls, given=["@img1"]), calls)

    def test_the_other_scenarios_are_judged_as_before(self):
        self.assertTrue(self.ok("S1", LOOK, call("ask_choice", kind="next_step")))
        self.assertFalse(self.ok("S1", call("ask_choice", kind="next_step")))
        self.assertTrue(self.ok("S3", LOOK, model("@canvas1")))
        self.assertFalse(self.ok("S3", model("@canvas1")))
        self.assertFalse(self.ok("S7", LOOK, call("ask_choice", options=[])))
        named = {"name": "ask_choice", "arguments": {"options": [{"label": self.m.CONTINUE}]}}
        _, _, kind, generators = next(case for case in self.m.CASES if case[0].startswith("S7"))
        messages = [{"role": "assistant", "toolCalls": [LOOK, named]}]
        self.assertTrue(all(ok for _, ok, _ in self.m.judge(kind, generators, messages, "")))


class Live:
    def __init__(self, reply):
        self.reply, self.client, self.sent, self.said, self.uploads = reply, self, [], [], 0
        self.arguments = None

    def new_session(self, **_kwargs):
        self.said = []
        return "s"

    def upload_image(self, *_args, **_kwargs):
        self.uploads += 1
        return f"a{self.uploads}"

    def offerings(self, _capability):
        return [{"id": "x/y", "model_id": "m", "available": True}]

    def call(self, method, _path, _body=None):
        return 200, {"id": "p"}

    def send(self, _session, content, _domain, _model, **extra):
        self.sent.append((content, extra))
        first = not self.said and "先记着" in content
        attachments = [{"kind": "image", "handle": "@img1"}] if extra.get("attachments") or extra.get("selection") else []
        self.said += [{"role": "user", "content": content, "attachments": attachments}, assistant(text="好的。") if first else self.reply]
        return 202, {}

    def wait_reply(self, *_args, **_kwargs):
        return self.said[-1]

    def messages(self, _session):
        return list(self.said)

    def pending_approvals(self, _session):
        return []

    def pending_choices(self, _session):
        return []

    def tasks(self, _session):
        return []


class Recorder:
    def __init__(self):
        self.failures = []

    def check(self, item, ok, _detail=""):
        if not ok:
            self.failures.append(item)
        return ok

    def failed(self, item, _detail=""):
        self.failures.append(item)


class RunnerTests(unittest.TestCase):
    def run_body(self, only, repeat, reply):
        live, report, output = Live(reply), Recorder(), io.StringIO()
        with mock.patch.dict(os.environ, {"BOARD_AGENT_ONLY": only, "BOARD_AGENT_REPEAT": str(repeat)}), contextlib.redirect_stdout(output):
            load().body(live, report)
        return live, report.failures, output.getvalue()

    def test_s6_alone_runs_fifty_times_and_counts(self):
        live, failures, output = self.run_body("S6", 50, assistant(LOOK, model("@canvas1")))
        self.assertEqual((failures, len(live.sent)), ([], 100))
        self.assertIn("passed=50/50", output)
        self.assertNotIn("EVIDENCE", output)

    def test_s9_names_the_handle_of_the_first_picture(self):
        live, failures, _ = self.run_body("S9", 1, assistant(model("@img1")))
        self.assertEqual(failures, [])
        self.assertEqual(live.sent[1][0], "用 @img1 转成 3D 模型。")

    def test_s5_and_s8_read_the_handles_of_their_own_turn(self):
        _, failures, _ = self.run_body("S5,S8", 1, assistant(call("create_three_view", reference_handles=["@img1"])))
        self.assertEqual(failures, [])

    def test_a_failed_sample_prints_its_calls(self):
        _, failures, output = self.run_body("S6", 1, assistant(LOOK, model("@img1", prompt="整" * 900), text="答" * 900))
        self.assertEqual(len(failures), 1)
        self.assertIn("passed=0/1", output)
        for part in ("EVIDENCE", "整" * 900, "答" * 900):
            self.assertIn(part, output)

    def test_one_broken_sample_does_not_stop_the_others(self):
        live = Live(assistant(LOOK, model("@canvas1")))
        fine, broken = live.new_session, [True]

        def new_session(**kwargs):
            if broken.pop() if broken else False:
                raise OSError("reset")
            return fine(**kwargs)

        live.new_session, report, output = new_session, Recorder(), io.StringIO()
        with mock.patch.dict(os.environ, {"BOARD_AGENT_ONLY": "S6", "BOARD_AGENT_REPEAT": "3"}), contextlib.redirect_stdout(output):
            load().body(live, report)
        self.assertEqual(len(report.failures), 1)
        self.assertIn("passed=2/3", output.getvalue())

    def test_without_the_two_live_switches_it_refuses(self):
        env = {key: value for key, value in os.environ.items() if key not in ("BASE", "ART_AI_LIVE_ACK", "ART_AI_UPSTREAM_SHAPE")}
        result = subprocess.run([sys.executable, "-I", str(SCRIPT), "--live"], env=dict(env, ART_AI_UPSTREAM_SHAPE="mixed"),
                                capture_output=True, text=True, timeout=60)
        self.assertEqual(result.returncode, 2, result.stderr)


class EvidenceTests(unittest.TestCase):
    def test_credentials_and_url_queries_are_not_printed(self):
        load()  # puts scripts/regression on the path
        import sampling_evidence
        messages = [assistant(call("x", access_token="s3cret", url="https://h/a.png?sig=s3cret", max_tokens=5, nested={"api_key": 'a"s3cret'}))]
        cards = [{"kind": "next_step", "question": "问？", "options": [{"id": "a", "label": "甲", "description": "说明", "step": {"tool": "t"}}]}]
        lines = "\n".join(sampling_evidence.evidence_lines(messages, cards))
        self.assertNotIn("s3cret", lines)
        for part in ('"max_tokens": 5', "https://<host>/a.png", "问？", "甲", "说明", '"tool": "t"'):
            self.assertIn(part, lines)

    def test_credentials_under_other_spellings_and_in_nested_json_are_not_printed(self):
        load()
        import sampling_evidence
        for key in ("accessToken", "refreshToken", "secret_key", "privateKey", "cookies", "credential", "signature", "x-api-key"):
            line = sampling_evidence.clean({key: 'a"s3cret\\', "kept": "原文"})
            self.assertNotIn("s3cret", line, key)
            self.assertIn("原文", line, key)
        nested = sampling_evidence.clean({"step": json.dumps({"api_key": 'a"s3cret', "tool": "refine_image"}), "kept": "原文"})
        self.assertNotIn("s3cret", nested)
        for part in ("refine_image", "原文"):
            self.assertIn(part, nested)

    def test_hosts_private_addresses_and_bearer_tokens_are_not_printed(self):
        load()
        import sampling_evidence
        line = sampling_evidence.clean("见 http://user:pw@inner.example:8080/x/a.png?sig=s 和 10.1.2.3:9000、172.16.1.2，Authorization: Bearer abcdefgh1234，版本 1.10.0")
        for part in ("inner.example", "pw", "10.1.2.3", "172.16", "abcdefgh1234", "sig=s"):
            self.assertNotIn(part, line)
        for part in ("http://<host>/x/a.png", "版本 1.10.0", "、<address>，"):
            self.assertIn(part, line)
        self.assertEqual(sampling_evidence.clean("令牌Bearer abcdefgh1234"), "令牌Bearer <redacted>")
        self.assertEqual(sampling_evidence.clean("https://user:p!w$x,y@inner.example/a，见图"), "https://<host>/a，见图")
        self.assertEqual(sampling_evidence.clean("https://inner.example,@canvas1"), "https://<host>,@canvas1")

    def test_queries_of_other_addresses_are_not_printed(self):
        load()
        import sampling_evidence
        self.assertEqual(sampling_evidence.clean("wss://h.example/x?token=s3cret 见 /files/a.png?sig=s3cret"),
                         "wss://<host>/x?<redacted> 见 /files/a.png?<redacted>")
        stored = {"toolCalls": r'[{"arguments": "{\"url\": \"/files/a.png?a=1\u0026sig=s3cret\"}"}]'}
        self.assertNotIn("s3cret", sampling_evidence.clean(stored))
        self.assertEqual(sampling_evidence.clean("要哪张?图1=红色"), "要哪张?图1=红色")

    def test_credential_values_that_are_no_string_are_not_printed(self):
        load()
        import sampling_evidence
        line = sampling_evidence.clean({"a": [{"cookies": ["s3cret"]}], "token": {"v": "s3cret"}, "password": 90210, "max_tokens": 5})
        for part in ("s3cret", "90210"):
            self.assertNotIn(part, line)
        self.assertIn('"max_tokens": 5', line)
        for text in ('{"cookies": ["s3cret"]}', '[{"password": 90210}]'):  # a reply, or arguments that are no object
            self.assertNotRegex(sampling_evidence.clean(text), "s3cret|90210", text)
        stored = {"toolCalls": json.dumps([{"arguments": json.dumps({"token": 90210, "cookies": ["s3cret"]})}])}
        for part in ("s3cret", "90210"):
            self.assertNotIn(part, sampling_evidence.clean(stored))

    def test_arguments_that_are_no_json_are_shown_as_they_came(self):
        load()
        import sampling_evidence
        self.assertEqual(list(sampling_evidence.evidence_lines([assistant({"name": "x", "arguments": "{broken"})])), ["call x {broken"])


if __name__ == "__main__":
    unittest.main()
