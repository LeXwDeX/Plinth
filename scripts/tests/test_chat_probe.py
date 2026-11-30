"""chat_probe (#734) against a local standard-library stub, and against the fake upstream binary.

No test talks to a real gateway. The fake layer builds cmd/fake-upstream and is skipped, with the
reason printed, when go is not available.
"""
import contextlib
import http.server
import importlib.util
import io
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import threading
import time
import unittest

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("chat_probe", ROOT / "scripts/smoke/chat_probe.py")
probe = importlib.util.module_from_spec(spec)
spec.loader.exec_module(probe)

KEY = "sk-probe-secret-fixture-0001"
OK = {"choices": [{"index": 0, "message": {"role": "assistant", "content": "pong"}, "finish_reason": "stop"}]}


def error(code, kind="invalid_request_error"):
    return {"error": {"code": code, "message": f"{code} at http://gw.internal.invalid", "type": kind}}


class Stub:
    """GET /v1/models and POST /v1/chat/completions; answers[model] is a list of (status, body) or
    ("sleep", seconds), one per attempt (the last one repeats)."""

    def __init__(self, models=("deepseek-a", "qwen-b", "other-c"), models_status=200, answers=None):
        self.models, self.models_status, self.answers = models, models_status, answers or {}
        self.calls = []
        stub = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def send(self, status, body):
                data = json.dumps(body).encode()
                self.send_response(status)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)

            def do_GET(self):
                stub.calls.append(("models", None, self.headers.get("Authorization")))
                if stub.models_status != 200:
                    return self.send(stub.models_status, error("list_failed"))
                self.send(200, {"object": "list", "data": [{"id": m, "object": "model"} for m in stub.models]})

            def do_POST(self):
                body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                stub.calls.append(("chat", body, self.headers.get("Authorization")))
                plan = stub.answers.get(body["model"], [(200, OK)])
                seen = sum(1 for kind, b, _ in stub.calls if kind == "chat" and b["model"] == body["model"])
                answer = plan[min(seen, len(plan)) - 1]
                if answer[0] == "sleep":
                    time.sleep(answer[1])
                    answer = (200, OK)
                try:
                    self.send(*answer)
                except (BrokenPipeError, ConnectionResetError):
                    pass

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.base = f"http://127.0.0.1:{self.server.server_address[1]}/v1"
        threading.Thread(target=self.server.serve_forever, daemon=True).start()

    def chats(self):
        return [body["model"] for kind, body, _ in self.calls if kind == "chat"]

    def close(self):
        self.server.shutdown()
        self.server.server_close()


def routes(limits=None, families=None):
    config = {"version": 1, "limits": {"max_probes": 8, "per_call_timeout_seconds": 5, "total_deadline_seconds": 30,
                                       "attempts": 2, "max_tokens": 16},
              "routes": {"2d-regression": {"families": families or [{"prefix": "deepseek"}, {"prefix": "qwen"}]}}}
    config["limits"].update(limits or {})
    return config


class ProbeCase(unittest.TestCase):
    def setUp(self):
        self.folder = tempfile.TemporaryDirectory()
        self.addCleanup(self.folder.cleanup)

    def stub(self, **kwargs):
        stub = Stub(**kwargs)
        self.addCleanup(stub.close)
        return stub

    def run_probe(self, base, *args, config=None, key=KEY, env=None):
        path = Path(self.folder.name, "routes.json")
        path.write_text(json.dumps(config or routes()), encoding="utf-8")
        output = Path(self.folder.name, "report.json")
        out, err = io.StringIO(), io.StringIO()
        environment = {"CHAT_PROBE_BASE_URL": base, "CHAT_PROBE_API_KEY": key, **(env or {})}
        with contextlib.redirect_stdout(out), contextlib.redirect_stderr(err):
            code = probe.main(["--routes", str(path), "--output", str(output), *args], environment)
        report = json.loads(output.read_text(encoding="utf-8")) if output.is_file() else None
        if report is not None:
            self.assertEqual(json.loads(out.getvalue()), report)
        return code, report, out.getvalue() + err.getvalue()

    def results(self, report):
        return [(c["id"], c["result"]) for c in report["candidates"]]


