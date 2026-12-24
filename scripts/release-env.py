#!/usr/bin/env python3
"""Release Plinth to a named environment from the untracked local deployment folder.

The environments file is local (gitignored, deploy/local/environments.json; see
scripts/local_environments.py for the lookup, including the main-checkout
fallback for worktrees): it holds hosts, roots, ports and Compose names, never
secrets. deploy/environments.example.json is its template.

  release-env.py list
  release-env.py show <env>
  release-env.py release <env> [--branch release/vX.Y.Z] [--release-version NAME] [--live-upstream | --live-chat]
  release-env.py release prod ...                           # refused (#733): use prepare / activate
  release-env.py prepare prod --release-version NAME --acceptance-note ID [--revision SHA] [--real-2d-report FILE]
  release-env.py activate prod [--confirm-image <first 12 hex of the image ID>]   # without it: card, exit 2
  release-env.py finish prod                                 # after acceptance: drop the full backup
  release-env.py discard prod [--tag TAG --revision SHA]
  release-env.py report <env> --revision SHA --kind smoke|provider-keys   # print a machine report (read-only)
  release-env.py smoke <env> -- <command...>      # BASE, ADMIN_*, AGENT_TEST_*, EXPECT_SHA, RELEASE_ENV,
                                                  # ART_AI_UPSTREAM_SHAPE set
  release-env.py compose-env <env>                # GO_* layout for manual compose and
                                                  # ART_AI_PROTECTED_PATHS for the migration tools

Version branch (one pull request per version): `release dev-test --branch release/vX.Y.Z` releases the pushed tip of
that branch, so a version is accepted before its only pull request is merged; hotfix/<name> is the same for a P0 fix.
Without --branch the release is origin/main. prod takes no branch: its revision has to be on origin/main.

An environment with "promote_from" only receives an exact origin/main revision
that the source environment released successfully (its manifest) AND that has a
passing acceptance report (L0, L1, L1_agent, related) in a native Issue note.
Since #707 that report must be "prod_promotion": 2 and name a passing release
gate receipt for the same revision (docs/release-gate.md, scripts/release-gate.py).
The release itself is scripts/release-go-testenv.sh with the environment's
parameters; nothing about the server flow is duplicated here.

After a successful release in the fake upstream shape, the three scripted smoke
layers (L0, L1, L1 Agent) run automatically and leave a machine-written report
under the release root (production/reports/, untracked): one JSON with a check per
layer and one log per layer. An environment with "promote_from" also checks that
report in the source environment instead of trusting a hand-written claim (#411).

Upstream shape (#219): the disposable "data": "ephemeral" environment (dev-test)
releases in the fake shape by default: a fake upstream service runs in the same
Compose project and every Provider and chat connection points at it, so no real
upstream is called and no real key is used. A live dev-test release needs both
--live-upstream and ART_AI_LIVE_ACK=1 (each live release also needs the user's
consent in the conversation, AGENTS.md). Other environments are always live.

Mixed shape (#416): --live-chat releases the ephemeral stack with the chat
connections of the runtime environment (a real model deciding on Plinth's tool
table) and every generation Provider still on the fake upstream. It needs
ART_AI_LIVE_ACK=1 for the same reason a live release does: the chat calls cost
tokens. The two switches are exclusive.

Release string (#676): every release links a release string into the binary, shown
next to the brand and as "release" in /api/version (the "version" field stays the
commit). --release-version names it (the prod release that becomes a GitHub
Release passes the tag it will be tagged with, e.g. v1.9.5); without it the string is
`git describe --tags --always` of the released revision (e.g. v1.9.4-12-gfbf5000).
It travels with the commit: server steps -> GO_RELEASE_VERSION build argument -> ldflags.

Prod without a build (#733): prod never builds. `prepare` takes the image dev-test tested (the
accepted tag), checks its identity three ways (the local image ID and RootFS.Layers that the
dev-test smoke report recorded, dev-test's `docker image inspect`, and the image prod holds after
loading it; plus the revision, version and release labels), streams it with `docker save` on
dev-test through this machine's ssh into `docker load` on prod (no file, no registry, no key on a
server), unpacks the source into <root>/app.next and runs the server steps with RELEASE_PHASE=prepare:
preflight and a prepared-release record, nothing stopped or replaced. `activate` prints the
confirmation card and exits 2 until --confirm-image names the prepared image; then the server steps
re-check the record against the host under the lock (drift), copy the configuration, move app.next
into app/ and restart. `finish`, a separate step after acceptance, removes that release's full backup
(prod only rolls forward from then on). `discard` drops a prepared or failed release and keeps evidence. The old one-step build-on-host `release prod`
is refused (#733): the promoted environment only takes prepare and activate.

Provider keys (#743): scripts/smoke/check-provider-keys.sh runs on the host (piped over ssh) and checks
that the enabled image keys (GEMINI_API_KEY, OPENAI_API_KEY; a connection without its key is listed
as not enabled) equal the chat key LLM_API_KEY of production/runtime.env and pass an unbilled
contrast probe (a fixed decoy key first, then the key). The fake-shape dev-test release records it
in the smoke report ("provider_keys"); every other release shape writes
production/reports/provider-keys-<revision>.json; prod runs it before both confirmation cards
(prepare writes the report, activate uses the prepared tree's copy) and refuses the card when it
fails, and checks once more after a successful activation (phase "activate"). Only the script's
protocol lines are printed or logged. Rewriting a differing key is the maintainer's own convenience,
never a default: only an environment of the local, untracked environments file with
"provider_keys": {"align_to_chat": true} gets it from this entry (dev-test before the server steps
start, prod inside activate after the confirmation, right before the stop); everyone else only gets
the read-only check.
"""
import argparse
import collections
import hashlib
from datetime import datetime, timezone
import importlib.util
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys

SCRIPTS = Path(__file__).resolve().parent
SERVICE = "art-ai-go"
IMAGE = "art-ai-go-production"
# #733: the one prepared-release record under the release root, written by the server steps.
PREPARED_RECORD = "releases/prepared.env"
# activate without --confirm-image only shows the card; a dedicated code keeps it apart from failures.
CONFIRM_EXIT = 2
LIVE_ACK = "ART_AI_LIVE_ACK"
# Every key is optional: a layout names only the ones its stack sets, and the server
# step takes the compose default for the rest. The external MCP listener's host side
# (#332) is such a pair: neither key means the compose defaults (loopback, port 13343).
LAYOUT_KEYS = (
    "GO_WEB_BIND_IP", "GO_WEB_HOST_PORT", "GO_PROD_DB_DIR", "GO_PROD_STORAGE_DIR",
    "GO_PROD_WEB_DATA_DIR", "GO_PROD_LOG_DIR", "GO_LEGACY_GENERATED_IMAGES_DIR",
    "GO_LEGACY_ASSET_CACHE_DIR", "GO_LEGACY_THUMBNAIL_CACHE_DIR", "GO_LEGACY_INPUT_ASSETS_DIR",
    "MCP_PUBLIC_BIND_IP", "MCP_PUBLIC_HOST_PORT",
)
IPV4 = re.compile(r"(?:(?:25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])\.){3}(?:25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])")
PORT = re.compile(r"[1-9][0-9]{0,4}")
WORD = re.compile(r"[A-Za-z0-9_./:-]+")
ADD_HOST = re.compile(r"[A-Za-z0-9][A-Za-z0-9.-]{0,252}:[0-9A-Fa-f.:]+")
COMPOSE_PROJECT = re.compile(r"[a-z0-9][a-z0-9_-]{0,62}")
URL = re.compile(r"https?://[A-Za-z0-9.:/_-]+")
URL_LIST = re.compile(r"https?://[A-Za-z0-9.:/_-]+(,(https?://[A-Za-z0-9.:/_-]+|direct|off))*")


class EnvironmentError_(Exception):
    """Fixed, credential-free diagnostics only."""


def load_helper(filename, name):
    spec = importlib.util.spec_from_file_location(name, SCRIPTS / filename)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def promotion_rules():
    return load_helper("release-promotion.py", "release_promotion_rules")


def run(*args, input=None, timeout=120):
    try:
        result = subprocess.run([str(a) for a in args], input=input, capture_output=True,
                                timeout=timeout, check=False)
    except (OSError, subprocess.TimeoutExpired):
        raise EnvironmentError_(f"{Path(str(args[0])).name} was unavailable or timed out") from None
    if result.returncode:
        raise EnvironmentError_(f"{Path(str(args[0])).name} failed (exit {result.returncode})")
    return result.stdout.decode("utf-8")


def host_file_state(environment, path):
    """True when the host has this file, False when it does not; an unreachable host raises."""
    try:
        result = subprocess.run(["ssh", environment["ssh"], f"test -f {shlex.quote(path)}"],
                                capture_output=True, timeout=120, check=False)
    except (OSError, subprocess.TimeoutExpired):
        raise EnvironmentError_("ssh was unavailable or timed out") from None
    if result.returncode == 0:
        return True
    if result.returncode == 1:
        return False
    raise EnvironmentError_("ssh failed")


def write_host_file(environment, path, content, directory_mode=None):
    """Write one report file under the release root (untracked, 0600)."""
    directory = shlex.quote(str(Path(path).parent))
    command = f"mkdir -p {directory}"
    if directory_mode:
        command += f" && chmod {directory_mode} {directory}"
    command += f" && cat > {shlex.quote(path)} && chmod 600 {shlex.quote(path)}"
    run("ssh", environment["ssh"], command, input=content.encode("utf-8"))


def load_environments(path):
    try:
        document = json.loads(Path(path).read_text())
    except FileNotFoundError:
        raise EnvironmentError_(f"{path} is missing; copy deploy/environments.example.json and fill it in") from None
    except ValueError:
        raise EnvironmentError_(f"{path} is not valid JSON") from None
    if not isinstance(document, dict) or document.get("version") != 1 or not isinstance(document.get("environments"), dict):
        raise EnvironmentError_("environments file needs version 1 and an environments object")
    for name, environment in document["environments"].items():
        validate_environment(name, environment, document)
    return document


