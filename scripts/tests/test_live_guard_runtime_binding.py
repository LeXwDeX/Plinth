#!/usr/bin/env python3
"""Offline tests for the three gaps the real-3D entry guard left (#1022, #1004 review leftovers):

  1. a Tripo step also makes the service send the paid POST /models/convert: bound with the step (declared, or a NOTICE
     when only already-real entries list it, else refused), in the endpoint chain, in smoke-l4 and in `live_guard.py
     require --offering`;
  2. smoke-l5-astra-tools.py works in manual approval mode and never approves a card;
  3. smoke-l2-livemodel.sh binds the 3D model it selects at run time (L2_APPROVE_3D=1) to its Catalog endpoints before
     any session or approval.

#1037 (leftovers of the #1022 review) adds three more: the L2 approval also checks the card's model against the bound
model, one step may carry several accompanying calls in the endpoint-chain evidence, and the astra script that cannot
list the pending cards fails a check and still writes its evidence instead of crashing.

The registers here are synthetic (the statuses of the real register.json do not matter), no gh and no network: the Issue
reader is injected or a fake `gh` on PATH, the shell script talks to a loopback stub. Nothing here reaches an upstream.
"""
import contextlib
import http.server
import importlib.util
import io
import json
import os
import pathlib
import shutil
import stat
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

import l5_common as common  # noqa: E402
import l5_endpoints as engine  # noqa: E402
import live_guard as guard  # noqa: E402

TRIPO_FULL = "tripo/tripo-v3.1-full/text-to-3d"
TRIPO_P2 = "tripo/tripo-p2/text-to-3d"
MESHY_3D = "meshy/meshy-7.5/text-to-3d"
MESHY_2D = "meshy/nano-banana-pro/text-to-image"
OPENAI_2D = "openai/gpt-image-2/text-to-image"
CREATE = "POST /generation/text-to-model"
CONVERT = "POST /models/convert"
OTHER_CALL = "POST /models/other"
LIVE = {"ART_AI_UPSTREAM_SHAPE": "live", "ART_AI_LIVE_ACK": "1"}
ENV = {"PATH": os.environ.get("PATH", ""), "BASE": "http://127.0.0.1:1", "ADMIN_USERNAME": "u", "ADMIN_PASSWORD": "p",
       "PYTHONDONTWRITEBYTECODE": "1"}


def entry(entry_id, provider, endpoints, status, api="v3"):
    return {"id": entry_id, "provider": provider, "api": api, "endpoints": endpoints, "status": status}


CREATE_GAP = entry("tripo-x/create", "tripo", [CREATE], "gap")
CONVERT_GAP = entry("tripo-x/convert-gap", "tripo", [CONVERT], "gap")
CONVERT_REAL = entry("tripo-x/convert-real", "tripo", [CONVERT], "real")
BOTH_GAP = entry("tripo-x/both", "tripo", [CREATE, CONVERT], "constructed")
MESHY_GAP = entry("meshy-x/create", "meshy", ["POST /text-to-3d"], "gap", api="openapi-v2")


def body_for(*ids):
    return "## 真实调用\n\n" + "\n".join(f"- `{item}`" for item in ids) + "\n- 是否允许走真实：允许\n"


class Directory:
    def __enter__(self):
        self.manager = tempfile.TemporaryDirectory()
        return self.manager.__enter__()

    def __exit__(self, *exc):
        return self.manager.__exit__(*exc)


def write_register(directory, entries):
    path = os.path.join(directory, "register.json")
    with open(path, "w", encoding="utf-8") as handle:
        json.dump({"version": 1, "entries": entries}, handle)
    return path


def run_cli(argv, entries, body):
    """live_guard.py require ... in process, with a synthetic register and Issue: (code, stdout, stderr)."""
    out, err = io.StringIO(), io.StringIO()
    with Directory() as directory:
        path = write_register(directory, entries)
        with mock.patch.object(guard, "DEFAULT_REGISTER", path), mock.patch.object(guard, "read_issue_body", lambda n: body):
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                code = guard.main(["require", "--live-issue", "1022", *argv], {})
    return code, out.getvalue(), err.getvalue()


class CatalogFactsTest(unittest.TestCase):
    """The bindings come from the Catalog; these are the facts the other tests stand on."""

    def test_a_tripo_generation_offering_sends_convert_after_create(self):
        binding = guard.offering_binding(TRIPO_FULL)
        self.assertEqual((binding["provider"], binding["create"], binding["accompanying"]), ("tripo", CREATE, [CONVERT]))

    def test_p2_has_no_convert_endpoint_and_other_providers_have_none(self):
        self.assertEqual(guard.accompanying_endpoints(TRIPO_P2), [])
        self.assertEqual(guard.accompanying_endpoints(MESHY_3D), [])
        self.assertEqual(guard.accompanying_endpoints("hyper3d/rodin-gen-2.5/text-to-3d"), [])
        self.assertEqual(guard.accompanying_endpoints("no/such/offering"), [])

    def test_every_tripo_offering_that_exports_formats_declares_the_convert_endpoint_the_guard_binds(self):
        # The binding follows provider_options.convert_endpoint; this fails if an Offering that has native_conversion
        # (the service sends models/convert for it) ever loses the endpoint the binding is read from.
        for offering_id, offering in guard.catalog_offerings().items():
            options = offering.get("provider_options") or {}
            if offering.get("provider_id") == "tripo" and options.get("native_conversion"):
                self.assertEqual(guard.accompanying_endpoints(offering_id), ["POST /" + options["convert_endpoint"].strip("/")],
                                 offering_id)

    def test_every_offering_id_starts_with_its_provider_id(self):
        # offering_binding and smoke-l2-livemodel.sh fall back to the id prefix when provider_id is missing, and the L2
        # approval compares the card's provider_id with the bound Offering's: both stand on this.
        for offering_id, offering in guard.catalog_offerings().items():
            self.assertEqual(offering.get("provider_id"), offering_id.split("/")[0], offering_id)


class AccompanyingProblemsTest(unittest.TestCase):
    def problems(self, entries, declared, accompanying, provider="tripo"):
        with Directory() as directory:
            path = write_register(directory, entries)
            return guard.declared_live_3d_problems(provider, None, "1022", list(declared), path,
                                                   lambda n: body_for(*declared), endpoints=[("text", None, CREATE)],
                                                   accompanying=accompanying)

    WANT = [("text", None, CONVERT)]

    def test_declared_by_an_entry_that_is_not_real_passes(self):
        self.assertEqual(self.problems([BOTH_GAP], ["tripo-x/both"], self.WANT), [])

    def test_only_already_real_entries_list_it_passes_the_check_and_is_left_to_a_notice(self):
        self.assertEqual(self.problems([CREATE_GAP, CONVERT_REAL], ["tripo-x/create"], self.WANT), [])

    def test_nobody_lists_it_is_refused_by_step(self):
        problems = self.problems([CREATE_GAP], ["tripo-x/create"], self.WANT)
        self.assertEqual(len(problems), 1)
        self.assertIn("step 'text' also sends POST /models/convert", problems[0])

    def test_an_undeclared_entry_that_is_not_real_does_not_cover_it(self):
        # CONVERT_GAP lists it but the Issue does not declare it: not allowed to run, and no entry is real
        self.assertEqual(len(self.problems([CREATE_GAP, CONVERT_GAP], ["tripo-x/create"], self.WANT)), 1)

    def test_a_real_entry_of_another_provider_is_not_cover(self):
        other = entry("meshy-x/convert-real", "meshy", [CONVERT], "real", api="openapi-v1")
        self.assertEqual(len(self.problems([CREATE_GAP, other], ["tripo-x/create"], self.WANT)), 1)

    def test_the_api_version_must_match(self):
        self.assertEqual(len(self.problems([CREATE_GAP, CONVERT_REAL], ["tripo-x/create"], [("text", "v9", CONVERT)])), 1)
        self.assertEqual(self.problems([CREATE_GAP, CONVERT_REAL], ["tripo-x/create"], [("text", "v3", CONVERT)]), [])

    def test_nothing_accompanying_checks_nothing_extra(self):
        self.assertEqual(self.problems([CREATE_GAP], ["tripo-x/create"], []), [])

    def test_the_refusal_of_a_bound_script_is_not_the_agent_driven_ticket_note(self):
        with Directory() as directory:
            path = write_register(directory, [CREATE_GAP])
            with self.assertRaises(guard.Refusal) as caught:
                guard.require_declared_live_3d(None, None, "1022", ["tripo-x/create"], path, lambda n: body_for("tripo-x/create"),
                                               accompanying=[("text", None, CONVERT, "tripo")])
        self.assertNotIn("ticket to run", str(caught.exception))


