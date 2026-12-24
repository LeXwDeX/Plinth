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
               "CONTRIBUTING.md", "docs/git-delivery.md")
# #957: dev_test.md section 2 "CI/CD 流程总览" is the only place that describes who triggers CI, how often and over which
# path; every other document carries a pointer to it (AGENTS.md one sentence, no other CI rules, since #889).
OVERVIEW = "CI/CD 流程总览"
# docs/dev-acceptance-rules.md holds the full text of AGENTS.md「验收要求」(moved out of AGENTS.md, #1175), CI rule included.
# The implementation details moved out of docs/architecture.md into docs/architecture/ stay under the same retired-claim scan.
ARCH_DETAIL_DOCS = tuple(sorted(p.relative_to(ROOT).as_posix() for p in (ROOT / "docs" / "architecture").glob("*.md")))
SCANNED_DOCS = ("AGENTS.md", "docs/dev-acceptance-rules.md") + TIMING_DOCS + ("docs/regression-matrix.md", "dev_ops.md") + ARCH_DETAIL_DOCS
POINTER_DOCS = ("AGENTS.md", "docs/dev-acceptance-rules.md", "docs/deployment.md", "docs/git-delivery.md",
                "docs/architecture.md", "docs/acceptance-1.0.md", "CONTRIBUTING.md", "dev_ops.md", "docs/regression-matrix.md")
