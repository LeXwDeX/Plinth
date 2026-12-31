# 上游 Provider 错误码表（#758）

本表逐个 Provider 列出它的错误码与任务失败状态：官方含义、HTTP 状态、失败是否计费、重发是否会产生第二个上游任务，以及平台现在把它归入哪个 `class`、系统是否自动重试（`retryable`）、用户能否一步重试（`user_retryable`，见下文）。

- **依据状态**沿用 fake 登记表（`internal/testutil/fakeupstream/register/register.json`，生成 `docs/fake-register.md`）的三个词：
  - `real`：有已提交的脱敏真实样本，列出登记表条目 ID。
  - `constructed`：有官方文档依据、没有真实样本；官方页面在 2026-11-30 读过。
  - `gap`：官方文档没写，或读不到。这类行不能当作事实使用。
- 「现归类」读自默认 Catalog 的 `application.runtime.provider_connections[].error_mapping` / `status_mapping` 与各 Adapter 源码，核对日期 2026-11-30，2026-12-02 按源码复核订正（见下一节），2026-12-23（#1211、#1212、#1213、#1357）重新核对归类、重试类别、源码行号与 Catalog 的 Offering 计数。表里只写归类结果，映射本身以 Catalog 为准，不在这里复制。
- 表中 `retryable` 一列是失败对象上的 `Failure.Retryable`，不等于系统一定会自动重试；系统是否重试还要看创建请求规则与 Offering 的 `retry` 声明，见下一节。
- Tripo 任务级 `1000`、`1001` 另有一份系统重提次数（#1215），默认为 0、不自动重提；打开后是 `Failure.Retryable` 为假时系统也会重试的唯一情形，见下一节。

## 平台现状：创建请求、系统自动重试与用户一步重试（2026-12-23 按源码核对）

### 创建请求上的 408 与 5xx 一律是「结果不明」

- 创建请求（`submitting` 为真）收到 408 或任一 5xx 时，HTTP 客户端在 Provider 的 `error_mapping` 和专属分类之前就把失败定为 `submission_unknown`：`ambiguous` 为真、`retryable` 为假，不自动重试，也不给用户一步重试，无论 Catalog 对该状态或码怎么声明（`internal/providers/httpjson/client.go:424-453`；测试 `internal/providers/schemaimages/fake_error_mapping_test.go:127-131` 断言 OpenAI、Gemini、即梦的 fake 5xx 都得 `submission_unknown`）。
- 唯一例外：连接声明 `retry_submit_server_error`（目前只有 Hyper3D，`internal/catalog/default_catalog.json:1461`），并且响应是 503 且带 `Retry-After` 时，归 `upstream_unavailable`、`retryable` 为真，可重发创建（`client.go:430-441`）。Hyper3D 的 500、502、504、不带 `Retry-After` 的 503 与 408 仍是 `submission_unknown`。
- OpenAI、Gemini、即梦三家图片 Provider 经同一个 Adapter 只发创建请求（`internal/providers/schemaimages/adapter.go:76,84`，`submitting` 为真），所以它们的 408 与 5xx 总是 `submission_unknown`。Tripo、Meshy、Hyper3D 的 5xx 归 `upstream_unavailable` 可重试只对非创建请求（轮询、上传等）成立。

- **保留理由**：重发会重复出图、重复计费。
  - 5xx 与 408 不能证明上游没有受理：网关可能在上游受理并计费之后才报错。
  - Tripo、Meshy、Hyper3D 没有幂等键，OpenAI、Gemini、即梦的官方页没有写幂等键（见文末「未知项」），重发就是第二个上游任务。
  - Tripo 官方写明响应丢失时任务可能已创建，确认结果前不要重提；Meshy 官方要求先查任务是否已存在，再决定是否重建。
  - 自建抠图服务不计费，但同样没有幂等键的依据，按重发会多出一个批次、多占一次队列与显存处理，规则相同（#1213）。
- **能证明没有发出的创建请求可以重发（#1212）**：从未取得连接的失败（拒绝连接、DNS 失败、TLS 握手失败）归 `transport`、`retryable` 为真、不含糊（`client.go:386-398`）。请求已送达、上游答重定向、第二跳连不上时，创建可能已被受理，按结果不明处理。读响应失败、超时与断连也一律是结果不明。

### 系统自动重试与用户一步重试是两个判断

- **系统自动重试**：协调器要求 `failure.Retryable` 为真，且 Offering 的 `retry` 允许该类别与序号（`internal/generation/system_retry.go` 的 `systemRetry`）。Start 阶段明确的 429 先排队，不计入 `max_attempts`（`coordinator.go:829-833`）。
- **用户一步重试**：`generation.UserRetryable`（`internal/generation/failure_category.go:96-101`）：失败不是 `ambiguous`，并且 `Retryable` 为真或属于供应商出错（`VendorFailure`：`rate_limited`、`upstream_unavailable`、`upstream_queue_timeout`、`timed_out`、`transport`，`failure_category.go:77-87`）。余额不足、鉴权、权限、内容审核、输入或参数无效都不给一步重试。
  - `internal/taskretry/retry.go:142-146` 以 `UserRetryable` 放行重试，不再要求 `Retryable`。重试会新建一个 Task，仍走会话的批准方式。
  - 公开失败投影同时带 `retryable` 与 `user_retryable`（`internal/transport/httpapi/server.go:3527-3537,3744-3751`）；`user_retryable` 为真而 `retryable` 为假时，重试卡写明「可能再次计费」（文案 `ui.workspace.tasks.retry_vendor_note`）。
  - 三视图卡片的单张重试用同一判断（`internal/skillrun/runtime.go`、`internal/threeview/service.go`），可能已计费时投影 `retry_may_charge_again`，卡片写同一句提示（#1212）。
- **Agent 失败报告**只带 `Failure.Retryable`（`internal/chat/generationtool/result.go:256` 调 `ClassifyFailure(class, Retryable, Ambiguous)`），报告里没有 `user_retryable`。