class NoticeTest(unittest.TestCase):
    def test_a_real_entry_for_the_accompanying_call_is_a_notice(self):
        with Directory() as directory:
            path = write_register(directory, [CREATE_GAP, CONVERT_REAL, CONVERT_GAP])
            notices = guard.real_endpoint_notices("tripo", [("text", None, CONVERT)], path, accompanying=True)
            none = guard.real_endpoint_notices("meshy", [("text", None, CONVERT)], path, accompanying=True)
        self.assertEqual(len(notices), 1)
        self.assertIn("step 'text' also sends POST /models/convert", notices[0])
        self.assertIn("tripo-x/convert-real", notices[0])
        self.assertNotIn("convert-gap", notices[0])
        self.assertEqual(none, [])


class OfferingCliTest(unittest.TestCase):
    """live_guard.py require --offering ID: what the L2 shell calls once it has chosen its model."""

    def test_a_declared_create_and_convert_passes_without_a_notice(self):
        code, out, err = run_cli(["--offering", TRIPO_FULL, "--live-register", "tripo-x/both"], [BOTH_GAP, CONVERT_REAL],
                                 body_for("tripo-x/both"))
        self.assertEqual(code, 0, err)
        self.assertIn("declared in Issue #1022", out)

    def test_convert_only_in_real_entries_passes_with_a_notice(self):
        code, _, err = run_cli(["--offering", TRIPO_FULL, "--live-register", "tripo-x/create"], [CREATE_GAP, CONVERT_REAL],
                               body_for("tripo-x/create"))
        self.assertEqual(code, 0, err)
        self.assertIn(f"NOTICE: step '{TRIPO_FULL}' also sends POST /models/convert", err)
        self.assertIn("tripo-x/convert-real", err)

    def test_convert_nobody_lists_is_refused_and_names_the_step(self):
        code, out, err = run_cli(["--offering", TRIPO_FULL, "--live-register", "tripo-x/create"], [CREATE_GAP],
                                 body_for("tripo-x/create"))
        self.assertEqual((code, out), (2, ""))
        self.assertIn(f"step '{TRIPO_FULL}' also sends POST /models/convert", err)

    def test_an_offering_without_a_convert_endpoint_needs_only_its_create_call(self):
        code, _, err = run_cli(["--offering", TRIPO_P2, "--live-register", "tripo-x/create"], [CREATE_GAP],
                               body_for("tripo-x/create"))
        self.assertEqual(code, 0, err)
        self.assertNotIn("convert", err)

    def test_the_create_call_must_be_declared_too(self):
        code, _, err = run_cli(["--offering", MESHY_3D, "--live-register", "tripo-x/both"], [BOTH_GAP], body_for("tripo-x/both"))
        self.assertEqual(code, 2)
        self.assertIn("belongs to 'tripo', not 'meshy'", err)
        code, _, err = run_cli(["--offering", MESHY_3D, "--live-register", "meshy-x/create"],
                               [dict(MESHY_GAP, endpoints=["POST /remesh"])], body_for("meshy-x/create"))
        self.assertEqual(code, 2)
        self.assertIn(f"step '{MESHY_3D}' sends POST /text-to-3d (v2)", err)

    def test_a_declared_meshy_model_passes(self):
        code, _, err = run_cli(["--offering", MESHY_3D, "--live-register", "meshy-x/create"], [MESHY_GAP], body_for("meshy-x/create"))
        self.assertEqual(code, 0, err)

    def test_the_declaration_is_still_required(self):
        code, _, err = run_cli(["--offering", TRIPO_FULL], [BOTH_GAP], body_for("tripo-x/both"))
        self.assertEqual(code, 2)
        self.assertIn("no register entry given", err)
        code, _, err = run_cli(["--offering", TRIPO_FULL, "--live-register", "tripo-x/both"], [BOTH_GAP], "## 背景\n\nx\n")
        self.assertEqual(code, 2)
        self.assertIn("has no 「真实调用」 section", err)

    def test_a_2d_or_non_3d_offering_binds_nothing_and_is_not_stopped(self):
        for offering in (MESHY_2D, OPENAI_2D, "local/static-glb/to-gltf"):
            code, _, err = run_cli(["--offering", offering], [], "")
            self.assertEqual(code, 0, (offering, err))
            self.assertIn("nothing to declare", err)

    def test_an_unknown_offering_cannot_be_bound(self):
        code, _, err = run_cli(["--offering", "tripo/nope/text-to-3d", "--live-register", "tripo-x/both"], [BOTH_GAP],
                               body_for("tripo-x/both"))
        self.assertEqual(code, 2)
        self.assertIn("is not in the Catalog", err)

    def test_several_models_of_one_provider_are_each_bound_and_two_providers_are_refused(self):
        code, _, err = run_cli(["--offering", TRIPO_FULL, "--offering", TRIPO_P2, "--live-register", "tripo-x/both"],
                               [BOTH_GAP], body_for("tripo-x/both"))
        self.assertEqual(code, 0, err)
        code, _, err = run_cli(["--offering", TRIPO_FULL, "--offering", MESHY_3D, "--live-register", "tripo-x/both"],
                               [BOTH_GAP], body_for("tripo-x/both"))
        self.assertEqual(code, 2)
        self.assertIn("several Providers", err)

    def test_a_target_revision_whose_catalog_differs_is_refused(self):
        # The --offering bindings are read from this checkout's Catalog: as the endpoint chains and L4, EXPECT_SHA
        # naming a revision whose Catalog differs refuses the run.
        with mock.patch.object(guard, "target_catalog_problem", lambda environ: "the checkout's Catalog differs"):
            code, out, err = run_cli(["--offering", TRIPO_FULL, "--live-register", "tripo-x/both"], [BOTH_GAP],
                                     body_for("tripo-x/both"))
        self.assertEqual((code, out), (2, ""))
        self.assertIn("the checkout's Catalog differs", err)

    def test_a_target_revision_whose_catalog_differs_is_refused_for_a_2d_offering_too(self):
        # "2D, nothing to declare" is read from the same checkout's Catalog, so it is not trusted on a different target.
        with mock.patch.object(guard, "target_catalog_problem", lambda environ: "the checkout's Catalog differs"):
            code, out, err = run_cli(["--offering", MESHY_2D], [], "")
        self.assertEqual((code, out), (2, ""))
        self.assertIn("the checkout's Catalog differs", err)
        self.assertNotIn("nothing to declare", err)

    def test_a_provider_that_does_not_match_the_offering_is_refused(self):
        code, _, err = run_cli(["--provider", "meshy", "--offering", TRIPO_FULL, "--live-register", "tripo-x/both"], [BOTH_GAP],
                               body_for("tripo-x/both"))
        self.assertEqual(code, 2)
        self.assertIn("does not match", err)


