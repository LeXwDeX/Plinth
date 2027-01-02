# 部署入口

本文是 Plinth 内部环境部署的入口。用户在仓库根目录说「部署到 <环境>」（例如「部署到 `prod`」）时，Agent 按本文执行。主机、地址、端口、目录与 Compose 名只写在未纳入 Git 的本地部署文件夹 `deploy/local/`，本文和其他仓库文档只用环境名。密钥只在各环境服务器的 `production/runtime.env`（`0600`）中，不进本地环境文件、仓库、Issue 或报告。

自部署（开源用户）不使用本文，见 `README.md` 的 `docker compose` 一条命令部署；外部合作方的统一部署方式与出问题时的录制、诊断包流程见 [合作方部署指南](partner-deployment.md)。

## 1. 环境

| 环境名 | 用途 | 接收的 revision | 数据 | 发布后验收 | 付费生成 |
|---|---|---|---|---|---|
| `dev-test` | 开发测试环境 | 已推送的 `origin/main`，或 `--branch` 指定的版本分支、P0 分支 | 每次发布全新数据（`"data": "ephemeral"`，#28）：不含历史迁移数据，只有运行环境引导的管理员测试账号；缺省为 fake 上游形态（#219，见下文「fake 上游形态」） | 发布脚本自动跑 L0、L1、L1 Agent 并写机器报告（fake 形态，零费用，见 §4）；L2 等真实模型验收只在用户当次同意后以真实形态发布再跑 | 真实形态与付费验收须当次同意（见 `AGENTS.md`） |
| `prod` | 生产环境：单版本、不留残余 | 只接收按 §4 晋级规则通过的精确 revision | 本栈独立，不跨主机复制 | L0、L1、L1 Agent（真实形态不自动跑，按 §6 手动执行并留证） | 不做；测试期付费同意授权不适用 |

只有上表两个环境可部署（#270）。`prod` 即生产机，仓库文档不写具体地址，地址只在本地环境文件。`legacy-formal` 已下线，环境名不再可用（存档 #74）；环境沿革见 [`history.md`](history.md)。

## 2. 本地环境文件

内部环境的地址、路径、账号与运维细节只放在不被 Git 追踪的本地部署文件夹 `deploy/local/`（`.gitignore` 排除；旧位置 `deploy/*.local.json` 也被排除并仍可读取）。环境文件是 `deploy/local/environments.json`：新工作站从 `deploy/environments.example.json` 复制并填写，或由用户/协调会话提供。`scripts/release-env.py` 经 `scripts/local_environments.py` 查找它：先用 `--file` 或 `ART_AI_ENVIRONMENTS_FILE`，再依次找当前检出与主检出（`git rev-parse --git-common-dir` 的上一级）中的 `deploy/local/environments.json` 和旧的 `deploy/environments.local.json`，因此所有 worktree 共用主检出的一份。仓库里的文件只写环境名，具体值都从本地文件读。

| 字段 | 含义 |
|---|---|
| `ssh` | 部署账户与主机，免密 SSH |
| `root` | 发布根：`app/`（源码）、`releases/manifest.txt`、`backups/`、`production/` |
| `base_url` | 冒烟与回执使用的入口 |
| `compose_project` | Compose 项目名；容器为 `<项目>-art-ai-go-1` |
| `protect_projects` | 共享主机上同机其他 Plinth Compose 项目（例如候选栈）；镜像保留不清理它们容器引用的镜像。仓库脚本不写任何环境的项目名（#261），共享主机必须在这里列全；`single_stack` 环境不能设置。由 `release-env.py` 发布的环境若不是 `single_stack`，就按共享主机处理，缺这个字段即报错；文件里与它同主机（`ssh` 主机相同）的每个环境的 `compose_project` 都必须列出，`single_stack` 环境不得与其他环境同主机（#334） |
| `protected_paths` | 迁移工具（`backup-go-production.sh create`、`run-go-etl-container.sh`、`finalize-go-production.sh`）绝不能作为目标的目录：发布根之外的绝对路径列表（例如共享主机上旧 Next 项目根），没有就写 `[]`；由 `release-env.py` 发布的环境必填。`release-env.py` 把「`root` + 本列表」用冒号连成 `ART_AI_PROTECTED_PATHS`：`compose-env` 输出它供手工运行，`release` 经服务器段写入 `production/compose.env`。三个迁移工具在未设置 `ART_AI_PROTECTED_PATHS` 时拒绝运行（finalize 在停旧容器之前），确无受保护目录时须显式设为空串（#334） |
| `backup` | 可选的发布备份策略（#364、#66）：`{"scope": "database", "keep": 2}`（仅 `dev-test`，不得与 `promote_from` 同时出现）表示停机时只备份 `production/data`；`{"scope": "full", "keep": 1}`（`dev-test` 与 `prod` 可设，可与 `promote_from` 同时出现）仍备份 `data`、`storage-go`、`web-data`，成功后同样清理。正常成功清理最多保留最新 `keep` 个已结束发布备份；进行中的快照可临时排除，但不承诺长期额外保留；更早的失败快照也按最新 `keep` 个回收，独立失败报告与诊断日志保留。省略时为全量备份 `data`、`storage-go`、`web-data`，且不自动清理历史备份。`prod` 必须写 `{"scope": "full", "keep": 1}`（#66），全量备份成功后只保留最新 1 份；发布备份不含镜像和日志。`scope` 只接受 `database`/`full`，`keep` 为 1–2（`prod` 只许 1，写 2 即拒绝，#735） |
| `data` | 仅 `dev-test` 可选（#28）：唯一取值 `"ephemeral"`，每次发布都是全新数据，数据库、资产存储与 legacy 缓存用匿名卷、不挂载主机目录；不得与 `backup` 或 `promote_from` 同时出现；省略时为持久数据（`prod` 保持此默认）。`release-env.py` 向服务器段传 `RELEASE_DATA_MODE=ephemeral` |
| `promote_from` | 只能从该环境晋级（`prod` 为 `dev-test`） |
| `single_stack` | 单项目主机：`image_keep`（保留镜像数，含运行镜像）、`keep_source_snapshots`（保留的 `app.prev-*` 数）、`allow_bootstrap`（允许空栈首次启动） |
| `layout` | Compose 主机路径与绑定地址（`GO_WEB_BIND_IP`、`GO_WEB_HOST_PORT`、`GO_PROD_*_DIR`、`GO_LEGACY_*_DIR`，另有两个可选键 `MCP_PUBLIC_BIND_IP`、`MCP_PUBLIC_HOST_PORT`，见 §6「外部 MCP 监听」）；数据目录必须是 `<root>/production/<名称>`，未写时按此导出；legacy 目录没有缺省值，必须写明：单栈环境在 `<root>/production/` 下以 `legacy` 开头，共享主机（`dev-test`）可为发布根之外不含 `..` 的绝对路径 |
| `extra_compose_file` | 追加在主 Compose 文件之后的服务器本地覆盖文件（`<root>/production/` 下，例如固定项目网络子网与容器地址）；只用于本栈服务，隔离预检不用它 |
| `build` | `network`（`docker build --network`，例如构建容器须以宿主源地址访问内网镜像源时为 `host`）、`goproxy`（GOPROXY 构建参数）、`npm_registry`（NPM_REGISTRY 构建参数，单个 http(s) 地址，指向内部包缓存）、`add_hosts`（`docker build --add-host` 的 `主机名:地址` 列表，用于解析内网 Go 代理等构建依赖主机；缺省 npm 源为公共 registry）；仓库缺省 npm 源为公共 `registry.npmjs.org`（#257：仓库不依赖内部源），内部环境只在本地环境文件里设 `npm_registry` |
| `source_transfer` | `pipe`（缺省，`git archive` 经 SSH 管道解包）或 `scp`（本地生成 tar，scp 到 `<root>/releases/` 解包后删除） |
| `managed_by` | 已移除（#74，`legacy-formal` 下线）：环境文件里出现这个字段会被拒绝，并提示删除 |
| `acceptance` | 晋级验收报告所在的 GitHub 仓库 `forge_repo`（`owner/repo`）与 Issue 编号：`issue` 供 `prod`（旧字段 `legacy_formal_issue` 随 `legacy-formal` 下线不再使用，可从环境文件删除）；本仓地址 `forge_url`（验收证据 URL 必须以它开头）。`--acceptance-note` 传该 Issue 下某条 comment 的数字 ID，脚本用 `gh api repos/<forge_repo>/issues/comments/<ID>` 读取，并拒绝属于其他 Issue 的 comment |

查看：`python3 scripts/release-env.py list`、`python3 scripts/release-env.py show <环境>`。

## 3. Agent 工作流

### 授权与运维边界

以下授权与边界原写在 `AGENTS.md`，现以本节为准（范围限 Plinth 栈）。

- **dev-test 常设授权**：`dev-test` 的发布、重启、回滚及有界镜像清理，Agent 可直接执行，无需逐次请示，范围限 Plinth 的 `dev-test` 栈；真实模型验收与测试期付费同意见「付费验收」。
- **dev-test 凭据**：Agent 可直接读取 `dev-test` Plinth 栈现有 `.env`、部署所用运行环境文件及其中的 Provider/API Key，用于本项目开发、调试、发布和真实模型验收；先按部署文档定位该栈实际配置，缺本地 Key 时直接用其已有配置，不再要求用户提供或确认。凭据只在必要的运行进程和受保护的环境文件中使用，只限 Plinth 栈，不用同机其他业务凭据。
- **运维边界**：普通发布仅调用 `scripts/cutover-go-production.sh` 的 preflight，不调用 takeover、不重跑 ETL、不用旧 `deploy.sh` 或 `--remove-orphans`。各环境的发布、回滚、镜像清理和数据目录互相隔离，各栈互不操作；发布脚本不触碰环境文件 `dev-test` 条目 `host_ci.dir` 指定的自建 CI 目录。
- **Agent 专用账号**：`dev-test` 与 `prod` 各留一个 Agent 专用账号做浏览器与 API 验收，按真实用户流程测试，不用用户本人账号。账号名与口令由维护者指定，只存于各环境发布根下不追踪的 `production/agent-test.env`（`AGENT_TEST_USERNAME`/`AGENT_TEST_PASSWORD`，`0600`）及本机不追踪的 `deploy/local/`，不写入 Git、日志或记忆。`release-env.py release <env>` 成功后自动运行 `scripts/smoke/ensure-agent-account.sh`：`dev-test` 由运行环境 `ADMIN_USERNAME`/`ADMIN_PASSWORD` 引导的管理员经管理接口重建，`prod` 保留数据、已存在时只校验可登录；管理员登录失败（如 401）但 Agent 账号能登录时只输出 `WARN` 并以 0 退出（#883），管理员与 Agent 账号都不能登录才失败；主机缺该文件只提示不失败，建号失败时发布已完成、命令返回非零并说明。`release-env.py smoke <env>` 也自动注入这两个变量。Agent 在 `dev-test` 经本地环境文件对应条目的 `base_url` 用它自行登录，不再请用户登录、提供口令或确认。
- **数据与备份**：`dev-test` 每次发布全新数据（环境文件 `"data": "ephemeral"`，仅 `dev-test` 可设，与 `promote_from`、`backup` 互斥），不做发布备份，日志仍写主机 `logs/`。`prod` 保留数据，环境文件必须写 `"backup": {"scope": "full", "keep": 1}`：每次发布全量备份（不含镜像和日志），只在成功路径清理，留最新 1 份。`dev-test` 改写 `backup` 时可用 database 范围，它不是完整回滚：这类快照可能被使用时禁止离线 CAS/task 破坏性维护（`docs/storage-maintenance.md`），不得为回滚删除 CAS 字节。范围、保留、`.release.lock` 与清理边界按 `dev_ops.md`「发布备份范围与保留」执行。
- **镜像保留**：构建前只查清单和容量，不删镜像；新实例健康且成功清单写入后，`dev-test` 才按 `dev_ops.md`「dev-test 主机与镜像保留」保留精确仓库 `art-ai-go-production` 最新五个不同镜像 ID，并保护运行镜像、回滚镜像、`protect_projects` 所列项目引用的镜像与跨仓库共享别名；`prod` 只留运行镜像与本次回滚镜像。只用非强制 `docker rmi <id>`，不得广域 prune 或删容器、卷、数据库备份及其他业务资源，删除失败只警告。

### 五阶段发布流程（#726）

本小节写五阶段各阶段细则，并如实列出尚未实现的部分；纯文档或规则修改且不影响运行产物时只走阶段 1–2。本节后面的「部署到开发测试环境」「部署到 `prod`」、§4 与 §5 是现行脚本的合同。阶段 4、5 的入口是 `release-env.py prepare|activate|finish|discard prod`（#733，§5「prod 预准备与确认后重启」）；它们已在 v1.9.9、v1.9.10 两次真实 `prod` 发布中跑通（prepare、确认卡、activate、健康检查、finish，证据见 #2 评论 7401500585、7443802490）；对真实 `prod` 的每一步动手前仍须向用户出确认卡。

- **阶段 1 需求与方案**：用户与主 agent 确认需求大致方向后，主会话自动派发 `issue-researcher`，调研完成后派发 `requirements-analyst`，两者只读。
  - 调研只取证、不判断：查重；找出相关的旧 Issue、PR 与提交；列出被新需求取代的旧决策；标出新需求与旧 Issue 要求冲突之处。
  - 分析读调研结果，评估对系统与产品（用户体验、使用方式）的影响，给出完整方案：必须含「不做或最小改动」选项，按奥卡姆剃刀选最小方案，每个新增项写明它保护什么；用户提出的方案不是最优解时明说分歧，不得悄悄替换。
  - 主会话把两份输出的结论写进同一 Issue 的正文或任意评论（不要求固定首行格式，行文里出现「调研」或「需求分析」字样即可被门禁识别），审阅后进入开发。小修（文案、小 UX、纯文档订正）豁免。新增任何限制仍按 `AGENTS.md`「少限制用户」在 Issue 写明保护对象与更轻的替代。
- **阶段 2 自测开发**：每个版本一个版本分支 `release/vX.Y.Z` 和一个 PR；每个 Issue 单独分支，过 reviewer 后按依赖顺序并入版本分支，不单独开 PR（P0 例外）。版本 PR 正文逐项列出 `Refs #N`、改动与验证；Issue 在验收后显式关闭。规则见 `dev_test.md` §2「CI/CD 流程总览」（#1423）。
  - 改行为前写清预期、边界与验证路径。Schema/共享接口变更检查 Catalog 校验、公开投影、扩展 discovery、兼容 API、前端消费者、fixture/快照与运行时可用性；跨 Provider 链测成功、失败、跨用户、同/异 Provider、格式不兼容及重试/同意路径。
  - TDD；本机只跑受影响的小测试。开发过程（草稿 PR、标为就绪、push、并入版本分支、合并到 `main`）不触发 CI，合并不要求 CI；CI 的触发、次数、路径与证据只以 `dev_test.md` §2「CI/CD 流程总览」为准（#957）。
  - 版本 PR 的合并条件（在阶段 3 收尾时合并）：Codex 对当前 head 的审核已完成、无未解决发现（见下文「Codex 审核」）。有发现则修复并推送，必要时评论 `@codex review` 重审。
- **阶段 3 `dev-test` 全量回归**：本轮全部 Issue 并入版本分支后，先做本机预检、整体 code-review（high）与 `@codex review` 并修完发现；再按下文「部署到开发测试环境」用 `--branch release/vX.Y.Z` 发布 `dev-test`（全新数据）并完成下面的回归；全部通过后冻结候选，由 reviewer 在版本分支的最终 revision 上触发一次 CI（路径、次数与证据见 `dev_test.md` §2「CI/CD 流程总览」），该 revision 即本版最终候选。此间的修复改了运行产物时，先在 `dev-test` 复验（含升级演练）再触发 CI。
  - 第一轮 fake：发布脚本自动跑 L0、L1、L1 Agent 并写机器报告（§4），再跑 `docs/regression-matrix.md` 中本次相关的行。fake 没有遗漏就不进第二轮。发布轮里 fake 回归行（`scripts/regression/run-fake-rows.py`）与全栈冒烟（`scripts/smoke/smoke-fake-stack.py`）串行：同一时刻只跑一个，前一个结束（含清理一次性栈与数据）再起下一个，不并行抢同一套栈、端口与数据目录；先后顺序不限，不依赖对方的状态（#1151）。
  - 第二轮真实 2D：用真实对话模型驱动 2D 流程，使用真实数据，过程与结果记录在 Issue；`dev-test` 的 2D 真实调用不限量、无需逐次同意（`AGENTS.md`「上游接口与 Fake」）；真实对话经 `--live-chat` 发布，真实 2D 生图只经脚本级成对开关（`--live` 加 `ART_AI_LIVE_ACK=1`），发布命令没有只开 2D 生图的真实形态，`--live-upstream` 含 3D 通道、不在例外内；真实 2D 的入口是脚本直连模型网关，次序是先 fake、fake 与真实不符才走真实一次并回灌 fake，之后继续 fake。据此补全 fake：改 fake 代码，补 fake 接口 SOP 文档。SOP 只回答三件事：fake 支持哪些接口、各返回什么、覆盖哪个 Provider 的哪个 API 版本；不写笔记与历史。回灌后复跑 fake 回归。3D 的遗漏只补 fake；真实 3D、`prod` 与带 `--live-upstream` 的发布须当次同意。
  - 对话模型探测兜底：第二轮的对话模型不通时，不卡在这里。去网关读当前模型列表，按该测试路线对应的模型系列（前缀）动态匹配候选，对各候选做一次极小的对话探测，用第一个能通的继续；探测次数与总时长设宽松上限；401 是凭据问题，直接报错，不换模型。全部不通则退回 fake，并记为测试缺口「真实 2D 回归本次未覆盖」：缺口必须补测（模型恢复后重跑第二轮），补齐前不进入阶段 4，确认卡风险栏也要写明。选用的模型与原因写进报告。覆盖情况写成带 `real_2d` 字段的 JSON 文件交给门禁（`--real-2d-report`，`not_covered` 判失败，用户明确放行时脚本结论仍是失败，放行原话记在 #2 与确认卡），阶段 4 的 `release-env.py prepare prod` 带同一个文件（`--real-2d-report`），未覆盖项会自动写进阶段 5 确认卡的风险栏（[`release-gate.md`](release-gate.md) ⑦）。
  - 收尾：CI 成功后把回填并入版本分支，合并版本 PR（合并提交，不 squash），再以 `main` 精确 revision 带 `--release-version vX.Y.Z` 发布一次 `dev-test`，晋级用这一份镜像。候选的 CI 已在 reviewer 发布轮取得，不再另跑第二轮完整 CI；候选之后只改非运行产物（回填回归表、证据等）的提交默认沿用该结果、不重跑（回填发生在发布轮结束后、reviewer 不再参与，是否沿用以发布门禁 Agent 在结论里写明的依据为留痕，见 `dev_test.md` §2「CI/CD 流程总览」）；CI 成功后不再改运行产物，例外由用户决定（同节「每版本一次」）。随后主会话派发 `release-gate`（只读，全局子 agent，规则见 [`release-gate.md`](release-gate.md)），回执贴到 #2；不通过不进入阶段 4。门禁对本次涉及的 Issue 缺少调研或分析记录只给警告，不拦截。
- **阶段 4 构建与 `prod` 预准备**：进入本阶段之前先做完 §5「发布前核对清单」里本版适用的项（结果记在 #2 或发布 Issue，门禁 ③ 第 7 项核对）。运行镜像在阶段 3 的 `dev-test` 发布里构建（带计划版本名 `--release-version vX.Y.Z`），冒烟机器报告记下运行容器的本地 image ID 与层摘要；测哪个发哪个，送到 `prod` 的必须是这一份（运行镜像不含 fake，见 §5「fake 上游形态」）。`prod` 禁止开发与构建。经用户确认后用 `release-env.py prepare prod` 把镜像与源码送到 `prod` 并做预检，不停止、不重启运行中的服务。验收后尽快 prepare：`dev-test` 只保留最新 5 个镜像（不另加保护）。
- **阶段 5 用户确认后重启更新**：先给用户一张确认卡（`release-env.py activate prod` 不带确认码时打印，退出码 2）：版本、revision、本地 image ID、前一版、风险、预计停机、回退方案。用户同意后才以 `--confirm-image <确认码>`（预准备记录全文 sha256 的前 12 位，绑定镜像、源码、配置、前一版与提示）依次执行：配置备份（最多一份）与命名清楚的临时回退副本 → 重启 → `prod` 冒烟（L0 免费；L1 会调用真实对话模型，须当次同意，可在确认卡里一并取得；按 §6 手动执行并留证；付费验收同样须当次同意）→ 验收 → 删除临时回退副本（`release-env.py finish prod`，之后只能前滚）→ `release-gate` 在打 tag 前再过一次 → tag 与 GitHub Release（§5「版本号与 tag」）。失败按 §7 回滚；回滚失败或环境阻塞如实报告，不降级验收、不跳过失败项。

**Codex 审核**：Codex 是装在 GitHub 仓库上的应用，不在本仓库代码里。触发方式：开 PR 供审查、草稿 PR 转为 ready，或在 PR 评论 `@codex review`。它在 PR 评论里留下机器可读的状态标记，包含审核状态、对应的 head SHA 与是否有未解决发现；合并前核对标记中的 SHA 等于 PR 当前 head，旧 head 的审核不算。发布门禁在 `--base..--head` 范围内对每个已合并 PR 再核对一次这个标记：审核未完成、审的不是 PR 当前 head、有未解决发现都判失败；后两项在「Codex 审核已确认的 PR」确认台账里有有效行时放行（#1111，[`release-gate.md`](release-gate.md) ⑩）。

**现状与差距**：

| 项 | 现状 | 状态 |
|---|---|---|
| 阶段 4 的预准备入口（dev 主机构建后送 `prod`）与阶段 5 的「用户确认后重启」入口 | `release-env.py prepare/activate/finish/discard prod`（#733，§5）。`prepare`、`activate`、`finish` 已在 v1.9.9、v1.9.10 两次真实 `prod` 发布中跑通（证据：#2 评论 7401500585、7443802490；两次载入后的镜像身份比对都通过，否则 prepare 会拒绝）。旧的「在主机上构建并一步重启」入口已删除：`release prod`（带不带 `--build-on-host`）一律拒绝并指向 prepare/activate；tag 阶段门禁也不再接受旧入口写的 `phase: release` 报告。仍未在真机演练：截断的 `docker load` 残留（#742）、窗口内 ssh 中断的现场（#741）、新旧镜像运行 UID 不同时日志目录的 `chown`/还原（#742）、activate 失败后回滚与 `discard` 的真机现场（#741）；这四项由 #741、#742 跟踪 | 已实现，旧入口已拒绝；四项现场未演练 |
| 对话模型探测兜底的共用小工具 | `scripts/smoke/chat_probe.py`（#734，用法见 `scripts/smoke/README.md`「对话模型探测兜底」）：按路线前缀匹配网关当前模型列表并做极小探测；只有本地桩与 fake 上游的单测，尚未对真实网关运行 | 已实现，真实网关未验证 |
| Fake 接口 SOP 文档及其生成 | 只有 fake 验证登记表 [`fake-register.md`](fake-register.md)（记 `real`/`constructed`/`gap`），没有按接口回答「支持什么、返回什么、覆盖哪个 API 版本」的 SOP | 待实现 |
| 门禁对调研与分析记录的警告项 | `scripts/release-gate.py` 的 ⑧（[`release-gate.md`](release-gate.md)）：Issue 正文和评论里都没有「调研」或「需求分析」字样只警告；同时新增 ⑦ 真实 2D `not_covered` 判失败与 ⑩ 已合并 PR 的 Codex 审核状态核对（#738）；合并前仍由人工核对 Codex 审核 | 已实现（单测） |

其余各项另开 Issue 跟进。

### 现行脚本流程

前提：要发布的提交已推送到 `origin/main`、版本分支 `release/vX.Y.Z` 或 P0 分支 `hotfix/<名称>`；测试按 `dev_test.md` §2。

**部署到开发测试环境（`dev-test`）**

1. `python3 scripts/release-env.py release dev-test`（发布 `origin/main`；合并前验收加 `--branch release/vX.Y.Z` 或 `--branch hotfix/<名称>`，发布该分支已推送的最新提交，其他分支一律拒绝，`prod` 不接受；同步 → 构建 → preflight → 备份 → Compose 更新 → 健康 → 失败自动回滚；`data: ephemeral` 时无备份，见下文「全新数据发布」；缺省为 fake 上游形态，真实形态加 `--live-upstream` 并设 `ART_AI_LIVE_ACK=1`，见下文「fake 上游形态」）。
2. 核对容器 OCI revision 等于所发布分支的完整 SHA（`release-env.py smoke` 设置的 `EXPECT_SHA` 即读自容器标签，L1 Agent 冒烟同时比对 `/api/version`）。
3. fake 形态下发布脚本接着自动建 Agent 专用账号并跑 §6 的 L0、L1、L1 Agent，报告落在发布根（§4）。真实形态不自动跑：按 §6 手动执行这三层（L1 会调用真实对话模型，须先取得当次同意），再跑本次改动相关的页面、API 与 Agent/生成链路验收。
4. 全部 PASS 后，在 `acceptance.issue` 写入一条 §4 格式的验收报告 note；记下 note ID。机器报告不用复制到 Issue，晋级时脚本直接读源环境发布根下的那一份。

**部署到 `prod`**

1. 确认目标 revision 在 `dev-test` 已按上面第 1–4 步稳定通过（`dev-test` 发布带计划版本名 `--release-version vX.Y.Z`），并取得验收报告 note ID。不满足就停止并告诉用户缺什么，不降级验收。
2. 预准备（阶段 4，动手前向用户出确认卡）：`python3 scripts/release-env.py prepare prod --release-version vX.Y.Z --acceptance-note <noteID>`；不给 `--revision` 时取 `dev-test` 当前运行的 revision，也可给一个更早的已验收完整 SHA。晋级核对同 §4；随后核对镜像身份、传输镜像与源码、预检并写预准备记录，最后打印确认卡。不停服。
3. 确认后重启（阶段 5）：把确认卡交给用户；用户同意后 `python3 scripts/release-env.py activate prod --confirm-image <确认码>`（卡上给出）。不带 `--confirm-image` 时只打印确认卡并以退出码 2 结束；之后任何一次 prepare（哪怕失败）都会作废这张卡。
4. 冒烟（§6），核对 revision；验收通过后 `python3 scripts/release-env.py finish prod` 删除本次全量回退副本与配置副本，之后只能前滚。下一次 prepare 要求上一次 activate 已 finish。
5. 在 #270 记录部署 SHA、冒烟结果与异常；不写回本文。

