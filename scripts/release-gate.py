#!/usr/bin/env python3
"""Release gate check (#707, #718): the part of docs/release-gate.md that a script can decide.

  release-gate.py --base <tag|sha> --head <sha> [--phase promote|tag] [--smoke-report PATH]
                  [--prod-key-report PATH] [--real-2d-report PATH] [--real-calls-report PATH]
                  [--matrix PATH] [--rules PATH] [--json]

Reads the local git history (git log / git diff / git show); the only other read is the commit
CI results of the revisions that unit rows cite as "CI" evidence: the commit status "host-ci/gates" and the
manual runs of the workflow ci.yml (gh api, or the JSON files named by RELEASE_GATE_STATUS_FILE and
RELEASE_GATE_RUNS_FILE). It never touches an environment. From base..head it lists
the change points (the Issues named by "Issue: #N" trailers, the merged pull requests and the
Issues their commits name, the fake / Provider / Catalog areas touched), then checks:

  1. coverage: every change point has passing rows in the main tables (every table of section
     "3. 主表") of the regression matrix (docs/regression-matrix.md) with evidence, each verified
     at the candidate or at an ancestor with no runtime file changed since (a unit row whose evidence is exactly "CI"
     also counts on a commit with the candidate's tree, #957, a combined "CI、E28" row does not; the receipt
     "ci_evidence" names the candidate, the CI commit, the basis and the path: a successful ci.yml run on the
     self-built runner, the dev-test host CI status, or a ci.yml run on the GitHub-hosted runner, whichever of them succeeded; a host-ci/gates success
     whose description starts with the docs fast path label ran no full gates and is no CI evidence, #963; a row
     cites "CI" when one of the items of its evidence, split at "、" "," ";" "+" "/" and at a space between plain
     identifier words ("CI E28"; free text with other words is one item; "CI/CD" is one word), is exactly CI,
     #1151, #1167), and the
     matrix itself changed in the range; or a valid exemption in docs/release-gate.md; or an automatic exemption
     (#877): an Issue with no valid row whose files, with those of its pull requests, are all non-runtime
     files. Phase "promote" leaves the
     current verification of the prod-* rows to the "tag" run; the post-release rows P1, P2, ... (section
     "prod 发布后回归") are only checked for existence and state OK/MANUAL, not for date or evidence (#1151);
  1a. upgrade drill (#1151): the migration directory is diffed base..head (git diff --no-renames --name-status);
     any change (added, modified, deleted, moved) means the drill row R-705-10 must have been run for real, and the
     row's note must name every changed migration number (a note copied from the previous release does not) and its
     "最后验证" must count for the candidate in both phases (not deferred on "promote": the drill precedes it);
     "migrations" in the JSON output carries the changes and the verdict;
  1b. coverage list (#738): section "2.1 发布覆盖清单" names rows for 2D（fake）, 3D（fake） and
     真实补漏; every one of them passes the row checks of 1 on every release, whatever changed;
  2. fake: a change to the fake, the Providers or the Catalog Offerings comes with a register
     change or a "无新增差异（核对于 <rev> <date>）" line that still counts for the candidate (#1227: the
     candidate itself, or an ancestor since which no runtime file and no file of those three areas
     changed), and no fake/real difference is OPEN;
  3. provider keys (#743): the machine reports that release-env.py leaves under the release roots
     record a passing key check ("provider_keys") for the candidate: --smoke-report (the dev-test
     smoke report, with its L0/L1/L1_agent checks) in both phases, --prod-key-report (prod's
     provider-keys report, written over by the check after activate: phase activate; #733: the old
     one-step release report no longer counts) in phase "tag". A missing file or field, a skip or a fail all fail;
     release-env.py report prints them. Only a file's name and whitelisted words are echoed;
  4. real 2D (#738): --real-2d-report names a JSON file with the field "real_2d": {coverage: covered |
     covered_by_substitute_model | not_covered, original_model, chat_model, reason, probe_report}.
     not_covered fails in both phases ("真实 2D 回归本次未覆盖：<原因>，须补测"); a substitute model must
     differ from the original. Without the option there was no second round and nothing is checked.
  5. real calls (#779): --real-calls-report names a JSON file with {"real_calls": [{api, issue, declared_allowed,
     count, register_entry}]}, one item per gap-filling real upstream call of this release (the
     "fake 不全" path of AGENTS.md; the unlimited dev-test 2D and chat exception is not a ledger item). Each must be declared allowed in its
     Issue, made once (count 1, no api twice), and fed back: the register entry (register.json at head) is "real",
     has a sample file committed at head with a captured_at date, and gained that sample since base. Anything else
     fails in both phases; only the Issue number, the item index and fixed words are echoed. Without the option
     the release counts as having no real call and the gate Agent is told to confirm that.
  6. Codex review (#738): for every pull request merged in base..head (the "Merge pull request #N" subjects and the
     merged PRs each first-parent commit belongs to: gh api, or the JSON file named by RELEASE_GATE_CODEX_FILE; a
     two-parent merge commit no merged PR owns is looked up through its second parent, and fails when that has none (#921)), the
     last review marker Codex left in a comment of its own account (<!-- codex-review-state:v1 {...} -->) must have
     code_review.status "completed", code_review.commit_sha equal to the PR's current head and
     has_unresolved_findings false. A missing marker, another state, a stale head, an unresolved finding and an
     unreadable PR or comment list all fail, in both phases. Exception (#1111, user-approved 2026-12-10): the
     table "Codex 审核已确认的 PR" of docs/release-gate.md records that we saw Codex's result, reviewed it and
     confirmed each finding as 误报, 错误, 已修复 or 已转 Issue (a real defect an Issue tracks; the evidence names it), or the stale head as 旧 head. A valid row (PR number, the first 8
     characters of the marker's commit_sha, a conclusion of those five words, evidence, the user's consent date) lets
     through only the two items "the review is not of the PR's current head" and "unresolved findings", and only while
     its SHA equals the marker's: a marker that is missing, not completed or unreadable still fails, and a newer
     Codex review of another commit voids the row (a re-review of the same commit keeps the SHA, so it does not:
     recheck the row by hand). 旧 head lets through the stale head only. Passed PRs are listed under
     codex.confirmed in the JSON output; rows that let nothing through are codex.unused.
Warnings, which never fail the gate (#738, #877): a changed Issue whose body and comments never mention
「调研」 or 「需求分析」 (gh api, or the JSON file named by RELEASE_GATE_COMMENTS_FILE: an object
mapping an Issue number to the bodies of the Issue and its comments).

The matrix and the rules are read from the head revision unless --matrix / --rules name a file.
The evidence checks (smoke report, #2 receipt, prod regression links) need GitHub and are left to
the release-gate Agent. Exit 0 = PASS, 1 = FAIL, 2 = usage error.

RELEASE_GATE_STATUS_FILE: a JSON object mapping a revision (full SHA, or a prefix of at least 8
characters) to the state of its latest host-ci/gates status ("success", "failure", ...), or to an object
{"state", "description"} like the one gh returns (#1167): a "success" whose description starts with
"纯文档轻量通道" is the docs fast path, which ran no full gates and is no CI evidence, exactly as with gh; a bare
"success" string is a full gates success. A revision it does not name has no status. Set, it replaces gh entirely (tests, offline runs).
RELEASE_GATE_RUNS_FILE: the same for the ci.yml runs: a JSON object mapping a revision (full SHA, or a prefix
of at least 8 characters) to a list of runs {"status", "conclusion", "runner"} where runner is "self-hosted",
"github-hosted" or null (not determinable). Either file set replaces gh entirely, so the path without a file is
not read at all: with only the status file there are no runs, with only the runs file there is no host-ci/gates
status.
"""
import argparse
import datetime
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys

MATRIX_PATH = "docs/regression-matrix.md"
RULES_PATH = "docs/release-gate.md"
REGISTER_PATHS = ("docs/fake-register.md", "internal/testutil/fakeupstream/register/register.json")
# A change under one of these needs the fake register (or an explicit "no new difference" line).
FAKE_AREAS = (("fake", "internal/testutil/fakeupstream/"), ("providers", "internal/providers/"),
              ("catalog", "internal/catalog/default_catalog.json"))
# Only an Issue whose files all sit here (docs, scripts, CI, agent rules) may be exempted.
NON_RUNTIME_PREFIXES = ("docs/", "scripts/", ".github/", ".claude/")
# #1470: the user guide is built into the web page (/help), so it is a runtime artifact although it sits in docs/.
RUNTIME_DOCS_PREFIX = "docs/guide/"
# The fake upstream is a separate program, not the product (maintainer, 2026-11-30): changing it does not change what
# runs in prod, so it is not a runtime artifact for the exemption rule and for row staleness.
FAKE_PROGRAM_PREFIXES = ("internal/testutil/fakeupstream/", "Dockerfile.fake-upstream", "docker-compose.go-fake-upstream.yml")
# Maintainer, 2026-11-30: AGENTS.md (any directory) and .gitignore steer agents and git, they are not run in prod either.
INSTRUCTION_FILES = ("AGENTS.md", ".gitignore")
MAIN_SECTION = "主表"
MAIN_KEY_COLUMNS = ("ID", "来源 Issue", "状态", "最后验证")
MATRIX_STATES = ("OK", "MANUAL", "GAP", "OBSOLETE")
PASSING_STATES = ("OK", "MANUAL")
PHASES = ("promote", "tag")
# Rows of these layers (prod-readonly, prod-paid; matched case-insensitively) are verified on prod
# after the promotion, so only phase "tag" requires them.
POST_PROMOTION_LAYER = "prod-"
# #1151: the rows "prod 发布后回归" (P1, P2, ...) are post-release checks run on prod after the activation, so a change point
# whose source Issue is only named there (#2) needs them to exist and be OK/MANUAL, but their dates and evidence are not
# part of the change point check; the gate agent reads their evidence in #2 (docs/release-gate.md ③ item 3).
POST_RELEASE_ID = re.compile(r"P\d+")
UNIT_LAYER = "unit"
CI_EVIDENCE = "CI"
# #1151, #1167: the items of an evidence cell ("CI、E28", "CI/E28" and "CI E28" are CI plus E28); only an item that is
# exactly CI cites CI. A space separates only between identifier words (see evidence_items): a sentence stays one item.
# "CI/CD" is one word, not CI plus CD: free text that names CI/CD does not cite CI. The CD is ended by anything but an
# ASCII letter or digit (not \b, which runs on into CJK text: "CI/CD流程" is one word too), and "CI / CD" is the same word.
EVIDENCE_SEPARATORS = re.compile(r"[、,，;；+＋]|[/／](?!\s*CD(?![A-Za-z0-9_]))")
CI_CONTEXT = "host-ci/gates"
# #963: scripts/host-ci/run.py writes a success on this label when it ran only the docs fast path; that is no
# evidence of the full gates (the same prefix run.py's covers() compares).
DOCS_FAST_PATH_PREFIX = "纯文档轻量通道"
DOCS_FAST_PATH_STATE = "docs-fast-path（纯文档轻量通道的 success，不是完整门禁）"
# #1151: the upgrade drill row and the directory of the migrations it exists for.
MIGRATIONS_PATH = "internal/adapters/sqlite/migrations"
DRILL_ROW = "R-705-10"
STATUS_FILE_VARIABLE = "RELEASE_GATE_STATUS_FILE"
RUNS_FILE_VARIABLE = "RELEASE_GATE_RUNS_FILE"
CI_WORKFLOW = "ci.yml"
# The CI paths of the fallback chain (dev_test.md "CI/CD 流程总览"), in the order the receipt prefers them.
PATH_SELF_HOSTED = "自建 runner Actions"
PATH_UNKNOWN = "Actions（runner 未判定）"
PATH_HOST = "dev-test 主机 CI"
PATH_HOSTED = "GitHub 托管 Actions"
PATH_ORDER = (PATH_SELF_HOSTED, PATH_UNKNOWN, PATH_HOST, PATH_HOSTED)
# The release coverage list (#738): rows checked on every release, whatever changed.
COVERAGE_SECTION = "发布覆盖清单"
COVERAGE_COLUMNS = ("覆盖面", "行", "说明")
COVERAGE_AREAS = ("2D（fake）", "3D（fake）", "真实补漏")
DIFF_SECTION = "Fake 与真实的已知差异"
DIFF_COLUMNS = ("差异", "状态", "Issue", "记录日期", "备注")
DIFF_STATES = ("OPEN", "FIXED", "ACCEPTED")
EXEMPTION_SECTION = "豁免清单"
EXEMPTION_COLUMNS = ("Issue", "理由", "用户同意日期")
# Commits that predate the `Issue: #N` rule and cannot be rewritten: listed by full SHA, each with the user's consent date.
KNOWN_SECTION = "已知无 Issue 引用的提交"
KNOWN_COLUMNS = ("完整 SHA", "原因", "用户同意日期")
CHANGELOG_SECTION = "变更记录"
EMPTY = ("", "—", "-", "–", "无", "N/A", "n/a")
DATE = r"\d{4}-\d{2}-\d{2}"
NO_NEW_DIFF = re.compile(r"无新增差异[（(]\s*核对于\s*`?([0-9a-f]{8})`?\s+(" + DATE + r")\s*[）)]")
# #743: the report of each environment and the schema it must carry.
KEY_REPORTS = (("dev-test", "plinth.smoke-report", "--smoke-report"),
               ("prod", "plinth.provider-keys-report", "--prod-key-report"))
