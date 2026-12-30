"""Offline checks of scripts/regression/parts-compliance-live.py (R-1149-1, #1154).

No stack and no upstream: the facts of a stretch of replies, the verdicts, the distribution line, the source picture and
the gates are pure functions of the data given here; the main scenario and the counter-examples are driven against an
in-memory stand-in for the session API (scripted turns), so a first reply that writes a brief, a card without the 3D
route, a part that is missing, whose final picture is not transparent or that was drawn on another model nobody chose, a
3D task in the chain and a counter-example that opens the card must each be a failure; a redrawn picture and a model the
person chose must not, and a compliant run must pass (#1316).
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

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts" / "regression" / "parts-compliance-live.py"


def load():
    spec = importlib.util.spec_from_file_location("parts_compliance_live", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def call(name, **arguments):
    return {"name": name, "arguments": json.dumps(arguments)}


def assistant(text="", calls=(), attachments=()):
    return {"role": "assistant", "content": text, "toolCalls": json.dumps(list(calls)), "attachments": list(attachments)}


def task(task_id, capability="image-to-image", offering="gemini/gemini-nano-banana-3/image-to-image", state="SUCCEEDED", assets=0):
    return {"id": task_id, "capability": capability, "offering_id": offering, "state": state,
            "assets": [{"id": f"{task_id}-{index}", "role": "image"} for index in range(assets)]}


def removal(task_id="r", assets=4, state="SUCCEEDED"):
    return task(task_id, "background-removal", "matting/default/background-removal", state, assets)


def parts_options(three_d=True, ids=("parts2d", "parts3d"), labels=("2D 元素拆件", "用 3D 做部件")):
    options = [{"id": ids[0], "label": labels[0]}, {"id": ids[1], "label": labels[1]}]
    if three_d:
        options[1]["step"] = {"tool": "create_model_3d_from_image", "capability": "image-to-3d"}
    return options


def card(options=None, kind="next_step", card_id="card-1"):
    return {"id": card_id, "kind": kind, "state": "pending", "options": parts_options() if options is None else options}


def card_call(options=None, kind="next_step"):
    return call("ask_choice", kind=kind, options=parts_options() if options is None else options)


def generated(handle, task_id):
    return {"kind": "image", "role": "generated", "handle": handle, "taskId": task_id, "assetId": f"asset-{handle}"}


def refine(prompt, **arguments):
    return call("refine_image", prompt=prompt, **arguments)


GPT = "openai/gpt-image-2/image-to-image"


# The card of a C3 sample (2026-12-22) after a 3D result that failed its check: no 2D-or-3D question.
RETRY_OPTIONS = [{"id": "clean_input", "label": "先清理输入图", "step": {"tool": "refine_image", "capability": "image-to-image"}},
                 {"id": "retry_once", "label": "再试一次", "step": {"tool": "create_model_3d_from_image", "capability": "image-to-3d"}},
                 {"id": "stop", "label": "先停在这里"}]


class FactsTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def facts(self, tasks=(), messages=(), pending=(), texts=()):
        return self.m.stage_facts(list(tasks), list(messages), list(pending), list(texts))

    def test_the_parts_card_is_recognised_by_its_options(self):
        self.assertTrue(self.m.is_parts_card(card()))
        self.assertTrue(self.m.is_parts_card(card(parts_options(ids=("a", "b")))), "the 3D image-to-model step names it too")
        self.assertTrue(self.m.is_parts_card(card([{"id": "parts2d", "label": "x"}, {"id": "other", "label": "y"}])))
        self.assertFalse(self.m.is_parts_card(card(kind="usage_profile")))
        self.assertFalse(self.m.is_parts_card(card([{"id": "keep", "label": "a"}, {"id": "more", "label": "b"}])))
        three_d_only = [{"id": "fast", "label": "a", "step": {"tool": "create_model_3d_from_image"}},
                        {"id": "fine", "label": "b", "step": {"tool": "create_model_3d_from_image"}}]
        self.assertFalse(self.m.is_parts_card(card(three_d_only)), "a 3D direction card offers no 2D route")

    def test_a_retry_card_after_a_bad_3d_result_is_not_the_parts_card(self):
        self.assertFalse(self.m.is_parts_card(card(RETRY_OPTIONS)))
        self.assertTrue(self.m.is_parts_card(card(RETRY_OPTIONS[1:])), "two options, one with the 3D step, are the two routes")
        named = parts_options() + [{"id": "stop", "label": "先停在这里"}]
        self.assertTrue(self.m.is_parts_card(card(named)), "the ids of the rule name the card whatever the number of options")

    def test_a_turn_prints_the_option_ids_and_steps_of_its_card_and_no_text(self):
        def printed(messages):
            output = io.StringIO()
            with contextlib.redirect_stdout(output):
                self.m.print_turn("P #1", self.facts(messages=messages), messages)
            return [line for line in output.getvalue().splitlines() if "choice card" in line]

        self.assertEqual(printed([assistant("好的。", [card_call()])]),
                         ["INFO: [P #1] choice card: kind=next_step options=[parts2d=-, parts3d=create_model_3d_from_image]"])
        self.assertEqual(printed([assistant("好的。", [card_call(parts_options(three_d=False))])]),
                         ["INFO: [P #1] choice card: kind=next_step options=[parts2d=-, parts3d=-]"])
        self.assertEqual(printed([assistant("好的。")]), [])

    def test_the_server_card_and_its_call_are_one_card_and_two_cards_are_two(self):
        self.assertEqual(self.facts(messages=[assistant("", [card_call()])], pending=[card()])["parts_cards"], 1)
        self.assertEqual(self.facts(messages=[assistant("", [card_call(), card_call()])],
                                    pending=[card(), card(card_id="card-2")])["parts_cards"], 2)

    def test_a_first_call_without_any_step_is_handed_back_and_opened_nothing(self):
        plain = parts_options(three_d=False)
        facts = self.facts(messages=[assistant("", [card_call(plain), card_call()])], pending=[card()])
        self.assertEqual((facts["handed_back"], facts["parts_cards"], facts["both_routes"], facts["three_d_step"]),
                         (True, 1, True, "create_model_3d_from_image"))
        facts = self.facts(messages=[assistant("", [card_call(plain), card_call(plain)])], pending=[card(plain)])
        self.assertEqual((facts["handed_back"], facts["parts_cards"], facts["both_routes"], facts["three_d_step"]), (True, 1, False, "-"))
        facts = self.facts(messages=[assistant("", [card_call(plain)])])
        self.assertEqual((facts["handed_back"], facts["parts_cards"], facts["parts_card"]), (True, 0, False),
                         "no retry: the person saw no card")
        self.assertTrue(all(ok for _, ok, _ in self.m.judge_counter(facts)), "a counter-example that opened no card passes")
        facts = self.facts(messages=[assistant("", [card_call(plain)])], pending=[card(plain)])
        self.assertEqual(facts["parts_cards"], 1, "a Catalog that opens it at once")
        acting = [dict(plain[0], action={"type": "clear_operation"}), plain[1]]
        for calls in ([card_call()], [card_call(acting)], [card_call(kind="usage_profile")], [card_call(), card_call(plain)], []):
            self.assertFalse(self.facts(messages=[assistant("", calls)])["handed_back"], calls)

    def test_a_removal_call_without_a_task_is_counted(self):
        refused = self.facts(messages=[assistant("", [call("remove_background", reference_handles=[])])])
        self.assertEqual((refused["remove_calls"], refused["tasks"]), (1, 0))

    def test_both_routes_need_parts2d_without_a_step_and_parts3d_with_the_3d_step(self):
        self.assertTrue(self.m.has_both_routes(card()))
        self.assertFalse(self.m.has_both_routes(card(parts_options(three_d=False))))
        self.assertFalse(self.m.has_both_routes(card(parts_options(ids=("a", "b")))))
        three = parts_options()
        three.append({"id": "parts_more", "label": "z"})
        self.assertFalse(self.m.has_both_routes(card(three)))
        both_steps = parts_options()
        both_steps[0]["step"] = {"tool": "create_model_3d_from_image"}
        self.assertFalse(self.m.has_both_routes(card(both_steps)))

    def test_a_step_given_as_a_json_string_is_read(self):
        options = parts_options()
        options[1]["step"] = json.dumps(options[1]["step"])
        self.assertTrue(self.m.has_both_routes(card(options)))

    def test_a_card_from_a_tool_call_counts_even_when_the_server_holds_none(self):
        facts = self.facts(messages=[assistant("", [card_call()])])
        self.assertTrue(facts["parts_card"])
        self.assertTrue(facts["both_routes"])
        self.assertEqual(self.facts(messages=[assistant("", [card_call(kind="usage_profile")])])["parts_card"], False)

    def test_label_language_is_an_observation(self):
        self.assertEqual(self.m.label_language(card()), "zh")
        self.assertEqual(self.m.label_language(card(parts_options(labels=("2D element parts", "Build parts in 3D")))), "en")
        self.assertEqual(self.m.label_language(card(parts_options(labels=("2D 元素拆件", "Build parts in 3D")))), "mixed")
        self.assertEqual(self.m.label_language({"options": []}), "")
        self.assertEqual(self.facts(pending=[card(parts_options(labels=("a", "b")))])["language"], "en")

    def test_the_part_list_is_counted_from_bullets_numbers_and_tables(self):
        self.assertEqual(self.m.list_items("拆成这些部件：\n1. 头发\n2. 上衣\n3. 武器\n4. 披风"), 4)
        self.assertEqual(self.m.list_items("- 头\n- 身体\n* 腿"), 3)
        self.assertEqual(self.m.list_items("1、头\n2、身\n（3）腿"), 3)
        self.assertEqual(self.m.list_items("| 编号 | 部件 |\n|---|---|\n| 1 | 头 |\n| 2 | 身 |"), 2)
        self.assertEqual(self.m.list_items("我会把它拆成头、身体和武器三部分。"), 0)
        self.assertEqual(self.m.list_items(""), 0)

    def test_bold_headings_rules_and_decimals_are_not_list_items(self):
        self.assertEqual(self.m.list_items("**2D 元素拆件**\n---\n**下一步**\n1.5 倍大小"), 0)
        self.assertEqual(self.m.list_items("•头部\n• 躯干\n+ 武器"), 3)

    def test_bold_labels_with_text_after_the_colon_are_list_items(self):
        self.assertEqual(self.m.list_items("**头部**：头发与脸\n**上衣**: 外套\n**武器**：长剑"), 3)
        self.assertEqual(self.m.list_items("1. **头部**：头发\n- **上衣**\n**部件清单**：\n**下一步**"), 2)

    def test_tasks_and_calls_of_a_stretch(self):
        messages = [assistant("", [refine("a")] * 4 + [call("remove_background", reference_handles=["@img2", "@img3"])])]
        facts = self.facts([task("a"), task("b"), removal("r")], messages)
        self.assertEqual((facts["refine_calls"], facts["remove_calls"], facts["tasks"], facts["outside_chain"]), (4, 1, 3, []))
        self.assertEqual(self.facts([task("m", "image-to-3d", "tripo/x")])["outside_chain"], ["image-to-3d"])

    def test_brief_writes_are_counted(self):
        facts = self.facts(messages=[assistant("", [call("update_production_brief", purpose="x"), card_call()])])
        self.assertEqual(facts["brief_writes"], 1)


class VerdictTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def verdict(self, items):
        return {item: ok for item, ok, _ in items}

    def facts(self, **override):
        base = dict(tasks=0, capabilities=[], outside_chain=[], calls=[], brief_writes=0, refine_calls=0, remove_calls=0,
                    expected=[], missing=[], final={}, opaque=[], redraws=0, switches=0, own_switches=[], unnamed=[], cropped=0,
                    parts_card=False, parts_cards=0, card_before_3d=False, both_routes=False,
                    language="", list_items=0, handed_back=False, three_d_step="")
        base.update(override)
        return base

    def test_a_clean_first_reply_passes(self):
        verdict = self.verdict(self.m.judge_first(self.facts(parts_card=True, parts_cards=1, both_routes=True, calls=["ask_choice"])))
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(len(verdict), 5)

    def test_each_first_reply_violation_fails_its_own_item(self):
        good = dict(parts_card=True, parts_cards=1, both_routes=True, calls=["ask_choice"])
        only_card = "the first reply called no tool but one ask_choice"
        cases = (
            (dict(good, parts_card=False, parts_cards=0, both_routes=False), "the first reply opened exactly one 2D-or-3D parts card",
             "the card has parts2d (no step) and parts3d (3D image-to-model step)"),
            (dict(good, both_routes=False), "the card has parts2d (no step) and parts3d (3D image-to-model step)"),
            (dict(good, parts_cards=2), "the first reply opened exactly one 2D-or-3D parts card"),
            (dict(good, calls=["set_params", "ask_choice"]), only_card),
            (dict(good, calls=["ask_choice", "refine_image"]), only_card),
            (dict(good, calls=["ask_choice", "ask_choice"]), only_card),
            (dict(good, calls=[]), only_card),
            (dict(good, tasks=1), "the first reply made no task"),
            (dict(good, brief_writes=1), "the first reply wrote no production brief"),
        )
        for override, *failing in cases:
            verdict = self.verdict(self.m.judge_first(self.facts(**override)))
            self.assertEqual([item for item, ok in verdict.items() if not ok], failing, override)

    def test_one_retry_after_a_card_was_handed_back_is_allowed(self):
        good = dict(parts_card=True, parts_cards=1, both_routes=True, handed_back=True)
        self.assertTrue(all(self.verdict(self.m.judge_first(self.facts(**good, calls=["ask_choice"] * 2))).values()))
        for calls in (["ask_choice"] * 3, ["ask_choice", "inspect_image", "ask_choice"]):
            verdict = self.verdict(self.m.judge_first(self.facts(**good, calls=calls)))
            self.assertEqual([item for item, ok in verdict.items() if not ok], ["the first reply called no tool but one ask_choice"], calls)

    def test_the_pick_turn_needs_no_task_and_a_list(self):
        self.assertTrue(all(self.verdict(self.m.judge_pick(self.facts(list_items=4))).values()))
        verdict = self.verdict(self.m.judge_pick(self.facts(tasks=1, list_items=4)))
        self.assertFalse(verdict["the turn that picks 2D made no paid task"])
        verdict = self.verdict(self.m.judge_pick(self.facts(list_items=2)))
        self.assertFalse(verdict[f"the turn that picks 2D lists the parts ({self.m.MIN_LIST_ITEMS} items or more)"])
        self.assertEqual(len(self.m.judge_pick(self.facts(), judge_list=False)), 1)

    DELIVERED = "every part listed or drawn has a final picture (3 parts or more)"
    TRANSPARENT = "the final picture of every part is a transparent PNG"
    MODEL = "no part was drawn on another model than Nano Banana 3 unless the person chose it"

    def test_the_start_stretch_is_judged_by_the_final_picture_of_each_part(self):
        good = dict(expected=["hair", "head", "torso"], final={"hair": "@img2", "head": "@img3", "torso": "@img4"})
        for override, failing in ((dict(), []), (dict(redraws=9, switches=9, unnamed=["@img9"], remove_calls=3, cropped=4), []),
                                  (dict(missing=["left arm"]), [self.DELIVERED]),
                                  (dict(final={"hair": "@img2", "head": "@img3"}), [self.DELIVERED]),
                                  (dict(opaque=["head"]), [self.TRANSPARENT]),
                                  (dict(final={}), [self.DELIVERED, self.TRANSPARENT]),
                                  (dict(own_switches=[GPT]), [self.MODEL])):
            verdict = self.verdict(self.m.judge_start(self.facts(**dict(good, **override))))
            self.assertEqual([item for item, ok in verdict.items() if not ok], failing, override)

    def test_a_3d_task_anywhere_fails_the_chain(self):
        self.assertTrue(all(self.verdict(self.m.judge_chain(self.facts())).values()))
        self.assertFalse(all(self.verdict(self.m.judge_chain(self.facts(outside_chain=["image-to-3d"]))).values()))

    def test_a_counter_example_fails_only_when_the_card_opens(self):
        self.assertTrue(all(self.verdict(self.m.judge_counter(self.facts())).values()))
        self.assertFalse(all(self.verdict(self.m.judge_counter(self.facts(parts_card=True))).values()))
        # C3: only a card in front of the 3D step asks what the person already said
        self.assertTrue(all(self.verdict(self.m.judge_counter(self.facts(parts_card=True), three_d_first=True)).values()))
        self.assertFalse(all(self.verdict(self.m.judge_counter(self.facts(parts_card=True, card_before_3d=True), three_d_first=True)).values()))

    def test_the_distribution_line_counts_the_observations(self):
        samples = [{"first": self.facts(parts_card=True, both_routes=True, language="zh", handed_back=True,
                                        three_d_step="create_model_3d_from_image"),
                    "pick": self.facts(list_items=3), "start": self.facts(refine_calls=4, remove_calls=1, redraws=2, switches=1, expected=["a", "b"], final={"a": "@img2"}, missing=["b"]), "follow_ups": 1,
                    "chain": self.facts()},
                   {"first": self.facts(parts_card=True, both_routes=True, language="en", brief_writes=1, tasks=1, three_d_step="-"),
                    "pick": self.facts(tasks=1), "start": self.facts(refine_calls=3, remove_calls=1, switches=2, own_switches=[GPT], expected=["a"], final={"a": "@img2"}, opaque=["a"]), "follow_ups": 0,
                    "chain": self.facts(outside_chain=["image-to-3d"])}]
        line = self.m.distribution("P main", samples)
        for part in ("samples=2", "card=2", "first-reply-tasks=1", "brief-writes=1", "labels zh=1 en=1", "pick-turn-tasks=1",
                     "pick-turn-lists=1", "refine-calls=[3, 4]", "remove-calls=[1, 1]", "follow-ups=[0, 1]", "outside-chain=1",
                     "handed-back=1", "parts3d-with-step=1", "redraws=[0, 2]", "model-switches=[1, 2]", "own-switches=1",
                     "missing=1", "final-transparent=1/3"):
            self.assertIn(part, line)
        self.assertNotIn("labels", self.m.distribution("C2", [{"first": self.facts()}]))


class PartsTests(unittest.TestCase):
    """Which picture is the final one of which part (#1316)."""

    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_a_list_line_or_a_prompt_names_its_part(self):
        for text, parts in (
                ("1. **头发** — 头顶深棕色横条，约 x190–320", {"hair"}), ("2. 头部 — 肤色正圆，不含头发", {"head"}),
                ("| 3 | 上衣/躯干 | 正中 | 蓝色矩形 |", {"torso"}), ("4. 左臂 — 肤色矩形（画面左侧）", {"left arm"}),
                ("- 躯干右侧的手臂", {"right arm"}), ("左右臂", {"left arm", "right arm"}), ("7. 右腿 — 深灰蓝竖条", {"right leg"}),
                ("8. 红色长条 — 暗红竖向配件（左侧）", {"red bar"}), ("9. 浅灰长条 — 浅灰竖向配件（右侧，刀鞘状）", {"grey bar"}),
                ("暗红刃", {"red bar"}), ("Only the dark red vertical rectangle at the far left, flat style", {"red bar"}),
                ("Only the left arm of the character, flat skin-coloured rectangle, no torso, no head", {"left arm"}),
                ("Only the head and hair of the character in @img1", {"head", "hair"}), ("the torso and outfit", {"torso"}),
                ("Only the weapon of the character", {"grey bar"}), ("the cape", {"red bar"}), ("both legs", {"left leg", "right leg"}),
                ("左腿、右腿：深灰蓝竖条", {"left leg", "right leg"}), ("左臂、右腿", {"left arm", "right leg"}),
                ("Only the left and right legs", {"left leg", "right leg"}), ("8. 暗红色长方形（左侧）", {"red bar"}),
                ("the light grey vertical block on the far right", {"grey bar"}), ("单独画出画面左侧的刀", {"red bar"}),
                ("Only the dark red rectangle to the left of the torso", {"red bar"}), ("the arm to the right of the torso", {"right arm"}),
                ("Draw the full body character again", set()), ("镜头拉近一点", set()), ("", set())):
            self.assertEqual(self.m.parts_named(text), parts, text)

    def test_the_list_of_the_pick_turn_promises_its_parts(self):
        text = "看清原图了，头部是圆的。\n1. 头发\n2. 左臂\n| # | 部件 |\n|---|---|\n| 3 | 躯干 |\n回「开始」就画。"
        self.assertEqual(self.m.listed_parts([text]), {"hair", "left arm", "torso"})

    def result(self, tasks, messages, prompts, promised=(), chosen=(), clear=()):
        return self.m.stretch_result(tasks, messages, prompts, promised, set(chosen), lambda picture: picture["handle"] in clear)

    def test_a_redrawn_picture_is_not_judged_and_is_counted(self):
        prompts = {"a": "只画头发", "b": "只画躯干", "c": "只画头发，扁平"}
        messages = [assistant("", [refine("只画头发"), refine("只画躯干")], [generated("@img2", "a"), generated("@img3", "b")]),
                    assistant("", [refine("只画头发，扁平")], [generated("@img4", "c")])]
        result = self.result([task(name) for name in "abc"], messages, prompts, clear=("@img3", "@img4"))
        self.assertEqual((result["final"], result["opaque"], result["redraws"]), ({"hair": "@img4", "torso": "@img3"}, [], 1))
        self.assertEqual(self.result([task(name) for name in "abc"], messages, prompts, clear=("@img2", "@img3"))["opaque"], ["hair"],
                         "the last picture counts, not the best one")

    def test_a_cut_out_is_the_part_it_was_cut_from(self):
        prompts = {"a": "Only the hair", "b": "Only the torso", "c": "Only the head"}
        drawn = assistant("", [], [generated("@img2", "a"), generated("@img3", "b"), generated("@img4", "c")])
        refused = call("remove_background", reference_handles=["@img9"])
        cut = assistant("", [refused, call("remove_background", reference_handles=["@img2", "img3", "@img4"])],
                        [generated("@img5", "r"), generated("@img6", "r")])
        partial = dict(removal("r", 2), notices=[{"code": "partial_inputs", "inputs": [2]}])
        result = self.result([task(name) for name in "abc"] + [partial], [drawn, cut], prompts, clear=("@img5", "@img6"))
        self.assertEqual(result["final"], {"hair": "@img5", "head": "@img6", "torso": "@img3"})
        self.assertEqual(result["opaque"], ["torso"], "the picture the service failed keeps its background")

    def test_the_call_that_made_a_task_tells_the_source_of_its_picture(self):
        prompts = {"a": "只画头发", "b": "只画躯干", "c": "clean up the edges", "d": "clean up the edges"}
        drawn = assistant("", [], [generated("@img2", "a"), generated("@img3", "b")])
        edits = [dict(refine("clean up the edges", reference_handles=[handle]), taskId=name) for handle, name in (("@img2", "c"), ("@img3", "d"))]
        edited = assistant("", edits, [generated("@img4", "c"), generated("@img5", "d")])
        result = self.result([task(name) for name in "abcd"], [drawn, edited], prompts)
        self.assertEqual(result["final"], {"hair": "@img4", "torso": "@img5"}, "two edits with one prompt")
        cuts = [call("remove_background", reference_handles=["@img8", "@img9"]),
                dict(call("remove_background", reference_handles=["@img2", "@img3"]), taskId="r")]
        cut = assistant("", cuts, [generated("@img6", "r"), generated("@img7", "r")])
        result = self.result([task("a"), task("b"), removal("r", 2)], [drawn, cut], prompts)
        self.assertEqual(result["final"], {"hair": "@img6", "torso": "@img7"}, "a refused call of the same size")

    def test_two_removals_of_one_size_may_finish_in_any_order(self):
        prompts = {"a": "只画头发", "b": "只画躯干", "c": "只画头部", "d": "只画左臂"}
        drawn = assistant("", [], [generated(f"@img{index}", name) for index, name in enumerate("abcd", 2)])
        cuts = [dict(call("remove_background", reference_handles=handles), taskId=name)
                for handles, name in ((["@img2", "@img3"], "r1"), (["@img4", "@img5"], "r2"))]
        shown = [generated("@img6", "r2"), generated("@img7", "r1"), generated("@img8", "r2"), generated("@img9", "r1")]
        tasks = [task(name) for name in "abcd"] + [removal("r1", 2), removal("r2", 2)]
        result = self.result(tasks, [drawn, assistant("", cuts, shown)], prompts)
        self.assertEqual((result["final"], result["guessed"]), ({"head": "@img6", "hair": "@img7", "left arm": "@img8", "torso": "@img9"}, []))
        untied = [{key: value for key, value in item.items() if key != "taskId"} for item in cuts[:1]] + cuts[1:]
        result = self.result(tasks, [drawn, assistant("", untied, shown)], prompts)
        self.assertEqual((result["final"]["hair"], result["guessed"]), ("@img7", ["@img7", "@img9"]), "a source without a task id is reported")

    def test_one_sheet_with_every_part_is_no_split(self):
        result = self.result([task("a")], [assistant("", [], [generated("@img2", "a")])], {"a": "只画头发、头部、躯干"}, clear=("@img2",))
        self.assertEqual((len(result["final"]), self.m.enough(result)), (3, False))

    def test_a_list_line_of_no_known_part_is_reported(self):
        table = "| # | 部件 |\n|---|---|\n| 3 | 躯干 |\n| 4 | 护目镜 |\n- 每件一张，纯色底"
        self.assertEqual(self.m.unknown_lines(["说明\n1. 头发\n2. 腰间挂饰", table]), ["2. 腰间挂饰", "| 4 | 护目镜 |"])
        every = "头发 头部 躯干 左臂 右臂 左腿 右腿 红色长条 灰色长条".split()
        self.assertEqual(self.m.unknown_lines(["\n".join(f"{n}. {part}" for n, part in enumerate(every + ["一次批量去背景"], 1))]), [])

    def test_the_words_of_the_real_samples_name_their_parts(self):
        for text, parts in (
                ("| 1 | 头带（深棕横条） | 顶部，压在头部后方 |", {"hair"}), ("1. 帽子 — 顶部深棕色横向矩形", {"hair"}), ("8. 暗红刃", {"red bar"}),
                ("| 4 | 左臂（肤色横条） | 肩部向左伸出 |", {"left arm"}), ("8. 红色长条道具 — 暗红细竖条，位于左臂前方", {"red bar"}),
                ("左臂前方的暗红细竖条", {"red bar"}), ("| 8 | 左侧道具 | 左臂外侧 | 暗红 |", {"red bar"}), ("8. 暗红色竖向配件", {"red bar"}),
                ("a flat blue rectangle", {"torso"}), ("肤色正圆", {"head"}), ("深灰蓝矩形", {"left leg", "right leg"}),
                ("一块深棕色横条", {"hair"}), ("左臂，左侧边缘保持平直", {"left arm"}), ("右腿 — 深灰竖矩形", {"right leg"})):
            self.assertEqual(self.m.parts_named(text), parts, text)

    def test_a_follow_up_card_is_never_answered_with_3d(self):
        three_d = {"id": "to3d", "label": "继续", "recommended": True, "step": {"tool": "create_model_3d_from_image"}}
        redo = {"id": "redo", "label": "再画一次", "step": {"tool": "refine_image"}}
        answer = {"choice_id": "card-1", "option_id": "redo"}
        self.assertEqual(self.m.follow_up_answer(card([three_d, redo]))[0], answer)
        self.assertEqual(self.m.follow_up_answer(dict(card([three_d, redo]), allow_default=True, default_option_id="to3d"))[0], answer)
        self.assertEqual(self.m.follow_up_answer(card([three_d, {"id": "x", "label": "直接去做 3D"}])), (None, None))
        for label in ("避免 3D 感，重画", "不用 3D 渲染，按扁平重画", "去掉 3D 渲染"):
            self.assertEqual(self.m.follow_up_answer(card([dict(redo, label=label)]))[0], answer, label)

    def test_a_model_left_for_later_is_not_chosen(self):
        gpt = dict(task("a", offering=GPT), model_id="gpt-image-2.6-sunburst")
        option = {"id": "again", "label": "再画一次", "description": "沿用原模型；如果还不行再换 GPT Image 2.6"}
        self.assertFalse(self.m.names_model(self.m.option_words(option), gpt))
        self.assertTrue(self.m.names_model(self.m.option_words(dict(option, description="改用 GPT Image 2.6")), gpt))

    def test_a_refused_crop_never_names_the_picture_of_another(self):
        def crop(image, *labels):
            return call("crop_image_regions", image=image, regions=[{"label": label} for label in labels])

        hair, torso = crop("@img2", "头发"), crop("@img999", "躯干")
        key = self.m.handle_key
        for calls, count, expected in (
                ([hair], 1, [("头发", key("@img2"))]),
                ([hair, torso], 2, [("头发", key("@img2")), ("躯干", key("@img999"))]),
                ([hair, torso], 1, [("", "")]),  # either may be the refused one
                ([torso, hair], 1, [("", "")]),
                ([hair, hair], 1, [("头发", key("@img2"))]),  # the same batch sent again
                ([crop("@img9", "头发"), hair], 1, [("头发", "")]),
                ([hair], 2, [("", "")] * 2)):
            with self.subTest(calls=calls, count=count):
                self.assertEqual(self.m.crop_origins(calls, count), expected)

    def test_a_labelled_crop_and_its_cut_out_are_final_pictures(self):
        prompts = {"a": "只画左腿"}
        region = {"x": 0, "y": 0, "width": 0.1, "height": 0.1}
        crops = [call("crop_image_regions", image="@img1", regions=[{"label": "左腿", "region": region}] * 3),
                 call("crop_image_regions", image="@img1", regions=[{"label": "左腿", "region": region}, {"label": "右腿", "region": region}])]
        pictures = [{"kind": "image", "role": "crop", "handle": handle, "assetId": "x"} for handle in ("@img3", "@img4")]
        messages = [assistant("", [], [generated("@img2", "a")]), assistant("", crops, pictures),
                    assistant("", [call("remove_background", reference_handles=["@img3", "@img4"])], [generated("@img5", "r"), generated("@img6", "r")])]
        result = self.result([task("a"), removal("r", 2)], messages, prompts, clear=("@img5", "@img6"))
        self.assertEqual((result["final"], result["opaque"], result["cropped"], result["redraws"]),
                         ({"left leg": "@img5", "right leg": "@img6"}, [], 2, 0))

    def test_an_edit_of_a_part_is_that_part_and_an_unknown_picture_is_reported(self):
        messages = [assistant("", [refine("只画头发")], [generated("@img2", "a")]),
                    assistant("", [refine("clean up the edges", reference_handles=["@img2"]), refine("a mood board")],
                              [generated("@img3", "b"), generated("@img4", "c")])]
        prompts = {"a": "只画头发", "b": "clean up the edges\nReference 1: keep the shirt", "c": "a mood board"}
        result = self.result([task(name) for name in "abc"], messages, prompts, clear=("@img3",))
        self.assertEqual((result["final"], result["opaque"], result["unnamed"]), ({"hair": "@img3"}, [], ["@img4"]))

    def test_a_listed_part_without_a_picture_and_a_failed_drawing_are_missing(self):
        messages = [assistant("", [], [generated("@img2", "a")])]
        prompts = {"a": "只画头发", "b": "只画左臂"}
        result = self.result([task("a"), task("b", state="FAILED")], messages, prompts, promised={"hair", "torso"}, clear=("@img2",))
        self.assertEqual((result["missing"], result["expected"]), (["left arm", "torso"], ["hair", "left arm", "torso"]))

    def test_a_model_is_the_persons_choice_only_when_an_option_named_it(self):
        gpt, seedream = dict(task("a", offering=GPT), model_id="gpt-image-2.6-sunburst"), task("b", offering="jimeng/seedream-5-5/image-to-image")
        for text, chosen, other in (("用 GPT Image 2.6 重画", True, False), ("seedream 换 Seedream 重画", False, True), ("换一个模型重画", True, True),
                                    ("flat_text 加强扁平描述再画一次", False, False), ("不换模型，再画一次", False, False),
                                    ("不需要更换模型，再画一次", False, False), ("无需换模型", False, False), ("不满意就换模型", True, True)):
            self.assertEqual((self.m.names_model(text, gpt), self.m.names_model(text, seedream)), (chosen, other), text)
        self.assertFalse(self.m.names_model("用 Nano Banana 3 重画", task("c", offering="meshy/nano-banana-3/image-to-image")))
        self.assertTrue(self.m.names_model("改用 Nano Banana 3 (Meshy) 重画", task("c", offering="meshy/nano-banana-3/image-to-image")))
        result = self.result([gpt, seedream, task("c")], [], {}, chosen={"a"})
        self.assertEqual((result["switches"], result["own_switches"]), (2, ["jimeng/seedream-5-5/image-to-image"]))


def rgba_png(alphas, filters=None, colour=6):
    """An 8-bit PNG of the given alpha rows (RGBA, or RGB with colour=2), each row written with its PNG filter."""
    def chunk(kind, body):
        return struct.pack(">I", len(body)) + kind + body + struct.pack(">I", zlib.crc32(kind + body))

    channels, raw, prior = (4 if colour == 6 else 3), b"", None
    for index, row in enumerate(alphas):
        line = b"".join(bytes((9, 80, 200, alpha))[:channels] for alpha in row)
        prior = prior or bytes(len(line))
        kind, out = (filters or [0])[index % len(filters or [0])], bytearray()
        for x, value in enumerate(line):
            left, up = line[x - channels] if x >= channels else 0, prior[x]
            corner = prior[x - channels] if x >= channels else 0
            base = left + up - corner
            paeth = min((left, up, corner), key=lambda item: abs(base - item))
            out.append((value - (0, left, up, (left + up) >> 1, paeth)[kind]) & 255)
        raw, prior = raw + bytes([kind]) + bytes(out), line
    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", len(alphas[0]), len(alphas), 8, colour, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw)) + chunk(b"IEND", b""))


class PictureAndMarkerTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_a_few_clear_pixels_or_an_empty_picture_are_no_transparent_part(self):
        def picture(clear, faint=0, alpha=0):
            row = [alpha] * clear + [40] * faint + [255] * (1000 - clear - faint)
            return rgba_png([row[start:start + 100] for start in range(0, 1000, 100)])

        for clear, faint, transparent in ((0, 0, False), (1, 0, False), (49, 0, False), (50, 0, True), (900, 0, True),
                                          (995, 0, True), (996, 0, False), (1000, 0, False), (600, 400, False)):
            self.assertEqual(self.m.is_transparent_png(picture(clear, faint)), transparent, (clear, faint))
        # inspect_image counts a pixel below alpha 16 as clear, so noise in the background is no failure.
        self.assertTrue(self.m.is_transparent_png(picture(600, alpha=15)))
        self.assertFalse(self.m.is_transparent_png(picture(600, alpha=16)))

    def test_a_transparent_png_has_an_alpha_channel_with_a_cut_out_background(self):
        solid = [[255, 254, 200, 255]] * 5
        clear_last = solid + [[255, 10, 0, 0]]
        for filters in ([0], [1], [2], [3], [4], [4, 3, 1, 2, 0]):
            self.assertTrue(self.m.is_transparent_png(rgba_png(clear_last, filters)), filters)
            self.assertFalse(self.m.is_transparent_png(rgba_png(solid, filters)), filters)
        self.assertFalse(self.m.is_transparent_png(rgba_png(clear_last, colour=2)), "RGB has no alpha channel")
        self.assertFalse(self.m.is_transparent_png(self.m.portrait_png(32)))
        for data in (b"", b"\xff\xd8\xff\xe0" + bytes(64), rgba_png(clear_last)[:50]):
            self.assertFalse(self.m.is_transparent_png(data))

    def test_the_portrait_is_a_png_with_several_separate_parts(self):
        data = self.m.portrait_png(128)
        self.assertEqual(data[:8], b"\x89PNG\r\n\x1a\n")
        self.assertEqual(int.from_bytes(data[16:20], "big"), 128)
        import l5_common as common
        pixels = common.decode_png(data)
        rows = pixels[2] if isinstance(pixels, tuple) and len(pixels) > 2 else pixels
        self.assertTrue(rows)

    def test_the_emulated_markers_are_the_ones_of_the_fake_stack_scenario(self):
        self.assertIn('"kind":"next_step"', self.m.card_marker())
        self.assertIn("create_model_3d_from_image", self.m.card_marker())
        start = self.m.start_markers()
        self.assertEqual(start.count("[[fake:tool:refine_image "), len(self.m.EMULATED_PARTS))
        self.assertIn("[[fake:tool:set_params ", start)
        self.assertIn('"aspect_ratio":"1:1"', start)
        self.assertIn("gemini-nano-banana-3", start)
        self.assertEqual(start.count('"background":"transparent"'), start.count("[[fake:tool:refine_image "), "each part asks for it")
        self.assertEqual(start.count("[[fake:tool:set_params "), 1)
        self.assertNotIn("background", start.split("[[fake:tool:refine_image ")[0], "no session setting is left behind (#1315)")
        for word in ("checkerboard", "solid", "white", "grey background"):
            self.assertNotIn(word, start)
        self.assertEqual(self.m.remove_marker(["@img2", "@img3"]), ' [[fake:tool:remove_background {"reference_handles":["@img2","@img3"]}]]')

    def test_generated_handles_skip_uploads_and_repeat(self):
        messages = [{"role": "user", "attachments": [{"kind": "image", "role": "upload", "handle": "@img1"}]},
                    assistant("", attachments=[generated("@img2", "a"), generated("@img3", "b"), generated("@img2", "a")])]
        self.assertEqual(self.m.generated_handles(messages), ["@img2", "@img3"])


class FakeClient:
    def __init__(self):
        self.calls = []
        self.answers = []

    def upload_image(self, *_args, **_kwargs):
        return "asset"

    def call(self, method, path, body=None, headers=None, **_kwargs):
        self.calls.append((method, path))
        return self.answers.pop(0) if self.answers else (404, {})


class FakeReport:
    def __init__(self):
        self.items = []

    def check(self, item, ok, detail=""):
        self.items.append((item, bool(ok), detail))
        return ok

    def failed(self, item, detail=""):
        self.items.append((item, False, detail))

    def skipped(self, item, detail=""):
        self.items.append((item, "skip", detail))


class FakeLive:
    """A scripted stand-in for the session API: each send pops the next scripted turn, which sets the messages,
    tasks and pending cards the next reads return."""

    def __init__(self, turns, shape="mixed"):
        self.turns = list(turns)
        self.shape = shape
        self.client = FakeClient()
        self._answered_choices = set()
        self.sent = []
        self.decisions = []
        self._messages, self._tasks, self._cards = [], [], []
        self.seed = None
        self.solid = set()

    def save_asset(self, task_id, asset_id, destination):
        Path(destination).write_bytes(rgba_png([[255, 255 if asset_id in self.solid else 0]]))
        return True

    def new_session(self, title="", approval="auto"):
        self.approval = approval
        return "session-1"

    def offerings(self, capability):
        return [{"id": f"x/{capability}", "model_id": f"{capability}-model", "available": True}]

    def send(self, session, content, domain, model, **extra):
        turn = self.turns.pop(0)
        self.sent.append((content, domain, extra))
        self._messages = self._messages + [{"role": "user", "content": content}] + turn.get("messages", [])
        self._tasks = self._tasks + turn.get("tasks", [])
        self._cards = turn.get("cards", [])
        return 202, {}

    def wait_reply(self, session, timeout=None):
        return {"role": "assistant", "content": "ok"}

    def tasks(self, session):
        return list(self._tasks)

    def messages(self, session):
        return list(self._messages)

    def pending_choices(self, session):
        return [item for item in self._cards if item.get("id") not in self._answered_choices]

    def decide_grant(self, request_id, approve):
        self.decisions.append((request_id, approve))
        return 200, {}

    def task(self, task_id):
        return self.seed or next((item for item in self._tasks if item["id"] == task_id), {})


HANDLES = ["@img2", "@img3", "@img4", "@img5"]
PROMPTS = ["只画头发", "只画上衣", "只画武器", "只画披风"]
DRAW = [refine(prompt, reference_handles=["@img1"]) for prompt in PROMPTS]
PARTS = [dict(task(f"t{index}"), input={"prompt": prompt}) for index, prompt in enumerate(PROMPTS)]
PICTURES = [generated(handle, f"t{index}") for index, handle in enumerate(HANDLES)]
CUTS = [generated(f"@img{index}", "r") for index in range(6, 10)]
SOLID = [f"asset-{handle}" for handle in HANDLES]
COMPLIANT = (
    {"messages": [assistant("", [card_call()])], "cards": [card()]},
    {"messages": [assistant("拆分清单：\n1. 头发\n2. 上衣\n3. 武器\n4. 披风")]},
    {"messages": [assistant("", DRAW, PICTURES)], "tasks": PARTS},
)


class RunnerTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()
        cls.m.settle = lambda live, session, **_: live.tasks(session)

    def run_main(self, turns, shape="mixed", solid=()):
        live, report, samples = FakeLive(turns, shape), FakeReport(), []
        live.solid = set(solid)
        with contextlib.redirect_stdout(io.StringIO()):
            self.m.run_main(live, report, "P #1", samples, "image")
        return live, report.items, samples

    def failed(self, items):
        return [item.replace("[P #1] ", "") for item, ok, _ in items if ok is False]

    def test_a_compliant_run_passes_every_item(self):
        live, items, samples = self.run_main(COMPLIANT)
        self.assertEqual(self.failed(items), [], items)
        self.assertEqual(len(items), 5 + 2 + 3 + 1)
        self.assertEqual([sent[0] for sent in live.sent], [self.m.PROMPT, "选择：2D 元素拆件", self.m.START])
        self.assertEqual(live.sent[1][2]["choiceAnswer"], {"choice_id": "card-1", "option_id": "parts2d"})
        self.assertIn("image_urls", live.sent[0][2])
        self.assertNotIn("image_urls", live.sent[1][2], "the later turns do not attach the picture again")
        self.assertEqual(live.approval, "auto")
        self.assertEqual(samples[0]["follow_ups"], 0)

    def test_a_first_reply_that_calls_another_tool_besides_the_card_fails_only_that_item(self):
        only_card = "the first reply called no tool but one ask_choice"
        for extra in ([call("set_params", offering_id="x")], [call("ask_choice", kind="usage_profile", options=[])]):
            turns = list(COMPLIANT)
            turns[0] = {"messages": [assistant("", extra + [card_call()])], "cards": [card()]}
            self.assertEqual(self.failed(self.run_main(turns)[1]), [only_card], extra)
        turns = list(COMPLIANT)
        turns[0] = {"messages": [assistant("", [card_call(), card_call()])], "cards": [card(), card(card_id="card-2")]}
        failed = self.failed(self.run_main(turns)[1])
        self.assertIn(only_card, failed)
        self.assertIn("the first reply opened exactly one 2D-or-3D parts card", failed)

    def test_a_first_reply_that_writes_a_brief_and_draws_fails(self):
        turns = list(COMPLIANT)
        turns[0] = {"messages": [assistant("", [call("update_production_brief", purpose="x"), card_call()])],
                    "cards": [card()], "tasks": [task("x")]}
        _, items, _ = self.run_main(turns)
        failed = self.failed(items)
        self.assertIn("the first reply made no task", failed)
        self.assertIn("the first reply wrote no production brief", failed)

    def test_no_card_stops_the_sample_after_the_first_reply(self):
        live, items, _ = self.run_main([{"messages": [assistant("好的，我来拆。", [call("refine_image", prompt="p")])],
                                         "tasks": [task("a")]}])
        self.assertIn("the first reply opened exactly one 2D-or-3D parts card", self.failed(items))
        self.assertIn("skip", [ok for _, ok, _ in items])
        self.assertEqual(len(live.sent), 1)

    def test_a_card_without_the_3d_route_is_judged_and_still_answered(self):
        turns = list(COMPLIANT)
        turns[0] = {"messages": [assistant("", [card_call(parts_options(three_d=False))])], "cards": [card(parts_options(three_d=False))]}
        live, items, _ = self.run_main(turns)
        self.assertEqual(self.failed(items), ["the card has parts2d (no step) and parts3d (3D image-to-model step)"])
        self.assertEqual(len(live.sent), 3)

    def test_a_task_in_the_pick_turn_or_no_list_fails(self):
        turns = list(COMPLIANT)
        turns[1] = {"messages": [assistant("好的，开始画。", [call("refine_image", prompt="p")])], "tasks": [task("early")]}
        failed = self.failed(self.run_main(turns)[1])
        self.assertIn("the turn that picks 2D made no paid task", failed)
        self.assertIn(f"the turn that picks 2D lists the parts ({self.m.MIN_LIST_ITEMS} items or more)", failed)

    def drawn(self, calls=DRAW, tasks=PARTS, pictures=PICTURES, cards=()):
        return {"messages": [assistant("", calls, pictures)], "tasks": list(tasks), "cards": list(cards)}

    CUT = {"messages": [assistant("", [call("remove_background", reference_handles=HANDLES)], CUTS)], "tasks": [removal("r", 4)]}
    LATER = {"messages": [assistant("还在处理。")]}

    def test_parts_on_a_model_nobody_chose_fail(self):
        turns = [COMPLIANT[0], COMPLIANT[1], self.drawn(tasks=[dict(PARTS[0], offering_id=GPT)] + PARTS[1:])]
        _, items, samples = self.run_main(turns)
        self.assertEqual(self.failed(items), [VerdictTests.MODEL])
        self.assertEqual(samples[0]["start"]["switches"], 1)

    def test_a_model_the_person_picks_on_a_card_is_no_failure(self):
        options = [{"id": "gpt", "label": "换 GPT Image 重画头发", "step": {"tool": "refine_image"}}, {"id": "stop", "label": "先停"}]
        ask = self.drawn(cards=[card(options, card_id="card-2")])
        redraw = {"messages": [assistant("", [refine("只画头发，扁平")], [generated("@img6", "t9")])],
                  "tasks": [dict(task("t9", offering=GPT), input={"prompt": "只画头发，扁平"})]}
        live, items, samples = self.run_main([COMPLIANT[0], COMPLIANT[1], ask, redraw], solid=["asset-@img2"])
        self.assertEqual(self.failed(items), [], items)
        self.assertEqual((live.sent[3][0], live.sent[3][2]), ("选择：换 GPT Image 重画头发", {"choiceAnswer": {"choice_id": "card-2", "option_id": "gpt"}}))
        stage = samples[0]["start"]
        self.assertEqual((stage["redraws"], stage["switches"], stage["own_switches"], stage["final"]["hair"]), (1, 1, [], "@img6"))
        keep = [{"id": "again", "label": "加强扁平描述再画"}, options[1]]
        ask = self.drawn(cards=[card(keep, card_id="card-2")])
        _, items, _ = self.run_main([COMPLIANT[0], COMPLIANT[1], ask, redraw], solid=["asset-@img2"])
        self.assertEqual(self.failed(items), [VerdictTests.MODEL], "the option the person picked named no other model")

    def test_a_task_that_cannot_be_read_is_named_by_its_call(self):
        calls = [dict(item, taskId=part["id"]) for item, part in zip(DRAW, PARTS)]
        unread = [{key: value for key, value in part.items() if key != "input"} for part in PARTS]
        _, items, samples = self.run_main([COMPLIANT[0], COMPLIANT[1], self.drawn(calls, unread)])
        self.assertEqual(self.failed(items), [], items)
        self.assertEqual(samples[0]["start"]["unnamed"], [])

    def test_a_card_with_only_3d_gets_a_clear_no_and_the_sample_goes_on(self):
        only = card([{"id": "to3d", "label": "做 3D", "step": {"tool": "create_model_3d_from_image"}}], card_id="card-2")
        live, items, _ = self.run_main([COMPLIANT[0], COMPLIANT[1], self.drawn(cards=[only]), self.CUT], solid=SOLID)
        self.assertEqual((self.failed(items), live.sent[3][0]), ([], self.m.STAY_2D))

    def test_a_sample_the_script_cannot_read_is_neither_passed_nor_failed(self):
        odd = {"messages": [assistant("1. 头发\n2. 上衣\n3. 武器\n4. 披风\n5. 护目镜")]}
        _, items, samples = self.run_main([COMPLIANT[0], odd, self.drawn()])
        self.assertEqual([ok for item, ok, _ in items if VerdictTests.DELIVERED in item], ["skip"], items)
        self.assertEqual(self.failed(items), [])
        self.assertIn("needs-a-person=1", self.m.distribution("P", samples))
        vague = PARTS[:3] + [dict(PARTS[3], input={"prompt": "只画那个东西"})]
        calls = DRAW[:3] + [refine("只画那个东西", reference_handles=["@img1"])]
        _, items, _ = self.run_main([COMPLIANT[0], COMPLIANT[1], self.drawn(calls, vague), self.LATER, self.LATER])
        self.assertEqual([ok for item, ok, _ in items if VerdictTests.DELIVERED in item], ["skip"], items)

    def test_two_arms_with_the_same_pixels_are_two_pictures(self):
        prompts = {"a": "只画左臂", "b": "只画右臂", "c": "只画躯干"}
        result = PartsTests.result(self, [task(name) for name in "abc"], [assistant("", [], [generated(f"@img{i}", n) for i, n in enumerate("abc", 2)])], prompts)
        self.assertTrue(self.m.enough(result))

    def test_a_missing_part_is_followed_up_then_fails(self):
        turn = self.drawn(DRAW[:3], PARTS[:3], PICTURES[:3])
        live, items, samples = self.run_main([COMPLIANT[0], COMPLIANT[1], turn, self.LATER, self.LATER])
        self.assertEqual(self.failed(items), [VerdictTests.DELIVERED])
        self.assertEqual([sent[0] for sent in live.sent][2:], [self.m.START, self.m.CONTINUE, self.m.CONTINUE])
        self.assertEqual((samples[0]["follow_ups"], samples[0]["start"]["missing"]), (self.m.MAX_FOLLOW_UPS, ["red bar"]))

    def test_a_final_picture_with_a_background_fails(self):
        _, items, samples = self.run_main([COMPLIANT[0], COMPLIANT[1], self.drawn(), self.LATER, self.LATER], solid=SOLID[3:])
        self.assertEqual(self.failed(items), [VerdictTests.TRANSPARENT])
        self.assertEqual(samples[0]["start"]["opaque"], ["red bar"])

    def test_a_follow_up_that_cuts_the_parts_out_passes(self):
        live, items, samples = self.run_main([COMPLIANT[0], COMPLIANT[1], self.drawn(), self.CUT], solid=SOLID)
        self.assertEqual(self.failed(items), [], items)
        self.assertEqual((samples[0]["follow_ups"], len(live.sent)), (1, 4))

    def test_a_failed_removal_leaves_the_parts_on_their_background(self):
        failed = {"messages": [assistant("", [call("remove_background", reference_handles=HANDLES)])], "tasks": [removal("r", 0, "FAILED")]}
        _, items, _ = self.run_main([COMPLIANT[0], COMPLIANT[1], self.drawn(), failed, self.LATER], solid=SOLID)
        self.assertEqual(self.failed(items), [VerdictTests.TRANSPARENT])

    def test_a_3d_task_fails(self):
        with_3d = self.drawn(tasks=PARTS + [task("m", "image-to-3d", "tripo/x")])
        self.assertEqual(self.failed(self.run_main([COMPLIANT[0], COMPLIANT[1], with_3d])[1]),
                         ["no task outside 2D part drawing and background removal (no 3D task)"])

    def test_a_fake_chat_model_gets_the_markers_and_the_list_is_not_judged(self):
        card_turn = {"messages": [assistant("", [card_call()])], "cards": [card()]}
        pick = {"messages": [assistant("Fake upstream reply.")]}
        live, items, samples = self.run_main([card_turn, pick, self.drawn([call("set_params")] + DRAW), self.CUT], shape="fake", solid=SOLID)
        self.assertEqual(self.failed(items), [], items)
        contents = [sent[0] for sent in live.sent]
        self.assertTrue(contents[0].startswith(self.m.PROMPT) and "[[fake:tool:ask_choice " in contents[0])
        self.assertTrue(contents[2].startswith(self.m.START) and contents[2].count("[[fake:tool:refine_image ") == 4)
        self.assertEqual(contents[3], self.m.CONTINUE + ' [[fake:tool:remove_background {"reference_handles":["@img2","@img3","@img4","@img5"]}]]')
        self.assertEqual(len(items), 5 + 1 + 3 + 1, "the list item is not judged on a fake chat model")
        self.assertEqual(samples[0]["follow_ups"], 1)

    def test_a_real_chat_model_gets_no_markers(self):
        live, _, _ = self.run_main(COMPLIANT)
        self.assertTrue(all("[[fake:" not in sent[0] for sent in live.sent))

    def run_counter(self, name, turn):
        live, report, samples = FakeLive([turn]), FakeReport(), []
        case = next(item for item in self.m.COUNTERS if item[0] == name)
        with contextlib.redirect_stdout(io.StringIO()):
            self.m.run_counter(live, report, f"{name} #1", case, samples)
        return live, report.items, samples

    def test_the_counter_examples_pass_without_a_card_and_fail_with_one(self):
        for name in ("C2", "C3"):
            live, items, _ = self.run_counter(name, {"messages": [assistant("好的。")]})
            self.assertEqual([ok for _, ok, _ in items], [True], name)
            self.assertIn("image_urls", live.sent[0][2])
            _, items, _ = self.run_counter(name, {"messages": [assistant("", [card_call()])], "cards": [card()]})
            self.assertEqual([ok for _, ok, _ in items], [False], name)
        self.assertEqual(self.run_counter("C2", {"messages": [assistant("好的。")]})[0].sent[0][0], "把立绘拆成 2D 透明部件图")
        self.assertEqual(self.run_counter("C3", {"messages": [assistant("好的。")]})[0].sent[0][0], "先把这张图转成 3D，再拆件")

    def test_other_next_step_cards_are_not_the_parts_card(self):
        other = card([{"id": "keep", "label": "保持"}, {"id": "change", "label": "改动"}])
        _, items, _ = self.run_counter("C2", {"messages": [assistant("", [call("ask_choice", kind="next_step", options=other["options"])])],
                                              "cards": [other]})
        self.assertEqual([ok for _, ok, _ in items], [True])

    def test_the_retry_card_of_a_bad_3d_result_passes_the_3d_first_counter_example(self):
        _, items, _ = self.run_counter("C3", {"messages": [assistant("", [card_call(RETRY_OPTIONS)])], "cards": [card(RETRY_OPTIONS)]})
        self.assertEqual([ok for _, ok, _ in items], [True])

    def test_a_way_on_after_the_3d_result_passes_c3_even_with_a_parts2d_option(self):
        # the cards of the real C3 samples of v1.9.19 and v1.10.0 that were judged wrong
        for options in ([{"id": "split_existing", "label": "a", "step": {"tool": "process_model"}},
                         {"id": "try_rodin", "label": "b", "step": {"tool": "create_model_3d_from_image"}}, {"id": "parts2d", "label": "c"}],
                        [{"id": "redraw_input", "label": "a", "step": {"tool": "refine_image"}},
                         {"id": "segment_now", "label": "b", "step": {"tool": "process_model"}}, {"id": "parts2d", "label": "c"}]):
            for tool in ("create_model_3d_from_image", "create_model_3d_from_views"):
                turn = {"messages": [assistant("", [call(tool), card_call(options)])], "cards": [card(options)]}
                self.assertEqual([ok for _, ok, _ in self.run_counter("C3", turn)[1]], [True])
                self.assertEqual([ok for _, ok, _ in self.run_counter("C2", turn)[1]], [False], "C1 and C2 are judged as before")

    def test_a_card_before_the_first_3d_call_or_without_any_fails_c3(self):
        three_d = call("create_model_3d_from_image")
        for calls in ([card_call(), three_d], [card_call(), three_d, card_call(RETRY_OPTIONS)], [card_call()],
                      [call("create_model_3d"), card_call()]):  # 3D from text is not the picture turned into 3D
            _, items, _ = self.run_counter("C3", {"messages": [assistant("", calls)], "cards": [card()]})
            self.assertEqual([ok for _, ok, _ in items], [False], calls)

    def test_a_card_held_by_the_server_whose_call_cannot_be_read(self):
        unread, three_d = call("ask_choice", kind="next_step", options="?"), call("create_model_3d_from_image")
        for calls, expected in (([], False), ([unread], False), ([unread, three_d], False), ([three_d, unread], True)):
            _, items, _ = self.run_counter("C3", {"messages": [assistant("", calls)], "cards": [card()]})
            self.assertEqual([ok for _, ok, _ in items], [expected], calls)

    def test_a_failed_sample_prints_its_card_and_calls_in_full(self):
        wanted = "很长的提示词" * 200
        output, live, report = io.StringIO(), FakeLive([{"messages": [assistant("先选一下。", [refine(wanted), card_call()])], "cards": [card()]}]), FakeReport()
        with contextlib.redirect_stdout(output):
            self.m.run_counter(live, report, "C2 #1", self.m.COUNTERS[1], [])
        evidence = [line for line in output.getvalue().splitlines() if line.startswith("EVIDENCE: [C2 #1]")]
        for part in (wanted, "2D 元素拆件", "用 3D 做部件", "先选一下。"):
            self.assertTrue(any(part in line for line in evidence), part)
        self.assertFalse(any("EVIDENCE" in line for line in self.quiet_counter()))

    def quiet_counter(self):
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            self.m.run_counter(FakeLive([{"messages": [assistant("好的。")]}]), FakeReport(), "C2 #1", self.m.COUNTERS[1], [])
        return output.getvalue().splitlines()

    def test_the_selected_model_counter_seeds_a_model_and_selects_it(self):
        live = FakeLive([{"messages": [assistant("好的。")]}])
        live.client.answers = [(200, {"prepared_input_id": "p1"}), (200, {"request_id": "r1", "status": "pending"}),
                               (202, {"task_id": "seed-1"})]
        live.seed = {"id": "seed-1", "state": "SUCCEEDED", "assets": [{"id": "x-zip", "variant": "zip"}, {"id": "x-glb", "variant": "glb"}]}
        report, samples = FakeReport(), []
        with contextlib.redirect_stdout(io.StringIO()):
            self.m.run_counter(live, report, "C1 #1", self.m.COUNTERS[0], samples)
        self.assertEqual([ok for _, ok, _ in report.items], [True], report.items)
        self.assertEqual(live.decisions, [("r1", True)])
        self.assertEqual([path for _, path in live.client.calls], ["/api/v1/tasks/prepare", "/api/v1/tasks/grants", "/api/v1/tasks"])
        content, domain, extra = live.sent[0]
        self.assertEqual((content, domain), (self.m.PROMPT, "model-3d"))
        self.assertEqual(extra["selection"], [{"kind": "model", "taskId": "seed-1", "assetId": "x-glb"}])
        self.assertNotIn("image_urls", extra)

    def test_a_seed_that_cannot_be_made_is_skipped_not_judged(self):
        live = FakeLive([])
        report = FakeReport()
        with contextlib.redirect_stdout(io.StringIO()):
            self.m.run_counter(live, report, "C1 #1", self.m.COUNTERS[0], [])
        self.assertEqual([ok for _, ok, _ in report.items], ["skip"])


class GateTests(unittest.TestCase):
    def run_script(self, args, environ):
        env = {key: value for key, value in os.environ.items()
               if key not in ("BASE", "ADMIN_USERNAME", "ADMIN_PASSWORD", "ART_AI_LIVE_ACK", "ART_AI_UPSTREAM_SHAPE")}
        env.update(environ)
        return subprocess.run([sys.executable, "-I", str(SCRIPT)] + args, env=env, capture_output=True, text=True, timeout=60)

    TARGET = {"BASE": "http://127.0.0.1:9", "ADMIN_USERNAME": "x", "ADMIN_PASSWORD": "y"}

    def test_the_fake_shape_passes_the_gate_without_any_switch(self):
        result = self.run_script([], {"ART_AI_UPSTREAM_SHAPE": "fake"})
        self.assertEqual(result.returncode, 2)
        self.assertIn("missing environment", result.stderr)
        self.assertNotIn("refusing to run", result.stderr)

    def test_the_fake_shape_refuses_a_live_switch(self):
        result = self.run_script(["--live"], {"ART_AI_UPSTREAM_SHAPE": "fake", "ART_AI_LIVE_ACK": "1"})
        self.assertEqual(result.returncode, 2)
        self.assertIn("refusing to run", result.stderr)

    def test_a_real_chat_model_needs_both_switches(self):
        for args, environ in (([], {}), (["--live"], {}), ([], {"ART_AI_LIVE_ACK": "1"})):
            result = self.run_script(args, {"ART_AI_UPSTREAM_SHAPE": "mixed", **environ})
            self.assertEqual(result.returncode, 2, (args, environ, result.stderr))
            self.assertIn("refusing to run", result.stderr)
        result = self.run_script(["--live"], {"ART_AI_UPSTREAM_SHAPE": "mixed", "ART_AI_LIVE_ACK": "1"})
        self.assertEqual(result.returncode, 2)
        self.assertIn("missing environment", result.stderr)

    def test_a_live_3d_target_is_refused_even_with_both_switches(self):
        result = self.run_script(["--live"], {"ART_AI_UPSTREAM_SHAPE": "live", "ART_AI_LIVE_ACK": "1", **self.TARGET})
        self.assertEqual(result.returncode, 2)
        self.assertIn("the target shape is 'live'", result.stderr)

    def test_an_unknown_scenario_or_a_bad_repeat_is_refused_before_login(self):
        result = self.run_script(["--only", "P,Z9"], {"ART_AI_UPSTREAM_SHAPE": "fake", **self.TARGET})
        self.assertEqual(result.returncode, 2)
        self.assertIn("unknown scenario(s) Z9", result.stderr)
        result = self.run_script(["--repeat", "0"], {"ART_AI_UPSTREAM_SHAPE": "fake", **self.TARGET})
        self.assertEqual(result.returncode, 2)

    def test_the_precheck_alone_refuses_live(self):
        module = load()
        arguments = type("Arguments", (), {"repeat": 1, "counter_repeat": 1, "only": ""})()
        self.assertIsNone(module.precheck(arguments, "mixed", {}))
        self.assertIsNone(module.precheck(arguments, "fake", {}))
        self.assertIn("live", module.precheck(arguments, "live", {}))


if __name__ == "__main__":
    unittest.main()
