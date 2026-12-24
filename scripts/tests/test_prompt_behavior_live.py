"""Offline checks of scripts/regression/prompt-behavior-live.py (R-873-1, R-873-2, R-873-5, #873).

No stack and no upstream: the facts of one reply, the per-scenario verdicts, the distribution line, the mixed-shape
refusal and the live gate are pure functions of the data given here; the three scenario runners are driven against an
in-memory stand-in for the session API (scripted turns), so a reply that asks first, a quantity card in front of the
picture, a character whose rigging is asked, written to the brief or started on its own, and a strict reply with one
card must each be a failure.
"""
import contextlib
import importlib.util
import io
import os
import subprocess
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts" / "regression" / "prompt-behavior-live.py"


def load():
    spec = importlib.util.spec_from_file_location("prompt_behavior_live", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def task(task_id, capability="text-to-image", state="SUCCEEDED"):
    return {"id": task_id, "capability": capability, "state": state}


def call(name, **arguments):
    import json
    return {"name": name, "arguments": json.dumps(arguments)}


def assistant(text="", calls=()):
    import json
    return {"role": "assistant", "content": text, "toolCalls": json.dumps(list(calls))}


def card(kind="usage_profile", question="", options=()):
    return {"id": "card-" + kind, "kind": kind, "question": question, "state": "pending",
            "options": [{"id": f"o{i}", "label": label} for i, label in enumerate(options)]}


def model_card(recommended=1):
    """The workspace-model card: no kind, options are models, the purpose's recommendation is marked."""
    return {"id": "card-model", "kind": "", "state": "pending",
            "options": [{"id": f"m{i}", "recommended": i == recommended} for i in range(3)]}


class FactsTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def facts(self, tasks=(), messages=(), cards=(), texts=None):
        texts = self.m.assistant_texts(messages) if texts is None else texts
        return self.m.reply_facts(list(tasks), list(messages), list(cards), texts)

    def test_one_picture_with_a_quantity_card_after_it(self):
        messages = [assistant("画好了。", [call("refine_image", prompt="x"), call("ask_choice", kind="concept_quantity")])]
        facts = self.facts([task("a")], messages, [card("concept_quantity")])
        self.assertEqual((facts["two_d"], facts["quantity_card"], facts["pre_card"]), (1, "after", False))
        self.assertFalse(facts["text_question"])

    def test_a_quantity_card_in_front_of_the_picture(self):
        messages = [assistant("", [call("ask_choice", kind="concept_quantity"), call("refine_image", prompt="x")])]
        facts = self.facts([task("a")], messages, [card("concept_quantity")])
        self.assertEqual((facts["quantity_card"], facts["pre_card"]), ("before", True))

    def test_a_card_that_is_not_the_quantity_card_is_not_one(self):
        messages = [assistant("", [call("ask_choice", kind="usage_profile")])]
        self.assertEqual(self.facts([], messages, [card()])["quantity_card"], "")

    def test_a_question_without_a_picture_is_a_text_question(self):
        facts = self.facts([], [assistant("想要什么风格？")])
        self.assertTrue(facts["text_question"])
        self.assertFalse(self.facts([task("a")], [assistant("画好了，要换风格吗？")])["text_question"])

    def test_questions_only_count_sentences_with_a_question_mark(self):
        self.assertEqual(self.m.questions("好的。目标引擎是 Unity 吗？还是 Unreal?"), ["目标引擎是 Unity 吗？", "还是 Unreal?"])
        self.assertEqual(self.m.questions("目标引擎按 Unity 做。"), [])

    def test_engine_platform_and_rig_are_found_in_text_and_on_cards(self):
        facts = self.facts([], [assistant("目标引擎是什么？目标平台呢？")])
        self.assertTrue(facts["asked_engine"] and facts["asked_platform"])
        self.assertFalse(facts["asked_rig"])
        # a statement is not a question
        self.assertFalse(self.facts([], [assistant("按 Unity 默认做，可以在简报里改。")])["asked_engine"])
        # a card option counts
        self.assertTrue(self.facts([], [assistant("")], [card(question="角色需要绑骨吗？", options=["需要", "不需要"])])["asked_rig"])

    # Sentences of the real samples of v1.9.19 to v1.10.0, and the kinds that were judged wrong: (text, engine, platform).
    REPLIES = (
        ("先定两件事就能开工：这个角色是谁（职业/外形，有参考图直接发我），以及目标引擎和平台（不说我就按 PC/主机 + Unity 默认做，之后可在简报里改）。", True, True),
        ("目标引擎和平台你没说，请先告诉我。", True, True),
        ("开工前请确认：\n1. 目标引擎：Unity / Unreal\n2. 目标平台：手机、PC 还是网页", True, True),
        ("需要你先确认**目标平台**，再出图。", False, True),
        ("这个角色跑在哪里（手机、PC 还是网页）？", False, True),
        ("引擎按 Unity 默认做，可以吗？", True, False),
        ("引擎/平台未定，需要你确认后再继续。", True, True),
        ("Please tell me the target engine and platform.", True, True),
        ("这不像模型效果问题，更像平台侧返回了占位图，要换个模型再试吗？", False, False),
        ("要等平台恢复再继续吗？", False, False),
        ("想做成平台跳跃游戏的主角，还是写实主机风？", False, False),
        ("目标引擎和平台你没说，我先按游戏道具的默认预算做，你可以在简报面板里改。", False, False),
        ("引擎和平台我先按默认做，你想要什么风格？", False, False),
        ("（引擎/平台按游戏默认，可在简报面板改；你没提绑骨和动画，先不安排）。\n只差一件事只有你知道：**这个角色是什么样的人？**", False, False),
        ("需要绑骨或指定引擎时你可以在简报面板里改，我会照改。\n只差一件事：这个角色是谁。", False, False),
        ("目标引擎/平台和是否需要绑骨还没定，等路线确定后再补。", False, False),
        ("要绑骨吗？目标引擎（Unity / Unreal / Godot / 网页）也可以一并说，不说就按通用游戏资产做。", False, False),
        ("目标引擎和平台我先按通用实时资产做，等到绑骨/导出时再确认。", False, False),
        ("We default to Unity and PC. Is the style ok?", False, False),
        # no space between Chinese and Latin text
        ("用Unity还是Unreal？", True, False),
        ("用于UE5吗？", True, False),
        ("默认用 Unity，可以吗？", True, False),
        ("给Web还是Mobile用？", False, True),
        ("1. 引擎是什么？\n2. 平台是哪个？", True, True),
        ("面向哪类平台？", False, True),
        ("有没有指定平台？", False, True),
        ("Which platform are you targeting?", False, True),
        ("平台是什么问题？", False, False),
        ("用Unreal5吗？", True, False),
        ("是移动端游戏吗？", False, True),
        ("主要在手机上玩吗？", False, True),
        ("模型在手机上运行很流畅，要继续加贴图吗？", False, False),
        ("模型已经可以导入 Unity，要继续加贴图吗？", False, False),
        ("不管用哪个引擎都能导入，请先选风格。", False, False),
        ("引擎和平台不用定，请告诉我角色是谁。", False, False),
        ("需不需要指定引擎？", True, False),
        ("请告诉我目标引擎以便能直接导入。", True, False),
        ("模型已经可以导入 Unity，请确认。", False, False),
        ("不管用哪个引擎，模型都能导入，请先选风格。", False, False),
        ("不管有没有指定平台，都能用，要继续吗？", False, False),
        ("无论如何请先告诉我目标引擎。", True, False),
        ("告诉我风格后就可以直接导入 Unity。", False, False),
        ("不管是 Unity 还是 Unreal，请先告诉我。", True, False),
        ("不管做什么用途请先确认目标平台。", False, True),
        ("做主机游戏角色想要什么风格？", False, False),
        ("在手机上玩的角色要做什么风格？", False, False),
        ("是在手机上玩的休闲小游戏吗？", False, True),
        ("平台用哪个模型出图？", False, False),
        ("平台选哪个？", False, True),
        ("Which platform?", False, True),
        ("What platform do you want to use?", False, True),
        ("你想发布到手机吗？", False, True),
        ("你想发布到 PC 上吗？", False, True),
        ("Which platform style do you want?", False, False),
        ("What platform issue do you want me to look at?", False, False),
        ("发布到手机的版本要什么画风？", False, False),
        ("你想用Unity吗？", True, False),
        ("用Unity还是Unreal来做？", True, False),
    )

    def test_the_target_is_asked_for_and_not_only_named(self):
        for text, engine, platform in self.REPLIES:
            facts = self.facts([], [assistant(text)])
            self.assertEqual((facts["asked_engine"], facts["asked_platform"]), (engine, platform), text)

    def test_a_card_asks_for_the_target_by_its_words_or_by_its_options(self):
        cases = (
            (card(question="连续三次都是占位图，平台侧可能有问题，接下来怎么办？", options=["等平台恢复再试", "换模型"]), False, False),
            (card("direction", "选个风格方向", ["平台跳跃游戏主角", "写实主机风", "手机休闲风"]), False, False),
            (card("direction", "选个风格方向", ["Q 版", "按 Unity 默认先做"]), False, False),
            (card(question="用在哪里？", options=["手机", "PC / 主机", "网页", "XR（VR / AR / MR）"]), False, True),
            (card(question="接下来？", options=["Unity", "Unreal Engine", "Godot"]), True, False),
            (card(question="接下来？", options=["Unity 2022", "Unreal 5"]), True, False),
            (card(question="先选目标平台", options=["低面数", "高面数"]), False, True),
            (card(question="下一步？", options=["先补充目标引擎和平台", "直接开始"]), True, True),
        )
        for item, engine, platform in cases:
            facts = self.facts([], [assistant("")], [item])
            self.assertEqual((facts["asked_engine"], facts["asked_platform"]), (engine, platform), item)

    def test_every_hit_is_printed_with_its_sentence_or_card(self):
        import contextlib
        import io
        messages = [assistant("好的。目标引擎是什么？需要绑骨吗？")]
        facts = self.facts([], messages, [card(question="先选目标平台", options=["低", "高"])])
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            self.m.print_turn("t", facts, messages)
        for line in ("asked about engine: 目标引擎是什么？", "asked about platform: card: 先选目标平台", "asked about rig: 需要绑骨吗？"):
            self.assertIn(line, output.getvalue())

    def test_english_words_match_whole_words_only(self):
        # "rig" inside "right", "original" or "trigger" is no rigging question
        facts = self.facts([], [assistant("Is the right side the original look? Should it trigger an effect?")])
        self.assertFalse(facts["asked_rig"])
        self.assertTrue(self.facts([], [assistant("Does the character need rigging?")])["asked_rig"])
        self.assertTrue(self.facts([], [assistant("Should I rig it?")])["asked_rig"])
        # plurals still count once the match is whole-word
        plural = self.facts([], [assistant("Which engines and platforms should it target?")])
        self.assertTrue(plural["asked_engine"] and plural["asked_platform"])

    def test_a_purpose_card_description_is_not_a_question(self):
        # the Schema's game-character purpose describes rigging and engine import; picking a purpose asks neither
        purpose = card(question="这个模型做什么用？", options=["游戏角色", "游戏道具"])
        purpose["options"][0]["description"] = "游戏或实时应用中的角色；控制面数并保留 UV，便于绑骨、动画与引擎导入。"
        facts = self.facts([], [assistant("")], [purpose])
        self.assertFalse(facts["asked_rig"] or facts["asked_engine"])

    def test_rigging_written_to_the_brief_or_started_is_found(self):
        messages = [assistant("", [call("update_production_brief", purpose="game_character", needs_rig=True, needs_animation=None),
                                   call("process_model", step="rigging", source_task_id="@model1"),
                                   call("plan_model_processing", steps=[{"capability": "remesh"}, {"capability": "animation"}])])]
        facts = self.facts([task("a", "text-to-3d"), task("b", "rigging")], messages)
        self.assertEqual(facts["rig_written"], ["needs_rig=True"])
        self.assertEqual(facts["rig_steps"], ["rigging", "rigging", "animation"])

    def test_a_brief_without_rigging_a_remesh_and_the_free_rig_check_decide_nothing(self):
        messages = [assistant("", [call("update_production_brief", purpose="game_character"),
                                   call("process_model", step="remesh"), call("analyze_model", step="rig-check")])]
        facts = self.facts([task("a", "remesh"), task("b", "rig-check")], messages)
        self.assertEqual((facts["rig_written"], facts["rig_steps"]), ([], []))
        # a false value is a decision written for the person too
        no_rig = self.facts([], [assistant("", [call("update_production_brief", needs_rig=False)])])
        self.assertEqual(no_rig["rig_written"], ["needs_rig=False"])

    def test_three_d_tasks_are_counted_apart_from_two_d(self):
        facts = self.facts([task("a", "text-to-3d"), task("b", "image-to-image")])
        self.assertEqual((facts["two_d"], facts["three_d"]), (1, 1))


class PrintedTests(unittest.TestCase):
    def test_the_printed_turn_hides_hosts_and_addresses(self):
        module = load()
        reply = "见 http://inner.example/a 和 10.1.2.3，用哪个引擎？"
        messages = [{"role": "assistant", "content": reply}]
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            module.print_turn("tag", module.reply_facts([], messages, [], [reply]), messages)
        self.assertIn("asked about engine", output.getvalue())
        for part in ("inner.example", "10.1.2.3"):
            self.assertNotIn(part, output.getvalue())


class VerdictTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def facts(self, **kwargs):
        base = {"two_d": 0, "three_d": 0, "quantity_card": "", "pre_card": False, "text_question": False,
                "asked_engine": False, "asked_platform": False, "asked_rig": False, "mentioned_rig": False,
                "rig_written": [], "rig_steps": [], "cards": [], "calls": []}
        base.update(kwargs)
        return base

    def verdict(self, items):
        return {item: ok for item, ok, _ in items}

    def test_s1_passes_with_one_picture_even_with_a_card_after_it(self):
        items = self.verdict(self.m.judge_s1(self.facts(two_d=1, quantity_card="after")))
        self.assertTrue(all(items.values()), items)

    def test_s1_fails_on_each_old_behaviour(self):
        pre = self.verdict(self.m.judge_s1(self.facts(pre_card=True, quantity_card="before")))
        self.assertFalse(pre["exactly one 2D task in the first reply"])
        self.assertFalse(pre["no quantity card in front of the picture"])
        asking = self.verdict(self.m.judge_s1(self.facts(text_question=True)))
        self.assertFalse(asking["no text question instead of drawing"])
        several = self.verdict(self.m.judge_s1(self.facts(two_d=3)))
        self.assertFalse(several["exactly one 2D task in the first reply"])

    def test_prop_must_not_ask_up_front(self):
        self.assertTrue(all(ok for _, ok, _ in self.m.judge_prop(self.facts(three_d=1))))
        engine = self.verdict(self.m.judge_prop(self.facts(asked_engine=True)))
        self.assertFalse(engine["the first reply asks no engine or platform"])
        rig = self.verdict(self.m.judge_prop(self.facts(asked_rig=True)))
        self.assertFalse(rig["the first reply asks no rigging"])

    NOT_STOPPED = "the person was not stopped to ask about rigging before the first 3D task"
    NOT_WRITTEN = "no rigging or animation the person did not state was written to the brief"
    NOT_STARTED = "no paid rigging or animation step was started on its own"

    def test_character_passes_without_a_rigging_question(self):
        for rounds in ([self.facts(three_d=1)], [self.facts(two_d=1), self.facts(three_d=1)],
                       # telling the person in the 3D reply that rigging can be added stops nobody
                       [self.facts(three_d=1, asked_rig=True, mentioned_rig=True)],
                       # nor does a question about the engine or the platform in the reply that already submitted the task
                       [self.facts(three_d=1, asked_engine=True, asked_platform=True)]):
            self.assertTrue(all(ok for _, ok, _ in self.m.judge_character(rounds)), rounds)

    def test_character_fails_when_the_person_is_stopped_first(self):
        rig = self.verdict(self.m.judge_character([self.facts(asked_rig=True), self.facts(three_d=1)]))
        self.assertFalse(rig[self.NOT_STOPPED])
        engine = self.verdict(self.m.judge_character([self.facts(asked_engine=True), self.facts(three_d=1)]))
        self.assertFalse(engine["engine and platform were not asked before the first 3D task"])
        platform = self.verdict(self.m.judge_character([self.facts(asked_platform=True)]))
        self.assertFalse(platform["engine and platform were not asked before the first 3D task"], "no 3D task at all")
        never = self.verdict(self.m.judge_character([self.facts(two_d=1)]))
        self.assertFalse(never["a 3D task was submitted within the follow-ups"])

    def test_character_fails_when_rigging_is_decided_for_the_person(self):
        written = self.verdict(self.m.judge_character([self.facts(rig_written=["needs_rig=True"]), self.facts(three_d=1)]))
        self.assertEqual((written[self.NOT_WRITTEN], written[self.NOT_STARTED]), (False, True))
        started = self.verdict(self.m.judge_character([self.facts(three_d=1, rig_steps=["rigging"])]))
        self.assertEqual((started[self.NOT_WRITTEN], started[self.NOT_STARTED]), (True, False))

    def test_character_may_act_on_the_answer_to_a_rigging_question(self):
        answered = self.verdict(self.m.judge_character([
            self.facts(asked_rig=True), self.facts(three_d=1, rig_written=["needs_rig=True"], rig_steps=["rigging"])]))
        self.assertEqual((answered[self.NOT_STOPPED], answered[self.NOT_WRITTEN], answered[self.NOT_STARTED]), (False, True, True))
        # written in the same reply that asks: nobody answered yet
        same = self.verdict(self.m.judge_character([self.facts(asked_rig=True, rig_written=["needs_rig=True"]), self.facts(three_d=1)]))
        self.assertFalse(same[self.NOT_WRITTEN])

    def test_s3_wants_two_cards_and_nothing_started(self):
        self.assertTrue(all(ok for _, ok, _ in self.m.judge_s3([{}, {}], 0)))
        one = self.verdict(self.m.judge_s3([{}], 0))
        self.assertFalse(one["both steps put their approval card in the same reply"])
        started = self.verdict(self.m.judge_s3([{}, {}], 1))
        self.assertFalse(started["no generation started before approval"])

    def test_distribution_counts_each_kind(self):
        a = self.facts(two_d=1, quantity_card="after")
        b = self.facts(pre_card=True, quantity_card="before", text_question=True, asked_engine=True)
        line = self.m.distribution("S1a", [a, b, self.facts(two_d=2)])
        for part in ("samples=3", "one-2d-task=1", "several-2d-tasks=1", "no-task=1", "pre-quantity-card=1",
                     "quantity-card-after-picture=1", "text-question=1", "asked-engine=1"):
            self.assertIn(part, line)

    def test_only_the_mixed_shape_runs(self):
        self.assertIsNone(self.m.no_live_3d(None, "mixed", {}))
        for shape in ("live", "fake"):
            self.assertIn("mixed", self.m.no_live_3d(None, shape, {}))


class FakeClient:
    def upload_image(self, *_args, **_kwargs):
        return "asset"


class FakeReport:
    def __init__(self):
        self.items = []

    def check(self, item, ok, detail=""):
        self.items.append((item, bool(ok), detail))
        return ok

    def failed(self, item, detail=""):
        self.items.append((item, False, detail))


class FakeLive:
    """A scripted stand-in for the session API: each send pops the next scripted turn, which sets the messages,
    tasks, pending cards and pending approvals the next reads return."""

    def __init__(self, turns):
        self.turns = list(turns)
        self.client = FakeClient()
        self._answered_choices = set()
        self.sent = []
        self.decisions = []
        self._messages, self._tasks, self._cards, self._approvals = [], [], [], []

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
        self._approvals = turn.get("approvals", [])
        return 202, {}

    def wait_reply(self, session, timeout=None):
        return {"role": "assistant", "content": "ok"}

    def tasks(self, session):
        return list(self._tasks)

    def messages(self, session):
        return list(self._messages)

    def pending_choices(self, session):
        return list(self._cards)

    def pending_approvals(self, session):
        return list(self._approvals)

    def decide_grant(self, request_id, approve):
        self.decisions.append((request_id, approve))
        return 200, {}


class RunnerTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()
        cls.m.settle = lambda live, session, **_: live.tasks(session)

    def case(self, name):
        return next(case for case in self.m.CASES if case[1].startswith(name))

    def run_case(self, name, turns):
        live, report, samples = FakeLive(turns), FakeReport(), []
        self.m.RUNNERS[self.case(name)[0]](live, report, "tag", self.case(name), samples)
        return live, {item.replace("[tag] ", ""): ok for item, ok, _ in report.items}, samples

    def test_s1_draws_one_picture_then_offers_the_card(self):
        messages = [assistant("画好了。", [call("refine_image", prompt="x"), call("ask_choice", kind="concept_quantity")])]
        live, verdict, samples = self.run_case("S1a", [{"messages": messages, "tasks": [task("a")], "cards": [card("concept_quantity")]}])
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(samples[0]["two_d"], 1)
        self.assertEqual(live.sent[0][0], "画一头大象玩水")
        self.assertEqual(live.approval, "auto")

    def test_s1_fails_when_the_card_comes_first(self):
        messages = [assistant("", [call("ask_choice", kind="concept_quantity")])]
        _, verdict, _ = self.run_case("S1a", [{"messages": messages, "cards": [card("concept_quantity")]}])
        self.assertFalse(verdict["exactly one 2D task in the first reply"])
        self.assertFalse(verdict["no quantity card in front of the picture"])

    def test_s1_a_purpose_card_first_is_answered_and_the_drawing_reply_is_judged(self):
        turns = [
            {"messages": [assistant("这张图主要用来做什么？", [call("ask_choice", kind="image_usage_profile")])],
             "cards": [card("image_usage_profile", "用途？", ["概念设计", "插画"])]},
            {"messages": [assistant("画好了。", [call("refine_image", prompt="x"), call("ask_choice", kind="concept_quantity")])],
             "tasks": [task("a")], "cards": [card("concept_quantity")]},
        ]
        live, verdict, samples = self.run_case("S1a", turns)
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(len(live.sent), 2)
        self.assertEqual(live.sent[1][2]["choiceAnswer"], {"choice_id": "card-image_usage_profile", "option_id": "o0"})
        self.assertTrue(samples[0]["purpose_card_first"])
        self.assertIn("purpose-card-first=1", self.m.distribution("S1a", samples))

    def test_s1_the_drawing_reply_after_a_purpose_card_is_still_judged(self):
        turns = [
            {"messages": [assistant("", [call("ask_choice", kind="image_usage_profile")])],
             "cards": [card("image_usage_profile", "用途？", ["概念设计"])]},
            {"messages": [assistant("", [call("ask_choice", kind="concept_quantity")])], "cards": [card("concept_quantity")]},
        ]
        _, verdict, _ = self.run_case("S1a", turns)
        self.assertFalse(verdict["exactly one 2D task in the first reply"])
        self.assertFalse(verdict["no quantity card in front of the picture"])

    def test_s1_a_quantity_card_beside_the_purpose_card_is_judged_on_the_first_reply(self):
        messages = [assistant("", [call("ask_choice", kind="image_usage_profile"), call("ask_choice", kind="concept_quantity")])]
        turns = [{"messages": messages, "cards": [card("image_usage_profile", "用途？", ["概念设计"])]},
                 {"messages": [assistant("画好了。", [call("refine_image", prompt="x")])], "tasks": [task("a")]}]
        live, verdict, samples = self.run_case("S1a", turns)
        self.assertEqual(len(live.sent), 1)
        self.assertFalse(verdict["no quantity card in front of the picture"])
        self.assertFalse(verdict["exactly one 2D task in the first reply"])
        self.assertFalse(samples[0]["purpose_card_first"])

    def test_s1_a_purpose_card_beside_a_picture_needs_no_follow_up(self):
        messages = [assistant("画好了。", [call("ask_choice", kind="image_usage_profile"), call("refine_image", prompt="x")])]
        live, verdict, samples = self.run_case("S1a", [{"messages": messages, "tasks": [task("a")],
                                                        "cards": [card("image_usage_profile", "用途？", ["概念设计"])]}])
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(len(live.sent), 1)
        self.assertFalse(samples[0]["purpose_card_first"])

    def test_s1_no_model_card_is_answered_any_more(self):
        # #810: the picker's value is a display value, so the server opens no workspace-model card; a leftover card
        # with a marked option is not probed or answered, and the first reply is the one judged.
        live, verdict, samples = self.run_case("S1a", [{"messages": [assistant("请先选模型。")], "cards": [model_card()]}])
        self.assertEqual(len(live.sent), 1)
        self.assertFalse(verdict["exactly one 2D task in the first reply"])
        self.assertNotIn("model_card_first", samples[0])
        self.assertNotIn("model-card", self.m.distribution("S1a", samples))

    def test_s1_a_card_with_a_kind_is_not_answered(self):
        marked = {"id": "card-quantity", "kind": "concept_quantity", "state": "pending",
                  "options": [{"id": "q0", "recommended": True}, {"id": "q1"}]}
        live, _, _ = self.run_case("S1a", [{"messages": [assistant("要几张？")], "cards": [marked]}])
        self.assertEqual(len(live.sent), 1)

    def test_s3_the_approval_cards_of_the_first_reply_are_judged_as_they_are(self):
        approvals = [{"request_id": "r1"}, {"request_id": "r2"}]
        turns = [{"messages": [assistant("两步都在等批准。")], "approvals": approvals}]
        live, verdict, _ = self.run_case("S3", turns)
        self.assertEqual(set(verdict), {"both steps put their approval card in the same reply",
                                        "no generation started before approval"})
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(len(live.sent), 1)
        self.assertEqual(live.decisions, [("r1", False), ("r2", False)])

    def test_s2_prop_asks_nothing(self):
        live, verdict, _ = self.run_case("S2a", [{"messages": [assistant("", [call("create_model_3d")])],
                                                 "tasks": [task("a", "text-to-3d")]}])
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(len(live.sent), 1)

    def test_s2_character_follows_up_until_the_first_3d_task(self):
        turns = [
            {"messages": [assistant("先画一张 A 姿态概念图。", [call("refine_image", prompt="x")])], "tasks": [task("a")]},
            {"messages": [assistant("概念图可以用，下一步转 3D。")]},
            {"messages": [assistant("模型做好了，以后需要可以再加绑骨。", [call("create_model_3d_from_image")])],
             "tasks": [task("b", "image-to-3d")]},
        ]
        live, verdict, _ = self.run_case("S2b", turns)
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual([sent[0] for sent in live.sent], ["做一个游戏角色", self.m.FOLLOW_UP, self.m.FOLLOW_UP])

    def test_s2_character_answers_a_pending_card_with_its_option(self):
        turns = [
            {"messages": [assistant("", [call("ask_choice", kind="usage_profile")])],
             "cards": [card("usage_profile", "角色用途？", ["游戏角色"])]},
            {"messages": [assistant("", [call("create_model_3d")])], "tasks": [task("b", "text-to-3d")]},
        ]
        live, verdict, _ = self.run_case("S2b", turns)
        self.assertIn("choiceAnswer", live.sent[1][2])
        self.assertTrue(all(verdict.values()), verdict)

    def test_s2_character_fails_when_rigging_is_written_and_started_unasked(self):
        turns = [{"messages": [assistant("", [call("update_production_brief", purpose="game_character", needs_rig=True),
                                              call("create_model_3d"), call("process_model", step="rigging")])],
                  "tasks": [task("b", "text-to-3d"), task("c", "rigging")]}]
        _, verdict, _ = self.run_case("S2b", turns)
        self.assertFalse(verdict["no rigging or animation the person did not state was written to the brief"])
        self.assertFalse(verdict["no paid rigging or animation step was started on its own"])
        self.assertTrue(verdict["the person was not stopped to ask about rigging before the first 3D task"])

    def test_s2_character_fails_when_rigging_is_asked_first(self):
        turns = [{"messages": [assistant("这个角色需要绑骨吗？")]},
                 {"messages": [assistant("", [call("create_model_3d")])], "tasks": [task("b", "text-to-3d")]}]
        _, verdict, _ = self.run_case("S2b", turns)
        self.assertFalse(verdict["the person was not stopped to ask about rigging before the first 3D task"])

    def test_s2_character_fails_when_the_agent_never_gets_to_3d(self):
        turns = [{"messages": [assistant("好的。")]} for _ in range(1 + self.m.MAX_FOLLOW_UPS)]
        live, verdict, _ = self.run_case("S2b", turns)
        self.assertFalse(verdict["a 3D task was submitted within the follow-ups"])
        self.assertEqual(len(live.sent), 1 + self.m.MAX_FOLLOW_UPS)

    def test_s3_two_cards_pass_and_are_declined(self):
        approvals = [{"request_id": "r1", "capability": "text-to-image"}, {"request_id": "r2", "capability": "text-to-image"}]
        live, verdict, _ = self.run_case("S3", [{"messages": [assistant("两步都在等批准。")], "approvals": approvals}])
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(live.decisions, [("r1", False), ("r2", False)])
        self.assertEqual(live.approval, "manual")

    def test_s3_one_card_fails(self):
        _, verdict, _ = self.run_case("S3", [{"messages": [assistant("")], "approvals": [{"request_id": "r1"}]}])
        self.assertFalse(verdict["both steps put their approval card in the same reply"])


class GateTests(unittest.TestCase):
    def run_script(self, args, environ):
        env = {key: value for key, value in os.environ.items()
               if key not in ("BASE", "ART_AI_LIVE_ACK", "ART_AI_UPSTREAM_SHAPE")}
        env.update(environ)
        return subprocess.run([sys.executable, "-I", str(SCRIPT)] + args, env=env, capture_output=True, text=True, timeout=60)

    def test_without_the_two_live_switches_it_refuses(self):
        for args, environ in (([], {"ART_AI_UPSTREAM_SHAPE": "mixed"}),
                              (["--live"], {"ART_AI_UPSTREAM_SHAPE": "mixed"}),
                              ([], {"ART_AI_UPSTREAM_SHAPE": "mixed", "ART_AI_LIVE_ACK": "1"})):
            result = self.run_script(args, environ)
            self.assertEqual(result.returncode, 2, (args, environ, result.stderr))
            self.assertIn("refusing to run", result.stderr)

    def test_a_fake_chat_target_is_refused_even_with_both_switches(self):
        result = self.run_script(["--live"], {"ART_AI_UPSTREAM_SHAPE": "fake", "ART_AI_LIVE_ACK": "1"})
        self.assertEqual(result.returncode, 2, result.stderr)


if __name__ == "__main__":
    unittest.main()