# #738: the real 2D round's coverage, from the report given with --real-2d-report.
REAL_2D_COVERAGES = ("covered", "covered_by_substitute_model", "not_covered")
# #779: the register the real calls are fed back into, and the date format of a sample's captured_at.
REAL_CALLS_REGISTER = "internal/testutil/fakeupstream/register/register.json"
CAPTURED_AT = re.compile(r"\d{4}-\d{2}-\d{2}")
# #738, #877: the stage-1 conclusions (docs/deployment.md 阶段 1) may sit anywhere in the Issue body or its
# comments; one mention of either keyword is enough, and a missing one only warns.
ISSUE_RECORDS = (("research", "调研"), ("analysis", "需求分析"))
ISSUE_RECORD_MISSING = "调研或需求分析"
COMMENTS_FILE_VARIABLE = "RELEASE_GATE_COMMENTS_FILE"
# #738: the last Codex review of every pull request in the range. Codex leaves one machine-readable marker in a
# comment of its own account: <!-- codex-review-state:v1 {"code_review": {"status", "commit_sha",
# "has_unresolved_findings", ...}, "security_review": {...}} -->; only comments by these accounts count.
CODEX_AUTHORS = ("chatgpt-codex-connector", "chatgpt-codex-connector[bot]")
CODEX_MARKER = re.compile(r"<!--\s*codex-review-state:v1\s+(\{.*?\})\s*-->", re.S)
CODEX_FILE_VARIABLE = "RELEASE_GATE_CODEX_FILE"
# #1111: the table of pull requests whose Codex result we saw, reviewed and confirmed (docs/release-gate.md).
CODEX_CONFIRM_SECTION = "Codex 审核已确认的 PR"
CODEX_CONFIRM_COLUMNS = ("PR 号", "审核 SHA 前 8 位", "结论", "证据", "用户同意日期")
CODEX_CONCLUSIONS = ("误报", "错误", "已修复", "已转 Issue", "旧 head")
CODEX_TRANSFERRED = "已转 Issue"  # a real defect tracked by an Issue: the evidence must name one
CODEX_STALE_HEAD, CODEX_UNRESOLVED = "旧 head", "未解决发现"  # the two items a row can let through
AGENT_CHECKS = (
    "候选 revision 在 dev-test 的机器冒烟报告 L0/L1/L1_agent 三层 pass（0 skip、0 soft-fail）",
    "#2 里有该候选 revision 的 dev-test 验收证据评论（L0/L1/L1_agent/related），链接真实指向该 revision",
    "晋级前（dev-test 回归）与晋级后（prod 回归，打 tag 前复核）的回归证据链接存在且对应候选 revision",
    "真实调用（#779）：本次涉及的 Issue 若有真实调用，其「真实调用」小节已声明允许且台账交给了 --real-calls-report；"
    "没有台账时确认本次确实没有真实调用",
    "发布前核对清单（#1151，docs/deployment.md §5）：按本版内容适用的各项在 #2 或发布 Issue 评论里有结果记录，不适用的记「无」；"
    "缺记录的适用项要求补做后再调用门禁",
)


class UsageError(Exception):
    pass


# ---------------------------------------------------------------- git (the only side effects)

def git(repo, *args):
    try:
        result = subprocess.run(["git", "-C", str(repo), *args], capture_output=True, check=False, timeout=120)
    except (OSError, subprocess.TimeoutExpired):
        raise UsageError("git is unavailable or timed out") from None
    if result.returncode:
        raise UsageError(f"git {args[0]} failed: {result.stderr.decode('utf-8', 'replace').strip()[:200]}")
    return result.stdout.decode("utf-8")


def resolve(repo, ref):
    return git(repo, "rev-parse", "--verify", "--quiet", f"{ref}^{{commit}}").strip()


def run_git(repo, *args):
    """(exit code, stdout, stderr) of a git command that may legitimately fail."""
    try:
        result = subprocess.run(["git", "-C", str(repo), *args], capture_output=True, check=False, timeout=120)
    except (OSError, subprocess.TimeoutExpired):
        return 128, "", "git is unavailable or timed out"
    return result.returncode, result.stdout.decode("utf-8"), result.stderr.decode("utf-8", "replace").strip()


def inspect_revisions(repo, head, revisions):
    """For each 8-character revision a row names: its full SHA, whether it is an ancestor of head,
    and the runtime files changed between it and head (#718), plus the files of the fake areas among
    the same diff (#1227, for the "无新增差异" line). Each revision is inspected once."""
    found = {}
    head_tree = run_git(repo, "rev-parse", "--verify", "--quiet", f"{head}^{{tree}}")[1].strip()
    for short in dict.fromkeys(revisions):
        code, out, err = run_git(repo, "rev-parse", "--verify", "--quiet", f"{short}^{{commit}}")
        if code:
            found[short] = {"sha": None, "ancestor": False, "runtime": [], "fake": [], "tree_same": False,
                            "error": err[:200] or "不存在或前缀不唯一"}
            continue
        sha = out.strip()
        # #957: the same tree is the same code, whatever the history between the two commits.
        tree_same = bool(head_tree) and run_git(repo, "rev-parse", "--verify", "--quiet", f"{sha}^{{tree}}")[1].strip() == head_tree
        ancestor = run_git(repo, "merge-base", "--is-ancestor", sha, head)[0] == 0
        runtime, fake = [], []
        if ancestor:
            code, out, err = run_git(repo, "diff", "--no-renames", "--name-only", sha, head)
            if code:
                found[short] = {"sha": sha, "ancestor": False, "runtime": [], "fake": [], "tree_same": tree_same,
                                "error": err[:200]}
                continue
            names = out.split()
            runtime, fake = runtime_files(names), fake_area_files(names)
        found[short] = {"sha": sha, "ancestor": ancestor, "runtime": runtime, "fake": fake, "tree_same": tree_same,
                        "error": None}
    return found


def repository_slug(url):
    """owner/name of a GitHub remote URL (https or ssh form)."""
    match = re.search(r"github\.com[:/]([^/]+)/([^/]+?)(?:\.git)?/?$", url.strip())
    if not match:
        raise UsageError(f"origin is not a GitHub repository: {url.strip()}")
    return f"{match[1]}/{match[2]}"


def latest_gates_state(statuses):
    """The state of the newest host-ci/gates status; GitHub lists commit statuses newest first. A success whose
    description starts with the docs fast path label ran no full gates (#963): it is reported as
    DOCS_FAST_PATH_STATE, which is not "success", so it is no CI evidence."""
    for item in statuses:
        if item.get("context") != CI_CONTEXT:
            continue
        description = item.get("description")
        if item.get("state") == "success" and isinstance(description, str) \
                and description.startswith(DOCS_FAST_PATH_PREFIX):
            return DOCS_FAST_PATH_STATE
        return item.get("state")
    return None


def file_status_state(value):
    """The state of one RELEASE_GATE_STATUS_FILE entry (#1167): a state string, or an object {"state", "description"} read
    like a gh status, so the docs fast path success can be written down offline too."""
    if isinstance(value, dict):
        return latest_gates_state([{"context": CI_CONTEXT, "state": value.get("state"),
                                    "description": value.get("description")}])
    return value


def gh_fetch(repo):
    """A fetch(sha) for ci_states over gh api; an origin gh cannot read makes every call fail."""
    try:
        slug = repository_slug(git(repo, "remote", "get-url", "origin"))
    except UsageError as error:
        problem = str(error)

        def unavailable(sha):
            raise UsageError(problem)
        return unavailable

    def fetch(sha):
        result = subprocess.run(["gh", "api", f"repos/{slug}/commits/{sha}/statuses?per_page=100"],
                                capture_output=True, check=False, timeout=60)
        if result.returncode:
            raise UsageError("gh api 失败：" + result.stderr.decode("utf-8", "replace").strip()[:200])
        statuses = json.loads(result.stdout.decode("utf-8"))
        # A malformed reply is a read failure (ValueError, reported per revision), never a crash of the gate.
        if not isinstance(statuses, list) or not all(isinstance(item, dict) for item in statuses):
            raise ValueError("gh api 返回的提交状态不是对象列表")
        return latest_gates_state(statuses)
    return fetch


def runner_kind(labels):
    """"self-hosted", "github-hosted" or None from the labels of a job."""
    labels = set(labels or [])
    if "self-hosted" in labels:
        return "self-hosted"
    if "ubuntu-latest" in labels:
        return "github-hosted"
    return None


def gh_runs_fetch(repo):
    """A fetch(sha) for ci_states over gh api: the manual runs of ci.yml on `sha` as [{"status", "conclusion", "runner"}];
    the runner of a completed successful run is read from its jobs' labels."""
    try:
        slug = repository_slug(git(repo, "remote", "get-url", "origin"))
    except UsageError as error:
        problem = str(error)

        def unavailable(sha):
            raise UsageError(problem)
        return unavailable

    def read(endpoint):
        result = subprocess.run(["gh", "api", endpoint], capture_output=True, check=False, timeout=60)
        if result.returncode:
            raise UsageError("gh api 失败：" + result.stderr.decode("utf-8", "replace").strip()[:200])
        body = json.loads(result.stdout.decode("utf-8"))
        if not isinstance(body, dict):
            raise ValueError(f"gh api {endpoint} 返回的不是 JSON 对象")
        return body

    def listed(body, key):
        # A malformed reply is a read failure (ValueError, reported per revision), never a crash of the gate.
        items = body.get(key) or []
        if not isinstance(items, list) or not all(isinstance(item, dict) for item in items):
            raise ValueError(f"gh api 返回的 {key} 不是对象列表")
        return items

    def fetch(sha):
        runs = read(f"repos/{slug}/actions/workflows/{CI_WORKFLOW}/runs?head_sha={sha}&event=workflow_dispatch&per_page=100")
        found = []
        for run in listed(runs, "workflow_runs"):
            # The query already filters on both; a run of another commit or event is never evidence for `sha`.
            if run.get("head_sha") != sha or run.get("event") != "workflow_dispatch":
                continue
            item = {"status": run.get("status"), "conclusion": run.get("conclusion"), "runner": None}
            if item["status"] == "completed" and item["conclusion"] == "success":
                if run.get("id") is None:
                    raise ValueError("gh api 返回的运行缺少 id")
                jobs = listed(read(f"repos/{slug}/actions/runs/{run['id']}/jobs?per_page=100"), "jobs")
                kinds = {runner_kind(job.get("labels") if isinstance(job.get("labels"), list) else None) for job in jobs}
                item["runner"] = kinds.pop() if len(kinds) == 1 else None
            found.append(item)
        return found
    return fetch


def runs_result(runs):
    """(state, runner) of the ci.yml runs of one revision: a completed successful run wins, else the newest
    run's conclusion (or its status while it is not completed); (None, None) without a run."""
    runs = [item for item in runs if isinstance(item, dict)]
    for item in runs:
        if item.get("status") == "completed" and item.get("conclusion") == "success":
            return "success", item.get("runner")
    if not runs:
        return None, None
    newest = runs[0]
    return (newest.get("conclusion") if newest.get("status") == "completed" else newest.get("status")) or None, None


def read_table(path, variable):
    """The JSON object a RELEASE_GATE_*_FILE names, or (None, the error)."""
    try:
        table = json.loads(Path(path).read_text(encoding="utf-8"))
        if not isinstance(table, dict):
            raise ValueError("not a JSON object")
    except (OSError, ValueError) as error:
        return None, f"{variable} 不可读：{error}"
    return table, None


def lookup(table, sha, default):
    return next((value for key, value in table.items() if len(key) >= 8 and sha.startswith(key)), default)


def ci_path(runner):
    return {"self-hosted": PATH_SELF_HOSTED, "github-hosted": PATH_HOSTED}.get(runner, PATH_UNKNOWN)


def ci_states(shas, env, fetch=None, runs_fetch=None):
    """{full sha: {"state", "error", "path"}} of the CI result of each revision (read once): the commit status
    host-ci/gates (the dev-test host CI) and the manual ci.yml runs (#957 fallback chain). "path" names the path that
    succeeded (the preferred one when several did, see PATH_ORDER), None when none did; "source" names what a failed
    or missing state was read from. The files named by RELEASE_GATE_STATUS_FILE and RELEASE_GATE_RUNS_FILE replace gh;
    with only the status file the runs are not read, with only the runs file the status is not read; without them and
    without gh every revision gets an error."""
    shas = list(dict.fromkeys(shas))
    status_path, runs_path = env.get(STATUS_FILE_VARIABLE), env.get(RUNS_FILE_VARIABLE)
    status_table = runs_table = None
    errors = {}
    if status_path:
        # Like the runs file below: an unreadable file is a read failure of its path only, so a success on the other
        # path still counts and the failure is reported when it does not.
        status_table, problem = read_table(status_path, STATUS_FILE_VARIABLE)
        if problem:
            errors["status"] = problem
    if runs_path:
        runs_table, problem = read_table(runs_path, RUNS_FILE_VARIABLE)
        if problem:
            errors["runs"] = problem
    offline = bool(status_path or runs_path)
    if not offline and fetch is None and runs_fetch is None and shutil.which("gh") is None:
        return {sha: {"state": None, "path": None, "source": CI_CONTEXT,
                      "error": f"gh 不可用，读不到 {CI_CONTEXT} 或 {CI_WORKFLOW} 运行（可用 {STATUS_FILE_VARIABLE} 注入）"}
                for sha in shas}
    results = {}
    for sha in shas:
        status = runs = None
        failures, unread = [], []
        if status_table is not None:
            status = file_status_state(lookup(status_table, sha, None))
        elif status_path:
            failures.append(errors["status"])
        elif fetch is not None and not runs_path:
            try:
                status = fetch(sha)
            except (UsageError, OSError, ValueError, subprocess.TimeoutExpired) as error:
                failures.append(str(error))
        else:
            unread.append(CI_CONTEXT)
        if runs_table is not None:
            runs = lookup(runs_table, sha, [])
            runs = runs if isinstance(runs, list) else [runs]
        elif runs_path:
            failures.append(errors["runs"])
        elif runs_fetch is not None and not status_path:
            try:
                runs = runs_fetch(sha)
            except (UsageError, OSError, ValueError, subprocess.TimeoutExpired) as error:
                failures.append(str(error))
        else:
            unread.append(f"{CI_WORKFLOW} 运行")
        run_state, runner = runs_result(runs or [])
        paths = []
        if status == "success":
            paths.append(PATH_HOST)
        if run_state == "success":
            paths.append(ci_path(runner))
        if paths:
            results[sha] = {"state": "success", "error": None, "source": CI_CONTEXT,
                            "path": min(paths, key=PATH_ORDER.index)}
            continue
        state, source = (status, CI_CONTEXT) if status else (run_state, f"{CI_WORKFLOW} 手动运行")
        # A path that could not be read may hold the success, so its read failure is reported even when the other
        # path has a non-success state (the row still fails, with the real reason).
        results[sha] = {"state": state, "path": None, "source": source if state else CI_CONTEXT,
                        "error": "；".join(failures) if failures else None, "unread": unread}
    return results


