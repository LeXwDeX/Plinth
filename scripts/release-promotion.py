#!/usr/bin/env python3
"""Promotion rules shared by release-env.py: which source revision may reach a promoted environment.

An environment with "promote_from" (prod) only receives an exact origin/main revision that
its source environment (dev-test) released successfully AND that has a passing acceptance report
in a native GitHub Issue comment. This module holds the pure checks; release-env.py drives them.

The acceptance comment must contain exactly one JSON fenced report with "prod_promotion", the
full revision, the source image tag and four passing checks (L0, L1, L1_agent, related), each
with evidence under the project URL. Skipped or soft-failed checks never count.

Since #707 a new promotion needs "prod_promotion": 2 with a "release_gate" record: status pass
and the URL of an Issue comment of this project that holds exactly one release gate receipt
(written by the release-gate Agent, docs/release-gate.md) for the same full revision.

Since #411 the same passing rule also applies to the machine-written smoke report that
release-env.py leaves under the source environment's release root (smoke_report_path): the three
scripted layers (L0, L1, L1_agent) must pass there too, so a hand-written claim cannot replace a
layer that was never run. The related layer stays in the note: no script decides what "related"
means for a change.

The legacy-formal stack that used to be promoted by release-formal.py was retired on 2026-10-30
(#74); only these shared checks remain.
"""
import hashlib
import json
import re
import subprocess


SMOKE_SCHEMA = "plinth.smoke-report"
# #742: version 2 requires the tested image fields (smoke_image_identity); a version 1 report, written
# before, is still read without them and prepare notes that on the confirmation card.
SMOKE_VERSION = 2
SMOKE_VERSIONS = (1, 2)
# The layers release-env.py runs after a successful release; "related" is not among them.
SMOKE_CHECKS = ("L0", "L1", "L1_agent")
CHECK_NAMES = ("L0", "L1", "L1_agent", "related")
# #707: format 2 adds a "release_gate" reference to a passing gate receipt. release-env.py requires
# format 2 for every new promotion. Notes written before the key was renamed from "formal_promotion"
# (#716) do not parse any more; they are history and never feed a new promotion.
PROMOTION_FORMATS = (1, 2)
GATED_FORMAT = 2
GATE_RECEIPT_FORMAT = 1


class ReleaseError(Exception):
    """Only fixed, credential-free diagnostics belong in this exception."""


def smoke_report_path(revision):
    """The machine smoke report of one revision, relative to the environment's release root."""
    validate_revision(revision)
    return f"production/reports/smoke-{revision}.json"


def check_passed(check):
    """One passing check: pass status, no failure, no skip, no soft-fail, at least one pass."""
    return (isinstance(check, dict) and check.get("status") == "pass"
            and type(check.get("failed")) is int and check["failed"] == 0
            and type(check.get("passed")) is int and check["passed"] >= 1
            and check.get("skipped", 0) == 0 and check.get("soft_failed", 0) == 0)


def validate_revision(revision):
    if not isinstance(revision, str) or not re.fullmatch(r"[0-9a-f]{40}", revision):
        raise ReleaseError("an exact lowercase 40-character revision is required")
    return revision


def validate_tag(tag):
    if not isinstance(tag, str) or not re.fullmatch(r"[0-9a-f]{7,40}-[0-9]{8}T[0-9]{6}Z", tag):
        raise ReleaseError("invalid test image tag")
    return tag


def run(*args, input=None, env=None, timeout=120):
    try:
        result = subprocess.run([str(arg) for arg in args], input=input, capture_output=True,
                                env=env, timeout=timeout, check=False)
    except (OSError, subprocess.TimeoutExpired):
        raise ReleaseError("a release command was unavailable or timed out") from None
    if result.returncode:
        # Never print command output, argv, env, or credentials.
        raise ReleaseError("release command failed: " + str(args[0]).split("/")[-1])
    return result.stdout.decode("utf-8")


def read_acceptance_comment(repo, issue, comment_id):
    """Read one GitHub Issue comment; a comment that belongs to another Issue is refused."""
    comment = json.loads(run("gh", "api", f"repos/{repo}/issues/comments/{comment_id}"))
    if not str(comment.get("issue_url", "")).lower().endswith(f"/repos/{repo}/issues/{issue}".lower()):
        raise ReleaseError("the acceptance comment belongs to another Issue")
    return comment