def validate_environment(name, environment, document):
    def need(condition, message):
        if not condition:
            raise EnvironmentError_(f"environment {name}: {message}")
    need(re.fullmatch(r"[a-z][a-z0-9-]{0,31}", name), "name must be lowercase words")
    need(isinstance(environment, dict), "must be an object")
    for key in ("ssh", "root", "base_url", "compose_project"):
        need(isinstance(environment.get(key), str) and environment[key], f"{key} is required")
    need(re.fullmatch(r"[a-z_][a-z0-9_-]*@[A-Za-z0-9.-]+", environment["ssh"]), "ssh must be user@host")
    need(environment["root"].startswith("/") and WORD.fullmatch(environment["root"]) and ".." not in environment["root"],
         "root must be an absolute path")
    need(re.fullmatch(r"https?://[A-Za-z0-9.:-]+", environment["base_url"]), "base_url must be scheme://host[:port]")
    need(COMPOSE_PROJECT.fullmatch(environment["compose_project"]), "compose_project is invalid")
    single = environment.get("single_stack")
    protect = environment.get("protect_projects")
    if protect is not None:
        need(isinstance(protect, list) and protect and all(
            isinstance(other, str) and COMPOSE_PROJECT.fullmatch(other) and other != environment["compose_project"]
            for other in protect), "protect_projects must list other Compose project names")
        need(single is None, "a single_stack environment has no other projects to protect")
    # managed_by (stacks released by another tool) was removed with legacy-formal (#74);
    # a stale field would silently mislead, so refuse it with a fixable message.
    need("managed_by" not in environment,
         "managed_by was removed (#74, the legacy-formal stack is retired); delete this field")
    # #334: a stack released here must name the other Compose projects on
    # its host, so a release never touches them. Without single_stack the
    # host counts as shared even when this file lists nothing else on it.
    host = environment["ssh"].split("@", 1)[1]
    neighbours = [other.get("compose_project") for other_name, other in document["environments"].items()
                  if other_name != name and isinstance(other, dict) and isinstance(other.get("ssh"), str)
                  and other["ssh"].split("@", 1)[-1] == host]
    if single is not None:
        need(not neighbours, "single_stack cannot share its host with another environment; use protect_projects")
    else:
        need(protect is not None, "a shared host (no single_stack) needs protect_projects naming the other projects")
        missing = [str(project) for project in neighbours if project not in protect]
        need(not missing, f"protect_projects misses {', '.join(missing)} on the same host")
    # Directories the migration tools (backup-go-production.sh,
    # run-go-etl-container.sh) must never take as a target, besides the
    # root itself; [] when the host has none.
    paths = environment.get("protected_paths")
    need(isinstance(paths, list) and all(
        isinstance(path, str) and path.startswith("/") and WORD.fullmatch(path) and ".." not in path
        and ":" not in path for path in paths), "protected_paths must list absolute paths (may be empty)")
    if single is not None:
        need(isinstance(single, dict) and set(single) <= {"image_keep", "keep_source_snapshots", "allow_bootstrap"},
             "single_stack has unknown fields")
        need(type(single.get("image_keep", 1)) is int and 1 <= single.get("image_keep", 1) <= 9, "image_keep must be 1-9")
        need(type(single.get("keep_source_snapshots", 1)) is int and 1 <= single.get("keep_source_snapshots", 1) <= 9,
             "keep_source_snapshots must be 1-9")
        need(type(single.get("allow_bootstrap", False)) is bool, "allow_bootstrap must be boolean")
    backup = environment.get("backup")
    if backup is not None:
        need(isinstance(backup, dict) and set(backup) == {"scope", "keep"}, "backup needs only scope and keep")
        scope = backup.get("scope")
        need(scope in ("database", "full"), "backup scope must be database or full")
        if scope == "database":
            # Only the disposable test stack may skip the asset trees (#364).
            need(name == "dev-test", "backup scope database is only supported for the dev-test environment")
            need(environment.get("promote_from") is None,
                 "dev-test backup scope database cannot be combined with promote_from")
        else:
            # #66: a full backup keeps every tree; retention is allowed on dev-test and prod.
            need(name in ("dev-test", "prod"),
                 "backup retention is only supported for the dev-test and prod environments")
        # #735: prod keeps one full backup at most (the global rule: one configuration backup); dev-test may keep two.
        keep_limit = 1 if name == "prod" else 2
        need(type(backup.get("keep")) is int and 1 <= backup["keep"] <= keep_limit,
             "prod backup keep must be 1" if keep_limit == 1 else "backup keep must be 1-2")
    data = environment.get("data")
    if data is not None:
        # #28: only the disposable dev-test stack may run on throwaway data.
        need(name == "dev-test", "data is only supported for the dev-test environment")
        need(environment.get("promote_from") is None, "dev-test data mode cannot be combined with promote_from")
        need(data == "ephemeral", "data must be the string ephemeral")
        need(backup is None, "data ephemeral cannot be combined with backup (an ephemeral release takes no backup)")
    layout = environment.get("layout", {})
    need(isinstance(layout, dict) and set(layout) <= set(LAYOUT_KEYS), "layout has unknown keys")
    for key, value in layout.items():
        need(isinstance(value, str) and WORD.fullmatch(value) and ".." not in value, f"layout {key} is invalid")
    # The external MCP listener's host side (#332) is optional; when named it must be an
    # IPv4 address and a port, and not collide with the web port of the same stack.
    if "MCP_PUBLIC_BIND_IP" in layout:
        need(IPV4.fullmatch(layout["MCP_PUBLIC_BIND_IP"]), "layout MCP_PUBLIC_BIND_IP must be an IPv4 address")
    if "MCP_PUBLIC_HOST_PORT" in layout:
        need(PORT.fullmatch(layout["MCP_PUBLIC_HOST_PORT"]) and int(layout["MCP_PUBLIC_HOST_PORT"]) <= 65535,
             "layout MCP_PUBLIC_HOST_PORT must be a port number")
    if "MCP_PUBLIC_BIND_IP" in layout or "MCP_PUBLIC_HOST_PORT" in layout:
        web_ip, mcp_ip = layout.get("GO_WEB_BIND_IP", "0.0.0.0"), layout.get("MCP_PUBLIC_BIND_IP", "127.0.0.1")
        need(layout.get("GO_WEB_HOST_PORT", "13333") != layout.get("MCP_PUBLIC_HOST_PORT", "13343")
             or not (web_ip == mcp_ip or "0.0.0.0" in (web_ip, mcp_ip)),
             "layout MCP_PUBLIC_HOST_PORT must differ from GO_WEB_HOST_PORT on the same address")
    extra = environment.get("extra_compose_file")
    if extra is not None:
        need(isinstance(extra, str) and WORD.fullmatch(extra) and ".." not in extra
             and extra.startswith(environment["root"] + "/production/") and extra.endswith((".yml", ".yaml")),
             "extra_compose_file must be a .yml file under <root>/production/")
    build = environment.get("build", {})
    need(isinstance(build, dict), "build must be an object")
    # #257 keeps the repository free of internal sources: without npm_registry
    # the image build uses the public registry.npmjs.org. An internal stack may
    # name its own package cache here, only in its local environment file.
    need(set(build) <= {"network", "goproxy", "npm_registry", "add_hosts"}, "build has unknown fields")
    if "network" in build:
        need(isinstance(build["network"], str) and re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,62}", build["network"]),
             "build.network is invalid")
    if "goproxy" in build:
        need(isinstance(build["goproxy"], str) and URL_LIST.fullmatch(build["goproxy"]), "build.goproxy is invalid")
    if "npm_registry" in build:
        need(isinstance(build["npm_registry"], str) and URL.fullmatch(build["npm_registry"]),
             "build.npm_registry must be one http(s) registry URL")
    if "add_hosts" in build:
        need(isinstance(build["add_hosts"], list) and build["add_hosts"] and all(
            isinstance(entry, str) and ADD_HOST.fullmatch(entry) for entry in build["add_hosts"]),
             "build.add_hosts must list host:address entries")
    need(environment.get("source_transfer", "pipe") in ("pipe", "scp"), "source_transfer must be pipe or scp")
    # #743: the maintainer's own opt-in to rewrite a differing image key to the chat key; off unless set here.
    keys = environment.get("provider_keys")
    if keys is not None:
        need(isinstance(keys, dict) and set(keys) == {"align_to_chat"} and type(keys["align_to_chat"]) is bool,
             "provider_keys may only hold align_to_chat (true or false)")
    source = environment.get("promote_from")
    if source is not None:
        need(source in document["environments"] and source != name, "promote_from must name another environment")
        need(document["environments"][source].get("promote_from") is None, "promotion chains are not supported")
        acceptance = document.get("acceptance")
        need(isinstance(acceptance, dict) and isinstance(acceptance.get("forge_repo"), str)
             and re.fullmatch(r"[A-Za-z0-9-]+/[A-Za-z0-9._-]+", acceptance["forge_repo"])
             and type(acceptance.get("issue")) is int and acceptance["issue"] > 0
             and isinstance(acceptance.get("forge_url"), str)
             and re.fullmatch(r"https://[A-Za-z0-9.:-]+(/[A-Za-z0-9._-]+)+", acceptance["forge_url"]),
             "promotion needs acceptance.forge_repo, acceptance.forge_url and acceptance.issue")


def protected_paths(environment):
    """ART_AI_PROTECTED_PATHS for this environment: its root, then protected_paths."""
    paths = [environment["root"]]
    for path in environment.get("protected_paths", []):
        if path.rstrip("/") not in (known.rstrip("/") for known in paths):
            paths.append(path)
    return ":".join(paths)


def container(environment):
    return f"{environment['compose_project']}-{SERVICE}-1"


def running_revision(environment):
    template = "{{index .Config.Labels \"org.opencontainers.image.revision\"}}"
    return run("ssh", environment["ssh"], f"docker inspect -f '{template}' {container(environment)}").strip()


# The accepted revision, the test image tag it was accepted with and the source smoke report (or None).
Promotion = collections.namedtuple("Promotion", "revision tag smoke")