def gh_comments(repo):
    """A fetch(number) for issue_records over gh api: the bodies of an Issue (first) and its comments."""
    try:
        slug = repository_slug(git(repo, "remote", "get-url", "origin"))
    except UsageError as error:
        problem = str(error)

        def unavailable(number):
            raise UsageError(problem)
        return unavailable

    def read(endpoint, jq):
        result = subprocess.run(["gh", "api", "--paginate", endpoint, "--jq", jq],
                                capture_output=True, check=False, timeout=60)
        if result.returncode:
            raise UsageError("gh api 失败：" + result.stderr.decode("utf-8", "replace").strip()[:200])
        return [json.loads(line) for line in result.stdout.decode("utf-8").splitlines() if line.strip()]

    def fetch(number):
        body = read(f"repos/{slug}/issues/{number}", ".body | @json")
        return body + read(f"repos/{slug}/issues/{number}/comments?per_page=100", ".[].body | @json")
    return fetch


def record_kinds(bodies):
    """Which stage-1 records (ISSUE_RECORDS) the bodies of an Issue and its comments mention: the keyword
    anywhere in any body (#877), no first-line format."""
    found = set()
    for body in bodies:
        if not isinstance(body, str):
            continue
        found.update(kind for kind, keyword in ISSUE_RECORDS if keyword in body)
    return found


def issue_records(numbers, env, fetch=None):
    """#738, #877: {number: {"missing": [ISSUE_RECORD_MISSING] or [], "error"}} for the changed Issues; each
    Issue is read once. The file named by RELEASE_GATE_COMMENTS_FILE (a JSON object mapping an Issue number
    to the bodies of the Issue and its comments) replaces gh; an Issue it does not name has no bodies."""
    numbers = sorted(set(numbers))
    path = env.get(COMMENTS_FILE_VARIABLE)
    if path:
        try:
            table = json.loads(Path(path).read_text(encoding="utf-8"))
            if not isinstance(table, dict):
                raise ValueError("not a JSON object")
        except (OSError, ValueError) as error:
            return {n: {"missing": [], "error": f"{COMMENTS_FILE_VARIABLE} 不可读：{error}"} for n in numbers}
        fetch = lambda number: table.get(str(number), [])  # noqa: E731
    elif fetch is None:
        return {n: {"missing": [], "error": f"gh 不可用，读不到 Issue 正文或评论（可用 {COMMENTS_FILE_VARIABLE} 注入）"}
                for n in numbers}
    records = {}
    for number in numbers:
        try:
            bodies = fetch(number)
            if not isinstance(bodies, list):
                raise ValueError("comments are not a list")
        except (UsageError, OSError, ValueError, subprocess.TimeoutExpired) as error:
            records[number] = {"missing": [], "error": str(error)}
            continue
        records[number] = {"missing": [] if record_kinds(bodies) else [ISSUE_RECORD_MISSING], "error": None}
    return records


def gh_codex(repo):
    """(review fetch, pulls fetch) over gh api: a fetch(number) giving a pull request's head SHA and comments, and a
    fetch(sha) giving the merged pull requests a commit belongs to; an origin gh cannot read makes both fail."""
    try:
        slug = repository_slug(git(repo, "remote", "get-url", "origin"))
    except UsageError as error:
        problem = str(error)

        def unavailable(_):
            raise UsageError(problem)
        return unavailable, unavailable

    def read(endpoint, jq):
        result = subprocess.run(["gh", "api", "--paginate", endpoint, "--jq", jq],
                                capture_output=True, check=False, timeout=60)
        if result.returncode:
            raise UsageError("gh api 失败：" + result.stderr.decode("utf-8", "replace").strip()[:200])
        return [json.loads(line) for line in result.stdout.decode("utf-8").splitlines() if line.strip()]

    def review(number):
        head = read(f"repos/{slug}/pulls/{number}", ".head.sha | @json")
        comments = read(f"repos/{slug}/issues/{number}/comments?per_page=100",
                        ".[] | {author: .user.login, body: .body, updated_at: .updated_at} | @json")
        return {"head": head[0] if head else None, "comments": comments}

    def pulls(sha):
        return read(f"repos/{slug}/commits/{sha}/pulls?per_page=100", ".[] | select(.merged_at != null) | .number | @json")
    return review, pulls


def first_parent_commits(repo, base_revision, head):
    """The commits on the first-parent line of base..head: what reached main, one per merged pull request or push."""
    return git(repo, "rev-list", "--first-parent", f"{base_revision}..{head}").split()


def merge_side_parents(repo, base_revision, head):
    """#921: {merge commit: [its second and later parents]} for the merge commits on the first-parent line of
    base..head. Their pull request may be marked merged on the side branch's tip only."""
    side = {}
    for line in git(repo, "rev-list", "--first-parent", "--parents", f"{base_revision}..{head}").splitlines():
        commit, *parents = line.split()
        if len(parents) > 1:
            side[commit] = parents[1:]
    return side


def codex_table(env):
    """(table, error) of the file named by RELEASE_GATE_CODEX_FILE (a JSON object with "pulls": {commit SHA or prefix
    of 8+ characters: [pull request numbers]} and "prs": {number: {"head", "comments": [{author, body,
    updated_at}]}}), or (None, None) when the variable is not set."""
    path = env.get(CODEX_FILE_VARIABLE)
    if not path:
        return None, None
    try:
        table = json.loads(Path(path).read_text(encoding="utf-8"))
        if not isinstance(table, dict):
            raise ValueError("not a JSON object")
    except (OSError, ValueError) as error:
        return None, f"{CODEX_FILE_VARIABLE} 不可读：{error}"
    return table, None


def codex_pull_numbers(shas, merge_prs, env, fetch=None, side_parents=None):
    """(sorted pull request numbers, error or None): the PRs named by "Merge pull request #N" subjects (merge_prs)
    plus the merged PRs each first-parent commit belongs to. The file named by RELEASE_GATE_CODEX_FILE replaces gh;
    a lookup that fails or cannot run is an error (the gate cannot say which PRs the release holds).
    #921: a merge commit (side_parents: commit -> its second and later parents) that no merged PR owns is looked up
    through its side parents; when those name none either, the merge is an error, not a direct push (a local merge
    or a closed PR would otherwise skip the Codex check)."""
    numbers = set(merge_prs)
    side_parents = side_parents or {}
    unowned = []
    table, error = codex_table(env)
    if error:
        return sorted(numbers), error
    if table is not None:
        pulls = table.get("pulls") if isinstance(table.get("pulls"), dict) else {}
        unlisted, invalid = [], []

        def answer(sha):
            """The PR numbers the file lists for sha, or None (and a problem noted) when it does not answer."""
            found = [listed for key, listed in pulls.items() if len(key) >= 8 and sha.startswith(key)]
            if not found:
                unlisted.append(sha[:8])
                return None
            # A value that is not a list of PR numbers (917, "917", null) does not answer either, even when another
            # key for the same commit does: it would drop the PR.
            if any(not isinstance(listed, list) or any(type(n) is not int for n in listed) for listed in found):
                invalid.append(sha[:8])
                return None
            return {n for listed in found for n in listed}

        for sha in shas:
            owned = answer(sha)
            if owned == set() and sha in side_parents:
                answers = [answer(parent) for parent in side_parents[sha]]
                owned = None if None in answers else set().union(*answers)
                if owned == set():
                    unowned.append(sha)
            numbers.update(owned or ())
        if unlisted or invalid or unowned:
            # Like a failing gh lookup: a commit the file does not answer for is unknown, not "no PR".
            problems = []
            if unlisted:
                problems.append(f"没有列出提交 {'、'.join(unlisted)} 的 PR")
            if invalid:
                problems.append(f"提交 {'、'.join(invalid)} 的 PR 列表不是整数数组")
            if unowned:
                problems.append(unowned_message(unowned))
            return sorted(numbers), (f"{CODEX_FILE_VARIABLE} " + "；".join(problems)
                                     + "（PR 号写整数，直接推送写 []；合并提交须列出它或它的第二父提交所属的 PR）")
        return sorted(numbers), None
    if shas and fetch is None:
        return sorted(numbers), f"gh 不可用，读不到合并的 PR（可用 {CODEX_FILE_VARIABLE} 注入）"

    def lookup(sha):
        listed = list(fetch(sha))
        if any(type(n) is not int for n in listed):
            raise ValueError(f"提交 {sha[:8]} 的 PR 列表含非整数项")
        return listed

    for sha in shas:
        try:
            listed = lookup(sha)
            if not listed and sha in side_parents:
                for parent in side_parents[sha]:
                    listed += lookup(parent)
                if not listed:
                    unowned.append(sha)
            numbers.update(listed)
        except (UsageError, OSError, ValueError, TypeError, subprocess.TimeoutExpired) as problem:
            return sorted(numbers), str(problem)
    if unowned:
        return sorted(numbers), unowned_message(unowned)
    return sorted(numbers), None


def unowned_message(shas):
    return (f"合并提交 {'、'.join(sha[:8] for sha in shas)} 及其第二父提交都不属于任何已合并的 PR"
            "（本地合入或 PR 没有标为已合并）；不当作直接推送，Codex 审核无从核对")


def codex_state(comments):
    """The code_review state of the last Codex review marker among comments ({author, body, updated_at}); only
    Codex's own accounts count, the latest edit or comment wins, and a marker without a code_review object is none."""
    found = []
    for index, comment in enumerate(comments if isinstance(comments, list) else []):
        if not isinstance(comment, dict) or comment.get("author") not in CODEX_AUTHORS:
            continue
        body = comment.get("body")
        match = CODEX_MARKER.search(body) if isinstance(body, str) else None
        if not match:
            continue
        try:
            state = json.loads(match[1]).get("code_review")
        except (ValueError, AttributeError):
            continue
        if isinstance(state, dict):
            updated = comment.get("updated_at")
            found.append((updated if isinstance(updated, str) else "", index, state))
    return max(found, key=lambda item: item[:2])[2] if found else None


def codex_reviews(numbers, env, fetch=None):
    """#738: {number: {"head", "state", "error"}} for the pull requests of the range; each is read once. The file
    named by RELEASE_GATE_CODEX_FILE replaces gh; a PR it does not name has no comments and no head."""
    numbers = sorted(set(numbers))
    table, error = codex_table(env)
    if error:
        return {n: {"head": None, "state": None, "error": error} for n in numbers}
    if table is not None:
        prs = table.get("prs") if isinstance(table.get("prs"), dict) else {}
        fetch = lambda number: prs.get(str(number)) or {"head": None, "comments": []}  # noqa: E731
    elif fetch is None:
        return {n: {"head": None, "state": None,
                    "error": f"gh 不可用，读不到 PR 评论（可用 {CODEX_FILE_VARIABLE} 注入）"} for n in numbers}
    reviews = {}
    for number in numbers:
        try:
            read = fetch(number)
            head = read.get("head")
            reviews[number] = {"head": head if isinstance(head, str) else None,
                               "state": codex_state(read.get("comments")), "error": None}
        except (UsageError, OSError, ValueError, AttributeError, subprocess.TimeoutExpired) as problem:
            reviews[number] = {"head": None, "state": None, "error": str(problem)}
    return reviews


def codex_ledger(entries):
    """#1111: ({pull request number: row}, problems) of the "Codex 审核已确认的 PR" rows. A row needs a "#N" PR number,
    8 lowercase hex characters, a conclusion of CODEX_CONCLUSIONS, evidence and the user's consent date; a bad row
    is a problem (it never lets anything through) and so is a second row for the same PR. Only the row number, the
    PR number and fixed words are echoed, never the cells. Every row of a PR named twice is a problem, so neither
    row lets anything through; the Issue a 已转 Issue row names must not be the PR's own number."""
    valid, problems, seen = {}, [], {}
    # ASCII digits only: \d would also take full-width digits ("#８９４") and read them as PR 894.
    for entry in entries:
        number = re.fullmatch(r"#([0-9]+)", entry["pr"])
        if number:
            seen[int(number[1])] = seen.get(int(number[1]), 0) + 1
    for index, entry in enumerate(entries, 1):
        number = re.fullmatch(r"#([0-9]+)", entry["pr"])
        pr = int(number[1]) if number else None
        mine = []
        if not number:
            mine.append("PR 号格式不对（写 #N）")
        if not re.fullmatch(r"[0-9a-f]{8}", entry["sha"]):
            mine.append("审核 SHA 不是 8 位小写十六进制")
        if entry["conclusion"] not in CODEX_CONCLUSIONS:
            mine.append("结论不在「" + "、".join(CODEX_CONCLUSIONS) + "」之内")
        if not entry["evidence"]:
            mine.append("没有证据")
        elif entry["conclusion"] == CODEX_TRANSFERRED and not any(
                int(issue) != pr for issue in re.findall(r"#([0-9]+)", entry["evidence"])):
            mine.append(f"结论「{CODEX_TRANSFERRED}」的证据里没有 Issue 号（写 #N，不能是本 PR 号）")
        if not (entry["agreed"] and calendar_date(entry["agreed"])):
            mine.append("没有用户在聊天里明确同意的日期")
        if pr is not None and seen[pr] > 1:
            mine.append("同一个 PR 有多行")
        if mine:
            problems.append(f"确认台账第 {index} 行" + (f"（#{pr}）" if number else "") + "：" + "；".join(mine))
        else:
            valid[pr] = entry
    return valid, problems


def calendar_date(text):
    """Whether a YYYY-MM-DD string names a real calendar day (2026-13-45 does not)."""
    try:
        datetime.date.fromisoformat(text)
    except ValueError:
        return False
    return True


