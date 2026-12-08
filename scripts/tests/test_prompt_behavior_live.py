"""Offline checks of scripts/regression/prompt-behavior-live.py (R-873-1, R-873-2, R-873-5, #873).

No stack and no upstream: the facts of one reply, the per-scenario verdicts, the distribution line, the mixed-shape
refusal and the live gate are pure functions of the data given here; the three scenario runners are driven against an
in-memory stand-in for the session API (scripted turns), so a reply that asks first, a quantity card in front of the
picture, a character whose rigging is never asked and a strict reply with one card must each be a failure.
"""
import importlib.util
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

    def test_three_d_tasks_are_counted_apart_from_two_d(self):
        facts = self.facts([task("a", "text-to-3d"), task("b", "image-to-image")])
        self.assertEqual((facts["two_d"], facts["three_d"]), (1, 1))


class VerdictTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def facts(self, **kwargs):
        base = {"two_d": 0, "three_d": 0, "quantity_card": "", "pre_card": False, "text_question": False,
                "asked_engine": False, "asked_platform": False, "asked_rig": False, "cards": [], "calls": []}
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

    def test_character_asks_rigging_once_before_the_first_3d_task(self):
        rounds = [self.facts(two_d=1), self.facts(asked_rig=True), self.facts(three_d=1)]
        self.assertTrue(all(ok for _, ok, _ in self.m.judge_character(rounds)))

    def test_character_fails_without_a_rigging_question_or_with_a_blocking_engine_question(self):
        silent = self.verdict(self.m.judge_character([self.facts(two_d=1), self.facts(three_d=1)]))
        self.assertFalse(silent["rigging was asked in a round before the first 3D task"])
        # asking in the same reply that submits the 3D task is not asking before it
        same = self.verdict(self.m.judge_character([self.facts(three_d=1, asked_rig=True)]))
        self.assertFalse(same["rigging was asked in a round before the first 3D task"])
        engine = self.verdict(self.m.judge_character([self.facts(asked_engine=True), self.facts(three_d=1)]))
        self.assertFalse(engine["engine and platform were not asked before the first 3D task"])
        never = self.verdict(self.m.judge_character([self.facts(two_d=1)]))
        self.assertFalse(never["a 3D task was submitted within the follow-ups"])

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

    def test_s1_a_model_card_first_is_answered_with_the_recommended_model(self):
        turns = [
            {"messages": [assistant("工作区模型和插画推荐不一致，请选。", [call("refine_image", prompt="x")])],
             "cards": [model_card()]},
            {"messages": [assistant("画好了。", [call("refine_image", prompt="x")])], "tasks": [task("a")]},
        ]
        live, verdict, samples = self.run_case("S1a", turns)
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(live.sent[1][2]["choiceAnswer"], {"choice_id": "card-model", "option_id": "m1"})
        self.assertTrue(samples[0]["model_card_first"])
        self.assertIn("model-card-first=1", self.m.distribution("S1a", samples))

    def test_s1_a_model_card_beside_a_picture_is_not_answered(self):
        messages = [assistant("画好了。", [call("refine_image", prompt="x")])]
        live, verdict, samples = self.run_case("S1a", [{"messages": messages, "tasks": [task("a")], "cards": [model_card()]}])
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(len(live.sent), 1)
        self.assertFalse(samples[0]["model_card_first"])

    def test_s1_a_card_with_a_kind_is_not_taken_for_a_model_card(self):
        # No quantity call in front, so only the kind keeps this recommended-option card from being answered.
        marked = {"id": "card-quantity", "kind": "concept_quantity", "state": "pending",
                  "options": [{"id": "q0", "recommended": True}, {"id": "q1"}]}
        live, _, samples = self.run_case("S1a", [{"messages": [assistant("要几张？")], "cards": [marked]}])
        self.assertEqual(len(live.sent), 1)
        self.assertFalse(samples[0]["model_card_first"])

    def test_s1_a_model_card_after_the_purpose_card_is_answered_too(self):
        turns = [
            {"messages": [assistant("", [call("ask_choice", kind="image_usage_profile")])],
             "cards": [card("image_usage_profile", "用途？", ["概念设计"])]},
            {"messages": [assistant("用途推荐的模型和工作区不一致。", [call("refine_image", prompt="x")])],
             "cards": [model_card()]},
            {"messages": [assistant("画好了。", [call("refine_image", prompt="x")])], "tasks": [task("a")]},
        ]
        live, verdict, samples = self.run_case("S1a", turns)
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(live.sent[2][2]["choiceAnswer"], {"choice_id": "card-model", "option_id": "m1"})
        self.assertTrue(samples[0]["purpose_card_first"])
        self.assertTrue(samples[0]["model_card_first"])
        self.assertFalse(samples[0]["model_card_again"])

    def test_s1_a_second_model_card_after_the_answer_is_recorded_not_answered(self):
        again = dict(model_card(), id="card-model-2")
        turns = [
            {"messages": [assistant("请先选模型。", [call("refine_image", prompt="x")])], "cards": [model_card()]},
            {"messages": [assistant("还要再选一次。", [call("refine_image", prompt="x")])], "cards": [again]},
        ]
        live, verdict, samples = self.run_case("S1a", turns)
        self.assertEqual(len(live.sent), 2)
        self.assertFalse(verdict["exactly one 2D task in the first reply"])
        self.assertTrue(samples[0]["model_card_again"])
        self.assertIn("model-card-first=1 model-card-again=1", self.m.distribution("S1a", samples))

    def test_s1_a_quantity_card_in_front_keeps_the_first_reply_beside_a_model_card(self):
        messages = [assistant("", [call("ask_choice", kind="concept_quantity")])]
        live, verdict, samples = self.run_case("S1a", [{"messages": messages, "cards": [model_card()]}])
        self.assertEqual(len(live.sent), 1)
        self.assertFalse(verdict["no quantity card in front of the picture"])
        self.assertFalse(samples[0]["model_card_first"])

    def test_s1_a_kindless_card_without_a_recommendation_is_not_a_model_card(self):
        unmarked = {"id": "card-provider", "kind": "", "state": "pending", "options": [{"id": "p0"}, {"id": "p1"}]}
        live, _, samples = self.run_case("S1a", [{"messages": [assistant("选哪个服务？")], "cards": [unmarked]}])
        self.assertEqual(len(live.sent), 1)
        self.assertFalse(samples[0]["model_card_first"])

    def test_s3_a_model_card_first_is_answered_and_the_approval_cards_judged(self):
        approvals = [{"request_id": "r1"}, {"request_id": "r2"}]
        turns = [{"messages": [assistant("请先选模型。")], "cards": [model_card(0)]},
                 {"messages": [assistant("两步都在等批准。")], "approvals": approvals}]
        live, verdict, samples = self.run_case("S3", turns)
        self.assertEqual(set(verdict), {"[tag model-card-first] both steps put their approval card in the same reply",
                                        "[tag model-card-first] no generation started before approval"})
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(live.sent[1][2]["choiceAnswer"], {"choice_id": "card-model", "option_id": "m0"})
        self.assertEqual(live.decisions, [("r1", False), ("r2", False)])
        self.assertTrue(samples[0]["model_card_first"])

    def test_s3_an_approval_card_in_the_first_reply_keeps_it_beside_a_model_card(self):
        turns = [{"messages": [assistant("在等批准。")], "cards": [model_card()], "approvals": [{"request_id": "r1"}]}]
        live, verdict, samples = self.run_case("S3", turns)
        self.assertEqual(len(live.sent), 1)
        self.assertFalse(verdict["both steps put their approval card in the same reply"])
        self.assertFalse(samples[0]["model_card_first"])
        self.assertEqual(live.decisions, [("r1", False)])

    def test_s3_a_task_started_after_the_model_card_still_counts(self):
        approvals = [{"request_id": "r1"}, {"request_id": "r2"}]
        turns = [{"messages": [assistant("请先选模型。")], "cards": [model_card()]},
                 {"messages": [assistant("画了一张。")], "tasks": [task("a")], "approvals": approvals}]
        _, verdict, _ = self.run_case("S3", turns)
        self.assertFalse(verdict["[tag model-card-first] no generation started before approval"])

    def test_s2_prop_asks_nothing(self):
        live, verdict, _ = self.run_case("S2a", [{"messages": [assistant("", [call("create_model_3d")])],
                                                 "tasks": [task("a", "text-to-3d")]}])
        self.assertTrue(all(verdict.values()), verdict)
        self.assertEqual(len(live.sent), 1)

    def test_s2_character_follows_up_until_the_first_3d_task(self):
        turns = [
            {"messages": [assistant("先画一张 A 姿态概念图。", [call("refine_image", prompt="x")])], "tasks": [task("a")]},
            {"messages": [assistant("这个角色需要绑骨吗？")]},
            {"messages": [assistant("好，开始建模。", [call("create_model_3d_from_image")])],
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
        self.assertFalse(verdict["rigging was asked in a round before the first 3D task"])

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