def running_tag(environment):
    """The tag of the image the environment's container runs."""
    template = "{{.Config.Image}}"
    reference = run("ssh", environment["ssh"], f"docker inspect -f '{template}' {container(environment)}").strip()
    rules = promotion_rules()
    if not reference.startswith(IMAGE + ":"):
        raise EnvironmentError_("the running container does not run the Plinth production image")
    try:
        return rules.validate_tag(reference[len(IMAGE) + 1:])
    except rules.ReleaseError as error:
        raise EnvironmentError_(f"the running image tag is not a test image tag: {error}") from None


def running_image(environment):
    """The running container's image ID, tag and layer digest (#733), or None when they cannot be read."""
    rules = promotion_rules()
    template = "{{.Image}} {{.Config.Image}}"
    try:
        image_id, _, reference = run("ssh", environment["ssh"],
                                     f"docker inspect -f '{template}' {container(environment)}").strip().partition(" ")
        rules.validate_digest(image_id, "the running image ID")
        if not reference.startswith(IMAGE + ":"):
            raise rules.ReleaseError("the running container does not run the Plinth production image")
        tag = rules.validate_tag(reference[len(IMAGE) + 1:])
        identity = rules.image_identity(run("ssh", environment["ssh"], f"docker image inspect {image_id}"))
        if identity["id"] != image_id:
            raise rules.ReleaseError("the running image changed while it was read")
    except (EnvironmentError_, rules.ReleaseError) as error:
        print(f"[release-env] WARNING: the smoke report will name no image: {error}", file=sys.stderr)
        return None
    return {"image_tag": tag, "image_id": image_id, "image_layers_sha": identity["layers_sha"]}


def promotion_revision(document, name, revision, note_id):
    """Enforce: only a stably accepted source revision reaches this environment."""
    environment = document["environments"][name]
    source_name = environment["promote_from"]
    source = document["environments"][source_name]
    promotion = promotion_rules()
    running = running_revision(source)
    revision = revision or running
    try:
        promotion.validate_revision(revision)
    except promotion.ReleaseError as error:
        raise EnvironmentError_(str(error)) from None
    run("git", "fetch", "-q", "origin")
    try:
        run("git", "merge-base", "--is-ancestor", revision, "origin/main")
    except EnvironmentError_:
        raise EnvironmentError_(f"{revision} is not on origin/main") from None
    if not note_id:
        raise EnvironmentError_(f"{name} needs --acceptance-note: the {source_name} acceptance report for {revision}")
    acceptance = document["acceptance"]
    try:
        note = promotion.read_acceptance_comment(acceptance["forge_repo"], acceptance["issue"], note_id)
    except promotion.ReleaseError as error:
        raise EnvironmentError_(f"{source_name} acceptance refused: {error}") from None
    try:
        report = promotion.acceptance_from_note(note.get("body", ""), revision, acceptance["forge_url"])
        # #707: every new promotion carries a format-2 report naming a passing release gate receipt.
        gate_issue, gate_comment = promotion.gate_reference(report, acceptance["forge_url"])
    except promotion.ReleaseError as error:
        raise EnvironmentError_(f"{source_name} acceptance refused: {error}") from None
    try:
        gate = promotion.read_acceptance_comment(acceptance["forge_repo"], gate_issue, gate_comment)
        promotion.gate_receipt_from_note(gate.get("body", ""), revision)
    except promotion.ReleaseError as error:
        raise EnvironmentError_(f"release gate refused: {error}") from None
    manifest = run("ssh", source["ssh"], f"cat {source['root']}/releases/manifest.txt")
    try:
        promotion.validate_manifest(manifest, revision, report["image_tag"])
    except promotion.ReleaseError as error:
        raise EnvironmentError_(f"{source_name} acceptance refused: {error}") from None
    # #411: the source environment's own smoke report is checked as well, so a note cannot claim
    # a layer the release script did not see pass. Older releases have no report: the note stays
    # the only evidence for them.
    report_path = f"{source['root']}/{promotion.smoke_report_path(revision)}"
    smoke = None
    if host_file_state(source, report_path):
        try:
            text = run("ssh", source["ssh"], f"cat {report_path}")
            promotion.smoke_checks_from_report(text, revision)
            smoke = json.loads(text)
        except (EnvironmentError_, promotion.ReleaseError) as error:
            raise EnvironmentError_(f"{source_name} smoke report refused: {error}") from None
    else:
        print(f"[release-env] note: {source_name} has no machine smoke report for {revision}; "
              f"L0/L1/L1_agent rest on the acceptance note alone")
    if revision != running:
        print(f"[release-env] note: {source_name} now runs {running}; promoting accepted {revision}")
    return Promotion(revision, report["image_tag"], smoke)


# One pull request per version: dev-test may release a version branch or a P0 branch before it is merged, nothing else.
RELEASE_BRANCH = re.compile(r"release/v[0-9]+\.[0-9]+\.[0-9]+|hotfix/[A-Za-z0-9][A-Za-z0-9_-]{0,62}")


def branch_revision(branch):
    """The full SHA of the pushed tip of a version or P0 branch."""
    if not RELEASE_BRANCH.fullmatch(branch):
        raise EnvironmentError_(f"--branch {branch!r} is not a version branch (release/vX.Y.Z) or a P0 branch (hotfix/<name>)")
    # The tip is asked from the remote: a tracking ref can outlive a deleted branch.
    ref = f"refs/heads/{branch}"
    lines = [line.split("\t") for line in run("git", "ls-remote", "origin", ref).splitlines()]
    revision = next((fields[0] for fields in lines if fields[1:] == [ref]), None)
    if revision is None:
        raise EnvironmentError_(f"origin has no branch {branch}; push it first")
    run("git", "fetch", "-q", "origin", ref)
    return revision


# #676: the release string is a plain name; it rides in RELEASE_SERVER_ENV and in -ldflags.
RELEASE_VERSION_NAME = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]{0,63}")


def release_version(requested, revision):
    """The release string to link into the build: the one asked for, or git describe of the revision."""
    if requested is not None:
        if not RELEASE_VERSION_NAME.fullmatch(requested):
            raise EnvironmentError_(f"--release-version {requested!r} may only hold letters, digits, dot, underscore "
                                    "and hyphen (at most 64), e.g. v1.9.5")
        return requested
    # Without a revision the release is the same origin/main release-go-testenv.sh resolves right
    # after its own fetch. A promoted revision may be missing from this clone too: fetch before
    # describing it, and say what to do instead of a bare git exit code.
    target = revision or "origin/main"
    try:
        run("git", "fetch", "-q", "origin")
    except EnvironmentError_:
        raise EnvironmentError_(f"git fetch origin failed, so the release string of {target} cannot be described; "
                                "check the network or pass --release-version") from None
    try:
        described = run("git", "describe", "--tags", "--always", f"{target}^{{commit}}").strip()
    except EnvironmentError_:
        raise EnvironmentError_(f"git describe cannot read {target} even after fetching origin (is it a commit of "
                                "this repository?); pass --release-version") from None
    if not RELEASE_VERSION_NAME.fullmatch(described):
        raise EnvironmentError_(f"git describe gave {described!r}, which is not a plain release name; pass --release-version")
    return described


def upstream_shape(environment, live_upstream=False, environ=None, live_chat=False):
    """The upstream shape of a release: fake for the ephemeral stack unless both live switches are set.

    --live-chat (#416) is the half-open mixed shape: the chat connections call the
    real gateway of the runtime environment while every generation Provider still
    points at the fake upstream, so a real model decides and generation stays free.
    It needs the same explicit acknowledgement as a fully live release.
    """
    environ = os.environ if environ is None else environ
    if environment.get("data") != "ephemeral":
        if live_upstream or live_chat:
            raise EnvironmentError_("--live-upstream and --live-chat only apply to the ephemeral dev-test stack; this environment is always live")
        return "live"
    if live_upstream and live_chat:
        raise EnvironmentError_("--live-upstream and --live-chat cannot be combined: --live-upstream releases every connection live, --live-chat only the chat ones")
    if not live_upstream and not live_chat:
        return "fake"
    if environ.get(LIVE_ACK) != "1":
        raise EnvironmentError_(f"a dev-test release with real chat or real upstreams calls paid services; set {LIVE_ACK}=1 together with "
                                f"{'--live-upstream' if live_upstream else '--live-chat'}")
    return "live" if live_upstream else "mixed"


def release_variables(environment, revision, shape="live", version=None):
    variables = {"RELEASE_HOST": environment["ssh"], "RELEASE_ROOT": environment["root"]}
    if revision:
        variables["RELEASE_REF"] = revision
    # The repository names no environment's Compose project (#261): always pass it.
    words = [f"RELEASE_COMPOSE_PROJECT={environment['compose_project']}"]
    single = environment.get("single_stack")
    if environment.get("protect_projects"):
        words.append(f"RELEASE_PROTECT_PROJECTS={','.join(environment['protect_projects'])}")
    if single is not None:
        words += ["RELEASE_SINGLE_STACK=1", f"RELEASE_IMAGE_KEEP={single.get('image_keep', 1)}"]
        if single.get("allow_bootstrap"):
            words.append("RELEASE_ALLOW_BOOTSTRAP=1")
        variables["RELEASE_KEEP_SOURCE_SNAPSHOTS"] = str(single.get("keep_source_snapshots", 1))
    backup = environment.get("backup")
    if backup is not None:
        words.append(f"RELEASE_BACKUP_SCOPE={backup['scope']}")
        words.append(f"RELEASE_BACKUP_KEEP={backup['keep']}")
    if environment.get("data") == "ephemeral":
        words.append("RELEASE_DATA_MODE=ephemeral")
        if shape in ("fake", "mixed"):
            words.append(f"RELEASE_UPSTREAM_SHAPE={shape}")
    words += [f"{key}={environment['layout'][key]}" for key in LAYOUT_KEYS if key in environment.get("layout", {})]
    if environment.get("extra_compose_file"):
        words.append(f"RELEASE_EXTRA_COMPOSE_FILE={environment['extra_compose_file']}")
    build = environment.get("build", {})
    for field, key in (("network", "RELEASE_BUILD_NETWORK"), ("goproxy", "RELEASE_GOPROXY"),
                       ("npm_registry", "RELEASE_NPM_REGISTRY")):
        if field in build:
            words.append(f"{key}={build[field]}")
    if "add_hosts" in build:
        words.append(f"RELEASE_BUILD_ADD_HOSTS={','.join(build['add_hosts'])}")
    # The migration tools refuse to run without it (#334); the server steps
    # record it in production/compose.env for manual runs on that host.
    words.append(f"ART_AI_PROTECTED_PATHS={protected_paths(environment)}")
    if version:
        words.append(f"RELEASE_VERSION={version}")
    variables["RELEASE_SERVER_ENV"] = " ".join(words)
    if environment.get("source_transfer", "pipe") != "pipe":
        variables["RELEASE_SOURCE_TRANSFER"] = environment["source_transfer"]
    return variables