# ------------------------------------------------------------------ the endpoint chain and smoke-l4


def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, SMOKE / filename)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


tripo = load("smoke_l5_tripo_1022", "smoke-l5-tripo-endpoints.py")
l4 = load("smoke_l4_1022", "smoke-l4-3d-isolation.py")


class ChainBindingTest(unittest.TestCase):
    def run_chain(self, argv, entries):
        ids = [item["id"] for item in entries if item["status"] != "real"]
        err = io.StringIO()
        with Directory() as directory:
            register = write_register(directory, entries)
            with mock.patch.object(guard, "DEFAULT_REGISTER", register), \
                    mock.patch.object(guard, "read_issue_body", lambda n: body_for(*ids)):
                with contextlib.redirect_stdout(io.StringIO()) as out, contextlib.redirect_stderr(err):
                    code = tripo.main(["--live", "--live-issue", "1022", *[x for i in ids for x in ("--live-register", i)],
                                       "--report", directory, *argv], {**ENV, **LIVE})
            path = os.path.join(directory, f"{tripo.NAME}-evidence.json")
            evidence = None
            if os.path.exists(path):
                with open(path, encoding="utf-8") as handle:
                    evidence = json.load(handle)
        return code, out.getvalue(), err.getvalue(), evidence

    def steps(self, names):
        wanted = set(names)
        chosen = [step for step in tripo.steps() if step.name in wanted]
        bindings, problem = engine.live_bindings(chosen, names)
        self.assertIsNone(problem)
        return engine.accompanying_bindings(chosen, bindings)

    def test_the_steps_that_export_formats_are_bound_to_convert_and_the_others_are_not(self):
        found = {label for label, _, _ in self.steps(["text_geo", "texture", "decimate", "rig_v3", "segment", "default_text"])}
        self.assertEqual(found, {"text_geo", "texture", "decimate", "rig_v3", "segment", "default_text"})
        # steps of an Offering without convert_endpoint, free steps and a convert Offering's own create call
        self.assertEqual(self.steps(["rig_check", "p2_text", "i2mv", "splat", "glb_to_stl", "retarget"]), [])

    def test_a_step_is_bound_only_when_it_is_sent(self):
        chosen = [step for step in tripo.steps() if step.name == "text_geo"]
        self.assertEqual(engine.accompanying_bindings(chosen, []), [])

    def test_a_tripo_step_whose_convert_is_declared_runs_and_the_evidence_binds_it(self):
        code, out, err, evidence = self.run_chain(["--only", "text_geo"], [BOTH_GAP])
        self.assertEqual((code, err), (1, ""))
        self.assertIn("text_geo -> POST /models/convert", out)
        self.assertEqual(evidence["live_accompanying_calls"], {"text_geo": [CONVERT]})
        self.assertEqual(evidence["live_bound_steps"], {"text_geo": CREATE})

    def test_convert_listed_by_real_entries_only_is_a_notice_not_a_refusal(self):
        code, out, err, _ = self.run_chain(["--only", "text_geo"], [CREATE_GAP, CONVERT_REAL])
        self.assertEqual((code, err), (1, ""))
        self.assertIn("NOTICE: step text_geo: it also sends its Offering's accompanying call", out)
        self.assertIn("tripo-x/convert-real", out)

    def test_convert_nobody_lists_is_refused_before_any_request(self):
        code, out, err, _ = self.run_chain(["--only", "text_geo"], [CREATE_GAP])
        self.assertEqual((code, out), (2, ""))
        self.assertIn("step 'text_geo' also sends POST /models/convert", err)

    def test_a_step_without_an_accompanying_call_is_not_asked_for_one(self):
        code, _, err, evidence = self.run_chain(["--only", "p2_text"], [CREATE_GAP])
        self.assertEqual((code, err), (1, ""))
        self.assertNotIn("live_accompanying_calls", evidence)

    # ---- #1037: one step may carry several accompanying calls; the evidence and the notices keep every one

    def with_two_accompanying(self):
        return mock.patch.object(guard, "accompanying_endpoints", lambda offering: [CONVERT, OTHER_CALL])

    def test_a_step_with_two_accompanying_calls_is_bound_to_both(self):
        chosen = [step for step in tripo.steps() if step.name == "text_geo"]
        bindings, problem = engine.live_bindings(chosen, ["text_geo"])
        self.assertIsNone(problem)
        with self.with_two_accompanying():
            found = engine.accompanying_bindings(chosen, bindings)
        self.assertEqual([(label, endpoint) for label, _, endpoint in found],
                         [("text_geo", CONVERT), ("text_geo", OTHER_CALL)])

    def test_the_evidence_keeps_every_accompanying_call_of_a_step(self):
        both = entry("tripo-x/both-two", "tripo", [CREATE, CONVERT, OTHER_CALL], "constructed")
        with self.with_two_accompanying():
            code, out, err, evidence = self.run_chain(["--only", "text_geo"], [both])
        self.assertEqual((code, err), (1, ""))
        self.assertEqual(evidence["live_accompanying_calls"], {"text_geo": [CONVERT, OTHER_CALL]})
        self.assertEqual(evidence["live_bound_steps"], {"text_geo": CREATE})
        self.assertIn(f"text_geo -> {CONVERT}, text_geo -> {OTHER_CALL}", out)

    def test_the_second_accompanying_call_of_a_step_is_checked_too(self):
        # only the first call is listed by a declared entry: the second one must refuse the run, naming the step
        with self.with_two_accompanying():
            code, out, err, _ = self.run_chain(["--only", "text_geo"], [BOTH_GAP])
        self.assertEqual((code, out), (2, ""))
        self.assertIn(f"step 'text_geo' also sends {OTHER_CALL}", err)
        self.assertNotIn(f"also sends {CONVERT}", err)

    def test_real_entries_of_every_accompanying_call_of_a_step_are_noticed(self):
        register = {"tripo-x/convert-real": CONVERT_REAL, "tripo-x/other-real": entry("tripo-x/other-real", "tripo", [OTHER_CALL], "real"),
                    "tripo-x/gap": CREATE_GAP}
        found = engine.real_entries_on([("text_geo", "v3", CONVERT), ("text_geo", "v3", OTHER_CALL)], "tripo", register)
        self.assertEqual(found, {"text_geo": ["tripo-x/convert-real", "tripo-x/other-real"]})

    def test_the_2d_steps_of_a_selection_bind_nothing_and_a_fake_target_is_not_guarded(self):
        result = subprocess.run([sys.executable, str(SMOKE / "smoke-l5-tripo-endpoints.py")],
                                env={**ENV, "ART_AI_UPSTREAM_SHAPE": "fake"}, capture_output=True, text=True, timeout=120)
        self.assertNotIn("a real 3D call needs a declaration", result.stderr)
        self.assertNotEqual(result.returncode, 2, result.stderr)