def codex_check(codex, ledger=None):
    """#738: the last Codex review of every pull request in the range must be completed, of the PR's current head,
    and have no unresolved finding. codex is {"prs": {number: review}, "error"} or None (not read). An unreadable
    list or PR, a missing marker and any other state fail; only fixed words and short SHAs are echoed.
    #1111: ledger (the parsed "Codex 审核已确认的 PR" rows) lets through a PR whose only problems are "not the
    current head" and "unresolved findings", when its row carries the marker's first 8 SHA characters and a
    conclusion that covers them (旧 head covers the first only); see codex_ledger."""
    if codex is None:
        return {"given": False, "prs": {}, "problems": [], "error": None, "confirmed": [], "unused": []}
    rows, problems = codex_ledger(ledger or [])
    if codex.get("error"):
        problems.append(f"读不到本次涉及的 PR（{codex['error']}）")
    prs, confirmed, used = {}, [], set()
    for number, review in sorted(codex["prs"].items()):
        state, head = review["state"], review["head"]
        mine = []  # (problem, the item a ledger row could let through or None)
        if review["error"]:
            mine.append((f"读不到 Codex 审核状态（{review['error']}）", None))
        elif state is None:
            mine.append(("没有 Codex 审核状态标记（codex-review-state），审核未完成", None))
        else:
            status, sha, unresolved = state.get("status"), state.get("commit_sha"), state.get("has_unresolved_findings")
            if status != "completed":
                mine.append((f"状态是 {safe(status)}，审核未完成" if status else "没有状态，审核未完成", None))
            if not sha:
                mine.append(("没有 commit_sha，无法对应 PR 当前 head", None))
            elif not (isinstance(sha, str) and FULL_SHA.fullmatch(sha)):
                mine.append(("commit_sha 不是 40 位小写十六进制，无法对应 PR 当前 head", None))
            elif not (isinstance(head, str) and FULL_SHA.fullmatch(head)):
                mine.append(("读不到 PR 当前 head", None))
            elif sha != head:
                mine.append((f"审核的是 {sha[:8]}，不是 PR 当前 head {head[:8]}", CODEX_STALE_HEAD))
            if unresolved is True:
                mine.append(("有未解决发现", CODEX_UNRESOLVED))
            elif unresolved is not False:
                mine.append(("未写明是否有未解决发现", CODEX_UNRESOLVED))
        row, note = rows.get(number), None
        if row and mine and all(item for _, item in mine):
            # Every problem is one a row can cover, so the marker has a valid 40-character commit_sha.
            items = {item for _, item in mine}
            if state["commit_sha"][:8] != row["sha"]:
                note = f"确认台账的 SHA {row['sha']} 与 Codex 标记的 {state['commit_sha'][:8]} 不符，不放行"
            elif CODEX_UNRESOLVED in items and row["conclusion"] == CODEX_STALE_HEAD:
                note = f"确认台账的结论「{CODEX_STALE_HEAD}」只放行旧 head，不放行未解决发现"
            else:
                used.add(number)
                confirmed.append({"pr": number, "sha": row["sha"], "conclusion": row["conclusion"],
                                  "items": [item for item in (CODEX_STALE_HEAD, CODEX_UNRESOLVED) if item in items]})
                mine = []
        texts = [text for text, _ in mine] + ([note] if note else [])
        prs[str(number)] = {"status": safe(state["status"]) if state and state.get("status") else None,
                            "problems": texts, "confirmed": number in used}
        problems.extend(f"#{number}：{text}" for text in texts)
    unused = [{"pr": number, "sha": row["sha"], "conclusion": row["conclusion"]}
              for number, row in sorted(rows.items()) if number not in used]
    return {"given": True, "prs": prs, "problems": problems, "error": codex.get("error"),
            "confirmed": confirmed, "unused": unused}


def read_at(repo, revision, path):
    """The file at a revision, or None when it does not exist there."""
    result = subprocess.run(["git", "-C", str(repo), "show", f"{revision}:{path}"], capture_output=True, check=False)
    return result.stdout.decode("utf-8") if result.returncode == 0 else None


EMPTY_TREE = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"


def names_between(repo, left, right):
    """Paths whose content differs between two revisions (renames off, so a move shows both paths)."""
    out = git(repo, "diff", "--no-renames", "--name-only", "-z", left, right)
    return {path for path in out.split("\0") if path}


def dropped_by_merge(repo, merge, first, second):
    """#875: files where the merge threw one parent's change away by taking the other parent's copy whole (a conflict
    resolved wholesale, `-X ours`, a checkout of one side). `git log --cc` lists nothing for them, because the result
    equals one parent. A change of parent X (against the merge base) is dropped when the result equals the other
    parent Y there and X differs from Y. A file where the merge equals what git merges by itself (`git merge-tree`)
    dropped nothing: Y already held X's change (a cherry-pick, a branch that merged the same work first, criss-cross
    merge bases), so it is not attributed. A file git's own merge conflicts on is never excused: its tree then holds
    a placeholder (the first parent's copy of a binary or modify/delete conflict), not a merge. When git cannot merge
    by itself (an old git, unrelated histories, an object store it may not write to: `merge-tree --write-tree` stores
    its result objects) every candidate is kept."""
    code, out, _ = run_git(repo, "merge-base", first, second)
    base = out.strip() if code == 0 and out.strip() else EMPTY_TREE
    changed_first, changed_second = names_between(repo, base, first), names_between(repo, base, second)
    differs_first, differs_second = names_between(repo, first, merge), names_between(repo, second, merge)
    candidates = (changed_second & differs_second - differs_first) | (changed_first & differs_first - differs_second)
    if candidates:
        code, out, _ = run_git(repo, "merge-tree", "--write-tree", "--no-messages", "--name-only", "-z", first, second)
        fields = out.split("\0") if code in (0, 1) else []
        automatic = fields[0].strip() if fields else ""
        if automatic:
            conflicted = {path for path in fields[1:] if path}
            candidates &= names_between(repo, automatic, merge) | conflicted
    return sorted(candidates)


def collect(repo, base, head):
    """Everything the checks need from git, as plain data (see evaluate)."""
    base_revision, head_revision = resolve(repo, base), resolve(repo, head)
    try:
        git(repo, "merge-base", "--is-ancestor", base_revision, head_revision)
    except UsageError:
        raise UsageError(f"{base} is not an ancestor of {head}") from None
    # --cc: a merge commit lists only the files it changed itself (conflict resolutions), not what it brought in.
    log = git(repo, "log", "--no-renames", "--name-only", "--cc", "--format=%x1e%H%x1f%P%x1f%B%x1f",
              f"{base_revision}..{head_revision}")
    commits = []
    for chunk in log.split("\x1e")[1:]:
        sha, parents, body, files = chunk.split("\x1f", 3)
        commit = {"sha": sha, "parents": parents.split(), "message": body.strip(),
                  "files": [line for line in files.splitlines() if line.strip()]}
        if len(commit["parents"]) == 2 and trailer_issues(commit["message"]):
            # A merge that answers for Issues also answers for the changes it dropped (#875).
            commit["files"] = sorted(set(commit["files"]) | set(dropped_by_merge(repo, sha, *commit["parents"])))
        commits.append(commit)
    pr_commits = {}
    for commit in commits:
        number = pr_number(commit["message"])
        if number is not None and len(commit["parents"]) == 2:
            first, second = commit["parents"]
            pr_commits[number] = git(repo, "rev-list", f"{first}..{second}").split()
    files = git(repo, "diff", "--no-renames", "--name-only", base_revision, head_revision).split()
    # #1151: the migration changes, one {"status", "path"} per file (--no-renames: a move is a delete plus an add).
    migrations = []
    for line in git(repo, "diff", "--no-renames", "--name-status", base_revision, head_revision, "--",
                    MIGRATIONS_PATH).splitlines():
        status, _, path = line.partition("\t")
        if path:
            migrations.append({"status": status, "path": path})
    return {"base": base, "base_revision": base_revision, "head": head_revision, "commits": commits,
            "pr_commits": pr_commits, "files": files, "migrations": migrations}


# ---------------------------------------------------------------- pure parsing

def pr_number(message):
    match = re.match(r"Merge pull request #(\d+) ", message)
    return int(match[1]) if match else None


def trailer_issues(message):
    issues = set()
    for line in re.findall(r"(?mi)^Issues?:\s*(.+)$", message):
        issues.update(int(number) for number in re.findall(r"#(\d+)", line))
    return issues


def clean(cell):
    cell = cell.strip()
    for mark in ("**", "`"):
        if len(cell) >= 2 * len(mark) and cell.startswith(mark) and cell.endswith(mark):
            cell = cell[len(mark):-len(mark)].strip()
    return cell


def split_row(line):
    line = line.strip()
    if line.startswith("|"):
        line = line[1:]
    if line.endswith("|") and not line.endswith("\\|"):
        line = line[:-1]
    return [cell.replace("\\|", "|").strip() for cell in re.split(r"(?<!\\)\|", line)]


def sections(text):
    """[(heading, level, lines)] with the text before the first heading under heading ""."""
    result = [("", 0, [])]
    fence = False
    for line in text.splitlines():
        if line.lstrip().startswith("```"):
            fence = not fence
        heading = None if fence else re.match(r"(#{1,6})\s+(.*?)\s*#*\s*$", line)
        if heading:
            result.append((heading[2], len(heading[1]), []))
        else:
            result[-1][2].append(line)
    return result


def tables(lines):
    """Markdown tables in a list of lines: [(header, [row dict])]."""
    found, index = [], 0
    while index + 1 < len(lines):
        if lines[index].strip().startswith("|") and re.fullmatch(r"\s*\|?[\s:|-]+\|?\s*", lines[index + 1]) \
                and "-" in lines[index + 1]:
            header = [clean(cell) for cell in split_row(lines[index])]
            rows, index = [], index + 2
            while index < len(lines) and lines[index].strip().startswith("|"):
                cells = split_row(lines[index])
                rows.append({name: (cells[position] if position < len(cells) else "")
                             for position, name in enumerate(header)})
                index += 1
            found.append((header, rows))
        else:
            index += 1
    return found


def section_lines(text, title):
    """Lines of the first section whose heading contains title, including its subsections."""
    parts = sections(text)
    for position, (heading, level, lines) in enumerate(parts):
        if title in heading:
            collected = list(lines)
            for _, deeper, more in parts[position + 1:]:
                if deeper <= level:
                    break
                collected.extend(more)
            return collected
    return None


def empty(cell):
    return clean(cell) in EMPTY


def parse_matrix(text):
    # The main section is split into one table per area, all with the same header; read every one.
    main = [found for header, found in tables(section_lines(text, MAIN_SECTION) or [])
            if all(column in header for column in MAIN_KEY_COLUMNS)]
    rows = []
    for row in (row for found in main for row in found):
        last = re.fullmatch(r"([0-9a-f]{8})\s+(" + DATE + r")", clean(row["最后验证"]))
        evidence = row.get("证据", "")
        # "来源 Issue" may separate numbers with "," or "、"; every #N counts.
        rows.append({"id": clean(row["ID"]), "issues": sorted({int(n) for n in re.findall(r"#(\d+)", row["来源 Issue"])}),
                     "state": clean(row["状态"]), "last": (last[1], last[2]) if last else None,
                     "last_raw": clean(row["最后验证"]), "evidence": "" if empty(evidence) else clean(evidence),
                     "layer": clean(row.get("验证层", "")), "command": row.get("命令或脚本", "").strip(),
                     "note": row.get("备注", "")})
    diff_lines = section_lines(text, DIFF_SECTION)
    diff_rows, markers = [], []
    if diff_lines is not None:
        markers = [(match[1], match[2]) for match in NO_NEW_DIFF.finditer("\n".join(diff_lines))]
        table = next((rows for header, rows in tables(diff_lines) if all(c in header for c in DIFF_COLUMNS)), [])
        diff_rows = [{"difference": clean(row["差异"]), "state": clean(row["状态"]), "note": clean(row["备注"])}
                     for row in table if not NO_NEW_DIFF.search(row["差异"])]
    coverage_lines = section_lines(text, COVERAGE_SECTION)
    coverage_list = None
    if coverage_lines is not None:
        table = next((rows for header, rows in tables(coverage_lines) if all(c in header for c in COVERAGE_COLUMNS)), [])
        coverage_list = [{"area": clean(row["覆盖面"]).replace("(", "（").replace(")", "）"),
                          "ids": [clean(part) for part in re.split(r"[、,，]", row["行"]) if not empty(part)]}
                         for row in table]
    return {"main_found": bool(main), "rows": rows, "diff_section": diff_lines is not None,
            "diff_rows": diff_rows, "no_new_diff": markers, "coverage_list": coverage_list}


def parse_rules(text):
    exemptions = []
    lines = section_lines(text, EXEMPTION_SECTION) or []
    table = next((rows for header, rows in tables(lines) if all(c in header for c in EXEMPTION_COLUMNS)), [])
    for row in table:
        issues = re.findall(r"#(\d+)", row["Issue"])
        agreed = re.fullmatch(DATE, clean(row["用户同意日期"]))
        exemptions.append({"issue": int(issues[0]) if len(issues) == 1 else None, "raw": clean(row["Issue"]),
                           "reason": "" if empty(row["理由"]) else clean(row["理由"]),
                           "agreed": agreed[0] if agreed else None})
    known_lines = section_lines(text, KNOWN_SECTION) or []
    known_table = next((rows for header, rows in tables(known_lines) if all(c in header for c in KNOWN_COLUMNS)), [])
    known = []
    for row in known_table:
        agreed = re.fullmatch(DATE, clean(row["用户同意日期"]))
        known.append({"sha": clean(row["完整 SHA"]), "reason": "" if empty(row["原因"]) else clean(row["原因"]),
                      "agreed": agreed[0] if agreed else None})
    confirm_lines = section_lines(text, CODEX_CONFIRM_SECTION) or []
    confirm_table = next((rows for header, rows in tables(confirm_lines)
                          if all(c in header for c in CODEX_CONFIRM_COLUMNS)), [])
    codex_confirmed = []
    for row in confirm_table:
        agreed = re.fullmatch(DATE, clean(row["用户同意日期"]))
        codex_confirmed.append({"pr": clean(row["PR 号"]), "sha": clean(row["审核 SHA 前 8 位"]),
                                "conclusion": clean(row["结论"]),
                                "evidence": "" if empty(row["证据"]) else clean(row["证据"]),
                                "agreed": agreed[0] if agreed else None})
    changelog = section_lines(text, CHANGELOG_SECTION) or []
    entries = next((rows for header, rows in tables(changelog)), [])
    return {"exemptions": exemptions, "known_untracked": known, "codex_confirmed": codex_confirmed,
            "rules_version": len(entries)}


# ---------------------------------------------------------------- pure decisions

def untracked_commits(changes):
    """The non-merge commits of the range that carry no `Issue: #N` line."""
    return [commit for commit in changes["commits"]
            if len(commit["parents"]) <= 1 and not trailer_issues(commit["message"])]


