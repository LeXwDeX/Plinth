#!/usr/bin/env python3
"""Offline tests for the Meshy clean-up route confirmation (#1016, from the #1004 review).

The clean-up used to delete on the routes recorded in the evidence. Those routes come from the script's own table, so a
script run against a deployment whose Catalog differs (a new script on an old deployment) records the wrong route, and
the 404 of a DELETE on a wrong route read as "already deleted": the upstream job stayed, still billed or counted.

What is covered, with a loopback stub for both Plinth (GET /api/v1/schema) and Meshy (DELETE and read-only GET), no real
upstream, no register entry state:
  1. the evidence records the Catalog revision of the deployment that created the jobs and the revision of the script's
     own checkout;
  2. a clean-up whose deployment is not the one that created the jobs, whose script was built against another Catalog,
     or whose evidence records no revision (old evidence) sends no DELETE, names the jobs, says what to do and exits non-0;
  3. a 404 on DELETE is "gone" only after the other route of the same job (or nothing else to try) agrees; an unreadable
     or contradicting answer is reported and exits non-0.
"""
import contextlib
import http.server
import importlib.util
import io
import json
import os
import pathlib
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


def load(name, filename):
    spec = importlib.util.spec_from_file_location(name, SMOKE / filename)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


meshy = load("smoke_l5_meshy_endpoints_1016", "smoke-l5-meshy-endpoints.py")

REVISION = "2026-12-09.1000.1"


def stub(schema_status=200, revision=REVISION, deletes=None, reads=None):
    """A loopback server that is both Plinth (the public schema) and Meshy (DELETE, read-only GET). Returns (base, log):
    `log` collects (method, path); `deletes` and `reads` map a path to its status (default 200)."""
    log = []
    deletes, reads = deletes or {}, reads or {}

    class Handler(http.server.BaseHTTPRequestHandler):
        def answer(self, status, body=b""):
            self.send_response(status)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_DELETE(self):
            log.append(("DELETE", self.path))
            self.answer(deletes.get(self.path, 200))

        def do_GET(self):
            log.append(("GET", self.path))
            if self.path == "/api/v1/schema":
                body = json.dumps({"schema": {"revision": revision}}).encode()
                return self.answer(schema_status, body if schema_status == 200 else b"")
            self.answer(reads.get(self.path, 200))

        def log_message(self, *args):
            pass

    server = http.server.HTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return f"http://127.0.0.1:{server.server_address[1]}", log, server


def evidence_for(offering=meshy.T25_IMAGE, task_id="img", **override):
    path = meshy.UPSTREAM_PATH[offering]
    document = {"steps": [{"step": "s", "task_id": task_id, "offering": offering}], "cleanup_order": [task_id],
                "cleanup": [{"task_id": task_id, "path": path}],
                "cleanup_api_versions": {task_id: meshy.route_version(path)},
                "catalog_revision": REVISION, "script_catalog_revision": REVISION}
    document.update(override)
    return {key: value for key, value in document.items() if value is not None}


class CleanupCase(unittest.TestCase):
    def serve(self, **options):
        base, log, server = stub(**options)
        self.addCleanup(lambda: (server.shutdown(), server.server_close()))
        return base, log

    def run_cleanup(self, base, evidence, remote_ids, environ=None):
        with tempfile.TemporaryDirectory() as directory:
            evidence_path = os.path.join(directory, "evidence.json")
            remote_path = os.path.join(directory, "remote.json")
            with open(evidence_path, "w", encoding="utf-8") as handle:
                json.dump(evidence, handle)
            with open(remote_path, "w", encoding="utf-8") as handle:
                json.dump(remote_ids, handle)
            out, err = io.StringIO(), io.StringIO()
            env = {"MESHY_API_KEY": "fake-key", "MESHY_BASE_URL": base, "BASE": base} if environ is None else environ
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
                code = meshy.main(["--cleanup", evidence_path, "--remote-ids", remote_path], env)
        return code, out.getvalue() + err.getvalue()

    def assertNothingDeleted(self, log, code, text, remote_id, reason):
        """The three situations of the issue share one contract: no DELETE, the job named, the next step said, exit non-0."""
        self.assertNotEqual(code, 0, text)
        self.assertEqual([entry for entry in log if entry[0] == "DELETE"], [], text)
        self.assertIn(reason, text)
        self.assertIn("img", text)
        self.assertIn(remote_id, text)
        self.assertIn("NOT deleted", text)
        self.assertIn("NEXT:", text)
        self.assertNotIn("fake-key", text)


