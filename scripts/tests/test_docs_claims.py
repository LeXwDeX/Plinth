"""The docs must agree on when CI runs and must not bring back retired claims (#876, #877).

Only read-only checks of the committed text: every document that states the CI timing says development runs no CI,
the claims retired by #876 do not reappear, and a rule relaxed in the release gate's change log names its consent.
The patterns are phrases, not whole sentences, so rewording around them keeps the tests green.
"""
from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[2]

# Documents that describe when CI runs. docs/history.md (history) and docs/release-gate.md (its change log
# names the retired rules on purpose) are not scanned for retired claims.
TIMING_DOCS = ("dev_test.md", "docs/deployment.md", "docs/architecture.md", "docs/acceptance-1.0.md",
               "CONTRIBUTING.md", "docs/specgit-project-integration.md")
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
    # #957: one path before a release, one run per tree.
    "reviewer 可触发任一条 CI 路径": r"可手动触发任一|两者都可手动触发|reviewer[^。\n]{0,30}可(手动)?触发任一",
    "两条 CI 路径并存": r"两条 CI 路径(都)?(并存|保留|都只手动触发)|并存保留|并存、都保留|并存、都只手动触发|两个 CI 路径并存",
    "主机 CI 不对 PR head 运行": r"对 PR head 不运行|不对 PR head 运行",
    "Actions 已停用": r"Actions 已手动停用|目前手动停用|Actions[^。\n]{0,10}已停用",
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

    def test_the_gate_rules_text_outside_its_change_log_keeps_the_single_path_wording(self):
        rules = read("docs/release-gate.md").split("## 变更记录", 1)[0]
        for name, pattern in RETIRED.items():
            with self.subTest(claim=name):
                self.assertIsNone(re.search(pattern, rules), f"docs/release-gate.md states the retired claim 「{name}」")
        header = read(".github/workflows/ci.yml").split("\nname: CI", 1)[0]
        for name, pattern in RETIRED.items():
            with self.subTest(claim=name, path="ci.yml"):
                self.assertIsNone(re.search(pattern, header), f"ci.yml header states the retired claim 「{name}」")

    def test_one_ci_path_and_one_run_per_tree_are_written_down_the_same_way(self):
        """#957: dev_test.md, deployment, the integration doc, ci.yml and the gate rules say who runs CI, how often and
        whether Actions is disabled with the same words."""
        header = read(".github/workflows/ci.yml").split("\nname: CI", 1)[0]
        for path, text in (("dev_test.md", read("dev_test.md")), ("docs/deployment.md", read("docs/deployment.md")),
                           ("docs/specgit-project-integration.md", read("docs/specgit-project-integration.md")),
                           ("docs/release-gate.md", read("docs/release-gate.md")), (".github/workflows/ci.yml", header)):
            with self.subTest(path=path):
                self.assertRegex(text, r"只在主机(CI )?不可用时", f"{path}: Actions is only a substitute when the host is unavailable")
        for path, text in (("dev_test.md", read("dev_test.md")), ("docs/release-gate.md", read("docs/release-gate.md")),
                           (".github/workflows/ci.yml", header)):
            with self.subTest(path=path, topic="not disabled"):
                self.assertRegex(text, r"active", f"{path}: Actions is enabled (the API reads back active), not disabled")
        dev = read("dev_test.md")
        for needle in ("同一棵树只过一次", "`--force`", "CodeQL", "不计入「CI 次数」", "tree=<tree 前 12 位>"):
            with self.subTest(needle=needle):
                self.assertIn(needle, dev)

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
