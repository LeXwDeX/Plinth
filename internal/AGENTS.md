# internal — Go 运行时协作指引

> 本文件只放 Go 子树**独有**的约束；全局事实一律指向真源、不复述（防止副本漂移）。

## 真源指针（改动前必读）

- **Product Schema、Provider 注册与 Agent 路由**：根 `AGENTS.md` 的「真源和分层」，以及 `docs/architecture.md` 的「Provider 任务流程与 UI 对齐」；架构细节见 `docs/go-architecture.md`。
- **内核 / Provider 边界语义（公开父任务 vs 私有子任务）**：`docs/provider-schema-architecture.md`；`generation/` 按 Schema 管理公开 Task/Attempt（含以公开 Offering 形式提供的转换任务），仅 Provider 内部子作业不进入公开流、只以 Opaque 检查点透传；内核不得硬编码 per-format 子任务类别/分支，Provider 专属方法/参数/错误/UI/资源声明归 Schema，代码只跑通用规则或不可约私有编排；import 层有两道门禁，都只查直接 import、不证明语义边界：`internal/generation/kernel_boundary_test.go` 只扫 `generation/` 包目录本层的生产文件，禁止其 import `providers`、`adapters`、`transport`、`app`；`internal/architecture/boundaries_test.go` 遍历整个 `internal/` 的生产文件，按层校验（`schema` 只依赖自身，`catalog` 只依赖自身与 `schema`；`generation`、`chat`、`processing`、`skillrun`、`agents` 不得 import `app`、`transport`、`providers`、`adapters`；`providers` 不得 import `app`、`transport`、`chat`、`processing`、`skillrun`、`agents`）。
- **Go 门禁命令**：唯一真源 `dev_test.md` §2「自动化门禁项」（Go 四条），本文件不复制命令；不得把 pnpm 门禁误套到 Go 代码。
- **部署 / 项目隔离 / ETL 约束**：部署入口 `docs/deployment.md`（按环境名部署，目标在本地 `deploy/local/environments.json`）；另见 `docs/deployment.md`「五阶段发布流程」与「授权与运维边界」及 `dev_ops.md` 的测试环境章节。部署事实以对应 Issue 回执为准（`prod` 晋级回执见 #2）。

## 模块边界（本子树独有）

- `catalog/`：Product Schema 加载、校验与投影（含各路由 schema 测试），是内容与契约的收口点。
- `generation/`：任务生成业务流程，只消费 catalog 声明，不内嵌产品内容。
- `transport/`：HTTP 传输层（handler/路由），不得内嵌业务分支或产品文本。
- `providers/`：上游 Provider 协议接入，参数/校验/路由声明来自 Offering，代码只做协议解析与调用。
- `adapters/`：业务端口的基础设施实现，不全是 Provider 接入：`sqlite`（持久化与任务读取投影）、`catalogrecipes`（声明映射为 SkillRun 执行配方）、`mcphttp`/`mcpagent`/`mcpworkspace`（MCP 传输与读取）、`legacygeneration`/`legacyassetproxy`（历史任务与资产来源读取）。
- `wirecapture/`：上游 HTTP 交换的脱敏、`Validate` 与可选落盘录制（#233）；只依赖标准库，可被正式程序链接，由 `app/` 在装配期包裹连接的 transport，`providers/` 与 `agents/` 不引用它。`testutil/wirefixture` 在其上构建测试侧捕获与回放，不复制规则；`wirecapture/privacyscan` 是独立的第二道隐私扫描。
- `diagbundle/`：`art-ai diagnose` 的诊断包（#234）：只读地汇集运行信息、Catalog 声明的设置名称、失败任务摘要、日志与 #233 录制，自由文本经 `Scrubber` 逐值脱敏、整包按最终字节再过 `wirecapture/privacyscan`，命中即拒绝写文件。不依赖 `app/`，不写库、不改日志与录制目录；设置名单取自 Catalog，不另抄；`cmd/art-ai` 只分发子命令，来源解析在 `app/diagnose.go`。
- 依赖方向（运行时调用流向与代码 import 方向的区别）以根 `AGENTS.md`「真源和分层」表下方一句为准，本文件不复述。

## 大文件符号地图

下列文件超过源码体量上限，按职责列出关键符号，不写行号，按名字搜索定位。函数与类型写名字，方法写 `接收者.方法`。`scripts/tests/test_source_size.py` 核对每个符号仍定义在所列文件里（体量上限与超限白名单也在该测试）；符号改名或移走时，同一改动里更新本节。

### `internal/catalog/chat_validation.go`

