"""Offline tests of the release gate check in scripts/release-gate.py (#707).

The decision is a pure function of plain data (evaluate); the git side is exercised once on a
throwaway repository. The sample matrices follow the docs/regression-matrix.md format.
"""
import contextlib
import importlib.util
import io
import json
import os
import re
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("release_gate", ROOT / "scripts/release-gate.py")
gate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gate)

# release-gate.py excuses a merge's file through `git merge-tree --write-tree` (git 2.38+) and keeps every
# candidate without it; the tests that rely on the excuse are skipped on an older git.
_GIT_VERSION = re.search(r"(\d+)\.(\d+)", subprocess.run(["git", "--version"], capture_output=True, text=True).stdout)
GIT_MERGES_TREES = bool(_GIT_VERSION) and (int(_GIT_VERSION[1]), int(_GIT_VERSION[2])) >= (2, 38)

HEAD = "f5bc5e10f3d9ae0a52593ec521e3af41537a97c3"
HEAD8 = HEAD[:8]
OLD8 = "a5176f3a"


def commit(sha, message, files=(), parents=1):
    return {"sha": sha * 40 if len(sha) == 1 else sha, "parents": ["p"] * parents,
            "message": message, "files": list(files)}


def v196_changes(extra_files=()):
    """v1.9.5..v1.9.6 in miniature: four Issues, one integration PR, a Catalog change."""
    commits = [
        commit("1", "test: 生成纹理开关\n\nIssue: #704", ["internal/catalog/texture_toggle_704_test.go"]),
        commit("2", "chore(catalog): 升 revision\n\nIssue: #704", ["internal/catalog/default_catalog.json"]),
        commit("3", "fix(canvas): 蒙版\n\nIssue: #705", ["src/components/studio/mask.tsx"]),
        commit("4", "fix(chat): 选择卡\n\nIssue: #699", ["internal/chat/choice.go"]),
        commit("5", "fix(studio): 缩略图\n\nIssue: #691", ["src/components/studio/card.tsx"]),
        commit("6", "Merge branch 'feat/196-b' into integration/196", parents=2),
        commit("7", "Merge pull request #706 from owner/integration/196\n\nfeat: 1.9.6 集成", parents=2),
    ]
    files = sorted({path for item in commits for path in item["files"]} | set(extra_files))
    return {"base": "v1.9.5", "base_revision": "e" * 40, "head": HEAD, "commits": commits,
            "pr_commits": {706: [item["sha"] for item in commits[:6]]}, "files": files}


DEFAULT_AREAS = (("2D（fake）", "R-001"), ("3D（fake）", "R-002"), ("真实补漏", "R-003"))


def areas(entries=DEFAULT_AREAS):
    """A release coverage list section (#738); entries are (area, row IDs)."""
    return ("\n### 2.1 发布覆盖清单（门禁硬检查）\n\n| 覆盖面 | 行 | 说明 |\n|---|---|---|\n"
            + "".join(f"| {area} | {ids} | 说明 |\n" for area, ids in entries))


def matrix(rows, diffs="| 无新增差异（核对于 {head8} 2026-11-28） | — | — | 2026-11-28 | — |", head8=HEAD8,
           defects="", coverage=None):
    """A sample matrix; a row is (id, issues, state, last, evidence[, layer]) with layer L1 by default."""
    header = ("| ID | 功能 / 行为 | 来源 Issue | 验证层 | 命令或脚本 | 期望 | 状态 | 最后验证 | 证据 |\n"
              "|---|---|---|---|---|---|---|---|---|\n")
    body = "".join(f"| {row[0]} | 行为 | {row[1]} | {row[5] if len(row) > 5 else 'L1'} | `scripts/x.sh` | 通过 "
                   f"| {row[2]} | {row[3]} | {row[4]} |\n" for row in rows)
    return ("# 回归测试表\n\n## 主表\n\n" + header + body
            + "\n## 每次发布必跑\n\n- R-001\n\n## Fake 与真实的已知差异\n\n"
            + "| 差异 | 状态 | Issue | 记录日期 | 备注 |\n|---|---|---|---|---|\n"
            + diffs.format(head8=head8) + "\n" + defects + (areas() if coverage is None else coverage))


RULES = """# 发布门禁

## 豁免清单

| Issue | 类别 | 理由 | 用户同意日期 |
|---|---|---|---|
{exemptions}

## 已知无 Issue 引用的提交

| 完整 SHA | 原因 | 用户同意日期 |
|---|---|---|
{known}

## Codex 审核已确认的 PR

| PR 号 | 审核 SHA 前 8 位 | 结论 | 证据 | 用户同意日期 |
|---|---|---|---|---|
{codex}

## 变更记录

| 日期 | 内容 | 原因 | 同意依据 |
|---|---|---|---|
| 2026-11-28 | 创建 | v1.9.6 带着已知 fake 差异发布 | — |
"""


def rules(exemptions="", known="", codex=""):
    return RULES.format(exemptions=exemptions, known=known, codex=codex)


def passing_rows(last=f"{HEAD8} 2026-11-28"):
    return [("R-001", "#704", "OK", last, "[L1](https://forge.example.invalid/issues/2#issuecomment-1)"),
            ("R-002", "#699, #705", "MANUAL", last, "评论链接"),
            ("R-003", "#691", "OK", last, "评论链接")]


class V196TrialTests(unittest.TestCase):
    """The acceptance cases of #707 on a sample matrix shaped like v1.9.6."""

    def test_rows_present_but_not_verified_at_the_candidate_and_an_open_difference_fail(self):
        text = matrix(passing_rows(last=f"{OLD8} 2026-11-27"),
                      diffs="| Tripo texture=false 仍交付带贴图 GLB | OPEN | #704 | 2026-11-28 | 回灌未合并 |")
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), text, rules())
        self.assertEqual(result["status"], "fail")
        self.assertEqual(result["changed_issues"], [691, 699, 704, 705])
        reasons = "\n".join(result["reasons"])
        for number in (691, 699, 704, 705):
            self.assertIn(f"#{number}：", reasons)
        self.assertIn(f"最后验证于 {OLD8}，无法解析为本仓库的提交", reasons)
        self.assertIn("已知差异仍是 OPEN：Tripo texture=false", reasons)
        self.assertIn("fake 登记表没有修改", reasons)

    def test_everything_in_place_passes(self):
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), rules())
        self.assertEqual(result["reasons"], [])
        self.assertEqual(result["status"], "pass")
        self.assertEqual(result["rules_version"], 1)
        self.assertEqual([item["result"] for item in result["coverage"]], ["ok"] * 4)
        self.assertEqual(result["pull_requests"], [{"pr": 706, "issues": [691, 699, 704, 705]}])
        self.assertEqual(result["areas"], ["catalog"])

    def test_a_register_change_replaces_the_no_new_difference_line(self):
        changes = v196_changes([gate.MATRIX_PATH, "docs/fake-register.md"])
        result = gate.evaluate(changes, matrix(passing_rows(), diffs=""), rules())
        self.assertEqual(result["status"], "pass", result["reasons"])

    def test_a_stale_no_new_difference_line_does_not_count(self):
        # #1227: a line at another revision counts only when that revision was looked up and still holds for the candidate.
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows(), head8=OLD8), rules())
        self.assertEqual(result["status"], "fail")
        self.assertIn("fake 登记表没有修改", "\n".join(result["reasons"]))
        self.assertIn(f"fake：「无新增差异」核对于 {OLD8}，无法解析为本仓库的提交：未核对", result["reasons"])


class CoverageTests(unittest.TestCase):
    def evaluate(self, rows, extra_files=(gate.MATRIX_PATH,), rules_text=None):
        return gate.evaluate(v196_changes(extra_files), matrix(rows), rules() if rules_text is None else rules_text)

    def test_a_missing_row_gap_state_empty_evidence_or_bad_date_fails(self):
        cases = {
            "没有「来源 Issue」含它": passing_rows()[:2],
            "状态是 GAP": passing_rows()[:2] + [("R-003", "#691", "GAP", f"{HEAD8} 2026-11-28", "链接")],
            "「证据」为空": passing_rows()[:2] + [("R-003", "#691", "OK", f"{HEAD8} 2026-11-28", "—")],
            "「最后验证」不是": passing_rows()[:2] + [("R-003", "#691", "OK", "—", "链接")],
        }
        for expected, rows in cases.items():
            with self.subTest(expected=expected):
                result = self.evaluate(rows)
                self.assertEqual(result["status"], "fail")
                self.assertIn(expected, "\n".join(r for r in result["reasons"] if r.startswith("#691")))

    def test_every_live_row_of_a_changed_issue_must_pass_but_obsolete_rows_are_ignored(self):
        stale = passing_rows() + [("R-004", "#704", "OK", f"{OLD8} 2026-11-20", "链接")]
        self.assertEqual(self.evaluate(stale)["status"], "fail")
        obsolete = passing_rows() + [("R-004", "#704", "OBSOLETE", "—", "—")]
        self.assertEqual(self.evaluate(obsolete)["status"], "pass")

    def test_the_matrix_must_change_in_the_range(self):
        result = self.evaluate(passing_rows(), extra_files=())
        self.assertIn("范围内没有被修改", "\n".join(result["reasons"]))

    def test_a_missing_matrix_or_rules_document_fails(self):
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), None, rules(), "docs/regression-matrix.md@f5bc5e10")
        self.assertIn("回归表缺失：docs/regression-matrix.md@f5bc5e10", result["reasons"])
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), None)
        self.assertIn("门禁规则文档缺失：docs/release-gate.md", result["reasons"])
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), "# 空表\n", rules())
        self.assertTrue([r for r in result["reasons"] if r.startswith("回归表没有主表")])

    def test_a_commit_without_an_issue_trailer_fails(self):
        changes = v196_changes([gate.MATRIX_PATH])
        changes["commits"].insert(0, commit("8", "fix: 顺手改一下", ["src/a.ts"]))
        result = gate.evaluate(changes, matrix(passing_rows()), rules())
        self.assertEqual(result["untracked_commits"], ["88888888"])
        self.assertIn("没有 `Issue: #N` 引用", "\n".join(result["reasons"]))

    def test_a_pull_request_without_any_issue_is_its_own_change_point(self):
        changes = v196_changes([gate.MATRIX_PATH])
        changes["commits"].append(commit("9", "Merge pull request #710 from owner/x", parents=2))
        changes["commits"].append(commit("a", "Merge pull request #711 from owner/y\n\nCloses #712", parents=2))
        points, prs, _ = gate.change_points(changes)
        self.assertEqual(points[710]["kind"], "pr")
        self.assertEqual(prs[711], [712])
        self.assertIn(712, points)
        result = gate.evaluate(changes, matrix(passing_rows()), rules())
        self.assertIn("#710：回归表主表没有「来源 Issue」含它的有效行", result["reasons"])


class ExemptionTests(unittest.TestCase):
    def changes_with_docs_issue(self, files=("docs/release-gate.md", "scripts/release-gate.py")):
        changes = v196_changes([gate.MATRIX_PATH, *files])
        changes["commits"].insert(0, commit("b", "ci: 发布门禁\n\nIssue: #707", files))
        return changes

    def test_a_consented_exemption_covers_a_docs_and_scripts_issue(self):
        text = rules("| #707 | 脚本/文档 | 只改门禁脚本与文档 | 2026-11-28 |")
        result = gate.evaluate(self.changes_with_docs_issue(), matrix(passing_rows()), text)
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["exemptions"]["used"], [{"issue": 707, "reason": "只改门禁脚本与文档",
                                                         "agreed": "2026-11-28"}])

    def test_an_exemption_without_consent_date_or_reason_is_invalid(self):
        """The manual row is still reported invalid; a docs-only Issue then rests on the automatic exemption (#877),
        while an Issue that also changed a runtime file has neither."""
        rows = ("| #707 | 脚本/文档 | 只改门禁脚本与文档 | — |", "| #707 | 脚本/文档 | — | 2026-11-28 |",
                "| #707, #708 | 脚本/文档 | 理由 | 2026-11-28 |")
        runtime = self.changes_with_docs_issue(("docs/release-gate.md", "internal/app/app.go"))
        for row in rows:
            with self.subTest(row=row):
                result = gate.evaluate(self.changes_with_docs_issue(), matrix(passing_rows()), rules(row))
                self.assertTrue(result["exemptions"]["invalid"])
                self.assertEqual(result["exemptions"]["used"], [])
                self.assertEqual(result["exemptions"]["auto"], [{"issue": 707, "files": 2}])
                self.assertEqual(result["status"], "pass", result["reasons"])
                result = gate.evaluate(runtime, matrix(passing_rows()), rules(row))
                self.assertEqual(result["status"], "fail")
                self.assertIn("#707：回归表主表没有「来源 Issue」含它的有效行", result["reasons"])

    def test_an_issue_that_changed_runtime_files_cannot_be_exempted(self):
        changes = self.changes_with_docs_issue(("docs/release-gate.md", "internal/app/app.go"))
        result = gate.evaluate(changes, matrix(passing_rows()), rules("| #707 | 文档 | 理由 | 2026-11-28 |"))
        self.assertEqual(result["status"], "fail")
        self.assertIn("internal/app/app.go", json.dumps(result["exemptions"]["invalid"], ensure_ascii=False))

    def test_the_runtime_files_of_a_linked_pull_request_invalidate_a_manual_exemption(self):
        """#875: the manual exemption reads the same files as the automatic one (own commits and the pull request's)."""
        changes = self.changes_with_docs_issue()
        changes["commits"].insert(0, commit("d", "fix(core): 代码\n\nIssue: #708", ["internal/app/app.go"]))
        changes["commits"].insert(0, commit("e", "Merge pull request #709 from owner/x\n\nCloses #707", parents=2))
        changes["pr_commits"][709] = ["d" * 40]
        text = rules("| #707 | 文档 | 理由 | 2026-11-28 |")
        result = gate.evaluate(changes, matrix(passing_rows()), text)
        self.assertEqual(result["status"], "fail")
        self.assertEqual(result["exemptions"]["used"], [])
        self.assertIn("internal/app/app.go", json.dumps(result["exemptions"]["invalid"], ensure_ascii=False))
        self.assertIn("#707：回归表主表没有「来源 Issue」含它的有效行", result["reasons"])

    def test_an_exemption_for_an_issue_outside_the_range_is_reported_unused(self):
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()),
                               rules("| #600 | 文档 | 理由 | 2026-11-01 |"))
        self.assertEqual(result["status"], "pass")
        self.assertEqual(result["exemptions"]["unused"], [{"issue": 600}])


class AutoExemptionTests(unittest.TestCase):
    """#877: an Issue whose files are all non-runtime exempts itself from the matrix rows, no table entry needed."""

    def changes(self, files, issue="#707", extra=()):
        changes = v196_changes([gate.MATRIX_PATH, *files])
        for index, item in enumerate(extra):
            changes["commits"].insert(0, commit(f"c{index}", f"fix: 后续\n\nIssue: {issue}", item))
        changes["commits"].insert(0, commit("b", f"docs: 说明\n\nIssue: {issue}", files))
        return changes

    def evaluate(self, changes, rows=None):
        return gate.evaluate(changes, matrix(passing_rows() if rows is None else rows), rules())

    def issue(self, result, number=707):
        return next(item for item in result["coverage"] if item["issue"] == number)

    def test_a_docs_only_issue_passes_without_any_table_entry(self):
        result = self.evaluate(self.changes(["docs/a.md", "scripts/b.py", "AGENTS.md", "README.md", ".github/x.yml"]))
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(self.issue(result)["result"], "exempt")
        self.assertTrue(self.issue(result)["auto"])
        self.assertEqual(result["exemptions"]["auto"], [{"issue": 707, "files": 5}])
        self.assertEqual(result["exemptions"]["used"], [])
        self.assertIn("自动豁免（改动全是非运行产物、没有回归行覆盖）：#707（5 个文件）", gate.render(result))

    def test_an_issue_that_changed_a_runtime_file_is_not_exempted(self):
        for path in ("internal/app/app.go", "src/a.ts", "Makefile", "package.json"):
            with self.subTest(path=path):
                result = self.evaluate(self.changes(["docs/a.md", path]))
                self.assertEqual(result["status"], "fail")
                self.assertEqual(result["exemptions"]["auto"], [])
                self.assertEqual(self.issue(result)["result"], "fail")
                self.assertIn("#707：回归表主表没有「来源 Issue」含它的有效行", result["reasons"])

    def test_a_later_runtime_change_of_the_same_issue_revokes_it(self):
        changes = self.changes(["docs/a.md"], extra=[["internal/app/app.go"]])
        result = self.evaluate(changes)
        self.assertEqual(result["status"], "fail")
        self.assertEqual(result["exemptions"]["auto"], [])

    def test_fake_program_files_do_not_revoke_it(self):
        result = self.evaluate(self.changes(["internal/testutil/fakeupstream/a.go", "docs/a.md"]))
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["exemptions"]["auto"], [{"issue": 707, "files": 2}])

    def test_the_runtime_files_of_a_linked_pull_request_count(self):
        changes = self.changes(["docs/a.md"])
        changes["commits"].insert(0, commit("d", "fix(core): 代码\n\nIssue: #708", ["internal/app/app.go"]))
        changes["commits"].insert(0, commit("e", "Merge pull request #709 from owner/x\n\nCloses #707", parents=2))
        changes["pr_commits"][709] = ["d" * 40]
        result = self.evaluate(changes)
        self.assertEqual(self.issue(result)["result"], "fail")

    def test_no_automatic_exemption_without_a_usable_matrix(self):
        result = gate.evaluate(self.changes(["docs/a.md"]), None, rules())
        self.assertEqual(result["status"], "fail")
        self.assertEqual(result["exemptions"]["auto"], [])

    def test_every_coverage_entry_carries_auto(self):
        result = self.evaluate(self.changes(["docs/a.md", "internal/app/app.go"]))
        self.assertTrue(all("auto" in item for item in result["coverage"]))
        self.assertFalse(self.issue(result)["auto"])

    def test_an_issue_with_files_nowhere_is_not_exempted(self):
        # linked only by `Closes #712` of a pull request: no file is known, so nothing is vouched for
        changes = v196_changes([gate.MATRIX_PATH])
        changes["commits"].append(commit("a", "Merge pull request #711 from owner/y\n\nCloses #712", parents=2))
        result = self.evaluate(changes)
        self.assertEqual(self.issue(result, 712)["result"], "fail")
        self.assertEqual(result["exemptions"]["auto"], [])

    def test_an_issue_that_has_a_row_is_still_checked_through_it(self):
        stale = [("R-707", "#707", "OK", f"{OLD8} 2026-11-20", "链接"), *passing_rows()]
        result = self.evaluate(self.changes(["docs/a.md"]), stale)
        self.assertEqual(self.issue(result)["result"], "fail")
        self.assertEqual(result["exemptions"]["auto"], [])
        good = [("R-707", "#707", "OK", f"{HEAD8} 2026-12-06", "链接"), *passing_rows()]
        self.assertEqual(self.issue(self.evaluate(self.changes(["docs/a.md"]), good))["result"], "ok")

    def test_a_pull_request_without_an_issue_is_never_exempted(self):
        changes = self.changes(["docs/a.md"])
        changes["commits"].append(commit("9", "Merge pull request #710 from owner/x", parents=2))
        result = self.evaluate(changes)
        self.assertEqual(self.issue(result, 710)["result"], "fail")

    def test_a_manual_exemption_wins_and_is_not_listed_as_automatic(self):
        result = gate.evaluate(self.changes(["docs/a.md"]), matrix(passing_rows()),
                               rules("| #707 | 文档 | 理由 | 2026-11-28 |"))
        self.assertEqual(result["exemptions"]["auto"], [])
        self.assertEqual([item["issue"] for item in result["exemptions"]["used"]], [707])
        self.assertFalse(self.issue(result)["auto"])

    def test_a_merge_commits_own_files_belong_to_the_issue_it_names(self):
        """#875: conflict-resolution content of a merge that carries an `Issue:` line counts for that Issue."""
        changes = self.changes(["docs/a.md"])
        changes["commits"].insert(0, commit("m", "merge: 解冲突\n\nIssue: #707", ["internal/app/app.go"], parents=2))
        points, _, _ = gate.change_points(changes)
        self.assertIn("internal/app/app.go", points[707]["files"])
        self.assertEqual(self.issue(self.evaluate(changes))["result"], "fail")
        # a clean merge (no files of its own) neither makes a change point nor changes one
        clean = self.changes(["docs/a.md"])
        clean["commits"].insert(0, commit("m", "merge: 并入\n\nIssue: #999", [], parents=2))
        points, _, _ = gate.change_points(clean)
        self.assertNotIn(999, points)
        self.assertEqual(self.issue(self.evaluate(clean))["result"], "exempt")


