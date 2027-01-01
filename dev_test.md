# 测试验收文档

## 1. 文档定位
- 本文档用于统一管理 Plinth 的发布前测试要求、部署后端到端验收流程与分项验收标准；
- `AGENTS.md` 负责定义顶层要求与架构约束；
- 本文档负责定义“怎么测、测什么、通过口径是什么”。

## 2. 发布前自动化门禁

**产品平台**：本项目仅面向 PC。新增工作区 UI 验收覆盖 Chromium/WebKit 的桌面视口，默认使用 1366×768、1440×900、1920×1080，并检查鼠标、键盘及缩小的 PC 浏览器窗口。历史移动验收记录保留，不作为新功能的目标设备矩阵。浏览器全新上下文、禁用缓存和同源资源检查继续必做。
- 内部环境按名称区分（具体主机、端口与目录只在本地 `deploy/local/environments.json`）：`dev-test` 为多业务共用主机上的测试栈；`prod` 为独立主机上的生产环境，只晋级 `dev-test` 已完成 L0/L1/L1 Agent 及相关验收的精确 `main` revision。`legacy-formal` 已下线，不是可部署环境（存档 #74）。
- 部署按环境名进行，入口 `docs/deployment.md`（目标在本地 `deploy/local/environments.json`）。`prod`（#270）只经 `scripts/release-env.py prepare prod --release-version <名称> --acceptance-note <noteID>` 与确认后的 `activate prod`（#733）接收已在 `dev-test` 发布成功且 L0、L1、L1 Agent 与相关验收全部 PASS 的精确 `main` revision；晋级后用 `release-env.py smoke prod -- <冒烟脚本>` 跑 L0、L1、L1 Agent 并核对容器 OCI revision。真实付费生成须当次取得用户同意（`AGENTS.md`「验收要求」）。
- LLM、OpenAI/Gemini 生图与对话的测试接线以 `production/runtime.env`
  的 `LLM_BASE_URL`、`OPENAI_BASE_URL` 为准；均指向 llms 正式服务器
  网关的 `/v1`（地址在 dev-test 运行环境文件 `LLM_BASE_URL`），不使用同机代理测试端口或历史 llms-proxy 端口。
  链路是「测试客户端 → `dev-test` Plinth 测试栈 → llms 正式服务器」，后者
  不限制客户端与模型；测试栈默认连接 `LLM_MODEL=qwen3.8-flash`（带版本号的模型名，不是无版本别名，网关换代时须手动改配置；2026-11-30 起，`prod` 相同；此前的别名 `qwen-max` 已被网关下线，Agent 不发送音频或视频）；第二连接 `LLM_CONNECTIONS=GPT`、`GPT_MODEL=gpt-astra`（无版本别名，网关自 2026-11-19 起解析为 gpt-6.2-astra，此前记为 gpt-6-astra；思考档位 low/medium/high/xhigh/max，默认 high；网关上它在 chat/completions 不能带函数工具，所以走 Responses 协议，Agent 回合可用，见下）。别名让上游网关升级版本时下游配置无需改动（#64）。请求走 OpenAI 兼容 `chat/completions`，profile 声明 `wire_api: responses` 的模型（`gpt-astra`）走 `responses`。思考参数按 Product Schema `chat.agent.thinking.model_profiles` 的模型前缀发送，`qwen3.8-flash` 命中 `qwen3.8` profile（`enable_thinking=true`，`reasoning_effort` low/medium/xhigh 三档，默认 `xhigh`；未声明上下文窗口，自动压缩按消息条数阈值触发），`gpt-astra` 命中同名 profile（`reasoning_effort` low/medium/high/xhigh/max 五档，默认 `high`；另声明 `omit_temperature` 与 `wire_api: responses`，#401）；其他中国大陆模型仍用官方最高档。
  测试凭据仅从该测试栈已授权的运行环境读取，不用于 `prod`；
- 真实大模型流量测试从测试栈 `production/runtime.env` 读取接线；`prod`
  凭据不在测试脚本、日志或报告中写出。模型列表 200 只能证明鉴权和
  目录可达；生成验收还须核对
  `Task` 状态、READY 资产、实际图片内容、刷新后的历史版本；
- `prod` 的来源验收必须先在 `dev-test` 完成 L0/L1/L1 Agent 与相关检查，再以完整 revision/image tag 写入 #2 的 Issue comment；晋级报告的四项检查 `L0`、`L1`、`L1_agent`、`related` 必须各为 pass、`failed=0`、`passed>0`、没有 skip/soft-fail 且附本仓 Issue comment 的完整 URL；部署状态仍以 Issue 读回为准，源码或本机 fixture 不能充当线上验收。原 `legacy-formal` 的无 Key 冒烟（`smoke-l1-formal-keyless.py`）随该栈下线删除（存档 #74）。
- 本系统依赖的背景去除服务与 `dev-test` 同机（接线地址见 dev-test 运行环境文件 `MATTING_*`，项目目录只记在本地环境资料中，不写入仓库）；若该服务异常，先检查现有容器状态、项目配置与 `/health`，再按实际故障修复并验证；

### CI/CD 流程总览（#957）

这是 CI/CD 全流程的唯一入口；`docs/deployment.md`、`docs/release-gate.md`、`docs/git-delivery.md`、`docs/architecture.md`、`CONTRIBUTING.md`、`AGENTS.md`、`docs/dev-acceptance-rules.md`、`dev_ops.md`、`docs/acceptance-1.0.md`、`ci.yml` 注释与回归表只指向本节，不各自复述，冲突以本节为准。

| 阶段 | 做什么 | 谁触发 | 跑几次 | 结果证据放哪 | 细则 |
|---|---|---|---|---|---|
| ①开发中 | 只做小测试：受影响的 `go test`、`vitest`、`tsc` 与 fake 场景，不跑 CI，不 push 中间步骤 | 开发者或 coder 自己 | 随改随跑 | 不留；PR 说明里写本地检查 | 「交付硬门禁」「开发期窄测试」 |
| ②任务收尾 | 对最终 diff 补齐受影响的小测试与静态检查，不跑 `scripts/verify-local.py` 全套；reviewer 对 Issue 分支做 code-review 与修复，**不触发 CI**；通过后把 Issue 分支直接并入版本分支，不开 PR（P0 见「P0 例外」） | 任务执行者；reviewer | 全套零次，CI 零次，PR 零个 | 该 Issue 评论里的检查记录与评审结论 | 「开发期窄测试」「交付硬门禁」 |
| ③dev-test 验收 | 本版改动全部并入后，先重新生成 wire 覆盖表与登记表，逐条跑 `ci.yml` 命令的本机等价检查（含 `-race` 全量），同时做整体 code-review（high）与 `@codex review`；修完再用 `release-env.py release dev-test --branch release/vX.Y.Z` 发布，跑 L0/L1/L1 Agent、升级演练（R-705-10）与相关验收 | Agent；reviewer | 按需；CI 零次 | 冒烟机器报告、#2 评论 | `docs/deployment.md` 阶段 3、本文 §3 |
| ④发布候选冻结 | ③全部通过才冻结候选，**CI 排在最后，不与验收并行**；reviewer 发布轮核对此后没有未审改动，再触发一次 CI，按下面的 fallback 链取得结果；成功后只允许不改运行产物的回填，默认沿用这次结果（由 reviewer 判断并留痕；发布轮结束后的回填以发布门禁 Agent 写明的依据为留痕） | 只有 reviewer | 每个版本一次成功，见「每版本一次」 | `host-ci/gates` 提交状态或 `ci.yml` 的运行记录；回填到发布跟踪 Issue 与回归表 | 「主机 CI」的「reviewer 发布轮」「同一棵树只过一次」 |
| ⑤合并版本 PR | 版本 PR 用合并提交（不 squash）合并到 `main`，不要求 CI 或任何状态检查；CodeQL 是 GitHub 默认设置下的自动安全扫描（每个 PR head 与 `main` 上每个提交各一次），自动运行、不由本流程触发，不改变这里的 CI 次数；它的结果对发布有什么影响由 reviewer 判断并留痕，不改扫描配置 | 维护者；Codex 审核见 `docs/deployment.md` | 每个版本一个 PR；CI 零次 | 版本 PR | `docs/deployment.md`「Codex 审核」 |
| ⑥发布门禁 | 合并后以 `main` 精确 revision 带版本名再发布一次 `dev-test`，供晋级用；`release-gate` 核对：认 fallback 链上任一路径的成功证据（同 SHA、同树，或祖先且此后无运行产物变化），回执写明路径与依据 | 主会话派发 | 每次发布一次 | 回执贴到 #2 | `docs/release-gate.md` ①、⑥ |
| ⑦prod 预准备与激活 | `release-env.py prepare prod`，经用户确认后 `activate prod`，验收与门禁通过才打 tag | 主会话与用户确认 | 一次 | 预准备记录、确认卡、#2 | `docs/deployment.md` 阶段 4、5 |

**每版本一个 PR（#1423）**：

- 版本开工时从 `main` 建版本分支 `release/vX.Y.Z` 并开一个草稿 PR，这是本版唯一的 PR；各 Issue 用自己的分支和工作树，过 reviewer 后以合并提交并入版本分支并推送，不各自开 PR。
- 回归表、文档与台账的更新一律进版本 PR；上线后才能写的回填（`prod` 晋级后回归等）先写在 #2，再随下一版的版本 PR 进仓库，不为回填单开 PR。
- 外部贡献者的 PR 改以版本分支为目标合入，不算本版的 PR；`main` 只接收版本 PR 与 P0 PR。版本分支在冻结前并入最新的 `main`，使合并后的树与候选相同。

**每版本一次（#1423）**：一个版本以一次成功的全量 CI 为准，成功后候选冻结。

- 失败时先读完全部失败项，在版本分支上修完并用小测试验证，再由 reviewer 重跑；不修一项跑一次。
- 成功后不再改运行产物，非 P0 的改动一律进下一版。发现不修就不能发布的问题时停下来报告，由用户决定修后再跑一次还是改期。

**触发规则**：CI（自建 runner 上的 Actions 与主机 CI 一样）只在 code-review 之后触发，且只能由 reviewer 触发；主对话、coder、开发过程、push、PR、合并都不触发，也没有开发期手动运行 `run.py` 做诊断的做法（诊断用本机窄测试）；整个版本发布前最佳情况下只触发一次（见「每版本一次」），P0 改动例外（见下）。`ci.yml` 的状态是已启用（API 读回 `active`），只是 `on:` 里没有自动事件，不是停用；PR 与 push 不触发它（#876）。

**P0 例外（#1386）**：P0 改动可以不等版本发布，单独开一个 PR、单独触发一次 CI；只放开时机与这一个 PR，其余规则不变。

- **判定**，满足任一：`prod` 不可用，或登录、对话、生成、产物交付等核心流程大面积失败且没有绕过办法；数据丢失或损坏、跨用户越权、凭据泄露；重复扣费或错误扣费。用户可直接认定；Agent 判定时在该 Issue 写明命中哪一条，拿不准按非 P0；未公开的安全漏洞（如越权、凭据泄露）不写进公开 Issue 或 PR，依据记在私密安全公告草稿（`SECURITY.md`）。
- **做法**：从 `main` 建 `hotfix/<名称>` 分支，直接向 `main` 开 PR，合并后把 `main` 并回进行中的版本分支；先跑小测试并过 code-review，再由 reviewer 对修复的最终提交按 fallback 链触发一次；同一棵树不重跑，之后的发布候选与它同树时直接沿用。CI 仍不是 PR 合并条件。

**fallback 链**：取得 CI 结果按顺序降级，每一级只在上一级不可用时才用，同一候选（同一棵树）只走链上一条并得到一次 success，不并行跑两条：

1. 自建 runner 上的 Actions `ci.yml`（首选）> dev-test 主机 CI（`scripts/host-ci/run.py`，提交状态 `host-ci/gates`，自建 runner 不可用时用）> GitHub 托管 runner 上的 Actions `ci.yml`（`runner=github-hosted`，前两级都不可用时的最后兜底）。
2. 先探测，再降级：reviewer 触发前先只读探测自建 runner 是否在线，如 `gh api repos/{owner}/{repo}/actions/runners --jq '.runners[] | select(any(.labels[]; .name=="azure-f16")) | {status, busy}'`（需要仓库管理权限；读不到按不可用处理）。`status` 为 `online` 才走第一级，否则降级到下一级。每一级降级都要在发布跟踪 Issue 的回填里写明原因（探测结果、报错或排队超时）。因排队超时从自建 runner 降级时，先 `gh run cancel <run-id>` 取消仍在排队的那次 `ci.yml` 运行：同一 ref 的手动运行共用一个并发分组且不取消进行中的运行，不取消的话后一次（托管 runner 上的）运行会一直等它结束。
3. 触发前先查另两条路径是否已有成功：`gh api "repos/{owner}/{repo}/commits/<SHA>/statuses" --jq '[.[]|select(.context=="host-ci/gates")][0]'` 与 `gh api "repos/{owner}/{repo}/actions/workflows/ci.yml/runs?head_sha=<SHA>&event=workflow_dispatch" --jq '.workflow_runs[]|{status,conclusion,html_url}'`；`run.py` 开跑前只预检 `host-ci/gates`（见「同一棵树只过一次」），不读 `ci.yml` 的运行，所以这一步由 reviewer 在触发前做。
4. 触发方式：Actions 用 `gh workflow run ci.yml --ref <分支或标签> -f runner=self-hosted`（默认）或 `-f runner=github-hosted`；版本候选用 `--ref release/vX.Y.Z`，运行其他精确 revision 的做法见「自建 runner」第 2 条；主机 CI 用 `python3 scripts/host-ci/run.py <完整 SHA>`。三条路径覆盖的测试相同（见「自动化门禁项」），Actions 的结果只称 Actions 的结果，主机 CI 的结果只称主机 CI 的结果，发布门禁认链上任一路径。

**除 P0 外没有固定例外**：本流程不设写死的例外清单。「默认沿用、不重跑」是常态：纯文档的提交走纯文档轻量通道、不跑完整门禁（见「主机 CI」）；同 SHA 或同一棵树已有成功结果就沿用（目标自身已有失败状态时不被同树的成功覆盖，纯文档轻量通道的成功只对纯文档目标沿用，见「同一棵树只过一次」）；候选之后只改非运行产物的提交沿用候选的结果。这些情形是否适用，以及自建 runner 不可用（上面 fallback 链第 2 条的探测是判断的输入）、自动安全扫描等其他例外情形，都不写成固定条款，例外由 reviewer 判断并留痕：reviewer 在每次触发前后判断，把依据（路径、SHA 或 tree、改动文件范围）写进发布跟踪 Issue 的回填；发布轮结束后的回填提交（reviewer 不再参与）是否沿用，以发布门禁 Agent 在结论里写明的依据（祖先或同树，`docs/release-gate.md` ⑥ 第 6 条）为留痕。判断偏置是减少重复 CI、整个版本尽量只过一次，拿不准按沿用、不重跑处理；唯一的反向情形是怀疑某份文档会影响测试时，用 `--no-docs-fast-path` 改走完整门禁（见「主机 CI」的纯文档轻量通道），须在触发前决定，这样只换通道、不增加次数（同一 SHA 已有轻量通道 success 后再改走完整门禁，`run.py` 不沿用那次 success，会多跑一次）；除 P0 例外外，判断只能让 CI 次数不变或更少，不构成多触发一次的理由（CI 失败或用户决定修后再跑的情形见「每版本一次」）。结果沿用的口径（运行产物范围）以 `scripts/release-gate.py` 的 `runtime_files` 为准，本节不改它。

**Issue 与 PR 不干涉 CI**：Issue 与 PR 不写触发 CI 的步骤，也不把「CI 通过」「跑过 CI」当作 Issue 验收项或 PR 合并条件；CI 的触发、次数、路径与证据只归口在本节和发布流程（reviewer 发布轮），Issue 与 PR 只在发布候选回填证据时（发布跟踪 Issue、回归表）引用结果。历史 Issue 里与此不一致的旧措辞以本节为准。

### 自动化门禁项
每项后面的「」是门禁名（本地入口、CI 作业与主机 CI 日志里的名字），（）是执行位置：**本地** 指 `scripts/verify-local.py` 的默认运行（装上本地门禁钩子后 pre-push 即此，见「交付硬门禁」），**CI** 指 GitHub Actions `.github/workflows/ci.yml`（只手动触发，见「CI：GitHub Actions」）。主机 CI（见「主机 CI」）在干净容器里跑 `--race --force`，即本地各项加上仅 CI 的 race 项；**仅 Actions** 的项已含在第 6 项里，本地与主机 CI 不另跑。链上各路径覆盖的测试相同；谁触发、几次、走哪一级见「CI/CD 流程总览」。

1. **前端 Hook 规则 lint**「frontend lint」（本地 + CI）：`pnpm lint` 必须零 error（ESLint flat config `eslint.config.mjs` 只把 `react-hooks/rules-of-hooks` 设为 error，拦住 #387 那类条件 hook；`react-hooks/exhaustive-deps` 只是 warning，不参与退出码）；
2. **TypeScript 类型检查**「frontend typecheck」（本地 + CI）：`pnpm exec tsc --noEmit` 必须零错误；
3. **单元测试**「frontend test」（本地 + CI）：`pnpm test` 必须通过；
4. **生产构建**「frontend build」（本地 + CI）：`pnpm build` 必须成功，且 `node scripts/check-build-external-links.mjs` 通过（构建产物 `build/go-web/assets` 不得含 gstatic/jsdelivr/unpkg/googleapis/字体 CDN 外链；下游内网零互联网。@google/model-viewer 的 CDN 默认值由 `vite.go-web.config.mjs` 在构建时替换为同源路径）；
5. **Go 静态检查**「go vet」（本地 + CI）：`go vet ./...` 必须零报告；
6. **Go 单元测试**「go test」（仅本地）：`go test -count=1 ./...` 必须通过；
7. **Go race 测试**「go test race」（仅 CI）：`CGO_ENABLED=1 go test -race -count=1 ./...` 必须通过（Go race detector 要求启用 cgo）；
8. **Go 构建**「go build」（本地 + CI）：`CGO_ENABLED=0 go build -trimpath ./cmd/art-ai` 必须成功；
9. **公开快照扫描**「public tree」（本地 + CI）：`bash scripts/check-public-tree.sh` 必须通过（#261：已跟踪文件不得含内网地址、内部域名、服务器路径、本机临时路径、内部 Compose 项目名或组织名称；#334 起还拒绝本机用户目录、私钥头与常见凭据前缀；本地另把未纳入 Git 的 `deploy/local/environments.json` 中的全部环境值作为禁用字面量；约 2 秒，需要 git 与 python3）；
10. **脚本单测**「scripts tests」（本地 + CI）：`PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts/tests -p 'test_*.py'` 必须通过（#86：发布、门禁与公开快照脚本——`verify-local.py`、`release-env.py`、`make-public-snapshot.py`、hook 安装器、割接验收等——自己的单测，项目不用 pytest；约 2 分钟，需要 git、python3 与 sqlite3 命令行；`PYTHONDONTWRITEBYTECODE` 防止在被检出的源码树里留下 `__pycache__`，让主机 CI 的“源码未变”核对不被干扰）；
11. **Fake 栈冒烟**「fake stack」（本地 + CI）：`python3 scripts/smoke/smoke-fake-stack.py --only balance,meshy,images,model-convert,model-parts,p2,project,agent,agent-background,three-view,four-view,multiview-text,plan-checkpoint,concept-candidates,reroll,image-purpose,next-step,image-parts,mask-selection,vision-budget,visual-anchors,preferences,mcp,asset-list,asset-list-crops,asset-list-run,asset-list-review,auto-completion,auto-approval,plan-state,work-ledger,image-self-check,faults --faults task-failed,artifact-expired-stuck` 必须通过（#218：在 fake 上游上跑整栈冒烟的稳定子集，任一检查失败即门禁失败；栈的每个连接都经回环守卫，非回环目标一律拒绝并记入栈日志，脚本发现任一拒绝即判失败，以此证明门禁零真实上游请求；离线、只用回环地址，不读取真实 Key；其中 `mcp` 场景走对外 MCP 监听（#332），该监听只绑回环端口 19413，可用 `FAKE_STACK_MCP_PORT` 改，同样零真实上游；其中 `four-view` 场景（#416）在预算计划下把美术的四视图链路跑到 Meshy 7.5 多视图 3D，断言计划卡上的多视图预估等于执行时冻结的报价、回合自行结束、且全程不出现计划外的逐步批准卡，工具调用不带 `model` 时按同族解析（不撞锁定、不选计划外的 Tripo）；`multiview-text` 场景（#550）用纯文字说「4视图」：核对 Agent 的系统上下文含「每个视角一张独立图」规则，一次 `refine_image` 只出正面源图，`create_three_view` 以它为源，正面、左侧、背面、右侧各一张独立图片；`image-parts` 场景（#1154）把 2D 元素拆件整链跑在 fake 上且不出 3D 任务：带图说拆件开 2D 或 3D 选择卡，选 2D 后 Nano Banana 3 并行出部件图，一次批量去背景，取资产字节断言 PNG 签名、颜色类型 6、既有透明又有实心像素、尺寸等于部件图，混入一张去背景失败的图时任务带 notices、该图没有透明产物，并顺带把采样脚本 `scripts/regression/parts-compliance-live.py` 在 fake 对话模型上跑一遍证明它的取数与判定可用；`auto-approval`、`plan-state`、`work-ledger`、`image-self-check` 四个场景随 #518 并入，本机单跑约 4 分钟；整个子集约 10 分钟，需要 go 与 python3，不需要前端构建产物）；
12. **race 下跳过的用例**「go test race-skipped」（仅 Actions）：`go test -count=1 -run '^TestHighPoly3MFModelXMLScalesWithArchive$' ./internal/assets/local` 必须通过（#1388：补跑第 7 项因 `raceDetectorEnabled` 跳过的用例，约半分钟）；

