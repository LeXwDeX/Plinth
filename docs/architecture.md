# Plinth 架构与职责地图

本文随主线演进，以当前源码为准；各节标注的 #N 表示该规则落地时的状态。

**细则分册**：本文只留各节的契约、职责与指针；体量较大的实现细则（多按 Issue 记录）原样移到 `docs/architecture/`，原位置留标题和指针。按需只读相关分册，先看分册开头的标题清单，再按标题定位：

- `docs/architecture/00-overview-notes.md`：前言与专题细则（约 127 KB）
- `docs/architecture/01-global-structure.md`：1. 全局结构（约 37 KB）
- `docs/architecture/03-backend-modules.md`：3. 后端模块职责（约 365 KB）
- `docs/architecture/04-frontend.md`：4. 前端职责与数据流（约 202 KB）
- `docs/architecture/05-schema-constants.md`：5. Schema 如何控制产品常量（约 43 KB）
- `docs/architecture/07-generation-processing.md`：7. 一次生成或处理（约 964 KB）
- `docs/architecture/08-product-interaction.md`：8. 产品交互边界（约 71 KB）
- `docs/architecture/12-three-party-3d.md`：12. 三方隔离与 3D 产物契约（约 138 KB）
- `docs/architecture/13-provider-task-flow.md`：13. Provider 任务流程与 UI 对齐（约 57 KB）

项目只面向 PC。工作区按桌面浏览器、鼠标和键盘设计与验收。历史移动视口记录保留为历史证据。

会话分支（#153；3D 支持见 #186）：迁移 0080 为会话添加来源会话、来源消息、标题快照和来源删除标记；旧会话默认没有来源。删除来源时，在同一事务内标记同一 owner 的分支，保留快照，不级联删除分支。带来源的会话在公开投影中返回这四项，字段名来自 Schema；旧 Schema 未声明字段时不输出。`POST /api/v1/chat/sessions/{sessionID}/branch` 在单个事务中检查所有者、截止消息、运行中的轮次与待处理授权，复制截止消息及之前的原始消息与会话设置。消息 ID 重新生成；图片 URL、附件、多视图和工具调用保持原文。若来源会话有画布，同一事务复制创建分支时的**当前画布**，不表示所选消息时的历史状态；项目使用新 ID 和会话 ID，节点保留 ID、几何及数据；复制的画布不拥有会话，删除它不会删除分支会话。同一事务还复制当前 3D 舞台（未删除对象及其全部 representation）、截图记录和场景修订，消息附件里的 `capture_id` 重映射到分支自己的记录；对象、representation 和截图的 ID 重新生成，场景证据无法安全复制时整体回滚并返回 409。响应 `canvas_copied`、`scene_copied`、`captures_copied` 表示本次复制了哪些当前状态，仅在创建响应中提供；提示文案 `ui.chat.branch_canvas_current` 来自公开 Schema，说明画布、舞台与版本是创建时当前状态。已答和未答 choices、压缩记录、任务、流、事件、授权、预算不复制；后续对话可重新压缩。picked 复制。迁移 0082 增加 `chat_branch_task_refs`，分支通过它读取祖先会话（不只直接父会话）的成功 Task 作为 `source_task`、lineage 和舞台来源；这仅是只读来源事实，不复制也不授予任务、执行授权、预算或审批。Generation、Processing、Agent 工具、Scene 与截图证据都用同一 owner+session 作用域校验；Provider 看到的依赖会话归一到分支（effective session），存储的 Task 与资产不改写。迁移 0083 增加 `session_evidence_deletions`，删除会话时在同一事务内清理原本不可删除的场景/截图/渲染清单证据；父会话删除后 Task 保留（`session_id` 置空），分支 refs 仍可读。前端在消息「更多」菜单提供分支入口，成功后切换新会话并提示画布、舞台与版本为当前状态；会话列表与顶部显示来源标题，来源删除后显示已删除提示。未做浏览器分支流程与真实付费任务验收；详细实现、证据边界与已知限制见下文「会话分支的 3D 作用域与证据复制（#186）」。

架构保持 Go 单进程、React SPA、Product Schema 真源和 Generation 统一任务内核。
Skill 创建与选择不展示分类。新建请求可省略分类，服务端保存空值；旧分类保留为兼容元数据。
Skill 选择使用有宽高上限的桌面面板。搜索区固定，卡片列表和完整提示词预览分别滚动。
个人 Skill 的 owner、持久化、冻结配置和付费同意边界保持原合同。

精确 Git SHA、发布标签及部署后检查以发布回执为准，不从源码入口推定。
历史发布、失败与回滚见 [系统补齐记录](system-completion-2026-10-03.md) 和对应原生 Issue/MR；更早的审查报告与实现台账已移出仓库，只保留在内部 Git 历史中。
未闭环能力与验收由 #162、#166 及 V3 验收里程碑（Milestone #1）记录。默认使用可独立控制的隔离浏览器，物理 Safari 仅在明确要求的专项验收中使用。

### Tripo 四视角图片组候选（内部存档 #191）

> 细则（约 4.2 KB）已移至 `docs/architecture/00-overview-notes.md`「Tripo 四视角图片组候选（内部存档 #191）」。起首：`image-to-multiview` 和 `edit-multiview` 各是一项独立公开 Generation Task；

### 已有产物恢复协议（#207）

> 细则（约 5.7 KB）已移至 `docs/architecture/00-overview-notes.md`「已有产物恢复协议（#207）」。起首：`asset-recovery` 是由 Generation 管理的新公开能力。

### 可控验收装配边界

> 细则（约 117.1 KB）已移至 `docs/architecture/00-overview-notes.md`「可控验收装配边界」。起首：`internal/app.New` 始终使用默认依赖。

### 正式迁移事务边界

正式 Next → Go 切换由 `scripts/finalize-go-production.sh` 编排，不进入应用运行时。
它独立核对显式主机名与 Docker daemon ID、旧容器全名/Compose 标签/不可变 ID，
并要求现场提供 IP、Go 与 preflight 端口及互斥项目。来源基线通过 SQLite 只读
online backup（包含 WAL）绑定一致性快照，采集器、活动源核验器和备份脚本使用相同
`sqlite3` CLI 与 DELETE 规范化步骤，保留包括 SQLite writer-version 页头在内的完整
文件摘要；活动源核验使用私有目录且总超时 60 秒，命令或完整性检查失败即拒绝。
最终 backup 的独立 DELETE 文件再按
实际字节核对，禁止把活动主库文件 SHA 当作全库证明。inventory 的采集真实性和
基线机械生成由独立授权流程负责，消费脚本仅检查 inventory 摘要格式。

ETL runner 与接管脚本共用 `scripts/etl-completeness-filter.jq`。八字段就绪证明
绑定数据库、报告及 manifest 摘要，未知/旧格式拒绝。事务逐项记录归档与提升，
失败仅撤销已发生的移动；Go 停止或旧目录恢复失败时保留所有数据并阻止启动旧服务，
明确报告回滚未完成。finalize 通过 `--finalize-legacy-id` 把冻结 ID 传给 takeover；
子脚本必须确认名字仍绑定该 ID 且 ID 仍停止，不重绑名字、不再次停旧，也不自行
恢复旧服务。外层按实际目录回位结果恢复原 ID，原本已停止的容器不会被启动。
独立 takeover 的恢复同样按冻结 ID，Go 停止失败阻止启动旧服务。生产健康探测取
实际绑定 IP（通配地址映射对应地址族的回环），IPv6 URL 加括号。
这些脚本和离线 fixture 不进入最终 runtime 镜像；不改变 Generation、Provider 或
前端数据流。正式操作门槛以 [迁移手册](production-migration-runbook.md) 为准；
本地合成测试不证明正式 inventory、现场切换或正式迁移验收。

## 1. 全局结构

运行时是一个 Go 进程，提供 React/Vite 静态 SPA、HTTP/SSE API 和同源资产。Node/pnpm 只用于构建。`src/app/**/page.tsx` 是 React 页面模块，不是 Next 服务端路由。

```mermaid
flowchart TB
  Source[Product Schema / Catalog] --> App[App 装配与运行配置]
  Source --> Public[安全 Schema / Discovery 投影]
  Public --> SPA[React 工作区与管理页]
  SPA --> HTTP[HTTP / SSE 与鉴权]
  HTTP --> Intent[Chat / SkillRun / Processing / Scene / Canvas]
  HTTP --> Kernel[Generation 公开任务内核]
  Intent --> Kernel
  App -. 注入端口与仓储 .-> Intent
  App -. 注入端口与仓储 .-> Kernel
  Kernel --> Port[Provider Port]
  Port --> Wire[协议 Adapter]
  Wire --> Upstream[上游服务]
  Kernel --> Assets[本地资产 / 物化 / 鉴权交付]
  Assets --> SPA
```

图中虚线是启动装配，实线是声明或运行数据流。代码依赖通过调用方定义的端口隔离实现；Generation 不 import Provider 或 SQLite 实现。

Catalog 加载时统一检查 URL 产物映射（`provider_options.result_assets`、`response_aliases`、`response.url_field`）具有非空的 `asset_hosts`，避免已执行上游任务后才发现没有可用下载域名。检查按已有 Schema 映射声明执行，不按 Provider 名维护域名表；内联报告、Base64 图片和本地转换不要求远端域名。冻结声明保持原值，实际 URL、HTTPS 与重定向域边界仍由下载器逐次校验；加载通过不代表域名正确、上游可用或产物验收通过。

### 内部实现要点与保留边界

> 细则（约 37.1 KB）已移至 `docs/architecture/01-global-structure.md`「内部实现要点与保留边界」。

## 2. 事实与写权限

### 已交付模型作为后续任务来源（#169/#170）

一次真实 Agent 重拓扑→绑骨→动画计划的只读冻结记录确认首步引用 refine 而非 preview，Remesh 使用 `2026-10-13.1` 且无 `model_parameter`。这些记录不是原始上游 HTTP 抓包；请求字段由本机真实 Adapter 的 mock HTTP 捕获补证。详细范围和浏览器限制见 #169/#170 关联 Issue/MR 的回执。

- Generation 在 owner、成功终态、能力和同 Provider 校验后，通过来源 Task 冻结的 Offering 查找**来源** Adapter。可选 `DependencyJobResolver.ResolveDependencyJob(DependencyJobRequest)` 只从 Offering、Job、Opaque 做纯投影，不访问网络、不提交付费请求。未实现该端口的 Adapter 保持单阶段身份；来源 Adapter 不可用则拒绝解析。内核不解析 Provider 私有检查点，返回引用必须有非空 remote ID 且 Provider 与来源一致。
- `TaskDependency.UpstreamJob` 表示来源的已交付结果引用，不必等于来源 Attempt 的首次提交身份。（#835 起 Meshy 文生为一次调用，新任务的冻结身份即结果身份；`ResolveDependencyJob` 只为 #835 前冻结的两阶段快照保留下面这条解析，见 `internal/providers/meshy/legacy_refine.go`。）历史上 Meshy 自动精细化声明（对象及历史 `true`）从严格解析的 `refine_task_id` 取得结果；缺失、损坏或待派发意图不能回退 preview。单阶段来源维持原 Job。来源公开 Task、preview Job 和 Opaque 都不被改写；remote ID 仅留在服务端冻结记录与 Adapter 请求中，不新增公开字段。
- PreparedInput 沿用原有 dependency 字段及哈希形状冻结结果引用。`SubmitPrepared` 重新解析并比较；旧 preview 冻结输入与新结果不符时返回冲突，必须重新准备和确认，不能复用原批准。启动新 Attempt 前，Generation 经 `TaskAdmissionStore.AdmittedPreparedInput` 从 SQLite 的 owner/task 范围内读取 bound execution grant，再用 `GetPreparedInput` 校验哈希并比较依赖快照。该检查在 `Provider.Start` 和私有付费派发许可之前，覆盖已经接受的排队及重试退避任务。已确认的不一致、缺失或哈希损坏以不可重试 `invalid_input` 和安全事件 `attempt.task_dependency_changed` 终止；暂时读取失败、取消或缺少核验端口只返回不可用错误，不派发、不判无效终态，保留原 Task 和 Grant 供租约恢复后重试。
- 不依赖未持久化的 `Task.Admission`，不新增表或迁移。无 bound grant 的历史任务保留原行为；缺少可选仓储端口仅兼容无 PreparedInputStore、无内存 Admission 的旧仓储。已开始的付费作业继续 Observe 既有检查点，不重新提交；历史终态不变。
- #170 仅移除 Remesh 的 `provider_options.model_parameter`，使新请求不再注入未文档化的 `ai_model`。依据为 2026-10-13 获取的 [Meshy Remesh 官方文档](https://docs.meshy.ai/en/api/remesh)。application revision 为 `102`，Remesh Offering revision 为 `2026-10-13.1`；`v1` 路由和内部模型身份 `meshy-processing` 保留。其他 Offering 的模型参数不受影响；旧冻结 Offering 不重写。

上述依赖与批准读取在新 Attempt 持久化为 `SUBMITTING` 之前完成；否则暂时读失败后的非幂等恢复会被误判为“上次付费提交结果不明”。已处于 `SUBMITTING` 的历史不确定提交仍按原防重复付费规则处理。

本机回归覆盖真实 Meshy Adapter 的 mock HTTP preview→refine 成功物化后，新的 PrepareInput→Grant→Submit→Start 对 Remesh、Retexture、Rigging 的请求均引用 refine；同时覆盖历史冻结冲突、重开 SQLite 后的排队/重试拦截，以及批准记录或冻结输入读取失败后，同一 Task 使用原 Grant 恢复成功。该证据不是上游真实付费链验收，也不是部署证据。

| 事实 | 负责写入 | 消费方式 |
|---|---|---|
| 产品契约和展示配置 | Catalog 构建/校验 | 各层读取；浏览器只看公开投影 |
| 管理员发布的 Agent 内容与启停选择 | AgentConfiguration，经版本仓储 CAS 写入 | 新轮次冻结已发布版本；挂起轮次继续其 checkpoint |
| 用户自建 Skill | `personal_skills`，每条记录带 owner ID | Principal 限定读取、编辑与删除（`PUT`/`DELETE chat.skills.creation.item_route`，仅 `owner_id` 与 ID 同时匹配才写，否则对外 404，#152/#238）；编辑整体替换内容且 ID 与创建顺序不变，删除或编辑不改写已冻结快照；新轮次将本人的 Skill 与共享配置合并后冻结，其他用户看不到 |
| 会话、意图、步骤 | Chat / Processing / SkillRun | 引用 Task，不改其终态 |
| 冻结输入与执行授权 | Generation / ExecutionGrant | owner、session、Offering 修订、字节与幂等身份绑定 |
| 公开 Task/Attempt、Observation 应用、终态 | Generation | HTTP/Agent/Plan 只提交、观察或取消公开操作 |
| 资产所有权、字节、READY 证据 | Assets 与资产仓储 | 内核据此判成功；客户端下载同源资产 |
| Scene/Representation、画布修订、截图来源 | Scene / Canvas / Capture | 稳定 ID、版本与明确来源，不猜历史关系 |
| 上游 job 与私有检查点 | 协议 Adapter，经内核持久化 | 服务端使用，不进入用户可见事实 |

例外：离线 ETL 导入（`cmd/art-ai-etl` → `internal/etl`，经 `internal/adapters/sqlite/generation_import.go` 的 `ImportGenerationTasksAndAssets`）把旧库合并出的任务直接写入 `generation_tasks`、`generation_attempts`、`generation_assets` 与 `generation_usage_ledger`，不经 Generation 状态机；它只在迁移时离线运行，不属于运行时写入，运行时的公开 Task/Attempt 仍只由 Generation 写入。

同名会话不合并。Chat session 是用户感知的创作任务；Generation Task 是其中一个具体生成或处理步骤。Task ID 永不替换为上游 ID。

## 3. 后端模块职责

> 细则 37 行（约 8.8 KB）已移至 `docs/architecture/03-backend-modules.md`「原文块 1：3. 后端模块职责」。（表格）

### 供应商状态（#1263）

`internal/providerstatus` 按供应商汇总队列、执行中与最近失败率，在服务端判定状态；只读 Generation 的任务事实，不推进
Task，不参与提交准入。数据流：`generation_tasks` → `sqlite.Repository.ProviderTaskCounts` → `GET /api/v1/provider-status`
（登录可读，全平台合计）→ 余额弹框的状态表，前端按 Schema 间隔轮询、页面隐藏时停止。口径、缓存与前端细则见
`docs/architecture/08-product-interaction.md`「同一弹框里的供应商状态（#1263）」。

### 资产清单（#327；验收记录见 #327）

> 细则（约 8.4 KB）已移至 `docs/architecture/03-backend-modules.md`「资产清单（#327；验收记录见 #327）」。起首：模块边界。 `internal/assetlist` 只拥有清单工作流：`Propose`、`Edit`、`Decide`、`Get`、`List` 与 `ListSession`，以及从 `application.asset_list` 派生的限额、类型、路线、状态和文案；

### 长程推进（#328；验收记录见 #328）

> 细则（约 12.5 KB）已移至 `docs/architecture/03-backend-modules.md`「长程推进（#328；验收记录见 #328）」。起首：调度器。 `internal/assetlistrunner` 是清单的长程推进循环：默认每 2 秒一个 tick（`application.asset_list.execution.poll_int…

### 验收看板与整批交付（#329；验收记录见 #329）

> 细则（约 7.8 KB）已移至 `docs/architecture/03-backend-modules.md`「验收看板与整批交付（#329；验收记录见 #329）」。起首：迁移与决定历史。 `0102_asset_list_item_reviews.sql` 新建 `asset_list_item_reviews`：每一版结果的决定追加一行（`approved`/`re…

### 对话裁图作为会话图片交付（#552，本机 Go 与前端测试覆盖）

> 细则（约 5.1 KB）已移至 `docs/architecture/03-backend-modules.md`「对话裁图作为会话图片交付（#552，本机 Go 与前端测试覆盖）」。起首：`crop_image_regions`（`implementation_key: image.crop`，#331）原本只把裁图存成本人的 `list_crop` 输入资产并返回 `input_as…

### Agent 付费步骤的批准规则（#665）

> 细则（约 31 KB）已移至 `docs/architecture/03-backend-modules.md`「Agent 付费步骤的批准规则（#665）」。起首：Agent 发起的步骤。

### 凭据种类与个人访问 Key（#332；源码已实现，本机 Go 与前端测试覆盖；管理端 API、每 Key 用量统计、整体开关与管理页面已实现）

> 细则（约 10.6 KB）已移至 `docs/architecture/03-backend-modules.md`「凭据种类与个人访问 Key（#332；源码已实现，本机 Go 与前端测试覆盖；管理端 API、每 Key 用量统计、整体开关与管理页面已实现）」。起首：凭据种类。 `access.Principal` 带一个明确的凭据种类（`access.Credential`）：`browser_session`（已登录的浏览器 Cookie）、`deployme…

### 用户项目组与项目组支出占比（#599；PR 1 用户项目组 KEY 与 PR 2 支出占比的源码已实现，本机 Go 与前端测试覆盖）

> 细则（约 5.2 KB）已移至 `docs/architecture/03-backend-modules.md`「用户项目组与项目组支出占比（#599；PR 1 用户项目组 KEY 与 PR 2 支出占比的源码已实现，本机 Go 与前端测试覆盖）」。起首：「项目组」是管理员给用户打的一个分组标签，用来按组看支出。

### ETL 迁移完整性

> 细则（约 4.2 KB）已移至 `docs/architecture/03-backend-modules.md`「ETL 迁移完整性」。起首：`internal/etl` 对同一只读 SQLite 事务中的源快照执行各表独立 COUNT、账本 `COUNT(DISTINCT taskId)` 与 `SUM(estimatedCredits)`，再由各 loader 记录实际迭代行数。

### Catalog 内部职责

外部仍使用 `catalog` 包，拆文件不改变公共 imports 或 JSON 合同。