### 各 Offering 声明的自动重试类别（#1212、#1213、#1357）

只列已确认未受理或不计费的失败；测试 `internal/catalog/retry_classes_1212_test.go` 锁定整张表。

| Adapter | `max_attempts` | `retry.retryable` | 依据 |
|---|---|---|---|
| OpenAI、Gemini、即梦、百炼（8 个） | 2 | `rate_limited`、`transport` | 明确拒绝，或没有取得连接 |
| Meshy（14 个） | 2 | `rate_limited`、`upstream_unavailable`、`timed_out`、`transport` | errors 页（v2，2026-12-23 读）：`FAILED` 任务退回积分，`timeout` 单独写明退款并要求重新创建（2026-12-24 复读）。自报已扣费的失败不重试（#1357）；`timeout` 只在任务自报 `consumed_credits` 为 0 时重试（#1360） |
| Meshy（8 个：4 个 nano-banana 图像、remesh、retexture、rigging、animation） | 2 | `rate_limited`、`upstream_unavailable`、`transport` | 同上，但超时后的退款没有对过账，`timed_out` 不列入，由用户一步重试（#1357） |
| Meshy（17 个 Creative Lab） | 1 | 无 | 不重试 |
| Tripo（25 个） | 5 | `rate_limited`、`upstream_unavailable`、`timed_out`、`transport` | `timed_out` 只可能来自文件上传：创建的 408、504 是结果不明，轮询的只重排轮询。billing 页（2026-12-23 读）只在创建任务时冻结积分，上传不创建任务；上传是否收费该页没有单独写 |
| Hyper3D（6 个） | 2 | `rate_limited`、`upstream_unavailable`、`transport` | 503 带 `Retry-After`，或没有取得连接 |
| 抠图服务（1 个） | 4 | `transport` | 没有取得连接，服务里没有批次；429 走排队 |

### 声明与行为的核对结论

- **Tripo `task_error_code_map["1000"/"1001"].retryable: true` 与 `failed_task_retry`**（`default_catalog.json:1316-1326`，#1215）：前者说哪些码是瞬时失败，后者说重提几次、等多久，公开任务与格式转换子作业读同一份声明。
  - 公开任务：状态词在 `statuses`（只有 `failed`）、码可重试、任务没有自报正的 `credits_consumed` 时，系统可在同一个 Task 内新建 Attempt 重提，最多 `max_retries` 次。**默认为 0，即关闭**：失败后只有一个上游任务，`Failure.Retryable` 为假，交回用户一步重试，卡片写明可能再次计费。关闭是因为这类失败是否扣费没有确认；确认不扣费后把 `max_retries` 改为 1 即重新打开。
  - 格式转换子作业：同一个 Attempt 内重提，最多 `private_max_retries`（5）次；自报已扣费的失败另限 `private_max_charged_retries`（1）次，任务成功后的转换为 0 次（#1329）。退避两者相同，1 秒起翻倍、封顶 32 秒。
  - 两个次数各自设为 0 即关闭；没有 `failed_task_retry` 的自定义 Catalog 保持旧行为（公开任务 0 次、子作业 5 次）；次数随 Offering 冻结进任务，改声明只影响之后提交的公开任务。
- **Tripo `upstream_code_map["1000"/"1001"].retryable: true`**（`default_catalog.json:1327-1334`）在任务创建上永远到不了：创建请求的 500 先在 `client.go:424` 变成 `submission_unknown`；这条声明只在轮询、上传等非创建调用上生效。
- **Tripo 408/504**（#1212 对齐）：HTTP 层归 `timed_out`、可重试（`adapter.go:673-674`），25 个 Offering 现已列出该类别，上传超时由系统重传，付费创建仍只发一次。
- **Tripo `banned`、`expired`**（#1212 保持现状）：状态规则只有 `phase: failed`，没有 class，归 `rejected`、不可重试；带 `error_code` `1000`/`1001` 时按任务级码表归类。官方没有单独写这两种状态的计费，所以不放开。
- **Meshy `timed_out`**（#1357）：4 个 nano-banana 图像 Offering 与 remesh、retexture、rigging、animation 不列出，与 v1.9.17 相同；#1212 曾加上，因没有对过账收回。这 8 个超时失败后只有一个上游任务，用户可一步重试。升级前提交的任务按各自冻结的声明执行。
- **Gemini `no_image`、`malformed_response`**（`default_catalog.json:976-981`）与**即梦 `ContentSecurityDetectionError`**（`default_catalog.json:1076-1078`）（#1212 改归类）：类别仍是 `upstream_unavailable`，`retryable` 由真改为假。前两者是否计费官方没写；即梦价格页只说因审核等原因未输出的图片不计费，没有点名审核服务自身出错。系统不自动重试，用户可一步重试，重试卡写明可能再次计费（此前因 `retryable` 为真而没有写）。
- **即梦 `InvalidEndpoint.ClosedEndpoint`**（已在 #750 修正，此条留作记录）：此前不在 Catalog 映射里，落兜底 `invalid_input`，任务卡显示「任务输入无效」；现在 `upstream_code_map` 归 `upstream_unavailable`、`retryable` 为假：系统不自动重提，用户可一步重试（见下文即梦一节）。

## 共同兜底：未映射的 HTTP 状态（`internal/providers/httpjson/client.go` 的 `classifyHTTP`）

Provider 的 `error_mapping` 与专属分类都没命中时，HTTP 层按下面的兜底规则归类（`client.go:491-519`）。创建请求上的 408 与 5xx 不走这张表，先被定为 `submission_unknown`（见上一节）；表中 408、504、5xx 三行只对非创建请求成立。

| HTTP | 兜底 class | retryable | 用户一步重试 |
|---|---|---|---|
| 400、422 | `invalid_input` | 否 | 否 |
| 401、403 | `authentication` | 否 | 否 |
| 408、504 | `timed_out` | 是 | 是 |
| 429 | `rate_limited` | 是 | 是 |
| 5xx | `upstream_unavailable` | 是 | 是 |
| 其他 | `rejected` | 否 | 否 |

