"""Offline tests of the promotion rules in scripts/release-promotion.py (#74).

These are the checks release-env.py applies before an environment with promote_from
(prod) receives a revision: exact revision, native acceptance report, manifest.
"""
import importlib.util
import json
from pathlib import Path
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("release_promotion", ROOT / "scripts/release-promotion.py")
promotion = importlib.util.module_from_spec(spec)
spec.loader.exec_module(promotion)

SHA = "a" * 40
TAG = "aaaaaaa-20261019T010000Z"
FORGE = "https://forge.example.invalid/owner/project"
EVIDENCE = FORGE + "/issues/63#issuecomment-123"
COMMENT_ISSUE = "https://api.forge.example.invalid/repos/owner/project/issues/63"


def acceptance():
    return {"prod_promotion": 1, "revision": SHA, "image_tag": TAG,
            "checks": {name: {"status": "pass", "failed": 0, "passed": 1,
                              "evidence": EVIDENCE} for name in ("L0", "L1", "L1_agent", "related")}}


def note(report):
    return "```json\n" + json.dumps(report) + "\n```"


class PromotionRuleTests(unittest.TestCase):
    def test_acceptance_comment_is_read_from_the_configured_github_issue(self):
        comment = {"body": "accepted", "issue_url": COMMENT_ISSUE}
        with patch.object(promotion, "run", return_value=json.dumps(comment)) as run:
            self.assertEqual(promotion.read_acceptance_comment("owner/project", 63, 123), comment)
            run.assert_called_once_with("gh", "api", "repos/owner/project/issues/comments/123")
        for issue_url in ("https://api.forge.example.invalid/repos/owner/project/issues/7",
                          "https://api.forge.example.invalid/repos/other/project/issues/63", None):
            with patch.object(promotion, "run", return_value=json.dumps({"body": "accepted", "issue_url": issue_url})):
                with self.assertRaises(promotion.ReleaseError):
                    promotion.read_acceptance_comment("owner/project", 63, 123)

    def test_exact_revision_and_native_acceptance_required(self):
        report = acceptance()
        self.assertEqual(promotion.acceptance_from_note(note(report), SHA, FORGE), report)
        for bad in ("main", "a" * 7, "a" * 39 + ";", "A" * 40, " " + SHA):
            with self.subTest(bad=bad), self.assertRaises(promotion.ReleaseError):
                promotion.validate_revision(bad)
        for body in (EVIDENCE, "{}", "```json\n{}\n```", "```json\n{broken}\n```"):
            with self.assertRaises(promotion.ReleaseError):
                promotion.acceptance_from_note(body, SHA, FORGE)

    def test_two_reports_in_one_note_are_refused(self):
        with self.assertRaises(promotion.ReleaseError):
            promotion.acceptance_from_note(note(acceptance()) + "\n" + note(acceptance()), SHA, FORGE)

    def test_wrong_revision_failed_missing_or_soft_failed_check_refused(self):
        cases = []
        report = acceptance(); report["revision"] = "b" * 40; cases.append(report)
        report = acceptance(); del report["checks"]["L1_agent"]; cases.append(report)
        for field, value in (("status", "soft-fail"), ("failed", 1), ("passed", 0), ("evidence", "https://example.com/pass")):
            report = acceptance(); report["checks"]["L0"][field] = value; cases.append(report)
        report = acceptance(); report["checks"]["L1"]["skipped"] = 1; cases.append(report)
        report = acceptance(); report["checks"]["related"]["soft_failed"] = 1; cases.append(report)
        report = acceptance(); report["image_tag"] = "not-a-tag"; cases.append(report)
        for report in cases:
            with self.subTest(report=report), self.assertRaises(promotion.ReleaseError):
                promotion.acceptance_from_note(note(report), SHA, FORGE)

    def test_acceptance_needs_a_configured_forge_and_evidence_under_it(self):
        with self.assertRaises(promotion.ReleaseError):
            promotion.acceptance_from_note(note(acceptance()), SHA, None)
        with self.assertRaises(promotion.ReleaseError):
            promotion.acceptance_from_note(note(acceptance()), SHA, "https://other.example.invalid/group/project")

    def test_acceptance_cannot_replace_the_test_release_manifest(self):
        promotion.validate_manifest(f"{TAG} {SHA} 2026-10-19T01:00:00Z\n", SHA, TAG)
        for text in ("", f"other {SHA} 2026-10-19T01:00:00Z", f"{TAG} {'b'*40} 2026-10-19T01:00:00Z"):
            with self.assertRaises(promotion.ReleaseError):
                promotion.validate_manifest(text, SHA, TAG)

    def test_command_failures_report_only_the_command_name(self):
        with self.assertRaises(promotion.ReleaseError) as caught:
            promotion.run("false")
        self.assertEqual(str(caught.exception), "release command failed: false")