def release(document, name, args):
    environment = document["environments"][name]
    revision = None
    if environment.get("promote_from"):
        # #733: the promoted environment never builds on its host; the one-step build-on-host path is gone (the new
        # entry ran on the real host twice), so --build-on-host does not bring it back. Nothing is contacted.
        raise EnvironmentError_(f"{name} no longer builds or restarts in one step (#733): run `release-env.py prepare {name} "
                                "--release-version NAME --acceptance-note ID` with the tested dev-test image, show the card, "
                                f"then `release-env.py activate {name} --confirm-image CODE` (--build-on-host was removed "
                                "from the entry; see docs/deployment.md §5)")
    if args.revision or args.acceptance_note:
        raise EnvironmentError_(f"{name} releases the pushed origin/main or --branch; --revision is for promotions")
    shape = upstream_shape(environment, live_upstream=getattr(args, "live_upstream", False) is True,
                           live_chat=getattr(args, "live_chat", False) is True)
    branch = getattr(args, "branch", None)
    if isinstance(branch, str):
        revision = branch_revision(branch)
    requested = getattr(args, "release_version", None)
    version = release_version(requested if isinstance(requested, str) else None, revision)
    print(f"[release-env] {name}: {environment['base_url']}" + (f" {branch} revision={revision}" if revision else " origin/main")
          + f" upstream={shape} release={version}")
    environment_variables = {**os.environ, **release_variables(environment, revision, shape, version)}
    if not environment.get("promote_from") and align_to_chat(environment):
        # #743, local opt-in only: before the server steps start the stack, so this release reads the aligned keys.
        # A failure does not stop the release; the post-release check records it and fails the command.
        keys, output = provider_keys_check(environment, "align")
        print(output)
        print(f"[release-env] {name}: provider key alignment {keys['status']}"
              + (f" ({keys['reason']})" if keys["reason"] else ""))
    code = subprocess.run(["bash", str(SCRIPTS / "release-go-testenv.sh")], env=environment_variables).returncode
    if code:
        return code
    code = ensure_agent_account(document, name)
    if code:
        return code
    return post_release_smoke(document, name, shape)


# Reads the asked KEY=value lines of one env file on the host as JSON; a missing file yields {}.
HOST_ENV_READER = ("import json,os,sys\nvalues={}\npath,keys=sys.argv[1],set(sys.argv[2:])\n"
                   "if os.path.exists(path):\n for line in open(path):\n  k,s,v=line.rstrip('\\n').partition('=')\n"
                   "  if s and k in keys:\n   values[k]=v[1:-1] if len(v)>1 and v[0]==v[-1] and v[0] in \"'\\\"\" else v\n"
                   "print(json.dumps(values))\n")
ADMIN_KEYS = ("ADMIN_USERNAME", "ADMIN_PASSWORD")
AGENT_KEYS = ("AGENT_TEST_USERNAME", "AGENT_TEST_PASSWORD")
AGENT_ACCOUNT_SCRIPT = SCRIPTS / "smoke" / "ensure-agent-account.sh"


def host_env(environment, filename, keys):
    command = f"python3 - {environment['root']}/production/{filename} {' '.join(keys)}"
    return json.loads(run("ssh", environment["ssh"], command, input=HOST_ENV_READER.encode()))


def admin_credentials(environment):
    values = host_env(environment, "runtime.env", ADMIN_KEYS)
    if not all(values.get(key) for key in ADMIN_KEYS):
        raise EnvironmentError_("the environment runtime.env has no admin login for smoke runs")
    return values


def agent_credentials(environment):
    """The Agent's own account (#215), kept in the untracked production/agent-test.env of the release root."""
    values = host_env(environment, "agent-test.env", AGENT_KEYS)
    return values if all(values.get(key) for key in AGENT_KEYS) else {}


def ensure_agent_account(document, name):
    """After a successful release, make sure the Agent's account exists and logs in (#215).

    dev-test starts from empty data on every release and gets it recreated; a kept database
    (prod) answers 409 and is only checked. The release itself is already deployed
    when this runs, so a failure here says so instead of looking like a refused release.
    """
    environment = document["environments"][name]
    try:
        if not agent_credentials(environment):
            print(f"[release-env] {name}: no production/agent-test.env on the host; the Agent account was not checked")
            return 0
        print(f"[release-env] {name}: ensuring the Agent account from production/agent-test.env")
        code = smoke(document, name, ["bash", str(AGENT_ACCOUNT_SCRIPT)])
    except EnvironmentError_ as error:
        print(f"[release-env] {name}: the release is deployed, but the Agent account step failed: {error}", file=sys.stderr)
        return 1
    if code:
        print(f"[release-env] {name}: the release is deployed, but the Agent account step failed (exit {code})", file=sys.stderr)
    return code


def running_upstream_shape(environment):
    """The shape the environment was last released in, from its production/compose.env.

    Only the ephemeral stack can run fake or mixed; anything unreadable counts as
    live, so a script that needs the double live switch refuses instead of guessing.
    """
    if environment.get("data") != "ephemeral":
        return "live"
    try:
        values = host_env(environment, "compose.env", ("RELEASE_UPSTREAM_SHAPE",))
    except (EnvironmentError_, ValueError):
        return "live"
    shape = values.get("RELEASE_UPSTREAM_SHAPE")
    return shape if shape in ("fake", "mixed") else "live"


def smoke_variables(document, name):
    """BASE, credentials, EXPECT_SHA and the shape for a smoke run against this environment."""
    environment = document["environments"][name]
    return {**os.environ, **admin_credentials(environment), **agent_credentials(environment),
            "BASE": environment["base_url"],
            "EXPECT_SHA": running_revision(environment), "RELEASE_CONTAINER": container(environment),
            "RELEASE_ENV": name, "ART_AI_UPSTREAM_SHAPE": running_upstream_shape(environment)}


def smoke(document, name, command):
    environment = document["environments"][name]
    if not command:
        raise EnvironmentError_("smoke needs a command after --")
    return subprocess.run(command, env=smoke_variables(document, name)).returncode


# #411: the layers a release runs by itself, each script printing its own PASS/FAIL/SKIP counters.
SMOKE_LAYERS = (
    ("L0", "smoke-l0-browser-boot.sh"),
    ("L1", "smoke-l1-free.sh"),
    ("L1_agent", "smoke-l1-agent-mode.sh"),
)
# The last "PASS=<n> FAIL=<n>[ SKIP=<n>]" line a script prints is its summary.
SMOKE_SUMMARY = re.compile(r"PASS=(\d+) FAIL=(\d+)(?:\s+SKIP=(\d+))?")
SMOKE_SOFT_FAIL = re.compile(r"^SOFT-FAIL", re.M)
SMOKE_TIMEOUT = 1800


def utc_now():
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


# #743: the key check runs on the host, from this checkout's copy piped into `bash -s`, or from a named copy on
# the host (activate: the prepared app.next before the card, the activated app/ after it).
PROVIDER_KEYS_SCRIPT = SCRIPTS / "smoke" / "check-provider-keys.sh"
PROVIDER_KEYS_HOST_SCRIPT = "scripts/smoke/check-provider-keys.sh"
PROVIDER_KEYS_MODES = ("check", "plan", "align")
PROVIDER_KEYS_REASONS = ("keys-differ", "gateway-rejected", "missing-variable", "probe-unreachable", "probe-inconclusive")
PROVIDER_KEYS_SUMMARY = re.compile(r"^PROVIDER-KEYS status=(pass|fail)(?: reason=([a-z-]+))?"
                                   r"(?: (aligned|would_align)=([A-Z0-9_,]+))?(?: not_enabled=([A-Z0-9_,]+))?$", re.M)
PROVIDER_KEYS_EXIT = re.compile(r"^PROVIDER-KEYS-EXIT=(\d+)$", re.M)
# E: only the script's own protocol lines are printed or logged; anything else (ssh banners, shell noise that
# could name a host or a path) is folded into one count.
PROVIDER_KEYS_LINE = re.compile(r"^(?:PASS: |FAIL: |PLAN: |ALIGNED: |RESTORED: |NOT-ENABLED: |WARN: |PROVIDER-KEYS )")
PROVIDER_KEYS_SCHEMA = "plinth.provider-keys-report"
PROVIDER_KEYS_TIMEOUT = 300


def align_to_chat(environment):
    return (environment.get("provider_keys") or {}).get("align_to_chat") is True


def provider_keys_lines(text):
    kept, dropped = [], 0
    for line in text.splitlines():
        if PROVIDER_KEYS_LINE.match(line):
            kept.append(line)
        elif line.strip():
            dropped += 1
    if dropped:
        kept.append(f"({dropped} 行非协议输出已省略)")
    return "\n".join(kept)