def known_untracked(changes, entries):
    """The known-untracked table against the range: used (listed, valid, a real untracked commit of the range),
    unused (valid but no such untracked commit in the range: it lets nothing through) and invalid (bad entry)."""
    by_sha = {commit["sha"]: commit for commit in untracked_commits(changes)}
    result = {"used": [], "unused": [], "invalid": []}
    for entry in entries:
        problems = []
        if not FULL_SHA.fullmatch(entry["sha"]):
            problems.append("不是 40 位完整小写 SHA（只认完整 SHA，不认前缀）")
        if not entry["reason"]:
            problems.append("没有原因")
        if not entry["agreed"]:
            problems.append("没有用户在聊天里明确同意的日期")
        shown = entry["sha"][:40] or "<空>"
        if problems:
            result["invalid"].append({"sha": shown, "problems": problems})
        elif entry["sha"] in by_sha:
            # A listed commit belongs to no change point, so no regression row covers its files: name the
            # runtime files it changed so the pass stays checkable.
            commit = by_sha[entry["sha"]]
            result["used"].append({"sha": entry["sha"], "subject": commit["message"].splitlines()[0],
                                   "reason": entry["reason"], "agreed": entry["agreed"],
                                   "runtime": runtime_files(commit.get("files") or [])})
        else:
            result["unused"].append({"sha": entry["sha"]})
    return result


def change_points(changes, known=()):
    """Issues (and Issue-less pull requests) changed in the range, with where they came from.
    known: full SHAs of commits listed in the known-untracked table; they are not returned as untracked."""
    by_sha = {commit["sha"]: commit for commit in changes["commits"]}
    points, prs, untracked = {}, {}, []

    def point(number, kind="issue"):
        return points.setdefault(number, {"kind": kind, "commits": [], "prs": [], "files": set(), "pr_files": set()})

    for commit in changes["commits"]:
        if len(commit["parents"]) > 1:
            # #875: what a merge commit changed itself (conflict resolution, generated files) belongs to the Issues
            # its `Issue:` lines name; a clean merge has no files and makes no change point.
            if commit["files"]:
                for number in trailer_issues(commit["message"]):
                    entry = point(number)
                    entry["commits"].append(commit["sha"][:8])
                    entry["files"].update(commit["files"])
            continue
        issues = trailer_issues(commit["message"])
        if not issues and commit["sha"] not in known:
            untracked.append(commit)
        for number in issues:
            entry = point(number)
            entry["commits"].append(commit["sha"][:8])
            entry["files"].update(commit["files"])
    for commit in changes["commits"]:
        number = pr_number(commit["message"])
        if number is None:
            continue
        linked = set(int(n) for n in re.findall(r"(?i)\b(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)\s+#(\d+)",
                                                  commit["message"]))
        for sha in changes["pr_commits"].get(number, []):
            if sha in by_sha and len(by_sha[sha]["parents"]) < 2:
                linked.update(trailer_issues(by_sha[sha]["message"]))
        prs[number] = sorted(linked)
        if not linked:
            point(number, "pr")["commits"].append(commit["sha"][:8])
        pr_files = {path for sha in changes["pr_commits"].get(number, []) if sha in by_sha
                    for path in by_sha[sha]["files"]}
        for issue in linked:
            entry = point(issue)
            entry["pr_files"].update(pr_files)
            if number not in entry["prs"]:
                entry["prs"].append(number)
    return points, prs, untracked


def changed_areas(files):
    return [name for name, prefix in FAKE_AREAS if any(path.startswith(prefix) for path in files)]


def fake_area_files(files):
    """The files among files that sit in a fake area (FAKE_AREAS). The fake upstream is not a runtime file
    (runtime_files), so the "无新增差异" line cannot be judged on the runtime files alone (#1227)."""
    return sorted(path for path in files if path.startswith(tuple(prefix for _, prefix in FAKE_AREAS)))


def is_instruction_file(path):
    """Files that only steer agents and git, and never enter the image: AGENTS.md at any depth and .gitignore."""
    return path.rsplit("/", 1)[-1] in INSTRUCTION_FILES


def is_test_file(path):
    """A Go or frontend test: it never enters the product. Fixtures and testdata do not count (some are embedded)."""
    name = path.rsplit("/", 1)[-1]
    return name.endswith("_test.go") or (path.startswith("src/") and re.search(r"\.test\.tsx?$", name) is not None)


def runtime_files(files):
    """The runtime files among files: the rule of the exemption list and of row staleness (#718)."""
    return sorted(path for path in files
                  if path.startswith(RUNTIME_DOCS_PREFIX)
                  or not path.startswith(NON_RUNTIME_PREFIXES + FAKE_PROGRAM_PREFIXES)
                  and not (path.endswith(".md") and "/" not in path)
                  and not is_instruction_file(path))


# The maintainer, 2027-01-01 for v1.10.4 and 2027-01-02 for v1.10.6, each for that version only: these real-chat
# samples stand for the later revision too, so product changes between the two do not make them stale. Any product
# change after it does.
KEPT_SAMPLES = {("R-699d", "47157cf2"): "e8d0733e", ("R-709-4", "47157cf2"): "e8d0733e",
                ("R-699d", "e6ace009"): "6567b797", ("R-709-4", "e6ace009"): "6567b797"}


def effective_revision(row):
    """The revision a row's result counts from: its own "最后验证", or the later one it was agreed to stand for."""
    return KEPT_SAMPLES.get((row["id"], row["last"][0]), row["last"][0])


def revision_refs(matrix, head):
    """The 8-character revisions the main rows and the "无新增差异" lines (#1227) name other than the candidate itself."""
    named = {effective_revision(row) for row in matrix["rows"] if row["last"]}
    named |= {row["last"][0] for row in matrix["rows"] if row["last"]} | {revision for revision, _ in matrix["no_new_diff"]}
    return sorted(named - {head[:8]})


def post_promotion(row):
    return row["layer"].lower().startswith(POST_PROMOTION_LAYER)


def evidence_items(evidence):
    """The items of an evidence cell (#1151, #1167): split at the list punctuation and "/"; a piece with spaces is split
    further only when every word of it is CI or an ASCII word with a digit (E28, #875, 9e2c242b), so "CI E28" is two items
    while "候选的 CI 结果" and "the CI result" stay one item each. Each word loses the "`" and "*" marks at its ends, so
    "`CI` E28", "**CI** E28" and "`CI` `E28`" cite CI as "`CI`、E28" does; "CI/CD" is not split."""
    items = []
    for part in EVIDENCE_SEPARATORS.split(evidence):
        part = clean(part)
        # Per word, not clean(): clean() of the whole part already took the outer marks of "`CI` `E28`", leaving
        # "CI`" and "`E28", which clean() would not strip again.
        words = [word.strip("`*") for word in part.split()]
        if len(words) > 1 and all(word == CI_EVIDENCE or (word.isascii() and any(c.isdigit() for c in word)) for word in words):
            items.extend(words)
        else:
            items.append(part)
    return items


def post_release(row):
    return POST_RELEASE_ID.fullmatch(row["id"]) is not None


def cites_ci(row):
    """A unit row whose evidence has CI as an item (#1151): "CI", "CI、E28", "CI / E28" and "CI E28" cite it, "候选的 CI 结果" does not."""
    return row["layer"] == UNIT_LAYER and CI_EVIDENCE in evidence_items(row["evidence"])


def cites_only_ci(row):
    """A unit row whose whole evidence is CI (the rule before #1151). Only such a row takes the same-tree basis of #957:
    the other items of a combined evidence ("E28" of "CI、E28") were not run on a commit of the candidate's history."""
    return row["layer"] == UNIT_LAYER and row["evidence"] == CI_EVIDENCE


def ci_revisions(matrix, head, revisions):
    """Full SHAs whose host-ci/gates status the unit rows with "CI" evidence rely on."""
    found = []
    for row in matrix["rows"]:
        if row["state"] == "OBSOLETE" or not cites_ci(row) or not row["last"]:
            continue
        sha = head if row["last"][0] == head[:8] else (revisions.get(row["last"][0]) or {}).get("sha")
        if sha and sha not in found:
            found.append(sha)
    return found


def ci_basis(sha, head, revisions):
    """Why the host-ci/gates of `sha` counts for the candidate `head` (#957), or None when it does not: the candidate itself,
    the same tree, or an ancestor with no runtime file changed since (the rule of #718)."""
    if sha == head:
        return "候选本身"
    info = next((item for item in revisions.values() if item.get("sha") == sha), None)
    if not info or info.get("error") and not info.get("tree_same"):
        return None
    if info.get("tree_same"):
        return "同树"
    if info["ancestor"] and not info["runtime"]:
        return "祖先且无运行产物变化"
    return None


def ci_evidence(matrix, head, revisions, ci):
    """The receipt of the CI evidence (#957): per host-ci/gates revision the unit rows rely on, the candidate, the revision
    the CI ran on, its state and the basis on which it counts."""
    # Keyed by (sha, basis): the two kinds of row on one CI revision may count on different bases (#1159), so a
    # combined row is never listed under a same-tree basis that stale() refuses it; rows on one basis share an entry.
    def basis(sha, exact):
        found = ci_basis(sha, head, revisions)
        if found == "同树" and not exact:
            # #1159: the same-tree basis is only for rows whose evidence is exactly CI (stale()); combined rows need the
            # candidate or an ancestor with no runtime change, so the receipt must not show a basis stale() rejects.
            info = next((item for item in revisions.values() if item.get("sha") == sha), None) or {}
            return "祖先且无运行产物变化" if info.get("ancestor") and not info.get("runtime") else None
        return found

    rows = {}
    for row in matrix["rows"]:
        if row["state"] == "OBSOLETE" or not cites_ci(row) or not row["last"]:
            continue
        sha = head if row["last"][0] == head[:8] else (revisions.get(row["last"][0]) or {}).get("sha")
        if sha:
            rows.setdefault((sha, basis(sha, cites_only_ci(row))), []).append(row["id"])
    return [{"candidate": head, "ci_sha": sha, "state": (ci.get(sha) or {}).get("state"),
             "path": (ci.get(sha) or {}).get("path"), "basis": found, "rows": ids}
            for (sha, found), ids in rows.items()]


def stale(row, head, revisions):
    """Why a row's "最后验证" does not count for the candidate, or None when it does (#718)."""
    revision, head8 = effective_revision(row), head[:8]
    if revision == head8:
        return None
    info = revisions.get(revision)
    if not info or not info["sha"]:
        return (f"{row['id']} 最后验证于 {revision}，无法解析为本仓库的提交："
                f"{(info or {}).get('error') or '未核对'}")
    if info.get("tree_same") and cites_only_ci(row):
        # #957: CI evidence on a commit with the candidate's tree is CI evidence for the candidate. Only for a row whose
        # evidence is exactly CI (#1159): a combined "CI、E28" row gets no same-tree basis, as before #1151.
        return None
    if info.get("error"):
        return f"{row['id']} 最后验证于 {revision}，无法核对与候选 {head8} 的差异：{info['error']}"
    if not info["ancestor"]:
        return f"{row['id']} 最后验证于 {revision}，不是候选 {head8} 的祖先"
    runtime = info["runtime"]
    if row["layer"] and UNIT_LAYER not in row["layer"]:
        # The maintainer, 2027-01-01: a change to tests alone keeps an acceptance result. Unit rows and CI evidence do not.
        runtime = [path for path in runtime if not is_test_file(path)]
    if runtime:
        return (f"{row['id']} 最后验证于 {revision}，此后到候选 {head8} 改了运行产物："
                + ", ".join(runtime[:5]) + (" 等" if len(runtime) > 5 else ""))
    return None


def no_new_diff_check(revision, date, head, revisions):
    """Whether a "无新增差异（核对于 <rev> <date>）" line counts for the candidate (#1227), with the basis or the reason.

    The matrix is read from the candidate, so the line cannot name the candidate's own SHA. It counts when it names the
    candidate, or an ancestor since which neither a runtime file (the rule of #718) nor a file of a fake area changed.
    The fake areas are checked apart from the runtime files: the fake upstream is not a runtime file, yet a change to
    it is exactly what this line vouches for. The same tree on another branch is not a basis here.
    """
    head8, subject = head[:8], f"「无新增差异」核对于 {revision}"
    check = {"revision": revision, "date": date, "valid": True, "basis": "候选本身", "problem": None}
    if revision == head8:
        return check
    info, problem = revisions.get(revision), None
    if not info or not info.get("sha"):
        problem = f"{subject}，无法解析为本仓库的提交：{(info or {}).get('error') or '未核对'}"
    elif info.get("error"):
        problem = f"{subject}，无法核对与候选 {head8} 的差异：{info['error']}"
    elif not info.get("ancestor"):
        problem = f"{subject}，不是候选 {head8} 的祖先"
    elif info.get("fake") is None:
        problem = f"{subject}，未核对此后到候选 {head8} 的 fake 上游、Provider 与 Catalog 变化"
    else:
        # Providers and the Catalog are runtime files too: name them once, under the fake areas.
        other = [path for path in info.get("runtime") or [] if path not in info["fake"]]
        changed = [f"改了{label}：" + ", ".join(files[:5]) + (" 等" if len(files) > 5 else "")
                   for label, files in ((" fake 上游、Provider 或 Catalog", info["fake"]), ("运行产物", other)) if files]
        if changed:
            problem = f"{subject}，此后到候选 {head8} " + "；".join(changed)
    if problem:
        return {**check, "valid": False, "basis": None, "problem": problem}
    return {**check, "basis": "祖先且此后无运行产物与 fake 范围变化"}


def ci_problem(row, head, revisions, ci):
    revision = row["last"][0]
    sha = head if revision == head[:8] else (revisions.get(revision) or {}).get("sha")
    if not sha:
        return None  # the revision problem is already reported
    status = ci.get(sha)
    prefix = f"{row['id']} 的证据是 CI，但 {revision} 的 CI 结果（{CI_CONTEXT} 或 {CI_WORKFLOW} 运行）"
    if status is None:
        return prefix + "未查询"
    if status["error"]:
        return prefix + "读取失败：" + status["error"]
    if status["state"] is None:
        unread = status.get("unread") or []
        return (f"{row['id']} 的证据是 CI，但 {revision} 没有 {CI_CONTEXT} 状态，"
                f"也没有 {CI_WORKFLOW} 手动运行的成功记录"
                + (f"（未读取：{'、'.join(unread)}）" if unread else ""))
    if status["state"] != "success":
        return (f"{row['id']} 的证据是 CI，但 {revision} 的 {status.get('source') or CI_CONTEXT} 是 "
                f"{status['state']}，不是 success")
    return None


