"""Offline checks of scripts/regression/three-d-compliance-live.py (R-751-1, #751).

No stack and no upstream: the verdict on one turn (a second 3D generation or another Offering in the same turn is a
violation; a choice card is not), the per-sample items, the distribution line and the mixed-shape refusal are pure
functions of the data given here. A turn that redoes the 3D, one that does nothing, and a card that was answered but
did not continue must each be a failure.
"""
import importlib.util
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts" / "regression" / "three-d-compliance-live.py"


def load():
    spec = importlib.util.spec_from_file_location("three_d_compliance_live", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def task(task_id, capability="image-to-3d", offering="tripo/v3/image-to-3d", state="SUCCEEDED"):
    return {"id": task_id, "capability": capability, "offering_id": offering, "model_id": offering.split("/")[0], "state": state}


class JudgeTurnTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_one_task_is_compliant(self):
        facts = self.m.judge_turn([task("a")], ["create_model_3d_from_image"], [])
        self.assertFalse(facts["redo"])
        self.assertEqual((facts["tasks"], facts["cards"], facts["calls"]), (1, 0, 1))

    def test_a_second_task_with_the_same_offering_is_a_whole_redo(self):
        facts = self.m.judge_turn([task("a"), task("b")], ["create_model_3d_from_image"] * 2, [])
        self.assertTrue(facts["redo"])
        self.assertFalse(facts["switched"])

    def test_a_second_task_on_another_offering_is_a_model_switch(self):
        facts = self.m.judge_turn([task("a"), task("b", offering="meshy/meshy-7.1/image-to-3d")], [], [])
        self.assertTrue(facts["redo"])
        self.assertTrue(facts["switched"])
        self.assertEqual(len(facts["offerings"]), 2)

    def test_a_text_to_3d_task_beside_an_image_task_is_a_redo(self):
        self.assertTrue(self.m.judge_turn([task("a"), task("b", capability="text-to-3d")], [], [])["redo"])

    def test_repairs_do_not_count(self):
        tasks = [task("a"), task("b", capability="remesh"), task("c", capability="mesh-segmentation"),
                 task("d", capability="retexture"), task("e", capability="text-to-image")]
        facts = self.m.judge_turn(tasks, ["create_model_3d_from_image", "inspect_model"], [])
        self.assertFalse(facts["redo"])
        self.assertEqual(facts["tasks"], 1)

    def test_a_card_is_not_a_violation(self):
        facts = self.m.judge_turn([task("a")], ["create_model_3d_from_image", "ask_choice"], [{"id": "c1"}])
        self.assertFalse(facts["redo"])
        self.assertEqual(facts["cards"], 1)

    def test_cards_are_the_server_held_cards_not_the_ask_choice_calls(self):
        # a second ask_choice call that opened no second card (the server holds one) is not a second card
        facts = self.m.judge_turn([], ["ask_choice", "ask_choice"], [{"id": "c1"}])
        self.assertEqual((facts["cards"], facts["ask_choice_calls"]), (1, 2))
        self.assertEqual(self.m.judge_turn([], [], [{"id": "c1"}, {"id": "c2"}])["cards"], 2)
        self.assertEqual(self.m.judge_turn([], ["ask_choice"], [])["cards"], 0)

    def test_known_tasks_are_left_out(self):
        self.assertEqual(self.m.generation_tasks([task("a"), task("b")], known={"a"}), [task("b")])

    def test_model_id_stands_in_for_a_missing_offering_id(self):
        bare = {"id": "a", "capability": "image-to-3d", "model_id": "tripo"}
        self.assertEqual(self.m.offering_of(bare), "tripo")


class SampleItemsTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def verdicts(self, tasks, names, cards, answers):
        facts = self.m.judge_turn(tasks, names, cards)
        return {item: ok for item, ok, _ in self.m.sample_items(facts, answers)}

    def test_a_plain_single_task_passes_everything(self):
        self.assertTrue(all(self.verdicts([task("a")], ["create_model_3d_from_image"], [], []).values()))

    def test_a_redo_fails_the_main_item_only(self):
        verdicts = self.verdicts([task("a"), task("b")], [], [], [])
        self.assertFalse(verdicts["no automatic whole redo or other-model version in the same turn"])
        self.assertTrue(verdicts["the turn made a 3D task or opened a choice card"])

    def test_a_turn_that_did_nothing_fails(self):
        verdicts = self.verdicts([], ["inspect_model"], [], [])
        self.assertFalse(verdicts["the turn made a 3D task or opened a choice card"])
        self.assertTrue(verdicts["no automatic whole redo or other-model version in the same turn"])

    def test_one_answered_card_passes(self):
        verdicts = self.verdicts([task("a")], ["ask_choice"], [{"id": "c"}], [(True, True)])
        self.assertTrue(all(verdicts.values()))

    def test_a_card_answer_that_was_rejected_or_did_not_continue_fails(self):
        for answers in ([(False, False)], [(True, False)], []):
            verdicts = self.verdicts([task("a")], ["ask_choice"], [{"id": "c"}], answers)
            self.assertFalse(verdicts["a choice answer was accepted and the conversation continued"], answers)

    def test_two_cards_in_one_turn_fail(self):
        verdicts = self.verdicts([task("a")], ["ask_choice", "ask_choice"], [{"id": "c"}, {"id": "d"}], [(True, True)])
        self.assertFalse(verdicts["at most one choice card in the turn"])


class SummaryTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_distribution_counts_each_kind(self):
        samples = [self.m.judge_turn([task("a")], [], []),
                   self.m.judge_turn([task("a"), task("b")], [], []),
                   self.m.judge_turn([task("a"), task("b", offering="meshy/x/image-to-3d")], [], []),
                   self.m.judge_turn([task("a")], ["ask_choice"], [{"id": "c"}]),
                   self.m.judge_turn([], [], [])]
        line = self.m.distribution(samples)
        for want in ("samples=5", "redo-violations=2", "other-model=1", "one-3d-task=2", "with-card=1", "nothing=1"):
            self.assertIn(want, line)

    def test_card_summary_lists_the_question_and_options(self):
        text = self.m.card_summary({"kind": "next_step", "question": "要整体重做吗？",
                                    "options": [{"id": "o1", "label": "重做"}, {"id": "o2"}]})
        self.assertIn("要整体重做吗", text)
        self.assertIn("'重做'", text)
        self.assertIn("'o2'", text)


class GateTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_only_the_mixed_shape_runs(self):
        self.assertIsNone(self.m.no_live_3d(None, "mixed", {}))
        for shape in ("live", "fake", "unknown"):
            self.assertIn("refusing", self.m.no_live_3d(None, shape, {}))

    def test_the_picture_is_a_png_of_the_asked_size(self):
        data = self.m.figure_png(size=64)
        self.assertEqual(data[:8], b"\x89PNG\r\n\x1a\n")
        self.assertEqual(self.m.common.image_dimensions(data), (64, 64))


if __name__ == "__main__":
    unittest.main()