**前端 lint 只守 hook 调用顺序（#436）。** `eslint.config.mjs` 用 typescript-eslint 的 parser 扫 `src/**` 与 `web/**` 的 ts/tsx（忽略构建产物、`deploy/local`、Vite 缓存与 node_modules），只把 `react-hooks/rules-of-hooks` 设为 error；`react-hooks/exhaustive-deps` 保持 warning：存量还有一批依赖数组提示（引入本项时 38 条），涉及“挂载只跑一次”、稳定回调与 ref 转发等既有写法，改动会改变运行时行为，不在本项范围；warning 不参与退出码，门禁只在 error 时失败。自检 `src/__tests__/eslint-rules-of-hooks.test.ts` 用同一份配置 lint 条件 hook 样例（提前 return 后调用 hook）与正常组件，随第 3 项运行，证明门禁能拦住 #387 的失败模式。


#246 的 `self-check` 场景使用独立栈与调小上限的私有 Catalog，覆盖参考图比对、记录三态、压缩后读取、上限与后台结果（后台结果在下一回合被 inspect/对照并写入结论），单独用 `python3 scripts/smoke/smoke-fake-stack.py --only self-check --work <目录> --keep` 运行，不并入上面的门禁子集以保持约 5 分钟预算。

**为什么这样分**：第 6、7 项跑的是同一批 Go 测试，第 7 项多开 race detector，因而更严格也更慢（CI 约 21 分钟，本机 8–20 分钟，几个 worktree 同时 push 时还会因负载误报）。因此（决策背景见 `docs/history.md`）：

- **race 只在 CI 跑**：它是最慢的一项，且在 CI 上与本地不争资源；本地需要时用 `python3 scripts/verify-local.py --race` 加跑（排在 `go test` 之后，与本节顺序一致）；
- **普通 `go test` 只在本地跑**：Actions 的 race 作业执行同一批测试，它跳过的用例由第 12 项补跑；
- **其余各项两处都跑**：都很快；CI 端是不依赖开发机环境的独立复核。

CI 作业分组：`frontend`（第 1–4 项，只装一次依赖）、`go check`（第 5、8–12 项；第 9、10 项只需 git、python3 与 sqlite3，第 11 项只需 go 与 python3，放在已有作业里不多占 runner 槽位）、`go test race`（第 7 项）。三个作业放在同一 stage，同时排队、互不等待；前端几项合为一个作业，因为每个作业都要单独等一个 runner 槽位，排队时间远长于这几项本身的运行时间。CI 只有这三个作业，不构建镜像（#257）。

**`scripts/tests` 是第 10 项门禁（#135、#86）**：这是发布与门禁脚本自己的 Python 单测，约 2 分钟。纳入门禁后，本机、pre-push、CI 与主机 CI（门禁模式与 `--workflows` 模式）都会跑。它在 Linux 上也要通过，所以：依赖 macOS FSEvents 的原生输入监视与指纹绑定测试类（`FingerprintTests` 及其子类、`NativeMonitorTests`、`RootEventTests`、`RealHookReuseTests`、`MissingConfigurationMonitorTests` 及其子类；最后一组在 Linux 容器里偶发失败，已证实，所以一并跳过）在非 macOS 上跳过——这一部分覆盖只在 macOS 本机体现，CI 与主机 CI 不覆盖，不能据主机 CI 通过推断它们通过；其余测试不跳过。割接验收测试需要 `sqlite3` 命令行，已装进 `Dockerfile.ci`；`make-public-snapshot.py` 在 Python 3.11.4 之前（Debian bookworm 的 3.11.2 没有 `tarfile` 的 `data` 过滤器）改用等价的成员检查再解包。改动 `scripts/*.py`、`scripts/tests/` 或 hook 安装器时它随门禁运行。FSEvents 会丢弃监视流刚启动时的事件：`InputMonitor` 停止时每 250 ms 重建 marker 直至事件到达（最长 3 秒），监视类测试在启动监视后先等 0.3 秒再改文件，不再随机出现 `marker-missing`。

**第 11 项「fake stack」（#218）**：整栈冒烟全量（全部场景与 7 个故障场景）约 15 分钟，主要是等待 fake 任务轮询而非 CPU，因此门禁只跑稳定子集：余额面板、Meshy 链、图像与抠图、本地处理（`model-convert`、`model-parts`，不接上游，见下）、Tripo P2、Agent（含 Hyper3D Agent 链）、后台等待与三视图预算连续执行（#243）、自动批准默认、计划状态、工作账本与图片自检（#518），以及故障场景 `task-failed`、`artifact-expired-stuck`（失败分类与免费结果取回）；Tripo 生成/处理链、Hyper3D 直提交与其余 5 个故障场景仍由不带参数的全量运行覆盖，改动相关 Adapter 或 fake 时手动跑全量；本地处理场景覆盖 `local/static-glb/to-gltf`、`local/static-gltf/to-glb`、`local/model-parts/split`、`local/model-parts/merge` 四个 Offering（脚本自己生成 GLB 夹具：往返后三角面/节点/网格不变，拆分每个部件各一个 GLB 且清单点名每个部件，合并后三角面为各来源之和；拆分与合并只读同会话的 Task 输出，夹具先经转换变成 Task 输出，非 GLB 与单模型合并在建任务前被拒；`local/generated-glb/to-gltf` 由 `auto-completion` 覆盖，`local/existing-assets/recover` 由 `replay-recovery-on-fake.py` 覆盖），离线单测在 `scripts/tests/test_fake_stack_local_processing.py`（同时核对这两个场景在脚本、`verify-local.py`、CI 与本节四处登记一致）；抠图的文件级故障场景 `matting-faults`（#301，单跑本机约十秒）与 2D 三家、抠图直连 L5 脚本在 fake 上的运行 `l5-direct`（#540，见 `scripts/smoke/README.md`「直连 L5」）同样只在全量运行里，fake 与 Adapter 的标记契约由第 6 项 `go test` 守。脚本用 Go 现场构建 fake 与栈测试二进制（构建标签 fakestack），工作目录在系统临时目录，结束即删除，不写入源码树；端口固定为 19410/19411，本机门禁的跨 worktree 槽位保证同一时刻只有一个门禁在跑，主机 CI 容器与 GitHub runner 各自独立。`check_delivery` 与零真实请求判定的离线单测在 `scripts/tests/test_fake_stack_delivery.py`，随第 10 项运行；`scripts/smoke/replay-recovery-on-fake.py` 不在门禁里（它需要受控验收 runner 的源码绑定二进制，单独运行）。

**浏览器最低版本由第 2、3 项守住（#387）。** 最低版本写在 `package.json` 的 `browserslist`（Chrome / Edge 111、Firefox 128、Safari 16.4）；`tsconfig.json` 的 ES `lib` 固定为该版本能运行的最新库（`es2023`），第 2 项因此会拒绝超出版本的 ES 内置 API；较新的 Web API 表、`browserslist` 与构建目标、`lib` 和低版本提示文案的一致性，以及提示脚本 `public/browser-support.js` 的行为由 `src/__tests__/browser-support.test.ts`、`src/__tests__/browser-support-guard.test.ts` 随第 3 项检查。不新增门禁项。

本机门禁对第 6 项（及 `--race` 时的第 7 项）额外加 `-timeout=30m`：同一工作站并行运行多个会话的门禁时，`httpapi`、`sqlite` 等包会超过 Go 默认的单包 10 分钟上限而误报失败。CI 的 race 作业以作业级 `GOFLAGS=-timeout=60m` 放宽（单台 runner 上 `httpapi` 包 race 贴近 10 分钟上限）；`-timeout=30m` 只是本机门禁的参数。这些参数只放宽单包超时，不改变测试集合与判定，门禁命令仍按上面所列。

部分 Generation、Agent 工具和 HTTP 集成测试通过 `internal/adapters/sqlite/sqlitetest.Open` 创建独立数据库：该 helper 在每个测试进程内共享一个惰性构建的真实迁移模板库，关闭连接并确认没有 WAL 后缓存其字节，只为不存在的目标文件复制。每次仍调用真实 `sqlite.Open` 检查迁移版本与 checksum；已有数据库原样打开，重启、恢复和篡改场景不覆盖原文件。SQLite 迁移测试继续直接执行真实迁移，不使用该模板。此优化只减少重复 fixture 初始化，不减少测试集合、断言或 race 检测，也不改变 runner 上限。

### CI：GitHub Actions（#257）

本仓库只有一份 GitHub Actions 工作流：`.github/workflows/ci.yml`；不得使用迁移前的内部仓库与其 runner（存档 #60）。它保留（#900）。谁触发、几次、走 fallback 链的哪一级见上面的「CI/CD 流程总览」，本节只写工作流本身：它的状态是已启用（API 读回 `active`），只是 `on:` 里没有自动事件，不是停用；唯一输入 `runner` 默认自建 runner，`github-hosted` 只作 fallback 链最后兜底。CI 执行上面「自动化门禁项」中标为 CI 的各项，作业分组为 `frontend`、`go check`、`go test race`，不另立清单：

| | GitHub Actions |
|---|---|
| 触发 | 只手动触发（`workflow_dispatch`，唯一输入 `runner`）；谁触发见「CI/CD 流程总览」。`ci.yml` 的 `on:` 没有 `pull_request`、`push` 等自动触发（#876、#900），`ci-gate-parity.test.ts` 核对这一点 |
| runner | 三个作业用同一条 `runs-on` 表达式（#646、#685、#957）：输入 `runner` 默认 `self-hosted`，即自建 runner（标签 `azure-f16`）；选 `github-hosted` 才用 GitHub 托管的 `ubuntu-latest`，只作 fallback 链最后兜底。规则见下方「自建 runner」 |
| 依赖源 | 门禁作业仅使用公共 npm registry（`registry.npmjs.org`）与公共 Go proxy，不访问内网主机；须核验运行时配置与网络，静态工作流检查不能证明实际访问 |
| 工具链 | Node 22、Go 1.27、pnpm 取 `package.json` 的 `packageManager`（与 `Dockerfile.go-runtime` 一致） |
| 作业 | 三个门禁作业；不新增平行作业，不构建镜像（#257）。自建 runner 只有一台，三个作业在其上依次执行，耗时约为各作业之和 |
| 用途 | fallback 链的第一级与最后一级（见「CI/CD 流程总览」）；不是合并条件，不承担发布。发布门禁认链上任一路径的成功证据（`docs/release-gate.md` ①），Actions 的结果只称 Actions 的结果 |

- **对齐守门**：`src/__tests__/ci-gate-parity.test.ts`（随 `pnpm test` 在本地、CI 和主机 CI 运行）解析本节「自动化门禁项」、`scripts/verify-local.py`（经 `--list-gates` 输出 JSON）、`scripts/host-ci` 与 `.github/workflows/ci.yml`，要求：
  - 标为 CI 的每项命令逐字出现在恰好一个 CI 作业里（同一项的多条命令在同一作业、按本节顺序），CI 作业里没有本节以外的命令；本地入口默认集合的门禁名与顺序等于标为本地的各项，`--race` 加跑的门禁名等于唯一标为仅 CI 的一项；第 12 项的命令恰好点名源码里因 race 跳过的全部用例；
  - **参数一致（#86）**：本地每个门禁的命令去掉已登记的“只放宽、不跳过”的本地专用参数（`--incremental false`、`-timeout=30m`、`-o /dev/null`）后须等于本节所列命令，环境变量（`CGO_ENABLED`）相同；主机 CI 跑完整的 `verify-local.py --race --force`（门禁集合与本地入口同源），单独跑的外链检查就是本节第 4 项的命令，其 `GOFLAGS` 只能是并行度 `-p=N`；Node/Go 版本以 `ci.yml` 的 `env` 为准，入口脚本读取它们的 `sed` 写法、`Dockerfile.ci` 的基础镜像版本都与之核对；
  - **工作流按结构解析（#86）**：用 `yaml` 库解析 `ci.yml`，带引号的键、流式 `{}`、块标量等写法归一成同一结构，所以额外步骤无论怎么写都会被“不是本节门禁命令”拒绝；锚点、别名和重复键直接拒绝。步骤只允许 `run`（或固定到完整提交 SHA 的 `uses` 与 `with` 白名单）加 `name`，门禁步骤上出现 `if`、`continue-on-error`、`shell`、`env`、`working-directory`、`timeout-minutes` 等字段，或作业级 `if`、`needs`、`strategy`、`continue-on-error`、`container`、`defaults` 等字段，一律拒绝；`GOFLAGS` 只允许作业级的 `-timeout=Nm`（N 不小于 10），工作流级 `env` 只允许 Node/Go 版本；
  - 工作流不含已知内网主机字面量且每个 Action 固定到完整提交 SHA；静态断言三个作业的 `runs-on` 逐字等于同一条按输入 `runner` 选 runner 的表达式（默认自建 runner 标签 `[self-hosted, Linux, X64, azure-f16]`，只有 `github-hosted` 才落到 `ubuntu-latest`），并按输入值求值核对；换成单一标签、固定标签列表、改默认值或换标签集都会失败；`ubuntu-`、`self-hosted` 等 runner 标签只允许出现在这条表达式与输入定义里；检出步骤不得带 `clean`、`path` 等白名单外的输入，工作流不得引用 `secrets`；并对并发分组建模。
  - 同一文件还运行 `python3 scripts/host-ci/test_host_ci.py`（主机 CI 驱动的离线单测，见「主机 CI」），因此该单测随 `pnpm test` 成为门禁的一部分，不单列门禁项。

  静态测试不证明 GitHub 的实际路由、runner 隔离或网络访问。增删、改写或改变执行位置时，同一提交里改这几处，测试才会通过。
- **Action 版本**：工作流中的 Action 固定到发布标签对应的完整提交 SHA，行尾注释写标签；升级时在官方仓库核对标签与 SHA 再一起改。
- **CI 与内部验收的分工**：开发过程（草稿 PR、标为就绪、push、并入版本分支、合并到 `main`）不触发 CI，分支保护不要求状态检查（#876）；CI 的触发规则与 fallback 链见「CI/CD 流程总览」。「标为就绪」这一步保留（触发 Codex 审核，见 `docs/deployment.md`「Codex 审核」），它不触发 Actions；`ci.yml` 的 `pull_request` 触发条目已由 #876 移除。纯 `.md` 变更由主机 CI 的纯文档轻量通道负责（见下文「主机 CI」）。外部 fork PR 由维护者审查后合并，CI 在发布前统一运行。PR 仍可修改工作流，合并前须审查工作流改动；工作流以 `persist-credentials: false` 检出。零 Key 的 Mock 自部署冒烟 `scripts/smoke/smoke-public-mock.sh` 要求环境文件显式写 `PROVIDER_MODE=mock`、`AGENT_MODE=mock`，保留为本地手动验收（自部署后运行，覆盖登录、健康、一次 Mock 图片与一次 Mock 3D 任务的全部产物下载核对、restart 与 down/up 持久化及 `down -v` 清理）。维护者内部环境（`dev-test`、`prod`）的部署与 L0/L1/L1 Agent 冒烟经 `scripts/release-env.py release`/`smoke` 走 `scripts/smoke/` 的脚本，真实模型付费验收也只由维护者在内部测试环境执行（§3、§11），都不进 CI，也不是外部 PR 的合并条件。
- **主机 CI 的提交状态与分工**：合并到 `main` 不要求 CI；主机 CI 的结果写成提交状态 `host-ci/gates`，同一棵树只算一次（见「同一棵树只过一次」）。这个状态有两种来源，都由 `scripts/host-ci/run.py` 写出：含任何非文档文件的提交跑完整门禁；按下文「主机 CI」口径判定为纯文档的提交走纯文档轻量通道，只做公开快照扫描、`git diff --check` 和读取了改动文档的那些测试，状态描述以「纯文档轻量通道（含相关测试），未跑完整门禁」开头，可与完整门禁的结果区分（#714、#737）。发布门禁认 fallback 链上任一路径的成功证据（见「CI/CD 流程总览」与 `docs/release-gate.md` ①）；Actions 的运行结果只称 Actions 的结果，不冒充 `host-ci/gates`。`run.py --workflows` 在主机上重放同一份工作流（见「主机 CI」），写另一个状态 `host-ci/workflows`，也不冒充 GitHub 的运行结果。
- **自建 runner（#685、#957，推翻原「不做 GitHub self-hosted runner」的决定）**：维护者在自己的常开机器上注册了一台仓库级 runner，不按 GitHub 托管分钟计费，费用不作为选择的考虑因素。标签 `azure-f16` 沿用旧名，只是一个自定义标签，与 Azure 无关（runner 已不是 Azure 按需机器）。三个作业默认使用它（输入 `runner` 默认 `self-hosted`）；`github-hosted` 选项只作 fallback 链最后兜底。三条规则：
  1. **范围**：这台 runner 只接 `ci.yml` 的手动运行，而手动运行只能由 reviewer 触发（见「CI/CD 流程总览」）；PR 与 push 不触发本工作流（#876），外部贡献者的 PR 和 fork 的代码不会进自建机器，它们最终由维护者审阅合并。剩下的风险是同仓库分支也能改工作流，所以这台 runner 等价于信任所有有写权限的人；合并前须审查工作流改动。
  2. **掉线时降级**：自建 runner 掉线时，作业会一直排队（GitHub 对没有 runner 接单的作业约 24 小时后取消）。这时先取消排队中的运行，按 fallback 链降级到 dev-test 主机 CI（探测与记录降级原因见「CI/CD 流程总览」），不改路由。手动验证精确的 revision 时：它是版本分支（或 `main`）的当前 head 时直接在该分支上手动运行；分支已经前进时，把该精确 SHA 推成临时分支 `ci-verify-<SHA 前 8 位>`，在这个分支上手动运行（推送其他分支不触发本工作流），用完删除该分支。
  3. **多项目共用、非临时**：这台 runner 由维护者的几个开源项目共用，不是一次性（ephemeral）的，工作区在作业之间复用。工作流因此不得依赖 runner 上的残留状态：每个作业先由 `actions/checkout` 清理工作区（默认 `clean: true`，即 `git clean -ffdx` 与 `git reset --hard`；守门测试拒绝 `clean` 等白名单外的检出输入），工作流只用 `contents: read` 与 `persist-credentials: false`，不引入任何自定义密钥。`setup-node` 的 pnpm 缓存与 `setup-go` 的模块和构建缓存仍按各 Action 的默认位置写在 runner 账号的家目录下，这只是加速：内容按锁文件和 `go.sum` 寻址，race 门禁带 `-count=1` 不读测试缓存，门禁结果只能依赖仓库内容。把这些缓存搬进工作区没有做（Go 模块缓存的只读目录会让下次检出的清理失败，前端工具也可能扫描到工作区里的缓存）。runner 主机的依赖（如 `sqlite3` 命令行）、服务化与最小权限由维护者在主机侧维护，不在仓库内。

### 主机 CI：干净容器运行门禁（#97）

在干净容器里对精确提交跑本节全部门禁。它是 fallback 链的第二级（自建 runner 不可用时用，见「CI/CD 流程总览」），结果写成提交状态 `host-ci/gates`。它同时是本地 TDD 的干净复现环境，不受本机工具链、缓存和未提交文件影响。原「主机自检替代 CI」（#79）的安全前提并入本节，见下条「安全前提」。

```
python3 scripts/host-ci/run.py HEAD          # 或任一提交 / 完整 SHA
```