class RedirectTests(ProbeCase):
    def test_a_redirect_is_an_answer_and_the_key_stays_with_the_gateway(self):
        elsewhere = self.stub()  # some other host the gateway's answer points at
        target = elsewhere.base + "/models"

        class Redirecting(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_GET(self):
                self.send_response(302)
                self.send_header("Location", target)
                self.send_header("Content-Length", "0")
                self.end_headers()

        server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Redirecting)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        status, _ = probe.request(f"http://127.0.0.1:{server.server_address[1]}/v1", KEY, "/models", 5)
        self.assertEqual(status, 302)
        self.assertEqual(elsewhere.calls, [])  # the key was never sent to the redirect target


class SelectionTests(ProbeCase):
    def test_the_current_model_is_selected_first(self):
        stub = self.stub()
        code, report, _ = self.run_probe(stub.base, "--current", "qwen-b")
        self.assertEqual(code, 0)
        self.assertEqual((report["status"], report["selected"], report["reason"]), ("selected_current", "qwen-b", "current_ok"))
        self.assertEqual(stub.chats(), ["qwen-b"])
        body = next(b for kind, b, _ in stub.calls if kind == "chat")
        self.assertEqual((body["max_tokens"], body["stream"]), (16, False))
        self.assertEqual(stub.calls[0][2], f"Bearer {KEY}")

    def test_a_failing_current_model_moves_to_the_next_of_the_route(self):
        stub = self.stub(answers={"qwen-b": [(429, error("quota_exceeded", "quota_exceeded"))]})
        code, report, _ = self.run_probe(stub.base, "--current", "qwen-b")
        self.assertEqual(code, 0)
        self.assertEqual(report["status"], "selected_substitute")
        self.assertEqual(report["selected"], "deepseek-a")
        self.assertEqual(self.results(report), [("qwen-b", "quota"), ("deepseek-a", "ok")])
        self.assertEqual(report["candidates"][0]["code"], "quota_exceeded")
        self.assertEqual(report["candidates"][0]["attempts"], 1)

    def test_everything_failing_gives_none(self):
        stub = self.stub(answers={m: [(404, error("model_not_found"))] for m in ("deepseek-a", "qwen-b")})
        code, report, _ = self.run_probe(stub.base, "--current", "deepseek-a")
        self.assertEqual(code, 10)
        self.assertEqual((report["status"], report["selected"], report["reason"]), ("none", None, "all_failed"))
        self.assertEqual(self.results(report), [("deepseek-a", "model_not_found"), ("qwen-b", "model_not_found")])
        self.assertNotIn("other-c", stub.chats())

    def test_a_model_the_list_does_not_name_gets_no_request(self):
        stub = self.stub()
        code, report, _ = self.run_probe(stub.base, "--current", "deepseek-gone")
        self.assertEqual(code, 0)
        self.assertEqual(self.results(report)[0], ("deepseek-gone", "not_listed"))
        self.assertEqual(report["candidates"][0]["attempts"], 0)
        self.assertNotIn("deepseek-gone", stub.chats())
        self.assertEqual(report["selected"], "deepseek-a")

    def test_an_unreadable_list_probes_the_current_model_and_the_prefixes(self):
        stub = self.stub(models_status=503, answers={"deepseek-x": [(404, error("model_not_found"))]})
        code, report, _ = self.run_probe(stub.base, "--current", "deepseek-x")
        self.assertEqual(code, 0)
        self.assertEqual(report["list"], "unavailable")
        self.assertEqual(stub.chats(), ["deepseek-x", "deepseek"])
        self.assertEqual(report["selected"], "deepseek")

    def test_exclude_skips_a_model(self):
        stub = self.stub()
        code, report, _ = self.run_probe(stub.base, "--current", "deepseek-a", "--exclude", "deepseek-a")
        self.assertEqual(code, 0)
        self.assertEqual(report["selected"], "qwen-b")
        self.assertEqual(report["excluded"], ["deepseek-a"])
        self.assertNotIn("deepseek-a", stub.chats())

    def test_extra_and_vision_reach_the_request(self):
        stub = self.stub()
        families = [{"prefix": "deepseek", "extra": {"reasoning_effort": "low"}, "vision": True}]
        self.run_probe(stub.base, "--current", "deepseek-a", config=routes(families=families))
        body = next(b for kind, b, _ in stub.calls if kind == "chat")
        self.assertEqual(body["reasoning_effort"], "low")
        parts = body["messages"][0]["content"]
        self.assertTrue(parts[1]["image_url"]["url"].startswith("data:image/png;base64,"))