def acceptance_from_note(body, revision, forge):
    validate_revision(revision)
    if not forge:
        raise ReleaseError("the project forge URL is not configured")
    candidates = []
    for block in re.findall(r"```json\s*\n(.*?)\n```", body, re.S):
        try:
            report = json.loads(block)
        except ValueError:
            raise ReleaseError("native acceptance JSON is invalid") from None
        if isinstance(report, dict) and "prod_promotion" in report:
            candidates.append(report)
    if len(candidates) != 1:
        raise ReleaseError("one native prod_promotion acceptance report is required")
    report = candidates[0]
    if (type(report.get("prod_promotion")) is not int or report["prod_promotion"] not in PROMOTION_FORMATS
            or report.get("revision") != revision):
        raise ReleaseError("acceptance revision does not match the promotion")
    if report["prod_promotion"] >= GATED_FORMAT:
        gate_reference(report, forge)
    validate_tag(report.get("image_tag"))
    checks = report.get("checks", {})
    if not isinstance(checks, dict): raise ReleaseError("acceptance checks must be an object")
    for name in CHECK_NAMES:
        check = checks.get(name, {})
        if not isinstance(check, dict): raise ReleaseError("acceptance check must be an object")
        if not check_passed(check):
            raise ReleaseError("test acceptance is missing, failed, skipped, or soft-failed")
        evidence = check.get("evidence", "")
        if not isinstance(evidence, str) or not evidence.startswith(forge + "/"):
            raise ReleaseError("native project evidence is required for every acceptance check")
    return report


def gate_reference(report, forge):
    """The (issue, comment id) of the release gate receipt a format-2 acceptance report points at (#707)."""
    gate = report.get("release_gate") if isinstance(report, dict) else None
    if (type(report.get("prod_promotion")) is not int or report["prod_promotion"] != GATED_FORMAT
            or not isinstance(gate, dict)):
        raise ReleaseError("a prod_promotion 2 report with a release_gate record is required")
    if gate.get("status") != "pass":
        raise ReleaseError("the release_gate record is not a pass")
    evidence = gate.get("evidence")
    match = (re.fullmatch(re.escape(forge) + r"/issues/([0-9]+)#issuecomment-([0-9]+)", evidence)
             if isinstance(evidence, str) and forge else None)
    if not match:
        raise ReleaseError("the release_gate evidence must be an Issue comment URL of this project")
    return int(match[1]), int(match[2])


def gate_receipt_from_note(body, revision):
    """The one release gate receipt in the gate comment; it must pass for exactly this revision."""
    validate_revision(revision)
    candidates = []
    for block in re.findall(r"```json\s*\n(.*?)\n```", body, re.S):
        try:
            receipt = json.loads(block)
        except ValueError:
            raise ReleaseError("release gate receipt JSON is invalid") from None
        # A format-2 acceptance report also names release_gate; it is not a receipt.
        if isinstance(receipt, dict) and "release_gate" in receipt and "prod_promotion" not in receipt:
            candidates.append(receipt)
    if len(candidates) != 1:
        raise ReleaseError("one release_gate receipt is required in the gate comment")
    receipt = candidates[0]
    if type(receipt.get("release_gate")) is not int or receipt["release_gate"] != GATE_RECEIPT_FORMAT:
        raise ReleaseError("the release_gate receipt has an unknown format")
    if receipt.get("revision") != revision:
        raise ReleaseError("the release_gate receipt is for another revision")
    if receipt.get("status") != "pass":
        raise ReleaseError("the release_gate receipt is not a pass")
    return receipt


def smoke_checks_from_report(text, revision):
    """Read the machine-written post-release smoke report (L0, L1, L1 Agent).

    release-env.py writes it after a successful release, from the scripts' own counters. Every
    scripted layer must be a passing one: a layer that failed, skipped, soft-failed or left no
    PASS/FAIL summary makes the report — and therefore the promotion — fail.
    """
    validate_revision(revision)
    try:
        report = json.loads(text)
    except ValueError:
        raise ReleaseError("the machine smoke report is invalid") from None
    if (not isinstance(report, dict) or report.get("schema") != SMOKE_SCHEMA
            or type(report.get("version")) is not int or report["version"] not in SMOKE_VERSIONS):
        raise ReleaseError("the machine smoke report has an unknown schema")
    if report.get("revision") != revision:
        raise ReleaseError("the machine smoke report is for another revision")
    checks = report.get("checks")
    if not isinstance(checks, dict):
        raise ReleaseError("the machine smoke report has no checks")
    for name in SMOKE_CHECKS:
        check = checks.get(name)
        if not isinstance(check, dict):
            raise ReleaseError(f"the machine smoke report has no {name} check")
        if not check_passed(check):
            raise ReleaseError(f"the machine smoke report does not record a passing {name} check")
    smoke_image_identity(report)
    return checks


# #733: the identity of one tested image. The release-server steps compute the same layer digest
# (sha256 over the RootFS.Layers lines, each ending in a newline), so a prepared prod image can be
# compared with the dev-test image it was copied from without a registry.
IMAGE_REPOSITORY = "art-ai-go-production"
RELEASE_LABEL = "io.github.lexwdex.plinth.release"
DIGEST = re.compile(r"sha256:[0-9a-f]{64}")
RELEASE_NAME = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]{0,63}")
IMAGE_REPORT_KEYS = ("image_tag", "image_id", "image_layers_sha")


def validate_digest(value, label):
    if not isinstance(value, str) or not DIGEST.fullmatch(value):
        raise ReleaseError(f"{label} must be sha256:<64 hex>")
    return value


def layers_digest(layers):
    return "sha256:" + hashlib.sha256("".join(f"{layer}\n" for layer in layers).encode()).hexdigest()


