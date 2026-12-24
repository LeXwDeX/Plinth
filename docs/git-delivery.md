# Git 交付与协作约定

本项目使用 GitHub 原生 Milestone、Issue 和 PR 管理工作；命令行用 `gh` 与 `git`。

## 项目真源与文件边界

- Milestone 是可选的目标/计划容器；按需复用或创建。
- Issue 是独立目标的范围、方案、验收、进度、阻塞和证据的唯一真源。开始跟踪前检索重复项，Issue 至少写清 Why、Scope、Approach、Acceptance。
- 每个版本只开一个 PR（版本分支 `release/vX.Y.Z` 到 `main`），集成本版全部 Issue 的改动，并关联实现、验证、审查和 CI 记录；Issue 分支直接并入版本分支，不单独开 PR，P0 例外（`dev_test.md` §2「CI/CD 流程总览」）。合并版本 PR 不等于发布。发布仍按单独授权和运维规约进行。
- 仓库内保留产品架构设计、接口/操作规范及静态历史证据。开发计划、工作包、当前状态和验收进度不在本地 Markdown 台账维护；需要跟踪时写入对应原生对象。历史文档只证明其记录时点，不是当前状态来源。

项目入口：Milestones、Issues、Pull requests。

## Git 交付授权与协作约定

以下原写在 `AGENTS.md` 的「Git 与协作」（现「仓库与记录约定」）与「安全与凭据」，现以本节为准；`AGENTS.md` 这两节只留要点。

- **Git 交付常设授权**：为完成功能交付与 `dev-test` 回归，Agent 可自动提交本次任务的改动、推送、把过审的 Issue 分支并入版本分支、创建本版唯一的版本 PR（或 P0 PR），并在满足 `docs/deployment.md`「五阶段发布流程」阶段 2 合并条件后正常合并到发布源 `main`，无需逐次询问；`prod` 的预准备与重启不在此授权内，须用户确认（阶段 5）。只暂存本次任务涉及的改动，不带入无关或他人未交付的改动；不得强推、改写历史、跳过 hooks 或撤销他人改动；遇到门禁、权限或环境阻塞时报告具体原因。
- **GitHub CLI 凭据**：通过 `gh` 读写 GitHub 原生记录时用 `gh auth login` 保存的凭据（本机为系统钥匙串），不从项目 `.env` 读取或自动注入 `GH_TOKEN`/`GITHUB_TOKEN`，显式进程环境按 CLI 自身优先级处理。操作前核实实际账号、目标仓库与权限；不得要求用户把 token 粘贴到对话，不得把登录凭据复制到环境文件等持久配置；凭据缺失或认证、网络失败时按实际诊断报告。
- **提交与推送**：提交消息末尾带 `Issue: #N`；推送写 `git push origin <分支名>`。新建 Issue 时带一个 `kind::*` 标签（如 `gh issue create --label kind::fix`），这是项目约定，仓库内没有自动校验。PR 正文关联 Issue 用 `Refs #N`（本文其余各节里的 `Related: #N` 同义），提交消息与 PR 正文里都不写 `Closes`/`Fixes` 等 closing 关键字，避免合并时误关 Issue；建好 PR 后读回 `closingIssuesReferences` 应为空（合并进默认分支的提交消息同样会关 Issue，这一项读回看不出，须另查各提交消息）。
- **本机轻量钩子（可选）**：`python3 scripts/install-local-verification-hook.py --light commit-msg` 与 `--light pre-push`（默认只预览，加 `--apply` 写入，再加 `--uninstall` 只移除该区块）各装一个轻量区块，不运行本地门禁，与完整门禁区块互不依赖；钩子不纳入仓库，没装时上一条与公开前检查仍靠人工核对，PR 正文也不在钩子的检查范围内。完整口径见 `dev_test.md`「本机轻量钩子」。
  - `commit-msg` 区块拒绝末尾没有 `Issue: #N` 尾注、或含 closing 关键字加 Issue 引用的提交消息，`fix:`、`fix(scope):` 前缀不受影响；`git revert`、`git cherry-pick` 与 rebase 重放的提交不触发它，仍须人工核对。轻量区块先于已有内容运行；已有钩子若会补尾注，请先卸载轻量区块或改由该钩子补写。
  - `pre-push` 区块对每个被推送的 tip 运行 `scripts/check-public-tree.sh`（只看 tip 的树，不逐个检查中间提交），只删除分支的推送不检查；ref 不指向提交（指向 tree 或 blob 的 tag）时无法做公开树检查，直接拒绝推送。
- **合并与关闭**：不启用 GitHub 原生 auto-merge；合并后不依赖平台自动关闭 Issue，关闭由 Agent 在已有授权内显式执行并读回。
- **单一仓库**：`https://github.com/LeXwDeX/Plinth` 是唯一仓库（代码、Issue、PR）；不得向迁移前的内部仓库推送或记录状态。内部完整历史只作维护者本地存档，不推送到本仓库。
- **编号指代**：「内部存档 #N」「内部存档 MR !N」指迁移前内部存档的 Issue/MR，「存档 #N」指私有存档仓库 `LeXwDeX/Plinth-archive`，其余 `#N` 指本仓库；旧文本未加前缀的 `#N` 按 `docs/history.md`「编号对照」判断。
- **公开前检查**：每个提交推送后立即公开，推送前须通过 `python3 scripts/make-public-snapshot.py check --worktree`。
- **GitHub 记录用中文**：Issue、PR 的标题、正文与评论都用中文；标题保留 Conventional Commits 前缀（如 `fix:`、`ci:`），代码标识符与命令原样保留。
- **凭据与环境信息**：凭据与服务器操作的通用规则见用户全局提示词（claude.md）。仓库侧不提交运行环境文件、本地环境文件和数据，不在 Issue 或回复中复制凭据；本项目开源，主机、地址、端口、目录、Compose 名与服务器操作规则不写入仓库文档，只放在不追踪的 `local/`、`deploy/local/`。
- **安全审计**：安全审计只基于当前代码和业务证据，不使用外部 DayBreak 工具。