class IsolationBindingTest(unittest.TestCase):
    """smoke-l4: a Tripo run sends the same convert call, so it needs it declared too."""

    def run_l4(self, entries, providers="tripo"):
        ids = [item["id"] for item in entries if item["status"] != "real"]
        environment = {**ENV, **LIVE, "ART_AI_3D_PROVIDERS": providers}
        err = io.StringIO()
        with Directory() as directory:
            register = write_register(directory, entries)
            argv = ["smoke-l4-3d-isolation.py", "--live", "--live-issue", "1022", *[x for i in ids for x in ("--live-register", i)]]
            with mock.patch.object(guard, "DEFAULT_REGISTER", register), \
                    mock.patch.object(guard, "read_issue_body", lambda n: body_for(*ids)), \
                    mock.patch.object(sys, "argv", argv), mock.patch.dict(os.environ, environment, clear=True):
                os.environ.pop("ADMIN_USERNAME")  # a run that passes the guard stops before logging in
                os.environ.pop("ADMIN_PASSWORD")
                with contextlib.redirect_stdout(io.StringIO()) as out, contextlib.redirect_stderr(err):
                    try:
                        l4.main()
                        code = 0
                    except SystemExit as stop:
                        code = stop.code
                    except RuntimeError as error:
                        code = f"RuntimeError: {error}"
        return code, out.getvalue(), err.getvalue()

    def test_convert_declared_runs_up_to_the_login(self):
        code, out, err = self.run_l4([BOTH_GAP])
        self.assertEqual(code, "RuntimeError: test environment admin credentials are unavailable", err)
        self.assertIn("tripo also sends POST /models/convert", out)

    def test_convert_listed_by_real_entries_only_is_a_notice(self):
        code, out, err = self.run_l4([CREATE_GAP, CONVERT_REAL])
        self.assertTrue(str(code).startswith("RuntimeError"), (code, err))
        self.assertIn("NOTICE: tripo: POST /models/convert already has real register entries (tripo-x/convert-real)", out)

    def test_convert_nobody_lists_is_refused_before_any_request(self):
        code, out, err = self.run_l4([CREATE_GAP])
        self.assertEqual((code, out), (2, ""))
        self.assertIn("step 'tripo' also sends POST /models/convert", err)

    def test_meshy_alone_needs_no_convert(self):
        code, _, err = self.run_l4([MESHY_GAP], providers="meshy")
        self.assertTrue(str(code).startswith("RuntimeError"), (code, err))


# ------------------------------------------------------------------ smoke-l5-astra-tools


class AstraClient:
    def call(self, method, path, body=None, **kwargs):
        if method == "GET" and path.endswith("/model"):
            return 200, {"chatModel": self.model, "chatModels": [{"id": "gpt-astra"}]}
        if method == "PUT" and path.endswith("/model"):
            self.model = body["chatModel"]
            return 200, {}
        return 404, {}

    model = "other"


class AstraLive:
    """The part of l5_common.Live the astra script uses, with pending cards the Agent left behind."""

    def __init__(self, cards, tasks=(), list_status=200, report_directory=None, schema_status=200, tasks_status=200,
                 replies=None, late_cards=None, sticky=True, finished=False):
        """`replies`: what each wait_reply call answers in turn (None = the turn never finished in time; a call past
        the list answers None; unset = the turn ends at once). `late_cards`: {wait_reply call index: cards}, raised by
        the Agent while that call waits. `list_status`: one status, or one per pending-approvals call (the last one
        repeats). `sticky`: a denied card leaves the pending list. `finished`: what turn_finished answers (the chat
        stream's done event; wait_reply also gives None for a turn that ended without a final message)."""
        self.client = AstraClient()
        self.tasks_status = tasks_status
        self.arguments = type("A", (), {"chat_model": "gpt-astra", "report": report_directory})()
        self.list_status = list_status
        self.replies = None if replies is None else list(replies)
        self.late_cards = late_cards or {}
        self.sticky = sticky
        self.finished = finished
        self.waits, self.list_calls = [], 0
        self.schema_status = schema_status
        self.cards = [dict(card) for card in cards]
        self.sessions, self.grants, self.plans = [], [], []
        self.task_list = list(tasks)

    def new_session(self, title="", approval="auto"):
        self.sessions.append(approval)
        return "s1"

    def offerings(self, capability):
        return [{"id": "x/y/image-to-3d", "model_id": "m3d", "available": True}]

    def send(self, session, content, domain, model, **extra):
        return 202, {}

    def wait_reply(self, session, timeout=None):
        index = len(self.waits)
        self.waits.append(timeout)
        self.cards.extend(dict(card) for card in self.late_cards.get(index, []))
        if self.replies is None:
            return {"content": "最便宜的是 m3d"}
        reply = self.replies[index] if index < len(self.replies) else None
        if isinstance(reply, Exception):  # the real wait_reply raises when the message list cannot be read
            raise reply
        return reply

    def turn_finished(self, session):
        return self.finished

    def messages(self, session):
        return [{"role": "assistant", "content": "最便宜的是 m3d",
                 "toolCalls": json.dumps([{"name": "list_offerings", "arguments": {}}])}]

    def tasks(self, session):
        common.require_ok(self.tasks_status, "list tasks")  # what the real Live does
        return self.task_list

    def pending_approvals(self, session):
        statuses = self.list_status if isinstance(self.list_status, (list, tuple)) else [self.list_status]
        status = statuses[min(self.list_calls, len(statuses) - 1)]
        self.list_calls += 1
        common.require_ok(status, "list pending approvals")  # what the real Live does
        return [card for card in self.cards if card.get("status") == "pending"]

    def settle(self, request_id):
        if self.sticky:
            for card in self.cards:
                if (card.get("request_id") or card.get("id")) == request_id:
                    card["status"] = "denied"

    def decide_grant(self, request_id, approve):
        common.require_ok(self.schema_status, "read product schema")  # the real Live reads the Schema first
        self.grants.append((request_id, approve))
        self.settle(request_id)
        return 200, {}

    def decide_plan(self, session, budget_id, approve):
        self.plans.append((budget_id, approve))
        self.settle(budget_id)
        return 200, {}


astra = load("smoke_l5_astra_1022", "smoke-l5-astra-tools.py")