def image_identity(text):
    """ID, layer list and labels of one `docker image inspect` result (a local image ID, not a digest)."""
    try:
        rows = json.loads(text)
    except ValueError:
        raise ReleaseError("docker image inspect output is invalid") from None
    if not isinstance(rows, list) or len(rows) != 1 or not isinstance(rows[0], dict):
        raise ReleaseError("docker image inspect must describe exactly one image")
    row = rows[0]
    layers = (row.get("RootFS") or {}).get("Layers")
    if not isinstance(layers, list) or not layers:
        raise ReleaseError("the image has no layer list")
    for layer in layers:
        validate_digest(layer, "an image layer")
    labels = (row.get("Config") or {}).get("Labels") or {}
    if not isinstance(labels, dict):
        raise ReleaseError("the image labels are invalid")
    return {"id": validate_digest(row.get("Id"), "the image ID"), "layers": layers,
            "layers_sha": layers_digest(layers),
            "revision": labels.get("org.opencontainers.image.revision") or "",
            "version": labels.get("org.opencontainers.image.version") or "",
            "release": labels.get(RELEASE_LABEL) or ""}


def smoke_image_identity(report):
    """The image fields of a machine smoke report (#733): required from version 2 (#742), so a smoke
    run that could not read the running image cannot stand for it; None only for a version 1 report."""
    if not isinstance(report, dict):
        raise ReleaseError("the machine smoke report is invalid")
    if not any(key in report for key in IMAGE_REPORT_KEYS):
        if report.get("version") == 1:
            return None
        raise ReleaseError("the machine smoke report names no tested image (required from version 2); "
                           "release the source environment again")
    validate_tag(report.get("image_tag"))
    validate_digest(report.get("image_id"), "the smoke report image_id")
    validate_digest(report.get("image_layers_sha"), "the smoke report image_layers_sha")
    return {key: report[key] for key in IMAGE_REPORT_KEYS}


# The prepared-release record the server steps write in prepare (one file, only the newest).
PREPARED_KEYS = ("tag", "revision", "release", "image_id", "image_layers_sha", "previous_tag",
                 "manifest_lines", "manifest_last", "app_tree_sha", "runtime_env_sha", "extra_compose_sha",
                 "log_owner", "legacy_missing", "notes", "prepared_at")
NOTE = re.compile(r"[a-z0-9][a-z0-9_-]{0,63}")  # #921: a real 2D reason word keeps its underscores


def prepared_record(text):
    """Parse and validate the record read back from the host before any value reaches a command."""
    values = {}
    for line in text.splitlines():
        key, separator, value = line.partition("=")
        if not separator or key not in PREPARED_KEYS or key in values:
            raise ReleaseError("the prepared-release record is malformed")
        values[key] = value
    if set(values) != set(PREPARED_KEYS):
        raise ReleaseError("the prepared-release record is incomplete")
    validate_tag(values["tag"])
    validate_revision(values["revision"])
    validate_tag(values["previous_tag"])
    validate_digest(values["image_id"], "the prepared image ID")
    validate_digest(values["image_layers_sha"], "the prepared layer digest")
    # The source tree in app.next and the configuration it starts with (#733 F1); activate recomputes them.
    validate_digest(values["app_tree_sha"], "the prepared source tree digest")
    validate_digest(values["runtime_env_sha"], "the prepared runtime.env digest")
    if values["extra_compose_sha"] != "none":
        validate_digest(values["extra_compose_sha"], "the prepared extra Compose file digest")
    if not RELEASE_NAME.fullmatch(values["release"]):
        raise ReleaseError("the prepared release string is invalid")
    if not values["revision"].startswith(values["tag"].split("-", 1)[0]):
        raise ReleaseError("the prepared tag does not name the prepared revision")
    if not re.fullmatch(r"[1-9][0-9]{0,6}", values["manifest_lines"]) or not re.fullmatch(r"[0-9]", values["legacy_missing"]):
        raise ReleaseError("the prepared manifest or legacy count is invalid")
    last = values["manifest_last"].split(" ")
    if len(last) != 3 or not re.fullmatch(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z", last[2]):
        raise ReleaseError("the prepared manifest line is invalid")
    validate_tag(last[0])
    validate_revision(last[1])
    if values["log_owner"] not in ("match", "mismatch"):
        raise ReleaseError("the prepared log owner state is invalid")
    if values["notes"] and not all(NOTE.fullmatch(note) for note in values["notes"].split(",")):
        raise ReleaseError("the prepared notes are invalid")
    if not re.fullmatch(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z", values["prepared_at"]):
        raise ReleaseError("the prepared time is invalid")
    values["notes"] = [note for note in values["notes"].split(",") if note]
    return values


def validate_manifest(text, revision, tag):
    validate_revision(revision)
    validate_tag(tag)
    if not any(len(parts := line.split()) == 3 and parts[:2] == [tag, revision]
               and re.fullmatch(r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z", parts[2]) for line in text.splitlines()):
        raise ReleaseError("the exact image/revision is absent from the successful test release manifest")