class RouteConfirmationTest(CleanupCase):
    def test_a_confirmed_route_deletes_on_the_recorded_route(self):
        base, log = self.serve()
        code, text = self.run_cleanup(base, evidence_for(), {"img": ["j1"]})
        self.assertEqual(code, 0, text)
        self.assertEqual([entry for entry in log if entry[0] == "DELETE"], [("DELETE", "/openapi/v2/tasks/j1")])

    def test_a_deployment_that_changed_since_the_run_deletes_nothing(self):
        base, log = self.serve(revision="2026-12-10.1.1")
        code, text = self.run_cleanup(base, evidence_for(), {"img": ["j1", "j2"]})
        self.assertNothingDeleted(log, code, text, "j2", "route cannot be confirmed")
        self.assertIn("j1", text)
        self.assertIn(REVISION, text)
        self.assertIn("2026-12-10.1.1", text)

    def test_a_script_built_against_another_catalog_than_the_deployment_deletes_nothing(self):
        # The #944 case: a new script (v2 routes) ran against a deployment that still sent v1; the recorded routes are
        # the script's inference, and the deployment is unchanged since, so only the two recorded revisions tell.
        base, log = self.serve()
        evidence = evidence_for(script_catalog_revision="2026-11-01.1.1")
        code, text = self.run_cleanup(base, evidence, {"img": ["j1"]})
        self.assertNothingDeleted(log, code, text, "j1", "route cannot be confirmed")
        self.assertIn("2026-11-01.1.1", text)

    def test_old_evidence_without_a_revision_deletes_nothing(self):
        base, log = self.serve()
        for evidence in (evidence_for(catalog_revision=None, script_catalog_revision=None),
                         evidence_for(catalog_revision=None),
                         evidence_for(script_catalog_revision=None),
                         evidence_for(catalog_revision="", script_catalog_revision="")):
            del log[:]
            code, text = self.run_cleanup(base, evidence, {"img": ["j1"]})
            self.assertNothingDeleted(log, code, text, "j1", "route cannot be confirmed")

    def test_old_evidence_without_any_route_is_not_read_with_a_guessed_route(self):
        base, log = self.serve()
        old = {"steps": [{"task_id": "img", "offering": meshy.T25_IMAGE}], "cleanup_order": ["img"]}
        code, text = self.run_cleanup(base, old, {"img": ["j1"]})
        self.assertNothingDeleted(log, code, text, "j1", "route cannot be confirmed")

    def test_a_deployment_that_cannot_be_read_deletes_nothing(self):
        base, log = self.serve(schema_status=500)
        code, text = self.run_cleanup(base, evidence_for(), {"img": ["j1"]})
        self.assertNothingDeleted(log, code, text, "j1", "route cannot be confirmed")

    def test_no_deployment_address_deletes_nothing(self):
        base, log = self.serve()
        code, text = self.run_cleanup(base, evidence_for(), {"img": ["j1"]},
                                      environ={"MESHY_API_KEY": "fake-key", "MESHY_BASE_URL": base})
        self.assertNothingDeleted(log, code, text, "j1", "route cannot be confirmed")
        self.assertIn("BASE", text)

    def test_a_job_with_no_upstream_id_is_still_reported_when_the_route_is_unconfirmed(self):
        base, log = self.serve(revision="other")
        code, text = self.run_cleanup(base, evidence_for(), {})
        self.assertNotEqual(code, 0, text)
        self.assertEqual(log.count(("DELETE", "/openapi/v2/tasks/j1")), 0)
        self.assertIn("img", text)