- **做什么**：把该提交（只有该提交可达的历史）打成 Git bundle，传到主机上专用的目录（环境文件 `dev-test` 条目的可选字段 `host_ci.dir`，缺省 `/var/lib/plinth-ci`；与同一主机上各环境的 Plinth 发布根和受保护路径不得重叠，否则拒绝（其他主机上的环境可以用相同路径）。唯一例外是本环境发布根下专用的 `<发布根>/ci`：只允许写项目目录的主机（`dev-test`）就设为它，发布步骤不触碰该目录），在一次性容器里执行 `GOFLAGS=-p=4 python3 scripts/verify-local.py --race --force`，再单独执行 `node scripts/check-build-external-links.mjs`，把 `result.json` 与日志取回 `build/host-ci/<run id>/`（已被 `/build` 忽略）。只测已提交的内容：工作区未提交的改动不在其中，`HEAD` 且有未提交改动时会提示。退出码：0 通过、1 失败、70 主机资源不足（开跑前预检不足，或运行中主机可用内存跌破下限而被中止，状态 `host_memory_low`）、75 所有运行槽位被占用、2 用法或环境文件错误。纯文档提交不走这条路径，见下条。
- **纯文档轻量通道（#714、#737）**：纯文档的提交默认不跑完整门禁、走本通道；是否适用（含是否改用 `--no-docs-fast-path` 强制完整门禁）由 reviewer 判断并留痕，下面的脚本判定只是这个判断的输入，脚本行为不因这条措辞改变。门禁模式（`--workflows` 不适用）先对精确 SHA 判定变更集：`git merge-base refs/remotes/origin/main <sha>` 取合并基点，再用 `git diff --name-only --no-renames <合并基点> <sha>` 列出变更文件。只有变更集非空、每个文件都以 `.md` 结尾、且不含生成物时才算纯文档。生成物走完整门禁，清单见 `scripts/host-ci/run.py` 的 `DOCS_FAST_PATH_EXCLUDED`（目前只有由 `register.json` 生成并受 drift 测试约束的 `docs/fake-register.md`）。被测试读取的文档（如被 `ci-gate-parity.test.ts` 解析的本文件）不再走完整门禁，而是在轻量通道里跑读取它的测试（#737）：`run.py` 的 `markdown_read_by_tests` 扫描 Go `*_test.go`、`scripts` 下的 `test_*.py` 与 `scripts/tests/`、`src/__tests__/` 及 `src` 下 `*.test.*` 里带路径的 `.md` 字面量和根目录 `.md` 文件名（`test_host_ci.py` 自身的字面量是夹具，不扫），反推出「改动的文档 → 读它的测试文件」；被删除的文档也按原路径匹配。`test_host_ci.py` 的守卫单测复用同一个扫描函数，要求它在本仓库里仍能找到被读取的文档，且找到的每个测试文件都有可用的运行方式。`--no-renames` 让重命名同时列出旧路径与新路径，因此把代码改名成 `.md`、删除非 `.md` 文件都不算纯文档。取不到 `origin/main` 或合并基点、命令出错、变更集为空（例如被测提交就是 `origin/main` 本身）、含任何其他文件，一律回落到完整门禁。判定在读取环境文件之前进行。
  - **做什么**：纯文档时不读环境文件、不打 bundle、不上传、不起容器、不连主机，只在本机用 `git worktree add --detach` 把该精确提交检出到临时目录（不执行 Git hooks），在检出上做扫描，再对该提交跑：`python3 scripts/make-public-snapshot.py check --rev <sha>`（导出该提交的跟踪文件再扫，含本地环境禁用值）、`git diff --check <合并基点> <sha>`，以及读取改动文档的测试（在临时检出里运行）。另有固定加跑的 `scripts/tests/test_docs_claims.py`（`run.py` 的 `DOCS_FIXED_TESTS`，#893）：它用 `git ls-files` 扫全部已跟踪的 `.md`，测试源码里却只写死了少数几份文档的路径（`dev_test.md`、`AGENTS.md` 等），上面的扫描只在改这几份时选到它，改其他文档的纯文档候选会漏掉这条检查，所以每次轻量通道都跑它，`test_host_ci.py` 有守卫单测（改 `README.md` 等任一文档都映射到它）；它在提交里不存在时同样回落到完整门禁。Python 测试文件用 `python3 -m unittest discover -s <所在目录> -p <文件名>`，Go 测试文件按所在包整包 `go test -count=1 ./<包>`（保守取包，不按函数筛），TS 测试先 `pnpm install --frozen-lockfile` 再 `pnpm exec vitest run <文件>`。全部通过写 `host-ci/gates` 的 `success`；公开快照或 `git diff --check` 失败写 `failure`，相关测试在本机失败则不写状态、回落到完整门禁（见下条「回落」）；没跑测试时描述以「纯文档轻量通道，未跑完整门禁」开头，跑了测试时以「纯文档轻量通道（含相关测试），未跑完整门禁」开头（有固定加跑的测试后，实际总是后者）。结果同样写到 `build/host-ci/<run id>/result.json`（`mode: docs`，记录合并基点、文件清单、文档到测试的映射、测试目标和每项检查的输出与耗时），退出码 0 通过、1 失败；`--no-status` 与 `--target-url` 照常生效。临时检出在结束时（含异常）删除并 `git worktree prune`。
  - **回落**：下列情况一律回落到完整门禁，不写轻量通道的结果与状态：检出失败、扫描出错或整仓扫描结果为空、相关测试文件在该提交里不存在、测试文件没有已知的运行方式（如 `scripts/tests/` 下的夹具文件）、所需工具链（`go`、`pnpm`）缺失、`pnpm install --frozen-lockfile` 失败，以及相关测试在本机失败（它在本机的工具链与环境上跑，不是干净容器，有的测试依赖本机的 pnpm store，失败可能是机器的问题而不是提交的问题，所以不据此写 `failure`，由完整门禁在容器里判定）。
  - **不做什么**：不跑 `verify-local.py` 的任何门禁、不做外链检查、不核对工具链与镜像，相关测试在本机工具链上运行（不是干净容器，也不加 `-race`），资源阈值与超时也不因此放宽（完整门禁路径不变）。扫描只认测试源码里的字面量：测试通过拼接目录名、变量或非测试代码间接读取的文档识别不到，怀疑某份文档会影响测试时，用 `--no-docs-fast-path` 强制完整门禁。
  - **`--no-docs-fast-path`**：对任何提交都跳过判定，直接跑完整门禁。
  - **与 GitHub Actions 的关系**：`ci.yml` 已没有 `pull_request` 触发条目和 `paths-ignore`（#876），Actions 只手动触发（`workflow_dispatch`，不按路径过滤，只能由 reviewer 在 code-review 之后触发），不在分支保护里；纯文档判定只由主机 CI 的本通道负责。
- **与本机门禁的关系**：门禁集合和顺序仍只由本节「自动化门禁项」和 `scripts/verify-local.py` 决定，容器里运行的就是它，不另立清单、不改命令。本机 `verify-local.py`（及已安装的 Git hooks）仍可手动使用，不是必跑项（「交付硬门禁」）。结果只称“主机 CI 结果”。
- **安全前提（#79 裁定并入本节）**：主机与其他业务共机，所以只运行已审查的精确提交，且来源身份、隔离和下方独立的合并、发布和部署后门禁都不因主机 CI 通过而跳过。
  - **来源**：先核对本机提交 SHA 和实际字节，并执行包含本地环境禁用值的公开树扫描；源代码只经该提交的有界 Git bundle 传输，不含其他 refs、本地环境、密钥或数据。主机独立检出后，以及检查开始和结束时，核对完整 SHA、Git 树及跟踪字节；仅工作区差异的预演不能替代最终提交的证据。
  - **隔离**：每次使用新建的私有临时目录和独立容器，不挂业务目录、数据库、资产存储、宿主 HOME、SSH 凭据或 Docker socket，不修改其他栈；执行前核查可用内存、磁盘和运行负载；容器限制 CPU、内存与 swap，运行阶段不接外网。依赖预取只发生在镜像构建阶段，只执行已审查的下载命令，使用公共源，不运行项目安装脚本；不可信代码不能以此在共享主机运行。
  - **门禁与放行**：工具链与 `Dockerfile.go-runtime` 的 Node、Go 和 `package.json` 的 pnpm 版本对应；复用 `python3 scripts/verify-local.py --race --force` 的完整门禁并单独执行 `node scripts/check-build-external-links.mjs`，不能用空的 `--pre-push` 输入冒充完成。依赖缺失、源码变化、失败、超时、OOM、失联、缺项或跳过均不得放行；因代码原因失败按失败处理，不得记为通过。
  - **证据与清理**：在发布跟踪 Issue 记录 SHA、工具链与镜像身份、资源限制、各门禁的实际结果和失败原因；只称“主机 CI 结果”。只清理本次明确创建的临时资源，不做广域 prune，也不清理或重启其他栈。隔离、预检、SHA 绑定与清理的实现见下文各条与 `scripts/host-ci/run.py`，结果 JSON 就是要记录的证据；不得使用临时目录里的手工 stage/launch 流程。
- **何时运行与合并的关系（#876、#900）**：触发规则与 fallback 链见「CI/CD 流程总览」；分支保护不要求状态检查，主机 CI 的结果写成提交状态 `host-ci/gates`，同一棵树只算一次（`run.py` 开跑前预检，见下条）。状态有两种来源：含任何非文档文件的提交跑完整门禁；判定为纯文档的提交走上面的轻量通道，状态描述以「纯文档轻量通道（含相关测试），未跑完整门禁」开头（有固定加跑的测试后总是如此，#893；没跑测试时的「纯文档轻量通道，未跑完整门禁」已不再出现），可与完整门禁的结果区分（#714、#737）。「标为就绪」这一步保留（触发 Codex 审核，见 `docs/deployment.md`「Codex 审核」）。外部 fork PR、Mock 自部署冒烟与内部环境验收的分工见上文「CI 与内部验收的分工」。
- **reviewer 发布轮（#893）**：整体 code-review（high）加修复在 `dev-test` 验收之前做完（「CI/CD 流程总览」阶段③），记录写明被审范围；验收全部通过、发布候选选定后，由 reviewer（审查门禁 agent，全局子 agent，不随仓库提供）核对被审范围之后到候选没有未审的运行产物变化（发布门禁 ③第 6 项③）；有就先补审这部分，补审的修复改了运行产物时先在 `dev-test` 复验（含升级演练）；核对通过之后，由 reviewer 在该轮最终的版本分支 SHA 上触发一次 CI（触发规则、fallback 链与降级记录见「CI/CD 流程总览」，#957）。这个 SHA 就是本版最终候选，也是发布门禁 ⑥「最终 CI 确认」问的那一个候选（`docs/release-gate.md`）；之后只改非运行产物的提交默认沿用它的 CI 结果（是否适用由 reviewer 判断并留痕；发布轮结束后的回填由发布门禁 Agent 写明依据，见「交付硬门禁」），不再改运行产物，例外见「每版本一次」。核对、必要的补审与 CI 都在这一轮里由 reviewer 一并完成，不另设独立的 CI 环节；这一轮的 CI 按 fallback 链取得，同一候选只走一条；这一轮之外只有 P0 例外可以触发 CI。
- **同一棵树只过一次（#957）**：每个发布候选 tree 最多一次完整门禁，通过的候选不重跑，通过后也不再改运行产物（「每版本一次」）。`run.py`（门禁模式，纯文档轻量通道同样）开跑前先读目标 SHA 的 `host-ci/gates` 状态：已是 `success` 就退出 0，打印已有结果与链接，不连主机、不起容器；再在 `origin/main` 最近的提交（含合并提交带进来的 PR head）里找 tree 相同且有 `host-ci/gates` success 的提交，命中则沿用并标明来源 SHA，不给目标 SHA 另写状态；`--force` 跳过两步预检（有意重跑），同样只由 reviewer 在发布轮使用。目标 SHA 自己已有失败状态时不被同树的成功覆盖，照常重跑；纯文档轻量通道的成功只对纯文档目标沿用；读不到状态（没有 `gh`、`origin` 不是 GitHub）只警告并继续运行。写出的状态描述末尾带 `tree=<tree 前 12 位>`，便于以后检索。GitHub 上还有一个不属于本仓库手写 workflow 的自动运行：CodeQL 是 GitHub 默认设置下的自动安全扫描，每个 PR head 与合并到 `main` 后的每个提交各跑一次；它是自动运行、不由本流程触发，不改变这里的 CI 次数；它的结果对发布有什么影响由 reviewer 判断并留痕，本规约不改扫描配置。
- **镜像 `Dockerfile.ci`**：Node 22 与 Go 1.27（两个基础镜像按摘要固定）、pnpm 取 `package.json` 的 `packageManager`，并把 pnpm store 与 Go 模块缓存预取进镜像，所以容器可以 `--network none`。构建只访问公共来源（Docker Hub、`registry.npmjs.org`、`proxy.golang.org`），不依赖内网，任何有 Docker 和公网的 runner 都能直接构建。`verify-local.py` 不需要浏览器，镜像不含 Playwright 浏览器。在测试主机上标签是 `plinth-ci:<12 位 hash>`，hash 由 `Dockerfile.ci`、`scripts/host-ci/entry.sh` 和被测提交的 `package.json`、`pnpm-lock.yaml`、`pnpm-workspace.yaml`、`go.mod`、`go.sum` 决定；这些不变就复用已有镜像，不重建，变化时才联网构建一次（几分钟）。入口在每次运行时再核对容器里的 Node、Go 与被测提交 `Dockerfile.go-runtime` 里 `node:`、`golang:` 基础镜像的版本一致，pnpm 与 `package.json` 一致，不一致即失败（退出 22）；`Dockerfile.go-runtime` 的基础镜像不再是 `FROM node:<版本>`、`FROM golang:<版本>` 的写法时，读不到版本同样以退出 22 失败，须同时改入口的 `runtime_version` 与 `ci-gate-parity.test.ts`。`Dockerfile.go-runtime` 不在镜像 hash 的输入里：升级 Node 或 Go 时须同步改 `Dockerfile.ci` 的基础镜像（hash 随之变化，重建一次），否则入口核对失败。`python3 scripts/host-ci/run.py <sha> --print-image-tag` 只打印标签。
- **容器**：`--network none`、4 CPU、10 GiB 内存且 swap 等于内存（即无 swap）、非 root（UID 10001）、移除全部 capability、`no-new-privileges`、只读根文件系统；不挂业务目录、数据库、资产存储、宿主 HOME、SSH 凭据或 Docker socket。挂载只有：只读的 `source.bundle`，可写的绑定目录 `/scratch`（HOME、Go 构建缓存、pnpm store 副本）和 `/out`（结果），以及两个 tmpfs：`/work`（容器内从 bundle 新检出，上限 6 GiB）和 `/tmp`（4 GiB）。两个 tmpfs 的占用计入 10 GiB 内存上限。`/work` 和 `/tmp` 不能是绑定挂载：`internal/testutil/wirefixture` 的测试会拒绝位于非根绑定挂载下的工作树或证据目录。“源码只读”指输入 bundle 只读；门禁必须能写 `node_modules` 和构建产物，所以 `/work` 可写，入口在检出后和结束时都核对 HEAD、tree、工作区干净与 `source_identity` 未变，变了即失败（退出 21）。`docker create` 之后，主机再按 `docker inspect` 核对上述参数（网络、内存、swap、CPU、只读根、用户、capability、挂载），与请求不符就不启动。
- **并发、槽位与清理（测试主机，#5）**：并行是可选项，默认只有 1 个槽位（`slots` 默认 1，可设 1–4，其余值被主机拒绝，退出 2）。每个槽位一把 `flock`：槽位 0 沿用 `<目录>/.lock`（升级前的旧客户端仍只认这一把，因此仍与槽位 0 互斥），槽位 k>0 用 `<目录>/.lock-<k>`；一次运行按序取第一个空闲槽位，全部被占用就直接失败（退出 75，提示“所有槽位繁忙”）。开跑前先做资源预检：`MemAvailable` 至少 11 GiB（容器上限 10 GiB 加 1 GiB 余量），**再加上**主机上其他正在运行的 `plinth.host-ci=1` 容器还可能继续占用的余量（各自的内存上限减当前用量，用 `docker stats` 读取，读不到用量按零计即保留其全部上限），目录和 Docker 根目录所在磁盘各至少 10 GiB 空闲，不足就停下并在结果里写明（退出 70），不启动容器；`preflight.reserved_for_other_runs_bytes` 与 `preflight.other_runs` 记录这部分预留。预检只在开跑时看一次，两个运行恰好同时起步时可能都通过，所以并行槽位要靠下面的运行中保护兜底。清理按槽位划分：本工具创建的每个容器（门禁容器与 act 模式的作业容器）都带 `plinth.host-ci=1`、`plinth.host-ci.run=<run id>` 和 `plinth.host-ci.slot=<k>` 三个标签；崩溃遗留只在持有对应槽位锁后清掉本槽位的容器，槽位 0 的持有者另外清掉有 `plinth.host-ci=1` 却没有槽位标签的旧版遗留（旧客户端只在 `.lock` 下运行过）；绝不动其他槽位的容器。`<目录>/run/<run id>` 下的 bundle 与工作目录（超过 24 小时的遗留也清）、`<目录>/results` 只留最近 10 次（尚无 `result.json` 且不足 24 小时的目录视为运行中，不清）。构建镜像（门禁镜像、act 运行器镜像）、act 下载、旧镜像保留和 results 保留都在 `<目录>/.maint.lock` 这把短时阻塞锁下进行（等待上限为镜像构建超时，等不到则以 `maintenance_lock_timeout` 失败），不会在门禁容器整个运行期间持有。旧镜像保留最新 2 个 `plinth-ci:<hash>`（含本次所用的，也不动其他进行中运行在 `run/<run id>/image-in-use` 登记的镜像），其余按精确名称 `docker rmi`（不加 `-f`，Docker 本身拒绝删除仍被容器使用的镜像），失败只警告。不 prune，不删卷，不动其他 Compose 项目、容器和 Plinth 发布根。
- **运行中内存保护（#5）**：同机其他栈的内存增长不可预测，只靠开跑时的预检不够（共用主机发生过主机级 OOM，见 `docs/history.md`）。因此门禁容器运行期间，`host_run.py` 每约 5 秒读一次宿主 `/proc/meminfo` 的 `MemAvailable`；低于下限（`min_mem_floor_gib`，默认 2 GiB，可设 1 GiB 至 `min_mem_gib`）就 `docker kill` 本次自己的容器（只此一个），以状态 `host_memory_low` 结束，退出 70，`result.json` 的 `verdict` 为 `not_run`（不写 commit status）并在 `attempts[].host_memory_low` 记录观察到的 `MemAvailable`；不重试。运行期间观察到的最低值写入 `mem_available_min_bytes`。它只能挡住 5 秒轮询间隔内能看到的下滑，抓不住比这更快的尖峰；它保护的是同机其他栈，不替代容器自己的 cgroup 上限。该保护只用于门禁模式，`--workflows` 模式暂无。
- **资源阈值与超时（#86）**：数值如下，均可配置，优先级为命令行、环境文件 `dev-test` 条目的可选 `host_ci` 字段（同名）、默认值。

  | 项 | 选项 / `host_ci` 字段 | 默认 | 说明 |
  |---|---|---|---|
  | 主机可用内存 | `--min-mem-gib` / `min_mem_gib` | 11 GiB | 预检读 `/proc/meminfo` 的 `MemAvailable`，低于“该值 + 其他运行的剩余余量”即退出 70；主机会拒绝低于“容器内存上限 + 1 GiB”的值 |
  | 运行中内存下限 | `--min-mem-floor-gib` / `min_mem_floor_gib` | 2 GiB | 运行期间 `MemAvailable` 低于它就停掉本次容器（`host_memory_low`，退出 70）；可设 1 GiB 至 `min_mem_gib` |
  | 并行槽位 | `--slots` / `slots` | 1 | 1–4；默认串行，调大是显式选择 |
  | 磁盘空闲 | `--min-disk-gib` / `min_disk_gib` | 10 GiB | CI 目录和 Docker 根目录所在磁盘各自检查 |
  | 容器内存与 swap 上限 | `--memory-gib` / `memory_gib` | 10 GiB | swap 等于内存，即无 swap；`/work`、`/tmp` 两个 tmpfs 占用计入 |
  | 容器 CPU | `--cpus` / `cpus` | 4 | 与入口脚本的 `GOFLAGS=-p=4` 对应 |
  | 门禁超时 | `--timeout-min` / `timeout_min` | 默认 100 分钟 | 超时后 `docker stop`，判失败（`timed_out`），不重试 |
  | 镜像构建超时 | `--build-timeout-min` / `build_timeout_min` | 40 分钟 | 仅依赖或 Dockerfile 变化时才构建 |

  `run.py` 把最终值显式传给 `host_run.py`，主机侧再校验一次（CPU 1–64、内存 1–256 GiB、超时 1–1440 分钟、磁盘不少于 1 GiB，内存阈值不低于容器上限加 1 GiB，槽位 1–4，运行中下限 1 GiB 至内存阈值），非法值退出 2 且不启动容器；非数字的环境文件值在本机侧就被拒绝。结果 JSON 的 `preflight.required` 记录本次实际生效的阈值。默认值同时写在 `run.py`、`host_run.py` 和本节，`ci-gate-parity.test.ts` 保持三处一致。

  **默认值的依据（#5）**：容器上限 10 GiB、预检阈值 11 GiB、并行可选（默认 1 个槽位），是为了让一次运行对同机其他栈的压力更小、必要时允许两个运行同时占用主机。已有读数：一次实跑中途读到容器 cgroup 的 `memory.peak` 约 4.1 GiB；#97 合并前的完整实跑读到 8.6 GiB（上限 12 GiB 时，内核无需回收页缓存与 tmpfs 页，读数含可回收部分）。10 GiB 比已记录的 8.6 GiB 完整峰值高出约 1.4 GiB；中途 4.1 GiB 的读数不代表整轮，不能据此再往下压。10 GiB 能否稳定容纳完整一轮（含 `--race`）尚待完整实跑确认，完整一轮的峰值待记录在 #5；每次运行都会把宿主侧采样到的容器 `memory.peak` 写入 `result.json` 的 `memory_peak_bytes`（容器退出后 cgroup 即消失，所以是运行期间每 2 秒采样的最大值，并与入口脚本在容器内结束时读到的值取较大者；读不到则为 `null`），同时记录本次占用的 `slot`。若出现 OOM 或峰值逼近 10 GiB，先查原因，再同时调整容器上限与阈值（二者须相差至少 1 GiB）。并行槽位（`slots` > 1）只应在已记录的峰值加上主机剩余内存足以同时容纳多个运行时才调大：每个运行的最坏占用是其容器上限，预检会为其他运行的剩余余量留出空间，运行中保护兜住预检看不到的下滑，但二者都不能保证同机其他栈不增长。默认阈值留 1 GiB 余量给内核与 `MemAvailable` 估算误差（这也是主机接受的最小余量）。余量不宜再加大：测试主机上另一个无关业务常驻占用内存，过严的阈值会让完整门禁因预检持续返回 `not_run`（见 `docs/history.md`）。
  **swap 近满**：预检读数记录 swap 用量，空闲低于总量的 10% 时在结果的 `preflight.warnings` 写入 `swap nearly full`，只警告不拦截。理由：容器无 swap，不会因 host swap 近满而变慢或 OOM，真正的约束已由 `MemAvailable` 阈值表达；把 swap 当硬条件会让这台已知近满的主机永久无法运行。残留风险是主机整体内存紧张时内核可能优先杀其他进程，缓解靠容器自己的 10 GiB cgroup 上限、预检里为其他运行预留的余量、运行中 `MemAvailable` 下限保护，以及默认只有一个槽位。
  **OOM 判定**：容器被 OOM 杀死（`docker inspect` 的 `OOMKilled`）或容器内 cgroup `memory.events` 的 `oom_kill` 计数非零，任一即失败；`oom_kill` 能抓到“某个子进程被杀但容器仍以 0 退出”的情形。不得靠加大超时或放宽限制绕过。