STAGES = ("①开发中", "②任务收尾", "③dev-test 验收", "④发布候选冻结", "⑤合并版本 PR", "⑥发布门禁", "⑦prod 预准备与激活")
FALLBACK_CHAIN = re.compile(r"自建 runner 上的 Actions[^\n]*>[^\n]*dev-test 主机 CI[^\n]*>[^\n]*GitHub 托管 runner 上的 Actions")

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
    # #957 (maintainer, 2026-12-08): CI only after code-review, only by the reviewer, at best once before a release;
    # Actions runs on the self-built runner, never on a hosted one.
    "由主对话触发 CI": r"由主对话(来)?触发|主对话[^。\n]{0,12}负责触发|reviewer 不手动触发",
    "开发期手动运行 run.py 诊断": r"开发期(可以|允许)?(按需)?手动运行 ?`?python3 scripts/host-ci/run\.py|按需手动运行 ?`?python3 scripts/host-ci/run\.py|开发期可以按需手动运行",
    "维护者按需手动运行 CI": r"由维护者或审查修复那一轮按需运行|由 reviewer 或维护者在需要时手动运行|由维护者手动运行|维护者可对目标分支、发布候选的精确",
    "手动运行落回托管 runner": r"落回 GitHub 托管|走托管 runner|由托管 runner 完成|走 GitHub 托管的 `?ubuntu-latest|托管 `ubuntu-latest`",
    # #957 (maintainer, 2026-12-08): the paths are a fallback chain (self-built runner Actions > dev-test host CI >
    # GitHub-hosted Actions); the gate accepts any of them. The single-path wording is retired.
    "发布门禁只认 host-ci/gates": r"只认 ?`?host-ci/gates|只认主机 CI|发布前 CI 只有一条路径|只走主机 CI 一条路径|只走主机 CI（",
    "Actions 只在主机不可用时替代": r"只在主机(CI )?不可用时|不替代 ?`?host-ci/gates|Actions[^。\n]{0,20}不替代",
    "自建 runner 无条件、不换 runner": r"无条件(使用|跑在|跑)自建 runner|没有落回其他 runner|不换 runner|无条件使用同一组自建 runner",
    # #960 (maintainer, 2026-12-08): CI/CD has no fixed exceptions; every exception is judged by the reviewer and logged.
    # No document may hard-code an exempt case (CodeQL "not counted", "never run" for some situation).
    "写死的 CI 固定例外": r"不(计入|算) ?[「\"]?(CI )?次数|不属于?发布门禁|一律不(跑|触发|运行)[^。\n]{0,8}(CI|门禁)"
                         r"|(?<!没有)(?<!不设)(?<!无)(?<!不是)(?<!并非)(?<!没有任何)(?<!不再有)(?<!不存在)固定例外",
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

    def test_the_overview_in_dev_test_has_the_seven_stages_and_the_fallback_chain(self):
        """#957: dev_test.md section 2 is the one place with the CI/CD overview."""
        dev = read("dev_test.md")
        self.assertEqual(dev.count("### CI/CD 流程总览"), 1)
        overview = dev.split("### CI/CD 流程总览", 1)[1].split("\n### ", 1)[0]
        position = -1
        for stage in STAGES:
            with self.subTest(stage=stage):
                found = overview.find("| " + stage + " |")
                self.assertGreater(found, position, f"stage {stage} is missing or out of order in the overview")
                position = found
        self.assertRegex(overview, FALLBACK_CHAIN)
        for needle in ("只能由 reviewer 触发", "最佳情况下只触发一次", "同一棵树只过一次", "active", "CodeQL",
                       "同一候选（同一棵树）只走链上一条", "不并行跑两条", "runner=github-hosted"):
            with self.subTest(needle=needle):
                self.assertIn(needle, overview)
        self.assertIn("`--force`", dev)
        self.assertRegex(overview, r"code-review[^\n]{0,60}之后", "CI is triggered only after a code-review")

    def test_the_overview_says_there_are_no_fixed_exceptions(self):
        """#960: the reuse and skip cases are defaults judged by the reviewer, not a fixed list of exceptions."""
        overview = read("dev_test.md").split("### CI/CD 流程总览", 1)[1].split("\n### ", 1)[0]
        self.assertIn("**除 P0 外没有固定例外**", overview)
        for needle in ("例外由 reviewer 判断并留痕", "默认沿用、不重跑", "拿不准按沿用、不重跑处理", "只能让 CI 次数不变或更少"):
            with self.subTest(needle=needle):
                self.assertIn(needle, overview)
        # The CodeQL stage no longer carries a hard-coded "not counted" exception; the reviewer judges its effect.
        stage = next((line for line in overview.splitlines() if line.startswith("| ⑤合并版本 PR |")), None)
        self.assertIsNotNone(stage, "the overview has no 「⑤合并版本 PR」 row")
        self.assertIn("CodeQL", stage)
        self.assertIn("由 reviewer 判断并留痕", stage)

    def test_development_runs_small_tests_only_and_p0_is_the_one_exception(self):
        """#1386 (maintainer, 2026-12-24): small tests during development, CI once before a release, P0 changes excepted."""
        overview = read("dev_test.md").split("### CI/CD 流程总览", 1)[1].split("\n### ", 1)[0]
        rows = {name: next((line for line in overview.splitlines() if line.startswith(f"| {name} |")), "")
                for name in ("①开发中", "②任务收尾")}
        self.assertIn("只做小测试", rows["①开发中"])
        self.assertIn("不跑 `scripts/verify-local.py` 全套", rows["②任务收尾"])
        p0 = overview.split("**P0 例外", 1)[1].split("**fallback 链**", 1)[0]
        for needle in ("只放开时机", "**判定**", "拿不准按非 P0", "过 code-review", "由 reviewer", "同一棵树不重跑"):
            with self.subTest(needle=needle):
                self.assertIn(needle, p0)
        # No scanned document asks for the full local run per task, per PR or per merge again.
        full_run = (r"全套只对最终 diff 跑|没有时(才在该 revision 上)?跑一次|再跑一次本机 `--race` 全量"
                    r"|待合并 head 上运行本机|提交前运行\s*`python3 scripts/verify-local|提交 PR 前在本机运行："
                    r"|Run `python3 scripts/verify-local\.py` before|Before opening a PR, run:")
        for path in SCANNED_DOCS + ("README.md", "README.en.md"):
            with self.subTest(path=path):
                self.assertIsNone(re.search(full_run, read(path)))

    def test_each_version_has_one_pull_request_and_one_full_ci(self):
        """#1423 (maintainer, 2026-12-24): one pull request and one full CI per version, P0 changes excepted."""
        overview = read("dev_test.md").split("### CI/CD 流程总览", 1)[1].split("\n### ", 1)[0]
        for needle in ("**每版本一个 PR", "本版唯一的 PR", "不各自开 PR", "**每版本一次", "一次成功的全量 CI", "非 P0 的改动一律进下一版",
                       "由用户决定", "单独开一个 PR、单独触发一次 CI"):
            with self.subTest(needle=needle):
                self.assertIn(needle, overview)
        self.assertIn("每个版本只开一个 PR、只跑一次全量 CI，P0 例外", read("AGENTS.md"))
        retired = r"每个 Issue 单独分支、单独 PR|每个 PR 关闭其 Issue|正常的再一次|正常的第二个候选|对新候选重跑"
        for path in SCANNED_DOCS:
            with self.subTest(path=path):
                found = re.search(retired, read(path))
                self.assertIsNone(found, f"{path} states a retired per-issue PR or repeated CI rule: {found and found[0]}")

    def test_the_overview_says_issues_and_prs_do_not_deal_with_ci(self):
        overview = read("dev_test.md").split("### CI/CD 流程总览", 1)[1].split("\n### ", 1)[0]
        self.assertIn("**Issue 与 PR 不干涉 CI**", overview)
        for needle in ("不写触发 CI 的步骤", "「CI 通过」", "Issue 验收项", "PR 合并条件", "历史 Issue 里与此不一致的旧措辞以本节为准"):
            with self.subTest(needle=needle):
                self.assertIn(needle, overview)

    def test_other_documents_only_point_to_the_overview(self):
        """#957: no other document restates the fallback chain; each one that talks about CI points to the overview."""
        header = read(".github/workflows/ci.yml").split("\nname: CI", 1)[0]
        for path in POINTER_DOCS:
            text = read(path)
            with self.subTest(path=path, topic="pointer"):
                self.assertIn(OVERVIEW, text, f"{path} should point to dev_test.md section 2 「{OVERVIEW}」")
            with self.subTest(path=path, topic="no chain"):
                self.assertIsNone(FALLBACK_CHAIN.search(text), f"{path} restates the fallback chain")
        # The details moved out of docs/architecture.md need no pointer of their own, but must not restate the chain either.
        self.assertTrue(ARCH_DETAIL_DOCS, "docs/architecture/ holds the details moved out of docs/architecture.md")
        for path in ARCH_DETAIL_DOCS:
            with self.subTest(path=path, topic="no chain"):
                self.assertIsNone(FALLBACK_CHAIN.search(read(path)), f"{path} restates the fallback chain")
        rules = read("docs/release-gate.md").split("## 变更记录", 1)[0]
        self.assertIn(OVERVIEW, rules)
        self.assertIsNone(FALLBACK_CHAIN.search(rules), "docs/release-gate.md restates the fallback chain")
        self.assertIn(OVERVIEW, header)
        self.assertRegex(header, r"active", "the ci.yml header says Actions is enabled (the API reads back active), not disabled")

    def test_the_gate_rules_describe_the_accepted_paths(self):
        rules = read("docs/release-gate.md").split("## 变更记录", 1)[0]
        for needle in ("自建 runner 上 Actions", "dev-test 主机 CI", "GitHub 托管 runner 上 Actions", "路径", "RELEASE_GATE_RUNS_FILE",
                       "`status=completed`", "`conclusion=success`", "失败、取消或未完成的不算"):
            with self.subTest(needle=needle):
                self.assertIn(needle, rules)

    def test_the_ci_workflow_routes_the_runner_by_one_input(self):
        workflow = read(".github/workflows/ci.yml")
        route = "${{ inputs.runner == 'github-hosted' && 'ubuntu-latest' || fromJSON('[\"self-hosted\",\"Linux\",\"X64\",\"azure-f16\"]') }}"
        self.assertEqual(workflow.count("runs-on: " + route), 3)
        self.assertEqual(workflow.count("ubuntu-latest"), 3, "the hosted runner label only appears in the three routes")

    def test_agents_md_only_points_to_the_overview(self):
        # #889: CI rules live in dev_test.md section 2; #957: AGENTS.md carries one pointer sentence.
        # re.ASCII: without it CJK counts as a word character, so "主机CI" would slip past \bCI\b.
        lines = read("AGENTS.md").splitlines()
        pointers = [line for line in lines if OVERVIEW in line]
        self.assertEqual(len(pointers), 1, "AGENTS.md has exactly one line that points to the CI/CD overview")
        for needle in ("不自行触发 CI", "Issue、PR", "新对话直接遵循该节"):
            self.assertIn(needle, pointers[0])
        rest = "\n".join(line for line in lines if OVERVIEW not in line)
        found = re.search(r"\bCI\b|GitHub Actions|host-ci|workflow_dispatch|ci\.yml", rest, re.ASCII)
        self.assertIsNone(found, f"AGENTS.md must not carry other CI rules (#889): {found and found[0]}")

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