- 入口：`validateChat`
- 工具执行与处理：`validateChatProcessing` `validateChatToolExecution` `validateChatToolProcessing`
- 批准策略：`validateApprovalPolicy` `validateApprovalBudget` `validateApprovalPrompt` `validatePendingApprovals`
- Agent 范围与 Skill：`validateToolAgentScope` `validateAgentScope` `validateSystemSkills`
- 附件、画布与选区：`validateChatAttachments` `validateCanvasLayout` `validateSelectionMask` `validateImageMask` `validateImageCrop`
- 三视图：`validateThreeView` `validateThreeViewSubjectTypes` `validateThreeViewMultiview` `validateOfferingMultiviewViews`
- 思考与上下文压缩：`validateChatThinkingProfiles` `validateThinkingEffort` `validateChatResponsesWire` `validateContextCompaction`
- 流事件与文案：`validateThinkingStatus` `validateHeartbeatEvent` `validateStreamWatchdog` `validateModelUsedTexts`
- 参考图与锚点：`validateReferencePurposes` `validateReferenceImageLabels` `validateVisualAnchors` `validateAnchorArgument`
- 会话、选择与偏好：`validateChatSessionGroups` `validateSessionParameters` `validateChatChoice` `validateChatPreferences`
- 评审、自检与工作台账：`validateImageReview` `validateSelfCheck` `validateModelReview` `validateWorkLedger`
- 视觉预算：`validateChatVision` `validateVisionDerivative` `validateVisionCrop`
- Agent 韧性：`validateChatAgentResilience` `validateChatAgentQuotaMute`

### `internal/chat/orchestrator.go`

- 类型与构造：`ProcessTurn` `ToolCommand` `ToolResult` `ToolObservation` `ToolExecutor` `OrchestratorConfig` `Orchestrator` `NewOrchestrator`
- 入队与调度：`Orchestrator.Enqueue` `Orchestrator.Schedule` `Orchestrator.Run` `Orchestrator.dispatch`
- 停止轮次：`Orchestrator.CancelTurn` `Orchestrator.reconcileStoppedTasks` `Orchestrator.finalizeStoppedTurn`
- 同意等待与唤醒：`Orchestrator.suspendForConsent` `Orchestrator.ResumeConsentWait` `Orchestrator.enqueueForWake`
- 轮次主循环：`Orchestrator.Process`
- 会话标题：`Orchestrator.startFirstTurnTitle`
- Agent 请求装配：`Orchestrator.agentRequest` `Orchestrator.followUpRequest`
- 思考状态与事件：`thinkingRound` `Orchestrator.startThinkingRound` `Orchestrator.appendEvent`
- 工具执行：`Orchestrator.executeTools` `Orchestrator.projectToolObservation` `mergeWaiting`
- 工具调用持久化：`Orchestrator.persistToolCallBinding` `Orchestrator.freezeToolCallKeys` `Orchestrator.mergeDurableToolCalls` `Orchestrator.recordToolSummary`
- 流式请求与图片拒收重试：`Orchestrator.streamAgent` `Orchestrator.retryWithoutInvalidPictures` `Orchestrator.withoutPictures`
- 失败收尾与文案：`Orchestrator.fail` `Orchestrator.agentFailureMessage` `Orchestrator.cardFailureNotice` `Orchestrator.withErrorReference`

### `internal/transport/httpapi/server.go`

- 装配与路由：`Config` `Server` `New` `Server.Handler` `Server.routes` `Server.registerLegacyTaskContract` `Shutdown`
- 注入端口：`ChatTurnScheduler` `ProviderWebhookIngestor` `AssetProxy` `InputAssetUploader` `SignedAssetGateway`
- 身份包装：`Server.withIdentity` `Server.withPrincipal` `Server.withLegacyIdentity` `taskReadScope`
- Schema 与 Offering：`Server.productSchema` `Server.skillCatalogSchema` `Server.listOfferings`
- 兼容任务 API：`Server.legacySubmitTask` `Server.legacyMultipartTaskInput` `Server.persistLegacyInlineAssets` `Server.legacyGetTask` `Server.legacyDownloadAsset` `Server.legacyDeleteTask`
- 兼容输入资产 API：`Server.legacyUploadAsset` `Server.legacyGetAsset`
- 上传与输入资产：`Server.uploadAsset` `Server.downloadInputAsset` `Server.openProviderAsset` `uploadSizeProbe`
- 公开任务 API：`Server.submitTask` `Server.listTasks` `Server.getTask` `Server.cancelTask` `Server.listEvents` `Server.downloadAsset`
- 任务投影：`taskResponse` `Server.newTaskResponse` `Server.resourceResponses` `Server.publicFailureOf` `Server.publicEvents`
- 本地化：`requestLocale` `Server.messageIn` `Server.textIn` `Server.localizeSchemaValue`
- 错误响应：`Server.writeDomainError` `Server.writeLegacyDomainError` `writeProblem` `writeJSON`
- 中间件与请求日志：`recoverMiddleware` `requestLogMiddleware` `statusRecorder` `safeLogPath`