放弃一次预准备，或 activate 失败后重试同一镜像：`python3 scripts/release-env.py discard prod`（清理 `app.next`、记录、已载入的镜像与失败快照，最后留证），再 prepare、activate 一次；仍失败就回 `dev-test` 重新验收。activate 失败时 `release-env.py` 按失败报告的阶段给出下一步：只有前一版已健康恢复才建议 discard；回滚没有健康结束或找不到失败报告时先人工恢复，再 `discard prod --i-have-recovered`。旧入口 `release prod [--build-on-host]` 已拒绝（#733）：新路径已在 v1.9.9、v1.9.10 真机跑通，旧的在 `prod` 上构建并一步重启的流程不再存在，命令只打印指向 prepare/activate 的提示，不连接任何主机。

失败时按 §5 的自动回滚结果和报告处理；冒烟失败按 §7 手工回滚，记录证据后回到本地修复，并重新经过 `dev-test` 验收再晋级。

## 4. 晋级规则与验收报告

开发测试环境（包括 Agent 测试）全部稳定通过以后，才发布到 `prod`。`release-env.py` 对有 `promote_from` 的环境强制执行，任一项不满足即拒绝且不联系目标主机：

- revision 是 40 位小写完整 SHA，且是 `origin/main` 的祖先；
- 源环境的成功发布清单（`<root>/releases/manifest.txt`）中有该 revision 与报告中的同一镜像标签；
- 源环境发布根下该 revision 的**机器冒烟报告**存在时，其 L0、L1、L1 Agent 三层都是 `status` 为 `pass`、`failed: 0`、`passed > 0`、`skipped: 0`、`soft_failed: 0`；报告缺失时按下面的回退规则只核对 Issue comment；
- `acceptance.issue` 下指定的 comment 中恰有一个如下 JSON fenced block，四项检查都是 `pass`、`failed: 0`、`passed > 0`、`skipped: 0`、`soft_failed: 0`，每项证据为本仓库内的完整 URL（校验函数在 `scripts/release-promotion.py`，`release-env.py` 加载，`scripts/tests/test_release_promotion.py`、`scripts/tests/test_release_env.py` 覆盖）；
- 该报告是格式 2（`"prod_promotion": 2`，#707），其 `release_gate.status` 为 `pass`，`release_gate.evidence` 是本仓库某个 Issue comment 的完整 URL（`<forge_url>/issues/<N>#issuecomment-<id>`）；被引用的 comment 属于该 Issue，其中恰有一个发布门禁回执 JSON 块（见下），`release_gate` 为 `1`、`revision` 与候选完整一致、`status` 为 `pass`。门禁规则见 [`docs/release-gate.md`](release-gate.md)。

```json
{
  "prod_promotion": 2,
  "revision": "<完整40位小写SHA>",
  "image_tag": "<dev-test manifest 中对应的精确标签>",
  "checks": {
    "L0": {"status": "pass", "failed": 0, "passed": 1, "skipped": 0, "soft_failed": 0, "evidence": "<本仓 Issue/MR note 完整 URL>"},
    "L1": {"status": "pass", "failed": 0, "passed": 1, "skipped": 0, "soft_failed": 0, "evidence": "<…>"},
    "L1_agent": {"status": "pass", "failed": 0, "passed": 1, "skipped": 0, "soft_failed": 0, "evidence": "<…>"},
    "related": {"status": "pass", "failed": 0, "passed": 1, "skipped": 0, "soft_failed": 0, "evidence": "<本次相关浏览器/Agent 验收 note URL>"}
  },
  "release_gate": {"status": "pass", "evidence": "<门禁回执所在 Issue comment 的完整 URL>"}
}
```

门禁回执由门禁 Agent 在门禁通过时输出，由人或主会话贴到 #2 的评论里：

```json
{"release_gate": 1, "revision": "<完整40位小写SHA>", "status": "pass", "rules_version": 1, "base": "<上一个 tag>", "changed_issues": [704, 705], "checked_at": "<UTC 日期>"}
```

`related` 覆盖本次改动涉及的浏览器与 Agent 验收（本次需要 L2 真实模型链路时，只在用户当次同意后按 `scripts/smoke/README.md` 执行并计入，见 `AGENTS.md`「上游接口与 Fake」）。脚本无法判断「稳定」本身：报告只能在全部检查实际通过后写入，有失败、跳过或软失败就不写。

格式 1（`"prod_promotion": 1`，没有 `release_gate`）是 #707 之前的历史回执：`scripts/release-promotion.py` 仍能解析它，#2 里已有的旧回执不需要补门禁；但 `release-env.py prepare prod` 对每一次新的晋级都要求格式 2，格式 1 报告、缺 `release_gate`、门禁回执的 revision 不一致或 `status` 不是 `pass` 一律拒绝，且不联系目标主机。

### 机器冒烟报告（`release-env.py` 自动产出，#411）

`dev-test` 的 fake 形态发布成功后，`release-env.py` 依次跑 `smoke-l0-browser-boot.sh`、`smoke-l1-free.sh`、`smoke-l1-agent-mode.sh`，把脚本自己的汇总行（`PASS=<n> FAIL=<n>[ SKIP=<n>]` 与 `SOFT-FAIL` 行）读成一份 JSON，落在发布根下不追踪的位置：

- 报告：`<root>/production/reports/smoke-<revision>.json`
- 每层日志：`<root>/production/reports/smoke-<revision>/<层名>.log`（`0600`，目录 `0700`）

```json
{
  "schema": "plinth.smoke-report",
  "version": 2,
  "environment": "dev-test",
  "revision": "<完整40位小写SHA>",
  "image_tag": "<短SHA>-<时间>",
  "image_id": "sha256:<64 hex>",
  "image_layers_sha": "sha256:<64 hex>",
  "upstream_shape": "fake",
  "started_at": "2026-11-22T01:02:03Z",
  "finished_at": "2026-11-22T01:07:04Z",
  "checks": {
    "L0": {"status": "pass", "passed": 4, "failed": 0, "skipped": 0, "soft_failed": 0,
           "script": "smoke-l0-browser-boot.sh", "started_at": "…", "finished_at": "…",
           "log": "<root>/production/reports/smoke-<revision>/L0.log"},
    "L1": {"status": "pass", "passed": 9, "failed": 0, "skipped": 0, "soft_failed": 0, "…": "…"},
    "L1_agent": {"status": "pass", "passed": 40, "failed": 0, "skipped": 0, "soft_failed": 0, "…": "…"}
  }
}
```

- 判定：脚本退出码 0、汇总行 `failed=0`、`skipped=0`、输出无 `SOFT-FAIL` 行且 `passed>0` 才是 `status: "pass"`；`SKIP:`、`SOFT-FAIL:`、`PAID-TASK-ALERT`、非零退出码和缺汇总行都记 `fail`。判定规则与 `scripts/release-promotion.py` 的 `check_passed` 同一份，Issue comment 与机器报告因此口径一致。
- 落盘与失败：三层都会跑完再写报告；报告写不出去或某层不是 `pass` 时发布命令返回非零，但**发布本身不回滚**（这三层不在自动回滚范围）。先在关联 Issue 记录证据与失败层，按部署协议恢复上一个已验证版本，再修复并重跑受影响检查与发布验收；回滚失败或环境阻塞如实报告，不降级验收、不跳过失败项。任何一层 skip 或 soft-fail 都不得记成 PASS，也不得只跑其中一两层就晋级；不接受手写结论，也不再人工复跑。
- 回退：源环境没有该 revision 的报告时（例如 #411 之前发布的版本），晋级只核对 Issue comment，命令会打印一行提示；报告存在即核对，不存在的报告不会当成通过。
- 真实形态（`prod` 与带 `--live-upstream` 的 `dev-test`）不自动跑 L0/L1/L1 Agent，也不写冒烟报告：L1 会调用真实对话模型，须每次取得当次同意，按 §6 手动执行。只读、不计费的密钥一致性检查照样在发布后运行，结果写成独立的 provider-keys 报告（见下文）。
- 密钥一致性（#743，字段 `provider_keys`，随 `version` 1 引入，2 照旧）：见下文「密钥一致性检查」。值为 `{"status": "pass"|"fail", "reason": null|"<分类>", "mode": "check"|"plan"|"align", "not_enabled": [变量名…]}`，计划或对齐时另有 `would_align`/`aligned`；该项日志 `smoke-<revision>/provider_keys.log`（只含协议行）。检查不通过时发布命令返回非零（发布本身不回滚），与三层同一口径。`smoke_checks_from_report`（晋级核对）忽略这个字段，没有它的旧报告照常读取；只有发布门禁按它判断（[`release-gate.md`](release-gate.md) ⑤，旧报告在门禁里判失败，门禁同时要求报告里有 `checks.L0/L1/L1_agent` 三层结构）。
- 镜像身份（#733 引入，#742 起为 `version` 2 的必需字段）：报告有 `image_tag`、`image_id`（运行容器的 `.Image`，本地 image ID，不是 registry digest）与 `image_layers_sha`（`RootFS.Layers` 各行加换行后的 sha256）。冒烟时读不到运行镜像，报告照写但缺这三个字段，发布命令返回非零并提示重新发布 `dev-test`（发布本身不回滚）；`smoke_checks_from_report` 对 `version` 2 缺字段或字段格式不对的报告一律拒绝，晋级因此停在「smoke report refused」，不会把没测过身份的镜像送进 `prod`。`version` 1 的旧报告（#742 之前写的）仍可读：没有这些字段时 `prepare` 显式警告并写进确认卡（提示 `smoke-report-without-image-id`），有字段时照样严格校验。`prepare` 用这些字段证明送去 `prod` 的就是测过的那一份。两台主机存储驱动不同时的降级比较（只比层摘要与标签、不比镜像 config）仍待真机样本，见 #742 第 1 点。

### 密钥一致性检查（#743）

已启用的出图连接与聊天用同一个密钥：Google 出图的 `GEMINI_API_KEY` 与 GPT 出图的 `OPENAI_API_KEY`（Catalog 连接 `openai-images` 的 `api_key_setting` 是 `openai_api_key`；`GPT_API_KEY` 是 `LLM_CONNECTIONS` 里第二个聊天连接的密钥，不是出图密钥）设了值时都必须等于 `LLM_API_KEY`。其他 Provider（Tripo、Meshy、即梦、Hyper3D、抠图等）不在此列。连接与探测写在 `scripts/smoke/check-provider-keys.sh` 开头的常量里。

- **启用口径（维护者代理决定，2026-11-29）**：相等与必填不对所有使用者硬性生效。按 [`provider-configuration.md`](provider-configuration.md)：密钥为空或没设的连接是未启用；脚本与产品一样只读 `GEMINI_NATIVE_BASE_URL` 判断 Gemini 是否启用并探测原生 `v1beta` 路径（密钥放 `x-goog-api-key` 头，#1122、#1124），没有该地址时算未启用，残留的 `GEMINI_BASE_URL` 不被读取；`OPENAI_BASE_URL` 留空是合法配置，用 OpenAI 官方缺省地址，探测也打这个地址。这四个变量都没有已弃用别名。未启用的连接输出一行 `NOT-ENABLED:`、写进报告的 `not_enabled`，不比较、不探测、不算失败；门禁只接受 `pass`，并在输出里列出未启用的连接供审阅。只要有一个连接已启用，`LLM_API_KEY` 就是必填。
- **检查（只读，所有环境缺省都跑）**：`release-env.py` 经 ssh 把脚本送进目标主机的 `bash -s`（`prod` 的 `activate` 改用主机上已核对树摘要的那份脚本，见下），读 `<root>/production/runtime.env`：已启用的密钥都等于聊天密钥；再对每个已启用连接按产品自己的请求路径（base URL 去掉末尾斜杠 + `/` + Offering 的 endpoint，密钥放在 Catalog 为该连接声明的头里：Gemini 为原生 `v1beta/models/gemini-nano-banana-3:generateContent`、`x-goog-api-key`，OpenAI 为 `images/generations`、`Authorization: Bearer`）做对照探测：同一端点先用脚本里固定的假密钥（常量，不是任何真实密钥）、再用被检密钥各发一次空 JSON 体 `{}` 的 POST。空请求体不带模型与提示词，不生成、不计费。判定：假密钥得 401/403 且被检密钥得 400/422 才通过；被检密钥得 401/403 判 `gateway-rejected`（403 也按失败处理）；没有 HTTP 应答判 `probe-unreachable`；其余组合（被检密钥 200、3xx、404、405、429、5xx，假密钥没被拒，超时）判 `probe-inconclusive`。空请求体得到 200 说明网关不正常，同样不算通过。curl 第一个参数是 `-q`（不读 `~/.curlrc`），不跟随重定向，`--noproxy '*'` 不走代理环境变量；密钥只经 curl 的标准输入配置传递，不进命令行参数。`PROVIDER_KEYS_CURL` 换桩只在 `PROVIDER_KEYS_TEST=1` 时生效（离线测试用）。
- **探测依据**：2026-11-29 在 `dev-test` 上做过只读的对照探测（空请求体，不计费），确认网关先认证、后校验请求体。Gemini `chat/completions`：真密钥 400、假密钥 401。OpenAI `images/generations`：当时的 `OPENAI_API_KEY` 401、假密钥 401、聊天密钥 400。所以 401 以外的状态码不能一概当作通过。这次探测打的是 #1124 前 Gemini 的 `chat/completions` 路径；原生 `v1beta` 路径 2026-12-10 在 `dev-test` 上用无效的 decoy 密钥做过一次空请求体探测（不计费）：401，与判表一致（#1122）；同日用真实密钥发一次同样的空请求体，应答 400（请求体缺 `contents`），也与判表一致；发布时脚本自己的探测仍会再核对，网关应答不同时判 `probe-inconclusive`，不会被当作通过。
- **fake 形态也会探测真实网关**：fake 形态的 `dev-test` 发布用 fake 上游，但这项检查读的是 `runtime.env` 里的真实网关地址与密钥，会对真实网关各发两次不计费的认证探测（空请求体，不生成）。这一条已获接受，写在这里供核对。
- **输出**：只有以 `PASS:`、`FAIL:`、`PLAN:`、`ALIGNED:`、`RESTORED:`、`NOT-ENABLED:`、`WARN:` 开头的行（变量名、原因分类、HTTP 状态码）和末行 `PROVIDER-KEYS status=pass|fail[ reason=…][ aligned=…| would_align=…][ not_enabled=…]`。原因分类有 `keys-differ`、`gateway-rejected`、`missing-variable`（已启用连接缺聊天密钥、`runtime.env` 缺失或读不出）、`probe-unreachable`、`probe-inconclusive`。任何情况下不输出密钥值、前缀、长度或哈希，也不输出 base URL、主机名、发布根路径或 Python traceback。`release-env.py` 转发和写日志前再过一遍白名单，只留这些协议行，其余（ssh 横幅、shell 报错等）折叠成「(n 行非协议输出已省略)」。退出码：0 通过，1 失败，2 用法错误，3 失败且对齐后的 `runtime.env` 没能还原。缺失与不可达都是失败，不是 skip。发布入口读不到汇总行（ssh 失败、脚本没跑完）时记 `check-failed`。
- **`dev-test`**：fake 形态发布成功后与 L0/L1/L1 Agent 并列运行，结果写进冒烟报告的 `provider_keys`。其他形态（`--live-upstream`、`--live-chat`）不跑三层，但这项检查照跑，结果写成独立的 `production/reports/provider-keys-<revision>.json`（`phase: release`）。
- **`prod`**：报告是 `<root>/production/reports/provider-keys-<revision>.json`，字段有 `schema: plinth.provider-keys-report`、`version: 1`、`environment`、`revision`、`phase`、`checked_at`、`provider_keys`（含 `mode`、`not_enabled`）。各步：
  - `prepare` 在传输镜像与源码之前运行检查，写 `phase: prepare`。
  - `activate` 在打印确认卡之前，用主机上 `app.next` 里的脚本再跑一次。这份脚本属于预准备记录绑定摘要的树，所以卡上写的变量与实际改写的一致；运行它之前，`release-env.py` 先把自己带的程序送到主机算出 `app.next` 的树摘要并与记录比对，不符就拒绝、一个脚本也不跑（服务器段停服前在锁内再核对一次）。这次只读、不写报告。
  - 激活成功后，用换入后的 `app/` 再跑一次 `check`，覆盖写 `phase: activate`。tag 阶段门禁只认这一份；旧一步发布写的 `phase: release` 报告不再接受（#733）。
  - 任一次失败都不出确认卡、什么都不改。激活后那次检查失败时，命令返回非零（激活本身不回滚）。
  - `plan` 模式下还有待对齐的变量时，报告记 `fail`/`keys-differ` 并列出 `would_align`：磁盘上仍不相等，不能记成通过。
  - `runtime.env` 的摘要已在预准备记录里，之后的改动会被 activate 的漂移检查拒绝。对齐本身造成的 `runtime.env` 变化也一样：对齐失败（已还原）以外，只要对齐改过文件，下一次 activate 都会被摘要核对拒绝，需重新 prepare。
  - 取报告给门禁用 `release-env.py report <env> --revision <SHA> --kind smoke|provider-keys`（只读），由主会话取到工作树外的文件后再交给门禁 Agent。
- **自动对齐（仅维护者自己的部署）**：发布入口只在本机不追踪的 `deploy/local/environments.json` 里该环境写了 `"provider_keys": {"align_to_chat": true}` 时才要求改写；模板 `deploy/environments.example.json` 里是 `false`。这个开关在发布入口层：脚本本身仍可被人直接以 `--mode align` 运行，所以这里说的是 `release-env.py` 的行为，不是脚本的绝对限制。这是维护者自己的部署便利，不是产品功能、也不是开源仓库的缺省行为：其他使用者不应开启，也不会被默认开启；Go 代码、Product Schema 与前端都不涉及。未开启时发现不一致只报 `FAIL`，绝不改写。开启后：
  - 改写方式：先把 `runtime.env` 原样复制为同目录 `runtime.env.bak-keys-<UTC 时间>`（`0600`，`O_EXCL` 新建），新内容写到同目录临时文件 `.runtime.env.align-*`、保持原权限与属主后原子改名替换；只改已启用且不相等的变量行，值换成 `LLM_API_KEY` 行原样的值；输出只报「已对齐：变量名」。改写后重跑对照探测，仍失败就判 `FAIL`，把 `runtime.env` 换回改写前的内容（这份副本随之用掉），更早的副本不动。探测通过后才删更早的副本，只留最近 `--keep-backups` 份（缺省 2，连续两次对齐也不丢最初的原值）；删不掉只输出 `WARN:`，不影响结果，也不会把已替换的文件说成「未改变」。收到 HUP/TERM 时删除临时文件。Compose 只经 `env_file` 读 `runtime.env`（`docker-compose.go-production.yml`，没有单文件 bind-mount），替换换了 inode 也不影响：容器在下一次 `up` 时重新读取。
  - `dev-test`：在 `release-go-testenv.sh`（服务器段）启动之前对齐，本次发布就读到新值；对齐失败不阻止发布，发布后的检查照常记 `fail`。所以即使发布失败，`runtime.env` 也可能已经对齐过（对齐在发布开始前）。
  - `prod`：`prepare` 与确认卡前的检查只做计划（`plan`：不写任何东西，探测用将要换上的聊天密钥），确认卡写明「确认后、停服前把哪些变量改为与聊天密钥相同」。只有带正确 `--confirm-image` 的 `activate` 且确有要对齐的变量时，才给服务器段传 `RELEASE_ALIGN_PROVIDER_KEYS=1`，该变量只允许与 `RELEASE_PHASE=activate` 同用。服务器段把对齐放在所有停服前拒绝点（漂移检查、配置副本、备份目录、换入 `app.next`、停服前容量检查）之后、`stop` 命令紧前，用换入后的 `app/` 里的脚本以 `--keep-backups 0` 运行。`config-previous/runtime.env` 已保存批准时的原文，所以探测通过后立即删除这次的 `bak-keys` 副本，遵守「配置备份最多一份」；失败时还原所需的副本只在对齐过程中存在。对齐失败时：
    - 写专用失败报告 `provider-keys-align-failed`，服务未停，`runtime.env` 已还原。`release-env.py` 提示「服务未停、runtime.env 已还原，修正密钥后重新 prepare」（先 `discard`），不会落到「窗口内被中断」的人工恢复分支。
    - 若没能还原（脚本退出码 3），报告是 `provider-keys-restore-failed`，提示按 `bak-keys` 副本或 `config-previous/runtime.env` 核对还原。
  - `finish` 与 `discard` 都删除 `production/runtime.env.bak-keys-*` 与 `production/.runtime.env.align-*`。activate 之后若失败回滚，前一版以对齐后的 `runtime.env` 重启；要回到对齐前，用 `config-previous/runtime.env` 手工恢复。
- **未验证**：只有离线契约测试（`scripts/smoke/test-provider-keys.sh`、`scripts/tests/test_release_env.py`、`scripts/smoke/test-release-prepare.sh`、`scripts/tests/test_release_gate.py`）。对照探测的判定依据来自上面那次只读探测，脚本本身尚未在真实主机上运行；HUP/TERM 清理临时文件没有自动化测试。

### 保留数据升级演练（#435）

保留数据的环境从上一个运行版本跨到候选版本时，迁移第一次作用于存量行就发生在晋级发布现场；发布的 preflight 只在空的临时目录启动候选镜像，覆盖不到这一步。`scripts/upgrade-drill.py` 把这一步搬到晋级之前：用候选镜像在一次性目录里对一份存量数据库副本跑「启动 → 迁移 → 健康检查 → 只读冒烟」，把结果打成报告。

- 迁移逻辑由 `internal/adapters/sqlite/migration_v180_upgrade_test.go` 固化：用 v1.8.0 的迁移集合与合成数据建库（会话与消息、回合检查点、3D 处理计划、制作预算、SkillRun、任务与资产、执行授权、Agent 配置），再让当前代码升级到迁移头并逐列读回，还覆盖 0097/0107/0108/0109/0110/0111 的表重建与新增列。它随 `go test` 进门禁，但不使用真实数据。
- 演练脚本：`python3 scripts/upgrade-drill.py --image <候选镜像> --database <存量数据库副本> [--report <报告>] [--keep]`。脚本把副本复制进自己的目录（`--workdir` 指定位置，缺省 `mktemp -d`），以回环端口、`--read-only`、`--cap-drop ALL`、`no-new-privileges` 启动候选镜像，等 `/readyz` 与 `/healthz`，再用只读连接读回迁移后的库：`integrity_check`、`foreign_key_check`、台账连续性与版本、关键表的表存在性与行数（迁移不得丢行）。启动前脚本还在副本（只在副本里）以最新一版 Agent 配置为底追加一版 v1.8.0 形态的配置（#500、#525）：工具清单取打包的 v1.8.0 工具名清单（含已退役的 `observe_task`、`request_consent`）减去一个管理员关掉的工具，提示词取 v1.8.0 的默认文本再加一行管理员自加规则；启动后要求这一版原样保留，且启动对账另发布了一个不含已退役工具的新版本，该版本为 format 2、只关闭种入时关掉的那一个工具（v1.8.0 之后新增的工具不得被关闭）、系统提示词与两个领域上下文是 Schema 的而不含种入的自定义文本（#554），否则演练失败。副本没有 `agent_configuration_versions` 表（早于 0041）时这一项记为失败。
- 默认不连真实环境：脚本只读来源文件；来源带 `-wal`/`-shm` 边车（正在使用的库）或位于环境文件某个 `root` 下（发布根、备份目录）时直接拒绝，退出码 2。确实要读真实路径时同时给 `--allow-real-path` 与 `ART_AI_LIVE_ACK=1`，只给一个仍然拒绝；来源的路径、大小与 sha256 记进报告。
- 退出码：0 通过、1 演练跑过但有检查失败、2 用法/守卫/环境错误（不启动容器）。容器与一次性目录总是清理，`--keep` 保留目录与 `report.md`；来源文件永不改动。
- 记录：把报告（至少 `结论` 与 `迁移版本 前 → 后`）写回本次晋级所用的 Issue；无论成败都不删除、不改动正式备份与正式实例。
- Agent 配置与回滚（#525、#554）：升级后，已发布 Agent 配置里的工具随 Schema 解析，不需要重置或重发。系统提示词与 2D/3D 领域上下文是产品常量：一律取本次发布的 Schema，历史版本里管理员自定义过的提示词不再生效（数据不删除、不改写），管理页只读展示、不可编辑；要改提示词，发布新版本的产品 Schema，或部署时用自定义 `CATALOG_FILE`。新版本发布的配置版本（`format` 2）仍带旧镜像读得懂的 `enabled_tool_names`（只含 v1.8.0 清单内工具）与提示词文本（写入时的 Schema 文本），回滚到旧镜像不会因未知工具名而读不出；回滚到 #525 的镜像时，它把这些版本的提示词读作已自定义并冻结在写入时的文本；回滚后旧镜像自己发布的版本没有格式标记，再升级时按存量行换算，回滚期间管理员对新工具的关闭会丢失。

发布流程里的升级演练不使用 `prod` 的数据，也不让 `prepare prod` 留存 `prod` 库副本（#1151，维护者 2026-12-14 决策）：存量库在 `dev-test` 上用 fake 数据构造。做法：用上一个运行版本的镜像（即 `prod` 当前运行版本对应的镜像，按其版本名在 `dev-test` 上找；`dev-test` 只保留最新 5 个镜像，已被清掉时从上一个运行版本的 tag 重新构建，不取最近构建的候选镜像）在 `dev-test` 起一个 fake 形态的一次性栈，按真实用户流程经 fake 造出存量业务行（会话与消息、2D 任务、3D 任务与资产、批准卡等，可对该栈用 `scripts/smoke/seed-fake-3d-task.py`，3D 一律 fake；`scripts/smoke/smoke-fake-stack.py` 不针对镜像，它从当前检出的源码构建并在结束后删除工作目录，要用它造数须在上一个运行版本 tag 的检出里加 `--keep` 运行，再从保留的工作目录取主栈的库 `main/app.db`；其他子目录是各场景的私有栈），停掉该栈后把它的数据库文件（停稳后没有 `-wal`/`-shm` 边车）复制到环境文件各 `root` 之外的一次性目录作为存量库副本，交给上面的 `upgrade-drill.py --database`（不加 `--allow-real-path`）；副本迁移版本须等于上一个运行版本的迁移头，报告里记下造数方式。只在上一版镜像新启动、没有业务行的库上演练不算数（迁移作用于存量业务行这一点没有覆盖）。演练无论成败都删除该一次性栈、副本与演练目录；不接触 `prod` 的正式实例、数据目录与备份，`prod` 激活前后的备份仍只按 §5 的备份规则保留。`--allow-real-path` 与 `ART_AI_LIVE_ACK=1` 读真实备份副本的路径保留给用户当次授权的特殊排障，不是发布流程的一步；用到时须取得用户当次授权，把 revision、迁移版本与冒烟结论记到相关 Issue，并删除演练副本与一次性目录。把演练结果（至少 `结论` 与 `迁移版本 前 → 后`）写到本次晋级所用的 Issue。

