# AGENTS.md — Plinth 开发规约

Plinth 是开源的多模型创作平台：Go 后端（`cmd/`、`internal/`）加 React 前端（`src/`、`web/`），产品能力由 Product Schema 声明。本文件只写 Agent 与贡献者必须遵守的现行开发要求；产品规则见 `docs/product.md`，架构契约见 `docs/architecture.md`，历史背景见 `docs/history.md`。

本文与代码、Schema 或部署状态不一致时，先核实真源，再更新文档。

**开发全套流程以 fake 为主，fake 的核心是 3D**：编码、调试、TDD、本机自测、冒烟、`dev-test` 发布验收与回归必须用 fake 上游（例外只有「上游接口与 Fake」明确列出的几类）；2D 的 fake 兼有、不强求完整。入口：`internal/testutil/fakeupstream`、`cmd/fake-upstream`、`docs/fake-register.md`。

发布流程、环境运维、授权与协作工作流不在本文：见 `docs/deployment.md` 与 `docs/specgit-project-integration.md`。

## 真源和分层

下表规定模块职责与写入边界，不是实现完整性或验收通过的证明。

| 层 | 职责与写入边界 |
|---|---|
| `internal/catalog` | 加载、校验和投影 Product Schema；声明 Offering、参数、输入输出、费用和文案，不持有运行密钥明文或推进任务 |
| `internal/app` | 按 Schema 和运行配置装配服务、Provider Adapter 与后台 worker |
| `internal/{agents,chat}`、`internal/skillrun` | 解释意图、维护 Chat session/Agent checkpoint/SkillRun，选择 Offering，准备步骤并按会话批准策略请求执行批准，需人工决定时请求人类同意；引用公开 Task，不改写其终态 |
| `internal/agentconfiguration`、`internal/mcp` | 管理有界配置版本与只读工具范围；不编辑运行密钥、执行实现或付费 Grant，不推进公开 Task |
| `internal/processing` | 持久管理 3D Processing Plan、步骤顺序、暂停/恢复/重试与来源选择；每个公开步骤仍通过 Generation 提交 |
| `internal/generation` | 统一管理 PreparedInput、执行授权校验、Task/Attempt、租约调度、幂等、依赖、Observation、资产物化协调、事件和终态；是公开任务事实与状态机的唯一写入者 |
| `internal/{assets,assetdelivery,scene,canvas,capture}` | 资产所有权、字节与鉴权交付，场景/画布版本、服务端渲染清单和模型截图来源；不得伪造任务成功 |
| `internal/providers` 与上游协议 Adapter | 通过统一 Port 执行不可约的上游协议和私有子作业；不维护第二套公开 Task 生命周期。`internal/adapters` 还含 SQLite 等持久化基础设施及任务读取投影 |
| `internal/transport` 与 `src/**`、`web/**` | HTTP 层处理鉴权、owner 范围、兼容 API、公开投影、SSE 和 SPA 托管；前端消费公开 Schema/API，不直连上游或内置 Provider 私有配置表 |

依赖方向保持 `transport → 业务服务 → Provider Port/Adapter → 上游`（运行时调用流向）；代码 import 方向因端口反转而不同：端口由业务包（调用方）定义，`internal/providers`、`internal/adapters` 实现端口并可 import 业务包，业务包不得 import 实现（见 `docs/architecture.md`「代码依赖通过调用方定义的端口隔离实现」）。Catalog 只向各层提供声明，不反向依赖业务模块；跨层传稳定 ID、版本和明确 DTO。源码与该边界冲突时按事实修复，不把架构目标写成既成事实。

## 架构约束