class NotFoundTest(CleanupCase):
    ANOTHER = "/openapi/v1/image-to-3d/j1"

    def deletes(self, log):
        return [entry for entry in log if entry[0] == "DELETE"]

    def test_a_404_with_the_job_alive_on_the_other_route_is_reported_not_taken_as_deleted(self):
        base, log = self.serve(deletes={"/openapi/v2/tasks/j1": 404}, reads={self.ANOTHER: 200})
        code, text = self.run_cleanup(base, evidence_for(), {"img": ["j1"]})
        self.assertNotEqual(code, 0, text)
        self.assertEqual(self.deletes(log), [("DELETE", "/openapi/v2/tasks/j1")])    # sent once, never retried
        self.assertIn(("GET", self.ANOTHER), log)                                     # read-only probe, no second DELETE
        self.assertIn("FAIL: DELETE img", text)
        self.assertIn("/openapi/v1/image-to-3d", text)
        self.assertIn("NOT deleted", text)
        self.assertIn("NEXT:", text)
        self.assertIn("j1", text)

    def test_a_404_whose_other_route_cannot_be_read_is_reported(self):
        base, log = self.serve(deletes={"/openapi/v2/tasks/j1": 404}, reads={self.ANOTHER: 500})
        code, text = self.run_cleanup(base, evidence_for(), {"img": ["j1"]})
        self.assertNotEqual(code, 0, text)
        self.assertIn("FAIL: DELETE img", text)
        self.assertIn("cannot tell", text)
        self.assertIn("NEXT:", text)
        self.assertEqual(len(self.deletes(log)), 1)

    def test_a_404_on_both_routes_is_gone(self):
        base, log = self.serve(deletes={"/openapi/v2/tasks/j1": 404}, reads={self.ANOTHER: 404})
        code, text = self.run_cleanup(base, evidence_for(), {"img": ["j1"]})
        self.assertEqual(code, 0, text)
        self.assertIn("PASS: DELETE img", text)
        self.assertIn("gone", text)

    def test_a_404_on_the_only_route_an_offering_has_is_gone_and_says_so(self):
        # Since #946 every Offering in the tables has a route before its version move (Rigging was the example until
        # #945, Analyze Printability until #946), so the test takes the legacy entry of one out to drive the branch.
        offering = meshy.ANALYZE
        with mock.patch.dict(meshy.LEGACY_V1_PATH):
            del meshy.LEGACY_V1_PATH[offering]
            self.assertEqual(meshy.alternate_routes(offering, meshy.UPSTREAM_PATH[offering]), [])
            base, log = self.serve(deletes={"/openapi/v2/tasks/j1": 404})
            code, text = self.run_cleanup(base, evidence_for(offering), {"img": ["j1"]})
        self.assertEqual(code, 0, text)
        self.assertIn("only route", text)
        self.assertEqual([entry for entry in log if entry[0] == "GET" and entry[1] != "/api/v1/schema"], [])

    def test_a_text_to_3d_404_on_the_task_route_reads_the_legacy_text_to_3d_route(self):
        # Text to 3D moved to /openapi/v2/tasks in #835: a job created before is read on /openapi/v2/text-to-3d.
        base, log = self.serve(deletes={"/openapi/v2/tasks/j1": 404}, reads={"/openapi/v2/text-to-3d/j1": 200})
        code, text = self.run_cleanup(base, evidence_for(meshy.T25_TEXT), {"img": ["j1"]})
        self.assertNotEqual(code, 0, text)
        self.assertIn("exists on /openapi/v2/text-to-3d", text)
        self.assertNotIn("only route", text)
        self.assertEqual(len(self.deletes(log)), 1)

    def test_a_404_for_a_job_whose_offering_is_unknown_is_reported(self):
        # An evidence file with a recorded path but no step to name the Offering: no other route can be tried.
        evidence = evidence_for(steps=None)
        base, log = self.serve(deletes={"/openapi/v2/tasks/j1": 404})
        code, text = self.run_cleanup(base, evidence, {"img": ["j1"]})
        self.assertNotEqual(code, 0, text)
        self.assertIn("FAIL: DELETE img", text)
        self.assertIn("NEXT:", text)

    def test_a_404_for_an_offering_this_checkout_has_no_route_for_is_reported(self):
        # Evidence from another script version can name an Offering this checkout's tables lack: not "the only route".
        evidence = evidence_for(steps=[{"step": "s", "task_id": "img", "offering": "meshy/new/unknown"}])
        base, log = self.serve(deletes={"/openapi/v2/tasks/j1": 404})
        code, text = self.run_cleanup(base, evidence, {"img": ["j1"]})
        self.assertNotEqual(code, 0, text)
        self.assertIn("FAIL: DELETE img", text)
        self.assertNotIn("only route", text)

    def test_evidence_with_nothing_to_delete_needs_no_route(self):
        base, log = self.serve(revision="other")
        code, text = self.run_cleanup(base, evidence_for(cleanup=[], cleanup_order=[]), {})
        self.assertEqual(code, 0, text)
        self.assertEqual(self.deletes(log), [])

    def test_inputs_that_are_not_json_objects_are_refused_without_a_delete(self):
        base, log = self.serve()
        for evidence, remote_ids in (([], {"img": ["j1"]}), (evidence_for(), ["j1"])):
            code, text = self.run_cleanup(base, evidence, remote_ids)
            self.assertEqual(code, 2, text)
            self.assertIn("JSON objects", text)
        self.assertEqual(log, [])

    def test_inputs_with_wrong_inner_shapes_are_refused_without_a_delete(self):
        # A string ID list would be split into one DELETE per character; a non-list clean-up would read as nothing to do.
        base, log = self.serve()
        cases = ((evidence_for(), {"img": "j1"}, "remote ID map entry img"),
                 (evidence_for(), {"img": [5]}, "remote ID map entry img"),
                 (evidence_for(cleanup={"img": "/openapi/v2/tasks"}), {"img": ["j1"]}, "field cleanup"),
                 (evidence_for(cleanup_api_versions=["v2"]), {"img": ["j1"]}, "field cleanup_api_versions"))
        for evidence, remote_ids, reason in cases:
            code, text = self.run_cleanup(base, evidence, remote_ids)
            self.assertEqual(code, 2, text)
            self.assertIn(reason, text)
        self.assertEqual(log, [])

    def test_other_statuses_are_still_one_failed_delete(self):
        base, log = self.serve(deletes={"/openapi/v2/tasks/j1": 409})
        code, text = self.run_cleanup(base, evidence_for(), {"img": ["j1"]})
        self.assertEqual(code, 1, text)
        self.assertEqual(self.deletes(log), [("DELETE", "/openapi/v2/tasks/j1")])