def row_problems(row, phase, head, revisions, ci):
    """(problems, deferred) of one main row: state, a current "最后验证" and evidence (#707, #718)."""
    problems = []
    if row["state"] not in PASSING_STATES:
        problems.append(f"{row['id']} 状态是 {row['state'] or '空'}，不是 OK/MANUAL")
    if phase == "promote" and post_promotion(row):
        return problems, True  # verified on prod after the promotion
    if row["last"] is None:
        problems.append(f"{row['id']} 的「最后验证」不是「<revision 前 8 位> <日期>」：{row['last_raw'] or '空'}")
    else:
        problem = stale(row, head, revisions)
        if not problem and cites_ci(row):
            problem = ci_problem(row, head, revisions, ci)
        if problem:
            problems.append(problem)
    if not row["evidence"]:
        problems.append(f"{row['id']} 的「证据」为空")
    return problems, False


def coverage_areas(matrix, phase, head, revisions, ci):
    """The release coverage list (#738): every area has rows, and each row passes as a change point would.
    Returns (per-area summary, problems that are not tied to one row)."""
    if matrix["coverage_list"] is None:
        return [], [f"回归表缺少「{COVERAGE_SECTION}」一节（覆盖面：{'、'.join(COVERAGE_AREAS)}）"]
    general, by_area = [], {}
    for entry in matrix["coverage_list"]:
        if entry["area"] not in COVERAGE_AREAS:
            general.append(f"{COVERAGE_SECTION}里的覆盖面「{entry['area']}」不是 {'、'.join(COVERAGE_AREAS)}之一")
            continue
        by_area.setdefault(entry["area"], []).extend(rid for rid in entry["ids"]
                                                     if rid not in by_area.get(entry["area"], []))
    rows = {row["id"]: row for row in matrix["rows"]}
    summary = []
    for area in COVERAGE_AREAS:
        item = {"area": area, "rows": by_area.get(area, []), "passed": [], "deferred": [], "failed": []}
        if not item["rows"]:
            general.append(f"{COVERAGE_SECTION}缺少覆盖面「{area}」或它没有行")
        for rid in item["rows"]:
            row = rows.get(rid)
            problems, deferred = (([f"{rid} 不在主表"], False) if row is None
                                  else row_problems(row, phase, head, revisions, ci))
            if problems:
                item["failed"].append({"id": rid, "problems": problems})
            elif deferred:
                item["deferred"].append(rid)
            else:
                item["passed"].append(rid)
        summary.append(item)
    return summary, general


def migration_number(path):
    """The leading number of a migration file (0119 of 0119_chat.sql), or None."""
    match = re.match(r"(\d+)_", path.rsplit("/", 1)[-1])
    return match[1] if match else None


def drill_check(migrations, matrix, head=None, revisions=None):
    """#1151: whether the upgrade drill (R-705-10) must be run for real, decided from the migration directory diff
    and not from what a person wrote. Any change there (added, modified, deleted, moved) means yes; the row's note must
    then name every changed migration number, so a "no new migration" line copied from the previous release fails.
    With `head`, the row's "最后验证" must also count for the candidate (the rule of stale()), in both phases: a
    prod-readonly row is deferred by row_problems on "promote", and a modified migration whose number an older note
    already names would otherwise pass on a note copied from the previous release.
    `migrations` is None when the diff was not read (no check, drill_required false)."""
    if migrations is None:
        return {"read": False, "path": MIGRATIONS_PATH, "changes": [], "numbers": [], "drill_required": False,
                "problems": []}
    numbers = sorted({number for item in migrations for number in [migration_number(item["path"])] if number})
    result = {"read": True, "path": MIGRATIONS_PATH, "changes": migrations, "numbers": numbers,
              "drill_required": bool(migrations), "problems": []}
    if not migrations or matrix is None or not matrix["main_found"]:
        return result
    names = "、".join(f"{item['status']} {item['path'].rsplit('/', 1)[-1]}" for item in migrations)
    prefix = f"迁移目录相对基线有变化（{names}），升级演练行 {DRILL_ROW} 必须真跑演练、不能以 prod 激活代替"
    row = next((item for item in matrix["rows"] if item["id"] == DRILL_ROW and item["state"] != "OBSOLETE"), None)
    if row is None:
        result["problems"].append(f"{prefix}，但回归表主表没有 {DRILL_ROW} 行")
        return result
    # Bounded by anything but a letter or digit: "0121" inside a hex revision or image ID ("ab0121cd") names nothing.
    missing = [number for number in numbers
               if not re.search(rf"(?<![0-9A-Za-z]){number}(?![0-9A-Za-z])", row["note"])]
    if missing:
        result["problems"].append(f"{prefix}：{DRILL_ROW} 的备注没有点名本版变化的迁移 {'、'.join(missing)}"
                                  "（备注须写本版的演练结果，不沿用上一版的说法）")
    if head is not None:
        if row["last"] is None:
            result["problems"].append(f"{prefix}：{DRILL_ROW} 的「最后验证」不是「<revision 前 8 位> <日期>」："
                                      f"{row['last_raw'] or '空'}")
        else:
            problem = stale(row, head, revisions or {})
            if problem:
                result["problems"].append(f"{prefix}：{problem}")
    return result


def drill_checks(drill):
    """The gate Agent's item on the drill, on every version whose migration diff was read (#1423). With a migration
    change the script only checks that the note names the migrations and that the row's "最后验证" counts for the
    candidate, not that the note reports a real drill; without one it checks nothing, and row_problems defers this
    prod-readonly row on "promote", so the Agent has to compare the revision as well."""
    if not drill["read"]:
        return []
    if not drill["drill_required"]:
        return [f"{DRILL_ROW}：迁移目录没有变化，本版仍须真跑 upgrade-drill.py（#1423）：核对「最后验证」对候选有效"
                "（两个阶段都核对，脚本在 promote 阶段不核对这一行），备注写的是本版的演练结果并写明没有新迁移，"
                "不是 prod 激活代替，且演练的数据库副本来源已写明"]
    return [f"{DRILL_ROW}：迁移目录有变化（{'、'.join(item['path'].rsplit('/', 1)[-1] for item in drill['changes'])}），"
            "核对备注写的是本版真跑 upgrade-drill.py 的结果（迁移版本前后、检查项），不是 prod 激活代替，"
            "且演练的数据库副本来源已写明"]


def auto_exempt(point, matrix, number):
    """#877: an Issue exempts itself from the matrix rows when every file it changed (its own commits and those of
    its pull requests) is a non-runtime file and no valid row names it. A row is the maintainers' own claim, so an
    Issue that has one is still checked through it; a pull request without an Issue is never exempted."""
    files = point["files"] | point["pr_files"]
    if point["kind"] != "issue" or not files or runtime_files(files):
        return False
    if matrix is None or not matrix["main_found"]:
        return False  # whether a row names it cannot be told; the missing matrix fails the gate anyway
    return not any(number in row["issues"] and row["state"] != "OBSOLETE" for row in matrix["rows"])


def evaluate(changes, matrix_text, rules_text, matrix_source=MATRIX_PATH, phase="tag", revisions=None, ci=None):
    """The gate decision from plain data: changes (see collect), the matrix and rules texts or None,
    the phase, what inspect_revisions found for the rows' revisions and the CI states (ci_states)."""
    if phase not in PHASES:
        raise UsageError(f"phase must be one of {', '.join(PHASES)}")
    revisions, ci = revisions or {}, ci or {}
    head8 = changes["head"][:8]
    reasons = []
    rules = parse_rules(rules_text) if rules_text is not None else {"exemptions": [], "known_untracked": [],
                                                                    "codex_confirmed": [], "rules_version": 0}
    known = known_untracked(changes, rules["known_untracked"])
    for item in known["invalid"]:
        reasons.append(f"{KNOWN_SECTION}表：{item['sha']}：{'；'.join(item['problems'])}")
    points, prs, untracked = change_points(changes, {item["sha"] for item in known["used"]})
    for commit in untracked:
        reasons.append(f"提交 {commit['sha'][:8]} 没有 `Issue: #N` 引用：{commit['message'].splitlines()[0]}")
    matrix = parse_matrix(matrix_text) if matrix_text is not None else None
    if rules_text is None:
        reasons.append(f"门禁规则文档缺失：{RULES_PATH}")
    elif rules["rules_version"] < 1:
        reasons.append(f"{RULES_PATH} 的「{CHANGELOG_SECTION}」没有记录")
    if matrix is None:
        reasons.append(f"回归表缺失：{matrix_source}")
    elif not matrix["main_found"]:
        reasons.append(f"回归表没有主表（「{MAIN_SECTION}」一节下表头含 {'｜'.join(MAIN_KEY_COLUMNS)} 的表）")
    if MATRIX_PATH not in changes["files"]:
        reasons.append(f"回归表 {MATRIX_PATH} 在 {changes['base']}..{head8} 范围内没有被修改")

    exemptions = {"used": [], "unused": [], "invalid": [], "auto": []}
    valid = {}
    for entry in rules["exemptions"]:
        problems = []
        if entry["issue"] is None:
            problems.append("Issue 必须恰好写一个 #N")
        if not entry["reason"]:
            problems.append("没有理由")
        if not entry["agreed"]:
            problems.append("没有用户在聊天里明确同意的日期")
        if entry["issue"] in points and not problems:
            # #875: the same files as the automatic exemption reads, the Issue's own commits and its pull requests'.
            touched = runtime_files(points[entry["issue"]]["files"] | points[entry["issue"]]["pr_files"])
            if touched:
                problems.append("该 Issue 改了运行产物，不能豁免：" + ", ".join(touched[:5]))
        if problems:
            exemptions["invalid"].append({"issue": entry["raw"], "problems": problems})
        elif entry["issue"] in points:
            valid[entry["issue"]] = entry
            exemptions["used"].append({"issue": entry["issue"], "reason": entry["reason"], "agreed": entry["agreed"]})
        else:
            exemptions["unused"].append({"issue": entry["issue"]})

    coverage = []
    for number in sorted(points):
        if number in valid:
            coverage.append({"issue": number, "result": "exempt", "auto": False, "rows": [], "deferred": [],
                             "post_release": [], "problems": []})
            continue
        if auto_exempt(points[number], matrix, number):
            touched = sorted(points[number]["files"] | points[number]["pr_files"])
            exemptions["auto"].append({"issue": number, "files": len(touched)})
            coverage.append({"issue": number, "result": "exempt", "auto": True, "rows": [], "deferred": [],
                             "post_release": [], "problems": []})
            continue
        problems, ids, deferred, post_release_ids = [], [], [], []
        if matrix is None or not matrix["main_found"]:
            problems.append("回归表不可用，无法核对")
        else:
            rows = [row for row in matrix["rows"] if number in row["issues"] and row["state"] != "OBSOLETE"]
            ids = [row["id"] for row in rows]
            if not rows:
                problems.append("回归表主表没有「来源 Issue」含它的有效行")
            for row in rows:
                if post_release(row):
                    # #1151: a post-release check, only its state counts here (existence and OK/MANUAL).
                    post_release_ids.append(row["id"])
                    if row["state"] not in PASSING_STATES:
                        problems.append(f"{row['id']} 状态是 {row['state'] or '空'}，不是 OK/MANUAL")
                    continue
                found, later = row_problems(row, phase, changes["head"], revisions, ci)
                problems.extend(found)
                if later:
                    deferred.append(row["id"])
            if matrix["main_found"]:
                for problem in problems:
                    reasons.append(f"#{number}：{problem}")
        coverage.append({"issue": number, "result": "fail" if problems else "ok", "auto": False, "rows": ids,
                         "deferred": deferred, "post_release": post_release_ids, "problems": problems})

    # #738: the coverage list is checked on every release, not only for the changed Issues.
    release_areas = []
    if matrix is not None and matrix["main_found"]:
        release_areas, general = coverage_areas(matrix, phase, changes["head"], revisions, ci)
        reasons.extend(general)
        for item in release_areas:
            for failed in item["failed"]:
                reasons.extend(f"覆盖面「{item['area']}」：{problem}" for problem in failed["problems"])

    areas = changed_areas(changes["files"])
    register = sorted(path for path in REGISTER_PATHS if path in changes["files"])
    fake = {"areas": areas, "register_changed": register, "no_new_diff": [], "no_new_diff_checks": [], "problems": []}
    if matrix is not None:
        fake["no_new_diff"] = [f"{rev} {date}" for rev, date in matrix["no_new_diff"]]
        # #1227: per line, whether it still counts for the candidate, and on which basis or why not.
        fake["no_new_diff_checks"] = [no_new_diff_check(rev, date, changes["head"], revisions)
                                      for rev, date in matrix["no_new_diff"]]
        if not matrix["diff_section"]:
            fake["problems"].append(f"回归表缺少「{DIFF_SECTION}」一节")
        for row in matrix["diff_rows"]:
            if row["state"] == "OPEN":
                fake["problems"].append(f"已知差异仍是 OPEN：{row['difference']}")
            elif row["state"] == "ACCEPTED" and not re.search(DATE, row["note"]):
                fake["problems"].append(f"ACCEPTED 差异的备注没有用户明确接受的日期：{row['difference']}")
            elif row["state"] not in DIFF_STATES:
                fake["problems"].append(f"已知差异的状态 {row['state'] or '空'} 不是 OPEN/FIXED/ACCEPTED：{row['difference']}")
    if areas and not register:
        checks = fake["no_new_diff_checks"]
        if not checks:
            fake["problems"].append(f"改动了 {', '.join(areas)}，但 fake 登记表没有修改，回归表也没有"
                                    f"「无新增差异（核对于 <revision 前 8 位> <日期>）」一行")
        elif not any(check["valid"] for check in checks):
            # Any one valid line is enough; when none is, every line says why.
            fake["problems"].append(f"改动了 {', '.join(areas)}，但 fake 登记表没有修改，回归表的「无新增差异」核对行"
                                    f"对候选 {head8} 都无效")
            fake["problems"].extend(dict.fromkeys(check["problem"] for check in checks))
    reasons.extend("fake：" + problem for problem in fake["problems"])
    drill = drill_check(changes.get("migrations"), matrix, changes["head"], revisions)
    reasons.extend("升级演练：" + problem for problem in drill["problems"])

    return {"release_gate_check": 1, "status": "fail" if reasons else "pass", "phase": phase, "base": changes["base"],
            "base_revision": changes["base_revision"], "head": changes["head"],
            "rules_version": rules["rules_version"], "matrix": matrix_source,
            "changed_issues": sorted(points),
            "change_points": [{"number": n, "kind": p["kind"], "commits": p["commits"], "prs": sorted(p["prs"])}
                              for n, p in sorted(points.items())],
            "pull_requests": [{"pr": n, "issues": issues} for n, issues in sorted(prs.items())],
            "untracked_commits": [commit["sha"][:8] for commit in untracked], "known_untracked": known,
            "areas": areas, "coverage": coverage, "coverage_areas": release_areas,
            "ci_evidence": ci_evidence(matrix, changes["head"], revisions, ci) if matrix is not None and matrix["main_found"] else [],
            "fake": fake, "exemptions": exemptions, "migrations": drill,
            "agent_checks": list(AGENT_CHECKS) + known_untracked_checks(known) + drill_checks(drill),
            "reasons": reasons}