class KnownUntrackedTests(unittest.TestCase):
    """The table of known commits without an `Issue:` line: only a full SHA in the range, with reason and consent date."""
    SHA = "8" * 40

    def changes(self):
        changes = v196_changes([gate.MATRIX_PATH, ".github/workflows/ci.yml"])
        changes["commits"].insert(0, commit("8", "ci: 历史提交\n\n没有 Issue 行", [".github/workflows/ci.yml"]))
        return changes

    def evaluate(self, known, changes=None):
        return gate.evaluate(changes or self.changes(), matrix(passing_rows()), rules(known=known))

    def test_a_listed_full_sha_in_the_range_passes_and_stays_visible(self):
        result = self.evaluate(f"| {self.SHA} | 历史上没有 Issue 行 | 2026-12-03 |")
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["untracked_commits"], [])
        self.assertEqual(result["known_untracked"]["used"],
                         [{"sha": self.SHA, "subject": "ci: 历史提交", "reason": "历史上没有 Issue 行",
                           "agreed": "2026-12-03", "runtime": []}])
        self.assertEqual(result["known_untracked"]["invalid"], [])
        self.assertEqual(result["agent_checks"], list(gate.AGENT_CHECKS))
        text = gate.render(gate.decide(self.changes(), matrix(passing_rows()),
                                       rules(known=f"| {self.SHA} | 原因 | 2026-12-03 |")))
        self.assertIn("已知无 Issue 引用的提交：已放行 88888888（2026-12-03）ci: 历史提交；", text)

    def test_runtime_files_of_a_listed_commit_are_named(self):
        # A listed commit belongs to no change point, so its runtime files are named in the output instead.
        changes = self.changes()
        changes["commits"][0]["files"] = [".github/workflows/ci.yml", "src/__tests__/ci-gate-parity.test.ts"]
        result = gate.decide(changes, matrix(passing_rows()), rules(known=f"| {self.SHA} | 原因 | 2026-12-03 |"))
        self.assertEqual(result["known_untracked"]["used"][0]["runtime"], ["src/__tests__/ci-gate-parity.test.ts"])
        self.assertIn("未经回归行核对的运行产物：src/__tests__/ci-gate-parity.test.ts", gate.render(result))
        # The gate Agent is told to check them, and every one is shown (no truncation).
        self.assertEqual(len(result["agent_checks"]), len(gate.AGENT_CHECKS) + 1)
        self.assertIn("src/__tests__/ci-gate-parity.test.ts", result["agent_checks"][-1])
        changes["commits"][0]["files"] = [f"src/f{n}.ts" for n in range(7)]
        text = gate.render(gate.decide(changes, matrix(passing_rows()), rules(known=f"| {self.SHA} | 原因 | 2026-12-03 |")))
        self.assertIn("src/f6.ts", text.split("需门禁 Agent 核对")[0])

    def test_a_commit_that_is_not_listed_still_fails(self):
        changes = self.changes()
        changes["commits"].insert(0, commit("9", "fix: 另一个没有引用的提交", ["src/a.ts"]))
        result = self.evaluate(f"| {self.SHA} | 原因 | 2026-12-03 |", changes)
        self.assertEqual(result["status"], "fail")
        self.assertEqual(result["untracked_commits"], ["99999999"])
        self.assertEqual([item["sha"] for item in result["known_untracked"]["used"]], [self.SHA])
        self.assertIn("没有 `Issue: #N` 引用", "\n".join(result["reasons"]))

    def test_a_prefix_or_a_malformed_sha_is_invalid_and_does_not_let_the_commit_through(self):
        for shown in (self.SHA[:8], self.SHA[:39], self.SHA.upper().replace("8", "A"), self.SHA + "0", "`" + self.SHA[:7] + "`"):
            with self.subTest(sha=shown):
                result = self.evaluate(f"| {shown} | 原因 | 2026-12-03 |")
                self.assertEqual(result["status"], "fail")
                self.assertEqual(result["untracked_commits"], ["88888888"])
                self.assertEqual(result["known_untracked"]["used"], [])
                self.assertEqual(len(result["known_untracked"]["invalid"]), 1)
                self.assertIn("不是 40 位完整小写 SHA", "\n".join(result["reasons"]))

    def test_a_row_without_reason_or_consent_date_is_invalid(self):
        for row in (f"| {self.SHA} | — | 2026-12-03 |", f"| {self.SHA} | 原因 | — |", f"| {self.SHA} | 原因 | 昨天 |"):
            with self.subTest(row=row):
                result = self.evaluate(row)
                self.assertEqual(result["status"], "fail")
                self.assertEqual(result["untracked_commits"], ["88888888"])
                self.assertTrue(result["known_untracked"]["invalid"])

    def test_a_sha_outside_the_range_lets_nothing_through_and_is_reported_unused(self):
        outside = "7" * 40
        result = self.evaluate(f"| {outside} | 原因 | 2026-12-03 |")
        self.assertEqual(result["known_untracked"]["unused"], [{"sha": outside}])
        self.assertEqual(result["known_untracked"]["used"], [])
        self.assertEqual(result["untracked_commits"], ["88888888"])
        self.assertEqual(result["status"], "fail")
        # With nothing untracked in the range the same row is harmless (a later release keeps the table).
        clean_range = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()),
                                    rules(known=f"| {outside} | 原因 | 2026-12-03 |"))
        self.assertEqual(clean_range["status"], "pass", clean_range["reasons"])
        self.assertEqual(clean_range["known_untracked"]["unused"], [{"sha": outside}])

    def test_a_listed_sha_of_a_commit_with_an_issue_line_or_a_merge_is_unused(self):
        changes = v196_changes([gate.MATRIX_PATH])
        for listed in (changes["commits"][0]["sha"], changes["commits"][6]["sha"]):
            with self.subTest(sha=listed):
                result = gate.evaluate(changes, matrix(passing_rows()), rules(known=f"| {listed} | 原因 | 2026-12-03 |"))
                self.assertEqual(result["known_untracked"]["used"], [])
                self.assertEqual([item["sha"] for item in result["known_untracked"]["unused"]], [listed])

    def test_the_committed_table_lists_only_the_agreed_commits(self):
        parsed = gate.parse_rules((ROOT / gate.RULES_PATH).read_text(encoding="utf-8"))
        self.assertEqual([(entry["sha"], entry["agreed"]) for entry in parsed["known_untracked"]],
                         [("d14cb1747d40e8359e480a79da95f419971371f0", "2026-12-03"),
                          ("1cdfe566131b9816be5796b884eb0528bb63696a", "2026-12-05"),
                          ("420f1bd7b819196770030b68b94a0dc0068d907c", "2026-12-05"),
                          ("f4f4119a5ef69c5f66933fbb6ea0f0925a5dc74e", "2026-12-05"),
                          ("0da2631eb41e590aa54776a0cf64bc3e49b8afc8", "2026-12-05"),
                          ("6ddac9ed3446a7343f6ee4bab55f7143797b914a", "2026-12-05"),
                          ("3c5c28d0a34aaf7fa55d60454c0267ff855dc142", "2026-12-05"),
                          ("ccb53df70d7976e830f8f0e485833bafe20e244e", "2026-12-10"),
                          ("73ef5cb1b842e116ecec42277de81651c5dd0a5b", "2026-12-10"),
                          ("0952a7813e970d10ec1b978ee14dbf3c5f4b7b3c", "2026-12-10"),
                          ("c5c1b7a86986359ea27b17030918193082d6e93f", "2026-12-10"),
                          ("fe2cdcbe59f28f04d1c5953f69220855aebd5ed1", "2026-12-14"),
                          ("0a2430a01faced178dd2c3ba19855b392ddefff3", "2027-01-01")])
        self.assertTrue(all(gate.FULL_SHA.fullmatch(entry["sha"]) and entry["reason"] for entry in parsed["known_untracked"]))

    def test_the_table_is_read_from_a_real_range_by_main(self):
        git = GitCollectionTests.git
        with tempfile.TemporaryDirectory() as repo:
            git(self, repo, "init", "-q", "-b", "main")
            Path(repo, "README.md").write_text("x\n", encoding="utf-8")
            git(self, repo, "add", "README.md")
            git(self, repo, "commit", "-q", "-m", "init")
            git(self, repo, "tag", "v0")
            Path(repo, ".github").mkdir()
            Path(repo, ".github/ci.yml").write_text("a\n", encoding="utf-8")
            git(self, repo, "add", ".github/ci.yml")
            git(self, repo, "commit", "-q", "-m", "ci: 历史提交")
            old = git(self, repo, "rev-parse", "HEAD")
            head = old
            for known, expected in ((f"| {old} | 原因 | 2026-12-03 |", True), (f"| {old[:8]} | 原因 | 2026-12-03 |", False)):
                rules_file = Path(repo, "rules.md")
                rules_file.write_text(rules(known=known), encoding="utf-8")
                matrix_file = Path(repo, "matrix.md")
                matrix_file.write_text(matrix(passing_rows()), encoding="utf-8")
                output = io.StringIO()
                with contextlib.redirect_stdout(output):
                    gate.main(["--repo", repo, "--base", "v0", "--head", head, "--json", "--rules", str(rules_file),
                               "--matrix", str(matrix_file)])
                result = json.loads(output.getvalue())
                self.assertEqual(result["untracked_commits"], [] if expected else [old[:8]])
                self.assertEqual([item["sha"] for item in result["known_untracked"]["used"]], [old] if expected else [])


class FakeDifferenceTests(unittest.TestCase):
    def evaluate(self, diffs, extra_files=(gate.MATRIX_PATH,)):
        return gate.evaluate(v196_changes(extra_files), matrix(passing_rows(), diffs=diffs), rules())

    def test_accepted_needs_a_consent_date_and_unknown_states_fail(self):
        marker = f"| 无新增差异（核对于 {HEAD8} 2026-11-28） | — | — | 2026-11-28 | — |\n"
        self.assertEqual(self.evaluate(marker + "| 差异甲 | ACCEPTED | #1 | 2026-11-20 | 用户 2026-11-21 明确接受 |")
                         ["status"], "pass")
        self.assertEqual(self.evaluate(marker + "| 差异甲 | FIXED | #1 | 2026-11-20 | 已回灌 |")["status"], "pass")
        for row, expected in (("| 差异甲 | ACCEPTED | #1 | 2026-11-20 | 用户接受 |", "没有用户明确接受的日期"),
                              ("| 差异甲 | WONTFIX | #1 | 2026-11-20 | — |", "不是 OPEN/FIXED/ACCEPTED")):
            with self.subTest(row=row):
                result = self.evaluate(marker + row)
                self.assertEqual(result["status"], "fail")
                self.assertIn(expected, "\n".join(result["reasons"]))

    def test_an_open_difference_fails_even_without_fake_changes(self):
        changes = v196_changes([gate.MATRIX_PATH])
        changes["files"].remove("internal/catalog/default_catalog.json")
        text = matrix(passing_rows(), diffs="| 差异乙 | OPEN | #1 | 2026-11-20 | — |")
        result = gate.evaluate(changes, text, rules())
        self.assertEqual(result["areas"], [])
        self.assertEqual(result["reasons"], ["fake：已知差异仍是 OPEN：差异乙"])

    def test_a_missing_difference_section_fails(self):
        text = matrix(passing_rows()).split("## Fake 与真实的已知差异")[0]
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH, "docs/fake-register.md"]), text, rules())
        self.assertIn("fake：回归表缺少「Fake 与真实的已知差异」一节", result["reasons"])


class ParsingTests(unittest.TestCase):
    def test_cells_keep_escaped_pipes_and_strip_marks(self):
        self.assertEqual(gate.split_row(r"| A | `a \| b` | **OK** |"), ["A", "`a | b`", "**OK**"])
        self.assertEqual(gate.clean("**OK**"), "OK")
        self.assertEqual(gate.clean("`f5bc5e10 2026-11-28`"), "f5bc5e10 2026-11-28")

    def test_trailers_name_one_or_more_issues(self):
        self.assertEqual(gate.trailer_issues("x\n\nIssue: #704\nIssues: #1, #2\n提到 #9"), {704, 1, 2})

    def test_the_committed_rules_document_parses(self):
        parsed = gate.parse_rules((ROOT / gate.RULES_PATH).read_text(encoding="utf-8"))
        self.assertGreaterEqual(parsed["rules_version"], 1)
        self.assertTrue(all(entry["issue"] and entry["reason"] and entry["agreed"] for entry in parsed["exemptions"]))

    def test_the_rules_document_diffs_without_rename_detection(self):
        """#901: git hides a runtime file moved into docs/ unless renames are off, as the script has it."""
        text = (ROOT / gate.RULES_PATH).read_text(encoding="utf-8")
        self.assertNotRegex(text, r"git diff --name-only")
        self.assertIn("git diff --no-renames --name-only", text)

    def test_the_committed_exemptions_are_the_consented_docs_and_ci_issues(self):
        parsed = gate.parse_rules((ROOT / gate.RULES_PATH).read_text(encoding="utf-8"))
        agreed = {entry["issue"]: entry["agreed"] for entry in parsed["exemptions"]}
        for number in (777, 783):
            self.assertEqual(agreed.get(number), "2026-12-03")
        for number in (860, 864, 868):
            self.assertEqual(agreed.get(number), "2026-12-05")
        # The exemption covers an Issue whose files all sit in docs, scripts or CI (the files of #777 and #783 ...)
        docs_issue = ["AGENTS.md", "dev_ops.md", "docs/regression-matrix.md", "docs/release-gate.md",
                      "scripts/release-gate.py", "scripts/tests/test_release_gate.py", ".github/workflows/ci.yml"]
        self.assertEqual(gate.runtime_files(docs_issue), [])
        # ... but not one that also touches Catalog copy or frontend tests (#785, #787, #789).
        self.assertTrue(gate.runtime_files(["internal/catalog/default_catalog.json"]))
        self.assertEqual(gate.runtime_files([".github/workflows/ci.yml", "src/__tests__/ci-gate-parity.test.ts"]),
                         ["src/__tests__/ci-gate-parity.test.ts"])

    def test_committed_exemptions_clear_the_matrix_check_for_their_issues(self):
        parsed = gate.parse_rules((ROOT / gate.RULES_PATH).read_text(encoding="utf-8"))
        changes = v196_changes([gate.MATRIX_PATH, "docs/release-gate.md", ".github/workflows/ci.yml"])
        changes["commits"].insert(0, commit("b", "docs: 写明 fake\n\nIssue: #777", ["docs/release-gate.md"]))
        changes["commits"].insert(0, commit("c", "ci: 超时\n\nIssue: #783", [".github/workflows/ci.yml"]))
        for index, number in enumerate((860, 864, 868)):
            changes["commits"].insert(0, commit(f"d{index}", f"docs: 豁免\n\nIssue: #{number}", ["docs/release-gate.md"]))
        text = (ROOT / gate.RULES_PATH).read_text(encoding="utf-8")
        result = gate.evaluate(changes, matrix(passing_rows()), text)
        listed = (777, 783, 860, 864, 868)
        self.assertEqual([item["result"] for item in result["coverage"] if item["issue"] in listed], ["exempt"] * 5)
        # the table rows stay the record of the exemptions made before the rule turned automatic
        self.assertEqual(sorted(item["issue"] for item in result["exemptions"]["used"]), list(listed))
        self.assertEqual(result["exemptions"]["auto"], [])
        self.assertEqual(result["exemptions"]["invalid"], [])
        self.assertNotIn("回归表主表没有", "\n".join(r for r in result["reasons"] if "#777" in r or "#783" in r))

    def test_every_table_of_the_main_section_is_read(self):
        header = ("| ID | 功能 / 行为 | 来源 Issue | 验证层 | 命令或脚本 | 期望 | 状态 | 最后验证 | 证据 | 备注 |\n"
                  "|---|---|---|---|---|---|---|---|---|---|\n")
        row = "| {0} | 行为 | {1} | unit | `scripts/x.sh` | 通过 | OK | {2} 2026-11-28 | E1 | |\n"
        text = ("# 回归测试表\n\n## 2. 每次发布必跑\n\n| 顺序 | 时机 | 行 | 命令 |\n|---|---|---|---|\n"
                "| 1 | 合并前 | G1 | `scripts/x.sh` |\n\n## 3. 主表\n\n### 门禁\n\n" + header + row.format("G1", "#86", HEAD8)
                + "\n### 按功能的行为\n\n" + header + row.format("R-1", "#704、#705", HEAD8)
                + row.format("R-2", "#699, #691", HEAD8)
                + "\n### prod 发布后回归\n\n" + header + row.format("P1", "#2", HEAD8)
                + "\n## 4. Fake 与真实的已知差异\n\n| 差异 | 状态 | Issue | 记录日期 | 备注 |\n|---|---|---|---|---|\n"
                + "| 差异甲 | FIXED | #704 | 2026-11-28 | 已回灌 |\n")
        parsed = gate.parse_matrix(text)
        self.assertTrue(parsed["main_found"])
        self.assertEqual([row["id"] for row in parsed["rows"]], ["G1", "R-1", "R-2", "P1"])
        self.assertEqual(parsed["rows"][1]["issues"], [704, 705])
        self.assertEqual(parsed["rows"][2]["issues"], [691, 699])
        self.assertEqual([row["state"] for row in parsed["diff_rows"]], ["FIXED"])

    def test_the_committed_matrix_reads_every_main_table(self):
        text = (ROOT / gate.MATRIX_PATH).read_text(encoding="utf-8")
        parsed = gate.parse_matrix(text)
        main = text.split("## 3. 主表", 1)[1].split("\n## 4.", 1)[0]
        expected = len(re.findall(r"(?m)^\| (?!ID \||---)[^|]+\|", main))
        self.assertEqual(len(parsed["rows"]), expected)
        self.assertGreater(expected, 5)
        self.assertTrue(parsed["diff_rows"], "the difference section must be a table the gate reads")

    def test_a_table_inside_a_code_fence_is_not_a_heading_boundary(self):
        text = "## 豁免清单\n\n```\n# not a heading\n```\n\n| Issue | 理由 | 用户同意日期 |\n|---|---|---|\n| #1 | r | 2026-11-28 |\n"
        self.assertEqual(gate.parse_rules(text)["exemptions"][0]["issue"], 1)


OLD = OLD8 + "0" * 32


def revision(ancestor=True, runtime=(), sha=OLD, error=None, fake=()):
    return {"sha": sha, "ancestor": ancestor, "runtime": list(runtime), "fake": list(fake), "error": error}


class RevisionValidityTests(unittest.TestCase):
    """#718: a row verified at an ancestor stays current while only docs, scripts and CI changed since."""

    def evaluate(self, revisions, rows=None):
        rows = rows or passing_rows(last=f"{OLD8} 2026-11-27")
        return gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(), revisions=revisions)

    def test_an_ancestor_with_only_docs_and_scripts_changes_since_is_current(self):
        result = self.evaluate({OLD8: revision()})
        self.assertEqual(result["status"], "pass", result["reasons"])

    def test_an_ancestor_with_runtime_changes_since_is_stale(self):
        result = self.evaluate({OLD8: revision(runtime=["src/components/studio/card.tsx"])})
        self.assertEqual(result["status"], "fail")
        self.assertIn(f"R-003 最后验证于 {OLD8}，此后到候选 {HEAD8} 改了运行产物：src/components/studio/card.tsx",
                      "\n".join(result["reasons"]))

    def test_a_change_to_tests_alone_keeps_an_acceptance_result_but_not_a_unit_or_ci_one(self):
        tests = ["internal/app/a_test.go", "src/__tests__/b.test.ts", "src/components/c.test.tsx"]
        not_tests = ["internal/app/testdata/a.json", "src/lib/test-utils.ts", "internal/app/latest.go"]

        def reason(layer, evidence, runtime):
            row = {"id": "R-1", "last": (OLD8, "2027-01-01"), "layer": layer, "evidence": evidence}
            return gate.stale(row, HEAD, {OLD8: revision(runtime=runtime)})

        for layer in ("dev-test-fake", "dev-test-live-chat", "prod-readonly", "fake-stack"):
            self.assertIsNone(reason(layer, "E1", tests), layer)
            for path in not_tests:
                self.assertIn(path, reason(layer, "E1", tests + [path]))
        for layer, evidence in (("unit", "CI"), ("unit", "E1"), ("unit、dev-test-fake", "CI、E1"), ("", "E1")):
            self.assertIn(tests[0], reason(layer, evidence, tests))
        # The CI result itself never carries over a change to tests.
        self.assertIsNone(gate.ci_basis(OLD, HEAD, {OLD8: revision(runtime=tests)}))

    def test_the_kept_v1104_samples_count_from_the_agreed_revision_and_no_other_row_does(self):
        product, last = ["internal/providers/tripo/adapter.go"], ("47157cf2", "2026-12-31")

        def reason(name, kept_runtime, last=last):
            row = {"id": name, "last": last, "layer": "dev-test-live-chat", "evidence": "E82"}
            return gate.stale(row, HEAD, {last[0]: revision(runtime=product), "e8d0733e": revision(runtime=kept_runtime)})

        for name in ("R-699d", "R-709-4"):
            self.assertIsNone(reason(name, []))
            self.assertIn(product[0], reason(name, product))
            self.assertIn(product[0], reason(name, [], last=(OLD8, "2026-12-31")))
        self.assertIn(product[0], reason("R-751-1", []))
        rows = {"rows": [{"id": "R-699d", "last": last}], "no_new_diff": []}
        self.assertEqual(gate.revision_refs(rows, HEAD), ["47157cf2", "e8d0733e"])

    def test_a_revision_that_is_not_an_ancestor_or_does_not_resolve_is_stale(self):
        result = self.evaluate({OLD8: revision(ancestor=False)})
        self.assertIn(f"最后验证于 {OLD8}，不是候选 {HEAD8} 的祖先", "\n".join(result["reasons"]))
        result = self.evaluate({OLD8: revision(sha=None, ancestor=False, error="ambiguous or unknown")})
        self.assertIn(f"最后验证于 {OLD8}，无法解析为本仓库的提交：ambiguous or unknown", "\n".join(result["reasons"]))
        self.assertEqual(self.evaluate({})["status"], "fail")

    def test_the_candidate_itself_needs_no_lookup(self):
        self.assertEqual(self.evaluate({}, rows=passing_rows())["status"], "pass")

    def test_the_user_guide_is_a_runtime_artifact(self):
        """#1470: docs/guide is built into the /help page."""
        self.assertEqual(gate.runtime_files(["docs/guide/README.md", "docs/guide/images/a.webp", "docs/product.md"]),
                         ["docs/guide/README.md", "docs/guide/images/a.webp"])

    def test_runtime_files_is_the_exemption_rule(self):
        files = ["docs/a.md", "README.md", "scripts/x.py", ".github/w.yml", ".claude/a.md", "src/a.ts",
                 "internal/x/README.md", "go.mod"]
        self.assertEqual(gate.runtime_files(files), ["go.mod", "internal/x/README.md", "src/a.ts"])

    def test_agent_instruction_files_and_gitignore_are_not_runtime_artifacts(self):
        # Maintainer, 2026-11-30 ("不算，排除"): they never enter the image.
        files = ["AGENTS.md", "pkg/AGENTS.md", "app/sub/AGENTS.md", ".gitignore", "web/.gitignore"]
        self.assertEqual(gate.runtime_files(files), [])
        # Only the exact file names count: look-alikes and other files in the same directories stay runtime.
        other = ["pkg/AGENTS.md.bak", "pkg/NOT-AGENTS.md", "internal/x.go", "gitignore", ".dockerignore"]
        self.assertEqual(gate.runtime_files(other + files), sorted(other))

    def test_the_fake_upstream_program_is_not_a_runtime_artifact(self):
        # Maintainer, 2026-11-30: the fake is a separate program, unrelated to the product itself.
        fake = ["internal/testutil/fakeupstream/jimeng/fake.go", "internal/testutil/fakeupstream/register/register.json",
                "Dockerfile.fake-upstream", "docker-compose.go-fake-upstream.yml"]
        self.assertEqual(gate.runtime_files(fake), [])
        # Everything else under internal/testutil, the mixed-form compose file and the product Dockerfile stay runtime.
        other = ["internal/testutil/other/x.go", "docker-compose.go-mixed-upstream.yml", "Dockerfile.go-runtime"]
        self.assertEqual(gate.runtime_files(other + fake), sorted(other))


