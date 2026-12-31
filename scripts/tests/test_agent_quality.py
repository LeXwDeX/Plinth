#!/usr/bin/env python3
"""Offline tests for the request set, trajectory checks and report comparison of #238. No network."""
import importlib.util
import json
import pathlib
import sys
import tempfile
import unittest
import unittest.mock

sys.dont_write_bytecode = True
SMOKE = pathlib.Path(__file__).resolve().parents[1] / "smoke"
if str(SMOKE) not in sys.path:
    sys.path.insert(0, str(SMOKE))


def load(name):
    spec = importlib.util.spec_from_file_location(name.replace("-", "_"), SMOKE / f"{name}.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


quality = load("agent_quality")
compare_cli = load("eval-agent-compare")
CATALOG = json.loads((pathlib.Path(__file__).resolve().parents[2] / "internal" / "catalog" / "default_catalog.json").read_text(encoding="utf-8"))
PURPOSES = quality.schema_purposes(CATALOG)


def tool_call(name, arguments=None):
    return json.dumps([{"name": name, "arguments": json.dumps(arguments or {})}])


def message(*calls):
    return {"role": "assistant", "content": "", "toolCalls": "[]" if not calls else json.dumps(calls)}


def succeeded(capability):
    return {"id": capability, "capability": capability, "state": "SUCCEEDED"}


def base_request(**overrides):
    request = {
        "id": "case",
        "title": "case",
        "modality": "3d",
        "purpose": "game_character",
        "prompt": "make it",
        "deliverables": ["model"],
        "steps": [{"user": "go", "tool": {"name": "create_model_3d"}}],
        "expected": {
            "capabilities": ["text-to-3d"],
            "required_tool_groups": [
                {"id": "usage", "any": ["ask_choice"]},
                {"id": "brief", "any": ["update_production_brief"]},
                {"id": "generate", "any": ["create_model_3d"]},
            ],
            "order": [{"before": ["ask_choice", "update_production_brief"], "after": ["create_model_3d"]}],
            "soft_tools": ["inspect_model"],
            "budgets": {"max_paid_calls": 1, "max_tool_calls": 10, "max_interruptions": 2},
        },
    }
    request.update(overrides)
    return request


class RequestSetTest(unittest.TestCase):
    def test_the_shipped_request_set_is_valid(self):
        data, path, digest = quality.load_requests()
        self.assertEqual(data["version"], 6)
        self.assertEqual(len(data["requests"]), 16)
        self.assertTrue(path.endswith("requests.json"))
        self.assertEqual(len(digest), 64)
        self.assertEqual(len({request["id"] for request in data["requests"]}), 16)
        reference = next(request for request in data["requests"] if request["id"] == "3d-image-reference")
        self.assertEqual(reference["modality"], "3d")
        self.assertEqual(reference["expected"]["capabilities"], ["image-to-3d"])
        self.assertEqual([step["tool"]["name"] for step in reference["steps"]],
                         ["create_model_3d_from_image", "inspect_model", "compare_model_reference", "record_self_check"])
        concept = next(request for request in data["requests"] if request["id"] == "2d-3d-input-concept")
        self.assertEqual(concept["modality"], "2d")
        self.assertEqual(concept["expected"]["capabilities"], ["text-to-image"])
        # #1433: an open 2D request is drawn right away (#964); a case that wants the use asked first would
        # fail the right answer. A card between directions already drawn (2d-open-concept) is another matter.
        for request in data["requests"]:
            if request["modality"] != "2d" or request["id"] == "2d-open-concept":
                continue
            tools = [tool["name"] for step in request["steps"]
                     for tool in step.get("tools") or ([step["tool"]] if step.get("tool") else [])]
            expected = request["expected"]
            wanted = [name for group in expected["required_tool_groups"] for name in group["any"]]
            wanted += [name for rule in expected.get("order") or [] for name in rule["before"]]
            self.assertNotIn("ask_choice", tools + wanted, request["id"])
        multistep = next(request for request in data["requests"] if request["id"] == "3d-multistep-rig-checkpoint")
        self.assertEqual(multistep["modality"], "3d")
        self.assertEqual(multistep["expected"]["min_tasks"], {"text-to-3d": 1, "remesh": 2, "rigging": 1})
        self.assertEqual([step["tool"]["name"] for step in multistep["steps"]],
                         ["ask_choice", "update_production_brief", "propose_production_plan", "create_model_3d",
                          "plan_model_processing", "revise_processing_plan", "inspect_model"])
        self.assertEqual(multistep["steps"][5]["tool"]["arguments"]["operation"], "insert")
        preferences = next(request for request in data["requests"] if request["id"] == "2d-preference-multiturn")
        self.assertEqual(preferences["category"], "multi_turn_feedback")
        self.assertEqual(len(preferences["steps"][0]["tools"]), 4)
        self.assertEqual(preferences["steps"][1]["feedback"][0]["action"], "pick")
        self.assertEqual(preferences["expected"]["preferences"],
                         {"captured": True, "injected": True, "after_compaction": True, "edited": True, "deleted": True})
        project = next(request for request in data["requests"] if request["id"] == "2d-series-project")
        self.assertEqual(project["category"], "series_consistency")
        self.assertEqual(project["project"]["name"], "红发剑士系列")
        self.assertEqual([step.get("project_setup") for step in project["steps"] if step.get("project_setup")],
                         ["promote_first_image", "new_session"])
        self.assertEqual({request["modality"] for request in data["requests"]}, {"2d", "3d"})
        self.assertEqual(quality.validate_request_set(data, PURPOSES), [])
        for request in data["requests"]:
            if request["modality"] == "2d":
                self.assertIn(request["purpose"], PURPOSES["2d"])
            else:
                self.assertIn(request["purpose"], PURPOSES["3d"])

    def test_duplicate_ids_and_missing_fields_are_reported(self):
        data = {"version": 1, "requests": [base_request(), base_request()]}
        problems = quality.validate_request_set(data)
        self.assertTrue(any("duplicate request id" in problem for problem in problems))
        data["requests"][0]["expected"]["capabilities"] = []
        problems = quality.validate_request_set(data)
        self.assertTrue(any("capabilities is empty" in problem for problem in problems))

    def test_a_3d_request_needs_a_purpose(self):
        data = {"version": 1, "requests": [base_request(purpose=None)]}
        self.assertTrue(any("needs a purpose" in problem for problem in quality.validate_request_set(data)))

    def test_a_2d_request_takes_a_2d_purpose_only(self):
        request = base_request(modality="2d", purpose="icon_prop", expected={
            "capabilities": ["text-to-image"],
            "required_tool_groups": [{"id": "generate", "any": ["refine_image"]}],
            "budgets": {"max_paid_calls": 1, "max_tool_calls": 4, "max_interruptions": 1},
        })
        self.assertEqual(quality.validate_request_set({"version": 2, "requests": [request]}, PURPOSES), [])
        request["purpose"] = "game_character"
        problems = quality.validate_request_set({"version": 2, "requests": [request]}, PURPOSES)
        self.assertTrue(any("not declared for 2d" in problem for problem in problems))

    def test_project_setup_steps_are_accepted_but_never_both_tool_and_setup(self):
        request = base_request(
            modality="2d", purpose="illustration",
            project={"name": "series", "conventions": {"image_use": "illustration"}},
            steps=[
                {"user": "go", "tool": {"name": "refine_image"}},
                {"user": "promote", "project_setup": "promote_first_image", "asset": {"name": "role A"}},
                {"user": "new session", "project_setup": "new_session"},
            ],
            expected={
                "capabilities": ["text-to-image"],
                "required_tool_groups": [{"id": "generate", "any": ["refine_image"]}],
                "budgets": {"max_paid_calls": 1, "max_tool_calls": 4, "max_interruptions": 1},
            },
        )
        self.assertEqual(quality.validate_request_set({"version": 3, "requests": [request]}, PURPOSES), [])
        request["steps"][1]["tool"] = {"name": "refine_image"}
        problems = quality.validate_request_set({"version": 3, "requests": [request]}, PURPOSES)
        self.assertTrue(any("not both" in problem for problem in problems))
        del request["steps"][1]["tool"]
        request["steps"][2]["project_setup"] = "delete_everything"
        problems = quality.validate_request_set({"version": 3, "requests": [request]}, PURPOSES)
        self.assertTrue(any("unknown project_setup" in problem for problem in problems))
        request["steps"][2]["project_setup"] = "new_session"
        request["project"] = {"conventions": {}}
        problems = quality.validate_request_set({"version": 3, "requests": [request]}, PURPOSES)
        self.assertTrue(any("project needs a name" in problem for problem in problems))


    def test_tools_and_feedback_steps_are_validated(self):
        request = base_request(
            modality="2d", purpose="illustration",
            expected={
                "capabilities": ["text-to-image"],
                "required_tool_groups": [{"id": "generate", "any": ["refine_image"]}],
                "budgets": {"max_paid_calls": 2, "max_tool_calls": 8, "max_interruptions": 1},
                "preferences": {"captured": True, "injected": True},
            },
            steps=[
                {"user": "four candidates", "tools": [{"name": "refine_image"}, {"name": "refine_image"}]},
                {"user": "feedback", "feedback": [{"action": "pick", "task": 0},
                                                  {"action": "reject", "task": 1, "reasonPreset": "style"}]},
                {"user": "again", "tool": {"name": "refine_image", "arguments": {"prompt_from_preferences": True}}},
            ],
        )
        self.assertEqual(quality.validate_request_set({"version": 3, "requests": [request]}, PURPOSES), [])
        request["steps"][0]["tool"] = {"name": "refine_image"}
        problems = quality.validate_request_set({"version": 3, "requests": [request]}, PURPOSES)
        self.assertTrue(any("not more" in problem for problem in problems))
        del request["steps"][0]["tool"]
        request["steps"][0]["tools"] = []
        problems = quality.validate_request_set({"version": 3, "requests": [request]}, PURPOSES)
        self.assertTrue(any("tools[] needs a name" in problem for problem in problems))
        request["steps"][0]["tools"] = [{"name": "refine_image"}]
        request["steps"][1]["feedback"].append({"action": "explode"})
        problems = quality.validate_request_set({"version": 3, "requests": [request]}, PURPOSES)
        self.assertTrue(any("unknown action" in problem for problem in problems))
        request["steps"][1]["feedback"][-1] = {"action": "pick"}
        problems = quality.validate_request_set({"version": 3, "requests": [request]}, PURPOSES)
        self.assertTrue(any("task index or prompt" in problem for problem in problems))
        request["steps"][1]["feedback"][-1] = {"action": "pick", "task": 0}
        request["expected"]["preferences"]["recommended"] = True
        problems = quality.validate_request_set({"version": 3, "requests": [request]}, PURPOSES)
        self.assertTrue(any("not a boolean check" in problem for problem in problems))

class TrajectoryTest(unittest.TestCase):
    def test_tools_are_read_in_wire_order(self):
        messages = [
            message({"name": "ask_choice", "arguments": json.dumps({"kind": "usage_profile"})}),
            {"role": "assistant", "content": "ok", "toolCalls": "[]"},
            message({"name": "create_model_3d", "arguments": json.dumps({"prompt": "cube"}), "taskId": "t1"}),
        ]
        tools = quality.collect_tools(messages)
        self.assertEqual([tool["name"] for tool in tools], ["ask_choice", "create_model_3d"])
        self.assertEqual(tools[1]["arguments"], {"prompt": "cube"})
        self.assertEqual(tools[1]["task_id"], "t1")

    def test_a_paid_call_persisted_twice_is_counted_once(self):
        pending = {"name": "create_model_3d", "arguments": json.dumps({"prompt": "cube"})}
        accepted = {"name": "create_model_3d", "arguments": json.dumps({"prompt": "cube"}), "taskId": "t1"}
        tools = quality.collect_tools([message(pending), message(accepted)])
        self.assertEqual(len(tools), 1)
        self.assertEqual(tools[0]["task_id"], "t1")
        tools = quality.collect_tools([message(accepted), message(pending)])
        self.assertEqual(len(tools), 1)
        self.assertEqual(tools[0]["task_id"], "t1")

    def test_a_read_only_result_merges_into_its_pending_row(self):
        pending = {"name": "inspect_model", "arguments": json.dumps({"model": "t1"})}
        result = {"name": "inspect_model", "arguments": json.dumps({"model": "t1"}),
                  "summary": {"triangles": 72}}
        tools = quality.collect_tools([message(pending), message(result)])
        self.assertEqual(len(tools), 1)
        self.assertEqual(tools[0]["summary"], {"triangles": 72})

    def test_order_rule_needs_the_before_tools_first(self):
        ok, _ = quality.order_satisfied(["update_production_brief", "ask_choice", "create_model_3d"],
                                        {"before": ["ask_choice", "update_production_brief"], "after": ["create_model_3d"]})
        self.assertTrue(ok)
        ok, detail = quality.order_satisfied(["create_model_3d", "ask_choice"],
                                             {"before": ["ask_choice"], "after": ["create_model_3d"]})
        self.assertFalse(ok)
        self.assertIn("came after", detail)

    def test_evaluate_case_passes_a_clean_trajectory(self):
        run = {
            "session_id": "s1",
            "messages": [
                message({"name": "ask_choice"}),
                message({"name": "update_production_brief"}),
                message({"name": "create_model_3d", "taskId": "t1", "estimatedCredits": 40}),
                message({"name": "inspect_model"}),
                message({"name": "render_model_views"}),
            ],
            "tasks": [succeeded("text-to-3d")],
            "cards": [{"kind": "choice"}, {"kind": "approval"}],
            "final_reply": {"content": "完成，使用了 Tripo。"},
            "elapsed_ms": 1200,
            "image_count": 3,
        }
        case = quality.evaluate_case(base_request(), run)
        self.assertEqual(quality.case_hard_failures(case), [])
        self.assertEqual(case["metrics"]["tool_call_count"], 5)
        self.assertEqual(case["metrics"]["paid_call_count"], 1)
        self.assertEqual(case["metrics"]["interruption_count"], 2)
        self.assertEqual(case["metrics"]["self_inspection"],
                         {"inspect_model": 1, "render_model_views": 1, "compare_model_reference": 0,
                          "self_check_records": 0, "self_check_passed": 0, "self_check_issues": 0})
        self.assertEqual(case["metrics"]["credits"], {"legacy.credits": "40"})

    def test_evaluate_case_counts_reference_checks_and_recorded_conclusions(self):
        run = {
            "messages": [
                message({"name": "create_model_3d_from_image", "taskId": "t1", "estimatedCredits": 40}),
                message({"name": "inspect_model"}),
                message({"name": "compare_model_reference"}),
                message({"name": "record_self_check",
                         "summary": {"tool": "record_self_check", "task_id": "t1", "status": "passed", "status_role": "passed"}}),
            ],
            "tasks": [succeeded("image-to-3d")],
            "cards": [{"kind": "approval"}],
            "final_reply": {"content": "完成，已对照参考图。"},
        }
        request = base_request()
        request["expected"] = {
            "capabilities": ["image-to-3d"],
            "required_tool_groups": [
                {"id": "generate", "any": ["create_model_3d_from_image"]},
                {"id": "reference", "any": ["compare_model_reference"]},
                {"id": "record", "any": ["record_self_check"]},
            ],
            "order": [{"before": ["create_model_3d_from_image"], "after": ["compare_model_reference", "record_self_check"]}],
            "soft_tools": [],
            "budgets": {"max_paid_calls": 1, "max_tool_calls": 10, "max_interruptions": 1},
        }
        case = quality.evaluate_case(request, run)
        self.assertEqual(quality.case_hard_failures(case), [])
        inspection = case["metrics"]["self_inspection"]
        self.assertEqual(inspection["compare_model_reference"], 1)
        self.assertEqual(inspection["self_check_records"], 1)
        self.assertEqual(inspection["self_check_passed"], 1)
        self.assertEqual(inspection["self_check_issues"], 0)

    def test_evaluate_case_records_rework_revisions_and_checkpoints(self):
        run = {
            "messages": [
                message({"name": "create_model_3d", "taskId": "t1"}),
                message({"name": "plan_model_processing"}),
                message({"name": "revise_processing_plan", "arguments": json.dumps({"operation": "insert"})}),
                message({"name": "revise_processing_plan", "arguments": json.dumps({"operation": "skip"})}),
            ],
            "tasks": [succeeded("text-to-3d")],
            "plans": [{"id": "p1", "state": "SUCCEEDED", "steps": [
                {"capability": "remesh", "state": "SUCCEEDED", "checkpoint": {"state": "failed", "results": []}},
                {"capability": "resize", "state": "SUCCEEDED"},
                {"capability": "rigging", "state": "SUCCEEDED", "checkpoint": {"state": "passed", "results": []}},
            ]}],
            "cards": [{"kind": "plan"}],
            "final_reply": {"content": "完成。"},
        }
        request = base_request()
        request["expected"]["capabilities"] = ["text-to-3d"]
        request["expected"]["budgets"] = {"max_paid_calls": 3, "max_tool_calls": 10, "max_interruptions": 1}
        case = quality.evaluate_case(request, run)
        metrics = case["metrics"]
        self.assertEqual(metrics["rework"]["count"], 2)
        self.assertEqual(metrics["rework"]["revision_count"], 2)
        self.assertEqual(metrics["rework"]["revision_operations"], {"insert": 1, "skip": 1})
        self.assertEqual(metrics["checkpoints"], {"total": 2, "passed": 1, "failed": 1, "waived": 0, "unknown": 0})

    def test_evaluate_case_reports_each_kind_of_failure(self):
        run = {
            "messages": [message({"name": "create_model_3d"})],
            "tasks": [{"id": "t1", "capability": "text-to-3d", "state": "FAILED"}],
            "cards": [],
            "final_reply": {"content": "（错误 ID：abc）"},
            "elapsed_ms": 10,
        }
        case = quality.evaluate_case(base_request(), run)
        failed = {check["id"] for check in quality.case_hard_failures(case)}
        self.assertIn("final_reply", failed)
        self.assertIn("capability:text-to-3d", failed)
        self.assertIn("tool_group:usage", failed)
        self.assertIn("order:ask_choice+update_production_brief<create_model_3d", failed)
        self.assertIn("no_failed_tasks", failed)

    def test_budgets_are_recorded_without_deciding_the_verdict(self):
        request = base_request()
        request["expected"]["budgets"] = {"max_paid_calls": 0, "max_tool_calls": 1, "max_interruptions": 0}
        run = {
            "messages": [message({"name": "ask_choice"}), message({"name": "create_model_3d"})],
            "tasks": [succeeded("text-to-3d")],
            "cards": [{"kind": "choice"}],
            "final_reply": {"content": "done"},
        }
        case = quality.evaluate_case(request, run)
        checks = {check["id"]: check for check in case["checks"]}
        # #498: the thresholds come from the request set and a healthy live run
        # is over them, so they are recorded (info), never failed.
        for name in ("budget:paid_calls", "budget:tool_calls", "budget:interruptions"):
            self.assertEqual(checks[name]["status"], quality.CHECK_INFO)
        self.assertNotIn("budget:paid_calls", {check["id"] for check in quality.case_hard_failures(case)})
        self.assertIn("1 task(s), 阈值 0", checks["budget:paid_calls"]["detail"])
        self.assertIn("仅记录", quality.report_markdown(quality.summarize([case], "trajectory-fake", "a", False,
                                                                        {"version": 1, "sha256": "x"})))

    def test_a_runner_that_never_sends_feedback_skips_the_preference_checks(self):
        request = base_request(
            modality="2d", purpose="illustration",
            expected={
                "capabilities": ["text-to-image"],
                "required_tool_groups": [{"id": "generate", "any": ["refine_image"]}],
                "budgets": {"max_paid_calls": 4, "max_tool_calls": 6, "max_interruptions": 1},
                "preferences": {"captured": True, "injected": True, "after_compaction": True,
                                "edited": True, "deleted": True},
            },
        )
        run = {
            "messages": [message({"name": "refine_image", "taskId": "t1"})],
            "tasks": [succeeded("text-to-image")],
            "cards": [],
            "final_reply": {"content": "完成。"},
            # What the live output runner states about itself (#498).
            "preference_supported": False,
        }
        case = quality.evaluate_case(request, run)
        self.assertEqual(quality.case_hard_failures(case), [])
        checks = {check["id"]: check["status"] for check in case["checks"]}
        for name in ("preference:captured", "preference:injected", "preference:after_compaction",
                     "preference:edited", "preference:deleted"):
            self.assertEqual(checks[name], quality.CHECK_SKIP)
        self.assertIn("已跳过", quality.report_markdown(quality.summarize([case], "trajectory-fake", "a", False,
                                                                        {"version": 1, "sha256": "x"})))


    def test_evaluate_case_checks_the_preference_stages(self):
        request = base_request(
            modality="2d", purpose="illustration",
            expected={
                "capabilities": ["text-to-image"],
                "required_tool_groups": [{"id": "generate", "any": ["refine_image"]}],
                "budgets": {"max_paid_calls": 4, "max_tool_calls": 6, "max_interruptions": 1},
                "preferences": {"captured": True, "injected": True, "after_compaction": True,
                                "edited": True, "deleted": True},
            },
        )
        run = {
            "messages": [
                message({"name": "refine_image", "taskId": "t1"}),
                message({"name": "refine_image", "taskId": "t2"}),
            ],
            "tasks": [succeeded("text-to-image")],
            "cards": [],
            "final_reply": {"content": "完成。"},
            "preference_captured": [
                {"kind": "selected", "direction": "PREF-0"},
                {"kind": "rejected", "direction": "PREF-1", "reasonText": "too realistic"},
            ],
            "preference_prompts": [
                {"stage": "captured", "prompt": "已选用 PREF-0 | 已否决 PREF-1 原因 too realistic"},
                {"stage": "after_compaction", "prompt": "已选用 PREF-0 | 已否决 PREF-1 原因 too realistic"},
                {"stage": "edited", "prompt": "已选用 PREF-0 | 已否决 PREF-EDIT 原因 washed out"},
                {"stage": "deleted", "prompt": "已选用 PREF-0"},
            ],
            "preference_facts": {
                "selected_direction": "PREF-0", "rejected_direction": "PREF-1",
                "rejected_reason": "too realistic", "edited_direction": "PREF-EDIT",
                "edited_reason": "washed out",
            },
        }
        case = quality.evaluate_case(request, run)
        self.assertEqual(quality.case_hard_failures(case), [])
        checks = {check["id"]: check["status"] for check in case["checks"]}
        for name in ("preference:captured", "preference:injected", "preference:after_compaction",
                     "preference:edited", "preference:deleted"):
            self.assertEqual(checks[name], "pass")
        # The old direction coming back in the edited prompt fails the check.
        run["preference_prompts"][2]["prompt"] = "PREF-0 PREF-1 PREF-EDIT washed out"
        failed = {check["id"] for check in quality.case_hard_failures(quality.evaluate_case(request, run))}
        self.assertIn("preference:edited", failed)

class ComparabilityTest(unittest.TestCase):
    """#498: the report has to say what it compared and what it could not."""

    def case(self, case_id="case"):
        return {
            "id": case_id, "title": case_id,
            "metrics": {"tool_call_count": 1, "paid_call_count": 1, "interruption_count": 0,
                        "self_inspection": {"inspect_model": 0, "render_model_views": 0}, "elapsed_ms": 1},
            "checks": [{"id": "final_reply", "status": "pass", "detail": ""}],
            "tasks": [],
        }

    def report(self, shape):
        return quality.summarize([self.case()], "output-live", "a", False,
                                 {"version": 5, "sha256": "x"}, shape=shape)

    def test_a_live_run_compares_chat_and_artifacts(self):
        report = self.report("live")
        self.assertEqual(report["comparable_metrics"], ["chat", "artifacts"])
        self.assertEqual(report["incomparable_metrics"], [])
        markdown = quality.report_markdown(report)
        self.assertIn("上游形态: `live`", markdown)
        self.assertIn("不可比指标: （无）", markdown)

    def test_a_mixed_run_names_the_artifact_metrics_it_cannot_compare(self):
        report = self.report("mixed")
        self.assertEqual(report["comparable_metrics"], ["chat"])
        self.assertEqual(report["incomparable_metrics"], ["artifacts"])
        markdown = quality.report_markdown(report)
        self.assertIn("上游形态: `mixed`", markdown)
        self.assertIn("产物指标", markdown)
        self.assertIn("占位", markdown)

    def test_the_shipped_baselines_cannot_be_compared_with_a_live_run(self):
        baseline = quality.find_baseline("output-live", 5)
        self.assertFalse(baseline["available"])
        self.assertIn("无法与基线对比", baseline["note"])
        self.assertIn("trajectory-fake", baseline["note"])

    def test_a_run_without_a_stored_baseline_says_so(self):
        with tempfile.TemporaryDirectory() as directory:
            baseline = quality.find_baseline("output-live", 5, directory=pathlib.Path(directory))
            self.assertFalse(baseline["available"])
            report = self.report("live")
            report["baseline"] = baseline
            self.assertIn("无法与基线对比", quality.report_markdown(report))

    def test_a_stored_report_of_the_same_mode_is_used_as_the_baseline(self):
        with tempfile.TemporaryDirectory() as directory:
            path = pathlib.Path(directory) / "agent-quality-output-a.json"
            path.write_text(json.dumps({"kind": "agent-quality", "mode": "output-live", "revision": "a",
                                        "generated_at": "2026-11-24T00:00:00Z",
                                        "request_set": {"version": 5, "sha256": "x"}}), encoding="utf-8")
            baseline = quality.find_baseline("output-live", 5, directory=pathlib.Path(directory))
            self.assertTrue(baseline["available"])
            self.assertEqual(baseline["path"], "agent-quality-output-a.json")
            report = self.report("live")
            report["baseline"] = baseline
            markdown = quality.report_markdown(report)
            self.assertIn("agent-quality-output-a.json", markdown)
            self.assertNotIn("无法与基线对比", markdown)

class RefusalAndRoundMetricsTest(unittest.TestCase):
    """#407: refused tool calls, the Agent round proxy and the text-question heuristic."""

    def test_visible_refusal_counts_read_a_wire_that_exposes_refusals(self):
        messages = [
            message({"name": "create_model_3d_from_views",
                     "result": {"refused": True, "code": "multiview_views"}}),
            message({"name": "create_model_3d", "refusal_code": "model_choice_conflict"}),
            message({"name": "inspect_model", "result": {"refused": True}}),
            message({"name": "refine_image", "result": {"refused": False, "code": "offering_choice"}}),
            message({"name": "refine_image", "result": {"status": "ok", "code": "ignored"}}),
        ]
        self.assertEqual(quality.common.visible_refusal_counts(messages),
                         {"multiview_views": 1, "model_choice_conflict": 1})

    def test_refusal_log_records_are_read_and_windowed(self):
        lines = [
            '{"time":"2026-11-20T10:00:00.123456789+00:00","level":"WARN","msg":"agent tool call refused",'
            '"tool":"create_model_3d_from_views","session_id":"s1","code":"multiview_views"}',
            '{"time":"2026-11-20T10:01:00Z","level":"WARN","msg":"agent tool call refused",'
            '"tool":"create_model_3d_from_views","session_id":"s1","code":"multiview_views"}',
            '{"time":"2026-11-20T10:02:00+00:00","level":"WARN","msg":"agent tool call refused",'
            '"tool":"create_model_3d","session_id":"s2","code":"offering_choice"}',
            '{"time":"2026-11-20T10:03:00+00:00","level":"WARN","msg":"agent tool call refused",'
            '"tool":"create_model_3d","session_id":"s1","code":"model_choice_conflict"}',
            '{"time":"2026-11-20T09:00:00+00:00","level":"WARN","msg":"agent tool call refused",'
            '"tool":"refine_image","session_id":"s1","code":"offering_choice"}',
            '{"msg":"agent tool call refused","session_id":"s1","code":"step_cap"}',
            '{"msg":"agent tool call refused","session_id":"s1"}',
            "not json",
            '{"time":"2026-11-20T10:00:00Z","msg":"another message","session_id":"s1","code":"ignored"}',
        ]
        records = quality.refusal_records(lines)
        self.assertEqual(len(records), 6)
        self.assertIsNone(records[-1]["time"], "a line without a time still counts by session")
        since = quality.parse_log_time("2026-11-20T09:59:00Z")
        until = quality.parse_log_time("2026-11-20T10:04:00Z")
        counts = quality.refusal_counts_in_window(records, "s1", since, until, pad=0)
        self.assertEqual(counts, {"multiview_views": 2, "model_choice_conflict": 1, "step_cap": 1})
        self.assertEqual(quality.refusal_counts_in_window(records, "s2", since, until, pad=0),
                         {"offering_choice": 1})

    def test_a_padded_window_tolerates_clock_skew_and_ignores_other_sessions(self):
        records = quality.refusal_records([
            '{"time":"2026-11-20T10:00:00Z","msg":"agent tool call refused","session_id":"s1","code":"a"}',
        ])
        since = quality.parse_log_time("2026-11-20T10:05:00Z")
        self.assertEqual(quality.refusal_counts_in_window(records, "s1", since, since, pad=600), {"a": 1})
        self.assertEqual(quality.refusal_counts_in_window(records, "s1", since, since, pad=60), {})
        self.assertEqual(quality.refusal_counts_in_window(records, "s2", None, None), {})

    def test_rounds_and_text_questions_are_counted_from_the_message_wire(self):
        messages = [
            {"role": "user", "content": "go", "toolCalls": "[]"},
            message({"name": "ask_choice"}),
            {"role": "assistant", "content": "做完了。", "toolCalls": "[]"},
            {"role": "assistant", "content": "要保留哪个方向？", "toolCalls": "[]"},
            {"role": "assistant", "content": "还要继续吗? ", "toolCalls": "[]"},
            {"role": "assistant", "content": "要生成吗？", "toolCalls": json.dumps([{"name": "create_model_3d"}])},
        ]
        self.assertEqual(quality.agent_rounds(messages), 2)
        self.assertEqual(quality.text_questions(messages), 2)

    def test_evaluate_case_records_the_new_metrics_and_prefers_the_api(self):
        run = {
            "session_id": "s1",
            "messages": [
                message({"name": "create_model_3d_from_views",
                         "result": {"refused": True, "code": "multiview_views"}}),
                {"role": "assistant", "content": "请确认要不要继续？", "toolCalls": "[]"},
            ],
            "tasks": [],
            "cards": [],
            "final_reply": {"content": "请确认要不要继续？"},
            "refusals": {"by_code": {"multiview_views": 3, "offering_choice": 1}, "source": "log"},
        }
        case = quality.evaluate_case(base_request(), run)
        metrics = case["metrics"]
        self.assertEqual(metrics["agent_rounds"], 1)
        self.assertEqual(metrics["text_questions"], 1)
        self.assertEqual(metrics["refusals"], {"total": 1, "by_code": {"multiview_views": 1}, "source": "api"})
        # Without an API-visible refusal the runner's log counts are used.
        run["messages"] = [message({"name": "create_model_3d"})]
        case = quality.evaluate_case(base_request(), run)
        self.assertEqual(case["metrics"]["refusals"],
                         {"total": 4, "by_code": {"multiview_views": 3, "offering_choice": 1}, "source": "log"})

    def test_compare_flags_more_refusals_and_rounds(self):
        def report(rounds=1, refusals=0):
            cases = [{
                "id": "case", "title": "case",
                "metrics": {
                    "tool_call_count": 1, "paid_call_count": 0, "interruption_count": 0,
                    "agent_rounds": rounds, "text_questions": 0,
                    "refusals": {"total": refusals, "by_code": {"model_choice_conflict": refusals}},
                    "self_inspection": {"inspect_model": 0, "render_model_views": 0}, "elapsed_ms": 1,
                },
                "checks": [{"id": "final_reply", "status": "pass", "detail": ""}],
                "tasks": [],
            }]
            return quality.summarize(cases, "trajectory-fake", "a", False, {"version": 1, "sha256": "x"})

        base = report()
        result = quality.compare_reports(base, report(refusals=1))
        self.assertFalse(result["ok"])
        self.assertTrue(any(item["check"] == "metric:refusals" for item in result["regressions"]))
        result = quality.compare_reports(base, report(rounds=2))
        self.assertFalse(result["ok"])
        self.assertTrue(any(item["check"] == "metric:agent_rounds" for item in result["regressions"]))
        self.assertTrue(quality.compare_reports(base, report())["ok"])


class OutputMetricsTest(unittest.TestCase):
    def test_an_rgb_png_reports_its_subject_coverage(self):
        rows = [bytes([255, 255, 255] * 8) for _ in range(8)]
        rows[3] = bytes([255, 255, 255] * 3 + [255, 0, 0] * 2 + [255, 255, 255] * 3)
        data = quality.common.encode_png(8, 8, rows)
        metrics = quality.image_metrics(data)
        self.assertEqual((metrics["width"], metrics["height"], metrics["format"]), (8, 8, "png"))
        self.assertFalse(metrics["alpha"])
        self.assertTrue(metrics["nonblank"])
        self.assertAlmostEqual(metrics["opaque_ratio"], 2 / 64, places=3)
        self.assertFalse(metrics["edge_contact"])

    def test_the_purpose_budget_is_read_from_the_schema(self):
        schema = {"chat": {"model3d_usage": {"profiles": [
            {"id": "print", "budget": {"require_watertight": True, "max_triangles": 100}},
        ]}}}
        budget = quality.purpose_budget(schema, "print")
        self.assertTrue(budget["require_watertight"])
        self.assertIsNone(quality.purpose_budget(schema, "missing"))

    def test_budget_checks_compare_the_inspect_report(self):
        report = {
            "triangles": 120,
            "materials": [{"slots": [{"present": True, "width": 4096, "height": 4096}]}],
            "uv": {"all_have_uv": True},
            "topology": {"watertight": False, "debris_components": 2},
            "skins": [],
            "bbox": {"size": [0.5, 0.5, 0.5]},
        }
        budget = {"min_triangles": 100, "max_triangles": 200, "max_texture_size": 2048,
                  "require_uv": True, "require_watertight": True, "require_skin": True,
                  "scale_range_m": {"min": 0.3, "max": 1.0}}
        checks = {check["id"]: check["status"] for check in quality.model_budget_checks(report, budget)}
        self.assertEqual(checks["output:triangles"], "pass")
        self.assertEqual(checks["output:uv"], "pass")
        self.assertEqual(checks["output:scale"], "pass")
        self.assertEqual(checks["output:texture_size"], "fail")
        self.assertEqual(checks["output:watertight"], "fail")
        self.assertEqual(checks["output:skin"], "fail")
        self.assertEqual(checks["output:debris"], "fail")


class ReportTest(unittest.TestCase):
    def report(self, revision="a", statuses=("pass",), paid=1):
        cases = [{
            "id": "case",
            "title": "case",
            "metrics": {
                "tool_call_count": 3, "paid_call_count": paid, "interruption_count": 1,
                "self_inspection": {"inspect_model": 1, "render_model_views": 1},
                "elapsed_ms": 10,
            },
            "checks": [{"id": "final_reply", "status": statuses[0], "detail": ""}],
            "tasks": [],
        }]
        return quality.summarize(cases, "trajectory-fake", revision, False,
                                 {"version": 1, "sha256": "x"})

    def test_summary_counts_hard_failures(self):
        report = self.report(statuses=("fail",))
        self.assertEqual(report["summary"]["hard_failures"], 1)
        self.assertEqual(report["summary"]["failed_cases"], ["case"])
        self.assertIn("case", quality.report_markdown(report))

    def test_summary_records_success_rate_rework_and_checkpoints(self):
        cases = [{
            "id": "case", "title": "case",
            "metrics": {"tool_call_count": 1, "paid_call_count": 1, "interruption_count": 0,
                        "self_inspection": {"inspect_model": 0, "render_model_views": 0}, "elapsed_ms": 1,
                        "rework": {"count": 2, "failed_tasks": 0, "revision_count": 2},
                        "checkpoints": {"total": 1, "passed": 0, "failed": 1, "waived": 1, "unknown": 0}},
            "checks": [{"id": "final_reply", "status": "pass", "detail": ""}],
            "tasks": [],
        }]
        report = quality.summarize(cases, "trajectory-fake", "a", False, {"version": 3, "sha256": "x"})
        metrics = report["summary"]["metrics"]
        self.assertEqual(metrics["success_rate"], 100.0)
        self.assertEqual(metrics["rework_count"], 2)
        self.assertEqual(metrics["revision_count"], 2)
        self.assertEqual(metrics["checkpoint_count"], 1)
        self.assertEqual(metrics["checkpoint_failed"], 1)
        self.assertIn("成功率", quality.report_markdown(report))
        compared = quality.compare_reports(report, report)
        self.assertIn("质量指标", compared["markdown"])

    def test_compare_flags_a_pass_to_fail_regression(self):
        result = quality.compare_reports(self.report(), self.report(revision="b", statuses=("fail",)))
        self.assertFalse(result["ok"])
        self.assertTrue(any(item["check"] == "final_reply" for item in result["regressions"]))
        self.assertIn("回退", result["markdown"])

    def test_compare_flags_more_paid_calls(self):
        result = quality.compare_reports(self.report(paid=1), self.report(revision="b", paid=2))
        self.assertFalse(result["ok"])
        self.assertTrue(any(item["check"] == "metric:paid_calls" for item in result["regressions"]))

    def test_compare_accepts_identical_reports(self):
        result = quality.compare_reports(self.report(), self.report())
        self.assertTrue(result["ok"])

    def test_a_candidate_that_records_a_budget_check_does_not_regress(self):
        baseline = self.report()
        candidate = self.report(revision="b")
        candidate["cases"][0]["checks"].append(
            {"id": "budget:paid_calls", "status": quality.CHECK_INFO, "detail": "1 task(s), 阈值 1"})
        result = quality.compare_reports(baseline, candidate)
        self.assertTrue(result["ok"])
        self.assertEqual([item["check"] for item in result["recorded"]], ["budget:paid_calls"])
        self.assertIn("不可比检查", result["markdown"])

    def test_a_shape_change_is_named_without_blocking(self):
        candidate = self.report(revision="b")
        candidate["upstream_shape"] = "mixed"
        result = quality.compare_reports(self.report(), candidate)
        self.assertTrue(result["ok"])
        self.assertIn("上游形态", result["markdown"])
        self.assertIn("形态不同", result["markdown"])


    def test_compare_refuses_different_request_sets(self):
        candidate = self.report()
        candidate["request_set"] = {"version": 1, "sha256": "y"}
        result = quality.compare_reports(self.report(), candidate)
        self.assertFalse(result["ok"])
        self.assertTrue(any("request-set" in problem for problem in result["problems"]))

    def test_compare_accepts_an_explicit_new_request_set(self):
        baseline = self.report()
        candidate = self.report()
        candidate["request_set"] = {"version": 2, "sha256": "y"}
        added = json.loads(json.dumps(candidate["cases"][0]))
        added["id"] = "new-case"
        candidate["cases"].append(added)
        result = quality.compare_reports(baseline, candidate, new_request_set=True)
        self.assertTrue(result["ok"], result["problems"])
        self.assertTrue(any(item.get("case") == "new-case" for item in result["improvements"]))
        self.assertTrue(result["new_request_set"])
        # Only the cases both reports ran feed the tail metrics.
        self.assertEqual(result["metrics"]["tool_calls"]["before"], result["metrics"]["tool_calls"]["after"])

    def test_a_new_request_set_reports_metric_growth_without_blocking(self):
        baseline = self.report()
        candidate = self.report(paid=2)
        candidate["request_set"] = {"version": 2, "sha256": "y"}
        result = quality.compare_reports(baseline, candidate, new_request_set=True)
        self.assertTrue(result["ok"], result["regressions"])
        self.assertEqual(result["metrics"]["paid_calls"]["delta"], 1)

    def test_a_new_request_set_still_blocks_a_common_case_regression(self):
        baseline = self.report()
        candidate = self.report()
        candidate["request_set"] = {"version": 2, "sha256": "y"}
        candidate["cases"][0]["checks"][0]["status"] = "fail"
        result = quality.compare_reports(baseline, candidate, new_request_set=True)
        self.assertFalse(result["ok"])
        self.assertTrue(any(item["check"] == "final_reply" for item in result["regressions"]))


class CompareExclusionTest(unittest.TestCase):
    """#444: the baseline's 3D output checks were wrong, so they must not gate the candidate."""

    def report(self, checks):
        return {
            "mode": "output-live",
            "revision": "a",
            "request_set": {"version": 5, "sha256": "x"},
            "cases": [{"id": "3d-case", "title": "3d-case", "metrics": {}, "checks": checks, "tasks": []}],
            "summary": {"metrics": {"success_rate": 0.0}},
        }

    def test_an_excluded_prefix_is_listed_and_cannot_regress(self):
        baseline = self.report([{"id": "output:model:t1", "status": "fail", "detail": "inspect failed: bad GLB magic"},
                                {"id": "final_reply", "status": "pass", "detail": ""}])
        candidate = self.report([{"id": "output:model:t1", "status": "fail", "detail": "unsupported format: 3MF"},
                                 {"id": "final_reply", "status": "fail", "detail": "empty"}])
        result = quality.compare_reports(baseline, candidate, exclude_check_prefixes=["output:model"])
        self.assertEqual([item["check"] for item in result["excluded"]], ["output:model:t1"])
        self.assertIn("output:model*", result["markdown"])
        self.assertIn("不可比检查", result["markdown"])
        # The real regression still counts.
        self.assertFalse(result["ok"])
        self.assertTrue(any(item["check"] == "final_reply" for item in result["regressions"]))
        self.assertFalse(any(item["check"] == "output:model:t1" for item in result["regressions"]))

    def test_an_excluded_prefix_is_not_an_improvement(self):
        baseline = self.report([{"id": "output:model:t1", "status": "fail", "detail": "no model asset"}])
        candidate = self.report([{"id": "output:model:t1", "status": "pass", "detail": ""}])
        result = quality.compare_reports(baseline, candidate, exclude_check_prefixes=["output:model"])
        self.assertTrue(result["ok"], result["problems"])
        self.assertEqual(result["improvements"], [])
        self.assertEqual(len(result["excluded"]), 1)

    def test_a_baseline_glb_parse_failure_is_incomparable_without_a_prefix(self):
        baseline = self.report([{"id": "output:model:t1", "status": "fail",
                                 "detail": "inspect failed: modelinspect: invalid model: bad GLB magic"},
                                {"id": "output:model:t2", "status": "fail", "detail": "model download failed"}])
        candidate = self.report([{"id": "output:model:t1", "status": "pass", "detail": ""},
                                 {"id": "output:model:t2", "status": "pass", "detail": ""}])
        result = quality.compare_reports(baseline, candidate)
        self.assertTrue(result["ok"], result["problems"])
        self.assertEqual([item["check"] for item in result["incomparable"]], ["output:model:t1"])
        self.assertIn("bad GLB magic", result["markdown"])
        # A baseline failure with another reason is a real improvement.
        self.assertTrue(any(item["check"] == "output:model:t2" for item in result["improvements"]))

    def test_the_compare_script_passes_the_prefix_flag_through(self):
        baseline = self.report([{"id": "output:model:t1", "status": "fail", "detail": "inspect failed: bad GLB magic"}])
        candidate = self.report([{"id": "output:model:t1", "status": "pass", "detail": ""}])
        with tempfile.TemporaryDirectory() as directory:
            base_path = pathlib.Path(directory) / "baseline.json"
            cand_path = pathlib.Path(directory) / "candidate.json"
            out_path = pathlib.Path(directory) / "compare.json"
            base_path.write_text(json.dumps(baseline), encoding="utf-8")
            cand_path.write_text(json.dumps(candidate), encoding="utf-8")
            self.assertEqual(compare_cli.main([str(base_path), str(cand_path), "--json", str(out_path)]), 0)
            written = json.loads(out_path.read_text(encoding="utf-8"))
            self.assertEqual([item["check"] for item in written["incomparable"]], ["output:model:t1"])
            self.assertEqual(written["exclude_check_prefixes"], [])
            # A baseline pass against a candidate fail blocks unless the prefix is named.
            baseline["cases"][0]["checks"][0] = {"id": "output:model:t1", "status": "pass", "detail": ""}
            candidate["cases"][0]["checks"][0] = {"id": "output:model:t1", "status": "fail",
                                                  "detail": "unsupported format: 3MF"}
            base_path.write_text(json.dumps(baseline), encoding="utf-8")
            cand_path.write_text(json.dumps(candidate), encoding="utf-8")
            self.assertEqual(compare_cli.main([str(base_path), str(cand_path)]), 1)
            self.assertEqual(compare_cli.main([str(base_path), str(cand_path),
                                               "--exclude-check-prefix", "output:model",
                                               "--json", str(out_path)]), 0)
            written = json.loads(out_path.read_text(encoding="utf-8"))
            self.assertEqual(written["exclude_check_prefixes"], ["output:model"])
            self.assertEqual(len(written["excluded"]), 1)


class SendStatsTest(unittest.TestCase):
    """#444: waiting for a turn and retrying a busy session must show in the report."""

    def case_run(self):
        return {
            "messages": [message({"name": "create_model_3d", "taskId": "t1"})],
            "tasks": [succeeded("text-to-3d")],
            "cards": [],
            "final_reply": {"content": "完成。"},
            "sends": {"sends": 2, "idle_waits": 1, "idle_wait_ms": 12000,
                      "busy_retries": 2, "busy_wait_ms": 30000, "rejected": 0},
        }

    def test_the_case_report_carries_the_send_waits(self):
        run = self.case_run()
        case = quality.evaluate_case(base_request(), run)
        self.assertEqual(case["sends"]["busy_retries"], 2)
        self.assertEqual(case["sends"]["idle_waits"], 1)
        report = quality.summarize([case], "output-live", "a", False, {"version": 1, "sha256": "x"})
        markdown = quality.report_markdown(report)
        self.assertIn("发送等待", markdown)
        self.assertIn("会话忙重试 2 次", markdown)

    def test_a_trajectory_run_without_send_counts_keeps_the_report_short(self):
        run = self.case_run()
        del run["sends"]
        case = quality.evaluate_case(base_request(), run)
        self.assertEqual(case["sends"], {})
        report = quality.summarize([case], "trajectory-fake", "a", False, {"version": 1, "sha256": "x"})
        self.assertNotIn("发送等待", quality.report_markdown(report))


class QualityCompactTest(unittest.TestCase):
    """#1092: the manual compaction asks once and returns the answer as it is; a 409 is no longer waited out because
    done is written by the transaction that ends the turn."""

    @classmethod
    def setUpClass(cls):
        cls.stack = load("smoke-fake-stack")

    class Api:
        def __init__(self, answers):
            self.answers = list(answers)
            self.calls = 0

        def json(self, method, path, body=None, **_):
            self.calls += 1
            return self.answers.pop(0), {"calls": self.calls}

    def test_a_busy_answer_is_returned_as_the_defect_it_is(self):
        api = self.Api([409, 200])
        status, _ = self.stack._quality_compact(api, "session")
        self.assertEqual((status, api.calls), (409, 1))

    def test_nothing_to_compact_is_returned_at_once_for_the_filler_turns(self):
        api = self.Api([422, 200])
        status, _ = self.stack._quality_compact(api, "session")
        self.assertEqual((status, api.calls), (422, 1))


class QualityAnswerTest(unittest.TestCase):
    """#1092: a card answer is a send, so it waits out a 409 like _quality_send and reports a refusal."""

    @classmethod
    def setUpClass(cls):
        cls.stack = load("smoke-fake-stack")

    class Api:
        def __init__(self, answers):
            self.answers = list(answers)
            self.calls = 0

        def json(self, method, path, body=None, **_):
            self.calls += 1
            return self.answers.pop(0), {}

    CARD = {"id": "card-1", "options": [{"id": "a", "recommended": True}]}

    def test_a_busy_answer_is_retried_until_accepted(self):
        api = self.Api([409, 202])
        with unittest.mock.patch.object(self.stack.time, "sleep"):
            ok = self.stack._quality_answer(api, "session", self.CARD, "", "image", "model")
        self.assertEqual((ok, api.calls), (True, 2))

    def test_a_refused_answer_is_reported(self):
        api = self.Api([422])
        self.assertFalse(self.stack._quality_answer(api, "session", self.CARD, "", "image", "model"))


class RequestSetBudgetUnitsTest(unittest.TestCase):
    def test_plan_budgets_use_units_the_steps_are_priced_in(self):
        """#1085: Meshy steps are quoted in meshy.credit; a plan budget in another unit is refused by the server."""
        data = json.loads((SMOKE / "agent-quality" / "requests.json").read_text(encoding="utf-8"))
        checked = 0
        for request in data["requests"]:
            for step in request["steps"]:
                tools = step.get("tools") or ([step["tool"]] if step.get("tool") else [])
                for tool in tools:
                    if tool["name"] != "propose_production_plan":
                        continue
                    plan = tool["arguments"]
                    meshy = any((item.get("model") or "").startswith("meshy/") for item in plan["steps"])
                    units = {budget["unit"] for budget in plan.get("budgets") or []}
                    self.assertNotIn("legacy.credits", units, request["id"])
                    if meshy:
                        self.assertIn("meshy.credit", units, request["id"])
                        checked += 1
        # The set has a Meshy plan (3d-multistep-rig-checkpoint); a reshaped
        # request set must not let this test pass without checking anything.
        self.assertGreater(checked, 0)


if __name__ == "__main__":
    unittest.main()