- **离线单测与自动化回归**：`python3 scripts/host-ci/test_host_ci.py`（随 `pnpm test` 通过 `ci-gate-parity.test.ts` 运行）用桩替换 Docker、容器子进程和主机文件，覆盖：容器被 OOM 杀死（`OOMKilled`，退出码 137）、容器内 `oom_kill` 非零而退出码为 0、超时（真实的计时器触发 `docker stop`，判 `timeout`）、正常结束不触发停止、只有暂存身份不一致（退出码 20）才重试、预检的内存和磁盘边界（刚好低于/等于阈值）、阈值可配置、swap 近满只警告、槽位锁（两个槽位互斥、槽位 0 沿用 `.lock`、槽位用尽返回空）、按槽位限定的清理（槽位 1 不动槽位 0 与旧版无槽位标签的容器，槽位 0 清理二者）、维护锁、预检里对其他运行剩余余量的预留、运行中内存下限触发 `host_memory_low` 并只杀本次容器、容器 `memory.peak` 与宿主最低 `MemAvailable` 的记录、限制值校验与优先级，以及纯文档轻量通道（用本地临时 Git 仓库判定纯文档、文档加代码、生成物、空变更、无合并基点、`--no-docs-fast-path` 的回落；被测试读取的文档反推出相关测试并在临时检出里运行、只跑改动文档的测试、删除的文档仍映射到测试、相关测试失败写 `failure`、工具链缺失与 `pnpm install` 失败及无运行方式时回落、临时检出被清理；以替身代替测试运行器、`pnpm` 与 `gh` 核对状态描述与失败路径；守卫要求扫描仍有效且每个读取文档的测试文件都有运行方式）。它不证明真实 cgroup 行为和 Docker 守护进程；真实运行的证据仍是对主机的实跑（#97）。
- **工作流重放模式 `--workflows`（#86）**：`python3 scripts/host-ci/run.py <sha> --workflows` 在同一台 `dev-test` 主机上按 `.github/workflows` 原样执行 workflow，不占用 GitHub 托管分钟就能看到“工作流本身”的结果（reviewer 手动触发 Actions 之前的预演，或 Actions 不可用时的对照；同样只由 reviewer 在发布轮使用）。做法：与门禁模式共用同一个 bundle、同一套槽位 `flock`（两种模式占用同一类槽位，默认 1 个槽位时互不并发）、同一资源预检与清理，在主机上检出该精确提交，用固定版本的 [nektos/act](https://github.com/nektos/act)（版本与发布包 sha256 固定在 `run.py`，首次使用时从发布页下载并校验，摘要不符即拒绝）对 `ci.yml` 唯一的触发事件 `workflow_dispatch`（手动运行，#900）重放一遍，运行器镜像（自建 runner 标签 `azure-f16`，旧提交里的 `ubuntu-latest` 同样）映射到以按摘要固定的 `catthehacker/ubuntu:act-24.04` 为基础、再装 `sqlite3` 的派生镜像 `plinth-ci-act:<hash>`（GitHub 托管的 Ubuntu 镜像自带 `sqlite3` 命令行，该基础镜像没有，而 scripts tests 需要；标签由构建配方的 hash 决定，配方变化才重建）。每个作业容器与门禁容器同样限制 4 CPU、10 GiB 且 swap 等于内存，另加 `no-new-privileges`、`--pids-limit`、`plinth.host-ci=1` 标签；`--concurrent-jobs 1` 保证同一时刻只有一个作业容器，不挂 Docker socket（`--container-daemon-socket -`）。与门禁模式不同，作业需要联网（拉取 Action、npm registry、Go proxy），所以只对已审查的提交运行，且依赖 Action 的完整 SHA 固定。`--act-job <作业>` 只跑一个作业，状态描述会注明；它只能与 `--workflows` 同用，值须是作业 id（字母或 `_` 开头，其后为字母、数字、`_`、`-`），否则在上传前以退出码 2 拒绝。重放超时先对 act 发 SIGTERM，30 秒内未退出再强制结束；被中断（客户端断开、SIGTERM）或中途出错时，主机侧同样结束 act 并删除本槽位的作业容器，act 不会在槽位锁释放后继续运行。
  - **定位**：这是在主机上**本地模拟**执行，不注册为 GitHub self-hosted runner：fork PR 无法把代码送到这台内网主机，只有 reviewer 在发布轮对已审查的提交触发。工作流里的 runner 标签（自建 runner 的 `azure-f16`，以及旧提交里的 `ubuntu-latest`、`plinth-azure`）都映射到同一个受限运行器镜像；重放的 `workflow_dispatch` 事件按手动运行构造（`ref` 为 `refs/heads/main`、无输入、`repository.full_name` 等于仓库名），三个作业都落到 `azure-f16`，映射到该受限运行器镜像。它模拟的是 workflow 文本，不是 GitHub 的调度、权限令牌、缓存服务和 runner 隔离，因此不等于 GitHub Actions success；act 对个别 Action 行为（如 `actions/checkout`、缓存）的实现也与官方 runner 有差别。
  - **结果回写**：run 结束后，`run.py` 用本机 `gh` 的登录（不读项目 `.env`，不要求提供 token）对被测 SHA 写 commit status：`host-ci/gates` 对应门禁模式（含纯文档轻量通道，描述注明未跑完整门禁），`host-ci/workflows` 对应本模式；状态为 `success`/`failure`，描述写明通过的门禁数或作业数，末尾带 `tree=<tree 前 12 位>`（#957）；预检不足（70）、锁占用（75）、用法错误等没有得出通过/失败结论的运行不写状态。`target_url` 默认留空，可用 `--target-url` 指向 Issue 回执；`--no-status` 关闭回写。写入的是被测 SHA 上的状态，不修改分支保护或仓库设置。
  - **结果 JSON**：`mode: workflows`，`workflows` 下记录 act 版本、运行器镜像 ID、每个事件的退出码、耗时、各作业结果（日志里找不到结果的作业标 `not_run`）和作业容器内存峰值（每 5 秒取一次带标签容器的 `docker stats`，是采样值）；通过条件是该事件已重放、act 退出 0 且每个作业 `success`。
- **结果 JSON**：`sha`、`tree`、`verdict`（pass/fail/not_run）与原因、预检读数（可用内存、swap 用量、磁盘）、镜像（标签、ID、是否本次构建、构建秒数）、每次尝试的容器退出码、`OOMKilled`、入口退出状态、各步骤与各门禁的结果和耗时（未运行的门禁标 `not_run`，不会被当作通过）、cgroup 的 `memory.peak` 与 `memory.events`（`oom_kill`）。通过的条件是：容器退出 0、未被 OOM（`OOMKilled` 与 cgroup `oom_kill` 计数都为 0）、没有超时、入口报告 `passed` 且每个门禁都是 `pass`。
- **抖动**：启动器可能偶发“创建的身份/配置与请求不一致”，检出的提交/tree 与期望不符同属此类。遇到时自动用全新的暂存目录重试一次，首次尝试的证据（`attempt-1/` 下的创建配置、容器日志、结果）保留在结果里；第二次仍不一致就按失败处理，不再重试。门禁本身失败（测试红、类型错误等）不重试。
- **本工具不是 GitHub self-hosted runner**：原先「不做 GitHub self-hosted runner」的决定（#79：公开仓库的 fork PR 可以改工作流，把任意代码送到内网主机上执行）已由 #685 改为注册上文「自建 runner」，现在它只接手动运行的 `ci.yml`（推送 `main` 早已不触发 Actions，PR 也不再触发，#876），fork 的代码仍不进自建机器。主机 CI 本身不变：只由 reviewer 在 code-review 之后对已审查的提交触发，不监听任何平台事件，也不注册 runner。
- **换 runner 时复用**：门禁逻辑只在 `scripts/verify-local.py` 和 `Dockerfile.ci` 构建出的镜像里，`run.py` 与 `host_run.py` 只是把镜像送到测试主机运行的薄封装。别的 runner 做三件事：`docker build -f Dockerfile.ci -t plinth-ci .`；按 `scripts/host-ci/entry.sh` 文件头列的挂载（只读 bundle、`/work` 与 `/tmp` tmpfs、可写的 `/scratch` 与 `/out`）和 `CI_SHA`、`CI_TREE` 两个变量 `docker run`（`host_run.py` 的 `container_command` 是现成的参数清单；`/scratch`、`/out` 要让 UID 10001 可写）；读 `/out/result.json` 与退出码。把镜像直接用作某平台的 container job 没有验证过：镜像以非 root 用户运行，各平台对容器用户的要求不同。
- **边界**：只证明被测提交在该镜像、该资源上限下通过了本节门禁；不代替 Git hooks、独立评审、`dev-test` 发布和发布后 L0/L1/L1 Agent 回归。bundle 带有该提交可达的全部历史，传输前依赖仓库的公开快照检查（`scripts/check-public-tree.sh`）保证历史不含内部标识。镜像构建需要访问公共 npm registry 与 Go proxy，只在依赖或 Dockerfile 变化时发生；运行阶段无网络。纯逻辑与 OOM/超时/预检/锁的离线单测见上文「离线单测与自动化回归」，随 `pnpm test` 运行。

### 官方 API 契约驱动的 TDD 与 CI
- 每个受影响的上游端点，在编写或调整该端点的测试前，先查该端点当前官方文档；记录官方 URL、核对日期、端点/API 版本、模型版本（适用时）及已知文档冲突。不要从一个端点推断其他端点使用相同版本。文档无法访问或信息冲突时，记录未知项并暂停对该项的契约推断。
- 测试说明须区分三类依据：官方协议明文、项目为安全/交付设定的更严格要求、真实运行观察；未知项单独标记。真实观察不能冒充官方明文或泛化为完整协议；官方示例与实际响应冲突时分别留证，先核对实际端点与版本，再以经独立复核的有界兼容和对应回归处理，未证实的结构仍标为未知。项目约束也不能冒称上游要求。
- 新行为按 test-first 执行：先写能在当前实现偏离合同或项目约束时失败的测试，再修实现。已有实现的端点补测试时，明确标注为追补覆盖，不得描述为 test-first。测试的预期值必须来自已核对的官方规范、经独立核对并明确标注范围的真实协议证据，或独立审查的项目约束，不能从被测实现、Product Schema 或其输出自动生成后再验证自身。
- 离线契约测试应在 HTTP 边界检查实际发出的 path、method、headers、body 类型与字段/枚举组合，以及阶段和来源；并检查响应状态、输出形状与价格/费用字段（适用时）。覆盖合法组合和有依据的边界，不因 Adapter 返回成功就省略 wire 断言。
- 官方示例须脱敏并记录出处与版本；真实响应 fixture 须经审查、脱敏，并标记端点、API/模型版本、采集日期和适用范围。未知结果、不支持的能力及越权请求用负控覆盖；负控不得通过重放真实付费请求制造样本。Fixture 是离线测试资料，不证明当前上游仍返回相同内容。
- 将这些离线契约测试纳入现有 `go test -count=1 ./...` 与 `CGO_ENABLED=1 go test -race -count=1 ./...`；它们随现有门禁运行（普通测试在本地，race 在 CI），不新增平行门禁清单，也不把 CI 改为联网或逐次付费调用。本文规定应覆盖的方法，不代表目前每个上游端点都已有此类测试；实际覆盖范围和缺口须以关联 Issue/MR 的源码与测试核查结果为准。
- 已提交的真实 wire 样本（`*.candidate.json`）另有两项离线检查，同样随现有 `go test` 运行，不新增门禁项：`internal/testutil/wirefixture` 的 `TestWireCoverageMatrix` 校验由 Catalog 和样本生成的覆盖矩阵 `testdata/wire-coverage.generated.json`（样本或 Catalog 变化后用 `UPDATE_WIRE_COVERAGE=1 go test ./internal/testutil/wirefixture -run Coverage` 重新生成并随同提交，不手改），`TestCommittedWireCorpusHasNoPrivateData` 重扫样本、meta、policy 与矩阵的隐私。真实采集必须在干净工作树进行。缺真实样本的 Offering 在矩阵里列为 `missing`，不用合成数据填充；规则与限制见 `docs/architecture/00-overview-notes.md`「Wire 黄金样本、覆盖矩阵与全栈离线回放」。
- `dev-test` 测试栈的真实付费验收按 `AGENTS.md`「验收要求」的付费验收规则（2D 例外见「上游接口与 Fake」）和 §11 流程执行，并核对实际请求体、精确 revision、必需产物及鉴权交付/UI；`prod` 只运行免费 L0/L1，付费生成须当次取得用户同意。上游 `service_unavailable` 等失败不能据此排除本地请求错误；先独立复核该端点官方合同和实际请求证据，再定位原因。不得用盲目重试、放宽断言或修改 mock 期望来掩盖失败。

- Fake 上游（#96）的离线检查同样随 `go test -count=1 ./...` 与 race 运行，不新增门禁项，因此已在本节的本地与 CI 门禁里：`internal/testutil/fakeupstream` 下各版本的 `TestDriftFakeResponsesMatchTheRealSamples`（fake 响应的字段集合与类型必须与该版本最新真实样本一致）、`TestEndpointTableIsCompleteAndHonest`、`TestAlignmentReportIsCommittedAndClean`（对齐报告无未说明差异）、每个故障场景的回归测试、产物字节的 Plinth 交付检查，以及 `TestProductionBinariesDoNotLinkAnyTestutilPackage` / `TestOnlyTestToolingImportsTestutil` / `TestRuntimeImageBuildsOnlyListedCommands`（`internal/testutil` 下任何包都不进发布二进制和镜像，也不被生产包导入）。用法见下节「Fake 上游自检」。

### 自动化门禁说明
- **本节是发布前门禁清单的唯一真源**：`AGENTS.md`「验收要求」章节及
  发布操作均以本节为准，不得另行维护平行清单；
- 发布门禁认 fallback 链上任一路径的成功证据（见「CI/CD 流程总览」）；交付须核对最终待发布 `main` 精确 SHA 的 CI 结果；
- `gofmt` 格式检查与 `go mod verify` 不在门禁内：两者属格式/依赖完整性守门，不影响功能正确性，本地与 CI 门禁合起来覆盖 vet/test/race/build 已足以拦截功能性回归，需要时手动执行；
- 任一失败则中止部署，必须修复后重试；
- 单元测试配置：`vitest.config.ts`（默认 node 环境；需要真实 DOM 的组件渲染测试在文件头写 `// @vitest-environment jsdom`，用 `@testing-library/react` 渲染。工作台输入区的布局契约见 `src/components/studio/composer-layout.test.tsx`（#405 起：发送按钮右侧的设置齿轮、输入框下方只剩状态行）与 `composer-chips-405.test.tsx`（图片条的等宽两列与奇数条占一格、重复文字合并、截断时的完整内容，以及用途行共用的标签列与等宽三段控件）：jsdom 没有布局引擎，它们读渲染出的元素次序与类名，不读组件源码文本；设置页的 TAB、键盘与焦点见 `composer-settings-405.test.tsx`；真实像素位置仍由浏览器验收脚本负责）；
- 本地 Mock 栈（须显式设置 `PROVIDER_MODE=mock`、`AGENT_MODE=mock`，后者默认是 `live`；仅开发与测试，计划淘汰）按真实形态交付：图片是按宽高比和尺寸档程序化绘制的 PNG（长边不小于 768，颜色随提示词、标签含能力与序号，同一提交键字节相同）；3D 与处理 Offering 交付 Catalog 声明的全部格式（GLB、glTF、OBJ+MTL、STL、FBX、USDZ、3MF、贴图），字节通过 `internal/assets/local` 的交付检查，任务可以真正成功；冻结后 `minimum` 为 0 的条件必需槽位（如四视角编辑里没点名的视角）不交付，四视角编辑的来源（完整的四视角生成 Task）由 Mock 的只读依赖绑定投影解析，其他 `task_source_binding: provider` 来源在 Mock 栈上仍被拒绝；3D 约 8 秒、图片不到 1 秒，让进度和“已完成”提示可见。提示词含 `[mock:insufficient_balance]` 时 Provider 返回余额不足分类，含 `[mock:slow]` 时任务用约 20 秒逐步推进度，含 `[mock:duplicate_remote_id]` 时所有这类提交都拿到同一个上游任务 ID（#298）：第一个正常完成，其后的提交以 `submission_unknown` 和 Schema 文案 `upstream_job_conflict` 结束，服务不退出。含 `[mock:texture_padding]` 时结果内嵌贴图在 PNG IEND 后多 1 个对齐空格，由它（按上游任务或已存 GLB）转换出的文件也带同一张贴图，交付检查接受；含 `[mock:convert_rejected]` 时结果本身干净，但它的每次转换都带 IEND 后有真实尾随数据的贴图，上游完成并扣费后交付检查拒绝，用于复现免费取回与再次计费重试（#330）；含 `[mock:convert_rejected_once]` 时原转换任务的交付与重试同样被拒绝，之后的免费取回拿到干净文件并成功，用于复现取回成功后的状态（#330 第二轮）。含 `[mock:markdown]` 时 Mock Agent 不调用工具，分段流式回复一段固定的 Markdown（粗体切在两段之间，含列表、代码块、http/https 链接与 `javascript:`/`data:` 链接、`<script>`、`<img onerror>`、HTML 实体和图片语法；句中写了句柄时最后一行回显），用于对话 Markdown 子集与 XSS 的浏览器验收（#333，`scripts/test-chat-markdown-333.mjs`）。Mock Agent 按用户这句话的关键词选工具（3D/模型→`create_model_3d(_from_image)`，三视图→`create_three_view`，四视角→`create_multiview_images`（参考图取句柄、当前选中或随这句话上传的图），四视角加明确的编辑动词（编辑/修改/改成/换成/改为）且句中没有“生成”→`edit_multiview_images`（句中点名的正面/左/背面/右各带一条说明，没点名只改正面），换贴图→`retexture_model`，重拓扑/绑骨/动画→`process_model`，去背景→`remove_background`，记住/设定→`update_session_notes`，其余→`refine_image`），工具名、参数和批准路径沿用真实契约。图改图会读参考图：带蒙版的局部重绘只改蒙版透明的区域，其余像素与原图一致；同比例的参考图改色后交付（构图不变）；白底草图只当构图参考；去背景真的抠掉背景；图生 3D 的模型颜色随输入图的主色。用户话里列了“出 3 个天气：雪夜、正午、雾”这样的变体时，Agent 为每个变体各发一次 `refine_image`。Mock Agent 也遵守会话的 Agent 范围：2D 模式下说“做个 3D 模型”（或 3D 模式下说“修改这张图”）得到“当前模式不允许这个请求”而不是工具调用，自动模式照常。Mock Agent 的收尾句按工具结果写：生成类工具执行过的步骤返回 JSON 结果；服务端没提交就拒绝的步骤（没为该领域选模型、本轮次数上限等）只返回一句文字，这时以 `mock_failure_summary`（“这一步没有完成：…”，按该轮语言）收尾，不说已完成；只保存了设定摘要的一轮以工具自己的确认文字收尾（#251：未选 2D 模型时不得回复“图片任务已完成”）。这些记号和关键词只在 mock 适配器里生效，live 配置不会构造它们。
- **CSP 门禁分两半，缺一不可**：门禁一
  `internal/transport/webui/shell_csp_test.go` 以 `os.DirFS("../../../web")`
  挂载生产真实 shell（不用内存副本，模板改动必须直接触发断言），断言响应头
  `script-src` 含按响应内容算出的脚本 `sha256`；其中
  `TestRealWebShellScriptIsCoveredByCSP` 直接读 `web/index.html`，守住真实
  shell 只能有**一个内联**脚本、且外链脚本必须同源（引入 CDN 脚本须先在
  Schema 显式声明来源）。门禁二 `scripts/smoke/smoke-l0-browser-boot.sh`
  用真实浏览器加载页面，验证 CSP 未拦截且工作区可渲染——单测只证明头里有
  哈希，不证明浏览器真的执行了该脚本。两半都在 `go test` 与发布后 L0 冒烟内，
  缺门禁二就会漏掉"头看着对、页面实际是白屏"这类故障；