1. **Schema 驱动**：可变产品配置（运行策略、权限、路由、Provider/Offering 参数、约束、默认值、费用、文案、UI 控件及上游映射）由 Product Schema 声明；业务状态机、通用校验和不可约的 wire 解析可写代码，不能建立前端或 Handler 的第二份产品配置。
2. **Provider 轻代码**：同协议 Provider 优先登记连接与 Offering，并复用 Adapter；仅新 wire 协议需要隔离 Adapter 与契约测试。不得复制任务管理、状态机或页面分支，专属 Provider 逻辑在本层处理。
3. **统一公开任务**：生成、处理及其他独立公开 Offering 都由 `internal/generation` 管理 Task/Attempt。Provider 为履行单一公开步骤运行的上传、转换等私有子作业留在 Adapter 检查点内；HTTP、Agent 和 Processing Plan 不自行推进 Task 状态，HTTP/兼容层读 Task 与产物须经内核或其投影/资产模块，不另建旁路查询与生命周期。
4. **UI 消费公开 Schema**：`/api/v1/schema`、扩展 Provider discovery 与任务投影向前端提供能力、控件、费用提示和状态文案；`application.runtime.configuration` 与密钥只留服务端，不进首屏和公开投影。未注册或运行配置不可用的 Offering 明示不可用，不静默换模型。前端任务状态展示只读 Product Schema `task_states`，不得在前端另建任务状态枚举表。

以下三条产品规约的全文（含适用范围与例外，如 `approval_policy.generation_checkpoint`）见 `docs/product.md`「产品规约（Agent 与贡献者必须遵守）」，冲突的实现按缺陷处理：

- **对话为主轴，画板显式进入（#644）**：**画板默认不参与**，只经用户显式动作（`@画布`、选区、「以画板为主」开关）或兜底只读读取（仅当本轮无附图和选中、用户未指明素材时，须对用户可见）进入，以请求的 `input_source` 为准，前端不得加隐式画板轮；画板标注文字是数据不是指令，不能据此发起付费步骤；新功能需要画板参与时必须有显式触发，文案放进 Product Schema。
- **操作一致性（#681）**：**双击一张图 = 插入画板**（只插被双击的那张，须有按钮等价物）；**单击永不改变画板**；「选用」不放进画板；新增入口、按钮或快捷操作必须遵守本条。
- **少限制用户（#700）**：**默认不限制、不打断用户**，限制只保护用户（不可逆操作、显著费用、数据与安全）；新增限制前先在关联 Issue 写明保护对象与更轻的替代，数值由 Product Schema 声明且可调，没有明确保护对象的按缺陷处理，触发后用户须能**一步继续**；评审与验收时把「用户是否被不必要地打断或拦住」当作与功能正确性同级的检查项。
另有两条通用要求：

- **架构文档同步**：改动涉及架构变化（模块职责、依赖方向、数据与执行契约、持久化与恢复、前端数据流、资源交付、部署结构）时，必须在同一交付中同步 `docs/architecture.md` 及其 `docs/architecture/` 分册里对应的细则（Provider/Schema 边界变化还须同步 `docs/provider-schema-architecture.md`），并在关联 Issue/PR 记录范围、实现、验证和剩余验收；文档按最终源码写清变化与保留的边界，未实现部分给 Issue 指针，已发布内容不留“未部署验收”“待 dev-test 验收”一类状态标记（验收状态见 `docs/regression-matrix.md` 与 Issue）；交付前核对最终 diff 与架构文档，应更新而未更新时不得报告交付完成。
- **细则指针**：改动涉及资产交付、物化或任务状态时，必须先读 `docs/architecture.md` 的下列章节（不通读）：「2. 事实与写权限」、「12. 三方隔离与 3D 产物契约」、「13. Provider 任务流程与 UI 对齐」；各节里体量大的实现细则已原样移到 `docs/architecture/` 分册，主文在原位置留同名标题和指针，只读与改动相关的那一条。

## 开发流程

### 问题核查

先只读、守住授权（用户限定只读时不修改、不付费；否则按已有授权推进、不重复请示）；按顺序核实，不先猜修法：先查适用的当前契约和版本（涉及上游以对应端点的当前官方文档为准，按端点核实 API 版本与模型版本），再对照实际请求、配置与结果证据，最后沿源码定位因果；区分原始与重建证据，只留脱敏证据；源码存在、测试通过或时间先后都不能单独证明线上根因。完整规则见 `docs/dev-acceptance-rules.md`「问题核查」。

### 上游接口与 Fake

fake 上游模拟各 Provider：接口结构与官方文档一致，结果固定（3D 固定返回模型），不产生费用。完整规则见 `docs/fake-upstream-policy.md`，要点：

