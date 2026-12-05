"""The docs must agree on when CI runs and must not bring back retired claims (#876, #877, #892).

Only read-only checks of the committed text: every document that states the CI timing says development runs no CI,
the claims retired by #876 do not reappear, no current document brings back the workflow-based CI removed by #892
(GitHub Actions, the workflow file, its manual trigger), and a rule relaxed in the release gate's change log names
its consent. The patterns are phrases, not whole sentences, so rewording around them keeps the tests green.
"""
from pathlib import Path
import re
import subprocess
import unittest

ROOT = Path(__file__).resolve().parents[2]

# Documents that describe when CI runs. docs/history.md (history) and docs/release-gate.md (its change log
# names the retired rules on purpose) are not scanned for retired claims.
TIMING_DOCS = ("dev_test.md", "docs/deployment.md", "docs/architecture.md", "docs/acceptance-1.0.md",
               "CONTRIBUTING.md", "docs/specgit-project-integration.md")
# Retired by #892: the repository has no CI workflow, so a current document must not describe one. docs/history.md
# (history) and docs/release-gate.md (its change log records the removal) are the only files exempt; CodeQL and
# Dependabot are repository settings, not workflow files, and are not covered by this pattern.
WORKFLOW_CI = re.compile(r"GitHub Actions|ci\.yml|workflow_dispatch|\.github/workflows|GitHub Runner")
WORKFLOW_FREE_FILES = ("Dockerfile.ci", "Dockerfile.go-runtime", "scripts/host-ci/entry.sh", "scripts/host-ci/run.py",
                       "scripts/host-ci/host_run.py")
WORKFLOW_EXEMPT_DOCS = ("docs/history.md", "docs/release-gate.md")

# AGENTS.md carries no CI rules at all since #889 (dev_test.md section 2 is the only source); it is still scanned.
SCANNED_DOCS = ("AGENTS.md",) + TIMING_DOCS + ("docs/regression-matrix.md",)

DEVELOPMENT_RUNS_NO_CI = re.compile(r"(开发过程|开发期)[^。\n]{0,40}不(运行|读|触发)\s*(CI|GitHub Actions|Actions)")

# Claims the rule "CI only before a release, on the exact candidate, by host CI" retired.
RETIRED = {
    "PR 标为就绪触发 CI": r"PR 标为就绪（`ready_for_review`|「PR 标为就绪」照常|标为就绪时(触发|跑)一次|开发完毕标为就绪时跑一次"
                          r"|只在 PR 标为就绪或手动运行",
    "合并要求 host-ci/gates": r"分支保护只要求|合并(只)?要求 ?`?host-ci/gates|每个 PR 在 GitHub Actions",
    "晋级前 Actions 完整运行": r"跑一次 GitHub Runner|完整的 GitHub Actions `CI` 运行|GitHub Runner 完整 CI"
                              r"|晋级 `prod` 前对精确 `main` revision 的最终完整验证|对精确的 `main` revision 必须全绿"
                              r"|取得完整 GitHub Actions CI",
    "pre-push 跑本地十项": r"每个分支推送时 pre-push 会跑本地十项",
    "外部 PR 需要 CI 全部通过": r"外部贡献者的 PR 需要 CI 全部通过|merged after all CI checks pass",
    "主机 CI 时机由全局指令规定": r"主机 CI 何时运行由维护者的全局 agent 指令规定",
}


def read(path):
    return (ROOT / path).read_text(encoding="utf-8")


class CITimingTests(unittest.TestCase):
    def test_every_timing_document_says_development_runs_no_ci(self):
        for path in TIMING_DOCS:
            with self.subTest(path=path):
                self.assertRegex(read(path), DEVELOPMENT_RUNS_NO_CI,
                                 f"{path} should say that development (draft PRs, merges) runs no CI")

    def test_retired_claims_do_not_come_back(self):
        for path in SCANNED_DOCS:
            text = read(path)
            for name, pattern in RETIRED.items():
                with self.subTest(path=path, claim=name):
                    found = re.search(pattern, text)
                    self.assertIsNone(found, f"{path} states the retired claim 「{name}」: {found and found[0]}")

    def test_the_workflow_ci_removed_by_892_does_not_come_back_in_current_documents(self):
        self.assertFalse((ROOT / ".github" / "workflows" / "ci.yml").exists(), "the CI workflow file is gone (#892)")
        # Only tracked documents: ignored local notes and stores (deploy/local, .pnpm-store, handoff.md) are not
        # repository documents and must not fail the gate in a maintainer's checkout.
        listed = subprocess.run(["git", "-C", str(ROOT), "ls-files", "-z", "--", "*.md"],
                                capture_output=True, check=True).stdout.decode()
        documents = sorted(name for name in listed.split("\0") if name and (ROOT / name).is_file())
        self.assertGreater(len(documents), 20, "the scan found the repository documents")
        scanned = documents + list(WORKFLOW_FREE_FILES)
        for name in scanned:
            if name in WORKFLOW_EXEMPT_DOCS:
                continue
            with self.subTest(path=name):
                found = WORKFLOW_CI.search(read(name))
                self.assertIsNone(found, f"{name} describes workflow-based CI again (#892): {found and found[0]}")

    def test_the_workflow_pattern_catches_the_phrases_it_is_meant_to(self):
        for phrase in ("GitHub Actions", "`.github/workflows/ci.yml`", "ci.yml", "on: workflow_dispatch", "GitHub Runner"):
            with self.subTest(phrase=phrase):
                self.assertIsNotNone(WORKFLOW_CI.search(f"见 {phrase} 的说明"))
        for phrase in ("主机 CI", "仓库没有 CI 工作流", "CodeQL 默认扫描", "host-ci/gates"):
            with self.subTest(phrase=phrase):
                self.assertIsNone(WORKFLOW_CI.search(f"见 {phrase} 的说明"))

    def test_agents_md_carries_no_ci_rules(self):
        # #889: CI rules live in dev_test.md section 2 and docs/deployment.md only.
        # re.ASCII: without it CJK counts as a word character, so "主机CI" would slip past \bCI\b.
        found = re.search(r"\bCI\b|GitHub Actions|host-ci|workflow_dispatch|ci\.yml", read("AGENTS.md"), re.ASCII)
        self.assertIsNone(found, f"AGENTS.md must not carry CI rules (#889): {found and found[0]}")

    def test_the_regression_matrix_has_no_actions_gate(self):
        text = read("docs/regression-matrix.md")
        self.assertIsNone(re.search(r"(?m)^\| G4 \|", text), "row G4 (full GitHub Actions CI before promotion) is retired")
        order = text.split("## 2. 每次发布必跑", 1)[1].split("## 3.", 1)[0]
        self.assertNotIn("GitHub Actions", order)

    def test_a_relaxation_in_the_change_log_names_its_consent(self):
        """From 2026-12-06 on, a change log row that relaxes a rule must say who agreed in the last column."""
        section = read("docs/release-gate.md").split("## 变更记录", 1)[1]
        checked = 0
        for line in section.splitlines():
            if not re.match(r"\| 20\d\d-\d\d-\d\d \|", line):
                continue
            cells = [cell.strip() for cell in line.strip().strip("|").split(" | ")]
            if cells[0] >= "2026-12-06" and "放宽" in cells[1]:
                checked += 1
                self.assertIn("同意", cells[-1], f"relaxation of {cells[0]} has no consent: {cells[1][:40]}")
        self.assertGreaterEqual(checked, 2)


if __name__ == "__main__":
    unittest.main()