GATE_EVIDENCE = FORGE + "/issues/2#issuecomment-456"


def gated_acceptance():
    report = acceptance()
    report["prod_promotion"] = 2
    report["release_gate"] = {"status": "pass", "evidence": GATE_EVIDENCE}
    return report


def gate_receipt(**changes):
    receipt = {"release_gate": 1, "revision": SHA, "status": "pass", "rules_version": 1,
               "base": "v1.9.5", "changed_issues": [704], "checked_at": "2026-11-28"}
    receipt.update(changes)
    return receipt


class ReleaseGateReferenceTests(unittest.TestCase):
    """#707: a format-2 acceptance report points at a passing release gate receipt for the revision."""

    def test_format_two_carries_a_passing_gate_reference(self):
        report = gated_acceptance()
        self.assertEqual(promotion.acceptance_from_note(note(report), SHA, FORGE), report)
        self.assertEqual(promotion.gate_reference(report, FORGE), (2, 456))

    def test_format_one_still_reads_but_has_no_gate_reference(self):
        report = acceptance()
        self.assertEqual(promotion.acceptance_from_note(note(report), SHA, FORGE), report)
        with self.assertRaises(promotion.ReleaseError):
            promotion.gate_reference(report, FORGE)

    def test_format_two_without_or_with_a_bad_gate_record_is_refused(self):
        cases = []
        report = gated_acceptance(); del report["release_gate"]; cases.append(report)
        report = gated_acceptance(); report["release_gate"] = "pass"; cases.append(report)
        for status in ("fail", "PASS", None):
            report = gated_acceptance(); report["release_gate"]["status"] = status; cases.append(report)
        for evidence in (None, "", "https://example.com/issues/2#issuecomment-1", FORGE + "/issues/2",
                         FORGE + "/pull/2#issuecomment-1", FORGE + "/issues/2#issuecomment-1 extra"):
            report = gated_acceptance(); report["release_gate"]["evidence"] = evidence; cases.append(report)
        report = gated_acceptance(); report["prod_promotion"] = 3; cases.append(report)
        for report in cases:
            with self.subTest(report=report.get("release_gate"), version=report["prod_promotion"]):
                with self.assertRaises(promotion.ReleaseError):
                    promotion.acceptance_from_note(note(report), SHA, FORGE)
                with self.assertRaises(promotion.ReleaseError):
                    promotion.gate_reference(report, FORGE)

    def test_the_gate_comment_holds_one_passing_receipt_for_the_exact_revision(self):
        receipt = gate_receipt()
        self.assertEqual(promotion.gate_receipt_from_note("门禁通过\n" + note(receipt), SHA), receipt)
        # The acceptance report itself names release_gate; it is not a receipt.
        self.assertEqual(promotion.gate_receipt_from_note(note(gated_acceptance()) + "\n" + note(receipt), SHA),
                         receipt)

    def test_a_missing_doubled_mismatched_or_failing_receipt_is_refused(self):
        bodies = ["", "no json", note(gated_acceptance()), note(gate_receipt()) + "\n" + note(gate_receipt()),
                  "```json\n{broken}\n```", note(gate_receipt(revision="b" * 40)),
                  note(gate_receipt(revision=SHA[:8])), note(gate_receipt(status="fail")),
                  note(gate_receipt(status=None)), note(gate_receipt(release_gate=2)),
                  note(gate_receipt(release_gate=True)), note(gate_receipt(release_gate="1"))]
        for body in bodies:
            with self.subTest(body=body[:60]), self.assertRaises(promotion.ReleaseError):
                promotion.gate_receipt_from_note(body, SHA)


def smoke_report(**changes):
    report = {"schema": promotion.SMOKE_SCHEMA, "version": promotion.SMOKE_VERSION, "environment": "dev-test",
              "revision": SHA, "upstream_shape": "fake", "started_at": "2026-11-22T00:00:00Z",
              "finished_at": "2026-11-22T00:05:00Z",
              "checks": {name: {"status": "pass", "passed": 3, "failed": 0, "skipped": 0, "soft_failed": 0,
                                "script": "smoke.sh", "log": f"/srv/dev-test/production/reports/smoke-{SHA}/{name}.log"}
                         for name in ("L0", "L1", "L1_agent")},
              # #742: version 2 names the tested image.
              "image_tag": TAG, "image_id": IMAGE_ID, "image_layers_sha": promotion.layers_digest(LAYERS)}
    report.update(changes)
    return report