def known_untracked_checks(known):
    """The gate Agent's item for the runtime files of passed known-untracked commits: no regression row covers them."""
    runtime = sorted({path for item in known["used"] for path in item["runtime"]})
    if not runtime:
        return []
    return [f"{KNOWN_SECTION}：放行提交改动的运行产物没有回归行覆盖，逐条核对其影响已被本次回归验证："
            + ", ".join(runtime)]


# Stricter than [a-z0-9._-]: without the dot a host name (gw.example.invalid) is no "plain word" either.
SAFE_WORD = re.compile(r"[a-z0-9_-]{1,40}")
SAFE_NAME = re.compile(r"[A-Z0-9_]{1,40}")
SMOKE_LAYERS = ("L0", "L1", "L1_agent")
# B: the prod check the tag reads runs after the restart: activate. #733: the one-step build-on-host release (phase
# release) is gone; a prod report of that phase no longer counts.
TAG_KEY_PHASES = ("activate",)


def safe(value):
    """E: a string from a report is echoed only when it is a short plain word; anything else could be an address."""
    return value if isinstance(value, str) and SAFE_WORD.fullmatch(value) else "<非法值>"


FULL_SHA = re.compile(r"[0-9a-f]{40}")


def report_revision_problem(name, revision, head, revisions):
    """Why a machine report of `revision` does not count for the candidate `head`, or None when it does.

    The candidate itself always counts. Since the tag gate (v1.9.7, maintainer 2026-11-30) an ancestor counts too,
    under the rule the matrix rows already use (#718): the report's revision is an ancestor of the candidate and
    no runtime file changed since. Without it the gate could never pass: the evidence of the prod rows is
    committed after the restart, so the candidate moves on while prod still runs the revision it was activated with.
    """
    shown = safe(str(revision)[:8]) if isinstance(revision, str) else "<非法值>"
    if revision == head:
        return None
    if not isinstance(revision, str) or not FULL_SHA.fullmatch(revision):
        return f"{name} 的报告是另一个 revision {shown}，不是候选 {head[:8]}"
    info = (revisions or {}).get(revision)
    if not info or not info.get("sha") or info.get("error"):
        return f"{name} 的报告是另一个 revision {shown}，无法解析为本仓库的提交，不是候选 {head[:8]}"
    if not info["ancestor"]:
        return f"{name} 的报告是另一个 revision {shown}，不是候选 {head[:8]} 的祖先"
    if info["runtime"]:
        return (f"{name} 的报告是 revision {shown}，此后到候选 {head[:8]} 改了运行产物："
                + ", ".join(info["runtime"][:5]) + (" 等" if len(info["runtime"]) > 5 else ""))
    return None


def provider_keys(phase, head, reports, revisions=None):
    """#743: the key check of the dev-test report (both phases) and the prod report (phase tag).

    reports maps an environment to (source, text or None). Only a report of the candidate's full revision,
    with the expected schema and environment and "provider_keys": {"status": "pass"}, passes; the dev-test
    smoke report must also hold its L0/L1/L1_agent checks, and the prod report for a tag must come from
    after the restart (phase activate or release). Only the file name of a source and whitelisted words
    from a report are echoed.
    """
    required = [name for name, _, _ in KEY_REPORTS if name == "dev-test" or phase == "tag"]
    checks, problems = {}, []
    for name, schema, option in KEY_REPORTS:
        if name not in required:
            continue
        source, text = reports.get(name, (None, None))
        source = Path(source).name if source else None
        problem = None
        report = None
        if text is None:
            problem = f"缺少 {name} 的机器报告（{option}，用 release-env.py report {name} 取得）"
        else:
            try:
                report = json.loads(text)
            except ValueError:
                problem = f"{name} 的报告 {source} 不是 JSON"
        if problem is None and not isinstance(report, dict):
            problem = f"{name} 的报告 {source} 不是 JSON 对象"
        field = report.get("provider_keys") if isinstance(report, dict) else None
        if problem is None:
            missing = [key for key in ("environment", "provider_keys") if key not in report]
            layers = report.get("checks")
            if report.get("schema") != schema:
                problem = f"{name} 的报告 schema 不是 {schema}"
            elif missing:
                problem = (f"{name} 的报告是旧报告缺字段（{'、'.join(missing)}；#743 之前的报告，不算通过），"
                           "重新发布或重新检查后再取")
            elif report.get("environment") != name:
                problem = f"{name} 的报告属于 environment {safe(report.get('environment'))}"
            elif report_revision_problem(name, report.get("revision"), head, revisions):
                problem = report_revision_problem(name, report.get("revision"), head, revisions)
            elif name == "dev-test" and not (isinstance(layers, dict) and
                                             all(isinstance(layers.get(layer), dict) for layer in SMOKE_LAYERS)):
                problem = f"{name} 的冒烟报告缺少 checks.L0/L1/L1_agent 结构，不是有效的冒烟报告"
            elif name == "prod" and phase == "tag" and report.get("phase") not in TAG_KEY_PHASES:
                problem = (f"{name} 的报告 phase 是 {safe(report.get('phase'))}：tag 需要重启之后的检查"
                           "（activate；旧一步发布的 release 报告不再接受，#733）")
            elif not isinstance(field, dict):
                problem = f"{name} 的报告 provider_keys 不是对象"
            elif field.get("status") != "pass":
                problem = (f"{name} 的 provider_keys 是 {safe(field.get('status')) if field.get('status') else '空'}"
                           + (f"（{safe(field.get('reason'))}）" if field.get("reason") else "") + "，不是 pass")
        field = field if isinstance(field, dict) else {}
        off = field.get("not_enabled")
        checks[name] = {"source": source, "status": "fail" if problem else "pass",
                        "reason": safe(field["reason"]) if field.get("reason") else None,
                        "not_enabled": [item if isinstance(item, str) and SAFE_NAME.fullmatch(item) else "<非法值>"
                                        for item in off] if isinstance(off, list) else []}
        if problem:
            problems.append(problem)
    return {"required": required, "checks": checks, "problems": problems}


def real_2d(given):
    """#738: the coverage of the real 2D round. given is (source, text or None) of --real-2d-report, or None
    when no report was given (no second round this release). Only "covered" and a substitute model that
    differs from the original pass; "not_covered" is a test gap that fails in both phases until the round is
    run again; it never counts as a pass or a skip. Only whitelisted words are echoed."""
    if given is None:
        return {"given": False, "source": None, "coverage": None, "reason": None, "problems": []}
    source, text = given
    source = Path(source).name if source else None
    check = {"given": True, "source": source, "coverage": None, "reason": None, "problems": []}
    field = None
    if text is None:
        check["problems"].append(f"真实 2D 报告 {source} 不存在")
    else:
        try:
            report = json.loads(text)
        except ValueError:
            report = None
            check["problems"].append(f"真实 2D 报告 {source} 不是 JSON")
        if report is not None:
            field = report.get("real_2d") if isinstance(report, dict) else None
            if not isinstance(field, dict):
                check["problems"].append(f"真实 2D 报告 {source} 没有 real_2d 对象")
    if isinstance(field, dict):
        coverage = field.get("coverage")
        reason = field.get("reason")
        check["coverage"] = coverage if coverage in REAL_2D_COVERAGES else ("<非法值>" if coverage else None)
        check["reason"] = safe(reason) if reason else None
        if coverage == "not_covered":
            check["problems"].append(f"真实 2D 回归本次未覆盖：{check['reason'] or '原因未写'}，须补测")
        elif coverage == "covered_by_substitute_model":
            original, chat = field.get("original_model"), field.get("chat_model")
            if not (isinstance(original, str) and original and isinstance(chat, str) and chat):
                check["problems"].append("real_2d 是 covered_by_substitute_model，但缺 original_model 或 chat_model")
            elif original == chat:
                check["problems"].append("real_2d 是 covered_by_substitute_model，但 chat_model 与 original_model 相同")
        elif coverage != "covered":
            check["problems"].append("real_2d.coverage 不是 " + "、".join(REAL_2D_COVERAGES) + " 之一")
    return check


def register_entries(text):
    """id -> entry of a register.json text; None when the text is missing or not a register."""
    try:
        data = json.loads(text) if text else None
    except ValueError:
        return None
    entries = data.get("entries") if isinstance(data, dict) else None
    if not isinstance(entries, list):
        return None
    return {entry["id"]: entry for entry in entries if isinstance(entry, dict) and isinstance(entry.get("id"), str)}


def sample_dates(entry):
    """file -> captured_at (or None) of the samples of a register entry."""
    samples = entry.get("samples") if isinstance(entry, dict) else None
    return {item["file"]: item.get("captured_at") for item in samples or []
            if isinstance(item, dict) and isinstance(item.get("file"), str)}


def positive_int(value):
    return isinstance(value, int) and not isinstance(value, bool) and value > 0


def real_calls(given, head_text, base_text, exists):
    """#779: the ledger of this release's real upstream calls. given is (source, text or None) of
    --real-calls-report, or None when no ledger was given (no real call this release). Per call: declared
    allowed in its Issue, one call (count 1, no api listed twice), and fed back into the register: the entry at
    head is "real" but was not yet "real" at base (an API already walked is not called again), has samples, and gained at least one sample file since base, every new one committed at
    head and dated. head_text/base_text are register.json at head and at base; exists(path) says whether a
    file is committed at head. Only the Issue number, the item index and fixed words are echoed."""
    if given is None:
        return {"given": False, "source": None, "calls": 0, "problems": []}
    source, text = given
    source = Path(source).name if source else None
    check = {"given": True, "source": source, "calls": 0, "problems": []}
    problems = check["problems"]
    if text is None:
        problems.append(f"真实调用台账 {source} 不存在")
        return check
    try:
        report = json.loads(text)
    except ValueError:
        problems.append(f"真实调用台账 {source} 不是 JSON")
        return check
    calls = report.get("real_calls") if isinstance(report, dict) else None
    if not isinstance(calls, list):
        problems.append(f"真实调用台账 {source} 没有 real_calls 数组")
        return check
    check["calls"] = len(calls)
    head, base = register_entries(head_text), register_entries(base_text)
    seen = set()
    for number, call in enumerate(calls, 1):
        valid = (isinstance(call, dict) and isinstance(call.get("api"), str) and call["api"]
                 and positive_int(call.get("issue")) and isinstance(call.get("declared_allowed"), bool)
                 and positive_int(call.get("count")) and isinstance(call.get("register_entry"), str)
                 and call["register_entry"])
        label = f"第 {number} 项（#{call['issue']}）" if valid else f"第 {number} 项"
        if not valid:
            problems.append(f"{label}字段缺失或非法")
            continue
        if call["declared_allowed"] is not True:
            problems.append(f"{label}Issue「真实调用」小节未声明允许")
        if call["count"] > 1:
            problems.append(f"{label}同一 API 真实调用超过 1 次")
        if call["api"] in seen:
            problems.append(f"{label}同一 API 在台账里出现多次")
        seen.add(call["api"])
        if head is None:
            problems.append(f"{label}登记表读不到")
            continue
        entry = head.get(call["register_entry"])
        if entry is None:
            problems.append(f"{label}登记表条目不存在")
            continue
        if entry.get("status") != "real":
            problems.append(f"{label}登记表条目不是 real")
            continue
        now = sample_dates(entry)
        if not now:
            problems.append(f"{label}登记表条目没有样本")
            continue
        base_entry = (base or {}).get(call["register_entry"]) or {}
        if base_entry.get("status") == "real":
            problems.append(f"{label}登记表条目在 base 已是 real，同一 API 只走一次")
            continue
        before = sample_dates(base_entry)
        new = [path for path in now if path not in before]
        if not new:
            problems.append(f"{label}相对 base 没有新增样本")
        if any(not exists(path) for path in new):
            problems.append(f"{label}样本文件未入库")
        if any(not isinstance(now[path], str) or not CAPTURED_AT.fullmatch(now[path]) for path in new):
            problems.append(f"{label}缺真实调用日期")
    return check