- 以下安全不变量已由 Go 测试固化为门禁，改动相关代码须一并通过：
  `internal/app/compose_environment_test.go`（compose 注入的环境变量必须
  真的有代码读取，防死配置复发）、`internal/transport/httpapi/all_tasks_scope_gate_test.go`
  （`generation.AllTasks()` 只能在显式权限判断之后出现，防跨 owner 越权读）、
  `internal/administration/*_test.go`（最后一个管理员保护、邮箱身份校验）；
- `dev-test` 验收账号与密码只从测试栈 `runtime.env` 读取，不在仓库文档或命令
  输出中复制；
- 部署之后，需要覆盖验证 `MeshyAI Provider 以外` 的自定义接入功能链路。

### Fake 上游自检（#96）

开发阶段的零成本、离线、可重复自检：不付费调用 Tripo、Meshy、Hyper3D、LLM 网关、图像网关（OpenAI、Gemini、Jimeng、百炼）或抠图服务，也不用 Mock 绕过 Adapter。fake 不进入 `prod` 或自部署栈，也不替代真实付费验收（L2 与真实模型验收仍按 `scripts/smoke/README.md`）。设计与边界见 `docs/architecture/00-overview-notes.md`「Fake 上游服务」。

- **dev-test 的 fake 上游形态（#219）：** `dev-test`（`"data": "ephemeral"`）缺省以 fake 形态发布：同一 Compose 项目里另起 `fake-upstream` 服务（`Dockerfile.fake-upstream` 构建的独立镜像，运行镜像不含 fake），`docker-compose.go-fake-upstream.yml` 把全部 Provider 与对话模型连接指向它、密钥换成 fake 密钥。运行设置 `UPSTREAM_SHAPE=fake` + `FAKE_UPSTREAM_ORIGIN` 打开两项只在 fake 形态生效的放宽：fake 产物主机 `fake-assets.example.test`（保留 `.test` 名，从不解析）加入 Tripo、Meshy、Hyper3D、Jimeng Offering 的 `asset_hosts`，并由连接传输层映射到 fake 服务（与 `TestFakeUpstreamStack` 测试二进制相同的做法，Tripo 原生处理的公网 HTTPS 校验不放宽）。服务启动时 fail-closed 校验：任一连接未指向 `FAKE_UPSTREAM_ORIGIN`、任一密钥不是 `fake-` 密钥、`LLM_CONNECTIONS` 非空，或 origin 不是单标签服务名/回环/私有地址，都拒绝启动（`internal/app/upstream_shape.go`）。真实形态须 `release-env.py release dev-test --live-upstream` 且 `ART_AI_LIVE_ACK=1`，并在当次对话取得用户同意；`prod` 永远是真实形态。

- **整栈一条命令：** `python3 scripts/smoke/smoke-fake-stack.py`（可加 `--only balance,chain,meshy,hyper3d,images,tripo,project,agent,plan-checkpoint,concept-candidates,reroll,visual-anchors,preferences,faults`、`--keep --work DIR`；`--preferences off` 用同一 revision 关闭偏好，供 #238 改动前后对比）；#242 的 `concept-candidates` 场景验证开放 2D 请求先画 3 张草图并用带缩略图的方向卡收敛、答卡后继续 `refine_image`，以及计划候选展开与同回复并行 3D 候选；`reroll` 场景验证「再来一个」重放冻结输入换种子、同 `Idempotency-Key` 复用与手动模式 202 待批准，全程 fake；`--only agent-quality` 的请求集含 `3d-multistep-rig-checkpoint` 与 #242 的开放概念/候选案例，报告记录返工、修订、检查点状态与成功率，用于 base/分支 fake 轨迹对比（不作为自动回退门槛）。它构建并启动 `cmd/fake-upstream`，再以 live 模式启动本机隔离栈（端口 19410/19411，可用 `FAKE_STACK_FAKE_PORT`、`FAKE_STACK_PORT` 改），栈的 `TRIPO_BASE_URL`、`MESHY_BASE_URL`、`HYPER3D_BASE_URL`、`LLM_BASE_URL`、`OPENAI_BASE_URL`、`GEMINI_NATIVE_BASE_URL`、`JIMENG_BASE_URL`、`DASHSCOPE_BASE_URL`、`MATTING_BASE_URL` 指向 fake，逐项核对：Tripo、Meshy、Hyper3D 的余额面板；Tripo 生成 → rig-check → rigging → animation、segment → complete 走到 SUCCEEDED；Meshy 文生 3D（preview + refine）→ remesh → rigging → animation、retexture、convert；Hyper3D 文生 3D → Bang → texture（本地模型 + 参考图；链路里的 Rodin 模型选 `texture_mode=high`，因为展示档的 6144² 贴图超过 Texture 上传的 4096 上限；另核对交付的 PBR 包随请求变化：展示档的 6144² 与三角面上限、游戏角色 17,440 个三角面与 2048²，#303），Tripo 的图生 3D、splat、multiview 与 edit、两种 Smart Segmentation、decimate，OpenAI、Gemini（Nano Banana 3）、Jimeng、百炼的文生图与图生图、抠图，必需槽位、字节大小与 SHA-256、交付头都通过；Agent 对话 → 工具调用 → 批准 → 3D 任务 → 回复；#240 项目继承（项目内定稿图提升为标准形象与风格参考，同项目新会话继承风格指南与默认用途，项目参考图经服务端复制进冻结输入，结果 `style_sources` 与回复点名引用的资产，删除项目资产后原 Task 产物仍可下载）；#251 制作计划检查点（预算计划卡、服务端检查点未通过时停住下一步、`revise_processing_plan` 在已批准预案与预算内插入/替换/跳过/重试，fake 计划卡与检查点状态进入报告）；#247 视觉预算（六候选联系表、同回合参考图不被挤掉、inspect_image 局部裁剪、自检渲染 high detail）；#250 视觉锚（风格锁单份进入系统提示、确认卡同意/拒绝、未确认直接写入被拒、句柄引用解析、锚点自动带图、单图上限保留锚点并列出被丢句柄、Meshy retexture 携带风格参考）；#241 偏好（一条消息四个候选、选用与带原因的否决、下一轮 fake `prompt_from_preferences` 的 prompt 含已选/已否方向、压缩后仍在、编辑替换旧文本、删除后不再注入、第二 owner 全部 404）；故障场景（`insufficient-balance`、`key-quota`、`task-failed`、`artifact-corrupt`、`artifact-404`、`artifact-expired`、`artifact-expired-stuck`）下各家公开 Task 的终态与错误 class：`artifact-expired` 只过期一次的 Tripo、Meshy、Hyper3D 任务在重取时拿到新 URL 自愈为 SUCCEEDED，`artifact-expired-stuck`（更新之前发放的 URL 全部过期，fake 在 `POST /fake/control/renew-artifacts` 后发新 URL）进入 FAILED `upstream_unavailable` 后由免费的结果取回交付，Jimeng 的一次性 URL 取回返回 409。全程只用回环地址和随机临时目录，不读取任何真实 Key，不访问 dev-test 或 `prod`。其稳定子集是 §2 第 11 项门禁「fake stack」（#218），每次结束都核对栈日志里没有回环守卫的拒绝记录（`zero real upstream requests`）。
- **在 dev-test 的 fake 形态上触发失败路径（#301）：** 整栈上浏览器、脚本和 Agent 只接触 Plinth，Adapter 不带 `X-Fake-*` 头、密钥固定为 `fake-test-key`，所以头和 `fake-<场景>` 密钥选不了抠图 fake 的失败路径。抠图 fake 另从上传图片自带的标记读该文件的故障：文件头里的 `fake-file-faults:<故障>[,<故障>...];`（故障词 `rejected`、`failed`、`gpu_oom`、`renamed`，同 `X-Fake-File-Faults`）；标记写在输入里，没有控制端点与全局计数，并发批次互不影响，不带标记的图片不受影响，生产 Adapter 没有为此新增分支。`python3 scripts/release-env.py smoke dev-test -- python3 scripts/smoke/smoke-fake-faults.py` 对 fake 形态断言 #284 的部分成功提示与 #299 的显存不足失败的公开投影（文案取自公开 Schema），本机用 `python3 scripts/smoke/smoke-fake-stack.py --only matting-faults`；`python3 scripts/smoke/fake_faults.py picture <文件> --fault failed` 写出手工上传用的带标记图片。取舍、断言清单与限制见 `scripts/smoke/README.md`「Fake 故障冒烟」。
- **D 类恢复链重放：** `python3 scripts/smoke/replay-recovery-on-fake.py`（`--keep --work DIR` 保留现场）。它先用 fake 栈生成来源 Task，再对隔离夹具运行 `run-controlled-acceptance.py` 的 `chain`、`lost-response`、`formats`、`image`（中间 Rigging 失败与显式重试、受理后丢响应与对账、缺格式补齐——来源由 Key `fake-partial-formats` 的栈生成，两个缺 STL、3MF 的 Meshy retexture——以及不到达上游的图片本地 wire 故障），不依赖真实 Meshy 余额，也不替代真实上游验收。端口默认 19412（`FAKE_RECOVERY_PORT`）。
- **手工使用 fake：** `go run ./cmd/fake-upstream -addr 127.0.0.1:19000`，把 `TRIPO_BASE_URL=http://127.0.0.1:19000/tripo/v3`、`MESHY_BASE_URL=http://127.0.0.1:19000/meshy`（Meshy Adapter 自己追加 `openapi/v1`、`openapi/v2`）、`HYPER3D_BASE_URL=http://127.0.0.1:19000/hyper3d/api/v2`、`LLM_BASE_URL=http://127.0.0.1:19000/openai/v1`、`OPENAI_BASE_URL=http://127.0.0.1:19000/openai/images/v1`、`GEMINI_NATIVE_BASE_URL=http://127.0.0.1:19000/gemini/images`（Nano Banana 3，Offering 追加 `v1beta/models/<模型>:generateContent`，#1119；`gemini/images/v1` 的 OpenAI 兼容出图夹具自 #1124 起没有 Catalog Offering 使用，只作契约测试夹具）、`JIMENG_BASE_URL=http://127.0.0.1:19000/jimeng`（Adapter 追加 `api/v3`）、`DASHSCOPE_BASE_URL=http://127.0.0.1:19000/bailian/compatible-mode/v1`、`MATTING_BASE_URL=http://127.0.0.1:19000/matting`（Adapter 追加 `api/v1`）交给栈，任意 Key 都被接受。Key 以 `fake-<场景>` 开头或请求头 `X-Fake-Scenario: <场景>` 触发故障（`go run ./cmd/fake-upstream -help` 列出场景）。要让 Agent 调用工具，在用户消息里写 `[[fake:tool:create_model_3d {"prompt":"a cube"}]]`。#241 的 fake-only 约定 `[[fake:tool:refine_image {"prompt_from_preferences":true}]]` 会读取系统消息里 `<<<PREFERENCES>>>`/`<<<END_PREFERENCES>>>` 之间的偏好条目并生成 `refine_image` 的 prompt（无标记时为空），只用于测试工具，不是真实上游契约。栈要走 Tripo 原生处理（rigging、segment、complete）需要把 fake 产物主机映射回 fake：本机整栈脚本用 `internal/app` 的 `TestFakeUpstreamStack` 测试二进制承载，部署栈用上面的 fake 上游形态（`UPSTREAM_SHAPE=fake`）。
- **dev-test 的「真实对话 + fake 生成」混合形态（#416）：** `python3 scripts/release-env.py release dev-test --live-chat` 发布同一套 fake 上游，但 `docker-compose.go-mixed-upstream.yml` 只覆盖生成侧：全部生成 Provider 与密钥仍指向 fake，对话连接（chat.agent 的 `LLM_*` 与 `LLM_CONNECTIONS`）沿用运行环境文件里的真实网关与真实密钥，运行设置 `UPSTREAM_SHAPE=mixed` + `FAKE_UPSTREAM_ORIGIN`。于是真实模型在 Plinth 的工具表上做决策（只花对话 token），出图出模型仍由 fake 承担、零生成费用。开关与 `--live-upstream` 互斥，且同样要求 `ART_AI_LIVE_ACK=1`：对话侧是真实付费调用，半配置（只给一个开关）拒绝发布。服务启动时 fail-closed 校验（`internal/app/upstream_shape.go`）：生成侧任一连接未指向 fake 或密钥不是 `fake-` 密钥即拒绝；对话侧每个声明的连接都必须是真实网关——地址、密钥与模型都有值，地址不能是 `FAKE_UPSTREAM_ORIGIN`，密钥不能是 fake 密钥——否则拒绝，避免「以为在跟真实模型对话、其实打到 fake」或把 fake 密钥发给真实网关。smoke 脚本把它当成非 fake 形态：`upstream_shape.py` 报 `mixed`，两个门禁都要求 `--live` 与 `ART_AI_LIVE_ACK=1`，`live-only` 的 L2–L5 直接拒绝（生成侧不是真的）。
- **官方对齐实测（付费，须授权）：** `cmd/fake-upstream-align` 的 `official` 子命令把脚本发给真实 API，每个付费端点只发一次最便宜的请求，没有 `-confirm-paid` 拒绝运行（拒绝时给出会发出的付费请求的数量与步骤名）；3D Provider 的 Profile（`tripo/v3`、`meshy/*`、`hyper3d/api-v2`）另须 Issue 声明（#1020）：`-live-issue N` 与 `-live-register 条目ID`（可重复；或 `ART_AI_LIVE_ISSUE`、`ART_AI_LIVE_REGISTER`），在 `-confirm-paid` 检查之后、读密钥与发请求之前由 `scripts/smoke/live_guard.py require --provider` 校验，缺失即拒绝并给出下一步；声明还绑定到所选付费步骤的端点与 API 版本（每个须在某个已声明、非 `real` 条目的端点内，Meshy v1、v2 不互相放行，拒绝点出步骤名；2D 步骤与免费探测不绑定；所选步骤只碰 Meshy 文生图、图生图端点（含其轮询与删除）时按 2D 例外不要求声明，夹带 3D 端点的免费探测仍要求），2D 与对话 Profile 不受此限；标 `OptIn` 的步骤（验收一轮新增的更贵请求，如 #540 的三家图片 Profile 与 #539 的 Hyper3D 真实一轮；以及已有真实样本、按「一个 API 只走一次」不再重发的付费请求，如 #932 即梦 Profile 的 `generations-b64`）不带 `-steps` 时不发，只有 `-steps` 点名才发；原始结果只写到工作树外的 0700 目录。脚本的表单步骤可以重复同名字段（每个值一个 part，如 Rodin 的 `image_label` 按图片顺序每张图一个）：运行记录按发送顺序保留同名字段的全部取值，`export` 逐个登记，不会因只登记最后一个值而在付费运行之后拒绝导出（#376；`hyper3d/api-v2` 的 `rodin-labeled` 三步用它试 `image_label` 的编码，含 1 次付费提交，须单独运行）。随后 `export` 离线导出脱敏样本、`fake` 对 fake 重跑同一脚本、`compare` 生成 `alignment-report.{md,json}`。需要真实产物字节时（例如拿官方交付的 3MF 测 Plinth 的归档隔离，#386）给 `official` 加 `-artifacts DIR`：目录须是已存在、绝对路径、0700、不是符号链接、在 `-worktree` 之外，运行前校验，不满足则一个请求都不发，只有 `official` 接受该选项。运行抓到的每个产物（轮询到终态后立刻取，官方链接约 5 分钟过期）流式写成 0600 文件 `<步骤名>-<序号>.<扩展名>`（序号按字段名排序，扩展名取自字节识别的格式，ZIP 容器再按链接路径补 `3mf`、`usdz`；已有同名文件不覆盖，新文件顺延为 `<步骤名>-<序号>-2.<扩展名>`；单个上限 1 GiB），文件名与 SHA-256 记入私有 bundle，运行结束逐项列出。取到却没存下的产物（状态不是 200、网络中断、超过上限）使运行以非零退出，本地写不出文件则抓完该步全部产物后停下，不再发后续付费步骤；缺省仍只记录状态、content-type、格式与大小。#386 的第三段脚本是官方一次运行的两个付费请求：按 Plinth 的生产默认参数生成多视图模型，再导出 3MF（按 Catalog 的原生计价约 75 积分），`-steps mv-upload-front,mv-upload-left,mv-upload-back,multiview-to-model,multiview-to-model-poll,convert-3mf,convert-3mf-poll -artifacts DIR`；它的请求体由 `TestAlignmentScriptSendsWhatTheAdapterSends`（`internal/providers/tripo`）钉在 Adapter 实际发送的内容上，上传按 `RequireVar` 串成一条链，缺任何一环都不会发出付费请求。这个脚本在 2026-11-19 经用户同意真实运行过一次（两个付费请求共 75 积分，取回的 3MF 复现了 #386 的拒收），对齐报告是 `internal/testutil/fakeupstream/tripo/v3/testdata/alignment-report-386.md`，脱敏证据是同目录的 `evidence-386-*`，根因与修复见 `docs/architecture/03-backend-modules.md`「归档拒收按规则命名，以及 Tripo 3MF 被拒的根因」。真实请求使用 dev-test 栈已有的 Key（按 `docs/deployment.md` 定位，不输出），每次运行前须在当前对话取得用户同意（`AGENTS.md`「上游接口与 Fake」）；采集必须在干净工作树进行。官方接口变更后重新实测，新版本新增目录，旧版本不动。
- **3D 端点链脚本（#539）：** `scripts/smoke/smoke-l5-meshy-endpoints.py`、`scripts/smoke/smoke-l5-hyper3d.py` 与 `scripts/smoke/smoke-l5-tripo-endpoints.py`（#567）用固定 Offering 走公开 `prepare / grants / tasks`，把 Meshy、Rodin 与 Tripo 的每个 3D API 功能各跑一次（链路、费用与上限、收尾见 `scripts/smoke/README.md`「3D 端点链脚本」）。默认连 fake：fake 形态目标不带开关运行并拒绝 `--live`，其他形态须同时给 `--live` 与 `ART_AI_LIVE_ACK=1`，缺一退出码 2；每个 POST 只发一次，超过 `--max-credits` 的步骤不发送。离线单测 `scripts/tests/test_l5_endpoints.py` 随第 10 项门禁运行；整链对 fake 栈用 `python3 scripts/smoke/smoke-fake-stack.py --only meshy-endpoints,hyper3d-endpoints,tripo-endpoints`（在全量运行里，不在门禁子集里）。对齐工具的 `hyper3d/api-v2` Profile 为真实一轮新增 `balance-usage`、`reject-seed-probe`、`rodin-text-quadpose`、`rodin-image-label-short`、`bang-upload`、`texture-images`，均为官方页面构造、待真实一轮定稿。
- **真实调用回灌 fake（#220）：** 经同意的 `official` 运行可同时设置 `ART_AI_UPSTREAM_RECORD_DIR`（工作树外 0700 目录）与 `ART_AI_UPSTREAM_RECORD_ACK=1`，逐次交换写入已脱敏记录；再用 `go run ./cmd/fake-upstream-align draft -records DIR -out DIR -name STEM` 离线生成样本草稿（candidate/policy/meta），人工复核后用于对齐 fake 与补回归测试。缺省关闭，只设一半或生产类环境标签会拒绝；设计与限制见 `docs/architecture/00-overview-notes.md`「可选上游记录与样本草稿」。正式程序自己也能录（#233，运行设置 `UPSTREAM_CAPTURE_DIR`，默认关闭，部署方在自己的环境里打开）：记录与脱敏规则实现在 `internal/wirecapture`（`wirefixture` 复用它，隐私扫描规则在 `internal/wirecapture/privacyscan`），写出的目录同样可交给 `draft`；见 `docs/deployment.md` 与 `docs/architecture.md`「可选的上游调用脱敏录制」。离线回归（对着 fake 栈，不发真实请求）：`go test ./internal/wirecapture/...` 与 `go test ./internal/app -run UpstreamCapture`。用户把现场发回来用诊断包（#234，`art-ai diagnose`，只读、先脱敏再按最终字节过隐私扫描，命中即不写文件）：解包后同样把 `captures/` 交给 `draft`，流程见 `docs/deployment.md`「收到诊断包后的处理流程」；其离线回归：`go test ./internal/diagbundle/...`、`go test ./internal/adapters/sqlite -run Diagnostic` 与 `go test ./internal/app -run Diagnose`。
- **新增上游 API 版本：** 新建同级目录（如 `tripo/v4`），带自己的实现、样本、`Profile` 与对齐报告，在 `registry.Versions()` 与 `Profiles()` 追加一行；不改旧版本目录。