class NoNewDifferenceLineTests(unittest.TestCase):
    """#1227: the matrix cannot name its own revision, so a "无新增差异" line checked at an ancestor counts while
    neither a runtime file nor a file of the fake areas changed since."""

    BASIS = "祖先且此后无运行产物与 fake 范围变化"

    def evaluate(self, revisions, diffs=None, extra_files=(gate.MATRIX_PATH,)):
        text = matrix(passing_rows(), head8=OLD8) if diffs is None else matrix(passing_rows(), diffs=diffs)
        return gate.evaluate(v196_changes(extra_files), text, rules(), revisions=revisions)

    def since(self, *files, **changes):
        """What inspect_revisions records for an ancestor when `files` changed between it and the candidate."""
        return {OLD8: revision(runtime=gate.runtime_files(files), fake=gate.fake_area_files(files), **changes)}

    def line(self, revision8, date):
        return f"| 无新增差异（核对于 {revision8} {date}） | — | — | {date} | — |"

    def test_a_line_checked_at_an_ancestor_with_only_docs_and_scripts_changes_since_counts(self):
        result = self.evaluate(self.since("docs/regression-matrix.md", "scripts/release-gate.py", ".github/workflows/ci.yml"))
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["fake"]["no_new_diff"], [f"{OLD8} 2026-11-28"])
        self.assertEqual(result["fake"]["no_new_diff_checks"],
                         [{"revision": OLD8, "date": "2026-11-28", "valid": True, "basis": self.BASIS, "problem": None}])
        self.assertIn(f"无新增差异核对行 {OLD8} 2026-11-28（{self.BASIS}）", gate.render(result))

    def test_a_fake_provider_or_catalog_change_since_does_not_count_and_names_the_file(self):
        for path in ("internal/testutil/fakeupstream/tripo/fake.go", "internal/providers/tripo/adapter.go",
                     "internal/catalog/default_catalog.json"):
            with self.subTest(path=path):
                result = self.evaluate(self.since("docs/a.md", path))
                self.assertEqual(result["status"], "fail")
                # The file is named once, although a Provider or Catalog file is a runtime file as well.
                self.assertEqual(result["reasons"], [
                    f"fake：改动了 catalog，但 fake 登记表没有修改，回归表的「无新增差异」核对行对候选 {HEAD8} 都无效",
                    f"fake：「无新增差异」核对于 {OLD8}，此后到候选 {HEAD8} 改了 fake 上游、Provider 或 Catalog：{path}"])
                check = result["fake"]["no_new_diff_checks"][0]
                self.assertEqual((check["valid"], check["basis"]), (False, None))
                self.assertIn(f"无新增差异核对行 {OLD8} 2026-11-28（对候选无效）", gate.render(result))

    def test_the_fake_upstream_is_caught_although_it_is_not_a_runtime_artifact(self):
        path = "internal/testutil/fakeupstream/jimeng/fake.go"
        self.assertEqual((gate.runtime_files([path]), gate.fake_area_files([path])), ([], [path]))
        files = ["internal/catalog/default_catalog.json", "internal/catalog/other.json", "internal/providers/a/b.go",
                 "internal/testutil/fakeupstream/register/register.json", "internal/testutil/other/x.go",
                 "docs/fake-register.md", "Dockerfile.fake-upstream", "src/a.ts"]
        self.assertEqual(gate.fake_area_files(files), ["internal/catalog/default_catalog.json", "internal/providers/a/b.go",
                                                       "internal/testutil/fakeupstream/register/register.json"])

    def test_another_runtime_change_since_does_not_count(self):
        result = self.evaluate(self.since("src/components/studio/card.tsx"))
        self.assertEqual(result["status"], "fail")
        self.assertIn(f"fake：「无新增差异」核对于 {OLD8}，此后到候选 {HEAD8} 改了运行产物：src/components/studio/card.tsx",
                      result["reasons"])
        # Both kinds since the line: the fake areas first, then the remaining runtime files; five names at most.
        result = self.evaluate(self.since("internal/providers/a.go", *(f"src/{n}.ts" for n in range(6))))
        self.assertIn(f"fake：「无新增差异」核对于 {OLD8}，此后到候选 {HEAD8} 改了 fake 上游、Provider 或 Catalog："
                      "internal/providers/a.go；改了运行产物：src/0.ts, src/1.ts, src/2.ts, src/3.ts, src/4.ts 等",
                      result["reasons"])

    def test_a_revision_that_does_not_resolve_or_is_not_an_ancestor_does_not_count(self):
        unchecked = revision()
        del unchecked["fake"]
        cases = (
            ({OLD8: revision(sha=None, ancestor=False, error="ambiguous or unknown")}, "无法解析为本仓库的提交：ambiguous or unknown"),
            ({}, "无法解析为本仓库的提交：未核对"),
            (None, "无法解析为本仓库的提交：未核对"),
            ({OLD8: revision(ancestor=False)}, f"不是候选 {HEAD8} 的祖先"),
            # The same tree on another branch is a basis for CI rows only (#957), not for this line.
            ({OLD8: {**revision(ancestor=False), "tree_same": True}}, f"不是候选 {HEAD8} 的祖先"),
            ({OLD8: revision(ancestor=False, error="bad object")}, f"无法核对与候选 {HEAD8} 的差异：bad object"),
            ({OLD8: unchecked}, f"未核对此后到候选 {HEAD8} 的 fake 上游、Provider 与 Catalog 变化"),
        )
        for revisions, expected in cases:
            with self.subTest(expected=expected):
                result = self.evaluate(revisions)
                self.assertEqual(result["status"], "fail")
                self.assertIn(f"fake：「无新增差异」核对于 {OLD8}，{expected}", result["reasons"])
                self.assertIn("fake 登记表没有修改", "\n".join(result["reasons"]))

    def test_the_candidate_itself_still_counts_without_a_lookup(self):
        result = self.evaluate({}, diffs=self.line(HEAD8, "2026-11-28"))
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["fake"]["no_new_diff_checks"],
                         [{"revision": HEAD8, "date": "2026-11-28", "valid": True, "basis": "候选本身", "problem": None}])
        self.assertIn(f"无新增差异核对行 {HEAD8} 2026-11-28（候选本身）", gate.render(result))

    def test_a_register_change_or_no_fake_change_needs_no_valid_line(self):
        for extra in ("docs/fake-register.md", "internal/testutil/fakeupstream/register/register.json"):
            with self.subTest(register=extra):
                # The line names a revision nobody looked up: it is reported as invalid, but nothing asks for it.
                result = self.evaluate({}, extra_files=(gate.MATRIX_PATH, extra))
                self.assertEqual(result["status"], "pass", result["reasons"])
                self.assertEqual(result["fake"]["register_changed"], [extra])
                self.assertFalse(result["fake"]["no_new_diff_checks"][0]["valid"])
        changes = v196_changes([gate.MATRIX_PATH])
        changes["files"].remove("internal/catalog/default_catalog.json")
        result = gate.evaluate(changes, matrix(passing_rows(), head8=OLD8), rules())
        self.assertEqual((result["areas"], result["status"]), ([], "pass"), result["reasons"])

    def test_without_any_line_the_reason_asks_for_one(self):
        result = self.evaluate({OLD8: revision()}, diffs="")
        self.assertEqual(result["reasons"], ["fake：改动了 catalog，但 fake 登记表没有修改，回归表也没有"
                                             "「无新增差异（核对于 <revision 前 8 位> <日期>）」一行"])
        self.assertEqual(result["fake"]["no_new_diff_checks"], [])
        self.assertIn("无新增差异核对行 无", gate.render(result))

    def test_any_one_valid_line_is_enough_and_every_invalid_line_says_why(self):
        other = "0123abcd"
        lines = "\n".join((self.line(OLD8, "2026-11-27"), self.line(other, "2026-11-26")))
        revisions = {**self.since("internal/testutil/fakeupstream/tripo/fake.go"),
                     other: revision(sha=None, ancestor=False, error="不存在或前缀不唯一")}
        result = self.evaluate(revisions, diffs=lines)
        self.assertEqual(result["reasons"], [
            f"fake：改动了 catalog，但 fake 登记表没有修改，回归表的「无新增差异」核对行对候选 {HEAD8} 都无效",
            f"fake：「无新增差异」核对于 {OLD8}，此后到候选 {HEAD8} 改了 fake 上游、Provider 或 Catalog："
            "internal/testutil/fakeupstream/tripo/fake.go",
            f"fake：「无新增差异」核对于 {other}，无法解析为本仓库的提交：不存在或前缀不唯一"])
        # The same two invalid lines next to one checked at a clean ancestor: that one is enough.
        result = self.evaluate({**revisions, other: revision(sha=other + "0" * 32)}, diffs=lines)
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual([(check["revision"], check["valid"], check["basis"]) for check in result["fake"]["no_new_diff_checks"]],
                         [(OLD8, False, None), (other, True, self.BASIS)])
        self.assertEqual(result["fake"]["no_new_diff"], [f"{OLD8} 2026-11-27", f"{other} 2026-11-26"])

    def test_the_revisions_of_the_lines_are_looked_up_with_those_of_the_rows(self):
        other = "0123abcd"
        parsed = gate.parse_matrix(matrix(passing_rows(last=f"{OLD8} 2026-11-27"), head8=other))
        self.assertEqual(gate.revision_refs(parsed, HEAD), [other, OLD8])
        self.assertEqual(gate.revision_refs(gate.parse_matrix(matrix(passing_rows())), HEAD), [])


class UnitCITests(unittest.TestCase):
    """#718: a unit row may cite CI; the host-ci/gates status of its revision must then be success."""

    def evaluate(self, ci, last=f"{HEAD8} 2026-11-28", revisions=None, layer="unit"):
        rows = passing_rows()[:2] + [("R-003", "#691", "OK", last, "CI", layer)]
        return gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(), revisions=revisions, ci=ci)

    def test_ci_evidence_passes_on_a_successful_gates_status(self):
        self.assertEqual(self.evaluate({HEAD: {"state": "success", "error": None}})["status"], "pass")
        result = self.evaluate({OLD: {"state": "success", "error": None}}, last=f"{OLD8} 2026-11-27",
                               revisions={OLD8: revision()})
        self.assertEqual(result["status"], "pass", result["reasons"])

    def test_ci_evidence_fails_on_a_failed_missing_or_unreadable_status(self):
        cases = {"host-ci/gates 是 failure": {HEAD: {"state": "failure", "error": None}},
                 "没有 host-ci/gates 状态": {HEAD: {"state": None, "error": None}},
                 "gh 不可用": {HEAD: {"state": None, "error": "gh 不可用"}},
                 "未查询": {}}
        for expected, ci in cases.items():
            with self.subTest(expected=expected):
                result = self.evaluate(ci)
                self.assertEqual(result["status"], "fail")
                self.assertIn(f"R-003 的证据是 CI，但 {HEAD8}", "\n".join(result["reasons"]))
                self.assertIn(expected, "\n".join(result["reasons"]))

    def test_ci_rows_name_the_revisions_to_query(self):
        rows = passing_rows()[:2] + [("R-003", "#691", "OK", f"{OLD8} 2026-11-27", "CI", "unit"),
                                     ("R-004", "#691", "OK", f"{OLD8} 2026-11-27", "CI", "unit"),
                                     ("R-005", "#691", "OK", f"{HEAD8} 2026-11-27", "CI", "L1")]
        parsed = gate.parse_matrix(matrix(rows))
        self.assertEqual(gate.ci_revisions(parsed, HEAD, {OLD8: revision()}), [OLD])
        self.assertEqual(gate.revision_refs(parsed, HEAD), [OLD8])

    def test_the_status_file_replaces_the_network_and_each_revision_is_read_once(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder, "statuses.json")
            path.write_text(json.dumps({HEAD: "success", OLD8: "failure"}), encoding="utf-8")
            states = gate.ci_states([HEAD, OLD, "c" * 40], {"RELEASE_GATE_STATUS_FILE": str(path)})
        self.assertEqual((states[HEAD]["state"], states[HEAD]["error"], states[HEAD]["path"]),
                         ("success", None, gate.PATH_HOST))
        self.assertEqual((states[OLD]["state"], states[OLD]["error"], states[OLD]["path"]), ("failure", None, None))
        self.assertEqual((states["c" * 40]["state"], states["c" * 40]["error"]), (None, None))
        calls = []
        states = gate.ci_states([HEAD, HEAD, OLD], {}, fetch=lambda sha: calls.append(sha) or "success")
        self.assertEqual(calls, [HEAD, OLD])
        self.assertEqual(states[OLD]["state"], "success")

    def test_a_status_file_entry_can_be_the_docs_fast_path_success_and_then_is_no_ci_evidence(self):
        # #1167: an object entry is read like a gh status, so the lightweight docs-only success is no full gates evidence.
        docs = {"state": "success", "description": f"{gate.DOCS_FAST_PATH_PREFIX}：只跑了公开快照与相关文档测试"}
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder, "statuses.json")
            path.write_text(json.dumps({HEAD: docs, OLD8: {"state": "success", "description": "gates passed"},
                                        "d" * 40: {"state": "failure", "description": gate.DOCS_FAST_PATH_PREFIX},
                                        "e" * 40: "success"}), encoding="utf-8")
            states = gate.ci_states([HEAD, OLD, "d" * 40, "e" * 40], {"RELEASE_GATE_STATUS_FILE": str(path)})
        self.assertEqual((states[HEAD]["state"], states[HEAD]["path"]), (gate.DOCS_FAST_PATH_STATE, None))
        self.assertEqual((states[OLD]["state"], states[OLD]["path"]), ("success", gate.PATH_HOST))
        self.assertEqual(states["d" * 40]["state"], "failure")
        self.assertEqual((states["e" * 40]["state"], states["e" * 40]["path"]), ("success", gate.PATH_HOST))
        rows = passing_rows()[:2] + [("R-003", "#691", "OK", f"{HEAD8} 2026-12-11", "CI", "unit")]
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(), ci={HEAD: states[HEAD]})
        self.assertEqual(result["status"], "fail")
        self.assertIn("host-ci/gates 是 docs-fast-path", "\n".join(result["reasons"]))

    def test_without_a_status_file_and_without_gh_the_state_is_an_error(self):
        with mock.patch.object(gate.shutil, "which", return_value=None):
            states = gate.ci_states([HEAD], {})
        self.assertIsNone(states[HEAD]["state"])
        self.assertIn("gh 不可用", states[HEAD]["error"])

    def test_the_latest_gates_status_is_taken_from_the_statuses_list(self):
        listing = [{"context": "host-ci/workflows", "state": "success"},
                   {"context": "host-ci/gates", "state": "failure"},
                   {"context": "host-ci/gates", "state": "success"}]
        self.assertEqual(gate.latest_gates_state(listing), "failure")
        self.assertIsNone(gate.latest_gates_state([]))
        self.assertEqual(gate.repository_slug("https://github.com/LeXwDeX/Plinth.git"), "LeXwDeX/Plinth")
        self.assertEqual(gate.repository_slug("git@github.com:owner/name.git"), "owner/name")


class CIPathTests(unittest.TestCase):
    """#957 fallback chain: a successful ci.yml run (self-built or GitHub-hosted runner) or the dev-test host CI status is
    CI evidence; the receipt names the path; failed, cancelled, other-tree and runtime-changed evidence still fails."""

    def states(self, statuses=None, runs=None):
        with tempfile.TemporaryDirectory() as folder:
            env = {}
            if statuses is not None:
                Path(folder, "statuses.json").write_text(json.dumps(statuses), encoding="utf-8")
                env["RELEASE_GATE_STATUS_FILE"] = str(Path(folder, "statuses.json"))
            if runs is not None:
                Path(folder, "runs.json").write_text(json.dumps(runs), encoding="utf-8")
                env["RELEASE_GATE_RUNS_FILE"] = str(Path(folder, "runs.json"))
            return gate.ci_states([HEAD, OLD], env)

    def one_run(self, conclusion="success", runner="self-hosted", status="completed"):
        return [{"status": status, "conclusion": conclusion, "runner": runner}]

    def evaluate(self, ci, info=None, last=None):
        rows = passing_rows()[:2] + [("R-003", "#691", "OK", last or f"{OLD8} 2026-12-08", "CI", "unit")]
        return gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(),
                             revisions={OLD8: info or revision()}, ci=ci)

    def test_each_of_the_three_paths_passes_and_is_named_in_the_receipt(self):
        cases = {gate.PATH_SELF_HOSTED: self.states(runs={OLD: self.one_run()}),
                 gate.PATH_HOST: self.states(statuses={OLD: "success"}),
                 gate.PATH_HOSTED: self.states(runs={OLD: self.one_run(runner="github-hosted")}),
                 gate.PATH_UNKNOWN: self.states(runs={OLD: self.one_run(runner=None)})}
        for path, states in cases.items():
            with self.subTest(path=path):
                self.assertEqual(states[OLD]["path"], path)
                result = self.evaluate({OLD: states[OLD]})
                self.assertEqual(result["status"], "pass", result["reasons"])
                self.assertEqual(result["ci_evidence"][0]["path"], path)
                self.assertIn(f"路径 {path}；依据 祖先且无运行产物变化", gate.render(result))

    def test_a_run_on_the_same_tree_passes_and_the_preferred_path_is_named_when_several_succeeded(self):
        states = self.states(statuses={OLD: "success"}, runs={OLD: self.one_run(runner="github-hosted")})
        self.assertEqual(states[OLD]["path"], gate.PATH_HOST)
        states = self.states(statuses={OLD: "success"}, runs={OLD: self.one_run()})
        self.assertEqual(states[OLD]["path"], gate.PATH_SELF_HOSTED)
        result = self.evaluate({OLD: states[OLD]}, info={**revision(ancestor=False), "tree_same": True})
        self.assertEqual((result["status"], result["ci_evidence"][0]["basis"]), ("pass", "同树"))

    def test_a_failed_cancelled_or_unfinished_run_fails_and_names_the_workflow(self):
        for conclusion, status, expected in (("failure", "completed", "failure"), ("cancelled", "completed", "cancelled"),
                                             (None, "in_progress", "in_progress")):
            with self.subTest(conclusion=conclusion, status=status):
                states = self.states(runs={OLD: self.one_run(conclusion=conclusion, status=status)})
                self.assertEqual((states[OLD]["state"], states[OLD]["path"]), (expected, None))
                result = self.evaluate({OLD: states[OLD]})
                self.assertEqual(result["status"], "fail")
                self.assertIn(f"ci.yml 手动运行 是 {expected}，不是 success", "\n".join(result["reasons"]))
                self.assertIsNone(result["ci_evidence"][0]["path"])

    def test_a_failed_status_is_overridden_only_by_a_successful_run_of_the_same_revision(self):
        states = self.states(statuses={OLD: "failure"}, runs={OLD: self.one_run()})
        self.assertEqual((states[OLD]["state"], states[OLD]["path"]), ("success", gate.PATH_SELF_HOSTED))
        states = self.states(statuses={OLD: "failure"}, runs={OLD: self.one_run(conclusion="cancelled")})
        self.assertEqual((states[OLD]["state"], states[OLD]["source"]), ("failure", "host-ci/gates"))

    def test_runtime_changes_and_other_trees_still_fail_whatever_the_path(self):
        ok = {OLD: {"state": "success", "error": None, "path": gate.PATH_SELF_HOSTED}}
        result = self.evaluate(ok, info={**revision(runtime=["internal/a.go"]), "tree_same": False})
        self.assertIn("改了运行产物：internal/a.go", "\n".join(result["reasons"]))
        result = self.evaluate(ok, info=revision(ancestor=False))
        self.assertIn("不是候选", "\n".join(result["reasons"]))
        self.assertIsNone(result["ci_evidence"][0]["basis"])

    def test_with_only_a_status_file_the_runs_are_not_read_and_unreadable_files_are_errors(self):
        called = []
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder, "statuses.json")
            path.write_text(json.dumps({HEAD: "success"}), encoding="utf-8")
            states = gate.ci_states([HEAD], {"RELEASE_GATE_STATUS_FILE": str(path)},
                                    runs_fetch=lambda sha: called.append(sha) or self.one_run())
        self.assertEqual((called, states[HEAD]["path"]), ([], gate.PATH_HOST))
        states = gate.ci_states([HEAD], {"RELEASE_GATE_RUNS_FILE": "/nonexistent/runs.json"})
        self.assertIsNone(states[HEAD]["state"])
        self.assertIn("RELEASE_GATE_RUNS_FILE 不可读", states[HEAD]["error"])

    def test_gh_reads_are_injectable_and_a_failing_read_is_an_error_not_a_pass(self):
        states = gate.ci_states([HEAD, OLD], {}, fetch=lambda sha: None,
                                runs_fetch=lambda sha: self.one_run(runner="github-hosted") if sha == OLD else [])
        self.assertEqual(states[OLD]["path"], gate.PATH_HOSTED)
        self.assertEqual((states[HEAD]["state"], states[HEAD]["error"]), (None, None))

        def broken(sha):
            raise gate.UsageError("gh api 失败")
        states = gate.ci_states([HEAD], {}, fetch=broken, runs_fetch=broken)
        self.assertIsNone(states[HEAD]["state"])
        self.assertIn("gh api 失败", states[HEAD]["error"])
        # A path that could not be read may hold the success: its failure is reported, not hidden behind the other path.
        states = gate.ci_states([HEAD], {}, fetch=lambda sha: "failure", runs_fetch=broken)
        self.assertIn("gh api 失败", states[HEAD]["error"])

    def test_gh_runs_of_another_commit_or_event_are_not_evidence(self):
        listing = {"workflow_runs": [
            {"id": 1, "head_sha": OLD, "event": "workflow_dispatch", "status": "completed", "conclusion": "success"},
            {"id": 2, "head_sha": HEAD, "event": "push", "status": "completed", "conclusion": "success"},
            {"id": 3, "head_sha": HEAD, "event": "workflow_dispatch", "status": "completed", "conclusion": "failure"}]}
        replies = {"runs": listing, "jobs": {"jobs": [{"labels": ["self-hosted", "Linux", "X64", "azure-f16"]}]}}

        def gh(command, **kwargs):
            body = replies["jobs" if "/jobs" in command[-1] else "runs"]
            return subprocess.CompletedProcess(command, 0, json.dumps(body).encode("utf-8"), b"")
        with mock.patch.object(gate, "git", return_value="https://github.com/o/r.git"), \
                mock.patch.object(gate.subprocess, "run", side_effect=gh):
            runs = gate.gh_runs_fetch("/repo")(HEAD)
        self.assertEqual(runs, [{"status": "completed", "conclusion": "failure", "runner": None}])
        self.assertEqual(gate.runs_result(runs), ("failure", None))

    def test_a_malformed_gh_runs_reply_is_a_read_error_not_a_crash(self):
        replies = [[], {"workflow_runs": "x"}, {"workflow_runs": [1]},
                   {"workflow_runs": [{"head_sha": HEAD, "event": "workflow_dispatch", "status": "completed",
                                       "conclusion": "success"}]}]
        for reply in replies:
            with self.subTest(reply=reply):
                def gh(command, **kwargs):
                    return subprocess.CompletedProcess(command, 0, json.dumps(reply).encode("utf-8"), b"")
                with mock.patch.object(gate, "git", return_value="https://github.com/o/r.git"), \
                        mock.patch.object(gate.subprocess, "run", side_effect=gh):
                    states = gate.ci_states([HEAD], {}, fetch=lambda sha: None, runs_fetch=gate.gh_runs_fetch("/repo"))
                self.assertIsNone(states[HEAD]["state"])
                self.assertTrue(states[HEAD]["error"])

    def test_a_malformed_gh_statuses_reply_is_a_read_error_not_a_crash(self):
        for reply in ({"message": "Not Found"}, ["x"]):
            with self.subTest(reply=reply):
                def gh(command, **kwargs):
                    return subprocess.CompletedProcess(command, 0, json.dumps(reply).encode("utf-8"), b"")
                with mock.patch.object(gate, "git", return_value="https://github.com/o/r.git"), \
                        mock.patch.object(gate.subprocess, "run", side_effect=gh):
                    states = gate.ci_states([HEAD], {}, fetch=gate.gh_fetch("/repo"), runs_fetch=lambda sha: [])
                self.assertIsNone(states[HEAD]["state"])
                self.assertIn("不是对象列表", states[HEAD]["error"])

    def test_an_unreadable_status_file_is_a_read_error_of_its_path_only(self):
        with tempfile.TemporaryDirectory() as folder:
            Path(folder, "runs.json").write_text(json.dumps({OLD: self.one_run()}), encoding="utf-8")
            env = {"RELEASE_GATE_STATUS_FILE": "/nonexistent/statuses.json",
                   "RELEASE_GATE_RUNS_FILE": str(Path(folder, "runs.json"))}
            states = gate.ci_states([HEAD, OLD], env)
        self.assertEqual((states[OLD]["state"], states[OLD]["path"]), ("success", gate.PATH_SELF_HOSTED))
        self.assertIsNone(states[HEAD]["state"])
        self.assertIn("RELEASE_GATE_STATUS_FILE 不可读", states[HEAD]["error"])

    def test_a_missing_result_names_the_path_that_was_not_read(self):
        states = self.states(statuses={})
        result = self.evaluate({OLD: states[OLD]})
        self.assertIn("未读取：ci.yml 运行", "\n".join(result["reasons"]))

    def test_the_runner_of_a_job_comes_from_its_labels(self):
        self.assertEqual(gate.runner_kind(["self-hosted", "Linux", "X64", "azure-f16"]), "self-hosted")
        self.assertEqual(gate.runner_kind(["ubuntu-latest"]), "github-hosted")
        self.assertIsNone(gate.runner_kind(["windows-latest"]))