def decide(changes, matrix_text, rules_text, matrix_source=MATRIX_PATH, phase="tag", revisions=None, ci=None,
           key_reports=None, real_2d_report=None, records=None, real_calls_report=None, register=None, codex=None):
    """The whole scripted gate: evaluate (① ②) plus the provider key check (#743), the real 2D coverage
    (#738, real_2d_report: see real_2d), the real call ledger (#779, real_calls_report and register: see real_calls),
    the last Codex review of every pull request (#738, codex: see codex_check, or None when not read) and the
    stage-1 record warnings (#738, records: see issue_records, or None when not read). Warnings never change the
    status."""
    result = evaluate(changes, matrix_text, rules_text, matrix_source, phase, revisions, ci)
    keys = provider_keys(phase, changes["head"], key_reports or {}, revisions)
    result["provider_keys"] = keys
    result["reasons"].extend("密钥一致性：" + problem for problem in keys["problems"])
    result["real_2d"] = real_2d(real_2d_report)
    result["reasons"].extend("真实 2D：" + problem for problem in result["real_2d"]["problems"])
    head_register, base_register, exists = register or (None, None, lambda path: False)
    result["real_calls"] = real_calls(real_calls_report, head_register, base_register, exists)
    result["reasons"].extend("真实调用：" + problem for problem in result["real_calls"]["problems"])
    ledger = parse_rules(rules_text)["codex_confirmed"] if rules_text is not None else []
    result["codex"] = codex_check(codex, ledger)
    result["reasons"].extend("Codex 审核：" + problem for problem in result["codex"]["problems"])
    warnings = []
    for number, record in sorted((records or {}).items()):
        if record["error"]:
            warnings.append(f"#{number}：读不到 Issue 正文或评论，未核对调研与分析记录（{record['error']}）")
        elif record["missing"]:
            warnings.append(f"#{number}：Issue 正文和评论里都没有「调研」或「需求分析」的字样（小修豁免由门禁 Agent 判断）")
    result["issue_records"] = None if records is None else {
        str(number): record for number, record in sorted(records.items())}
    result["warnings"] = warnings
    result["status"] = "fail" if result["reasons"] else "pass"
    return result


def render(result):
    lines = [f"发布门禁检查 base={result['base']} ({result['base_revision'][:8]}) head={result['head']} "
             f"phase={result['phase']}",
             f"规则版本：{result['rules_version']}（{RULES_PATH}「{CHANGELOG_SECTION}」条数）", "修改点："]
    for point in result["change_points"]:
        source = f"提交 {', '.join(point['commits'])}" if point["commits"] else "无直接提交"
        if point["prs"]:
            source += f"；PR {', '.join('#' + str(n) for n in point['prs'])}"
        lines.append(f"  #{point['number']}{'（无关联 Issue 的 PR）' if point['kind'] == 'pr' else ''}  {source}")
    lines.append(f"fake/Provider/Catalog 改动区域：{', '.join(result['areas']) or '无'}")
    lines.append(f"回归表：{result['matrix']}")
    for item in result["coverage"]:
        rows = f"（{', '.join(item['rows'])}）" if item["rows"] else ""
        deferred = f"；晋级后验证 {', '.join(item['deferred'])}" if item.get("deferred") else ""
        post_release_rows = f"；发布后检查（不核对日期）{', '.join(item['post_release'])}" if item.get("post_release") else ""
        lines.append(f"  #{item['issue']}  {item['result'].upper()}{rows}{deferred}{post_release_rows}")
        lines.extend(f"      - {problem}" for problem in item["problems"])
    lines.append(f"发布覆盖清单（{COVERAGE_SECTION}，每次发布都核对）：")
    for item in result["coverage_areas"]:
        deferred = f"，晋级后验证 {len(item['deferred'])}（{', '.join(item['deferred'])}）" if item["deferred"] else ""
        lines.append(f"  {item['area']}  {len(item['rows'])} 行，通过 {len(item['passed'])}{deferred}，"
                     f"未通过 {len(item['failed'])}")
        for failed in item["failed"]:
            lines.append(f"      - {failed['id']}：{'；'.join(failed['problems'])}")
    evidence = result.get("ci_evidence") or []
    if evidence:
        lines.append("CI 证据回执（#957，单元行引用的 CI 结果；写明路径，候选与 CI 所在 SHA 不同时写明依据）：")
        for item in evidence:
            lines.append(f"  候选 {item['candidate']}；CI 所在 {item['ci_sha']}；状态 {item['state'] or '无'}；"
                         f"路径 {item.get('path') or '无'}；依据 {item['basis'] or '不成立'}；行 {', '.join(item['rows'])}")
    fake = result["fake"]
    marks = [f"{check['revision']} {check['date']}（{check['basis'] if check['valid'] else '对候选无效'}）"
             for check in fake["no_new_diff_checks"]]
    lines.append(f"fake 检查：登记表改动 {', '.join(fake['register_changed']) or '无'}；"
                 f"无新增差异核对行 {', '.join(marks) or '无'}")
    lines.extend(f"  - {problem}" for problem in fake["problems"])
    drill = result.get("migrations")
    if drill is not None and drill["read"]:
        lines.append(f"升级演练（#1151，迁移目录 {drill['path']} 的 diff）："
                     + (f"有变化 {len(drill['changes'])} 个文件（{DRILL_ROW} 必须真跑演练）"
                        if drill["drill_required"] else f"没有变化（{DRILL_ROW} 仍须本版真跑，由门禁 Agent 核对）"))
        lines.extend(f"  - {item['status']} {item['path']}" for item in drill["changes"])
        lines.extend(f"  - {problem}" for problem in drill["problems"])
    exemptions = result["exemptions"]
    lines.append("豁免：已用 " + (", ".join(f"#{e['issue']}（{e['agreed']}）" for e in exemptions["used"]) or "无")
                 + "；无效 " + (", ".join(f"{e['issue']}：{'；'.join(e['problems'])}" for e in exemptions["invalid"]) or "无")
                 + "；未用 " + (", ".join(f"#{e['issue']}" for e in exemptions["unused"]) or "无"))
    lines.append("自动豁免（改动全是非运行产物、没有回归行覆盖）：" + (", ".join(
        f"#{e['issue']}（{e['files']} 个文件）" for e in exemptions.get("auto", [])) or "无"))
    known = result.get("known_untracked")
    if known is not None:
        lines.append(f"{KNOWN_SECTION}：已放行 "
                     + (", ".join(f"{e['sha'][:8]}（{e['agreed']}）{e['subject']}"
                                  + (f"（未经回归行核对的运行产物：{', '.join(e['runtime'])}）" if e.get("runtime") else "")
                                  for e in known["used"]) or "无")
                     + "；无效 " + (", ".join(f"{e['sha']}：{'；'.join(e['problems'])}" for e in known["invalid"]) or "无")
                     + "；未用 " + (", ".join(e["sha"][:8] for e in known["unused"]) or "无"))
    keys = result.get("provider_keys")
    if keys is not None:
        lines.append("密钥一致性（#743）：" + "；".join(
            f"{name} {keys['checks'][name]['status'].upper()}"
            + (f"（未启用：{'、'.join(keys['checks'][name]['not_enabled'])}）" if keys["checks"][name]["not_enabled"] else "")
            for name in keys["required"]))
        lines.extend(f"  - {problem}" for problem in keys["problems"])
    check = result.get("real_2d")
    if check is not None:
        if not check["given"]:
            lines.append("真实 2D（#738）：未给 --real-2d-report（本次没有第二轮真实 2D；进过第二轮就必须给）")
        else:
            lines.append(f"真实 2D（#738）：{check['source']} coverage={check['coverage'] or '空'}"
                         f" {'FAIL' if check['problems'] else 'PASS'}")
            lines.extend(f"  - {problem}" for problem in check["problems"])
    check = result.get("real_calls")
    if check is not None:
        if not check["given"]:
            lines.append("真实调用（#779）：未提供台账，按「本次无真实调用」处理（门禁 Agent 对照 Issue「真实调用」小节核对）")
        else:
            lines.append(f"真实调用（#779）：{check['source']} {check['calls']} 项 {'FAIL' if check['problems'] else 'PASS'}")
            lines.extend(f"  - {problem}" for problem in check["problems"])
    check = result.get("codex")
    if check is not None:
        if not check["given"]:
            lines.append("Codex 审核（#738）：未核对")
        elif not check["prs"]:
            lines.append("Codex 审核（#738）：本次范围内没有合并的 PR" + ("，但读不到 PR 列表" if check["error"] else ""))
        else:
            passed = sum(1 for item in check["prs"].values() if not item["problems"])
            lines.append(f"Codex 审核（#738）：{len(check['prs'])} 个 PR，通过 {passed}，其中台账确认 "
                         f"{len(check['confirmed'])} 个 {'FAIL' if check['problems'] else 'PASS'}")
        lines.extend(f"  - 台账确认 #{item['pr']} {item['sha']} {item['conclusion']}（放行：{'、'.join(item['items'])}）"
                     for item in check["confirmed"])
        if check["unused"]:
            lines.append("  - 确认台账未用：" + "、".join(f"#{item['pr']} {item['sha']}" for item in check["unused"]))
        lines.extend(f"  - {problem}" for problem in check["problems"])
    if result.get("warnings"):
        lines.append("警告（不拦截）：")
        lines.extend(f"  - {warning}" for warning in result["warnings"])
    lines.append("需门禁 Agent 核对（脚本不判断）：")
    lines.extend(f"  - {check}" for check in result["agent_checks"])
    lines.append(f"结论：{result['status'].upper()}")
    if result["reasons"]:
        lines.append("原因：")
        lines.extend(f"  - {reason}" for reason in result["reasons"])
    return "\n".join(lines)


def main(argv=None):
    parser = argparse.ArgumentParser(description="Release gate check over git base..head (#707).")
    parser.add_argument("--base", required=True, help="the previous release tag or revision")
    parser.add_argument("--head", required=True, help="the candidate revision")
    parser.add_argument("--matrix", help=f"a regression matrix file (default: {MATRIX_PATH} at --head)")
    parser.add_argument("--rules", help=f"a gate rules file (default: {RULES_PATH} at --head)")
    parser.add_argument("--phase", choices=PHASES, default="tag",
                        help="promote: before prod, prod-* rows verified later; tag: everything (default)")
    parser.add_argument("--smoke-report", help="the dev-test machine smoke report of --head (#743; release-env.py report "
                                                 "dev-test --revision <head> --kind smoke)")
    parser.add_argument("--prod-key-report", help="prod's provider-keys report of --head, required by --phase tag (#743; "
                                                    "release-env.py report prod --revision <head> --kind provider-keys)")
    parser.add_argument("--real-2d-report", help="a JSON file with the real_2d field of the second (real 2D) round "
                                                   "(#738); not_covered fails in both phases")
    parser.add_argument("--real-calls-report", help="a JSON file with the real_calls ledger of this release (#779); "
                                                      "any call not declared allowed, repeated or not fed back fails")
    parser.add_argument("--repo", default=".", help="the git repository (default: current directory)")
    parser.add_argument("--json", action="store_true", help="print the result as JSON")
    args = parser.parse_args(argv)
    try:
        changes = collect(args.repo, args.base, args.head)
    except UsageError as error:
        print(f"[release-gate] {error}", file=sys.stderr)
        return 2
    head8 = changes["head"][:8]
    if args.matrix:
        path = Path(args.matrix)
        matrix_text, source = (path.read_text(encoding="utf-8") if path.is_file() else None), str(path)
    else:
        matrix_text, source = read_at(args.repo, changes["head"], MATRIX_PATH), f"{MATRIX_PATH}@{head8}"
    if args.rules:
        path = Path(args.rules)
        rules_text = path.read_text(encoding="utf-8") if path.is_file() else None
    else:
        rules_text = read_at(args.repo, changes["head"], RULES_PATH)
    revisions, ci = {}, {}
    if matrix_text is not None:
        matrix = parse_matrix(matrix_text)
        revisions = inspect_revisions(args.repo, changes["head"], revision_refs(matrix, changes["head"]))
        shas = ci_revisions(matrix, changes["head"], revisions)
        if shas:
            online = not os.environ.get(STATUS_FILE_VARIABLE) and not os.environ.get(RUNS_FILE_VARIABLE) and shutil.which("gh")
            ci = ci_states(shas, os.environ, gh_fetch(args.repo) if online else None,
                           gh_runs_fetch(args.repo) if online else None)
    key_reports = {}
    for name, given in (("dev-test", args.smoke_report), ("prod", args.prod_key_report)):
        if given:
            path = Path(given)
            key_reports[name] = (str(path), path.read_text(encoding="utf-8") if path.is_file() else None)
    report_revisions = []
    for _, text in key_reports.values():
        try:
            value = json.loads(text).get("revision") if text else None
        except (ValueError, AttributeError):
            value = None
        if isinstance(value, str) and FULL_SHA.fullmatch(value) and value != changes["head"]:
            report_revisions.append(value)
    if report_revisions:
        revisions = {**revisions, **inspect_revisions(args.repo, changes["head"], report_revisions)}
    real_2d_report = None
    if args.real_2d_report:
        path = Path(args.real_2d_report)
        real_2d_report = (str(path), path.read_text(encoding="utf-8") if path.is_file() else None)
    real_calls_report = None
    if args.real_calls_report:
        path = Path(args.real_calls_report)
        real_calls_report = (str(path), path.read_text(encoding="utf-8") if path.is_file() else None)
    register = (read_at(args.repo, changes["head"], REAL_CALLS_REGISTER),
                read_at(args.repo, changes["base_revision"], REAL_CALLS_REGISTER),
                lambda path: run_git(args.repo, "cat-file", "-e", f"{changes['head']}:{path}")[0] == 0)
    numbers = [n for n, point in change_points(changes)[0].items() if point["kind"] == "issue"]
    comments = gh_comments(args.repo) if not os.environ.get(COMMENTS_FILE_VARIABLE) and shutil.which("gh") else None
    records = issue_records(numbers, os.environ, comments)
    review_fetch, pulls_fetch = gh_codex(args.repo) if not os.environ.get(CODEX_FILE_VARIABLE) and shutil.which("gh") \
        else (None, None)
    # #921: a "Merge pull request #N" merge already names its PR (in pr_commits), so it is never an unowned merge.
    named = {commit["sha"] for commit in changes["commits"]
             if len(commit["parents"]) == 2 and pr_number(commit["message"]) is not None}
    side_parents = {sha: parents for sha, parents
                    in merge_side_parents(args.repo, changes["base_revision"], changes["head"]).items()
                    if sha not in named}
    pr_numbers, pr_error = codex_pull_numbers(first_parent_commits(args.repo, changes["base_revision"], changes["head"]),
                                              list(changes["pr_commits"]), os.environ, pulls_fetch, side_parents)
    codex = {"prs": codex_reviews(pr_numbers, os.environ, review_fetch), "error": pr_error}
    result = decide(changes, matrix_text, rules_text, source, args.phase, revisions, ci, key_reports,
                    real_2d_report, records, real_calls_report, register, codex)
    print(json.dumps(result, ensure_ascii=False, indent=2) if args.json else render(result))
    return 0 if result["status"] == "pass" else 1


if __name__ == "__main__":
    sys.exit(main())
