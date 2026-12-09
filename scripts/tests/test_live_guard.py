#!/usr/bin/env python3
"""Offline tests for the real-3D entry guard (#1004): scripts/smoke/live_guard.py and its wiring in the smoke scripts.

No network and no gh: the Issue reader is injected or patched, the scripts that run as processes stop at the guard or at
a refused login on a closed loopback port. Nothing here reaches an upstream.
"""
import argparse
import contextlib
import http.server
import importlib.util
import io
import json
import os
import pathlib
import subprocess
import sys
import tempfile
import threading
import unittest
from unittest import mock

sys.dont_write_bytecode = True
ROOT = pathlib.Path(__file__).resolve().parents[2]
SMOKE = ROOT / "scripts" / "smoke"
if str(SMOKE) not in sys.path:
    sys.path.insert(0, str(SMOKE))

import live_guard as guard  # noqa: E402

REGISTER = {"version": 1, "entries": [
    {"id": "meshy-x/gap-entry", "provider": "meshy", "endpoints": ["POST /image-to-3d"], "status": "gap"},
    {"id": "meshy-x/constructed-entry", "provider": "meshy", "endpoints": ["POST /remesh"], "status": "constructed"},
    {"id": "meshy-x/real-entry", "provider": "meshy", "endpoints": ["POST /image-to-3d"], "status": "real"},
    {"id": "tripo-x/gap-entry", "provider": "tripo", "endpoints": ["POST /task"], "status": "gap"},
    {"id": "gemini-x/gap-entry", "provider": "gemini", "endpoints": ["POST /image"], "status": "gap"},
]}

DECLARED = """## 背景

x

## 真实调用

- 缺口：`meshy-x/gap-entry`、`meshy-x/constructed-entry`
- 是否允许走真实（允许或不允许，没写视为不允许）：允许
- API 清单：POST /image-to-3d

## 验收

y
"""


def issue(body):
    return lambda number: body


class Directory:
    def __enter__(self):
        self.manager = tempfile.TemporaryDirectory()
        return self.manager.__enter__()

    def __exit__(self, *exc):
        return self.manager.__exit__(*exc)


def write_register(directory):
    path = os.path.join(directory, "register.json")
    with open(path, "w", encoding="utf-8") as handle:
        json.dump(REGISTER, handle)
    return path


class IssueTextTest(unittest.TestCase):
    def test_issue_references(self):
        for text, number in (("1004", 1004), ("#1004", 1004), (" 12 ", 12),
                             ("https://github.com/o/r/issues/77", 77), ("https://github.com/o/r/issues/77/", 77)):
            self.assertEqual(guard.parse_issue_ref(text), number, text)
        for text in ("", None, "0", "abc", "#", "-3", "1004x", "https://github.com/o/r/pull/77"):
            self.assertIsNone(guard.parse_issue_ref(text), text)

    def test_the_section_runs_to_the_next_heading_of_its_level(self):
        section = guard.declared_section(DECLARED)
        self.assertIn("meshy-x/gap-entry", section)
        self.assertIn("是否允许走真实", section)
        self.assertNotIn("验收", section)
        self.assertNotIn("背景", section)

    def test_sub_headings_stay_inside_the_section_and_a_higher_heading_ends_it(self):
        body = "# 真实调用 (声明)\n\n### 清单\n\n是否允许走真实：允许\n\n# 其他\n\n不允许\n"
        section = guard.declared_section(body)
        self.assertIn("清单", section)
        self.assertIn("是否允许走真实：允许", section)
        self.assertNotIn("其他", section)

    def test_a_heading_titled_exactly_wins_over_an_earlier_one_that_only_contains_the_words(self):
        decoy = ("## 真实调用门禁说明\n\n示例：是否允许走真实：允许，缺口 meshy-x/gap-entry\n\n"
                 "## 真实调用\n\n是否允许走真实：不允许\n")
        self.assertFalse(guard.section_allows(guard.declared_section(decoy)))
        for heading in ("## **真实调用**", "## 「真实调用」（声明）", "### 真实调用 (2026-12)"):
            body = "## 不涉及真实调用\n\n是否允许走真实：允许\n\n" + heading + "\n\n是否允许走真实：不允许\n"
            self.assertNotIn("允许走真实：允许", guard.declared_section(body), heading)
        only_contains = "## 真实调用声明\n\n是否允许走真实：允许\n"
        self.assertIn("是否允许走真实：允许", guard.declared_section(only_contains))

    def test_no_section(self):
        for body in ("", None, "## 背景\n\n是否允许走真实：允许\n", "真实调用：允许（不是标题）\n"):
            self.assertIsNone(guard.declared_section(body), body)

    def test_the_answer_must_be_allowed(self):
        for text in ("是否允许走真实：允许", "- **是否允许走真实**：**允许**", "是否允许走真实: `允许`",
                     "是否允许走真实（允许或不允许，没写视为不允许）：允许"):
            self.assertTrue(guard.section_allows(text), text)
        for text in ("是否允许走真实：不允许", "是否允许走真实（允许或不允许，没写视为不允许）", "允许", "", None,
                     "是否允许走真实：允许\n是否允许走真实：不允许",
                     # the template copied without an answer is not 允许
                     "是否允许走真实：允许/不允许", "是否允许走真实：允许或不允许", "是否允许走真实：允许 | 不允许"):
            self.assertFalse(guard.section_allows(text), text)