def version_one_smoke_report(**changes):
    """A report written before #742: version 1, without the image fields."""
    report = smoke_report(version=1, **changes)
    for key in promotion.IMAGE_REPORT_KEYS:
        report.pop(key, None)
    return report


class MachineSmokeReportTests(unittest.TestCase):
    """#411: release-env.py writes the report; a promotion must find three passing layers in it."""

    def test_a_report_with_three_passing_layers_is_accepted(self):
        text = json.dumps(smoke_report())
        self.assertEqual(sorted(promotion.smoke_checks_from_report(text, SHA)),
                         ["L0", "L1", "L1_agent"])

    def test_the_report_path_is_pinned_to_the_revision_under_the_release_root(self):
        self.assertEqual(promotion.smoke_report_path(SHA), f"production/reports/smoke-{SHA}.json")

    def test_a_layer_that_failed_skipped_or_soft_failed_is_refused(self):
        for name, field, value in (("L0", "failed", 1), ("L1", "status", "soft-fail"), ("L1_agent", "passed", 0),
                                   ("L1_agent", "skipped", 1), ("L1_agent", "soft_failed", 2), ("L0", "passed", True)):
            with self.subTest(name=name, field=field, value=value):
                report = smoke_report()
                report["checks"][name][field] = value
                with self.assertRaises(promotion.ReleaseError):
                    promotion.smoke_checks_from_report(json.dumps(report), SHA)

    def test_a_missing_layer_is_refused(self):
        for name in ("L0", "L1", "L1_agent"):
            with self.subTest(name=name):
                report = smoke_report()
                del report["checks"][name]
                with self.assertRaises(promotion.ReleaseError):
                    promotion.smoke_checks_from_report(json.dumps(report), SHA)

    def test_another_revision_unknown_schema_or_broken_json_is_refused(self):
        cases = [json.dumps(smoke_report(revision="b" * 40)), json.dumps(smoke_report(schema="plinth.other")),
                 json.dumps(smoke_report(version=3)), "{}", "not json", json.dumps({"schema": "list"})]
        for text in cases:
            with self.subTest(text=text[:40]), self.assertRaises(promotion.ReleaseError):
                promotion.smoke_checks_from_report(text, SHA)

    def test_the_note_checks_use_the_same_passing_rule(self):
        # The note and the machine report must agree on what "pass" means.
        for field, value in (("failed", 1), ("passed", 0), ("skipped", 1), ("soft_failed", 1), ("status", "fail")):
            with self.subTest(field=field, value=value):
                report = acceptance()
                report["checks"]["L0"][field] = value
                self.assertFalse(promotion.check_passed(report["checks"]["L0"]))
                with self.assertRaises(promotion.ReleaseError):
                    promotion.acceptance_from_note(note(report), SHA, FORGE)


IMAGE_ID = "sha256:" + "1" * 64
LAYERS = ["sha256:" + "2" * 64, "sha256:" + "3" * 64]


def inspect_output(**changes):
    row = {"Id": IMAGE_ID, "RootFS": {"Type": "layers", "Layers": list(LAYERS)},
           "Config": {"Labels": {"org.opencontainers.image.revision": SHA,
                                 "org.opencontainers.image.version": TAG,
                                 promotion.RELEASE_LABEL: "v1.9.7"}}}
    row.update(changes)
    return json.dumps([row])


def record(**changes):
    values = {"tag": TAG, "revision": SHA, "release": "v1.9.7", "image_id": IMAGE_ID,
              "image_layers_sha": promotion.layers_digest(LAYERS), "previous_tag": "bbbbbbb-20261001T000000Z",
              "manifest_lines": "3", "manifest_last": "bbbbbbb-20261001T000000Z " + "b" * 40 + " 2026-10-01T00:00:00Z",
              "app_tree_sha": "sha256:" + "6" * 64, "runtime_env_sha": "sha256:" + "7" * 64, "extra_compose_sha": "none",
              "log_owner": "match", "legacy_missing": "0", "notes": "", "prepared_at": "2026-11-28T00:00:00Z"}
    values.update(changes)
    return "".join(f"{key}={value}\n" for key, value in values.items() if value is not None)