## 验证与交付

任务开始时检索同一目标的原生 Issue，检查状态、范围和验收；复用准确匹配的 Issue。新目标才创建完整 Issue，并按依赖拆分独立、可验收的工作。只读审查、审计和本地集成维护不要求另建 Issue。文档工作依项目适用的文档规则核对事实、引用和 diff；运行行为变更继续遵守 `dev_test.md` §2 及部署验收要求。

写入 GitHub 前核对目标、身份、Issue/PR 和变更。版本 PR 关联本版全部 Issue；保持 draft 直到 `dev-test` 验收与发布轮完成。用原生状态读回精确 PR head、review、merge 以及应关闭 Issue 的结果；开发期 PR 不运行 CI，不读 CI 状态，发布候选的 CI（reviewer 发布轮里跑的主机 CI）另行读回。命令成功、hook 通知或历史报告都不能单独证明远端交付完成。Milestone、Issue、PR、merge 与 Release 是不同状态；按本轮授权收尾并报告未验证或受阻项。

准备 Issue 正文、PR 最终摘要和关联引用时，把同一次事实变化的相关修改放在一起审阅。先读回现有内容并生成具体差异，写前再次确认正文/更新时间与读回一致；冲突就重新合并，不能覆盖并发编辑。超时或结果不明先读回，禁止盲目重发。只在规范、实现、验证或阻塞变化时更新。

Issue 保存验收逐项结果、精确 source/deployment SHA、环境、关键证据链接、未覆盖范围与阻塞。版本 PR 逐个 Issue 说明触发问题、最终行为、相关本地检查和评审结论（开发期 PR 没有 CI 状态；发布候选的 CI 结果由 reviewer 发布轮按 fallback 链取得，记在发布跟踪 Issue 里）；合并与发布证据按 `dev_test.md` §2 核对。PR 链接 Issue 的规范证据；不复制完整验收台账或为每一步新增 Issue。临时命令输出与工作树私有门禁凭据是运行证据，不成为第二套计划或状态真源。

### 每个 PR head 一个有界观察者

开发期 PR 不运行 CI（`dev_test.md` §2），观察者不用来等 CI；它只用于两件事：Codex 对当前 head 的审核，以及发布候选的 CI（reviewer 发布轮里取得，触发人、路径、次数与证据见 `dev_test.md` §2「CI/CD 流程总览」，#957）。PR 上看到的 CodeQL 是 GitHub 默认设置下的自动安全扫描，自动运行、不由本流程触发；它的结果对发布有什么影响由 reviewer 判断并留痕（见 `dev_test.md` §2「CI/CD 流程总览」）。观察者不把 CodeQL 的检查当作 CI 状态，下面关于 CI 状态的要求只适用于后者（发布候选的 CI）。

指定一个 Agent 负责一个明确 PR、完整 head SHA 和稳定 session；其他 Agent 向该负责人汇总，不同时轮询同一流水线。使用有明确截止时间的 `gh` 原生轮询循环（例如 `gh pr checks <PR号>`，间隔约 60 秒、总时限约 1800 秒）。读取命令退出码之后还须检查报告中的实际 CI 状态；退出 0 不代表 CI 通过。

普通运行阶段只读有界状态；状态未变不反复读取完整 job trace 或重写进度。失败、卡住或需要诊断时才读取相关作业 trace。新 push/head、流水线重试或取消使旧 CI 结果失效：结束旧观察，核对新 head 并重新绑定观察目标。不得把通知、旧 head 的成功或某几个完成作业当作当前 head 的全部门禁成功。到期且未完成则记录实际状态和恢复条件，不能把 timeout 当通过，也不启动无限守护进程。

准备 consequential write 时仍需新的原生读回：ready/merge 前确认当前 head、target、review/discussion 和保护状态（发布候选另核对 CI）；merge 后确认目标合并 SHA 和 Issue 状态。这些读回不属于应省略的重复轮询。

### 实现合并与部署验收分离

版本 PR 一律使用 `Related: #<id>`（或 `Refs #<id>`），未验收的 Issue 保持开放。检查 PR 正文、源提交消息和平台的 closing-Issue 关联，避免夹带 `Closes`/`Fixes` 导致提前关闭。实现审阅、本地检查和保护全部照常执行（开发期 PR 不运行 CI，发布候选的主机 CI 在 reviewer 发布轮取得）；Related-only 只改变关闭时点。

合并后原生确认目标 SHA 已合并且验收 Issue 仍开放；完成同 SHA 对应的发布、L0/L1 和受影响链验收后，把规范证据写入 Issue，再在已有关闭授权内显式关闭并读回。失败时保持开放并按发布协议恢复已验证版本。仅开发 hook/文档且不影响运行产物的改动，记录不需部署的范围依据，仍核对本地检查、评审、合并和关闭（CI 只在发布候选上核对）。普通 merge 授权不等于 Release 发布授权，Related-only 路径不扩大任何授权范围。