class SameTreeCITests(unittest.TestCase):
    """#957: CI evidence on a commit with the candidate's tree counts; the receipt names the basis; nothing else is relaxed."""

    def evaluate(self, info, layer="unit", evidence="CI", ci_state="success"):
        rows = passing_rows()[:2] + [("R-003", "#691", "OK", f"{OLD8} 2026-12-07", evidence, layer)]
        return gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(), revisions={OLD8: info},
                             ci={OLD: {"state": ci_state, "error": None, "path": gate.PATH_HOST}})

    def same_tree(self, **fields):
        return {**revision(ancestor=False), "tree_same": True, **fields}

    def test_a_ci_row_on_a_commit_with_the_same_tree_passes_even_when_it_is_not_an_ancestor(self):
        result = self.evaluate(self.same_tree())
        self.assertEqual(result["status"], "pass", result["reasons"])
        (item,) = result["ci_evidence"]
        self.assertEqual((item["candidate"], item["ci_sha"], item["basis"], item["state"], item["rows"]),
                         (HEAD, OLD, "同树", "success", ["R-003"]))
        text = gate.render(result)
        self.assertIn(f"候选 {HEAD}；CI 所在 {OLD}；状态 success；路径 {gate.PATH_HOST}；依据 同树", text)

    def test_the_same_tree_still_needs_a_successful_gates_status(self):
        for state in ("failure", None):
            with self.subTest(state=state):
                result = self.evaluate(self.same_tree(), ci_state=state)
                self.assertEqual(result["status"], "fail")
                self.assertIn(f"R-003 的证据是 CI，但 {OLD8}", "\n".join(result["reasons"]))

    def test_the_same_tree_does_not_stand_in_for_other_evidence_or_a_different_tree(self):
        # Not a CI row: the rule of #718 (ancestor, no runtime change) is unchanged.
        result = self.evaluate(self.same_tree(), layer="L1", evidence="冒烟日志")
        self.assertIn(f"最后验证于 {OLD8}，不是候选 {HEAD8} 的祖先", "\n".join(result["reasons"]))
        # A CI row on a commit with another tree that is not an ancestor still fails.
        result = self.evaluate(revision(ancestor=False))
        self.assertIn(f"最后验证于 {OLD8}，不是候选 {HEAD8} 的祖先", "\n".join(result["reasons"]))
        self.assertEqual(result["ci_evidence"][0]["basis"], None)
        self.assertIn("依据 不成立", gate.render(result))

    def test_a_runtime_change_since_the_ci_commit_still_fails_and_an_ancestor_is_named_as_such(self):
        result = self.evaluate({**revision(runtime=["internal/a.go"]), "tree_same": False})
        self.assertEqual(result["status"], "fail")
        self.assertIn("改了运行产物：internal/a.go", "\n".join(result["reasons"]))
        self.assertIsNone(result["ci_evidence"][0]["basis"])
        result = self.evaluate(revision())
        self.assertEqual((result["status"], result["ci_evidence"][0]["basis"]), ("pass", "祖先且无运行产物变化"))

    def test_the_candidate_itself_is_named_as_such(self):
        rows = passing_rows()[:2] + [("R-003", "#691", "OK", f"{HEAD8} 2026-12-08", "CI", "unit")]
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(),
                               ci={HEAD: {"state": "success", "error": None}})
        self.assertEqual(result["ci_evidence"][0]["basis"], "候选本身")


class DocsFastPathStatusTests(unittest.TestCase):
    """#963: a host-ci/gates success written by the docs fast path ran no full gates and is no CI evidence."""

    FULL = "12/12 gates passed (verify-local --race, clean container); tree=0123456789ab"
    DOCS = "纯文档轻量通道，未跑完整门禁: 2/2 checks passed (public snapshot, git diff --check); tree=0123456789ab"
    DOCS_TESTS = "纯文档轻量通道（含相关测试），未跑完整门禁: 3/3 checks passed (public snapshot, git diff --check, 1 test targets)"

    def listing(self, *statuses):
        return [{"context": "host-ci/gates", "state": state, "description": description}
                for state, description in statuses]

    def test_the_prefix_is_the_one_host_ci_compares(self):
        source = (ROOT / "scripts/host-ci/run.py").read_text(encoding="utf-8")
        self.assertEqual(re.search(r"DOCS_STATUS_PREFIX = '([^']+)'", source)[1], gate.DOCS_FAST_PATH_PREFIX)
        for label in (self.DOCS, self.DOCS_TESTS):
            self.assertTrue(label.startswith(gate.DOCS_FAST_PATH_PREFIX))

    def test_a_docs_fast_path_success_is_not_a_success(self):
        for description in (self.DOCS, self.DOCS_TESTS):
            with self.subTest(description=description[:20]):
                state = gate.latest_gates_state(self.listing(("success", description)))
                self.assertEqual(state, gate.DOCS_FAST_PATH_STATE)
                self.assertNotEqual(state, "success")

    def test_a_full_gates_success_and_other_states_are_unchanged(self):
        self.assertEqual(gate.latest_gates_state(self.listing(("success", self.FULL))), "success")
        self.assertEqual(gate.latest_gates_state([{"context": "host-ci/gates", "state": "success"}]), "success")
        self.assertEqual(gate.latest_gates_state([{"context": "host-ci/gates", "state": "success", "description": None}]),
                         "success")
        # Only a success is relabelled: a failure of the fast path stays a failure.
        self.assertEqual(gate.latest_gates_state(self.listing(("failure", self.DOCS))), "failure")
        self.assertEqual(gate.latest_gates_state(self.listing(("pending", self.DOCS))), "pending")
        # The prefix must lead the description: a full run that mentions the label later is a full run.
        self.assertEqual(gate.latest_gates_state(self.listing(("success", "12/12 gates passed; 纯文档轻量通道"))), "success")

    def test_the_newest_status_decides_as_in_run_py(self):
        newest_full = self.listing(("success", self.FULL), ("success", self.DOCS))
        self.assertEqual(gate.latest_gates_state(newest_full), "success")
        newest_docs = self.listing(("success", self.DOCS), ("success", self.FULL))
        self.assertEqual(gate.latest_gates_state(newest_docs), gate.DOCS_FAST_PATH_STATE)
        other_context = [{"context": "host-ci/workflows", "state": "success", "description": "x"}] + newest_docs[:1]
        self.assertEqual(gate.latest_gates_state(other_context), gate.DOCS_FAST_PATH_STATE)

    def evaluate(self, listing):
        states = gate.ci_states([HEAD], {}, fetch=lambda sha: gate.latest_gates_state(listing),
                                runs_fetch=lambda sha: [])
        rows = passing_rows()[:2] + [("R-003", "#691", "OK", f"{HEAD8} 2026-12-11", "CI", "unit")]
        return states, gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(), ci=states)

    def test_a_ci_row_on_a_docs_fast_path_status_fails_and_a_full_gates_status_passes(self):
        states, result = self.evaluate(self.listing(("success", self.DOCS)))
        self.assertEqual((states[HEAD]["state"], states[HEAD]["path"]), (gate.DOCS_FAST_PATH_STATE, None))
        self.assertEqual(result["status"], "fail")
        self.assertIn(f"R-003 的证据是 CI，但 {HEAD8} 的 host-ci/gates 是 docs-fast-path", "\n".join(result["reasons"]))
        self.assertIsNone(result["ci_evidence"][0]["path"])
        states, result = self.evaluate(self.listing(("success", self.FULL)))
        self.assertEqual((result["status"], states[HEAD]["path"]), ("pass", gate.PATH_HOST))

    def test_a_successful_actions_run_still_counts_next_to_a_docs_fast_path_status(self):
        # The fast path only says nothing about the full gates; a full ci.yml run of the same revision is evidence.
        states = gate.ci_states([HEAD], {}, fetch=lambda sha: gate.latest_gates_state(self.listing(("success", self.DOCS))),
                                runs_fetch=lambda sha: [{"status": "completed", "conclusion": "success",
                                                         "runner": "self-hosted"}])
        self.assertEqual((states[HEAD]["state"], states[HEAD]["path"]), ("success", gate.PATH_SELF_HOSTED))

    def test_the_same_tree_basis_does_not_rescue_a_docs_fast_path_status(self):
        rows = passing_rows()[:2] + [("R-003", "#691", "OK", f"{OLD8} 2026-12-07", "CI", "unit")]
        info = {**revision(ancestor=False), "tree_same": True}
        ci = {OLD: {"state": gate.DOCS_FAST_PATH_STATE, "error": None, "path": None, "source": "host-ci/gates"}}
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(), revisions={OLD8: info}, ci=ci)
        self.assertEqual(result["status"], "fail")
        self.assertIn("host-ci/gates 是 docs-fast-path", "\n".join(result["reasons"]))


class CitesCITests(unittest.TestCase):
    """#1151: a unit row cites CI when one item of its evidence is CI ("CI、E28"); free text does not."""

    def row(self, evidence, layer="unit"):
        return {"layer": layer, "evidence": evidence}

    def test_items_separated_by_list_punctuation_cite_ci(self):
        for evidence in ("CI", "CI、E28", "E28、CI", "CI，E28", "CI, E28", "CI；本机窄测 2026-11-30、E13", "E13 + CI", "**CI**、E14"):
            with self.subTest(evidence=evidence):
                self.assertTrue(gate.cites_ci(self.row(evidence)))

    def test_slash_and_space_between_identifier_words_cite_ci(self):
        # #1167: "CI / E28", "CI/E28" and "CI E28" are lists too; a sentence around CI is still one item.
        for evidence in ("CI / E28", "CI/E28", "E28/CI", "CI E28", "E28 CI", "CI #875", "CI E28 E29", "CI 9e2c242b", "CI／E28", "**CI** / E28"):
            with self.subTest(evidence=evidence):
                self.assertTrue(gate.cites_ci(self.row(evidence)))
        for evidence in ("`CI` E28", "**CI** E28", "E28 `CI`", "`CI` `E28`", "**CI** **E28**", "`E28` `CI`"):
            with self.subTest(evidence=evidence):
                self.assertTrue(gate.cites_ci(self.row(evidence)))
        for evidence in ("the CI result", "E28 CI 结果", "CI 通过", "CI result E28", "CIX / E28", "ci / E28",
                         "CI/CD 流程通过", "CI/CD、E28", "CI／CD", "CI/CD流程通过", "E28、CI/CD流程", "CI / CD", "CI/CD"):
            with self.subTest(evidence=evidence):
                self.assertFalse(gate.cites_ci(self.row(evidence)))
        self.assertEqual(gate.evidence_items("CI / E28、E29 E30"), ["CI", "E28", "E29", "E30"])
        self.assertFalse(gate.cites_only_ci(self.row("CI / E28")))

    def test_free_text_and_other_layers_do_not_cite_ci(self):
        for evidence in ("", "E28", "CIX", "XCI", "候选 9e2c242b 的 CI 结果", "CI 结果", "[#875 评论：候选 9e2c242b 的 CI 结果](https://example.invalid/1)",
                         "本机运行（门禁单测 66 项通过）、E13", "ci"):
            with self.subTest(evidence=evidence):
                self.assertFalse(gate.cites_ci(self.row(evidence)))
        self.assertFalse(gate.cites_ci(self.row("CI、E28", layer="L1")))

    def test_a_combined_evidence_row_is_checked_against_ci(self):
        rows = passing_rows()[:2] + [("R-003", "#691", "OK", f"{HEAD8} 2026-12-11", "CI、E28", "unit")]
        for state, expected in (("failure", "fail"), ("success", "pass")):
            with self.subTest(state=state):
                result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(),
                                       ci={HEAD: {"state": state, "error": None}})
                self.assertEqual(result["status"], expected, result["reasons"])
        self.assertEqual(gate.ci_revisions(gate.parse_matrix(matrix(rows)), HEAD, {}), [HEAD])
        # Without a CI result at all the combined row now fails like a plain CI row.
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules())
        self.assertIn("R-003 的证据是 CI", "\n".join(result["reasons"]))

    def test_only_a_row_whose_evidence_is_exactly_ci_takes_the_same_tree_basis(self):
        # #1159: the same-tree basis of #957 stays with the old rule (evidence exactly CI); a combined row on a commit that
        # is not an ancestor fails even with the candidate's tree and a CI success, so #1151 widens nothing.
        same_tree = {OLD8: {**revision(ancestor=False), "tree_same": True}}
        ok = {OLD: {"state": "success", "error": None, "path": gate.PATH_HOST}}
        for evidence, expected in (("CI", "pass"), ("CI、E28", "fail"), ("E28；CI", "fail")):
            with self.subTest(evidence=evidence):
                rows = passing_rows()[:2] + [("R-003", "#691", "OK", f"{OLD8} 2026-12-11", evidence, "unit")]
                result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(), revisions=same_tree, ci=ok)
                self.assertEqual(result["status"], expected, result["reasons"])
                # The receipt shows the same-tree basis only where stale() grants it.
                self.assertEqual(result["ci_evidence"][0]["basis"], "同树" if expected == "pass" else None)
                if expected == "fail":
                    self.assertIn(f"R-003 最后验证于 {OLD8}，不是候选", "\n".join(result["reasons"]))
        # Both kinds on one CI revision: the receipt lists them apart, each with the basis stale() gives it.
        rows = passing_rows()[:2] + [("R-003", "#691", "OK", f"{OLD8} 2026-12-11", "CI", "unit"),
                                     ("R-004", "#691", "OK", f"{OLD8} 2026-12-11", "CI、E28", "unit")]
        result = gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(), revisions=same_tree, ci=ok)
        self.assertEqual(result["status"], "fail")
        self.assertEqual([(item["ci_sha"], item["basis"], item["rows"]) for item in result["ci_evidence"]],
                         [(OLD, "同树", ["R-003"]), (OLD, None, ["R-004"])])
        self.assertTrue(gate.cites_only_ci({"layer": "unit", "evidence": "CI"}))
        self.assertFalse(gate.cites_only_ci({"layer": "unit", "evidence": "CI、E28"}))
        self.assertFalse(gate.cites_only_ci({"layer": "L1", "evidence": "CI"}))

    def test_the_committed_matrix_rows_with_ci_in_a_combination_are_read(self):
        parsed = gate.parse_matrix((ROOT / gate.MATRIX_PATH).read_text(encoding="utf-8"))
        # Rows are rewritten on every release, so the matrix is not required to keep a combined row; those it has cite CI.
        combined = [row for row in parsed["rows"] if row["evidence"].startswith("CI、") and row["layer"] == "unit"]
        for row in combined:
            with self.subTest(row=row["id"]):
                self.assertTrue(gate.cites_ci(row))


def with_notes(text, notes):
    """The sample matrix with a 备注 column: `notes` maps a row ID to its note, other rows get an empty one."""
    lines = []
    for line in text.splitlines():
        if line.startswith("| ID | ") and line.endswith("| 证据 |"):
            line += " 备注 |"
        elif line.startswith("|---|---|---|---|---|---|---|---|---|"):
            line += "---|"
        elif line.startswith("| R-"):
            line += f" {notes.get(line.split('|')[1].strip(), '')} |"
        lines.append(line)
    return "\n".join(lines) + "\n"


class UpgradeDrillTests(unittest.TestCase):
    """#1151: the migration directory diff decides whether R-705-10 must be a real drill; the note must name the migrations."""

    ADDED = [{"status": "A", "path": f"{gate.MIGRATIONS_PATH}/0119_chat_message_server_generated.sql"},
             {"status": "A", "path": f"{gate.MIGRATIONS_PATH}/0120_execution_grants_pending_agent_index.sql"}]
    STALE_NOTE = "v1.9.10（5e61f489 2026-12-06）：本版没有新迁移（最新仍是 0118），以真实激活代替演练"

    def evaluate(self, migrations, note, phase="tag", rows=None):
        rows = rows if rows is not None else passing_rows() + [("R-705-10", "#435", "OK", f"{HEAD8} 2026-12-11", "E29")]
        changes = {**v196_changes([gate.MATRIX_PATH]), "migrations": migrations}
        return gate.evaluate(changes, with_notes(matrix(rows), {"R-705-10": note}), rules(), phase=phase)

    def test_without_a_migration_change_the_script_passes_and_the_agent_is_told_to_check_the_drill(self):
        result = self.evaluate([], self.STALE_NOTE)
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["migrations"], {"read": True, "path": gate.MIGRATIONS_PATH, "changes": [], "numbers": [],
                                                "drill_required": False, "problems": []})
        self.assertIn("没有变化（R-705-10 仍须本版真跑，由门禁 Agent 核对）", gate.render(result))
        # #1423: the drill is run on every version; the script does not judge it here, so the Agent's list names it,
        # also on "promote", where the script defers this prod-readonly row.
        for phase in ("promote", "tag"):
            checks = self.evaluate([], self.STALE_NOTE, phase=phase)["agent_checks"]
            self.assertEqual(checks[:-1], list(gate.AGENT_CHECKS))
            self.assertIn("R-705-10：迁移目录没有变化，本版仍须真跑 upgrade-drill.py", checks[-1])

    def test_a_migration_change_with_a_note_copied_from_the_previous_release_fails(self):
        result = self.evaluate(self.ADDED, self.STALE_NOTE)
        self.assertEqual(result["status"], "fail")
        reasons = "\n".join(result["reasons"])
        self.assertIn("升级演练：迁移目录相对基线有变化（A 0119_chat_message_server_generated.sql、A "
                      "0120_execution_grants_pending_agent_index.sql），升级演练行 R-705-10 必须真跑演练", reasons)
        self.assertIn("备注没有点名本版变化的迁移 0119、0120", reasons)
        self.assertEqual(result["migrations"]["numbers"], ["0119", "0120"])
        self.assertTrue(result["migrations"]["drill_required"])
        text = gate.render(result)
        self.assertIn("有变化 2 个文件（R-705-10 必须真跑演练）", text)
        self.assertIn("  - A internal/adapters/sqlite/migrations/0119_chat_message_server_generated.sql", text)

    def test_a_note_that_names_every_changed_migration_passes_and_the_agent_is_told_to_read_it(self):
        note = "v1.9.12：本版有新迁移 0119、0120，已跑真实演练，迁移 118 → 120，检查全部 PASS"
        result = self.evaluate(self.ADDED, note)
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(len(result["agent_checks"]), len(gate.AGENT_CHECKS) + 1)
        self.assertIn("R-705-10：迁移目录有变化（0119_chat_message_server_generated.sql、0120_", result["agent_checks"][-1])
        # One migration left unnamed is enough to fail; a number inside a longer number does not count.
        self.assertEqual(self.evaluate(self.ADDED, "迁移 0119 已演练")["status"], "fail")
        self.assertEqual(self.evaluate(self.ADDED, "迁移 20119、10120 已演练")["status"], "fail")
        # Nor does one inside a hex revision or image ID; "`0119`" and "0119_chat" still name it.
        self.assertEqual(self.evaluate(self.ADDED, "候选 ab0119cd、镜像 f0120e 已演练")["status"], "fail")
        self.assertEqual(self.evaluate(self.ADDED, "`0119`、0120_execution 已演练")["status"], "pass")

    def test_any_kind_of_change_counts_and_a_missing_or_obsolete_row_fails(self):
        for status in ("M", "D", "A"):
            with self.subTest(status=status):
                changed = [{"status": status, "path": f"{gate.MIGRATIONS_PATH}/0118_skill_step_review_findings.sql"}]
                self.assertEqual(self.evaluate(changed, "无关备注")["status"], "fail")
                self.assertEqual(self.evaluate(changed, "0118 已演练")["status"], "pass")
        rows = passing_rows()
        result = self.evaluate(self.ADDED, "0119、0120", rows=rows)
        self.assertIn("回归表主表没有 R-705-10 行", "\n".join(result["reasons"]))
        rows = passing_rows() + [("R-705-10", "#435", "OBSOLETE", "—", "")]
        result = self.evaluate(self.ADDED, "0119、0120", rows=rows)
        self.assertIn("回归表主表没有 R-705-10 行", "\n".join(result["reasons"]))

    def test_both_phases_check_it_and_an_unread_diff_checks_nothing(self):
        for phase in ("promote", "tag"):
            self.assertEqual(self.evaluate(self.ADDED, self.STALE_NOTE, phase=phase)["status"], "fail")
        changes = v196_changes([gate.MATRIX_PATH])  # a hand-built change set without the key: not read
        result = gate.evaluate(changes, matrix(passing_rows()), rules())
        self.assertEqual((result["status"], result["migrations"]["read"]), ("pass", False))
        self.assertNotIn("升级演练（#1151", gate.render(result))
        self.assertEqual(result["agent_checks"], list(gate.AGENT_CHECKS))

    def test_a_stale_drill_row_fails_in_both_phases_even_when_the_note_names_the_migration(self):
        # A modified migration whose number the previous release's note already names: the note alone would pass, so
        # the row's "最后验证" must count for the candidate too (R-705-10 is prod-readonly, deferred on "promote").
        changed = [{"status": "M", "path": f"{gate.MIGRATIONS_PATH}/0120_execution_grants_pending_agent_index.sql"}]
        note = "v1.9.12（a5176f3a 2026-12-07）：本版有新迁移 0119、0120，已跑真实演练"
        rows = passing_rows() + [("R-705-10", "#435", "OK", f"{OLD8} 2026-12-07", "E29")]
        changes = {**v196_changes([gate.MATRIX_PATH]), "migrations": changed}
        stale_info = {OLD8: revision(runtime=[changed[0]["path"]])}
        for phase in ("promote", "tag"):
            with self.subTest(phase=phase):
                result = gate.evaluate(changes, with_notes(matrix(rows), {"R-705-10": note}), rules(), phase=phase,
                                       revisions=stale_info)
                self.assertEqual(result["status"], "fail")
                self.assertTrue(any(reason.startswith("升级演练：") and "改了运行产物" in reason
                                    for reason in result["reasons"]), result["reasons"])

    def test_the_committed_drill_row_has_a_note_column(self):
        # Only the column is checked: the note is rewritten every release, so its content is not pinned here.
        parsed = gate.parse_matrix((ROOT / gate.MATRIX_PATH).read_text(encoding="utf-8"))
        row = next(item for item in parsed["rows"] if item["id"] == gate.DRILL_ROW)
        self.assertTrue(row["note"].strip(), "R-705-10 has no 备注 cell")


class MigrationDiffTests(unittest.TestCase):
    """#1151: collect() reads the migration directory diff of base..head from git."""

    def git(self, repo, *args):
        return subprocess.run(["git", "-C", repo, *args], check=True, capture_output=True,
                              env={"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
                                   "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid",
                                   "PATH": "/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin", "HOME": repo}
                              ).stdout.decode().strip()

    def write(self, repo, path, text):
        target = Path(repo, path)
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(text, encoding="utf-8")
        self.git(repo, "add", path)

    def test_collect_lists_added_modified_deleted_and_moved_migrations_only(self):
        with tempfile.TemporaryDirectory() as repo:
            self.git(repo, "init", "-q", "-b", "main")
            self.write(repo, f"{gate.MIGRATIONS_PATH}/0001_a.sql", "create table a (x integer);\n")
            self.write(repo, f"{gate.MIGRATIONS_PATH}/0002_b.sql", "create table b (x integer);\n")
            self.write(repo, f"{gate.MIGRATIONS_PATH}/0003_c.sql", "create table c (x integer);\n")
            self.git(repo, "commit", "-q", "-m", "init")
            self.git(repo, "tag", "v0")
            unchanged = gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))
            self.assertEqual(unchanged["migrations"], [])
            self.write(repo, "docs/a.md", "a\n")
            self.git(repo, "commit", "-q", "-m", "docs: a\n\nIssue: #1")
            self.assertEqual(gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))["migrations"], [])
            self.write(repo, f"{gate.MIGRATIONS_PATH}/0004_d.sql", "create table d (x integer);\n")
            self.write(repo, f"{gate.MIGRATIONS_PATH}/0001_a.sql", "create table a (x integer, y integer);\n")
            self.git(repo, "rm", "-q", f"{gate.MIGRATIONS_PATH}/0002_b.sql")
            self.git(repo, "mv", f"{gate.MIGRATIONS_PATH}/0003_c.sql", f"{gate.MIGRATIONS_PATH}/0003_c_renamed.sql")
            self.git(repo, "commit", "-q", "-m", "feat: 迁移\n\nIssue: #2")
            changes = gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))
            self.assertEqual([(item["status"], item["path"].rsplit("/", 1)[-1]) for item in changes["migrations"]],
                             [("M", "0001_a.sql"), ("D", "0002_b.sql"), ("D", "0003_c.sql"),
                              ("A", "0003_c_renamed.sql"), ("A", "0004_d.sql")])
            drill = gate.drill_check(changes["migrations"], {"main_found": True, "rows": []})
            self.assertEqual(drill["numbers"], ["0001", "0002", "0003", "0004"])
            self.assertTrue(drill["drill_required"])