class AstraToolsTest(unittest.TestCase):
    def run_body(self, cards=(), tasks=(), **options):
        live = AstraLive(cards, tasks, **options)
        report = common.Report("astra-test")
        with contextlib.redirect_stdout(io.StringIO()):
            astra.body(live, report)
        return live, report, [item["item"] for item in report.items if item["status"] == "FAIL"]

    def test_the_session_is_manual_and_a_clean_turn_has_nothing_to_deny(self):
        live, report, _ = self.run_body()
        self.assertEqual(live.sessions, ["manual"])
        self.assertEqual((live.grants, live.plans), ([], []))
        self.assertEqual(report.exit_code(), 0)

    def test_a_step_card_the_agent_raised_is_denied_never_approved_and_fails_the_run(self):
        card = {"request_id": "r1", "status": "pending", "capability": "image-to-3d", "kind": "step"}
        live, report, failed = self.run_body([card])
        self.assertEqual(live.grants, [("r1", False)])
        self.assertEqual(live.plans, [])
        self.assertEqual(failed, ["no approval card left pending (every one denied, none approved)"])

    def test_a_plan_card_is_denied_on_the_budget_route(self):
        card = {"request_id": "b1", "status": "pending", "kind": common.PLAN_KIND}
        live, report, _ = self.run_body([card])
        self.assertEqual(live.plans, [("b1", False)])
        self.assertEqual(live.grants, [])
        self.assertNotEqual(report.exit_code(), 0)

    def test_a_pending_list_that_cannot_be_read_is_a_failed_check_and_the_evidence_is_still_written(self):
        # #1037: the listing answered a non-2xx; this used to raise out of body() before the evidence was written
        card = {"request_id": "r1", "status": "pending", "capability": "image-to-3d", "kind": "step"}
        for status in (500, 403, 404):
            with self.subTest(status=status), Directory() as directory:
                live, report, failed = self.run_body([card], list_status=status, report_directory=directory)
                self.assertEqual(live.grants, [])  # nothing could be listed, so nothing was decided, nothing approved
                self.assertEqual(failed, ["pending approvals readable"])
                self.assertNotEqual(report.exit_code(), 0)
                detail = [item["detail"] for item in report.items if item["item"] == "pending approvals readable"][0]
                self.assertIn(f"HTTP {status}", detail)
                self.assertIn("deny", detail)  # tells the operator the cards were not denied
                path = os.path.join(directory, "smoke-l5-astra-tools-evidence.json")
                with open(path, encoding="utf-8") as handle:
                    evidence = json.load(handle)
                self.assertEqual(evidence["approval_cards_denied"], [])
                self.assertIn(f"HTTP {status}", evidence["approval_cards_unreadable"])
                # the other checks of the turn still ran after it
                self.assertIn("toolCalls include list_offerings", [item["item"] for item in report.items])

    def test_a_card_whose_decision_route_cannot_be_read_is_not_denied_and_the_evidence_is_still_written(self):
        card = {"request_id": "r1", "status": "pending", "capability": "image-to-3d", "kind": "step"}
        with Directory() as directory:
            live, report, failed = self.run_body([card], schema_status=500, report_directory=directory)
            with open(os.path.join(directory, "smoke-l5-astra-tools-evidence.json"), encoding="utf-8") as handle:
                evidence = json.load(handle)
        self.assertEqual(live.grants, [])
        self.assertEqual(evidence["approval_cards_denied"],
                         [{"kind": "step", "capability": "image-to-3d", "denied": False}])
        self.assertEqual(failed, ["no approval card left pending (every one denied, none approved)"])

    def test_the_cards_are_denied_before_a_later_read_can_raise(self):
        # #1037: the task list answering a non-2xx still raises out of body(), but the card is already denied
        card = {"request_id": "r1", "status": "pending", "capability": "image-to-3d", "kind": "step"}
        live = AstraLive([card], tasks_status=500)
        with contextlib.redirect_stdout(io.StringIO()), self.assertRaises(RuntimeError):
            astra.body(live, common.Report("astra-test"))
        self.assertEqual(live.grants, [("r1", False)])

    # ---- #1047: a card the Agent raises after wait_reply timed out

    CARD = {"request_id": "r1", "status": "pending", "capability": "image-to-3d", "kind": "step"}
    CARD_CHECK = "no approval card left pending (every one denied, none approved)"
    ANSWER = {"content": "最便宜的是 m3d"}

    def evidence_of(self, directory):
        with open(os.path.join(directory, "smoke-l5-astra-tools-evidence.json"), encoding="utf-8") as handle:
            return json.load(handle)

    def test_a_finished_turn_waits_once_and_does_not_settle(self):
        live, report, _ = self.run_body()
        self.assertEqual(live.waits, [None])
        self.assertEqual(live.list_calls, 1)

    def test_a_card_raised_while_the_turn_winds_down_after_the_timeout_is_denied(self):
        # the first wait timed out and nothing was pending then; the card appears during the bounded settle wait
        with Directory() as directory, mock.patch.object(astra, "TURN_SETTLE_TIMEOUT", 7):
            live, report, failed = self.run_body(replies=[None, self.ANSWER], late_cards={1: [self.CARD]},
                                                 report_directory=directory)
            evidence = self.evidence_of(directory)
        self.assertEqual(live.waits, [None, 7])  # the bound is the module constant
        self.assertEqual(live.grants, [("r1", False)])  # denied, never approved
        self.assertEqual(live.plans, [])
        self.assertEqual(live.list_calls, 2)  # listed again after the settle wait
        self.assertEqual(evidence["approval_cards_denied"], [{"kind": "step", "capability": "image-to-3d", "denied": True}])
        self.assertTrue(evidence["turn_timed_out"])
        self.assertTrue(evidence["turn_settled"])
        self.assertIn("turn finished", failed)  # the turn still overran its budget
        self.assertIn(self.CARD_CHECK, failed)  # the card check runs on the timeout path too
        self.assertNotEqual(report.exit_code(), 0)

    def test_a_plan_card_raised_late_is_denied_on_the_budget_route(self):
        plan = {"request_id": "b1", "status": "pending", "kind": common.PLAN_KIND}
        live, report, _ = self.run_body(replies=[None, self.ANSWER], late_cards={1: [plan]})
        self.assertEqual(live.plans, [("b1", False)])
        self.assertEqual(live.grants, [])

    def test_a_card_pending_at_the_timeout_is_denied_at_once_and_listed_once(self):
        live, report, _ = self.run_body([self.CARD], replies=[None, self.ANSWER])
        self.assertEqual(live.grants, [("r1", False)])  # the second pass found nothing left
        self.assertEqual(live.list_calls, 2)

    def test_a_card_denied_twice_over_is_one_entry_that_keeps_the_latest_outcome(self):
        # the denial does not stick (the card is pending again on the second listing) and the Schema cannot be read
        with Directory() as directory:
            live, report, failed = self.run_body([self.CARD], replies=[None, self.ANSWER], sticky=False,
                                                 schema_status=500, report_directory=directory)
            evidence = self.evidence_of(directory)
        self.assertEqual(evidence["approval_cards_denied"], [{"kind": "step", "capability": "image-to-3d", "denied": False}])
        self.assertIn(self.CARD_CHECK, failed)
        self.assertNotEqual(report.exit_code(), 0)

    def test_a_turn_still_running_after_the_bounded_wait_is_recorded_unsettled_and_fails(self):
        with Directory() as directory:
            live, report, failed = self.run_body(replies=[None, None], late_cards={1: [self.CARD]},
                                                 report_directory=directory)
            evidence = self.evidence_of(directory)
        self.assertEqual(live.grants, [("r1", False)])  # the last pass still denies what is there
        self.assertTrue(evidence["turn_timed_out"])
        self.assertFalse(evidence["turn_settled"])
        self.assertIn("turn finished", failed)
        detail = [item["detail"] for item in report.items if item["item"] == "turn finished"][0]
        self.assertIn("still running", detail)
        self.assertIn("deny", detail)  # a later card is the operator's to deny by hand
        self.assertNotEqual(report.exit_code(), 0)

    def test_a_card_that_cannot_be_denied_after_the_wait_is_recorded_undenied_and_fails(self):
        with Directory() as directory:
            live, report, failed = self.run_body(replies=[None, None], late_cards={1: [self.CARD]},
                                                 schema_status=500, report_directory=directory)
            evidence = self.evidence_of(directory)
        self.assertEqual(live.grants, [])
        self.assertEqual(evidence["approval_cards_denied"], [{"kind": "step", "capability": "image-to-3d", "denied": False}])
        self.assertIn(self.CARD_CHECK, failed)
        self.assertNotEqual(report.exit_code(), 0)

    def test_a_list_that_cannot_be_read_after_the_wait_is_a_failed_check_and_keeps_the_first_pass(self):
        with Directory() as directory:
            live, report, failed = self.run_body([self.CARD], replies=[None, self.ANSWER], list_status=[200, 500],
                                                 report_directory=directory)
            evidence = self.evidence_of(directory)
        self.assertEqual(live.grants, [("r1", False)])  # the first pass had already denied it
        self.assertIn("pending approvals readable", failed)
        self.assertEqual(evidence["approval_cards_denied"], [{"kind": "step", "capability": "image-to-3d", "denied": True}])
        self.assertIn("HTTP 500", evidence["approval_cards_unreadable"])
        detail = [item["detail"] for item in report.items if item["item"] == "pending approvals readable"][0]
        self.assertNotIn("none was denied", detail)  # the first pass did deny r1
        self.assertIn("deny it by hand", detail)
        self.assertNotEqual(report.exit_code(), 0)

    def test_a_turn_that_ended_without_a_final_message_is_recorded_settled(self):
        # wait_reply gives None for a done stream without a final message; the turn is over, not "still running"
        with Directory() as directory:
            live, report, failed = self.run_body(replies=[None, None], finished=True, report_directory=directory)
            evidence = self.evidence_of(directory)
        self.assertTrue(evidence["turn_settled"])
        detail = [item["detail"] for item in report.items if item["item"] == "turn finished"][0]
        self.assertNotIn("still running", detail)
        self.assertNotIn("ended during", detail)  # it may have ended before the settle wait began
        self.assertNotEqual(report.exit_code(), 0)

    def test_a_first_listing_that_fails_with_a_readable_second_one_still_checks_the_cards(self):
        with Directory() as directory:
            live, report, failed = self.run_body(replies=[None, self.ANSWER], late_cards={1: [self.CARD]},
                                                 list_status=[500, 200], report_directory=directory)
            evidence = self.evidence_of(directory)
        self.assertEqual(live.grants, [("r1", False)])  # the second pass listed and denied it
        self.assertIn("pending approvals readable", failed)  # the failed first listing is still a failed check
        detail = [item["detail"] for item in report.items if item["item"] == "pending approvals readable"][0]
        self.assertNotIn("none was denied", detail)
        self.assertIn(self.CARD_CHECK, failed)  # the card check ran on what the second pass listed
        self.assertIn("HTTP 500", evidence["approval_cards_unreadable"])
        self.assertNotEqual(report.exit_code(), 0)

    def test_the_timeout_path_also_checks_that_no_generation_task_was_created(self):
        task = {"id": "t1", "capability": "image-to-3d", "state": "queued"}
        live, report, failed = self.run_body(tasks=[task], replies=[None, self.ANSWER])
        self.assertIn("no generation task created (zero generation cost)", failed)

    def test_a_card_without_a_request_id_listed_twice_is_one_entry(self):
        card = {"status": "pending", "capability": "image-to-3d", "kind": "step"}
        with Directory() as directory:
            live, _, _ = self.run_body([card], replies=[None, self.ANSWER], sticky=False, report_directory=directory)
            evidence = self.evidence_of(directory)
        self.assertEqual(live.list_calls, 2)
        self.assertEqual(len(evidence["approval_cards_denied"]), 1)  # listed on both passes, recorded once

    def test_a_read_that_fails_during_the_settle_wait_still_denies_the_late_card_before_the_run_ends(self):
        failure = RuntimeError("list messages: HTTP 500")
        live = AstraLive([], replies=[None, failure], late_cards={1: [self.CARD]})
        with contextlib.redirect_stdout(io.StringIO()), self.assertRaises(RuntimeError):
            astra.body(live, common.Report("astra-test"))  # execute() records the raise as "script error"
        self.assertEqual(live.grants, [("r1", False)])  # denied, never approved, before the error ended the run
        self.assertEqual(live.list_calls, 2)

    def test_a_zero_settle_bound_skips_the_wait_and_the_second_pass(self):
        with mock.patch.object(astra, "TURN_SETTLE_TIMEOUT", 0):
            live, report, failed = self.run_body([self.CARD], replies=[None])
        self.assertEqual(live.waits, [None])
        self.assertEqual(live.list_calls, 1)
        self.assertEqual(live.grants, [("r1", False)])
        self.assertIn("turn finished", failed)

    def test_the_settle_bound_is_a_documented_constant_at_the_top_of_the_script(self):
        self.assertGreater(astra.TURN_SETTLE_TIMEOUT, 0)
        readme = (SMOKE / "README.md").read_text(encoding="utf-8")
        self.assertIn("TURN_SETTLE_TIMEOUT", readme)

    def test_a_readable_list_writes_the_evidence_without_an_unreadable_mark(self):
        with Directory() as directory:
            self.run_body(report_directory=directory)
            with open(os.path.join(directory, "smoke-l5-astra-tools-evidence.json"), encoding="utf-8") as handle:
                evidence = json.load(handle)
        self.assertNotIn("approval_cards_unreadable", evidence)

    def test_nothing_in_the_script_approves(self):
        source = (SMOKE / "smoke-l5-astra-tools.py").read_text(encoding="utf-8")
        self.assertNotIn("approve=True", source)
        self.assertNotIn('approval="auto"', source)
        self.assertIn("APPROVAL_MODE", source)

    def test_it_still_needs_no_3d_declaration(self):
        result = subprocess.run([sys.executable, str(SMOKE / "smoke-l5-astra-tools.py"), "--live"],
                                env={**ENV, **LIVE}, capture_output=True, text=True, timeout=120)
        self.assertNotIn("a real 3D call needs a declaration", result.stderr)
        self.assertNotEqual(result.returncode, 2, result.stderr)