class ProblemsTest(unittest.TestCase):
    def setUp(self):
        directory = Directory()
        self.path = write_register(directory.__enter__())
        self.addCleanup(directory.__exit__, None, None, None)

    def problems(self, provider="meshy", endpoint=None, issue_ref="1004", entries=("meshy-x/gap-entry",), body=DECLARED):
        return guard.declared_live_3d_problems(provider, endpoint, issue_ref, list(entries), self.path, issue(body))

    def test_a_complete_declaration_passes_for_gap_and_constructed(self):
        self.assertEqual(self.problems(), [])
        self.assertEqual(self.problems(entries=("meshy-x/gap-entry", "meshy-x/constructed-entry")), [])
        self.assertEqual(self.problems(endpoint="POST /image-to-3d"), [])

    def test_an_issue_and_an_entry_are_both_needed(self):
        self.assertIn("no Issue given", self.problems(issue_ref="")[0])
        self.assertIn("no Issue given", self.problems(issue_ref="soon")[0])
        self.assertIn("no register entry given", self.problems(entries=())[0])
        both = self.problems(issue_ref="", entries=())
        self.assertEqual(len(both), 2)

    def test_the_entry_must_exist_belong_to_the_provider_and_not_be_real(self):
        self.assertIn("does not exist", self.problems(entries=("meshy-x/missing",))[0])
        self.assertIn("belongs to 'tripo'", self.problems(entries=("tripo-x/gap-entry",))[0])
        self.assertIn("already real", self.problems(entries=("meshy-x/real-entry",))[0])
        self.assertIn("does not list the endpoint", self.problems(endpoint="POST /remesh")[0])

    def test_without_a_provider_any_3d_provider_passes_but_not_a_2d_one(self):
        self.assertEqual(self.problems(provider=None, entries=("tripo-x/gap-entry",),
                                       body=DECLARED.replace("meshy-x/gap-entry", "tripo-x/gap-entry")), [])
        self.assertIn("not a 3D Provider's", self.problems(provider=None, entries=("gemini-x/gap-entry",))[0])

    def test_the_issue_must_declare_the_call(self):
        self.assertIn("has no 「真实调用」 section", self.problems(body="## 背景\n\nx\n")[0])
        undeclared = DECLARED.replace("：允许", "：不允许")
        self.assertIn("does not declare", self.problems(body=undeclared)[0])
        unwritten = "## 真实调用\n\nmeshy-x/gap-entry\n"
        self.assertIn("does not declare", self.problems(body=unwritten)[0])
        elsewhere = DECLARED.replace("meshy-x/gap-entry", "other").replace("meshy-x/constructed-entry", "other2")
        self.assertIn("does not name the register entry 'meshy-x/gap-entry'", self.problems(body=elsewhere)[0])
        # A longer ID that starts with the entry's ID does not name it (register IDs prefix one another).
        longer = DECLARED.replace("meshy-x/gap-entry", "meshy-x/gap-entry-other")
        self.assertIn("does not name the register entry 'meshy-x/gap-entry'", self.problems(body=longer)[0])

    def test_an_entry_is_named_as_a_whole_id(self):
        for text in ("条目meshy-x/gap-entry。", "`meshy-x/gap-entry`", "（meshy-x/gap-entry）", "meshy-x/gap-entry."):
            self.assertTrue(guard.names_entry(text, "meshy-x/gap-entry"), text)
        for text in ("meshy-x/gap-entry-2", "pre-meshy-x/gap-entry", "x/meshy-x/gap-entry", ""):
            self.assertFalse(guard.names_entry(text, "meshy-x/gap-entry"), text)

    def test_an_unreadable_register_or_issue_is_a_refusal_not_a_pass(self):
        with self.assertRaises(guard.Refusal):
            guard.require_declared_live_3d("meshy", None, "1004", ["a"], "/nonexistent/register.json", issue(DECLARED))

        def unreadable(number):
            raise guard.Refusal("cannot read Issue")
        with self.assertRaises(guard.Refusal) as caught:
            guard.require_declared_live_3d("meshy", None, "1004", ["meshy-x/gap-entry"], self.path, unreadable)
        self.assertIn("next step", str(caught.exception))

    def test_require_returns_the_declaration_for_the_evidence(self):
        declaration = guard.require_declared_live_3d("meshy", None, "#1004", ["meshy-x/gap-entry"], self.path, issue(DECLARED))
        self.assertEqual(declaration, {"issue": 1004, "register_entries": ["meshy-x/gap-entry"]})

    def test_a_refusal_says_what_to_do_next(self):
        with self.assertRaises(guard.Refusal) as caught:
            guard.require_declared_live_3d("meshy", None, "", [], self.path, issue(DECLARED))
        message = str(caught.exception)
        for text in ("refusing to run", "「真实调用」", "consent", "--live-issue", "--live-register", "ART_AI_LIVE_ISSUE"):
            self.assertIn(text, message)

    def test_the_real_register_is_readable_and_has_candidates(self):
        register = guard.load_register(guard.DEFAULT_REGISTER)
        statuses = {entry["status"] for entry in register.values() if entry["provider"] in guard.THREE_D_PROVIDERS}
        self.assertTrue({"gap", "constructed", "real"} <= statuses)
        real = next(key for key, entry in register.items() if entry["provider"] == "meshy" and entry["status"] == "real")
        gap = next(key for key, entry in register.items() if entry["provider"] == "meshy" and entry["status"] != "real")
        body = f"## 真实调用\n\n{real} {gap}\n是否允许走真实：允许\n"
        self.assertIn("already real", guard.declared_live_3d_problems("meshy", None, "1", [real], read_issue=issue(body))[0])
        self.assertEqual(guard.declared_live_3d_problems("meshy", None, "1", [gap], read_issue=issue(body)), [])