def key_report(environment, revision, field="default", schema=None, **changes):
    """A machine report with the provider_keys field (#743): the dev-test smoke report or the prod key report."""
    report = {"schema": schema or ("plinth.smoke-report" if environment == "dev-test" else "plinth.provider-keys-report"),
              "version": 1, "environment": environment, "revision": revision}
    if environment == "dev-test":
        report["checks"] = {layer: {"status": "pass"} for layer in ("L0", "L1", "L1_agent")}
    else:
        report["phase"] = "activate"
    if field == "default":
        field = {"status": "pass", "reason": None}
    if field is not None:
        report["provider_keys"] = field
    report.update(changes)
    return report


class ProviderKeyTests(unittest.TestCase):
    """#743: the image keys equal the chat key; promote needs the dev-test report, tag also the prod one."""

    def decide(self, phase, reports, revisions=None):
        texts = {name: (f"{name}.json", report if isinstance(report, str) or report is None else json.dumps(report))
                 for name, report in reports.items()}
        return gate.decide(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), rules(), phase=phase,
                           revisions=revisions, key_reports=texts)

    def test_a_report_of_an_ancestor_without_runtime_changes_counts_like_a_row(self):
        # Maintainer, 2026-11-30: the prod rows' evidence is committed after the restart, so the candidate moves on
        # while prod still runs the revision it was activated with; the rule is the one the matrix rows use (#718).
        old = "c" * 40
        ancestor = {old: {"sha": old, "ancestor": True, "runtime": [], "error": None}}
        reports = {"dev-test": key_report("dev-test", old), "prod": key_report("prod", old)}
        result = self.decide("tag", reports, revisions=ancestor)
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["provider_keys"]["checks"]["prod"]["status"], "pass")
        cases = {
            "改了运行产物": {old: {"sha": old, "ancestor": True, "runtime": ["internal/a.go"], "error": None}},
            "不是候选": {old: {"sha": old, "ancestor": False, "runtime": [], "error": None}},
            "无法解析": {old: {"sha": None, "ancestor": False, "runtime": [], "error": "不存在"}},
            "无法解析 ": {},
        }
        for expected, revisions in cases.items():
            with self.subTest(case=expected):
                result = self.decide("tag", reports, revisions=revisions)
                self.assertEqual(result["status"], "fail")
                self.assertIn(expected.strip(), "\n".join(result["reasons"]))
        for odd in ("abc123", "c" * 39, None, 5):
            with self.subTest(odd=odd):
                result = self.decide("promote", {"dev-test": key_report("dev-test", odd)}, revisions=ancestor)
                self.assertEqual(result["status"], "fail")
                self.assertIn("另一个 revision", "\n".join(result["reasons"]))

    def test_promote_passes_on_a_passing_dev_test_report(self):
        result = self.decide("promote", {"dev-test": key_report("dev-test", HEAD)})
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["provider_keys"]["required"], ["dev-test"])
        self.assertEqual(result["provider_keys"]["checks"]["dev-test"]["status"], "pass")

    def test_a_missing_report_field_skip_fail_or_foreign_report_fails(self):
        cases = {
            "缺少": None,
            "旧报告缺字段（provider_keys": key_report("dev-test", HEAD, field=None),
            "skip": key_report("dev-test", HEAD, field={"status": "skip", "reason": None}),
            "keys-differ": key_report("dev-test", HEAD, field={"status": "fail", "reason": "keys-differ"}),
            "另一个 revision": key_report("dev-test", "b" * 40),
            "schema": key_report("dev-test", HEAD, schema="plinth.other"),
            "environment": dict(key_report("dev-test", HEAD), environment="prod"),
            "不是 JSON": "{not json",
            "不是对象": key_report("dev-test", HEAD, field="pass"),
        }
        for expected, report in cases.items():
            with self.subTest(case=expected):
                result = self.decide("promote", {"dev-test": report})
                self.assertEqual(result["status"], "fail")
                self.assertEqual(result["provider_keys"]["checks"]["dev-test"]["status"], "fail")
                problems = "\n".join(result["reasons"])
                self.assertIn("密钥一致性", problems)
                self.assertIn(expected, problems)

    def test_tag_also_requires_the_prod_report_and_promote_does_not(self):
        dev = key_report("dev-test", HEAD)
        result = self.decide("tag", {"dev-test": dev})
        self.assertEqual(result["status"], "fail")
        self.assertEqual(result["provider_keys"]["required"], ["dev-test", "prod"])
        self.assertIn("prod", "\n".join(result["reasons"]))
        for prod in (key_report("prod", HEAD, field={"status": "fail", "reason": "gateway-rejected"}),
                     key_report("prod", HEAD, field=None), key_report("prod", HEAD, schema="plinth.smoke-report")):
            with self.subTest(prod=prod):
                self.assertEqual(self.decide("tag", {"dev-test": dev, "prod": prod})["status"], "fail")
        result = self.decide("tag", {"dev-test": dev, "prod": key_report("prod", HEAD)})
        self.assertEqual(result["status"], "pass", result["reasons"])
        # promote ignores a prod report it does not need, even a failing one.
        result = self.decide("promote", {"dev-test": dev, "prod": key_report("prod", HEAD, field=None)})
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertNotIn("prod", result["provider_keys"]["checks"])

    def test_the_tag_needs_the_check_after_the_restart(self):
        # B: the prod report of prepare (before the card) is not enough; activate checks again after the restart and
        # writes over it. #733: the report of the removed one-step release (phase release) no longer counts.
        dev = key_report("dev-test", HEAD)
        for phase, status in (("activate", "pass"), ("release", "fail"), ("prepare", "fail"), (None, "fail")):
            with self.subTest(phase=phase):
                prod = key_report("prod", HEAD)
                if phase is None:
                    del prod["phase"]
                else:
                    prod["phase"] = phase
                result = self.decide("tag", {"dev-test": dev, "prod": prod})
                self.assertEqual(result["status"], status, result["reasons"])
                if status == "fail":
                    self.assertIn("phase", "\n".join(result["reasons"]))

    def test_a_smoke_report_without_its_layers_is_no_evidence(self):
        report = key_report("dev-test", HEAD)
        for broken in ({}, {"L0": {"status": "pass"}, "L1": {"status": "pass"}}, "pass",
                       {"L0": {}, "L1": "pass", "L1_agent": {}}):
            with self.subTest(checks=broken):
                result = self.decide("promote", {"dev-test": dict(report, checks=broken)})
                self.assertEqual(result["status"], "fail")
                self.assertIn("L0/L1/L1_agent", "\n".join(result["reasons"]))
        del report["checks"]
        self.assertEqual(self.decide("promote", {"dev-test": report})["status"], "fail")

    def test_an_old_report_is_named_as_such_first(self):
        # H: a report from before #743 lacks environment (and provider_keys): say that, not a mismatch.
        report = key_report("dev-test", HEAD, field=None)
        del report["environment"]
        problems = "\n".join(self.decide("promote", {"dev-test": report})["reasons"])
        self.assertIn("旧报告缺字段", problems)
        self.assertNotIn("属于 environment", problems)

    def test_only_the_file_name_and_safe_words_of_a_report_are_echoed(self):
        # E: the source is the file name only; strings from the report pass a short whitelist first.
        host = "gw-internal.corp-fixture.invalid"
        texts = {"dev-test": (f"/opt/private-fixture/{host}/smoke.json",
                              json.dumps(dict(key_report("dev-test", HEAD,
                                                         field={"status": f"https://{host}/v1", "reason": f"{host}:8443"}))))}
        result = gate.decide(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), rules(), phase="promote",
                             key_reports=texts)
        text = gate.render(result) + json.dumps(result, ensure_ascii=False)
        self.assertEqual(result["provider_keys"]["checks"]["dev-test"]["source"], "smoke.json")
        self.assertNotIn(host, text)
        self.assertNotIn("private-fixture", text)
        for field in ({"schema": f"http://{host}"}, {"environment": host}, {"revision": f"{host}/x"}):
            with self.subTest(field=field):
                result = self.decide("promote", {"dev-test": dict(key_report("dev-test", HEAD), **field)})
                self.assertEqual(result["status"], "fail")
                self.assertNotIn(host, gate.render(result) + json.dumps(result, ensure_ascii=False))

    def test_connections_that_are_not_enabled_are_listed_for_review(self):
        field = {"status": "pass", "reason": None, "mode": "check", "not_enabled": ["GEMINI_API_KEY"]}
        result = self.decide("promote", {"dev-test": key_report("dev-test", HEAD, field=field)})
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["provider_keys"]["checks"]["dev-test"]["not_enabled"], ["GEMINI_API_KEY"])
        self.assertIn("未启用：GEMINI_API_KEY", gate.render(result))

    def test_the_text_output_names_the_check(self):
        result = self.decide("tag", {"dev-test": key_report("dev-test", HEAD)})
        text = gate.render(result)
        self.assertIn("密钥一致性（#743）", text)
        self.assertIn("dev-test PASS", text)
        self.assertIn("prod FAIL", text)


class PhaseTests(unittest.TestCase):
    """#718: before promotion the PROD rows are not yet verifiable; before the tag they are."""

    def evaluate(self, phase, state="OK", layer="prod-paid"):
        rows = passing_rows() + [("P-1", "#704", state, "—", "", layer)]
        return gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(), phase=phase)

    def test_the_prod_prefix_is_matched_case_insensitively(self):
        for layer in ("prod-readonly", "PROD-paid", "Prod-readonly"):
            with self.subTest(layer=layer):
                self.assertEqual(self.evaluate("promote", layer=layer)["status"], "pass")
        self.assertEqual(self.evaluate("promote", layer="dev-test-fake")["status"], "fail")

    def test_promote_does_not_require_current_prod_rows_but_tag_does(self):
        result = self.evaluate("promote")
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["phase"], "promote")
        self.assertEqual(next(item for item in result["coverage"] if item["issue"] == 704)["deferred"], ["P-1"])
        result = self.evaluate("tag")
        self.assertEqual(result["status"], "fail")
        self.assertEqual(result["phase"], "tag")
        self.assertIn("P-1 的「最后验证」不是", "\n".join(result["reasons"]))
        self.assertEqual(gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), rules())["phase"], "tag")

    def test_promote_still_rejects_a_gap_prod_row(self):
        result = self.evaluate("promote", state="GAP")
        self.assertEqual(result["status"], "fail")
        self.assertIn("P-1 状态是 GAP", "\n".join(result["reasons"]))


class PostReleaseRowTests(unittest.TestCase):
    """#1151: P1, P2, ... are post-release checks: a change point naming them needs them present and OK/MANUAL, but
    not a current "最后验证" or evidence (a row that was not run keeps its old date, P3 needs a real chat model)."""

    def evaluate(self, post_release, phase="tag", rows=None):
        rows = (rows if rows is not None else passing_rows()) + [post_release]
        return gate.evaluate(v196_changes([gate.MATRIX_PATH]), matrix(rows), rules(), phase=phase)

    def test_a_stale_post_release_row_does_not_fail_its_change_point(self):
        for phase in ("promote", "tag"):
            with self.subTest(phase=phase):
                result = self.evaluate(("P3", "#704", "MANUAL", f"{OLD8} 2026-11-27", "", "prod-paid"), phase)
                self.assertEqual(result["status"], "pass", result["reasons"])
                item = next(item for item in result["coverage"] if item["issue"] == 704)
                self.assertEqual(item["post_release"], ["P3"])
                self.assertIn("发布后检查（不核对日期）P3", gate.render(result))

    def test_a_post_release_row_still_has_to_exist_in_a_passing_state(self):
        result = self.evaluate(("P3", "#704", "GAP", "—", "", "prod-paid"))
        self.assertEqual(result["status"], "fail")
        self.assertIn("P3 状态是 GAP", "\n".join(result["reasons"]))

    def test_other_rows_of_the_same_issue_are_still_checked(self):
        result = self.evaluate(("P3", "#704", "MANUAL", "—", "", "prod-paid"),
                               rows=[("R-001", "#704", "OK", f"{OLD8} 2026-11-27", "评论链接")])
        self.assertEqual(result["status"], "fail")
        self.assertIn("R-001", "\n".join(result["reasons"]))

    def test_only_ids_shaped_like_p_and_digits_are_post_release_rows(self):
        for row_id in ("P-1", "PX1", "R-P1", "P1a"):
            with self.subTest(row_id=row_id):
                result = self.evaluate((row_id, "#704", "OK", "—", "", "prod-paid"))
                self.assertEqual(result["status"], "fail")
                self.assertIn(f"{row_id} 的「最后验证」不是", "\n".join(result["reasons"]))

    def test_the_real_matrix_only_uses_p_and_digits_ids_in_the_post_release_section(self):
        # The gate tells post-release rows by their ID alone, so an ID like P7 outside "prod 发布后回归" would skip the
        # date and evidence checks of an ordinary row.
        text = (ROOT / gate.MATRIX_PATH).read_text(encoding="utf-8")
        before, section = text.split("### prod 发布后回归", 1)
        section, after = section.split("\n## ", 1)
        row = re.compile(r"(?m)^\| (P\d+) \|")
        self.assertTrue(row.findall(section), "the post-release section has no P rows")
        self.assertEqual(row.findall(before) + row.findall(after), [])


class DefectSectionTests(unittest.TestCase):
    """#718: known defects live in their own section and never reach the gate."""

    def test_rows_of_the_defect_section_are_not_main_rows(self):
        defects = ("\n## 5. 已知缺陷（不进门禁）\n\n| 缺陷 | Issue | 记录日期 | 备注 |\n|---|---|---|---|\n"
                   "| R-705-1 批准卡预计消耗 | #719 | 2026-11-28 | 来源 #705 第 1 条 |\n\n"
                   "| ID | 功能 / 行为 | 来源 Issue | 验证层 | 命令或脚本 | 期望 | 状态 | 最后验证 | 证据 |\n"
                   "|---|---|---|---|---|---|---|---|---|\n"
                   "| R-X | 行为 | #691 | L1 | — | — | GAP | — | |\n")
        text = matrix(passing_rows(), defects=defects)
        self.assertEqual([row["id"] for row in gate.parse_matrix(text)["rows"]], ["R-001", "R-002", "R-003"])
        self.assertEqual(gate.evaluate(v196_changes([gate.MATRIX_PATH]), text, rules())["status"], "pass")


class CoverageAreaTests(unittest.TestCase):
    """#738: 2D (fake), 3D (fake) and real-gap rows are checked on every release, whatever changed."""

    def evaluate(self, rows=None, coverage=None, phase="tag", changes=None, revisions=None, ci=None):
        text = matrix(passing_rows() if rows is None else rows, coverage=coverage)
        return gate.evaluate(changes or v196_changes([gate.MATRIX_PATH]), text, rules(), phase=phase,
                             revisions=revisions, ci=ci)

    def area(self, result, name):
        return next(item for item in result["coverage_areas"] if item["area"] == name)

    def test_every_area_with_current_rows_passes_and_is_summarised(self):
        rows = passing_rows() + [("R-010", "#600", "OK", f"{HEAD8} 2026-11-28", "评论链接")]
        result = self.evaluate(rows, areas([("2D（fake）", "R-001、R-010"), ("3D（fake）", "R-002"),
                                            ("真实补漏", "R-003")]))
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual([item["area"] for item in result["coverage_areas"]], list(gate.COVERAGE_AREAS))
        self.assertEqual(self.area(result, "2D（fake）"),
                         {"area": "2D（fake）", "rows": ["R-001", "R-010"], "passed": ["R-001", "R-010"],
                          "deferred": [], "failed": []})

    def test_rows_outside_the_changed_issues_are_still_checked(self):
        rows = passing_rows() + [("R-010", "#600", "OK", f"{OLD8} 2026-11-20", "评论链接")]
        result = self.evaluate(rows, areas([("2D（fake）", "R-001、R-010"), ("3D（fake）", "R-002"),
                                            ("真实补漏", "R-003")]))
        self.assertEqual(result["status"], "fail")
        self.assertNotIn(600, result["changed_issues"])
        self.assertIn(f"覆盖面「2D（fake）」：R-010 最后验证于 {OLD8}，无法解析为本仓库的提交", "\n".join(result["reasons"]))
        self.assertEqual([item["id"] for item in self.area(result, "2D（fake）")["failed"]], ["R-010"])

    def test_gap_obsolete_empty_evidence_and_unknown_rows_fail(self):
        rows = passing_rows() + [("R-011", "#600", "GAP", "—", ""), ("R-012", "#600", "OBSOLETE", "—", ""),
                                 ("R-013", "#600", "OK", f"{HEAD8} 2026-11-28", "—")]
        result = self.evaluate(rows, areas([("2D（fake）", "R-001, R-011"), ("3D（fake）", "R-002、R-012"),
                                            ("真实补漏", "R-003、R-013、R-099")]))
        reasons = "\n".join(result["reasons"])
        self.assertEqual(result["status"], "fail")
        for expected in ("覆盖面「2D（fake）」：R-011 状态是 GAP", "覆盖面「3D（fake）」：R-012 状态是 OBSOLETE",
                         "覆盖面「真实补漏」：R-013 的「证据」为空", "覆盖面「真实补漏」：R-099 不在主表"):
            self.assertIn(expected, reasons)

    def test_a_missing_section_area_or_an_unknown_area_fails(self):
        result = self.evaluate(coverage="")
        self.assertIn("回归表缺少「发布覆盖清单」一节", "\n".join(result["reasons"]))
        result = self.evaluate(coverage=areas(DEFAULT_AREAS[:2]))
        self.assertIn("发布覆盖清单缺少覆盖面「真实补漏」或它没有行", result["reasons"])
        result = self.evaluate(coverage=areas(DEFAULT_AREAS + (("真实 2D", "R-001"),)))
        self.assertIn("发布覆盖清单里的覆盖面「真实 2D」不是 2D（fake）、3D（fake）、真实补漏之一", result["reasons"])
        result = self.evaluate(coverage=areas([("2D（fake）", "—"), *DEFAULT_AREAS[1:]]))
        self.assertIn("发布覆盖清单缺少覆盖面「2D（fake）」或它没有行", result["reasons"])

    def test_promote_defers_prod_rows_and_tag_requires_them(self):
        rows = passing_rows() + [("P-9", "#600", "OK", "—", "", "prod-paid")]
        coverage = areas([("2D（fake）", "R-001"), ("3D（fake）", "R-002"), ("真实补漏", "R-003、P-9")])
        result = self.evaluate(rows, coverage, phase="promote")
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(self.area(result, "真实补漏")["deferred"], ["P-9"])
        result = self.evaluate(rows, coverage, phase="tag")
        self.assertEqual(result["status"], "fail")
        self.assertIn("覆盖面「真实补漏」：P-9 的「最后验证」不是", "\n".join(result["reasons"]))

    def test_unit_rows_may_cite_ci(self):
        rows = passing_rows() + [("U-1", "#600", "OK", f"{HEAD8} 2026-11-28", "CI", "unit")]
        coverage = areas([("2D（fake）", "R-001、U-1"), *DEFAULT_AREAS[1:]])
        self.assertEqual(self.evaluate(rows, coverage, ci={HEAD: {"state": "success", "error": None}})["status"], "pass")
        result = self.evaluate(rows, coverage, ci={HEAD: {"state": "failure", "error": None}})
        self.assertIn("覆盖面「2D（fake）」：U-1 的证据是 CI", "\n".join(result["reasons"]))

    def test_the_list_parses_separators_and_the_committed_list_names_main_rows(self):
        parsed = gate.parse_matrix(matrix(passing_rows(), coverage=areas([("2D（fake）", "R-001、R-002, R-003"),
                                                                         *DEFAULT_AREAS[1:]])))
        self.assertEqual(parsed["coverage_list"][0], {"area": "2D（fake）", "ids": ["R-001", "R-002", "R-003"]})
        committed = gate.parse_matrix((ROOT / gate.MATRIX_PATH).read_text(encoding="utf-8"))
        ids = {row["id"] for row in committed["rows"]}
        self.assertEqual(sorted({entry["area"] for entry in committed["coverage_list"]}), sorted(gate.COVERAGE_AREAS))
        for entry in committed["coverage_list"]:
            self.assertTrue(entry["ids"] and set(entry["ids"]) <= ids, entry)


def real_2d_report(coverage="covered", **fields):
    """A report with the real_2d field (#738)."""
    field = {"coverage": coverage, "original_model": "deepseek-v4", "chat_model": "deepseek-v4", "reason": None,
             "probe_report": "chat-probe.json"}
    field.update(fields)
    return {"real_2d": field}


class Real2DTests(unittest.TestCase):
    """#738: not_covered is a test gap, never a pass or a skip, in both phases."""

    def decide(self, phase, report, name="real-2d.json"):
        given = None if report is False else (name, report if isinstance(report, str) or report is None
                                              else json.dumps(report))
        keys = {"dev-test": ("smoke.json", json.dumps(key_report("dev-test", HEAD))),
                "prod": ("prod.json", json.dumps(key_report("prod", HEAD)))}
        return gate.decide(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), rules(), phase=phase,
                           key_reports=keys, real_2d_report=given)

    def test_not_covered_fails_in_both_phases_with_the_fixed_sentence(self):
        for phase in gate.PHASES:
            with self.subTest(phase=phase):
                result = self.decide(phase, real_2d_report("not_covered", reason="gateway_unreachable", chat_model=None))
                self.assertEqual(result["status"], "fail")
                self.assertIn("真实 2D：真实 2D 回归本次未覆盖：gateway_unreachable，须补测", result["reasons"])
                self.assertEqual(result["real_2d"]["coverage"], "not_covered")
                self.assertIn("coverage=not_covered FAIL", gate.render(result))
        result = self.decide("promote", real_2d_report("not_covered"))
        self.assertIn("真实 2D：真实 2D 回归本次未覆盖：原因未写，须补测", result["reasons"])

    def test_covered_and_a_different_substitute_model_pass(self):
        for phase in gate.PHASES:
            for report in (real_2d_report(),
                           real_2d_report("covered_by_substitute_model", chat_model="qwen3.8-flash")):
                with self.subTest(phase=phase, report=report):
                    result = self.decide(phase, report)
                    self.assertEqual(result["status"], "pass", result["reasons"])
                    self.assertEqual(result["real_2d"]["problems"], [])

    def test_without_the_option_nothing_is_checked(self):
        result = self.decide("tag", False)
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertFalse(result["real_2d"]["given"])
        self.assertIn("未给 --real-2d-report", gate.render(result))

    def test_a_broken_report_or_an_unknown_coverage_fails(self):
        cases = {
            "不存在": None,
            "不是 JSON": "{not json",
            "没有 real_2d 对象": {"coverage": "covered"},
            "没有 real_2d 对象 ": {"real_2d": "covered"},
            "不是 covered、covered_by_substitute_model、not_covered 之一": real_2d_report("skip"),
            "之一": real_2d_report(None),
            "缺 original_model 或 chat_model": real_2d_report("covered_by_substitute_model", chat_model=""),
            "与 original_model 相同": real_2d_report("covered_by_substitute_model"),
        }
        for expected, report in cases.items():
            for phase in gate.PHASES:
                with self.subTest(case=expected, phase=phase):
                    result = self.decide(phase, report)
                    self.assertEqual(result["status"], "fail")
                    self.assertIn(expected.strip(), "\n".join(result["reasons"]))

    def test_only_the_file_name_and_safe_words_are_echoed(self):
        host = "gw-internal.corp-fixture.invalid"
        report = real_2d_report("not_covered", reason=f"https://{host}/v1 down", coverage_note=host)
        result = self.decide("promote", report, name=f"/opt/private-fixture/{host}/real-2d.json")
        text = gate.render(result) + json.dumps(result, ensure_ascii=False)
        self.assertEqual(result["status"], "fail")
        self.assertNotIn(host, text)
        self.assertNotIn("private-fixture", text)
        self.assertIn("<非法值>", text)