class ClassificationTests(ProbeCase):
    def test_the_words_of_each_answer(self):
        cases = [((401, None), "auth"), ((403, None), "forbidden"), ((404, None), "model_not_found"),
                 ((400, "model_not_found"), "model_not_found"), ((429, "quota_exceeded"), "quota"),
                 ((429, "insufficient_quota"), "quota"), ((429, "rate_limit_exceeded"), "rate_limited"),
                 ((503, None), "upstream_5xx"), ((500, None), "upstream_5xx"), ((504, None), "timeout"),
                 ((400, "invalid_value"), "rejected"), ((422, None), "rejected"), ((418, None), "other"),
                 ((200, None), "ok")]
        for (status, code), word in cases:
            with self.subTest(status=status, code=code):
                self.assertEqual(probe.classify(status, code), word)

    def test_a_401_stops_at_once_without_changing_model(self):
        stub = self.stub(answers={"deepseek-a": [(401, error("invalid_api_key"))]})
        code, report, _ = self.run_probe(stub.base, "--current", "deepseek-a")
        self.assertEqual(code, 11)
        self.assertEqual((report["status"], report["reason"]), ("aborted", "auth"))
        self.assertEqual(stub.chats(), ["deepseek-a"])

    def test_a_401_on_the_list_stops_before_any_probe(self):
        stub = self.stub(models_status=401)
        code, report, _ = self.run_probe(stub.base, "--current", "deepseek-a")
        self.assertEqual(code, 11)
        self.assertEqual(stub.chats(), [])

    def test_transient_failures_are_retried_up_to_attempts(self):
        stub = self.stub(answers={"deepseek-a": [(503, error("server_is_overloaded")), (200, OK)],
                                  "qwen-b": [(503, error("server_is_overloaded"))]})
        code, report, _ = self.run_probe(stub.base, "--current", "deepseek-a")
        self.assertEqual((code, report["selected"], report["candidates"][0]["attempts"]), (0, "deepseek-a", 2))
        code, report, _ = self.run_probe(stub.base, "--current", "qwen-b")
        self.assertEqual(report["candidates"][0], {**report["candidates"][0], "result": "upstream_5xx", "attempts": 2})
        self.assertEqual(report["selected"], "deepseek-a")

    def test_a_slow_model_times_out(self):
        stub = self.stub(answers={"deepseek-a": [("sleep", 1.5)]})
        code, report, _ = self.run_probe(stub.base, "--current", "deepseek-a",
                                         config=routes({"per_call_timeout_seconds": 0.3, "attempts": 1}))
        self.assertEqual(self.results(report), [("deepseek-a", "timeout"), ("qwen-b", "ok")])

    def test_an_unreachable_gateway_ends_as_none(self):
        stub = self.stub()
        base = stub.base
        stub.close()
        code, report, _ = self.run_probe(base, "--current", "deepseek-a")
        self.assertEqual(code, 10)
        self.assertEqual((report["status"], report["reason"]), ("none", "gateway_unreachable"))
        self.assertEqual((report["list"], report["unprobed"]), ("unavailable", ["deepseek", "qwen"]))

    def test_a_200_without_choices_is_other(self):
        stub = self.stub(answers={"deepseek-a": [(200, {"object": "chat.completion"})]})
        _, report, _ = self.run_probe(stub.base, "--current", "deepseek-a")
        self.assertEqual(self.results(report)[0], ("deepseek-a", "other"))