class EvidenceRecordsTest(unittest.TestCase):
    def context(self, status=200, data=None):
        calls = []

        def call(method, path, body=None, headers=None, timeout=60):
            calls.append((method, path))
            return status, data

        return types.SimpleNamespace(api=types.SimpleNamespace(json=call)), calls

    def evidence(self):
        return {"steps": [{"task_id": "a", "offering": meshy.T25_IMAGE}], "cleanup_order": ["a"]}

    def test_the_evidence_records_the_deployed_and_the_checkout_revision(self):
        ctx, calls = self.context(data={"schema": {"revision": "deployed-1"}})
        evidence = self.evidence()
        with mock.patch.object(meshy, "checkout_catalog_revision", lambda: "checkout-1"):
            meshy.add_cleanup(ctx, None, evidence)
        self.assertEqual((evidence["catalog_revision"], evidence["script_catalog_revision"]), ("deployed-1", "checkout-1"))
        self.assertEqual(calls, [("GET", "/api/v1/schema")])

    def test_an_unreadable_schema_records_an_empty_revision_not_a_guess(self):
        for ctx, _ in (self.context(status=500, data={}), self.context(data={"schema": {}}), self.context(data=None)):
            evidence = self.evidence()
            with mock.patch.object(meshy, "checkout_catalog_revision", lambda: "checkout-1"):
                meshy.add_cleanup(ctx, None, evidence)
            self.assertEqual(evidence["catalog_revision"], "")

    def test_a_run_that_cannot_confirm_its_routes_says_so_before_the_clean_up_does(self):
        ctx, _ = self.context(data={"schema": {"revision": "deployed-1"}})
        out = io.StringIO()
        with mock.patch.object(meshy, "checkout_catalog_revision", lambda: "checkout-2"), contextlib.redirect_stdout(out):
            meshy.add_cleanup(ctx, None, self.evidence())
        self.assertIn("NOTICE", out.getvalue())
        self.assertIn("checkout-2", out.getvalue())
        self.assertIn("deployed-1", out.getvalue())

    def test_a_deployment_that_changed_during_the_run_records_no_revision(self):
        ctx, _ = self.context(data={"schema": {"revision": "deployed-2"}})
        ctx.meshy_catalog_revision_at_start = "deployed-1"
        evidence = self.evidence()
        with mock.patch.object(meshy, "checkout_catalog_revision", lambda: "deployed-2"), \
                contextlib.redirect_stdout(io.StringIO()):
            meshy.add_cleanup(ctx, None, evidence)
        self.assertEqual(evidence["catalog_revision"], "")
        self.assertTrue(meshy.route_unconfirmed(evidence, "deployed-2"))

    def test_the_start_hook_records_the_revision_before_any_step(self):
        ctx, calls = self.context(data={"schema": {"revision": "deployed-1"}})
        meshy.record_start_revision(ctx, None, None)
        self.assertEqual(ctx.meshy_catalog_revision_at_start, "deployed-1")
        self.assertEqual(calls, [("GET", "/api/v1/schema")])

    def test_the_run_asks_for_a_fresh_schema_not_a_cached_one(self):
        # The schema is served "public, max-age=60, stale-while-revalidate=300"; a cached answer would hide a release.
        seen = []

        def call(method, path, body=None, headers=None, timeout=60):
            seen.append(headers)
            return 200, {"schema": {"revision": "deployed-1"}}

        meshy.record_start_revision(types.SimpleNamespace(api=types.SimpleNamespace(json=call)), None, None)
        self.assertEqual(seen, [{"Cache-Control": "no-cache"}])

    def test_the_clean_up_asks_for_a_fresh_schema_not_a_cached_one(self):
        seen = []

        class Answer(io.BytesIO):
            status = 200

        def urlopen(request, timeout=None):
            seen.append(request.get_header("Cache-control"))
            return Answer(json.dumps({"schema": {"revision": "deployed-1"}}).encode())

        with mock.patch.object(meshy.urllib.request, "urlopen", urlopen):
            self.assertEqual(meshy.read_deployed_revision({"BASE": "http://127.0.0.1:9"}), "deployed-1")
        self.assertEqual(seen, ["no-cache"])

    def test_the_checkout_revision_is_the_application_revision_of_the_default_catalog(self):
        with open(ROOT / "internal" / "catalog" / "default_catalog.json", encoding="utf-8") as handle:
            expected = json.load(handle)["application"]["revision"]
        self.assertTrue(expected)
        self.assertEqual(meshy.checkout_catalog_revision(), expected)