| 文件 | 职责 |
|---|---|
| `catalog.go` / `schema_types.go` | 加载、查找、选择入口 / 产品声明类型 |
| `public_projection.go` / `schema_clone.go` | 服务端→公开字段裁剪 / 嵌套配置复制 |
| `input_normalization.go` / `offering_validation.go` | 参数与跨参数规则执行 / Offering 合同校验 |
| `application_validation.go` / `validation_helpers.go` | 总体校验编排 / 通用校验原语 |
| `provider_connections.go` / `provider_discovery_validation.go` / `provider_webhook_validation.go` | 连接、能力与映射 / 发现投影 / 回调合同 |
| `runtime_validation.go` / `asset_validation.go` / `legacy_validation.go` | 运行策略 / 输入与资产交付 / 兼容及迁移合同 |
| `canvas_validation.go` / `chat_validation.go` / `content_validation.go` | 画布、Agent 工具和产品内容校验 |
| `administration_validation.go` / `authentication_validation.go` | 管理与认证合同 |
| `task_history_validation.go` / `task_stream_validation.go` | 历史与事件投影合同 |
| `skills.go` / `skill_recipes.go` / `chat_validation.go` | Skill 声明加载与校验；执行配方转换在适配层。`chat.skills.system_skills` 声明由 Product Schema 自带、绑定 Agent 工具的系统 Skill（`SkillSchema.tool` / `requires_image` / `default_message`；`requires_image` 字段与前端解析保留给自定义 Catalog，#593 起默认的两条系统 Skill 不再声明它；默认是“三视图”和“四视图”（#550 新增 `system-four-view`）→ 都绑定 `create_three_view`；#548 起两条的提示词含完整三视图/四视图做法（共享正文逐字相同），并声明 `slug`（`three-view`/`four-view`）与 `description`；`GET chat_skills` 与有效配置投影对带 `tool` 的系统 Skill 按请求语言经 `TextLocalizer` 本地化 `name_zh`/`prompt`/`default_message`，个人与发布 Skill 是用户内容、保持原文，存储的 Skill 与 Agent 指令不变；#104/#62 I18N-03），`tool_directive_template` 是选中时给 Agent 的系统上下文模板，`style_directive_template`（#564）是选中风格 Skill 时写出名称与一句摘要的系统上下文模板；校验要求绑定的 Agent 工具已声明、无风格 Skill 字段 |
| `agent_configuration.go` | 管理配置的有限字段、路由/权限、MCP 预置/私有连接与安全投影校验 |
| `cost.go` / `image_size.go` / `image_protocol.go` / `provider_routes.go` | 通用费用、尺寸及声明式 wire 规则评估 |
| `provider_deprecations.go` | Provider 弃用基线（`application.provider_deprecations`，#329）与停用生成模型的后继（`runtime.frontend.retired_generation_models`）校验 |

### 独立模型上传与来源身份

> 细则（约 53.2 KB）已移至 `docs/architecture/03-backend-modules.md`「独立模型上传与来源身份」。起首：`application.runtime.input_assets.model_profile` 声明可公开的输入 profile、修订号、格式、文案和资源上限。

### Meshy 扩展步骤与非模型附件

> 细则（约 8.4 KB）已移至 `docs/architecture/03-backend-modules.md`「Meshy 扩展步骤与非模型附件」。起首：UV 展开、尺寸调整、可打印性分析、打印修复、多色打印和独立文本动作共用 Meshy Adapter 与 Generation Task。

### Meshy 生成模型与弃用基线（#329，本机测试与 Mock 浏览器验收）

> 细则（约 33.2 KB）已移至 `docs/architecture/03-backend-modules.md`「Meshy 生成模型与弃用基线（#329，本机测试与 Mock 浏览器验收）」。起首：官方合同核对表、取舍理由与核对日期见 `docs/provider-schema-architecture.md`「Meshy 官方合同基线」。

### Meshy webhook 的载荷版本守卫与路由切换（#942）

官方写明 webhook 的载荷版本属于 webhook 本身，与创建任务的路由版本无关（v2 webhooks 页，2026-12-09 读取；两种形态的 fake 样本均为 `constructed`）：v1 webhook 投递 v1 体，v2 webhook 投递带 `output` 的 v2 任务对象，Creative Lab 在 v2 webhook 上仍是 v1 体。Plinth 把 webhook 改成 v2 的前后、以及 #835 各分组把 Offering 从 v1 路由迁到 v2 路由的过程中，任一 Offering 都可能收到另一种形态。契约：

- **守卫在 Adapter 层，双向。** `internal/providers/meshy` 的 `DecodeWebhook` 按载荷有无 `output` 键判形态（`/openapi/v2/text-to-3d` 分端点任务体在顶层结果旁也带 `output`，带顶层 `model_urls` 的体不算 v2 对象，#835 前冻结、未声明 `task_endpoint` 的文生 Offering 照常读取），Offering 只读一种形态（声明 `task_endpoint` 的读 v2 对象，其余读 v1 体）。错版本的载荷不推进任务：v1 体到 v2 Offering 没有 `output.*` 可读；v2 对象到 v1 Offering 在顶层读不到结果，不报错而不带产物，不守卫就会零产物完成。守卫不新增任务状态，任务继续由轮询推进，已付费任务的结果不丢。
- **内核报告丢弃。** Adapter 返回带原因的 `generation.WebhookNotApplicableError`（`errors.Is(err, ErrWebhookNotApplicable)` 仍成立，既有的两阶段旧任务也走它）；`IngestProviderWebhook` 的 `ProviderWebhookResult` 增加 `Dropped` 与 `DropReason`，不改任务状态、不当作非法载荷。
- **丢弃有日志。** `internal/transport/httpapi` 在确认收到（避免对方重试）后写告警日志 `provider webhook dropped as not applicable`，带 `request_id`（同响应头 `X-Request-ID`）、`provider_id`、`remote_id`、`task_id` 与 `reason`；日志不含载荷。
- **在途任务不要求用户重做。** 任务冻结提交时的 Offering 快照，读取与删除继续走快照里的路由；分组上线只影响新任务，旧路由任务自然收尾，不重发。发布前核对与排空步骤见 `docs/deployment.md`「Meshy 迁移的发布前核对（#942）」。
- **fake。** `meshy/core.Webhook` 增加 `Version`（缺省 v1），按 webhook 的版本而不是任务的路由版本决定投递体与 `Meshy-Webhook-Version` 头；此前 fake 对 v2 路由任务总是投递 v2 对象，与官方不符，已改正。登记表 `meshy-openapi-v1/webhook-sender` 记录构造部分。
- **局限。** 守卫只看载荷形态，不读 `Meshy-Webhook-Version` 头（HTTP 层不把请求头交给 Provider，且形态与头一一对应）；两种形态没有真实投递样本。fake 给 v2 路由任务的 v1 体按删 `input`、`output` 构造，与 2026-11-20 真实 GET 样本（分端点任务体顶层结果与 `output` 并存）对不上；真实 v1 体若带 `output`，它不会被丢弃，而是由声明 `task_endpoint` 的 Offering 读 `output.*` 完成（`TestPerEndpointShapedV1BodyStillCompletesAV2Offering942`），不带时被丢弃、由轮询完成，两种结果都不丢产物。取样缺口见登记表 `meshy-openapi-v1/webhook-sender`。

### Meshy Creative Lab 的阶段与来源合同

> 细则（约 28 KB）已移至 `docs/architecture/03-backend-modules.md`「Meshy Creative Lab 的阶段与来源合同」。起首：默认 Catalog 登记九类 Creative Lab 模板的 17 个阶段 Offering。

### Tripo 原生处理