class IssueRecordTests(unittest.TestCase):
    """#738, #877: a changed Issue whose body and comments never mention 调研 or 需求分析 warns and never fails."""

    def test_either_keyword_anywhere_counts(self):
        bodies = ["## Issue 调研（2026-11-30）\n\n内容", "\n\n**需求分析**\n内容", 5]
        self.assertEqual(gate.record_kinds(bodies), {"research", "analysis"})
        # #877: no first-line format; a mention in the middle of a body is enough.
        self.assertEqual(gate.record_kinds(["## 分析与推荐方案\n本 Issue 的调研结论如下"]), {"research"})
        self.assertEqual(gate.record_kinds(["原因\n方案\n需求分析：只改文档"]), {"analysis"})
        self.assertEqual(gate.record_kinds(["## 分析与推荐方案\n内容", None]), set())

    def test_missing_records_warn_without_failing(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder, "comments.json")
            path.write_text(json.dumps({"704": ["Issue 调研\nx", "需求分析\ny"], "705": ["正文\n只有需求分析"],
                                        "706": ["正文没有记录", "评论里写了调研结论"], "707": ["正文没有记录"]}),
                            encoding="utf-8")
            records = gate.issue_records([704, 705, 706, 707, 699, 704], {gate.COMMENTS_FILE_VARIABLE: str(path)})
        self.assertEqual(records, {699: {"missing": [gate.ISSUE_RECORD_MISSING], "error": None},
                                   704: {"missing": [], "error": None},
                                   705: {"missing": [], "error": None},
                                   706: {"missing": [], "error": None},
                                   707: {"missing": [gate.ISSUE_RECORD_MISSING], "error": None}})
        keys = {"dev-test": ("smoke.json", json.dumps(key_report("dev-test", HEAD)))}
        for phase in gate.PHASES:
            with self.subTest(phase=phase):
                if phase == "tag":
                    keys["prod"] = ("prod.json", json.dumps(key_report("prod", HEAD)))
                result = gate.decide(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), rules(), phase=phase,
                                     key_reports=keys, records=records)
                self.assertEqual(result["status"], "pass", result["reasons"])
                self.assertEqual(len(result["warnings"]), 2)
                self.assertIn("#707：Issue 正文和评论里都没有「调研」或「需求分析」的字样", result["warnings"][1])
                self.assertIn("警告（不拦截）", gate.render(result))

    def test_an_unreadable_source_warns_per_issue(self):
        self.assertEqual(gate.issue_records([7], {})[7]["missing"], [])
        self.assertIn("gh 不可用", gate.issue_records([7], {})[7]["error"])
        self.assertIn("不可读", gate.issue_records([7], {gate.COMMENTS_FILE_VARIABLE: "/nonexistent/c.json"})[7]["error"])

        def failing(number):
            raise gate.UsageError("gh api 失败：HTTP 403")
        records = gate.issue_records([7], {}, failing)
        result = gate.decide(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), rules(), phase="promote",
                             key_reports={"dev-test": ("s.json", json.dumps(key_report("dev-test", HEAD)))},
                             records=records)
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertIn("读不到 Issue 正文或评论", result["warnings"][0])

    def test_the_fetch_is_called_once_per_issue(self):
        calls = []
        gate.issue_records([3, 3, 4], {}, lambda number: calls.append(number) or [])
        self.assertEqual(calls, [3, 4])


class GitCollectionTests(unittest.TestCase):
    """collect() on a throwaway repository: trailers, a merged pull request and the diff."""

    def git(self, repo, *args):
        return subprocess.run(["git", "-C", repo, *args], check=True, capture_output=True,
                              env={"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.invalid",
                                   "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.invalid",
                                   "PATH": "/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin", "HOME": repo}
                              ).stdout.decode().strip()

    def write(self, repo, path, text):
        target = Path(repo, path)
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(text, encoding="utf-8")
        self.git(repo, "add", path)

    def test_collect_and_main_over_a_real_history(self):
        with tempfile.TemporaryDirectory() as repo:
            self.git(repo, "init", "-q", "-b", "main")
            self.write(repo, "README.md", "x\n")
            self.git(repo, "commit", "-q", "-m", "init")
            self.git(repo, "tag", "v0")
            self.git(repo, "checkout", "-q", "-b", "feat")
            self.write(repo, "internal/catalog/default_catalog.json", "{}\n")
            self.git(repo, "commit", "-q", "-m", "feat: 目录\n\nIssue: #12")
            self.git(repo, "checkout", "-q", "main")
            self.git(repo, "merge", "-q", "--no-ff", "feat", "-m", "Merge pull request #13 from owner/feat")
            head = self.git(repo, "rev-parse", "HEAD")
            changes = gate.collect(repo, "v0", head)
            self.assertEqual(changes["files"], ["internal/catalog/default_catalog.json"])
            self.assertEqual(len(changes["pr_commits"][13]), 1)
            points, prs, untracked = gate.change_points(changes)
            self.assertEqual((sorted(points), prs, untracked), ([12], {13: [12]}, []))
            output = io.StringIO()
            with contextlib.redirect_stdout(output):
                code = gate.main(["--repo", repo, "--base", "v0", "--head", head, "--json"])
            result = json.loads(output.getvalue())
            self.assertEqual(code, 1)
            self.assertIn(f"回归表缺失：docs/regression-matrix.md@{head[:8]}", result["reasons"])
            self.assertEqual(result["changed_issues"], [12])
            with contextlib.redirect_stderr(io.StringIO()):
                self.assertEqual(gate.main(["--repo", repo, "--base", "nope", "--head", head]), 2)
                self.assertEqual(gate.main(["--repo", repo, "--base", head, "--head", "v0"]), 2)

    def test_a_merge_commit_reports_only_what_it_changed_itself(self):
        """#875: `git log --cc` lists a merge's own changes (a resolution), not the files it brought in."""
        with tempfile.TemporaryDirectory() as repo:
            self.git(repo, "init", "-q", "-b", "main")
            self.write(repo, "README.md", "x\n")
            self.git(repo, "commit", "-q", "-m", "init")
            self.git(repo, "tag", "v0")
            self.git(repo, "checkout", "-q", "-b", "feat")
            self.write(repo, "docs/a.md", "a\n")
            self.git(repo, "commit", "-q", "-m", "docs: a\n\nIssue: #12")
            self.git(repo, "checkout", "-q", "main")
            self.write(repo, "docs/b.md", "b\n")
            self.git(repo, "commit", "-q", "-m", "docs: b\n\nIssue: #13")
            self.git(repo, "merge", "-q", "--no-ff", "--no-commit", "feat")
            self.git(repo, "commit", "-q", "-m", "merge: 并入 feat\n\nIssue: #12")
            clean = gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))
            self.assertEqual(clean["commits"][0]["files"], [])
            points, _, _ = gate.change_points(clean)
            self.assertEqual(sorted(points[12]["files"]), ["docs/a.md"])
            self.git(repo, "reset", "-q", "--hard", "HEAD~1")
            self.git(repo, "merge", "-q", "--no-ff", "--no-commit", "feat")
            self.write(repo, "src/resolved.ts", "export {}\n")
            self.git(repo, "commit", "-q", "-m", "merge: 并入 feat 并改 src\n\nIssue: #12")
            changes = gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))
            self.assertEqual(changes["commits"][0]["files"], ["src/resolved.ts"])
            points, _, _ = gate.change_points(changes)
            self.assertEqual(gate.runtime_files(points[12]["files"]), ["src/resolved.ts"])

    def merge_repo(self, repo):
        """A repository with v0 (src/a.ts of three lines) and a branch feat cut from it; leaves feat checked out."""
        self.git(repo, "init", "-q", "-b", "main")
        self.write(repo, "README.md", "x\n")
        self.write(repo, "src/a.ts", "one\ntwo\nthree\n")
        self.git(repo, "commit", "-q", "-m", "init")
        self.git(repo, "tag", "v0")
        self.git(repo, "checkout", "-q", "-b", "feat")

    def test_a_merge_that_keeps_one_side_whole_is_attributed_the_change_it_dropped(self):
        """#875: `--cc` lists nothing when a conflict is resolved by taking one side, which silently undoes the other
        side's runtime change; the merge's `Issue:` lines answer for what it dropped."""
        with tempfile.TemporaryDirectory() as repo:
            self.merge_repo(repo)
            self.write(repo, "src/a.ts", "ONE\ntwo\nthree\n")
            self.git(repo, "commit", "-q", "-m", "feat: 改 a\n\nIssue: #12")
            self.git(repo, "checkout", "-q", "main")
            self.write(repo, "docs/b.md", "b\n")
            self.git(repo, "commit", "-q", "-m", "docs: b\n\nIssue: #13")
            self.git(repo, "merge", "-q", "--no-ff", "--no-commit", "feat")
            self.git(repo, "checkout", "HEAD", "--", "src/a.ts")  # the second parent's change is thrown away
            self.git(repo, "commit", "-q", "-m", "merge: 并入 feat\n\nIssue: #14")
            changes = gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))
            self.assertEqual(changes["commits"][0]["files"], ["src/a.ts"])
            points, _, _ = gate.change_points(changes)
            self.assertEqual(gate.runtime_files(points[14]["files"]), ["src/a.ts"])
            self.assertEqual(sorted(points[12]["files"]), ["src/a.ts"])

    def test_a_merge_that_adopts_the_other_side_drops_the_first_parents_change(self):
        with tempfile.TemporaryDirectory() as repo:
            self.merge_repo(repo)
            self.write(repo, "docs/a.md", "a\n")
            self.git(repo, "commit", "-q", "-m", "docs: a\n\nIssue: #12")
            self.git(repo, "checkout", "-q", "main")
            self.write(repo, "src/a.ts", "one\ntwo\nTHREE\n")
            self.git(repo, "commit", "-q", "-m", "fix: 改 a\n\nIssue: #13")
            self.git(repo, "merge", "-q", "--no-ff", "--no-commit", "feat")
            self.git(repo, "checkout", "feat", "--", "src/a.ts")  # takes feat's (v0's) copy: main's change is gone
            self.git(repo, "commit", "-q", "-m", "merge: 并入 feat\n\nIssue: #14")
            changes = gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))
            self.assertEqual(changes["commits"][0]["files"], ["src/a.ts"])

    def test_merges_that_keep_both_sides_changes_drop_nothing(self):
        with tempfile.TemporaryDirectory() as repo:
            self.merge_repo(repo)
            self.write(repo, "src/f.ts", "f\n")
            self.write(repo, "src/same.ts", "same\n")
            self.git(repo, "commit", "-q", "-m", "feat: 改 f\n\nIssue: #12")
            self.git(repo, "checkout", "-q", "main")
            self.write(repo, "src/m.ts", "m\n")
            self.write(repo, "src/same.ts", "same\n")  # the very same change on both sides
            self.git(repo, "commit", "-q", "-m", "fix: 改 m\n\nIssue: #13")
            self.git(repo, "merge", "-q", "--no-ff", "--no-commit", "feat")
            self.git(repo, "commit", "-q", "-m", "merge: 并入 feat\n\nIssue: #14")
            changes = gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))
            self.assertEqual(changes["commits"][0]["files"], [])
            self.assertNotIn(14, gate.change_points(changes)[0])

    def test_a_merge_whose_one_side_already_holds_the_other_sides_change_drops_nothing(self):
        """#875: the result equals main's copy, but main already made feat's change (a cherry-pick, a branch that
        merged the same work first); git's own merge gives the same file, so nothing was thrown away."""
        lines = [f"line {n}" for n in range(1, 21)]
        with tempfile.TemporaryDirectory() as repo:
            self.git(repo, "init", "-q", "-b", "main")
            self.write(repo, "src/a.ts", "\n".join(lines) + "\n")
            self.git(repo, "commit", "-q", "-m", "init")
            self.git(repo, "tag", "v0")
            self.git(repo, "checkout", "-q", "-b", "feat")
            self.write(repo, "src/a.ts", "\n".join(["ONE"] + lines[1:]) + "\n")
            self.git(repo, "commit", "-q", "-m", "feat: 改 a 开头\n\nIssue: #12")
            self.git(repo, "checkout", "-q", "main")
            self.write(repo, "src/a.ts", "\n".join(["ONE"] + lines[1:-1] + ["TWENTY"]) + "\n")
            self.git(repo, "commit", "-q", "-m", "fix: 改 a 开头与结尾\n\nIssue: #13")
            self.git(repo, "merge", "-q", "--no-ff", "--no-commit", "feat")
            self.git(repo, "commit", "-q", "-m", "merge: 并入 feat\n\nIssue: #14")
            # When git cannot merge by itself (an old git, an unwritable object store) nothing is excused.
            real = gate.run_git

            def without_merge_tree(path, *args):
                return (129, "", "unknown option") if args[:1] == ("merge-tree",) else real(path, *args)

            with mock.patch.object(gate, "run_git", side_effect=without_merge_tree):
                changes = gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))
            self.assertEqual(changes["commits"][0]["files"], ["src/a.ts"])
            if not GIT_MERGES_TREES:
                self.skipTest("git merge-tree --write-tree needs git 2.38+")
            changes = gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))
            self.assertEqual(changes["commits"][0]["files"], [])
            self.assertNotIn(14, gate.change_points(changes)[0])

    @unittest.skipUnless(GIT_MERGES_TREES, "git merge-tree --write-tree needs git 2.38+")
    def test_a_conflict_resolved_by_taking_one_side_whole_is_attributed_the_change_it_dropped(self):
        """#875: git's own merge stops on the conflict (exit 1, markers in its tree), so a result that takes main's
        copy whole still differs from it and the dropped feat change stays with the merge; a file main already
        holds feat's change of (src/c.ts) is still excused by git's conflicted merge."""
        lines = [f"line {n}" for n in range(1, 21)]
        with tempfile.TemporaryDirectory() as repo:
            self.git(repo, "init", "-q", "-b", "main")
            self.write(repo, "src/a.ts", "one\ntwo\nthree\n")
            self.write(repo, "src/c.ts", "\n".join(lines) + "\n")
            self.git(repo, "commit", "-q", "-m", "init")
            self.git(repo, "tag", "v0")
            self.git(repo, "checkout", "-q", "-b", "feat")
            self.write(repo, "src/a.ts", "FEAT\ntwo\nthree\n")
            self.write(repo, "src/c.ts", "\n".join(["ONE"] + lines[1:]) + "\n")
            self.git(repo, "commit", "-q", "-m", "feat: 改 a 与 c\n\nIssue: #12")
            self.git(repo, "checkout", "-q", "main")
            self.write(repo, "src/a.ts", "MAIN\ntwo\nthree\n")
            self.write(repo, "src/c.ts", "\n".join(["ONE"] + lines[1:-1] + ["TWENTY"]) + "\n")
            self.git(repo, "commit", "-q", "-m", "fix: 改 a 与 c\n\nIssue: #13")
            self.git(repo, "merge", "-q", "--no-ff", "--no-commit", "-X", "ours", "feat")
            self.git(repo, "commit", "-q", "-m", "merge: 并入 feat\n\nIssue: #14")
            changes = gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))
            self.assertEqual(changes["commits"][0]["files"], ["src/a.ts"])
            points, _, _ = gate.change_points(changes)
            self.assertEqual(gate.runtime_files(points[14]["files"]), ["src/a.ts"])

    @unittest.skipUnless(GIT_MERGES_TREES, "git merge-tree --write-tree needs git 2.38+")
    def test_a_conflict_git_leaves_the_first_parents_copy_for_is_not_excused(self):
        """#875: on a binary or modify/delete conflict git's own merge tree holds the first parent's copy as a
        placeholder, so a merge that keeps main's copy whole equals it; the conflict keeps the dropped feat change
        (a binary change, a deletion) with the merge."""
        with tempfile.TemporaryDirectory() as repo:
            self.git(repo, "init", "-q", "-b", "main")
            self.write(repo, "src/a.ts", "one\ntwo\n")
            Path(repo, "src/b.bin").write_bytes(b"\x00\x01base")
            self.git(repo, "add", "src/b.bin")
            self.git(repo, "commit", "-q", "-m", "init")
            self.git(repo, "tag", "v0")
            self.git(repo, "checkout", "-q", "-b", "feat")
            self.git(repo, "rm", "-q", "src/a.ts")
            Path(repo, "src/b.bin").write_bytes(b"\x00\x02feat")
            self.git(repo, "add", "src/b.bin")
            self.git(repo, "commit", "-q", "-m", "feat: 删 a、改 b\n\nIssue: #12")
            self.git(repo, "checkout", "-q", "main")
            self.write(repo, "src/a.ts", "ONE\ntwo\n")
            Path(repo, "src/b.bin").write_bytes(b"\x00\x03main")
            self.git(repo, "add", "src/b.bin")
            self.git(repo, "commit", "-q", "-m", "fix: 改 a、改 b\n\nIssue: #13")
            self.git(repo, "merge", "-q", "--no-ff", "-s", "ours", "-m", "merge: 并入 feat\n\nIssue: #14", "feat")
            changes = gate.collect(repo, "v0", self.git(repo, "rev-parse", "HEAD"))
            self.assertEqual(changes["commits"][0]["files"], ["src/a.ts", "src/b.bin"])
            points, _, _ = gate.change_points(changes)
            self.assertEqual(gate.runtime_files(points[14]["files"]), ["src/a.ts", "src/b.bin"])

    def test_a_row_verified_before_a_docs_only_commit_passes_end_to_end(self):
        """#718: the matrix cannot name its own revision; it names the code revision before it."""
        with tempfile.TemporaryDirectory() as repo:
            self.git(repo, "init", "-q", "-b", "main")
            self.write(repo, "README.md", "x\n")
            self.git(repo, "commit", "-q", "-m", "init")
            self.git(repo, "tag", "v0")
            self.write(repo, "src/a.ts", "export {}\n")
            self.git(repo, "commit", "-q", "-m", "feat: a\n\nIssue: #12")
            code = self.git(repo, "rev-parse", "HEAD")
            row = ("CI", "unit")
            self.write(repo, gate.MATRIX_PATH, matrix([("R-12", "#12", "OK", f"{code[:8]} 2026-11-28", *row)],
                                                      coverage=areas([(a, "R-12") for a, _ in DEFAULT_AREAS])))
            self.write(repo, gate.RULES_PATH, rules())
            self.git(repo, "commit", "-q", "-m", "docs: 回归表\n\nIssue: #12")
            head = self.git(repo, "rev-parse", "HEAD")
            infos = gate.inspect_revisions(repo, head, [code[:8], "0123abcd"])
            self.assertEqual(infos[code[:8]], {"sha": code, "ancestor": True, "runtime": [], "fake": [], "tree_same": False,
                                               "error": None})
            self.assertIsNone(infos["0123abcd"]["sha"])
            self.assertTrue(infos["0123abcd"]["error"])
            status = Path(repo, "statuses.json")
            smoke = Path(repo, "smoke.json")
            smoke.write_text(json.dumps(key_report("dev-test", head)), encoding="utf-8")
            codex = Path(repo, "codex.json")  # no pull request in this history; keeps the run offline
            codex.write_text(json.dumps({"pulls": {sha: [] for sha in gate.first_parent_commits(repo, "v0", head)}}),
                             encoding="utf-8")
            for state, report, expected in (("success", ["--smoke-report", str(smoke)], 0), ("failure", ["--smoke-report", str(smoke)], 1),
                                            ("success", [], 1)):
                status.write_text(json.dumps({code: state}), encoding="utf-8")
                output = io.StringIO()
                with mock.patch.dict(os.environ, {"RELEASE_GATE_STATUS_FILE": str(status),
                                                  gate.CODEX_FILE_VARIABLE: str(codex)}), \
                        contextlib.redirect_stdout(output):
                    result = gate.main(["--repo", repo, "--base", "v0", "--head", head, "--phase", "promote", "--json",
                                        *report])
                self.assertEqual(result, expected, output.getvalue())
                self.assertEqual(json.loads(output.getvalue())["phase"], "promote")
            # #743: without the report the provider key check is what fails, in the text output too.
            output = io.StringIO()
            with mock.patch.dict(os.environ, {"RELEASE_GATE_STATUS_FILE": str(status)}), contextlib.redirect_stdout(output):
                self.assertEqual(gate.main(["--repo", repo, "--base", "v0", "--head", head, "--phase", "promote"]), 1)
            self.assertIn("密钥一致性", output.getvalue())
            # #738: a not_covered real 2D report fails; the missing stage-1 record of #12 only warns.
            status.write_text(json.dumps({code: "success"}), encoding="utf-8")
            comments = Path(repo, "comments.json")
            comments.write_text(json.dumps({"12": ["只有原因和方案"]}), encoding="utf-8")
            real = Path(repo, "real-2d.json")
            env = {"RELEASE_GATE_STATUS_FILE": str(status), gate.COMMENTS_FILE_VARIABLE: str(comments),
                   gate.CODEX_FILE_VARIABLE: str(codex)}
            for coverage, expected in (("not_covered", 1), ("covered", 0)):
                real.write_text(json.dumps(real_2d_report(coverage, reason="limit_reached")), encoding="utf-8")
                output = io.StringIO()
                with mock.patch.dict(os.environ, env), contextlib.redirect_stdout(output):
                    code_ = gate.main(["--repo", repo, "--base", "v0", "--head", head, "--phase", "promote", "--json",
                                       "--smoke-report", str(smoke), "--real-2d-report", str(real)])
                self.assertEqual(code_, expected, output.getvalue())
                result = json.loads(output.getvalue())
                self.assertEqual(result["warnings"], ["#12：Issue 正文和评论里都没有「调研」或「需求分析」的字样（小修豁免由门禁 Agent 判断）"])
            # A later runtime change makes the same row stale.
            self.write(repo, "src/a.ts", "export const a = 1\n")
            self.git(repo, "commit", "-q", "-m", "fix: a\n\nIssue: #12")
            later = self.git(repo, "rev-parse", "HEAD")
            self.assertEqual(gate.inspect_revisions(repo, later, [code[:8]])[code[:8]]["runtime"], ["src/a.ts"])

    def test_a_commit_with_the_same_tree_on_another_branch_is_found_by_inspect_revisions(self):
        """#957: not an ancestor, same tree; and a runtime change on top of the ancestor stays a runtime change."""
        with tempfile.TemporaryDirectory() as repo:
            self.git(repo, "init", "-q", "-b", "main")
            self.write(repo, "README.md", "x\n")
            self.git(repo, "commit", "-q", "-m", "init")
            self.git(repo, "checkout", "-q", "-b", "side")
            self.write(repo, "src/a.ts", "export {}\n")
            self.git(repo, "commit", "-q", "-m", "side")
            side = self.git(repo, "rev-parse", "HEAD")
            self.git(repo, "checkout", "-q", "main")
            self.write(repo, "src/a.ts", "export {}\n")
            self.git(repo, "commit", "-q", "-m", "main")
            head = self.git(repo, "rev-parse", "HEAD")
            info = gate.inspect_revisions(repo, head, [side[:8]])[side[:8]]
            self.assertEqual((info["sha"], info["ancestor"], info["tree_same"]), (side, False, True))
            self.write(repo, "src/a.ts", "export const a = 1\n")
            self.git(repo, "commit", "-q", "-am", "runtime")
            later = self.git(repo, "rev-parse", "HEAD")
            info = gate.inspect_revisions(repo, later, [side[:8], head[:8]])
            self.assertFalse(info[side[:8]]["tree_same"])
            self.assertEqual((info[head[:8]]["tree_same"], info[head[:8]]["runtime"]), (False, ["src/a.ts"]))

    def no_new_difference_history(self, repo):
        """A fake upstream and a Catalog change (#12), then the matrix, whose "无新增差异" line names that change."""
        self.git(repo, "init", "-q", "-b", "main")
        self.write(repo, "README.md", "x\n")
        self.git(repo, "commit", "-q", "-m", "init")
        self.git(repo, "tag", "v0")
        self.write(repo, "internal/testutil/fakeupstream/tripo/fake.go", "package tripo\n")
        self.write(repo, "internal/catalog/default_catalog.json", "{}\n")
        self.git(repo, "commit", "-q", "-m", "fix: fake 与 Catalog\n\nIssue: #12")
        code = self.git(repo, "rev-parse", "HEAD")
        self.write(repo, gate.MATRIX_PATH, matrix([("R-12", "#12", "OK", f"{code[:8]} 2026-11-28", "CI", "unit")],
                                                  head8=code[:8], coverage=areas([(a, "R-12") for a, _ in DEFAULT_AREAS])))
        self.write(repo, gate.RULES_PATH, rules())
        self.write(repo, "scripts/x.py", "print()\n")
        self.git(repo, "commit", "-q", "-m", "docs: 回归表\n\nIssue: #12")
        return code

    def gate_at(self, repo, code, head):
        """main() at `head`, offline: the CI status of `code`, the smoke report of `head`, no pull request."""
        for name, value in (("statuses.json", {code: "success"}), ("smoke.json", key_report("dev-test", head)),
                            ("codex.json", {"pulls": {sha: [] for sha in gate.first_parent_commits(repo, "v0", head)}})):
            Path(repo, name).write_text(json.dumps(value), encoding="utf-8")
        output = io.StringIO()
        with mock.patch.dict(os.environ, {"RELEASE_GATE_STATUS_FILE": str(Path(repo, "statuses.json")),
                                          gate.CODEX_FILE_VARIABLE: str(Path(repo, "codex.json"))}), \
                contextlib.redirect_stdout(output):
            status = gate.main(["--repo", repo, "--base", "v0", "--head", head, "--phase", "promote", "--json",
                                "--smoke-report", str(Path(repo, "smoke.json"))])
        return status, json.loads(output.getvalue())

    def test_a_no_new_difference_line_checked_before_a_docs_and_scripts_commit_passes_end_to_end(self):
        """#1227: the line cannot name the commit it is written in; it names the revision that was checked."""
        with tempfile.TemporaryDirectory() as repo:
            code = self.no_new_difference_history(repo)
            head = self.git(repo, "rev-parse", "HEAD")
            info = gate.inspect_revisions(repo, head, [code[:8]])[code[:8]]
            self.assertEqual((info["ancestor"], info["runtime"], info["fake"]), (True, [], []))
            status, result = self.gate_at(repo, code, head)
            self.assertEqual(status, 0, result["reasons"])
            self.assertEqual((result["fake"]["areas"], result["fake"]["register_changed"]), (["fake", "catalog"], []))
            self.assertEqual(result["fake"]["no_new_diff"], [f"{code[:8]} 2026-11-28"])
            self.assertEqual(result["fake"]["no_new_diff_checks"],
                             [{"revision": code[:8], "date": "2026-11-28", "valid": True,
                               "basis": "祖先且此后无运行产物与 fake 范围变化", "problem": None}])

    def test_a_no_new_difference_line_checked_before_a_fake_upstream_change_fails_end_to_end(self):
        """#1227: the fake upstream is no runtime artifact (the row stays current), yet the line no longer covers it."""
        with tempfile.TemporaryDirectory() as repo:
            code = self.no_new_difference_history(repo)
            self.write(repo, "internal/testutil/fakeupstream/tripo/fake.go", "package tripo\n\n// changed\n")
            self.git(repo, "commit", "-q", "-m", "fix: fake\n\nIssue: #12")
            head = self.git(repo, "rev-parse", "HEAD")
            info = gate.inspect_revisions(repo, head, [code[:8]])[code[:8]]
            self.assertEqual((info["ancestor"], info["runtime"], info["fake"]),
                             (True, [], ["internal/testutil/fakeupstream/tripo/fake.go"]))
            status, result = self.gate_at(repo, code, head)
            self.assertEqual(status, 1)
            self.assertEqual(result["reasons"], [
                f"fake：改动了 fake, catalog，但 fake 登记表没有修改，回归表的「无新增差异」核对行对候选 {head[:8]} 都无效",
                f"fake：「无新增差异」核对于 {code[:8]}，此后到候选 {head[:8]} 改了 fake 上游、Provider 或 Catalog："
                "internal/testutil/fakeupstream/tripo/fake.go"])
            # A Provider change since the line is a runtime change as well; it is named once, by the line's own reason.
            self.write(repo, "internal/providers/tripo/adapter.go", "package tripo\n")
            self.git(repo, "commit", "-q", "-m", "fix: provider\n\nIssue: #12")
            later = self.git(repo, "rev-parse", "HEAD")
            status, result = self.gate_at(repo, code, later)
            self.assertEqual(status, 1)
            self.assertIn(f"fake：「无新增差异」核对于 {code[:8]}，此后到候选 {later[:8]} 改了 fake 上游、Provider 或 Catalog："
                          "internal/providers/tripo/adapter.go, internal/testutil/fakeupstream/tripo/fake.go",
                          result["reasons"])


