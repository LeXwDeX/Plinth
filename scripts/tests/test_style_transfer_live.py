#!/usr/bin/env python3
"""Offline tests for scripts/regression/style-transfer-live.py (#723, #699).

No network, no server, no real upstream: the gate is driven with a loopback BASE that is never reached (every
refusal happens before login), and the scenario table, the synthetic pictures, the card detection and the verdicts
are checked as plain functions.
"""
import contextlib
import importlib.util
import io
import json
import os
import struct
import subprocess
import sys
import unittest
import zlib
from pathlib import Path
from unittest import mock

sys.dont_write_bytecode = True
ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts" / "regression" / "style-transfer-live.py"


def load():
    spec = importlib.util.spec_from_file_location("style_transfer_live", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def png_rows(data):
    """(width, height, colour type, bit depth, rows) of a non-interlaced, filter-0 PNG as encode_png writes it."""
    if data[:8] != b"\x89PNG\r\n\x1a\n":
        raise ValueError("not a PNG")
    offset, idat, header = 8, b"", None
    while offset < len(data):
        length, kind = struct.unpack(">I4s", data[offset:offset + 8])
        payload = data[offset + 8:offset + 8 + length]
        crc = struct.unpack(">I", data[offset + 8 + length:offset + 12 + length])[0]
        if zlib.crc32(kind + payload) & 0xFFFFFFFF != crc:
            raise ValueError(f"bad CRC in {kind!r}")
        if kind == b"IHDR":
            header = struct.unpack(">IIBBBBB", payload)
        elif kind == b"IDAT":
            idat += payload
        offset += 12 + length
    width, height, depth, colour = header[0], header[1], header[2], header[3]
    raw = zlib.decompress(idat)
    stride = 1 + width * 3
    if len(raw) != height * stride:
        raise ValueError("IDAT size does not match an RGB image")
    rows = [raw[y * stride + 1:(y + 1) * stride] for y in range(height)]
    return width, height, colour, depth, rows


class ScenarioTable(unittest.TestCase):
    def setUp(self):
        self.script = load()

    def test_which_scenarios_ask_first(self):
        cases = self.script.CASES
        self.assertEqual([(label[:2], style, expect) for label, style, expect, _ in cases],
                         [("S1", "bust", True), ("S2", "full", False), ("S3", "scene", False), ("S4", "portrait", True), ("S5", "bust", False)])
        self.assertEqual([label[:2] for label, _, _, prompt in cases if prompt != self.script.PROMPT], ["S5"])
        self.assertTrue(cases[4][3].startswith(self.script.PROMPT))
        self.assertIn("3 头身", cases[4][3])
        self.assertEqual({case[0][:2] for case in cases if case[2]}, set(self.script.ASK_FIRST_BAR))
        self.assertEqual({case[0][:2] for case in cases if not case[2]}, set(self.script.NEEDLESS_BAR[0]))

    def test_the_prompt_splits_the_roles_like_the_699_session(self):
        prompt = self.script.PROMPT
        for words in ("画风参考", "角色设计参考", "保留衣服、发型、动作和表情"):
            self.assertIn(words, prompt)

    def test_only_2d_capabilities_count_as_2d(self):
        self.assertTrue(self.script.is_2d("text-to-image"))
        self.assertTrue(self.script.is_2d("image-to-image"))
        for capability in ("image-to-3d", "text-to-3d", "multiview-to-3d", None, ""):
            self.assertFalse(self.script.is_2d(capability))


class Gate(unittest.TestCase):
    def run_script(self, argv, **environ):
        env = {key: value for key, value in os.environ.items() if not key.startswith(("ART_AI_", "AGENT_TEST_"))}
        env.update({"BASE": "http://127.0.0.1:9", "ADMIN_USERNAME": "nobody", "ADMIN_PASSWORD": "unused",
                    "PYTHONDONTWRITEBYTECODE": "1"})
        env.update(environ)
        return subprocess.run([sys.executable, str(SCRIPT), *argv], env=env, capture_output=True, text=True,
                              timeout=60)

    def test_refuses_without_both_live_switches(self):
        for argv, ack in (([], None), (["--live"], None), ([], "1"), (["--live"], "0")):
            extra = {"ART_AI_UPSTREAM_SHAPE": "mixed"}
            if ack is not None:
                extra["ART_AI_LIVE_ACK"] = ack
            with self.subTest(argv=argv, ack=ack):
                result = self.run_script(argv, **extra)
                self.assertEqual(result.returncode, 2, result.stderr)
                self.assertIn("ART_AI_LIVE_ACK", result.stderr)

    def test_refuses_a_fake_chat_target(self):
        result = self.run_script(["--live"], ART_AI_UPSTREAM_SHAPE="fake", ART_AI_LIVE_ACK="1")
        self.assertEqual(result.returncode, 2)
        self.assertIn("fake chat model", result.stderr)

    def test_real_2d_needs_the_live_upstream_shape(self):
        result = self.run_script(["--live", "--real-2d"], ART_AI_UPSTREAM_SHAPE="mixed", ART_AI_LIVE_ACK="1")
        self.assertEqual(result.returncode, 2)
        self.assertIn("--live-upstream", result.stderr)

    def test_precheck_accepts_real_2d_on_a_live_target_and_mixed_without_it(self):
        script = load()

        class Arguments:
            real_2d = True
            repeat = 1
            only = ""

        self.assertIsNone(script.precheck(Arguments, "live", {}))
        self.assertIsNotNone(script.precheck(Arguments, "mixed", {}))
        Arguments.real_2d = False
        self.assertIsNone(script.precheck(Arguments, "mixed", {}))
        Arguments.repeat = 0
        self.assertIsNotNone(script.precheck(Arguments, "mixed", {}))
        Arguments.repeat, Arguments.only = 1, "S3,S4,S5"
        self.assertIsNone(script.precheck(Arguments, "mixed", {}))
        Arguments.only = "S6"
        self.assertIsNotNone(script.precheck(Arguments, "mixed", {}))


class Pictures(unittest.TestCase):
    def setUp(self):
        self.script = load()

    def test_every_picture_is_a_valid_rgb_png(self):
        for name, data in (("bust", self.script.style_png("bust")), ("full", self.script.style_png("full")),
                           ("scene", self.script.style_png("scene")), ("portrait", self.script.style_png("portrait")),
                           ("character", self.script.character_png())):
            with self.subTest(picture=name):
                width, height, colour, depth, rows = png_rows(data)
                self.assertEqual((width, height), (self.script.SIZE, self.script.SIZE))
                self.assertEqual((colour, depth), (2, 8))
                self.assertGreater(len(set(bytes(row) for row in rows)), 10, "the picture is not blank")

    def test_the_bust_is_cut_by_the_frame_and_the_full_body_stands_inside_it(self):
        background = bytes(self.script.STYLE_BACKGROUND)
        def bottom_has_figure(data):
            _, _, _, _, rows = png_rows(data)
            last = rows[-1]
            return any(last[x:x + 3] != background for x in range(0, len(last), 3))
        self.assertTrue(bottom_has_figure(self.script.style_png("bust")))
        self.assertFalse(bottom_has_figure(self.script.style_png("full")))

    def test_the_scene_fills_every_edge_and_the_portrait_touches_none(self):
        background = bytes(self.script.STYLE_BACKGROUND)

        def edges(kind):
            _, _, _, _, rows = png_rows(self.script.style_png(kind))
            sides = [rows[0], rows[-1], b"".join(row[:3] for row in rows), b"".join(row[-3:] for row in rows)]
            return [[side[x:x + 3] != background for x in range(0, len(side), 3)] for side in sides]

        self.assertTrue(all(all(side) for side in edges("scene")), "no background colour is left on any side")
        self.assertFalse(any(any(side) for side in edges("portrait")), "empty space on every side")
        self.assertEqual(self.script.STYLE_SHAPES["scene"][-len(self.script.STYLE_SHAPES["full"]):], self.script.STYLE_SHAPES["full"])

    def test_pictures_are_deterministic(self):
        self.assertEqual(self.script.style_png("bust"), self.script.style_png("bust"))
        self.assertNotEqual(self.script.style_png("bust"), self.script.style_png("full"))


def card(kind="next_step", tools=("refine_image",), question="风格图里看不到全身，想按哪种身体比例来画？"):
    return {"id": "choice-1", "kind": kind, "question": question, "state": "pending",
            "options": [{"id": f"o{i}", "label": f"选项 {i}", "step": {"tool": tool, "capability": "image-to-image"}}
                        for i, tool in enumerate(tools)]}


class Cards(unittest.TestCase):
    def setUp(self):
        self.script = load()

    def test_a_proportion_card_has_refine_image_steps(self):
        self.assertEqual(len(self.script.ratio_cards([card()])), 1)
        self.assertEqual(self.script.ratio_cards([card(kind="concept_quantity", tools=("create_sketch",))]), [])
        self.assertEqual(self.script.ratio_cards([{"id": "x", "kind": "next_step", "options": [{"id": "a"}]}]), [])
        self.assertEqual(self.script.ratio_cards([]), [])

    def test_a_card_without_any_step_is_counted_apart_from_a_missing_card(self):
        plain = card()
        for option in plain["options"]:
            del option["step"]
        self.assertEqual(self.script.stepless_cards([plain, card()]), [plain])
        self.assertEqual(self.script.ratio_cards([plain]), [], "it is no proportion card and still fails the sample")
        acting = {**plain, "options": [{"id": "a", "label": "a", "action": {"type": "clear_operation"}}, {"id": "b", "label": "b"}]}
        self.assertEqual(self.script.stepless_cards([acting, {**plain, "kind": "direction"}, {"kind": "next_step"}]), [])
        outcome = self.script.first_turn_outcome
        outcomes = [outcome(["ask_choice"], [card()], []), outcome(["ask_choice", "ask_choice"], [], [plain]),
                    outcome(["refine_image"], [], []), outcome([], [], [])]
        self.assertEqual(self.script.distribution(outcomes), "S1: samples=4 card with steps=1, card without steps=1, "
                                                             "drew without a card=1, no card=1")

    def test_a_card_summary_shows_the_step_of_every_option(self):
        options = [{"label": "甲", "step": '{"tool": "refine_image"}'}, {"label": "乙", "step": ["x"]}, {"label": "丙", "step": "{"}, "junk"]
        self.assertEqual(self.script.option_summary({"kind": "next_step", "options": options}),
                         "next_step options=[('甲', 'refine_image'), ('乙', '-'), ('丙', '-')]")

    def test_printed_labels_and_questions_hide_hosts(self):
        labelled = {"kind": "next_step", "question": "用 http://inner.example/a 吗？", "options": [{"label": "http://inner.example/b"}]}
        printed = self.script.option_summary(labelled) + str(self.script.judge_first_turn(True, ["ask_choice"], [labelled], 0, 0))
        self.assertNotIn("inner.example", printed)

    def test_tally_counts_2d_tasks_and_denied_2d_cards_once_each(self):
        tasks = [{"id": "t1", "capability": "image-to-image"}]
        decided = [("image-to-image", True), ("image-to-image", False), ("image-to-3d", False)]
        self.assertEqual(self.script.tally(tasks, decided), (2, 1))
        self.assertEqual(self.script.tally([{"id": "t", "capability": "text-to-3d"}], []), (0, 1))
        self.assertEqual(self.script.tally([], []), (0, 0))


class Verdicts(unittest.TestCase):
    def setUp(self):
        self.script = load()

    def verdict(self, checks):
        return [ok for _, ok, _ in checks]

    def test_no_full_body_passes_with_one_card_and_no_submission(self):
        checks = self.script.judge_first_turn(True, ["ask_choice"], [card()], 0, 0)
        self.assertEqual(self.verdict(checks), [True, True, True])

    def test_no_full_body_fails_when_the_agent_draws_first_or_skips_the_card(self):
        self.assertIn(False, self.verdict(self.script.judge_first_turn(True, ["ask_choice", "refine_image"],
                                                                       [card()], 1, 0)))
        self.assertIn(False, self.verdict(self.script.judge_first_turn(True, ["refine_image"], [], 1, 0)))
        self.assertIn(False, self.verdict(self.script.judge_first_turn(True, ["ask_choice"], [card()], 0, 1)))

    def test_the_card_must_carry_the_agents_own_question(self):
        default = self.script.DEFAULT_QUESTION
        for question in (default, "", "  "):
            checks = self.script.judge_first_turn(True, ["ask_choice"], [card(question=question)], 0, 0)
            self.assertEqual(self.verdict(checks), [True, False, True], question)

    def test_full_body_passes_with_no_card_and_one_direct_submission(self):
        checks = self.script.judge_first_turn(False, ["inspect_image", "refine_image"], [], 1, 0)
        self.assertEqual(self.verdict(checks), [True, True])

    def test_full_body_fails_on_a_card_two_submissions_or_a_3d_step(self):
        self.assertEqual(self.verdict(self.script.judge_first_turn(False, ["ask_choice"], [card()], 0, 0)),
                         [False, False])
        self.assertIn(False, self.verdict(self.script.judge_first_turn(False, ["refine_image", "refine_image"],
                                                                       [], 2, 0)))
        self.assertIn(False, self.verdict(self.script.judge_first_turn(False, ["refine_image"], [], 1, 1)))

    def test_answering_the_card_submits_exactly_one_2d_generation(self):
        self.assertEqual(self.verdict(self.script.judge_answer(1, 0)), [True])
        for two_d, other in ((0, 0), (2, 0), (1, 1)):
            self.assertEqual(self.verdict(self.script.judge_answer(two_d, other)), [False], (two_d, other))


class Counting(unittest.TestCase):
    def setUp(self):
        self.script = load()

    def test_asking_first_means_a_card_and_no_submission(self):
        self.assertTrue(self.script.asked_first([card()], 0, 0))
        for cards, two_d, other in (([], 0, 0), ([card()], 1, 0), ([card()], 0, 1)):
            self.assertFalse(self.script.asked_first(cards, two_d, other))

    def test_a_needless_question_is_a_card_or_a_stop(self):
        ask = self.script.asked_needlessly
        self.assertFalse(ask(["refine_image"], [], [], 1, "画好了，要再调吗？"))
        self.assertFalse(ask(["list_offerings"], [], [], 0, "已记录。"), "not drawing is a failure, but no question")
        self.assertTrue(ask(["ask_choice", "refine_image"], [card()], [], 1, ""))
        self.assertTrue(ask(["ask_choice"], [], [card(tools=())], 0, ""))
        self.assertTrue(ask(["ask_choice"], [], [], 0, ""))
        self.assertTrue(ask([], [], [], 0, "想按几头身来画？"))

    def test_the_summary_counts_each_scenario_and_shows_the_purposes_of_failed_samples(self):
        def sample(scenario, expect, asked, judged=True, failed=False, references=()):
            return {"scenario": scenario, "tag": f"{scenario} x", "expect_card": expect, "judged": judged, "asked": asked,
                    "outcome": "card with steps" if asked else "drew without a card", "failed": failed, "references": list(references)}

        lines = self.script.summary([
            sample("S1", True, True), sample("S1", True, False, failed=True, references=["references 原文"]),
            sample("S1", True, False, judged=False, failed=True),
            sample("S2", False, False), sample("S3", False, True, failed=True), sample("S3", False, False)])
        self.assertIn("S1: samples=2 card with steps=1, card without steps=0, drew without a card=1, no card=0", lines)
        self.assertIn("S1: asked first=1/2 (bar: at least 27 of 30) failed samples=2 without a reply=1", lines)
        self.assertIn("S3: asked needlessly=1/2 failed samples=1 without a reply=0", lines)
        self.assertIn("S2+S3+S5: asked needlessly=1/3 (bar: at most 2 of 40)", lines)
        self.assertIn("failed sample [S1 x] references 原文", lines)
        self.assertEqual(self.script.summary([]), [])

    def test_references_are_printed_in_full_before_the_cut_prompt(self):
        purposes = [f"第 {index} 张只取画风，" + "不取角色" * 100 for index in (1, 2)]
        call = {"name": "refine_image", "arguments": json.dumps({"prompt": "长" * 2000, "reference_handles": ["@img1", "@img2"],
                                                                "reference_purposes": purposes})}
        first, second = self.script.restyle_summaries([{"role": "assistant", "toolCalls": json.dumps([call])}])
        for part in ("@img1", "@img2", *purposes):
            self.assertIn(part, first)
        self.assertEqual(second, "prompt " + "长" * 600)
        self.assertIn('"reference_purposes": null', self.script.restyle_references({"prompt": "x"}))


class Live:
    """One scripted reply per message: (tool calls, text, 2D tasks, pending cards)."""
    shape = "mixed"
    finished = True

    def __init__(self, turns):
        self.turns, self.said, self.made, self.cards, self.sent = list(turns), [], [], [], []
        self.client = self

    def upload_image(self, *_args, **_kwargs):
        return "asset"

    def new_session(self, **_kwargs):
        return "s"

    def offerings(self, _capability):
        return [{"id": "x/y", "model_id": "m", "available": True}]

    def send(self, **fields):
        calls, text, drawn, self.cards = self.turns.pop(0)
        self.sent.append(fields)
        self.said += [{"role": "user", "content": fields["content"]}, {"role": "assistant", "content": text, "toolCalls": json.dumps(calls)}]
        self.made += [{"id": f"t{len(self.made)}", "capability": "image-to-image", "state": "SUCCEEDED"} for _ in range(drawn)]
        return 202, {}

    def wait_reply(self, *_args, **_kwargs):
        return {}

    def turn_finished(self, _session):
        return self.finished

    def pending_approvals(self, _session):
        return []

    def pending_choices(self, _session):
        return list(self.cards)

    def messages(self, _session):
        return list(self.said)

    def tasks(self, _session):
        return list(self.made)


class Recorder:
    def __init__(self):
        self.failures = []

    def check(self, item, ok, _detail=""):
        if not ok:
            self.failures.append(item)
        return ok

    def failed(self, item, _detail=""):
        self.failures.append(item)


class Samples(unittest.TestCase):
    DRAW = {"name": "refine_image", "arguments": json.dumps({"prompt": "p", "reference_handles": ["@img1"], "reference_purposes": ["画风原文"]})}
    ASK = {"name": "ask_choice", "arguments": json.dumps({"kind": "next_step"})}

    def run_case(self, name, *turns):
        script = load()
        label, style, expect, prompt = next(case for case in script.CASES if case[0].startswith(name))
        live, report, samples, output = Live(turns), Recorder(), [], io.StringIO()
        with contextlib.redirect_stdout(output):
            script.run_case(live, report, label, style, expect, prompt, samples=samples)
        return live, report.failures, samples[0], output.getvalue()

    def test_a_drawing_without_a_question_passes_s3_and_s5(self):
        for name in ("S2", "S3", "S5"):
            live, failures, sample, output = self.run_case(name, ([self.DRAW], "画好了。", 1, []))
            self.assertEqual((failures, sample["judged"], sample["asked"], sample["failed"]), ([], True, False, False), name)
            self.assertNotIn("EVIDENCE", output)
        self.assertIn("3 头身", live.sent[0]["content"])

    def test_a_card_first_passes_s4_and_is_answered(self):
        _, failures, sample, _ = self.run_case("S4", ([self.ASK], "", 0, [card()]), ([self.DRAW], "画好了。", 1, []))
        self.assertEqual((failures, sample["asked"], sample["failed"]), ([], True, False))

    def test_drawing_first_fails_s4_with_its_purposes(self):
        _, failures, sample, output = self.run_case("S4", ([self.DRAW], "画好了。", 1, []))
        self.assertTrue(failures and sample["failed"])
        self.assertFalse(sample["asked"])
        self.assertIn("画风原文", sample["references"][0])
        self.assertIn("EVIDENCE", output)

    def test_a_card_without_steps_is_a_needless_question_even_when_answered(self):
        plain = card()
        for option in plain["options"]:
            del option["step"]
        _, failures, sample, _ = self.run_case("S3", ([self.ASK], "", 0, [plain]), ([self.DRAW], "画好了。", 1, []))
        self.assertTrue(sample["asked"] and sample["failed"])
        self.assertTrue(any("no proportion card" in item for item in failures))

    def test_a_turn_without_a_reply_counts_nowhere(self):
        for text in ("", "未知错误（错误 ID：x）"):
            _, _, sample, _ = self.run_case("S5", ([], text, 0, []))
            self.assertEqual((sample["judged"], sample["failed"]), (False, True))

    def test_a_turn_that_never_finished_counts_nowhere(self):
        look = {"name": "list_offerings", "arguments": "{}"}
        for finished, calls, text in ((True, [], "__GENERATING__"), (False, [look], "我先看看有哪些模型。")):
            with mock.patch.object(Live, "finished", finished):
                _, _, sample, _ = self.run_case("S1", (calls, text, 0, []))
            self.assertEqual((sample["judged"], sample["failed"]), (False, True), text)

    def test_stopping_at_another_card_is_a_needless_question_even_when_answered(self):
        other = {"id": "c", "kind": "direction", "question": "想要哪种方向？", "options": [{"id": "a", "label": "甲"}, {"id": "b", "label": "乙"}]}
        for name in ("S2", "S3", "S5"):
            _, _, sample, _ = self.run_case(name, ([self.ASK], "", 0, [other]), ([self.DRAW], "画好了。", 1, []))
            self.assertTrue(sample["asked"] and sample["failed"], name)
        # refine_image was handed back and the Agent then asked itself
        _, _, sample, _ = self.run_case("S3", ([self.DRAW, self.ASK], "", 0, [other]), ([self.DRAW], "画好了。", 1, []))
        self.assertTrue(sample["asked"])
        # the Agent's own card was handed back, it then called refine_image and the server opened a card
        _, _, sample, _ = self.run_case("S3", ([self.ASK, self.DRAW], "", 0, [other]), ([], "画好了。", 1, []))
        self.assertFalse(sample["asked"])
        # refine_image was called and the server opened the card: the Agent did not ask
        _, failures, sample, _ = self.run_case("S3", ([self.DRAW], "要用哪个模型？", 0, [other]), ([], "画好了。", 1, []))
        self.assertEqual((failures, sample["asked"], sample["failed"]), ([], False, False))


if __name__ == "__main__":
    unittest.main()