### 核对结论：400 默认归 `invalid_input`

这条兜底**对大多数 Provider 成立，不需要改**，但少数 400 会被误判，要在 Catalog 的 `upstream_code_map` 里逐码修正，不改兜底规则。

- **成立**：以下官方文档都把 400 说成请求本身有问题（2026-11-30 读）：
  - OpenAI：请求无效。`image_generation_user_error` 要先改 prompt 或输入图再重试。
  - Gemini：`invalid_request`、`parameter_unknown`。
  - Tripo：`1003` 请求体格式错，`1004` 参数无效，`2002`、`2003`、`2004`。
  - Meshy：请求无效。
  - Hyper3D：`INVALID_REQUEST`。
  - Jimeng（方舟）：`MissingParameter` 等参数类错误。
- **不成立，已有映射修正**：
  - Gemini `failed_precondition`（例如未开通计费）归 `rejected`。
  - Tripo `2008`（内容违规）、`2015`（版本弃用）、`2018`（模型过于复杂）按 `upstream_code_map` 分别归 `rejected` 或 `invalid_input`。
  - OpenAI、Gemini 的审核拦截码归 `content_rejected`。
- **不成立，尚未修正**：
  - **Jimeng `InvalidEndpoint.ClosedEndpoint`**：官方错误码页写的是 HTTP 400、接入点已关闭或暂不可用，建议稍后重试或联系管理员。#750 之前它不在 `upstream_code_map` 里，落到兜底的 `invalid_input`，任务卡显示「任务输入无效」；现在归 `upstream_unavailable`、`retryable` 为假（供应商侧，文案是该类别的「不是你的输入问题」；官方没写是否计费与可否重试，所以不自动重提）。
  - **Meshy 400 中的审核拦截**：官方 errors 页说部分审核拦截也返回 400。这部分没有单独的 code 可以映射，今天归 `invalid_input`。归类是否该改，状态为 `gap`。

## Tripo（API v3）

