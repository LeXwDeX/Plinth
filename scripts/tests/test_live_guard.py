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
import types
import unittest
from unittest import mock

sys.dont_write_bytecode = True
ROOT = pathlib.Path(__file__).resolve().parents[2]
SMOKE = ROOT / "scripts" / "smoke"
if str(SMOKE) not in sys.path:
    sys.path.insert(0, str(SMOKE))

import l5_endpoints as engine  # noqa: E402
import live_guard as guard  # noqa: E402

REGISTER = {"version": 1, "entries": [
    {"id": "meshy-x/gap-entry", "provider": "meshy", "api": "openapi-v2", "endpoints": ["POST /image-to-3d"], "status": "gap"},
    {"id": "meshy-x/constructed-entry", "provider": "meshy", "api": "openapi-v1", "endpoints": ["POST /remesh"],
     "status": "constructed"},
    {"id": "meshy-x/real-entry", "provider": "meshy", "api": "openapi-v2", "endpoints": ["POST /image-to-3d"], "status": "real"},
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
    def test_issue_references_are_bare_numbers(self):
        for text, number in (("1004", 1004), ("#1004", 1004), (" 12 ", 12)):
            self.assertEqual(guard.parse_issue_ref(text), number, text)
        for text in ("", None, "0", "abc", "#", "-3", "1004x", "https://github.com/o/r/issues/77",
                     "https://github.com/o/r/issues/77/", "o/r#77", "https://github.com/o/r/pull/77"):
            self.assertIsNone(guard.parse_issue_ref(text), text)

    def test_a_url_is_refused_with_the_reason(self):
        problems = guard.declared_live_3d_problems("meshy", None, "https://github.com/o/r/issues/77", ["a"])
        self.assertEqual(len(problems), 1)
        self.assertIn("bare number", problems[0])
        self.assertIn("not a URL", problems[0])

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
        self.assertIn("no valid Issue given", self.problems(issue_ref="")[0])
        self.assertIn("no valid Issue given", self.problems(issue_ref="soon")[0])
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

    def test_the_real_register_is_readable_and_well_formed(self):
        # Only the shape: which entries are gap, constructed or real changes with every backfill (#1032), so no case
        # here reads a status of the real register; the status rules are tested with REGISTER above.
        register = guard.load_register(guard.DEFAULT_REGISTER)
        three_d = [entry for entry in register.values() if entry["provider"] in guard.THREE_D_PROVIDERS]
        self.assertTrue(three_d)
        for entry in register.values():
            self.assertIn(entry["status"], {"gap", "constructed", "real"}, entry["id"])
        for entry in three_d:
            self.assertTrue(entry.get("endpoints"), entry["id"])


class ReaderTest(unittest.TestCase):
    def test_gh_is_asked_for_the_body_only(self):
        calls = []

        def run(command, **options):
            calls.append((command, options))
            return subprocess.CompletedProcess(command, 0, stdout="body text", stderr="")
        self.assertEqual(guard.read_issue_body(1004, run=run, repository="owner/name"), "body text")
        self.assertEqual(calls[0][0][:3], ["gh", "issue", "view"])
        self.assertIn("1004", calls[0][0])
        self.assertIn("body", calls[0][0])
        # An explicit --repo: GH_REPO in the environment cannot send the read to another repository.
        self.assertEqual(calls[0][0][calls[0][0].index("--repo") + 1], "owner/name")

    def test_the_repository_comes_from_origin_else_the_constant(self):
        def remote(stdout, code=0):
            return lambda command, **options: subprocess.CompletedProcess(command, code, stdout=stdout, stderr="")
        for url in ("git@github.com:Some-Org/repo.name.git\n", "https://github.com/Some-Org/repo.name",
                    "ssh://git@github.com/Some-Org/repo.name.git"):
            self.assertEqual(guard.issue_repository(run=remote(url)), "Some-Org/repo.name")
        self.assertEqual(guard.issue_repository(run=remote("https://gitlab.example/a/b.git")), guard.REPOSITORY)
        self.assertEqual(guard.issue_repository(run=remote("", code=2)), guard.REPOSITORY)

        def missing(command, **options):
            raise FileNotFoundError("git")
        self.assertEqual(guard.issue_repository(run=missing), guard.REPOSITORY)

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


class StepEndpointCliTest(unittest.TestCase):
    """`live_guard.py require --step-endpoint STEP:VERSION:'POST /path'` (#1020): the Go official run binds the steps it
    will send the same way the endpoint-chain scripts do."""

    def run_cli(self, argv, register=None, body=DECLARED):
        entries = REGISTER["entries"] + (register or [])
        out, err = io.StringIO(), io.StringIO()
        with Directory() as directory:
            path = os.path.join(directory, "register.json")
            with open(path, "w", encoding="utf-8") as handle:
                json.dump({"version": 1, "entries": entries}, handle)
            with mock.patch.object(guard, "DEFAULT_REGISTER", path), mock.patch.object(guard, "read_issue_body", issue(body)):
                with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                    code = guard.main(["require", "--provider", "meshy", "--live-issue", "1", "--live-register", "meshy-x/gap-entry",
                                       *argv], {})
        return code, out.getvalue(), err.getvalue()

    def test_a_covered_step_passes_and_the_ticket_note_is_not_printed(self):
        code, out, err = self.run_cli(["--step-endpoint", "image-to-3d:openapi-v2:POST /image-to-3d"])
        self.assertEqual(code, 0, err)
        self.assertNotIn("not a bound", err)

    def test_a_provider_bound_caller_with_no_steps_does_not_get_the_agent_driven_ticket_note(self):
        # an official run that only sends free probes of a 3D Provider: declared for that Provider, not Agent-driven
        code, _, err = self.run_cli([])
        self.assertEqual(code, 0, err)
        self.assertNotIn("not a bound", err)

    def test_an_uncovered_step_is_refused_by_name(self):
        code, _, err = self.run_cli(["--step-endpoint", "remesh:openapi-v1:POST /remesh"])
        self.assertEqual(code, 2)
        self.assertIn("step 'remesh' sends POST /remesh (openapi-v1)", err)

    def test_the_api_version_must_match_so_v1_and_v2_do_not_stand_in_for_each_other(self):
        code, _, err = self.run_cli(["--step-endpoint", "image-to-3d:openapi-v1:POST /image-to-3d"])
        self.assertEqual(code, 2)
        self.assertIn("(openapi-v1)", err)

    def test_an_empty_version_matches_any_api_and_a_path_keeps_its_spaces(self):
        code, _, err = self.run_cli(["--step-endpoint=image-to-3d::POST /image-to-3d"])
        self.assertEqual(code, 0, err)

    def test_a_malformed_binding_is_refused(self):
        for value in ("image-to-3d", "a:b", ":v:POST /x", "a:v:/x-without-method"):
            code, _, err = self.run_cli(["--step-endpoint", value])
            self.assertEqual(code, 2, value)
            self.assertIn("--step-endpoint", err)

    def test_a_real_entry_for_the_same_endpoint_is_a_notice_not_a_refusal(self):
        walked = [{"id": "meshy-x/walked", "provider": "meshy", "api": "openapi-v2", "endpoints": ["POST /image-to-3d"], "status": "real"}]
        code, _, err = self.run_cli(["--step-endpoint", "image-to-3d:openapi-v2:POST /image-to-3d"], register=walked)
        self.assertEqual(code, 0, err)
        self.assertIn("NOTICE: step 'image-to-3d' sends POST /image-to-3d", err)
        self.assertIn("meshy-x/walked", err)
        other_version = [dict(walked[0], api="openapi-v1")]
        _, _, err = self.run_cli(["--step-endpoint", "image-to-3d:openapi-v2:POST /image-to-3d"], register=other_version)
        self.assertNotIn("meshy-x/walked", err)

    def test_the_declaration_is_still_checked_first(self):
        code, _, err = self.run_cli(["--step-endpoint", "image-to-3d:openapi-v2:POST /image-to-3d"], body="## 背景\n\nx\n")
        self.assertEqual(code, 2)
        self.assertIn("has no 「真实调用」 section", err)


class InjectedRegisterTest(unittest.TestCase):
    """`live_guard.py require --register PATH` (#1032): the entries are read from PATH, so a test that calls the guard
    (the Go official run's cases, these) owns the statuses it asserts on and does not follow the repository's
    register.json, whose entries turn `real` as their calls are backfilled. Only where the entries are read changes."""

    def run_cli(self, argv, register, default="/nonexistent/default-register.json", body=DECLARED, entry="meshy-x/gap-entry",
                environ=None):
        out, err = io.StringIO(), io.StringIO()
        with mock.patch.object(guard, "DEFAULT_REGISTER", default), mock.patch.object(guard, "read_issue_body", issue(body)):
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                code = guard.main(["require", "--provider", "meshy", "--live-issue", "1", "--live-register", entry,
                                   *([] if register is None else ["--register", register]), *argv], environ or {})
        return code, out.getvalue(), err.getvalue()

    def test_it_is_refused_with_the_live_switch_on(self):
        # A script that forwards its own arguments to the guard (the L2 probe) must not hand a real run a register in
        # which an entry that is already real reads as a gap.
        with Directory() as directory:
            path = write_register(directory)
            code, out, err = self.run_cli(["--step-endpoint", "image-to-3d:openapi-v2:POST /image-to-3d"], path,
                                          environ={"ART_AI_LIVE_ACK": "1"})
        self.assertEqual(code, 2)
        self.assertEqual(out, "")
        self.assertIn("--register is for tests with a synthetic register only", err)

    def test_it_is_refused_with_the_live_switch_on_before_a_non_3d_offering_passes(self):
        # The refusal comes before every branch: a 2D Offering, which needs no declaration, does not get past it.
        with Directory() as directory:
            path = write_register(directory)
            out, err = io.StringIO(), io.StringIO()
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                code = guard.main(["require", "--offering", "openai/gpt-image-2/text-to-image", "--register", path],
                                  {"ART_AI_LIVE_ACK": "1"})
        self.assertEqual(code, 2, err.getvalue())
        self.assertIn("--register is for tests with a synthetic register only", err.getvalue())

    def test_an_empty_path_is_refused_and_does_not_fall_back_to_the_default(self):
        with Directory() as directory:
            default = write_register(directory)
            for environ in ({}, {"ART_AI_LIVE_ACK": "1"}):
                code, out, err = self.run_cli([], "", default=default, environ=environ)
                self.assertEqual(code, 2, err)
                self.assertEqual(out, "")

    def test_the_injected_register_is_read_instead_of_the_default_and_says_so(self):
        with Directory() as directory:
            path = write_register(directory)
            code, out, err = self.run_cli(["--step-endpoint", "image-to-3d:openapi-v2:POST /image-to-3d"], path)
        self.assertEqual(code, 0, err)
        self.assertIn("declared in Issue #1: meshy-x/gap-entry", out)
        self.assertIn(f"register entries read from {path}", err)

    def test_without_it_the_default_register_is_read_and_nothing_is_said(self):
        with Directory() as directory:
            default = write_register(directory)
            code, _, err = self.run_cli([], None, default=default)
        self.assertEqual(code, 0, err)
        self.assertNotIn("--register", err)
        code, _, err = self.run_cli([], None)  # the default is unreadable here: it must not be skipped
        self.assertEqual(code, 2)
        self.assertIn("cannot read the fake register", err)

    def test_an_unreadable_injected_register_refuses_and_does_not_fall_back_to_the_default(self):
        with Directory() as directory:
            default = write_register(directory)
            code, _, err = self.run_cli([], os.path.join(directory, "missing.json"), default=default)
        self.assertEqual(code, 2)
        self.assertIn("cannot read the fake register", err)
        self.assertIn("register entries read from", err)  # a refusal says the register was injected too

    def test_the_rules_do_not_change_with_it(self):
        with Directory() as directory:
            path = write_register(directory)
            real = self.run_cli([], path, entry="meshy-x/real-entry")
            uncovered = self.run_cli(["--step-endpoint", "remesh:openapi-v1:POST /remesh"], path)
            versions = self.run_cli(["--step-endpoint", "image-to-3d:openapi-v1:POST /image-to-3d"], path)
            undeclared = self.run_cli([], path, body="## 背景\n\nx\n")
        self.assertEqual(real[0], 2)
        self.assertIn("already real", real[2])
        self.assertEqual(uncovered[0], 2)
        self.assertIn("step 'remesh' sends POST /remesh (openapi-v1)", uncovered[2])
        self.assertEqual(versions[0], 2)
        self.assertIn("(openapi-v1)", versions[2])
        self.assertEqual(undeclared[0], 2)
        self.assertIn("has no 「真实调用」 section", undeclared[2])

    def test_the_notice_for_real_entries_reads_the_injected_register(self):
        walked = dict(REGISTER["entries"][2], id="meshy-x/walked")
        with Directory() as directory:
            path = os.path.join(directory, "register.json")
            with open(path, "w", encoding="utf-8") as handle:
                json.dump({"version": 1, "entries": REGISTER["entries"] + [walked]}, handle)
            _, _, err = self.run_cli(["--step-endpoint", "image-to-3d:openapi-v2:POST /image-to-3d"], path)
        self.assertIn("NOTICE: step 'image-to-3d' sends POST /image-to-3d", err)
        self.assertIn("meshy-x/walked", err)

    def test_backfilling_the_real_register_does_not_change_a_case_that_owns_its_register(self):
        # The case this Issue is about: every 3D entry of the repository's register turns real. The guard then refuses
        # the entries a case wrote against ("already real"), but a case on a register of its own is the same as before.
        real = guard.load_register(guard.DEFAULT_REGISTER)
        backfilled = [dict(entry, status="real") if entry["provider"] in guard.THREE_D_PROVIDERS else entry
                      for entry in real.values()]
        first = next((entry["id"] for entry in backfilled if entry["provider"] == "meshy"), None)
        if first is None:
            self.skipTest("the repository's register has no meshy entry")
        with Directory() as directory:
            flipped = os.path.join(directory, "flipped.json")
            with open(flipped, "w", encoding="utf-8") as handle:
                json.dump({"version": 1, "entries": backfilled}, handle)
            own = write_register(directory)
            before = self.run_cli(["--step-endpoint", "image-to-3d:openapi-v2:POST /image-to-3d"], own)
            stale = self.run_cli([], None, default=flipped, entry=first, body=DECLARED.replace("meshy-x/gap-entry", first))
            after = self.run_cli(["--step-endpoint", "image-to-3d:openapi-v2:POST /image-to-3d"], own, default=flipped)
        self.assertEqual(stale[0], 2)
        self.assertIn("already real", stale[2])
        self.assertEqual(before, after)
        self.assertEqual(before[0], 0, before[2])

    def test_a_guard_process_with_a_synthetic_register_reads_the_issue_through_gh_only(self):
        # The way the Go official run calls it: a subprocess, a synthetic register, gh on PATH (a stand-in here).
        if sys.platform == "win32":
            self.skipTest("the gh stand-in is a shell script")
        with Directory() as directory:
            path = write_register(directory)
            bin_dir = os.path.join(directory, "bin")
            os.mkdir(bin_dir)
            body = os.path.join(directory, "body.md")
            with open(body, "w", encoding="utf-8") as handle:
                handle.write(DECLARED)
            gh = os.path.join(bin_dir, "gh")
            with open(gh, "w", encoding="utf-8") as handle:
                handle.write(f"#!/bin/sh\ncat '{body}'\n")
            os.chmod(gh, 0o700)
            environment = {**os.environ, "PATH": bin_dir + os.pathsep + os.environ.get("PATH", "")}
            environment.pop("ART_AI_LIVE_ISSUE", None)
            environment.pop("ART_AI_LIVE_REGISTER", None)
            environment.pop("ART_AI_LIVE_ACK", None)
            result = subprocess.run([sys.executable, str(SMOKE / "live_guard.py"), "require", "--provider=meshy",
                                     "--live-issue=1", "--live-register=meshy-x/gap-entry", f"--register={path}",
                                     "--step-endpoint=image-to-3d:openapi-v2:POST /image-to-3d"],
                                    env=environment, capture_output=True, text=True, timeout=60)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("declared in Issue #1: meshy-x/gap-entry", result.stdout)


class CoverageTest(unittest.TestCase):
    """The declaration covers the calls that are sent (#1004): each endpoint must be one of a declared entry's."""

    def setUp(self):
        directory = Directory()
        self.path = write_register(directory.__enter__())
        self.addCleanup(directory.__exit__, None, None, None)

    def problems(self, endpoints, entries=("meshy-x/gap-entry",), body=DECLARED):
        return guard.declared_live_3d_problems("meshy", None, "1004", list(entries), self.path, issue(body), endpoints)

    def test_a_covered_endpoint_passes(self):
        self.assertEqual(self.problems([("t25_image", "v2", "POST /image-to-3d")]), [])
        self.assertEqual(self.problems([("t25_image", None, "POST /image-to-3d")]), [])
        self.assertEqual(self.problems([("a", "v2", "POST /image-to-3d"), ("b", "v1", "POST /remesh")],
                                       entries=("meshy-x/gap-entry", "meshy-x/constructed-entry")), [])

    def test_an_endpoint_no_declared_entry_lists_is_refused_by_step(self):
        problems = self.problems([("remesh", "v1", "POST /remesh")])
        self.assertEqual(len(problems), 1)
        self.assertIn("step 'remesh' sends POST /remesh (v1)", problems[0])

    def test_the_api_version_must_match_so_a_v1_entry_does_not_declare_a_v2_call(self):
        self.assertIn("(v1)", self.problems([("t25_image", "v1", "POST /image-to-3d")])[0])
        self.assertIn("(v2)", self.problems([("remesh", "v2", "POST /remesh")], entries=("meshy-x/constructed-entry",))[0])

    def test_a_real_entry_never_covers_a_call(self):
        problems = self.problems([("t25_image", "v2", "POST /image-to-3d")], entries=("meshy-x/real-entry",))
        self.assertIn("already real", problems[0])

    def test_without_endpoints_nothing_extra_is_checked(self):
        self.assertEqual(self.problems([]), [])

    def test_an_owner_provider_must_match_the_covering_entry(self):
        # A script that submits to several Providers (smoke-l4) binds each call to its own Provider's entries.
        body = DECLARED.replace("`meshy-x/constructed-entry`", "`meshy-x/constructed-entry`、`tripo-x/gap-entry`")
        both = ("meshy-x/gap-entry", "tripo-x/gap-entry")
        ok = guard.declared_live_3d_problems(None, None, "1004", list(both), self.path, issue(body),
                                             [("meshy", "v2", "POST /image-to-3d", "meshy"), ("tripo", None, "POST /task", "tripo")])
        self.assertEqual(ok, [])
        wrong = guard.declared_live_3d_problems(None, None, "1004", ["tripo-x/gap-entry"], self.path, issue(body),
                                                [("meshy", None, "POST /task", "meshy")])
        self.assertEqual(len(wrong), 1)
        self.assertIn("step 'meshy' sends POST /task", wrong[0])


    def test_the_ticket_note_says_the_declaration_is_not_a_bound(self):
        note = guard.ticket_note({"issue": 1004, "register_entries": ["a", "b"]})
        for text in ("Issue #1004", "a, b", "a ticket to run", "not a bound"):
            self.assertIn(text, note)
        self.assertIn("ticket to run", guard.refusal_message(["x"], agent_driven=True))
        # An endpoint-bound script does bound its calls: its refusal does not say the declaration is only a ticket.
        self.assertNotIn("ticket to run", guard.refusal_message(["x"]))

    def test_only_an_agent_driven_refusal_carries_the_ticket_note(self):
        agent = guard.check_arguments(argparse.Namespace(live_issue=None, live_register=[]), {})[1]
        self.assertIn("ticket to run", agent)
        for options in ({"provider": "meshy"}, {"endpoints": [("s", None, "POST /x")]}):
            refusal = guard.check_arguments(argparse.Namespace(live_issue=None, live_register=[]), {}, **options)[1]
            self.assertIn("refusing to run", refusal)
            self.assertNotIn("ticket to run", refusal)


class FencedCodeTest(unittest.TestCase):
    def test_a_comment_line_in_a_code_block_is_not_a_heading(self):
        body = ("## 真实调用\n\n```bash\n# run the declared step\npython3 x.py --only t25_image\n```\n\n"
                "- 缺口：`meshy-x/gap-entry`\n- 是否允许走真实：允许\n\n## 验收\n\ny\n")
        section = guard.declared_section(body)
        self.assertIn("是否允许走真实：允许", section)
        self.assertIn("meshy-x/gap-entry", section)
        self.assertNotIn("验收", section)
        self.assertIsNone(guard.declared_section("```\n# 真实调用\n是否允许走真实：允许\n```\n"))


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
tripo = load("smoke_l5_tripo_1004", "smoke-l5-tripo-endpoints.py")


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
        entry = {"id": "hyper3d-x/rodin", "provider": "hyper3d", "api": "api-v2", "endpoints": ["POST /rodin"], "status": "gap"}
        body = f"## 真实调用\n\n{entry['id']}\n是否允许走真实：允许\n"
        with Directory() as directory:
            register = temp_register(directory, [entry])
            with mock.patch.object(guard, "DEFAULT_REGISTER", register), mock.patch.object(guard, "read_issue_body", lambda n: body):
                with contextlib.redirect_stdout(io.StringIO()):
                    code = hyper3d.main(["--live", "--live-issue", "#1004", "--live-register", entry["id"], "--only", "text",
                                         "--report", directory], {**ENV, **LIVE_SWITCHES})
            with open(os.path.join(directory, f"{hyper3d.NAME}-evidence.json"), encoding="utf-8") as handle:
                evidence = json.load(handle)
        self.assertEqual(code, 1)  # the loopback BASE refuses the login; nothing was sent upstream
        self.assertEqual(evidence["live_declaration"], {"issue": 1004, "register_entries": [entry["id"]]})

# ------------------------------------------------------------------ an endpoint chain binds the calls it sends

def temp_register(directory, entries):
    path = os.path.join(directory, "register.json")
    with open(path, "w", encoding="utf-8") as handle:
        json.dump({"version": 1, "entries": entries}, handle)
    return path


class BoundRunTest(unittest.TestCase):
    """smoke-l5-{meshy,hyper3d,tripo}: on a live target the steps are chosen with --only and each 3D step's create
    endpoint (from the Catalog) must be in a declared entry. The loopback BASE refuses the login, so a run that
    passes the guard ends with exit 1 and nothing is sent upstream."""

    def run_chain(self, module, argv, entries, body=None):
        entry_ids = [entry["id"] for entry in entries]
        body = body if body is not None else "## 真实调用\n\n" + "\n".join(entry_ids) + "\n是否允许走真实：允许\n"
        err = io.StringIO()
        with Directory() as directory:
            register = temp_register(directory, entries)
            with mock.patch.object(guard, "DEFAULT_REGISTER", register), mock.patch.object(guard, "read_issue_body", lambda n: body):
                with contextlib.redirect_stdout(io.StringIO()) as out, contextlib.redirect_stderr(err):
                    code = module.main(["--live", "--live-issue", "1004", *[x for e in entry_ids for x in ("--live-register", e)],
                                        "--report", directory, *argv], {**ENV, **LIVE_SWITCHES})
            evidence = None
            path = os.path.join(directory, f"{module.NAME}-evidence.json")
            if os.path.exists(path):
                with open(path, encoding="utf-8") as handle:
                    evidence = json.load(handle)
        return code, out.getvalue(), err.getvalue(), evidence

    def test_a_whole_chain_is_never_the_default(self):
        entry = {"id": "hyper3d-x/rodin", "provider": "hyper3d", "api": "api-v2", "endpoints": ["POST /rodin"], "status": "gap"}
        code, _, err, _ = self.run_chain(hyper3d, [], [entry])
        self.assertEqual(code, 2)
        self.assertIn("--only", err)
        self.assertIn("not a whole chain", err)

    def test_an_undeclared_whole_chain_reports_the_missing_declaration_first(self):
        result = subprocess.run([sys.executable, str(SMOKE / "smoke-l5-hyper3d.py"), "--live"],
                                env={**ENV, **LIVE_SWITCHES}, capture_output=True, text=True, timeout=120)
        self.assertEqual(result.returncode, 2)
        self.assertIn("a real 3D call needs a declaration", result.stderr)

    def test_a_selected_step_whose_endpoint_is_declared_runs_and_the_evidence_binds_it(self):
        entry = {"id": "hyper3d-x/rodin", "provider": "hyper3d", "api": "api-v2", "endpoints": ["POST /rodin"], "status": "gap"}
        code, out, err, evidence = self.run_chain(hyper3d, ["--only", "text"], [entry])
        self.assertEqual((code, err), (1, ""))
        self.assertIn("text -> POST /rodin", out)
        self.assertEqual(evidence["live_declaration"], {"issue": 1004, "register_entries": ["hyper3d-x/rodin"]})
        self.assertEqual(evidence["live_bound_steps"], {"text": "POST /rodin"})

    def test_a_selected_step_whose_endpoint_is_not_declared_is_refused(self):
        entry = {"id": "hyper3d-x/rodin", "provider": "hyper3d", "api": "api-v2", "endpoints": ["POST /rodin"], "status": "gap"}
        code, out, err, _ = self.run_chain(hyper3d, ["--only", "text,texture"], [entry])
        self.assertEqual(code, 2)
        self.assertIn("step 'texture' sends POST /rodin_texture_only", err)
        self.assertEqual(out, "")

    def test_meshy_v1_entry_does_not_declare_a_v2_job(self):
        v1 = {"id": "meshy-x/v1", "provider": "meshy", "api": "openapi-v1", "endpoints": ["POST /image-to-3d"], "status": "gap"}
        v2 = dict(v1, id="meshy-x/v2", api="openapi-v2")
        code, _, err, _ = self.run_chain(meshy, ["--only", "t25_image", "--seed", "t2i=a"], [v1])
        self.assertEqual(code, 2)
        self.assertIn("step 't25_image' sends POST /image-to-3d (v2)", err)
        code, _, err, _ = self.run_chain(meshy, ["--only", "t25_image", "--seed", "t2i=a"], [v2])
        self.assertEqual((code, err), (1, ""))

    def test_the_2d_steps_of_a_selection_bind_nothing(self):
        v2 = {"id": "meshy-x/v2", "provider": "meshy", "api": "openapi-v2", "endpoints": ["POST /image-to-3d"], "status": "gap"}
        code, out, err, evidence = self.run_chain(meshy, ["--only", "t2i,i2i,t25_image"], [v2])
        self.assertEqual((code, err), (1, ""))
        self.assertEqual(evidence["live_bound_steps"], {"t25_image": "POST /image-to-3d"})

    def test_a_tripo_step_binds_its_create_endpoint(self):
        # the text step also makes the service send POST /models/convert (#1022), so the entry lists it too
        entry = {"id": "tripo-x/text", "provider": "tripo", "api": "v3",
                 "endpoints": ["POST /generation/text-to-model", "POST /models/convert"], "status": "constructed"}
        code, _, err, evidence = self.run_chain(tripo, ["--only", "text_geo"], [entry])
        self.assertEqual((code, err), (1, ""))
        self.assertEqual(evidence["live_bound_steps"], {"text_geo": "POST /generation/text-to-model"})
        code, _, err, _ = self.run_chain(tripo, ["--only", "text_geo,i2mv"], [entry])
        self.assertEqual(code, 2)
        self.assertIn("step 'i2mv' sends POST /generation/image-to-multiview", err)

    def test_the_bindings_are_read_from_the_target_revisions_catalog(self):
        result = lambda code: types.SimpleNamespace(returncode=code)  # noqa: E731
        self.assertIsNone(engine.target_catalog_problem({}))
        self.assertIsNone(engine.target_catalog_problem({"EXPECT_SHA": "abc"}, run=lambda *a, **k: result(0)))
        self.assertIn("differs from the target revision", engine.target_catalog_problem({"EXPECT_SHA": "abc"},
                                                                                        run=lambda *a, **k: result(1)))
        self.assertIn("fetch it first", engine.target_catalog_problem({"EXPECT_SHA": "abc"}, run=lambda *a, **k: result(128)))

    def test_a_target_on_another_catalog_refuses_before_a_request(self):
        entry = {"id": "hyper3d-x/rodin", "provider": "hyper3d", "api": "api-v2", "endpoints": ["POST /rodin"], "status": "gap"}
        with mock.patch.object(engine, "target_catalog_problem", lambda environ: "the checkout's Catalog differs"):
            code, out, err, _ = self.run_chain(hyper3d, ["--only", "text"], [entry])
        self.assertEqual(code, 2)
        self.assertIn("the checkout's Catalog differs", err)
        self.assertEqual(out, "")

    def test_a_bound_endpoint_with_real_entries_is_named(self):
        real = {"id": "hyper3d-x/real", "provider": "hyper3d", "api": "api-v2", "endpoints": ["POST /rodin"], "status": "real"}
        gap = dict(real, id="hyper3d-x/gap", status="gap")
        register = {entry["id"]: entry for entry in (real, gap)}
        self.assertEqual(engine.real_entries_on([("text", None, "POST /rodin")], "hyper3d", register),
                         {"text": ["hyper3d-x/real"]})
        self.assertEqual(engine.real_entries_on([("text", None, "POST /rodin")], "meshy", register), {})
        body = "## 真实调用\n\nhyper3d-x/gap\n是否允许走真实：允许\n"
        with Directory() as directory:
            path = temp_register(directory, [gap, real])
            with mock.patch.object(guard, "DEFAULT_REGISTER", path), mock.patch.object(guard, "read_issue_body", lambda n: body):
                with contextlib.redirect_stdout(io.StringIO()) as out, contextlib.redirect_stderr(io.StringIO()) as err:
                    code = hyper3d.main(["--live", "--live-issue", "1004", "--live-register", "hyper3d-x/gap",
                                         "--only", "text"], {**ENV, **LIVE_SWITCHES})
        out, err = out.getvalue(), err.getvalue()
        self.assertEqual((code, err), (1, ""))
        self.assertIn("NOTICE: step text: its endpoint already has real register entries (hyper3d-x/real)", out)

    def test_every_3d_step_of_the_three_chains_has_a_catalog_endpoint_some_register_entry_lists(self):
        register = guard.load_register(guard.DEFAULT_REGISTER)
        for module in (meshy, hyper3d, tripo):
            for step in module.steps():
                if step.capability in engine.TWO_D_CAPABILITIES:
                    continue
                found = engine.live_endpoint(step.offering)
                self.assertIsNotNone(found, (module.NAME, step.name))
                version, endpoint = found
                self.assertTrue(any(entry["provider"] == module.PROVIDER and endpoint in entry["endpoints"]
                                    and (not version or entry["api"].endswith(version)) for entry in register.values()),
                                (module.NAME, step.name, found))


if __name__ == "__main__":
    unittest.main()
