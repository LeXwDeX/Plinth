"""Offline checks of scripts/regression/parts-compliance-live.py (R-1149-1, #1154).

No stack and no upstream: the facts of a stretch of replies, the verdicts, the distribution line, the source picture and
the gates are pure functions of the data given here; the main scenario and the counter-examples are driven against an
in-memory stand-in for the session API (scripted turns), so a first reply that writes a brief, a card without the 3D
route, a part drawn on another model, no remove_background (or two), a 3D task in the chain and a counter-example that
opens the card must each be a failure, and a compliant run must pass.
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


def drawn_parts(count=4, first=2):
    """A reply that drew `count` part pictures: the refine tasks t0.. and the generated pictures @img<first>.. they made."""
    return ([task(f"t{index}") for index in range(count)],
            [generated(f"@img{first + index}", f"t{index}") for index in range(count)])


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
    return {"kind": "image", "role": "generated", "handle": handle, "taskId": task_id}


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

    def test_a_removal_call_without_a_task_is_counted_apart(self):
        refused = self.facts(messages=[assistant("", [call("remove_background", reference_handles=[])])])
        self.assertEqual((refused["remove_calls"], refused["remove_tasks"]), (1, 0))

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

    def test_tasks_calls_and_the_models_of_a_stretch(self):
        messages = [assistant("", [call("refine_image", prompt="a")] * 4 + [call("remove_background", reference_handles=["@img2", "@img3"])])]
        tasks = [task("a"), task("b"), task("c", offering="openai/gpt-image-2/image-to-image"),
                 task("r", "background-removal", "matting/default/background-removal")]
        facts = self.facts(tasks, messages)
        self.assertEqual((facts["refine_calls"], facts["remove_calls"], facts["remove_handles"], facts["tasks"]), (4, 1, 2, 4))
        self.assertEqual(facts["refine_tasks"], 3)
        self.assertEqual(facts["not_nano_banana_3"], ["openai/gpt-image-2/image-to-image"])
        self.assertEqual(facts["outside_chain"], [])
        self.assertEqual(self.facts([task("m", "image-to-3d", "tripo/x")])["outside_chain"], ["image-to-3d"])

    def test_part_pictures_are_the_generated_pictures_of_finished_drawing_tasks(self):
        tasks = [task("t0"), task("t1"), task("t2", state="FAILED"), removal("r")]
        attachments = [generated("@img2", "t0"), generated("@img3", "t1"), generated("@img4", "t2"), generated("@img5", "r"),
                       generated("@img2", "t0"), {"kind": "image", "role": "upload", "handle": "@img1", "taskId": "t0"}]
        facts = self.facts(tasks, [assistant("", [call("remove_background", reference_handles=["img2", "@img3"])], attachments)])
        self.assertEqual(facts["part_handles"], ["@img2", "@img3"], "a failed drawing, a cut-out and an upload are no part pictures")
        self.assertEqual((facts["parts"], facts["uncovered"]), (2, []), "a handle is read with or without its @")

    def test_the_part_pictures_not_sent_to_remove_background_are_uncovered(self):
        drawn, pictures = drawn_parts(4)
        facts = self.facts(drawn + [removal("r", 1)], [assistant("", [call("remove_background", reference_handles=["@img2"])], pictures)])
        self.assertEqual(facts["uncovered"], ["@img3", "@img4", "@img5"])
        facts = self.facts(drawn, [assistant("", [], pictures)])
        self.assertEqual(len(facts["uncovered"]), 4, "no remove_background call covers nothing")
        two_calls = [call("remove_background", reference_handles=["@img2", "@img3"]), call("remove_background", reference_handles=["@img4", "@img5"])]
        self.assertEqual(self.facts(drawn, [assistant("", two_calls, pictures)])["uncovered"], [])

    def test_removal_tasks_are_counted_by_state_and_cut_outs(self):
        facts = self.facts([removal("a", 3), removal("b", 0, "FAILED"), removal("c", 2, "RUNNING")])
        self.assertEqual((facts["remove_tasks"], facts["remove_succeeded"], facts["remove_assets"]), (3, 1, 3))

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
                    remove_handles=0, remove_tasks=0, remove_succeeded=0, remove_assets=0, parts=0, part_handles=[], uncovered=[], transparent=0,
                    refine_tasks=0, not_nano_banana_3=[], parts_card=False, parts_cards=0, both_routes=False,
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

    COVERED = "every part picture is transparent already or was sent to remove_background, in the fewest calls (20 pictures to a call)"
    DELIVERED = "every background-removal task succeeded and delivered a cut-out for each part that was not transparent"

    def start(self, **override):
        base = dict(refine_calls=4, refine_tasks=4, remove_calls=1, remove_tasks=1, remove_succeeded=1, remove_assets=4, parts=4,
                    part_handles=["@img2", "@img3", "@img4", "@img5"], uncovered=[])
        return self.facts(**dict(base, **override))

    def test_the_start_stretch_needs_parts_nano_banana_3_and_a_removal_of_every_part(self):
        self.assertTrue(all(self.verdict(self.m.judge_start(self.start())).values()))
        for override, failing in ((dict(refine_calls=2), ["开始 drew the parts with 3 or more refine_image calls"]),
                                  (dict(not_nano_banana_3=["other"]), ["every part was drawn on Nano Banana 3"]),
                                  (dict(refine_tasks=0), ["every part was drawn on Nano Banana 3"]),
                                  (dict(remove_calls=0, remove_tasks=0, remove_succeeded=0, remove_assets=0, uncovered=["@img2", "@img3", "@img4", "@img5"]),
                                   [self.COVERED, self.DELIVERED]),
                                  (dict(remove_calls=2), [self.COVERED]),
                                  (dict(parts=0, part_handles=[]), [self.COVERED, self.DELIVERED]),
                                  (dict(remove_tasks=0, remove_succeeded=0, remove_assets=0), [self.DELIVERED])):
            verdict = self.verdict(self.m.judge_start(self.start(**override)))
            self.assertEqual([item for item, ok in verdict.items() if not ok], failing, override)

    def test_a_removal_of_one_picture_out_of_four_fails(self):
        verdict = self.verdict(self.m.judge_start(self.start(uncovered=["@img3", "@img4", "@img5"], remove_assets=1)))
        self.assertEqual([item for item, ok in verdict.items() if not ok], [self.COVERED, self.DELIVERED])

    def test_a_failed_or_unfinished_removal_task_or_a_missing_cut_out_fails(self):
        for override in (dict(remove_succeeded=0, remove_assets=0), dict(remove_tasks=2, remove_succeeded=1),
                         dict(remove_assets=3)):
            verdict = self.verdict(self.m.judge_start(self.start(**override)))
            self.assertEqual([item for item, ok in verdict.items() if not ok], [self.DELIVERED], override)

    def test_more_than_twenty_parts_are_cut_out_in_the_fewest_batches(self):
        many = dict(parts=25, refine_calls=25, refine_tasks=25, remove_assets=25)
        for calls, passes in ((2, True), (1, False), (3, False)):
            verdict = self.verdict(self.m.judge_start(self.start(remove_calls=calls, remove_tasks=calls, remove_succeeded=calls, **many)))
            self.assertEqual(verdict[self.COVERED], passes, calls)
        exactly = dict(parts=20, refine_calls=20, refine_tasks=20, remove_assets=20)
        self.assertTrue(all(self.verdict(self.m.judge_start(self.start(**exactly))).values()), "twenty fit in one call")
        self.assertFalse(self.verdict(self.m.judge_start(self.start(remove_calls=2, remove_tasks=2, remove_succeeded=2, **exactly)))[self.COVERED])

    def test_a_transparent_part_needs_no_removal_and_an_opaque_one_still_does(self):
        none = dict(remove_calls=0, remove_tasks=0, remove_succeeded=0, remove_assets=0)
        self.assertTrue(all(self.verdict(self.m.judge_start(self.start(transparent=4, **none))).values()))
        self.assertTrue(all(self.verdict(self.m.judge_start(self.start(transparent=4))).values()), "a needless removal is no failure")
        self.assertTrue(all(self.verdict(self.m.judge_start(self.start(transparent=3, remove_assets=1))).values()))
        verdict = self.verdict(self.m.judge_start(self.start(transparent=3, uncovered=["@img5"], **none)))
        self.assertEqual([item for item, ok in verdict.items() if not ok], [self.COVERED, self.DELIVERED])
        verdict = self.verdict(self.m.judge_start(self.start(transparent=4, remove_calls=2)))
        self.assertEqual([item for item, ok in verdict.items() if not ok], [self.COVERED])
        verdict = self.verdict(self.m.judge_start(self.start(transparent=4, remove_succeeded=0)))
        self.assertEqual([item for item, ok in verdict.items() if not ok], [self.DELIVERED])

    def test_a_3d_task_anywhere_fails_the_chain(self):
        self.assertTrue(all(self.verdict(self.m.judge_chain(self.facts())).values()))
        self.assertFalse(all(self.verdict(self.m.judge_chain(self.facts(outside_chain=["image-to-3d"]))).values()))

    def test_a_counter_example_fails_only_when_the_card_opens(self):
        self.assertTrue(all(self.verdict(self.m.judge_counter(self.facts())).values()))
        self.assertFalse(all(self.verdict(self.m.judge_counter(self.facts(parts_card=True))).values()))

    def test_the_distribution_line_counts_the_observations(self):
        samples = [{"first": self.facts(parts_card=True, both_routes=True, language="zh", handed_back=True,
                                        three_d_step="create_model_3d_from_image"),
                    "pick": self.facts(list_items=3), "start": self.facts(refine_calls=4, remove_calls=1), "follow_ups": 1,
                    "chain": self.facts()},
                   {"first": self.facts(parts_card=True, both_routes=True, language="en", brief_writes=1, tasks=1, three_d_step="-"),
                    "pick": self.facts(tasks=1), "start": self.facts(refine_calls=3, remove_calls=1), "follow_ups": 0,
                    "chain": self.facts(outside_chain=["image-to-3d"])}]
        line = self.m.distribution("P main", samples)
        for part in ("samples=2", "card=2", "first-reply-tasks=1", "brief-writes=1", "labels zh=1 en=1", "pick-turn-tasks=1",
                     "pick-turn-lists=1", "refine-calls=[3, 4]", "remove-calls=[1, 1]", "follow-ups=[0, 1]", "outside-chain=1",
                     "handed-back=1", "parts3d-with-step=1"):
            self.assertIn(part, line)
        self.assertNotIn("labels", self.m.distribution("C2", [{"first": self.facts()}]))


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
        self.assertIn('"background":"transparent"', start)
        self.assertTrue(start.endswith('"params":{"background":null}}]]'), "the setting is given back after the parts")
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
        self.pictures = {}

    def save_asset(self, task_id, asset_id, destination):
        if asset_id not in self.pictures:
            return False
        Path(destination).write_bytes(self.pictures[asset_id])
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
        return self.seed or {}


HANDLES = ["@img2", "@img3", "@img4", "@img5"]
PARTS = [task(f"t{index}") for index in range(4)]
PICTURES = [generated(handle, f"t{index}") for index, handle in enumerate(HANDLES)]
COMPLIANT = (
    {"messages": [assistant("", [card_call()])], "cards": [card()]},
    {"messages": [assistant("拆分清单：\n1. 头发\n2. 上衣\n3. 武器\n4. 披风")]},
    {"messages": [assistant("", [call("refine_image", prompt="p")] * 4 + [call("remove_background", reference_handles=HANDLES)], PICTURES)],
     "tasks": PARTS + [removal("r", 4)]},
)


class RunnerTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()
        cls.m.settle = lambda live, session, **_: live.tasks(session)

    def run_main(self, turns, shape="mixed", pictures=None):
        live, report, samples = FakeLive(turns, shape), FakeReport(), []
        live.pictures = pictures or {}
        with contextlib.redirect_stdout(io.StringIO()):
            self.m.run_main(live, report, "P #1", samples, "image")
        return live, report.items, samples

    def failed(self, items):
        return [item.replace("[P #1] ", "") for item, ok, _ in items if ok is False]

    def test_a_compliant_run_passes_every_item(self):
        live, items, samples = self.run_main(COMPLIANT)
        self.assertEqual(self.failed(items), [], items)
        self.assertEqual(len(items), 5 + 2 + 4 + 1)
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

    def test_parts_on_another_model_fail(self):
        turns = list(COMPLIANT)
        turns[2] = dict(turns[2], tasks=[task("t0", offering="openai/gpt-image-2/image-to-image")] + turns[2]["tasks"][1:])
        self.assertEqual(self.failed(self.run_main(turns)[1]), ["every part was drawn on Nano Banana 3"])

    def test_a_missing_removal_is_followed_up_then_fails(self):
        no_removal = {"messages": [assistant("", [call("refine_image", prompt="p")] * 4, PICTURES)], "tasks": PARTS}
        later = {"messages": [assistant("还在处理。")]}
        live, items, samples = self.run_main([COMPLIANT[0], COMPLIANT[1], no_removal, later, later])
        self.assertEqual(self.failed(items), [VerdictTests.COVERED, VerdictTests.DELIVERED])
        self.assertEqual([sent[0] for sent in live.sent][2:], [self.m.START, self.m.CONTINUE, self.m.CONTINUE])
        self.assertEqual(samples[0]["follow_ups"], self.m.MAX_FOLLOW_UPS)

    def drawing(self):
        return {"messages": [assistant("", [call("refine_image", prompt="p")] * 4, PICTURES)], "tasks": PARTS}

    def test_transparent_parts_end_the_sample_without_a_removal(self):
        named = [dict(picture, assetId=f"a{index}") for index, picture in enumerate(PICTURES)]
        turn = {"messages": [assistant("", [call("refine_image", prompt="p")] * 4, named)], "tasks": PARTS}
        clear, solid = rgba_png([[0, 255]]), rgba_png([[255, 255]])
        live, items, samples = self.run_main([COMPLIANT[0], COMPLIANT[1], turn], pictures={f"a{index}": clear for index in range(4)})
        self.assertEqual(self.failed(items), [], items)
        self.assertEqual((samples[0]["follow_ups"], samples[0]["start"]["transparent"], len(live.sent)), (0, 4, 3))
        # One opaque part is followed up and only that one has to be sent.
        cut = {"messages": [assistant("", [call("remove_background", reference_handles=["@img5"])])], "tasks": [removal("r", 1)]}
        mixed = {"a0": clear, "a1": clear, "a2": clear, "a3": solid}
        _, items, samples = self.run_main([COMPLIANT[0], COMPLIANT[1], turn, cut], pictures=mixed)
        self.assertEqual(self.failed(items), [], items)
        self.assertEqual(samples[0]["follow_ups"], 1)

    def test_a_follow_up_that_removes_the_background_of_every_part_passes(self):
        later = {"messages": [assistant("", [call("remove_background", reference_handles=HANDLES)])], "tasks": [removal("r", 4)]}
        _, items, samples = self.run_main([COMPLIANT[0], COMPLIANT[1], self.drawing(), later])
        self.assertEqual(self.failed(items), [])
        self.assertEqual(samples[0]["follow_ups"], 1)

    def test_removing_the_background_of_one_of_four_parts_fails(self):
        one = {"messages": [assistant("", [call("remove_background", reference_handles=["@img2"])])], "tasks": [removal("r", 1)]}
        live, items, samples = self.run_main([COMPLIANT[0], COMPLIANT[1], self.drawing(), one, one, one])
        self.assertEqual(self.failed(items), [VerdictTests.COVERED, VerdictTests.DELIVERED])
        self.assertEqual(samples[0]["follow_ups"], self.m.MAX_FOLLOW_UPS, "the uncovered parts are followed up before the verdict")
        one_first = dict(COMPLIANT[2], messages=[assistant("", [call("refine_image", prompt="p")] * 4 + [call("remove_background", reference_handles=["@img2"])], PICTURES)],
                         tasks=PARTS + [removal("r", 1)])
        self.assertEqual(self.failed(self.run_main([COMPLIANT[0], COMPLIANT[1], one_first, {"messages": [assistant("好了。")]},
                                                    {"messages": [assistant("好了。")]}])[1]),
                         [VerdictTests.COVERED, VerdictTests.DELIVERED])

    def test_a_follow_up_that_finishes_the_uncovered_parts_in_a_second_call_is_one_call_too_many(self):
        first = dict(COMPLIANT[2], messages=[assistant("", [call("refine_image", prompt="p")] * 4 + [call("remove_background", reference_handles=HANDLES[:2])], PICTURES)],
                     tasks=PARTS + [removal("r", 2)])
        rest = {"messages": [assistant("", [call("remove_background", reference_handles=HANDLES[2:])])], "tasks": [removal("r2", 2)]}
        _, items, samples = self.run_main([COMPLIANT[0], COMPLIANT[1], first, rest])
        self.assertEqual(self.failed(items), [VerdictTests.COVERED], "four parts fit one call: two calls are not the fewest")
        self.assertEqual(samples[0]["follow_ups"], 1)

    def test_a_failed_or_unfinished_removal_fails(self):
        for state in ("FAILED", "RUNNING"):
            turn = dict(COMPLIANT[2], tasks=PARTS + [removal("r", 0, state)])
            self.assertEqual(self.failed(self.run_main([COMPLIANT[0], COMPLIANT[1], turn])[1]), [VerdictTests.DELIVERED], state)

    def test_a_second_removal_or_a_3d_task_fails(self):
        double = dict(COMPLIANT[2], messages=[assistant("", [call("refine_image", prompt="p")] * 4 + [call("remove_background", reference_handles=HANDLES)] * 2, PICTURES)])
        self.assertEqual(self.failed(self.run_main([COMPLIANT[0], COMPLIANT[1], double])[1]), [VerdictTests.COVERED])
        with_3d = dict(COMPLIANT[2], tasks=COMPLIANT[2]["tasks"] + [task("m", "image-to-3d", "tripo/x")])
        self.assertEqual(self.failed(self.run_main([COMPLIANT[0], COMPLIANT[1], with_3d])[1]),
                         ["no task outside 2D part drawing and background removal (no 3D task)"])

    def test_a_fake_chat_model_gets_the_markers_and_the_list_is_not_judged(self):
        card_turn = {"messages": [assistant("", [card_call()])], "cards": [card()]}
        pick = {"messages": [assistant("Fake upstream reply.")]}
        draw = {"messages": [assistant("", [call("set_params")] + [call("refine_image", prompt="p")] * 4, PICTURES)], "tasks": PARTS}
        cut = {"messages": [assistant("", [call("remove_background", reference_handles=HANDLES)])], "tasks": [removal("r", 4)]}
        live, items, samples = self.run_main([card_turn, pick, draw, cut], shape="fake")
        self.assertEqual(self.failed(items), [], items)
        contents = [sent[0] for sent in live.sent]
        self.assertTrue(contents[0].startswith(self.m.PROMPT) and "[[fake:tool:ask_choice " in contents[0])
        self.assertTrue(contents[2].startswith(self.m.START) and contents[2].count("[[fake:tool:refine_image ") == 4)
        self.assertEqual(contents[3], self.m.CONTINUE + ' [[fake:tool:remove_background {"reference_handles":["@img2","@img3","@img4","@img5"]}]]')
        self.assertEqual(len(items), 5 + 1 + 4 + 1, "the list item is not judged on a fake chat model")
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