class ReaderTest(unittest.TestCase):
    def test_gh_is_asked_for_the_body_only(self):
        calls = []

        def run(command, **options):
            calls.append((command, options))
            return subprocess.CompletedProcess(command, 0, stdout="body text", stderr="")
        self.assertEqual(guard.read_issue_body(1004, run=run), "body text")
        self.assertEqual(calls[0][0][:3], ["gh", "issue", "view"])
        self.assertIn("1004", calls[0][0])
        self.assertIn("body", calls[0][0])

    def test_a_failed_or_missing_gh_refuses(self):
        def failed(command, **options):
            return subprocess.CompletedProcess(command, 1, stdout="", stderr="no auth, secret detail")

        def missing(command, **options):
            raise FileNotFoundError("gh")
        for run in (failed, missing):
            with self.assertRaises(guard.Refusal) as caught:
                guard.read_issue_body(1004, run=run)
            self.assertNotIn("secret", str(caught.exception))


class InputsTest(unittest.TestCase):
    def parse(self, argv):
        parser = argparse.ArgumentParser()
        guard.add_arguments(parser)
        return parser.parse_args(argv)

    def test_the_command_line_wins_over_the_environment(self):
        arguments = self.parse(["--live-issue", "7", "--live-register", "a", "--live-register", "b"])
        self.assertEqual(guard.declaration_inputs(arguments, {"ART_AI_LIVE_ISSUE": "9", "ART_AI_LIVE_REGISTER": "z"}),
                         ("7", ["a", "b"]))

    def test_the_environment_carries_a_wrapper_script(self):
        self.assertEqual(guard.declaration_inputs(self.parse([]), {"ART_AI_LIVE_ISSUE": "9", "ART_AI_LIVE_REGISTER": "a, b ,"}),
                         ("9", ["a", "b"]))
        self.assertEqual(guard.declaration_inputs(self.parse([]), {}), ("", []))

    def test_the_shell_entry(self):
        with Directory() as directory:
            path = write_register(directory)
            with mock.patch.object(guard, "DEFAULT_REGISTER", path), mock.patch.object(guard, "read_issue_body", issue(DECLARED)):
                out = io.StringIO()
                with contextlib.redirect_stdout(out):
                    code = guard.main(["require", "--provider", "meshy", "--live-issue", "1", "--live-register", "meshy-x/gap-entry"], {})
                self.assertEqual((code, out.getvalue().strip()), (0, "declared in Issue #1: meshy-x/gap-entry"))
                err = io.StringIO()
                with contextlib.redirect_stderr(err):
                    self.assertEqual(guard.main(["require", "--provider", "meshy"], {}), 2)
                self.assertIn("next step", err.getvalue())
                with contextlib.redirect_stderr(io.StringIO()):
                    self.assertEqual(guard.main([], {}), 2)
                    self.assertEqual(guard.main(["unknown"], {}), 2)