官方页面（2026-11-30 读）：[error-handling](https://developers.tripo3d.ai/en/docs/error-handling)、[task-query](https://developers.tripo3d.ai/en/docs/task-query)、[task-lifecycle](https://developers.tripo3d.ai/en/docs/task-lifecycle)、[billing](https://developers.tripo3d.ai/en/docs/billing)。

- 计费：billing 页写明失败与取消的任务不计费；创建任务时冻结积分，失败后释放。上游取消且没有自报扣费的任务据此记 `Failure.NotCharged`；Meshy 只在 `consumed_credits` 为 0 时记（#1398）。
- 幂等：没有幂等键。error-handling 页提醒，响应丢失时任务也可能已创建，结果未知前不要重提。

| 码 / 状态 | 层级 | 官方含义 | HTTP | 现归类 | retryable | 用户一步重试 | 依据 |
|---|---|---|---|---|---|---|---|
| `2` | 请求 | 缺少或无效的鉴权 | 401 | `authentication` | 否 | 否 | `real`（`tripo-v3/auth-401`） |
| `1002`、`1005` | 请求 | 鉴权失败 | 401 | `authentication` | 否 | 否 | `constructed` |
| `1003` | 请求 | 请求体格式错 | 400 | `invalid_input` | 否 | 否 | `constructed`（`tripo-v3/fault-scenarios`） |
| `1004` | 请求 | 参数无效 | 400 | `invalid_input` | 否 | 否 | `real`（`tripo-v3/create-400-1004`） |
| `2002`、`2003`、`2004`、`2009`、`2013`、`2015`～`2017` | 请求 | 任务类型不支持、空文件、文件类型不支持等 | 400 | `invalid_input` | 否 | 否 | `constructed`（`tripo-v3/files-refusals`、`tripo-v3/fault-scenarios`） |
| `2008` | 请求 | 内容违规 | 400 | `rejected` | 否 | 否 | `constructed` |
| `2018` | 请求 | 模型过于复杂 | 400 | `rejected` | 否 | 否 | `constructed` |
| `2010` | 请求 | 积分不足 | 403 | `insufficient_balance` | 否 | 否 | `constructed` |
| `2001` | 请求 | 任务不存在 | 404 | `rejected` | 否 | 否 | `real`（`tripo-v3/task-404`） |
| `1007` | 请求 | 请求限流 | 429 | `rate_limited` | 是 | 是 | `constructed`（`tripo-v3/rate-limit-concurrency`） |
| `2000` | 请求 | 并发超限，按 `Retry-After` 或等同类任务结束 | 429 | `rate_limited` | 是 | 是 | `constructed`（`tripo-v3/rate-limit-concurrency`） |
| `1000`、`1001` | 请求 | 服务端未知或致命错误，安全时稍后重试 | 500 | 创建请求：`submission_unknown`（ambiguous，`client.go:424`）；非创建请求（轮询、上传）：`upstream_unavailable` | 创建：否；非创建：是 | 创建：否；非创建：是 | `constructed` |
| `failed` + `error_code 1001` | 任务 | task-query 只说 `error_code` 是可选的失败原因码，没有列取值；同一数字在任务级可能是别的含义 | 200（轮询） | `upstream_unavailable`（状态规则不带 class，`error_code` 经 `task_error_code_map` 细化，`adapter.go:850`、`1005-1014`） | **否**；系统默认不重提（`failed_task_retry.max_retries` 为 0，#1215） | **是**（#758） | 见下 |
| `failed` + `error_code 1004` | 任务 | 同上 | 200（轮询） | `rejected`（`1004` 不在 `task_error_code_map`，落 `failed` 分支默认值，`adapter.go:852`；测试 `task_error_code_test.go:58-62` 断言未登记的任务级码为 `rejected`） | 否 | 否 | `real`（`tripo-v3/retarget-shape`） |
| `banned`、`expired` | 任务 | lifecycle 页：对外报为 `failed` | 200（轮询） | 按 `failed` | 否 | 按 `error_code` | `constructed`（`tripo-v3/task-cancelled-unknown`） |
| `cancelled` | 任务 | 已取消 | 200（轮询） | `rejected` | 否 | 否 | `constructed`（`tripo-v3/task-cancelled-unknown`） |
| `unknown` | 任务 | 不是终态，继续轮询；超过 `max_duration_seconds` 后按结果不明结束 | 200（轮询） | `ambiguous` 失败 | 否 | 否 | `constructed`（`tripo-v3/task-cancelled-unknown`） |

**任务级失败自报已扣费（#1329）**：终态 `failed`（含 `banned`、`expired`）且 `credits_consumed` 为正数时记 `Failure.Charged`。`null`、0、缺失或不可读的值不算；排队与运行中的值是报价，也不算。没有真实观测，fake 用 `task-failed-charged` 与 `convert-task-failed-charged` 构造。

**任务级 `failed` / `1001` 一行（AC-1）**：

- **计费结论**：
  - 官方 billing 页写明失败任务不计费，但没有按任务级 `error_code` 区分。这一条按 `constructed` 记，2026-11-30 读。
  - 真实观测有两次：
    - 2026-10-29 智能分割的图片输入以 `failed`/`1001` 结束，没有计费。有已提交样本，见 `tripo-v3/smartsegment`（`real`）。
    - 2026-11-25 编辑多视图以 `failed`/`1001` 结束，余额没有变化。只有日志，见 `tripo-v3/edit-multiview-failed`（`constructed`）。
  - 2026-11-30 R-704e 的文生模型任务以 `failed`/`1001`「Internal processing error」结束，这一次**没有对账核实**是否扣费，见 `tripo-v3/text-to-model-failed-1001`（`constructed`）。
  - 小结：官方说法与两次观测都指向「不计费」，但 R-704e 本身没有核实，按码的计费状态**没有证实**。用户在 Tripo 面板找不到对应的扣费记录，无法确认，因此 #1215 的自动重提默认关闭；确认这类失败不扣费后再打开。
- **重发**：重发会创建第二个上游任务，Tripo 没有幂等键。
- **现状（#1215）**：
  - 默认不自动重提，失败后只创建一个上游任务（`TestTripoTaskFailedWith1001IsNotResentBySystem`）；机制保留，次数改为 1 后在同一个 Task 内重提一次，不新增批准、不重复计预算。声明、条件与转换子作业的次数见上文「声明与行为的核对结论」。
  - 每个 Attempt 保留自己的上游任务 ID 与 `submission_key`（`generation_attempts`），失败证据里带任务自报的 `credits_consumed`（没有该字段时不写），重试日志 `generation attempt failed, retry scheduled` 带同样的上游任务 ID，供对账。
  - `1000` 没有真实观测，按请求级含义与 `1001` 同样处理。
- **失败之后**：用户可一步重试（#758），沿用批准方式，重试卡写明可能再次计费。打开重提后，第二次仍失败，或重提因连不上、限流没有被受理时也一样（`finalAfterResend`）。fake 的 `task-failed` 场景每次都失败、`task-failed-once` 场景第二次成功（`internal/generation/failed_job_retry_1215_test.go`，测试里把次数设为 1）。

## Meshy（OpenAPI v1 / v2）

官方页面（2026-11-30 读）：[errors](https://docs.meshy.ai/en/api/errors)、[task-lifecycle](https://docs.meshy.ai/en/api/task-lifecycle)、[pricing](https://docs.meshy.ai/en/api/pricing)。

- 计费：errors 页写明失败任务由 Meshy 退回积分；task-lifecycle 页写明失败任务自动退款。
- 幂等：没有幂等键。自己的请求超时时不要另建任务，首个任务可能仍在跑，先查是否已存在。

| 码 / 状态 | 层级 | 官方含义 | HTTP | 现归类 | retryable | 用户一步重试 | 依据 |
|---|---|---|---|---|---|---|---|
| 400 | 请求 | 请求无效，部分审核拦截也返回 400 | 400 | `invalid_input`（兜底） | 否 | 否 | `real`（`meshy-openapi-v1/errors-400-401-404`、`meshy-openapi-v2/errors`）。审核拦截部分为 `gap` |
| 401 | 请求 | Key 无效 | 401 | `authentication`（兜底） | 否 | 否 | `real`（同上） |
| 402 | 请求 | 积分不足；正文含 `credit limit` 时为 Key 额度 | 402 | `insufficient_balance`；`credential_quota` | 否 | 否 | `constructed`（`meshy-openapi-v1/fault-scenarios`） |
| `plan_upgrade_required` | 请求 | 套餐不包含该请求（type 为 `permission_denied`），充值无效 | 402、403 | `plan_upgrade_required` | 否 | 否（换模型） | `constructed`（`meshy-openapi-v2/plan-upgrade-402`，#1194） |
| 403 | 请求 | IP、套餐、审核或账号封禁 | 403 | `upstream_denied` | 否 | 否 | `constructed` |
| 404 | 请求 | 不存在（未知任务） | 404 | `rejected`（兜底） | 否 | 否 | `real`（`meshy-openapi-v1/errors-400-401-404`，含未知任务 404） |
| 409 | 请求 | 状态不允许，例如删除运行中的任务 | 409 | `rejected`（兜底） | 否 | 否 | `constructed`（`meshy-openapi-v1/delete-running-409`） |
| 422 | 请求 | 输入无法处理 | 422 | `invalid_input`（兜底） | 否 | 否 | `constructed` |
| 429 | 请求 | 限流，按 `Retry-After` 等待 | 429 | `rate_limited` | 是 | 是 | `constructed`（`meshy-openapi-v1/rate-limit`） |
| 5xx | 请求 | Meshy 侧错误，退避重试 | 5xx | 创建请求：`submission_unknown`（ambiguous，`client.go:424`）；非创建请求：`upstream_unavailable` | 创建：否；非创建：是 | 创建：否；非创建：是 | `constructed` |
| `FAILED` + `task_error.type invalid_input` | 任务 | 先改输入 | 200（轮询） | `invalid_input` | 否 | 否 | `real`（`meshy-openapi-v1/rigging-failed-oversize`） |
| `FAILED` + `timeout` | 任务 | 新建任务并退避 | 200（轮询） | `timed_out` | 自报 0 积分：是；没有自报：否 | 是 | `constructed`（`meshy-openapi-v1/poll-failed-other-kinds`、`task-timeout-unreported`） |
| `FAILED` + `service_unavailable`、`server_error` | 任务 | 新建任务并退避 | 200（轮询） | `upstream_unavailable` | 是 | 是 | `constructed`（同上） |
| `FAILED` + `moderation_blocked` | 任务 | 审核拦截，先改输入 | 200（轮询） | 按 `type invalid_input` 归 `invalid_input` | 否 | 否 | `constructed` |
| `FAILED` + `queue_timeout`、`moderation_unavailable` | 任务 | 重新创建；`queue_timeout` 退回已收积分 | 200（轮询） | 无单独映射，按 `type` 归类 | 按 `type` | 按 `type` | `gap`（没有样本，也没有单独映射） |
| 平台排队超过 `queue_timeout_seconds` | 平台 | — | — | `upstream_queue_timeout` | 否 | 是（#758） | `constructed` |

**说明**：

- Meshy 的任务级 `server_error`、`timeout` 在一部分 Offering 上会被系统自动重试一次：默认 Catalog 的 39 个 Meshy Offering 里，22 个的 `retry` 列出了 `upstream_unavailable`，其中 14 个另列 `timed_out`，`max_attempts` 为 2；其余 17 个 `max_attempts` 为 1。这有官方依据：失败退款，并建议新建任务重试。
- **超时又没说明是否扣费（#1360）**：官方通则是退款，但没有对过账，单个任务以它自报的 `consumed_credits` 为准。`FAILED` + `timeout` 且该值为 0，算没有扣费，按上一条执行；缺失、`null` 或不可读时记 `Failure.ChargeUnconfirmed`：任何 Offering 都不自动重提，Agent 与外部 MCP 的同类步骤等人批准，用户可一步重试，卡片写明可能再次计费。标价为零的步骤不算。没有真实观测，fake 用 `task-timeout-unreported` 构造。
- **任务级失败自报已扣费（#1357，规则同 Tripo 的 #1329）**：`FAILED` 且 `consumed_credits` 为正数时记 `Failure.Charged`，系统不自动重试，由用户决定。[tasks 页](https://docs.meshy.ai/api/v2/tasks)（2026-12-23 读）写明该字段是退款后的实扣积分，失败任务为 0，读不到时为 `null`，所以正数与通则相反、以它为准。`null`、0、缺失或不可读的值不算（`timeout` 见上条）；`PENDING`、`IN_PROGRESS` 里的值是报价，`CANCELED` 不会被系统重试，都不标记。没有真实观测，fake 用 `task-failed-charged` 构造。
- `IdempotentSubmission` 为假的 Offering（如多图）重发会产生第二个上游任务。

## Hyper3D（Rodin）

官方页面（2026-11-30 读）：[errors](https://docs.hyper3d.ai/en/api-specification/errors)、[rodin-gen2-5](https://docs.hyper3d.ai/en/api-specification/rodin-gen2-5)、[help：生成失败是否扣积分](https://hyper3d.ai/help/articles/are-credits-deducted-when-a-generation-fails)。

- 计费：docs 站没写。help 文章写明，提交成功、轮询发现失败时积分退回；请求直接失败时不扣。
- 幂等：没有。

| 码 / 状态 | 层级 | 官方含义 | HTTP | 现归类 | retryable | 用户一步重试 | 依据 |
|---|---|---|---|---|---|---|---|
| `INVALID_REQUEST`、`IMAGE_LABEL_LENGTH_TOO_LONG`、`API_OBJECT_NOT_FOUND_ON_IMAGE` | 请求 | 请求无效，确定性拒绝，不要重试 | 201 + `error` | `invalid_input` | 否 | 否 | `real`（`hyper3d-api-v2/rodin-errors`）；其余为 `constructed` |
| `API_NO_ACTIVE_SUBSCRIPTION`、`API_SUBSCRIPTION_PLAN_TOO_LOW`、`API_INSUFFICIENT_FUNDS` | 请求 | 订阅或余额问题 | 201 + `error` | `insufficient_balance` | 否 | 否 | `constructed`（`hyper3d-api-v2/submit-error-codes`） |
| `API_PARALLELISM_LIMIT_REACHED` | 请求 | 并行上限，等任务结束后重试 | 201 + `error` | `rate_limited` | 是 | 是 | `constructed`（`hyper3d-api-v2/rate-limit-faults`） |
| `IMAGE_CONTENT_VIOLATION` | 请求 | 图片内容违规 | 201 + `error` | `rejected` | 否 | 否 | `constructed` |
| `NO_SUCH_TASK`、`ASSET_NOT_AVAILABLE` | 请求 | 任务或资产不存在 | 201 + `error` | `rejected` | 否 | 否 | `constructed`（`hyper3d-api-v2/no-such-task`） |
| `PERMISSION_DENIED` | 请求 | 无权限 | 201 + `error` | `upstream_denied` | 否 | 否 | `constructed` |
| `API_UNKNOWN` | 请求 | 服务端意外错误 | 201 + `error` | `upstream_unavailable` | 否（映射未声明可重试） | 是（#758） | `constructed` |
| 429 | 请求 | 退避，遵守 `Retry-After` | 429 | `rate_limited` | 是 | 是 | `constructed` |
| 503 + `Retry-After`（创建请求） | 请求 | 退避，遵守 `Retry-After` | 503 | `upstream_unavailable`（连接声明 `retry_submit_server_error`，`default_catalog.json:1461`、`client.go:430`） | 是 | 是 | `constructed` |
| 其他 5xx 与 408（创建请求） | 请求 | 5xx：退避，遵守 `Retry-After`；408：官方未写 | 5xx / 408 | `submission_unknown`（ambiguous，`client.go:424`） | 否 | 否 | `constructed` |
| 5xx（非创建请求，如轮询） | 请求 | 退避，遵守 `Retry-After` | 5xx | `upstream_unavailable` | 是 | 是 | `constructed` |
| 子作业 `Failed` | 任务 | 停止轮询 | 200（轮询） | `rejected`（Adapter 默认值，状态规则不带 class） | 否 | **否** | `real`（`hyper3d-api-v2/texture-failed-tiny-model`，原因是输入无效） |

**说明**：子作业 `Failed` 一律归 `rejected`，所以不给一步重试。按 help 文章失败会退款，但失败原因可能是输入（上面的 `real` 样本就是），也可能在供应商侧，官方状态接口不区分。是否把它改成供应商侧，状态为 `gap`，要有真实的供应商侧失败样本后再定。

## OpenAI Images

官方页面（2026-11-30 读）：[error-codes](https://developers.openai.com/api/docs/guides/error-codes)、[rate-limits](https://developers.openai.com/api/docs/guides/rate-limits)、[image-generation](https://developers.openai.com/api/docs/guides/image-generation)。

- 计费：三页都没写失败是否计费，状态为 `gap`。rate-limits 页写明失败请求也计入每分钟限额。
- 幂等：三页都没提 Idempotency-Key，状态为 `gap`。生成是同步请求，没有上游任务 ID。

| 码 / 状态 | 官方含义 | HTTP | 现归类 | retryable | 用户一步重试 | 依据 |
|---|---|---|---|---|---|---|
| 400（含 `empty_string`、`image_generation_user_error`） | 请求无效，改 prompt 或输入图后再试 | 400 | `invalid_input`（兜底） | 否 | 否 | 400 `empty_string` 为 `real`（`openai-images-v1/generations-errors`）；`image_generation_user_error` 为 `constructed`（官方错误页，没有样本） |
| `moderation_blocked`、`content_policy_violation` | 审核拦截 | 400 | `content_rejected` | 否 | 否 | `constructed`（`openai-images-v1/fault-scenarios`） |
| 401 | 鉴权、Key、组织或 IP 问题 | 401 | `authentication` | 否 | 否 | `real`（同上） |
| 402 | — | 402 | `insufficient_balance` | 否 | 否 | `gap`（官方 error-codes 指南没有 402） |
| 403 | 地区不支持 | 403 | `upstream_denied` | 否 | 否 | `constructed` |
| 429 限流、`slow_down` | 按 `Retry-After` 或指数退避 | 429 | `rate_limited` | 是 | 是 | `constructed` |
| 429 配额或余额（`insufficient_quota`、`credit_balance_exhausted` 等） | 重试无用 | 429 | `insufficient_balance` / `credential_quota` | 否 | 否 | `constructed` |
| 500、503 | 500 稍后重试；503 模型过载，按 `Retry-After` 等待后重试（error-codes 页，2026-12-02 读）；408、502、504 官方未写 | 5xx | `submission_unknown`（ambiguous，`client.go:424`；测试 `fake_error_mapping_test.go:127-131`） | 否 | 否 | `constructed` |

### 平台本地输入拒绝（#801）

请求编码前由平台自己判定，不是上游错误码；按 Offering 声明的上限执行，不放宽上限，也不静默缩图。图同步适配器（`schemaimages`，OpenAI、Gemini、Jimeng 共用）在 `ValidateInput`（建 Task 前）和 `Start`（冻结输入）两处做同一检查，Meshy 的文生图、图生图 Offering 同样如此；只读资产记录的字节数与图片文件头，不向上游发请求。

| 情况 | 依据的声明 | 现归类 | retryable | 用户一步重试 | 文案 |
|---|---|---|---|---|---|
| 参考图字节数超过参数 `max_bytes` | 参数 `max_bytes` | `invalid_input` | 否 | 否 | `runtime.generation_messages.input_image_too_large`（提示压缩或缩图） |
| 参考图像素超过 `alpha_flatten.max_pixels`（铺底适用时：没有命中 `keep_when`，且不是 JPEG） | 参数 `alpha_flatten` | `invalid_input` | 否 | 否 | `runtime.generation_messages.input_image_pixels`（写明实际尺寸、上限与建议缩图尺寸；这是平台本地的解码内存保护上限，不是上游官方限制，文案说「平台处理图片的上限」，#812） |
| 透明参考图铺底后，PNG 与 JPEG（参数接受时）都超过 `max_bytes`（#1485；只在请求编码时才知道，Task 已建，未向上游提交） | 参数 `alpha_flatten`、`max_bytes` | `invalid_input` | 否 | 否 | `runtime.generation_messages.input_image_flattened_too_large`（写明第几张图与缩小宽高） |

修复前，这两种情况在 multipart 管道里失败，`httpjson` 把它读成 `transport`（「读取本地上传文件失败，尚未向上游提交」，界面显示「无法连接上游服务」，可重试）。其他在管道里才发现的本地错误（例如图片无法解码）仍按 `transport` 归类，尚未处理。

## Gemini（图像生成）

官方页面（2026-11-30 读，ai.google.dev 已跳转到 aistudio.google.com）：[api-errors](https://aistudio.google.com/docs/api-errors)、[troubleshooting](https://aistudio.google.com/docs/troubleshooting)、[billing](https://aistudio.google.com/docs/billing)、[generate-content](https://aistudio.google.com/api-reference/generate-content)。

- 样本与夹具：下表里 `gemini-images-v1/*` 是 OpenAI 兼容 `chat/completions` 出图格式的 fake 夹具与真实样本；自 #1124 起 Catalog 没有 Offering 使用这个格式（Gemini 3 Pro Image 已移除），它只作格式契约夹具保留。当前 Gemini 出图（Nano Banana 3）走原生 `generateContent`，其错误由 `gemini-generate-content-v1beta` 的 fake 与登记表覆盖。
- 计费：billing 页写明 4xx/5xx 不计费；prompt 被拦不计费；以 `finishReason: SAFETY` 结束时计输入 token。`IMAGE_SAFETY`、`NO_IMAGE` 等的计费没读到，状态为 `gap`。
- 幂等：没写，状态为 `gap`。

| 码 / 状态 | 官方含义 | HTTP | 现归类 | retryable | 用户一步重试 | 依据 |
|---|---|---|---|---|---|---|
| `invalid_request`、`parameter_unknown` | 请求无效，不要重试 | 400 | `invalid_input`（兜底） | 否 | 否 | `invalid_text_request` 为 `real`（`gemini-images-v1/errors`）；其余两个码为 `constructed`（官方文档，没有样本） |
| `failed_precondition` | 例如未开通计费 | 400 | `rejected` | 否 | 否 | `constructed` |
| `out_of_range` | 参数越界，改参数后再试（api-errors 页，2026-12-02 读） | 416 | `invalid_input`（按 code 映射，`default_catalog.json:934`） | 否 | 否 | `constructed` |
| 401 | 鉴权 | 401 | `authentication` | 否 | 否 | `real`（同上） |
| `payment_required` | 余额耗尽，不要重试 | 402 | `insufficient_balance` | 否 | 否 | `constructed` |
| `permission_denied` | 无权限 | 403 | `upstream_denied` | 否 | 否 | `constructed`（`gemini-images-v1/fault-scenarios`） |
| `quota_exceeded` | 日配额，等重置 | 429 | `credential_quota` | 否 | 否 | `constructed` |
| 其他 429 | 退避重试 | 429 | `rate_limited` | 是 | 是 | `constructed` |
| 500、503、504 | 500 重试；503 指数退避重试；504 调整 deadline 后重试（api-errors 页，2026-12-02 读）；408 官方未写重试建议 | 5xx | `submission_unknown`（ambiguous，`client.go:424`；测试 `fake_error_mapping_test.go:127-131`） | 否 | 否 | `constructed` |
| `finishReason` `SAFETY`、`IMAGE_SAFETY`、`PROHIBITED_CONTENT` 等 | 内容安全 | 200 | `content_rejected` | 否 | 否 | `constructed` |
| `NO_IMAGE`、`MALFORMED_RESPONSE` | 期望出图但没出 | 200 | `upstream_unavailable`（`default_catalog.json:976-981`） | 否（#1212） | 是 | `constructed`（计费为 `gap`） |

## Jimeng（火山方舟 Seedream）

官方页面（2026-11-30 读）：[错误码](https://docs.volcengine.com/docs/82379/1299023)、[图片生成 API](https://docs.volcengine.com/docs/82379/1541523)、[价格](https://docs.volcengine.com/docs/82379/1544106)。

- 计费：价格页写明因审核等原因未成功输出的图片不计费。超时、断连的计费没写，状态为 `gap`。
- 幂等：没写，状态为 `gap`。

| 码 | 官方含义 | HTTP | 现归类 | retryable | 用户一步重试 | 依据 |
|---|---|---|---|---|---|---|
| `MissingParameter` 等参数错误 | 参数缺失或无效 | 400 | `invalid_input`（兜底） | 否 | 否 | `real`（`jimeng-api-v3/errors`） |
| `InvalidEndpoint.ClosedEndpoint` | 接入点关闭或暂不可用，稍后重试或联系管理员 | 400 | `upstream_unavailable`（#750 起；此前落兜底 `invalid_input`，误判） | 否 | 是（供应商侧失败） | `real`（`jimeng-api-v3/closed-endpoint`） |
| `InvalidEndpointOrModel.NotFound`、`InvalidEndpointOrModel.ModelIDAccessDisabled`、`ModelNotOpen`、`UnsupportedModel` | 模型或接入点不存在或无权访问 | 404 / 403 | `upstream_denied` | 否 | 否 | `constructed`（`jimeng-api-v3/documented-codes`） |
| `SensitiveContentDetected` 及输入、输出各子码、风险检测码 | 内容安全 | 400 | `content_rejected` | 否 | 否 | `constructed`（同上） |
| `ContentSecurityDetectionError` | 审核服务出错 | — | `upstream_unavailable`（`default_catalog.json:1076-1078`） | 否（#1212） | 是 | `constructed`（同上） |
| `InternalServiceError`、`ModelLoading`、`ServiceConnectionRefused`、`NoAvailableService` | 服务内部错误、模型加载中、服务暂不可用，稍后重试（错误码页，2026-12-02 读） | 500 / 503 | `submission_unknown`（ambiguous，创建请求上的 5xx，`client.go:424`；测试 `fake_error_mapping_test.go:127-131`） | 否 | 否 | `constructed` |
| `RequestBurstTooFast` | 突发保护，缓慢爬升流量 | 429 | `rate_limited` | 是 | 是 | `constructed` |
| `ServerOverloaded`、`RateLimitExceeded.*`、`ModelAccount*LimitExceeded` | 限流或过载 | 429 | `rate_limited`（兜底） | 是 | 是 | `constructed` |
| `QuotaExceeded`、`SetLimitExceeded`、`AccountQuotaExceeded` | 额度用尽 | 429 | `credential_quota`（`AccountQuotaExceeded` 走兜底 `rate_limited`） | 否（兜底为是） | 否（兜底为是） | `constructed`；`AccountQuotaExceeded` 未映射，状态为 `gap` |
| `AccountOverdueError`、`OperationDenied.ServiceOverdue` | 欠费 | 403 | `insufficient_balance` | 否 | 否 | `constructed` |

## 阿里云百炼（Qwen-Image 3.5）

官方页面（2026-12-31 读）：[错误码](https://help.aliyun.com/zh/model-studio/error-code)（页面 2026-12-29 更新）、[图像生成与编辑 API](https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference)。除 `InvalidParameter` 的参数互斥拒绝有一次经模型网关的真实样本（`param` 为 null，登记表 `bailian-compatible-mode-v1/exclusive-options-refusal`）外，全部为 `constructed`，登记表 `bailian-compatible-mode-v1/*`。

- 计费、幂等：超时、断连后是否计费，以及有没有幂等键，官方没写，状态为 `gap`。
- 错误码有两种写法（如 `DataInspectionFailed` 与 `data_inspection_failed`），官方页列出的都映射。

| 码 | 官方含义 | HTTP | 现归类 | retryable |
|---|---|---|---|---|
| `InvalidApiKey`、`invalid_api_key` | key 无效 | 401 | `authentication` | 否 |
| `Arrearage`、`PrepaidBillOverdue`、`PostpaidBillOverdue` | 账户欠费或账单逾期 | 400 / 429 | `insufficient_balance` | 否 |
| `DataInspectionFailed`、`data_inspection_failed`、`IPInfringementSuspect` | 内容安全、疑似侵权 | 400 | `content_rejected` | 否 |
| `AllocationQuota.FreeTierOnly`、`BudgetLimitExceeded` | 免费额度用完且只用免费额度、达到预算上限 | 403 / 429 | `credential_quota` | 否 |
| `ModelNotFound`、`model_not_found`、其他 403 与 404 | 模型不存在、未开通或无权访问 | 403 / 404 | `upstream_denied` | 否 |
| `CommodityNotPurchased` | 未开通服务 | 429 | `upstream_denied`（先于 429 区间匹配） | 否 |
| `Throttling.*`、`LimitRequests`、`limit_requests` 等限流码 | 请求或并发超限 | 429 | `rate_limited` | 是 |
| `insufficient_quota`、`Throttling.AllocationQuota` | 含义混杂：多为每分钟 Token 限流，也可能是免费额度用尽 | 429 | 默认 `rate_limited`；消息写明免费额度用尽时为 `credential_quota`，写明账户欠费时为 `insufficient_balance` | 限流时是 |
| `InternalError`、`ServiceUnavailable` 等 | 服务内部错误 | 5xx | `submission_unknown`（创建请求上的 5xx，不重发） | 否 |

`insufficient_quota` 不像 OpenAI 连接那样归余额不足：官方把它列为限流码，按余额处理会误导用户去充值。

## 抠图服务与对话网关

- **抠图服务**（自建，`matting.v1`）：
  - 没有外部官方文档。
  - 请求级 429 走兜底 `rate_limited`；创建请求上的 5xx 与 408 按上文规则为 `submission_unknown`（ambiguous）；正文含「显存不足」时归 `upstream_unavailable`。
  - 批次 `FAILED`、`REJECTED` 见 `matting-api-v1/batches-failure-states`（`constructed`）。
  - 不计费。没有取得连接的创建由系统在同一个 Task 里重发，至多 4 次，退避 1、2、4 秒（#1213）；其余失败不自动重试。用尽后仍是 `transport`，用户可一步重试。
  - 「显存不足」不自动重试：批次已结束，重发不会重复，但同样的图与分辨率大概率再次失败，还会再占一次显存；用户可一步重试。
  - 服务源码不在本仓库，重复提交是否去重没有核实，按不去重处理（登记表 `matting-api-v1/create-repeat`）。
- **对话网关**（OpenAI 兼容）：
  - 余额、配额码按 Catalog 映射，见 `openai-v1/*` 各条。
  - 对话失败不是公开 Task，不走本表的一步重试。

## 剩余缺口

- Tripo 任务级 `error_code` 的取值表官方没有公开；R-704e 这一次是否扣费没有对账。按码的计费状态**没有证实**，#1215 的自动重提因此默认关闭；确认这类失败不扣费后才打开。
- OpenAI Images、Gemini（`IMAGE_SAFETY`、`NO_IMAGE`）、Jimeng 与百炼（超时、断连）的失败计费与幂等，官方没写。
- Hyper3D 子作业 `Failed` 无法区分输入与供应商侧原因。
- Meshy 400 中的审核拦截、`queue_timeout` 与 `moderation_unavailable` 没有单独映射。
- Jimeng `AccountQuotaExceeded` 未映射。

### 未知项：失败是否计费、有无幂等键

| Provider | 失败是否计费 | 幂等键 |
|---|---|---|
| OpenAI Images | 官方未写（error-codes 页 2026-12-02 读，未提） | 官方未写 |
| Gemini | 4xx/5xx 不计费（billing 页）；`IMAGE_SAFETY`、`NO_IMAGE` 官方未写；经网关后是否一致未核实 | 官方未写 |
| 即梦（方舟） | 审核等原因未输出的图片不计费（价格页）；超时、断连与 5xx 官方未写（错误码页 2026-12-02 读，未提） | 官方未写 |
| Tripo | failed、cancelled 不计费（billing 页），不分任务级 `error_code`；R-704e 文生 `1001` 未对账；转换子作业 `1000`/`1001` 自动重提的计费未按码核实 | 没有；响应丢失时任务可能已创建 |
| Meshy | failed 任务退回积分（errors、task-lifecycle 页），不分 `task_error.type`；自报已扣费的失败、没有自报的超时不自动重提（#1357、#1360）；其余自动重提后新任务的扣费未核实 | 没有；请求超时先查任务是否已存在 |
| Hyper3D | help 文章：提交成功后失败退回积分，请求直接失败不扣；docs 站未写 | 没有 |
| 抠图服务 | 不计费（自建，`estimated_credits` 为 0） | 无官方文档 |

创建请求上的 408 与 5xx 一律 ambiguous（见「平台现状」）正是因为上表多数 Provider 既没有幂等键、也没写失败计费：重发可能产生第二个上游任务或第二次扣费。只有能证明未受理的路径才放开：503 带 `Retry-After`（连接声明时）与没有取得连接的创建。