> 细则（约 11.6 KB）已移至 `docs/architecture/03-backend-modules.md`「Tripo 原生处理」。起首：2026-10-17 核对当前官方 [Auto Rig](https://developers.tripo3d.ai/en/docs/animations-rig) 与[定价](https://dev…

### Tripo / Meshy 的重试、轮询、并发与保留期（#460，未调用真实上游）

> 细则（约 3.9 KB）已移至 `docs/architecture/03-backend-modules.md`「Tripo / Meshy 的重试、轮询、并发与保留期（#460，未调用真实上游）」。起首：本节记录 #460 的架构事实；

### Rodin / Hyper3D 的重试与参数（#460 C25–C32）

> 细则（约 3 KB）已移至 `docs/architecture/03-backend-modules.md`「Rodin / Hyper3D 的重试与参数（#460 C25–C32）」。起首：C25 重试：只在确认未受理或官方写明退款时自动重试（#1212），各家类别与次数见 `docs/provider-error-codes.md`。

### 上游并发池（#468）

> 细则（约 5.1 KB）已移至 `docs/architecture/03-backend-modules.md`「上游并发池（#468）」。起首：上游账号的并发名额是全平台共享的：Tripo 的 format-convert、texture、refine 共用官方默认的 5 个名额，平台所有用户共用一个账号。

### 自动补齐排队与成功后空转（#510）

- **等名额不再睡一个扫描间隔**：对账器发现平台自己的计划名额（`auto_completion.max_inflight_plans`）已满时，记录原因写 `slot_wait`，下次检查按 Schema 新增的 `slot_wait_interval_milliseconds`（默认 15000，必须为正且不大于 `scan_interval_milliseconds`，加载期校验）安排，而不是 `scan_interval_milliseconds`（默认 300000）；上一轮是 `slot_wait` 且名额仍满时只数一次在途计划并重排，不重读该任务的格式。没有引入名额释放事件：名额由短间隔轮询接住，等待记录之间按 `next_run_at` 先后轮转。
- **排队时间不计入期限**：`deadline_hours` 仍从 `first_run_at` 起算，但紧接一次 `slot_wait` 的一轮把 `first_run_at` 推后刚等的时长（至多两个等名额间隔，进程停摆期间的时间仍计入），批量排队再长也不会因为期限被一刀切放弃；拿到名额后才开始真正消耗期限。持久表没有新增列。
- **并行度**：`max_inflight_plans` 的默认值由 1 改为 2（Catalog revision `2026-11-24.510.1`）。本地 glTF 转换的 Offering 仍声明 `max_concurrent: 1`，两个本地计划同时在途时第二个在适配器内等槽，最多多占一个协调器 worker；免费本地路线与付费 Meshy 路线可以并行。
- **单条失败不挡队**：某条记录这一轮报错时，对账器把它按扫描间隔推后并继续处理其后的记录，扫描结束返回第一个错误供 App 记日志；此前直接返回，失败记录每拍都排在最前，后面的记录看不到。
- **成功后观察不空转**：`generation.observePostSuccess` 在「当前 Attempt 没有上游作业」或「适配器未注册」时不调上游、不写事件，把 `next_action_at` 推后 `max(post_success.interval_seconds, 成功以来已过时长)`（约每次翻倍的退避），封顶于成功后观察 deadline，保证 finalizer 按时收尾（有上游作业时，到期先只读一次上游再收尾，不派发付费，#1442）；此前只释放租约，任务一直到期，协调器每拍领取并重写一次直到 deadline。
- **花费按单位记账与封顶（#1081）**：迁移 0122 为 `model_delivery_auto_completions` 增列 `paid_native_json`，按供应商单位各记已花金额；单次与每任务上限也按单位声明，不同单位不相加、不换算，报价未知时不自动付费。升级前的旧积分金额与付费次数原样保留，继续约束升级后的同一任务。资产清单读取另带按单位的预计花费，只作提示。细则见 `docs/architecture/07-generation-processing.md`「#1081」。
- **验证范围**：`internal/modeldelivery/auto_completion_slot_wait_510_test.go`、`internal/providers/upstreampool/pool_vanished_waiter_510_test.go`、`internal/generation/post_success_idle_510_test.go`（「无上游作业」路径与「适配器未注册」共用同一实现，只测了后者），全部用 fake 时钟。未做批量或多用户的端到端验收。

### Tripo P2 低模的官方价与启用（#192）

> 细则（约 4.9 KB）已移至 `docs/architecture/03-backend-modules.md`「Tripo P2 低模的官方价与启用（#192）」。起首：源码与本机/fake 测试已完成；

### Tripo 几何工作流的禁用候选（#185 第一批）

> Decimate 三角、Segment、Complete、Quick Cap（修复 429 后重验通过）与下文两项 Smart Segmentation 在默认 Schema 启用；Decimate 四边形资格未通过，保持停用。合入条件、资格结果与证据边界见下文「Tripo 几何与分件的启用」。本节和以下两节保留各批次的合同记录。

默认 Catalog 登记 `tripo/geometry/decimate-triangle`、`decimate-quad`、`segment`、`complete`、`quick-cap`，均为 `enabled:false`，不登记 legacy model，不构成公开可执行或真实交付资格。前两项复用 `remesh`；后两类能力为 `mesh-segmentation` 与 `mesh-completion`。Schema 声明端点、模型、参数、精确来源、输出及费用，Adapter 仅将这些协议能力路由到既有原生处理路径，不另建 Task 生命周期、上传入口或公开结果表。

[Decimate](https://developers.tripo3d.ai/en/docs/mesh-decimate) 使用 v3 `mesh/decimate`、模型 `v3.0`，三角形与四边形是两个固定拓扑合同，基础估算分别35与40。`bake`、`smart_uv` 固定为真；可选整数 `face_limit` 分别限制为500–20000与500–10000，省略时不发送。 [Segment](https://developers.tripo3d.ai/en/docs/mesh-segment) 使用 `mesh/segment`、`v2.0-20260430`，基础40，默认详细粒度并固定按连通性拆分。两类只接本人已成功、同 Provider 的精确原生 Tripo v3.1 生成 Offering 的 `upstream_job`（Decimate 起初是 full 文生与图生两个，#276 起另含 `tripo/tripo-v3.1-multiview/image-to-3d`，见「高模到游戏低模」；Segment 仍是前两个）；不能把任意 Task ID、上传 token、URL 或其他处理结果视为该来源。

[Complete](https://developers.tripo3d.ai/en/docs/mesh-complete) 使用 `mesh/complete`、`v1.0-20250506`，只接本候选 Segment Offering 的成功原生任务。AI补全（50）与快速封闭（30）是不同操作语义，分别固定 `ai_completion` 与 `quick_cap`，不能作为失败或质量回退。当前候选省略官方可选 `part_names`，按官方行为处理全部部件；不接受调用方传入部件名或参考图。未建立稳定部件身份和选择传播前，不将全部部件模式表述为部件选择已经实现。

五项均冻结原始 GLB 和五个独立必需导出 FBX、OBJ、STL、USDZ、3MF，复用原生处理的字节绑定、每格式派发许可、未知停发、重启恢复、原始小数积分、最终 GLB EOF 摘要检查和普通内核物化。每次 [高级转换](https://developers.tripo3d.ai/en/docs/models-convert) 固定PNG、bake、blender preset、不保留动画，贴图边长默认8192、随会话用途的贴图预算取更小值（#292）；不传 decimation 的 `quad` 参数，因转换 `quad=true` 会强制 FBX。按[官方价格](https://developers.tripo3d.ai/en/pricing)每次高级转换估算10，首个原生 POST 前冻结并批准基础加50，总估算依次85、90、90、100、80。任何必需格式缺失或字节校验失败仍失败，不能降为可选。

本地契约测试覆盖精确 wire、真实 Catalog 的成本与来源、错误输入在许可前拒绝、结果未知不重发、已知作业只读恢复、五次导出的逐阶段恢复和冻结身份；不证明上游实际成功或六格式实际字节资格。真实端点及全部必需资产、鉴权、页面和恢复验收前保持禁用。#185 的稳定部件身份/选择与传播、原生 file-token/import、Smart Segmentation 的公开交付、P2/bbox 编辑，以及原 Issue 范围内 Refine/Stylize 的当前可用合同仍需后续核实和交付，不因该候选的登记而记完成。

### Tripo Smart Segmentation 的禁用候选（#185 第二批）

> 细则（约 5 KB）已移至 `docs/architecture/03-backend-modules.md`「Tripo Smart Segmentation 的禁用候选（#185 第二批）」。起首：Catalog 增加图片与模型两个不同 Offering，仍为 `enabled:false` 且无 legacy model。

### Tripo Smart Segmentation 的完整交付合同（#185 第三批；源码合同，仍为停用候选）

> 细则（约 5.7 KB）已移至 `docs/architecture/03-backend-modules.md`「Tripo Smart Segmentation 的完整交付合同（#185 第三批；源码合同，仍为停用候选）」。起首：该阶段只含合同与 Adapter，Offering 保持禁用。

### Tripo 几何与分件的启用（#185，revision `2026-10-21.185.3`）

> 细则（约 16.9 KB）已移至 `docs/architecture/03-backend-modules.md`「Tripo 几何与分件的启用（#185，revision `2026-10-21.185.3`）」。起首：官方合同复核。 重新读取 [Retopology](https://developers.tripo3d.ai/en/docs/mesh-decimate)、[Mesh Segmentation](h…

### 高模到游戏低模：保贴图降面路径（#276；源码与本机 Go 测试（含对着 fake 上游的整栈用例）已完成，fake 栈脚本与浏览器验收未做，未调用真实上游）

> 细则（约 14.5 KB）已移至 `docs/architecture/03-backend-modules.md`「高模到游戏低模：保贴图降面路径（#276；源码与本机 Go 测试（含对着 fake 上游的整栈用例）已完成，fake 栈脚本与浏览器验收未做，未调用真实上游）」。起首：问题：细节最好的模型出高面数（Meshy 7.1 默认约 25 万到 790 万面，Rodin 默认 Raw 网格 200 万面，Tripo v3.1 full 默认 200 万面上限），进不了引擎；

### 游戏用途的真实核实与订正（#294；源码与本机 Go 测试（含对着 fake 上游的整栈用例）已完成，fake 栈脚本与浏览器验收未做，本次未调用真实上游）

> 细则（约 14.5 KB）已移至 `docs/architecture/03-backend-modules.md`「游戏用途的真实核实与订正（#294；源码与本机 Go 测试（含对着 fake 上游的整栈用例）已完成，fake 栈脚本与浏览器验收未做，本次未调用真实上游）」。

### 资产检查与原子写入

> 细则（约 40.9 KB）已移至 `docs/architecture/03-backend-modules.md`「资产检查与原子写入」。起首：`internal/assets/local/isolation.go` 是交付字节检查入口。

### 可选的上游调用脱敏录制（#233，本机测试与对着 fake 栈的测试通过）

> 细则（约 9.4 KB）已移至 `docs/architecture/03-backend-modules.md`「可选的上游调用脱敏录制（#233，本机测试与对着 fake 栈的测试通过）」。起首：要解决的问题。 自行部署的使用方出问题时，需要拿得出上游的结构证据来完善 fake。

### 诊断包导出（#234，本机测试与对着 fake 栈的测试通过）

> 细则（约 10.3 KB）已移至 `docs/architecture/03-backend-modules.md`「诊断包导出（#234，本机测试与对着 fake 栈的测试通过）」。起首：要解决的问题。 #233 让正式程序能记下上游的结构证据；

## 4. 前端职责与数据流

```text
Go shell 安全注入 Product Schema
  → web/src/main.tsx 校验入口
  → ProductSchemaProvider 按 Schema 路由刷新公开声明
  → ProductRouter 根据声明、路径和认证投影 React 页面
  → 工作区组件 / 共享 hooks
  → 浏览器 API client → 同源 Go API
  → 稳定视图模型与 session store → Canvas / Agent / 任务与历史展示
```
项目数据流（#240）：`ProjectSwitcher` 与右侧栏 `ProjectPanel` 经 `src/lib/projects/browser-client.ts` 读取公开路由；选择项目时调用 `PUT chat_session_project` 并更新 chat store 的 `projectId`，新建会话把 `project-store` 中当前项目传给 `createSession(title, projectID)`。项目面板按项目重建，风格指南、约定、资产与资产清单各自读取、各自重试（#1385，细则见 04 分册），提升图片走 `POST project_promote`（来源只允许本人输入资产或已完成 Task 产物），删除资产先显示确认；风格锁定面板的三态来源经 `PUT chat_style_lock` 的 `source` 成员保存，继承/关闭时本会话编辑控件禁用。公开 Schema 只带项目限额、种类与约定字段名，文案全部来自 `content.messages` 的 `ui.project.*`。

对话发送接口仍可接收按消息图片 slot 指定的 `attachmentPurposes`（Catalog `chat.attachment_purposes` 与 `api.attachment*` 字段名保留）。服务端校验用途与附件归属，将 slot 转成句柄并冻结到轮次；没有该字段的请求沿用原行为。声明 `reference_purposes` 参数的工具按 Schema 英文描述使用这些用途：`input` 图排在参考图首位，超限后用途指向的图不在实际参考图中则拒绝提交。画板源与指定输入图冲突，或同一参考 URL 重复导致位置无法区分时拒绝；未声明用途参数的工具不伪造用途。

#697 起前端不再展示、也不再发送附图用途：输入区没有每图用途行与批量「用途」行，消息正文不再追加「（附图用途：…）」，也不再有「当作输入图最多一张」的发送前拦截；`ChatTurnOptions.attachmentPurposes` 只作为已弃用的类型保留，浏览器客户端不编码它。本地草稿与排队回合不再写用途，读取 #697 之前存下的 `purpose`/`purposes`/`attachmentPurposes` 时直接忽略（不报错、不迁移）。附图仍是本轮的隐式参考图；不带用途时 `refine_image` 走编辑模板，与此前「不选用途」一致；Agent 仍可自行填写 `reference_purposes`。服务端字段、Catalog 键与校验、`purposes.go`/`anchors.go` 的读取本版保留，兼容旧客户端、兼容 API/MCP 与排队中的旧回合，之后单独清理。只在前端展示用途的文案键（`ui.studio.composer.attachment.purpose*`、`note_*`、`ui.unavailable.reason.composer.attachment_purpose_single_input`）已从 Catalog 删除。真实模型验收尚未完成。

> 细则 52 行（约 136.4 KB）已移至 `docs/architecture/04-frontend.md`「原文块 1：4. 前端职责与数据流」。（表格）

浏览器视为无互联网环境；脚本、字体、模型、纹理、Worker、WASM、环境贴图及懒加载依赖都随产物交付或由服务端缓存后同源提供。不能依赖浏览器旧缓存或在线回退。

同意 UI 以 session 实例持有观察结果：切换即隐藏旧请求，晚到回包隔离，按钮决策绑定当前 request ID，双击在发请求前同步锁定。路由、轮询周期和文案仍读 Schema。

**展开编辑框的受理回调（#188）。** `Composer` 的 `onSend` 从无参改为接收 `onAccepted` 回调；Enter、折叠发送按钮和展开对话框发送按钮统一走 `submit`，只有父级确认已被服务端接管或进入发送队列后才调用回调关闭展开编辑框。拒绝或失败不调用，编辑框和原文保留；`chat-column.tsx` 把回调包在发起发送的会话身份检查里，发送期间切换会话不会关闭新会话的编辑框。排队分支在清空输入与草稿后同样算受理。验证：`composer-editor.test.tsx`（受理关闭/拒绝保留/再次打开/IME 与 Shift+Enter）、`chat-column-wiring.test.ts`（回调接线与排队分支）、`chat-choice-wiring.test.ts`（选择卡答复不受影响）。未做浏览器人工验收。

### 浏览器最低版本与错误上报的请求 ID（#387）

> 细则（约 3.9 KB）已移至 `docs/architecture/04-frontend.md`「浏览器最低版本与错误上报的请求 ID（#387）」。起首：最低版本：Chrome / Edge 111、Firefox 128、Safari 16.4（只面向 PC 桌面浏览器），唯一真源是 `package.json` 的 `browserslist`。

### 重复读取的节奏与登录失效（#385）

> 细则（约 4.9 KB）已移至 `docs/architecture/04-frontend.md`「重复读取的节奏与登录失效（#385）」。起首：要解决的问题。 自行部署实例的一份日志（约 34.6 万条请求）里，`agent/consent`（31.4%）、`agent/params`（24.3%）、`skill-runs`（23.0%）三个重复读取占 78.7%；

### 排队消息、跨标签页认领与回复停滞（#665，本机前端测试覆盖）

> 细则（约 8.1 KB）已移至 `docs/architecture/04-frontend.md`「排队消息、跨标签页认领与回复停滞（#665，本机前端测试覆盖）」。起首：排队与持久化。 回合进行中发出的消息进 `useSendQueueStore`（`src/store/send-queue-store.ts`），按会话存在 `localStorage` 的 `plinth.queuedTurns`；

### 对话发送的幂等键（#665，本机 Go 与前端测试覆盖）

> 细则（约 7.1 KB）已移至 `docs/architecture/04-frontend.md`「对话发送的幂等键（#665，本机 Go 与前端测试覆盖）」。起首：开始一轮对话的请求（`POST runtime.http.legacy_routes.chat_messages`，默认 `/api/chat/sessions/{sessionID}/messages`）可以带 `Idempotency-Key` 请求头。

### 对话消息的 Markdown 子集（#333）

> 细则（约 4.3 KB）已移至 `docs/architecture/04-frontend.md`「对话消息的 Markdown 子集（#333）」。起首：助手消息按 Markdown 子集显示，用户消息仍按输入原样显示（`whitespace-pre-wrap` 纯文本，句柄照旧是标签）。

### 会话范围、画布保存与截图

> 细则（约 36.2 KB）已移至 `docs/architecture/04-frontend.md`「会话范围、画布保存与截图」。起首：`src/lib/workspace/session-scope.ts` 以 session ID 和切换版本标记异步范围。

## 5. Schema 如何控制产品常量

唯一内容源是 `internal/catalog/default_catalog.json`。声明→严格校验→服务端配置/业务使用→安全公开投影→通用前端呈现，禁止页面或 Handler 再建 Provider/模型/能力配置树。

| 产品声明 | 消费者 |
|---|---|
| Offering 身份/修订、模型、Capability、推荐与排序 | Catalog、装配、Generation、Offering discovery、模型选择 |
| 参数、默认值、条件、输入/输出、费用 | 输入归一化、冻结/成本、Adapter 与通用参数表单 |
| API/兼容路由、请求字段、公开投影与事件白名单 | routing、Transport、浏览器 client、历史与任务呈现 |
| 文案、控件、选项、状态样式、导航与权限；界面语言与各语言 bundle（`localization`，见 §5.1） | 公开 Schema（按请求语言投影）、UI、访问服务 |
| Capability 展示名、个人 Skill 创建路由与名称上限、旧 Skill 类别元数据和余额/任务状态文案 | Product Schema 公开投影、工作区面板与浏览器 client |
| 超时、租约、轮询、上限、缓存与运行配置引用 | app、业务模块、Transport；只公开批准字段 |
| 可声明的 wire、状态/错误及资源映射 | 协议 Adapter，UI 不读私有协议 |

算法和不可变执行规则留在代码：状态转换合法性、owner 校验、hash/CAS、几何坐标、已实现协议枚举、端口方法、DTO 解析及架构依赖约束。把这些改成任意可配置值会破坏类型或安全边界。可变文案、默认参数、费用和产品映射不能以“常量”名义藏在代码中。

`ApplicationSchema.Public()` 裁掉 runtime configuration、凭据引用及服务端策略。公开 API、discovery 和 task_history.labels 都由同一 Catalog 投影。公开历史不提供原始生成参数、上游响应或 ProviderData；后台授权读取另走管理投影。

### 5.1 界面语言：英语与中文（#254 / #255，已关闭；#299 的收尾项源码已实现）

> 细则（约 42.2 KB）已移至 `docs/architecture/05-schema-constants.md`「5.1 界面语言：英语与中文（#254 / #255，已关闭；#299 的收尾项源码已实现）」。起首：现状测量（main `220789ad`）：

## 6. Provider 扩展的插槽逻辑

详见 [Provider 边界](provider-schema-architecture.md)。

1. 分开供应商身份、模型身份、能力和 Offering；协议选择与品牌身份分离。
2. 已支持协议：声明连接及 AdapterKey，登记 Offering 的参数、输入/输出、费用与映射，配置独立运行凭据，复用协议实现。
3. 新 wire 协议：实现隔离 Adapter 和 Start/Observe/OpenAsset 契约，加入支持协议的装配与校验，配协议测试。不能许诺任意 API 只改 JSON 即可兼容。
4. 每个连接只取得其 AdapterKey 的 Offering；各协议校验与历史路由回填只看所属声明。
5. 可用性同时取决于 Enabled、已实现 Port、实际凭据和输入前置条件。Schema 登记或官方 API 存在不等于可执行。凭据按 #252 契约读取：连接只由自己的 `<ID>_API_KEY` 启用（Catalog 校验命名与别名），对外变量清单见 [Provider 配置](provider-configuration.md)；地址别名不得是其他连接或 Agent 的规范变量（否则本连接 key 会发往对方地址），Catalog 拒绝这类别名、没有例外：`LLM_BASE_URL` 只属于 Agent，`OPENAI_BASE_URL`、`GEMINI_NATIVE_BASE_URL` 都不读它。没有默认地址的连接（`GEMINI_NATIVE_BASE_URL`）留空时即使有 key 也不注册，启动日志（JSON，每行一条记录）记一条 WARN「Provider 连接缺少地址，未启用」，带 `"connection"`（连接 ID）与 `"missing_settings"`（缺少的变量名，不含值）两个字段（`internal/app/provider_connections.go`）；key 缺失时连接同样不注册但不记这条告警。
6. 跨 Provider 以目标合同接受的本地 Asset 互通；原任务限制不能通过替换上游 task ID 绕过。

已有 Acme 同步/异步测试验证同协议身份声明复用。Registry 保持能力过滤。配置分组和 Meshy 离线能力收口保留，没有增加第二 Registry。

下游为零互联网内网：上游输入一律以 data URI/multipart/上传内联，不依赖 `PUBLIC_BASE_URL` 公网 URL（Meshy 声明 `inline_model_input` 即内联；`url_field` 须有 `asset_hosts`）；前端渲染与下载的每个资源 URL 都经 `safeAssetURL`/`proxyAssetUrl`；构建产物由 `scripts/check-build-external-links.mjs` 保证不含 CDN/字体外链（model-viewer 默认解码器地址在构建时替换为同源路径）。细则见 [Provider 边界](provider-schema-architecture.md) 第 4 节。

## 7. 一次生成或处理

```text
owner/session + 所选 Offering/修订 + 参数 + 已拥有的输入字节
  → Catalog 规范化/合同校验
  → Generation.PreparedInput 冻结
  → 按会话批准模式签发精确 ExecutionGrant（人批准或批准策略自动批准；已验代表性人工批准与策略 bound Grant，异常恢复另验）
  → SubmitPrepared 接受平台 Task
  → Attempt / Provider Start、Observe
  → Observation / 资源声明
  → 下载、内容隔离与本地 READY
  → 必需资源满足 → SUCCEEDED
  → owner-scoped Task/Event/Asset 投影供 Agent、Plan、Canvas 读取
```

Provider 任务流程与 UI 对齐的细则见第 13 节。上游成功先进入 MATERIALIZING。未知提交不盲目重试；成功步骤不重发。公开格式转换仍经同一内核，Adapter 私有格式补全不产生第二公开任务。计划与 SkillRun 的每个收费步骤各有自己的 Grant，是否要人确认由批准模式决定。

ExecutionGrant 按会话批准模式签发（规则见 `docs/product.md`）。

机制：

> 细则 38 行（约 39.6 KB）已移至 `docs/architecture/07-generation-processing.md`「原文块 1：7. 一次生成或处理」。起首：每个会话保存批准模式（`go_chat_sessions.approval_mode`，迁移 0043；

#### 轮次结束后仍可批准的 Agent 请求（待批准）

Agent 工具创建的待决 Grant，在本轮结束后仍可批准，冻结的 PreparedInput 一直绑定着它。机制：

> 细则 11 行（约 16.3 KB）已移至 `docs/architecture/07-generation-processing.md`「原文块 2：轮次结束后仍可批准的 Agent 请求（待批准）」。起首：脱离（detach）。

### 参考图的大小、像素与压缩（#276）

> 细则（约 7.8 KB）已移至 `docs/architecture/07-generation-processing.md`「参考图的大小、像素与压缩（#276）」。起首：已生成图作为参考不套用上传上限。

### 抠图处理分辨率：服务范围与默认值（#284、#299；2026-11-13 有两次真实核实）

> 细则（约 16.8 KB）已移至 `docs/architecture/07-generation-processing.md`「抠图处理分辨率：服务范围与默认值（#284、#299；2026-11-13 有两次真实核实）」。起首：现状（#299 第二次修复后）。

### 画板透明导出与按 Offering 铺底（#271）

> 细则（约 9.3 KB）已移至 `docs/architecture/07-generation-processing.md`「画板透明导出与按 Offering 铺底（#271）」。起首：前端只出一种图。 `exportArtboardToBlob` 是画板唯一出口，覆盖导出下载、发送到对话、局部重绘、合并、转 3D 和 Agent 当前对象。
>
> 带蒙版的结果由图片 Adapter 按 Schema `mask_composite` 合成回第一张参考图后才入库：选区外逐像素用原图，选区内与外部连通的底色还原为透明；不能合成时交付上游原图并记日志（#1107）。

### 有序多参考图与单图来源合同（内部存档 #191）

> 细则（约 5.3 KB）已移至 `docs/architecture/07-generation-processing.md`「有序多参考图与单图来源合同（内部存档 #191）」。起首：Offering 可声明公开标量 `reference_selection_policy: "preserve"`；

### 3D 处理工具（Agent 处理已有模型）

> 细则（约 138.9 KB）已移至 `docs/architecture/07-generation-processing.md`「3D 处理工具（Agent 处理已有模型）」。起首：Chat Agent 通过两个付费工具和一个读取工具处理本会话（分支会话含祖先会话）已有的 3D 模型：`retexture_model`、`process_model`（`step` 选 `reme…

**选择卡的费用与执行（#1378）**：卡上与执行时都按含参数的费用比。卡上的参数经窄端口 `ProductionPlanPolicy.StepInput` 取自生成工具；执行时用 `PrepareInput` 冻结的报价比，更贵就不写操作记录、不提交，报价随该次调用存为 `summary.held_step`，同一回复重开的卡据此报价，重启后也一样。细则见 `docs/architecture/07-generation-processing.md`「方向卡一个选项只做一件事」。

### 会话对象引用：附件、句柄与当前选中对象

> 细则（约 57.4 KB）已移至 `docs/architecture/07-generation-processing.md`「会话对象引用：附件、句柄与当前选中对象」。起首：对话里的图片和 3D 模型是有稳定身份的对象，不再只靠“第几张图”。

**画板新图未看先建模（#753）**：上一轮之后画板新放了图、用户没点名图片时，用对话旧图的图生 3D 调用在冻结输入与建批准卡之前退回 Agent 一次，下一轮照常执行；画板不因此进入轮次。细则见 `docs/architecture/07-generation-processing.md`「会话对象引用：附件、句柄与当前选中对象」。

### 参数隐藏、区域错误边界与加载骨架

> 细则（约 5.3 KB）已移至 `docs/architecture/07-generation-processing.md`「参数隐藏、区域错误边界与加载骨架」。起首：固定参数仍用 `fixed` + `default` 声明，固定值由 Catalog 规范化覆盖，再应用 `forced_when`。

### 会话版本链

> 细则（约 16.2 KB）已移至 `docs/architecture/07-generation-processing.md`「会话版本链」。起首：`internal/lineage` 是只读投影，不拥有状态。

### 会话分支的 3D 作用域与证据复制（#186）

> 细则（约 6.1 KB）已移至 `docs/architecture/07-generation-processing.md`「会话分支的 3D 作用域与证据复制（#186）」。起首：源码与本机测试已完成；

### 上游限流排队

> 细则（约 3.9 KB）已移至 `docs/architecture/07-generation-processing.md`「上游限流排队」。起首：Provider 对创建请求明确返回限流（`Class == rate_limited`、可重试、非含糊，即 HTTP 429 或 Schema 错误码映射到 `rate_limited`）时，上游没有受理作业，也不会计费。

### 上游排队提示（#131）

> 细则（约 6 KB）已移至 `docs/architecture/07-generation-processing.md`「上游排队提示（#131）」。起首：上游已受理作业、但作业还在上游自己的队列里等待开始时，Plinth 侧的 Attempt 停在 `ACCEPTED`、进度为 0，用户看不到任何说明。

### 成功任务的公开提示（#284）

> 细则（约 6.5 KB）已移至 `docs/architecture/07-generation-processing.md`「成功任务的公开提示（#284）」。起首：Matting 批次以 `PARTIAL_SUCCESS` 结束时 Task 仍是成功，只认领抠成的图；

### 上游排队不计入执行超时（#136）

> 细则（约 5.2 KB）已移至 `docs/architecture/07-generation-processing.md`「上游排队不计入执行超时（#136）」。

### 停止等待、任务转后台（#137；SkillRun 批量等待 #189）

> 细则（约 15.3 KB）已移至 `docs/architecture/07-generation-processing.md`「停止等待、任务转后台（#137；SkillRun 批量等待 #189）」。起首：Agent 的生成工具返回 `AwaitTask` 后，该轮挂起，直到任务结束或到达等待期限；

### 会话删除、后台轮次与忙碌判定（#384；#430 补齐三处删除残留）

> 细则（约 12.7 KB）已移至 `docs/architecture/07-generation-processing.md`「会话删除、后台轮次与忙碌判定（#384；#430 补齐三处删除残留）」。起首：自建实例三天日志暴露了同一类问题：删除会话时全站读请求排队、删除后的会话仍有后台轮次在写库、会话在轮次结束后仍被判为忙碌。

### 失败任务重试

> 细则（约 20.1 KB）已移至 `docs/architecture/07-generation-processing.md`「失败任务重试」。起首：边界：独立 Retry 不覆盖 #162 计划中间失败恢复或 lost-acceptance reconcile。

### 任务结束提醒（边界见下）

边界：#174 的尝试（`hiddenObserved=false`）不计入验收证据。系统通知弹窗未在 HTTP 测试栈验证，权限 denied 不替代该验证。 详细回执见 验收记录（已移出仓库，见内部存档）。

纯前端：`src/hooks/use-task-completion-notice.ts` 订阅 workspace store 的跟踪任务，`src/lib/workspace/completion-notice.ts` 做不依赖界面的判断。只有“这个页面亲眼见过它在进行”的任务才会提醒（`scanTasks` 比较上一次的进行中集合：刷新后回灌的终态历史任务、用户取消的任务不提醒）。页面不可见时改 `document.title`（`ui.workspace.notice.tab_title`）并在 `visibilitychange` 回到可见时恢复；通知权限只在电脑端（`DESKTOP_QUERY`：宽屏、可悬停、精细指针）、浏览器支持且权限为 `default` 时，通过任务中心的“开启任务完成通知”操作请求；调用直接发生在点击事件中，挂载、任务注册、历史恢复和终态订阅均不调用权限请求。待决期间不重复请求，浏览器的 `denied` / `granted` 状态优先，旧自动询问的本地标记不限制明确点击；通知内容是任务提示词（没有则是能力名），点击聚焦窗口。没有后端、路由或持久状态，所有文案来自 `ui.workspace.notice.*`。

### 余额不足的失败分类（用受控 wire 样本，非真实欠费账户）

> 细则（约 6.8 KB）已移至 `docs/architecture/07-generation-processing.md`「余额不足的失败分类（用受控 wire 样本，非真实欠费账户）」。起首：`schema.FailureInsufficientBalance`（`insufficient_balance`）是封闭失败分类里的独立一项，不是 `rejected` 的子情形。

### 上游 HTTP 错误的统一文案（#547，未调用真实上游）

> 细则（约 4.3 KB）已移至 `docs/architecture/07-generation-processing.md`「上游 HTTP 错误的统一文案（#547，未调用真实上游）」。起首：上游返回明确 HTTP 错误状态时，用户读到的是同一种句式：`{Provider 显示名} 网关返回 {状态码}，原因：{原因}`（例如「MeshyAI 网关返回 429，原因：上游服务器限流，请稍后再试。

### 上游原任务过期后的来源（#325；本机实现与 mock 浏览器验收）

> 细则（约 5.8 KB）已移至 `docs/architecture/07-generation-processing.md`「上游原任务过期后的来源（#325；本机实现与 mock 浏览器验收）」。起首：官方依据。 Meshy [Asset Retention](https://docs.meshy.ai/en/api/asset-retention)：非 Enterprise 账户经 API 生成的模型最多保留 3 天后删除；

### 结果的主模型与做不了的前置步骤（#326；本机实现与 mock 浏览器验收）

> 细则（约 11.9 KB）已移至 `docs/architecture/07-generation-processing.md`「结果的主模型与做不了的前置步骤（#326；本机实现与 mock 浏览器验收）」。起首：约束依据（#325 F1）。

### 暂停的计划与旧失败卡按同一规则判断（#326 后续）

> 细则（约 6.2 KB）已移至 `docs/architecture/07-generation-processing.md`「暂停的计划与旧失败卡按同一规则判断（#326 后续）」。起首：约束依据（#326 P）。

### 工具可用性与分域模型

> 细则（约 7.8 KB）已移至 `docs/architecture/07-generation-processing.md`「工具可用性与分域模型」。起首：舞台当前对象的种类（图片或模型）只是提示，不是工具开关：自由模式下 `tool_registry` 不再按 `CreativeDomain` 隐藏工具；

### Creative Lab 的 Agent 工具（#189）

> 细则（约 7.9 KB）已移至 `docs/architecture/07-generation-processing.md`「Creative Lab 的 Agent 工具（#189）」。起首：当前状态：停用（#100、#115）。

### Agent 范围：按会话限定工具

> 细则（约 33.3 KB）已移至 `docs/architecture/07-generation-processing.md`「Agent 范围：按会话限定工具」。起首：产品规则见 `docs/product.md` §4.1。

### 会话功能选择与冻结执行身份

> 细则（约 182.5 KB）已移至 `docs/architecture/07-generation-processing.md`「会话功能选择与冻结执行身份」。起首：`application.chat.harness` 声明通用/模型专属功能、目标能力、工具接线、合法前置路径和文案。

### 视觉上下文与会话设定摘要

> 细则（约 22.2 KB）已移至 `docs/architecture/07-generation-processing.md`「视觉上下文与会话设定摘要」。起首：长对话里，Agent 不再只靠“早先说过什么”。

### 用途配置、制作简报与 3D 模型选择（#103）

> 细则（约 79.7 KB）已移至 `docs/architecture/07-generation-processing.md`「用途配置、制作简报与 3D 模型选择（#103）」。起首：源码与测试已实现；本机 Go 与前端门禁（`gofmt`、`go vet`、`go test ./...`、`pnpm install --offline --frozen-lockfile`、`ts…

### 2D 与 3D 对等的美术总监能力（#239）

> 细则（约 6.8 KB）已移至 `docs/architecture/07-generation-processing.md`「2D 与 3D 对等的美术总监能力（#239）」。起首：源码与本机测试已实现（fake-only）；

### Agent 提示词的结构与规则归属（#407）

> 细则（约 6.1 KB）已移至 `docs/architecture/07-generation-processing.md`「Agent 提示词的结构与规则归属（#407）」。起首：源码与本机测试已实现；

### 只读模型审阅工具（#103）

> 细则（约 24.7 KB）已移至 `docs/architecture/07-generation-processing.md`「只读模型审阅工具（#103）」。起首：源码已实现，本机测试通过；

### 3D 自检契约：记录、状态与上限（#246）

> 细则（约 11.8 KB）已移至 `docs/architecture/07-generation-processing.md`「3D 自检契约：记录、状态与上限（#246）」。起首：未调用真实上游。

### 只读图片检查与 3D 输入闸门（#245）

> 细则（约 4.9 KB）已移至 `docs/architecture/07-generation-processing.md`「只读图片检查与 3D 输入闸门（#245）」。起首：`inspect_image`（`implementation_key: image.inspect`）是 `application.chat.agent_tools` 的只读工具：`effects:…

### 2D 交付自检的用途检查（#282、#284、#287）

> 细则（约 13 KB）已移至 `docs/architecture/07-generation-processing.md`「2D 交付自检的用途检查（#282、#284、#287）」。起首：源码契约；本机单测与 Catalog 校验，fake 栈脚本已更新但本轮未运行；

### 跨会话项目资产（#240）

> 细则（约 5.5 KB）已移至 `docs/architecture/07-generation-processing.md`「跨会话项目资产（#240）」。起首：项目是 owner 级对象（迁移 0089）：`projects`、`project_style_guides`、`project_conventions`、`project_assets`。

### 选区作为冻结输入与带蒙版的局部修改（#244）

> 细则（约 7 KB）已移至 `docs/architecture/07-generation-processing.md`「选区作为冻结输入与带蒙版的局部修改（#244）」。起首：真实上游 deferred。

### 会话生产账本与一致性锚（#248）

> 细则（约 10.8 KB）已移至 `docs/architecture/07-generation-processing.md`「会话生产账本与一致性锚（#248）」。起首：账本是 `internal/chat/work_ledger.go` 的只读读模型，不新建任务状态、不复制 `internal/generation` 的状态机。

### 一致性视觉锚（#250）

> 细则（约 9.2 KB）已移至 `docs/architecture/07-generation-processing.md`「一致性视觉锚（#250）」。起首：本机单测与 fake 栈 `--only visual-anchors` 通过，真实产出的一致性评分对比（#238）按 fake-only 指令 deferred。

### 会话偏好：选用、否决与注入（#241）

> 细则（约 4.6 KB）已移至 `docs/architecture/07-generation-processing.md`「会话偏好：选用、否决与注入（#241）」。起首：本机 Go/前端单测与 fake 栈 `--only preferences` 通过，真实模型是否照偏好改写提示词按 fake-only 指令 deferred。

### 工作台对话与右侧栏的紧凑呈现（#103）

> 细则（约 10.7 KB）已移至 `docs/architecture/07-generation-processing.md`「工作台对话与右侧栏的紧凑呈现（#103）」。起首：源码与测试已实现；本机前端 `tsc --noEmit`、`pnpm test` 与 `pnpm build` 通过；

### 本地拆分与合并（#103）

> 细则（约 7.5 KB）已移至 `docs/architecture/07-generation-processing.md`「本地拆分与合并（#103）」。起首：源码与测试已实现；本机 `go vet`、`go test ./...` 与前端门禁通过（`gofmt` 只报 main 上既有的 `internal/threeview/service.go`）；

### 三视图工具的执行与恢复合同

> 细则（约 80.6 KB）已移至 `docs/architecture/07-generation-processing.md`「三视图工具的执行与恢复合同」。起首：`create_three_view` 的执行实现仍是 `skill.prepare`。

## 8. 产品交互边界

2D 负责绘图与图片编辑；3D 负责视口查看及 API 二次处理，如 Remesh/Rigging/Action。3D→2D 使用用户当前角度/构图的截图，并保留来源事实，不能换成供应商缩略图。

支持本地图片、模型、纹理、动作等资源输入的功能归为公共功能，即使只有一家供应商。共同语义也可以形成公共功能；其他功能再按模型上下文区分。该分类与具体执行服务、格式限制、费用、可用性分开。已讨论的新右侧功能布局、Harness 动态选择注入及更多特殊 API 仍按其设计文档推进，不能当成本轮新增接线。

### Agent 配置、Skill 与 MCP

> 细则（约 70.3 KB）已移至 `docs/architecture/08-product-interaction.md`「Agent 配置、Skill 与 MCP」。起首：`application.agent_configuration` 声明共享配置管理路由、限制、权限及 MCP 预置。

## 9. 如何继续维护

- 涉及架构变化时，在同一交付更新本文及 `docs/architecture/` 分册里对应的细则。Provider/Schema 边界变化还须更新其专用文档。交付前核对最终代码 diff、相关入口和关联 Issue/MR，执行根 AGENTS.md 的架构文档同步规则（全文见下一条）。
- **架构文档同步**（根 `AGENTS.md`「架构约束」留要点，全文在此）：改动涉及架构变化（模块职责、依赖方向、数据与执行契约、持久化与恢复、前端数据流、资源交付、部署结构）时，必须在同一交付中同步 `docs/architecture.md` 及其 `docs/architecture/` 分册里对应的细则（Provider/Schema 边界变化还须同步 `docs/provider-schema-architecture.md`），并在关联 Issue/PR 记录范围、实现、验证和剩余验收；文档按最终源码写清变化与保留的边界，未实现部分给 Issue 指针，已发布内容不留“未部署验收”“待 dev-test 验收”一类状态标记（验收状态见 `docs/regression-matrix.md` 与 Issue）；交付前核对最终 diff 与架构文档，应更新而未更新时不得报告交付完成。
- **细则指针**（同上）：改动涉及资产交付、物化或任务状态时，必须先读本文的下列章节（不通读）：「2. 事实与写权限」、「12. 三方隔离与 3D 产物契约」、「13. Provider 任务流程与 UI 对齐」；各节里体量大的实现细则已原样移到 `docs/architecture/` 分册，主文在原位置留同名标题和指针，只读与改动相关的那一条。
- 先按领域确定唯一写入者，再定义稳定 ID/版本/明确 DTO 和调用方端口。
- 新配置先进入 Catalog 校验和公开投影；同步检查 discovery、兼容 API、前端类型、fixture 和运行可用性。
- 拆职责保留外部合同，避免为了行数新增万能服务、插件层或重复状态机。
- `internal/architecture/boundaries_test.go` 递归检查直接依赖；现有内核、Schema 文案/路由和前端 AST/变异门禁继续执行。import 门禁不能证明全部运行行为。
- [dev_test.md](../dev_test.md) §2 定义自动化门禁及各项在本地/CI 的执行位置；[冒烟协议](../scripts/smoke/README.md) 定义 L0/L1 与受影响 L2/L4。
- 测试栈（`dev-test`）发布后核对 OCI revision，再做相关浏览器/API/真实生成回归；正式栈晋级按 #232 的授权和验收边界执行，待部署状态以 Issue 回执为准。已全部验收的 revision 再经 `scripts/release-env.py release prod` 晋级到 `prod`（§14，#270；入口 `docs/deployment.md`）。

## 10. 文档真源关系

| 文档 | 用途 |
|---|---|
| 本文 / 根 AGENTS.md / `docs/product.md` | 架构阅读入口 / 开发规约 / 产品规则与现状 |
| Provider Schema 边界 | 公开任务、私有作业与声明分工 |
| dev_test.md / dev_ops.md / README-go.md | 门禁与验收 / 运维 / 运行上手 |

其余文档的用途与使用注意（自根 `AGENTS.md`「参考文档」与「日志与错误记录」迁入，语义不变）：

- `dev_test.md` 含 Safari 表单注意事项，`docs/history.md` 只作追溯，不是现行要求。
- `docs/deployment.md`：环境、授权与运维边界、五阶段发布流程；`docs/git-delivery.md`：Git 交付授权与协作约定；`dev_ops.md`、`README-go.md`：运行与发布协议、测试拓扑（实际状态须在目标环境只读核验）。
- `docs/design/README.md`：工作台设计与 UI 契约索引；`docs/v3-architecture/README.md`：冻结输入、执行授权、Scene、RenderManifest 和 SkillRun 的设计与源码状态（其“待验收”记录不是部署事实）。
- `docs/go-architecture.md`、`docs/provider-schema-architecture.md`：Go/Provider 分层与公开任务的历史基线，引用“当前”前先对照源码。
- `docs/acceptance-1.0.md`：开源 1.0 验收清单与全新机器部署步骤；逐项结果记在 #1，不写回该文档。
- `docs/regression-matrix.md`：回归测试表，验证前先读、验证后更新，改行为的 PR 必须同步更新对应行。
- `internal/AGENTS.md`、`src/app/AGENTS.md`、`src/lib/AGENTS.md`：各子树的边界与真源指针；因根 `AGENTS.md` 重写而过期时同步修正。
- 测试栈大模型接线（llms 链路、模型名、key 占位）见 `dev_ops.md`「测试栈大模型接线」；环境、发布授权、运维边界、Agent 专用账号与数据、镜像保留见 `docs/deployment.md`「授权与运维边界」，发布流程见其「五阶段发布流程」。

## 11. 运行时与 Schema 真源

- 运行时是 Go 1.26 单进程，托管 React 19 + Vite 8 构建的静态 SPA 和 HTTP/SSE API；Node/pnpm 不进入运行镜像。入口为 `cmd/art-ai`、`web/src/main.tsx` 和 `web/src/router.tsx`。`src/app/*/page.tsx` 是 SPA 页面模块，不是 Next.js 服务端路由。旧的按 Capability 分开的创作表单及独立聊天、画布、任务页面已退出主路由；管理页面仍由 SPA 路由加载。
- `internal/catalog/default_catalog.json` 是 Product Schema 真源。Catalog 提供 Provider/Model/Capability/Offering、参数与输入输出契约、运行接线、公开文案和 UI 元数据。运行时可用性须结合 Adapter 与实际配置判断，不能只看 Schema 已登记。

- 运行版本（#229）：`Dockerfile.go-runtime` 用同一个 `GO_SOURCE_COMMIT` 构建参数既写 OCI 标签 `org.opencontainers.image.revision`，又以 `-ldflags -X github.com/LeXwDeX/Plinth/internal/app.sourceRevision=<sha>` 链接进 `art-ai`。`/api/version` 兼容响应形状 `{"version": ...}` 不变，值为该完整 40 位小写 SHA；本地或未注入完整 SHA 的构建返回 `unknown`，不回退到文件。原 `PRODUCT_VERSION_FILE` 运行设置、`runtime.frontend.product_version_file` 及 `web-data/build-version.txt` 写入已删除；前端仍按 `product_version_refresh_milliseconds` 轮询该接口。发布后 `smoke-l1-agent-mode.sh` 严格断言 `/api/version` = `EXPECT_SHA` = 容器 revision。
- 版本串（#676）：发布脚本给出的版本串（`release-env.py --release-version`，缺省为待发布 revision 的 `git describe --tags --always`）与提交哈希走同一通道：服务器段参数 `RELEASE_VERSION` → 构建参数 `GO_RELEASE_VERSION` → `-ldflags -X github.com/LeXwDeX/Plinth/internal/app.releaseVersion=<版本串>`。`/api/version` 在 `version`（提交哈希，用于冒烟、错误上报与排障）旁增加 `release`；未注入或不是简单名称时为空。版本串不进 Go Catalog 与公开 Schema 投影：前端只在浏览器里由 `withRuntimeVersion` 把 `release` 合并进 `content.service.release`，顶栏品牌名旁与登录页显示 `brand.version_prefix` 加版本串（版本串已以该前缀开头时不重复），缺 `release` 时都不显示；错误上报仍用 `content.service.version` 的哈希。发布 `prod` 时传入的版本串即之后的 tag 与 GitHub Release 名，约定见 `docs/deployment.md`「版本号与 tag」，脚本不校验 tag。

## 12. 三方隔离与 3D 产物契约

- 隔离的含义：Provider 层对上游给的每个文件只给出产物声明（ArtifactClaim），由任务管理层（Generation 内核）物化：经 Provider Port 的 `OpenAsset` 读取字节、校验后原样存为平台资产，内网客户端只用本服务的本地地址访问它们。隔离是为了让内网能用到全部产物，不是对文件内容做网络安全过滤。展示什么由 API 和前端决定。
- 图片原样缓存：PNG/JPEG 通过完整结构校验（块/段框架、CRC、压缩流、解码内存与工作预算）并在解码预算内完整解码后（超预算的大贴图见下文“大贴图只走结构”），整张图连同元数据（XMP、EXIF、C2PA/caBX/APP11、tEXt/zTXt/iTXt/iCCP）原样入库，不再扫描其中的地址字符串（`validateRasterBytesWithWork` 返回覆盖整张图的 allowed 范围）。原因：即梦 Seedream 与 Gemini 的 4K 图片自带 C2PA 签名证书地址和 IPTC/XMP 命名空间地址，扫描地址字符串会将其判为 `external_address` 拒收。嵌在模型里的图片（GLB、glTF 归档、内联 data URI、FBX）用同一结果；图片字节之外的模型字段仍按下面的模型规则检查。模型按同一原则的调整另行交付。
- glTF 描述性元数据与图片视图对齐（#189）：glTF 2.0 的顶层 `asset.generator`、`asset.copyright` 是“生成工具”“版权说明”文本，不是模型加载的资源；只有 `uri` 字段引用资源。Meshy Creative Lab 浮雕构建（冰箱贴、钥匙扣）导出的 GLB 由 trimesh 写出，`asset.generator` 为 `https://github.com/mikedh/trimesh`，原规则因此判为 `external_address` 并让上游已扣费的成功任务以 `integrity_failure` 失败。现在这两个字段的字符串值在不超过 256 字节、不含 `? # @ % \ &`、不是 data URI 时可含普通地址，语义检查与原始 JSON 字节扫描都只放行这两个值（`gltfAssetMetadataSpans`）；签名链接、带查询或凭据的地址、`asset.extras` 或其他任何字段、字段名以及 `uri` 仍按原规则拒绝。同一批 GLB 的贴图 bufferView 末尾带 1–3 个空格/零字节的 4 字节对齐填充（计入 byteLength），PNG/JPEG 检查只在图片自身结束标记（IEND / EOI）之后、视图结束于 BIN 4 字节边界时忽略这段填充，填充字节仍经地址扫描；其他尾随字节照旧拒绝（`glbImageAlignmentPadding`）。#330 后续把填充容忍推广到所有容器里的图片（至多 64 个 NUL/空格，见 #330 条目），其他尾随数据以 `raster_trailing_data` 拒收。两项均以本机回归和实际返回的冰箱贴 GLB（17,382,392 字节）复核，公开交付验收见 #189。
- 二进制 FBX 的交付检查支持版本 7100–7700，版本号须为 100 的倍数。节点、属性、数组、压缩流、页脚与 EOF 均须完整核对。节点数使用独立的 100,000 上限，不复用 ZIP 条目数；属性总数仍为 100,000、深度仍为 64，每次节点检查仍预付工作预算。页脚只接受 Blender（零字后对齐）和 Assimp（对齐后零字）的两种精确布局，按剩余长度选择并核验全部零字节、版本、结束标识与 EOF，不搜索任意填充。仅已验证的数值字节可按格式解释协议相对地址；原始及解码数值中的绝对 HTTP(S) 地址，文字和未知字段中的外部地址仍须拒绝。嵌入的图片按上一条整张放行。多个字段及 ZIP 成员共享有界检查工作预算。
- Tripo 分部件模型原样缓存：放宽针对分部件任务的 `converted.fbx`（原判 `fbx_invalid_structure`）与 `converted.usdz`（原判 `archive_rejected`，USDC“值类型不支持”）。FBX：Blender 导出器（Tripo 转换器使用）给“既无属性也无子节点的最后一个子节点”省略结束记录，检查器现在接受任何叶节点省略结束记录。USDC：定长数值类型按 crate `TypeEnum` 宽度全部认领为数值字节（含布尔、UChar、UInt、Int64/UInt64、Half、Matrix2d/3d/4d、四元数、Vec2/3/4 的 d/h/i 版本与 TimeCode；float/double 的有限值检查已由下述 #167 弱校验取代），压缩 UInt 数组与压缩 Int 数组同样解码。检查器不解码的值（ListOp、TimeSamples、压缩的 64 位或浮点数组等）不再拒收，作为不透明数据保留；这些字节没有被认领，仍走普通元数据地址扫描。验证：`internal/assets/local` 新增 FBX 空末子节点与 USDC 定长类型测试；真实分部件文件的复核结果记在 PR。
- USDZ/USDC 数值弱校验（#167；本机回归通过，验证范围见下文）：仅 `isolation_usdc_values.go` 的数值遍历取消有限值拒绝，内联 Float/Double、定长标量、向量、矩阵及其数组保留 IEEE NaN/±Infinity 的原始字节。数值范围仍按类型宽度、数量和边界认领，保留原有保守工作量计费；共享 `typedRunValidator` 不变，其他格式仍执行有限值检查。USDC 的版本、框架、索引、长度、重叠认领检查，以及归档 CRC、路径、对齐规则和共享预算不变。`readUSDCWire` 仍检查全部原始字节的绝对地址；协议相对地址只在已证实的类型化范围内按数值解释，未认领字节和文本仍检查外部地址，本地依赖仍须存在。`ValidateDeliveredFile`、`Put`、`Open` 使用同一规则，落盘哈希和读取字节不变。这是交付合同放宽，不修复上游数值、不保证渲染正确；USDZ 必需槽位与 Generation 的公开 Task 所有权不变，不改写历史失败终态、不自动重提付费任务。局部验证覆盖内联与数组 NaN/±Infinity、有限值、字节/哈希及既有结构/隔离/预算拒绝路径。历史 36-NaN 样本（17,614,643 字节）在本机最终检查器中 197ms 通过，SHA-256 保持 `b3a6242a0f2cf0baecf0c763ec8f819ad9112a36028727f82b617bc656ae01eb`；这不是该样本的远端 HTTP 上传或渲染验收。
- PNG/JPEG 的结构、CRC、压缩流和共享工作预算保持校验；格式无效或截断的图片照旧拒收。
- PNG 连续 IDAT 分块（#186）：编码器可以把同一压缩流拆成大量连续块，包括空块。检查器逐块验证长度、类型、CRC 和顺序，将已验证的完整 IDAT 区间合并为一个数值范围；像素流读取器只输出这些块的 payload，描述符不随 IDAT 数量增长。非 IDAT 块及元数据仍受原数量与展开上限约束；每块框架解析单独消耗共享工作预算，原始字节扫描仍按输入大小预付。结构工作预算耗尽直接拒绝，不转入大贴图分支；下述既有大贴图和剩余像素解码预算规则不变。完整解码路径仍核对 zlib 尾部、扫描行及标准解码器结果。实际样本与验收范围见 #186。
- 大贴图只走结构：图片按标准解码器估算的内存超过 `maxRasterDecodeBytes`（512 MiB）时（如 Meshy 8K 贴图），只做结构遍历（PNG 每块的框架与 CRC，JPEG 的段与扫描框架）就整张原样缓存，不解压像素、不分配图像，也不预留两遍解码的工作量，因此内存不随贴图尺寸增长；代价是这类大图的像素损坏要到显示时才暴露。预算内的图片仍完整解码校验。单张图片的检查上限 `maxRasterInspect` 从 64 MiB 提到 256 MiB（与 base64 图片响应上限一致；URL 下载的贴图仍受角色 `max_bytes`（1 GiB）约束，超过 256 MiB 拒收），单独贴图与 GLB、FBX、USDZ/ZIP 内嵌贴图用同一规则。读取图片时按声明大小一次分配缓冲，不再随 `io.ReadAll` 扩容复制。
- `00dea7c5` 实际鉴权读取同hash8K PNG36,700,261B及FBX49,490,860B通过。FBX中8192PNG内存界1,131,610,213B超过512MiB，三4096PNG和扫描工作总下界592,491,356B超过共享预算536,870,912B，字节与源码推导至少一张由structure-only保留；不是运行分支instrumentation。历史非有限USDC样本仍在且摘要复核一致，但尚未通过已部署模型Put/Open与鉴权HTTP作同字节验收；普通上传下载走PutBlob/OpenBlob，不运行模型检查器，不能把整段格式放宽标全部PASS。
- 检查工作预算随文件大小线性放大（实际 FBX 字节与源码预算推导已核、同字节鉴权交付通过；无运行分支 trace，其余边界未穷举）：顶层文件（单独图片、GLB、glTF、FBX、USDC、USDZ/ZIP）的工作预算取 512M 单位与“文件字节数 × 8”中较大者，文件字节数按 2 GiB 封顶（#1395 前为 1 GiB）。多张 8K 贴图的模型和超过 100 MiB 的 FBX 内嵌贴图因此不再因固定 512M 预算被拒。总工作量仍以文件大小为线性上限。同一模型里多张解码预算内的贴图（如 Meshy/Tripo 的 4K PBR 贴图组）共享这份预算：剩余预算不够完整解码某张贴图时，该贴图按“大贴图只走结构”原样缓存，不再拒收整个模型（`reserveRasterDecodeWork`）；结构遍历和元数据展开所需的预算不足时仍拒收。可选解码与强制结构检查分账（#226）：解码支出记入可回收额度（`reclaimable`），强制结构检查在剩余不足时先回收先前可选解码的支出，再决定是否拒收（`reserve`）；读前预检使用“剩余 + 可回收”（`available`），避免可选工作决定文件是否被读取。结构工作量本身在上限内的模型不会因贴图编码顺序被误拒；实际执行的总工作量以“预算 + 回收量”为上界，不超过原预算的两倍。真实 Meshy multiview FBX（34,644,604 B，4 张内嵌 PNG）以 536,870,912 单位预算通过并回收 345,950,625 单位（第 4 张图的结构遍历不得误拒）。数值字段计划的估算原以固定 512M 为上限，访问器数据超过约 250 MiB 的 GLB 因此被拒；#81 起改由下条的按文件放大上限约束。每张内嵌图片另计固定的编解码额度，该额度原为 4 MiB，因此超过约 128 张小贴图就会耗尽 512M 下限；真实的 Tripo 智能分割结果（127 个部件、每部件 3 张内嵌贴图共 381 张，GLB 仅 5,186,312 B，其 FBX/OBJ zip/USDZ 转换产物同样带 381 张贴图）因此在 dev-test 被 `内容数值检查工作量超出限制` 拒绝，终态 `integrity_failure`，STL/3MF 无贴图所以通过（#94，已用上游 `GET tasks/{id}` 取回的实际字节在本机复现）。#94 把 `rasterWorkCodecBytes` 校准为 64 KiB（实测小图固定开销为微秒级：4×4 PNG 约 15 µs、小 JPEG 约 5 µs），512M 下限现可容纳约 8000 张小图；按图片字节计的遍历工作、解码预留、随文件大小线性的预算、结构/CRC/外部地址检查均未改变，图片数量过多的文件仍因工作量被拒（回归 `TestSegmentedModelWithManyEmbeddedTexturesIsDelivered`、`TestModelWithExcessiveImageCountIsStillRejectedForWork`）。该修复尚未复验，复验需要一次新的付费智能分割（或在发布后对原失败任务做免费取回，上游结果仍在保留期内才可行）；内联 data URI 资源的 64 MiB 总上限不变。
- 高面数模型的检查上限随文件大小增长（#81；本机用真实字节与等效夹具验证）：Meshy 7.1 图生 3D（`geometry_resolution=4k`、`should_remesh=false`）的真实结果超过原固定上限。2026-11-03 两次任务的实测数据如下：3MF 为 111,494,733 B 和 130,656,920 B，模型 XML 解压后为 532,734,652 B 和 637,399,500 B，压缩比约 4.8；USDZ 为 352,702,895 B 和 449,178,426 B，内含的 USDC 为 295,337,188 B 和 382,050,436 B；GLB 为 306,894,652 B 和 384,617,992 B。旧代码依次以 `xml_size_limit`、`usdc_size_limit` 和 `inspection_work_limit` 拒收（385 MB 的 GLB 被拒，307 MB 的通过）。上游文件本身正常，是上限过紧。现规则（`scaledInspectionCeiling`）：各上限取“固定下限”与“交付文件字节数 × 8”中较大者，系数与工作预算相同。
  - 模型 XML：下限 256 MiB，按交付归档的压缩字节放大，不超过 1 GiB 展开上限（`archiveXMLLimit`）。`scanArchiveXML`、3MF 身份检查与 `3mf-package-v1` profile 共用这一上限。
  - USDC：下限 128 MiB，按交付文件放大，不超过 1 GiB；crate 本身以及解码后的每个段和数组都受同一上限约束（`usdcParser.limit`）。
  - 超过 128 MiB 的 USDC 整块读入内存，全进程一次只检查一个（`largeUSDCSlot`，#1395）；排队响应取消，取消按可重试的 `inspect_unavailable` 处理，等待期间租约照常续期。
  - GLB 等数值字段计划：估算不再有固定 512M 封顶，仍与计划字节数成正比，并按交付文件的工作预算（最多 16 GiB 单位）预扣。
  - 所有归档的字节上限都按交付文件的压缩大小计算，不按成员声明的展开大小计算（`inspectionWorkBudget.delivered`），所以小文件不能靠高压缩比抬高上限：可压缩到 1/8 以下的超大 XML 或 deflate 的 USDC 仍按固定下限拒收。
  - 工作预算的文件字节数自 #1395 起按 2 GiB 封顶（GLB 上限 2 GiB）；归档展开、XML 与 USDC 的字节上限仍是 1 GiB。跳过过大格式的规则见 `docs/architecture/12-three-party-3d.md`「单个格式过大时跳过」。
  - XML 解码的内存与文档长度无关。`archiveXMLDecoder` 让 `encoding/xml` 经计数读取器读取，单条记录加上全部未闭合起始标签合计不超过 4 MiB（超出为 `xml_token_limit`），嵌套不超过 256 层（超出为 `xml_depth_limit`）。原先一条记录最长可到 256 MiB，属性密集时解码器内存可达其十余倍，且嵌套深度不受限。网格 XML 由大量小记录组成，不受这条约束影响。
  - 实测（本机，非 race，真实字节）：637 MB 模型 XML 的 3MF 检查用时 10.2 s，峰值堆约 17 MiB；449 MB 的 USDZ 用时 4.5 s，进程峰值 RSS 约 0.95 GiB（crate 整体读入内存，内存随文件线性增长；解码段另按工作预算预扣，未单独设内存总上限）；385 MB 的 GLB 用时 4.1 s；FBX 不变。
  - 回归测试：`TestScaledInspectionCeilings`、`TestArchiveXMLDecoderMemoryStaysBounded`、`TestHighPoly3MFModelXMLScalesWithArchive`（模型 XML 272 MiB，压缩比约 4–5，含 256 MiB 之后的外部地址反例；单 goroutine 解码两份 272 MiB XML，race 构建下跳过，由普通 `go test` 执行）、`TestCompressible3MFModelXMLKeepsFixedFloor`、`TestHighPolyUSDCScalesWithDeliveredFile`（USDC 超过 128 MiB，含 deflate 小包反例）、`TestHighPolyGLBNumericWorkScalesWithFile`（float 访问器超过 256 MiB，含末尾 NaN 反例）。
  - 交付体积：`should_remesh=false` 时 Meshy 不按 `target_polycount` 减面（官方文档只在 `should_remesh=true` 时说明减面），面数由几何分辨率和模型本身决定。同批 4K 任务按 STL 大小折算为约 25 万到 790 万面，最大一组单格式为 GLB 385 MB、USDZ 449 MB、FBX 418 MB、STL 396 MB，都在 Offering 的 1 GiB `max_bytes` 内。默认值不变（最高质量，见 `docs/product.md` §1.1）。Meshy 7 和 7.1 的文生 3D、图生 3D 的 `target_polycount` 说明已补上“只在开启自动重拓扑时生效”；需要控制面数或交付体积时，开启自动重拓扑或改用独立的重拓扑。
- 必需格式可以缺失而任务仍成功的例外只有两种：单个格式文件过大（`formats_oversize`，#1395），以及 Tripo 加工结果超过导出上限、只交付 GLB（`formats_source_oversize`，带 `limit_bytes`，内核按落盘大小核实，#1467）。规则见 `docs/architecture/12-three-party-3d.md`「单个格式过大时跳过」与「处理结果过大、无法导出」。
- 模型结构计数上限独立（#111、#114；本机用真实字节复现并验证）：USDC 的字符串、字段、字段集、定义和路径五张表，原先复用压缩包成员上限 `maxArchiveFiles`（10000）限制条目数。2026-11-05 一次真实 Tripo Segment 分件结果（USDZ 78,790,067 B，649 个成员，内含 `scene.usdc` 67,590,328 B）的字段集表有 10640 条，因 `USDC 字段集数量超出限制` 被以 `archive_rejected` 拒收，任务终态 `integrity_failure`。现改用模型结构条目上限 `maxModelStructureEntries`（1<<20）。展开字节仍受 `usdcParser.limit` 约束，CPU 仍受检查工作预算约束；压缩包成员数上限、结构与索引一致性、外部地址扫描均不变。#114 把同一上限推广到其他随模型规模增长的计数：glTF 数组长度（`gltfArray`：accessors、bufferViews、meshes、nodes 等）、glTF 数值字段数（`gltfNumericFields`），以及检查计划的字段数和范围数（`normalizeInspectionPlan`，GLB、glTF、USDC 共用）。计划归一化是排序加线段树，复杂度 O(n log n)，每个字段都计入工作量预算，所以真正约束这些计数的仍是按文件大小缩放的工作量预算。以下上限仍为 `maxArchiveFiles`：压缩包成员数、GLB chunk 数、压缩包内 glTF 缓冲区引用数和跨模型的范围总数、PNG 元数据范围、单个 JSON 对象的字段数、内嵌 data URI 数，以及图片与 Draco 段数。回归测试：`TestUSDCLargeFieldSetTableIsDelivered111`（独立 OpenUSD 夹具扩到一万条以上的字段集，USDC 与 USDZ 两种交付都通过）、`TestUSDCTableEntryCeilingStillRejects111`（字段、字段集、定义表超过新上限时仍拒收）；真实 USDZ 字节在本机的完整交付检查中通过；`TestManyPartModelIsDelivered114`（12000 个部件、每部件独立 accessor 与 bufferView 的 GLB，及其 zip 包装通过）、`TestStructureEntryCeilingStillRejects114`（超过新上限仍拒收）。

### 上游结果重新取回（#295）

> 细则（约 29.6 KB）已移至 `docs/architecture/12-three-party-3d.md`「上游结果重新取回（#295）」。起首：适用于“上游已生成成功并计费、本地入库失败”的 Task：来源 Attempt 观察到过 `COMPLETED`（`last_observation_phase`），之后在物化阶段因下载、写入或完整性校验失败而终态 `FAILED`。

### 3D 交付投影与一键 ZIP

> 细则（约 31.6 KB）已移至 `docs/architecture/12-three-party-3d.md`「3D 交付投影与一键 ZIP」。起首：自然PAUSED的格式Continue、旧revision active防重复花费没有现场候选；

### 失败转换的本地交付完成（#330 第三轮后续；源码契约；验证范围与交付回执见 #330）

> 细则（约 6.7 KB）已移至 `docs/architecture/12-three-party-3d.md`「失败转换的本地交付完成（#330 第三轮后续；源码契约；验证范围与交付回执见 #330）」。起首：适用于 Schema `application.model_delivery.conversions` 声明的格式转换：来源 Task 已终态 `FAILED` 且零登记资产，后来由精确关联的 refetch 或同一步 Plan retry 交付了同一合同。

### 3D 交付按用途设定格式集与转换参数（#278，未调用真实上游）

> 细则（约 19.5 KB）已移至 `docs/architecture/12-three-party-3d.md`「3D 交付按用途设定格式集与转换参数（#278，未调用真实上游）」。起首：问题：Tripo 生成任务的格式转换不带任何参数，贴图格式、尺寸、原点全走上游默认（JPEG、4096、不动原点）；

### 3D 生成默认交付全部格式（#456，未调用真实上游）

问题：#278 按用途收窄了 Tripo 的格式集——游戏角色与游戏道具只转 GLB、FBX，打印只转 GLB、STL、3MF——与产品口径「默认全部转换」冲突（`docs/product.md`「要提供全部格式……格式越全越好」）。用户 2026-11-21 确认默认应该全部转换。

做法：删掉游戏与打印用途对 `output_formats` 的覆盖，回到 Offering 的默认六种（GLB、USDZ、FBX、OBJ、STL、3MF）。游戏角色与游戏道具保留既有的进阶导出覆盖（`export_texture_format: PNG`、`export_texture_size: 2k`、`export_pivot_bottom_center: true`），所以六种都按进阶转换计（每个 10，合计 60）；打印用途只删格式覆盖，导出选项保持上游默认（JPEG、4K、原点不动），六种都按基础转换计（每个 5，合计 30）。打印用途的两个 Tripo Offering 因此改列入 `overrides_not_needed`（`override_coverage_required` 要求推荐 Offering 二者有其一）。展示与 Web/AR、Meshy、P2 与进阶导出机制本身不变；Agent 仍可说明理由收窄格式集，收窄请求仍是合法输入。

代价（用户已接受）：任一格式转换失败会让整单失败（`observePreCompletionFormats`，见上文），游戏用途的转换次数由 2 次增加到 6 次，失败面随之变大；转换费用相应由 20 增加到 60。没有改 Tripo 全格式 Offering 的槽位必需性（`required_when` / `required_items` / `observePreCompletionFormats` 的失败规则），也没有做 glTF 自动补齐。

Catalog revision `2026-11-21.407-380-433-330-445-410-432-456.1`。验证（本机）：Catalog 的 `TestEveryPurposeDeclaresItsFormatSet`（各用途规范化后的六种与 60/30/30）、Agent 路径的 `TestPrintPurposeFreezesAllSixFormatsOnTheBasicExport`、适配器对着 fake 的 `TestEveryPurposeConvertsAllSixFormatsAtItsOwnPrice` 与 `TestGamePurposeExportsAllSixFormatsWithTheAdvancedOptions`（游戏六个请求都带 PNG/2048/原点，打印与展示只带 `{input, format}`），以及 fake 栈 `offering-knowledge` 场景里对游戏覆盖与打印 `overrides_not_needed` 的断言。未做：真实任务、真实上游对六种进阶转换的计费与字节核对。

### 加工导出的贴图尺寸按用途设定（#292，未调用真实上游）

> 细则（约 23.1 KB）已移至 `docs/architecture/12-three-party-3d.md`「加工导出的贴图尺寸按用途设定（#292，未调用真实上游）」。起首：问题：2026-11-12 对 Tripo `rigging-v3`（`spec=unreal`）做真实核实，来源是游戏用途下以 PNG/2K 导出的 `tripo-v3.1-full` 模型。

### 绑骨与三角面降面的模型 GLB 按用途导出（#305，实现没有调用真实上游）

> 细则（约 15.3 KB）已移至 `docs/architecture/12-three-party-3d.md`「绑骨与三角面降面的模型 GLB 按用途导出（#305，实现没有调用真实上游）」。起首：问题：#292 之后，游戏用途下绑骨与降面的 FBX、OBJ 等导出已按用途取贴图边长，但任务的 `model` GLB 仍是 Tripo `animations/rig`、`mesh/decimat…

### 有界模型容器转换与私有上传准备

> 细则（约 10.9 KB）已移至 `docs/architecture/12-three-party-3d.md`「有界模型容器转换与私有上传准备」。起首：`internal/assets/modelconvert` 只在内存中转换已验证的静态 GLB 与自包含 glTF JSON：GLB 的逻辑 BIN 变成单个 base64 buffer URI，反向转换移除该 URI 并恢复 GLB 容器。

## 13. Provider 任务流程与 UI 对齐

```text
用户选择会话、Offering、参数及已拥有的输入 Asset/Task
  → Catalog 规范化并校验目标 Offering 的输入契约
  → Generation.PrepareInput 冻结 owner/session、Offering 修订、参数、资产字节与依赖
  → 按会话批准模式签发精确 ExecutionGrant（规则见 docs/product.md；代表性人工与策略批准已验，异常恢复另验）
  → Generation.SubmitPrepared 以冻结输入、Grant 和幂等键接受公开 Task
  → 调度器创建 Attempt；Provider Start/Observe/OpenAsset 提供上游观察与产物
  → 必需 Asset 本地校验为 READY，Task 才进入 SUCCEEDED
  → Chat/Plan/工作区通过同一个 Task ID、事件和资产投影呈现结果
```

- Task ID 由平台生成且稳定，上游 Job ID 只属于 Attempt。公开状态为 `QUEUED → RUNNING → MATERIALIZING → SUCCEEDED`，或 `FAILED`/`CANCELED`；领取租约并开始提交时即可进入 `RUNNING`。唯一例外是上文“失败转换的本地交付完成”的显式验证事务：普通状态机和旧执行路径仍不允许终态复活。上游宣称完成后，必需资源仍须落盘并验证；`MATERIALIZING` 不能显示可下载的成功版本。可选资源单独呈现状态，不把已成功 Task 回退成失败。
- 报价、输入 hash 或创建待决请求都不是付费同意。ExecutionGrant 按会话批准模式签发（规则见 `docs/product.md`，机制见第 7 节）：自动模式自动授权；手工模式下，文生 3D、图生 3D、换贴图须由真实用户对该冻结输入作出决定，其余步骤自动授权。无论来源，Grant 都精确绑定冻结输入和幂等身份，自动批准的 Grant 在 `decided_by` 与审计中标明 `policy:<模式>`。测试环境中 Agent 代用户操作的授权仅是测试操作。非幂等提交结果不明时先按原幂等身份只读核对，不能盲目重发或换键；无法安全核对的计划保持暂停。历史查看不得自动创建付费 Task。
- Catalog 换版使冻结输入失效时（#1358），先作废旧 Grant 并确认没有 Task，才按现价换新键重新准备；证明不了就不提交。细则见 `docs/architecture/07-generation-processing.md`「冻结输入过期后重新准备」。
- Processing Plan 已能按所选步骤和 Offering 版本计算顺序与估价，逐步准备输入、等待同意、提交并观察 Task；成功的上游步骤保留。处理面板现包含换贴图（提示词/风格图）步骤；格式转换步骤随三个窄 Offering 登记重新参与发现，旧 `tripo/tripo-v3.1/format-conversion` 保持停用。面板按 `/api/v1/offerings` 的 `available` 过滤能力并校验来源，不按 Provider 名硬编码显示。来源绑定与 Agent 处理工具共用 `generation.BindModelSource`。处理面板的来源、可用 Offering、Schema 参数和动作选择应对应当前已落盘资产与目标输入契约，不因打开面板自动执行。加工标签的每个步骤按 `/api/v1/offerings` 列表顺序（Schema 的 `priority`、`recommended` 和 ID，`catalog.List`）默认取第一个可用且来源兼容的 Offering；同一能力启用多个 Provider 且兼容项不少于两个时，用户可改选（#321；本机 mock 验收）。用户仍确认步骤、参数与费用，提交时仍复核所选 Offering 的版本。
- 跨 Provider 输入以**目标 Capability、所选 Offering 及其 Schema 输入契约**为准。`source_task` 依赖须满足 Capability、owner 和 `same_provider` 限制；跨 Provider 走目标 Offering 接受且通过所有权/格式校验的本地 `source_asset`。当前新付费提交拒绝无法冻结字节的远程 `source_url`。没有兼容入口时说明不可执行，不静默改选或透传别家 remote ID。
- 任务、版本、进度、错误与下载都须由真实 Task/Asset/Event 支撑。前端不暴露 Provider 私有 remote ID、Opaque 或原始上游错误；会话中的不同公开步骤各自保留 Offering 修订、输入来源和资产证据。
- **单个任务的错误不让服务退出（#298）。** 一个上游 Job 只属于一个 Attempt：SQLite 的 `generation_attempts(upstream_provider_id, upstream_job_id)` 唯一索引拒绝第二次记录。上游返回已被另一个 Attempt 记录的 Job ID 时，仓储返回 `RepositoryUpstreamJobConflict`，`applyObservation` 不再把它当成持久化故障：Attempt 恢复为已持久化的样子（Start 之后没有 Job），以 `submission_unknown`（含糊、不可重试）和 Schema 文案 `generation_messages.upstream_job_conflict` 结束该 Task，与其他含糊提交一样不重发——上游可能已经受理并计费。已记录该 Job 的 Task 不受影响。返回的 remote ID 与已记录它的 Task 只写进错误日志和私有事件 `attempt.upstream_job_conflict`（不在公开事件白名单内）；公开投影只有 `attempt.submission_unknown`。Webhook 路径（无租约）只返回错误，交给协调器租约处理。物化重试的 claim 刷新若返回了不同的 Job，按刷新失败处理，不改写 Attempt 的 Job。
  - 协调器 worker 的步骤错误默认属于单个任务：唯一约束、坏行、来源资产暂不可读、未分类错误都只记一条带任务 ID 的错误日志并指数退避，租约到期后由下一次认领接管；HTTP、其他任务和后台服务继续运行。只有数据库整体不可用（SQLite 结果码 CORRUPT、NOTADB、CANTOPEN、READONLY、PERM、AUTH，或连接已关闭 `sql.ErrConnDone`）才结束协调器；`Application.Run` 随之停机，进程以非零码退出交给编排器重启。配置错误、迁移失败和监听失败仍在启动阶段致命。映射为 `ErrUnavailable` 的单任务错误不得结束协调器，否则一次重复的上游 ID 就会让整个进程退出，重启后受影响的 Task 因停在 SUBMITTING 而以 `submission_unknown` 结束。
- **调度与租约时间按固定宽度比较（#313）。** SQLite 直接用 TEXT 比较 `generation_tasks.next_action_at`、`lease_until` 来判断就绪、领取、续租和 Commit/派发检查点的租约守卫。通用 `formatTime`（RFC3339Nano）会裁掉小数末尾的零，`...52.588Z` 的字节序反而大于更晚的 `...52.5881Z`。这两列及其守卫参数改用 `formatTaskTime`（UTC、固定九位小数），领取同一时刻的任务时按 `rtrim(created_at, 'Z')` 排序。migration 0061 把历史行的这两列补成同一宽度，NULL、非 `Z` 结尾或不匹配格式的值不动；已登记 `generation_recovery_receipts` 的来源任务行也不改写，以免改变回执冻结的行摘要（这些来源任务处于 `FAILED`，不参与领取）。升级前已生成、但尚未登记回执的离线恢复包，如果其来源行的这两列被规范化，挂载时会因行摘要不符以冲突拒绝（不会误写），升级后需要重新生成。`created_at` 等其他列和其他表仍用原编码，本项不声称消除了全部时间文本比较问题。schema 升到 61 后旧二进制会拒绝打开数据库，回滚按 `docs/deployment.md` §7 先恢复发布前备份再换回旧镜像。

- **画布前端补充**：`loadNodesFromDB`（首次载入与 409 重载）清空该会话的撤销/重做栈，撤销快照对节点做深拷贝（`structuredClone`），之后不会把旧快照经自动保存写回服务端。拖拽插入画布是一步撤销；“已选用”是服务端 session pick，插入、撤销或图片加载失败都不改它。`canvas.frontend.keyboard.recenter_key`（`0`）配合 Ctrl/Cmd 只走 `fitArtboardViewport` 适应虚线画板；“回到画布”按钮、右键菜单和 Space 轻点共用内容适配的 `recenter`（无内容时回退画板初始视图）；输入控件内不响应，Space 在按钮/菜单等自带 Space 的控件上不再被画布拦截。三视图按钮与 3D 格式行的积分仅在 Offering 声明 `credits_metered` 时显示（线上字段 `credits_metered`），否则 3D 格式行显示 `/`。 2026-10-13双引擎核心画布、锁真实角点正反对照、组排序及成员拖进/拖出各undo/redo、同源#123456采色已验。PC范围排除touch；跨域输入由同源合同拒绝，不能称跨域吸管通过。2026-10-13补核选项栏/浮条横向分离、2D/3D标签记忆和截断长标题完整提示均通过；555/455高PC窗口坐标悬停仍有底部余量，未触发自然边缘翻转，该子项仍未验。

### Offering 会话参数隔离（#179 / #213）

> 细则（约 13.7 KB）已移至 `docs/architecture/13-provider-task-flow.md`「Offering 会话参数隔离（#179 / #213）」。起首：`internal/chat/agentparams` 仍是前端与 Agent 的唯一会话参数通道。

### 可选供应商原生报价与冻结授权

> 细则（约 5.8 KB）已移至 `docs/architecture/13-provider-task-flow.md`「可选供应商原生报价与冻结授权」。起首：`Offering.native_pricing` 是与旧整数 `cost`/`estimated_credits` 互斥的可选合同。

### 离线任务保留边界

任务保留命令 `cmd/art-ai-retention` 装配 `generation.RetentionService` 与 SQLite、
本地 CAS 端口。Go 运行镜像按同一源码构建并分发 `/usr/local/bin/art-ai-retention`，
也支持独立源码构建；镜像入口仍只有 Plinth 服务，不启动保留 worker。
`art-ai-retention prepare --help` 在访问数据库或创建文件前返回参数说明。可变保留期、终态集合、时间字段与保留引用策略位于私有
`application.runtime.task_retention`，默认禁用且没有默认保留期；公开 Schema
不投影这段配置。Generation 计算引用固定点和精确 manifest，校验人工审批与
执行前快照；SQLite 适配器负责完整字段快照、备份恢复核验及单个删除事务，
迁移 0053 的不可变 receipt 与删除同次提交。CAS 适配器持有全程排他维护锁，
核对文件身份与摘要，独立备份所有所需字节；数据库提交后才逐个 unlink。

这是维护操作，不是公开 Task 的第二套状态机：不调用 Provider 删除、不改写
存活 Task 终态、不新增调度器、归档层或自动 VACUUM。Grant、Ledger、PreparedInput、
Chat/Agent/SkillRun、Processing、Scene/RenderManifest/Capture、Canvas 及持久 JSON
都参与保守引用保护；候选自身的 Task/Attempt/Claim/Asset/Event 与读取投影闭包
可删除，外部引用会迭代保留来源，CAS 共享字节要求零存活引用。未知结构或编码
拒绝维护，不能以外键覆盖率替代完整引用审查。恢复回执（0054）先校验摘要、行内 owner/session/来源 Task/Attempt 与实际来源归属，再将所有已入 CAS 的槽位登记为外部保护引用；即使尚未建立恢复 Task/Asset，也必须进入全部字节备份清单、禁止删除。回执仍参加通用 JSON 来源扫描，保留原 Task/Attempt 闭包；同 key 的大小或摘要冲突会拒绝维护。

数据库与文件系统不是原子提交。部分 unlink 失败保留 receipt 与独立备份，
重新 cleanup 需要新的精确清单人工批准、原数据库/manifest/全部 CAS 备份
完整性复核和提交后快照检查；不自动重放 apply，
不自动用备份覆盖源。独立备份校验（`VerifyBackup`，apply 与 cleanup 恢复都会重跑）的保护对象是“备份不与源共享存储”：备份文件必须是只有一个链接的普通文件，且大小与摘要与清单一致；源 CAS 文件仍存在时，另要求备份的设备号加 inode 不同于清单记录的源身份；源已删除的 key 不比较记录的 inode（可能被复用），以备份自身 `Nlink==1` 为准。数据库备份不得与当前在线库是同一文件，不比较清单里的旧身份（#1163、#1185）。CLI 的人类控制终端审批不能由 Agent 代答。实现只经本地
隔离 fixture 验证；镜像分发和 help 检查不等于真实清理验收，也不授权 live purge。操作、恢复与容量边界见
[存储维护合同](storage-maintenance.md#独立的任务保留命令)。

### Hyper3D 原生候选的集成边界

> 细则（约 36.8 KB）已移至 `docs/architecture/13-provider-task-flow.md`「Hyper3D 原生候选的集成边界」。起首：Rodin/Bang/Texture 共用 Hyper3D 薄 Adapter 的 multipart 提交、私有 UUID/订阅键检查点、状态聚合和下载 claim；

### 当前 Go 开发栈的私有快照核验

`scripts/check-development-integrity.py` 是独立的离线运维检查入口，只读取操作员提供的静止 Go SQLite/CAS 私有副本。它复用同版 `art-ai-storage --check` 的回执和全量引用检查，再按每项 Task 冻结的 Offering 核对成功必需槽位、资源状态、owner 与实际字节；不读取运行密钥、不请求上游、不推进 Generation 状态、不运行 ETL 或生成正式迁移批准。报告绑定捕获的部署身份、DB、完整 CAS 清单、冻结合同及检查器摘要，并明确不能认证操作员的停写声明，也不替代格式语义和鉴权 HTTP 验收。具体捕获、封存、输出与结论边界见 [开发栈完整性核验](development-integrity.md)。


## 14. dev-test 部署与日志目标

**测试栈与环境范围。** Plinth 测试栈（`dev-test`）使用环境文件中的 Compose 项目，数据根为 `<root>/production/`（主机、根与端口见未纳入 Git 的环境文件）。会话 cookie 名由服务端运行配置 `SESSION_COOKIE_NAME` 决定，不进入公开 Schema，默认值兼容测试栈。同机隔离正式栈 `legacy-formal` 不是可部署环境（存档 #74）。无 Provider Key 的运行配置按同一规则投影：远程 Provider Offering 不可用，本地 Offering 按自身能力可用。

**按环境名部署（#270）。**

- 内部环境以名称区分：`dev-test`（上述测试栈）与 `prod`（单版本，独立主机）。
- 主机、根目录、端口和 Compose 名只存在于未纳入 Git 的 `deploy/local/environments.json`（模板 `deploy/environments.example.json`）。`scripts/release-env.py` 按名称解析目标并调用同一个 `release-go-testenv.sh`，不得复制服务器流程。
- `prod` 沿用单容器拓扑和 `docker-compose.go-production.yml`，不使用额外的 Compose 文件或状态机。现状（#733）：`prod` 不在本机构建，运行 `dev-test` 测过的那一份 `runtime-with-migration-tools` 镜像。`release-env.py prepare` 按三项身份（本地 image ID、`RootFS.Layers`、revision/version/发布串标签）核对冒烟报告、`dev-test` 与 `prod` 载入后的镜像，`docker save` 经本机 ssh 管道进 `prod` 的 `docker load`，源码解到 `<root>/app.next/`，服务器段 `RELEASE_PHASE=prepare` 预检（容量按已载入镜像测，不要求构建余量；activate 首次容量检查按停服与全量备份测）并写单文件预准备记录（另含 `app.next` 树摘要与 `runtime.env`、额外 Compose 文件的摘要；解包前在同一把锁内重读运行 tag、先删旧记录作废旧的确认，并写树外标记 `releases/prepared.pending`，服务器段只在标记仍属本次运行时写记录），不停服；`activate` 出确认卡，确认码是记录全文 sha256 的前 12 位，服务器段用现行 `app/` 的锁 helper，凭记录全文摘要在锁内、停服前、执行 `app.next` 任何脚本之前核对源码树与配置，再查回滚镜像等其余漂移后换入 `app.next` 并走原有的停服/备份/起新/健康/清单路径，日志目录的 `chown` 挪到停服之后、回滚时还原，写清单前核对新容器的镜像；`finish`（验收后，核对健康与运行镜像）删除本次全量备份，之后只能前滚；`discard` 只在容器在运行、且本次准备之后的失败报告表明前一版已健康恢复（或维护者声明 `--i-have-recovered`）时删除失败快照，删除后才把证据与原失败报告追加合并到 `production/reports/release-failures/discarded/<tag>.txt`（不在保留 helper 受限读取的失败报告之列，每个 tag 只留最近若干次）。各阶段不写 Python 字节码。并发防护以单人操作 `prod` 为前提。边界：服务器段仍是唯一的发布状态机，阶段只是它的分支；`releases/manifest.txt` 三字段不变；锁不跨 prepare 与 activate；缺省命令序列逐字节不变。prepare、activate、finish 已在 v1.9.9、v1.9.10 两次真实 `prod` 发布中使用（证据见 #2 评论 7401500585、7443802490）；截断的 `docker load` 残留、运行 UID 变化时日志目录的还原、停服窗口内 ssh 中断的现场仍只有离线契约测试（`scripts/smoke/test-release-prepare.sh` 等）；服务器段仍在 ssh 会话前台运行（`docs/deployment.md` §5「窗口内被中断的现场处置」）。两台主机的镜像存储驱动不同、image ID 不可比时 prepare 拒绝，不以层列表与标签代替（#742）。旧的「在本机构建并一步重启」入口已删除：`release prod` 一律拒绝并指向 prepare/activate（#733）。
- 出图密钥一致性（#743）：Google 出图与 GPT 出图的密钥在自有环境里与聊天密钥同值，由 `scripts/smoke/check-provider-keys.sh` 检查，结果进发布报告的 `provider_keys`，并由发布门禁检查 ⑤ 硬核对。检查是只读的对照探测（假密钥必须被网关拒、被检密钥必须过认证，空请求体、不生成、不计费），不比对也不输出密钥值。改写 `runtime.env` 只来自维护者本机不追踪的环境文件里的 `provider_keys.align_to_chat`（缺省关闭，产品代码与开源默认值都不改任何人的密钥）。契约：`dev-test` 在服务器段启动前对齐；`prod` 的 `prepare` 与确认卡前只做计划、不写任何东西，只有带正确 `--confirm-image` 的 `activate` 才传 `RELEASE_ALIGN_PROVIDER_KEYS=1`，服务器段把对齐放在所有停服前拒绝点之后、停服命令之前，用已核对树摘要的 `app/` 里的脚本，原子改名替换并先留 `runtime.env.bak-keys-<UTC>` 副本（探测通过后即删，`prod` 最多一份配置副本）；对齐或探测失败就在服务未停时把 `runtime.env` 换回改写前的内容，还原也失败时报专用失败阶段并提示手工核对。`runtime.env` 的摘要已绑定在预准备记录里，所以对齐成功后再次 `activate` 同一次预准备会被摘要核对拒绝，须重新 `prepare`。`activate` 在打印确认卡、执行任何 `app.next` 里的脚本之前，先用本机送去的程序算出 `app.next` 树摘要并与预准备记录比对，不符直接拒绝（服务器段在锁内、停服前还会再核对一次）。激活之后的失败回滚把前一版仍以对齐后的 `runtime.env` 启动，回到对齐前须用 `config-previous/runtime.env` 手工恢复；`finish` 与 `discard` 清理对齐副本。未验证边界：只有离线契约测试，对照探测的判定依据来自一次 `dev-test` 上的只读探测，脚本尚未在真实主机上运行；`prod` 对齐路径未在真实主机演练。
- 实际部署与冒烟回执记在 #270。

**参数化与脚本边界（#270、#249、#261）。**

- `release-go-testenv.sh` 接受 `RELEASE_HOST`/`RELEASE_ROOT`/`RELEASE_REF`/`RELEASE_SERVER_ENV`/`RELEASE_KEEP_SOURCE_SNAPSHOTS`。`RELEASE_HOST`、`RELEASE_ROOT` 必填，没有缺省值。
- `release-server-steps.sh` 接受 `RELEASE_COMPOSE_PROJECT`（必填）、`RELEASE_IMAGE_KEEP`、`RELEASE_ALLOW_BOOTSTRAP` 与 `GO_*` 布局，其 `<remote_root>` 必填。数据目录必须是 `<根>/production/<名称>`，否则构建前拒绝。服务器段在未传路径时按 `<root>/production/{data,storage-go,web-data,logs}` 导出数据目录，并导出 `GO_PROD_ROOT` 给预检。legacy 目录只来自环境文件 `layout`（共享主机可为发布根之外的绝对路径，单栈主机限 `<root>/production/legacy-*`）。
- 健康检查地址随绑定地址。成功后写出无密钥的 `production/compose.env` 供手工 Compose。
- 可按环境追加：服务器本地 Compose 覆盖文件（例如固定项目网络供模型中转按来源 IP 放行，隔离预检不使用）、`docker build` 的网络/NPM_REGISTRY/GOPROXY/`--add-host` 参数，以及 tar+scp 源码同步。内网构建的 `--add-host` 由环境文件 `build.add_hosts` 给出；npm 源缺省为公共 `registry.npmjs.org`（#257），内部环境可用环境文件 `build.npm_registry` 指向包缓存。
- `release-env.py` 总是按环境的 `compose_project` 传入 `RELEASE_COMPOSE_PROJECT`；单栈环境另传 `RELEASE_SINGLE_STACK=1`；共享主机用环境文件字段 `protect_projects` 经 `RELEASE_PROTECT_PROJECTS` 传入同机其他 Plinth 项目。
- 空栈 bootstrap 只在本项目无容器且无数据库时进行；失败时停止候选并保留现场。`release-capacity.py` 为此有不测量容器挂载的 `bootstrap` 阶段。
- `retain-art-ai-images.py` 以必填 `--root`、必填 `--project` 与可重复的 `--protect-project` 运行，`--keep` 默认保留五个镜像；单项目主机只保护该项目容器引用、运行镜像与本次回滚镜像。
- `cutover-go-production.sh` 的 `GO_PROD_PROJECT`（takeover 另需旧 Next 的 `CUTOVER_LEGACY_CONTAINER`/`PROJECT`/`SERVICE`）与 `deploy-go-candidate.sh` 的 `CANDIDATE_PROJECT` 必填，服务器段把本栈项目传给预检。`smoke-l1-agent-mode.sh` 的容器名只来自 `RELEASE_CONTAINER`；smoke 脚本在服务器上以 `ART_AI_SERVER_ROOT` 读取本栈运行配置。
- `docker-compose.go-production.yml` 的 8 个主机路径用 `:?` 必填。
- 迁移工具拒绝宽泛目标：根、一级、二级目录及本地 `ART_AI_PROTECTED_PATHS` 列出的目录。

**环境文件与发布安全兜底（#334、#74）。**

- 环境文件放在不被 Git 追踪的 `deploy/local/`（`deploy/local/environments.json`，`deploy/*.local.json` 仍可读），由 `scripts/local_environments.py` 统一查找；当前 worktree 没有时回退到主检出的同名路径。
- 迁移工具 `backup-go-production.sh create`、`run-go-etl-container.sh` 与 `finalize-go-production.sh` 在未设置 `ART_AI_PROTECTED_PATHS` 时必须拒绝运行（finalize 在停旧容器之前；确无额外目录须显式设为空串；条目必须是绝对路径）。该值来自环境文件字段 `protected_paths`：`release-env.py` 把「`root` + `protected_paths`」连成该变量，`compose-env` 输出供手工运行，`release` 经 `RELEASE_SERVER_ENV` 传给服务器段，由其写入 `production/compose.env`。
- `release-env.py` 加载环境文件时：非 `single_stack` 的环境视为共享主机，必须有 `protect_projects`，且须列出文件中同一 `ssh` 主机上每个环境的 `compose_project`；`single_stack` 环境不得与其他环境同主机；`protected_paths` 必填（可为 `[]`）。环境字段 `managed_by` 不受支持，出现即报错并提示删除。
- 上述收紧不改变普通发布的服务器流程。

**晋级规则（#270、存档 #60）。**

- 晋级规则由工具强制：目标 revision 必须是 `origin/main` 祖先、在源环境成功清单中，且 GitHub 原生 Issue comment 中有 L0、L1、L1 Agent、related 全部 PASS 的验收报告。报告与清单校验位于 `release-promotion.py`，`release-env.py` 复用。#707 起新的晋级要求报告为格式 2（`"prod_promotion": 2`），其 `release_gate.evidence` 指向本仓库一条 Issue comment，该 comment 中恰有一个 `revision` 与候选完整一致、`status` 为 `pass` 的发布门禁回执（门禁规则 `docs/release-gate.md`，确定性部分 `scripts/release-gate.py` 读本地 git，#718 起另以只读 `gh api` 核对单元行 `CI` 证据的 `host-ci/gates` 状态，并按 `--phase promote|tag` 区分晋级前后）；格式 1 只作历史回执解析，`release-env.py` 不再接受。源码与本机测试（`test_release_promotion.py`、`test_release_env.py`、`test_release_gate.py`）覆盖，尚未用于真实晋级。
- 验收报告读取：本地环境文件 `acceptance` 使用 `forge_repo`（`owner/repo`）与 `issue`（`prod`）；`read_acceptance_comment`（位于 `release-promotion.py`）用 `gh api repos/<repo>/issues/comments/<id>` 读取，拒绝属于其他 Issue 的 comment。报告格式与四项检查规则固定。

**保留的边界。**

- 数据不跨主机复制，备份/恢复只在本栈内；`prod` 的运行配置整份沿用 `dev-test`。
- `retain-art-ai-images.py` 不读取 `<root>/formal/` 下的 pin（#74）。`dev-test` 的发布、备份保留和镜像保留流程以 `dev_ops.md` 为准。
- `LeXwDeX/Plinth` 是唯一仓库（存档 #60）：GitHub Actions 只有 `.github/workflows/ci.yml`（只手动触发，只能由 reviewer 在 code-review 之后触发，跑在自建 runner 上），与主机 CI 是两个入口、同一候选只走一个；`ci-gate-parity.test.ts` 校验它、主机 CI 与 `dev_test.md` §2、`verify-local.py` 一致。public tree 扫描是推送前的硬门禁；`forge_url` 的主机就是本仓库，不作为禁用字面量。迁移前的提交与文档里的 `#N`/`!N` 指内部存档编号。

**公开快照与环境标识（#249、#261、#334）。**

- 仓库不得写死任何主机、地址或服务器路径，部署只认环境名；已跟踪文件不得含内网地址、内部域名、服务器路径、本机临时路径或任何环境的 Compose 项目名。文档中的内部 forge 链接写为 `#N`/`!N` 引用；仍被迁移工具使用的验收脚本位于 `scripts/post-cutover-acceptance.sh`。
- 默认 Schema 不含组织品牌、域名与邮箱：`ADMIN_EMAIL` 缺省 `admin@example.invalid`，品牌与下载元数据为 Plinth；部署需要自有品牌时用 `CATALOG_FILE`。
- 公开快照由 `scripts/make-public-snapshot.py` 生成：`make` 只在本地生成单一根提交，不推送；`check` 扫描某 revision 或工作树的已跟踪文件。`scripts/check-public-tree.sh` 是 `dev_test.md` §2 第 9 项门禁「public tree」，在本地 `verify-local.py` 与 CI 的 `go check` 作业运行，除内置模式外还把本地环境文件的全部值作为字面量。排除清单为 `scripts/public-snapshot.exclude`，流程见 `docs/deployment.md`「发布公开快照」。
- 扫描内置规则包括：本机用户目录（`/Users/`、`/home/`，公开 CI runner 的家目录除外）、私钥头，以及 GitLab、OpenAI 式、GitHub、Meshy、Tripo 凭据前缀（按凭据长度匹配，测试夹具里的短假值不命中）。规则与守门测试必须用拼接或字符类书写被拒绝的标识，不得命中自身。
- 验证范围：`internal/catalog`、`internal/architecture` 与前端的组织标识守门测试；`test-local-environments.py`（主检出回退、优先级、忽略规则）；HTTP/App 接线测试；`scripts/smoke/test-release-stack.sh`（命令序列逐字对照、`dev-test` 经环境文件与直接调用一致、晋级通过与七类拒绝、smoke 包装、bootstrap 成功/失败/拒绝、单栈更新与保留参数、越界布局）、`test-release-rollback.sh`、`test-image-retention.py`、`test-release-backup-retention.py`；`scripts/tests/test_release_env.py`、`test_release_promotion.py`、`test_public_snapshot.py`；`scripts/test-backup-go-production.sh`、`scripts/test-finalize-go-production.sh`；`release-env.py show/compose-env` 对本地 `dev-test`、`formal-test` 环境文件的只读输出比对。去掉 pin 保护后的镜像保留 `--apply` 路径尚未在真实主机上运行。

**`legacy-formal`。** 不是可部署环境（存档 #74）；仓库不包含其脚本、Compose 文件、smoke 或环境文件条目。

**CI 形态：fallback 链上的三条路径（#79、#97、#86、#685、#876、#892、#900、#957）。** 触发人、次数、路径顺序、证据与 Issue/PR 的边界只以 `dev_test.md` §2「CI/CD 流程总览」为准，本节只记架构事实。

- 现状。取得 CI 结果的路径有三条，按 fallback 顺序：自建 runner 上的 Actions `ci.yml`、dev-test 主机 CI（`scripts/host-ci`，提交状态 `host-ci/gates`）、GitHub 托管 runner 上的 Actions `ci.yml`（`runner=github-hosted`）；发布门禁认其中任一路径的成功证据，同一棵树只过一次（#957）。`.github/workflows/ci.yml`（`frontend`、`go check`、`go test race` 三个门禁作业，`on:` 只有 `workflow_dispatch`）的状态是已启用（API 读回 `active`），不是停用。#892 曾把 `ci.yml`、runner 路由、`run.py --workflows` 的 act 重放与对应的守门测试一并删除，超出了用户意图（用户 2026-12-06：「我们是手工触发CI，并非是不要CI」），#900 还原了这些内容；`--workflows` 重放的事件由 `pull_request` 与 `push` 改为 `workflow_dispatch`，与 `ci.yml` 现在唯一的触发一致（#886 原推荐方案 1），否则重放会因找不到匹配的作业而失败。
- runner（#646、#685、#957）。`ci.yml` 有一个 `workflow_dispatch` 输入 `runner`（`self-hosted` 默认或 `github-hosted`），三个门禁作业用同一个 `runs-on` 表达式选 runner：默认落到维护者自己的、多项目共用且非一次性的一台自建 runner（标签 `self-hosted, Linux, X64, azure-f16`；`azure-f16` 只是沿用的自定义标签，与 Azure 无关），`github-hosted` 才落到托管 runner，这是最后兜底。门禁命令、`permissions: contents: read`、Action 的完整 SHA 与 `persist-credentials: false` 不变，不使用自定义密钥；每个作业由 `actions/checkout` 的默认清理（`clean: true`）从干净工作区开始。`ci-gate-parity.test.ts` 核对三个作业的 `runs-on` 与输入定义一致、按输入求值的结果正确，表达式之外不得出现托管 runner 字样，并核对 `on:` 只含 `workflow_dispatch`（另加任一自动触发即失败）。
- 边界。开发过程（草稿 PR、标为就绪、push、合并到 `main`）不触发 CI，分支保护不要求状态检查（#876 已移除 required check）。发布门禁对各路径的结果只称各自的结果，回执写明路径。runner 选择不是隔离边界：同仓库分支可以修改工作流，自建 runner 因此信任所有有写权限的人，合并前须审查工作流改动；静态检查不能证明实际调度、runner 隔离或网络访问，runner 主机的依赖、服务化与权限在仓库之外，由维护者核验。
- 并入 reviewer 发布轮（#893）。CI 不是独立的流程环节：整体 code-review（high）加修复在 `dev-test` 验收之前做完；验收通过、发布候选选定后，reviewer 核对此后没有未审改动（有就先补审），再在版本分支的最终 SHA 上取得一次 CI 结果（规则见 `dev_test.md` §2「CI/CD 流程总览」），这个候选就是本版最终候选，发布门禁 ⑥ 与 ③第 6 项按这个口径措辞（`docs/release-gate.md`）。「标为就绪」保留用于触发 Codex 审核。纯文档轻量通道固定加跑 `scripts/tests/test_docs_claims.py`（`run.py` 的 `DOCS_FIXED_TESTS`）：它用 `git ls-files` 扫全部已跟踪文档，测试源码里只写死了少数几份文档的路径，按路径反推测试的扫描只在改这几份时选到它，改其他文档时漏掉；`verify-local.py` 的帮助与摘要写作主机 CI 口径。
- 主机 CI 的版本来源（#892，#900 保留）。`entry.sh` 读被测提交 `Dockerfile.go-runtime` 的第一条 `FROM node:<版本>` 与 `FROM golang:<版本>`（实际运行镜像的基础镜像，由 `runtime_version()` 提取），pnpm 读 `package.json`；读不到版本同样退出 22。`ci.yml` 的 `env.NODE_VERSION`、`env.GO_VERSION` 与这两个 `FROM` 行的版本一致，由 `ci-gate-parity.test.ts` 核对；`Dockerfile.go-runtime` 不在镜像 hash 的输入里，所以升级 Node 或 Go 时须同步改 `Dockerfile.ci` 的基础镜像（hash 随之变化，重建一次）与 `ci.yml` 的 `env`。
- 安全前提并入主机 CI（#892，#900 保留）。#79 的前提（只运行已审查的精确提交、SHA 与树绑定、隔离、公共依赖源、不放行缺项与跳过、只称“主机 CI 结果”）原先写在「主机自检替代 CI」一节，现并入 `dev_test.md` §2「主机 CI」的「安全前提」一条，要求不变；托管 runner 遇到计费墙时按 fallback 链降级（`dev_test.md` §2「CI/CD 流程总览」），该节不恢复。
- 守门与回归。`src/__tests__/ci-gate-parity.test.ts` 同时核对标注解析、默认集合与 `--race` 项、命令参数、`ci.yml` 的结构（触发、路由、权限、并发、完整性变异）、版本一致，并对真实 `Dockerfile.go-runtime` 执行入口的 `runtime_version()`；`scripts/host-ci/test_host_ci.py` 覆盖门禁模式与 `--workflows` 重放（含 `workflow_dispatch` 事件载荷）；`scripts/tests/test_docs_claims.py` 不再扫描文档里的 Actions 字样；`test_fake_stack_local_processing.py` 核对脚本、`verify-local.py`、`ci.yml` 与 `dev_test.md` 的场景登记一致。验证状态见 `docs/regression-matrix.md` R-900。

**主机 CI：干净容器运行门禁（#97，沿用 #79 的裁定）。**

- 仓库根的 `Dockerfile.ci` 与 `scripts/host-ci/entry.sh` 定义「干净容器里对精确提交跑 `dev_test.md` §2 全部门禁」的镜像与入口；它是发布门禁核对的完整门禁运行（`host-ci/gates`），与手动触发的 GitHub Actions CI 并存，同时是本地的干净复现环境。门禁逻辑只在 `scripts/verify-local.py` 和这个镜像里；镜像不依赖内网，换任何 runner 都能复用同一份文件。
- 镜像固定 Node/Go 基础镜像摘要，入口按 `Dockerfile.go-runtime` 与 `package.json` 核对版本，并把 pnpm store 与 Go 模块缓存预取进镜像（只访问公共 registry）；运行时无网络。
- 入口只依赖挂载与变量：只读 bundle、`/work` 与 `/tmp` 两个 tmpfs（wirefixture 测试拒绝绑定挂载下的工作树与证据目录）、可写的 `/scratch` 与 `/out`，以及 `CI_SHA`、`CI_TREE`。它检出并核对 commit/tree、核对工具链、离线安装依赖、运行 `GOFLAGS=-p=4 python3 scripts/verify-local.py --race --force` 与外链检查、前后核对源码未变，并写 `result.json`。
- `scripts/host-ci/run.py` 是本机侧的薄封装：打 bundle，经 SSH 传到 `dev-test` 主机上的专用目录（环境文件可选字段 `host_ci.dir`，缺省 `/var/lib/plinth-ci`）。该目录与同一主机（`ssh` 的主机部分相同）上各环境的发布根和受保护路径重叠即拒绝，其他主机上的环境不参与比较；唯一例外是本环境发布根下专用的 `<发布根>/ci`：只允许写项目目录的主机（`dev-test`）用它，发布步骤只管理 `app`、`app.prev-*`、`releases`、`backups`、`production`、`tmp`，不触碰 `ci/`；`<发布根>/ci` 若列为受保护路径仍被拒绝，发布根本身、发布根下其他子目录与同主机其他环境发布根下的 `ci` 均拒绝（离线单测 `test_host_ci.py` 覆盖）。`host_run.py` 在主机上完成：持槽位 `flock`（默认 1 个槽位，`slots` 可选 1–4 并行；槽位 0 沿用 `.lock`，其余 `.lock-<k>`；构建、镜像与结果保留在短时 `.maint.lock` 下串行；每个容器带 `plinth.host-ci.slot` 标签，清理只限本槽位，槽位 0 另清无槽位标签的遗留容器；#5）；资源预检（阈值外再预留其他运行的剩余余量）；镜像复用（`plinth-ci:<hash>`，hash 取自 `Dockerfile.ci`、`entry.sh` 与依赖清单）或构建；一次性容器（`--network none`、4 CPU、10 GiB 无 swap、UID 10001、移除全部 capability、只读根）；创建后核对实际参数，身份不一致时重试一次；结果收集与清理。
- 依赖方向：它只调用 Docker 与 `verify-local.py`，不读 Plinth 栈的数据、镜像或 Compose 项目，只清理带 `plinth.host-ci` 标签的容器、自己的 run/results 目录和精确名称的 `plinth-ci:<hash>` 镜像（保留最新两个）。它不是 GitHub self-hosted runner（不注册、不监听平台事件，fork PR 无法把代码送到这台主机），只由 reviewer 手动触发（`dev_test.md` §2「CI/CD 流程总览」）；它与上文 CI 的自托管 runner 是两回事。
- 资源预检阈值、容器上限和超时可配置（命令行、环境文件 `host_ci` 字段、默认值三级），主机侧必须拒绝削弱门禁的取值（内存阈值须不低于容器上限加 1 GiB）。默认 11 GiB（容器上限 10 GiB 加 1 GiB）的依据与待验证项（10 GiB 能否容纳完整一轮，记录在 #5）见 `dev_test.md` §2。共用测试主机上限过高会引发主机级 OOM、波及同机其他业务进程，因此除开跑前预检外还有运行中 `MemAvailable` 下限保护（默认 2 GiB，跌破即停掉本次容器，状态 `host_memory_low`，退出 70；该保护目前只覆盖门禁模式）。并行槽位默认关闭（1 个），调大须以记录的峰值和主机余量为依据。
- 验证范围：在 `dev-test` 主机上对 `main` 合并结果实跑通过、对注入失败的临时提交实跑被检出（证据在 #97）。离线单测 `scripts/host-ci/test_host_ci.py`（由 `src/__tests__/ci-gate-parity.test.ts` 随 `pnpm test` 运行，#86）覆盖哈希、上下文、环境文件路径检查、判定逻辑，以及用桩 Docker 复现的 OOM（`OOMKilled` 与 cgroup `oom_kill`）、超时（计时器触发 `docker stop`）、预检阈值边界（含对其他运行剩余余量的预留）、swap 近满警告、槽位锁与按槽位的清理、运行中内存下限触发 `host_memory_low`、`memory_peak_bytes`/`mem_available_min_bytes` 的记录和限制值校验；桩不证明真实 cgroup 与 Docker 守护进程行为，真实证据仍是主机实跑。未验证：镜像在其他 runner 上构建或作为平台 container job 运行（非 root 用户的兼容性）。

**门禁一致性检查（#86）。**

- `src/__tests__/ci-gate-parity.test.ts` 检测三处门禁定义（`dev_test.md` §2、`scripts/verify-local.py`、`.github/workflows/ci.yml`）与主机 CI（`scripts/host-ci`）之间的漂移，随 `pnpm test` 在本机、CI 和主机 CI 运行；它只读这些文件（另在 bash 里执行一次入口的版本解析函数），不执行门禁。
- `verify-local.py --list-gates` 以 JSON 输出门禁清单（名称、命令、环境变量），测试据此比对命令参数，只允许已登记的本地专用放宽项（`--incremental false`、`-timeout=30m`、`-o /dev/null`）。
- `ci.yml` 用 `yaml` 库（开发依赖）结构化解析；门禁步骤或作业上的 `if`、`continue-on-error`、`shell`、`env`、`needs`、`strategy` 等字段、锚点别名、非 `-timeout=Nm` 的 `GOFLAGS` 必须被拒绝，引号键或流式写法的额外步骤因归一化而无法绕过。
- 主机 CI 入口的门禁集合来自同一份 `selected_gates(race=True)`，其 `GOFLAGS` 只能是并行度；Node/Go 版本取自 `Dockerfile.go-runtime` 的 `FROM node:`、`FROM golang:` 行并与 `Dockerfile.ci`、`ci.yml` 的 `env` 核对。
- 门禁集合含第 10 项「scripts tests」：发布与门禁脚本的 Python 单测（`scripts/tests`）进入 `verify-local.py`、`ci.yml` 的 `go check` 作业与 `dev_test.md` §2，主机 CI 的两种模式随之运行。依赖 macOS FSEvents 的监视/指纹测试类在非 macOS 上跳过（该部分覆盖只在 macOS 本机体现）；`Dockerfile.ci` 装有 `sqlite3`。
- `scripts/host-ci/run.py --workflows` 是主机 CI 的第二种模式：复用 bundle、`flock`、资源预检和清理，在主机上用固定版本（发布包 sha256 固定）的 nektos/act 与按摘要固定的运行器镜像重放 `.github/workflows/ci.yml` 的 `workflow_dispatch` 事件（#900）；自建 runner 标签 `azure-f16`（#685、#957）与旧提交里的 `ubuntu-latest`、`plinth-azure` 都映射到同一个受限运行器镜像；重放的 `workflow_dispatch` 事件按手动运行构造，不带 `runner` 输入，三个作业落到默认的自建 runner 标签 `azure-f16`，映射到该受限运行器镜像。作业容器限 4 CPU、10 GiB，串行执行。它是本地模拟，不是 GitHub self-hosted runner，不监听平台事件。两种模式结束后由本机 `gh` 登录写 commit status（`host-ci/gates`、`host-ci/workflows`），只写被测 SHA 的状态，不改分支保护。
- 范围限制：act 与官方 runner 的行为差异（调度、令牌、缓存服务、隔离）未验证，不能视为 Actions success；静态解析不证明 GitHub 的实际运行、runner 隔离或网络访问。镜像 hash 随 `pnpm-lock.yaml` 变化（`yaml` 属前端开发依赖），依赖变更后首次运行需要重建一次镜像。

**账号密码登录（#249）。**

- 浏览器使用 `POST /api/auth/login` 登录，以 `DELETE /api/auth/session` 登出；工作区菜单随后跳到 Schema `runtime.frontend.client_routes.login`。登录门和登录页共同读取 `authentication.login.redirect_query`，目标经 `safeRedirectPath` 限为同源相对路径，回跳路径拒绝 ASCII 控制字符、双斜线及反斜线（防止 URL 解析时变成站外地址）。
- 不存在 SSO：`internal/authentication/sso`、`internal/adapters/admincentersso`、HTTP SSO 路由、前端自动回调与 `authentication.sso` 声明均已删除；`/api/auth/sso/*` 不注册，返回 404，不发 Cookie 或重定向。
- 默认角色仅 `user`、`admin`。账号 session 的管理员权限只来自当前 `is_admin` 标志或邮箱 allowlist：构造 Principal 时去掉历史角色中的管理员角色后重新计算，原 `roles_json` 和签名 session 内容不改写。
- Mock 登录与开发鉴权仍受运行配置约束，生产环境禁用 Mock。
- 七个旧 `SSO_*` 变量由服务端 Schema `runtime.configuration.retired_environment` 列出，与有效设置的来源名互斥；`app.LoadConfig` 忽略其值，启动时只发一条包含已设置变量名的 WARN。运行配置与该清单不进入公开 Schema。
- SQLite 历史 `authentication_users.open_id`、ETL 读取和后台外部 ID 展示保留，不迁移用户、任务所有权或已登录 session。
- 状态：源码与离线回归不替代登录、登出、旧路径与双浏览器验收；验收记录见 #249。

**会话请求失败不等于未登录（#104/#62）。**

- `web/src/authentication-gate.tsx` 只在 `GET auth_session` 答复无用户（200 且 `user` 为空）后跳到登录页。
- `useAuth` 对 429、5xx 与网络错误产生 `sessionFailure`（`rate_limited`/`unavailable`），401 仍是未登录。失败期间门显示 Schema 文案 `ui.connectivity.session_rate_limited`/`session_unavailable`（中英），不得跳转、不得清除会话，并按 `Retry-After` 与指数退避自动重试；初始延迟、退避上限与 Retry-After 上限由 Schema `authentication.session_retry` 声明、校验并公开投影，前端不得写死。已读到会话后的重新验证失败保留原数据。
- 管理端概览余额与顶栏共用 `formatBalanceAmount`（Intl 分组，随界面语言）。
- 状态：由 vitest 覆盖。

**日志与错误记录契约（#233）。**

- 两栈（`dev-test`、`prod`）都按本契约运行。`internal/logging` 提供级别解析、对所有属性生效的脱敏 handler、按大小/数量/天数滚动的文件 writer 与「stdout 为主、文件尽力」的 Tee；`cmd/art-ai` 先以 debug 启动，读取运行设置后设定级别并按需打开 `LOG_DIR`。
- `internal/transport/httpapi` 的访问日志中间件位于最外层，为每个请求生成 `req_` 前缀 ID 写入 `X-Request-ID`，并通过 `statusRecorder` 上的 `requestTrace` 收集：身份解析得到的 owner、`writeProblem` 的公开错误码与可变参数内部原因、各领域错误 writer 经 `noteCause` 记下的 error 链。`logging.ErrChain` 在错误文字后追加其未包含的被包装原因（领域错误 `Error()` 只返回 Detail，不追加会让日志缺少触发原因，例如上传大小上限，#274）。
- 错误体只追加 `request_id`；带 Schema 拒绝原因的 400 另有 `user_facing: true`（#288，见 §7「参考图的大小、像素与压缩」）。
- 路由模板 `route` 与 `session_id` 由紧贴 ServeMux 的 `routeTraceMiddleware` 在 mux 匹配后写入 trace（中间件经 `WithContext` 复制请求后，mux 只在副本上设置 `Pattern`，最外层读不到）；`request_trace_test` 经 `Server.Handler()` 全链验证。
- `POST runtime.http.routes.client_errors` 接收前端错误边界与全局错误，受 `client_error_report` 的体积、每分钟条数和文本长度约束；日志行带本次上报请求自己的 `request_id`；上报体里的 `request_id` 是浏览器最近收到的响应 ID，日志记为 `related_request_id`，两者并列（#387，见 §4「浏览器最低版本与错误上报的请求 ID」）。未登录请求（登录页、会话过期后）在 `anonymous_global_per_minute` > 0 时也接受，改用 `anonymous_*` 的更小体积与文本上限、每客户端（`rateLimitClientKey`）与全体两级每分钟限额，`page` 去掉查询串与片段，日志记 `anonymous=true`、不记 owner；为 0 时返回 401（#317，滥用评估见 [自部署安全配置](self-deploy-security.md) §5）。
- 后台路径沿用各模块已注入的同一 logger（Generation 的 Attempt 失败、物化拒绝，Chat 的 Agent 请求与续跑失败等）。运维细节见 `dev_ops.md`。DEBUG 不得改变公开响应合同。
- 所有 ≥ 400 的响应都应带 `request_id`：Chat 兼容错误体（`writeChatError`）附 `request_id`；其他兼容接口（登录、管理后台、兼容资产、画布等各自拼 `{"error":…}` 的 writer）由唯一出口 `writeJSON` 统一补齐，即状态码 ≥ 400 且正文是没有 `request_id` 的 JSON 对象时追加与 `X-Request-ID` 相同的值，已有 `request_id` 的正文与非对象正文不变（#316）。管理后台的审计日志与生成记录 writer 也走 `writeJSON`（#118；自行编码会使 403/401 缺 `request_id`）；`TestEveryAdministrationRouteErrorCarriesTheRequestID` 按 Schema 的 `/api/admin*` 路由全量验证普通用户的 403。
- 前端 `src/lib/problem-reference.ts` 的 `RequestFailure` / `responseRequestId` 从错误体或 `X-Request-ID` 头取 ID；对话发送失败、去背景提交失败、个人 Skill 删除失败的提示后附「错误 ID」（#240）。
- 缩略图私有缓存（#225）：密码登录、Mock 登录与删除当前 session 的登出，在安全上下文（HTTPS、可信代理转发的 HTTPS、localhost/回环 Host）里发 `Clear-Site-Data: "cache"`，其他请求不得发送（浏览器会报错且不执行，#134；前端显式清理本地存储）。可缓存的缩略图响应另带 `Vary: Cookie, Authorization`，登出或换账号后浏览器缓存条目不再匹配而重新鉴权，HTTP 部署同样成立。

**客户端地址与限流（#256）。**

- `Handler()` 在访问日志之内、安全头之外加 `clientAddressMiddleware`，按运行设置 `trusted_proxy_cidrs` 解析客户端：仅当 TCP 对端属于可信代理时从右向左读 `X-Forwarded-For`，取第一个非可信地址（条目带端口时先去掉端口），结果放入请求上下文；`requestPeerAddress` 先读该值，登录失败节流与通用限流共用。
- `apiRateLimitMiddleware` 按 Schema `runtime.http.api_rate_limit`（`path_prefix`、`requests_per_minute`，0 关闭）做每客户端每分钟的进程内固定窗口（`perMinuteLimiter`，与前端错误上报共用；过期窗口每分钟至多清扫一次），超出返回 429 `rate_limited`（文案 `error.rate_limited`）。
- 限流与登录失败节流的客户端键由 `rateLimitClientKey` 生成：IPv4 按单个地址，IPv6 按 /64 前缀。
- BootstrapAdmin 只在管理员不存在时创建；`admin_password_reset=true` 才重置已有管理员（同时吊销其已有会话）；创建或重置都要求满足 `password_minimum_characters`。自部署配置与各缺口的接受理由见 [自部署安全配置](self-deploy-security.md)。

## 15. 自部署结构与内部运维资产（#251/#259）

**自部署路径。**

- 自部署只有一条路径：根目录 `docker-compose.yml` + `.env`（模板 `.env.example`），单服务 `art-ai`，从源码构建 `Dockerfile.go-runtime` 的默认目标 `runtime`。前端构建阶段使用 `node:22-alpine`（与 CI 的 Node 22 一致）；npm 源固定为公共 `registry.npmjs.org`，构建参数不覆盖它（#257）。内部 `docker-compose.go-production.yml` / `go-candidate.yml` 同样只用公共 npm 源，仅接受 `GOPROXY`。
- 构建参数 `GO_SOURCE_COMMIT` 取 `ART_AI_SOURCE_COMMIT`。README 的构建命令是 `ART_AI_SOURCE_COMMIT=$(git rev-parse HEAD) docker compose up -d --build --wait`（`--wait` 等健康检查通过才返回，启动失败直接报错）；只有这样 `/api/version` 的 `version` 才是完整 SHA，否则为 `unknown`。
- Compose 固定 `APP_ENV=production`、`AUTH_MODE=session` 与容器内路径（`/app/data`、`/app/storage`、`/app/web`），其余运行设置经 `env_file: .env` 原样注入。
- `SESSION_SECRET`、`ADMIN_PASSWORD` 用 `${VAR:?}` 插值，缺失时 Compose 拒绝启动；长度与生产约束由 `internal/app/config.go` 的 `Config.Validate` 判定。`ADMIN_PASSWORD` 短于 `password_minimum_characters` 时 `BootstrapAdmin` 返回 `ErrWeakPassword`，`internal/app` 包装成写明变量名与最小字符数的启动错误（#251）。
- 端口绑定取 `ART_AI_BIND_IP`（默认 `127.0.0.1`）与 `ART_AI_PORT`（默认 `13333`），使用 Compose 默认桥接网络，不固定子网或容器 IP。
- 持久化只有两个命名卷 `art-ai-data`（SQLite）与 `art-ai-storage`（CAS）；不挂载任何 legacy 目录。`legacy_generated_images_root` 取 Schema 默认值 `./storage/generated`（容器内 `/app/storage/generated`；CAS 只使用 `blobs/`、`tmp/`，该目录不存在），旧生成图兼容读取因此只返回不存在。
- `PROVIDER_MODE` 默认 `mock`，`AGENT_MODE` 默认 `live`（需要 `LLM_*`，未配置时 Agent 不可用）；零 Provider key 时生成走内置 Mock Adapter，Agent 的 Mock 只供本地测试显式设置、计划淘汰，仍经 `internal/generation` 的 Prepared Input → Execution Grant → Task 正常链路。

**Compose 契约测试。** `internal/app/compose_config_test.go` 锁定：无固定子网/IP；无 legacy 与内网主机引用；必填密钥用 `:?`；`.env.example` 密钥为空值；`.env.example` 与 Compose `environment` 的每个运行变量都是 Product Schema 声明的设置；Compose 插值变量都写进了 `.env.example`。

**镜像目标。**

- `runtime-base` 含 `art-ai`、`art-ai-storage`、`art-ai-retention` 与前端静态资源。
- `runtime-with-migration-tools` 在其上追加历史 Next→Go 迁移命令 `art-ai-etl`（`cmd/art-ai-etl` / `internal/etl`）、`art-ai-recover-assets`（`cmd/recover-existing-assets`）与 `/app/legacy-*` 挂载点。
- 最后一个阶段 `runtime` 等于 `runtime-base`，因此不带 `--target` 的构建得到自部署镜像。
- 内部测试/正式栈必须显式选内部目标：`scripts/release-server-steps.sh` 传 `--target runtime-with-migration-tools`（`scripts/smoke/test-release-rollback.sh` 的 mock docker 断言该参数），`docker-compose.go-production.yml`、`docker-compose.go-candidate.yml` 的 `build.target` 相同；正式栈不构建，沿用测试栈镜像。dev-test 镜像内容与发布、回滚行为以此为准。

**内部运维资产。**

- `docker-compose.go-*.yml`、`scripts/release-*`、`scripts/smoke/`、迁移与切换脚本、`dev_ops.md` 位于原路径；发布按固定路径读取它们，移动须同时改造（未实施）。清单见 [部署入口的内部运维资产](deployment.md#内部运维资产自部署不需要)。`docker-compose.go-formal.yml` 与 `legacy-formal` 不是现行资产（存档 #74）。
- 服务进程内仍链接的 legacy 兼容模块（`legacyassetproxy`、`legacygeneration`、`legacythumbnail`、`legacyinput`）保留到 1.0 之后单独删除（#259）。

**验证范围。** Compose 契约测试、Dockerfile 目标拆分的静态审阅、按 Compose 环境在本机直接运行 `art-ai`（空库启动、管理员登录、Mock 图片与 3D 任务成功并可下载产物、重启后任务与产物仍在、缺失或过短 `SESSION_SECRET` 拒绝启动）。使用隔离测试栈时，若该主机能访问内网，其结果不等于 #260 要求的「无内网访问的全新机器」验收，后者仍由 #260 执行。

**输入资产归属不泄露存在性（#118，Catalog revision `2026-10-30.issue118-audit-action-labels.1`）。**

- `GET /api/assets/{id}` 与 `/api/v1/assets/{id}`（含 `size=preview`、`format=json`）在非属主访问时，`input.Service.OpenAuthorized` 与 `legacyinput.Module.OpenAuthorized` 必须返回与仓储缺失完全相同的 `not_found` 领域错误（不得用 `forbidden` 暴露资产是否存在）；状态码、正文和头（除 `X-Request-ID`/`request_id`）与不存在的 ID 逐字节一致。管理员仍经 `readAll` 访问并写 `access_asset` 审计。`TestForeignInputAssetResponseMatchesMissingAsset` 验证。
- 审计页动作文案：`audit_actions` 含 Schema 里所有会写入的动作（`set_approval_mode`、`set_agent_scope`、`change_own_password`、`admin_read_*`、`admin_trigger_backfill_status`）的中英文标签；前端经 `auditActionLabel` 只读 Schema，未知键才显示原值。`TestEveryDeclaredAuditActionHasLocalizedLabels` 保证 Schema 声明的审计动作都有中英文标签。
- 状态：仅本机验证。

**用户端任务列表只返回本人任务（#154）。**

- `GET /api/v1/tasks` 对所有角色（含持有 `tasks.read.any` 的管理员）固定为 `OwnTasks(调用者)`，不得因管理员权限跨 owner 列出任务；`session_id` 过滤先核验会话归属，非本人会话 404。
- 该列表可只取未结束的任务（#1401）：参数名是可选的 `task_history.api.query.unfinished`，值是 `task_history.values.enabled`，传了就取代 `state`；查询按状态索引取行。页面加载时恢复未结束的任务用它；自定义 Catalog 没有声明时仍翻完全部任务。
- 管理员查看他人任务的入口是管理接口 `/api/admin/generations`，其读取按 Schema 写 `admin_read_generations` 审计。
- 按任务 ID 的详情、事件、资产与格式使用 `taskReadScope`（`tasks.read.any` 持有者可跨 owner，资产下载写 `download_asset` 审计）。旧兼容路由 `/api/tasks` 的列表范围与此一致（#158）。
- `TestNativeTaskListIsOwnTasksOnlyForEveryRole` 验证。

**管理员读他人任务写审计，旧 `/api/tasks` 列表只返回本人（#158，Catalog revision `2026-10-30.issue158-admin-read-task-audit.1`）。**

- 统一审计点是 `auditCrossOwnerTaskRead`（`internal/transport/httpapi/task_read_audit.go`）：持有 `tasks.read.any` 的调用者按任务 ID 成功读到非本人任务后，写一条 Schema `runtime.task_audit.read_other_action`（`admin_read_task`）审计，资源为该任务（`resource_type` 为 `task`），细节字段 `task_id`、`owner_id` 的键名来自 `runtime.task_audit.detail_fields`；`audit_actions` 含其中英标签。
- 覆盖的读路径：`GET /api/v1/tasks/{id}`、`/events`、模型格式 `GET /api/v1/tasks/{id}/formats` 对应读取、旧兼容能力详情 `GET /api/<capability>/{id}`、旧兼容流 `/api/meshy/stream/{type}/{id}`（长连接只在建立时记一次，轮询不重复写）。
- 不写审计：读本人任务、读取失败、普通用户（跨 owner 本就 404）。资产下载与模型包下载仍分别写 `download_asset`、`download_model_archive`，不与本动作重复。归属判定对持有 read-any 的调用者多一次内核读取，普通用户零额外开销。
- 旧兼容路由 `GET /api/tasks`（`legacyTaskHistory`）对所有角色固定为本人范围。依据：前端不使用该路由（`legacy_routes.tasks` 无消费者），`scripts/test-go-candidate-http.sh` 仅以 `search=<任务ID>` 查自己的任务；管理员跨 owner 查看任务的列表入口是 `/api/admin/generations`。
- `TestAdminReadingAnotherUsersTaskWritesAudit`、`TestAdminTaskReadPathsShareHistoryScope`、`TestLegacyTaskHistoryAdminFiltersPagesAndRecentAreDataDriven` 验证。状态：仅本机验证。

**加工工具按风险分层：`process_model` 只留付费改造，0 积分报告独立为 `analyze_model`（#493，Catalog revision `2026-11-23.493.1`）。**

- **拆分口径。** `process_model` 的 `step` 枚举、`execution.capabilities` 与 `processing.steps` 收窄为“会改变模型并计费”的十步（重拓扑、绑骨、动画、UV 展开、精确尺寸、多色打印、模型分件、部件补全、模型拆分、模型合并）；`analyze-printability` 与 `rig-check` 移入新工具 `analyze_model`。两步都是 0 积分、只读、只交付报告，不改变模型。`mesh-segmentation` 留在付费工具：目录里三个已启用供给项分别是 40、55 积分与按量计价的 Bang，不是免费分析。
- **为什么选“不同工具”而不是“同一工具不同授权路径”。** 授权路径本来就按单步预计积分判定（#490），所以继续把 0 积分步骤留在 `process_model` 并不会让它变得需要批准；真正的问题是模型看不到“哪一步花钱”。`effects` 是服务端声明（不进公开 DTO），表达的是“是否提交 Task”：两步分析同样提交真实上游 Task，标成 `READ` 会连带影响 Harness 操作绑定、后台等待与幂等/取消要求。因此分层落在工具边界上：两个工具的步骤枚举不重叠，描述各自写清“只出报告”与“会改模型并计费”。
- **三个入口的边界写进各自描述。** `process_model` 单步付费改造；`analyze_model` 单步 0 积分报告；`convert_model_format` 只做格式转换（平台本地转换 0 积分且立即完成，Meshy Convert / 上传 GLB 转 STL 按 Schema 报价并走批准），几何、拓扑、表面或尺寸变化归 `process_model`，长链中的转换归计划；`plan_model_processing` 是两步及以上的有序链，单步不要建计划、只想要报告用 `analyze_model`。
- **删除跑不通的 `repair-printability`。** 唯一供给项 `meshy/processing/repair-printability` 为 `enabled:false`。已从 `process_model` 与 `plan_model_processing` 的步骤枚举、`execution.capabilities`、`processing.steps` 以及 `frontend.model_processing_capabilities` 移除；Harness 操作保留为不可用项（去掉 `tool_name`/`tool_arguments`），提示文案不变。检查了 `process_model` 其余能力：只有这一个没有已启用供给项（`tripo/geometry/decimate-quad` 同属 remesh 的停用变体，不影响该能力）。
- **不变量测试。** `internal/catalog/model_analysis_split_test.go`：两个工具的 `step` 枚举必须与 `processing.steps` 完全一致；每个声明步骤至少一个已启用 Offering；`process_model` 不再声明报告步骤且 `analyze_model` 的供给项都是 0 积分；任何工具都不得声明 `repair-printability`，面板与 Harness 也不得再列出它。
- **反证（三种都红）。** 把 `repair-printability` 加回 `processing.steps`（capabilities 闭包校验红）、把 `analyze-printability` 混进 `process_model`（新测试“still declares the report step”红）、只把它加回 `step` 枚举（枚举一致性红）。
- **同步范围。** `chat_validation.go` 未改：新工具带 `capability`、走既有 `generation.execute` 校验与 `PAID_TASK` 契约。测试更新 `catalog/meshy_special_test.go`、`catalog/rig_check_test.go`、`catalog/chat_tool_execution_schema_test.go`（生成工具 16→17）、`catalog/chat_agent_scope_schema_test.go`（`analyze_model` 记 3d）、`chat/agent_scope_test.go`；`TestWireCoverageMatrix` 用 `UPDATE_WIRE_COVERAGE=1 go test ./internal/testutil/wirefixture -run Coverage` 重生成（只变 `catalog_sha256`）。
- 验证：`go build ./...` 与 `go test ./internal/...` 全绿；未跑完整 CI。

#### 对话模型 fake 对齐与带 event 行的 SSE 录制（#536）

真实一轮之前补齐对话模型 fake 与官方、网关契约的差距；全部在 fake、录制管线与冒烟脚本里，不改 Adapter、Catalog 与运行时行为。证据口径：能对应 2026-11-23 网关日志的是观察到的，其余按供应商文档构造，在端点表与 `openai/v1/doc.go` 标明，真实一轮之后用样本替换。

- **录制管线（I26）。** `internal/wirecapture/sse.go` 支持具名事件流，规则、完整性判定和 `*.delta` 分片合并见 `docs/architecture/00-overview-notes.md`「`internal/testutil/wirefixture`」一节；草稿推导（`draft.go`）与隐私扫描（`privacyscan`）同步识别 `event:` 行。验证：`internal/testutil/wirefixture/named_sse_test.go`（规范化、回放逐字节一致、分片合并、不同条目不混合、未登记文本拒绝、完整性与字段规则各例）、`internal/wirecapture/runtime_recorder_test.go`（经运行时录制器录下 Responses 流并通过隐私扫描，缺终止事件的流记为跳过）、`internal/app/upstream_capture_test.go`（对 fake 栈：不再有跳过标记）。
- **读图拒绝（I27）。** `openai/v1/image_refusal.go`，Chat 与 `/responses` 共用一套判定（`/responses` 经 `chatView` 读）：qwen 族（`constraints.go` 的 `minImageSide` 32）对 base64 的 PNG/JPEG/GIF 且边长不大于 32 的图返回观察到的 400（`invalid_parameter_error`，`[height:1 or width:1 must be larger than 32]`）；名为 `fake-text-only…` 的模型（`noImageInput`）带图返回「this model does not support image input」（#253 的观察口径）；默认栈模型 deepseek 不受此规则：它在真实网关上是否读图未证实，默认拒绝会让 Plinth 对 fake 栈所有视觉场景剥图重试（#535）；`[[fake:image-refusal:KIND]]`（`dimensions`、`size`、`format`、`count`、`unsupported`）对带图的请求强制该类拒绝，`size`、`format`、`count` 是按供应商风格构造的。验证：`chat_forms_test.go` 先断言原始 400 形状，再把每种拒绝交给 `upstreamhttp.Refusal` 分类，要求落在 `ErrImagesRejected` 或 `ImageInvalidity` 的对应原因上，Chat 与 Responses 各一遍；可见 Plinth 的最小边 64（#535）不会被 fake 的 32 误拒。没有规则的模型、链接与无法解码的图不判。
- **流形态（I29）。** 约束表新增按模型名前缀的查找（`constraintFor`：精确项优先，再按 `deepseek`、`qwen` 前缀，与 Catalog 的 `model_prefixes` 同口径；`deepseek-v4` 等现在也受 deepseek 规则约束）。qwen 族在 `include_usage` 下先发带 `finish_reason` 的块（`usage` 为 null），再发 `choices: []` 带 `usage` 的末块（构造，依据 Model Studio 的 OpenAI 兼容文档）；其余模型保持观察到的「用量在 finish 块」。
- **m9。** `[[fake:dsml]]`（把匹配到的工具调用按 Schema 的 `chat.dsml` 写法写进正文，流式拆成多块，`dsml.Parse` 能读回）、`[[fake:inline-image]]`（`delta.images` / `message.images` 带一张小 PNG）、`[[fake:quota:CODE]]`（429，CODE 取自聊天连接 `error_mapping` 声明的额度码和 `rate_limit_exceeded`，信封是官方 ErrorResponse；测试要求 Schema 里每个额度码都有对应标记）、deepseek 族 `reasoning_effort` 只接受 `low/high/max` 与供应商映射的 `minimal/medium/xhigh/ultra` 和 `none`，其他值 400 `invalid_value`。以上形态都是构造的，没有真实样本。
- **I28（开关，不改适配器）。** `[[fake:strict-reasoning]]` 放在会话的任一消息里，deepseek 族在请求带 tools 时要求**每条** assistant 消息带 `reasoning_content`（官方思考模式文档的宽读法：「带 tools 的请求要在所有后续请求里回传，没调用工具的回合也要」）；默认仍是只查带 `tool_calls` 的那条（窄读法）。哪一种是真实 API 的行为未证实，等真实一轮（同会话先无工具文本回合、再工具回合）决定改 fake 还是改 `openaicompatible` 的回传。
- **对齐报告。** `openai/v1/testdata/alignment-report.{md,json}` 的「端点证据」一节离线重新生成，加入 `POST /responses` 与上面的构造形态；官方运行的步骤与差异仍是 2026-10-29 的那一次，没有新增官方请求。`/responses` 没有官方对齐步骤：对齐脚本只有一个连接与一把 key，gpt-astra 在另一个连接上。
- **冒烟脚本。** `scripts/smoke/smoke-l5-chat-wire.py` 驱动流式文本、同会话工具回合、读图回合和标题各一轮，只经 Plinth 的聊天 API（脚本自己不碰任何上游）。门禁是 `fake-default`：fake 目标默认运行（对 fake 目标给 `--live` 被拒），mixed 或 live 目标需要 `--live` 与 `ART_AI_LIVE_ACK=1` 两个开关，缺一或只设一半退出码 2；`l5_common.execute` 为此新增 `gate` 参数，默认仍是 `live-only`，其他脚本不变。离线单测 `scripts/tests/test_l5_chat_wire.py`（提示词、视觉模型不乱猜、探针图尺寸、回合问题清单、门禁各组合在缺 BASE 之前停下）。条带坏图的 400 需要绕过 Plinth 自己的最小尺寸校验，不是这个脚本的回合，留给真实一轮的只读探测。
- **未验证。** 本次没有任何真实上游调用；上面标构造的每一项（qwen 流形态、size/format/count 拒绝的措辞、DSML 与内联出图的真实分片、429 变体、deepseek effort 取值、I28 口径）都等真实一轮；fake 栈整栈冒烟未跑。