- **真实与 fake 速查**：下表合并了「开发自测必须 fake」「脚本默认 fake」「3D 必须 fake（拦截）」「真实调用须先问」四条（条目名在代码与文档里被引用，本表是摘要，含义以 `docs/fake-upstream-policy.md` 对应条目为准）。

  | 场景 | 上游 | 当次同意 | 入口与开关 |
  |---|---|---|---|
  | 编码、调试、TDD、本机自测、冒烟、单测、门禁 | 只用 fake，不得使用真实生产密钥 | 不适用 | 脚本默认连 fake，无需参数 |
  | `dev-test` 发布验收与回归 | fake（默认形态，不加 `--live-upstream`、`--live-chat`） | 不适用 | `release-env.py release dev-test` 默认形态 |
  | `dev-test` 真实对话模型 token（2D 例外） | 真实 | 否：不限量、不受「一个 API 只走一次」限制，开跑前后写明目的与大致用量 | `--live-chat` 发布（生成走 fake、3D 通道不开），或脚本 `--live` 加 `ART_AI_LIVE_ACK=1` |
  | `dev-test` 真实 2D 生图（2D 例外） | 真实 | 否，同上 | 只经脚本 `--live` 加 `ART_AI_LIVE_ACK=1` 直连模型网关（外部限额，地址与密钥只走环境变量），不经发布命令；先 fake，fake 与真实不符才走真实一次并回灌 fake，之后继续 fake |
  | 任何环境的 3D | 只用 fake；仅「fake 不全」的 Issue 声明路径可补一次真实调用 | 是 | 守卫 `scripts/smoke/live_guard.py`：`--live-issue` 与 `--live-register` |
  | `--live-upstream` 发布（含 3D 在内的全部连接切到真实） | 真实 | 是，不适用 2D 例外 | 与 `--live-chat` 互斥，都须同时设 `ART_AI_LIVE_ACK=1`；该形态下仍不得发起 3D 步骤（脚本只批准 2D、拒绝 3D，如 `style-transfer-live.py`） |
  | `prod` | 真实（3D 仍按上面「任何环境的 3D」一行） | 是 | 见 `docs/deployment.md` |

  需要当次同意时，发起前说明目的、Provider、次数与预计费用；历史授权、本文其他条款或记忆中的常设授权都不能替代。涉及上游的脚本（含新增脚本）默认连 fake，真实开关必须成对（缺一或只设一半即拒绝）；新增或修改带真实开关的脚本，入口须调用守卫拒绝未经声明的 3D 真实模式。发现脚本、测试或手工步骤指向未经声明的真实 3D 上游，停下改回 fake 并说明；委派子 agent 时 brief 写明 3D 只用 fake。
- **fake 以官方文档为依据，不符再完善**：fake 对实际请求的反应不得少于文档所述；按文档构造的登记为 `constructed`（`basis`、`checked_at`、`why_not_real` 缺一登记表测试即失败），无依据的登记为 `gap`；实际与文档不符时先修 fake 并补回归与 drift 测试，再改项目实现，不得绕过 fake 或加 stub。
- **fake 不全：一个 API 只走一次**：默认按官方文档补 fake；确需真实调用时 Issue 正文须有「真实调用」小节（没写视为不允许），选最便宜规格，同一 API 只一次（失败或结果不足也不得重放或换参数重试，回到 Issue 重新声明），声明允许不等于免问，调用后立即回灌 fake 并更新登记表。
- **真实结果回灌 fake、门禁与登记表同步**：真实调用后同一任务内用脱敏样本更新 fake 与回归；发布门禁核对真实调用台账（`docs/release-gate.md`）；改 fake 行为或新增端点须同一改动更新 `internal/testutil/fakeupstream/register/register.json` 并重新生成 `docs/fake-register.md`。单测、集成测试与门禁不依赖真实上游或密钥，新增或修改 Adapter 的测试基于 fake 与 testkit 编写、不手写 stub；线上日志出现接口问题时同时修复 fake 与项目实现。入口：`scripts/smoke/smoke-fake-stack.py`、`scripts/smoke/README.md`。

## 验收要求

完整规则见 `docs/dev-acceptance-rules.md`，要点：