## 5. 发布流程

两个环境走同一套脚本，`release-env.py` 只把环境参数交给 `scripts/release-go-testenv.sh`，服务器段为 `scripts/release-server-steps.sh`：

1. 源码：远端旧 `app/` 移为 `app.prev-<时间>`，`git archive <revision>` 解到新 `app/`。
2. 服务器段（`release-server-steps.sh` 与镜像保留 helper 先上传到发布根的 `tmp/`，不写主机 `/tmp`）：获取发布根锁 → 容量检查 → 以 `Dockerfile.go-runtime` 的 `runtime-with-migration-tools` 目标构建 `art-ai-go-production:<短SHA>-<时间>`（npm 缺省公共源，环境文件设 `build.npm_registry` 时用该源；按环境文件传 `GOPROXY`/`--add-host`）→ 日志目录以镜像运行身份写删验证 → `cutover-go-production.sh preflight`（回环端口、临时目录；临时目录放在发布根的 `tmp/` 下，不写主机 `/tmp`）→ 停旧服务做一致性备份（`backups/release-<tag>/`；默认备份 `data`、`storage-go`、`web-data`，只有 `dev-test` 可配置 `backup.scope=database` 仅备份 `production/data`，`backup.keep` 控制成功后清理）→ Compose 更新唯一 `art-ai-go` 服务 → healthz/readyz → 写成功清单 → 镜像保留与（仅设置了 `backup.keep` 的环境的）备份保留。发布脚本固定 `GO_LOG_LEVEL=debug`，测试与生产一致且不提供关闭入口；该值写入 `production/compose.env`，手工 Compose 也一致。
3. 失败：构建/预检失败不动旧实例；更新后健康失败先按备份范围恢复数据，再以发布前实际运行的镜像拉起，报告在 `production/reports/release-failures/`；失败路径不清理镜像和快照。整个服务器段持有发布根锁；清理 helper 继承并校验该描述符。`database` 模式只恢复数据库，候选写入的 `storage-go`/`web-data` 字节保持不动，因此不是完整回滚。

仓库不写死任何主机、地址、服务器路径或环境的 Compose 项目名（#249、#261）：`release-go-testenv.sh` 的 `RELEASE_HOST`/`RELEASE_ROOT`、服务器段的发布根与 `RELEASE_COMPOSE_PROJECT`（`release-env.py` 总是按 `compose_project` 传入）、镜像保留的 `--root`/`--project`、预检的 `GO_PROD_PROJECT` 和 `docker-compose.go-production.yml` 的 8 个主机路径都没有缺省值，一律来自环境文件。`layout` 中的键作为进程环境传给每次 Compose 与预检；设置了 `layout` 的环境成功后写出 `production/compose.env`（`0600`，无密钥：当前 `GO_IMAGE_TAG`、`GO_SOURCE_COMMIT`、`GO_RUNTIME_ENV_FILE`、`GO_LOG_LEVEL` 与布局键），供手工 Compose 使用。

`single_stack` 环境的差异（服务器段收到 `RELEASE_SINGLE_STACK=1`）：

- 镜像只保留运行镜像和本次回滚镜像（`--keep 1`），源码快照只留最新一份 `app.prev-*`；
- 本项目没有容器且没有数据库时，允许空栈 bootstrap 首次启动，失败则停止候选并保留现场；有数据库而无容器时拒绝；
- 健康检查访问 `GO_WEB_BIND_IP:GO_WEB_HOST_PORT`。

与是否单栈无关、按环境文件设置的选项：`extra_compose_file` 加到每条本栈 Compose 命令的主文件之后（文件须已在服务器上，越界、缺失或符号链接即在构建前拒绝）；`build` 的 `network`、`goproxy`、`npm_registry` 与 `add_hosts` 只改变 `docker build` 参数，未设 `npm_registry` 时 npm 源为公共 `registry.npmjs.org`（#257），镜像目标仍为 `runtime-with-migration-tools`；`source_transfer: scp` 只改变源码同步方式。`compose.env` 记录 `ART_AI_PROTECTED_PATHS`（#334）与布局变量。

`dev-test` 没有 `single_stack`：它在共享主机上，环境文件用 `protect_projects` 列出同机其他 Plinth Compose 项目（候选栈等），`release-env.py` 以 `RELEASE_PROTECT_PROJECTS` 传给服务器段，镜像保留对每个项目加 `--protect-project`，这些项目容器引用的镜像不被清理；`image_keep`、`keep_source_snapshots` 只属于 `single_stack`，`dev-test` 不设，`release-env.py` 因而不传 `RELEASE_IMAGE_KEEP` 与 `RELEASE_KEEP_SOURCE_SNAPSHOTS`，镜像保留按 `retain-art-ai-images.py` 的缺省保留最新 5 个不同镜像 ID（另加上述受保护镜像），`app.prev-*` 源码快照不自动清理；环境文件还为它给出 `build`（Go 代理与 `--add-host`）和 `layout` 中的 4 个 legacy 目录。源码同步与服务器段命令序列与参数化之前相同，只多了上述项目参数（`scripts/smoke/test-release-stack.sh` 断言）。

### prod 预准备与确认后重启（#733）

`prod` 不再在主机上构建。四个入口都只用于有 `promote_from` 的环境，都在服务器段取得发布根锁后才检查与改动；锁不跨 prepare 与 activate，预检不设有效期，漂移检查比内容不比时间。

- `prepare prod --release-version <名称> --acceptance-note <ID>`：§4 的晋级核对 → 镜像身份三方核对：冒烟报告的 `image_id`/`image_layers_sha`、`dev-test` 上 `docker image inspect` 的 ID 与 `RootFS.Layers`、`prod` 载入后的同一组值，外加标签 `org.opencontainers.image.revision`（revision）、`org.opencontainers.image.version`（镜像 tag）与 `io.github.lexwdex.plinth.release`（发布串，须等于 `--release-version`）。两台主机的 `docker info` 存储驱动不同时 image ID 不可比，prepare 直接拒绝并说明两边的驱动，什么都不传、不写，由维护者人工比对镜像后决定（#742；不再以层列表与标签代替）；未给 `--real-2d-report` 时确认卡风险栏写「未给真实 2D 报告，未核对」，不拦截，给了报告且为 `not_covered` 则写出原因（原因词按报告原样写入记录，`_` 与 `-` 不互换，#921） → `prod` 已在运行该 tag、或已有同名 tag 但内容不同，即拒绝且不覆盖 → 现行版本 activate 后尚未 finish（记录的 tag 等于运行 tag）即拒绝，提示先 finish → 源码以 `git archive` 在 `prod` 现行 `app/` 的锁下解到 `<root>/app.next/`，同一把锁里先用 `docker inspect` 重新读运行 tag（锁外读到的不作数；记录的 tag 等于运行 tag 时以退出码 3 中止，`release-env.py` 提示先 finish），再删除旧的预准备记录（新一轮 prepare 一开始、哪怕随后失败，就作废之前的确认），并写树外标记 `releases/prepared.pending`（tag、本机进程号、时间）→ `dev-test` 的 `docker save` 经本机 ssh 管道进 `prod` 的 `docker load`（不落盘、不经 registry、不把私钥放到服务器，两端退出码都检查，`load` 是锁内独立一步）→ 服务器段 `RELEASE_PHASE=prepare`（`APP=app.next`，带 `RELEASE_PREPARE_PENDING=<进程号>`）：标记不是本次运行写的（另一个终端的 prepare 之后又换了 `app.next`）即拒绝；再核对一次镜像身份、拒绝 bootstrap 分支、容量检查（`before-prepare`：镜像已载入、不构建，不要求构建余量（8 GiB、100 万 inode 与源码上下文），只测预检样本与发布前全量备份的空间和 Docker 根目录的基础余量）、预检；不构建、不停服、不替换 `app/`、不清理 `app.prev-*`；日志目录只比较属主，不 `chown`；写记录成功后删除标记；写预准备记录 `releases/prepared.env`（单文件、只留最新、`0600`：tag、revision、发布串、本地 image ID、层摘要、前一版、清单行数与末行、`app.next` 树摘要（排序后「路径 + 内容 sha256 / 链接目标 / 目录」再取 sha256）、`runtime.env` 与 `extra_compose_file` 的 sha256（没有时为 `none`）、日志属主、缺失的 legacy 目录数、提示、时间）。
- `activate prod [--confirm-image <确认码>]`：读回记录（每个值先按 tag、revision、`sha256:[0-9a-f]{64}` 校验再拼命令）并打印确认卡；确认码是记录全文 sha256 的前 12 位（卡片与校验共用 `confirmation_code`），镜像、源码树、配置、前一版或提示任何一项变了码就变。不带确认码以退出码 2 结束，不改任何东西；确认码与记录不符即拒绝。确认码防的是「批准的是 X、激活的是 Y」，不是授权证明。服务器段 `RELEASE_PHASE=activate` 带上批准的记录全文摘要 `RELEASE_PREPARED_SHA`，用现行 `app/` 的 `release-lock.py` 加锁（在核对之前不执行 `app.next` 里的任何脚本），在锁内、停服之前做漂移检查：`app.next` 树摘要与 `runtime.env` 摘要最先核对；记录全文摘要等于批准的那份；首次容量检查用 `before-stop`（停服与全量备份所需，不含构建余量）；tag、revision、发布串、image ID、层摘要一致；当前运行 tag 仍是记录里的前一版；清单行数与末行不变；镜像身份复核；`app.next` 完整；`backups/release-<tag>` 已存在（同一 tag 先前激活过）时拒绝并指引先 `discard`；拒绝 bootstrap；`extra_compose_file` 摘要与记录不符即拒绝；回滚镜像 `art-ai-go-production:<前一版>` 存在且其 ID 等于当前容器的 `.Image`，否则拒绝。通过后：不重跑预检 → 配置覆盖式备份到 `backups/config-previous/`（`runtime.env`、`compose.env`、`extra_compose_file`，`0600`，只有一份）→ 全量备份目录 → `mv app app.prev-<时间>; mv app.next app` → 停服 → 此时才 `chown` 日志目录、写入探测与创建 legacy 目录（探测失败即以前一版重启，阶段 `log-dir-not-writable`；任何回滚都先把日志目录还原给原属主，只在 root 下执行；activate 的失败报告都带 `log_owner_before` 与 `log_owner_restored=0|1`，为 0 时另写 `log_owner_manual`，给出以 root 手工执行的 `chown -R <原属主> production/logs`。`backup-restore-failed` 时服务停着、不会自动还原，须在启动前一版之前按报告手工还原）→ 备份、起新服务、健康检查 → 新容器 `.Image` 等于记录的 image ID（不符按 `candidate-image-mismatch` 回滚）→ 写成功清单（三字段格式不变）→ 镜像保留与备份保留（`backup.keep`）→ `app.prev-*` 按 `keep_source_snapshots` 清理。失败路径与普通发布相同（§5 第 3 条）。
- `finish prod`：验收后的显式一步，不挂在 activate 的成功路径上，不另设确认码（同意已在确认卡里取得）。锁内校验运行 tag、revision 与清单末行都等于记录、运行容器的 `.Image` 等于记录的 image ID、`healthz`/`readyz` 正常，任一不符即拒绝并保留全量备份，然后用 `retain-release-backups.py --finish-tag <tag>`（同一套挂载点、路径身份与复核检查）删除 `backups/release-<tag>`，删除 `backups/config-previous/` 与预准备记录。之后没有发布前的全量快照，只能前滚；`backup.keep=1` 降为兜底。
- `discard prod [--tag <tag> --revision <SHA>] [--i-have-recovered]`：放弃预准备或 activate 失败后的现场。拒绝运行中的 tag；清单里的成功版本（成功后又被手工回滚）也拒绝，提示回 `dev-test` 出新 tag。有 `backups/release-<tag>` 快照时，容器 `.State.Running` 不为 `true`（停服后、起新服务前被中断）即拒绝；失败报告只认 `utc` 不早于本次记录 `prepared_at` 的（记录已被后来的 prepare 删掉时，以快照 `scope` 文件的时间为准），更早的旧报告忽略；再按这些报告首行的阶段判断：`backup-restore-failed`、`rollback-start-failed`、`rollback-also-unhealthy`、`candidate-stop-failed`，或快照内 `restore/` 非空，或没有任何失败报告（进程被杀、ssh 中断），一律拒绝——这时快照可能是数据的唯一副本；人工恢复后才能带 `--i-have-recovered` 删除（`retain-release-backups.py --discard-tag` 做同样的检查，接受同名开关）。判定通过后先删快照，成功后才把证据追加到归档 `production/reports/release-failures/discarded/<tag>.txt`（阶段 `discarded`，含记录内容、快照条目与是否人工恢复），并把该 tag 的失败报告逐份并入（`merged_report=` 加原文）后删除原文件；追加不覆盖，第二次 discard 不抹掉第一次的证据。归档不在保留 helper 读的 `<tag>-*.txt` 失败报告之列（那些按每份 4096 字节受限读取），同一 tag 反复 prepare/discard 也不会让 finish 或 discard 卡在受限读取上；每个 tag 只留最近 `DISCARD_EVIDENCE_KEEP`（`release-server-steps.sh` 常量，现为 8）次 discard，更早的整段删去。未发布的 #733 分支构建曾把证据写成 `<tag>-discarded.txt`：各阶段开头（任何 helper 运行之前）把首行为该 tag `stage=discarded` 的这种文件并入归档后删除。被拒绝时什么都不写，避免证据被保留逻辑当作「已结束」。预准备记录与 `app.next` 只在记录属于该 tag（或没有记录）时删除，另一个 tag 的记录原样保留；已载入的镜像用非强制 `docker rmi`。
- 远端执行的 `art-ai-release-steps.<tag>.<pid>.sh` 与 `art-ai-retain-images.<tag>.<pid>.py` 按 tag 与本机进程号区分，执行结束即删除，两次运行（或两个终端）不会执行对方的副本；每次发布开头删除 `tmp/` 下这两个前缀、超过一天的残留（中断的运行留下的）。
- 各阶段都设 `PYTHONDONTWRITEBYTECODE=1`，不在 `app.next` 或 `app/` 留 `__pycache__`；树摘要不排除任何文件。
- 并发前提：`prod` 由一个人操作。prepare 的标记、锁内重读运行 tag 与记录摘要只防「两个终端先后操作」把旧批准或别人的 `app.next` 激活，不是多人协作的排队机制。

#### 窗口内被中断的现场处置

`activate` 的服务器段在本机 ssh 会话里前台运行，停服窗口内 ssh 断开或进程被杀时，服务器段可能停在任一步，且不一定留下失败报告。处置顺序：

1. 先只读核对：`prod` 上运行的是哪一版（`docker inspect` 容器的 `.Config.Image` 与 `.Image`）、`healthz`/`readyz`、`releases/manifest.txt` 末行、`production/reports/release-failures/<tag>-*.txt`、`backups/release-<tag>/`（各归档与 `restore/`）、`app/` 与 `app.prev-*`、`.release.lock` 是否仍被持有（持有时等待或确认进程已不在，不要并行操作）。
2. 前一版在运行且健康、数据未动（停服前中断）：现场等同一次失败的 activate，不需要恢复；带 `--i-have-recovered` discard 后重新 prepare。
3. 服务停着、或新版已起但没写清单：按 §7 用 `backups/release-<tag>/` 恢复数据并以前一版镜像启动，确认健康后再 `discard prod --i-have-recovered`。
4. 新版已写入成功清单：它已是成功版本，按验收结果决定 finish 还是按 §7 手工回滚（回滚后该 tag 不能再 discard 或 activate，回 `dev-test` 出新 tag）。

服务器段没有改成脱离会话的后台运行（例如 `setsid`/`nohup` 加日志），这是已知风险，未在真机演练（#741）。
- 拒绝组合：`RELEASE_PHASE` 与 `RELEASE_DATA_MODE=ephemeral` 或 fake/mixed 形态同用；`RELEASE_APP_DIR` 只能是 `<root>/app` 或 `<root>/app.next`；不带 `RELEASE_PHASE` 时 `RELEASE_IMAGE_*` 与 `app.next` 都被拒绝，缺省命令序列逐字节不变（`scripts/smoke/fixtures/release-server-default-traces.txt` 与 root 分支的 `release-server-default-traces-root.txt` 基线，都由 #733 之前的脚本录制；测试里 `id -u` 由桩给出，root 与非 root 运行结果相同）。
- 未在真机演练：截断的 `docker load` 残留、窗口内 ssh 中断的现场、新旧镜像运行 UID 是否变化与日志目录的还原；演练前须向用户出确认卡。跨主机 `save`/`load` 后 ID 相等已由 v1.9.9、v1.9.10 两次 prepare 的载入后比对覆盖。

### 版本号与 tag（#676）

每次发布都给构建一个版本串，顶栏品牌名旁与登录页显示它，`/api/version` 以 `release` 字段返回；原有的 `version` 字段仍是完整提交 SHA，冒烟、错误上报与排障继续用它。

- 版本串来源：`release-env.py release <环境> --release-version <名称>` 显式给出；不传时取待发布 revision 的 `git describe --tags --always`（形如 `v1.9.4-12-gfbf5000`，即 v1.9.4 之后第 12 个提交）。只允许字母、数字、点、下划线和连字符，最长 64 个字符。
- 通道与提交哈希相同：`release-env.py` 把它作为 `RELEASE_VERSION` 放进服务器段参数 → `release-server-steps.sh` 以 `--build-arg GO_RELEASE_VERSION` 构建 → `Dockerfile.go-runtime` 用 `-ldflags -X …/internal/app.releaseVersion` 链接进二进制。本地构建不传时为空，界面不显示版本。Compose 构建同样可选：自部署 `docker-compose.yml` 读 `ART_AI_RELEASE_VERSION`，内部 `docker-compose.go-production.yml` 读 `GO_RELEASE_VERSION`，缺省为空。

约定：发布 `prod` 时传入的版本串，就是阶段 5 验收与门禁通过后打 tag 和建 GitHub Release 的名字。例如以 `--release-version v1.9.5` 发布后，对同一 revision 执行：

```bash
git tag -a v1.9.5 -m "v1.9.5" <revision>
git push origin v1.9.5
gh release create v1.9.5 --title v1.9.5 --verify-tag
```

tag 一律用带说明的写法（`git tag -a <名称> -m <说明> <revision>`），不打轻量 tag：带说明的 tag 记录打 tag 的人与时间，不带 `--tags` 的 `git describe` 也只认它（版本串的缺省来源 `git describe --tags` 两种都认，所以不能靠它发现轻量 tag）。已有的 tag 两种都有（如 v1.9.10 是带说明的，v1.9.9、v1.9.12 是轻量的），不回改。打完用 `git cat-file -t <名称>` 核对，输出应是 `tag`（轻量 tag 输出 `commit`）。

别漏 `git push origin <tag>`：只在本地打的 tag 不会出现在远端，Release 也建不起来。脚本不校验 tag，名字一致靠发布负责人按上述约定执行。

### fake 上游形态（`data: ephemeral` 缺省，#219）

`dev-test`（`"data": "ephemeral"`）的发布缺省是 fake 上游形态，所有上游请求打到同一 Compose 项目里的 fake 服务，真实 Provider 零请求、零扣费：

- `release-env.py release dev-test` 向服务器段传 `RELEASE_UPSTREAM_SHAPE=fake`；`--live-upstream` 与 `ART_AI_LIVE_ACK=1` 同时给出才发布真实形态（只给一个即拒绝，且发起前须在当次对话取得用户同意）。其他环境给 `--live-upstream` 即拒绝；`prod` 永远是真实形态，不构建也不运行 fake。
- 服务器段（`RELEASE_UPSTREAM_SHAPE=fake` 只能与 `RELEASE_DATA_MODE=ephemeral` 同用，否则构建前拒绝）：另以 `Dockerfile.fake-upstream` 构建 `art-ai-go-fake-upstream:<tag>`（运行镜像不含 fake），在 `docker-compose.go-ephemeral.yml` 之后、`extra_compose_file` 之前叠加 `docker-compose.go-fake-upstream.yml`；先 `up -d --no-deps fake-upstream` 并等容器健康，再更新 `art-ai-go`。fake 启动失败或不健康时旧实例不动，失败报告阶段为 `fake-upstream-failed`。
- 叠加文件的 `environment` 覆盖运行环境文件的同名变量：全部 `*_BASE_URL` 指向 `http://fake-upstream:19000/...`，全部 Provider 与对话模型密钥换成 `fake-test-key`，废弃别名与 `LLM_CONNECTIONS` 清空，并设 `UPSTREAM_SHAPE=fake`、`FAKE_UPSTREAM_ORIGIN=http://fake-upstream:19000`。服务启动时 fail-closed 校验（任一连接未指向 fake、任一密钥不是 `fake-` 密钥、`LLM_CONNECTIONS` 非空即拒绝启动）；`LLM_MODEL` 沿用运行环境文件。
- 成功后 `production/compose.env` 记 `RELEASE_UPSTREAM_SHAPE=fake|live`，`release-env.py smoke` 据此向脚本设 `ART_AI_UPSTREAM_SHAPE`；fake 镜像只保留本次（非强制 `docker rmi`）。以真实形态发布 ephemeral 栈时，成功后移除本项目遗留的 `fake-upstream` 容器与镜像，失败只警告。
- 运行环境文件里的真实密钥只在真实形态读取；fake 形态的容器环境里同名变量已被 fake 值覆盖，但未被覆盖的其他变量仍随 `env_file` 进入容器，不需要真实形态时可以从 `dev-test` 的运行环境文件移除真实密钥。
- 在这一形态上触发 fake 的失败路径（#301）：浏览器、冒烟脚本与 Agent 只接触 Plinth，Plinth 的 Adapter 不带 `X-Fake-*` 头、密钥固定为 `fake-test-key`，fake 又不发布主机端口，所以头与 `fake-<场景>` 密钥两种选场景方式够不到抠图的失败路径。抠图 fake 另从上传图片自带的标记（文件头里的 `fake-file-faults:<故障>[,<故障>...];`，故障词同 `X-Fake-File-Faults`）读该文件的故障：没有控制端点，生产代码没有为此新增转发头或测试分支，不带标记的图片不受影响。`python3 scripts/release-env.py smoke dev-test -- python3 scripts/smoke/smoke-fake-faults.py` 对这一形态断言「部分图片没抠成」提示（#284）与显存不足失败（#299）的公开投影，只对 fake 形态运行；用法、取舍与手工复现见 `scripts/smoke/README.md`「Fake 故障冒烟」。该脚本不是每次发布必跑，改动抠图、fake 故障、成功任务提示或失败文案后跑。

### 全新数据发布（`data: ephemeral`，#28）

`dev-test` 的环境文件写 `"data": "ephemeral"` 后，服务器段（`RELEASE_DATA_MODE=ephemeral`）改走另一条分支，每次发布都是全新数据：

- Compose 在主文件之后、`extra_compose_file` 之前叠加 `docker-compose.go-ephemeral.yml`（缺失或非普通文件即在构建前拒绝）：只保留日志主机挂载，数据库（`/app/data`）、资产存储（`/app/storage`）与 legacy 缓存使用匿名卷；`web-data`、legacy-generated、legacy-assets 不挂载。与 `RELEASE_BACKUP_SCOPE`/`RELEASE_BACKUP_KEEP` 同时出现即拒绝，未改动任何东西。
- 构建前只做 `bootstrap` 容量检查（构建空间与 Docker 根目录余量）；不建 `backups/release-<tag>`、不停机备份、不打 tar。构建、日志目录写检查、legacy 目录准备与 preflight 不变。
- 有旧容器：记录旧镜像标签和旧容器的匿名数据卷名，直接 `compose up -d --no-deps --renew-anon-volumes art-ai-go`；无旧容器（bootstrap）同样带 `--renew-anon-volumes`，且不再因主机 `production/data` 存在数据库而拒绝。
- 失败（候选启动失败、健康失败、清单写入失败）：旧镜像以 `--renew-anon-volumes` 重新拉起，数据同样是全新的，不是数据回滚；失败报告记 `data_mode=ephemeral`（阶段 `candidate-up-failed`、`unhealthy-after-up`，回滚也不健康为 `rollback-also-unhealthy`，回滚启动失败为 `rollback-start-failed`）。
- 成功：写清单与 `compose.env`（记 `RELEASE_DATA_MODE=ephemeral`，不再记备份范围），保留镜像，然后逐个 `docker volume rm` 记录下的旧匿名卷，失败只警告；不调用备份清理。首次从 bind 挂载切换过来时没有旧匿名卷，主机上原 `production/data`、`storage-go` 等目录不被读取也不被删除。
- 验收含义：冒烟与相关验收从空库开始，只存在运行环境 `ADMIN_USERNAME`/`ADMIN_PASSWORD` 引导的管理员账号，数据由测试流程自己创建。

### 发布前核对清单（只读，按本版内容挑选，#1151）

有些核对仓库里的测试证明不了：它们看的是目标环境的现场（代理配置、运行环境文件、库里的存量记录）。这些项不靠记忆，都登记在下表；每次发布在阶段 3 的 `dev-test` 发布之后、阶段 4 的 `prepare` 之前，对照本版内容逐行判断是否适用，适用的做完并把结果（数字、日志计数、「变量存在」这类只读结论，不写地址、值与路径）贴到 #2 或该版本发布 Issue 的评论里，不适用的记「无」。清单里的核对本身一律只读，不改别人的配置；发现问题先停下来在 Issue 里处理，处理完再进阶段 4。需要改目标环境的修复步骤（如下文「Gemini 地址变量的发布前核对」里 #1136 的补变量）不属于本清单，是单列的写步骤，须先请示、取得确认后再做，做法见各自段落。发布门禁 Agent 在 [`release-gate.md`](release-gate.md) ③ 第 7 项核对这些记录是否存在。