### 1.0 验收脚本（`scripts/acceptance/`，#160）

`docs/acceptance-1.0.md` 中可脚本化的项有一套可复用脚本：已部署环境的免费 API 检查（`api_free.py`）、本机隔离 Mock 栈（`mock_stack.py`）、跨用户与管理员检查（`cross_user.py`）、Playwright 浏览器矩阵（`browser_matrix/`）和大 GLB 的 Chrome 抽查（`chrome_viewer.py`）。针对环境的脚本一律经 `python3 scripts/release-env.py smoke <环境> -- …` 注入地址与凭据，本机脚本自己起栈、用随机端口与口令；输出默认写系统临时目录，不进仓库。各脚本覆盖的验收编号、运行命令、耗时、在被测账号下创建的测试数据见 [`scripts/acceptance/README.md`](scripts/acceptance/README.md)。这些脚本不属于第 2 节自动化门禁，只是验收证据的来源；逐项结果仍记在 #1。

### 交付硬门禁

- 开发过程不触发 CI，合并不需要 CI（规则见「CI/CD 流程总览」），合并前要求受影响的小测试、code-review 与 Codex 审核（见 §3「合并条件」）。本项目的事实：钩子不纳入仓库，维护者本机的 `.git/hooks/pre-push` 默认不跑 `scripts/verify-local.py`，推送不会自动跑本地十项（下节的钩子安装脚本默认只预览）；证据（被测 SHA、命令与原始输出）写进该 Issue。推送以整个任务为单位：任务内的中间步骤只跑受影响的测试、不 push，整个任务写完并完成 review 修复后并入版本分支再推送；合并到 `main` 以整个版本为单位。
- CI 在 reviewer 发布轮里对版本的发布候选（版本分支的精确 SHA，规则见「CI/CD 流程总览」）触发，不是合并条件，也不按任务运行（P0 例外见该节）；主机 CI 这一级在 `dev-test` 主机 `<发布根>/ci` 的一次性 Docker 容器里跑完整门禁（`host-ci/gates` success），结果记录在发布跟踪 Issue。交付到 `dev-test` 以整个任务或版本为单位，任务内的中间步骤不交付，交付本身不要求主机 CI；同一精确 SHA 已有成功证据的不重跑，同一棵树（如合并提交与 PR head）也只算一次（`run.py` 预检，`--force` 才重跑）；门禁失败时先读完全部失败项并在本地修完，再重跑，不修一项跑一次。
- 进入 `prod` 预准备（阶段 4）前，本轮所有问题已在 `dev-test` 解决后，待晋级的精确 `main` SHA 须有（或按下条沿用）fallback 链上任一路径的完整门禁成功结果（全部测试与门禁，不按 diff 缩减）；这是发布门禁核对的完整 CI 证据，由 reviewer 发布轮在版本分支的最终候选上取得。之后按 `docs/deployment.md`「五阶段发布流程」阶段 4、5 预准备并经用户确认更新 `prod`，验收与门禁通过才打 tag 并发布 GitHub Release。
- 门禁因代码原因失败时不得放行；各路径的结果只称各自的结果（主机 CI 不冒称 Actions success，反之亦然）。旧 SHA、其他提交的结果、缺项或 skip 都不算；沿用默认成立、不重跑，是否适用由 reviewer 判断并在发布跟踪 Issue 的回填里写明依据（发布轮结束后的回填提交由发布门禁 Agent 在回执里写明依据），依据是下面两种之一：候选之后的提交只改非运行产物（口径同 `docs/release-gate.md` 的运行产物，脚本 `runtime_files`）时，沿用候选的 CI 结果（改了运行产物不能沿用，见「每版本一次」）；或提交与已有成功证据的提交 tree 相同（#957，发布门禁回执写明依据）。
- 发布到 `dev-test` 前，单个任务只要求受影响的小测试已通过，不跑本机 `--race` 全量，也不为此触发 CI（#1386）；版本分支的验收在 CI 之前做（#1423），合并后供晋级的那次发布须已有 fallback 链上任一路径的完整门禁成功结果；发布后照常做 L0、L1、L1 Agent 和相关验收。L5 真实能力回归（`scripts/smoke/smoke-l5-*.py`，入口 `smoke-l5-all.sh`，用法与费用见 `scripts/smoke/README.md`）会产生真实费用，不再每次发布必跑，只在用户当次同意后运行，验收报告逐项列出每个脚本的 PASS/FAIL/SKIP 结果，真实结果回灌 fake（`AGENTS.md`「上游接口与 Fake」）。CI 只作门禁，不承担部署。

### 本地统一入口与 pre-push 复用

`python3 scripts/verify-local.py` 执行上述标为本地的各项（十项，不含 race），运行前先安装本工作树依赖。它是手动入口，不是每个任务的必跑项（#1386）；可选的 pre-push 使用同一入口。`--force` 强制完整重跑，`--check` 只检查是否有可复用结果，不执行门禁，`--race` 额外执行仅 CI 的 race 项（可与前两者组合）。CI 仍独立执行标为 CI 的各项（`.github/workflows/ci.yml`），不读取本机凭据。

开发期窄测试（#876）：开发过程不运行 CI，race、全量 `go test ./...`、`pnpm build` 等问题会推迟到发布前才暴露，所以改动时按类型先跑对应的窄检查：改 Go 代码跑受影响包的 `go vet` 与 `go test`，涉及并发再加 `-race`；改前端跑 `pnpm lint`、`pnpm exec tsc --noEmit` 与相关 vitest；改依赖或构建配置跑一次 `pnpm build`；改共享接口、Schema 或公共组件，加跑直接调用方的测试；改文档或脚本跑 `scripts/tests` 相关项。这些是开发期自查，不是新增门禁，也不替代发布前的主机 CI。

凭据记录实际通过的门禁名。默认运行的凭据不含 race，`--race`（含 `--check --race`）不会把它当作已覆盖 race，而是完整重跑；`--race` 运行的凭据覆盖默认十项，之后的 pre-push 可直接复用。输出中的复用与完整通过行列出实际覆盖的门禁，未跑 race 时注明 race 项不在本次运行内（脚本输出写作 “runs in the host CI only”）。

同一克隆的所有 worktree 共用一个门禁队列：真正执行门禁前，入口在 Git 公共目录（`git rev-parse --git-common-dir`）下的 `artai-verification-queue/` 用 `flock` 取得 N 个槽位之一，门禁结束（成功、失败或中断）即释放，进程退出时由操作系统兜底释放。N 由 `ART_AI_VERIFY_SLOTS` 指定，默认 1；`0` 关闭排队。槽位全忙时输出一行 `[verify] gate queue: ... waiting for another worktree's gates`，并列出各槽位当前持有的 worktree，取得后输出等待时长。只有执行门禁才排队：可复用凭据命中、`--check` 和仅删除分支的 push 不等待。排队期间输入监测与 stat 守卫持续生效，等待中修改了输入同样不保存凭据，push 仍按原规则校验；`ART_AI_VERIFY_SLOTS` 只影响调度，不计入凭据环境摘要。原因：多个 worktree 同时 push 时机器负载可达 40–60，Go 测试（尤其 `--race`）会因资源争用超时或出现 SQLITE_BUSY，失败后又要重跑整轮；排队不改变门禁集合、命令与 CI。

只有本工作树完整成功、24 小时内且输入未变的结果可复用。输入包括源码和相关未跟踪/忽略文件的实际字节、门禁定义、依赖、工具链和环境；仅保留最近一次成功凭据，位于当前 worktree 的 Git 私有目录，不提交也不写入共享台账。输入和环境只保存摘要，不复制配置值或密钥；入口输出各项及整轮耗时。同内容提交可复用，push 还须逐个核对分支 tip、实际文件字节和当前工作树，不能依赖会忽略修改的 Git 标记。不同 worktree、不同 tip、失败、部分结果、过期、无法确认的输入或运行中变更均不能证明可复用；缺少可靠指纹时完整执行所选门禁且不生成可复用凭据。输入不匹配的 push 拒绝，不能用当前工作树测试别的提交。

当前可复用指纹支持 macOS 的标准工具链，并绑定实际 Xcode SDK、Go/Node/pnpm 安装和依赖；其他平台或无法枚举的自定义外部编译/加载配置走完整检查且不保存复用凭据。Git 为 hook 添加的默认工具目录，经安装路径及工具解析校验后从 PATH 前缀移除，指纹与实际门禁使用同一路径；自定义目录或工具遮蔽不复用。运行期间由原生文件事件监测源码、本地依赖目录及缺失外部配置路径的瞬态增删，结束时须收到标记事件并排空当前事件批次；监测不可用、异常或发现变更均不产生复用凭据。缺失外部配置只监测其目标路径及尚缺的上级目录，其他桌面配置的更新不使凭据失效；已纳入输入的目录仍按完整目录检查。仅忽略已识别的 pnpm 根目录写权限探针和声明的生成目录，文件及外部输入树仍核对字节、inode 与变更时间。本地类型检查禁用增量结果以避免旧缓存影响检查；构建产物和有明确生成契约的缓存不作为源文件。复用是受信任本机的重复工作优化，不是抵抗恶意篡改机器或测试缓存的证明。门禁失败继续阻止推送；独立审阅和适用发布/回归不减免；CI 不可用时的替代证据见上文「主机自检替代 CI」。

pnpm 的 package-manager store 仅按 CLI 明确返回的路径绑定；返回空值、`undefined` 或 `null` 时不能证明运行时存储，不猜测 HOME 下的共享缓存，正常完整执行所选门禁但不生成复用凭据。`--check` 此时仅报告不可复用，pre-push 仍完整执行本地各项和原提交校验；没有减少门禁或忽略已绑定外部输入。

Hook 安装默认只预览：`python3 scripts/install-local-verification-hook.py --dry-run` 输出有效 pre-push 文件的精确差异。先执行 `python3 -m unittest discover -s scripts/tests -p 'test_*.py'` 验证相关兼容性，再用 `--apply` 激活；重复激活必须为 unchanged。安装器仅替换已识别的 Plinth 门禁块，保留其他 hook 字节、顺序和 stdin；遇到未知/损坏块拒绝改写。原子替换使已经运行的 hook 继续使用原文件。共享 hooks 仅调用已跟踪且声明兼容协议的新入口；旧 worktree、未跟踪或不兼容的草稿继续执行 hook 内置的原七项完整检查。

监控器输出最终结果后须等待传输完成再退出；提前退出、传输错误、超时、协议异常和真实输入变更仍拒绝复用。输出仅含固定原因码，不包含文件名、配置内容或凭据。诊断时区分确定性复现与历史推测：只有旧日志中的“未 clean”不足以判定具体原因；不能用后续测试通过反推某次历史失败已经定因。

回退先用 `python3 scripts/install-local-verification-hook.py --uninstall --dry-run` 预览，再加 `--apply` 恢复原完整七项门禁块；不关闭检查、不改动其他 hook。相关回归证明安装/重复安装/恢复、前置 hook 拒绝与无新脚本工作树的七项失败传播；实际激活记录与复用耗时放在关联 Issue。

### 本机轻量钩子（#1232）

同一个安装脚本另管两个可选的轻量区块，各有自己的起止标记，按钩子名单独安装、单独卸载：`python3 scripts/install-local-verification-hook.py --light pre-push` 与 `--light commit-msg` 默认只预览精确差异，加 `--apply` 才写入，重复安装为 unchanged；再加 `--uninstall`（同样先预览、后 `--apply`）只移除该区块。不带 `--light` 时脚本只处理上节的完整门禁区块，行为不变。

- `pre-push` 轻量区块：对本次推送里每个不同的本地 tip 运行一次 `scripts/check-public-tree.sh <sha>`（`AGENTS.md`「推送前检查」针对已提交内容的形态），任一不通过即拒绝推送；只删除分支的推送不检查。它只检查每个被推送 tip 的树，不看未提交的工作树内容，也不逐个检查 tip 之下的中间提交：不通过时要改写未推送的提交本身（amend 或 rebase）把内容拿掉，再追加一个提交只会让 tip 通过，先前那个提交仍会一并推送。推送的 ref 不指向提交（指向 tree 或 blob 的 tag）时没有提交树可查，区块提示「does not point to a commit」并拒绝推送：把该 ref 改指向提交，或人工检查该对象后卸载本区块再推送。
- `commit-msg` 轻量区块：只调用 `scripts/check-commit-message.py`，判定口径（尾注位置、closing 关键字的写法、注释行与 scissors 行、合并与 autosquash 提交）以该脚本的说明为准。要点：消息末尾须有独占一行的 `Issue: #N` 尾注；closing 关键字后接 Issue 引用即拒绝，`fix:`、`fix(scope):` 前缀不受影响；合并提交与 `fixup!` 提交不要求尾注、仍查 closing 关键字；`amend!`、`squash!` 提交按 autosquash 保留下来的正文判定；revert 提交须带尾注。
- `commit-msg` 的覆盖范围：git 只在 `git commit`（含 `--amend`）、`git merge` 与交互式 rebase 的 `reword` 时运行它；`git revert`、`git cherry-pick` 与 rebase 里 pick、squash、fixup 重放或并入的提交不经过它，这几类提交的尾注与 closing 关键字仍靠人工核对（之后 `git commit --amend` 时钩子会运行）。
- 与已有 `commit-msg` 钩子并存：轻量区块插在 shebang 行之后，先于已有内容运行，看到的是已有内容改写之前的消息。已有钩子若会补尾注（如自动补 `Issue: #N`），请先卸载轻量区块或改由该钩子补写。
- 两个区块只调用当前 worktree 里已跟踪的脚本。hooks 目录由同一克隆的所有 worktree 共用，旧分支的 worktree 里没有这些脚本时输出一行提示并放行。
- 与完整门禁区块的关系：互不依赖，可只装其中任一个，也可同在一个 `pre-push` 里。轻量区块不调用 `scripts/verify-local.py`，不运行本地门禁项，不改变「交付硬门禁」所写的本机 `pre-push` 默认不跑 `scripts/verify-local.py`。区块插在 shebang 行之后，区块外的字节、顺序与文件模式不变，`pre-push` 的 stdin 先存临时文件再回放给后续内容。钩子文件不存在时由安装器新建，卸载后留下只有 shebang 的文件、不删除；只支持 Bash 钩子，遇到非 Bash 钩子、符号链接，或被改动、重复、不认识的同名标记，拒绝改写。
- 耗时与激活：`commit-msg` 检查一次不到 0.1 秒，公开树检查每个 tip 数秒；实测值与实际激活记录放在关联 Issue 与 PR。钩子不纳入仓库，是否在本机激活由维护者决定。

## 3. 部署与回归流程

本节步骤是五阶段流程中阶段 2、3 的执行细节；细则与未实现部分见 `docs/deployment.md`「五阶段发布流程」，这里只对齐三点：

- **合并条件**：不要求 CI；GitHub 上的 Codex 应用对当前 head 的审核已完成、无未解决发现（PR 转 ready 时自动审核，或评论 `@codex review`）。
- **回归顺序**：全部 Issue 并入版本分支后，先做完本机预检、整体 code-review 与 Codex 审核并修完发现（§2「CI/CD 流程总览」阶段③），再发布 `dev-test`（`--branch`），先跑 fake 一轮（自动 L0、L1、L1 Agent 加 `docs/regression-matrix.md` 本次相关行）；fake 有遗漏才跑真实 2D 一轮（真实对话经 `--live-chat` 发布，真实 2D 生图只经脚本级成对开关 `--live` 加 `ART_AI_LIVE_ACK=1`，不经发布命令，发布命令没有只开 2D 生图的真实形态；入口是脚本直连 `dev-test` 可达的模型网关，每个差异只走一次真实），补全 fake 后复跑 fake 回归，之后继续 fake；3D 只补 fake，真实 3D 须当次同意。
- **模型探测兜底**：真实 2D 一轮的对话模型不通时，从网关当前模型列表里按该测试路线对应的模型系列做极小的对话探测，用第一个能通的；全部不通则退回 fake，并记为测试缺口「真实 2D 回归本次未覆盖」，须补测，补齐前不进入阶段 4；写明选用的模型与原因。工具是 `scripts/smoke/chat_probe.py`（#734，`scripts/smoke/README.md`「对话模型探测兜底」）；未覆盖时交给门禁的 `real_2d.coverage` 写 `not_covered`，门禁判失败（`docs/release-gate.md` ⑥）。

0. `dev-test` 默认每次发布都是全新数据（环境文件 `"data": "ephemeral"`，#28）：发布不做备份，冒烟与相关验收都从空库开始，只存在运行环境引导的管理员测试账号；Agent 专用账号由 `release-env.py release dev-test` 在发布成功后自动运行 `scripts/smoke/ensure-agent-account.sh` 经管理接口重新创建（#215，见 `docs/deployment.md`「授权与运维边界」），随后同一命令自动跑 L0、L1、L1 Agent 并写机器报告（#411，见 `docs/deployment.md` §4「机器冒烟报告」）；数据由测试流程按真实用户流程自己创建；`prod` 不适用。
1. 本地代码修改完成；
2. 在待合并 head 上跑完受影响的小测试（§2「开发期窄测试」），完成独立审核；
3. 将 Issue 分支并入版本分支并推送，验收与 CI 通过后合并版本 PR 到 `main`，以 `main` 的精确提交 SHA 生成不可变
   镜像标签；生产不得部署只存在于功能分支或未提交工作区的源码。版本分支发布 `dev-test` 验收前须做完 §2「CI/CD 流程总览」阶段③的本机预检与整体审查，单个任务只要求小测试；供晋级的版本候选的同一精确 SHA 须有完整门禁成功结果（fallback 链上任一路径，见 §2「交付硬门禁」），旧 SHA、缺项或有 skip 的结果不算；
4. `dev-test` 测试栈的普通 Go 发布不得重跑 ETL、不得改写
   `production/migration-ready.txt`。
   构建新镜像后，先执行
   `GO_PROD_PROJECT=<compose_project> scripts/cutover-go-production.sh preflight --image-tag <tag>
   --source-commit <main-sha> --no-build` 做隔离预检，再用
   `docker-compose.go-production.yml` 和 dev-test 的 Compose 项目名（环境文件 `compose_project`）更新
   唯一 Go 服务；严禁使用 `deploy.sh` 或 `--remove-orphans`；
5. 更新前记录旧镜像标签（`dev-test` 为 `"data": "ephemeral"`，不创建发布备份，见第 0 步）；新容器未能健康启动时恢复旧
   镜像标签。`prod` 的首次迁移另按
   `docs/production-migration-runbook.md` 执行，失败时必须恢复旧 Next；
