# 上游 Provider 错误码表（#758）

本表逐个 Provider 列出它的错误码与任务失败状态：官方含义、HTTP 状态、失败是否计费、重发是否会产生第二个上游任务，以及平台现在把它归入哪个 `class`、系统是否自动重试（`retryable`）、用户能否一步重试（`user_retryable`，见下文）。

- **依据状态**沿用 fake 登记表（`internal/testutil/fakeupstream/register/register.json`，生成 `docs/fake-register.md`）的三个词：
  - `real`：有已提交的脱敏真实样本，列出登记表条目 ID。
  - `constructed`：有官方文档依据、没有真实样本；官方页面在 2026-11-30 读过。
  - `gap`：官方文档没写，或读不到。这类行不能当作事实使用。
- 「现归类」读自默认 Catalog 的 `application.runtime.provider_connections[].error_mapping` / `status_mapping` 与各 Adapter 源码，核对日期 2026-11-30。表里只写归类结果，映射本身以 Catalog 为准，不在这里复制。
- 「系统重试」是协调器的判断：失败 `retryable` 为真、不是 `ambiguous`，且 Offering 的 `retry.retryable` 列出了这个类别时，在同一个 Task 里排新 Attempt（`internal/generation/coordinator.go`）。
- 「用户一步重试」是 `generation.UserRetryable`（#758）：失败不是 `ambiguous`，并且 `retryable` 为真或属于供应商出错（`rate_limited`、`upstream_unavailable`、`upstream_queue_timeout`、`timed_out`、`transport`）。余额不足、鉴权、权限、内容审核、输入或参数无效都不给一步重试。重试会新建一个 Task，仍走会话的批准方式。`retryable` 为假时，重试卡上写明「可能再次计费」。
- 本表不改变任何重试声明。任务级失败（如 Tripo `1001`）的系统自动重试属于 #758 第 3 块，要等计费证据，不在本表范围内。

## 共同兜底：未映射的 HTTP 状态（`internal/providers/httpjson/client.go` 的 `classifyHTTP`）

Provider 的 `error_mapping` 与专属分类都没命中时，HTTP 层按下面的兜底规则归类。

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
  - **Jimeng `InvalidEndpoint.ClosedEndpoint`**：官方错误码页写的是 HTTP 400、接入点已关闭或暂不可用，建议稍后重试或联系管理员。它不在 `upstream_code_map` 里，所以落到兜底的 `invalid_input`，任务卡因此显示「任务输入无效」。应归供应商侧，见 #750。
  - **Meshy 400 中的审核拦截**：官方 errors 页说部分审核拦截也返回 400。这部分没有单独的 code 可以映射，今天归 `invalid_input`。归类是否该改，状态为 `gap`。

## Tripo（API v3）