# ------------------------------------------------------------------ smoke-l2-livemodel.sh


class Stub(http.server.BaseHTTPRequestHandler):
    """A loopback service for the L2 script: login, schema and Offerings answer. By default a session cannot be created
    (the run stops before part 1); with `full` set it plays the whole run: the first session is the 2D one (no card, its
    task SUCCEEDED), the next two (A, B) each hold one pending card `card` = (capability, provider_id), a card's task
    appears once it is approved, the fourth (C) answers. `decisions` records each (request_id, body) sent to the grants
    endpoint."""
    offerings = []
    offerings_status = 200
    log = []
    full = False
    card = ("text-to-3d", "tripo")
    card_model = "Tripo v3.1 Full"  # the card's `model`: the Offering's display name (None: the card has none)
    sessions = []
    decided = {}
    decisions = []

    def reply(self, status, payload):
        data = json.dumps(payload).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def handle_any(self):
        Stub.log.append(f"{self.command} {self.path}")
        length = int(self.headers.get("Content-Length") or 0)
        body = self.rfile.read(length).decode() if length else ""
        path, _, query = self.path.partition("?")
        parts = path.strip("/").split("/")
        if path == "/api/auth/login":
            self.reply(200, {})
        elif path == "/api/v1/schema":
            self.reply(200, {"schema": {"chat": {"api": {"fields": {"decision": "decision"}}}}})
        elif path == "/api/v1/offerings":
            self.reply(Stub.offerings_status, {"offerings": Stub.offerings})
        elif not Stub.full:
            self.reply(500, {})
        elif path == "/api/chat/sessions" and self.command == "POST":
            Stub.sessions.append(f"s{len(Stub.sessions) + 1}")
            self.reply(201, {"id": Stub.sessions[-1]})
        elif path.endswith("/approval"):
            mode = json.loads(body).get("approvalMode") if body else "budget"
            self.reply(200, {"approvalMode": mode, "estimatedCredits": 5})
        elif path.endswith("/messages"):
            self.reply(200, {"messageId": "m"} if self.command == "POST" else
                       {"messages": [{"role": "assistant", "content": "2"}]})
        elif path.endswith("/pending-approvals"):
            session = parts[-2]
            items = []
            if session in Stub.sessions[1:3]:
                request_id = "req-" + session
                items.append({"request_id": request_id, "capability": Stub.card[0], "provider_id": Stub.card[1],
                              "status": "decided" if request_id in Stub.decided else "pending"})
                if Stub.card_model is not None:
                    items[-1]["model"] = Stub.card_model
            self.reply(200, {"items": items})
        elif parts[:4] == ["api", "v1", "tasks", "grants"]:
            Stub.decided[parts[4]] = body
            Stub.decisions.append((parts[4], body))
            self.reply(200, {})
        elif path == "/api/v1/tasks":
            session = dict(item.partition("=")[::2] for item in query.split("&")).get("session_id", "")
            approved = '"approve"' in Stub.decided.get("req-" + session, "")
            done = Stub.sessions[:1] == [session] or approved
            self.reply(200, {"tasks": [{"state": "SUCCEEDED"}] if done else []})
        else:  # model3d lock, turn cancel
            self.reply(200, {})

    do_GET = do_POST = do_PUT = handle_any

    def log_message(self, *args):
        pass


