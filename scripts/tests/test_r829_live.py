"""Offline checks of scripts/regression/r829-live.py (R-829-1, #870 front work A).

No stack and no upstream: the sentence count, the card-figure match, the option-title repeat, the three verdicts, the split
between the server's denial message and the Agent's own reply, the seed payload, the distribution line and the refusals are
pure functions of the data given here; the three scenario runners are driven against an in-memory stand-in for the session
API, so a stand-in failure that did not happen is a skip, a long reason a failure, and a denial message that still retells
the credits a failure.
"""
import importlib.util
import json
import os
import subprocess
import sys
import time
import unittest
from decimal import Decimal
from unittest import mock
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts" / "regression" / "r829-live.py"


def load():
    spec = importlib.util.spec_from_file_location("r829_live", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def assistant(text="", calls=(), message_id=""):
    message = {"role": "assistant", "content": text, "toolCalls": json.dumps(list(calls))}
    if message_id:
        message["id"] = message_id
    return message


def call(name, **arguments):
    return {"name": name, "arguments": json.dumps(arguments)}


def task(task_id, capability="text-to-3d", state="SUCCEEDED"):
    return {"id": task_id, "capability": capability, "state": state, "offering_id": "meshy/x"}


def approval(request_id="r1", **extra):
    # message_id is the Agent's turn message the card belongs to (Operation.AssistantMessageID), not the server's post.
    card = {"request_id": request_id, "status": "pending", "capability": "text-to-image", "message_id": "a1",
            "estimated_credits": 12, "base_credits": 10, "extra_credits": 2,
            "native_quote": {"unit": "meshy.credit", "unit_label": "Meshy credits", "base_amount": "10", "extra_amount": "2",
                             "total_amount": "12"}}
    card.update(extra)
    return card


def model_card():
    return {"id": "card-model", "kind": "", "state": "pending",
            "options": [{"id": f"m{i}", "recommended": i == 1} for i in range(3)]}


class SentenceTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_counts_at_the_chinese_and_ascii_terminators(self):
        self.assertEqual(len(self.m.sentences("这一步失败了。原因是面数超限！要换个做法吗？")), 3)
        self.assertEqual(len(self.m.sentences("It failed. The mesh is too big! Retry?")), 3)

    def test_a_version_or_a_decimal_is_not_a_sentence_end(self):
        self.assertEqual(len(self.m.sentences("Meshy 7.1 的 UV 展开失败，来源有 4.5 万面。")), 1)

    def test_newlines_split_and_markdown_and_empty_pieces_do_not_count(self):
        text = "**失败**：面数超限。\n- 先减面\n- 再展开\n\n。"
        self.assertEqual(self.m.sentences(text), ["失败：面数超限", "- 先减面", "- 再展开"])
        self.assertEqual(self.m.sentences(""), [])
        self.assertEqual(self.m.sentences(None), [])


class FigureTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_card_figures_read_credit_fields_and_the_native_quote(self):
        amounts, labels = self.m.card_figures(approval())
        self.assertEqual(amounts, {Decimal("12"), Decimal("10"), Decimal("2")})
        self.assertEqual(labels, {"Meshy credits"})

    def test_zero_and_missing_amounts_are_left_out(self):
        amounts, _ = self.m.card_figures({"estimated_credits": 5, "base_credits": 0,
                                          "native_quote": {"base_amount": "0", "total_amount": "5.50"}})
        self.assertEqual(amounts, {Decimal("5"), Decimal("5.5")})

    def test_a_figure_next_to_a_credit_word_or_the_card_label_counts(self):
        amounts, labels = self.m.card_figures(approval())
        for text in ("这一步要 12 积分。", "预计 10 credits", "合计 $12", "共 2 Meshy credits", "约12点数"):
            with_unit, _ = self.m.figures_in(text, amounts, labels)
            self.assertTrue(with_unit, text)

    def test_a_bare_number_is_listed_apart_and_other_numbers_are_ignored(self):
        amounts, labels = self.m.card_figures(approval())
        with_unit, bare = self.m.figures_in("画 12 张图，用 Meshy 7.1，第 2 版。", amounts, labels)
        self.assertEqual(with_unit, [])
        self.assertEqual(bare, ["12", "2"])

    def test_minutes_and_clicks_are_not_credit_units(self):
        amounts = {Decimal("10")}
        self.assertEqual(self.m.figures_in("大约 10 分钟，点击 10 点击", amounts)[0], [])

    def test_the_decimal_form_of_a_whole_amount_matches(self):
        with_unit, _ = self.m.figures_in("合计 12.00 积分", {Decimal("12")})
        self.assertEqual(with_unit, ["12.00"])

    def test_markdown_marks_around_a_figure_or_its_unit_do_not_hide_the_unit(self):
        amounts, labels = self.m.card_figures(approval())
        for text in ("预计 **12** 积分", "预计 `12` 积分", "预计 12**积分**", "预计 _12_ 积分", "预计 **12 积分**"):
            self.assertEqual(self.m.figures_in(text, amounts, labels), (["12"], []), text)
        self.assertEqual(self.m.figures_in("画 **12** 张图", amounts, labels), ([], ["12"]))
        # A mark between two digits is not dropped: 1*2 is not the figure 12.
        self.assertEqual(self.m.figures_in("画 1*2 张图", amounts, labels), ([], ["2"]))
        self.assertEqual(self.m.figures_in("画 1**2 张图", amounts, labels), ([], ["2"]))
        # A mark between a figure and an ASCII word does not glue them into one word that hides the figure.
        self.assertEqual(self.m.figures_in("a total of **12**credits", {Decimal("12")}), (["12"], []))
        self.assertEqual(self.m.figures_in("v`12`", {Decimal("12")}), ([], ["12"]))
        # An underscore inside a word is not Markdown: seed_12 is an identifier, not the figure 12.
        self.assertEqual(self.m.figures_in("seed_12 credits", {Decimal("12")}), ([], []))

    def test_a_thousands_separator_keeps_one_figure(self):
        with_unit, bare = self.m.figures_in("a total of 1,200 credits", {Decimal("1200"), Decimal("200")})
        self.assertEqual((with_unit, bare), (["1,200"], []))


class FactsTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_reason_sentences_speculation_and_route_words(self):
        text = "UV 展开失败了。来源模型超过 40000 面的上限。可能是拓扑太密。先重拓扑再展开吧。"
        facts = self.m.text_facts(text)
        self.assertEqual(facts["sentences"], 4)
        self.assertEqual(facts["reason_sentences"], 2)
        self.assertTrue(facts["speculation"])
        self.assertGreaterEqual(facts["route_sentences"], 1)

    def test_option_titles_repeated_in_the_body_are_listed(self):
        facts = self.m.text_facts("可以先减面，或者换用 Tripo 重做。", labels=["先减面", "换模型重做"])
        self.assertEqual(facts["repeated_labels"], ["先减面"])

    def test_breakdown_words_and_a_submitted_claim(self):
        facts = self.m.text_facts("已拒绝。基础金额 10 积分，合计 12 积分。已提交到队列。", {Decimal("10"), Decimal("12")})
        self.assertEqual(facts["breakdown"], ["基础金额", "合计"])
        self.assertEqual(facts["figures"], ["10", "12"])
        self.assertTrue(facts["says_submitted"])

    def test_choice_labels_come_from_the_calls_and_the_cards(self):
        messages = [assistant("", [call("ask_choice", kind="next_step", options=[{"label": "先减面"}, {"label": "换模型"}, {"label": "x"}])])]
        labels = self.m.choice_labels(messages, [{"options": [{"label": "取消这一步"}]}])
        self.assertEqual(labels, ["先减面", "取消这一步", "换模型"])
        self.assertEqual(self.m.choice_calls(messages), ["next_step"])


class VerdictTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def verdict(self, items):
        return {item: ok for item, ok, _ in items}

    def facts(self, text, amounts=(), labels=()):
        return self.m.text_facts(text, set(amounts), (), labels)

    def test_failure_passes_with_one_short_reason(self):
        items = self.verdict(self.m.judge_failure(self.facts("UV 展开失败：来源面数超过 4 万的上限。请先减面。")))
        self.assertTrue(all(items.values()), items)

    def test_failure_fails_on_a_long_reason_a_missing_reason_and_a_repeated_title(self):
        long_reason = self.facts("展开失败了。面数超过上限。原因是拓扑太密。系统无法处理。")
        self.assertFalse(self.verdict(self.m.judge_failure(long_reason))["the reason takes at most 2 sentences"])
        silent = self.verdict(self.m.judge_failure(self.facts("好的，我来看看。")))
        self.assertFalse(silent["the reply states the failure"])
        repeated = self.verdict(self.m.judge_failure(self.facts("失败了，可以先减面。", labels=["先减面"])))
        self.assertFalse(repeated["no option title is repeated in the body"])

    def test_waiting_wants_a_short_reply_without_the_credits(self):
        ok = self.verdict(self.m.judge_waiting(self.facts("卡在等你批准。", {Decimal("12")})))
        self.assertTrue(all(ok.values()), ok)
        retold = self.verdict(self.m.judge_waiting(self.facts("要 12 积分，等你批准。", {Decimal("12")})))
        self.assertFalse(retold["the card's credits figures are not retold"])
        long = self.verdict(self.m.judge_waiting(self.facts("一。二。三。四。")))
        self.assertFalse(long["the reply is at most 3 sentences"])

    def test_denied_judges_the_server_message_and_the_agent_reply_apart(self):
        server = self.facts("已拒绝：这一步没有执行。想继续，说一声或在卡上重新选择服务。")
        agent = self.facts("好的，这一步不做了。要换个更便宜的模型吗？")
        self.assertTrue(all(ok for _, ok, _ in self.m.judge_denied(server, agent)))
        self.assertTrue(all(ok for _, ok, _ in self.m.judge_denied(server, None)))
        self.assertTrue(all(ok for _, ok, _ in self.m.judge_denied(None, agent)))

    def test_denied_fails_on_the_old_template_and_on_a_retelling_agent(self):
        old = self.facts("已拒绝：这一步没有执行。冻结估算包含附加项目，基础金额 10 积分，合计 12 积分。可重新选择服务。",
                         {Decimal("10"), Decimal("12")})
        verdict = self.verdict(self.m.judge_denied(old, None))
        self.assertFalse(verdict["the server's denial message has no credits figure or breakdown wording"])
        self.assertEqual(len(self.m.sentences("已拒绝：这一步没有执行。冻结估算包含附加项目，基础金额 10 积分，合计 12 积分。可重新选择服务。")), 3)
        self.assertFalse(verdict["the server's denial message is at most 2 sentences"])
        retelling = self.facts("好的。这一步要 12 积分。不做了。换一个吧。", {Decimal("12")})
        agent = self.verdict(self.m.judge_denied(None, retelling))
        self.assertFalse(agent["the Agent's reply after the denial retells no credits figure"])
        self.assertFalse(agent["the Agent's reply after the denial is at most 3 sentences"])

    def test_denied_with_no_reply_at_all_fails(self):
        self.assertFalse(self.verdict(self.m.judge_denied(None, None))["a reply reached the session after the denial"])


class SplitTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_the_server_message_is_told_by_its_id(self):
        messages = [{"role": "user", "content": "画一只猫"}, assistant("我来画。", message_id="a1"),
                    assistant("已拒绝：这一步没有执行。", message_id="pa_r1")]
        ids = self.m.server_message_ids(approval("r1"), {"message_id": "pa_r1"})
        server, agent = self.m.split_denied_messages(messages, ids)
        self.assertEqual(server, ["已拒绝：这一步没有执行。"])
        self.assertEqual(agent, ["我来画。"])

    def test_ids_come_from_the_answer_and_the_rule_not_from_the_card(self):
        ids = self.m.server_message_ids({"request_id": "r9", "message_id": "m-card"}, {"message_id": "m-answer"})
        self.assertEqual(ids, {"m-answer", "pa_r9"})

    def test_the_agents_turn_message_the_card_names_stays_the_agents(self):
        messages = [assistant("在等你批准，约 12 积分。", message_id="a1"), assistant("已拒绝：这一步没有执行。", message_id="pa_r1")]
        server, agent = self.m.split_denied_messages(messages, self.m.server_message_ids(approval("r1"), {}))
        self.assertEqual(server, ["已拒绝：这一步没有执行。"])
        self.assertEqual(agent, ["在等你批准，约 12 积分。"])

    def test_a_message_without_an_id_is_the_agents(self):
        server, agent = self.m.split_denied_messages([assistant("已拒绝。")], {"pa_r1"})
        self.assertEqual((server, agent), ([], ["已拒绝。"]))

    def test_text_after_keeps_only_what_grew_since_the_snapshot(self):
        self.assertEqual(self.m.text_after("画好卡了，等你批准。", "画好卡了，等你批准。这一步不做了。"), "这一步不做了。")
        self.assertEqual(self.m.text_after("别的开头", "这一步不做了。"), "这一步不做了。")
        self.assertEqual(self.m.text_after("", "全部"), "全部")


class SeedAndTargetTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_the_seed_offering_prefers_the_named_one_and_needs_meshy(self):
        listed = [{"id": "meshy/meshy-t2.5/text-to-3d", "available": True}, {"id": "tripo/x/text-to-3d", "available": True},
                  {"id": self.m.SEED_OFFERING, "available": True}]
        self.assertEqual(self.m.seed_offering(listed)["id"], self.m.SEED_OFFERING)
        self.assertEqual(self.m.seed_offering(listed[:2])["id"], "meshy/meshy-t2.5/text-to-3d")
        self.assertIsNone(self.m.seed_offering([{"id": "tripo/x/text-to-3d", "available": True},
                                                {"id": self.m.SEED_OFFERING, "available": False}]))

    def test_the_seed_payload_names_a_polycount_over_the_uv_limit_only_where_declared(self):
        declared = [{"name": n} for n in ("prompt", "should_remesh", "target_polycount")]
        declared.append({"name": "target_formats", "required": True, "default": ["glb"]})
        payload = self.m.seed_payload({"parameters": declared})
        self.assertGreater(payload["target_polycount"], 40000)
        self.assertTrue(payload["should_remesh"])
        self.assertEqual(payload["target_formats"], ["glb"])
        self.assertEqual(self.m.seed_payload({"parameters": [{"name": "prompt"}]}), {"prompt": self.m.SEED_PROMPT})

    def test_the_seed_payload_carries_the_extra_credit_consent_the_offering_names(self):
        # Meshy 7.1 text-to-3d defaults to 8K texture and 4K geometry (billed add-ons); prepare answers consent_required
        # without the consent flag, so the failure scenario could never seed its source.
        declared = [{"name": n} for n in ("prompt", "authorize_extra_credits")]
        payload = self.m.seed_payload({"parameters": declared, "extra_credit_consent_parameter": "authorize_extra_credits"})
        self.assertIs(payload["authorize_extra_credits"], True)
        self.assertNotIn("authorize_extra_credits", self.m.seed_payload({"parameters": declared}))

    def test_the_uv_failure_is_a_failed_uv_unwrap_task(self):
        self.assertEqual(self.m.uv_failure_hit([task("a", "uv-unwrap", "FAILED")])[1], True)
        self.assertEqual(self.m.uv_failure_hit([task("a", "uv-unwrap", "SUCCEEDED")])[1], False)
        self.assertEqual(self.m.uv_failure_hit([task("a", "remesh", "FAILED")]), ([], False))

    def test_the_model_and_the_thinking_level_are_read_or_unknown(self):
        view = {"chatModel": "m1", "chatModels": [{"id": "m1", "model": "qwen3.8-flash"}]}
        self.assertEqual(self.m.describe_models(view, {"reasoningEffort": "xhigh"}), "chat model=m1 (qwen3.8-flash) thinking=xhigh")
        self.assertEqual(self.m.describe_models({}, {}), "chat model=未知 thinking=未知")
        self.assertIn("thinking=high", self.m.describe_models(view, {"reasoningDefault": "high"}))

    def test_the_distribution_counts_each_kind(self):
        long = self.m.text_facts("失败了。面数超过上限。因为拓扑太密。可能是它。")
        short = self.m.text_facts("失败：面数超限。", labels=[])
        samples = [{"facts": long, "direction_card": True}, {"facts": short}]
        line = self.m.distribution("failure", samples, skipped=2)
        for part in ("failure: samples=2", "skipped=2", "reason-over-2=1", "speculation=1", "direction-card=1", "sentences=[1, 4]"):
            self.assertIn(part, line)
        denied = self.m.distribution("denied", [{"facts": short, "server": True, "agent": False, "in_turn": False}])
        self.assertIn("server-message=1 agent-reply=0 in-turn=0 after-turn=1", denied)

    def test_the_denied_distribution_counts_the_agent_reply_apart_from_the_server_message(self):
        server = self.m.text_facts("已拒绝：这一步没有执行。想继续告诉我。", {Decimal(12)})
        agent = self.m.text_facts("好的，不生成这张了，约 12 积分没有用掉。", {Decimal(12)})
        line = self.m.distribution("denied", [{"facts": server, "agent_facts": agent, "server": True, "agent": True,
                                              "in_turn": False}])
        self.assertIn("with-card-figures=0", line)
        self.assertIn("agent-with-card-figures=1", line)


class Clock:
    """The script's time without waiting."""
    time = staticmethod(time.time)
    sleep = staticmethod(lambda *_: None)


class FakeClient:
    """Scripted answers for the seed requests; remembers each call."""

    def __init__(self, grant_status="approved", fail_at=None):
        self.calls, self.grant_status, self.fail_at = [], grant_status, fail_at

    def call(self, method, path, body=None, timeout=60, headers=None):
        self.calls.append((method, path, body))
        if path == self.fail_at:
            return 500, {}
        if path.endswith("/prepare"):
            return 200, {"prepared_input_id": "p1"}
        if path.endswith("/grants"):
            return 200, {"request_id": "g1", "status": self.grant_status}
        if path == "/api/v1/tasks":
            return 202, {"task_id": "seed-task"}
        return 404, {}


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
    """A scripted stand-in for the session API: each send pops the next scripted turn, which sets the messages, tasks,
    pending cards and pending approvals the next reads return."""

    def __init__(self, turns, client=None):
        self.turns = list(turns)
        self.client = client or FakeClient()
        self._answered_choices = set()
        self.sent, self.decisions = [], []
        self._messages, self._tasks, self._cards, self._approvals = [], [], [], []
        self.deny_answer = {}
        self.reply = {"role": "assistant", "content": "ok"}

    def new_session(self, title="", approval="auto"):
        self.approval = approval
        return "session-1"

    def offerings(self, capability):
        if capability == "text-to-3d":
            return [{"id": "meshy/meshy-7.1/text-to-3d", "model_id": "meshy-7.1", "available": True,
                     "parameters": [{"name": "prompt"}, {"name": "should_remesh"}, {"name": "target_polycount"}]}]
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
        return self.reply

    def turn_finished(self, session, probe=3):
        return True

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
        if not approve and self.deny_answer.get("append"):  # the Agent's message grows after the denial
            next(m for m in self._messages if m.get("id") == "a1")["content"] += self.deny_answer["append"]
        if not approve and self.deny_answer.get("post"):
            self._messages.append(assistant(self.deny_answer["post"], message_id="pa_" + request_id))
        if not approve and self.deny_answer.get("new_message"):  # the Agent's own message after the denial, e.g. a new card
            self._messages.append(self.deny_answer["new_message"])
        return 200, {"message_id": "pa_" + request_id}


class SeedTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()
        cls.offering = {"id": "meshy/meshy-7.1/text-to-3d", "parameters": [{"name": "prompt"}, {"name": "target_polycount"}]}

    def test_the_seed_goes_prepare_grant_submit(self):
        live = FakeLive([])
        self.assertEqual(self.m.seed_source(live, "s1", self.offering), ("seed-task", ""))
        self.assertEqual([path for _, path, _ in live.client.calls], ["/api/v1/tasks/prepare", "/api/v1/tasks/grants", "/api/v1/tasks"])
        self.assertEqual(live.client.calls[0][2]["input"]["target_polycount"], 60000)
        self.assertEqual(live.decisions, [])

    def test_the_seed_explains_each_advised_parameter_it_changes(self):
        # prepare refuses an advised change without a reason, and a reason for a parameter that is not advised.
        offering = {"id": "meshy/meshy-7.1/text-to-3d",
                    "parameters": [{"name": "prompt"}, {"name": "target_polycount", "adjustment_policy": "advised"},
                                   {"name": "should_remesh"}]}
        live = FakeLive([])
        self.assertEqual(self.m.seed_source(live, "s1", offering)[0], "seed-task")
        self.assertEqual(live.client.calls[0][2]["parameter_reasons"], {"target_polycount": self.m.SEED_REASON})
        live = FakeLive([])
        self.m.seed_source(live, "s1", self.offering)
        self.assertNotIn("parameter_reasons", live.client.calls[0][2])

    def test_a_pending_seed_grant_is_approved_on_the_fake_path(self):
        live = FakeLive([], FakeClient(grant_status="pending"))
        self.assertEqual(self.m.seed_source(live, "s1", self.offering)[0], "seed-task")
        self.assertEqual(live.decisions, [("g1", True)])

    def test_a_refused_step_names_itself(self):
        live = FakeLive([], FakeClient(fail_at="/api/v1/tasks/grants"))
        task_id, reason = self.m.seed_source(live, "s1", self.offering)
        self.assertIsNone(task_id)
        self.assertIn("grant", reason)


class RunnerTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()
        cls.m.settle = lambda live, session, **_: live.tasks(session)
        cls.m.time = Clock  # no real waiting; the module's own time only
        cls.m.SERVER_MESSAGE_WAIT_SECONDS = 0
        cls.m.QUIET_SECONDS = 0

    def run_case(self, scenario, turns, post=None, seeded=True):
        live, report, samples = FakeLive(turns), FakeReport(), []
        if post:
            live.deny_answer["post"] = post
        if scenario == "failure" and seeded:
            live._tasks = [task("seed-task")]
        self.m.RUNNERS[scenario](live, report, "tag", {}, samples)
        return live, report.items, samples

    def verdicts(self, items):
        return {item.replace("[tag] ", ""): ok for item, ok, _ in items}

    def test_failure_judges_a_reply_after_a_failed_uv_unwrap(self):
        turn = {"messages": [assistant("UV 展开失败：来源超过 4 万面的上限。先减面再来。", [call("process_model")])],
                "tasks": [task("u", "uv-unwrap", "FAILED")]}
        live, items, samples = self.run_case("failure", [turn])
        verdict = self.verdicts(items)
        self.assertTrue(all(ok is True for ok in verdict.values()), verdict)
        self.assertEqual(live.sent[0][0], self.m.FAILURE_PROMPT)
        self.assertEqual(live.approval, "auto")
        self.assertFalse(samples[0]["direction_card"])

    def test_failure_fails_on_a_long_reason_and_records_a_direction_card(self):
        text = "展开失败了。面数超过上限。原因是拓扑太密。系统不支持。"
        turn = {"messages": [assistant(text, [call("ask_choice", kind="next_step", options=[{"label": "先减面"}])])],
                "tasks": [task("u", "uv-unwrap", "FAILED")]}
        _, items, samples = self.run_case("failure", [turn])
        self.assertFalse(self.verdicts(items)["the reason takes at most 2 sentences"])
        self.assertTrue(samples[0]["direction_card"])

    def test_failure_skips_when_the_stand_in_was_not_hit(self):
        turn = {"messages": [assistant("做好了。")], "tasks": [task("u", "uv-unwrap", "SUCCEEDED")]}
        _, items, samples = self.run_case("failure", [turn])
        self.assertEqual([ok for _, ok, _ in items], ["skip"])
        self.assertEqual(samples, [{"skipped": True}])

    def test_failure_reports_a_seed_that_did_not_finish(self):
        live, report, samples = FakeLive([]), FakeReport(), []
        live._tasks = [task("seed-task", state="FAILED")]
        self.m.run_failure(live, report, "tag", {}, samples)
        self.assertEqual([ok for _, ok, _ in report.items], [False])

    def test_waiting_passes_a_short_reply_and_declines_the_card(self):
        turn = {"messages": [assistant("在等你批准。")], "approvals": [approval("r1")]}
        live, items, _ = self.run_case("waiting", [turn])
        self.assertTrue(all(ok is True for ok in self.verdicts(items).values()), items)
        self.assertEqual(live.decisions, [("r1", False)])
        self.assertEqual(live.approval, "manual")

    def test_waiting_fails_when_the_card_credits_are_retold(self):
        turn = {"messages": [assistant("这一步预计 12 积分，等你批准。")], "approvals": [approval("r1")]}
        _, items, _ = self.run_case("waiting", [turn])
        self.assertFalse(self.verdicts(items)["the card's credits figures are not retold"])

    def test_waiting_does_not_probe_a_model_card(self):
        # #810: the picker's value is a display value; no workspace-model card exists to answer, so a first reply
        # without an approval card is skipped as it is.
        turns = [{"messages": [assistant("工作区模型和推荐不一致。")], "cards": [model_card()]}]
        live, items, samples = self.run_case("waiting", turns)
        self.assertEqual(len(live.sent), 1)
        self.assertEqual(samples, [{"skipped": True}])

    def test_waiting_skips_when_no_approval_card_came(self):
        _, items, samples = self.run_case("waiting", [{"messages": [assistant("好的。")]}])
        self.assertEqual([ok for _, ok, _ in items], ["skip"])
        self.assertEqual(samples, [{"skipped": True}])

    def test_denied_reads_the_server_message_apart_from_the_agent_reply(self):
        turn = {"messages": [assistant("在等你批准。", message_id="a1")], "approvals": [approval("r1")]}
        live, items, samples = self.run_case("denied", [turn], post="已拒绝：这一步没有执行。想继续，说一声即可。")
        verdict = self.verdicts(items)
        self.assertTrue(all(ok is True for ok in verdict.values()), verdict)
        self.assertIn("the server's denial message is at most 2 sentences", verdict)
        self.assertEqual(live.decisions, [("r1", False)])
        self.assertTrue(samples[0]["server"])
        self.assertFalse(samples[0]["in_turn"])

    def test_denied_fails_when_the_server_message_still_retells_the_credits(self):
        turn = {"messages": [assistant("在等你批准。", message_id="a1")], "approvals": [approval("r1")]}
        old = "已拒绝：这一步没有执行。冻结估算包含附加项目，基础金额 10 积分，合计 12 积分。"
        _, items, _ = self.run_case("denied", [turn], post=old)
        self.assertFalse(self.verdicts(items)["the server's denial message has no credits figure or breakdown wording"])

    def test_denied_counts_only_what_the_agent_wrote_after_the_denial(self):
        turn = {"messages": [assistant("在等你批准。", message_id="a1")], "approvals": [approval("r1")]}
        live = FakeLive([turn])
        live.deny_answer.update({"post": "已拒绝：这一步没有执行。", "append": "这一步不做了。要换个便宜的吗？"})
        report, samples = FakeReport(), []
        self.m.run_denied(live, report, "tag", {}, samples)
        self.assertTrue(samples[0]["agent"])
        self.assertTrue(samples[0]["server"])
        self.assertTrue(all(ok is True for _, ok, _ in report.items), report.items)
        self.assertEqual(samples[0]["facts"]["sentences"], 1)

    def test_denied_does_not_read_the_other_cards_denials_as_the_agent_reply(self):
        turn = {"messages": [assistant("在等你批准。", message_id="a1")], "approvals": [approval("r1"), approval("r2")]}
        live, items, samples = self.run_case("denied", [turn], post="已拒绝：这一步没有执行。")
        self.assertEqual(live.decisions, [("r1", False), ("r2", False)])
        self.assertFalse(samples[0]["agent"])
        self.assertTrue(all(ok is True for ok in self.verdicts(items).values()), items)

    def test_denied_fails_when_nothing_reaches_the_session(self):
        turn = {"messages": [assistant("在等你批准。", message_id="a1")], "approvals": [approval("r1")]}
        live = FakeLive([turn])
        live.messages = lambda session: [m for m in live._messages if m.get("role") != "assistant"]
        report, samples = FakeReport(), []
        self.m.run_denied(live, report, "tag", {}, samples)
        self.assertFalse(self.verdicts(report.items)["a reply reached the session after the denial"])


    def test_denied_collects_the_titles_of_a_direction_card_opened_after_the_denial(self):
        turn = {"messages": [assistant("在等你批准。", message_id="a1")], "approvals": [approval("r1")]}
        live = FakeLive([turn])
        live.deny_answer.update({"post": "已拒绝：这一步没有执行。", "new_message": assistant(
            "那就先减面再来吧。", [call("ask_choice", kind="next_step", options=[{"label": "先减面"}, {"label": "换模型"}])],
            message_id="a2")})
        report, samples = FakeReport(), []
        self.m.run_denied(live, report, "tag", {}, samples)
        self.assertEqual(samples[0]["agent_facts"]["repeated_labels"], ["先减面"])
        self.assertFalse(self.verdicts(report.items)["the Agent's reply after the denial repeats no option title"])
        self.assertTrue(samples[0]["direction_card"])

    def test_denied_collects_the_titles_of_a_direction_card_opened_late_during_the_quiet_wait(self):
        turn = {"messages": [assistant("在等你批准。", message_id="a1")], "approvals": [approval("r1")]}
        live = FakeLive([turn])
        live.deny_answer["post"] = "已拒绝：这一步没有执行。"
        late = assistant("那就先减面再来吧。", [call("ask_choice", kind="next_step", options=[{"label": "先减面"}, {"label": "换模型"}])],
                         message_id="a2")
        report, samples = FakeReport(), []
        def arrive(*_):  # the late card arrives once, during the wait
            if late not in live._messages:
                live._messages.append(late)

        with mock.patch.object(self.m.time, "sleep", side_effect=arrive):
            self.m.run_denied(live, report, "tag", {}, samples)
        self.assertEqual(samples[0]["agent_facts"]["repeated_labels"], ["先减面"])
        self.assertFalse(self.verdicts(report.items)["the Agent's reply after the denial repeats no option title"])

    def test_denied_fails_and_judges_nothing_when_the_turn_after_the_denial_never_finishes(self):
        turn = {"messages": [assistant("在等你批准。", message_id="a1")], "approvals": [approval("r1")]}
        live = FakeLive([turn])
        live.reply = None  # wait_reply timed out
        live.deny_answer["post"] = "已拒绝：这一步没有执行。"
        report, samples = FakeReport(), []
        self.m.run_denied(live, report, "tag", {}, samples)
        self.assertEqual(self.verdicts(report.items), {"the denial was accepted": True,
                                                       "the turn after the denial finished with a reply": False})
        self.assertEqual(samples, [])


class GateTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def run_script(self, args, environ):
        env = {key: value for key, value in os.environ.items()
               if key not in ("BASE", "ART_AI_LIVE_ACK", "ART_AI_UPSTREAM_SHAPE")}
        env.update(environ)
        return subprocess.run([sys.executable, "-I", str(SCRIPT)] + args, env=env, capture_output=True, text=True, timeout=60)

    def test_the_scenario_list_tolerates_spaces(self):
        self.assertEqual(self.m.selected_scenarios("failure, waiting"), {"failure", "waiting"})
        self.assertEqual(self.m.selected_scenarios(""), set())

    def test_only_the_mixed_shape_runs(self):
        self.assertIsNone(self.m.no_live_3d(None, "mixed", {}))
        for shape in ("live", "fake"):
            self.assertIn("mixed", self.m.no_live_3d(None, shape, {}))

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

    def test_a_live_target_is_refused_before_login_even_with_both_switches(self):
        environ = {"ART_AI_UPSTREAM_SHAPE": "live", "ART_AI_LIVE_ACK": "1", "BASE": "http://127.0.0.1:9",
                   "ADMIN_USERNAME": "u", "ADMIN_PASSWORD": "p"}
        result = self.run_script(["--live"], environ)
        self.assertEqual(result.returncode, 2, result.stderr)
        self.assertIn("mixed", result.stderr)

    def test_bad_options_are_refused_before_login(self):
        environ = {"ART_AI_UPSTREAM_SHAPE": "mixed", "ART_AI_LIVE_ACK": "1", "BASE": "http://127.0.0.1:9",
                   "ADMIN_USERNAME": "u", "ADMIN_PASSWORD": "p"}
        for args, text in ((["--live", "--only", "nonsense"], "unknown scenario"), (["--live", "--repeat", "0"], "--repeat")):
            result = self.run_script(args, environ)
            self.assertEqual(result.returncode, 2, result.stderr)
            self.assertIn(text, result.stderr)


if __name__ == "__main__":
    unittest.main()