6. 部署后执行与本次改动相关的无扣费端到端验收；`dev-test` 的 fake 形态发布由
   `release-env.py` 在发布成功后自动跑 L0、L1、L1 Agent 并写机器报告（#411，判定口径见
   `docs/deployment.md` §4「机器冒烟报告」），真实形态与 `prod` 仍按
   `docs/deployment.md` §6 手动执行；`dev-test` 测试栈的真实
   Provider 生成验收按 `AGENTS.md`「验收要求」的付费验收规则执行（2D 例外见「上游接口与 Fake」，其余须当次同意），按模型和资产链留证，
   测试操作者代点同意仅是测试期操作授权；产品的批准规则见 `docs/product.md`；
   `prod` 的真实付费生成须当次取得用户同意；写 Key、导入数据及 nginx/域名变更须用户明确决定；
7. 若依赖服务异常，先修复依赖服务并重新部署，再继续验收。LLM/生图依赖
   走 llms 正式服务器网关的 `/v1`（地址在 dev-test 运行环境文件 `LLM_BASE_URL`；不得使用历史 llms-proxy 端口），不限制客户端与
   模型；测试栈默认连接 `LLM_MODEL=qwen3.8-flash`（带版本号的模型名，不是无版本别名，网关换代时须手动改配置；2026-11-30 起，`prod` 相同；此前的别名 `qwen-max` 已被网关下线，Agent 不发送音频或视频）；第二连接 `LLM_CONNECTIONS=GPT`、`GPT_MODEL=gpt-astra`（无版本别名，网关自 2026-11-19 起解析为 gpt-6.2-astra，此前记为 gpt-6-astra；思考档位 low/medium/high/xhigh/max，默认 high；网关上它在 chat/completions 不能带函数工具，所以走 Responses 协议，Agent 回合可用，见下）。别名让上游网关升级版本时下游配置无需改动（#64）。请求走 OpenAI 兼容 `chat/completions`，profile 声明 `wire_api: responses` 的模型（`gpt-astra`）走 `responses`。思考参数按 Product Schema `chat.agent.thinking.model_profiles` 的模型前缀发送，`qwen3.8-flash` 命中 `qwen3.8` profile（`enable_thinking=true`，`reasoning_effort` low/medium/xhigh 三档，默认 `xhigh`；未声明上下文窗口，自动压缩按消息条数阈值触发），`gpt-astra` 命中同名 profile（`reasoning_effort` low/medium/high/xhigh/max 五档，默认 `high`；另声明 `omit_temperature` 与 `wire_api: responses`，#401）；其他中国大陆模型仍用官方最高档；上游
   测试凭据只从 `dev-test` 测试栈已授权的运行环境读取，不写入文档；抠图依赖为背景去除（matting）服务（接线地址见 dev-test 运行环境文件 `MATTING_*`）。

### 可控恢复与读屏验收

自然样本缺失时，使用 `scripts/smoke/seed-acceptance-fixture.py` 的只读预检及独立快照，再运行同版测试二进制。操作协议见 `scripts/smoke/README.md`；故障注入、真实出站、任务/Attempt/Grant/冻结输入、实际资产字节须分别留证。隔离进程结果不能冒称 `dev-test` 主实例故障结果，不能替代 §2 自动化门禁、L0/L1 或相关 L2。

真实读屏 smoke 应记录读屏器和语音服务版本、实际浏览器来源/版本、完整部署 SHA、键盘路径、读出的名称/角色/状态、焦点进入与返回，以及前后 Task/待批准数量。AX 树、自动审计和语音文本请求各有证据范围；没有实际音频时不得把空 WAV 或文本日志描述为可听回放。Tooltip 与 Dialog 叠层按实际 Escape 消费顺序验证，不能将首次关闭 Tooltip 误记为 Dialog 关闭失败。

## 4. 架构设计验收
- 改动必须符合 `AGENTS.md` 中的分层架构，不得跨层耦合；
- Provider 产品配置（参数、能力、UI 元数据、默认值、约束、标签、积分
  估算）唯一真源是 `internal/catalog/default_catalog.json`（Product
  Schema）；前端只消费其公开投影：`/api/v1/schema`、Provider discovery
  投影（扩展能力需显式 `projection=extended`）与 `task_history.labels`。
  禁止以任何形式重新引入平行的前端配置树（如已删除的
  `src/lib/providers/provider-config.ts`），禁止在 Handler、
  页面中建立第三份产品配置；
- Provider 接入参数、能力声明、UI 参数、默认值、约束规则必须在配置层收口；
- 页面层不得拼装上游 Provider 私有参数，也不得直连上游私有协议；
- 原生 API 与兼容 API 的任务必须统一走 `internal/generation`，Transport
  不得直接推进生命周期或写任务状态；SPA 从 Product Schema 获取兼容创建路由；
- 若发现历史异常架构代码，本轮应评估是否顺手重构，并补充必要测试覆盖。
- `internal/generation` 的 Provider 边界由特征化测试
  （`provider_private_context_test.go`）与内核分层门禁
  （`kernel_boundary_test.go`）锁定：门禁按路径段边界禁止直接 import
  `internal/providers`、`internal/adapters`、`internal/transport`、
  `internal/app`，扫描范围为 `internal/generation` 包目录当前 `*.go`
  （不含 `_test.go`，当前无子包）；它只证明直接 import 隔离，不证明不存在
  间接依赖或标识符级 Provider/格式分支。边界语义见
  `docs/provider-schema-architecture.md`。§2 门禁命令不变。

## 5. 分层设计要求验收

### 5.1 Provider / 专属配置 / 适配层
- Provider 的接入地址、Token、API Key 等安全配置必须放在 `.env`；
- 适配层只负责兼容上游协议，不承载页面逻辑与中间件逻辑；
- 专属配置层必须体现模型能力差异，不允许把差异硬编码在页面里；

### 5.2 核心业务层 / 任务管理 / 缓存
- 任务状态推进必须统一由任务管理层收口；
- 上游成功不等于最终成功，必须在缓存落盘后才可对外暴露 `SUCCEEDED`；
- 缓存命中应可观测，二次访问必须优先使用本地缓存；
- 3D Offering 按当前官方协议逐项核对可导出格式；上游一次不提供全部格式时，由 Provider 私有补全步骤取得。对每个实际返回的必需格式核对本地 READY、字节、大小和二次读取；一项失败不能借其它格式满足最低数量而把 Task 判成功。转换步骤按当前 Offering、Product Schema 的批准策略及会话批准模式执行：需要真人决定时，必须先为冻结输入取得对应批准 Grant；由策略批准的步骤须保留其批准来源。处理面板直接执行的步骤遵循产品规则中的确认项。
- 对新旧 3D 模型下载字节及压缩包展开内容检查绝对上游地址和未缓存依赖；断开上游后再次通过本服务下载。浏览器开发者工具的请求与响应不得出现上游 URL、签名、remote job ID 或私有检查点；前端 CSP、同源 URL 过滤和服务端内容检查均须生效。

### 5.3 中间件 / 统一接口 / UI
- 权限控制必须通过中间件或统一服务收口，不得在页面内分散判断；
- UI 只消费统一接口层与 Provider 配置；
- UI 展示的任务状态、参数、预览信息必须与统一任务接口保持一致；

## 6. 具体业务代码验收
- 所有新任务入口必须遵守当前付费执行准入：创建用户可见 `generation.Task` 前，输入须形成与 owner、session、offering revision、归一化输入和幂等键绑定的 `PreparedInput`，并取得与该冻结输入绑定的已批准 ExecutionGrant。批准可由真实用户作出，也可由 Product Schema `application.chat.approval_policy` 所声明的会话批准策略作出；策略仅在当前模式和能力允许时批准。Prepared hash 仅标识输入，不等于批准；不得以旧 legacy POST、旧 UI 参数或 `request_consent` 提示绕过此门禁。批准模式与人工决策边界见 `docs/product.md` §6。
- `/api/v1/tasks` 的列表与详情应来自 Generation 的统一任务事实，返回稳定 task ID、session（存在时）、capability/offering/provider/model 标识、公开状态/进度、版本时间、经白名单投影的失败信息、READY 资产和资源状态。输入、provider 私有上下文、原始上游响应、密钥、Attempt/调度内部字段不得作为通用 `providerData` 或任意 `params` 返回；公开字段必须由明确 DTO/Schema 投影控制。
- 任务历史必须按当前 principal 的 owner scope 查询，分页/筛选从服务端执行；验证他人任务与资产拒绝访问。历史记录是只读投影，重新查看不能创建付费任务。
- 新增/修改 Provider 后，按 Offering 输入契约验证上传、格式、数量和大小边界；资产下载/代理需核对 owner、READY 状态、正确 `Content-Type` 与实际字节；Schema/public projection 不得暴露服务端 configuration 或 Provider secrets。
- `SUCCEEDED` 任务的 required 资产须 READY 且可通过受控链接下载；可选资源状态独立展示，不把可选资源失败伪装成任务失败。缩略图字段按 Offering/Schema 声明，不能要求旧 Next 页面固定存在 `thumbnailUrl`。
- 任务详情展示的模型、参数说明和展示文案必须来自公开 Schema/任务投影；不得回显原始 JSON、上游私有字段或 `[object Object]`。只显示实际公开、且当前调用方有权读取的数据。

## 7. 状态机验收
- Generation 公共任务状态按现行契约验证：`QUEUED → RUNNING → MATERIALIZING → SUCCEEDED`，并覆盖 `FAILED` 与 `CANCELED`；合法重试/恢复可按内核转换规则回到可调度态。旧 Next.js 的 `PENDING / IN_PROGRESS` 与客户端 `TaskTracker` providerId 轮询规则不是当前 Go 任务状态机，不作为验收标准。
- Chat 中待批准或已受理、尚未完成的 Agent 生成调用可处于 `WAITING_TASK`，这是 Chat turn 状态，不是一个已创建的 `generation.Task` 状态。批准前不得出现该次收费 Task；批准后恢复同一受理操作并沿统一 Generation 生命周期创建/观察 Task。拒绝不得产生任务。
- `SUCCEEDED` 只在上游已完成且 required 产物已下载、校验并持久化后成立；上游完成到资产物化之间必须保持 `MATERIALIZING`。模糊提交结果不得盲目重复付费提交，恢复沿原 Grant/幂等身份继续。
- Observation、轮询/回调、租约恢复和终态应由 Go Generation/调度器统一管理。前端不按 Provider ID 自行选择轮询器；任务列表、详情、事件/SSE 与资产接口必须对应同一稳定 Task ID 和状态版本。
- UI 任务状态消费公开 Product Schema 的 `task_states` 与统一 API 投影；不得在页面重建第二套 Provider 状态枚举。覆盖成功、失败、取消、素材物化、未授权拒绝、重放和跨 owner 读取拒绝，确保列表/详情/历史状态一致。

## 8. UI 验收
- 功能页面必须 200 正常加载；
- 参数面板中 Schema 声明可编辑的字段必须可交互；显式 `readonly` 的固定值只展示实际有效值，`hidden` 字段不展示；打开面板不能产生参数写入或新任务；
- 提交后任务必须成功进入统一任务链路；
- 任务完成后预览、下载、详情入口必须可见且可用；
- 侧边栏菜单入口必须可点击且跳转正确；
- 多 Provider / 多能力场景下，页面展示必须跟随 Provider 配置变化；
- 不得在 UI 暴露上游私有字段、英文原始结构或不可读对象。

## 9. 错误处理验收
- 面向用户的错误消息必须是中文；
- 参数校验错误必须可读、明确，例如：文件格式不支持、数量超限、大小超限；
- 不得把上游原始英文错误、内部堆栈、私有实现细节直接暴露给前端；
- 输入被 Schema 约束拒绝（参考图超大、像素超限、宽高比、无法读取等，#288）时，HTTP 400 的 `detail` 是 Schema 原因并带 `user_facing: true`，界面显示该原因而非通用「请求参数无效」；没有该标记的 `Detail` 与内部原因仍只进日志。回归：`internal/transport/httpapi/domain_error_reason_test.go`、`internal/app/input_refusal_http_test.go`、`src/components/workspace/canvas-refusal-reason.test.tsx`；
- 异常场景要验证：
  - 未登录；
  - 无权限访问他人任务；
  - 参数非法；
  - 上游 API 失败；
  - 缓存下载失败；
  - 轮询超时 / 状态异常；

## 10. Base UI 组件设计要求验收（避免 `@base-ui/react` 已知问题）

### 10.1 Select 场景
- 页面不使用浏览器原生 `<select>` 弹层；列表选择统一用 `src/components/ui/option-select.tsx`（`OptionSelect`，基于 `components/ui/select.tsx`）；
- `SelectValue` 不能作为“选中后显示文本”的唯一来源；`OptionSelect` 已按 value → label 映射渲染触发按钮，新写法沿用它；
- 选项和文案仍从 Schema 读：值为空时显示 Schema 文案占位，不在组件里写死文字；
- 生成参数里的像素尺寸选项按 Schema 模板 `ui.studio.params.size_option` 同时显示分辨率和比例（如 `3840×2160 · 16:9`），“自动”、比例和命名尺寸保持原文；

### 10.2 日期输入场景
- 页面不使用原生 `<input type="date">`；日期统一用 `src/components/form/schema-date-field.tsx`（`SchemaDateField`，内部为 `components/ui/date-field.tsx` 的弹层月历）；
- 值仍是本地日期 `YYYY-MM-DD` 字符串，空串表示未选；日期计算只用本地日期（`date-field-math.ts`），不经 `toISOString`；
- 日期不依赖原生日期输入，因此无需 Safari `onInput + onChange` 双保险；
- 开始/结束成对的日期筛选统一用 `dateRangeBounds(start, end)` 互相设上下限：开始日期不能选在结束日期之后，结束日期不能选在开始日期之前；

### 10.3 右键菜单
- 右键打开的菜单用 `src/components/ui/context-menu.tsx`（Base UI ContextMenu），触发区是被右键的那块区域本身（画布是 Konva Stage）；不用隐藏触发器去手工打开普通 `DropdownMenu`。普通 Menu 的浮层 `mouseleave` 会以 `trigger-hover` 关闭，打开动画即可触发，表现为菜单闪现后消失（#280）；
- 验收在 Chromium 与 WebKit 的真实浏览器里做：右键后停 2 秒、把指针移进菜单和子菜单都不关闭；选择命令、Esc、点击外部关闭；再次右键移到新位置；窗口角落不出界。画布的回归脚本是 `scripts/test-canvas-menu-inpaint.mjs`（本机 mock 服务，不用凭据、不付费）；

### 10.3a 画布图片内存（#287）
- 改动画布图片加载、缓存或图层删除/替换时，用 `scripts/measure-canvas-image-cache.mjs`（本机 mock 服务，Chromium，不用凭据、不付费）对比改动前后：每轮生成一张图、画一笔并离开画笔、超过 4 张时删最旧的图层，最后删除全部图层；输出每轮垃圾回收后仍存活的资产 `Image`/`createImageBitmap` 位图数及其解码尺寸估计（宽×高×4）、JS 堆、window/document 监听器数和 DOM 节点数。它是测量而不是门禁；平移帧间隔在无头 Chromium 下只作参考。

### 10.3b 大图工作台卡顿（#290）
- 改动画布绘制、画板导出、对话/版本条图片或资产预览时，用 `scripts/measure-image-heavy-workspace.mjs` 在用户规模（会话 A：20 轮出图 + 10 张 3840×2160 图层；会话 B：4 轮 + 9 张 2048² 图层）对比改动前后。服务同 §10.3a，另设固定的 `DEV_MOCK_USER`，让每次测量登录同一个用户；先 `PHASE=seed` 造数据，再复制服务的数据库与存储目录，让每个被测构建都从同一份副本启动后跑 `PHASE=measure`。默认用完整的无头 Chromium（有 GPU），`CPU_THROTTLE=4` 模拟较慢的主线程。输出打开会话 A 的耗时、图层位图（#291 起另列缩小显示副本 `layerReducedCopies`/`layerReducedMiB`）与页面 `<img>` 的解码尺寸、渲染与 GPU 进程内存、平移/缩放/对话滚动的帧间隔与主线程时间、一次发送期间的长任务，以及切到 B 再切回 A 的耗时。它是测量而不是门禁，本机结果不代表用户 Windows/Chrome 上的数值。
- 改动输入区附件、对话里已发送图片的显示或输入资产上传时，用 `scripts/test-composer-attachments.mjs`（#292）在 Chromium 和 WebKit 中回归：服务同 §10.3a（mock Provider、mock Agent、mock 登录，先 `pnpm run build`），`BASE=http://127.0.0.1:<端口> node scripts/test-composer-attachments.mjs`。脚本经接口写入一条 #292 之前那样带 data URI 的旧消息，再从输入区附一张 PNG 发送，检查：附加时不上传、发送时上传一次、请求与存储的消息里只有资产地址并带资产声明；发送后、刷新后、切换会话再切回后，新图经 `?size=preview` 显示、旧 data URI 图也显示；大图查看是原图；上传返回 500 时这一轮不发出、提示带请求 ID、文字和图片留在输入框。截图和 `report.json` 写到 `OUT`。手动运行，不在 §2 门禁内。
- 改动附件文件名缓存（`src/lib/image-upload.ts`）、加工面板底部报价或对话选择卡的提交时，用 `scripts/test-frontend-335.mjs`（#335）在 Chromium 和 WebKit、1366×768 与 1920×1080、中英两种语言回归：服务同 §10.3a（mock Provider、mock Agent、mock 登录，先 `pnpm run build`），`BASE=http://127.0.0.1:<端口> node scripts/test-frontend-335.mjs`。检查 Meshy 与 Hyper3D 混选时底部同时列出原生估算行与积分合计、`[mock:large_model]` 来源上不能运行的步骤不计价；脚本在页面里推迟 `FileReader` 读取（不需要新的 Mock 记号），输入区图片读取期间点选择卡「确认」，卡片显示等待文案、按钮锁定且不发请求，读完后自动提交、图片仍留在输入区。附件文件名缓存的内存上限由 vitest `src/lib/image-upload.test.ts` 证明（40 轮 2 MB 图后不超过 `IMAGE_UPLOAD_NAME_CACHE_MAX_BYTES`）。手动运行，不在 §2 门禁内。

### 10.3c 画布改尺寸后的选择（#311）
- 改动画布尺寸、锚点、图层坐标、命中或选择逻辑时，用 `scripts/test-canvas-resize-select.mjs`（服务同 §10.3a，先 `pnpm run build`；`BASE=http://127.0.0.1:<端口> node scripts/test-canvas-resize-select.mjs`）在 Chromium 和 WebKit 的 1366×768、1440×900、1920×1080 回归「画布已有图片 → 在设置的生成参数页用画布比例选择器改画布 → 选择工具点图片」（#1007 起按现行交互：先点「改尺寸锚点」，再点「画布比例」的比例按钮，长边保持 Schema 默认的 2048，不用选模型；旧的「输出尺寸」下拉框已不改画布）：图片是 256×256 纯色图、拖到画布中心下方 100 处，1:1 缩小到 16:9、放回 1:1、左上锚点 16:9（2048×1152）后图片一半在画布外（点画布内和画布外的部分）、撤销/重做、自动保存后与刷新后、锁定图片改比例后仍不可选且解锁后可选、左上锚点 21:9（2048×878）后图片完全在画布外、两张成组图片改比例后一起选中。每次改比例都核对比例按钮被选中且画布像素等于 Schema 规则算出的值。每次点击前确认该点没有页面元素或其他图层遮挡；“选中”要求图层面板与舞台上的变换手柄都只指向预期图层。图片部分和完全在画布外时还做像素检查（按绘制顺序合成舞台各图层画布后读回）：选中手柄与画布内选中时一致、不被虚线框图层遮挡；图片自身画布外的部分无论选中与否都与画布内同样亮（#1002 起框外不做明暗处理）；测试图是脚本生成的纯色图，读数不随缩放变化。截图和 `report.json` 写到 `OUT`。手动运行，不在 §2 门禁内；store 层的同类不变量由 `src/store/canvas-store-size.test.ts`、手柄图层在虚线框图层之上的顺序由 `src/components/canvas/canvas-selection-layer-wiring.test.ts` 随 `pnpm test` 覆盖。
- 改动画布框外的显示或选中显示时（#1002 起框外不做明暗处理），用 `CASES='#1002' node scripts/test-canvas-inpaint-contract.mjs`（挂载夹具，不需要服务、凭据或付费）在 Chromium 和 WebKit 的 1366×768、1920×1080 核对：画布外的纯色图层无论选中与否，亮度都与画布内同样亮，盖在它上面的图层也不变暗。截图写到 `OUT`。