def provider_keys_check(environment, mode="check", script=None):
    """Run check-provider-keys.sh on the host; ({status, reason, mode, not_enabled[, aligned|would_align]}, output).

    Like a smoke layer, only a pass summary with exit 0 is a pass. No summary, another exit code or an
    unreachable host is a failure ("check-failed"), never a skip. The output keeps only the protocol lines:
    names, reason classes and HTTP codes, no key, address or path.
    """
    if mode not in PROVIDER_KEYS_MODES:
        raise ValueError(mode)
    root = shlex.quote(environment["root"])
    if script:
        # An empty stdin: ssh must not wait on ours.
        command, sent = f"bash {shlex.quote(script)} --mode {mode} {root} 2>&1; echo PROVIDER-KEYS-EXIT=$?", b""
    else:
        command, sent = f"bash -s -- --mode {mode} {root} 2>&1; echo PROVIDER-KEYS-EXIT=$?", PROVIDER_KEYS_SCRIPT.read_bytes()
    failed = {"status": "fail", "reason": "check-failed", "mode": mode, "not_enabled": []}
    try:
        output = run("ssh", environment["ssh"], command, input=sent, timeout=PROVIDER_KEYS_TIMEOUT)
    except EnvironmentError_:
        return failed, "FAIL: the provider key check did not run (ssh to the host failed)"
    summary = None
    for summary in PROVIDER_KEYS_SUMMARY.finditer(output):
        pass
    exits = PROVIDER_KEYS_EXIT.findall(output)
    output = provider_keys_lines(PROVIDER_KEYS_EXIT.sub("", output))
    if not summary or not exits:
        return failed, output
    status, reason, kind, names, off = summary.groups()
    if status == "pass" and (exits[-1] != "0" or reason):
        return failed, output
    result = {"status": status, "reason": None, "mode": mode, "not_enabled": off.split(",") if off else []}
    if status == "fail":
        result["reason"] = reason if reason in PROVIDER_KEYS_REASONS else "check-failed"
    elif kind:
        result[kind] = names.split(",")
    return result, output


def provider_keys_field(keys):
    """The report field. A plan that would still align says so: runtime.env differs on disk, which is no pass."""
    field = {"status": keys["status"], "reason": keys["reason"], "mode": keys.get("mode", "check"),
             "not_enabled": keys.get("not_enabled", [])}
    for kind in ("aligned", "would_align"):
        if kind in keys:
            field[kind] = keys[kind]
    if field["status"] == "pass" and keys.get("would_align"):
        field.update(status="fail", reason="keys-differ")
    return field


def provider_keys_report_path(revision):
    promotion_rules().validate_revision(revision)
    return f"production/reports/provider-keys-{revision}.json"


def write_provider_keys_report(environment, name, revision, phase, keys):
    report = {"schema": PROVIDER_KEYS_SCHEMA, "version": 1, "environment": name, "revision": revision,
              "phase": phase, "checked_at": utc_now(), "provider_keys": provider_keys_field(keys)}
    write_host_file(environment, f"{environment['root']}/{provider_keys_report_path(revision)}",
                    json.dumps(report, ensure_ascii=False, indent=2) + "\n")


def provider_keys_preflight(environment, name, revision, phase, write=True, script=None):
    """The read-only key check before a prod confirmation card (#743): plan with the local opt-in, else check.

    prepare writes the result as production/reports/provider-keys-<revision>.json (pass or fail; a plan
    that would align is recorded as keys-differ); a failure refuses before anything is prepared or any card
    is shown. activate passes the prepared tree's own copy of the script.
    """
    keys, output = provider_keys_check(environment, "plan" if align_to_chat(environment) else "check", script=script)
    if output:
        print(output)
    if write:
        write_provider_keys_report(environment, name, revision, phase, keys)
    if keys["status"] != "pass":
        raise EnvironmentError_(f"{name} provider key check failed ({keys['reason']}): the enabled image keys must equal "
                                "the chat key and pass the gateway's contrast probe; fix production/runtime.env "
                                f"(docs/deployment.md §4) and run {phase} again; no card is shown and nothing was changed")
    return keys


def provider_keys_after_release(environment, name, revision, phase, script=None):
    """B: after a release or an activation, one more read-only check, written as that revision's key report."""
    keys, output = provider_keys_check(environment, "check", script=script)
    if output:
        print(output)
    try:
        write_provider_keys_report(environment, name, revision, phase, keys)
    except EnvironmentError_ as error:
        print(f"[release-env] {name}: the provider key report could not be written: {error}", file=sys.stderr)
        return 1
    print(f"[release-env] {name}: provider keys {keys['status']}" + (f" ({keys['reason']})" if keys["reason"] else "")
          + f"; report {provider_keys_report_path(revision)}")
    if keys["status"] != "pass":
        print(f"[release-env] {name}: the release is deployed, but the provider key check failed ({keys['reason']})",
              file=sys.stderr)
        return 1
    return 0


def show_report(document, name, revision, kind):
    """Print one machine report of a revision from the release root (read-only), e.g. for the release gate."""
    environment = document["environments"][name]
    rules = promotion_rules()
    try:
        relative = rules.smoke_report_path(revision) if kind == "smoke" else provider_keys_report_path(revision)
    except rules.ReleaseError as error:
        raise EnvironmentError_(str(error)) from None
    sys.stdout.write(run("ssh", environment["ssh"], f"cat {environment['root']}/{relative}"))
    return 0


def smoke_layer(script, layer, variables):
    """Run one smoke layer, keep its output and read its own counters.

    A layer passes only when it exits 0 and its summary shows no failure, no skip, no soft-fail
    and at least one pass. No summary at all counts as a failure: the script never got far
    enough to report, and a missing report must not look like a pass.
    """
    started = utc_now()
    try:
        result = subprocess.run(["bash", str(SCRIPTS / "smoke" / script)], env=variables,
                                capture_output=True, timeout=SMOKE_TIMEOUT)
        output = (result.stdout + result.stderr).decode("utf-8", "replace")
        code = result.returncode
    except subprocess.TimeoutExpired as error:
        output = ((error.stdout or b"") + (error.stderr or b"")).decode("utf-8", "replace")
        output += f"\nFAIL: {layer} timed out after {SMOKE_TIMEOUT} seconds"
        code = 1
    except OSError:
        output, code = f"FAIL: {script} could not be started", 1
    summary = None
    for match in SMOKE_SUMMARY.finditer(output):
        summary = match
    passed = failed = skipped = 0
    if summary:
        passed, failed, skipped = int(summary.group(1)), int(summary.group(2)), int(summary.group(3) or 0)
    soft_failed = len(SMOKE_SOFT_FAIL.findall(output))
    check = {"status": "pass" if code == 0 and passed > 0 and not failed and not skipped and not soft_failed
             else "fail",
             "passed": passed, "failed": failed, "skipped": skipped, "soft_failed": soft_failed,
             "script": script, "started_at": started, "finished_at": utc_now()}
    return check, output


def smoke_report(document, name, revision):
    """Run L0, L1 and L1 Agent and write the machine report under the release root.

    One JSON holds a check per layer (its counters, its status and its log path) plus the
    revision and the run times; one log per layer sits next to it. The report is untracked
    evidence: it is written from the scripts' own counters, not from a claim about them.
    """
    environment = document["environments"][name]
    rules = promotion_rules()
    relative = rules.smoke_report_path(revision)
    report_file = Path(relative)
    directory = str(report_file.parent / report_file.stem)
    variables = smoke_variables(document, name)
    # #733: the tested image, so prepare can prove it ships the very image these layers passed on.
    image = running_image(environment)
    checks = {}
    for layer, script in SMOKE_LAYERS:
        check, output = smoke_layer(script, layer, variables)
        check["log"] = f"{environment['root']}/{directory}/{layer}.log"
        checks[layer] = check
        write_host_file(environment, check["log"], output, directory_mode="700")
        print(f"[release-env] {name}: smoke {layer} {check['status']} "
              f"(passed={check['passed']} failed={check['failed']} skipped={check['skipped']} "
              f"soft_failed={check['soft_failed']})")
    # #743: beside the layers, not among them: old readers (smoke_checks_from_report) ignore the field.
    keys, output = provider_keys_check(environment, "check")
    write_host_file(environment, f"{environment['root']}/{directory}/provider_keys.log", output + "\n", directory_mode="700")
    print(f"[release-env] {name}: provider keys {keys['status']}" + (f" ({keys['reason']})" if keys["reason"] else ""))
    report = {"schema": rules.SMOKE_SCHEMA, "version": rules.SMOKE_VERSION, "environment": name,
              "revision": revision, **(image or {}), "upstream_shape": variables["ART_AI_UPSTREAM_SHAPE"],
              "started_at": utc_now(), "finished_at": utc_now(), "checks": checks,
              "provider_keys": provider_keys_field(keys)}
    write_host_file(environment, f"{environment['root']}/{relative}",
                    json.dumps(report, ensure_ascii=False, indent=2) + "\n")
    return report, f"{environment['root']}/{relative}"


def post_release_smoke(document, name, shape):
    """After a successful release, run the release smoke layers and leave the report.

    Only the fake shape runs them by itself: on a live stack L1 reaches a real chat model, which
    needs the user's consent for every run (AGENTS.md "上游接口与 Fake"), so those releases keep
    the manual protocol of docs/deployment.md §6. The release itself stays deployed either way.
    """
    environment = document["environments"][name]
    rules = promotion_rules()
    if shape != "fake":
        print(f"[release-env] {name}: {shape} upstream shape; L0/L1/L1 Agent are not run "
              f"automatically, follow docs/deployment.md §6")
        # #743 B: the key check is read-only and unbilled (no chat model), so it runs after every shape.
        try:
            revision = running_revision(environment)
        except (EnvironmentError_, rules.ReleaseError) as error:
            print(f"[release-env] {name}: the release is deployed, but the provider key check has no revision: {error}",
                  file=sys.stderr)
            return 1
        return provider_keys_after_release(environment, name, revision, "release")
    try:
        revision = running_revision(environment)
        report, path = smoke_report(document, name, revision)
    except (EnvironmentError_, rules.ReleaseError) as error:
        print(f"[release-env] {name}: the release is deployed, but the post-release smoke "
              f"produced no report: {error}", file=sys.stderr)
        return 1
    print(f"[release-env] {name}: post-release smoke report {path}")
    failed = [layer for layer, check in report["checks"].items() if check["status"] != "pass"]
    if "image_id" not in report:
        # #742: a version 2 report without the tested image is refused by every promotion; say so now.
        print(f"[release-env] {name}: the smoke report names no tested image (the running image could not be "
              f"read); a promotion refuses it, release {name} again", file=sys.stderr)
        failed.append("image")
    if (report.get("provider_keys") or {}).get("status") != "pass":
        failed.append("provider_keys")
    if failed:
        print(f"[release-env] {name}: the release is deployed, but the post-release smoke failed: "
              f"{', '.join(failed)}", file=sys.stderr)
        return 1
    return 0