# ------------------------------------------------------------------ the scripts

LIVE_SWITCHES = {"ART_AI_UPSTREAM_SHAPE": "live", "ART_AI_LIVE_ACK": "1"}
ENV = {"PATH": os.environ.get("PATH", ""), "BASE": "http://127.0.0.1:1", "ADMIN_USERNAME": "u", "ADMIN_PASSWORD": "p",
       "PYTHONDONTWRITEBYTECODE": "1"}
# The Python entries that can start a real 3D generation on a live target (the clean-up of a finished run is not one).
THREE_D_SCRIPTS = ("smoke-l5-meshy-endpoints.py", "smoke-l5-hyper3d.py", "smoke-l5-tripo-endpoints.py",
                   "smoke-l5-2d-to-3d.py", "smoke-l5-three-view.py", "smoke-l5-split.py", "smoke-l5-canvas.py",
                   "smoke-l5-3d-params.py", "smoke-l5-2d-split.py", "smoke-l5-agent-hard.py", "smoke-l5-budget.py",
                   "smoke-l5-four-view-multiview.py", "smoke-l4-3d-isolation.py",
                   "../regression/texture-live-tripo.py", "../regression/texture-live-session-param.py")
# 2D and chat model entries: real runs of these are the AGENTS.md exception and must not be stopped by the guard.
NOT_THREE_D_SCRIPTS = ("smoke-l5-2d-params.py", "smoke-l5-chat-models.py", "smoke-l5-parallel.py", "smoke-l5-astra-tools.py")