| 核对项 | 适用时机 | 做法 |
|---|---|---|
| Meshy webhook 版本与在途任务（#942） | 本版含 Meshy 路由迁移，或要在平台上改 webhook 版本 | 见下一节 |
| 反向代理请求体上限（#952） | 本版改了模型上传或导入的体积上限 | 见「模型上传大小的发布前核对」 |
| Gemini 地址变量（#1119、#1124、#1136） | 三项服务侧核对：本版含 Gemini 连接变更，目标环境是真实形态（`dev-test` 的 `--live-upstream`、`--live-chat` 与 `prod`）；运行环境文件里有没有该变量：任何形态（含 fake）的密钥一致性报告 `not_enabled` 含 `GEMINI_API_KEY` 时 | 见「Gemini 地址变量的发布前核对」；补变量是写步骤，不在本清单内，见该节 #1136 段落，须先请示。只有「运行环境文件里没有该变量」这一条时，记下结果并指向 #1136 即可，不按上文「先停下来」处理、不阻塞本版进入阶段 4（#1136 是独立的运维待办）；三项服务侧核对不通过仍须先处理 |
| 等待确认的加工计划、待批准卡与待批准的重试（#1358） | 本版更换了 Catalog revision；停服前再查一次 | 见 §6「停服前核对：等待确认的步骤与在途任务」 |
| 上线前遗留的待处理状态（#1087 为例：旧模型确认卡） | 本版删掉或改了某类状态的结算逻辑，使上线前已存在的记录没人再结算 | 在目标环境用只读方式查库里有没有这类记录（查询写在该版本发布 Issue 里，库路径见本地环境文件），有则在发布步骤里一次性处理并记录，没有记「无」 |

新增一类这样的核对时，在本表加一行（核对项、适用时机、做法），做法较长就另起一节放在下面，并在变更涉及的 Issue 里写明它保护什么。

### Meshy 迁移的发布前核对（webhook 版本与在途任务，#942）

#835 把 Meshy 的 v1 Offering 按分组迁到 v2 路由（#943–#947），Meshy 平台上的 webhook 也要在某个时点从 v1 改成 v2。两件事互相独立、各自可先可后，因为服务端按载荷形态做了双向守卫：错版本的 webhook 载荷被确认收到后丢弃、不改任务状态、写带请求 ID 的告警日志，任务由轮询推进，已付费任务的结果不丢（契约见 `docs/architecture.md`「Meshy webhook 的载荷版本守卫与路由切换」）。核对不阻止用户使用，只确认现场与预期一致；每次发布含 Meshy 路由迁移的分组，以及每次在平台上改 webhook 版本之前，都做下面三项，结果（数字与日志计数）贴到该版本发布 Issue 的评论里：

1. **webhook 版本与守卫已上线。** 在 Meshy 开发者平台读出该环境 webhook 当前的载荷版本，记在评论里；改版本之前先确认要发布的构建已含守卫（Adapter 层 `DecodeWebhook` 的双向守卫与 HTTP 层的丢弃日志 `provider webhook dropped as not applicable` 都在，回归表 R-942）。顺序固定为：先发布含守卫的构建，再改平台上的 webhook 版本。`prod` 的 Meshy webhook 仍是 §8 的未决项，没有配置 webhook 的环境这一项记「无」。
2. **各路由的在途任务数。** 在目标环境用只读方式（`sqlite3 -readonly <库文件>`，库路径见本地环境文件）统计未结束的 Meshy 任务，按冻结快照里的路由分组，覆盖所有路由，不只文生 3D：

   ```sql
   SELECT json_extract(offering_json, '$.id')                                  AS offering_id,
          json_extract(offering_json, '$.provider_options.api_version')        AS api_version,
          json_extract(offering_json, '$.provider_options.task_endpoint')      AS task_endpoint,
          coalesce(json_type(offering_json, '$.provider_options.refine_after_preview') NOT IN ('false', 'null'), 0) AS legacy_two_stage,
          count(*)                                                             AS in_flight
   FROM generation_tasks
   WHERE json_extract(offering_json, '$.provider_id') = 'meshy'
     AND state NOT IN ('SUCCEEDED', 'FAILED', 'CANCELED')
   GROUP BY 1, 2, 3, 4
   ORDER BY 1;
   ```

   判读：`legacy_two_stage` 为 1 的行不得出现，即这类任务在途数合计为 0（旧两阶段文生 3D 没有记录 refine 时按设计失败关闭，不交付白模；已付费的任务不应在发布时被牺牲）；`task_endpoint` 为空且 `api_version` 为 `v1` 的行，是本次发布要迁走的 v1 路由的在途数（#943 起包括 `meshy/{meshy-7.1,meshy-t2.5,meshy-7}/image-to-3d` 与 `meshy/meshy-7.1-multiview/image-to-3d`；#944 起还包括 `meshy/processing/{retexture,remesh,convert,resize,uv-unwrap}`；#946 起还包括 `meshy/processing/{analyze-printability,multi-color-print}`，`repair-printability` 仍停用；#947 起还包括 `meshy/nano-banana-{pro,2}/{text-to-image,image-to-image}`；#945 起还包括 `meshy/processing/{rigging,animation}` 与 `meshy/prime/text-to-motion`），记录下来但不要求为 0，下一项说明它们怎么收尾；`task_endpoint` 为 `tasks` 的行是已迁到统一路由的新任务；`api_version` 为 `v2`、`task_endpoint` 为空且 `legacy_two_stage` 为 0 的行是 #835 前冻结的一次调用文生 3D，读分端点任务体，同样只记录、随轮询收尾；Creative Lab 与本次不迁的路由只记录。
3. **切换后的收尾方式（排空）。** 任务在提交时冻结当时的 Offering 快照，读取与删除一直走快照里的路由，所以分组上线后：旧路由上的在途任务继续由轮询（或能被识别的 webhook）推进到终态，保留读取，不重发、不要求用户重做；只有新提交的任务走新路由。发布后在同一环境重跑第 2 项的查询：本次迁走的 v1 路由行只能减少、不能增加，且随时间归零（上限是官方 v1 失效日 2027-03-15，此后旧路由读不到，须在此之前归零）。同一时间窗内查看丢弃日志：`grep 'provider webhook dropped as not applicable'` 各日志文件，计数与 `reason`（载荷版本 v1 或 v2）应与「平台 webhook 版本与 Offering 路由不一致」的预期相符；计数持续增长且任务长期不结束时按 `request_id` 排查，先看轮询是否在推进，不是先重发。

### 模型上传大小的发布前核对（反向代理请求体上限，#952）

模型上传与导入最多 100 MiB（Schema `input_assets.model_profile.limits.max_bytes` 与 `input_assets.model_import.max_bytes`），服务端整个请求体上限是 `http.multipart_body_max_bytes`（默认 101 MiB）。服务前面有反向代理的环境，代理的请求体上限（例如 nginx 的 `client_max_body_size`）须不小于 `http.multipart_body_max_bytes`，否则大文件在代理处被 413 拒绝，到不了服务，用户也看不到 Schema 的超限文案。仓库内无法核实这项部署配置：每次发布含模型上传上限变化的版本前，在目标环境只读核对代理配置（只读配置文件或 `nginx -T`，不改别人的 vhost），把核对结果贴到该版本发布 Issue 的评论里；不经代理的环境记「无」。

### Gemini 地址变量的发布前核对（`GEMINI_NATIVE_BASE_URL`，#1119、#1124）

谷歌出图只剩 Nano Banana 3，连接 `gemini-native` 的地址只读 `GEMINI_NATIVE_BASE_URL`（网关根地址，不带 `/v1`；`GEMINI_API_KEY` 不变）。缺它时连接不注册，Nano Banana 3 显示不可用，概念设定与立绘的首推随之不可用，而 Pro 已从 Catalog 删除，不会回退。每次发布含这一变更的版本，在目标环境（`dev-test`、`prod` 预准备）做下面三项，结果记在发布 Issue 的评论里：

1. 目标环境的运行环境文件已有 `GEMINI_NATIVE_BASE_URL`（只读核对变量是否存在，不记录值）；`GEMINI_BASE_URL` 可保留，Catalog 不再声明，启动忽略。
2. 发布后的启动日志没有「Provider 连接缺少地址，未启用」告警带 `"connection":"gemini-native"` 的行（服务日志是 JSON，按 `"connection":"gemini-native"` 检索，不要按 `connection=gemini-native` 检索）。这条告警只在 `GEMINI_API_KEY` 已设时才会出现，key 缺失时连接同样不注册却没有告警，所以本项通过不能代替第 3 项。
3. `/api/v1/offerings` 里 `gemini/gemini-nano-banana-3/{text-to-image,image-to-image}` 为 `available: true`，且没有 `gemini/gemini-3-pro-image/*`（`/api/v1/schema` 不含 Offering 列表与运行时可用性，不能用来核对这一项）。

上面三项看的是服务读到的地址，只针对真实形态：fake 形态下栈把服务读到的该变量指向 fake，这三项不需要做。运行环境文件本身有没有这个变量是另一回事：密钥一致性检查读的是文件，与发布形态无关（fake 形态也读），由下一段的报告核对（回归表 R-1136）。

**`dev-test` 运行环境文件补变量（#1136，写步骤，须先请示）。** 密钥一致性检查（§4）每次发布后都读 `dev-test` 的运行环境文件（与发布形态无关，fake 形态也会读），没有 `GEMINI_NATIVE_BASE_URL` 时 Gemini 记 `not_enabled`，原生路径的探测没有被实际跑到，检查却仍显示通过。所以运行环境文件要补这个变量。这一步改的是服务器上的配置，不属于上面的只读核对清单：动手前先在 #1136 里说明并取得确认，做完把结果记在 #1136。步骤如下（文件的位置与权限见本地环境文件，仓库里不记录地址）：

1. 在服务器上的运行环境文件里加一行 `GEMINI_NATIVE_BASE_URL=<网关根地址，不带 /v1>`，与 `GEMINI_API_KEY`、`LLM_BASE_URL`、`OPENAI_BASE_URL` 指向同一个网关；只加这一行，不动其他变量，改动前后各只读核对一次变量名是否在（不回显值）。
2. 下一次 `dev-test` 发布后，用 `python3 scripts/release-env.py report dev-test --revision <完整 SHA> --kind smoke`（fake 形态）或同命令的 `--kind provider-keys`（其他形态）取报告，核对 `provider_keys.status` 为 `pass`，且 `not_enabled` 里没有 `GEMINI_API_KEY`；协议行里 Gemini 应是 `PASS:`（假密钥 401、真密钥 400）。
3. `not_enabled` 里仍有 `GEMINI_API_KEY` 说明变量没有生效（变量名拼错、值为空或 `GEMINI_API_KEY` 没设）；`probe-inconclusive` 说明网关对原生路径的空请求体应答与判表不同，先按 §4「探测依据」判断是网关行为变了还是路径配错，不要为了让检查通过去放宽判表。
4. `prod` 做同样的事，但补变量是改生产配置：先向用户请示并取得确认（确认写进发布确认卡的风险栏），在 `prepare` 之前做完，因为 `runtime.env` 的摘要写进预准备记录，之后改文件会被 `activate` 的漂移检查拒绝，须重新 prepare。补完用上面第 2 项的 `--kind provider-keys` 报告核对（`phase: prepare` 的报告同样列出 `not_enabled`）。

### 发布备份范围与保留（#364）

`dev-test` 只存放测试材料，可在环境文件写 `"backup": {"scope": "database", "keep": 2}`：停机窗口只把 `production/data` 打包到 `backups/release-<tag>/data.tar`，回滚也只替换该目录。`storage-go` 是只追加的 CAS，`web-data` 只读；候选启动后写入的资产或 Web 文件在数据库回滚后保留，可能成为无引用字节。**这不是完整回滚**：发布失败后的旧服务可能看不到候选新增的 CAS/任务数据，只能按新写入处理，不能删除这些字节来伪造一致。

- 省略 `backup` 时保持全量行为：备份 `data`、`storage-go`、`web-data`，且不运行备份清理。`prod` 按 #66 配置 `"backup": {"scope": "full", "keep": 1}`：备份范围不变，健康检查与成功清单写入后按最新 1 份清理更早的已结束发布备份（发布备份不含镜像和日志）。
- `release-env.py` 在加载环境文件时拒绝：`scope=database` 用于 `promote_from` 或非 `dev-test` 环境；`scope=full` 用于 `dev-test`、`prod` 之外的环境；未知 `scope`。`keep` 为 1–2（`prod` 只许 1，#735；`dev-test` 仍可 1 到 2）。服务器段在构建前再次校验 `RELEASE_BACKUP_SCOPE`（`full`/`database`）与 `RELEASE_BACKUP_KEEP`（full 可选，设置时须为 1–2），非法组合不产生副作用。
- 备份范围写入 `backups/release-<tag>/scope`（单行 `database` 或 `full`）、成功后的 `production/compose.env`（`RELEASE_BACKUP_SCOPE`、`RELEASE_BACKUP_TARGETS`）和失败报告的 `backup_scope`/`backup_targets`。手工回滚先读这些记录，不要猜归档内容。
- 只有健康检查与成功清单都写入后，`release-server-steps.sh` 才在设置了 `RELEASE_BACKUP_KEEP` 时调用 `scripts/retain-release-backups.py --apply`：按最新 `keep` 份（`prod` 当前批准配置为 1）回收更早的已结束发布备份，更早的失败快照也在回收范围内；失败报告阶段为 `backup-restore-failed`、`rollback-start-failed`、`rollback-also-unhealthy`、`candidate-stop-failed` 的快照是待人工恢复的现场，不算已结束，不计入 `keep`、永不被自动回收，结果的 `preserved` 列出它与原因，只能人工恢复后用 `discard --i-have-recovered`（或 `retain-release-backups.py --discard-tag <tag> --i-have-recovered`）删除（#741，离线契约测试，没有真机现场）；进行中的快照可临时排除，失败报告和独立诊断日志保留。bootstrap、构建/preflight/备份/更新/健康失败和回滚路径都不调用清理。
- `releases/manifest.txt` 是 append-only 成功历史，可包含同一 tag 与同一完整 SHA 的重复行（成功时间戳不同）。retention 保留原始行序与字节摘要，不重写清单；仍要求最后一行匹配当前运行容器，并拒绝同一 tag 对应不同 SHA 的冲突记录。
- retention 只读取 tag 属于本次候选备份的失败报告；没有对应备份的历史诊断（包括旧正文格式）不再解析，字节保持原样。匹配候选的报告仍校验类型、安全性和正文中的 tag 行，文件名本身不构成完成证明。
- 清理失败只记警告，不改变已成功发布的结论；helper 不得把部分删除报告为成功。它不处理原始资产、数据库、首次迁移冷备或其他栈的备份。
- 保留 database-only 回滚快照可能被使用时，禁止运行离线 CAS/task 破坏性维护；详见 [CAS 存储维护](storage-maintenance.md) 的发布回滚快照一节。

本文只描述脚本合同；实际部署、清理结果与冒烟证据记录在 #364 的 Issue/MR 回执，不由本文宣称已完成。

## 6. 运行配置与冒烟

`prod` 的 `production/runtime.env`：整份复制 `dev-test` 的 `runtime.env`（含会话密钥、管理员初始化与 Meshy、Tripo、Hyper3D/Rodin 等全部 Provider Key），只改两类值——中转 Key 改为用户提供的中转 Key，`PUBLIC_BASE_URL`/`NEXT_PUBLIC_APP_URL` 改为该环境的 `base_url`；另设 `LOG_RETENTION_DAYS=14`（`prod` 日志保留 14 天）。模型中转地址保持原值：中转按域名路由，其域名已解析到 `prod` 主机上的中转，改成字面 IP 会被反代拒绝。不重新生成密钥或管理员。服务器之间直接复制（例如 `scp -3`），不经本地落盘、不回显值，权限 `0600`。修改运行配置后只重建本栈的 `art-ai-go` 服务。

运行模式由 Compose 变量 `GO_APP_ENV` 决定：`docker-compose.go-production.yml` 写的是 `APP_ENV: ${GO_APP_ENV:-production}`，会覆盖运行环境文件里的 `APP_ENV`。`dev-test` 的运行环境文件设 `GO_APP_ENV='test'`；`prod` 已接入 HTTPS 域名（#2），`APP_ENV` 与 `GO_APP_ENV` 都设为 `production`。只改 `APP_ENV` 不生效。生产模式启动即校验：拒绝 `AUTH_MODE=development`、`DEV_MOCK_AUTH`、空 `SESSION_SECRET` 与非 HTTPS 的 `PUBLIC_BASE_URL`，并要求持久会话存储。HTTPS 下会话 Cookie 带 `Secure`，冒烟的 `base_url` 必须是 HTTPS 地址，否则登录后被重定向回登录页。

中转按来源 IP 放行。容器访问同机中转时来源是 Compose 项目网络中的容器地址，因此 `prod` 用 `extra_compose_file` 固定项目网络子网与容器地址，供中转放行；是否放行及放行范围由用户在中转侧决定。改变网络配置后须对本项目执行一次 `down`/`up` 让网络按新配置重建（只操作本项目）。

**日志（#206）**：`GO_LOG_LEVEL=debug` 由发布脚本固定并写入 `production/compose.env`，测试与生产一致且不提供关闭入口。候选实例启动前记录 `production/logs/art-ai.log` 的行数；healthz/readyz 通过后校验本次启动新增的行包含应用写入的 DEBUG 标记（`marker=debug-log-ready`），文件在发布期间滚动时退化为检查末尾。校验失败按发布失败处理：`ephemeral` 走 `ephemeral_rollback`，持久数据走 `rollback_after_update`，与健康检查失败同级。应用在日志配置完成后写入该标记（`cmd/art-ai/main.go`）；日志滚动仍由运行设置 `LOG_FILE_MAX_MEGABYTES`、`LOG_FILE_MAX_FILES`、`LOG_RETENTION_DAYS` 控制（按大小滚动加按天数清理；默认保留 30 天，`prod` 设 `LOG_RETENTION_DAYS=14`）。

**上游调用脱敏录制（#233）**：默认关闭，发布脚本不设置它。出问题时要给维护者上游的结构证据（用来完善 fake），可以在运行环境文件里打开：`UPSTREAM_CAPTURE_DIR=<容器内的绝对路径>`，可选 `UPSTREAM_CAPTURE_MAX_RECORDS`（记录文件条数上限，默认 2000，范围 1–100000）与 `UPSTREAM_CAPTURE_MAX_MEGABYTES`（总大小上限，默认 64，范围 1–4096）；把宿主机上的一个目录挂载到该路径，然后只重建本栈的 `art-ai-go` 服务。启动时目录不存在则以 0700 创建，已存在则收紧为 0700，之后每次上游调用写一个 0600 文件；容器用非 root 运行时，先让挂载目录归该用户所有。目录不可写、是符号链接、不是目录，或与 `STORAGE_ROOT`、`WEB_ASSETS_ROOT`、`LEGACY_GENERATED_IMAGES_ROOT`、`LOG_DIR` 相同、包含或位于其中，设置的上限无效，进程都拒绝启动，不会"以为在录、其实没录"；没设目录时上限变量被忽略。超过条数或总大小上限就删除最旧的记录，占用有界，重启后先按已有文件套用上限；只有 `*.exchange.json` 会被计数或删除，目录里的其他文件不动；也可以随时手工删除记录文件而不影响运行。写文件失败只记一条告警（首次与每千次），业务请求不受影响。这三个变量由 Product Schema 的运行设置声明（默认 Catalog 已声明）；用 `CATALOG_FILE` 换成不含这三项声明的旧 Catalog 时，变量被忽略，录制不会开启。

自部署（根目录的 `docker-compose.yml`，容器根文件系统只读）需要一个可写的挂载。不改仓库里的文件，写一个覆盖文件即可：

```yaml
# docker-compose.capture.yml
services:
  art-ai:
    volumes:
      - ./upstream-capture:/app/upstream-capture
```

在 `.env` 里加 `UPSTREAM_CAPTURE_DIR=/app/upstream-capture`，先让宿主机目录归容器用户所有（`mkdir -m 0700 upstream-capture`，再 `chown` 给容器用户，UID 用 `docker compose run --rm --entrypoint id art-ai -u` 查），然后 `docker compose -f docker-compose.yml -f docker-compose.capture.yml up -d`。目录归属不对时进程拒绝启动并说明原因。

- **记录什么（隐私）。** 每个文件是一次上游调用脱敏后的结构：字段名与类型、HTTP 状态码、错误码、状态枚举词、模型名，值之外的一切都换成占位符。不保存：密钥与鉴权头（只保留 `Content-Type`、`Accept`、`X-API-Version`、`Retry-After`）、URL 里的签名与 query（只记 query 键名）、提示词与对话全文及任何多词文本、媒体与上传文件的字节（只记字节数，换成固定合成文件）、上游地址（一律写成 `example.test`）、用户标识（`id`、`user_id` 等键下的数字写成 0，不透明 ID 换成 `id-N`）。超过 1 MiB 的单个请求或响应、传输错误、未读完与重定向只留一个不含值的跳过标记（原因、连接、HTTP 方法与状态码）。残余风险：用户把一个词写在未被识别为自由文本的字段里时，单个短词会被当作枚举保留。所以仍把目录当作受保护文件：0700 目录、0600 文件，只在受保护环境查看，外发前经 #234 的诊断包导出复扫。
- **如何确认已开启。** 启动日志有一条 INFO「上游调用脱敏录制已开启」，带目录与上限（未开启时只有 DEBUG 级别的「未开启」）；管理员可读 `GET /api/admin/diagnostics`，返回 `upstream_capture` 的 `enabled`、`directory`、`max_records`、`max_bytes`、`records`、`bytes`、`written`、`skipped`、`rotated`、`write_errors`（只有计数与上限，没有任何上游内容；不在 `/api/version` 里）。
- **怎么用。** 记录可直接交给 `go run ./cmd/fake-upstream-align draft -records <记录目录> -out <另一个 0700 目录> -name <名字> [-connection <连接 ID>]`：转成与已提交样本同格式的 `candidate/policy/meta` 草稿，再人工复核、对齐 fake、补回归测试（见 `docs/architecture/00-overview-notes.md`「可选上游记录与样本草稿」与 `docs/architecture.md`「可选的上游调用脱敏录制」）。
- **关闭。** 去掉 `UPSTREAM_CAPTURE_DIR` 后重建服务；已写的文件不会被自动删除，用完自行清理。