class RouteTableTest(unittest.TestCase):
    """The route equality check trusts UPSTREAM_PATH at the checkout's own Catalog revision, so the table must be that
    Catalog: api_version plus task_endpoint (the read and delete route), else endpoint (#1016)."""

    def test_every_upstream_path_is_the_catalog_read_and_delete_route(self):
        with open(ROOT / "internal" / "catalog" / "default_catalog.json", encoding="utf-8") as handle:
            catalog = json.load(handle)
        options = {}

        def walk(node):
            if isinstance(node, dict):
                if isinstance(node.get("id"), str) and isinstance(node.get("provider_options"), dict):
                    options[node["id"]] = node["provider_options"]
                for value in node.values():
                    walk(value)
            elif isinstance(node, list):
                for value in node:
                    walk(value)

        walk(catalog)
        for offering, path in meshy.UPSTREAM_PATH.items():
            with self.subTest(offering=offering):
                self.assertIn(offering, options)
                option = options[offering]
                route = option.get("task_endpoint") or option.get("endpoint")
                self.assertEqual(path, f"/openapi/{option.get('api_version')}/{route}")

    def test_every_offering_the_run_sends_has_a_route(self):
        # A step whose Offering is missing from the table records an empty clean-up path; fail here, not at clean-up time.
        self.assertEqual(sorted({step.offering for step in meshy.steps()} - set(meshy.UPSTREAM_PATH)), [])