class ImageIdentityTests(unittest.TestCase):
    """#733: the tested image is identified by its local ID, its layer list and its labels."""

    def test_the_layer_digest_is_sha256_over_newline_terminated_layers(self):
        import hashlib
        expected = "sha256:" + hashlib.sha256(("\n".join(LAYERS) + "\n").encode()).hexdigest()
        self.assertEqual(promotion.layers_digest(LAYERS), expected)

    def test_an_inspect_result_gives_id_layers_and_labels(self):
        identity = promotion.image_identity(inspect_output())
        self.assertEqual((identity["id"], identity["layers"], identity["revision"], identity["version"],
                          identity["release"]), (IMAGE_ID, LAYERS, SHA, TAG, "v1.9.7"))
        self.assertEqual(identity["layers_sha"], promotion.layers_digest(LAYERS))

    def test_a_broken_or_ambiguous_inspect_result_is_refused(self):
        for text in ("", "[]", json.dumps([{}, {}]), inspect_output(Id="sha256:short"),
                     inspect_output(RootFS={"Layers": []}), inspect_output(RootFS={"Layers": ["x"]})):
            with self.subTest(text=text[:40]):
                with self.assertRaises(promotion.ReleaseError):
                    promotion.image_identity(text)

    def test_the_smoke_report_image_fields_are_required_from_version_two_and_strict(self):
        # #742: a version 1 report predates the fields and is read without them; version 2 must name the image.
        self.assertIsNone(promotion.smoke_image_identity(version_one_smoke_report()))
        fields = {"image_tag": TAG, "image_id": IMAGE_ID, "image_layers_sha": promotion.layers_digest(LAYERS)}
        self.assertEqual(promotion.smoke_image_identity(smoke_report()), fields)
        self.assertEqual(promotion.smoke_image_identity({**version_one_smoke_report(), **fields}), fields)
        missing = {key: value for key, value in smoke_report().items() if key not in fields}
        with self.assertRaisesRegex(promotion.ReleaseError, "names no tested image"):
            promotion.smoke_image_identity(missing)
        with self.assertRaisesRegex(promotion.ReleaseError, "names no tested image"):
            promotion.smoke_checks_from_report(json.dumps(missing), SHA)
        self.assertEqual(sorted(promotion.smoke_checks_from_report(json.dumps(version_one_smoke_report()), SHA)),
                         ["L0", "L1", "L1_agent"])
        for broken in ({"image_tag": TAG}, {**fields, "image_id": "abc"}, {**fields, "image_tag": "latest"}):
            for base in (missing, version_one_smoke_report()):
                with self.subTest(broken=broken, version=base["version"]):
                    with self.assertRaises(promotion.ReleaseError):
                        promotion.smoke_image_identity({**base, **broken})

    def test_the_smoke_checks_ignore_the_image_fields(self):
        fields = {"image_tag": TAG, "image_id": IMAGE_ID, "image_layers_sha": promotion.layers_digest(LAYERS)}
        text = json.dumps({**smoke_report(), **fields})
        self.assertEqual(sorted(promotion.smoke_checks_from_report(text, SHA)), ["L0", "L1", "L1_agent"])


class PreparedRecordTests(unittest.TestCase):
    """#733: the prepared-release record is validated before any value reaches a command."""

    def test_a_complete_record_is_read(self):
        values = promotion.prepared_record(record(notes="smoke-report-without-image-id,log-owner-mismatch"))
        self.assertEqual((values["tag"], values["image_id"], values["previous_tag"]),
                         (TAG, IMAGE_ID, "bbbbbbb-20261001T000000Z"))
        self.assertEqual(values["notes"], ["smoke-report-without-image-id", "log-owner-mismatch"])
        # F1: the record binds the prepared source tree and the configuration too.
        self.assertEqual((values["app_tree_sha"], values["extra_compose_sha"]), ("sha256:" + "6" * 64, "none"))
        self.assertEqual(promotion.prepared_record(record(extra_compose_sha="sha256:" + "8" * 64))["extra_compose_sha"],
                         "sha256:" + "8" * 64)

    def test_injected_or_missing_values_are_refused(self):
        for changes in ({"tag": "aaaaaaa-20261019T010000Z;rm"}, {"revision": "a" * 39}, {"image_id": "sha256:$(x)"},
                        {"image_layers_sha": None}, {"previous_tag": "previous"}, {"release": "v1 9"},
                        {"manifest_lines": "0"}, {"manifest_last": "x y z"}, {"log_owner": "maybe"},
                        {"notes": "Bad Note"}, {"revision": "b" * 40}, {"app_tree_sha": None},
                        {"app_tree_sha": "sha256:x"}, {"runtime_env_sha": "none"}, {"extra_compose_sha": "sha256:$(x)"}):
            with self.subTest(changes=changes):
                with self.assertRaises(promotion.ReleaseError):
                    promotion.prepared_record(record(**changes))
        with self.assertRaises(promotion.ReleaseError):
            promotion.prepared_record(record() + "extra=1\n")
        with self.assertRaises(promotion.ReleaseError):
            promotion.prepared_record(record() + "tag=" + TAG + "\n")


if __name__ == "__main__":
    unittest.main()