### 10.3e 画布按比例后的多图与标记（#653，固定验收项）
- 画布只有比例（`artboard.ratio_pixels`），像素只是编辑精度，出图尺寸由当前模型决定（#653）。**每次发布，凡改动画布比例、画布尺寸、快照导出、`@画布` 发送、出图尺寸选择（前端 `canvas-size.ts` 或服务端 `generationtool/canvas_size.go`）、画板图层或标记，dev-test（fake）浏览器验收都要跑这一项**：新建会话，在画板上放多张图（至少 3 张，位置、大小各不同，含一张在画板框边缘的），再用画笔、形状等画几笔矢量标记；用 `@画布` 发 refine，记下快照里的图层数和标记；换一次比例（例如 1:1 到 16:9、再到 4:5），再发一次；换到另一个模型（OpenAI 系到 Gemini）再发一次。判据：每次发送的快照都包含框内全部可见图层和标记，位置与叠放顺序不变；换比例只改变画板框（框外的内容按「画板框内才进快照」不进快照，这是原有规则，不算失败）；出图尺寸与提示按当前模型取同比例最高画质；撤销一步能恢复换比例前的画板。截图和 `results.json` 写到 `OUT`，结果记在关联 Issue。
- 自动化脚本是 `scripts/acceptance/release-1-9-2-canvas-ratio.mjs`（`python3 scripts/release-env.py smoke dev-test -- node scripts/acceptance/release-1-9-2-canvas-ratio.mjs`）；其中「多图加标记」一项（C5）落成脚本之前由人工按上面的判据做并留证。

### 10.3d 对话模型与思考档位弹层的首次加载（#236）
- 改动 `TableSections`（`src/components/studio/table-popover.tsx`，#405 起是设置页各页的内容区，原 `TablePopover` 的弹层与触发按钮已移除）、对话模型与思考档位页（`chat-model-picker.tsx`）、设置页（`composer-settings.tsx`）、会话上下文加载（`use-session-chat-model.ts`、`use-session-reasoning.ts`、`session-context-store.ts`）或输入区设置入口的结构时，用 `scripts/test-picker-first-load-236.mjs`（服务同 §10.3a，先 `pnpm run build`；`BASE=http://127.0.0.1:<端口> node scripts/test-picker-first-load-236.mjs`）回归「刚加载页面就打开选择」。**这些脚本已按 #405 迁移**：先点齿轮 `composer-settings-open`、再点对应 TAB（`composer-settings-tab-models|skills|params|chat`）；一次选择即时生效，设置页不自动关，要按 Esc 或点设置页内的关闭按钮关掉后才能继续用输入框；各页内容的 test id（`workspace-model-picker-panel`、`workspace-skill-picker-panel`、`composer-params-panel`、`workspace-chat-model-picker-panel`）沿用；原来读触发按钮文字的断言（当前模型名、参数芯片、思考档位）改读设置页里的选中行、输入区的 Skill 条 `composer-skill-chip`，或齿轮的 `aria-label` 与 `data-changed`；输入区下方的 `composer-pickers` 已不存在，原来量它的溢出检查改量 `studio-composer`。迁移的有本节的 `test-picker-first-load-236.mjs`，以及 `scripts/acceptance/studio-scenarios.mjs`、`scripts/acceptance/browser_matrix/matrix.mjs`、`scripts/smoke/wire-capture-browser.mjs`（说明见 `scripts/smoke/README.md`）、`test-meshy-upgrade-329.mjs`、`test-thinking-context.mjs`、`test-canvas-resize-select.mjs`、`test-display-324.mjs`、`test-llm-settings.mjs`、`test-auto-parameters.mjs`、`test-canvas-menu-inpaint.mjs`、`measure-image-heavy-workspace.mjs`、`measure-canvas-image-cache.mjs`；`test-composer-paste-pending.mjs` 原来替换的四个选择器模块已不存在，改为替换设置页组件。**迁移后的验证**（本机 Mock 栈：`PROVIDER_MODE=mock`、`AGENT_MODE=mock`，Playwright 自带的 Chromium 与 WebKit，不访问远端、不用真实上游）——跑通：`test-picker-first-load-236.mjs`（Chromium、WebKit 各 5/5）；`test-thinking-context.mjs`（Chromium、WebKit，1366×768，各 10/10；服务要设 `LLM_MODEL=deepseek`，Schema 默认对话模型已不是 deepseek）；`browser_matrix` 的 SKL-02、SKL-03、I18N-03、I18N-04（Chromium、WebKit × zh-CN、en，1440×900，各 4/4 个格子；SKL-01 按脚本设计是 PARTIAL）；`test-auto-parameters.mjs`（Chromium、WebKit × 三个视口，四次运行里三次 6/6，一次在 Chromium 1920 的「重载后打开参数页」处等按钮可用超时，之后未再出现）；`test-canvas-resize-select.mjs`（Chromium，1366×768，11/11）；`test-llm-settings.mjs`（Chromium，1366×768，4/4，需要它头部说明的双连接环境）；`measure-canvas-image-cache.mjs`（Chromium，3 轮）和 `measure-image-heavy-workspace.mjs`（缩小规模：每个阶段各跑一次，不是用户规模）。部分跑通：`test-display-324.mjs`（Chromium，1366×768：改过的两步通过，另两步是加工面板的，与选择器无关而失败）；`test-meshy-upgrade-329.mjs`（Chromium、zh-CN、1366×768：除 E 的两步外都通过，E 失败在输入区的图片容量提示文案，与选择器无关）；`test-canvas-menu-inpaint.mjs`（Chromium：#280 的右键菜单检查全过；#278 的四步当时在点局部重绘处超时，原因是脚本未处理「切换到支持局部重绘的模型」对话框，#1009 起脚本按现行交互点「切换并涂抹」，并在删掉舞台版本的图层后先选中画板上剩下的图层，再验证局部重绘；修正后 Chromium 与 WebKit 的结果见回归表 R-1009，下文「没跑」只指 #405 迁移那一轮）。迁移前就不能整体通过、与 #405 无关（已在 #405 之前的构建上用同一份脚本对照）：`studio-scenarios.mjs`（#405 之前 0/43，迁移后 4/43：起步卡 `stage-starter-card` 已没有、尺寸下拉是项目自己的 Select 而不是原生 select、2D 出图要先在目的卡上确认等；用到设置页的 S2 第 1、2、4、5 步通过）；`wire-capture-browser.mjs --mock-preflight`（新会话默认批准方式已是预算，脚本要求手工；放宽这一条后选模型一步通过，之后与迁移前一样止于它的写请求守卫）；`test-composer-paste-pending.mjs`（第 3 项「多张粘贴」失败，迁移前一样）。没跑：WebKit 上的 `test-display-324.mjs`、`test-meshy-upgrade-329.mjs`、`test-canvas-resize-select.mjs`、`test-canvas-menu-inpaint.mjs`、`test-llm-settings.mjs`；多数脚本的 1920×1080 视口；`test-meshy-upgrade-329.mjs` 的英文；`test-picker-first-load-236.mjs` 的两栏情形（这台 Mock 栈只有一个对话模型，走的是只有档位的那一支）。 手动运行，不在 §2 门禁内；同类的组件层不变量（迟到的模型名、模型列表与档位到达时，设置页、内容节点与键盘焦点都不动；Esc 关闭后焦点回到齿轮并可反复打开）由 `src/components/studio/chat-model-picker-load.test.tsx` 随 `pnpm test` 覆盖。首次读取失败后的有界重试、失败状态可见、重新获得焦点或上线时重读、手动重试与会话切换取消（#314）由 `src/components/studio/chat-model-picker-retry.test.tsx`（真实 hook 与 store，Schema 的重试等待缩短到毫秒）和 `src/lib/chat/session-read-retry.test.ts`（假时钟下的调度与上限）随 `pnpm test` 覆盖。

### 10.4 通用规则
- 不使用 `alert()` / `confirm()` / `prompt()` 等浏览器系统弹窗；错误用页面内 `role="alert"` 文字，确认用项目 Dialog；
- 已知仍保留的系统控件：画布取色的 `type="color"`（另有 HEX/RGB 输入）、参数文本框的 `<datalist>` 建议、文件选择对话框；
- 凡涉及 Select、日期、复杂表单显示的 UI 变更，必须主动在 Chromium 和 WebKit 做兼容性检查；
- 不得等用户反馈后才补 Base UI 已知问题。

## 11. 部署后端到端验收清单

### 11.1 依赖服务验收
- 实际配置的 LLM/生图代理入口可用，模型接口请求格式与返回格式正常；
- `matting` 服务（8002）可用，健康检查通过，认证信息正确；
- 若本次改动涉及其他依赖服务，也必须一并验收；

### 11.2 Provider 端到端验收
- 创建任务成功；
- 查询任务成功；
- 任务进入历史记录；
- 缩略图可见；
- **Offering 与模型可回读**（`offering_id`/`provider_id`/`model_id`）；
- 下载成功；
- 产物 `media_type` 与实际字节一致（用 magic bytes 核对，不能只看声明）；
- 资产 READY 且 `resources_pending` 为 false；
- 二次访问命中缓存；
- 失败场景错误提示正确；

### 11.3 2D 图片冒烟与回归
- **每轮随机抽 2D 成品图做冒烟与回归，2D 不限量（`dev-test`，无需逐次同意）**：从当前
  session 的历史版本里随机取样，逐张核对。这条是抽样验收口径，不是固定
  清单——每次都测同样那几张，等于只覆盖已知good case，回归会漏；
- 随机是指不预先挑选、不固定轮换顺序，避免"固定 5 张"退化成"每次都过"；
- 每张需核对（与 §11.2 端到端口径一致）：产物实际可下载、**声明
  `media_type` 与实际字节一致**、缩略图与详情可读、`SUCCEEDED` 且资产 READY
  （`resources_pending` 为 false）、Offering 与模型可回读；
- **生成参数只回给任务所有者本人，其他读者一律看不到**。
  `GET /api/v1/tasks/{id}` 的摘要投影不含输入；只有调用者就是该 Task 的 owner 时，`publicTaskInput` 才补回本人的提示词和
  Offering 公开声明的参数，供详情回看和「再次生成」预填。引用图类参数、`*_url` 地址、额外费用同意开关和被扣留的语义不返回；
  管理员读取他人任务时也不返回。上游 wire 参数、Provider 私有字段和 Opaque 检查点在任何前台 API 中都不下发；
  管理端「生成记录」走 `usage_ledger.params_json`。
  - 验收时要核对两件事：owner 本人能回读自己的提示词与公开参数，非 owner（含管理员读他人任务）读不到；
  - 若在任务卡、事件、SSE 载荷或非 owner 的读取中出现参数或提示词，或出现上游 wire/私有字段，一律按**信息泄漏**处理。
- 抽到的图若**失败或异常**，先按缺陷处理并定位到具体那张，不要因为
  "随机"就当预期内波动放过；
- 2D 不设数量上限：2D 与对话 token 几乎同价，要验就验，不为省钱少测；3D 仍尽量走 fake，
  `prod` 的生成仍须当次同意；覆盖度靠随机性与问题定位，不靠机械加量；
- **一批图（例如连续 5 张）仍未发现任何 bug 或问题：别用加量代替定位**，先停下来分析。
  此时继续抽样的边际收益已经很低——同一批次都干净，问题多半不在
  "某张图抽到了"这一层，而更可能在 Schema 声明、参数投影、任务状态机、
  资产落盘或模型接线这些**与抽样无关的公共路径**上。应当：
  1. 停止新增生成任务，不要用"再多测几张"代替定位；
  2. 回到 §11.2 逐项核对公共链路（Task 是否 SUCCEEDED、资产是否 READY、
     格式/扩展名/大小、详情参数可回读、下载与二次访问缓存）；
  3. 核对本轮实际使用的 Offering 与参数是否与 Schema 声明一致；
  4. 分析结论写入关联 Issue/MR，再决定是否需要新一轮抽样。
  换言之：**一批图全过是"需要分析"的信号，不是"可以放心"的信号。**
- 本节是 2D 抽样口径的唯一真源，`scripts/smoke/README.md` 与 L1/L2 冒烟
  脚本只引用不另定标准。

### 11.4 Agent 同意挂起验收（AGT-12）
发布含挂起/恢复改造的版本后必须执行。会话批准方式（`auto`/`budget`/`manual`，新会话默认 `auto`，#406）决定哪些步骤等人（#702）：手工（严格）方式下 Agent 发起的每一个付费步骤都需要人工批准，2D 也一样（用户自己点的 2D 按钮不再确认第二次）；审批（`budget`）方式下只有文生 3D、图生 3D、换贴图等需要人工批准，2D、重拓扑、绑骨、动画由策略批准（格式转换 Offering 已停用，规则保留）（`decided_by` 为 `policy:budget`）；带额外积分的步骤（例如额外导出格式）只在严格方式下出批准卡，审批方式不因额外积分出卡（#799）；自动与审批方式下本会话每批准满 100 步，下一步出一次批准卡。因此挂起验收用 3D 请求，先把会话显式设为手工方式：
- 会话 A 触发付费 3D 生成 → 同意请求出现后**不批准**（挂起态）；
- 会话 B 同样触发并保持不批准；
- 会话 C 发送普通消息，必须立即得到 LLM 响应（不得排队或 AgentBusy）；
- 批准会话 A → 待批准服务提交并生成成功（产物正常，结果消息发进会话）。这是一次真实 3D 生成，`smoke-l2-livemodel.sh` 仅在 `L2_APPROVE_3D=1` 时执行，默认停止 A 本轮并断言零任务；
- 拒绝会话 B → B 收到拒绝文案且不产生任务；
- 会话 A 挂起中执行「停止」→ 轮次落停止终态，之后同会话可正常发起新轮次；
- 批准卡一出现，本轮立即以等待文案收束（不再等 `consent_wait_timeout_seconds`），批准留在“待批准”里，不产生任何任务；之后批准由待批准服务提交并把结果发进会话；
- 额外积分的批准卡（Mock 栈可验）：手工方式下发“做一个简单的木凳 3D 模型”，批准卡写明基础积分、附加积分及用途、合计，并有“批准”“不批准”；点“不批准”得到不消耗积分的说明和替代建议（减少附加选项或换模型），不产生任务；点“批准”只产生一个任务。任何一步都不得让用户去勾选“同意额外积分消耗”。`go test ./internal/app -run ExtraCredit` 覆盖手工出卡、自动授予与拒绝路径；
- 审批方式下的 2D 请求不挂起：无待批准同意，任务 SUCCEEDED，批准来源为 `policy`，显示积分（`smoke-l2-livemodel.sh` 第一部分，一张小额文生图）；严格方式下 2D 也出批准卡（#702）。

### 11.5 Go 候选验收
- 候选对外拓扑必须只有 `art-ai-go` 一个容器、一个 Go Entrypoint 和一个
  HTTP 端口；页面、`/assets/`、其他公开静态文件与 `/api/**` 必须通过
  同一 Handler 验收，最终运行镜像不得包含 Node/npm/pnpm 或 Next Server；
- Node/pnpm 可用于 Docker 多阶段构建中的前端编译；此运行镜像约束不限制
  开发机或 CI 按 §2 安装依赖并运行门禁。Vite 必须复用现有 React
  页面和组件，页面路由、登录重定向、导航、布局模式及显示文本继续由
  Product Schema 投影；
- live 候选必须保持 `CANDIDATE_ALLOW_GENERATION=false`，只运行 `scripts/test-go-candidate-http.sh` 的无扣费契约；没有单独授权不得用有效 Provider 配置生成；
- Mock 候选必须同时设置 `GO_PROVIDER_MODE=mock` 与 `GO_AGENT_MODE=mock`（Agent 运行模式的目录默认是 live，Compose 默认值不改），并显式设置 `CANDIDATE_ALLOW_GENERATION=true`；`GO_AGENT_MODE` 也须导出给验收脚本，`scripts/test-go-candidate-http.sh` 在其不是 `mock` 时直接失败。依次运行 `scripts/test-go-candidate-http.sh`、`scripts/test-go-candidate-all-generations.sh` 和 `scripts/test-go-candidate-restart.sh`；
- Mock 验收必须覆盖文生图、文生 3D、图生图、图生 3D、重拓扑、重纹理、绑定、动画和去背景的公共 Web 创建、轮询及资产下载；
- 验收创建的任务必须在脚本退出时自动删除；失败时也必须执行清理；
- Go 重启后，持久任务 ID、状态及资产 SHA-256 必须保持一致；
- live 候选未配置候选独立 Webhook 密钥时必须返回 404；Mock 使用虚拟
  `GO_WEBHOOK_*` 与匹配的 `CANDIDATE_WEBHOOK_*`，必须覆盖 GET 健康、
  错误路径、错误 Key、坏 JSON 与未知 Job 幂等确认，不得复用生产密钥；
- Provider 回调必须由 `application.provider_webhooks[]` 集合声明稳定 ID、
  Provider、路由、秘密设置、认证 Header、Job ID 字段与响应线协议；新增
  Provider 回调不得在 Transport 增加 Provider 条件分支；
- Go 外部 API 注册门禁必须比较归一化后的完整路由形状；除当前 Schema
  声明的 Provider Webhook 外，任何 method catch-all 都不得被视为具体
  API 已注册，且必须有反例测试阻止假阳性；
- 任务路由、资产下载路由、multipart 字段名和模型参数名必须从 Product Schema 投影，验收代码不得为特定 Provider 增加路由特例；
- 客户端生产 `app/components/hooks/store/lib/canvas` 的 `.ts/.tsx` 必须通过
  AST 架构门禁：可见 JSX、文本属性、表达式与显示配置对象中的中英文
  副本不得绕过 Product Schema；旧 Next.js `route.ts` 由 Go 公共 HTTP
  Schema 文本门禁负责，不得混入客户端扫描制造假阳性；
- Canvas 客户端导出必须有 Schema 变异测试覆盖背景、边距、MIME、文字与
  图形配置，并有回归测试证明 Shape/Pencil 使用节点当前 fill/stroke/width，
  导出结果不得使用与 UI 不同的另一套默认样式；
- Canvas 服务端合并必须在 Go HTTP 测试及候选容器验收中上传真实 WebP、
  合并为画板 Asset、下载并校验 PNG magic；不得只用扩展名或伪造字节；
- 公共 HTTP 验收必须从 Product Schema 枚举主导航、管理导航和公开登录页，
  后台请求每个页面并确认返回 HTML；不得用本地浏览器、Computer Use 或
  鼠标键盘自动化代替该验证；
- 认证验收必须使用同一主机名重放 `dev-test` 主实例的有效 Cookie，比较
  `/api/auth/session` 的用户 ID 与余额响应；不同端口共享 Cookie 域，
  `SESSION_SECRET` 不一致必须判为失败，不得以候选登录代替；
- 至少一个生成任务必须通过任务历史取得 Schema 投影的 `thumbnailUrl`，
  下载后与原生 Task Asset 字节一致并通过图片 magic 校验；生成后的
  `/api/cache-status` 必须报告缓存文件及类型正确的活动状态字段；
- `dev-test` 主机上的候选验收结束后必须确认旧测试端口健康且旧测试容器没有被重启。

## 12. 通过口径
- §2 的自动化门禁全部通过；
- 涉及 Go 候选时，Go 门禁与 11.5 的候选验收全部通过；
- 发布含同意挂起改造的版本时，11.4 的挂起验收全部通过；
- 发布含会话批准方式、Agent 3D 工具、格式补齐/ZIP、设定摘要、选定、版本链或重试的版本时，`scripts/smoke/smoke-l1-agent-mode.sh` 全部通过（零费用，设 `EXPECT_SHA`）；该脚本在已获取的有界候选集内检查最新 applicable 3D 任务的 `formats` 契约（自有会话；能力列表取自 Schema `model_delivery.capabilities`，每能力每页 100，最多检查 500 个去重候选，不保证全局最新或穷尽）：`formats` 必须是 Schema 7 种格式 ID 的精确集合、无重复、每项 `id`/`status` 为字符串；缺失、类型错误、格式清单读取失败都立即 FAIL，不静默换任务。`applicable`/`archive_available` 缺失或非布尔也 FAIL。`archive_available=false` 时 archive 必须返回 413/`too_large`（409/empty 或其他拒绝仍 FAIL，不视为可用归档），并在同一有界候选内另找 `archive_available=true` 的既有任务完成真实 ZIP 200/206、README 与字节检查（超过 `ARCHIVE_MAX_BYTES` 时按 `read-archive.sh` 契约做首项部分检查）；找不到可用归档、错误 413 code、或 `archive_available=true` 却返回 413 都 FAIL。只有完全没有自有 SUCCEEDED 3D 任务才 SKIP。离线契约：`python3 scripts/smoke/test-agent-mode-archive.py`（其中 `read-archive.sh` 为控制流 stub；真实 ZIP 解析由 `test-archive-check.py` 覆盖）；
- 部署后依赖服务验证通过；
- 本文档中与本次改动相关的验收项全部通过；
- 未通过前不得 push；
- 若发现跨项目问题（如 matting 服务故障），必须先修复依赖项目并重新发布验证。