class KeyFingerprintTest(CleanupCase):
    """#1067: a 404 under another account's key reads as "gone". The run records the key's fingerprint and the clean-up
    compares it; a different key sends no DELETE."""

    def test_the_fingerprint_is_eight_hex_digits_and_not_the_key(self):
        value = meshy.key_fingerprint("fake-key")
        self.assertRegex(value, r"^[0-9a-f]{8}$")
        self.assertNotIn("fake-key", value)
        self.assertNotEqual(value, meshy.key_fingerprint("other-key"))
        self.assertEqual(meshy.key_fingerprint(""), "")

    def test_the_run_records_the_fingerprint_when_it_has_the_key(self):
        evidence = {"steps": [], "cleanup_order": []}
        with mock.patch.object(meshy, "checkout_catalog_revision", lambda: "r"), contextlib.redirect_stdout(io.StringIO()):
            meshy.add_cleanup(None, None, evidence, {"MESHY_API_KEY": "fake-key"})
        self.assertEqual(evidence["key_fingerprint"], meshy.key_fingerprint("fake-key"))
        self.assertNotIn("fake-key", json.dumps(evidence))

    def test_a_run_without_the_key_records_nothing_and_says_so(self):
        evidence = {"steps": [], "cleanup_order": []}
        out = io.StringIO()
        with mock.patch.object(meshy, "checkout_catalog_revision", lambda: "r"), contextlib.redirect_stdout(out):
            meshy.add_cleanup(None, None, evidence, {})
        self.assertNotIn("key_fingerprint", evidence)
        self.assertIn("no key fingerprint", out.getvalue())

    def test_the_same_key_deletes(self):
        base, log = self.serve()
        evidence = evidence_for(key_fingerprint=meshy.key_fingerprint("fake-key"))
        code, text = self.run_cleanup(base, evidence, {"img": ["j1"]})
        self.assertEqual(code, 0, text)
        self.assertEqual([entry for entry in log if entry[0] == "DELETE"], [("DELETE", "/openapi/v2/tasks/j1")])

    def test_another_key_sends_nothing_and_fails(self):
        base, log = self.serve(deletes={"/openapi/v2/tasks/j1": 404}, reads={"/openapi/v2/text-to-3d/j1": 404})
        evidence = evidence_for(key_fingerprint=meshy.key_fingerprint("the-run-key"))
        code, text = self.run_cleanup(base, evidence, {"img": ["j1"]})
        self.assertEqual(log, [])  # not even the schema read
        self.assertEqual(code, 1, text)
        self.assertIn("key does not match the run", text)
        self.assertIn("NOT deleted", text)
        self.assertIn("j1", text)
        # The next step is about the key, not the Catalog route.
        self.assertIn("NEXT: set MESHY_API_KEY", text)
        self.assertNotIn("Catalog revision the jobs were created at", text)
        for secret in ("fake-key", "the-run-key", meshy.key_fingerprint("the-run-key"), meshy.key_fingerprint("fake-key")):
            self.assertNotIn(secret, text)

    def test_evidence_without_a_fingerprint_is_cleaned_with_a_notice(self):
        base, log = self.serve()
        code, text = self.run_cleanup(base, evidence_for(), {"img": ["j1"]})
        self.assertEqual(code, 0, text)
        self.assertIn("no key fingerprint", text)
        self.assertEqual([entry for entry in log if entry[0] == "DELETE"], [("DELETE", "/openapi/v2/tasks/j1")])

    def test_nothing_to_delete_needs_no_matching_key(self):
        base, log = self.serve()
        evidence = evidence_for(key_fingerprint="00000000", cleanup=[], cleanup_order=[])
        code, text = self.run_cleanup(base, evidence, {})
        self.assertEqual(code, 0, text)
        self.assertEqual(log, [])

    def test_a_fingerprint_that_is_not_a_string_is_a_misuse(self):
        base, log = self.serve()
        code, text = self.run_cleanup(base, evidence_for(key_fingerprint=12), {"img": ["j1"]})
        self.assertEqual(code, 2, text)
        self.assertEqual(log, [])


if __name__ == "__main__":
    unittest.main()