REGISTER_ID = "tripo-v3/rig"
SAMPLE = "internal/testutil/fakeupstream/tripo/v3/testdata/rig-779.json"
OLD_SAMPLE = "internal/testutil/fakeupstream/tripo/v3/testdata/rig-old.json"


def register_text(entries):
    return json.dumps({"version": 1, "entries": entries})


def register_entry(status="real", samples=(), entry_id=REGISTER_ID):
    return {"id": entry_id, "provider": "tripo", "api": "v3", "status": status, "samples": list(samples)}


def sample(path=SAMPLE, captured_at="2026-12-01"):
    entry = {"file": path, "provenance": "captured"}
    if captured_at is not None:
        entry["captured_at"] = captured_at
    return entry


def real_call(**fields):
    call = {"api": "tripo/v3/rig/params-a", "issue": 779, "declared_allowed": True, "count": 1,
            "register_entry": REGISTER_ID}
    call.update(fields)
    return call


class RealCallTests(unittest.TestCase):
    """#779: every real call is declared allowed, made once, and fed back into the register as a new sample."""

    def decide(self, calls=None, head=None, base=None, files=(SAMPLE, OLD_SAMPLE), name="real-calls.json", phase="tag"):
        report = None
        if calls is not False:
            report = (name, calls if isinstance(calls, str) or calls is None else json.dumps({"real_calls": calls}))
        head = register_text([register_entry(samples=[sample(OLD_SAMPLE, "2026-11-16"), sample()])]) if head is None else head
        base = register_text([register_entry("constructed", [sample(OLD_SAMPLE, "2026-11-16")])]) if base is None else base
        keys = {"dev-test": ("smoke.json", json.dumps(key_report("dev-test", HEAD))),
                "prod": ("prod.json", json.dumps(key_report("prod", HEAD)))}
        return gate.decide(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), rules(), phase=phase,
                           key_reports=keys, real_calls_report=report, register=(head, base, lambda path: path in files))

    def test_every_condition_met_passes_in_both_phases(self):
        for phase in gate.PHASES:
            with self.subTest(phase=phase):
                result = self.decide([real_call()], phase=phase)
                self.assertEqual(result["status"], "pass", result["reasons"])
                self.assertEqual(result["real_calls"]["problems"], [])
                self.assertEqual(result["real_calls"]["calls"], 1)
                self.assertIn("真实调用（#779）：real-calls.json 1 项 PASS", gate.render(result))

    def test_without_the_option_nothing_is_checked_and_the_agent_is_told(self):
        result = self.decide(False)
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertFalse(result["real_calls"]["given"])
        self.assertIn("未提供台账，按「本次无真实调用」处理", gate.render(result))

    def test_each_broken_condition_fails_with_its_own_reason(self):
        cases = {
            "未声明允许": dict(calls=[real_call(declared_allowed=False)]),
            "超过 1 次": dict(calls=[real_call(count=2)]),
            "在台账里出现多次": dict(calls=[real_call(), real_call(register_entry="tripo-v3/other")]),
            "登记表条目不存在": dict(calls=[real_call(register_entry="tripo-v3/missing")]),
            "登记表条目不是 real": dict(calls=[real_call()], head=register_text([register_entry("constructed", [sample()])])),
            "没有样本": dict(calls=[real_call()], head=register_text([register_entry("real", [])])),
            "样本文件未入库": dict(calls=[real_call()], files=(OLD_SAMPLE,)),
            "缺真实调用日期": dict(calls=[real_call()], head=register_text([register_entry(samples=[sample(OLD_SAMPLE, "2026-11-16"), sample(captured_at=None)])])),
            "没有新增样本": dict(calls=[real_call()], base=register_text([register_entry("constructed", [sample(OLD_SAMPLE, "2026-11-16"), sample()])])),
            "登记表读不到": dict(calls=[real_call()], head=""),
            "base 已是 real，同一 API 只走一次": dict(calls=[real_call()], base=register_text([register_entry(samples=[sample(OLD_SAMPLE, "2026-11-16")])])),
        }
        for expected, kwargs in cases.items():
            for phase in gate.PHASES:
                with self.subTest(case=expected, phase=phase):
                    result = self.decide(phase=phase, **kwargs)
                    self.assertEqual(result["status"], "fail")
                    self.assertIn(expected, "\n".join(result["reasons"]))
                    self.assertTrue(all(reason.startswith("真实调用：") for reason in result["reasons"]), result["reasons"])

    def test_a_base_register_without_the_entry_makes_every_sample_new(self):
        result = self.decide([real_call()], base=register_text([]))
        self.assertEqual(result["status"], "pass", result["reasons"])

    def test_a_broken_report_fails(self):
        cases = {
            "不存在": None,
            "不是 JSON": "{not json",
            "没有 real_calls 数组": {"real_calls": "x"},
        }
        for expected, report in cases.items():
            with self.subTest(case=expected):
                given = report if report is None or isinstance(report, str) else json.dumps(report)
                result = gate.decide(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), rules(), phase="promote",
                                     real_calls_report=("real-calls.json", given),
                                     register=(register_text([]), register_text([]), lambda path: True))
                self.assertEqual(result["status"], "fail")
                self.assertIn(expected, "\n".join(result["reasons"]))

    def test_missing_or_illegal_fields_fail(self):
        for field, value in (("api", ""), ("api", 3), ("issue", "779"), ("issue", 0), ("issue", True),
                             ("declared_allowed", "yes"), ("count", "1"), ("count", 0), ("count", True),
                             ("register_entry", "")):
            with self.subTest(field=field, value=value):
                result = self.decide([real_call(**{field: value})])
                self.assertEqual(result["status"], "fail")
                self.assertIn("字段缺失或非法", "\n".join(result["reasons"]))
        call = real_call()
        del call["register_entry"]
        self.assertIn("字段缺失或非法", "\n".join(self.decide([call])["reasons"]))

    def test_an_empty_list_passes_as_no_real_call(self):
        result = self.decide([])
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["real_calls"]["calls"], 0)

    def test_only_the_issue_number_the_index_and_fixed_words_are_echoed(self):
        host = "gw-internal.corp-fixture.invalid"
        result = self.decide([real_call(api=f"https://{host}/v1/secret-model", declared_allowed=False,
                                         register_entry=f"{host}/entry")], name=f"/opt/private-fixture/{host}/calls.json")
        text = gate.render(result) + json.dumps(result, ensure_ascii=False)
        self.assertEqual(result["status"], "fail")
        self.assertNotIn(host, text)
        self.assertNotIn("private-fixture", text)
        self.assertNotIn("secret-model", text)
        self.assertIn("第 1 项（#779）", text)


PR_HEAD = "6d6ace61b5c4544cf5bd969c9fb0b8bb48b73e0e"
CODEX_BOT = "chatgpt-codex-connector[bot]"
# The marker as GitHub shows it on a real merged pull request (#917): one HTML comment with the JSON.
REAL_CODEX_BODY = (
    "<!-- codex-pull-request-review-summary -->\n"
    '<!-- codex-review-state:v1 {"code_review":{"commit_sha":"6d6ace61b5c4544cf5bd969c9fb0b8bb48b73e0e",'
    '"has_any_findings":false,"has_unresolved_findings":false,"status":"completed"},'
    '"security_review":{"commit_sha":null,"has_any_findings":null,"has_unresolved_findings":null,"status":null}} -->\n\n'
    "<details>\n<summary><strong>Codex Review Summary</strong>: Completed</summary>\n</details>")


def codex_comment(sha=PR_HEAD, status="completed", unresolved=False, author=CODEX_BOT, updated=None, review="code_review"):
    """A Codex state comment; review names the object the code review state sits under."""
    state = {review: {"commit_sha": sha, "has_any_findings": bool(unresolved), "has_unresolved_findings": unresolved,
                      "status": status},
             "security_review": {"commit_sha": None, "has_any_findings": None, "has_unresolved_findings": None,
                                 "status": None}}
    comment = {"author": author, "body": "<!-- codex-pull-request-review-summary -->\n<!-- codex-review-state:v1 "
               + json.dumps(state, separators=(",", ":")) + " -->\n\nsummary"}
    if updated:
        comment["updated_at"] = updated
    return comment


def codex_review(*comments, head=PR_HEAD):
    return {"head": head, "state": gate.codex_state(list(comments)), "error": None}


class CodexReviewTests(unittest.TestCase):
    """#738: the last Codex review of every pull request in the range must be complete, on the PR head, with no
    unresolved finding; the same in both phases. The marker is read only from Codex's own comments."""

    def test_the_marker_of_a_real_comment_is_read(self):
        state = gate.codex_state([{"author": "LeXwDeX", "body": "@codex review"},
                                  {"author": "chatgpt-codex-connector", "body": REAL_CODEX_BODY}])
        self.assertEqual(state, {"commit_sha": PR_HEAD, "has_any_findings": False, "has_unresolved_findings": False,
                                 "status": "completed"})

    def test_only_codex_authored_comments_count_and_the_last_one_wins(self):
        forged = codex_comment(author="LeXwDeX")
        self.assertIsNone(gate.codex_state([forged]))
        self.assertIsNone(gate.codex_state([{"author": CODEX_BOT, "body": "<!-- codex-review-state:v1 {not json} -->"}]))
        self.assertIsNone(gate.codex_state([{"author": CODEX_BOT, "body": '<!-- codex-review-state:v1 {"code_review": 3} -->'}]))
        self.assertIsNone(gate.codex_state([]))
        later = codex_comment(status="in_progress")
        self.assertEqual(gate.codex_state([codex_comment(), later])["status"], "in_progress")
        self.assertEqual(gate.codex_state([later, codex_comment()])["status"], "completed")
        # A comment Codex edited in place after a newer one was written is the latest activity.
        self.assertEqual(gate.codex_state([codex_comment(status="in_progress", updated="2026-12-06T15:00:00Z"),
                                           codex_comment(updated="2026-12-06T14:00:00Z")])["status"], "in_progress")

    def decide(self, phase, reviews, error=None, given=True):
        codex = {"prs": reviews, "error": error} if given else None
        keys = {"dev-test": ("smoke.json", json.dumps(key_report("dev-test", HEAD))),
                "prod": ("prod.json", json.dumps(key_report("prod", HEAD)))}
        return gate.decide(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), rules(), phase=phase,
                           key_reports=keys, codex=codex)

    def test_a_completed_review_of_the_head_without_findings_passes_in_both_phases(self):
        for phase in gate.PHASES:
            with self.subTest(phase=phase):
                result = self.decide(phase, {917: codex_review(codex_comment())})
                self.assertEqual(result["status"], "pass", result["reasons"])
                self.assertTrue(result["codex"]["given"])
                self.assertEqual(result["codex"]["problems"], [])
                self.assertIn("Codex 审核（#738）", gate.render(result))

    def test_every_unfinished_or_unresolved_state_fails_in_both_phases(self):
        other = "0" * 40
        cases = {
            "没有 Codex 审核状态标记": codex_review(),
            "状态是 in_progress": codex_review(codex_comment(status="in_progress")),
            "状态是 failed": codex_review(codex_comment(status="failed")),
            "没有状态": codex_review(codex_comment(status=None)),
            "审核的是 00000000，不是 PR 当前 head 6d6ace61": codex_review(codex_comment(sha=other)),
            "没有 commit_sha": codex_review(codex_comment(sha=None)),
            "commit_sha 不是 40 位小写十六进制": codex_review(codex_comment(sha=PR_HEAD.upper())),
            "有未解决发现": codex_review(codex_comment(unresolved=True)),
            "未写明是否有未解决发现": codex_review(codex_comment(unresolved=None)),
            "状态是 in_progress ": codex_review(codex_comment(), codex_comment(status="in_progress")),
            "读不到 Codex 审核状态（HTTP 403）": {"head": PR_HEAD, "state": None, "error": "HTTP 403"},
            "没有 Codex 审核状态标记 ": {"head": None, "state": None, "error": None},
        }
        for expected, review in cases.items():
            for phase in gate.PHASES:
                with self.subTest(case=expected, phase=phase):
                    result = self.decide(phase, {917: review})
                    self.assertEqual(result["status"], "fail")
                    self.assertIn("#917：" + expected.strip(), "\n".join(result["reasons"]))
                    self.assertTrue(result["reasons"][0].startswith("Codex 审核："))

    def test_a_security_review_state_or_an_old_complete_review_does_not_stand_in(self):
        # Only the code review counts: a marker whose code_review is missing is no marker.
        review = codex_review(codex_comment(review="security_review"))
        self.assertIsNone(review["state"])
        result = self.decide("promote", {917: review})
        self.assertEqual(result["status"], "fail")
        # An earlier complete review of an older head is not the review of the head.
        old = codex_review(codex_comment(sha="1" * 40), head=PR_HEAD)
        self.assertEqual(self.decide("tag", {917: old})["status"], "fail")

    def test_one_failing_pull_request_fails_the_gate_and_the_others_still_pass(self):
        result = self.decide("tag", {916: codex_review(codex_comment()), 917: codex_review(codex_comment(unresolved=True))})
        self.assertEqual(result["status"], "fail")
        self.assertEqual(sorted(result["codex"]["prs"]), ["916", "917"])
        self.assertEqual(result["codex"]["prs"]["916"]["problems"], [])
        self.assertEqual([r for r in result["reasons"] if r.startswith("Codex 审核：")],
                         ["Codex 审核：#917：有未解决发现"])

    def test_a_pull_request_list_that_cannot_be_read_fails_and_no_pull_request_passes(self):
        result = self.decide("promote", {}, error="gh 不可用")
        self.assertEqual(result["status"], "fail")
        self.assertIn("Codex 审核：读不到本次涉及的 PR（gh 不可用）", result["reasons"])
        result = self.decide("promote", {})
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertIn("没有合并的 PR", gate.render(result))

    def test_not_computed_changes_nothing(self):
        result = self.decide("tag", {}, given=False)
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertFalse(result["codex"]["given"])

    def test_the_marker_never_relaxes_other_checks(self):
        text = matrix(passing_rows(last=f"{OLD8} 2026-11-27"))
        result = gate.decide(v196_changes([gate.MATRIX_PATH]), text, rules(), phase="promote",
                             key_reports={"dev-test": ("s.json", json.dumps(key_report("dev-test", HEAD)))},
                             codex={"prs": {917: codex_review(codex_comment())}, "error": None})
        self.assertEqual(result["status"], "fail")

    def test_reviews_come_from_the_file_or_the_fetch_once_per_pull_request(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder, "codex.json")
            path.write_text(json.dumps({"prs": {"917": {"head": PR_HEAD, "comments": [codex_comment()]},
                                                "918": {"head": PR_HEAD, "comments": []}}}), encoding="utf-8")
            reviews = gate.codex_reviews([917, 918, 919, 917], {gate.CODEX_FILE_VARIABLE: str(path)})
            self.assertEqual(reviews[917]["state"]["status"], "completed")
            self.assertEqual(reviews[917]["head"], PR_HEAD)
            self.assertIsNone(reviews[918]["state"])
            self.assertIsNone(reviews[919]["state"])
            broken = gate.codex_reviews([917], {gate.CODEX_FILE_VARIABLE: "/nonexistent/c.json"})
            self.assertIn("不可读", broken[917]["error"])
        self.assertIn("gh 不可用", gate.codex_reviews([5], {})[5]["error"])
        calls = []

        def fetch(number):
            calls.append(number)
            if number == 6:
                raise gate.UsageError("gh api 失败：HTTP 404")
            return {"head": PR_HEAD, "comments": [codex_comment()]}
        reviews = gate.codex_reviews([5, 6, 5], {}, fetch)
        self.assertEqual(calls, [5, 6])
        self.assertEqual(reviews[5]["state"]["status"], "completed")
        self.assertIn("HTTP 404", reviews[6]["error"])

    def test_pull_requests_come_from_merge_subjects_and_the_commit_lookup(self):
        calls = []

        def fetch(sha):
            calls.append(sha)
            return {"a" * 40: [917], "b" * 40: [917, 916]}.get(sha, [])
        numbers, error = gate.codex_pull_numbers(["a" * 40, "b" * 40, "c" * 40], [706], {}, fetch)
        self.assertEqual((numbers, error), ([706, 916, 917], None))
        self.assertEqual(calls, ["a" * 40, "b" * 40, "c" * 40])

        def failing(sha):
            raise gate.UsageError("gh api 失败：HTTP 403")
        numbers, error = gate.codex_pull_numbers(["a" * 40], [706], {}, failing)
        self.assertIn("HTTP 403", error)
        self.assertIn("gh 不可用", gate.codex_pull_numbers(["a" * 40], [], {})[1])
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder, "codex.json")
            path.write_text(json.dumps({"pulls": {"aaaaaaaa": [917]}}), encoding="utf-8")
            env = {gate.CODEX_FILE_VARIABLE: str(path)}
            # A commit the file does not list is unknown, like a failing lookup; a direct push is listed as [].
            numbers, error = gate.codex_pull_numbers(["a" * 40, "c" * 40], [706], env)
            self.assertEqual(numbers, [706, 917])
            self.assertIn("cccccccc", error)
            empty = Path(folder, "empty.json")
            empty.write_text("{}", encoding="utf-8")
            self.assertIn("没有列出提交", gate.codex_pull_numbers(["a" * 40], [], {gate.CODEX_FILE_VARIABLE: str(empty)})[1])
            path.write_text(json.dumps({"pulls": {"aaaaaaaa": [917], "cccccccc": []}}), encoding="utf-8")
            self.assertEqual(gate.codex_pull_numbers(["a" * 40, "c" * 40], [706], env), ([706, 917], None))
            # A PR number written as a string is not dropped silently: the commit counts as unanswered.
            path.write_text(json.dumps({"pulls": {"aaaaaaaa": ["917"], "cccccccc": []}}), encoding="utf-8")
            numbers, error = gate.codex_pull_numbers(["a" * 40, "c" * 40], [706], env)
            self.assertEqual(numbers, [706])
            self.assertIn("提交 aaaaaaaa 的 PR 列表不是整数数组", error)
            self.assertNotIn("没有列出", error)
            # A scalar next to another key that answers for the same commit is not dropped either.
            path.write_text(json.dumps({"pulls": {"aaaaaaaa": 917, "a" * 40: [], "cccccccc": []}}), encoding="utf-8")
            numbers, error = gate.codex_pull_numbers(["a" * 40, "c" * 40], [706], env)
            self.assertEqual(numbers, [706])
            self.assertIn("aaaaaaaa", error)
            self.assertIn("非整数", gate.codex_pull_numbers(["a" * 40], [], {}, lambda sha: ["917"])[1])
            self.assertIn("不可读", gate.codex_pull_numbers(["a" * 40], [], {gate.CODEX_FILE_VARIABLE: "/nonexistent"})[1])

    def test_a_merge_commit_no_merged_pr_owns_is_not_a_direct_push(self):
        """#921: a merge commit on the first-parent line whose PR is not marked merged is looked up through its
        second parent; when that names none either, the gate fails instead of treating it as a direct push."""
        merge, side, push = "a" * 40, "b" * 40, "c" * 40
        parents = {merge: [side]}
        calls = []

        def fetch(sha):
            calls.append(sha)
            return {side: [918]}.get(sha, [])
        # The merge commit itself is owned by nothing, its second parent by #918; the plain commit is a direct push.
        numbers, error = gate.codex_pull_numbers([merge, push], [], {}, fetch, parents)
        self.assertEqual((numbers, error), ([918], None))
        self.assertEqual(calls, [merge, side, push])
        # Nothing on either side: an error naming the merge commit, not the direct push.
        numbers, error = gate.codex_pull_numbers([merge, push], [], {}, lambda sha: [], parents)
        self.assertEqual(numbers, [])
        self.assertIn("aaaaaaaa", error)
        self.assertNotIn("cccccccc", error)
        self.assertIn("不当作直接推送", error)
        # The first lookup alone is enough, and a merge commit without side parents data keeps the old behaviour.
        calls.clear()
        self.assertEqual(gate.codex_pull_numbers([merge], [], {}, lambda sha: calls.append(sha) or [917], parents),
                         ([917], None))
        self.assertEqual(calls, [merge])
        self.assertEqual(gate.codex_pull_numbers([merge], [], {}, lambda sha: []), ([], None))
        # A failing lookup of the side parent is the lookup error, as for any commit.
        def failing(sha):
            if sha == side:
                raise gate.UsageError("gh api 失败：HTTP 403")
            return []
        self.assertIn("HTTP 403", gate.codex_pull_numbers([merge], [], {}, failing, parents)[1])
        # The injected file answers the same way.
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder, "codex.json")
            env = {gate.CODEX_FILE_VARIABLE: str(path)}
            path.write_text(json.dumps({"pulls": {"aaaaaaaa": [], "bbbbbbbb": [918], "cccccccc": []}}), encoding="utf-8")
            self.assertEqual(gate.codex_pull_numbers([merge, push], [], env, None, parents), ([918], None))
            path.write_text(json.dumps({"pulls": {"aaaaaaaa": [], "bbbbbbbb": [], "cccccccc": []}}), encoding="utf-8")
            numbers, error = gate.codex_pull_numbers([merge, push], [], env, None, parents)
            self.assertIn("合并提交 aaaaaaaa", error)
            self.assertNotIn("cccccccc", error)
            # The side parent must be listed too: a missing key is unknown, like a missing commit.
            path.write_text(json.dumps({"pulls": {"aaaaaaaa": [], "cccccccc": []}}), encoding="utf-8")
            numbers, error = gate.codex_pull_numbers([merge, push], [], env, None, parents)
            self.assertIn("没有列出提交 bbbbbbbb", error)
            self.assertNotIn("不当作直接推送", error)
            # An octopus merge: any side parent that a merged PR owns is enough.
            path.write_text(json.dumps({"pulls": {"aaaaaaaa": [], "bbbbbbbb": [], "dddddddd": [919]}}), encoding="utf-8")
            self.assertEqual(gate.codex_pull_numbers([merge], [], env, None, {merge: [side, "d" * 40]}), ([919], None))

    def test_main_fails_a_locally_merged_branch_without_a_merged_pr(self):
        with tempfile.TemporaryDirectory() as repo:
            git = GitCollectionTests().git
            git(repo, "init", "-q", "-b", "main")
            Path(repo, "README.md").write_text("x\n", encoding="utf-8")
            git(repo, "add", "README.md")
            git(repo, "commit", "-q", "-m", "init")
            git(repo, "tag", "v0")
            git(repo, "checkout", "-q", "-b", "feat")
            Path(repo, "a.txt").write_text("a\n", encoding="utf-8")
            git(repo, "add", "a.txt")
            git(repo, "commit", "-q", "-m", "docs: a\n\nIssue: #12")
            side = git(repo, "rev-parse", "HEAD")
            git(repo, "checkout", "-q", "main")
            git(repo, "merge", "-q", "--no-ff", "feat", "-m", "merge: 并入 feat（#12）")
            head = git(repo, "rev-parse", "HEAD")
            self.assertEqual(gate.merge_side_parents(repo, "v0", head), {head: [side]})
            self.assertEqual(gate.merge_side_parents(repo, "v0", side), {})
            path = Path(repo, "codex.json")
            for pulls, expected in (({head[:8]: [], side[:8]: []}, "不当作直接推送"),
                                    ({head[:8]: []}, "没有列出提交")):
                path.write_text(json.dumps({"pulls": pulls, "prs": {}}), encoding="utf-8")
                output = io.StringIO()
                with mock.patch.dict(os.environ, {gate.CODEX_FILE_VARIABLE: str(path)}), contextlib.redirect_stdout(output):
                    gate.main(["--repo", repo, "--base", "v0", "--head", head, "--json"])
                result = json.loads(output.getvalue())
                self.assertEqual(result["status"], "fail")
                self.assertIn(expected, "\n".join(result["reasons"]))
            # A "Merge pull request #N" merge names its PR in the subject: it is not an unowned merge, even when the
            # lookup lists nothing for it or its side parent (the gate goes on to check #13's Codex state).
            git(repo, "checkout", "-q", "-b", "feat2")
            Path(repo, "b.txt").write_text("b\n", encoding="utf-8")
            git(repo, "add", "b.txt")
            git(repo, "commit", "-q", "-m", "docs: b\n\nIssue: #12")
            side2 = git(repo, "rev-parse", "HEAD")
            git(repo, "checkout", "-q", "main")
            git(repo, "merge", "-q", "--no-ff", "feat2", "-m", "Merge pull request #13 from owner/feat2")
            head2 = git(repo, "rev-parse", "HEAD")
            path.write_text(json.dumps({"pulls": {head2[:8]: [], side2[:8]: []}, "prs": {}}), encoding="utf-8")
            output = io.StringIO()
            with mock.patch.dict(os.environ, {gate.CODEX_FILE_VARIABLE: str(path)}), contextlib.redirect_stdout(output):
                gate.main(["--repo", repo, "--base", head, "--head", head2, "--json"])
            reasons = "\n".join(json.loads(output.getvalue())["reasons"])
            self.assertNotIn("不当作直接推送", reasons)
            self.assertIn("#13", reasons)

    def test_main_reads_the_codex_state_of_the_range(self):
        host = "gw-internal.corp-fixture.invalid"
        with tempfile.TemporaryDirectory() as repo:
            git = GitCollectionTests().git
            git(repo, "init", "-q", "-b", "main")
            Path(repo, "README.md").write_text("x\n", encoding="utf-8")
            git(repo, "add", "README.md")
            git(repo, "commit", "-q", "-m", "init")
            git(repo, "tag", "v0")
            git(repo, "checkout", "-q", "-b", "feat")
            Path(repo, "docs").mkdir()
            Path(repo, "docs/a.md").write_text("a\n", encoding="utf-8")
            git(repo, "add", "docs/a.md")
            git(repo, "commit", "-q", "-m", "docs: a\n\nIssue: #12")
            git(repo, "checkout", "-q", "main")
            git(repo, "merge", "-q", "--no-ff", "feat", "-m", "merge: 并入 feat（#12）")
            head = git(repo, "rev-parse", "HEAD")
            self.assertEqual(gate.first_parent_commits(repo, "v0", head), [head])
            path = Path(repo, "codex.json")
            path.write_text(json.dumps({
                "pulls": {head[:8]: [20]},
                "prs": {"20": {"head": PR_HEAD, "comments": [codex_comment(sha="2" * 40, author=host)]}}}), encoding="utf-8")
            output = io.StringIO()
            with mock.patch.dict(os.environ, {gate.CODEX_FILE_VARIABLE: str(path)}), contextlib.redirect_stdout(output):
                gate.main(["--repo", repo, "--base", "v0", "--head", head, "--json"])
            result = json.loads(output.getvalue())
            self.assertEqual(sorted(result["codex"]["prs"]), ["20"])
            self.assertIn("Codex 审核：#20：没有 Codex 审核状态标记（codex-review-state）", "\n".join(result["reasons"]))
            self.assertNotIn(host, json.dumps(result, ensure_ascii=False))