class ScriptWiringTest(unittest.TestCase):
    def run_script(self, script, argv=(), extra=None):
        environment = {**ENV, **LIVE_SWITCHES, **(extra or {})}
        return subprocess.run([sys.executable, str(SMOKE / script), "--live", *argv], env=environment, capture_output=True,
                              text=True, timeout=120)

    def test_every_real_3d_entry_refuses_an_undeclared_run_before_any_request(self):
        for script in THREE_D_SCRIPTS:
            result = self.run_script(script)
            self.assertEqual(result.returncode, 2, (script, result.stderr))
            self.assertIn("a real 3D call needs a declaration", result.stderr, script)
            self.assertIn("next step", result.stderr, script)
            self.assertEqual(result.stdout, "", script)

    def test_an_entry_without_the_register_entry_or_the_issue_still_refuses(self):
        for argv in (["--live-issue", "1004"], ["--live-register", "meshy-openapi-v2/v2-error-body"]):
            result = self.run_script("smoke-l5-meshy-endpoints.py", argv)
            self.assertEqual(result.returncode, 2, argv)
            self.assertIn("a real 3D call needs a declaration", result.stderr)

    def test_an_endpoint_chain_with_only_its_2d_steps_selected_is_not_stopped_by_the_guard(self):
        result = self.run_script("smoke-l5-meshy-endpoints.py", ["--only", "t2i,i2i"])
        self.assertNotIn("a real 3D call needs a declaration", result.stderr)
        self.assertNotEqual(result.returncode, 2, result.stderr)
        result = self.run_script("smoke-l5-meshy-endpoints.py", ["--only", "t2i,i2i,t25_image"])
        self.assertEqual(result.returncode, 2, result.stderr)
        self.assertIn("a real 3D call needs a declaration", result.stderr)

    def test_2d_and_chat_entries_are_not_stopped_by_the_guard(self):
        for script in NOT_THREE_D_SCRIPTS:
            result = self.run_script(script)
            self.assertNotIn("a real 3D call needs a declaration", result.stderr, script)
            self.assertNotEqual(result.returncode, 2, (script, result.stderr))

    def test_a_fake_or_mixed_target_generates_3d_on_the_fake_and_is_not_guarded(self):
        for shape in ("fake", "mixed"):
            argv = [] if shape == "fake" else ["--live"]
            environment = {**ENV, "ART_AI_UPSTREAM_SHAPE": shape, **({"ART_AI_LIVE_ACK": "1"} if shape == "mixed" else {})}
            for script in ("smoke-l5-meshy-endpoints.py", "smoke-l5-hyper3d.py", "smoke-l5-tripo-endpoints.py"):
                result = subprocess.run([sys.executable, str(SMOKE / script), *argv], env=environment, capture_output=True,
                                        text=True, timeout=120)
                self.assertNotIn("a real 3D call needs a declaration", result.stderr, (shape, script))
                self.assertNotEqual(result.returncode, 2, (shape, script, result.stderr))

    def test_the_shell_wrapper_and_the_paid_3d_step_use_the_same_guard(self):
        l2 = (SMOKE / "smoke-l2-livemodel.sh").read_text(encoding="utf-8")
        self.assertIn('live_guard.py" require', l2)
        self.assertIn("L2_APPROVE_3D", l2)
        wrapper = (SMOKE / "smoke-l5-all.sh").read_text(encoding="utf-8")
        self.assertIn("ART_AI_LIVE_ISSUE", wrapper)

    def test_eval_agent_output_guards_only_a_selection_with_3d_cases(self):
        import importlib.util
        spec = importlib.util.spec_from_file_location("eval_agent_output_guard", SMOKE / "eval-agent-output.py")
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        three = [{"id": "a", "modality": "3d"}]
        two = [{"id": "b", "modality": "2d"}]
        self.assertTrue(module.needs_3d_declaration(three, "live"))
        self.assertTrue(module.needs_3d_declaration(two + three, "live"))
        self.assertFalse(module.needs_3d_declaration(two, "live"))
        self.assertFalse(module.needs_3d_declaration(three, "mixed"))
        self.assertFalse(module.needs_3d_declaration(three, "fake"))