class LimitTests(ProbeCase):
    def test_max_probes_gives_limit_reached_and_lists_the_rest(self):
        failing = [(404, error("model_not_found"))]
        stub = self.stub(models=("deepseek-a", "deepseek-b", "qwen-b"),
                         answers={m: failing for m in ("deepseek-a", "deepseek-b", "qwen-b")})
        code, report, _ = self.run_probe(stub.base, "--current", "deepseek-a", config=routes({"max_probes": 1}))
        self.assertEqual(code, 10)
        self.assertEqual((report["status"], report["reason"]), ("none", "limit_reached"))
        self.assertEqual(report["unprobed"], ["deepseek-b", "qwen-b"])
        code, report, _ = self.run_probe(stub.base, "--current", "deepseek-a", "--max-probes", "2",
                                         config=routes({"max_probes": 1}))
        self.assertEqual(report["unprobed"], ["qwen-b"])

    def test_the_deadline_gives_limit_reached(self):
        stub = self.stub(answers={"deepseek-a": [("sleep", 0.6)]})
        code, report, _ = self.run_probe(stub.base, "--current", "deepseek-a", "--deadline", "0.3",
                                         config=routes({"attempts": 1}))
        self.assertEqual(code, 10)
        self.assertEqual(report["reason"], "limit_reached")
        self.assertEqual(report["unprobed"], ["qwen-b"])
        self.assertLess(report["elapsed_seconds"], 1.5)


class PrivacyAndUsageTests(ProbeCase):
    def test_the_report_holds_no_key_address_or_body(self):
        stub = self.stub(answers={"deepseek-a": [(429, {"error": {"code": "x" * 100 + " http://gw.internal.invalid/" + KEY,
                                                                  "type": "rate_limit_error"}})]})
        code, report, text = self.run_probe(stub.base, "--current", "deepseek-a")
        for secret in (KEY, stub.base, "127.0.0.1", "gw.internal.invalid", "pong", "ping"):
            self.assertNotIn(secret, text)
        self.assertLessEqual(len(report["candidates"][0]["code"]), 64)
        self.assertTrue(set(report) >= {"status", "selected", "reason", "candidates", "unprobed", "elapsed_seconds"})
        self.assertEqual(set(report["candidates"][0]), {"id", "result", "http_status", "code", "elapsed_ms", "attempts"})

    def test_missing_variables_and_a_remote_gateway_without_both_switches_are_refused(self):
        stub = self.stub()
        self.assertEqual(self.run_probe("", "--current", "deepseek-a")[0], 2)
        self.assertEqual(self.run_probe(stub.base, "--current", "deepseek-a", key="")[0], 2)
        self.assertEqual(self.run_probe("ftp://127.0.0.1/v1", "--current", "a")[0], 2)
        remote = "https://gw.example.invalid/v1"
        for args, env in (([], {}), (["--live"], {}), ([], {"ART_AI_LIVE_ACK": "1"})):
            with self.subTest(args=args, env=env):
                code, report, text = self.run_probe(remote, "--current", "a", *args, env=env)
                self.assertEqual((code, report), (2, None))
                self.assertIn("--live and ART_AI_LIVE_ACK=1", text)
        self.assertEqual(self.run_probe(stub.base, "--current", "deepseek-a", "--route", "nope")[0], 2)
        self.assertEqual(self.run_probe(stub.base, "--current", "deepseek-a", "--max-probes", "0")[0], 2)
        self.assertEqual(stub.chats(), [])