**Opt-in capture of upstream calls (#233):** off by default. To give the maintainers structural evidence of what the upstream returned, set `UPSTREAM_CAPTURE_DIR=<absolute path inside the container>` in the runtime environment file (optionally `UPSTREAM_CAPTURE_MAX_RECORDS`, default 2000, and `UPSTREAM_CAPTURE_MAX_MEGABYTES`, default 64), mount a host directory there and rebuild only `art-ai-go`. The directory is created or tightened to mode 0700 and every record is a 0600 file; an unusable directory, a symbolic link, or one that overlaps the storage, web-assets, legacy-image or log directories stops the start-up. When a limit is exceeded the oldest records are deleted. A record keeps structure only (field names, types, status codes, error codes, status words, model names): never keys or authorization headers, signed URL queries, prompts or any multi-word text, media bytes, the upstream address or user identifiers. Confirm it from the start-up log or from the administrator-only `GET /api/admin/diagnostics`; feed the files to `fake-upstream-align draft` to turn them into sample drafts. Treat the directory as a protected location all the same.

**导出诊断包（#234）**：出问题要把现场交给维护者时，用同一个程序里的 `art-ai diagnose` 子命令打一个包，不要手工拷日志。它只读：数据库用只读连接打开，日志与录制目录只列出和读取，不启动服务、不迁移、不改任何已有文件，也不覆盖已存在的输出，只新写一个 0600 的 `tar.gz`，所以服务在运行时也能执行。它读的是服务自己的环境变量，数据库、日志、录制目录的位置因此与服务一致；它只读取自己要用的几个设置（`APP_ENV`、`CATALOG_FILE`、`DATABASE_PATH`、`LOG_DIR`、`UPSTREAM_CAPTURE_DIR`），其余设置有问题也不影响它（服务起不来恰恰是最需要诊断包的时候），这几个读不出来时在清单的 `warnings` 里记一个固定词。

```bash
art-ai diagnose --out <文件或已存在的目录> [--since 24h] [--max-bytes 32m]
```

- `--out`（必填）：输出文件；给已存在的目录则在其中按 `plinth-diagnose-<UTC 时间>.tar.gz` 命名。已存在的文件不会被覆盖。
- `--since`：时间范围，默认 `24h`，可写 `90m`、`7d` 或 RFC 3339 时间点；范围到命令开始的时刻为止，对日志、失败任务和录制文件都生效。
- `--max-bytes`：包内全部内容（未压缩）的体积上限，默认 `32m`，范围 `64k` 到 `1g`，可带 `k`/`m`/`g` 后缀。超出时每类从最旧的开始截断（失败任务摘要至多占剩余额度的 1/10，上游录制至多 3/10，其余给日志），清单为每类记下时间范围内共有多少条、包里放了多少条、是否截断。
- 退出码：`0` 成功；`1` 失败；`2` 参数错误；`3` 隐私扫描命中，未写出任何文件。

在容器里运行（输出目录须可写；自部署镜像根文件系统只读，`/tmp` 是可写的 tmpfs），再用 `exec -T … cat` 把包流式取出（`docker cp` 不能复制 tmpfs 里的文件），用完删除：

```bash
docker compose exec art-ai art-ai diagnose --out /tmp/plinth-diagnose.tar.gz
docker compose exec -T art-ai cat /tmp/plinth-diagnose.tar.gz > plinth-diagnose.tar.gz
docker compose exec art-ai rm /tmp/plinth-diagnose.tar.gz
```

不用 Compose 时把 `docker compose exec [-T] art-ai` 换成 `docker exec <容器>`（不加 `-t`）。服务反复重启、`exec` 进不去时，用同一份服务定义起一个一次性容器，把包写到数据卷里再取出（`/tmp` 在容器停止后消失）：

```bash
docker compose run --no-deps --name art-ai-diagnose art-ai diagnose --out /app/data/plinth-diagnose.tar.gz
docker cp art-ai-diagnose:/app/data/plinth-diagnose.tar.gz .
docker rm art-ai-diagnose
docker compose run --rm --no-deps --entrypoint rm art-ai /app/data/plinth-diagnose.tar.gz
```

包里有什么：

| 类别 | 成员 | 内容 | 来源 |
|---|---|---|---|
| 运行信息 `runtime` | `runtime.json` | 运行的提交 revision、Catalog 的 revision 标签与 SHA-256、`APP_ENV` 标签、Go 版本与平台、生成时间 | 构建时链接进二进制的提交；运行所用 Catalog 文档（内置或 `CATALOG_FILE`）的摘要 |
| 设置 `settings` | `settings.json` | Catalog 声明的每个运行设置：名称、可用的环境变量名、是否机密、是否已设置、哪个变量在起作用；仍被设置的已退役变量名。**不含任何值** | Catalog 的 `runtime.configuration`，不是另抄的一份清单 |
| 失败任务 `failures` | `failures.json` | 时间范围内最新的失败任务（至多 200 个）：任务 ID、能力、Offering、失败分类、可否重试、上游 HTTP 状态与错误码、各次尝试的结局、owner 的占位符、截断到 240 字符并再脱敏的上游错误摘录；另有按分类、状态、错误码的计数 | 数据库的只读查询，只读生成任务与尝试两张表；任务输入只用来识别该从包里去掉哪些提示词，不输出 |
| 日志 `logs` | `logs/art-ai.jsonl` | 时间范围内的日志行（含 DEBUG），逐值再脱敏后，按时间顺序，一行一条 JSON | `LOG_DIR` 下的 `art-ai.log` 与滚动文件 |
| 上游录制 `captures` | `captures/*.exchange.json` | #233 的上游脱敏录制，原样（只读取，不改写） | `UPSTREAM_CAPTURE_DIR` |
| 清单 | `manifest.json` | 每类的状态、条数、可用条数、是否截断、字节数、SHA-256、被丢弃的条数；revision、Catalog SHA-256、生成时间、时间范围、体积上限、隐私扫描结论 | |

日志与录制要先开：日志类别需要日志文件，设了 `LOG_DIR` 才有（发布脚本部署的栈已设；自部署默认只写容器输出，在 `.env` 加 `LOG_DIR=/app/data/logs` 后重建，日志写进数据卷，按 `LOG_FILE_MAX_MEGABYTES`、`LOG_RETENTION_DAYS` 滚动）；录制类别需要按上文打开 `UPSTREAM_CAPTURE_DIR`。没开的类别在清单里是 `unavailable`，原因写 `not_configured`；目录不存在是 `not_found`，读不了是 `unreadable`，原因只有这三个固定词，不带路径和错误文本。`docker compose logs` 的输出不经本命令脱敏，不要原样发出。

隐私有两种互补的处理，别混用：

- **脱敏（替换）**：日志行与失败摘录是自由文本，逐个值改写后才放进包。鉴权头、令牌、`sk-` 等密钥形状、签名参数（`X-Amz-Signature`、`token=` 等）与名为 `authorization`、`password`、`session_id`、`prompt` 的字段的值变成 `[redacted]`；URL 变成 `[url]`，IP 变成 `[ip]`，内网主机名变成 `[host]`，邮箱变成 `[email]`；UUID、32 位十六进制标识（用户 ID 的形状）、名为 `owner_id`、`username`、`email` 的字段的值，以及包里出现过的、至少 8 字节的用户标识（含自由文本里重复出现的）变成稳定的占位符 `id-1`、`id-2`……（同一个人在包里始终是同一个占位符）；失败任务输入里的提示词文本，在包内任何位置出现都变成 `[input]`；每个值截断到 1024 字节。保留任务 ID、请求 ID（`req_…`）、Offering ID、状态码、错误码、时间与耗时，这些是定位问题要用的。脱敏后仍被隐私扫描命中的日志行整行丢弃，按规则名计入清单的 `dropped`，不会出现在包里；同样被丢弃并计数的还有读不出时间与级别的行（`unparsable`，含正在写入的半行）、超过 1 MiB 的行（`too_long`）、读不了的日志文件（`unreadable_file`），以及录制目录里不是 0600 常规文件、格式不对或超过 4 MiB 的文件（`unreadable`、`oversize`）。
- **拒绝（不写文件）**：打包前对每个成员按最终要写出的字节再跑一遍独立隐私扫描（`internal/wirecapture/privacyscan`，与 #233 录制器、已提交样本用的是同一份规则）。任何命中，命令都不写文件、退出码 3，只说文件、JSON 路径和规则名，不回显值。录制样本不会被改写（改写过的就不是证据了），所以样本里的任何命中都说明录制或目录被破坏：删去或移走被点名的记录文件后重试。同样，已知的用户标识或提示词仍留在日志与失败摘要里时也拒绝。

残余风险：长度不足 8 字节的用户名只在键名为 `username` 等的字段里被替换，自由文本里的短用户名与普通词没法区分，不替换；任何不在上述键名下的自由文本，只经正则规则处理。所以包仍按受保护文件对待：发出前自己打开 `logs/art-ai.jsonl` 与 `failures.json` 看一眼，只发给维护者，不贴进公开 Issue。

**收到诊断包后的处理流程**（维护者）：

1. 解包到私有目录并核对清单：

   ```bash
   mkdir -m 0700 diag && tar -xzf plinth-diagnose-<时间>.tar.gz -C diag
   cat diag/plinth-diagnose-*/manifest.json
   ```

   先看 `revision` 与 `catalog_sha256` 是不是要排查的版本，`categories` 里有没有 `unavailable`、`truncated` 或 `dropped`（它们限定了能下的结论），`privacy.findings` 必为 0。解出的 `captures/` 是 0700、记录文件是 0600，正是下一步读取的格式。
2. 看失败：`failures.json` 的 `summary` 给出分类、上游状态码与错误码的分布，再用其中的任务 ID、请求 ID 在 `logs/art-ai.jsonl` 里找前后的日志；`settings.json` 告诉你该设置有没有配、走的是不是已弃用的别名。
3. 把录制转成样本草稿：

   ```bash
   mkdir -m 0700 <工作树外的另一个目录>
   go run ./cmd/fake-upstream-align draft -records diag/plinth-diagnose-<时间>/captures -out <另一个 0700 目录> -name <名字> [-connection <连接 ID>] [-offering <Offering ID>]
   ```

   写出与已提交样本同格式的 `candidate`、`policy`、`meta`（见「上游调用脱敏录制」与 `docs/architecture/00-overview-notes.md`「可选上游记录与样本草稿」）。
4. 对齐 fake：草稿有损（提示词、错误消息、URL 都是占位符），人工复核后，依样本修正 fake 的响应结构、状态机与错误码；接口与 fake 不一致时先对齐 fake、再改实现（`AGENTS.md`「上游接口与 Fake」）。
5. 补回归测试：基于 fake 的回归测试复现这次的失败（用失败摘要里的分类、状态码、错误码核对 Adapter 的错误映射），样本放进对应版本的 `testdata/`，运行 `UPDATE_WIRE_COVERAGE=1 go test ./internal/testutil/wirefixture -run Coverage` 更新覆盖矩阵。
6. 收尾：在对应 Issue 里只记结论与脱敏后的结构；诊断包与解包目录用完即删，不提交进仓库。

**Diagnostics bundle (#234):** `art-ai diagnose --out <file or existing directory> [--since 24h] [--max-bytes 32m]` writes one new 0600 `tar.gz` and nothing else. It is read-only (read-only database connection, directories only listed and read, nothing started, migrated or overwritten) and reads the service's own environment, so it runs beside a live stack with `docker compose exec art-ai art-ai diagnose --out /tmp/plinth-diagnose.tar.gz` followed by `docker compose exec -T art-ai cat /tmp/plinth-diagnose.tar.gz > plinth-diagnose.tar.gz` (`docker cp` cannot read tmpfs). A bundle holds the running revision and Catalog SHA-256, the names (never values) of the Catalog's runtime settings and whether each is set, a summary of the newest failed tasks (failure class, upstream status and code, a short sanitized excerpt), the log lines of the time range scrubbed value by value, and the #233 capture records unchanged, plus `manifest.json` (per category: entries, entries available, whether the size limit cut it, bytes, SHA-256). Two behaviours apply: free text (logs, excerpts) is scrubbed, replacing credentials, URLs, addresses, e-mail addresses, user identifiers and prompts with placeholders and dropping any line the privacy scan still objects to; every member is then scanned again as it will be written, and any finding refuses the whole export (exit code 3, no file, only file, path and rule are reported). Capture records are never rewritten, so a finding in one refuses the export. On receipt: unpack into a private directory, read the manifest, run `go run ./cmd/fake-upstream-align draft -records <dir>/captures -out <another 0700 directory> -name <name>`, review the draft, align the fake, add regression tests, and delete the bundle.

冒烟（`smoke` 从目标环境的 `runtime.env` 读取管理员登录，并设置 `BASE`、`EXPECT_SHA`（容器 OCI revision）`RELEASE_CONTAINER` 与 `RELEASE_ENV`（环境名，验收脚本据此读取同一部署的日志）；不打印密码）：

```bash
python3 scripts/release-env.py smoke <环境> -- bash scripts/smoke/smoke-l0-browser-boot.sh
python3 scripts/release-env.py smoke <环境> -- bash scripts/smoke/smoke-l1-free.sh
python3 scripts/release-env.py smoke <环境> -- bash scripts/smoke/smoke-l1-agent-mode.sh
```

`dev-test` 的 fake 形态发布由 `release-env.py release dev-test` 自动跑上面三条（顺序：L0 → L1 → L1 Agent），逐层留日志并写机器报告，位置与字段见 §4；发布命令在报告写不成或任一层不是 `pass` 时返回非零，但发布不回滚。真实形态（`prod` 与 `--live-upstream` 的 `dev-test`）仍按上面三条手动执行：L1 在真实形态会调用真实对话模型，须先取得当次同意（`AGENTS.md`「上游接口与 Fake」），同意后同时打开两个开关运行：`ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke <环境> -- bash scripts/smoke/smoke-l1-free.sh --live`，缺任一开关脚本以退出码 2 拒绝（fake 形态的目标反过来不接受 `--live`）；`smoke-l1-agent-mode.sh` 在真实形态只读、不提交生成，L0 不涉及上游、随时可跑。手动执行时可用 `python3 scripts/release-env.py smoke <环境> -- bash scripts/smoke/<脚本>` 逐层跑，脚本自己的汇总行就是报告读的那一份；机器报告只由发布入口写，手动跑不覆盖它。

**多个对话模型（#322）**：默认对话模型连接仍是运行环境文件里的 `LLM_BASE_URL`、`LLM_API_KEY`、`LLM_MODEL`。要给用户开放更多对话模型，在同一文件加 `LLM_CONNECTIONS=<ID>,<ID>`，并为每个 `<ID>` 显式写 `<ID>_BASE_URL`、`<ID>_API_KEY`、`<ID>_MODEL`（可选 `<ID>_CONTEXT_WINDOW_TOKENS`）；统一网关下每个地址都写同一个网关 URL，不设跨连接的别名或回落。完整规则见 [Provider 配置](provider-configuration.md#多个对话模型连接--multiple-chat-model-connections)。改完只重建本栈的 `art-ai-go` 服务，然后在管理后台「LLM 设置」点「测试连接」核对连通性与读图，再设置默认模型和开放的档位；设置按版本保存在数据库，跨发布保留。

**Multiple chat models (#322):** the default chat connection stays `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL` in the runtime environment file. To offer more chat models, add `LLM_CONNECTIONS=<ID>,<ID>` to the same file and set `<ID>_BASE_URL`, `<ID>_API_KEY` and `<ID>_MODEL` (optionally `<ID>_CONTEXT_WINDOW_TOKENS`) for each `<ID>` explicitly; with one gateway every address is the same gateway URL, with no alias or fallback between connections. Rules: [Provider configuration](provider-configuration.md#多个对话模型连接--multiple-chat-model-connections). Rebuild only this stack's `art-ai-go` service, then use "Test connection" on the admin page "LLM settings" to check reachability and image input before choosing the default model and the offered levels; the settings are versioned in the database and survive releases.

本地运行时，`smoke-l1-agent-mode.sh` 只能比对 `/api/version` 与 `EXPECT_SHA`；日志文件检查在目标主机运行（设 `ART_AI_SERVER_ROOT=<root>`）或经 SSH 读 `production/logs/art-ai.log` 补核。

### 外部 MCP 监听（#332）

外部 MCP 客户端用本人的个人访问 Key 直连进程里的独立监听（只挂 MCP 路由，不经 Web 服务）。接入方的连接、鉴权、工具、Tasks 扩展与示例见 [外部 MCP 使用文档](external-mcp.md)。默认关闭，要同时满足三件事才可达：

1. Schema `application.mcp_public.enabled` 为真（默认 Catalog 为真）。
2. 运行环境文件 `production/runtime.env` 设 `MCP_PUBLIC_LISTEN_ADDR=0.0.0.0:13343`。缺省为空，空就不监听；容器内的地址必须是 `0.0.0.0:13343`，与 `docker-compose.go-production.yml` 固定的容器端口 13343 对应，改成别的端口映射就对不上。
3. 环境文件 `layout` 的两个可选键决定主机一侧：`MCP_PUBLIC_BIND_IP`（IPv4，缺省 `127.0.0.1`，只有本机能连；对局域网开放写主机的局域网地址，`0.0.0.0` 表示所有网卡）与 `MCP_PUBLIC_HOST_PORT`（缺省 13343）。可以只写一个。

两个键都不写的环境发布行为与此前完全一致，`compose.env` 也不出现它们。写了的键由发布脚本与其他 `layout` 键一样导出给 Compose 并写入 `production/compose.env`（手工 Compose 与 `release-env.py compose-env` 用同一份值）；值不是合法的 IPv4 或端口时在构建之前拒绝，端口不能与同一地址上的 `GO_WEB_HOST_PORT` 相同。同一台主机上有两个用这个 Compose 文件的栈时，两栈的 `MCP_PUBLIC_HOST_PORT` 必须不同。隔离预检与仍在运行的栈同时存在，所以预检容器不用栈的 MCP 主机端口，改用回环上的 `CUTOVER_PREFLIGHT_MCP_PORT`（缺省 13342）。

监听没有 TLS，访问 Key 是 Bearer 令牌：只在局域网或本机使用，不得经公网明文传输；要对公网开放，须在前面放 TLS 终结，见下文「经 HTTPS 反向代理开放」。候选栈的 Compose 文件（`docker-compose.go-candidate.yml`）与自部署的根 `docker-compose.yml` 不发布这个端口。发布后用该 Key 对 `POST /mcp` 调 `server/discover` 与 `get_status`，确认监听与状态块（行为见 [`architecture/08-product-interaction.md`](architecture/08-product-interaction.md)「对外 MCP 监听」）。要确认只读检查，可对一个已成功的 3D 任务调 `inspect_model`（`task_id` 必填，`asset_id` 缺省用主模型文件，`purpose` 可选）：它返回模型事实与按制作简报用途或 `purpose` 的逐条判定。抽查 `purpose` 时可对同一任务分别按默认用途与 `purpose=game_character` 各调一次，确认 `usage_check.purpose` 与预算随参数改变、`purpose_source=argument`，未知用途返回 `invalid_arguments` 并列出可用 ID。补救提示（`fix_hint`）只点名 MCP 的 `process_model` 能执行的能力（如 remesh、rigging、format-conversion）；UV、水密、比例、碎片与退化面等 MCP 执行不了的修复项给“没有可用能力”的说明，不再点名 uv-unwrap、resize、repair-printability 或 model-merge。它只支持 GLB，不写自检记录、不计步、不扣费。Catalog 声明了 `inspect_model` 时，`chat.model_review.inspect.limits` 必须同时声明（加载时校验）；进程未装配模型检查器或会话服务时监听启动失败。要确认图片检查，可先调 `upload_image` 再对返回的图片 ID 调 `inspect_image`，或对一个已成功的 2D 任务调 `inspect_image`（`task_id` 必填，`asset_id` 用该任务 `role=image` 的产物）：它返回图片事实与按制作简报用途（或 `purpose` 参数）的清单判定，只支持 PNG/JPEG/WebP（GIF 返回 `image_unreadable`），不写自检记录、不计步、不扣费；用只读 Key 调用前后，同一资产的步数应不变。Catalog 声明了 `inspect_image` 时，`chat.image_review.limits` 的 `max_bytes` 与 `max_pixels` 必须为正数，且 `mcp_public.inspect_image.max_pixels` 不超过 `limits.max_pixels`（加载时校验）；进程未装配图片检查器或会话服务时监听启动失败。要确认状态块的自检结论，对一个已被平台 Agent 审阅过（`chat_self_checks` 有记录）的成功 3D 任务调 `get_task` 或 `get_task_assets`：`inspection` 的 `verdict` 取 `passed`/`issues`/`unchecked`/`uncheckable`，`failed` 只列失败的检查名，`waiver` 与 `checked_at` 一并给出；2D 任务与纯 MCP 任务为 `null`。读取失败只写 `null` 并记服务端日志，调用本身不失败。

**签名下载。** `get_task_assets` 传 `signed: true` 时，监听按 Schema `application.mcp_public.signed_download_path`（缺省 `/mcp/signed-assets/{token}`）签发短时地址，有效期取 `signed_download_ttl_seconds`（默认 300 秒，不超过 `signed_download_max_ttl_seconds`，当前 3600 秒）。签发要求运行环境文件同时配置 `PUBLIC_BASE_URL` 与 `ASSET_SIGNING_KEY`（启动校验；`ASSET_SIGNING_KEY` 不少于 32 字节），只有 `ASSET_SIGNING_KEY` 非空时监听才具备签发能力；签名 key 由 `ASSET_SIGNING_KEY` 按用途派生，与输入资产签名令牌互不通用。没有配置签名密钥时，`signed: true` 返回 `isError` 与错误码 `signed_download_unavailable`，不签发链接；未签名的鉴权下载仍可用。签名地址不要求 `Authorization`、不计入 Key 限流，但同样只走这个监听、没有 TLS：只能在内网或本机使用，不得经公网明文传输。令牌无效、过期、被篡改或所有者不符一律 404；服务端不记录令牌明文，访问日志把令牌脱敏为 `{redacted}`。客户端拿到的绝对地址按请求的 Host 与协议拼成，与鉴权下载一致，不依赖 `PUBLIC_BASE_URL`。

监听按 Schema `access_keys.rate_limit` 限流（每把 Key 每分钟的请求数、每个客户端地址每分钟的鉴权失败次数），计数在进程内，重启清零，只对单实例成立。没设 `MCP_PUBLIC_URL` 时不信任任何代理，客户端地址就是到达容器的 TCP 对端，经 Docker 网关或 NAT 到达的调用方共用一个地址、一起计数；设了它才按主服务的 `TRUSTED_PROXY_CIDRS` 解析。

**经 HTTPS 反向代理开放（#1496）。**

1. 代理把 `/mcp` 和 `/mcp/` 下的全部路径转到 MCP 监听的主机端口，不转到主服务；下载地址在 `/mcp/` 下，只转 `/mcp` 会取不到文件。
2. 代理保留客户端的 `Host`，并把客户端地址追加到 `X-Forwarded-For`；请求体上限不低于 Schema `mcp_public.max_request_bytes`。
3. 运行环境文件设 `MCP_PUBLIC_URL`，写完整的对外地址，例如 `https://<your-host>/mcp`。账户页用它生成配置；请求的 `Host` 与它相同时，鉴权下载与签名下载的地址也以它开头。
4. 把代理到达容器时的地址写进 `TRUSTED_PROXY_CIDRS`，限流才按真实客户端计数；不写的话所有人共用代理的地址，一个人的 20 次鉴权失败会让所有人暂时收到 429。

nginx 示例：

```nginx
location = /mcp {
    proxy_pass http://127.0.0.1:13343;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    client_max_body_size 2m;
}
location /mcp/ {
    access_log off;  # 签名下载地址的路径里有凭据，不写进代理日志
    proxy_pass http://127.0.0.1:13343;
    proxy_set_header Host $http_host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
}
```

`MCP_PUBLIC_URL` 必须是 `http`/`https` 绝对地址，不含用户名密码、查询参数与片段，路径以 Schema `mcp_public.path`（缺省 `/mcp`）结尾、末尾没有斜杠。前面可以有前缀，如 `https://<your-host>/plinth/mcp`，这时代理要先去掉前缀再转发。不合规时进程拒绝启动并写明原因。不设就没有对外地址，其他行为不变；只设它而不设 `MCP_PUBLIC_LISTEN_ADDR` 不会开启监听。

代理经 Docker 端口映射进来时，容器看到的对端是 Docker 网关。把网关写进 `TRUSTED_PROXY_CIDRS` 时，MCP 端口必须只绑定回环地址（`MCP_PUBLIC_BIND_IP` 保持缺省），否则直连的调用方也可能经网关进来（取决于 Docker 的转发方式），可以伪造客户端地址躲开节流。

**升级说明（#1496）。** 没有迁移。不设 `MCP_PUBLIC_URL` 时，已开的监听照旧不读 `TRUSTED_PROXY_CIDRS`。没改过的自定义 `CATALOG_FILE` 照常启动，只是没有 `call_service`，`MCP_PUBLIC_URL` 也不生效；要用就从默认 Catalog 复制设置 `mcp_public_url`、工具 `call_service` 与它的文案（`mcp_public.messages` 的 `service_not_found`、`caller_set_reason` 和 `invalid_details` 的 `input_*`）。自定义 Catalog 的 `list_services` 照旧返回全量明细；要改成先概览后明细，把默认 Catalog 里它的整段声明与 `messages.services_hint`、`service_not_found` 一起复制过去。旧镜像不认识这些字段，回滚时换回旧 Catalog。

**升级说明与 Catalog（#332 第 7c-2 步）。** 迁移 0099 只新增索引 `chat_self_checks(owner_id, task_id, updated_at DESC)`，不改表或列，随启动迁移自动应用；它支撑状态块跨会话按任务读取平台自检结论。使用自定义 `CATALOG_FILE` 的部署升级前必须在其 `mcp_public.status_block.schema` 中补上 `inspection`（对象或 `null`，含 `task_id`、`source`、`verdict`、`purpose`、`failed`、`waiver`、`checked_at`）并加入 `required`；缺这个属性时 Catalog 校验失败、进程拒绝启动，默认 Catalog 已包含。

**升级说明：资产清单（#327）。** 迁移 `0100_asset_lists.sql` 新增 `asset_lists` 与 `asset_list_items` 两张表及索引、唯一性与外键约束：`request_key` 唯一、每项目至多一份 `confirmed` 的部分唯一索引、`source_session_id`/`session_id` 的 `ON DELETE SET NULL` 与项目外键 `ON DELETE CASCADE`；不修改旧表、不回填数据，随启动迁移自动应用。未声明 `application.asset_list` 的旧 Catalog 启动后不装配清单服务，四条清单路由不注册，Agent 工具也不会出现（旧 Catalog 本身没有声明 `propose_asset_list`），所以升级后旧 Catalog 仍可启动。使用自定义 `CATALOG_FILE` 并要启用该功能时，须补上 `application.asset_list`，并同时声明 `application.project`、`application.step_policy`（3D 计划步数口径）与四条 `runtime.http.routes` 键；缺项会使 Catalog 校验失败、进程拒绝启动。回滚到旧版本不需要删表：旧版本不读取这两张表，保留的新表不影响启动或既有数据。验收记录见 Issue #327。

**升级说明：清单推进、验收看板与整批交付（#328/#329）。** 本版本序列追加四条迁移，全部随启动自动应用、只追加且不回填数据：`0101_asset_list_runs.sql` 新增 `asset_list_runs`（每份清单至多一行：状态与暂停原因）与 `asset_list_presence`（每个浏览器标签页的心跳），并给 `asset_list_items` 追加 `last_turn_message_id`、`next_action_at`、`block` 三个带默认值的列；`0102_asset_list_item_reviews.sql` 新增只追加的 `asset_list_item_reviews`（每版结果一条通过/打回决定，外键随清单级联删除）；`0103_input_asset_crops.sql` 新增裁图来源表；`0104_asset_list_item_review_writes.sql` 给 `asset_list_items` 追加 `accepted_at`、`return_reason`、`return_note`、`return_count`、`work_round`，给决定表追加 `reasons_json`、`note`，均带默认值。声明 `application.asset_list` 的自定义 `CATALOG_FILE` 必须同时声明 `project_asset_list_board` 路由；声明 `review` 段还须声明 `project_asset_list_item_review`，声明 `review.archive` 时须声明 `project_asset_list_archive`，开启 `execution.enabled` 时须声明 `project_presence`、`project_asset_list_run`、`project_asset_list_item`；缺项会使 Catalog 校验失败、进程拒绝启动。未声明这些段的旧 Catalog 仍可启动，只是对应路由（含看板、验收决定与整批 ZIP）不注册。**回滚注意：** 迁移台账只增不减，当前二进制打开迁移版本高于自身的数据库会直接拒绝启动（错误写明“高于当前二进制”的版本号），所以不要把已由本版本迁移过的数据库交回旧镜像运行；回滚到旧镜像须同时恢复该次发布前的备份（`dev-test` 每次发布是全新数据，直接以旧镜像重发即可）。验收记录见 #329。

**升级说明：访问 Key 用量与整体开关（#332 管理端）。** 迁移 `0105_access_key_usage.sql` 给 `access_keys` 追加 `request_count INTEGER NOT NULL DEFAULT 0`（已有 Key 从 0 开始，不回填历史调用），并新建 `access_key_settings(key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at TEXT NOT NULL)`；服务只写一行 `access_keys.enabled`（`true` / `false`），没有这一行时取 Schema `application.access_keys.enabled`。不修改其它列，随启动迁移自动应用。回滚到旧版本时按 §7 恢复升级前的数据库备份（迁移版本守卫会拒绝打开 migration 版本高于旧二进制的库）；新列与新表本身不需要手工删除，旧版本的查询与插入都显式列出列名，也不会读取它们。使用自定义 `CATALOG_FILE` 时，`application.access_keys.enabled` 缺省是 JSON 布尔零值 `false`；默认 Catalog 显式写 `true`，所以自定义 Catalog 若新增管理视图却没有写 `enabled`，会在管理员手动开启前拒绝所有 Key 请求。要启用管理视图，还须声明 `administration.access_keys`、三条 `runtime.http.legacy_routes`（`admin_access_keys`、`admin_access_key`、`admin_access_keys_switch`）、`administration.access_keys.permission` 引用的已有 permission、四条审计动作（加入 `application.audit_actions`）与 `presentation` 的必需文案；缺项会让 Catalog 校验失败、进程拒绝启动。未声明管理视图的旧 Catalog 不注册管理路由，监听也保持始终开启，升级后仍可启动。验收记录见 Issue #332。

**升级说明：3D 步数结果对象（#330 第 3B 步）。** 本版本起，声明了 `application.step_policy` 的自定义 `CATALOG_FILE`（包括从 3A 升级来的文档）还必须声明 `step_policy.result.schema`：校验要求 `mode`（string）与 `used`（integer）两个属性存在、带说明并列入 `required`，`cap` 与 `remaining`（均为 integer）可声明但不得列入 `required`，`required` 中也不能出现这四个以外的键；缺 `result` 或声明不合规时 Catalog 校验失败、进程拒绝启动。要让生成类工具的结果带上步数对象，还须在该工具的 `result_fields` 中声明 `steps` 键（不能是保留键，也不能与同一工具的其他结果键重名）；不声明仍可启动，只是该工具的结果不带这个对象。默认 Catalog 已全部声明。最小片段：

```json
"step_policy": {
  "result": {
    "schema": {
      "type": "object",
      "description": "本资产在 3D 步数模式下的步数现状；读取不到时不出现这个对象",
      "properties": {
        "mode": {"type": "string", "description": "agent=由 Agent 自己管理，unlimited=不限，cap=有硬上限"},
        "used": {"type": "integer", "description": "本资产已用的 3D 步数"},
        "cap": {"type": "integer", "description": "硬上限模式下的上限；其他模式不出现"},
        "remaining": {"type": "integer", "description": "硬上限模式下的剩余步数；其他模式不出现"}
      },
      "required": ["mode", "used"]
    }
  }
}
```

工具侧只需一个键（其余结果键按各工具原有声明保留）：

```json
"result_fields": {"success": "success", "steps": "steps"}
```

**升级说明：再给几步与步数上限恢复（#330 第 5B/5C 步）。** 迁移 `0106_step_extra_grants.sql` 只追加两列、不回填数据，随启动迁移自动应用：`go_chat_sessions.extra_steps INTEGER NOT NULL DEFAULT 0`（每个资产——一个会话——累计追加的 3D 步数，清单子会话与外部 MCP 资产共用）与 `asset_list_items.step_cap_turn_message_id TEXT NOT NULL DEFAULT ''`（runner 在被步数上限挡住的那一轮记下 assistant 消息 ID，用户追加步数或继续后从新一轮接着做，而不是重判同一轮）。不修改 `updated_at`，不影响会话列表排序。回滚到旧版本时按 §7 恢复升级前的数据库备份（迁移版本守卫会拒绝打开 migration 版本高于旧二进制的库）；两列本身不需要手工删除，旧二进制显式列出列名、不会读取它们。使用自定义 `CATALOG_FILE` 时，若声明 `application.step_policy`，须补上 `step_policy.extra_steps`（`{default, maximum, total_maximum}`，要求 `1 <= default <= maximum <= total_maximum`）、三条文案 `messages.extra_steps_limit`（含 `{maximum}` 与 `{extra}`）、`messages.extra_steps_single_limit`（含 `{maximum}`）、`messages.extra_steps_unavailable`、审计声明 `audit.extra_steps_action` 与 `audit.extra_steps_resource_type`，并把该动作加入 `application.audit_actions`（带中英文标签）；开启 `asset_list.execution.enabled` 时还须声明 `runtime.http.routes.project_asset_list_item_steps`（参数恰好为 `{projectID}`、`{listID}`、`{itemID}`）。外部 MCP 资产会话的「再给几步」还需要可选路由 `runtime.http.routes.chat_session_steps`（参数恰好为 `{sessionID}`；缺省时该入口不注册，清单项入口不受影响）。缺必需项会让 Catalog 校验失败、进程拒绝启动；默认 Catalog 已全部声明。第 5B/5C/6 步的界面、路由与调度器行为的验收记录见 Issue #330。

**升级说明：删除已下线的 Catalog 声明（#521）。** 本版本从默认 Catalog 删掉了运行时不再读取的声明，Catalog 的 Go 结构也去掉了对应字段。使用自定义 `CATALOG_FILE` 的部署升级前，必须从文档里删除这五个字段：`application.chat.agent.consent_approved_content`、`consent_blocked_content`、`consent_required_content`（#491 删除的会话级同意状态机的 Agent 文案，付费步骤只由执行授权批准）、`application.chat.three_view.purpose_argument` 与 `application.chat.stream.completion_flush_milliseconds`（从未接线）。Catalog 按严格方式解码，留着任何一个都会报 `unknown field`，进程拒绝启动。消息键 `error.consent_unavailable` 也已不再使用，应同时从 `application.content.messages` 与 `application.localization.bundles.en.messages` 删除；它是消息表里的键而不是结构字段，两边都保留时仍能启动，但只删一边会因中英文键不成对而校验失败。`consent_denied_content` 与 `consent_waiting_content` 仍在使用，不要删。默认 Catalog 已按此更新。回滚到旧镜像时，同时换回升级前的那份自定义 Catalog。

**升级说明：任务摘要投影的计费标记与对外 MCP 参数文案（#517）。** 迁移 `0113_task_summary_credits_metered.sql` 按 0020 原样重建任务摘要投影 `generation_task_summaries` 的两个触发器，只在 `offering_json` 里多写冻结服务的 `credits_metered`（布尔），并用一条 UPDATE 回填存量：只改写按积分计费任务的摘要行（按主键查找，已带 `true` 的行不再写，重复执行无副作用），未计费的旧行不动、解码为 `false`。不改表或列，随启动迁移自动应用；对外 MCP 的 `get_task`、`get_task_assets`、`list_tasks` 经它判定计费失败「问用户、不可重试」。行数很大的保留数据环境里回填在启动迁移中一次完成，耗时随计费任务数增长，晋级前可用「保留数据升级演练」先量一次。回滚到旧版本时按 §7 恢复升级前的数据库备份（迁移版本守卫会拒绝打开 migration 版本高于旧二进制的库）；旧二进制解码摘要时忽略多出的键。使用自定义 `CATALOG_FILE` 且声明了 `application.mcp_public` 时，须补上 `mcp_public.messages.invalid_details` 的全部 20 条参数拒绝原因（`tool_not_offering` 含 `{capability}`，`purpose_unknown` 含 `{purposes}`），并在英文覆盖里成对声明；缺项会让 Catalog 校验失败、进程拒绝启动，默认 Catalog 已包含。验收记录见 Issue #517。

**升级说明：取消工具调用次数上限（#553）。** 一次 Agent 回复的工具调用次数不再设上限，输入区只显示「本轮对话 工具调用次数：N」。默认 Catalog 删除了 `application.chat.agent.max_tool_calls_per_reply`、`max_tool_calls_per_reply_setting`、`max_tool_calls_per_reply_maximum`，运行设置 `application.runtime.configuration.settings.agent_max_tool_calls_per_reply`，`application.chat.presentation.messages.tool_round_limit`、`tool_round_limit_pending`、`tool_round_limit_pending_item`、`tool_round_limit_pending_tool` 及其英文 `fields` 覆盖，结束原因 `application.chat.state.turn_end_reasons.tool_limit`，以及消息键 `ui.studio.tool_calls.label`、`ui.studio.tool_calls.hint`（中英两边）。与 #521 不同，这些键不需要先从自定义 `CATALOG_FILE` 里删掉：加载时在严格解码之前把它们剥离，旧文档照常启动，其中的值不再被读取（其他未知键仍会被拒绝）。自定义 Catalog 需要补上新消息键 `ui.studio.tool_calls.turn` 与 `ui.studio.tool_calls.turn_one`（含 `{count}`，中文放 `application.content.messages`，英文放 `application.localization.bundles.en.messages`，两边成对）；缺了不影响启动，但计数器会是空白。环境变量 `AGENT_MAX_TOOL_CALLS_PER_REPLY` 不再读取，Compose 也不再透传，留在 `.env` 或运行环境文件里不影响启动，可以删除。没有数据库迁移；历史轮次里已记下的 `tool_limit` 结束原因原样保留。回滚到旧镜像时，旧版本会按默认值 100 重新限制，并要求 Catalog 含这些字段：使用自定义 Catalog 的部署同时换回升级前的那份。验收记录见 Issue #553。

**升级说明：1.9 体验批次的自定义 `CATALOG_FILE` 汇总（#546、#547、#549、#550、#551、#552、#553、#554、#555）。** 本批次没有数据库迁移。用升级前的默认 Catalog 改出来的自定义文档，用本版本程序加载时：
- **必须补上，否则拒绝启动**：`application.runtime.frontend.task_list_page_size`（#546，大于 0）；`application.canvas.frontend.snap.bypass_modifier`（#546，取 `mod`、`alt` 或 `shift`）；`application.chat.presentation.messages` 的 `input_rule_member`、`input_rule_reason`、`input_rule_too_few`、`input_rule_too_many`（#551）；`application.chat.image_crop.texts` 的 `not_presentable`、`not_presented`、`presented_note`（#552）。后两组同时要在 `application.localization.bundles.en.fields` 补英文（键名形如 `chat.presentation.messages.input_rule_member`、`chat.image_crop.texts.presented_note`），只补中文会因中英文不成对而校验失败。取值照抄本版本默认 Catalog。
- **不需要删除**：#553 删除的工具调用上限字段在严格解码前剥离（见上一条）；1.8 文档里每个工具的 `execution.consent`（`chat.tools`、`chat.agent_tools` 与 `agent_configuration.mcp_presets` 的工具，#490 删除）与 `runtime.http.routes.agent_bind`（#511 删除）现在也在加载时剥离（#565），旧值已无含义，不用删；#554 删除的管理页文案 `agent_configuration.ui.prompt_following`、`prompt_customized`、`follow_default` 留在文档里（中英两边都在时）仍能启动，只是不再显示，可以换成新的 `prompts_readonly`、`prompts_view`。#557 不再使用的 `ui.studio.composer.chip.off_sub`、`off_title`、`restore`、`skip` 与 #546 不再使用的 `ui.workspace.tasks.agent_no_task`、`agent_preparing` 是消息表的键，留着不影响启动。
- **可选，缺了照常启动但功能退回**：`application.chat.agent.request_pictures`（#555，发给对话模型前的图片转码，缺省按程序默认值）；`application.runtime.provider_connections[].display_name` 与 `chat.presentation.messages.upstream_http_error`（#547，上游错误包装，缺了不显示供应商名与包装文案）；`next_step` 选项卡的 `step` 声明与 `ask_choice` 的 `options[].step` 参数（#549，两者须同时声明，只声明一边被拒绝）；系统 Skill `system-four-view`（#550）；新消息键 `ui.studio.tool_calls.turn`/`turn_one`（#553）以及本批次其他新增消息键（任务列表、批次卡、设置页提示、取消选中等，缺了对应文字为空）。
- **提示词**：#554 起系统提示词与领域上下文一律取运行中的 Catalog；自定义文档没有同步 #549、#550 对系统提示词、制作要领与 `ask_choice` 说明的修改时，Agent 按自定义文档里的旧文本工作。
- Catalog revision 本批次统一为 `2026-11-24.19.20`。回滚到旧镜像时同时换回升级前的那份自定义 Catalog。本汇总由集成分支按升级前默认 Catalog 逐项加载核对得出，验收记录见 Issue #518。

**升级说明：裁图工具的独立上限（#642）。** 没有数据库迁移。`application.chat.image_crop.limits` 是可选段：自定义 `CATALOG_FILE` 缺了照常启动，裁图工具退回拆解上限（829 万像素），4K 画板仍不能整块裁；建议照抄本版本默认 Catalog 补上。声明时两项都要给：`maximum_region_pixels` 在 4096 到 `chat.image_mask.limits.max_pixels` 之间，`maximum_png_bytes` 在 1 到 `runtime.input_assets.upload_max_bytes` 之间，否则 Catalog 校验失败、进程拒绝启动。`application.asset_list.decompose.crop` 不变，仍只约束清单裁图编辑。回滚到旧镜像时同时换回升级前的那份自定义 Catalog。验收记录见 Issue #642。

**升级说明：上游产物过期的失败文案（#836、#864）。** 没有数据库迁移。声明了 `application.runtime.provider_connections[].result_refetch` 的自定义 `CATALOG_FILE`，必须在 `application.runtime.generation_messages` 里同时声明 `result_expired`（上游报告产物已过期时的终态文案，Tripo 的 `files_expired`），与既有的 `refetch_source_unavailable`、`refetch_result_unavailable` 并列；缺任何一条时 Catalog 校验失败（“声明 result_refetch 时 generation_messages 必须声明重新取回失败的说明”），进程拒绝启动。没有声明 `result_refetch` 的自定义 Catalog 校验不要求 `result_expired`，但只要接了 Tripo，物化时遇到上游报告过期仍会以它终态失败；若 `result_expired` 与 `refetch_result_unavailable` 都没声明，失败原因回退为内核的通用文本“上游调用失败”（#867；不再为空，也不新增启动限制），但这不是说明产物过期的文案，所以接了 Tripo 的自定义 Catalog 仍建议补上。`application.localization.coverage` 含 `runtime.generation_messages`（默认 Catalog 就是这样）时，每个非默认语言的 bundle（默认 Catalog 只有 `application.localization.bundles.en.fields`）都要补上 `runtime.generation_messages.result_expired` 的译文：只补中文会因缺译文而校验失败；反过来，照抄默认 Catalog 的英文 bundle 却没声明中文 `result_expired` 时，也会因 bundle 指向不存在的字段而校验失败。另建议照抄本版本默认 Catalog，把 #836 新增的三个公开事件加进 `application.runtime.task_events.public_projection`：`refetch.result_expired` 与 `materialization.result_expired`（字段均为 `class`、`retryable`、`ambiguous`、`detail`），以及 `materialization.claim_refresh_expired`（字段 `code`）；缺了不影响启动，但公开事件流里不会出现这三个事件。默认 Catalog 已包含，直接使用默认 Catalog 的部署不受影响。升级前冻结、快照里没有 `result_expired` 的任务，在新镜像上过期时依次回退到当前 Catalog 的 `result_expired`、快照的 `refetch_result_unavailable`、当前 Catalog 的 `refetch_result_unavailable`，都没有时是上述通用文本（#867）。回滚到旧镜像时同时换回升级前的那份自定义 Catalog。Tripo 的 `files_expired`/`files_expire_at` 目前只有 fake 上游按官方文档构造的行为（登记表 `tripo-v3/files-retention-fields`、`tripo-v3/files-expired`、`tripo-v3/files-gone` 均为 `constructed`），过期处理仅经 fake 验证，没有真实样本，未经真实上游验证；见 Issue #836 与 `docs/fake-register.md`。

**升级说明：批准被拒文案不再复述积分明细（#870）。** 没有数据库迁移。`application.chat.pending_approvals.messages.denied_extra_credits` 与 `denied_native_extra`（附加计费步骤的批准被拒后，服务端直接发进会话的助手消息）只填 `{model}`，不再填 `{label}`、`{items}`、`{extra}`、`{base}`、`{total}`、`{unit}`。用 #870 之前的默认 Catalog 改出来的自定义 `CATALOG_FILE` 若沿用旧文案，这些占位符会原样发给用户，所以 Catalog 校验会拒绝：这两条中文文案，或 `application.localization.bundles.<语言>.fields` 里 `chat.pending_approvals.messages.denied_extra_credits`、`chat.pending_approvals.messages.denied_native_extra` 的译文，只要含其中任一个就校验失败（错误信息写明字段名和要删除的占位符），进程拒绝启动。升级前把这两条中文和对应译文改成只含 `{model}` 的一两句话（`denied_extra_credits` 仍必须含 `{model}`），照抄本版本默认 Catalog 即可。`extra_items_separator` 不再被任何文案读取，但仍须声明且不能为空，保留原值即可。默认 Catalog 已更新，直接使用默认 Catalog 的部署不受影响。回滚到旧镜像时同时换回升级前的那份自定义 Catalog。验收记录见 Issue #870。

**升级说明：画布框外不再变暗（#1002）。** 没有数据库迁移。默认 Catalog 删掉了 `application.canvas.frontend.artboard.outside_dim`（`color`、`opacity`、`reveal_selected`），Catalog 的 Go 结构也去掉了该字段。使用自定义 `CATALOG_FILE` 的部署升级前必须从文档里删掉整个 `outside_dim` 对象：Catalog 按严格方式解码，留着会报 `unknown field`，进程拒绝启动。`frontend.initial_layer` 保留，语义改为画笔首笔按需创建的空白图层（新画布不再自带）。默认 Catalog 已按此更新，直接使用默认 Catalog 的部署不受影响。回滚到旧镜像时同时换回升级前的那份自定义 Catalog。

**升级说明：出图尺寸表的识别用键与适配器未注册的失败说明（#1156、#1169）。** 没有数据库迁移。`application.canvas.frontend.artboard` 新增 `ratio_pixel_identification_keys`，列出 `ratio_pixel_tiers` 里只用于识别旧像素、不参与出图选尺寸的键（默认 Catalog 为 `["retired_gemini_3_pro_image_size"]`）。Catalog 加载时按它校验 `ratio_pixel_tiers`：以 `retired_` 开头的键必须声明；声明的键必须以 `retired_` 开头、在 `ratio_pixel_tiers` 里有表、不与任何 Offering 的参数同名；未声明的键必须是某个 Offering（含未启用的）的参数名。任一不满足时 Catalog 校验失败（错误信息写明键名），进程拒绝启动。自定义 `CATALOG_FILE` 的 `ratio_pixel_tiers` 里有 `retired_gemini_3_pro_image_size` 表的（#1138 之后由默认 Catalog 改出来的都有），升级前必须在 `artboard` 里补上 `"ratio_pixel_identification_keys": ["retired_gemini_3_pro_image_size"]`；没有这张表的不要加这条声明（声明的键没有表也会校验失败）。删掉了部分 Offering 的精简 Catalog，还要处理已没有对应参数的档位表（例如已没有 Offering 声明 `image_size` 时的 `ratio_pixel_tiers.image_size`）：删去它，或在仍要用它识别旧画布像素时把键改名为以 `retired_` 开头并加入 `ratio_pixel_identification_keys`；删去后，正好是这张表的像素、形状又不在 Schema 比例容差内的旧画布改按自身宽高比命名。错误信息会写明键名和这两种改法。另新增消息 `failure.reason.adapter_unavailable`（任务的适配器未注册时的失败说明，不得含占位符）：中文 `content.messages` 与各语言 bundle 的 `messages` 要么都补、要么都不补，只补中文会因缺译文而校验失败；都不补时照常启动，但这类失败在界面上只显示通用的内部失败文案，「转后台」任务的下一轮 Agent 提示只带诊断名 `adapter_unregistered`，建议照抄本版本默认 Catalog 补上。默认 Catalog 已包含，直接使用默认 Catalog 的部署不受影响。回滚到旧镜像时同时换回升级前的那份自定义 Catalog：旧镜像按严格方式解码，不认识 `ratio_pixel_identification_keys`。

**升级说明：三视图重做上限与用户取消的失败说明（#1242）。** 没有数据库迁移。`chat.three_view.messages.consistency_redraw` 已退役：自定义 `CATALOG_FILE` 留着它照常启动（严格解码前剥离）。`consistency` 新增可选 `subject_size_views`（自带 Catalog 写 `["back"]`），不声明即不比；声明的视角须是 recipe 第一个视图以外、互不相同的视图且 `max_subject_ratio_delta` 大于 0，否则校验失败、拒绝启动。新增消息 `failure.reason.canceled_by_user`（无占位符，中文与各 bundle 要么都补要么都不补；不补时用户取消仍显示「上游拒绝或取消了任务」）。回滚到旧镜像时同时换回升级前的自定义 Catalog（旧镜像不认识 `subject_size_views`）。

**升级说明：提交后适配器缺失的失败说明（#1196）。** 没有数据库迁移。新增消息 `failure.reason.adapter_unavailable_after_submit`（无占位符，中文与各 bundle 要么都补要么都不补）。自定义 `CATALOG_FILE` 不补时照常启动，但任务提交后因适配器未注册而失败时，界面只显示通用的内部失败文案、不提示可能已产生费用（即使已有 `failure.reason.adapter_unavailable` 也不会改用它），「转后台」任务的下一轮 Agent 提示只带诊断名 `adapter_unregistered`，建议照抄默认 Catalog 补上。移除连接或关闭 Provider 之前，先等该 Provider 的在途任务结束，可避免这类失败。

**升级说明：Skill 推荐尺寸可以为空（#1099、#1089）。** 没有数据库迁移，已保存的尺寸不变；自定义 `CATALOG_FILE` 可照旧。**保留数据回滚到旧镜像前必须先检查：** 管理页新建的共享 Skill 默认不带尺寸，旧镜像会判当前 Agent 配置无效、拒绝启动。

- 回滚前在新版上 `GET /api/admin/agent-configuration`，看 `configuration.skills` 有没有 `recommended_size` 为空的。
- 有就给它们填上 Schema 支持的尺寸（如 `2048x2048`），连同 `expected_revision`（取响应的 `revision`）`POST` 到同路径的 `/publish`；或在管理页删掉这些 Skill 后发布。只看最新一版，历史版本不影响启动。
- 旧镜像已经因此起不来时，先换回新版镜像，补好再回滚。自动回滚与 §7 手工回滚会恢复升级前的数据备份，不需要这项检查。
- 个人 Skill 不影响启动和对话，但没有尺寸的在旧版上改不了（400），再次升级后恢复。
- 同时换回升级前的自定义 Catalog：旧镜像不接受空的 `chat.skills.creation.recommended_size`。

**升级说明：导入模型可用性的重读间隔（#1203）。** 没有数据库迁移。`application.runtime.input_assets.model_import` 新增必填字段 `availability_recheck_milliseconds`（整数毫秒，5000 到 3600000，默认 Catalog 为 `30000`，与原来的前端常量相同）。声明了 `model_import` 的自定义 `CATALOG_FILE` 升级前必须补上，缺失或越界时校验失败、进程拒绝启动；没有声明 `model_import` 的不用改。回滚到旧镜像时同时换回升级前的自定义 Catalog（旧镜像不认识这个字段）。

**升级说明：Meshy 套餐不足的失败说明（#1194）。** 没有数据库迁移。自定义 `CATALOG_FILE` 不改照常启动，402 仍全部显示余额不足；要区分时照抄默认 Catalog：Meshy 连接 `upstream_code_map.plan_upgrade_required`（含 `before_status_ranges`）与文案 `failure.plan_upgrade_required`、`generation_failed_by_class.plan_upgrade_required`（中英文）。回滚到旧镜像时换回升级前的自定义 Catalog（旧镜像不认识该字段与失败类）。

**升级说明：批准后失败的扣费提示（#1285）。** 没有数据库迁移。`application.chat.pending_approvals.messages` 新增可选 `failed_may_have_charged`（须含 `{detail}`，否则校验失败、拒绝启动；译文放各 bundle 的 `fields`）。自定义 `CATALOG_FILE` 不补时照常启动，但批准后的步骤失败时，对话消息只发公开失败文案，不再另行提示可能已经扣费（升级前这句提示来自写给 Agent 的失败文案），建议照抄本版本默认 Catalog 的中文与译文补上。默认 Catalog 已包含。回滚见本节末「从 v1.10.0 回滚」。

**升级说明：可能已扣费的失败要求人工批准（#1321）。** 没有数据库迁移，Catalog revision `2026-12-23.1321.1`。

- 是否拦截沿用已有声明：按积分计费的服务，加上 `chat.presentation.messages` 的 `generation_failed_ambiguous` 或该失败类的 `generation_failed_by_class` 文案。自定义 `CATALOG_FILE` 已有这些文案时，升级后即生效；两处都没有时不拦，与升级前相同。
- 新增四条可选文案，不补照常启动：
  - `chat.agent.consent_recharge_unconfirmed_content`（须含 `{task_id}`）：不补时 Agent 读到普通的等待批准文案。
  - `mcp_public.messages.needs_person_unconfirmed`（须含 `{task_id}`）：不补时沿用 `needs_person`，它会说上一次「已完成」。
  - `ui.studio.approval.card.recharge_unconfirmed_notice` 与 `ui.studio.three_view.recharge_unconfirmed_hint`：不补时卡片照常要求批准，但不显示可能重复扣费的提醒。
- 建议照抄默认 Catalog 的中文与译文。回滚见本节末「从 v1.10.0 回滚」。

**升级说明：供应商状态表（#1263、#1289）。** 没有数据库迁移。`application.provider_status` 与路由 `application.runtime.http.routes.provider_status` 都可选，但必须成对：

- 自定义 `CATALOG_FILE` 两处都不写时照常启动，没有状态表；只写一处拒绝启动。
- 要启用时照抄默认 Catalog 的这两处，以及 `ui.workspace.provider_status.*` 的全部文案（中文与各 bundle）。缺任何一条中文文案都拒绝启动，错误信息写明键名；只补了一半的文档要在升级前补齐。
- `user_failure_classes` 可选：列出的失败类计入失败率，但不用来判断「异常」；不写时全部失败都参与判断。
- 回滚见本节末「从 v1.10.0 回滚」。

**升级说明：没有步骤的选项卡先退回一次（#1202）。** 没有数据库迁移。`application.chat.choice.kinds[].step.missing_step_correction` 可选：自定义 `CATALOG_FILE` 不写时照常启动，全部选项都没有步骤的卡直接打开、不先退回 Agent。回滚见本节末「从 v1.10.0 回滚」。

**升级说明：画板图片可用性、选用拒绝与模型格式文案（#1300、#1062）。** 没有数据库迁移，新增项都可选，自定义 `CATALOG_FILE` 不写时照常启动：

- 路由 `application.runtime.http.routes.chat_session_canvas_unavailable`：缺了画板不提示哪些图 Agent 收不到。写了就要连同 `ui.canvas.unavailable.*`（中文与各 bundle）一起照抄。
- `application.chat.presentation.messages.candidate_rejected`：缺了选用、否决被拒时仍显示通用的参数错误。
- `application.runtime.generation_messages.input_source_model_media_type`：缺了 3D 来源格式不符时用 `input_source_media_type`，不说明下一步。
- `application.chat.visual_anchors.reference_invalid_message`：缺了视觉锚参考图被拒时用 `invalid_template` 加短句，不说明哪些图可用。
- 回滚见本节末「从 v1.10.0 回滚」。

**升级说明：局部重绘合成与单次透明底（#1107、#1315）。** 没有数据库迁移。4 个新字段都可选，自定义 `CATALOG_FILE` 不写时照常启动，行为与升级前相同：

- 图片服务的 `provider_options.mask_composite`：缺了局部重绘直接交付上游原图，圈选以外也可能变，原来透明的地方变成不透明底色。写它要求参考图参数已声明 `alpha_flatten`，否则拒绝启动。
- `application.chat.context.canvas_output_size_masked_template`（须含 `{canvas}`、`{size}`）：写了 `mask_composite` 而缺它时，结果照常合成，但 Agent 读不到本次按选区合成与尺寸的说明。
- `application.chat.tools[].panel_first_arguments`：缺了没有只对一张图生效的透明底，Agent 只能改会话设置，之后的图也沿用。照抄时连同 `refine_image` 的 `background` 参数及其在 `argument_mappings`、`override_mappings` 里的映射，缺映射拒绝启动。
- `application.chat.tools[].argument_defaults`：缺了透明底图片用服务的默认尺寸，不改为 2K。它依赖上一项，点名的服务也必须都在文档里，否则拒绝启动。
- 回滚见本节末「从 v1.10.0 回滚」。

**升级说明：Tripo 失败任务的自动重提与重试提示（#1215、#1309）。** 没有数据库迁移，Catalog revision `2026-12-23.1215.2`。

- 自定义 `CATALOG_FILE` 没有 `error_mapping.failed_task_retry` 时照常启动，行为与升级前相同：公开任务不自动重提，格式转换子作业最多重提 5 次。这一段可以照抄默认 Catalog。
- 默认 Catalog 的 `max_retries` 为 0：公开任务失败后不自动重提，由用户一步重试；`private_max_retries` 为 5，格式转换与升级前一致。
- 文案 `task.retry_notice` 与 `task.retry_reason.upstream_unavailable` 可选（中文与各 bundle）：前者缺了不显示重试提示，后者缺了原因沿用该类的公开失败文案。
- 关闭是因为任务级 `1000`/`1001` 失败是否扣费没有确认。确认不扣费后把 `max_retries` 改为 1 即打开，只影响之后提交的任务。
- 回滚见本节末「从 v1.10.0 回滚」。

**升级说明：自动补齐的上限按供应商单位（#1081）。** Catalog revision `2026-12-23.1081.1`，迁移 0122 给 `model_delivery_auto_completions` 加一列。

- 自定义 `CATALOG_FILE` 仍用旧积分时行为不变。要按 Meshy credits 记账：照抄 `meshy/processing/convert` 的 `native_pricing`、该路线的 `max_native_amount` 与 `max_native_amounts_per_task`，删掉旧的 `estimated_credits`、`max_credits`，缺项或新旧并存都拒绝启动；`*_native` 文案中英文一起抄，只抄一种拒绝启动，都没抄则不显示已扣金额，「补齐格式」按钮也没有文字。
- 清单预计花费的文案 `asset_list.messages.proposed_estimate`、`proposed_unpriced` 与 `ui.asset_list.price_*` 可选。
- 升级前冻结的 Convert 任务与授权仍按旧积分结算。回滚见本节末「从 v1.10.0 回滚」。

**升级说明：自报已扣费的失败（#1329）。** 没有数据库迁移，Catalog revision `2026-12-23.1329.1`。

- 新增可选 `chat.presentation.messages.generation_failed_charged`（不补时沿用 `generation_failed_ambiguous`）与 Tripo 连接的 `error_mapping.failed_task_retry.private_max_charged_retries`。
- 自定义 `CATALOG_FILE` 不补后者时为 0：转换子作业失败并自报已扣费就不再重提，任务直接失败。要与默认一致写成 1。
- 升级前保存的失败没有这项记录，行为不变。回滚见本节末「从 v1.10.0 回滚」。

**升级说明：已扣费失败的原因与清单暂停（#1343）。** 没有数据库迁移，Catalog revision `2026-12-23.1343.1`。

- 新增可选 `chat.presentation.messages.generation_failed_charged_reason`（须含 `{message}` 与 `{detail}`，中文与各 bundle）；不补时 Agent 只读到扣费说明，没有具体原因。
- 补它时把 `failure.plan_upgrade_required` 一起换成默认文案：旧文案写着「这一步没有执行」，与可能已扣费矛盾。
- 回滚见本节末「从 v1.10.0 回滚」。

**升级说明：免费取回、流程步骤与已扣费任务失败后的重试（#1348）。** 没有数据库迁移，Catalog revision `2026-12-23.1348.1`。新增可选文案 `ui.task.refetch.plan_step`（中文与各 bundle）；自定义 `CATALOG_FILE` 不补时，计划步骤的卡片不写原因，入口照常可用。回滚见本节末「从 v1.10.0 回滚」。

**升级说明：Meshy 自报已扣费与超时重试（#1357）。** 没有数据库迁移，Catalog revision `2026-12-23.1357.1`，没有新字段。

- Meshy 任务失败且自报已扣费时，系统不再自动重提，规则与 #1329 相同；自定义 `CATALOG_FILE` 不用改。
- 4 个 nano-banana 图像服务与 Meshy 的重拓扑、换贴图、绑骨、动画，默认 Catalog 的 `retry.retryable` 没有 `timed_out`，与 v1.9.17 相同。自定义文档从中间版本抄过这一项的，一并删掉。

**升级说明：选择卡选项的模型与费用（#1361、#1362、#1376、#1378）。** 没有数据库迁移，Catalog revision `2026-12-24.1378.2`。自定义 `CATALOG_FILE` 不改照常启动，升级前的卡照常可点。

- 要让卡片按选项换的模型报价，照抄默认 Catalog 里 `ask_choice` 的说明与 `options[].step.model` 参数，以及 `next_step` 的两个模板。
- `application.chat.choice.kinds[].step` 的 `missing_model_correction`、`missing_service_correction` 与 `mismatch_correction` 可选（中文与各 bundle）：前两条缺了，文字换了模型却没写 `model`、或定不下由哪家服务加工的卡直接打开；最后一条缺了，与卡上不符的调用沿用 `unchosen_refusal`，用户可能要再点一次。
- 从中间版本抄过这几处的，换成默认文案：`mismatch_correction` 新增 `{offering}`（#1376），告诉 Agent 新卡写哪家服务；并说明参数的加价也算（#1378），缺了仍会拦下，但 Agent 可能去掉用户要的参数。
- 回滚见本节末「从 v1.10.0 回滚」。

**升级说明：Agent 照抄工具调用标注（#1405）。** 没有数据库迁移，Catalog revision `2026-12-24.1405.2`。自定义 `CATALOG_FILE` 不改照常启动，工具记录移出 Agent 的回复、照抄的标注不再显示，都自动生效。

- 新增四项可选：`chat.context` 的 `tool_call_note_echoes`、`tool_call_claim_note`、`wordless_reply`，以及 `chat.presentation.messages.tool_call_not_started`（译文放各 bundle 的 `fields`）。不补 `tool_call_claim_note` 就不会退回 Agent 重做，不补 `tool_call_not_started` 就不会告诉用户没有开始。
- 建议连同新的 `tool_call_note_template` 一起照抄默认 Catalog；换了模板时，旧模板必须留在 `tool_call_note_echoes` 里，否则历史里的旧标注认不出来。
- 回滚到不认识这些字段的旧镜像时，同时换回升级前的自定义 Catalog。

**升级说明：Meshy 7.5 接替 7.1（#1391）。** 没有数据库迁移，没有新字段，Catalog revision `2026-12-24.1391.2`。自定义 `CATALOG_FILE` 不改照常启动，仍用 7.1；要换 7.5，照抄三个 7.5 Offering、停用的 7.1 三个、`retired_generation_models` 的三条 Meshy 登记，以及各加工步骤 `task_offerings` 里的 7.5。回滚见本节末「从 v1.10.0 回滚」：旧镜像的 Catalog 没有 7.5，不认识升级后生成的 7.5 任务。

**升级说明：停用模型的面板参数沿用到后继（#1430）。** 没有数据库迁移，没有 Catalog 改动。会话里为 Meshy 7.1 保存、7.5 仍接受的参数（例如关掉「生成纹理」、T-Pose）自动用于 7.5，也计入报价；用户在 7.5 上单独保存过的优先。后继取自 `retired_generation_models`，其他已登记的停用模型同样生效；自定义 `CATALOG_FILE` 没有登记时照常启动，不沿用。回滚后旧镜像不沿用，保存的值不受影响。

**升级说明：Rodin 按图标方位的多视图（#1392）。** 没有数据库迁移，Catalog revision `2026-12-24.1392.3`。自定义 `CATALOG_FILE` 不改照常启动，Rodin 仍不进多视图面板；要启用，照抄 Rodin 图生 3D 的 `multiview` 与 `create_model_3d_from_views` 的参数声明。面板新文案 `ui.studio.multiview_upload` 的 `model_label`、`tip`、`more_views`、`more_views_use`、`hint_marked`、`invalid_marked`（中英）缺了只是不显示。旧镜像不认识 `marked`，回滚时须一并换回旧 Catalog。

**升级说明：Meshy 7.5 大文件（#1395）。** 没有数据库迁移，Catalog revision `2026-12-24.1395.8`。自定义 `CATALOG_FILE` 不改照常启动，仍是任一格式过大就整单失败；要启用，照抄以下几项：

- 三个 7.5 Offering 与 `meshy/processing/retexture` 的 `outputs`（GLB `max_bytes` 2147483648，其他格式 `on_oversize: "skip"`）。
- 中英文文案 `task.notice.formats_oversize`、`task.notice.formats_oversize_named`、`failure.reason.model_too_large`、`ui.workspace.processing.format_oversize`，`model_delivery.reasons.format_oversize`，两个工具的 `processing.messages.format_oversize`，以及四个 3D 工具的 `result_fields.notices`。
- 单个 GLB 可到 2 GiB，发布前确认资产盘余量。旧镜像不认识 `on_oversize`，回滚时须一并换回旧 Catalog。

**升级说明：三视图可加透视图（#1429）。** 没有数据库迁移，Catalog revision `2026-12-25.1429.1`。自定义 `CATALOG_FILE` 不改照常启动，只是没有透视图；要启用，照抄两个配方的 `perspective` 步骤与新 `revision`，各主体类型的 `perspective_constraints`，两处 `consistency.silhouette_height_views`，`multiview.excluded_views` 与 `messages.view_excluded`，`create_three_view` 的 `include_perspective`，以及 `ui.studio.three_view` 的 `display_only_hint`、`source_wait`、`source_not_ready`、`replace_source_hint`（中英文）。旧镜像不认识这些字段，回滚时须一并换回旧 Catalog；升级后建的三视图组在旧镜像里仍可读，但透视图那一格不应再开始或重试，旧镜像只会带正面图。

**升级说明：没能发出的消息不谎称已放回（#1334）。** 没有数据库迁移，Catalog revision `2026-12-25.1334.9`。新增可选文案 `ui.studio.chat.unsent_held`（中英文），自定义 `CATALOG_FILE` 不补时提示显示「发送失败」，仍可一步找回；`ui.studio.composer.draft` 的 `replaced`、`restore` 改为也涵盖附图的说法，可照抄。

**升级说明：只取未结束的任务（#1401）。** 没有数据库迁移，Catalog revision `2026-12-25.1401.1`。新增可选 `application.task_history.api.query.unfinished`（默认 `unfinished`）；自定义 `CATALOG_FILE` 不补照常启动，打开页面时仍逐页翻完任务历史。旧镜像不认识这个键，回滚时换回升级前的 Catalog。

**升级说明：工具参数错误写明没有扣费（#1428）。** 没有数据库迁移，没有新字段，Catalog revision `2026-12-25.1428.2`。自定义 `CATALOG_FILE` 不改照常启动；要写明没有提交、没有扣费，照抄 `tool_arguments_invalid` 与 `tool_arguments_schema_invalid`（中英文）。

**升级说明：取消后写明可能仍会计费（#1413）。** 没有数据库迁移，Catalog revision `2026-12-25.1413.2`。新增可选文案 `failure.reason.canceled_by_user_may_charge`（中英文，无占位符）；自定义 `CATALOG_FILE` 不补照常启动，仍显示「已按你的操作停止」。升级前取消的任务文案不变。回滚到旧镜像并换回旧 Catalog 后，升级期间取消的这类任务会显示「上游拒绝或取消了任务」，只影响文案。

**升级说明：2D 出图前不再问用途（#964）。** 没有数据库迁移，没有新字段，Catalog revision `2026-12-25.964.2`。自定义 `CATALOG_FILE` 不改照常启动，仍可能先问用途；要一致，照抄 `update_production_brief`、`ask_choice` 的说明、`agent.system_prompt`「提问」第一条与 `model3d_usage.brief.empty_text`（中英文）。

**升级说明：画板新放了图时建模先退回一次（#753）。** 没有数据库迁移，Catalog revision `2026-12-24.753.3`。`application.chat.canvas_layers.new_picture_correction` 可选（须含 `{tool}`，译文放各 bundle 的 `fields`）：自定义 `CATALOG_FILE` 不写时照常启动，也不退回；要关闭时把它留空并删掉译文。同一版改了 `refine_image`（#871）与 `update_production_brief`（#971）的说明，自定义文档可照抄。回滚见本节末「从 v1.10.0 回滚」。

**升级说明：免费取回期间不付费重做（#1356）。** 没有数据库迁移，Catalog revision `2026-12-24.1356.2`。自定义 `CATALOG_FILE` 不改也会拦下付费重试，只是面板没有原因文字。

- 新增可选文案：`ui.workspace.processing` 的 `plan_retry_refetching`、`plan_retry_delivered`（中英文），以及 `plan_model_processing` 工具 `messages` 的 `step_refetching`、`step_delivered`。
- 补了后两项又回滚到旧镜像时，同时换回升级前的自定义 Catalog。

**升级说明：免费取回期间不付费重做三视图视角（#1421）。** 没有数据库迁移，Catalog revision `2026-12-24.1421.3`。自定义 `CATALOG_FILE` 不改也会拦下付费重试；要显示原因和「用取回的图」按钮，照抄 `ui.studio.three_view` 的 `refetch_delivered`、`use_refetched`（中英文），没有时用「替换」上传。

**升级说明：蒙版改图的尺寸说明（#1328）。** 没有数据库迁移，Catalog revision `2026-12-25.1328.2`。新增可选文案 `mcp_public.messages.masked_size_note`（须含 `{size}`、`{image_width}`、`{image_height}`，译文放各 bundle 的 `fields`）：自定义 `CATALOG_FILE` 不补照常启动，只是 `size_note` 一直为 `null`；要启用，连同 `generate_image` 的说明与 `output_schema` 一起照抄。对话里的同类说明是可选的 `chat.context.canvas_output_size_uncomposed_template`（须含 `{canvas}`、`{size}`，译文同上，并列入 `localization.coverage`），不补就没有这条说明。补了又回滚到旧镜像时，同时换回升级前的自定义 Catalog。

**升级说明：清单项的参考图被删（#1430）。** 没有数据库迁移，Catalog revision `2026-12-25.1430.2`。新增可选文案 `asset_list.messages.item_references_deleted`（含 `{count}`，译文放各 bundle 的 `fields`）：自定义 `CATALOG_FILE` 不补照常启动，轮次照常开始，只是不提示缺了几张图。旧镜像不认识这个键，回滚时换回升级前的 Catalog。

**升级说明：升级后继续旧步骤（#1358、#1355）。** 没有数据库迁移，Catalog revision `2026-12-25.1355.3`。自定义 `CATALOG_FILE` 不改照常启动；可选文案（中英文）`ui.workspace.processing` 的 `plan_superseded`、`plan_show_latest` 缺了只是不显示，`ui.workspace.tasks` 的 `price_current`、`price_changed`、`price_credits` 缺了只显示价格数字。回滚到旧镜像后，已作废的旧重试请求会显示为已拒绝，不会重复扣费。

**升级说明：取消自建抠图不再写可能计费（#1437）。** 没有数据库迁移，没有新字段，Catalog revision `2026-12-25.1437.3`。自定义 `CATALOG_FILE` 不改照常启动，取消说明仍写可能计费；抠图服务确实不收费时，给 `matting/default/background-removal` 加 `"cost": {"base_credits": 0}`。升级前提交的抠图任务沿用冻结的旧声明，取消时仍写可能计费。

**升级说明：取消后先等用户决定（#1444）。** 没有数据库迁移，Catalog revision `2026-12-25.1444.1`。新增可选 `application.chat.agent.user_canceled`（`uncharged`、`may_charge`、`charged`、`hold`）与 `asset_list.messages.run_summary_reason_canceled_by_user`（中英文）；自定义 `CATALOG_FILE` 不补照常启动，拦截照样生效，前者用内建中文文案；开了外部 MCP 的，`mcp_public.status_block.schema` 里 `failure.category` 的枚举要补 `canceled_by_user`，否则校验结果的客户端会报错。升级前取消的付费任务对 Agent 说「可能已扣费」。旧镜像不认识这些键，回滚时换回升级前的 Catalog。

**升级说明：清单按看到的费用确认、Tripo 转换并发（#1442、#1439）。** 没有数据库迁移。清单决定接口新增可选的 `expected_price`，不带的旧页面与脚本照旧。可选文案 `ui.asset_list.decide_price_changed`（中英文）缺了就用 `ui.asset_list.decide_stale`。Tripo 连接新增可选的 `concurrency.conversion_pool`，自定义 `CATALOG_FILE` 不写时转换照旧排 Offering 自己的池；写了以后转换并发只由 `TRIPO_CONVERSION_CONCURRENCY` 调整。旧镜像不认识这两个字段：回滚时换回旧 Catalog，没刷新的页面点确认会得到 400，刷新即可。

**升级说明：制作清单按看到的版本确认（#1437）。** 没有数据库迁移。清单决定接口新增可选的 `expected_version`，不带的旧页面与脚本照旧。可选文案 `ui.asset_list.decide_stale`（中英文）缺了就用 `ui.asset_list.edit_stale`。回滚到旧镜像后，没刷新的页面点确认会得到 400，刷新即可。

**升级说明：「再来一个」没收到答复（#1434）。** 没有数据库迁移，Catalog revision `2026-12-25.1434.1`。新增可选文案（中英文）`ui.workspace.tasks.reroll_found`：自定义 `CATALOG_FILE` 不补照常启动，找回上次已提交的任务时显示原来的「已提交」文案。

**升级说明：Skill 可用范围（#1447）。** 没有数据库迁移，Catalog revision `2026-12-25.1447.3`。自定义 `CATALOG_FILE` 不改照常启动：做法 Skill 随时能选（用内置引导文字），画风 Skill 仍只在声明了 `skills` 的模型上可用，不能用时显示通用说明；续跑轮没套用画风时，给 Agent 的提示用内置英文。

- 要让 Nano Banana 支持画风 Skill，给它的六个生图 Offering 加 `"features": ["skills"]`。
- 其余可照抄：`chat.skills` 的 `style_directive_template`、`instruction_*_template`、`style_model_reasons`、`fields.apply`，`directory.messages` 的 `too_long`、`too_long_models`，以及 `ui.workspace.skills` 的 `unavailable_*`、`switch_model`、`scope.*`、`kind.*`（中英文）。`execution_unavailable` 不再使用，可删。
- 提示词超长策略设为 `truncate` 的，带画风 Skill 的调用改为拒绝。
- 旧镜像不认识这些字段，回到 v1.10.0 须一并换回升级前的自定义 Catalog；只加了 `features` 的，旧镜像会因缺 `quality` 参数拒绝启动，也要换回。

**升级说明：Tripo H3.5（#1459）。** 没有数据库迁移，Catalog revision `2026-12-30.1471.4`。自定义 `CATALOG_FILE` 不改照常启动，但没有 H3.5；要启用，照抄三条 `tripo/tripo-h3.5*` Offering 与 `offering_texts` 里的译文，并给 `tripo/tripo-p2-multiview/image-to-3d` 加 `"priority": 10`，否则多视图默认会换成 H3.5；再把它们加进各 `tripo/processing/*`、`tripo/geometry/*` 步骤里列着对应 H3.1 Offering 的 `task_offerings`，否则这些加工不收 H3.5 的结果。内置 Catalog 的展示、打印用途与「三视图生成」改为首选 H3.5；自定义的要跟随，照抄 `chat.model3d_usage` 与 `chat.harness` 的对应声明。

**升级说明：站内使用教程（#1470）。** 没有数据库迁移。自定义 `CATALOG_FILE` 不改照常启动，只是顶栏没有教程入口、`/help` 打不开；要启用，照抄 `runtime.frontend.client_routes.help` 与中英文的 `ui.help.*` 文案。回到 v1.10.2 时，旧镜像不认识 `help` 字段，须换回升级前的自定义 Catalog。

**升级说明：Meshy Nano Banana 3 取代 Pro 与 2（#1471）。** 没有数据库迁移，Catalog revision `2026-12-30.1471.4`。`retired_generation_models` 新增可选字段 `offering_ids`，`chat.processing` 新增可选文案 `seller_correction`（不写就不检查用错哪一家）、`part_correction` 与 `split_source`（不写就不核对部件，付费加工整个拆分模型仍只做第 1 个部件，#1466）。自定义 `CATALOG_FILE` 不改照常启动，仍用旧模型；要换，照抄两个 `meshy/nano-banana-3/*` Offering 与译文、`retired_generation_models` 的两条登记、`provider_discovery` 与 `chat.image2d_usage` 里的对应声明，并删掉四个旧 Offering。升级前已提交的旧模型任务照常跑完，不重发；等待确认的旧步骤按下文「停服前核对」处理，不扣费。没开始的制作清单项按新模型重新报价，清单里保存的旧估价显示为未定价。回滚须连升级前的 Catalog 一起换回：旧镜像不认识这些字段，会拒绝启动。

**升级说明：阿里云百炼 Qwen-Image 3.5（#1480）。** 没有数据库迁移，Catalog revision `2026-12-31.1475.1`。启用须同时设置 `DASHSCOPE_BASE_URL` 与 `DASHSCOPE_API_KEY`；不设照常启动，只是这个模型显示为不可用。自定义 `CATALOG_FILE` 不改照常启动，但没有它；要启用，照抄两项 `settings`、连接 `bailian-images`、两个 `bailian/qwen-image-3.5/*` Offering 与译文、`provider_discovery` 的登记，以及可选文案 `runtime.input_assets.messages.edge_too_long_template`（中英文）。旧镜像不认识 `image_input.max_edge`，回滚须一并换回升级前的自定义 Catalog。

**升级说明：拆分部件的核对（#1475、#1476、#1467、#1473、#1479）。** 没有数据库迁移。`chat.processing` 新增可选的 `part_confirmation`、`part_declined`、`split_source_panel`、`first_part_only`、`part_answer`、`seller_aliases`，`mcp_public.messages` 新增可选的 `source_part_required`、`source_first_part_note`，`content.messages` 新增 `error.model_parts_*`；自定义 `CATALOG_FILE` 不改照常启动，对应的核对不生效，要启用就连同译文照抄。例外：`chat.processing.model_step_words` 含空字符串的会拒绝启动（原来会让对话卡死），删掉空词即可。旧镜像不认识这些字段，回滚须换回升级前的 Catalog。

**升级说明：写明部件时少问一次（#1487、#1490）。** 没有数据库迁移。`chat.processing.part_answer` 新增可选词表（`kept_verbs` 到 `outcome_words`），`question_words` 加了「会不会」。自定义 `CATALOG_FILE` 不改照常启动，仍按旧规则多问一次；要启用就照抄整段 `part_answer`。旧镜像不认识新词表，回滚须换回升级前的 Catalog。

**升级说明：Qwen-Image 3.5 局部重绘（#1483）。** 没有数据库迁移。自定义 `CATALOG_FILE` 不改照常启动，这个模型仍不支持蒙版；要启用，连同译文照抄 `bailian/qwen-image-3.5/image-to-image` 整项，以及可选文案 `runtime.generation_messages.input_masked_picture_shape`（中英文）。回滚须换回升级前的 Catalog：旧镜像见到这条文案会拒绝启动，只见到 `provider_options.mask_reference` 则会忽略它，改发上游不生效的 `mask`，照样计费。

**升级说明：Tripo 加工的来源上限（#1495）。** 没有数据库迁移。自定义 `CATALOG_FILE` 不改照常启动，仍不在扣费前核对 150 MB 与绑骨面数；要启用，连同译文照抄 Tripo 各加工项的 `source_model_limit`，以及 `runtime.generation_messages` 的 `input_source_model_too_large`、`input_source_face_limit_alternative`。回滚须换回升级前的 Catalog：旧镜像见到这些字段会拒绝启动。

**升级说明：收回或附条件的加工请求先问（#1497、#1501）。** 没有数据库迁移。`part_answer` 再加可选的 `withdraw_words`、`condition_words`、`hold_leads`、`waive_words`，v1.10.6 另加 `price_*`、`agree_`、`tell_`、`called_step_words` 与 `processing.merge_whole`（#1500）；自定义 Catalog 不改照常启动，但词表里的繁体字须改成简体；要启用就照抄。回滚同上。

**停服前核对：等待确认的步骤与在途任务（#1358）。** 每次更换 Catalog revision 都适用。升级前冻结、还没提交的步骤，新版会拒绝提交，不会扣费。加工计划、重试与再次生成由用户再点一次，按现价重新准备：价格没变就按批准方式执行，价格变了先显示现价，用户再点才提交；对话里的批准卡不能再批准，要重新发起。在服务仍运行时，按上文「发布前核对清单」的只读方式查：

```sql
-- 1. 等待确认或还会自动提交下一步的加工计划
SELECT p.state, p.failure, json_extract(i.payload_json, '$.schema_version') AS catalog_revision, count(*)
FROM processing_plans p
LEFT JOIN json_each(p.steps_json) s ON json_extract(s.value, '$.failure') = 'plan_consent_required'
LEFT JOIN generation_prepared_inputs i ON i.id = json_extract(s.value, '$.prepared_input_id')
WHERE p.state IN ('PENDING', 'RUNNING') OR (p.state = 'PAUSED' AND p.failure = 'plan_consent_required')
GROUP BY 1, 2, 3;
-- 2. 待批准或批准后还没建任务的步骤：批准卡、重试、再次生成
SELECT CASE WHEN g.idempotency_key LIKE 'retry-%' THEN 'retry'
            WHEN g.idempotency_key LIKE 'reroll:%' THEN 'reroll' ELSE 'card' END AS kind,
       g.status, json_extract(p.payload_json, '$.schema_version') AS catalog_revision, count(*)
FROM execution_grants g JOIN generation_prepared_inputs p ON p.id = g.prepared_input_id
WHERE g.status IN ('pending', 'approved', 'claimed') GROUP BY 1, 2, 3;
-- 3. 还没结束的任务：已有上游任务号的，失败后也可能自动重提，或再提交格式转换；
--    SUCCEEDED 的行是已成功、还在补用户所选格式的任务，同样会提交付费转换
SELECT t.state, count(*) FROM generation_tasks t
WHERE (t.state NOT IN ('SUCCEEDED', 'FAILED', 'CANCELED') OR (t.state = 'SUCCEEDED' AND EXISTS (
  SELECT 1 FROM json_each(t.resource_state_json) r WHERE json_extract(r.value, '$.state') = 'pending')))
  AND NOT EXISTS (SELECT 1 FROM generation_task_tombstones d WHERE d.task_id = t.id)
GROUP BY 1;
-- 4. 还没处理完的自动补齐：下一轮扫描可能新建付费转换计划
SELECT state, count(*) FROM model_delivery_auto_completions WHERE state <> 'done' GROUP BY 1;
-- 5. 还没结束的对话轮次：重启后接着跑，可能自动提交付费步骤
SELECT state, count(*) FROM go_chat_turns WHERE state NOT IN ('done', 'error') GROUP BY 1;
```

- **可以停服**：第 1 条没有 `PENDING`、`RUNNING` 的行，第 3、4、5 条没有行；第 1、2 条没有 `catalog_revision` 等于当前运行版本的行。更早 revision 的行是以前升级留下的，本来就不能再批准，只记录。
- **有行就先处理**：等计划、任务和对话轮次跑完；等待确认、待批准的由用户本人批准或拒绝，运维不代为决定。第 3 条的 `SUCCEEDED` 行和第 4 条的行，到 Catalog 声明的期限会自动收尾。任务成功后要等下一轮扫描（默认 5 分钟）才有自动补齐记录，所以第 3 条变空后隔一轮再把五条都查一遍；自定义 Catalog 关闭了自动补齐的，第 4 条不用查。第 3、4、5 条不为空时停服，之后一旦回滚可能重复提交（见下）。
- **处理后仍在的，只记录，不拦停服**：用户不想继续的加工计划（没有取消入口，拒绝后仍是等待确认）；批准后提交没有成功、一直停在 `approved` 的授权；第 3 条已空、隔一轮扫描仍停在 `PENDING` 或 `RUNNING` 的计划（来源或步骤的任务已被删除，不会再推进）。升级后用户点继续、重试或再次生成时，系统先确认旧步骤从未提交，再按现价重新准备；确认不了的不提交，也不扣费。

**从 v1.10.3 回滚到 v1.10.2。** 迁移相同，可以保留数据，自定义 Catalog 一起换回；没有实际演练过。旧版没有 Meshy Nano Banana 3：用它做的图仍能查看，保存的选择要重新选（#1471）。旧版没有 H3.5：用它做的模型仍能查看，但会话里保存的 H3.5 选择、没提交的 H3.5 步骤不可用，也不能接 Tripo 加工。

**从 v1.10.2 回滚到 v1.10.0。** 两版的数据库迁移相同，**可以保留数据回滚，不要恢复升级前的备份**：恢复会丢掉升级后新建、可能已经付费的任务记录。

- **自定义 Catalog 要一起换回**升级前的那份：旧镜像严格解码，不认识新字段就拒绝启动；用默认 Catalog 的不用换。
- **升级后点过重试或「再来一个」的**，在旧版里再点会显示「重试已被拒绝；如仍需要，请在对话里重新发起」，即使那次已经做成。先看任务列表里有没有已完成的结果，没有再重新发起，否则会再付一次费。
- **升级后重新准备、还没提交的加工步骤**在旧版里点「继续」会停在「提交结果不明」，不提交也不扣费，但加工面板随后不能为这个模型新建计划；不要点继续，直接新建计划。再升级回来后可以继续。
- **升级后停在新价、还没重新准备的加工步骤**，在旧版里点「继续」会按旧版 Catalog 的价格重新准备，确认后正常提交一次。
- **三视图组里的透视图**不要在旧版里开始或重试：旧版会照常提交并计费，但只带正面一张参考图。
- **回滚前先手动暂停这类清单**：状态是运行中、有已取消的任务、又停在批准卡上。不暂停，旧版会接着做下一项并付费。
- **没刷新的页面**点「确认」「拒绝」清单会得到 400（旧接口不认识版本号），刷新后恢复。

**从 v1.10.0 回滚到 v1.9.17 或更早（#1357）。** 迁移 0122 之后，旧镜像发现数据库版本更高就拒绝打开，所以**不能保留数据回滚**。唯一做法是按 §7 恢复升级前的全量备份，同时换回升级前的自定义 Catalog（旧镜像严格解码，不认识新字段就拒绝启动；用默认 Catalog 的不用换）。上文更早各段写的保留数据回滚，只适用于两个镜像迁移版本相同的情形。

- **会丢什么**：升级后新建的任务、会话、资产与批准记录都不在备份里。已经付费的上游作业照常存在，平台里没有记录，只能凭上游任务号去供应商面板找。
- **会重复提交什么**：备份时还没结束的任务和对话轮次、还在补格式的任务、没处理完的自动补齐，新版可能已经提交、自动重提或做了格式转换并扣费；恢复后旧版不知道，可能再提交一次。所以停服前第 3、4、5 条查询要为空。
- **回滚前先导出上游任务号**，把 `<升级时刻>` 换成 UTC 时间（如 `2026-01-31T08:00:00`），结果存到仓库外：

```sql
SELECT a.task_id, t.owner_id, a.started_at, a.state, a.upstream_provider_id, a.upstream_job_id
FROM generation_attempts a JOIN generation_tasks t ON t.id = a.task_id
WHERE a.updated_at >= '<升级时刻>' ORDER BY a.started_at; -- 含升级前开始、升级后才提交的
-- 任务内部的子作业（如 Tripo 格式转换）
SELECT a.task_id, a.upstream_provider_id, j.value AS child_job_id
FROM generation_attempts a, json_tree(CASE WHEN json_valid(a.opaque_json) THEN a.opaque_json END) j
WHERE j.key = 'remote_id' AND a.updated_at >= '<升级时刻>';
```

- `upstream_job_id` 为空的行是没提交或结果不明，按时间去供应商面板核对。服务已停、只读方式打不开库时，先确认库文件旁没有 `-wal` 文件，再用 `file:<库文件>?immutable=1` 打开。
- 备份已被 `finish` 删除时不能回滚，只能前滚修复。

## 7. 冒烟失败后的手工回滚

自动回滚只覆盖发布脚本内的失败。冒烟失败且已有前一版本时（首次 bootstrap 版本没有前一版本，只能停止服务并保留现场）：

`prod` 经 `activate` 发布时（#733），手工回滚只能在 `finish` 之前做：`finish` 删除 `backups/release-<T>` 与 `backups/config-previous/` 后不再有发布前的全量快照，只能前滚（修复后重新走 `dev-test` → prepare → activate）。回滚时 `app/` 已是新源码、`app.prev-<时间>` 是旧源码，下面的 Compose 命令照旧用 `app/` 的 Compose 文件（与普通发布回滚相同）。回滚后 T 已在成功清单里，`discard` 会拒绝它（提示回 `dev-test` 出新 tag）；预准备记录在下一次 `prepare` 一开始被删除，`backups/release-<T>` 由下一次发布的备份保留清理。手工回滚时，若新镜像运行 UID 与旧镜像不同，还要把 `production/logs` 的属主改回旧镜像的运行用户（自动回滚路径会做，手工路径不会）。

**手工回滚之后又有一次 activate 失败（#741）。** 序列：T 成功后手工回滚到前一版 P（成功清单末行仍是 T）→ prepare U → activate U 失败并自动回滚到 P → `discard prod` 被拒（`running release does not match the success manifest`），带 `--i-have-recovered` 也一样：`discard` 与备份保留都先要求运行版本等于清单末行，这条检查不放宽。处置路径（不改脚本行为）：
1. 不手工删 `backups/release-U`，也不改成功清单；确认 P 在运行且健康，U 的失败报告与快照原样留着。
2. 回 `dev-test` 出新 tag U′（同一 tag 因 `backups/release-U` 已存在，activate 会拒绝），按正常流程 prepare、activate、验收、finish。U′ 的成功清单写入后运行版本与末行重新一致。
3. 此后 `backups/release-U`：失败报告显示前一版已健康恢复的，由下一次发布的备份保留回收，或直接 `discard prod --tag U --revision <U 的 SHA>`；回滚没有健康结束的（上面四个阶段），备份保留不会动它，人工确认数据后 `discard prod --tag U --revision <U 的 SHA> --i-have-recovered`。
这条路径只有离线推理，没有真机演练。`discard` 在预准备记录已被后一次 prepare 作废时，把失败报告的起点回退到该快照 `scope` 文件的修改时间（它在这次 activate 开始时写入），早于该时间的报告不算本次；这一取舍已接受（#741 第 3 点），不另存起点文件，离线用例见 `scripts/smoke/test-release-prepare.sh`（`discard-scope-fallback`）。

**手工恢复必须在发布锁内执行。** 同一发布根的发布备份/恢复、备份清理与手工恢复共用 `<root>/.release.lock`；`release-server-steps.sh` 在构建或改动数据前获取，`retain-release-backups.py` 校验并继承同一描述符。手工恢复若不加锁，可能和清理或另一次发布并发移动同一目录。用 `release-lock.py run` 把整个“校验 → 停止 → 移动/解包 → 启动”序列放在一个锁会话中。锁通过 `RELEASE_LOCK_FD`/`RELEASE_LOCK_ROOT` 继承：在锁会话内再调用 `release-lock.py run` 会复用同一描述符，不会重复加锁或死锁。继承描述符先通过根、常规文件、owner 和路径身份检查，再直接 `flock LOCK_EX|LOCK_NB`：共享同一 open file description 时复用已持有锁；独立描述符在锁空闲时先取得锁再执行操作，遇到其他进程持锁则报 busy。借用方不得解锁继承描述符，由最外层持有者在结束时释放。没有 `/proc` 锁表回退或环境变量绕过；helper 缺失或身份不符即失败关闭。

```bash
ssh <ssh>
cd <root>
tail -2 releases/manifest.txt     # 末行为失败版本 T，上一行为回滚目标 P 及其 SHA
python3 app/scripts/release-lock.py run --root "$PWD" -- bash -s <<'RECOVERY'
set -euo pipefail
T=<失败版本标签>
P=<回滚目标标签>
P_SHA=<回滚目标完整SHA>
C="docker compose --env-file production/runtime.env --env-file production/compose.env -p <compose_project> -f app/docker-compose.go-production.yml -f <extra_compose_file>"
scope_file="backups/release-$T/scope"
if [ -e "$scope_file" ] || [ -L "$scope_file" ]; then
  [ -f "$scope_file" ] && [ ! -L "$scope_file" ] ||
    { echo "invalid backup scope file: $scope_file" >&2; exit 1; }
  scope=$(cat "$scope_file") ||
    { echo "cannot read backup scope: $scope_file" >&2; exit 1; }
  case "$scope" in
    database) archives=(data.tar) ;;
    full) archives=(data.tar storage-go.tar web-data.tar) ;;
    *) echo "unknown or malformed backup scope: $scope" >&2; exit 1 ;;
  esac
else
  # A legacy snapshot has no scope file; only a complete set is a restore point.
  scope=""
  archives=(data.tar storage-go.tar web-data.tar)
fi
for archive in "${archives[@]}"; do
  path="backups/release-$T/$archive"
  [ -f "$path" ] && [ ! -L "$path" ] && [ -s "$path" ] ||
    { echo "backup archive missing, empty or not a regular file: $path" >&2; exit 1; }
  tar -tf "$path" >/dev/null ||
    { echo "backup archive is unreadable: $path" >&2; exit 1; }
done
$C stop art-ai-go
mkdir -p "backups/release-$T/failed"
mv production/data "backups/release-$T/failed/"
if [ "$scope" = database ]; then
  tar -C production -xf "backups/release-$T/data.tar"
else
  mv production/storage-go production/web-data "backups/release-$T/failed/"
  for d in data storage-go web-data; do tar -C production -xf "backups/release-$T/$d.tar"; done
fi
GO_IMAGE_TAG=$P GO_SOURCE_COMMIT=$P_SHA $C up -d --no-deps art-ai-go
curl -fsS <base_url>/readyz
RECOVERY
```

- `$PWD` 必须是规范化绝对发布根（进入 `<root>` 后即是）；脚本拒绝相对路径、`..` 或符号链接根。
- scope 先校验：文件存在时，以上 Bash 示例去除末尾换行后的值须为 `database` 或 `full`；未知、空、含额外非空行、符号链接或其他类型立即拒绝。自动清理 helper 另要求文件恰好为单行，不接受额外空行。文件缺失时是旧快照，只有 `data.tar`、`storage-go.tar`、`web-data.tar` 三个归档都存在、可读、非空且 `tar -tf` 通过才按 `full` 恢复。
- 每个必需归档在 `$C stop` 和任何 live 目录移动之前完成存在、普通文件、非空和 `tar -tf` 校验；任一失败立即退出，不动服务或数据。`database` 只要求并恢复 `data.tar`，保留候选写入的 `storage-go`/`web-data` 字节；`full`（或通过上述校验的旧快照）恢复全部三个目录。
- `backups/release-<T>/` 是发布 T 之前（P 运行时）的停机备份。不完整或失败的快照（零字节、缺失归档、`tar -tf` 失败）只具备清理资格，不具备恢复资格；不要用失败报告推断归档可恢复。
- 后给的 `--env-file` 覆盖先给的；没有 `extra_compose_file` 的环境去掉最后一个 `-f`。尚未写出 `compose.env` 的环境（例如本变更后首次发布前的 `dev-test`），先在本地用 `python3 scripts/release-env.py compose-env <环境>` 生成同样内容。

删除或清理备份前，helper 还会拒绝快照 `failed/`、`restore/` 等树内出现的任何挂载点（包括与父目录同设备的 bind mount），并拒绝无法读取或格式异常的挂载表；这防止递归删除经由挂载别名进入 live 目录。

`scope` 为 `database` 只把数据库恢复到 P；候选写入的 `storage-go`/`web-data` 字节保留，可能成为孤儿。不要把它们当作已恢复数据，也不要在持有该快照时运行离线 CAS/task 破坏性维护（见 [CAS 存储维护](storage-maintenance.md)）。回滚后在对应 Issue 记录原因、证据与 scope；如需要完整恢复，先停止写入并对 DB、CAS 与 web-data 做新的全量一致备份，再按评审方案处理。

## 8. 未定事项

未决：中转是否放行 `prod` 项目网络的固定来源地址（未放行前该环境的 Agent 对话请求被中转以来源 IP 拒绝）；`prod` 的 Meshy Webhook；去背景等跨主机依赖是否在 `prod` 主机另行部署；`dev-test` 验收通过后是否自动晋级。

## 9. dev-test 栈概况

- 入口：dev-test 的 `base_url`（`python3 scripts/release-env.py show dev-test`；地址只在未纳入 Git 的
  `deploy/local/environments.json`）
- Compose 项目：环境文件 `dev-test` 条目的 `compose_project`
- 运行入口：`cmd/art-ai`
- Product Schema 真源：`internal/catalog/default_catalog.json`
- 数据库：`production/data/art-ai.db`
- CAS：`production/storage-go`

该 Compose 项目只是测试主机上的生产同构项目，不代表 `prod` 已接管（Next → Go 迁移沿革见 [`history.md`](history.md)）。
这里的旧 Next 容器和旧数据目录停止、封存且不删除；dev-test 的普通发布
不得重跑 ETL，也不得改写 `production/migration-ready.txt`。

## 10. prod 迁移

目标生产运行时是纯 Go 单容器。`prod` 尚未迁移；正式停机迁移的唯一入口是
[production-migration-runbook.md](production-migration-runbook.md)。Go 运行机制和 dev-test
测试演练记录见 [README-go.md](../README-go.md)，发布与验收要求见 [dev_ops.md](../dev_ops.md) 和
[dev_test.md](../dev_test.md)。Agent 不直接访问 `prod` 服务器；现场第一步运行只读盘点脚本
`scripts/collect-production-migration-inventory.sh`。

## 11. 测试主机 CI（#97）

`dev-test` 主机上另有一个专用于门禁的 CI 目录和一次性容器，用法与规则见 [`dev_test.md`](../dev_test.md)「主机 CI」。这里只记运维事实，主机与路径只在本地环境文件里：

- **入口**：`python3 scripts/host-ci/run.py <sha|HEAD>`，目标主机取环境 `dev-test` 的 `ssh`；CI 目录取该条目的可选字段 `"host_ci": {"dir": "<绝对路径>"}`（模板见 `deploy/environments.example.json`），缺省 `/var/lib/plinth-ci`。它必须与同一主机上任何环境的 `root` 和 `protected_paths` 分开，`run.py` 会拒绝重叠；唯一例外是 `dev-test` 自己发布根下的 `<root>/ci`（只允许在项目目录内写入的主机用），发布步骤不触碰该目录，但它仍不得与 `protected_paths` 重叠。`release-env.py` 不读这个字段。
- **目录**：`<CI 目录>/.lock`（槽位 0）、`.lock-<k>`（槽位 k，仅在 `slots` > 1 时用到）、`.maint.lock`（构建与保留的短时维护锁）、`run/<run id>/`（本次 bundle 与工作目录，结束即删）、`results/<run id>/`（结果 JSON、容器日志、重试证据，保留最近 10 次）。
- **对象**：容器带标签 `plinth.host-ci=1`、`plinth.host-ci.run=<run id>`、`plinth.host-ci.slot=<k>`，名称 `plinth-ci-<run id>-aN`；镜像名 `plinth-ci:<12 位 hash>`，保留最新 2 个。与 Plinth 栈和同机其他业务的 Compose 项目、容器、卷、镜像互不相干；它们不在这套清理的范围内。
- **开跑条件**：`MemAvailable` ≥ 11 GiB（容器上限 10 GiB 加 1 GiB 余量，可配置）加上其他正在运行的 host-ci 容器还可能占用的余量，CI 目录与 Docker 根目录所在磁盘各 ≥ 10 GiB 空闲。同机其他业务忙时可能不满足，此时工具以退出码 70 停下，不会强行启动；这不是故障，等资源恢复后重跑。运行期间宿主 `MemAvailable` 若跌破 2 GiB 下限，工具会杀掉自己的容器并以退出码 70、状态 `host_memory_low` 结束（该保护用于避免共用主机出现主机级 OOM，见 `docs/history.md`）。并行槽位默认 1，`slots` 调大（最多 4）是显式选择，只应在已记录的 `memory_peak_bytes` 和主机剩余内存足以同时容纳多个运行时才这样做。
- **手工排障**：只读查看 `docker ps -a --filter label=plinth.host-ci=1` 与 `<CI 目录>/results/`。需要清理时只删带这个标签的容器和 `<CI 目录>/run/` 下的子目录；下一次运行持锁后也会自动清理遗留。不要用 `docker system prune`、`docker image prune` 或通配符删除。
- **工作流重放（#86）**：`python3 scripts/host-ci/run.py <sha> --workflows` 复用同一目录、同一套槽位锁与同一预检，用固定版本的 act（`<CI 目录>/tools/act-<版本>/act`，首次使用时下载并校验发布包摘要）和按摘要固定的运行器镜像 `catthehacker/ubuntu:act-24.04` 重放 `workflow_dispatch` 事件（`ci.yml` 唯一的触发，手动运行），作业容器同样带标签 `plinth.host-ci=1`、限 4 CPU / 10 GiB；`<CI 目录>/act-cache` 是 Action 缓存。这是本地模拟，不是 GitHub self-hosted runner，主机不接受平台事件。与门禁模式的差别：作业需要联网。两种运行结束后，本机用 `gh` 登录对被测 SHA 写 commit status `host-ci/gates` 与 `host-ci/workflows`（`--no-status` 可关）。排障时多出的只读检查：`docker ps -a --filter label=plinth.host-ci=1` 同样能看到 act 的作业容器；act 创建的 `act-` 前缀卷和网络在运行结束时按“本次新增”清理，不要用通配符手工删除。
- **定位**：fallback 链中的第二级（见 `dev_test.md` §2「CI/CD 流程总览」）：在一次性容器里跑发布门禁核对的完整门禁，同时是本地的干净复现环境；安全前提沿用 #79 的裁定，见 `dev_test.md`「主机 CI」的「安全前提」；镜像定义在 `Dockerfile.ci`，入口 `scripts/host-ci/entry.sh`，见 `dev_test.md`「主机 CI」。

## 内部运维资产（自部署不需要）

以下文件只服务于内网 `dev-test`/`prod` 栈和历史 Next→Go 迁移（#259），不在自部署路径里，
自部署者可以忽略：

- Compose：`docker-compose.go-production.yml`（`dev-test` 与 `prod`）、
  `docker-compose.go-candidate.yml`（历史候选栈）。
- 发布与验收：`scripts/release-*`、`scripts/retain-art-ai-images.py`、`scripts/smoke/`、
  `scripts/cutover-go-production.sh`、`scripts/finalize-go-production.sh`、
  `scripts/backup-go-production.sh`、`scripts/deploy-go-candidate.sh` 与相应
  `scripts/test-*` 脚本、`dev_ops.md`。
- 历史迁移与有界维护：`cmd/art-ai-etl`、`internal/etl`、`cmd/recover-existing-assets`、`cmd/complete-conversion-delivery`、
  `scripts/run-go-etl-container.sh`、`scripts/map-go-production-env.sh`、
  `scripts/collect-production-migration-inventory.sh`、
  `scripts/generate-production-migration-artifacts.py`、
  `scripts/local-migration-rollback-drill.sh`、`scripts/verify-cutover-source.py`。
  这些迁移与维护命令只打进内部镜像目标 `runtime-with-migration-tools`；
  `Dockerfile.go-runtime` 的默认目标 `runtime`（自部署所用）不构建、不包含它们。
  服务内保留的 legacy 兼容读取（旧生成图、旧资产代理）在自部署中没有挂载目录，
  不影响运行，1.0 之后单独删除。

这些文件暂留原路径：内网发布与回滚脚本按固定路径读取它们（正式栈回滚会从旧版本
代码快照里按原路径找 Compose 文件），移动需要同时改造回滚逻辑，另行处理。

## 发布公开快照（#261）

公开仓库 `LeXwDeX/Plinth` 起始于一个不带内部开发历史的单根快照提交（见 [`history.md`](history.md)「编号对照」）；它是唯一仓库，提交直接在其上进行，日常开发不生成快照。下面的步骤只在需要从内部存档重建公开起点时使用；快照工具只在本地生成，不推送，替换公开仓库已有内容或强推前须由用户当场确认。日常开发中，同一扫描以 `dev_test.md` §2「public tree」门禁在每次推送前运行。

1. 选定源 revision：已合入 `main`、通过 `dev_test.md` §2 门禁和开源 1.0 验收（#260）的精确 SHA。
2. 先检查：`scripts/check-public-tree.sh <SHA>`（日常开发中同一扫描以 `dev_test.md` §2 第 9 项门禁「public tree」在 pre-push 与 CI 里对工作树运行）。它用 `git archive` 取出该 revision 的已跟踪文件，扣除 `scripts/public-snapshot.exclude` 列出的路径后逐个扫描（文本与二进制都扫）：私有网段前缀、内部主机与域名、服务器路径、本机临时路径、内部 Compose 项目名前缀、组织名称、本机用户目录（公开 CI runner 的家目录除外）、私钥头，以及 GitLab、OpenAI 式、GitHub、Meshy、Tripo 的凭据前缀（只匹配凭据长度，测试里的短假值不算，#334）；本机存在 `deploy/local/environments.json` 时，其中每个主机、地址、根目录、布局路径、Compose 项目与镜像源主机也作为字面量加入；还可以用 `--pattern`、`--patterns-file` 或未纳入 Git 的 `deploy/local/public-snapshot-patterns.txt`（每行一个正则，`#` 开头为注释）补充不想提交的私有词。有任一命中即以非零退出并列出 `文件:行`。
3. 生成：`python3 scripts/make-public-snapshot.py make --rev <SHA> --version v1.0.0 --out <仓库外的新目录> [--tag]`。工具在同级临时目录导出、排除、扫描，扫描失败时不留下任何目录；通过后 `git init -b main`，以本机 `git config user.name/user.email` 为作者和提交者生成唯一提交（提交信息写版本和源 SHA），`--tag`（可选，仅供后续版本；首次发布不创建 tag/Release）时在本地打同名附注 tag。新仓库没有 remote。
4. 在快照目录里按 README 构建（`go build ./...`、`pnpm install --frozen-lockfile` 与 `pnpm build`）并复查 `python3 scripts/make-public-snapshot.py check --tree <快照目录>`，再进入人工确认的发布步骤。

`dev_ops.md`、内部 Compose 文件和发布/冒烟脚本都在仓库里，因此它们必须保持干净：环境细节只在本地环境文件；构建与 CI 都只用公共 npm `registry.npmjs.org`（#257，不再有内网镜像覆盖）。仓库里的守门测试与扫描器本身用拼接或字符类书写被拒绝的标识，不含明文，因此扫描不设白名单。截图等二进制文件也按字节扫描。

**升级与回滚说明：Tripo 加工结果超过 150 MB（#1467）。** 没有数据库迁移，Catalog revision `2027-01-01.1467.1`。

- 自定义 `CATALOG_FILE` 不改照常启动，换贴图与绑骨即时生效；缺少提示文案时界面不显示原因，照抄 `task.notice.formats_source_oversize`、`task.notice.formats_source_oversize_named` 及英文。几何步骤要生效，还须把七个 `tripo/geometry/*` 的 GLB 输出上限改为 1073741824。
- 升级前已提交的任务：换贴图、绑骨在升级后完成时按新规则交付；几何步骤的冻结上限仍是 150 MB，超限仍会失败。升级前已经失败的不会恢复。
- 回滚到 v1.10.3：已成功的任务与文件不受影响，但旧版不显示提示，并可能把缺失格式当成可付费转换；来源超过上限，转换很可能失败，勿转。正在保存超限结果的任务会失败且可能已扣费，回滚前先等它们结束。

**回滚说明：结束过的格式转换（v1.10.4）。** 无新增迁移，可直接回滚到 v1.10.3。手动结束过的单步转换，该格式在旧版不能再转，升级后恢复；多步计划若以 `plan_ended_unverified` 结束在转换步骤，旧版可能自动重复付费，有则勿回滚。