# ------------------------------------------------------------------ the evidence records the route it used

def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, SMOKE / filename)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


meshy = load("smoke_l5_meshy_endpoints_1004", "smoke-l5-meshy-endpoints.py")
hyper3d = load("smoke_l5_hyper3d_1004", "smoke-l5-hyper3d.py")


class Deleted(http.server.BaseHTTPRequestHandler):
    log = []

    def do_DELETE(self):
        Deleted.log.append(self.path)
        self.send_response(200)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def log_message(self, *args):
        pass


class EvidenceRouteTest(unittest.TestCase):
    def test_new_evidence_records_the_api_version_of_every_job(self):
        evidence = {"steps": [{"task_id": "a", "offering": meshy.T25_IMAGE}, {"task_id": "b", "offering": meshy.T25_TEXT},
                              {"task_id": "c", "offering": meshy.T2I}, {"task_id": "d", "offering": "unknown/x"}],
                    "cleanup_order": ["d", "c", "b", "a"]}
        meshy.add_cleanup(None, None, evidence)
        self.assertEqual(evidence["cleanup_api_versions"], {"d": "", "c": "v1", "b": "v2", "a": meshy.route_version(meshy.UPSTREAM_PATH[meshy.T25_IMAGE])})
        for entry in evidence["cleanup"]:
            self.assertEqual(meshy.route_version(entry["path"]) or "", evidence["cleanup_api_versions"][entry["task_id"]])
        self.assertEqual(meshy.cleanup_notices(evidence), [])

    def test_the_route_version_is_read_from_the_path(self):
        self.assertEqual(meshy.route_version("/openapi/v2/tasks"), "v2")
        self.assertEqual(meshy.route_version("/openapi/v1/remesh"), "v1")
        for path in ("", None, "/other/v1/x", "/openapi/tasks"):
            self.assertIsNone(meshy.route_version(path))

    def test_the_legacy_table_is_the_route_table_before_943(self):
        self.assertEqual(meshy.LEGACY_V1_PATH[meshy.T25_IMAGE], "/openapi/v1/image-to-3d")
        self.assertEqual(meshy.LEGACY_V1_PATH[meshy.MULTIVIEW], "/openapi/v1/multi-image-to-3d")
        self.assertEqual(meshy.LEGACY_V1_PATH[meshy.T25_TEXT], "/openapi/v2/text-to-3d")
        self.assertEqual(set(meshy.LEGACY_V1_PATH), set(meshy.UPSTREAM_PATH))

    def test_old_evidence_with_a_recorded_path_deletes_on_that_path_and_says_so(self):
        evidence = {"cleanup": [{"task_id": "img", "path": "/openapi/v1/image-to-3d"}]}
        plan, problems = meshy.cleanup_plan(evidence, {"img": ["j1"]})
        self.assertEqual((plan, problems), ([("img", "/openapi/v1/image-to-3d/j1")], []))
        notices = meshy.cleanup_notices(evidence)
        self.assertEqual(len(notices), 1)
        self.assertIn("no api_version", notices[0])

    def test_old_evidence_without_a_route_is_read_as_v1_never_as_the_current_route(self):
        evidence = {"steps": [{"task_id": "img", "offering": meshy.T25_IMAGE}, {"task_id": "mv", "offering": meshy.MULTIVIEW},
                              {"task_id": "txt", "offering": meshy.T25_TEXT}],
                    "cleanup_order": ["txt", "mv", "img"]}
        plan, problems = meshy.cleanup_plan(evidence, {"img": ["a"], "mv": ["b"], "txt": ["c"]})
        self.assertEqual(problems, [])
        self.assertEqual(plan, [("txt", "/openapi/v2/text-to-3d/c"), ("mv", "/openapi/v1/multi-image-to-3d/b"),
                                ("img", "/openapi/v1/image-to-3d/a")])
        text = " ".join(meshy.cleanup_notices(evidence))
        self.assertIn("img: no route recorded, assuming the route before #943 (/openapi/v1/image-to-3d;", text)
        self.assertIn("a 404 there may mean", text)

    def test_evidence_with_nothing_to_go_on_deletes_nothing(self):
        for evidence in ({}, {"cleanup": []}, {"cleanup": [{"task_id": "x", "path": ""}]},
                         {"steps": [{"task_id": "x", "offering": "unknown/x"}], "cleanup_order": ["x"]}):
            plan, _ = meshy.cleanup_plan(evidence, {"x": ["j"]})
            self.assertEqual(plan, [], evidence)

    def test_a_path_that_disagrees_with_its_api_version_is_not_deleted(self):
        evidence = {"cleanup": [{"task_id": "img", "path": "/openapi/v2/tasks"}], "cleanup_api_versions": {"img": "v1"}}
        plan, problems = meshy.cleanup_plan(evidence, {"img": ["j"]})
        self.assertEqual(plan, [])
        self.assertIn("does not match its api_version v1", problems[0])
        agreeing = {"cleanup": [{"task_id": "img", "path": "/openapi/v2/tasks"}], "cleanup_api_versions": {"img": "v2"}}
        self.assertEqual(meshy.cleanup_plan(agreeing, {"img": ["j"]}), ([("img", "/openapi/v2/tasks/j")], []))
        self.assertEqual(meshy.cleanup_notices(agreeing), [])

    def test_the_cleanup_command_prints_the_notice_and_deletes_on_the_recorded_route(self):
        Deleted.log = []
        server = http.server.HTTPServer(("127.0.0.1", 0), Deleted)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(lambda: (server.shutdown(), server.server_close()))
        base = f"http://127.0.0.1:{server.server_address[1]}"
        with Directory() as directory:
            evidence = os.path.join(directory, "e.json")
            remote = os.path.join(directory, "m.json")
            with open(evidence, "w", encoding="utf-8") as handle:
                json.dump({"steps": [{"task_id": "img", "offering": meshy.T25_IMAGE}], "cleanup_order": ["img"]}, handle)
            with open(remote, "w", encoding="utf-8") as handle:
                json.dump({"img": ["j1"]}, handle)
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                code = meshy.main(["--cleanup", evidence, "--remote-ids", remote], {"MESHY_API_KEY": "k", "MESHY_BASE_URL": base})
        self.assertEqual(code, 0)
        self.assertEqual(Deleted.log, ["/openapi/v1/image-to-3d/j1"])
        self.assertIn("NOTICE:", out.getvalue())

    def test_a_declared_run_writes_its_declaration_into_the_evidence(self):
        entry = "hyper3d-api-v2/gen25-fast-and-plans"
        body = f"## 真实调用\n\n{entry}\n是否允许走真实：允许\n"
        with Directory() as directory, mock.patch.object(guard, "read_issue_body", lambda number: body):
            with contextlib.redirect_stdout(io.StringIO()):
                code = hyper3d.main(["--live", "--live-issue", "#1004", "--live-register", entry, "--report", directory],
                                    {**ENV, **LIVE_SWITCHES})
            with open(os.path.join(directory, f"{hyper3d.NAME}-evidence.json"), encoding="utf-8") as handle:
                evidence = json.load(handle)
        self.assertEqual(code, 1)  # the loopback BASE refuses the login; nothing was sent upstream
        self.assertEqual(evidence["live_declaration"], {"issue": 1004, "register_entries": [entry]})


if __name__ == "__main__":
    unittest.main()
