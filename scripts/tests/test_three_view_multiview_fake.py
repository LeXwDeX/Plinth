"""Offline checks of scripts/regression/three-view-to-multiview-fake.py (R-738-1, R-752-1, #752).

No stack and no upstream: the lineage verdict, the front-first order verdict and the reading of the fake's
multi-image control route are pure functions of the bodies given here. A broken lineage edge, an unreadable
control route that was asked for, and a wrong picture order must each be a failure.
"""
import importlib.util
import io
import json
import unittest
import urllib.error
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SCRIPT = ROOT / "scripts" / "regression" / "three-view-to-multiview-fake.py"


def load():
    spec = importlib.util.spec_from_file_location("three_view_to_multiview_fake", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class Recorder:
    def __init__(self):
        self.checks = []

    def check(self, label, ok, detail=""):
        self.checks.append((label, bool(ok), detail))
        return bool(ok)

    def failed(self):
        return [c for c in self.checks if not c[1]]


def graph(edges, extra_nodes=()):
    nodes = [{"id": "task:3d", "kind": "task", "task_id": "t3d"},
             {"id": "task:front", "kind": "task", "task_id": "tf"},
             {"id": "task:left", "kind": "task", "task_id": "tl"},
             {"id": "task:back", "kind": "task", "task_id": "tb"},
             {"id": "unknown:1", "kind": "unknown"}, *extra_nodes]
    return {"nodes": nodes, "edges": [{"to": "task:3d", "kind": "reference", **e} for e in edges]}


VIEW_TASKS = {"tf", "tl", "tb"}


class LineageTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def verdict(self, body, replaced=()):
        return self.m.lineage_verdict(body, "t3d", VIEW_TASKS, set(replaced), 3)

    def test_three_view_tasks_or_unknown_pass(self):
        ok, _detail = self.verdict(graph([{"from": "task:front", "evidence": "same_bytes"},
                                          {"from": "unknown:1", "evidence": "unknown"},
                                          {"from": "unknown:1", "evidence": "unknown"}]))
        self.assertTrue(ok)

    def test_a_broken_edge_fails(self):
        # The edge names a node the graph does not carry.
        ok, detail = self.verdict(graph([{"from": "task:front", "evidence": "same_bytes"},
                                         {"from": "task:gone", "evidence": "recorded"},
                                         {"from": "unknown:1", "evidence": "unknown"}]))
        self.assertFalse(ok, detail)

    def test_an_upload_source_fails_without_a_replacement(self):
        upload = {"id": "upload:a", "kind": "upload", "assets": [{"id": "a"}]}
        ok, detail = self.verdict(graph([{"from": "task:front", "evidence": "same_bytes"},
                                         {"from": "upload:a", "evidence": "same_bytes"},
                                         {"from": "unknown:1", "evidence": "unknown"}], [upload]))
        self.assertFalse(ok, detail)

    def test_a_source_without_task_or_upload_kind_fails(self):
        capture = {"id": "capture:x", "kind": "capture", "assets": [{"id": "a"}]}
        ok, detail = self.verdict(graph([{"from": "task:front", "evidence": "same_bytes"},
                                         {"from": "capture:x", "evidence": "recorded"},
                                         {"from": "unknown:1", "evidence": "unknown"}], [capture]),
                                  replaced={"a"})
        self.assertFalse(ok, detail)

    def test_a_foreign_task_fails(self):
        ok, detail = self.verdict(graph([{"from": "task:front", "evidence": "same_bytes"},
                                         {"from": "task:3d", "evidence": "recorded"},
                                         {"from": "unknown:1", "evidence": "unknown"}]))
        self.assertFalse(ok, detail)

    def test_wrong_count_fails(self):
        ok, detail = self.verdict(graph([{"from": "task:front", "evidence": "same_bytes"}]))
        self.assertFalse(ok, detail)

    def test_missing_target_fails(self):
        ok, detail = self.m.lineage_verdict({"nodes": [], "edges": []}, "t3d", VIEW_TASKS, set(), 3)
        self.assertFalse(ok, detail)

    def test_replaced_views_must_be_the_uploads_that_replaced_them(self):
        uploads = [{"id": "upload:a", "kind": "upload", "assets": [{"id": "a"}]},
                   {"id": "upload:b", "kind": "upload", "assets": [{"id": "b"}]},
                   {"id": "upload:c", "kind": "upload", "assets": [{"id": "c"}]}]
        edges = [{"from": "unknown:1", "evidence": "unknown"},
                 {"from": "upload:a", "evidence": "same_bytes"},
                 {"from": "upload:b", "evidence": "same_bytes"}]
        ok, detail = self.verdict(graph(edges, uploads), replaced={"a", "b"})
        self.assertTrue(ok, detail)
        # Another upload than the replacing one.
        edges[2] = {"from": "upload:c", "evidence": "same_bytes"}
        ok, detail = self.verdict(graph(edges, uploads), replaced={"a", "b"})
        self.assertFalse(ok, detail)


class ControlRouteTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    def test_origin_unset_is_not_configured(self):
        self.assertEqual(self.m.fake_control_origin({}), (False, None, None))

    def test_origin_set_but_unusable_is_a_problem(self):
        configured, origin, problem = self.m.fake_control_origin({"FAKE_CONTROL_ORIGIN": "http://127.0.0.1:9/x"})
        self.assertTrue(configured)
        self.assertIsNone(origin)
        self.assertTrue(problem)

    def read(self, behaviour):
        def opener(url, timeout):
            if isinstance(behaviour, Exception):
                raise behaviour
            return io.BytesIO(behaviour)
        return self.m.multi_image_records("http://127.0.0.1:9", opener=opener)

    def test_reads_a_record_list(self):
        records, why = self.read(json.dumps({"requests": [{"sequence": 1, "images": []}]}).encode())
        self.assertEqual(records, [{"sequence": 1, "images": []}])
        self.assertIsNone(why)

    def test_unreadable_or_unexpected_bodies_are_errors(self):
        not_found = urllib.error.HTTPError("http://127.0.0.1:9", 404, "Not Found", {}, io.BytesIO(b""))
        for behaviour in (not_found, urllib.error.URLError("refused"), OSError("reset"), b"not json",
                          b"[]", b'{"requests": null}', b'{"requests": [1]}', b'{"other": []}'):
            records, why = self.read(behaviour)
            self.assertIsNone(records, behaviour)
            self.assertTrue(why)


class OrderTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.m = load()

    DIGESTS = {"front": "f", "left": "l", "back": "b"}
    VIEWS = [{"view": v} for v in ("front", "left", "back")]

    def run_order(self, images, model="meshy-7.1", before=4, records=None):
        r = Recorder()
        records = records if records is not None else [
            {"sequence": 4, "images": []},
            {"sequence": 5, "ai_model": model, "images": [{"sha256": x} for x in images]}]
        self.m.check_order(r, "o", records, before, [{"id": "t"}], self.DIGESTS, self.VIEWS)
        return r

    def test_front_first_passes(self):
        r = self.run_order(["f", "b", "l"])
        self.assertFalse(r.failed())
        self.assertTrue(r.checks)

    def test_front_not_first_fails(self):
        self.assertTrue(self.run_order(["l", "f", "b"]).failed())

    def test_too_few_pictures_fail(self):
        self.assertTrue(self.run_order(["f", "l"]).failed())

    def test_two_new_records_fail(self):
        records = [{"sequence": 5, "images": [{"sha256": "f"}]}, {"sequence": 6, "images": [{"sha256": "f"}]}]
        self.assertTrue(self.run_order([], records=records).failed())

    def test_default_and_latest_models_are_asserted(self):
        for model in ("", "latest"):
            self.assertTrue(self.run_order(["l", "f", "b"], model=model).failed(), model)

    def test_other_models_are_not_asserted(self):
        r = self.run_order(["l", "f", "b"], model="meshy-6")
        self.assertFalse(r.failed())

    def test_ordered_is_the_meshy_multiview_offering_only(self):
        meshy = {"id": "meshy/meshy-7.1-multiview/image-to-3d", "provider_id": "meshy", "parameters": []}
        tripo = {"id": "tripo/tripo-v3.1-multiview/image-to-3d", "provider_id": "tripo", "parameters": []}
        self.assertTrue(self.m.ordered(meshy))
        self.assertFalse(self.m.ordered(tripo))


if __name__ == "__main__":
    unittest.main()