OLD_SHA = "1" * 40


def ledger_row(number="#917", sha=OLD_SHA[:8], conclusion="旧 head", evidence="Issue #1111", agreed="2026-12-10"):
    return f"| {number} | {sha} | {conclusion} | {evidence} | {agreed} |\n"


class CodexConfirmationTests(unittest.TestCase):
    """#1111: the "Codex 审核已确认的 PR" table lets through a stale head and unresolved findings, and nothing else."""

    def decide(self, reviews, *rows, phase="tag", rules_text=None):
        keys = {"dev-test": ("smoke.json", json.dumps(key_report("dev-test", HEAD))),
                "prod": ("prod.json", json.dumps(key_report("prod", HEAD)))}
        text = rules(codex="".join(rows)) if rules_text is None else rules_text
        return gate.decide(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), text, phase=phase,
                           key_reports=keys, codex={"prs": reviews, "error": None})

    def stale(self, **kwargs):
        return {917: codex_review(codex_comment(sha=OLD_SHA, **kwargs), head=PR_HEAD)}

    def codex_reasons(self, result):
        return [reason for reason in result["reasons"] if reason.startswith("Codex 审核：")]

    def test_no_marker_still_fails_whatever_the_table_says(self):
        for conclusion in gate.CODEX_CONCLUSIONS:
            with self.subTest(conclusion=conclusion):
                result = self.decide({917: codex_review()}, ledger_row(conclusion=conclusion))
                self.assertEqual(result["status"], "fail")
                self.assertIn("Codex 审核：#917：没有 Codex 审核状态标记（codex-review-state），审核未完成", result["reasons"])
                self.assertEqual(result["codex"]["confirmed"], [])
                self.assertEqual([item["pr"] for item in result["codex"]["unused"]], [917])

    def test_a_stale_head_without_a_table_row_fails(self):
        result = self.decide(self.stale())
        self.assertEqual(self.codex_reasons(result), ["Codex 审核：#917：审核的是 11111111，不是 PR 当前 head 6d6ace61"])
        self.assertEqual(result["codex"]["confirmed"], [])

    def test_a_valid_row_lets_a_stale_head_through_in_both_phases(self):
        for phase in gate.PHASES:
            with self.subTest(phase=phase):
                result = self.decide(self.stale(), ledger_row(), phase=phase)
                self.assertEqual(result["status"], "pass", result["reasons"])
                self.assertEqual(result["codex"]["confirmed"], [{"pr": 917, "sha": "11111111", "conclusion": "旧 head",
                                                                 "items": ["旧 head"]}])
                self.assertEqual(result["codex"]["unused"], [])
                self.assertTrue(result["codex"]["prs"]["917"]["confirmed"])
                self.assertEqual(result["codex"]["prs"]["917"]["problems"], [])

    def test_a_row_of_the_other_review_does_not_let_anything_through(self):
        for sha in ("22222222", PR_HEAD[:8]):
            with self.subTest(sha=sha):
                result = self.decide(self.stale(), ledger_row(sha=sha))
                self.assertEqual(result["status"], "fail")
                self.assertEqual(self.codex_reasons(result), [
                    "Codex 审核：#917：审核的是 11111111，不是 PR 当前 head 6d6ace61",
                    f"Codex 审核：#917：确认台账的 SHA {sha} 与 Codex 标记的 11111111 不符，不放行"])
                self.assertEqual(result["codex"]["confirmed"], [])
        # A newer Codex review voids the old confirmation: the row names the old marker, the marker is new.
        newer = {917: codex_review(codex_comment(sha=OLD_SHA), codex_comment(sha="3" * 40, updated="2999-01-01T00:00:00Z"))}
        self.assertEqual(self.decide(newer, ledger_row())["status"], "fail")

    def test_a_row_without_evidence_or_date_or_with_a_bad_field_fails(self):
        cases = {
            "没有证据": ledger_row(evidence=""),
            "没有证据 ": ledger_row(evidence="无"),
            "没有用户在聊天里明确同意的日期": ledger_row(agreed=""),
            "没有用户在聊天里明确同意的日期 ": ledger_row(agreed="2026/12/10"),
            "没有用户在聊天里明确同意的日期  ": ledger_row(agreed="2026-13-45"),
            # date.fromisoformat takes these since Python 3.11; the YYYY-MM-DD pattern must turn them away first.
            "没有用户在聊天里明确同意的日期   ": ledger_row(agreed="20261210"),
            "没有用户在聊天里明确同意的日期    ": ledger_row(agreed="2026-W50-4"),
            "结论不在「误报、错误、已修复、已转 Issue、旧 head」之内": ledger_row(conclusion="已确认"),
            "结论「已转 Issue」的证据里没有 Issue 号（写 #N，不能是本 PR 号）": ledger_row(conclusion="已转 Issue",
                                                                         evidence="见提交 abc1234"),
            "结论「已转 Issue」的证据里没有 Issue 号（写 #N，不能是本 PR 号） ": ledger_row(conclusion="已转 Issue",
                                                                          evidence="#917 引入，未修"),
            "PR 号格式不对（写 #N）": ledger_row(number="PR-917"),
            "PR 号格式不对（写 #N） ": ledger_row(number="917"),
            "PR 号格式不对（写 #N）  ": ledger_row(number="#９１７"),  # full-width digits are not PR 917
            "审核 SHA 不是 8 位小写十六进制": ledger_row(sha="1111"),
            "审核 SHA 不是 8 位小写十六进制 ": ledger_row(sha="1111111G"),
        }
        for problem, row in cases.items():
            with self.subTest(problem=problem):
                # Even a row whose PR is not in the range fails: a bad row never passes quietly.
                for reviews in (self.stale(), {918: codex_review(codex_comment())}):
                    result = self.decide(reviews, row)
                    self.assertEqual(result["status"], "fail")
                    self.assertIn(problem.strip(), "\n".join(result["reasons"]))
                    self.assertEqual(result["codex"]["confirmed"], [])
                    self.assertIn("确认台账第 1 行", "\n".join(result["reasons"]))

    def test_two_rows_for_one_pull_request_fail(self):
        result = self.decide(self.stale(), ledger_row(), ledger_row())
        self.assertEqual(result["status"], "fail")
        self.assertIn("Codex 审核：确认台账第 1 行（#917）：同一个 PR 有多行", result["reasons"])
        self.assertIn("Codex 审核：确认台账第 2 行（#917）：同一个 PR 有多行", result["reasons"])
        self.assertEqual(result["codex"]["confirmed"], [])
        # A bad first row does not let a second row of the same PR stand alone either.
        mixed = self.decide(self.stale(), ledger_row(evidence=""), ledger_row())
        self.assertEqual(mixed["status"], "fail")
        self.assertIn("Codex 审核：确认台账第 2 行（#917）：同一个 PR 有多行", mixed["reasons"])
        self.assertEqual(mixed["codex"]["confirmed"], [])

    def test_the_stale_head_conclusion_does_not_let_unresolved_findings_through(self):
        review = self.stale(unresolved=True)
        result = self.decide(review, ledger_row(conclusion="旧 head"))
        self.assertEqual(result["status"], "fail")
        self.assertEqual(self.codex_reasons(result), [
            "Codex 审核：#917：审核的是 11111111，不是 PR 当前 head 6d6ace61",
            "Codex 审核：#917：有未解决发现",
            "Codex 审核：#917：确认台账的结论「旧 head」只放行旧 head，不放行未解决发现"])
        self.assertEqual(result["codex"]["confirmed"], [])
        # Unresolved findings on the PR's own head: 旧 head covers nothing either.
        own = {917: codex_review(codex_comment(unresolved=True))}
        self.assertEqual(self.decide(own, ledger_row(sha=PR_HEAD[:8], conclusion="旧 head"))["status"], "fail")

    def test_a_confirmed_conclusion_lets_unresolved_findings_through_alone_or_with_the_stale_head(self):
        for conclusion in ("误报", "错误", "已修复", "已转 Issue"):
            with self.subTest(conclusion=conclusion):
                own = {917: codex_review(codex_comment(unresolved=True))}
                result = self.decide(own, ledger_row(sha=PR_HEAD[:8], conclusion=conclusion))
                self.assertEqual(result["status"], "pass", result["reasons"])
                self.assertEqual(result["codex"]["confirmed"], [{"pr": 917, "sha": PR_HEAD[:8], "conclusion": conclusion,
                                                                 "items": ["未解决发现"]}])
                both = self.decide(self.stale(unresolved=True), ledger_row(conclusion=conclusion))
                self.assertEqual(both["status"], "pass", both["reasons"])
                self.assertEqual(both["codex"]["confirmed"][0]["items"], ["旧 head", "未解决发现"])
        # "no has_unresolved_findings field" counts as not false, so a row covers it as well.
        silent = {917: codex_review(codex_comment(unresolved=None))}
        self.assertEqual(self.decide(silent, ledger_row(sha=PR_HEAD[:8], conclusion="误报"))["status"], "pass")

    def test_a_transferred_finding_is_confirmed_when_the_evidence_names_an_issue(self):
        own = {917: codex_review(codex_comment(unresolved=True))}
        result = self.decide(own, ledger_row(sha=PR_HEAD[:8], conclusion="已转 Issue", evidence="Issue #1200 跟踪"))
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["codex"]["confirmed"], [{"pr": 917, "sha": PR_HEAD[:8], "conclusion": "已转 Issue",
                                                         "items": ["未解决发现"]}])
        self.assertIn("台账确认 #917 6d6ace61 已转 Issue（放行：未解决发现）", gate.render(result))
        self.assertNotIn("#1200", gate.render(result))
        # The PR's own number next to another Issue number, behind full-width punctuation, still names an Issue.
        mixed = self.decide(own, ledger_row(sha=PR_HEAD[:8], conclusion="已转 Issue", evidence="#917 引入（见 #1104，未修）"))
        self.assertEqual(mixed["status"], "pass", mixed["reasons"])
        for evidence in ("", "见提交 abc1234", "Issue 1200", "Issue #１２００"):
            with self.subTest(evidence=evidence):
                bad = self.decide(own, ledger_row(sha=PR_HEAD[:8], conclusion="已转 Issue", evidence=evidence))
                self.assertEqual(bad["status"], "fail")
                self.assertEqual(bad["codex"]["confirmed"], [])

    def test_a_row_never_lets_through_what_is_not_a_stale_head_or_an_unresolved_finding(self):
        cases = {"状态是 in_progress": self.stale(status="in_progress"),
                 "没有状态": self.stale(status=None),
                 "没有 commit_sha": {917: codex_review(codex_comment(sha=None))},
                 "读不到 Codex 审核状态（HTTP 403）": {917: {"head": PR_HEAD, "state": None, "error": "HTTP 403"}},
                 "读不到 PR 当前 head": {917: codex_review(codex_comment(sha=OLD_SHA), head=None)}}
        for problem, reviews in cases.items():
            with self.subTest(problem=problem):
                result = self.decide(reviews, ledger_row(conclusion="误报"))
                self.assertEqual(result["status"], "fail")
                self.assertIn(problem, "\n".join(result["reasons"]))
                self.assertEqual(result["codex"]["confirmed"], [])

    def test_a_completed_state_is_required_even_with_a_row(self):
        for status in ("in_progress", "failed", None):
            with self.subTest(status=status):
                result = self.decide(self.stale(status=status, unresolved=True), ledger_row(conclusion="误报"))
                self.assertEqual(result["status"], "fail")
                self.assertEqual(result["codex"]["confirmed"], [])

    def test_a_row_outside_the_range_or_with_nothing_to_cover_is_unused(self):
        rows = (ledger_row(number="#555", sha="55555555", conclusion="误报"),
                ledger_row(number="#916", sha=PR_HEAD[:8], conclusion="已修复"))
        reviews = {916: codex_review(codex_comment()), 917: codex_review(codex_comment())}
        result = self.decide(reviews, *rows)
        self.assertEqual(result["status"], "pass", result["reasons"])
        self.assertEqual(result["codex"]["confirmed"], [])
        self.assertEqual(result["codex"]["unused"], [{"pr": 555, "sha": "55555555", "conclusion": "误报"},
                                                     {"pr": 916, "sha": PR_HEAD[:8], "conclusion": "已修复"}])
        self.assertIn("确认台账未用：#555 55555555、#916 6d6ace61", gate.render(result))

    def test_a_row_does_not_cover_another_pull_request(self):
        reviews = {916: codex_review(codex_comment()), 917: self.stale()[917]}
        result = self.decide(reviews, ledger_row(number="#916"))
        self.assertEqual(self.codex_reasons(result), ["Codex 审核：#917：审核的是 11111111，不是 PR 当前 head 6d6ace61"])

    def test_without_a_rules_text_or_a_table_nothing_is_let_through(self):
        keys = {"dev-test": ("s.json", json.dumps(key_report("dev-test", HEAD)))}
        result = gate.decide(v196_changes([gate.MATRIX_PATH]), matrix(passing_rows()), None, phase="promote",
                             key_reports=keys, codex={"prs": self.stale(), "error": None})
        self.assertEqual(result["status"], "fail")
        self.assertEqual(result["codex"]["confirmed"], [])
        no_table = rules().split("## Codex 审核已确认的 PR")[0] + "## 变更记录\n\n| 日期 | 内容 | 原因 | 同意依据 |\n|---|---|---|---|\n| 1 | 2 | 3 | 4 |\n"
        self.assertEqual(self.decide(self.stale(), rules_text=no_table)["status"], "fail")

    def test_the_json_and_the_text_agree_and_echo_no_free_text(self):
        reviews = {916: codex_review(codex_comment()), 917: self.stale(unresolved=True)[917]}
        secret = "Issue #1111 见 gw-internal.corp-fixture.invalid"
        result = self.decide(reviews, ledger_row(number="#918", sha="99999999", conclusion="误报"),
                             ledger_row(conclusion="已修复", evidence=secret))
        self.assertEqual(result["status"], "pass", result["reasons"])
        codex = result["codex"]
        self.assertEqual(codex["confirmed"], [{"pr": 917, "sha": "11111111", "conclusion": "已修复",
                                               "items": ["旧 head", "未解决发现"]}])
        self.assertEqual(codex["unused"], [{"pr": 918, "sha": "99999999", "conclusion": "误报"}])
        text = gate.render(result)
        passed = sum(1 for item in codex["prs"].values() if not item["problems"])
        self.assertIn(f"Codex 审核（#738）：{len(codex['prs'])} 个 PR，通过 {passed}，其中台账确认 {len(codex['confirmed'])} 个 PASS", text)
        self.assertIn("2 个 PR，通过 2，其中台账确认 1 个 PASS", text)
        self.assertIn("台账确认 #917 11111111 已修复（放行：旧 head、未解决发现）", text)
        self.assertIn("确认台账未用：#918 99999999", text)
        for output in (text, json.dumps(result["codex"], ensure_ascii=False)):
            self.assertNotIn("gw-internal", output)
            self.assertNotIn("#1111", output)
            self.assertNotIn("2026-12-10", output)

    def test_the_text_without_a_confirmation_keeps_the_count_at_zero(self):
        result = self.decide({917: codex_review(codex_comment())})
        self.assertIn("1 个 PR，通过 1，其中台账确认 0 个 PASS", gate.render(result))

    def test_the_committed_table_parses_and_every_row_is_valid(self):
        parsed = gate.parse_rules((ROOT / gate.RULES_PATH).read_text(encoding="utf-8"))
        self.assertTrue(parsed["codex_confirmed"], "the committed table did not parse into any row")
        valid, problems = gate.codex_ledger(parsed["codex_confirmed"])
        self.assertEqual(problems, [])
        self.assertEqual(len(valid), len(parsed["codex_confirmed"]))


if __name__ == "__main__":
    unittest.main()