FAKE_GH = """#!/bin/sh
cat "$GH_BODY_FILE"
"""


class L2RuntimeBindingTest(unittest.TestCase):
    """The shell script in a temporary copy of the tree (own register, own `gh`), against the loopback stub."""

    @classmethod
    def setUpClass(cls):
        cls.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Stub)
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()
        cls.base = f"http://127.0.0.1:{cls.server.server_address[1]}"

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.server.server_close()

    def setUp(self):
        manager = Directory()
        self.tree = manager.__enter__()
        self.addCleanup(manager.__exit__, None, None, None)
        smoke = os.path.join(self.tree, "scripts", "smoke")
        os.makedirs(smoke)
        for name in ("smoke-l2-livemodel.sh", "live_guard.py", "upstream_shape.py"):
            shutil.copy(SMOKE / name, smoke)
        os.makedirs(os.path.join(self.tree, "internal", "catalog"))
        shutil.copy(ROOT / "internal" / "catalog" / "default_catalog.json", os.path.join(self.tree, "internal", "catalog"))
        self.register_dir = os.path.join(self.tree, "internal", "testutil", "fakeupstream", "register")
        os.makedirs(self.register_dir)
        self.bin = os.path.join(self.tree, "bin")
        os.makedirs(self.bin)
        gh = os.path.join(self.bin, "gh")
        with open(gh, "w", encoding="utf-8") as handle:
            handle.write(FAKE_GH)
        os.chmod(gh, os.stat(gh).st_mode | stat.S_IXUSR)
        # the script waits with `sleep`; the stub answers at once, so the waits are skipped
        nap = os.path.join(self.bin, "sleep")
        with open(nap, "w", encoding="utf-8") as handle:
            handle.write("#!/bin/sh\nexit 0\n")
        os.chmod(nap, os.stat(nap).st_mode | stat.S_IXUSR)
        Stub.log, Stub.full, Stub.card, Stub.sessions, Stub.decided, Stub.decisions = (
            [], False, ("text-to-3d", "tripo"), [], {}, [])
        Stub.offerings_status = 200
        Stub.card_model = "Tripo v3.1 Full"
        Stub.offerings = [{"id": TRIPO_FULL, "provider_id": "tripo", "model_id": "tripo-v3.1-full",
                           "model_name": "Tripo v3.1 Full", "available": True,
                           "recommended": True, "estimated_credits": 25, "maximum_estimated_credits": 25},
                          {"id": TRIPO_P2, "provider_id": "tripo", "model_id": "tripo-p2", "model_name": "Tripo P2",
                           "available": True}]
        # the script's scratch files go to a private directory, not the shared /tmp/s2-* of a real run
        self.scratch = os.path.join(self.tree, "scratch")
        os.makedirs(self.scratch)

    def run_l2(self, entries, body, extra_env=None, argv=()):
        write_register(self.register_dir, entries)
        body_file = os.path.join(self.tree, "issue.md")
        with open(body_file, "w", encoding="utf-8") as handle:
            handle.write(body)
        environment = {**ENV, **LIVE, "BASE": self.base, "GH_BODY_FILE": body_file,
                       "PATH": self.bin + os.pathsep + os.environ.get("PATH", ""), "HOME": self.tree,
                       "S2_TMP": self.scratch,
                       **(extra_env or {})}
        declared = [x for item in entries if item["status"] != "real" for x in ("--live-register", item["id"])]
        return subprocess.run(["bash", os.path.join(self.tree, "scripts", "smoke", "smoke-l2-livemodel.sh"), "--live",
                               "--live-issue", "1022", *declared, *argv], env=environment, capture_output=True, text=True, timeout=120,
                              cwd=self.tree)

    def sessions_created(self):
        return [line for line in Stub.log if line.startswith("POST /api/chat/sessions")]

    def test_without_the_approve_flag_the_guard_is_not_called_and_2d_runs_on(self):
        result = self.run_l2([BOTH_GAP], "")
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)  # the stub cannot create the 2D session
        self.assertTrue(self.sessions_created())
        self.assertNotIn("refusing", result.stderr)

    def test_a_declared_model_passes_the_guard_and_the_run_goes_on_to_the_sessions(self):
        result = self.run_l2([BOTH_GAP], body_for("tripo-x/both"), {"L2_APPROVE_3D": "1"})
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertTrue(self.sessions_created())
        self.assertNotIn("refusing", result.stderr)

    def test_the_convert_call_nobody_lists_refuses_before_any_session(self):
        result = self.run_l2([CREATE_GAP], body_for("tripo-x/create"), {"L2_APPROVE_3D": "1"})
        self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
        self.assertIn(f"step '{TRIPO_FULL}' also sends POST /models/convert", result.stderr)
        self.assertEqual(self.sessions_created(), [])
        self.assertFalse([line for line in Stub.log if "/approval" in line or "/grants/" in line])

    def test_a_model_whose_create_endpoint_is_not_declared_refuses(self):
        other = entry("tripo-x/other", "tripo", ["POST /mesh/decimate"], "gap")
        result = self.run_l2([other], body_for("tripo-x/other"), {"L2_APPROVE_3D": "1"})
        self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
        self.assertIn("sends POST /generation/text-to-model", result.stderr)
        self.assertEqual(self.sessions_created(), [])

    def test_a_chosen_model_is_bound_not_the_first_one(self):
        # SMOKE_3D_MODEL picks tripo-p2 (no convert call): only its create endpoint has to be declared
        result = self.run_l2([CREATE_GAP], body_for("tripo-x/create"), {"L2_APPROVE_3D": "1", "SMOKE_3D_MODEL": "tripo-p2"})
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
        self.assertTrue(self.sessions_created())

    def test_a_model_the_offerings_do_not_list_cannot_be_bound(self):
        result = self.run_l2([BOTH_GAP], body_for("tripo-x/both"), {"L2_APPROVE_3D": "1", "SMOKE_3D_MODEL": "no-such-model"})
        self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
        self.assertIn("cannot be bound", result.stderr)
        self.assertEqual(self.sessions_created(), [])

    def test_an_unreadable_offering_list_refuses_instead_of_binding_a_stale_one(self):
        Stub.offerings_status = 500
        result = self.run_l2([BOTH_GAP], body_for("tripo-x/both"), {"L2_APPROVE_3D": "1"})
        self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
        self.assertIn("cannot be read (HTTP 500)", result.stderr)
        self.assertEqual(self.sessions_created(), [])

    def test_a_missing_declaration_refuses(self):
        result = self.run_l2([BOTH_GAP], "## 背景\n\nx\n", {"L2_APPROVE_3D": "1"})
        self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
        self.assertEqual(self.sessions_created(), [])

    def test_the_guard_test_only_register_option_is_refused(self):
        # #1032: the script forwards its arguments to live_guard.py require; a synthetic register that turns a real
        # entry back into a gap must not reach the guard from here.
        real = entry("tripo-x/both", "tripo", [CREATE, CONVERT], "real")
        synthetic = write_register(self.scratch, [BOTH_GAP])
        for argv in (["--register", synthetic], [f"--register={synthetic}"]):
            result = self.run_l2([real], body_for("tripo-x/both"), {"L2_APPROVE_3D": "1"},
                                 argv=["--live-register", "tripo-x/both", *argv])
            self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
            self.assertIn("--register is the guard's test-only option", result.stderr)
            self.assertEqual(self.sessions_created(), [])

    def test_a_meshy_2d_model_is_not_a_3d_call(self):
        Stub.offerings = [{"id": MESHY_2D, "model_id": "nano", "available": True}]
        result = self.run_l2([], "", {"L2_APPROVE_3D": "1", "SMOKE_3D_MODEL": "nano"})
        self.assertNotIn("refusing", result.stderr)
        self.assertEqual(result.returncode, 1, result.stdout + result.stderr)

    # ---- the approval step, run end to end against the stub (Stub.full): which card gets approved

    def approvals(self):
        return [request_id for request_id, body in Stub.decisions if '"approve"' in body]

    def run_full(self, card, entries=(BOTH_GAP,), body=None, extra_env=None, model="Tripo v3.1 Full"):
        Stub.full, Stub.card, Stub.card_model = True, card, model
        environment = {"L2_APPROVE_3D": "1", **(extra_env or {})}
        return self.run_l2(list(entries), body_for(*[item["id"] for item in entries]) if body is None else body,
                           environment)

    def test_a_text_to_3d_card_of_the_bound_provider_is_the_only_approval(self):
        result = self.run_full(("text-to-3d", "tripo"))
        self.assertEqual(self.approvals(), ["req-s2"], result.stdout + result.stderr)  # A only; B is denied
        self.assertIn("PUT /api/v1/chat/sessions/s2/model3d", Stub.log)
        self.assertIn("PASS: A 3D generation SUCCEEDED", result.stdout)

    def test_the_scratch_files_stay_in_the_private_directory(self):
        self.run_full(("text-to-3d", "tripo"))
        self.assertTrue(os.path.exists(os.path.join(self.scratch, "s2-cookies.txt")))
        self.assertTrue(os.path.exists(os.path.join(self.scratch, "s2-off.json")))

    def test_an_offering_list_without_provider_id_falls_back_to_the_id_prefix(self):
        for item in Stub.offerings:
            item.pop("provider_id")
        result = self.run_full(("text-to-3d", "tripo"))
        self.assertEqual(self.approvals(), ["req-s2"], result.stdout + result.stderr)

    def test_a_card_of_another_provider_is_not_approved(self):
        result = self.run_full(("text-to-3d", "meshy"))
        self.assertEqual(self.approvals(), [], result.stdout + result.stderr)
        self.assertIn("POST /api/chat/sessions/s2/turn/cancel", Stub.log)

    def test_an_image_to_3d_card_is_not_approved(self):
        # the run-time binding covered the text-to-3d Offerings only
        result = self.run_full(("image-to-3d", "tripo"))
        self.assertEqual(self.approvals(), [], result.stdout + result.stderr)

    # ---- #1037: the card's model must also be the bound model, not another model of the same Provider

    def test_a_card_of_another_model_of_the_bound_provider_is_not_approved(self):
        # the Agent ignored PUT model3d and picked tripo-p2: same Provider, same capability, a different model
        result = self.run_full(("text-to-3d", "tripo"), model="Tripo P2")
        self.assertEqual(self.approvals(), [], result.stdout + result.stderr)
        self.assertIn("POST /api/chat/sessions/s2/turn/cancel", Stub.log)
        self.assertIn("not approved", result.stdout)
        self.assertIn("'Tripo P2'", result.stdout)

    def test_a_card_without_a_model_is_not_approved(self):
        result = self.run_full(("text-to-3d", "tripo"), model=None)
        self.assertEqual(self.approvals(), [], result.stdout + result.stderr)
        self.assertIn("POST /api/chat/sessions/s2/turn/cancel", Stub.log)

    def test_the_card_model_is_the_display_name_with_the_model_id_as_the_server_falls_back_to(self):
        # the server fills the card's model with the Offering's model_name, and with model_id when it has no name
        for item in Stub.offerings:
            item.pop("model_name")
        result = self.run_full(("text-to-3d", "tripo"), model="tripo-v3.1-full")
        self.assertEqual(self.approvals(), ["req-s2"], result.stdout + result.stderr)

    def test_a_card_that_shows_the_name_when_the_offering_has_none_is_not_approved(self):
        for item in Stub.offerings:
            item.pop("model_name")
        result = self.run_full(("text-to-3d", "tripo"), model="Tripo v3.1 Full")
        self.assertEqual(self.approvals(), [], result.stdout + result.stderr)

    def test_a_display_name_shared_with_another_model_cannot_tell_them_apart_and_approves_nothing(self):
        for item in Stub.offerings:
            item["model_name"] = "Tripo"
        result = self.run_full(("text-to-3d", "tripo"), model="Tripo")
        self.assertEqual(self.approvals(), [], result.stdout + result.stderr)
        self.assertIn("POST /api/chat/sessions/s2/turn/cancel", Stub.log)

    def test_a_model_name_with_quotes_and_runs_of_spaces_is_read_whole_and_the_card_fields_do_not_shift(self):
        # pending_cards gives one space-separated "request_id capability provider_id" line per card; the model is read
        # on its own (card_model), so a name with quotes, a run of spaces and a trailing space reaches the comparison
        # whole and the provider and capability stay in place. Carried in that line instead, `read` would trim the
        # trailing space (or, before the provider, shift it) and the card of the bound model would not be approved.
        name = 'Tripo "v3.1"  Full '
        Stub.offerings[0]["model_name"] = name
        result = self.run_full(("text-to-3d", "tripo"), model=name)
        self.assertEqual(self.approvals(), ["req-s2"], result.stdout + result.stderr)
        # the comparison is exact: the same name with the run of spaces collapsed is another model's card
        Stub.log, Stub.sessions, Stub.decided, Stub.decisions = [], [], {}, []
        result = self.run_full(("text-to-3d", "tripo"), model='Tripo "v3.1" Full ')
        self.assertEqual(self.approvals(), [], result.stdout + result.stderr)
        self.assertIn("POST /api/chat/sessions/s2/turn/cancel", Stub.log)

    def test_a_card_without_a_provider_is_not_approved(self):
        result = self.run_full(("text-to-3d", ""))
        self.assertEqual(self.approvals(), [], result.stdout + result.stderr)

    def test_a_guard_that_bound_nothing_approves_nothing(self):
        # a 2D Offering under the chosen model: the guard passes without a declaration line, so no Provider is bound
        Stub.offerings = [{"id": MESHY_2D, "model_id": "nano", "available": True}]
        result = self.run_full(("text-to-3d", "meshy"), entries=(), body="", extra_env={"SMOKE_3D_MODEL": "nano"})
        self.assertEqual(self.approvals(), [], result.stdout + result.stderr)

    def test_without_the_approve_flag_nothing_is_approved_and_no_model_is_locked(self):
        Stub.full = True
        result = self.run_l2([BOTH_GAP], "")
        self.assertEqual(self.approvals(), [], result.stdout + result.stderr)
        self.assertFalse([line for line in Stub.log if line.endswith("/model3d")])
        self.assertIn("A canceled instead of approved", result.stdout)


if __name__ == "__main__":
    unittest.main()