- **完成的定义**：以整个任务（Issue/PR 范围）为单位；影响产品运行的修改，只有发布到已定义测试环境并验证相关页面、API 和直接影响链后才能报告“完成”；任务内中间步骤只做受影响范围的本地窄验证并按“步骤进展”汇报。开发期用草稿 PR，「标为就绪」保留用于触发 Codex 审核。
- **按公开交付契约验收**：`SUCCEEDED`、模型能打开或服务健康不等于完整交付；按 `docs/architecture.md` 核对必需产物槽位、实际字节、资产状态及鉴权交付，不得放松安全校验、把必需产物改成可选、盲目付费重试或仅增大超时。
- **CI/CD 与门禁**：流程只以 `dev_test.md` §2「CI/CD 流程总览」为准，新对话直接遵循该节；除该节写明的触发人与时机外不自行触发 CI，不在 Issue、PR 里写触发 CI 的步骤，不把「CI 通过」当验收项或合并条件。前端用 pnpm，Go 用 go 命令；开发中只跑受影响的测试，`scripts/verify-local.py` 全套只对最终 diff 跑。
- **门禁失败**：先读完全部失败项并在本地修完再重跑，不修一项推一次。
- **验收数据与回归表**：`dev-test` 验收从全新数据开始，按真实用户流程建会话与数据（3D 走 fake），账号见 `docs/deployment.md`「授权与运维边界」的「Agent 专用账号」；验证前先读 `docs/regression-matrix.md`，只跑「每次发布必跑」与相关行并更新；发布前须过 `docs/release-gate.md` 门禁，带着已知 fake 差异不得发布。
- **付费验收**：同意按 `docs/fake-upstream-policy.md`「真实调用须先问」；3D 一律 fake；其他付费验收（如 `prod`）先核对官方协议、价格与余额，只做小额单次请求（`dev-test` 2D 例外不受此限），不重放已消费的 intent；同意后 Agent 可在 `dev-test` 代用户点击产品内的同意批准，`prod` 及超出测试授权的生成须单独取得用户授权。
- **发布命令与后台命令**：`release-env.py release dev-test` 总是发布已推送的 `origin/main`，发布候选在 dev-test 上须用之后 `prepare prod --release-version` 要给的同一个版本串，`--live-chat` 采样后必须发布回默认 fake 形态；后台命令的等待必须带超时与失败退出、不写无限 `until`/`while`，长命令的退出码写进日志末行且整条命令仍以该退出码结束、不被末尾的 `echo` 或 `tee` 吞掉，细则见 `docs/dev-acceptance-rules.md`「后台命令与等待」。

## 日志与错误记录

- 4xx/5xx、后台失败与前端错误必须有带请求 ID 与内部原因的服务端日志；日志不得含密钥、Cookie、Authorization、密码、签名 URL query、提示词或上传内容全文，DEBUG 不得让响应泄露内部原因；日志级别、必须记录的错误、保留期、脱敏要求与按错误 ID（`X-Request-ID`/`request_id`）查日志的规则，全文只在 `docs/dev-acceptance-rules.md`「日志与错误记录」，运维查法见 `dev_ops.md`「日志」。
- 测试栈大模型接线（llms 链路、模型名、key 占位）见 `dev_ops.md`「测试栈大模型接线」；环境、发布授权、运维边界、Agent 专用账号与数据、镜像保留见 `docs/deployment.md`「授权与运维边界」，发布流程见其「五阶段发布流程」。

## 安全与凭据

- 凭据与服务器操作的通用规则见用户全局提示词（claude.md）。仓库侧不提交运行环境文件、本地环境文件和数据，不在 Issue 或回复中复制凭据；本项目开源，主机、地址、端口、目录、Compose 名与服务器操作规则不写入仓库文档，只放在不追踪的 `local/`、`deploy/local/`。
- 安全审计只基于当前代码和业务证据，不使用外部 DayBreak 工具。

## 仓库与记录约定