def phase_environment(document, name):
    environment = document["environments"][name]
    if not environment.get("promote_from"):
        raise EnvironmentError_(f"{name} has no promote_from: prepare, activate, finish and discard are for the promoted "
                                "environment (prod); dev-test keeps `release`")
    return environment


class PipeError(EnvironmentError_):
    def __init__(self, message, sent, received):
        super().__init__(message)
        self.sent, self.received = sent, received


def pipe(producer, consumer, label):
    """producer | consumer, streamed: nothing captured, no timeout, and both exit codes count (#733)."""
    try:
        sender = subprocess.Popen([str(arg) for arg in producer], stdin=subprocess.DEVNULL, stdout=subprocess.PIPE)
    except OSError:
        raise EnvironmentError_(f"{label}: {Path(str(producer[0])).name} could not be started") from None
    try:
        receiver = subprocess.Popen([str(arg) for arg in consumer], stdin=sender.stdout)
    except OSError:
        sender.kill()
        sender.wait()
        raise EnvironmentError_(f"{label}: {Path(str(consumer[0])).name} could not be started") from None
    finally:
        sender.stdout.close()
    received, sent = receiver.wait(), sender.wait()
    if sent or received:
        raise PipeError(f"{label} failed (sender exit {sent}, receiver exit {received})", sent, received)


def run_server_phase(environment, revision, tag, version, words, keep_snapshots=False):
    """release-go-testenv.sh without the source sync: the tested tag, the phase words, no build."""
    variables = release_variables(environment, revision, "live", version)
    variables["RELEASE_SERVER_ENV"] += " " + " ".join(words)
    variables["RELEASE_TAG"] = tag
    if not keep_snapshots:
        # prepare and discard never prune app.prev-*; only a successful activation does.
        variables.pop("RELEASE_KEEP_SOURCE_SNAPSHOTS", None)
    return subprocess.run(["bash", str(SCRIPTS / "release-go-testenv.sh"), "--skip-source-sync"],
                          env={**os.environ, **variables}).returncode


def record_digest(text):
    return "sha256:" + hashlib.sha256(text.encode("utf-8")).hexdigest()


def confirmation_code(text):
    """#733 F1: the code on the card is the start of the digest of the whole record, so it binds the image,
    the source tree, the configuration, the previous release and the notes the card shows."""
    return record_digest(text)[7:19]


def read_prepared(environment):
    rules = promotion_rules()
    text = run("ssh", environment["ssh"], f"cat {environment['root']}/{PREPARED_RECORD}")
    try:
        record = rules.prepared_record(text)
    except rules.ReleaseError as error:
        raise EnvironmentError_(f"the prepared-release record was refused: {error}") from None
    record["record_sha"], record["code"] = record_digest(text), confirmation_code(text)
    return record


# #733 F2: after these stages the previous release was not restored healthy (release-server-steps.sh).
UNRECOVERED_STAGES = ("backup-restore-failed", "rollback-start-failed", "rollback-also-unhealthy", "candidate-stop-failed")


def failure_stages(environment, tag, since):
    """The stages of the failure reports of `tag` written at or after `since` (M1: the same rule as discard)."""
    directory = f"{environment['root']}/production/reports/release-failures"
    try:
        text = run("ssh", environment["ssh"], f"cat {directory}/{tag}-*.txt 2>/dev/null || true")
    except EnvironmentError_:
        return []
    stages, stage = [], None
    for line in text.splitlines():
        found = re.match(rf"tag={re.escape(tag)} sha=[0-9a-f]+ stage=([a-z0-9-]+)", line)
        if found:
            stage = found.group(1)
        elif line.startswith("utc=") and stage:
            if stage != "discarded" and line[4:] >= since:
                stages.append(stage)
            stage = None
    return stages


def container_running(environment):
    try:
        state = run("ssh", environment["ssh"], f"docker inspect -f '{{{{.State.Running}}}}' {container(environment)}")
    except EnvironmentError_:
        return False
    return state.strip() == "true"


def failure_hint(name, tag, stages, running=True):
    if not running:
        return (f"{name} 的服务现在没有在运行：前一版没有恢复，本次快照 backups/release-{tag} 可能是数据的唯一副本，"
                f"不要 discard。先人工恢复（docs/deployment.md §7），确认前一版健康后再 "
                f"`release-env.py discard {name} --i-have-recovered`")
    # #743 C: a failed key alignment stops before the stop; the service runs on.
    if "provider-keys-restore-failed" in stages:
        return ("服务未停，但对齐失败后 runtime.env 没有还原：按 production/runtime.env.bak-keys-<时间> 核对并还原（或修正密钥），"
                f"再 `release-env.py discard {name}` 后重新 prepare")
    if "provider-keys-align-failed" in stages:
        return (f"服务未停、runtime.env 已还原，修正密钥后重新 prepare（先 `release-env.py discard {name}` 留证并清理这次的准备）")
    unrecovered = [stage for stage in stages if stage in UNRECOVERED_STAGES]
    if unrecovered:
        return (f"前一版没有健康恢复（{unrecovered[0]}）：本次快照 backups/release-{tag} 可能是数据的唯一副本，不要 discard。"
                f"先人工恢复（docs/deployment.md §7），确认前一版健康后再 `release-env.py discard {name} --i-have-recovered`")
    if stages:
        return (f"前一版已健康恢复（{stages[0]}）：可以 `release-env.py discard {name}`（留证并删除这次的快照），"
                "再 prepare、activate；再次失败就回 dev-test 修复")
    return (f"没有找到 {tag} 的失败报告：activate 可能在窗口内被中断（例如 ssh 断开）。先核对 {name} 上运行的是哪一版、"
            f"服务是否健康，按 docs/deployment.md §5「窗口内被中断」人工恢复，之后 `release-env.py discard {name} --i-have-recovered`")


# #921: prepare was run without --real-2d-report, so the card cannot say whether the real 2D round was covered.
REAL_2D_UNCHECKED_NOTE = "real-2d-report-not-given"
NOTE_TEXT = {
    "smoke-report-without-image-id": "dev-test 没有冒烟报告或只有旧版（version 1）报告，没有记录镜像身份，只核对了 dev-test 现有镜像与 prod 载入后的镜像",
    "image-id-not-comparable": "两台主机的镜像存储类型不同，image ID 不可比，以层列表与标签为准",
    REAL_2D_UNCHECKED_NOTE: "未给真实 2D 报告，未核对",
    "log-owner-mismatch": "日志目录属主与新镜像运行用户不一致，activate 在停服后 chown，回滚时还原原属主",
    "legacy-dir-missing": "有 legacy 兼容目录不存在，activate 会创建",
}


REAL_2D_NOTE = "real-2d-not-covered"
# A reason the gate's whitelist rejected: the card says <非法值> like the gate, not that no reason was written.
REAL_2D_BAD_REASON_NOTE = "real-2d-gap-reason-invalid"


def real_2d_note(path):
    """#738: the prepared-record note for a real 2D gap, from the report given to prepare (the file release-gate.py
    reads with --real-2d-report); None for no report, covered, or a substitute model. A report that does not parse
    or does not hold up is refused instead of hiding the gap. Only a whitelisted reason word reaches the record."""
    if not path:
        return None
    gate = load_helper("release-gate.py", "release_gate_rules")
    file = Path(path)
    try:
        text = file.read_text(encoding="utf-8") if file.is_file() else None
    except (OSError, UnicodeDecodeError) as error:
        raise EnvironmentError_(f"the real 2D report is refused: {file.name} cannot be read "
                                f"({type(error).__name__})") from None
    check = gate.real_2d((str(file), text))
    if check["coverage"] == "not_covered":
        reason = check["reason"]
        if reason and not gate.SAFE_WORD.fullmatch(reason):
            return REAL_2D_BAD_REASON_NOTE
        return REAL_2D_NOTE + (f"-{reason}" if reason else "")
    if check["problems"]:
        raise EnvironmentError_("the real 2D report is refused: " + "; ".join(check["problems"]))
    return None


def note_text(note):
    """The risk line of a prepared-record note on the card."""
    if note == REAL_2D_BAD_REASON_NOTE:
        return "真实 2D 回归本次未覆盖：<非法值>，须补测"
    if note.startswith(REAL_2D_NOTE):
        reason = note[len(REAL_2D_NOTE) + 1:]
        return f"真实 2D 回归本次未覆盖：{reason or '原因未写'}，须补测"
    return NOTE_TEXT.get(note, note)


def key_card_line(keys):
    """#743: the card says whether activate will rewrite image keys (local opt-in only) before the stop."""
    names = (keys or {}).get("would_align")
    off = (keys or {}).get("not_enabled") or []
    suffix = f"；未启用、未检查：{'、'.join(off)}" if off else ""
    if names:
        return (f"密钥对齐    确认后、停服前把 {'、'.join(names)} 改为与聊天密钥 LLM_API_KEY 相同（本机环境文件开启了 "
                "provider_keys.align_to_chat；对齐前的原文在 config-previous/runtime.env，探测通过后删除临时备份；"
                f"对齐失败则不停服并还原，需重新 prepare）{suffix}")
    return f"密钥检查    通过：已启用的出图密钥与聊天密钥一致，网关对照探测通过；不改写 runtime.env{suffix}"


def confirmation_card(name, record, running, keys=None):
    """What the user approves: shown by prepare and by activate without --confirm-image."""
    risks = [note_text(note) for note in record["notes"]]
    if running != record["previous_tag"]:
        risks.append(f"{name} 现在运行 {running}，不是预准备时的 {record['previous_tag']}：activate 会拒绝，需重新 prepare")
    lines = [
        f"== {name} 激活确认卡（#733）==",
        f"版本        {record['release']}（镜像 tag {record['tag']}）",
        f"revision    {record['revision']}",
        f"本地 image ID {record['image_id']}",
        f"前一版      {record['previous_tag']}",
        "风险        " + ("；".join(risks) if risks else "无额外提示"),
        "预计停机    停服 → 全量备份 data/storage-go/web-data → 起新服务 → 健康检查通过；备份耗时随数据量增长，"
        "健康等待上限约 30 次探测",
        "回退方案    健康检查失败时自动恢复本次备份并以前一版镜像重启；验收通过后执行 finish 删除全量回退副本，"
        "之后只能前滚",
        key_card_line(keys),
        f"确认       release-env.py activate {name} --confirm-image {record['code']}（预准备记录摘要，换任何一项都会变）",
    ]
    return "\n".join(lines)