官方页面（2026-11-30 读）：[error-handling](https://developers.tripo3d.ai/en/docs/error-handling)、[task-query](https://developers.tripo3d.ai/en/docs/task-query)、[task-lifecycle](https://developers.tripo3d.ai/en/docs/task-lifecycle)、[billing](https://developers.tripo3d.ai/en/docs/billing)。

- 计费：billing 页写明失败与取消的任务不计费；创建任务时冻结积分，失败后释放。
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
| `1000`、`1001` | 请求 | 服务端未知或致命错误，安全时稍后重试 | 500 | `upstream_unavailable` | 是 | 是 | `constructed` |
| `failed` + `error_code 1001` | 任务 | task-query 只说 `error_code` 是可选的失败原因码，没有列取值；同一数字在任务级可能是别的含义 | 200（轮询） | `upstream_unavailable`（状态规则不带 class，`error_code` 经 `upstream_code_map` 细化） | **否** | **是**（#758） | 见下 |
| `failed` + `error_code 1004` | 任务 | 同上 | 200（轮询） | `invalid_input` | 否 | 否 | `real`（`tripo-v3/retarget-shape`） |
| `banned`、`expired` | 任务 | lifecycle 页：对外报为 `failed` | 200（轮询） | 按 `failed` | 否 | 按 `error_code` | `constructed`（`tripo-v3/task-cancelled-unknown`） |
| `cancelled` | 任务 | 已取消 | 200（轮询） | `rejected` | 否 | 否 | `constructed`（`tripo-v3/task-cancelled-unknown`） |
| `unknown` | 任务 | 不是终态，继续轮询；超过 `max_duration_seconds` 后按结果不明结束 | 200（轮询） | `ambiguous` 失败 | 否 | 否 | `constructed`（`tripo-v3/task-cancelled-unknown`） |

**任务级 `failed` / `1001` 一行（AC-1）**：

- **计费结论**：
  - 官方 billing 页写明失败任务不计费，但没有按任务级 `error_code` 区分。这一条按 `constructed` 记，2026-11-30 读。
  - 真实观测有两次：
    - 2026-10-29 智能分割的图片输入以 `failed`/`1001` 结束，没有计费。有已提交样本，见 `tripo-v3/smartsegment`（`real`）。
    - 2026-11-25 编辑多视图以 `failed`/`1001` 结束，余额没有变化。只有日志，见 `tripo-v3/edit-multiview-failed`（`constructed`）。
  - 2026-11-30 R-704e 的文生模型任务以 `failed`/`1001`「Internal processing error」结束，这一次**没有对账核实**是否扣费，见 `tripo-v3/text-to-model-failed-1001`（`constructed`）。
  - 小结：官方说法与两次观测都指向「不计费」，但 R-704e 本身没有核实，所以系统自动重试仍等第 3 块的计费证据。
- **重发**：重发会创建第二个上游任务，Tripo 没有幂等键。
- **现状**：
  - Catalog 的 `task_error_code_map` 把 `1000`、`1001` 声明为 `retryable: true`，但 Adapter 对公开任务只取类别，可重试性仍按状态规则，所以是否。这是故意的：系统不自动重提任务级失败（`internal/providers/tripo/adapter.go` 的 `failed` 分支）。
  - 格式转换子作业的 `1001` 走它自己的重提路径（`conversion.go`），不在 #758 范围内，状态为 `gap`。
- **#758 之后**：用户可一步重试，沿用批准方式，重试卡写明可能再次计费。fake 的 task-failed 场景复现这一形态，系统只创建一个上游任务（`TestTripoTaskFailedWith1001IsNotResentBySystem`）。

## Meshy（OpenAPI v1 / v2）

官方页面（2026-11-30 读）：[errors](https://docs.meshy.ai/en/api/errors)、[task-lifecycle](https://docs.meshy.ai/en/api/task-lifecycle)、[pricing](https://docs.meshy.ai/en/api/pricing)。

- 计费：errors 页写明失败任务由 Meshy 退回积分；task-lifecycle 页写明失败任务自动退款。
- 幂等：没有幂等键。自己的请求超时时不要另建任务，首个任务可能仍在跑，先查是否已存在。

| 码 / 状态 | 层级 | 官方含义 | HTTP | 现归类 | retryable | 用户一步重试 | 依据 |
|---|---|---|---|---|---|---|---|
| 400 | 请求 | 请求无效，部分审核拦截也返回 400 | 400 | `invalid_input`（兜底） | 否 | 否 | `real`（`meshy-openapi-v1/errors-400-401-404`、`meshy-openapi-v2/errors`）。审核拦截部分为 `gap` |
| 401 | 请求 | Key 无效 | 401 | `authentication`（兜底） | 否 | 否 | `real`（同上） |
| 402 | 请求 | 积分不足；正文含 `credit limit` 时为 Key 额度 | 402 | `insufficient_balance`；`credential_quota` | 否 | 否 | `constructed`（`meshy-openapi-v1/fault-scenarios`） |
| 403 | 请求 | IP、套餐、审核或账号封禁 | 403 | `upstream_denied` | 否 | 否 | `constructed` |
| 404 | 请求 | 不存在 | 404 | `rejected`（兜底） | 否 | 否 | `gap`（登记表没有引用样本，按通用 HTTP 语义归类，待补依据） |
| 409 | 请求 | 状态不允许，例如删除运行中的任务 | 409 | `rejected`（兜底） | 否 | 否 | `constructed`（`meshy-openapi-v1/delete-running-409`） |
| 422 | 请求 | 输入无法处理 | 422 | `invalid_input`（兜底） | 否 | 否 | `constructed` |
| 429 | 请求 | 限流，按 `Retry-After` 等待 | 429 | `rate_limited` | 是 | 是 | `constructed`（`meshy-openapi-v1/rate-limit`） |
| 5xx | 请求 | Meshy 侧错误，退避重试 | 5xx | `upstream_unavailable` | 是 | 是 | `constructed` |
| `FAILED` + `task_error.type invalid_input` | 任务 | 先改输入 | 200（轮询） | `invalid_input` | 否 | 否 | `real`（`meshy-openapi-v1/rigging-failed-oversize`） |
| `FAILED` + `timeout` | 任务 | 新建任务并退避 | 200（轮询） | `timed_out` | 是 | 是 | `constructed`（`meshy-openapi-v1/poll-failed-other-kinds`） |
| `FAILED` + `service_unavailable`、`server_error` | 任务 | 新建任务并退避 | 200（轮询） | `upstream_unavailable` | 是 | 是 | `constructed`（同上） |
| `FAILED` + `moderation_blocked` | 任务 | 审核拦截，先改输入 | 200（轮询） | 按 `type invalid_input` 归 `invalid_input` | 否 | 否 | `constructed` |
| `FAILED` + `queue_timeout`、`moderation_unavailable` | 任务 | 重新创建；`queue_timeout` 退回已收积分 | 200（轮询） | 无单独映射，按 `type` 归类 | 按 `type` | 按 `type` | `gap`（没有样本，也没有单独映射） |
| 平台排队超过 `queue_timeout_seconds` | 平台 | — | — | `upstream_queue_timeout` | 否 | 是（#758） | `constructed` |

**说明**：

- Meshy 的任务级 `server_error` 今天在一部分 Offering 上会被系统自动重试：默认 Catalog 的 39 个 Meshy Offering 里，22 个的 `retry` 列出了 `upstream_unavailable`，`max_attempts` 为 2；其余 17 个 `max_attempts` 为 1。这有官方依据：失败退款，并建议新建任务重试。
- 这次没有改动这一行为。`IdempotentSubmission` 为假的 Offering（如多图）重发会产生第二个上游任务。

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
| 429 / 5xx | 请求 | 退避，遵守 `Retry-After` | 429 / 5xx | `rate_limited` / `upstream_unavailable` | 是 | 是 | `constructed` |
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
| 500、503 | 稍后重试，503 按 `Retry-After` | 5xx | `upstream_unavailable` | 是 | 是 | `constructed` |

### 平台本地输入拒绝（#801）

请求编码前由平台自己判定，不是上游错误码；按 Offering 声明的上限执行，不放宽上限，也不静默缩图。图同步适配器（`schemaimages`，OpenAI、Gemini、Jimeng 共用）在 `ValidateInput`（建 Task 前）和 `Start`（冻结输入）两处做同一检查，只读资产记录的字节数与图片文件头，不向上游发请求。

| 情况 | 依据的声明 | 现归类 | retryable | 用户一步重试 | 文案 |
|---|---|---|---|---|---|
| 参考图字节数超过参数 `max_bytes` | 参数 `max_bytes` | `invalid_input` | 否 | 否 | `runtime.generation_messages.input_image_too_large`（提示压缩或缩图） |
| 参考图像素超过 `alpha_flatten.max_pixels`（铺底适用时：没有命中 `keep_when`，且不是 JPEG） | 参数 `alpha_flatten` | `invalid_input` | 否 | 否 | `runtime.generation_messages.input_image_pixels`（写明实际尺寸、上限与建议缩图尺寸） |

修复前，这两种情况在 multipart 管道里失败，`httpjson` 把它读成 `transport`（「读取本地上传文件失败，尚未向上游提交」，界面显示「无法连接上游服务」，可重试）。其他在管道里才发现的本地错误（例如图片无法解码）仍按 `transport` 归类，尚未处理。

## Gemini（图像生成）

官方页面（2026-11-30 读，ai.google.dev 已跳转到 aistudio.google.com）：[api-errors](https://aistudio.google.com/docs/api-errors)、[troubleshooting](https://aistudio.google.com/docs/troubleshooting)、[billing](https://aistudio.google.com/docs/billing)、[generate-content](https://aistudio.google.com/api-reference/generate-content)。

- 计费：billing 页写明 4xx/5xx 不计费；prompt 被拦不计费；以 `finishReason: SAFETY` 结束时计输入 token。`IMAGE_SAFETY`、`NO_IMAGE` 等的计费没读到，状态为 `gap`。
- 幂等：没写，状态为 `gap`。

| 码 / 状态 | 官方含义 | HTTP | 现归类 | retryable | 用户一步重试 | 依据 |
|---|---|---|---|---|---|---|
| `invalid_request`、`parameter_unknown` | 请求无效，不要重试 | 400 | `invalid_input`（兜底） | 否 | 否 | `invalid_text_request` 为 `real`（`gemini-images-v1/errors`）；其余两个码为 `constructed`（官方文档，没有样本） |
| `failed_precondition` | 例如未开通计费 | 400 | `rejected` | 否 | 否 | `constructed` |
| `out_of_range` | 参数越界 | 400 | `invalid_input` | 否 | 否 | `constructed` |
| 401 | 鉴权 | 401 | `authentication` | 否 | 否 | `real`（同上） |
| `payment_required` | 余额耗尽，不要重试 | 402 | `insufficient_balance` | 否 | 否 | `constructed` |
| `permission_denied` | 无权限 | 403 | `upstream_denied` | 否 | 否 | `constructed`（`gemini-images-v1/fault-scenarios`） |
| `quota_exceeded` | 日配额，等重置 | 429 | `credential_quota` | 否 | 否 | `constructed` |
| 其他 429 | 退避重试 | 429 | `rate_limited` | 是 | 是 | `constructed` |
| 500、503、504 | 退避重试；504 先调 deadline | 5xx | `upstream_unavailable` / `timed_out` | 是 | 是 | `constructed` |
| `finishReason` `SAFETY`、`IMAGE_SAFETY`、`PROHIBITED_CONTENT` 等 | 内容安全 | 200 | `content_rejected` | 否 | 否 | `constructed` |
| `NO_IMAGE`、`MALFORMED_RESPONSE` | 期望出图但没出 | 200 | `upstream_unavailable` | 是 | 是 | `constructed`（计费为 `gap`） |

## Jimeng（火山方舟 Seedream）

官方页面（2026-11-30 读）：[错误码](https://docs.volcengine.com/docs/82379/1299023)、[图片生成 API](https://docs.volcengine.com/docs/82379/1541523)、[价格](https://docs.volcengine.com/docs/82379/1544106)。

- 计费：价格页写明因审核等原因未成功输出的图片不计费。超时、断连的计费没写，状态为 `gap`。
- 幂等：没写，状态为 `gap`。

| 码 | 官方含义 | HTTP | 现归类 | retryable | 用户一步重试 | 依据 |
|---|---|---|---|---|---|---|
| `MissingParameter` 等参数错误 | 参数缺失或无效 | 400 | `invalid_input`（兜底） | 否 | 否 | `real`（`jimeng-api-v3/errors`） |
| `InvalidEndpoint.ClosedEndpoint` | 接入点关闭或暂不可用，稍后重试或联系管理员 | 400 | **`invalid_input`（兜底，误判）** | 否 | 否 | `constructed`；归类修正见 #750 |
| `InvalidEndpointOrModel.NotFound`、`InvalidEndpointOrModel.ModelIDAccessDisabled`、`ModelNotOpen`、`UnsupportedModel` | 模型或接入点不存在或无权访问 | 404 / 403 | `upstream_denied` | 否 | 否 | `constructed`（`jimeng-api-v3/documented-codes`） |
| `SensitiveContentDetected` 及输入、输出各子码、风险检测码 | 内容安全 | 400 | `content_rejected` | 否 | 否 | `constructed`（同上） |
| `ContentSecurityDetectionError` | 审核服务出错 | — | `upstream_unavailable` | 是 | 是 | `constructed`（同上） |
| `RequestBurstTooFast` | 突发保护，缓慢爬升流量 | 429 | `rate_limited` | 是 | 是 | `constructed` |
| `ServerOverloaded`、`RateLimitExceeded.*`、`ModelAccount*LimitExceeded` | 限流或过载 | 429 | `rate_limited`（兜底） | 是 | 是 | `constructed` |
| `QuotaExceeded`、`SetLimitExceeded`、`AccountQuotaExceeded` | 额度用尽 | 429 | `credential_quota`（`AccountQuotaExceeded` 走兜底 `rate_limited`） | 否（兜底为是） | 否（兜底为是） | `constructed`；`AccountQuotaExceeded` 未映射，状态为 `gap` |
| `AccountOverdueError`、`OperationDenied.ServiceOverdue` | 欠费 | 403 | `insufficient_balance` | 否 | 否 | `constructed` |

## 抠图服务与对话网关

- **抠图服务**（自建，`matting.v1`）：
  - 没有外部官方文档。
  - 请求级 429、500、超时走兜底；正文含「显存不足」时归 `upstream_unavailable`。
  - 批次 `FAILED`、`REJECTED` 见 `matting-api-v1/batches-failure-states`（`constructed`）。
  - Offering 的 `retry.max_attempts` 为 1，系统不自动重试；不计费。
- **对话网关**（OpenAI 兼容）：
  - 余额、配额码按 Catalog 映射，见 `openai-v1/*` 各条。
  - 对话失败不是公开 Task，不走本表的一步重试。

## 剩余缺口

- Tripo 任务级 `error_code` 的取值表官方没有公开；R-704e 这一次是否扣费没有对账。这一项决定 #758 第 3 块能否做。
- OpenAI Images、Gemini（`IMAGE_SAFETY`、`NO_IMAGE`）、Jimeng（超时、断连）的失败计费与幂等，官方没写。
- Hyper3D 子作业 `Failed` 无法区分输入与供应商侧原因。
- Meshy 400 中的审核拦截、`queue_timeout` 与 `moderation_unavailable` 没有单独映射。
- Jimeng `InvalidEndpoint.ClosedEndpoint`、`AccountQuotaExceeded` 未映射（#750）。