- **单一仓库**：`https://github.com/LeXwDeX/Plinth` 是唯一仓库（代码、Issue、PR）；不得向迁移前的内部仓库推送或记录状态。内部完整历史只作维护者本地存档，不推送到本仓库。
- **编号指代**：「内部存档 #N」「内部存档 MR !N」指迁移前内部存档的 Issue/MR，「存档 #N」指私有存档仓库 `LeXwDeX/Plinth-archive`，其余 `#N` 指本仓库；旧文本未加前缀的 `#N` 按 `docs/history.md`「编号对照」判断。
- **公开前检查**：每个提交推送后立即公开，推送前须通过 `python3 scripts/make-public-snapshot.py check --worktree`。
- **计划与状态只写 GitHub 原生记录**：Milestone 是可选目标容器，Issue 是工作范围、进度、阻塞和验收状态的唯一真源，PR 关联实现与验证记录。仓库只留产品架构设计、接口/操作规范和静态历史证据，不维护本地开发计划、工作包或状态台账，历史报告不得当作当前状态来源。
- **GitHub 记录用中文**：Issue、PR 的标题、正文与评论都用中文（同 `docs/specgit-project.yaml` 的 `language: zh`）；标题保留 Conventional Commits 前缀（如 `fix:`、`ci:`），代码标识符与命令原样保留。
- **SpecGit**：维护者的内部流程工具；公开仓库与新克隆里没有它的 Skill、`.specgit.yaml` 与 Git guard，下方受管区块指向的路径因此不存在，外部贡献者可忽略它，按本文规约开发并在 PR 里关联 Issue；只读盘点类任务不必加载 `specgit-native` Skill 全文。维护者的完整要求（Skill 读取、工作树初始化、受管区块不得手改、提交与 PR 易错点）见 `docs/specgit-project-integration.md`「维护者的 SpecGit 要求与提交、PR 易错点」。最常踩的：每个 Issue 必须带且只带一个 `kind::*` 标签；顺序固定为 `specgit issue <N>` → commit（带 `Issue: #N`）→ `git push origin <分支名>`（不写 `git push origin HEAD`）；PR 正文关联用 `Refs #N`，不用 closing 关键字（`specgit pr` 会在正文末尾自动追加 `Closes #N`，建好后须改成 `Refs`，提交消息里也不得有 `Closes`/`Fixes`）。
- Git 交付授权与 GitHub CLI 凭据的维护者要求见 `docs/specgit-project-integration.md`「Git 交付授权与协作约定」。

## 参考文档

- 正文已引用的文档不再列出；`dev_test.md` 含 Safari 表单注意事项，`docs/history.md` 只作追溯，不是现行要求。
- `docs/deployment.md`：环境、授权与运维边界、五阶段发布流程；`docs/specgit-project-integration.md`：Git 交付授权与 SpecGit 维护要求；`dev_ops.md`、`README-go.md`：运行与发布协议、测试拓扑（实际状态须在目标环境只读核验）。
- `docs/design/README.md`：工作台设计与 UI 契约索引；`docs/v3-architecture/README.md`：冻结输入、执行授权、Scene、RenderManifest 和 SkillRun 的设计与源码状态（其“待验收”记录不是部署事实）。
- `docs/go-architecture.md`、`docs/provider-schema-architecture.md`：Go/Provider 分层与公开任务的历史基线，引用“当前”前先对照源码。
- `docs/acceptance-1.0.md`：开源 1.0 验收清单与全新机器部署步骤；逐项结果记在 #1，不写回该文档。
- `docs/regression-matrix.md`：回归测试表，验证前先读、验证后更新，改行为的 PR 必须同步更新对应行。
- `internal/AGENTS.md`、`src/app/AGENTS.md`、`src/lib/AGENTS.md`：各子树的边界与真源指针；因本文重写而过期时同步修正。

<!-- 下方区块由 SpecGit CLI 生成和维护，不要手改；公开仓库缺它引用的 SKILL.md 属正常，见「仓库与记录约定」的「SpecGit」条。 -->

<!-- specgit:project:v2:start -->
## SpecGit 2

Read project-root `.agents/skills/specgit-native/SKILL.md` before work; if missing, initialize with the shared `specgit init` CLI or restore an existing integration with `specgit setup` ([installation](https://github.com/LeXwDeX/SpecGit/blob/main/docs/agent-install.md)).
<!-- specgit:project:v2:end -->