def prepare(document, name, args):
    """Stage 4 (#733): bring the tested dev-test image and source to prod without building or stopping anything."""
    environment = phase_environment(document, name)
    rules = promotion_rules()
    version = getattr(args, "release_version", None)
    if not isinstance(version, str) or not RELEASE_VERSION_NAME.fullmatch(version):
        raise EnvironmentError_("prepare needs --release-version: the release string dev-test was released and tested with")
    gap = real_2d_note(getattr(args, "real_2d_report", None))
    promotion = promotion_revision(document, name, args.revision, args.acceptance_note)
    revision, tag = promotion.revision, promotion.tag
    source_name = environment["promote_from"]
    source = document["environments"][source_name]
    root = environment["root"]
    reference = f"{IMAGE}:{tag}"
    # #921: no report is no answer: the card says the real 2D coverage was not checked (it does not block prepare).
    notes = [gap] if gap else ([] if getattr(args, "real_2d_report", None) else [REAL_2D_UNCHECKED_NOTE])
    try:
        reported = rules.smoke_image_identity(promotion.smoke) if promotion.smoke else None
        tested = rules.image_identity(run("ssh", source["ssh"], f"docker image inspect {reference}"))
    except rules.ReleaseError as error:
        raise EnvironmentError_(f"{source_name} image refused: {error}") from None
    if reported is None:
        notes.append("smoke-report-without-image-id")
        print(f"[release-env] WARNING: the {source_name} smoke report of {revision} is missing or a version 1 report and "
              f"names no image ID; only the "
              f"{source_name} image and the loaded prod image are compared (the confirmation card says so)")
    elif reported["image_tag"] != tag:
        raise EnvironmentError_(f"the {source_name} smoke report tested {reported['image_tag']}, not the accepted {tag}")
    if (tested["revision"], tested["version"]) != (revision, tag):
        raise EnvironmentError_(f"{source_name} {reference} is labelled {tested['revision'] or '-'} / {tested['version'] or '-'}, "
                                f"not {revision} / {tag}")
    if tested["release"] != version:
        raise EnvironmentError_(f"the tested image carries release {tested['release'] or '(none)'}, not {version}: release "
                                f"{source_name} with --release-version {version} and accept that release")
    if reported and (reported["image_id"], reported["image_layers_sha"]) != (tested["id"], tested["layers_sha"]):
        raise EnvironmentError_(f"{source_name} {reference} is not the image its smoke report tested")
    # #742: the image ID is only comparable between hosts with the same image store. With different stores the layer
    # list and the labels cannot show that the loaded image is the tested one, so prepare refuses instead of
    # shipping on weaker evidence; nothing has been transferred or written yet.
    driver = "docker info --format '{{.Driver}}'"
    source_driver, target_driver = (run("ssh", host["ssh"], driver).strip() for host in (source, environment))
    if source_driver != target_driver:
        raise EnvironmentError_(
            f"prepare refused: {source_name} uses the image store {source_driver or '(unknown)'} and {name} uses "
            f"{target_driver or '(unknown)'}, so the image ID of {reference} cannot be compared after loading and the "
            f"layer list and labels alone do not show it is the tested image; nothing was transferred or changed. "
            f"A maintainer has to compare the image by hand (or align the image stores) before releasing")
    previous = running_tag(environment)
    if previous == tag:
        raise EnvironmentError_(f"{name} already runs {tag}; there is nothing to prepare")
    # #743: read-only (plan with the local opt-in), before anything is transferred or unpacked.
    keys = provider_keys_preflight(environment, name, revision, "prepare")

    def same(found):
        return (found["layers_sha"] == tested["layers_sha"] and found["id"] == tested["id"]
                and (found["revision"], found["version"], found["release"]) == (revision, tag, version))

    try:
        held = run("ssh", environment["ssh"], f"docker image inspect {reference} 2>/dev/null || true").strip()
        existing = rules.image_identity(held) if held and held != "[]" else None
    except rules.ReleaseError as error:
        raise EnvironmentError_(f"{name} {reference} cannot be read: {error}") from None
    if existing and not same(existing):
        raise EnvironmentError_(f"{name} already has {reference} as another image; it is not overwritten (discard it first)")
    # F3: the running release must be finished (or discarded) before the next one is prepared.
    record_path = f"{root}/{PREPARED_RECORD}"
    if host_file_state(environment, record_path):
        waiting = re.search(r"^tag=(\S+)$", run("ssh", environment["ssh"], f"cat {record_path}"), re.M)
        if waiting and waiting.group(1) == previous:
            raise EnvironmentError_(f"{name} runs {previous}, which was activated but not finished: verify it and run "
                                    f"`release-env.py finish {name}` before preparing the next release")
    print(f"[release-env] {name}: prepare {reference} revision={revision} release={version} (previous {previous})")
    # The source goes under the running tree's lock into app.next; app/ stays as it is. The old record goes first in
    # the same lock (F1), so any approval of an earlier preparation is void from here on, even if this one fails.
    # L1: the running tag is read again under the lock; M3: the marker names this run (tag and process ID), and the
    # server steps write the record only while the marker is still theirs (single operator; see docs/deployment.md §5).
    pending = f"{root}/releases/prepared.pending"
    marker = os.getpid()
    script = (f"running=$(docker inspect -f '{{{{.Config.Image}}}}' {container(environment)} 2>/dev/null | "
              f"sed 's|^{IMAGE}:||'); [ -n \"$running\" ] && grep -qx \"tag=$running\" {record_path} 2>/dev/null && exit 3; "
              f"rm -f {record_path} && printf 'tag=%s pid=%s utc=%s\\n' {tag} {marker} \"$(date -u +%Y-%m-%dT%H:%M:%SZ)\" "
              f">{pending} && rm -rf {root}/app.next && mkdir {root}/app.next && tar -x -C {root}/app.next")
    unpack = f"python3 {root}/app/scripts/release-lock.py run --root {root} -- sh -c " + shlex.quote(script)
    try:
        pipe(["git", "archive", revision], ["ssh", environment["ssh"], unpack], "source archive into app.next")
    except PipeError as error:
        if error.received == 3:
            raise EnvironmentError_(f"{name} 正在运行的版本已 activate 但尚未 finish：请先 finish（验收后 "
                                    f"`release-env.py finish {name}`），再 prepare 下一版；没有改动任何东西") from None
        raise
    if existing:
        print(f"[release-env] {name}: {reference} is already loaded and identical; not transferred again")
    else:
        try:
            pipe(["ssh", source["ssh"], f"docker save {reference}"],
                 ["ssh", environment["ssh"], f"python3 {root}/app.next/scripts/release-lock.py run --root {root} -- docker load"],
                 "docker save | docker load")
        except EnvironmentError_ as error:
            raise EnvironmentError_(f"{error}; a broken transfer may leave layers or the tag on {name}: run "
                                    f"`release-env.py discard {name} --tag {tag} --revision {revision}`") from None
    try:
        loaded = rules.image_identity(run("ssh", environment["ssh"], f"docker image inspect {reference}"))
    except rules.ReleaseError as error:
        raise EnvironmentError_(f"{name} loaded image refused: {error}") from None
    if not same(loaded):
        raise EnvironmentError_(f"{name} {reference} after loading is not the tested image (ID, layers or labels differ); "
                                f"run `release-env.py discard {name} --tag {tag} --revision {revision}`")
    words = ["RELEASE_PHASE=prepare", f"RELEASE_APP_DIR={root}/app.next", f"RELEASE_IMAGE_ID={loaded['id']}",
             f"RELEASE_IMAGE_LAYERS_SHA={loaded['layers_sha']}", f"RELEASE_PREPARE_PENDING={marker}"]
    if notes:
        words.append(f"RELEASE_PREPARE_NOTES={','.join(notes)}")
    code = run_server_phase(environment, revision, tag, version, words)
    if code:
        return code
    record = read_prepared(environment)
    if (record["tag"], record["revision"], record["image_id"]) != (tag, revision, loaded["id"]):
        raise EnvironmentError_("the prepared-release record does not name what was prepared")
    print(confirmation_card(name, record, previous, keys))
    print(f"[release-env] {name}: prepared; nothing was stopped. Show the card to the user before activating.")
    return 0


# The program of release-server-steps.sh tree_sha(), sent from this checkout: the host's copy of app.next is not
# trusted to compute its own digest (Codex, #744). A test keeps the two byte for byte equal in their result.
TREE_SHA_PROGRAM = """import hashlib, os, sys
root = sys.argv[1]
lines = []
for directory, names, files in os.walk(root):
    for name in names + files:
        path = os.path.join(directory, name)
        relative = os.path.relpath(path, root)
        if os.path.islink(path):
            value = "link:" + os.readlink(path)
        elif os.path.isdir(path):
            value = "dir"
        else:
            with open(path, "rb") as handle:
                value = hashlib.sha256(handle.read()).hexdigest()
        lines.append(f"{relative}\\t{value}\\n")
print("sha256:" + hashlib.sha256("".join(sorted(lines)).encode()).hexdigest())
"""


def remote_tree_sha(environment, directory):
    """The digest of a host directory, computed by a program this checkout sends (nothing on the host runs from it)."""
    return run("ssh", environment["ssh"], f"python3 - {shlex.quote(directory)}", input=TREE_SHA_PROGRAM.encode()).strip()