class ConfigTests(unittest.TestCase):
    def test_the_committed_route_file_is_valid_and_has_no_model_names_or_prices(self):
        text = (ROOT / "scripts/smoke/chat-probe-routes.json").read_text(encoding="utf-8")
        config = probe.load_routes(text)
        self.assertEqual(config["limits"], {"max_probes": 8, "per_call_timeout_seconds": 45,
                                            "total_deadline_seconds": 300, "attempts": 2, "max_tokens": 16})
        self.assertEqual([f["prefix"] for f in config["routes"]["2d-regression"]["families"]], ["deepseek", "qwen"])
        def keys(value):
            if isinstance(value, dict):
                return set(value) | {k for item in value.values() for k in keys(item)}
            return {k for item in value for k in keys(item)} if isinstance(value, list) else set()
        self.assertEqual([k for k in keys(config) if re.search(r"price|cost|cheap|贵|便宜|价格", k, re.I)], [])

    def test_bad_route_files_are_refused(self):
        def config(**changes):
            base = routes()
            base.update(changes)
            return json.dumps(base)
        family = {"prefix": "deepseek"}
        cases = {
            "not JSON": "{",
            "not a JSON object": "[]",
            "unknown key price": config(price={}),
            "version": config(version=2),
            "limits must have exactly": config(limits={"max_probes": 8}),
            "limits.attempts": config(limits={**routes()["limits"], "attempts": 0}),
            "limits.max_probes": config(limits={**routes()["limits"], "max_probes": 1.5}),
            "routes must be": config(routes={}),
            "only description and families": config(routes={"r": {"families": [family], "cost": 1}}),
            "non-empty list": config(routes={"r": {"families": []}}),
            "only prefix, extra and vision": config(routes={"r": {"families": [{"prefix": "a", "price": 1}]}}),
            "needs a prefix": config(routes={"r": {"families": [{"prefix": " "}]}}),
            "vision a boolean": config(routes={"r": {"families": [{"prefix": "a", "vision": "yes"}]}}),
        }
        for expected, text in cases.items():
            with self.subTest(case=expected):
                with self.assertRaises(probe.ConfigError) as caught:
                    probe.load_routes(text)
                self.assertIn(expected, str(caught.exception))


class FakeUpstreamTests(ProbeCase):
    """The same probe against the fake binary's /openai/v1 (models list and chat fault scenarios)."""

    @classmethod
    def setUpClass(cls):
        if not shutil.which("go"):
            print("[test_chat_probe] skip fake upstream layer: go is not available")
            raise unittest.SkipTest("go is not available")
        cls.build = tempfile.TemporaryDirectory()
        binary = Path(cls.build.name, "fake-upstream")
        subprocess.run(["go", "build", "-o", str(binary), "./cmd/fake-upstream"], cwd=ROOT, check=True,
                       capture_output=True, timeout=600)
        cls.process = subprocess.Popen([str(binary), "-addr", "127.0.0.1:0", "-log=false"],
                                       stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
        cls.base = None
        for line in cls.process.stdout:
            match = re.match(r"openai/v1\s+(\S+)", line)
            if match:
                cls.base = match[1]
            if line.startswith("listening"):
                break
        if cls.base is None:
            cls.tearDownClass()
            raise RuntimeError("the fake upstream printed no openai/v1 prefix")

    @classmethod
    def tearDownClass(cls):
        cls.process.terminate()
        cls.process.wait(timeout=10)
        cls.process.stdout.close()
        cls.build.cleanup()

    def test_the_fake_lists_models_and_answers_the_current_one(self):
        code, report, _ = self.run_probe(self.base, "--current", "deepseek", key="fake-test-key")
        self.assertEqual((code, report["status"], report["list"]), (0, "selected_current", "read"))

    def test_the_fake_fault_scenarios_classify(self):
        cases = (("fake-invalid-key", 11, "aborted", None), ("fake-model-not-found", 10, "none", "model_not_found"),
                 ("fake-service-unavailable", 10, "none", "upstream_5xx"), ("fake-quota-exceeded", 10, "none", "quota"),
                 ("fake-forbidden", 10, "none", "forbidden"), ("fake-rate-limit", 10, "none", "rate_limited"))
        for key, exit_code, status, word in cases:
            with self.subTest(key=key):
                code, report, _ = self.run_probe(self.base, "--current", "deepseek", key=key)
                self.assertEqual((code, report["status"]), (exit_code, status))
                if word:
                    self.assertEqual({c["result"] for c in report["candidates"]}, {word})


if __name__ == "__main__":
    unittest.main()