def activate(document, name, args):
    """Stage 5 (#733): restart into the prepared release, only with the code of the image on the card."""
    environment = phase_environment(document, name)
    record = read_prepared(environment)
    running = running_tag(environment)
    # Before any script of app.next runs (the key check below is one): the tree must be the one prepare recorded.
    # The server checks it again under the lock before the stop (TOCTOU is the host's own write access, not this entry).
    if remote_tree_sha(environment, f"{environment['root']}/app.next") != record["app_tree_sha"]:
        raise EnvironmentError_(f"{name} app.next changed since prepare (its digest is not the recorded one); nothing was "
                                "run or changed: prepare again")
    # #743: read-only again before this card; runtime.env is bound to the record by its digest.
    # F: the script of the prepared tree, whose digest the record binds, so the card names what activate rewrites.
    keys = provider_keys_preflight(environment, name, record["revision"], "activate", write=False,
                                   script=f"{environment['root']}/app.next/{PROVIDER_KEYS_HOST_SCRIPT}")
    print(confirmation_card(name, record, running, keys))
    code = getattr(args, "confirm_image", None)
    if code is None:
        print(f"[release-env] {name}: not activated; nothing was changed. After the user approves this card, rerun with "
              f"--confirm-image {record['code']}")
        return CONFIRM_EXIT
    # It guards against approving one preparation and activating another; it is not a proof of authorization.
    # The server re-checks the full digest under the lock (RELEASE_PREPARED_SHA).
    if code != record["code"]:
        raise EnvironmentError_(f"--confirm-image {code} does not match the prepared record {record['code']} "
                                "(the preparation changed since the card was shown; show the card again)")
    if running != record["previous_tag"]:
        raise EnvironmentError_(f"{name} runs {running}, not {record['previous_tag']} as when it was prepared; prepare again")
    print(f"[release-env] {name}: activate {record['tag']} revision={record['revision']} release={record['release']}")
    words = ["RELEASE_PHASE=activate", f"RELEASE_APP_DIR={environment['root']}/app.next",
             f"RELEASE_IMAGE_ID={record['image_id']}", f"RELEASE_IMAGE_LAYERS_SHA={record['image_layers_sha']}",
             f"RELEASE_PREPARED_SHA={record['record_sha']}"]
    if keys.get("would_align"):
        # Only with the local opt-in and something to align, as the card said: the server steps align after the
        # last refusal before the stop, right before the stop command.
        words.append("RELEASE_ALIGN_PROVIDER_KEYS=1")
    code = run_server_phase(environment, record["revision"], record["tag"], record["release"], words, keep_snapshots=True)
    if code:
        hint = failure_hint(name, record["tag"], failure_stages(environment, record["tag"], record["prepared_at"]),
                            container_running(environment))
        print(f"[release-env] {name}: activation failed (exit {code}); see the server output. {hint}", file=sys.stderr)
        return code
    code = ensure_agent_account(document, name)
    # B: the activated tree checks again; its report (phase "activate") is the one the tag gate reads.
    keys_code = provider_keys_after_release(environment, name, record["revision"], "activate",
                                            script=f"{environment['root']}/app/{PROVIDER_KEYS_HOST_SCRIPT}")
    print(f"[release-env] {name}: activated {record['tag']}. Verify it (docs/deployment.md §6), then run "
          f"`release-env.py finish {name}` to remove the full pre-release backup")
    return code or keys_code


def finish(document, name, args):
    """After acceptance (#733): remove this release's full backup and the record; a separate, explicit step."""
    environment = phase_environment(document, name)
    record = read_prepared(environment)
    running = running_tag(environment)
    if running != record["tag"]:
        raise EnvironmentError_(f"{record['tag']} does not run on {name} (it runs {running}); finish follows a successful activation")
    print(f"[release-env] {name}: finish {record['tag']}; its full backup is removed, from now on only roll forward")
    return run_server_phase(environment, record["revision"], record["tag"], None, ["RELEASE_PHASE=finish"])


def discard(document, name, args):
    """Drop a prepared or failed release: evidence first, then app.next, the record and the loaded image (#733)."""
    environment = phase_environment(document, name)
    rules = promotion_rules()
    record = None
    if host_file_state(environment, f"{environment['root']}/{PREPARED_RECORD}"):
        record = read_prepared(environment)
    tag = getattr(args, "tag", None) or (record or {}).get("tag")
    revision = getattr(args, "revision", None) or (record or {}).get("revision")
    if record and (tag, revision) != (record["tag"], record["revision"]):
        print(f"[release-env] {name}: the prepared record of {record['tag']} and its app.next are kept")
    if not tag or not revision:
        raise EnvironmentError_(f"{name} has no prepared-release record: name the release with --tag and --revision")
    try:
        rules.validate_tag(tag)
        rules.validate_revision(revision)
    except rules.ReleaseError as error:
        raise EnvironmentError_(str(error)) from None
    if running_tag(environment) == tag:
        raise EnvironmentError_(f"{name} runs {tag}; a running release is not discarded")
    manifest = run("ssh", environment["ssh"], f"cat {environment['root']}/releases/manifest.txt")
    if any(line.split(" ", 1)[0] == tag for line in manifest.splitlines()):
        raise EnvironmentError_(f"{tag} 已在 {name} 的成功清单里（成功后又被手工回滚）：这个 tag 不能 discard，也不能再次 "
                                "activate；回 dev-test 出新 tag，再 prepare")
    words = ["RELEASE_PHASE=discard"]
    if getattr(args, "i_have_recovered", False):
        # F2: the maintainer's word that the previous release was recovered by hand; the stage checks are skipped.
        words.append("RELEASE_DISCARD_RECOVERED=1")
    print(f"[release-env] {name}: discard {tag} revision={revision}")
    return run_server_phase(environment, revision, tag, None, words)


def main(argv=None):
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--file", help="environments file (default: ART_AI_ENVIRONMENTS_FILE or the local deployment folder)")
    sub = parser.add_subparsers(dest="mode", required=True)
    sub.add_parser("list")
    for mode in ("show", "compose-env"):
        sub.add_parser(mode).add_argument("environment")
    entry = sub.add_parser("release")
    entry.add_argument("environment")
    entry.add_argument("--branch", help="release the pushed tip of a version branch (release/vX.Y.Z) or a P0 branch "
                                        "(hotfix/<name>) instead of origin/main; not for prod")
    entry.add_argument("--revision")
    entry.add_argument("--acceptance-note", type=int)
    entry.add_argument("--release-version",
                       help="release string shown next to the brand (#676), e.g. v1.9.5 for the prod release that "
                            "will be tagged; default: git describe --tags --always of the released revision")
    entry.add_argument("--live-upstream", action="store_true",
                       help=f"release the ephemeral dev-test stack against real upstreams (needs {LIVE_ACK}=1)")
    entry.add_argument("--live-chat", action="store_true",
                       help=f"release the ephemeral dev-test stack with a real chat gateway and fake generation (#416, needs {LIVE_ACK}=1)")
    entry.add_argument("--build-on-host", action="store_true",
                       help="removed (#733): kept only so the old command is refused with a pointer to prepare/activate")
    phase = sub.add_parser("prepare", help="prod stage 4 (#733): load the tested dev-test image, unpack app.next, no restart")
    phase.add_argument("environment")
    phase.add_argument("--revision")
    phase.add_argument("--acceptance-note", type=int)
    phase.add_argument("--release-version", required=True,
                       help="the release string dev-test was released with; the tested image must carry it")
    phase.add_argument("--real-2d-report",
                       help="the JSON file given to release-gate.py --real-2d-report (#738); a not_covered round is "
                            "written to the confirmation card as a risk")
    phase = sub.add_parser("activate", help="prod stage 5 (#733): the confirmation card, or the restart with --confirm-image")
    phase.add_argument("environment")
    phase.add_argument("--confirm-image", help="the first 12 hex digits of the prepared local image ID, from the card")
    sub.add_parser("finish", help="after acceptance: remove the activated release's full backup (#733)").add_argument("environment")
    phase = sub.add_parser("discard", help="drop a prepared or failed release; evidence is kept (#733)")
    phase.add_argument("environment")
    phase.add_argument("--tag")
    phase.add_argument("--revision")
    phase.add_argument("--i-have-recovered", action="store_true",
                       help="the previous release was recovered by hand after a failed activation (#733)")
    phase = sub.add_parser("report", help="print a machine report of a revision from the release root (#743, read-only)")
    phase.add_argument("environment")
    phase.add_argument("--revision", required=True)
    phase.add_argument("--kind", choices=("smoke", "provider-keys"), required=True)
    smoke_parser = sub.add_parser("smoke")
    smoke_parser.add_argument("environment")
    smoke_parser.add_argument("command", nargs=argparse.REMAINDER)
    args = parser.parse_args(argv)
    try:
        document = load_environments(load_helper("local_environments.py", "local_environments").environments_file(args.file))
        if args.mode == "list":
            for name, environment in document["environments"].items():
                source = environment.get("promote_from")
                print(f"{name}\t{environment['base_url']}" + (f"\tpromoted from {source}" if source else ""))
            return 0
        if args.environment not in document["environments"]:
            raise EnvironmentError_(f"unknown environment {args.environment}")
        environment = document["environments"][args.environment]
        if args.mode == "show":
            print(json.dumps({"name": args.environment, **environment, "container": container(environment)},
                             ensure_ascii=False, indent=2))
            return 0
        if args.mode == "compose-env":
            for key in LAYOUT_KEYS:
                if key in environment.get("layout", {}):
                    print(f"{key}={environment['layout'][key]}")
            print(f"GO_RUNTIME_ENV_FILE={environment['root']}/production/runtime.env")
            print(f"ART_AI_PROTECTED_PATHS={protected_paths(environment)}")
            # Data directories derive from the root when the layout leaves them out.
            for key, name in (("GO_PROD_DB_DIR", "data"), ("GO_PROD_STORAGE_DIR", "storage-go"),
                              ("GO_PROD_WEB_DATA_DIR", "web-data"), ("GO_PROD_LOG_DIR", "logs")):
                if key not in environment.get("layout", {}):
                    print(f"{key}={environment['root']}/production/{name}")
            return 0
        if args.mode == "release":
            return release(document, args.environment, args)
        if args.mode == "prepare":
            return prepare(document, args.environment, args)
        if args.mode == "activate":
            return activate(document, args.environment, args)
        if args.mode == "finish":
            return finish(document, args.environment, args)
        if args.mode == "discard":
            return discard(document, args.environment, args)
        if args.mode == "report":
            return show_report(document, args.environment, args.revision, args.kind)
        command = args.command[1:] if args.command[:1] == ["--"] else args.command
        return smoke(document, args.environment, command)
    except EnvironmentError_ as error:
        print(f"[release-env] refused: {error}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
