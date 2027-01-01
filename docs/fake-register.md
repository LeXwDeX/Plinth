# Fake 验证登记表

> 本文件由 `internal/testutil/fakeupstream/register/register.json` 生成，不要手改。改登记数据后重新生成：
>
> `UPDATE_FAKE_REGISTER=1 go test ./internal/testutil/fakeupstream/register -run Markdown`

每条记录一个 fake 行为（Provider / API / 端点 + 行为类别）以及它的依据：

- `real`：fake 的该行为与仓库内已提交的脱敏真实样本一致；列出样本文件、真实调用日期（样本 meta 的 `captured_at_utc`）、`app_revision` 与 `catalog_revision`（meta 未记录时写 `unknown`）。
- `constructed`：没有真实样本，按所列官方文档或未入库的观测构造，写明核对日期与没有真实样本的原因。`constructed` 不等于已对齐。
- `gap`：已知缺口或差异，写明计划与 Issue。

登记表与 wire coverage 矩阵（`internal/testutil/wirefixture/testdata/wire-coverage.generated.json`）并存：矩阵按端点记 Offering 有无真实样本，单元的证据由共享端点的 Offering 共用；样本请求体在 Provider 声明的模型字段（`model`、Meshy 的 `ai_model` 等）里写了模型时，Offering 行只取请求了自身模型的样本（#575），但单元本身仍列出这些 Offering 并显示全部样本的最高证据。登记表按行为与模型记录，并在「按行为纠正 wire coverage」一节列出单元因共享端点显示为 real、而该 Offering 自己的行为没有真实样本的条目。矩阵的生成规则不因登记表改变。

测试（`internal/testutil/fakeupstream/register`）保证：每个 fake 版本的每个端点至少一条记录；`real` 条目引用的样本存在、能被 wirefixture 读取、日期与来源同样本 meta 一致，并且样本里确有该端点的交换；`constructed` 条目有依据与核对日期；`gap` 条目有计划与 Issue；本文件与数据一致。

## 汇总

| Provider / API | real | constructed | gap | 合计 | 最近一次真实调用 |
|---|---|---|---|---|---|
| `tripo/v3` | 27 | 42 | 2 | 71 | 2026-11-25 |
| `openai/v1` | 5 | 17 | 0 | 22 | 2026-11-25 |
| `meshy/openapi-v1` | 25 | 32 | 1 | 58 | 2026-11-25 |
| `meshy/openapi-v2` | 7 | 37 | 6 | 50 | 2026-11-24 |
| `hyper3d/api-v2` | 10 | 20 | 5 | 35 | 2026-11-24 |
| `openai/images-v1` | 4 | 11 | 2 | 17 | 2026-11-25 |
| `gemini/images-v1` | 2 | 6 | 3 | 11 | 2026-10-29 |
| `gemini/generate-content-v1beta` | 2 | 9 | 3 | 14 | 2026-12-10 |
| `jimeng/api-v3` | 5 | 10 | 0 | 15 | 2026-12-07 |
| `matting/api-v1` | 3 | 7 | 0 | 10 | 2026-11-23 |
| `bailian/compatible-mode-v1` | 3 | 8 | 0 | 11 | 2026-12-31 |
| 合计 | 93 | 199 | 22 | 314 | 2026-12-31 |

「最近一次真实调用」取该版本 `real` 条目所引样本中最新的 `captured_at_utc`；未入库的真实观测不计入。

## 按行为纠正 wire coverage

下列行为在 wire coverage 矩阵里因共享端点显示为有真实证据，登记表按行为记为非 `real`：

| 条目 | 矩阵单元 | Offering | 登记状态 | 原因 |
|---|---|---|---|---|
| `tripo-v3/text-to-model-p-series` | `tripo.v3\|text-to-3d\|POST /v3/generation/text-to-model` | `tripo/tripo-p2/text-to-3d` | constructed | 该单元的 real 来自 v3.1-20260211 的文生样本；P2 与 H 系列共用端点，P2 的请求值、拒绝与价格没有真实样本。矩阵的 Offering 行已是 partial，但单元仍把 P2 列在 real 证据下。 |
| `tripo-v3/image-to-model-p-series` | `tripo.v3\|image-to-3d\|POST /v3/generation/image-to-model` | `tripo/tripo-p2/image-to-3d` | constructed | 该单元的 real 来自 v3.1-20260211 的图生样本；P2 共用端点但没有真实样本。 |
| `tripo-v3/multiview-to-model-p-series` | `tripo.v3\|image-to-3d\|POST /v3/generation/multiview-to-model` | `tripo/tripo-p2-multiview/image-to-3d` | constructed | 该单元的 real 来自 v3.1-20260211 的多视图样本（evidence-386）；P2 多视图共用端点但没有真实样本。 |
| `meshy-openapi-v1/t25-image-to-3d-create` | `meshy.v2\|image-to-3d\|POST /openapi/v1/image-to-3d` | `meshy/meshy-t2.5/image-to-3d` | constructed | 单元的 real 来自 ai_model 为 meshy-7.1 的样本；矩阵按 ai_model 比较后（#575），meshy-t2.5 的 Offering 行在该单元只取 ai_model 为 meshy-t2.5 的 derived 样本，整行为 partial。入库样本里仍没有 ai_model 为 meshy-t2.5 的真实图生 3D 创建请求。 |

## 明细

### `tripo/v3`

#### `tripo-v3/balance` · response-shape · real

- 端点：`GET /account/balance`
- 行为：余额查询返回 {code:0, data:{balance, frozen}, status:success} 信封，值固定。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-account.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-305-rig-convert.candidate.json`（2026-11-16，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `tripo-v3/usd-amount-fields` · response-shape · constructed

- 端点：`GET /account/balance`、`GET /tasks/{task_id}`
- 行为：2026-12-01 起官方响应在积分字段旁新增 USD 金额（1 积分 = $0.01，两位小数的字符串）：余额接口加 currency「USD」、balance_amount、frozen_amount，任务对象加 cost_amount 与 currency。fake 只在请求带 usd-amounts 场景词（密钥 fake-usd-amounts 或 X-Fake-Scenario 头）时输出，默认答复保持真实样本（样本早于 2026-12-01）；cost_amount 跟随 credits_consumed 出现（排队中已显示冻结价，失败样本不带 credits_consumed 则也不带）。用量接口与 task.completed webhook 没有路由，未建模（#837）。
- 依据：https://developers.tripo3d.ai/en/docs/billing（Billing：Account balance 与 View Usage 的响应示例和字段表，核对 2026-12-04（#837））
- 依据：https://developers.tripo3d.ai/en/docs/changelog（Changelog：2026-12 条目“USD pricing & additive API fields”，核对 2026-12-04（#837））
- 核对日期：2026-12-04
- 没有真实样本的原因：没有 2026-12-01 之后的真实样本；字段名、类型与换算取自官方页面，任务对象里这两个字段的位置（data 层）按示例推定
- 备注：余额接口的 real 样本（tripo-v3/balance）是 2026-10-29 的采样，不含这些字段；USD 字段做成场景词是为了不让 drift 测试偏离真实样本。

#### `tripo-v3/auth-401` · error-code-and-text · real

- 端点：`GET /account/balance`、`POST /generation/text-to-model`
- 行为：缺少 Authorization 答 401 code 2「Authentication required」；错误的 Key 答 401 code 2「Invalid API key」，suggestion 提到 tsk_ 前缀；两种 401 都不带 request_id。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-account.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-negative-probes.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/files-upload` · response-shape · real

- 端点：`POST /files`
- 行为：multipart 上传图片或模型，返回 file_token 信封。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-upload-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-upload-model.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-multiview-2026-11-23.candidate.json`（2026-11-23，derived，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）
- 备注：上传的参考图在样本里替换为固定 recipe，响应为真实；2026-11-23 的样本 provenance 为 derived。

#### `tripo-v3/files-refusals` · error-code-and-text · constructed

- 端点：`POST /files`
- 行为：空文件 400/code 2003「The image file is empty」（suggestion「Check if the file is corrupted」），不支持的类型 400/code 2004「This image file type is not supported」（suggestion「Refer to API documentation for supported image file types」），沿用真实 400 信封。
- 依据：https://developers.tripo3d.ai/en/docs/files（Files）
- 依据：https://developers.tripo3d.ai/en/docs/error-handling（Error handling）
- 依据：2026-11-24（UTC）免费否定探测的真实答复，记在 internal/testutil/fakeupstream/tripo/v3/align.go 的 Probes 表并由 probes_577_test.go 钉住（#577）
- 依据：https://developers.tripo3d.ai/en/docs/files（Files：支持的文件类型，2026-11-25 复核（#579））
- 核对日期：2026-11-25
- 没有真实样本的原因：真实答复已取到，但录制器不保留空文件或 text/plain 文件分片，没有样本文件可引用；登记表的 real 只认已提交的 wirefixture 样本
- 备注：码、message 与 suggestion 已按真实答复改正；在录制器能保留这两种分片之前保持 constructed。 2026-11-25 复核（#579）：WebP 上传被受理（fake.go 按 presign 页与 Plinth 的 WebP 参考图放行），文档无法确认 POST /files 是否接受 WebP。

#### `tripo-v3/task-poll-states` · state-machine · real

- 端点：`GET /tasks/{task_id}`
- 行为：任务轮询 queued → running → success / failed，各状态的轮询体结构与样本一致；credits_consumed 从 queued 轮询起就带报价。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-text-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-smartsegment-image-failed.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-multiview-2026-11-23.candidate.json`（2026-11-23，derived，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）
- 备注：queued 轮询带报价见 evidence-577-real-round 里转换任务的 queued 轮询（progress 0，credits_consumed 10）。真实 progress 并不单调（智能分割依次为 50、10、25、75），首个轮询通常已是 running：这两点只在运行记录里，样本每个任务只留首末两次轮询，fake 不复现（见 tripo-v3/poll-progress-not-modelled）；文生模型的完整轮询序列见 tripo-v3/text-poll-progress（#608）。

#### `tripo-v3/text-poll-progress` · state-machine · real

- 端点：`POST /generation/text-to-model`、`GET /tasks/{task_id}`
- 行为：一次 v3.0-20250812 纯几何文生模型（2 秒一轮询，10 积分）：首个轮询 queued、progress 0、无 output 键；随后七次 running，progress 依次为 15、23、30、38、46、58、65，第一次 running 的 output 为 {}，第二次起已带 output.generated_image_url；success 为 100，同时出现 model_url、rendered_image_url 与 completed_at。轮询的 input 还显示请求未发送的 delight:false 与 texture_version:v3.5-20260815（2026-10-29 的 v3.1 模板同样请求未显示，是模型还是日期决定未知，fake 只对 v3.0-20250812 补）。fake 的文生模型任务按此序列答复（running 次数多于 7 时重复 65），queued 轮询取 running 模板去掉 output。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-608-progress.candidate.json`（2026-11-25，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `tripo-v3/poll-progress-not-modelled` · state-machine · gap

- 端点：`GET /tasks/{task_id}`、`POST /models/convert`
- 行为：未建模：文生模型以外任务类型的 running 进度（#577 运行记录每个任务只留一个值，智能分割依次为 50、10、25、75，不单调；首个轮询通常已是 running）与转换任务 running 轮询的 output（有时没有，有时已带 output.model_url）；fake 对这些类型依次答 queued、0/50/100，running 的 output 为空。文生模型的轮询序列已由 tripo-v3/text-poll-progress 覆盖。
- 依据：smoke-l5-tripo-endpoints.py 经 Plinth 的真实一轮运行记录（运行时录制，只入库最小集 evidence-577-real-round）（#577，2026-11-24）
- 核对日期：2026-11-25
- 计划：Adapter 不依赖这些细节，暂不建模；#608 只付费跑了一次文生模型（单调、首个轮询为 queued）。若某个 Plinth 行为开始依赖其他类型的进度或转换 running 的 output，再用运行记录补样本并建模。
- Issue：#577、#608

#### `tripo-v3/task-cancelled-unknown` · state-machine · constructed

- 端点：`GET /tasks/{task_id}`
- 行为：task-canceled 与 task-unknown 场景的 cancelled / unknown 终态，由真实 failed 轮询去掉 error_code 与 error_message 派生；banned、expired 不出现。
- 依据：https://developers.tripo3d.ai/en/docs/task-lifecycle（Task lifecycle）
- 依据：https://developers.tripo3d.ai/en/docs/task-query（Task query）
- 核对日期：2026-11-08
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `tripo-v3/task-404` · error-code-and-text · real

- 端点：`GET /tasks/{task_id}`、`POST /animations/rig-check`
- 行为：未知或不属于本账号的任务返回 404/code 2001「The task is not found」信封（带 request_id）；对不存在的任务 id 做 rig-check 同样如此。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-account.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-negative-probes.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/artifacts-route` · artifact-shape · constructed

- 端点：`GET /artifacts/{task_id}/{name}`
- 行为：产物 CDN 不属于 API；该路由提供任务输出 URL 指向的固定文件（content type 按观测为 binary/octet-stream）。
- 依据：https://developers.tripo3d.ai/en/docs/task-query（Task query：output 字段）
- 依据：https://developers.tripo3d.ai/en/docs/task-query（Task query：output 字段，2026-11-25 复核（#579））
- 核对日期：2026-11-25
- 没有真实样本的原因：产物主机不是 API 的一部分，wire 样本只记 API 交换，媒体字节按 recipe 替换
- 备注：2026-11-25 复核（#579）：产物 URL 的有效期文档无法确认，fake 不建模自然过期（过期只由 artifact-expired 场景注入）。

#### `tripo-v3/render-webp` · artifact-shape · constructed

- 端点：`GET /artifacts/{task_id}/{name}`、`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`、`POST /models/texture`、`POST /mesh/decimate`
- 行为：每个带渲染图的任务，rendered_image 都是 WebP 文件（rendered_image.webp，binary/octet-stream），不再是 2026-10-29 的 PNG（#576、#577）。
- 依据：smoke-l5-tripo-endpoints.py 经 Plinth 的真实一轮运行记录（运行时录制，只入库最小集 evidence-577-real-round）（#577，2026-11-24）
- 依据：#386 多视图建模真实运行的渲染图字节（webp）（2026-11-19）
- 核对日期：2026-11-24
- 没有真实样本的原因：录制器把产物 URL 脱敏、把媒体字节替换掉，样本里看不到文件名后缀与字节；证据是运行记录里的 URL 名（legacy_mesh.webp）与 Plinth 按 image/webp 读取每个文件
- 备注：真实渲染图字节被录制器替换，「真实 WebP 是否带元数据块」是未证实的推断，fake 的 WebP 不据此构造。资产库对 WebP 的检查是 Plinth 侧行为，不在本表登记。

#### `tripo-v3/artifact-expired` · error-code-and-text · constructed

- 端点：`GET /artifacts/{task_id}/{name}`
- 行为：artifact-expired 场景：过期签名 URL 返回 CloudFront 的 403 text/xml AccessDenied 体。
- 依据：官方产物 CDN 上的观测：把签名 URL 的有效期改到过去后请求（#295，2026-10-29）
- 核对日期：2026-10-29
- 没有真实样本的原因：真实调用观测到了，但原始请求与响应没有作为脱敏样本入库；且不是自然过期，只是同一条服务端分支

#### `tripo-v3/files-retention-fields` · response-shape · constructed

- 端点：`GET /tasks/{task_id}`
- 行为：files-retention 场景：已完成任务的轮询体带 files_expired:false 与 files_expire_at（ISO 8601 UTC，创建日 UTC 日期加 8 天的 00:00:00Z，至少 7 个整天）。创建时间取 fake 的时钟（可注入），带保留字段的场景（files-retention、files-expired、files-gone）里轮询体的 created_at、completed_at 也换成这个创建时间，使截止时间能对照它推算（#847）。未选该场景的任务不带这两个字段，created_at、completed_at 仍是固定时间戳，因为已入库的真实样本早于该政策，默认轮询要与样本逐键一致。
- 依据：Tripo 官方 Task Lifecycle 页：产物保留 7 天；files_expire_at 为 ISO 8601 UTC 截止时间，创建于 2026-12-01 及之后的任务按（创建日 UTC 日期 + 8 天）T00:00:00Z 计算；应以返回字段为准，不在客户端重算（Asset retention / files_expired，读取 2026-12-04）
- 核对日期：2026-12-04
- 没有真实样本的原因：已入库的真实样本均采于该政策生效之前，没有这两个字段；#836 不允许走真实调用（3D 只用 fake）。字段是否对未完成任务出现、是否对所有产文件的任务类型出现，官方只写“适用时存在”，未核实

#### `tripo-v3/files-expired` · state-machine · constructed

- 端点：`GET /tasks/{task_id}`、`GET /artifacts/{task_id}/{name}`
- 行为：files-expired 场景：第一次完成读取返回正常成功体（带保留字段），其产物 URL 下载即失败（403 text/xml AccessDenied，与 artifact-expired 同一条分支）；之后每次读取仍是 200、status 仍为 success、计费信息保留，但 files_expired 为 true、files_expire_at 已过去、output 字段整个省略。
- 依据：Tripo 官方 Task Lifecycle 页：过期后 files_expired 为 true 且 V3 响应省略 output；GET /v3/tasks/{task_id} 仍返回 200 且状态与计费元数据保留；应检查 files_expired === true 而不是 output === null；签名 URL 有有限寿命，保留期内重新查询任务可刷新（Asset retention / files_expired，读取 2026-12-04）
- 核对日期：2026-12-04
- 没有真实样本的原因：没有真实过期任务的样本（保留期 7 天，且 #836 不允许走真实调用）；过期后下载失败的 HTTP 状态与体沿用 CloudFront 对失效签名 URL 的已观测分支，是否与保留期删除后的文件一致未核实
- 备注：fake 等不了 7 天，用场景词代替时间：第一次读取之后一律视为已过期。官方还写：过期的 task_id 传给下游端点返回 400（code=2006），该行为见条目 tripo-v3/expired-source-2006；旧响应里可能出现内部状态 banned / expired，官方说统一报为 failed，fake 不发出。

#### `tripo-v3/files-gone` · state-machine · constructed

- 端点：`GET /tasks/{task_id}`、`GET /artifacts/{task_id}/{name}`
- 行为：files-gone 场景：任务在保留期结束之后才第一次被读取，因此第一次完成读取就已是过期体：200、status 仍为 success、计费信息保留，files_expired 为 true、files_expire_at 已过去、output 字段整个省略；之后每次读取相同，不给出产物 URL，直接请求产物下载也失败（403 text/xml AccessDenied，与 files-expired 同一条分支）。files-expired 场景的第一次完成读取仍是正常成功体，用来模拟“先取到 URL、之后下载失败”。
- 依据：Tripo 官方 Task Lifecycle 页：过期后 files_expired 为 true 且 V3 响应省略 output；GET /v3/tasks/{task_id} 仍返回 200 且状态与计费元数据保留；应检查 files_expired === true 而不是 output === null（Asset retention / files_expired，读取 2026-12-05）
- 核对日期：2026-12-05
- 没有真实样本的原因：没有真实过期任务的样本（保留期 7 天，3D 只用 fake）；场景词代替时间流逝，过期体形态与 files-expired 相同，同样未与真实样本核对
- 备注：只用于第一次完成读取就会终结的步骤（如 Rig Check，其报告随第一次完成读取返回）或不想先消耗一次读取的测试。过期体与 files-expired 之后的读取完全相同；官方“过期 task_id 传给下游端点返回 400（code=2006）”见条目 tripo-v3/expired-source-2006。

#### `tripo-v3/expired-source-2006` · error-code-and-text · constructed

- 端点：`POST /animations/rig-check`、`POST /animations/rig`、`POST /models/convert`、`POST /mesh/decimate`、`POST /mesh/segment`、`POST /models/texture`
- 行为：以文件已过期的任务（files-gone 场景从创建起，files-expired 场景从第二次完成读取起）的 task_id 作为 input 创建任何接收任务 id 的下游任务（登记的端点是测试覆盖的六个：Rig Check、Rig、格式转换、降面、分割、贴图；其余用 input 引用任务的创建端点走同一处检查），答 HTTP 400、code 2006；files-expired 任务在第二次完成读取之前、只显示保留字段的 files-retention 任务以及普通任务仍被受理。检查在来源类型校验之后、各端点自己的来源规则（如 Smart Segmentation 的 2006/2007）之前。
- 依据：Tripo 官方 Task Lifecycle 页：过期的 task_id 传给下游转换或加工端点返回 400（code=2006）（Asset retention / files_expired，读取 2026-12-04）
- 核对日期：2026-12-04
- 没有真实样本的原因：没有真实过期任务的样本（保留期 7 天，3D 只用 fake）；HTTP 状态与消息文本未与真实响应核对
- 备注：官方只写 code 与 HTTP 状态，没有给出消息文本：message 是 fake 自己的（The task's files have expired），suggestion 沿用参数拒绝的统一文本。2006 在 Smart Segmentation 里另有“任务没有可用图片或 GLB”的含义，两者同码不同因；过期来源对其余端点（如 Retarget、Edit Multiview）是否同样返回 2006，官方页没有逐个说明，fake 一律照此处理，未逐个端点核对。

#### `tripo-v3/text-to-model-h-shape` · response-shape · real

- 端点：`POST /generation/text-to-model`
- 行为：H 系列（v3.1-20260211）文生模型的创建信封与任务对象结构；输出含 model_url、rendered_image_url 与 generated_image_url。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-text-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/create-400-1004` · error-code-and-text · real

- 端点：`POST /generation/text-to-model`、`POST /mesh/smartsegment`、`POST /models/convert`
- 行为：参数拒绝答 400/code 1004 信封（带 request_id）。真实文案（2026-11-25 及之前的样本）：未知或退役的模型名答「invalid model '<name>', allowed values: P1-20260311, P2-20260801, v2.5-20250123, v3.0-20250812, v3.1-20260211」（按字节序，退役的 v2.0-20240919 也是这一答复；2026-12-01 起 v2.5-20250123 退役，名单是否随之变化未知，fake 保留样本里的名单）；未给 texture 时 generate_parts 答「generate_parts is incompatible with texture; set texture=false to generate parts」；2026-11-25 当日 v2.5 贴图配 fast 答「texture_quality 'fast' requires texture v3.5-20260815; got v2.5-20250123」（2026-12-01 起 v2.5 一律答 400/2015，fake 已改，见 tripo-v3/retired-v25）；未知 seg_type 答「invalid seg_type; allowed: image, model」；转换到 GLB 答「invalid format 'GLB', allowed values: 3MF, FBX, GLTF, OBJ, STL, USDZ」。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-account.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-negative-probes.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）
- 备注：其余 1004 文案（其他枚举、范围、来源任务与 v3.0 门槛、pbr=true 时的 generate_parts）没有免费请求能取到，仍为构造，见 tripo-v3/generation-request-contract。

#### `tripo-v3/generation-h-echo` · request-validation · real

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`
- 行为：H 系列（v3.1-20260211）文生与图生：请求的每个参数在轮询的 input 下原样回显（face_limit、geometry_quality、texture_quality、texture_version、texture_alignment、generate_parts、quad、smart_low_poly 等），model 以 model_version 出现；图生另有 input.file.object。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/generation-request-contract` · request-validation · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`
- 行为：生成请求契约（#541）中没有真实请求过的部分：P 系列（P2-20260801、P1-20260311）的参数与取值、各参数的范围与枚举拒绝、来源任务与 v3.0 门槛，以及多视图建模的参数；非法值答真实 400/code 1004 信封。
- 依据：https://developers.tripo3d.ai/en/docs/generation-text-to-model/standard（Text to model）
- 依据：https://developers.tripo3d.ai/en/docs/generation-image-to-model/standard（Image to model）
- 依据：https://developers.tripo3d.ai/en/docs/generation-multiview-to-model/standard（Multiview to model）
- 依据：https://developers.tripo3d.ai/en/docs/changelog（Changelog）
- 依据：https://developers.tripo3d.ai/en/docs/generation-text-to-model/standard（Text to model：generate_parts、pbr 与 texture_quality，2026-11-25 复核（#579））
- 依据：https://developers.tripo3d.ai/en/docs/generation-image-to-model/p（Image to model（H 与 P）、Multiview to model（H 与 P）、Text to model（P）：参数名单，核对 2026-12-04（#837））
- 核对日期：2026-12-04
- 没有真实样本的原因：真实请求只覆盖 H 系列文生与图生的合法请求（见 tripo-v3/generation-h-echo）和 create-400-1004 所列的几种拒绝；P 系列从未请求
- 备注：H 系列合法请求的回显已为 real（tripo-v3/generation-h-echo）；本条只覆盖其余部分。 2026-11-25 复核（#579）：以下三处文档不确定或内部冲突，行为不动，待零费用探测——generate_parts 为 true 且省略 pbr 时（generation.go 按 pbr 默认 false 放行，文档字面读法应答 1004）；P 系列带 H 系列专属参数。（v2.5 模型带 texture_quality 一项已随 v2.5 退役消失，见 tripo-v3/retired-v25。） 2026-12-04 复核（#837）：H 与 P 各页再读一遍，参数名单与 fake 一致（P 页无 geometry_quality、smart_low_poly、generate_parts、compress，fake 拒；H 页的 compress、auto_size、quad 等“model ≥ v3.0”条件在 H 系列恒满足）。页面写 pbr 缺省 true 且“pbr 为 true 时 texture 被强制为 true”，因此 texture=false 而省略 pbr 的请求按字面应得到有贴图的结果；fake 按 #704 的观测只覆盖 texture=false 与 pbr=false 同发的写法，省略 pbr 时仍交付无贴图夹具，此差异没有真实依据，保持，待零费用探测。

#### `tripo-v3/retired-v25` · error-code-and-text · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`
- 行为：v2.5-20250123 作 model 或作 texture_version 都答 HTTP 400、code 2015「The version has been deprecated, please try higher version」（文案取错误页，官方页面没有引用退役版本得到的正文），先于其他参数取值检查（请求体无效或缺必填字段时仍先答 1003/1004）；texture_version 只收 v3.5-20260815 与 v3.0-20250812；texture_quality=fast 不再要求某个贴图版本，配 v3.0 或省略都接受（官方：v3.0 与省略都按 v3.5 运行）。
- 依据：https://developers.tripo3d.ai/en/docs/generation-text-to-model/p（Text to model (P)：texture_version，v2.5-20250123 自 2026-12-01 起 400/2015，核对 2026-12-04（#834））
- 依据：https://developers.tripo3d.ai/en/models/p2（P2：v3.0 与省略 texture_version 都按 v3.5 运行，fast 可用，核对 2026-12-04（#834））
- 依据：https://developers.tripo3d.ai/en/docs/changelog（Changelog：2026-11 条目，核对 2026-12-04（#834））
- 依据：https://developers.tripo3d.ai/en/docs/error-handling（Error handling：code 2015）
- 核对日期：2026-12-04
- 没有真实样本的原因：2026-12-01 退役之后没有真实请求：2015 的响应正文与 request_id 等信封细节取自错误页；2026-11-25 的免费探测（#577）取到的 1004 答复是退役前一天的，样本保持原样，探测表以 NowCode 记现行答复；模型名单文案（1004）是否随退役变化未知
- 备注：2026-11-25 的探测样本（evidence-577-negative-probes）里 v2.5 的 1004 答复仍是真实记录，不是现行行为。后续如做零费用探测，先在 Issue 声明（3D 真实调用门禁）。

#### `tripo-v3/retired-processing-versions` · error-code-and-text · constructed

- 端点：`POST /models/texture`、`POST /mesh/segment`
- 行为：POST /models/texture 的 model=v2.5-20250123 与 POST /mesh/segment 的 model=v1.0-20250506 答 HTTP 400、code 2015「The version has been deprecated, please try higher version」，先于其他参数取值检查；texture 的 model 只收 v3.5-20260815 与 v3.0-20250812（后者按 v3.5 运行），segment 的 model 只收 v2.0-20260430（缺省即它）；mesh/complete 的 v1.0-20250506 与 animations/rig 的 v2.5-20260210 仍受理（#837）。
- 依据：https://developers.tripo3d.ai/en/docs/changelog（Changelog：2026-12 条目“Legacy model retirement”，核对 2026-12-04（#837））
- 依据：https://developers.tripo3d.ai/en/docs/models-texture（Texture：model，v2.5-20250123 自 2026-12-01 起 400/2015，核对 2026-12-04（#837））
- 依据：https://developers.tripo3d.ai/en/docs/mesh-segment（Segmentation：model，v1.0-20250506 自 2026-12-01 起 400/2015，默认 v2.0-20260430，核对 2026-12-04（#837））
- 依据：https://developers.tripo3d.ai/en/docs/error-handling（Error handling：code 2015）
- 核对日期：2026-12-04
- 没有真实样本的原因：2026-12-01 退役之后没有真实请求：2015 的响应正文与 request_id 等信封细节取自错误页与生成端点的同一处理（tripo-v3/retired-v25）；退役前的 2026-11-24 免费探测没有覆盖这两个端点

#### `tripo-v3/generation-h35` · request-validation · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`
- 行为：H3.5（model=v3.5-20261108）三个生成端点都接受。face_limit 上限 2000000，geometry_quality=detailed 时 5000000；quad=true 与 smart_low_poly=true 答 400/1004；upscale=true 只有 H3.5 接受，其他模型答 400/1004（false 忽略）；generate_parts 要求 texture=false 且 pbr=false，省略 pbr 视为 true、同样答 1004。计费：无贴图 30、标准与 fast 贴图 40、detailed 50、extreme 60，detailed 几何 +15，generate_parts +30，upscale 不加价，三个端点相同。拒绝文案为构造；1004 的模型名单文案仍是旧样本里的，不含 H3.5。任务轮询与产物沿用 H 系列已有的响应结构。
- 依据：https://developers.tripo3d.ai/en/docs/generation-text-to-model/standard（Text to 3D Model — H Series，核对 2026-12-29（#1459））
- 依据：https://developers.tripo3d.ai/en/docs/generation-image-to-model/standard（Image to 3D Model — H Series，核对 2026-12-29（#1459））
- 依据：https://developers.tripo3d.ai/en/docs/generation-multiview-to-model/standard（Multiview to 3D Model — H Series，核对 2026-12-29（#1459））
- 依据：https://developers.tripo3d.ai/en/docs/changelog（2026-12：Tripo H3.5 official release，核对 2026-12-29（#1459））
- 依据：https://developers.tripo3d.ai/en/pricing（3D Model Generation：H3.5，核对 2026-12-29（#1459））
- 核对日期：2026-12-29
- 没有真实样本的原因：#1459 不允许真实调用，从未向真实上游发过 H3.5 请求；真实的拒绝文案、耗时、面数与产物大小没有证据
- 备注：文生页面也列出 upscale，但没说明没有输入图时的作用，Plinth 的文生 Offering 不提供它。随 H3.5 发布的贴图版本 S-v1.0-20261209 未建模，Plinth 也不提供。

#### `tripo-v3/generate-parts-smart-low-poly` · request-validation · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`
- 行为：generate_parts 与 smart_low_poly 同时为 true 时上游不拒绝（官方只写 smart_low_poly=true 时不产出分件）：fake 接受该请求，按定价页的各项加价计费（同开的账单文档没写），且本来就不为任何请求产出分件，所以同开时同样没有分件。Plinth 侧自动关闭智能低模：开分部件时 Schema 的 forced_when 把 smart_low_poly 强制为 false，同开请求不会从 Plinth 发到上游（不拒绝用户，#700）。
- 依据：https://developers.tripo3d.ai/en/docs/generation-text-to-model/standard（Text to model：smart_low_poly=true 时不产出分件，核对 2026-12-04（#834））
- 核对日期：2026-12-04
- 没有真实样本的原因：没有用同开请求真实调用过；上游是否拒绝、是否仍收 generate_parts 的 +20，以及 fake 没有分件产物的建模缺口，都没有证据（#834 不允许真实调用）

#### `tripo-v3/text-to-model-p-series` · request-validation · constructed

- 端点：`POST /generation/text-to-model`
- 行为：P 系列（P2-20260801、P1-20260311）文生模型的请求值、拒绝与报价按官方 P Series 页面构造（generation.go）。
- 依据：https://developers.tripo3d.ai/en/docs/generation-text-to-model/standard（Text to model（P Series））
- 依据：https://developers.tripo3d.ai/en/pricing（Pricing）
- 核对日期：2026-11-24
- 没有真实样本的原因：P 系列从未以文生任务真实请求过；2026-11-24 的真实一轮也没有跑 P 系列
- 纠正 wire coverage：单元 `tripo.v3|text-to-3d|POST /v3/generation/text-to-model` 下的 `tripo/tripo-p2/text-to-3d`。该单元的 real 来自 v3.1-20260211 的文生样本；P2 与 H 系列共用端点，P2 的请求值、拒绝与价格没有真实样本。矩阵的 Offering 行已是 partial，但单元仍把 P2 列在 real 证据下。

#### `tripo-v3/p-quad-fbx` · artifact-shape · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`
- 行为：P 系列 quad=true 时输出只有 FBX、没有 GLB（p2_quad.go）；multiview-to-model 上为推定。
- 依据：dev-test 真实运行观测（文生与图生）（#294，2026-11-12）
- 核对日期：2026-11-12
- 没有真实样本的原因：真实调用观测到了，但原始请求与响应没有作为脱敏样本入库；multiview-to-model 未观测，按同系列推定

#### `tripo-v3/h-quad-fbx` · artifact-shape · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`
- 行为：H 系列（v3.1、v3.0）quad=true 时输出只有 FBX、没有 GLB，与 P 系列一致；同时 generate_parts=true 时 quad 被忽略（“the returned parts are triangle meshes”），仍是 GLB。此前 fake 对 H 系列 quad 仍交付 GLB（#837）。
- 依据：https://developers.tripo3d.ai/en/docs/generation-text-to-model/standard（Text to model（H）：quad“Enabling quad will force the output format to FBX”，generate_parts“quad is ignored”，核对 2026-12-04（#837））
- 依据：https://developers.tripo3d.ai/en/docs/generation-image-to-model/standard（Image to model（H）：同上，核对 2026-12-04（#837））
- 依据：https://developers.tripo3d.ai/en/docs/generation-multiview-to-model/standard（Multiview to model（H）：同上，核对 2026-12-04（#837））
- 依据：https://developers.tripo3d.ai/en/models/v3-1（v3.1：quad“Output a quad mesh in FBX”，核对 2026-12-04（#837））
- 核对日期：2026-12-04
- 没有真实样本的原因：没有 H 系列 quad 的真实任务；P2 的 FBX 交付是 #294 的真实观测（tripo-v3/p-quad-fbx），H 系列只有官方页面文字。quad 与 smart_low_poly 同开的产物、generate_parts 同开时 quad 加价是否仍收（+5）页面没写，fake 照常计价且 smart_low_poly 同开仍交付 FBX

#### `tripo-v3/generation-texture-off-glb` · artifact-shape · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`、`POST /models/convert`
- 行为：生成请求 texture=false（且未开 pbr）时，生成任务及其模型转换（如 GLTF 导出）交付的 GLB 都是无贴图夹具：0 个 texture、0 个 image、1 个 material；开 PBR 时（pbr=true，或 pbr 缺省且 texture 为 true 或缺省，即 Plinth 与官方默认）生成任务及其普通模型转换交付的 GLB 是 PBR 夹具 glb:pbr：3 个 texture、3 个 image、1 个 material，三张贴图为 base color、metallic-roughness、normal，各为内容不同的小 PNG（untextured.go）。image-to-model、multiview-to-model 按文生推定；三张贴图对应哪些槽位按 glTF 常规推定；pbr=true 且 texture=false 按 Plinth 计价视为有纹理并交付 PBR 夹具；texture=true 且 pbr=false 仍是 1 张贴图的夹具；无贴图源或 PBR 源的 FBX/OBJ/USDZ/3MF 转换、指定贴图尺寸/格式/原点的转换、绑骨与减面仍是 1 张贴图的夹具。
- 依据：v1.9.6 发布后正式测试环境真实回归的 Plinth 侧观测（tripo/tripo-v3.1-full/text-to-3d，texture 关与默认各一次；texture 关交付 GLB 计数 textures 0 / images 0 / materials 1，默认 texture=true、pbr=true 交付 GLB 计数 textures 3 / images 3 / materials 1）（#704，2026-11-28，revision f5bc5e10；计数与报价入库为 internal/testutil/fakeupstream/tripo/v3/testdata/observation-704-texture-off.json）
- 核对日期：2026-11-28
- 没有真实样本的原因：只有 Plinth 侧观测（冻结输入、native_quote、交付 GLB 的 texture/image/material 计数）入库；原始 HTTP 请求与响应未作为脱敏 wire 样本录制，GLB 字节未入库，无法按登记表规则引用 candidate 样本标 real；默认 3 张贴图的依据只有文生 3D 的这一次观测，三张贴图各是哪个槽位未见；image-to-model、multiview-to-model 与其他 texture/pbr 组合未观测，按文生构造

#### `tripo-v3/image-to-model-h-shape` · response-shape · real

- 端点：`POST /generation/image-to-model`
- 行为：H 系列 v3.1 图生模型：任务类型 image_to_model，输出 model_url 与 rendered_image_url（没有 generated_image_url）。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-image-to-model.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/image-to-model-p-series` · request-validation · constructed

- 端点：`POST /generation/image-to-model`
- 行为：P 系列图生模型的请求值、拒绝与报价按官方 P Series 页面构造。
- 依据：https://developers.tripo3d.ai/en/docs/generation-image-to-model/p（Image to model（P Series））
- 依据：https://developers.tripo3d.ai/en/pricing（Pricing）
- 核对日期：2026-11-24
- 没有真实样本的原因：P 系列从未在图生端点真实请求过；2026-11-24 的真实一轮也没有跑 P 系列
- 纠正 wire coverage：单元 `tripo.v3|image-to-3d|POST /v3/generation/image-to-model` 下的 `tripo/tripo-p2/image-to-3d`。该单元的 real 来自 v3.1-20260211 的图生样本；P2 共用端点但没有真实样本。

#### `tripo-v3/multiview-to-model-shape` · response-shape · real

- 端点：`POST /generation/multiview-to-model`
- 行为：v3.1 多视图建模：创建信封、任务类型 multiview_to_model、queued → running → success，任务对象带 input、model_version 与四项 files，输出 model_url（GLB）与 rendered_image_url（WebP）。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-386-multiview-model.candidate.json`（2026-11-19，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：该样本是对照证据，不是 fake 的模板；端点表仍按文档标 constructed。真实运行中 running 轮询在 progress 99 就给出渲染图，fake 不复现；请求省略参数时真实回显什么未知。

#### `tripo-v3/multiview-to-model-request` · request-validation · constructed

- 端点：`POST /generation/multiview-to-model`
- 行为：inputs 为单键视图对象数组（front 必需，2–4 张），代替 input；视图值收 URL 或 file_token 字符串，以及嵌套的 {url}（须为 http(s) URL）、{file_token}、{object:{bucket,key}}（#579）。
- 依据：https://developers.tripo3d.ai/en/docs/generation-multiview-to-model/standard（Multiview to model）
- 依据：https://developers.tripo3d.ai/en/docs/generation-multiview-to-model/standard（Multiview to model：inputs 视图值的五种形式，2026-11-25 复核（#579））
- 核对日期：2026-11-25
- 没有真实样本的原因：只有一次合法的三视图请求入库（evidence-386），缺视图或越界的拒绝没有真实请求过；2026-11-24 的真实一轮没有入库多视图建模的交换
- 备注：页面只在 inputs 说明里列出嵌套形式、没有示例，也没有说轮询如何显示它们：fake 对 {url}、{file_token} 按字符串处理，{object} 原样显示在 files 里，均为构造。

#### `tripo-v3/multiview-to-model-p-series` · request-validation · constructed

- 端点：`POST /generation/multiview-to-model`
- 行为：P 系列多视图建模的请求值与报价按官方 P Series 页面构造。
- 依据：https://developers.tripo3d.ai/en/docs/generation-multiview-to-model/standard（Multiview to model（P Series））
- 依据：https://developers.tripo3d.ai/en/pricing（Pricing）
- 核对日期：2026-11-24
- 没有真实样本的原因：P 系列从未在多视图端点真实请求过；唯一的样本 evidence-386 用 v3.1-20260211
- 纠正 wire coverage：单元 `tripo.v3|image-to-3d|POST /v3/generation/multiview-to-model` 下的 `tripo/tripo-p2-multiview/image-to-3d`。该单元的 real 来自 v3.1-20260211 的多视图样本（evidence-386）；P2 多视图共用端点但没有真实样本。

#### `tripo-v3/p-series-face-limit` · artifact-shape · gap

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`
- 行为：fake 对 P 系列生成交付固定模型，三角面数不随 face_limit 变化，也不复现真实服务超出 face_limit 的情况。
- 依据：https://developers.tripo3d.ai/en/docs/generation-text-to-model/p（Text to model（P Series）：face_limit 为 Maximum polycount for the output mesh，P2-20260801 三角面 48–50000，未写容差（2026-11-25 复核））
- 依据：2026-11-25 正式测试环境 L5 Tripo 端点链的三个 P2 任务（#625）（P2-20260801、纹理关、face_limit 3000：文生 3168 三角面（单 mesh 单 primitive，超出 5.6%），图生 2894，多视图 2922；三个 GLB 都是一个无贴图材质、带 UV）
- 核对日期：2026-11-25
- 计划：再有 P 系列真实样本时，让 fake 的 P 系列 GLB 按 face_limit 交付无贴图低模，并按真实上浮比例给出一个超出 face_limit 的场景；在此之前 L5 只在真实上游上核对面数。
- Issue：#625
- 备注：官方页把 face_limit 写成上限，但真实服务会略超；同一 L5 链里 v3.1 文生（face_limit 3000）为 2849 三角面，降面的 face_limit 是目标值（见 tripo-v3/decimate-request-echo）。

#### `tripo-v3/image-to-splat` · response-shape · real

- 端点：`POST /generation/image-to-splat`
- 行为：任务类型 image_to_splat，输出只有 model_url（.splat），任务回显 input.file 与 model_version default。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-image-to-splat.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/image-to-multiview` · response-shape · real

- 端点：`POST /generation/image-to-multiview`
- 行为：任务类型 image_to_multiview，输出 generate_multiview_image 的四个视图 URL（JPEG）；running 轮询的 output 为 {}，任务回显 input.file.object。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-image-to-multiview.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-multiview-2026-11-20.candidate.json`（2026-11-20，derived，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-multiview-2026-11-23.candidate.json`（2026-11-23，derived，app_revision `unknown`，catalog_revision `unknown`）

#### `tripo-v3/edit-multiview` · response-shape · real

- 端点：`POST /generation/edit-multiview`
- 行为：任务类型 edit_multiview，input.original_task_id 指向多视图任务，输出只含被编辑的视图。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-edit-multiview.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-multiview-2026-11-23.candidate.json`（2026-11-23，derived，app_revision `unknown`，catalog_revision `unknown`）

#### `tripo-v3/edit-multiview-failed` · error-code-and-text · constructed

- 端点：`POST /generation/edit-multiview`、`GET /tasks/{task_id}`
- 行为：task-failed 场景下的编辑多视图任务被受理后以 failed 结束，error_code 1001、error_message 为 Failed to generate image，credits_consumed 为 0；失败轮询体的其余字段沿用 fake 的通用失败模板（取自 animate_retarget 的真实失败轮询，input 也是那一类的，fake.go pollTemplate）。
- 依据：2026-11-25 正式测试环境 L5 Tripo 端点链 edit_mv 的服务端日志摘录（#625）（对一个成功的 image_to_multiview 任务编辑正面（一条提示词）：任务被受理，约 35 秒后 failed，error_code 1001、error_message Failed to generate image，余额未动；同一来源、同一视图与提示词随后再发一次成功（5 积分，只交付正面））
- 依据：https://developers.tripo3d.ai/en/docs/task-query（Task query：error_code 与 error_message 是任务级字段，与请求级 code 不同）
- 依据：https://developers.tripo3d.ai/en/docs/error-handling（Error handling：请求级 1001 为 Fatal server error，只在安全时重试）
- 依据：https://developers.tripo3d.ai/en/docs/generation-edit-multiview（Edit multiview：请求体 input 与 prompts（view、prompt），2026-11-25 复核与 Adapter 发送形状一致）
- 核对日期：2026-11-25
- 没有真实样本的原因：该环境没有开上游录制，失败只留下日志里的错误码与错误文本；完整的失败轮询体（progress、output、credits_consumed 等字段）没有样本
- 备注：一次失败、一次成功，不能区分上游偶发故障与容量问题；失败没有扣费只来自余额前后读数（面板有缓存），不是 credits_consumed 的直接读数。

#### `tripo-v3/task-failed-charged` · error-code-and-text · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`、`POST /models/convert`、`GET /tasks/{task_id}`
- 行为：task-failed-charged 场景（全部创建端点）与 convert-task-failed-charged 场景（只对 POST /models/convert），用 X-Fake-Scenario 或 fake- 开头的密钥选择：任务以 failed、error_code 1001 结束，失败轮询的 credits_consumed 是该任务的价格，而不是 0。用来验证上游自报已扣费的失败（#1329）：系统不自动重提公开任务，Agent 与外部 MCP 的同类步骤等人批准。
- 依据：https://developers.tripo3d.ai/en/docs/billing（Billing：失败与取消的任务不计费；没有说明失败任务的 credits_consumed 取值）
- 核对日期：2026-11-30
- 没有真实样本的原因：没有观测到自报已扣费的失败任务；与官方通则相反，只用来验证防护
- 备注：字段名与价格沿用成功任务的样本；没有标价的任务类型不受这两个场景影响。

#### `tripo-v3/task-failed-once` · error-code-and-text · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`、`POST /generation/edit-multiview`、`GET /tasks/{task_id}`
- 行为：task-failed-once 场景（X-Fake-Scenario 或 fake-task-failed-once 开头的密钥，对全部创建端点有效）：同一个创建请求（端点加去掉 input、inputs 后的请求体）的第一个任务以 failed、error_code 1001 结束，再次提交成功；失败轮询体与 task-failed 场景相同，不带正的 credits_consumed。「两次都失败」用 task-failed 场景。用来验证系统在同一个 Task 内自动重提一次的机制（#1215）；默认 Catalog 的次数为 0，测试里设为 1 打开。
- 依据：2026-11-25 正式测试环境 L5 Tripo 端点链 edit_mv 的服务端日志摘录（#625）（同一来源、同一视图与提示词：第一次 failed、error_code 1001，随后再发一次成功；见 tripo-v3/edit-multiview-failed）
- 依据：https://developers.tripo3d.ai/en/docs/billing（Billing：失败与取消的任务不计费；没有按任务级 error_code 区分）
- 核对日期：2026-11-30
- 没有真实样本的原因：先失败后成功只在编辑多视图上观测过一次，只有日志；其他端点没有观测
- 备注：计费状态证据不全：只有官方通则、一次有样本的未计费观测（tripo-v3/smartsegment）和一次余额读数（tripo-v3/edit-multiview-failed），没有按 1000、1001 对账，不能当作已证实。1000 没有真实观测，fake 只产生 1001。

#### `tripo-v3/text-to-model-failed-1001` · error-code-and-text · constructed

- 端点：`POST /generation/text-to-model`、`GET /tasks/{task_id}`
- 行为：task-failed 场景下的文生模型任务被受理后以 failed 结束，error_code 1001、error_message 为 Internal processing error，失败轮询不带正的 credits_consumed；失败轮询体的其余字段沿用 fake 的通用失败模板（fake.go pollTemplate）。系统默认不自动重提（#1215 的次数为 0）：只有一个上游任务，之后交回用户一步重试（#758）。次数设为 1 时，task-failed 场景两次都失败，共两个上游任务；task-failed-once 场景第二次成功，见 tripo-v3/task-failed-once。
- 依据：2026-11-30 正式环境 v1.9.7 回归 R-704e 的服务端日志摘录（#758）（tripo/tripo-v3.1-full/text-to-3d 的任务被受理后 failed，error_code 1001、error_message Internal processing error；平台记为 upstream_unavailable、retryable false、ambiguous false）
- 依据：https://developers.tripo3d.ai/en/docs/billing（Billing：失败与取消的任务不计费；创建时冻结的积分在失败后释放）
- 依据：https://developers.tripo3d.ai/en/docs/task-query（Task query：error_code 是任务级的可选失败原因码，页面没有列出取值）
- 依据：https://developers.tripo3d.ai/en/docs/error-handling（Error handling：请求级 1001 为 HTTP 500 的服务端致命错误，只在安全时稍后重试；同一个数字在任务级可能是别的含义）
- 依据：docs/provider-error-codes.md（Tripo 一节的任务级 failed / 1001 行）
- 核对日期：2026-11-30
- 没有真实样本的原因：正式环境没有开上游录制，只留下日志里的错误码与错误文本；完整的失败轮询体没有样本，这一次是否实际扣费也没有对账核实
- 备注：官方 billing 页写明失败任务不计费，但没有按任务级 error_code 区分；任务级 1001 是否总是上游偶发故障、是否一定不扣费仍未证实。#1215 的自动重提因此默认关闭，确认这类失败不扣费后才打开；打开后，失败任务自报正的 credits_consumed 时仍不自动重提。

#### `tripo-v3/rig-check` · response-shape · real

- 端点：`POST /animations/rig-check`
- 行为：rig-check 的创建与结果结构。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-rig-check.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-305-rig-convert.candidate.json`（2026-11-16，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `tripo-v3/rig-shape` · response-shape · real

- 端点：`POST /animations/rig`
- 行为：rig（biped、spec tripo、out_format glb，v2.5 与 v3.0）的创建与结果；轮询回显 out_format、spec 与 topology（骨架类型）；运行中即显示 25 credits。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-rigging.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-rigging-v3.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-305-rig-convert.candidate.json`（2026-11-16，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/source-limits` · request-validation · constructed

- 端点：`POST /models/texture`、`POST /animations/rig`、`POST /animations/rig-check`、`POST /mesh/segment`、`POST /mesh/decimate`、`POST /models/convert`
- 行为：来源模型超过 150 MB（按 150000000 字节）时拒绝创建；绑骨的来源另按 100000 个三角面拒绝。task_id 与本 fake 的产物 URL 按交付文件的实际字节与面数判断，file_token 按上传时的字节与 GLB 面数判断；三种写法都答 400/code 1004，不建任务、不计费。外部 URL 与不是本 fake 发出的 file_token 无法测量，照旧放行（source_limits.go）。
- 依据：https://developers.tripo3d.ai/en/docs/animations-rig（Input：GLB、FBX、OBJ、STL，150 MB，100,000 faces；2027-01-01 读取）
- 依据：https://developers.tripo3d.ai/en/docs/error-handling（Error handling：400/1004 参数不可用）
- 核对日期：2027-01-01
- 没有真实样本的原因：没有用超限模型真实请求过；3D 只用 fake
- 备注：150 MB 与绑骨 10 万面是官方写明的上限；超限时的 HTTP 状态、错误码和 message 文档未写明，这里沿用官方对不可用参数的 400/1004，message 是 fake 自拟。150 MB 按十进制还是二进制字节计，文档也未写明，取较小的一个。场景词 dense-model 让生成任务交付 121032 面的 GLB，用于端到端验证绑骨上限。

#### `tripo-v3/rig-request-values` · request-validation · constructed

- 端点：`POST /animations/rig`
- 行为：rig_type、spec、out_format 中除 biped/tripo/glb 以外的取值与 v3.0 专有值按官方页校验，非法值答 400/code 1004。
- 依据：https://developers.tripo3d.ai/en/docs/animations-rig（Rig）
- 依据：https://developers.tripo3d.ai/en/docs/animations-rig-check（Rig check）
- 依据：https://developers.tripo3d.ai/en/docs/animations-rig（Rig：model 可选、默认 v1.0-20240301，2026-11-25 复核（#579））
- 核对日期：2026-11-25
- 没有真实样本的原因：真实请求（2026-10-29 与 2026-11-24）都只发了 biped + tripo + glb，其余取值未真实请求过
- 备注：biped/tripo/glb 被受理并在 input 下回显 topology、spec、out_format 已为 real（tripo-v3/rig-shape）。 2026-11-25（#579）：model 改为可选，省略时按页面默认 v1.0-20240301 处理，见 tripo-v3/processing-model-default。

#### `tripo-v3/processing-model-default` · request-validation · constructed

- 端点：`POST /animations/rig`、`POST /mesh/segment`、`POST /mesh/complete`、`POST /models/texture`
- 行为：rig、segment、complete 的 model 可省略：rig 按 v1.0-20240301（retarget 只认 v1.0 的 preset:biped: 名称），segment 与 complete 按 v1.0-20250506；给出的 model 仍按页面列表校验，非法值答 400/code 1004。segment 与 texture 接受任意来源任务。
- 依据：https://developers.tripo3d.ai/en/docs/animations-rig（Rig：model 可选、默认 v1.0-20240301，2026-11-25）
- 依据：https://developers.tripo3d.ai/en/docs/mesh-segment（Mesh segment：model 可选、默认 v1.0-20250506，2026-11-25）
- 依据：https://developers.tripo3d.ai/en/docs/mesh-complete（Mesh complete：model 可选、默认且唯一 v1.0-20250506，2026-11-25）
- 依据：https://developers.tripo3d.ai/en/docs/models-texture（Models texture：来源任务）
- 核对日期：2026-11-25
- 没有真实样本的原因：Plinth 与真实一轮（2026-10-29、2026-11-24）都显式发送 model，省略 model 的请求从未真实发出；来源类型的拒绝也没有真实请求过
- 备注：#579 之前 fake 把这三个端点的 model 当必填，答 1004「model is required」。省略 model 时轮询回显什么没有观测，fake 不补显默认值。segment 与 texture 页面只列生成任务作来源，与 retarget 页「之后在绑骨模型上运行的任务」一句冲突，fake 接受任意来源任务；来源类型的真实拒绝待零费用探测。

#### `tripo-v3/retarget-shape` · response-shape · real

- 端点：`POST /animations/retarget`
- 行为：retarget（preset:walk，v3.0 biped 骨架）的创建与结果；v2 骨架的 retarget 以 failed、code 1004 结束。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-animation.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-rigging.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `tripo-v3/retarget-request-values` · request-validation · constructed

- 端点：`POST /animations/retarget`
- 行为：animation 与 animations 二选一（至多 5 个）、11 个 v3.0 biped 预设、5 个生物预设与 v1.0 preset:biped: 名称；预设与骨架不符时以 failed/1004 结束（推定）。
- 依据：https://developers.tripo3d.ai/en/docs/animations-retarget（Retarget）
- 核对日期：2026-11-12
- 没有真实样本的原因：只真实请求过 preset:walk；2026-11-24 的样本没有 retarget 交换

#### `tripo-v3/segment` · response-shape · real

- 端点：`POST /mesh/segment`
- 行为：segment 的创建与结果结构；轮询回显 segmentation_granularity、split_by_connectivity 与 model_version。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-segment.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/complete` · response-shape · real

- 端点：`POST /mesh/complete`
- 行为：complete 的创建与结果结构；quick_cap 的结果只有 model_url，轮询回显 completion_mode。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-complete.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/smartsegment` · response-shape · real

- 端点：`POST /mesh/smartsegment`
- 行为：smartsegment_image 与 smartsegment_model：输出 seg_model_url、mask_url、prompt、seg_task_id、model_task_id；着色球体输入以 failed/1001 结束且不计费；模型输入的结果另带 normalize_scale 与 normalize_translation，轮询回显 granularity 与 model_ext。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-smartsegment-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-smartsegment-image-failed.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-smartsegment-model.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）
- 备注：2026-11-24 只跑了模型输入；图片输入仍只有 2026-10-29 的一次成功与一次失败，见 tripo-v3/smartsegment-image-unrun。

#### `tripo-v3/smartsegment-image-unrun` · response-shape · constructed

- 端点：`POST /mesh/smartsegment`
- 行为：图片输入的智能分割在 2026-11-24 回灌后的形态（normalize 字段、input 回显）沿用模型输入的规则。
- 依据：https://developers.tripo3d.ai/en/docs/mesh-smartsegment（Mesh smartsegment）
- 核对日期：2026-11-24
- 没有真实样本的原因：2026-11-24 的真实一轮没有跑图片输入，回灌后的规则只由模型输入验证过

#### `tripo-v3/decimate-shape` · response-shape · real

- 端点：`POST /mesh/decimate`
- 行为：任务类型 highpoly_to_lowpoly，输出 model_url 与 rendered_image_url。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-decimate.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/decimate-request-echo` · request-validation · real

- 端点：`POST /mesh/decimate`
- 行为：v3.0 降面请求（face_limit 1000、bake、quad false、smart_uv）被受理，轮询在 input 下回显 face_limit、bake、quad、smart_uv 与 original_model_id。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）
- 备注：face_limit 是目标值而非上限：这次真实产物约 1566 三角面，约目标的 1.57 倍；产物字节未入库，这一数字来自运行记录，fake 不复现上浮（decimate.go）。

#### `tripo-v3/decimate-request` · request-validation · constructed

- 端点：`POST /mesh/decimate`
- 行为：来源只能是文生、图生等生成任务，面数与四边面选项的取值和拒绝按官方页校验，回显默认值并按面数交付带贴图的 GLB 或四边面 FBX（decimate.go）。
- 依据：https://developers.tripo3d.ai/en/docs/mesh-decimate（Mesh decimate）
- 核对日期：2026-11-12
- 没有真实样本的原因：来源限制、四边面与越界拒绝没有真实请求过；合法 v3.0 请求的回显见 tripo-v3/decimate-request-echo

#### `tripo-v3/texture` · response-shape · real

- 端点：`POST /models/texture`
- 行为：任务类型 texture_model，输出 model_url 与 rendered_image_url；轮询回显 texture_quality、pbr、bake、delight、texture_alignment、texture_prompt 与 model_version。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-texture.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/convert-shape` · response-shape · real

- 端点：`POST /models/convert`
- 行为：格式转换：任务在 input 下回显请求与 original_model_id。导入模型（URL 或 file_token）的转换对每种格式都报 normalize_scale 与 normalize_translation；按任务 id 指定来源的转换两者都不报。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-convert.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-305-rig-convert.candidate.json`（2026-11-16，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）
- 备注：evidence-305（2026-11-16）的 GLTF/FBX 以 URL 为输入，带 normalize 字段；2026-11-24 的 OBJ（URL）与 STL（file_token）带、按任务 id 的 GLTF 不带。3MF 一轮（evidence-386，按任务 id）也不带，见 convert-3mf-package。

#### `tripo-v3/convert-input-forms` · request-validation · real

- 端点：`POST /models/convert`
- 行为：三种输入都被受理：URL（OBJ，带 bake、fbx_preset、texture_format PNG、texture_size 8192、with_animation）、file_token（STL）与任务 id（GLTF）；轮询的 input 回显请求参数并给出 original_model_id。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）

#### `tripo-v3/convert-request` · request-validation · constructed

- 端点：`POST /models/convert`
- 行为：format 限 GLTF、FBX、USDZ、OBJ、STL、3MF；texture_format、export_orientation、fbx_preset、texture_packaging 取值与类型按官方页校验，texture_packaging 只给 FBX。
- 依据：https://developers.tripo3d.ai/en/docs/models-convert（Models convert）
- 核对日期：2026-11-12
- 没有真实样本的原因：取值层面的拒绝除 GLB 外都没有真实请求过（GLB 的真实文案见 tripo-v3/create-400-1004）

#### `tripo-v3/convert-3mf-package` · artifact-shape · constructed

- 端点：`POST /models/convert`
- 行为：3MF 交付是带 Tripo 供应商命名空间（AIGC 标签）的 ZIP64 包结构（tripo3mf.go），不是通用 3MF 夹具。
- 依据：dev-test 真实运行观测（多视图模型转 3MF，35,952,441 字节）（#386，2026-11-19）
- 核对日期：2026-11-19
- 没有真实样本的原因：API 交换已入库（evidence-386-convert-3mf），交付文件本身只有私有媒体证据，没有入库字节

#### `tripo-v3/convert-url-delay` · other · constructed

- 端点：`POST /models/convert`
- 行为：以 URL 为输入的转换创建延迟应答（真实 47–48 秒，fake 默认 10 ms，可配置）。
- 依据：dev-test 真实运行观测（#305，2026-11-16）
- 核对日期：2026-11-16
- 没有真实样本的原因：wire 样本不记录应答耗时

#### `tripo-v3/pricing-observed` · pricing · real

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/image-to-splat`、`POST /generation/image-to-multiview`、`POST /generation/edit-multiview`、`POST /models/texture`、`POST /mesh/decimate`、`POST /mesh/smartsegment`、`POST /models/convert`、`POST /animations/rig`、`POST /mesh/segment`、`POST /mesh/complete`
- 行为：已真实观测的扣费回显（credits_consumed，从 queued 轮询起即显示）：H 系列文生（detailed、PBR、extreme 贴图）60、图生（纯几何）20、splat 30、多视图 10、编辑多视图 5、texture 10（standard）与 30（extreme + PBR）、decimate 35、segment 40、complete（quick_cap）30、smartsegment 85（图片）/55（模型）、convert 10（URL 输入的 GLTF、FBX、OBJ）与 5（file_token 的 STL、按任务 id 的 GLTF）、rig 25。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-image-to-model.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-text-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-image-to-splat.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-image-to-multiview.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-edit-multiview.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-texture.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-decimate.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-smartsegment-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/tripo-v3-smartsegment-model.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-305-rig-convert.candidate.json`（2026-11-16，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）
- 备注：#626（Catalog revision 2026-12-09.626.1）：tripo/format-conversion/uploaded-glb-to-stl（file_token 的 STL，5）与 tripo/image-to-splat（30）的 native_pricing 基础价取自这里的真实回显（2026-11-24，evidence-577-real-round）；定价页的 Format Convert (Basic) 为 $0.05 与 5 一致，定价页没有 Splat 价格行（2026-12-09 复读），但 Image-to-Splat 端点页（https://developers.tripo3d.ai/en/docs/generation-image-to-splat，2026-12-09 读取）写明每次固定 30 credits，与真实回显一致。

#### `tripo-v3/pricing-table` · pricing · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`、`POST /generation/image-to-splat`、`POST /generation/image-to-multiview`、`POST /generation/edit-multiview`、`POST /models/texture`、`POST /mesh/decimate`、`POST /models/convert`
- 行为：未观测的参数组合（P 系列、其他纹理档位、quad 等）按官方价格表计价（billing.go）；降面按 model 计价：v3.0 三角面 35、v3.0 quad 40、v2.0 30（省略 model 即 v2.0）、v1.0 10（#579，此前一律 35）。
- 依据：https://developers.tripo3d.ai/en/pricing（Pricing）
- 依据：https://developers.tripo3d.ai/en/docs/mesh-decimate（Mesh decimate：model 默认 v2.0 与各版本积分，2026-11-25 复核（#579））
- 依据：https://developers.tripo3d.ai/en/docs/generation-image-to-splat（Image-to-Splat：每次固定 30 credits，2026-12-09 复核（#626））
- 依据：https://developers.tripo3d.ai/en/pricing（Pricing：Retopology 四行（v3.0 Triangle 35、v3.0 Quad 40、v2.0 Smart 30、v1.0 Basic 10），2026-11-25 复核（#579））
- 核对日期：2026-12-04
- 没有真实样本的原因：只有 pricing-observed 所列组合被真实扣费过；P2 价格从未观测
- 备注：2026-11-25 复核：真实样本只有 v3.0 三角面 35（2026-11-24，#577），与文档一致；v2.0、v1.0 与 v3.0 quad 的价格只来自文档。image-to-splat 的 30 积分是 2026-11-24 真实任务报的值，价格页没有 splat 价格，文档无法确认。其余已列价格与价格页一致。 2026-12-04 复核（#837）：定价页（H 文生 10/20、图生与多视图 20/30、加价 HD +10、8K +20、详细几何 +20、quad +5、smart_low_poly +10、generate_parts +20，转换、降面、纹理、分割、补全、绑骨、重定向、图转多视图、编辑多视图各行）与 v3.1、P2 模型页（P2 100/110/120/130）逐项核对，与 billing.go 一致，无需改价；fast 贴图与 standard 同价。页面没有列 P1 基础价与 P2 quad 是否加价，fake 对 P1 不报价、P2 quad 不加价。定价页另有 Smart UV（20）与 Splat 的 30 没有价格行：Smart UV 的端点 /mesh/uv Plinth 未接入，不铺路由。 2026-12-09 复核（#626）：定价页仍没有 Splat 价格行，但 Image-to-Splat 端点页（https://developers.tripo3d.ai/en/docs/generation-image-to-splat）写明每次固定 30 credits，与 2026-11-24 的真实回显一致，上文“文档无法确认”不再成立；见 tripo-v3/pricing-observed 备注。

#### `tripo-v3/retarget-pricing` · pricing · constructed

- 端点：`POST /animations/retarget`、`GET /tasks/{task_id}`
- 行为：retarget 的 credits_consumed 按每个动画 10 计（billing.go creditsRetargetPerAnimation）；Catalog 的 tripo/processing/animation 自 #626 起按同一价格声明 native_pricing（tripo.credit，base_amount 10，一次一个动作，无附加项）。
- 依据：https://developers.tripo3d.ai/en/pricing（Pricing：Animation Retarget 10 / animation，2026-11-30 复核（#626））
- 核对日期：2026-11-30
- 没有真实样本的原因：入库的 retarget 样本（tripo-v3-animation.candidate.json）里 credits_consumed 为 0，没有可引用的真实扣费回显；2026-11-24 的真实一轮（real-round-567）没有跑 retarget

#### `tripo-v3/processing-export-pricing` · pricing · constructed

- 端点：`POST /models/texture`、`POST /animations/rig`、`POST /models/convert`、`GET /tasks/{task_id}`
- 行为：Catalog 的 tripo/processing/texture、rigging、rigging-v3 自 #626 起按 native_pricing 声明（tripo.credit）：贴图固定 extreme（8K Ultra）基础 30，绑骨基础 25；导出固定 PNG（非上游默认 JPEG），每个导出都按进阶转换 10 计，用 output_formats 的 selection 计价（贴图 5 个导出、绑骨 GLB 与 FBX 2 个），额外上限 50 / 20，总价 80 / 45，与旧 cost 声明一致。fake 的 credits_consumed 按 billing.go 同口径（creditsTexture + creditsTextureUltra、creditsRig、creditsConvertAdvanced）。
- 依据：https://developers.tripo3d.ai/en/pricing（Pricing：Texture (8K Ultra) 30、Auto Rig 25、Format Convert (Advanced) 10（texture_format 等非默认值即按进阶计），2026-11-30 复核（#626））
- 核对日期：2026-11-30
- 没有真实样本的原因：单项价格在 tripo-v3/pricing-observed 的真实样本里出现过（texture extreme + PBR 30、rig 25、URL 输入的 convert 10），但没有一次完整的贴图或绑骨步骤（基础加全部 PNG 导出）的真实扣费合计；PNG 导出按进阶计来自价格页的触发条件，没有按 texture_format=PNG 单独观测过

#### `tripo-v3/geometry-export-pricing` · pricing · constructed

- 端点：`POST /mesh/decimate`、`POST /mesh/segment`、`POST /mesh/complete`、`POST /mesh/smartsegment`、`POST /models/convert`、`GET /tasks/{task_id}`
- 行为：Catalog 的 tripo/geometry/decimate-triangle、segment、complete、quick-cap、smartsegment-image、smartsegment-model 自 #626（2026-12-02 批）起按 native_pricing 声明（tripo.credit），去掉旧 cost/cost_policy：基础价分别为 35、40、50、30、85、55；导出的 texture_format 固定为 PNG（非上游默认），每个导出按进阶转换 10，用 output_formats 的 selection 计价（降面 6 个导出、其余 5 个），额外上限 60 / 50，总价 95、90、100、80、135、105，与旧 cost 一致；revision 2026-12-02.626.1。fake 的 credits_consumed 按 billing.go 同口径。
- 依据：https://developers.tripo3d.ai/en/pricing（Pricing：Retopology v3.0 Triangle 35、Mesh Segmentation 40、Mesh Completion 50、Quick Cap 30、Smart Segmentation 图片 85 / 模型 55、Format Convert (Advanced) 10（页面按美元列价，仓库按 1 credit = $0.01 记），2026-12-02 复核（#626））
- 核对日期：2026-12-02
- 没有真实样本的原因：这批没有发起真实调用（3D 只用 fake）。单项价格在 tripo-v3/pricing-observed 的真实样本里出现过（decimate 35、segment 40、quick_cap 30、smartsegment 85 / 55、URL 输入的 convert 10），但没有一次完整几何步骤（基础加全部 PNG 导出）的真实扣费合计；complete 的 50 只来自价格页

#### `tripo-v3/rig-check-pricing` · pricing · constructed

- 端点：`POST /animations/rig-check`、`GET /tasks/{task_id}`
- 行为：rig-check（animate_prerigcheck）不计费，fake 的 credits_consumed 为 0（billing.go）；Catalog 的 tripo/processing/rig-check 自 #626 起声明 native_pricing（tripo.credit，base_amount 0，无附加项），公开报价是明确的 0。
- 依据：https://developers.tripo3d.ai/en/pricing（Pricing：Rig Check Free，2026-11-30 复核（#626））
- 核对日期：2026-11-30
- 没有真实样本的原因：入库样本 tripo-v3-rig-check.candidate.json 的 credits_consumed 为 0，与免费一致，但同 retarget 样本一样无法区分「免费」与「扣费回显缺失」，不作为真实扣费证据

#### `tripo-v3/rate-limit-concurrency` · rate-limit-concurrency · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`、`POST /generation/image-to-splat`、`POST /generation/image-to-multiview`、`POST /generation/edit-multiview`、`POST /animations/rig-check`、`POST /animations/rig`、`POST /animations/retarget`、`POST /mesh/segment`、`POST /mesh/complete`、`POST /mesh/smartsegment`、`POST /mesh/decimate`、`POST /models/texture`、`POST /models/convert`
- 行为：请求限流 429/code 1007 带 X-RateLimit-* 头；分类并发池（H 10 / P 5、图像 1、动画 10、模型处理 5、网格 10）满时创建答 429/code 2000 与 Retry-After（#468）。作业在轮询答出终态时让出位置；连续 120 秒没有被轮询（从受理或最近一次轮询算起）也视为已自己跑完，让出位置并解冻积分（#1436）。
- 依据：https://developers.tripo3d.ai/en/docs/rate-limits（Rate limits）
- 依据：https://developers.tripo3d.ai/en/docs/error-handling（Error handling）
- 依据：https://developers.tripo3d.ai/en/docs/rate-limits（Rate limits：响应头与并发池，2026-11-25 复核（#579））
- 核对日期：2026-12-04
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本；2026-11-24 的真实一轮与免费探测都没有触发 1007 或 2000
- 备注：2026-11-25 复核（#579）：rate-limits 页写每个响应都带 X-RateLimit-Limit、X-RateLimit-Remaining、X-RateLimit-Reset，fake 只在 1007 答复上带（rate-limit-no-retry-after 场景三个都不带），未建模：录制器不保存响应头，真实非 429 响应是否带这些头没有样本；给每个响应加头会让刻意不带头的 429 场景也带上 Reset，改变 Adapter 回退路径的测试前提。任务类别到并发池的映射（哪些端点归哪个池）文档无法确认。 2026-12-04 复核（#837）：rate-limits 页的分类并发表（H 10、P 5、图像生成 1、动画 10、模型处理 5〔texture、format-convert、refine〕、网格操作 10〔segmentation、completion、retopology〕）与 fake 一致，超限答 429/code 2000 与 Retry-After 也一致。 2026-12-25（#1436）：真实作业不依赖轮询，会自己跑完并让出位置；fake 的作业只随轮询推进，平台取消后不再轮询，原先会一直占着位置。120 秒是构造值：官方页没有写作业时长，也没有真实样本；取值远大于 Plinth 的 2 秒轮询间隔，正常轮询的作业不受影响。与真实的差异：到时只影响并发池与冻结积分，不改轮询答复，之后再轮询仍从原进度继续（未到终态前重新占位），以它为来源的后续请求仍按未完成处理。

#### `tripo-v3/fault-scenarios` · error-code-and-text · constructed

- 端点：`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/multiview-to-model`、`POST /generation/image-to-splat`、`POST /generation/image-to-multiview`、`POST /generation/edit-multiview`、`POST /animations/rig-check`、`POST /animations/rig`、`POST /animations/retarget`、`POST /mesh/segment`、`POST /mesh/complete`、`POST /mesh/smartsegment`、`POST /mesh/decimate`、`POST /models/texture`、`POST /models/convert`
- 行为：余额不足、Key 额度、5xx、超时、丢响应、受理后 502、畸形请求体 400/code 1003、未知来源任务 404/code 2001，以及业务码 2008、2015、2018、2002、4001 与创建拒绝 2006、2007，复用真实错误信封。
- 依据：https://developers.tripo3d.ai/en/docs/error-handling（Error handling）
- 依据：https://developers.tripo3d.ai/en/docs/error-handling（Error handling：错误码集合与 fake 一致，2026-11-25 复核（#579））
- 核对日期：2026-11-25
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本
- 备注：2015「version has been deprecated」不是退役模型名的真实答复：2026-11-24 的免费探测里退役的 v2.0-20240919 得到的是 1004（见 tripo-v3/create-400-1004），fake 已删除按退役名单答 2015 的规则，2015 只剩按文档构造的注入。

#### `tripo-v3/real-round-567` · other · real

- 端点：`POST /files`、`GET /tasks/{task_id}`、`POST /generation/text-to-model`、`POST /generation/image-to-model`、`POST /generation/image-to-splat`、`POST /animations/rig`、`POST /mesh/segment`、`POST /mesh/complete`、`POST /mesh/smartsegment`、`POST /mesh/decimate`、`POST /models/texture`、`POST /models/convert`
- 行为：2026-11-24 经 Plinth 的 Tripo 公开任务 API 全功能真实一轮：入库的最小集（12 个任务）的任务类型、状态词、output 键、input 回显与 credits_consumed 与 fake 一致（real_round_577_test.go 用录到的创建请求逐个比对）。
- 样本：`internal/testutil/fakeupstream/tripo/v3/testdata/evidence-577-real-round.candidate.json`（2026-11-24，captured，app_revision `b705f2032096c5c90cbbd180ead4f592dbf6b4ee`，catalog_revision `unknown`）
- 备注：整轮 17 个功能、按报价扣 855 积分来自运行报告；样本只保留 12 个任务（合计 345 积分），其余功能（rig-check、retarget、多视图、编辑多视图、图片智能分割等）的这一轮结果未入库。

### `openai/v1`

#### `openai-v1/models-list` · response-shape · real

- 端点：`GET /models`
- 行为：模型列表结构，以及网关对缺少 Key 的 text/plain 401。
- 样本：`internal/testutil/fakeupstream/openai/v1/testdata/openai-v1.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `openai-v1/models-invalid-key` · error-code-and-text · constructed

- 端点：`GET /models`、`POST /chat/completions`
- 行为：invalid-key 场景答 OpenAI ErrorResponse 形态的 401（code invalid_api_key）。2026-11-25 复核：error-codes 指南只写 401 的原因，不给 code 名，invalid_api_key 是否为官方 code 文档无法确认，行为不变。
- 依据：https://github.com/openai/openai-openapi/blob/master/openapi.yaml（ErrorResponse schema）
- 依据：https://developers.openai.com/api/docs/guides/error-codes（Error codes）
- 核对日期：2026-11-25
- 没有真实样本的原因：网关对错误 Key 的应答只录到 text/plain 形态

#### `openai-v1/chat-shape` · response-shape · real

- 端点：`POST /chat/completions`
- 行为：非流式、SSE 流式、tool_calls 与 reasoning_content 的结构；2026-11-23 的五次补全是所有文本补全的模板（usage 带 prompt_tokens_details.text_tokens，没有 system_fingerprint）。
- 样本：`internal/testutil/fakeupstream/openai/v1/testdata/openai-v1.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/openai/v1/testdata/openai-v1-chat-2026-11-23.candidate.json`（2026-11-23，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `openai-v1/chat-model-required` · error-code-and-text · real

- 端点：`POST /chat/completions`
- 行为：缺 model 的 400 model_required（网关信封没有官方的 param，带 path）与缺 Key 的 401。
- 样本：`internal/testutil/fakeupstream/openai/v1/testdata/openai-v1.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `openai-v1/chat-fault-scenarios` · error-code-and-text · constructed

- 端点：`POST /chat/completions`
- 行为：403（text/plain JSON 文本）、404 model-not-found、503 带 Retry-After、429 带 error.quota、messages 为空的 400。 rate-limit 场景答 429 rate_limit_exceeded：官方 error-codes 指南未列出这个 code（指南的限流 code 是 slow_down，见 openai-v1/chat-quota-and-reasoning），保留，2026-11-25 复核。
- 依据：https://platform.openai.com/docs/api-reference/chat/create（Chat create）
- 依据：https://developers.openai.com/api/docs/guides/error-codes（Error codes）
- 核对日期：2026-11-25
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `openai-v1/chat-stream-faults` · state-machine · constructed

- 端点：`POST /chat/completions`
- 行为：[[fake:stream-error]] 以错误帧结束已开始的流，[[fake:stream-cut]] 在 finish_reason 与 [DONE] 前干净断开，[[fake:stream-plain]] 对流式请求答非流式对象（#509）。 2026-11-25 复核：Chat 流内 error 帧的形态，官方文档无法确认，行为不变。
- 依据：https://platform.openai.com/docs/api-reference/chat/create（Chat create（stream））
- 核对日期：2026-11-25
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `openai-v1/chat-model-constraints` · request-validation · constructed

- 端点：`POST /chat/completions`
- 行为：gpt-astra / gpt-6.2-astra 按模型规则拒绝 tools、temperature 与 reasoning_effort none（400 invalid_request_error，#401）。none 的文案按 #608 真实观测的 minimal 拒绝同格式构造（含 Chat 列出的档位）；所有模型拒绝在 param 与 code 之间带网关的 requestid（#608 的 HTTP 应答观测到，2026-11-20 的日志正文是上游侧、没有该键）。
- 依据：网关 2026-11-20 的日志观测（tools、temperature 拒绝）
- 依据：https://developers.openai.com/api/docs/guides/latest-model.md（Latest model guide）
- 依据：https://developers.openai.com/api/docs/models/gpt-6.2-astra.md（gpt-6.2-astra）
- 核对日期：2026-11-25
- 没有真实样本的原因：拒绝只在网关日志里看到，没有入库样本；reasoning_effort none 按文档构造

#### `openai-v1/chat-reasoning-minimal` · request-validation · real

- 端点：`POST /chat/completions`
- 行为：网关上 gpt-astra（解析为 gpt-6.2-astra）在 Chat Completions 上拒绝 reasoning_effort=minimal：HTTP 400 invalid_request_error，param reasoning_effort，code unsupported_value，文案 “Unsupported value: 'reasoning_effort' does not support 'minimal' with this model. Supported values are: 'low', 'medium', 'high', and 'xhigh'.”（Chat 列出的档位没有 max，/v1/responses 的同类拒绝列出 max）；网关在 param 与 code 之间加 requestid。fake 按此拒绝（constraints.go noEffortMinimal 不再只用于 /v1/responses）。
- 样本：`internal/testutil/fakeupstream/openai/v1/testdata/openai-v1-chat-astra-minimal-2026-11-25.candidate.json`（2026-11-25，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `openai-v1/chat-vendor-forms` · response-shape · constructed

- 端点：`POST /chat/completions`
- 行为：#536 的厂商形态：qwen 系列在 finish_reason 之后用空 choices 的末块报 usage（这也是官方 stream_options.include_usage 的形态；默认的 deepseek 形态把 usage 放在 finish_reason 块上，是已观测的网关形态，与官方不同，2026-11-25 注明），[[fake:dsml]] 把工具调用写成 DSML 文本，[[fake:inline-image]] 在 delta.images / message.images 里画图。
- 依据：Model Studio OpenAI 兼容文档（流式 usage）
- 核对日期：2026-11-24
- 没有真实样本的原因：这些形态没有入库样本（deepseek 的 usage 在 finish_reason 块上是已观测形态），待真实一轮

#### `openai-v1/chat-tool-call-request-validation` · request-validation · constructed

- 端点：`POST /chat/completions`
- 行为：#800：请求里回传的 assistant tool_calls 缺 function.name 或为空串、缺 function.arguments，或 tool 消息的 tool_call_id 不对应前面任何调用时，答 400 invalid_request_error（param 指到具体位置，空名 code empty_string、缺字段 code missing_required_parameter、孤立工具结果 param messages.[i].role）；不分模型。文案按官方 invalid-parameter 错误的格式构造。
- 依据：https://platform.openai.com/docs/api-reference/chat/create（Chat create（messages[].tool_calls：id、type、function.name、function.arguments 必填；tool 消息回应前面的 tool_calls））
- 核对日期：2026-12-02
- 没有真实样本的原因：#800 的 400 来自用户反馈表，没有入库的请求与应答样本；文案与 code 按官方错误格式构造

#### `openai-v1/chat-empty-tool-call` · response-shape · constructed

- 端点：`POST /chat/completions`
- 行为：#800：最后一条 user 消息带 [[fake:empty-tool-call]] 且请求带 tools 时，在工具标记的调用之后（没有时单独）再加一个只有 ID 的调用：流里是只带 index 与 id 的分片，非流式是只带 id 与 type 的 tool_calls 项；finish_reason 为 tool_calls。
- 依据：用户反馈表（2026-12-02，#800）：Agent 把空工具调用写入会话（只有调用 ID、没有名称与参数的返回）
- 核对日期：2026-12-02
- 没有真实样本的原因：反馈表没有附带上游原始应答，这个形态按反馈描述构造；真实网关在什么条件下给出它未知

#### `openai-v1/chat-skill-draft` · response-shape · constructed

- 端点：`POST /chat/completions`
- 行为：#548：最后一条 user 消息带 <<<SKILL_REQUEST>>> 定界（Product Schema chat.skills.authoring.user_template 的形状）时，答一个 Skill 草稿 JSON（slug fake-skill-draft、固定 description、apply instruction、要求原文作正文）；要求里的 [[fake:skill-draft {JSON}]] 可覆盖 slug、description、prompt、apply，用来脚本化不合规 slug、画风型或空正文。
- 依据：项目自有的起草提示词形状，非上游契约（chat.skills.authoring（default_catalog.json））
- 核对日期：2026-11-25
- 没有真实样本的原因：这是 Plinth 自己的请求约定，上游没有对应行为；真实模型的草稿质量按用户决定不做评测

#### `openai-v1/chat-tool-results-echo` · response-shape · constructed

- 端点：`POST /chat/completions`、`POST /responses`
- 行为：#630/#632：最后一条消息是工具结果、且最后一条 user 消息带 [[fake:echo-tool-results]] 时，答 "tool-results: " 加该 user 消息之后全部工具消息文本的 JSON 数组（Responses 读 function_call_output）；调用工具的那一轮仍是调用，没有标记仍答固定文字。浏览器验收读不到 fake 控制面，用它从对话回复里核对工具交回给模型的内容（拒绝文案、检查结果的语言）。
- 依据：fake 自有的请求约定，非上游契约（ToolResultsEchoMarker（internal/testutil/fakeupstream/openai/v1/fake.go））
- 核对日期：2026-11-26
- 没有真实样本的原因：这是只供验收脚本用的 fake 约定，上游没有对应行为

#### `openai-v1/chat-image-refusals` · error-code-and-text · constructed

- 端点：`POST /chat/completions`、`POST /responses`
- 行为：图片输入按模型规则拒绝：qwen 宽或高不大于 32、fake-text-only 不收图、[[fake:image-refusal:KIND]] 的尺寸/大小/格式/张数/不支持。Responses 线上（构造，无样本）尺寸过小、文件过大、格式不支持分别用官方 ResponseError.code 枚举名 image_too_small、image_file_too_large、invalid_image_format（2026-11-25），张数与不支持仍为 invalid_value；Chat 线上沿用网关观测信封 invalid_parameter_error 不变。
- 依据：2026-11-23 观测到的 qwen 拒绝体（宽高下限）
- 依据：#253 的不收图文案
- 依据：https://github.com/openai/openai-python/blob/main/src/openai/types/responses/response_error.py（ResponseError.code）
- 核对日期：2026-11-25
- 没有真实样本的原因：qwen 的拒绝体只在观测中出现，未入库；大小、格式、张数按厂商风格构造

#### `openai-v1/chat-quota-and-reasoning` · error-code-and-text · constructed

- 端点：`POST /chat/completions`
- 行为：[[fake:quota:CODE]] 按连接 error_mapping 声明的配额码答 429；限流有两个 code，都带 Retry-After：slow_down（type rate_limit_error，官方 error-codes 指南的限流 code，2026-11-25 新增）与 rate_limit_exceeded（指南未列出，保留）。deepseek 拒绝 low/high/max 之外的 reasoning_effort；[[fake:strict-reasoning]] 切换 reasoning_content 的严格读法：文档字面支持严格读法（工具调用对话的“后续所有请求”都要回传，包括没有调用工具的轮次），真实 API 是否执行未观测，默认仍为窄读法。
- 依据：https://api-docs.deepseek.com/guides/thinking_mode（Thinking mode）
- 依据：https://developers.openai.com/api/docs/guides/error-codes（Error codes（2026-11-25 复核））
- 核对日期：2026-11-25
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `openai-v1/responses-shape` · response-shape · constructed

- 端点：`POST /responses`
- 行为：Responses API（#401）：流式工具调用、文本、并行调用、xhigh 推理项、input_image、非流式响应、strict false 的工具 schema、重放推理项，以及按字节对齐的 400。 缺 input 答 400 missing_required_parameter、非流式 failed 响应答 HTTP 200：2026-11-25 复核，官方文档无法确认，行为不变。
- 依据：https://platform.openai.com/docs/api-reference/responses/create（Responses create）
- 依据：2026-11-20 两次网关探测的手工脱敏摘录（internal/testutil/fakeupstream/openai/v1/testdata/responses-2026-11-20.sample.json）
- 核对日期：2026-11-25
- 没有真实样本的原因：探测结果不是 wirefixture candidate（手工脱敏，部分由非流式响应补全），不能按 real 计

#### `openai-v1/responses-unsampled-events` · state-machine · constructed

- 端点：`POST /responses`
- 行为：response.incomplete、response.failed、流内 error 事件、response.refusal.delta 与 response.refusal.done（[[fake:refusal]]：message 项的内容块为 {type: refusal, refusal}，delta/done 事件字段为 content_index、delta 或 refusal、item_id、output_index、sequence_number，按官方事件类型构造，2026-11-25 补上；此前登记表声称有而代码没有）、推理摘要事件与推理项后无后继项的 400。超长流行：行长界限是 Plinth Adapter 自己的 ScannerMaxBytes 设置，不是上游契约；2026-11-26 起 fake 只在 openai-v1/responses-self-image 与 openai-v1/responses-empty-completion 两种观察到的应答里产生超过 1 MiB 的行，其余超长行仍由 Adapter 测试的脚本化 handler 构造。incomplete 流在截断项后不发 .done 事件：官方文档无法确认，行为不变。
- 依据：https://platform.openai.com/docs/api-reference/responses/create（Responses streaming events）
- 依据：https://github.com/openai/openai-python/blob/main/src/openai/types/responses/response_refusal_delta_event.py（ResponseRefusalDeltaEvent）
- 依据：https://github.com/openai/openai-python/blob/main/src/openai/types/responses/response_refusal_done_event.py（ResponseRefusalDoneEvent）
- 核对日期：2026-11-25
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `openai-v1/responses-quota-429` · error-code-and-text · real

- 端点：`POST /responses`
- 行为：网关日配额耗尽答 HTTP 429：error.code 与 error.type 为 quota_exceeded，另带嵌套 quota 对象；quota-exceeded 场景复用此信封。
- 样本：`internal/testutil/fakeupstream/openai/v1/testdata/openai-v1-quota-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `openai-v1/responses-self-image` · response-shape · constructed

- 端点：`POST /responses`
- 行为：#638：[[fake:self-image]] 让 gpt-astra 在请求没声明 image_generation 工具时自己画图：先一个 reasoning 项，再一个 image_generation_call 项，没有 message 也没有 function_call（请求里的工具标记被忽略）。流内依次为该项的 response.output_item.added、response.image_generation_call.in_progress、.generating、.completed、response.output_item.done，再 response.completed。来源：2026-11-26 formal-test 真实运行观察（脱敏结构），确证的部分：三个 image_generation_call 进度事件类型；输出项 {type: image_generation_call, status, result}，result 是几 MB 的 base64 PNG；response.completed 的 tools 在请求自带工具之后回显 {type: image_generation, background: auto, model: gpt-image-2.6-sunburst, moderation: auto, n: 1, output_compression: 100, output_format: png, quality: auto, size: auto}；tool_usage 含 image_gen 的 token 计数与 web_search.num_requests 0；整条响应 6～9 MB、终结事件行超过 Plinth 1 MiB 行长上限。构造部分：项 id（ig_ 加 50 字符）、进度事件的 item_id 与 output_index、image_gen 的具体 token 数、没有 partial_image 事件、created/in_progress 响应对象也回显该工具、added 项的 result 为 null，以及图本身（fake 图按 picture-bytes 选择器或默认 3,000,000 字节 PNG 填充，done 项与终结事件合计约 8 MB）。真实一轮 80～125 秒：fake 默认不等待，[[fake:self-image:<毫秒>]] 或 X-Fake-Delay-Millis 在 .completed 前等待（上限 180 秒，客户端断开即停）。回归：fakeupstream openai/v1 的 observed_1126_test、openairesponses 的 fake_observed_1126_test（ErrInlineImageOutput、读到首个迹象即断流、经 agents.Retrying 只发一次）、chat 的 empty_reply_fake_638_test（回合以 inline_image 结束）。所画的图按请求内容（model 与 input）加确定性标记，不同请求字节不同、同一请求字节相同（#720，构造）。
- 依据：2026-11-26 formal-test 真实运行观察（脱敏结构）（PROD 网关与 Plinth 日志，只读核对，不含密钥与用户内容）
- 依据：https://platform.openai.com/docs/api-reference/responses/create（Responses streaming events（image_generation_call））
- 核对日期：2026-11-26
- 没有真实样本的原因：来源：2026-11-26 formal-test 真实运行观察（脱敏结构），没有做 wire 采集，没有入库的 wirefixture 样本，按规则只能记 constructed

#### `openai-v1/responses-empty-completion` · state-machine · constructed

- 端点：`POST /responses`
- 行为：#638：[[fake:empty-completion]] 答一条只有 reasoning 项（带 encrypted_content）的流，response.completed 行超过 1 MiB 行长上限，读法跳过该行的 Adapter 拿不到 usage；没有 message 也没有 function_call。X-Fake-Fail-Times: n 时同一 API Key 只有前 n 次为空，之后按常规答文字，用来区分有界重试后仍为空与重试恢复。来源：2026-11-26 formal-test 真实运行观察（脱敏结构），确证的部分：输出项只有 reasoning（含 encrypted_content）、终结事件行太长被 Plinth 跳过、因此无 usage、没有 message/function_call。构造部分：终结行变长的原因（fake 把最终 reasoning 项的 encrypted_content 填充到 2 MiB；真实行的主体日志没记录）、done 项不超长、usage 照常放在终结行里。回归：observed_1126_test、openairesponses 的 fake_observed_1126_test（空完成、经 agents.Retrying 重发一次后仍空，或第二次恢复为文字）、chat 的 empty_reply_fake_638_test（回合以 empty_response 结束，共 2 次请求）。
- 依据：2026-11-26 formal-test 真实运行观察（脱敏结构）（PROD 网关与 Plinth 日志，只读核对，不含密钥与用户内容）
- 核对日期：2026-11-26
- 没有真实样本的原因：来源：2026-11-26 formal-test 真实运行观察（脱敏结构），没有做 wire 采集，没有入库的 wirefixture 样本，按规则只能记 constructed

#### `openai-v1/chat-data-inspection` · error-code-and-text · constructed

- 端点：`POST /chat/completions`
- 行为：百炼（DashScope 兼容 chat completions）内容审核：[[fake:data-inspection]] 在带图片的流式请求上答 HTTP 200 的 SSE，唯一一帧为 {"error":{"code":"data_inspection_failed","param":null,"message":"Output data may contain inappropriate content.","type":"data_inspection_failed"},"id":"chatcmpl-<uuid>"}；同一请求去掉图片则按常规作答。来源：2026-11-26 formal-test 真实运行观察（脱敏结构），确证的部分：HTTP 200、帧内 error 的四个成员与文案、顶层 id 的 chatcmpl- 前缀、带图请求约 3～9 秒后报出、去图重试正常。构造部分：错误帧前没有任何内容块、帧后直接结束流不发 [DONE]、uuid 值、等待时长（默认不等，X-Fake-Delay-Millis 指定，上限 30 秒）；非流式请求不受影响（未观测）。回归：observed_1126_test、openaicompatible 的 data_inspection_fake_test（读成 ContentRejection 而非瞬时故障、经 agents.Retrying 不重发、去图后得到常规回复；去图重试本身由 orchestrator streamAgent 的 pictureRefusalContent 分支执行）。
- 依据：2026-11-26 formal-test 真实运行观察（脱敏结构）（PROD 网关与 Plinth 日志，只读核对，不含密钥与用户内容）
- 依据：internal/agents/upstreamhttp/refusal.go（moderationCodes（data_inspection_failed））
- 核对日期：2026-11-26
- 没有真实样本的原因：来源：2026-11-26 formal-test 真实运行观察（脱敏结构），没有做 wire 采集，没有入库的 wirefixture 样本，按规则只能记 constructed

#### `openai-v1/gateway-quota-mute` · rate-limit-concurrency · constructed

- 端点：`POST /chat/completions`、`POST /responses`
- 行为：#640：[[fake:gateway-mute]] 扮演网关（llms-proxy）额度熔断，带该标记的请求按 API Key 计数：第 1 次答 429 {"error":{"code":"quota_exceeded","type":"quota_exceeded","message":"Quota exceeded (weekly). Limit: $20.00, used: $20.24. Resets at <RFC3339>","quota":{"dimension":"weekly","group_name":…,"limit_usd":20,…}}}；之后每次答网关自己写的 503，交替为 all targets muted until <RFC3339>（静音 1、2、4 分钟，之后保持 4 分钟）与 all targets recovering (half-open probe in flight)。来源：2026-11-26 formal-test 真实运行观察（脱敏结构），确证的部分：429 的 code、文案格式、quota 的 dimension/group_name/limit_usd；随后同目标 503；两段响应片段文案；静音时长 1/2/4 分钟递增。构造部分：503 的信封（error.message 加 type upstream_unavailable，与 internal/app 既有脚本化测试一致）、muted 与 recovering 严格交替、4 分钟封顶、组名 fake-group 与重置时间、type 与 scope/used_usd/resets_at 沿用 2026-11-20 样本信封，以及只有带标记的请求才看到熔断（真实网关对该目标的所有请求熔断）；计数在 fake 进程内不复位。回归：observed_1126_test、openairesponses 的 fake_observed_1126_test（无额度记忆时 503 为瞬时）、internal/app 的 chat_quota_mute_fake_test（默认 Catalog 的 quota_mute 把 429 之后的 muted/recovering 读成同一额度不足，共 4 次请求无重试）。
- 依据：2026-11-26 formal-test 真实运行观察（脱敏结构）（PROD 网关与 Plinth 日志，只读核对，不含密钥与用户内容）
- 依据：internal/testutil/fakeupstream/openai/v1/testdata/openai-v1-quota-2026-11-20.candidate.json（quota_exceeded 信封）
- 核对日期：2026-11-26
- 没有真实样本的原因：来源：2026-11-26 formal-test 真实运行观察（脱敏结构），没有做 wire 采集，没有入库的 wirefixture 样本，按规则只能记 constructed

### `meshy/openapi-v1`

#### `meshy-openapi-v1/balance` · response-shape · real

- 端点：`GET /balance`
- 行为：余额查询结构，值固定。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-text-to-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/errors-400-401-404` · error-code-and-text · real

- 端点：`GET /balance`、`GET /image-to-3d/{id}`、`POST /image-to-3d`、`POST /remesh`
- 行为：错误体为 {message}：缺 Key 401、非法 id 400、未知任务 404、非法创建请求 400。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-text-to-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：2026-11-25 文档复核：状态码与 {message} 信封一致。

#### `meshy-openapi-v1/assets-route` · artifact-shape · constructed

- 端点：`GET /assets/{task_id}/{name}`
- 行为：产物 CDN 不属于 API；该路由提供任务 URL 指向的固定文件，glb、png、fbx、stl、3mf、obj、mtl、usdz 的 content type 按 2026-11-20 窗口的观测（obj 为 model/obj，usdz 为 application/octet-stream）。
- 依据：https://docs.meshy.ai/en/api/remesh（Remesh：model_urls）
- 核对日期：2026-10-29
- 没有真实样本的原因：产物主机不在 API 样本里，媒体字节按 recipe 替换；content type 来自观测

#### `meshy-openapi-v1/text-to-image-shape` · response-shape · real

- 端点：`POST /text-to-image`、`GET /text-to-image/{id}`
- 行为：text-to-image 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-text-to-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-processing-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/image-to-image-shape` · response-shape · real

- 端点：`POST /image-to-image`、`GET /image-to-image/{id}`
- 行为：image-to-image 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-image-to-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-image-to-image-2026-11-23.candidate.json`（2026-11-23，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/image-to-3d-shape` · response-shape · real

- 端点：`POST /image-to-3d`、`GET /image-to-3d/{id}`
- 行为：image-to-3d 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-image-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-processing-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：2026-10-29 的样本用最便宜的贴图选项；2026-11-20 窗口按 Catalog 默认（贴图与 PBR 开）重采，PBR 贴图为真实。

#### `meshy-openapi-v1/multi-image-to-3d-shape` · response-shape · real

- 端点：`POST /multi-image-to-3d`、`GET /multi-image-to-3d/{id}`
- 行为：multi-image-to-3d 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-multi-image-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-multi-image-to-3d-2026-11-23.candidate.json`（2026-11-23，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：2026-11-23 的样本带 PBR 贴图，轮询回显 geometry_resolution 与 ultra_mode。

#### `meshy-openapi-v1/remesh-shape` · response-shape · real

- 端点：`POST /remesh`、`GET /remesh/{id}`
- 行为：remesh 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-remesh.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-processing-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/convert-shape` · response-shape · real

- 端点：`POST /convert`、`GET /convert/{id}`
- 行为：convert 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-convert.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-processing-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/retexture-shape` · response-shape · real

- 端点：`POST /retexture`、`GET /retexture/{id}`
- 行为：retexture 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-retexture.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-processing-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：2026-11-20 窗口按 Catalog 默认重采，PBR 贴图为真实。

#### `meshy-openapi-v1/rigging-shape` · response-shape · real

- 端点：`POST /rigging`、`GET /rigging/{id}`
- 行为：rigging 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-rigging.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-processing-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：成功的 rig 回 result.basic_animations 六个片段（2026-11-20）。

#### `meshy-openapi-v1/animations-shape` · response-shape · real

- 端点：`POST /animations`、`GET /animations/{id}`
- 行为：animations 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-animation.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-processing-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/uv-unwrap-shape` · response-shape · real

- 端点：`POST /uv-unwrap`、`GET /uv-unwrap/{id}`
- 行为：uv-unwrap 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-uv-unwrap.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/uv-unwrap-face-limit` · request-validation · constructed

- 端点：`POST /uv-unwrap`
- 行为：UV 展开的来源任务（input_task_id）交付的模型超过 40000 面时，创建即答 HTTP 400 {message}，不建任务。fake 用 core.facesOf 估算来源面数（请求的 target_polycount，四边面按两倍三角面，未指定时 30000），所以只有来源请求了超过 40000 面的 target_polycount（或四边面超过 20000）才触发。这是回归表 R-829-1「一步 3D 加工失败」的替身：fake 没有真正按体积失败的加工，用这条创建期 400 造出加工步骤失败。
- 依据：https://docs.meshy.ai/en/api/uv-unwrap（UV Unwrap 支持最多 40,000 面的网格，更大的模型返回 400，建议先 Remesh 降面；POST 的 400 列出「face count exceeded」（2026-11-04 首次核对，#93；2026-12-08 复核页面，与 core.MaxUVUnwrapFaces 一致））
- 核对日期：2026-12-08
- 没有真实样本的原因：没有向真实上游发起过面数超限的 UV 展开请求（3D 不做真实调用，样本里的 UV 展开都是未超限的成功任务）；页面写了上限 40,000 面与 400 状态码，没有写错误文案原文与四边面的计数口径，这两项见 meshy-openapi-v1/uv-unwrap-face-limit-text

#### `meshy-openapi-v1/uv-unwrap-face-limit-text` · error-code-and-text · gap

- 端点：`POST /uv-unwrap`
- 行为：三处没有官方依据：（1）fake 答的 message「The input model exceeds the maximum of 40,000 faces. Run Remesh first to reduce the face count.」是构造的，页面没有写文案原文；（2）超限按三角面计、四边面计两倍，页面只写 faces；（3）fake 只在来源是 input_task_id 时检查面数，model_url 来源不检查（页面对 model_url 另写超过 100 MB 且 1000 万面以上答 400，未建模）。
- 依据：https://docs.meshy.ai/en/api/uv-unwrap（上限与 400 的说明，没有错误文案与计数口径（2026-12-08 复核））
- 核对日期：2026-12-08
- 计划：3D 不做真实调用，不为此申请真实 UV 展开请求；Issue 声明「真实调用」小节允许走真实、取得当次同意时，才用一次最低规格（来源超 40000 面的最小例）取回真实文案与计数口径，按「真实结果回灌 fake」补进 fake，并把本条与 meshy-openapi-v1/uv-unwrap-face-limit 改为 real。
- Issue：#870

#### `meshy-openapi-v1/resize-shape` · response-shape · real

- 端点：`POST /resize`、`GET /resize/{id}`
- 行为：resize 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-resize.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-processing-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/print-analyze-shape` · response-shape · real

- 端点：`POST /print/analyze`、`GET /print/analyze/{id}`
- 行为：print/analyze 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-print-analyze.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-processing-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：报告的 printability._version 键不能进样本（策略键须以字母或数字开头），fake 补回。

#### `meshy-openapi-v1/print-multi-color-shape` · response-shape · real

- 端点：`POST /print/multi-color`、`GET /print/multi-color/{id}`
- 行为：print/multi-color 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-print-multi-color.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/text-to-motion-shape` · response-shape · real

- 端点：`POST /text-to-motion`、`GET /text-to-motion/{id}`
- 行为：text-to-motion 的创建信封（202，{result}）与 IN_PROGRESS → SUCCEEDED 轮询体结构；引擎以最新样本为模板。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-text-to-motion.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/delete` · response-shape · real

- 端点：`DELETE /text-to-image/{id}`、`DELETE /image-to-image/{id}`、`DELETE /image-to-3d/{id}`、`DELETE /multi-image-to-3d/{id}`、`DELETE /remesh/{id}`、`DELETE /convert/{id}`、`DELETE /retexture/{id}`、`DELETE /rigging/{id}`、`DELETE /animations/{id}`、`DELETE /uv-unwrap/{id}`、`DELETE /resize/{id}`、`DELETE /print/analyze/{id}`、`DELETE /print/multi-color/{id}`、`DELETE /text-to-motion/{id}`
- 行为：删除任务答 HTTP 200，没有 JSON 体；14 个任务族都有真实删除样本。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-delete.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-text-to-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-image-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-text-to-motion.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/delete-running-409` · error-code-and-text · constructed

- 端点：`DELETE /text-to-image/{id}`、`DELETE /image-to-image/{id}`、`DELETE /image-to-3d/{id}`、`DELETE /multi-image-to-3d/{id}`、`DELETE /remesh/{id}`、`DELETE /convert/{id}`、`DELETE /retexture/{id}`、`DELETE /rigging/{id}`、`DELETE /animations/{id}`、`DELETE /uv-unwrap/{id}`、`DELETE /resize/{id}`、`DELETE /print/analyze/{id}`、`DELETE /print/multi-color/{id}`、`DELETE /text-to-motion/{id}`
- 行为：删除运行中（IN_PROGRESS）任务答 409，文案取 Text to 3D 页 DELETE 的原文 "Task is IN_PROGRESS and cannot be deleted."（#579）。
- 依据：https://docs.meshy.ai/en/api/errors（Errors）
- 依据：https://docs.meshy.ai/en/api/text-to-3d（Delete：409）
- 核对日期：2026-11-25
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `meshy-openapi-v1/poll-pending-canceled` · state-machine · constructed

- 端点：`GET /text-to-image/{id}`、`GET /image-to-image/{id}`、`GET /image-to-3d/{id}`、`GET /multi-image-to-3d/{id}`、`GET /remesh/{id}`、`GET /convert/{id}`、`GET /retexture/{id}`、`GET /rigging/{id}`、`GET /animations/{id}`、`GET /uv-unwrap/{id}`、`GET /resize/{id}`、`GET /print/analyze/{id}`、`GET /print/multi-color/{id}`、`GET /text-to-motion/{id}`
- 行为：PENDING（无 started/finished 时间戳，排队时带 preceding_tasks）与 task-canceled 场景的 CANCELED 轮询体。
- 依据：https://docs.meshy.ai/en/api/image-to-3d（各端点的任务对象字段说明）
- 核对日期：2026-11-25
- 没有真实样本的原因：真实轮询只观测到 IN_PROGRESS 与 SUCCEEDED（rigging 另有 FAILED）
- 备注：2026-11-25 核对：PENDING 下 started_at/finished_at 的形状文档前后不一（v1 写缺省、v2 写 0、v2 创建对象为 null），只有 IN_PROGRESS/SUCCEEDED 的真实样本，文档无法确认，保持不动。

#### `meshy-openapi-v1/rigging-failed-oversize` · state-machine · real

- 端点：`POST /rigging`、`GET /rigging/{id}`
- 行为：约 60 万三角形（30 万面 quad 的 Remesh 来源）的输入在提交时被受理（202，文档写 400），任务运行到约 10% 后以 FAILED、task_error.type=invalid_input 结束。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-rigging.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：采集（2026-10-29）时官方页写的限制是 32 万面；2026-11-25 文档写 38 万三角形以上提交即答 400，2026-12-09（#1063）复核 v1 Rigging 页（input_task_id、model_url）与 v2 文档均写 at most 380,000 triangles（a quad counts as 2）、超过答 400（v2 OpenAPI 原件的 RiggingRequest 两个字段都写该上限、只在 model_url 写 400，input_task_id 超限的 400 见 v2 Rigging 页 llms-full 的参数说明与 Failure modes），与 2026-10-29 实测（受理后 FAILED）不同，保留实测。实测只有约 60 万三角形这一个点，32 万到 38 万之间的行为没有实测，fake 取文档的 38 万，不留 32 万：fake 对超过 380000 三角形的来源复现上述受理后 FAILED、限制以下的来源绑骨成功，这条阈值按文档构造，不是实测。

#### `meshy-openapi-v1/poll-failed-other-kinds` · state-machine · constructed

- 端点：`GET /text-to-image/{id}`、`GET /image-to-image/{id}`、`GET /image-to-3d/{id}`、`GET /multi-image-to-3d/{id}`、`GET /remesh/{id}`、`GET /convert/{id}`、`GET /retexture/{id}`、`GET /rigging/{id}`、`GET /animations/{id}`、`GET /uv-unwrap/{id}`、`GET /resize/{id}`、`GET /print/analyze/{id}`、`GET /print/multi-color/{id}`、`GET /text-to-motion/{id}`
- 行为：rigging 之外各族的 FAILED 轮询体（task-failed 场景），由进行中结构加终态时间戳与 task_error 构造。
- 依据：https://docs.meshy.ai/en/api/errors（Errors）
- 核对日期：2026-11-25
- 没有真实样本的原因：只有 rigging 观测到过 FAILED
- 备注：2026-11-25 复核 task_error 类型与状态集与文档一致。

#### `meshy-openapi-v1/task-failed-charged` · state-machine · constructed

- 端点：`GET /text-to-image/{id}`、`GET /image-to-image/{id}`、`GET /image-to-3d/{id}`、`GET /multi-image-to-3d/{id}`、`GET /remesh/{id}`、`GET /convert/{id}`、`GET /retexture/{id}`、`GET /rigging/{id}`、`GET /animations/{id}`、`GET /uv-unwrap/{id}`、`GET /resize/{id}`、`GET /print/analyze/{id}`、`GET /print/multi-color/{id}`、`GET /text-to-motion/{id}`
- 行为：task-failed-charged 场景（全部任务创建端点，用 X-Fake-Scenario 或 fake- 开头的密钥选择）：任务以 FAILED 结束，失败轮询的 consumed_credits 是该任务的价格，而不是 0；task_error 默认是 server_error，可用 X-Fake-Task-Error 换成其他类型。排队与运行中的轮询同样带价格，那是报价。用来验证上游自报已扣费的失败（#1357）：系统不自动重提，同类步骤等人批准。
- 依据：https://docs.meshy.ai/en/api/errors（Errors：FAILED 任务退回积分）
- 依据：https://docs.meshy.ai/api/v2/tasks（Tasks：consumed_credits 是退款后的实扣积分，失败任务为 0，读不到时为 null；运行中的示例已带价格；没有说明取消任务的取值）
- 核对日期：2026-12-23
- 没有真实样本的原因：没有观测到自报已扣费的失败任务；与官方通则相反，只用来验证防护
- 备注：字段名与价格沿用成功任务的样本；没有标价的任务类型保留样本值。

#### `meshy-openapi-v1/task-timeout-unreported` · state-machine · constructed

- 端点：`GET /text-to-image/{id}`、`GET /image-to-image/{id}`、`GET /image-to-3d/{id}`、`GET /multi-image-to-3d/{id}`、`GET /remesh/{id}`、`GET /convert/{id}`、`GET /retexture/{id}`、`GET /rigging/{id}`、`GET /animations/{id}`、`GET /uv-unwrap/{id}`、`GET /resize/{id}`、`GET /print/analyze/{id}`、`GET /print/multi-color/{id}`、`GET /text-to-motion/{id}`
- 行为：task-timeout-unreported 场景（全部任务创建端点，用 X-Fake-Scenario 或 fake- 开头的密钥选择）：任务以 FAILED 结束，失败轮询的 consumed_credits 是 null；task_error 默认是 timeout，可用 X-Fake-Task-Error 换成其他类型。排队与运行中的轮询带价格，那是报价。用来验证没有说明是否扣费的超时失败（#1360）：系统不自动重提，同类步骤等人批准，用户一步可重试。
- 依据：https://docs.meshy.ai/en/api/errors（Errors：FAILED 任务退回积分）
- 依据：https://docs.meshy.ai/api/v2/tasks（Tasks：consumed_credits 是退款后的实扣积分，失败任务为 0，读不到时为 null；运行中的示例已带价格；没有说明取消任务的取值）
- 核对日期：2026-12-23
- 没有真实样本的原因：没有观测到 consumed_credits 为 null 的失败任务；只用来验证防护
- 备注：null 的含义取自 Tasks 页；其余字段沿用同一状态的失败任务。

#### `meshy-openapi-v1/image-models-request` · request-validation · constructed

- 端点：`POST /text-to-image`、`POST /image-to-image`
- 行为：ai_model 必填且取十一个之一（nano-banana-3 自 2026-12-17 起可用，#1471），aspect_ratio 七值且 3:2、2:3 只给 GPT Image 模型，generate_multi_view 与 aspect_ratio 冲突；图生图接受 1–5 张 reference_image_urls 或成功任务的 input_task_id（任务优先）（#542）。
- 依据：https://docs.meshy.ai/en/api/text-to-image（Text to image）
- 依据：https://docs.meshy.ai/en/api/image-to-image（Image to image）
- 依据：https://docs.meshy.ai/en/api/changelog（2026-12-17：Added Nano Banana 3（2026-12-30 读取，#1471））
- 核对日期：2026-12-30
- 没有真实样本的原因：拒绝从未向真实 API 请求过，拒绝文案为构造
- 备注：2026-11-25 复核与 Text to image、Image to image 页一致。2026-12-30 复读：新增 nano-banana-3，参数与 nano-banana-2-1 相同（Changelog 2026-12-17）；页面拒绝 3:2、2:3 的名单没写到它，但写明这两个比例只给 GPT Image 模型，fake 按后者拒绝。

#### `meshy-openapi-v1/image-to-3d-request` · request-validation · constructed

- 端点：`POST /image-to-3d`、`POST /multi-image-to-3d`
- 行为：geometry_resolution 2k/4k 与模型的组合、texture_model、4k/8k 贴图与 meshy-6-lite/meshy-n1（定价表 NS 格读作 400）、meshy-n1 不配 PBR；多图 1–4 张、不收 4k、texture_image_urls 的互斥（core.ImageTo3DRequestError，#542）。2026-11-25 起两图共用 core.textureOptionError（#579）：image_enhancement 不配 meshy-6-lite（单图另不配 smart-topology），texture_model meshy-n1 不配 texture_prompt、remove_lighting true 与重拓扑后的 quad，remove_lighting 不配 meshy-6-lite 默认纹理模型（单图另不配 smart-topology）；单图 surface_mode 只收 organic、hard。
- 依据：https://docs.meshy.ai/en/api/image-to-3d（Image to 3D）
- 依据：https://docs.meshy.ai/en/api/multi-image-to-3d（Multi-image to 3D）
- 依据：https://docs.meshy.ai/en/api/pricing（Pricing）
- 核对日期：2026-11-25
- 没有真实样本的原因：组合拒绝没有真实请求过
- 备注：单图 enable_pbr true 配 should_texture false 的 400 已有真实样本，见 real 条目 image-to-3d-pbr-without-texture（#581）。

#### `meshy-openapi-v1/multi-image-front-first` · other · constructed

- 端点：`POST /multi-image-to-3d`
- 行为：官方说明 image_urls 收 1 到 4 张，用 meshy-7.5、meshy-7.1 或 latest 时第一张当正面、其余顺序无所谓；同时给 input_task_id 时以任务为准。fake 不检查顺序，产物也不随顺序变化；它只把每次受理、且没带 input_task_id 的创建里 image_urls 的顺序、每张的 sha256（data URI 按创建校验的口径取 base64 解码后的字节，其他字符串取 URL 文本；非字符串或解不开的 data URI 标 invalid、不带摘要）与请求的 ai_model 记到仅供测试的控制路由 GET/DELETE /fake/control/meshy-multi-image-requests（#752），不改 wire 应答、不留图片字节，供回归断言收到的第一张是正面。
- 依据：https://docs.meshy.ai/en/api/multi-image-to-3d（Multi-image to 3D（image_urls））
- 核对日期：2026-12-02
- 没有真实样本的原因：没有图片内容可区分的真实调用；「首张当正面」的效果要付费 3D 调用才能看到，3D 只用 fake，未申请真实调用
- 备注：官方没写 meshy-6、meshy-6-lite 的顺序规则。meshy-7.5 的依据是 2026-12-24 读的 v2 多图页与 changelog（#1391），v1 页没有重读。控制路由是 fake 的测试观察能力，不是上游契约，也不证明真实上游按此生成。

#### `meshy-openapi-v1/image-to-3d-rich-success` · response-shape · constructed

- 端点：`GET /image-to-3d/{id}`、`GET /multi-image-to-3d/{id}`
- 行为：带多视图、PBR 与 8K 贴图的成功体按文档的贴图字段构造。
- 依据：https://docs.meshy.ai/en/api/image-to-3d（Image to 3D：texture_urls）
- 核对日期：2026-11-08
- 没有真实样本的原因：这些组合的成功体还没有真实运行替换

#### `meshy-openapi-v1/retexture-request` · request-validation · constructed

- 端点：`POST /retexture`
- 行为：text_style_prompt、image_style_url、multiview_image_urls 三选一，multiview 互斥且须显式 meshy-7 或 meshy-n1，风格文本不超过 800 字符；页面 ai_model 枚举外的值（如 meshy-7.1）答 400（core.RetextureRequestError，#542）。
- 依据：https://docs.meshy.ai/en/api/retexture（Retexture）
- 核对日期：2026-11-25
- 没有真实样本的原因：页面没写枚举外取值的结果，待零费用探测定稿
- 备注：2026-11-25 复核与 Retexture 页一致。

#### `meshy-openapi-v1/rigging-request` · request-validation · constructed

- 端点：`POST /rigging`
- 行为：skeleton_template（九种）、include_fingers（不与 texture_image_url 同用）、height_meters（非负）按官方页校验（riggingRequestError）；rig-non-humanoid 场景答文档的 422。2026-11-25 补（#579）：animation_type 只收 biped、quadruped；quadruped 不收 skeleton_template 与 include_fingers true；texture_image_url 非 PNG（data URI 的媒体类型或 URL 扩展名，无扩展名放行）答 400。2026-12-09 补（#1049）：model_url 是扩展名不是 .glb 的 URL 答 400「Only .glb is supported.」（取自页面 Invalid model format 失败说明的后半句，页面没有给出字面错误文案，文案为构造；只判 URL 扩展名，页面没有给出 data URI 的媒体类型写法，data URI 不判）。
- 依据：https://docs.meshy.ai/en/api/rigging（Rigging）
- 依据：https://docs.meshy.ai/en/api/rigging-and-animation（Rigging and animation）
- 依据：https://docs.meshy.ai/en/api/rigging（Quadruped / Failure modes（2026-11-25））
- 依据：https://docs.meshy.ai/en/api/rigging-and-animation（Create a Rigging Task 的 model_url 说明（只收 GLB，URL 至多 400 MB，data URI 至多 100 MB，页面没有给出 data URI 的媒体类型示例）与 400 Invalid model format（2026-12-09 读取，#1049））
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（RiggingRequest 的 model_url 说明：公网 URL 的路径以 .glb 结尾，或 GLB 文件的 data URI（OpenAPI v2，2026-12-09 读取，#1049；Plinth 绑骨自 #945 起走 v2））
- 核对日期：2026-12-09
- 没有真实样本的原因：取值未真实请求过；页面对非 .glb 的 URL 只给失败说明、没有字面错误文案，拒绝文案为构造，没有真实请求验证
- 备注：来源模型的面数上限不在本条：v1 的行为见 meshy-openapi-v1/rigging-failed-oversize（超过 380000 三角形受理后任务 FAILED），v2 的 400 见 meshy-openapi-v2/rigging-source-task-rules；model_url 的模型字节 fake 不解析，不判面数。

#### `meshy-openapi-v1/rigging-quad-fingers` · error-code-and-text · constructed

- 端点：`POST /rigging`
- 行为：四边面拓扑来源任务带 include_fingers 时答 HTTP 400，正文只有 message（riggingSourceError）。
- 依据：dev-test 真实调用观测（#294，2026-11-12）
- 核对日期：2026-11-12
- 没有真实样本的原因：真实调用观测到了，但原始请求与响应没有作为脱敏样本入库

#### `meshy-openapi-v1/motion-request` · request-validation · constructed

- 端点：`POST /animations`、`POST /text-to-motion`
- 行为：动画三种动作来源恰好一个（action_ids 至多 10 个、不重复）；text-to-motion 的 prompt 至多 400 字符、mode 为 prime 或 swift、duration 2–10 秒半秒步进（#542）。2026-11-25 补（#579）：post_process.fps 只收 24、25、30、60（非 change_fps 时忽略、不拒绝）；motion_task_id 配 quadruped 骨骼（来源 rigging 请求的 animation_type）答 400。
- 依据：https://docs.meshy.ai/en/api/animation（Animation）
- 依据：https://docs.meshy.ai/en/api/text-to-motion（Text to motion）
- 核对日期：2026-11-25
- 没有真实样本的原因：拒绝从未向真实 API 请求过
- 备注：action_id 的 rig_type 与骨骼不符答 400 未建模，见 gap 条目 animation-rig-type。

#### `meshy-openapi-v1/resize-request` · request-validation · constructed

- 端点：`POST /resize`
- 行为：resize_height、resize_longest_side、auto_size 恰好一个，否则答文档的 400（resizeRequestError）。resize_height、resize_longest_side 须为大于 0 的数，负值与 0 答 400（#579）。
- 依据：https://docs.meshy.ai/en/api/resize（Resize）
- 核对日期：2026-11-25
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `meshy-openapi-v1/pricing-observed` · pricing · real

- 端点：`GET /text-to-image/{id}`、`GET /image-to-3d/{id}`、`GET /multi-image-to-3d/{id}`、`GET /remesh/{id}`、`GET /convert/{id}`、`GET /retexture/{id}`、`GET /rigging/{id}`、`GET /animations/{id}`、`GET /resize/{id}`
- 行为：2026-11-20 至 23 的真实价格作为断言：nano-banana-pro 9、image-to-3d 4k 几何 2k 贴图 35、多图 2k 几何 2k 贴图 35、retexture 8k 15、remesh 5、rigging 5、动画 3、resize 与 convert 1；价格从第一次轮询起就带上。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-processing-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-multi-image-to-3d-2026-11-23.candidate.json`（2026-11-23，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：2026-11-25 文档复核：价格与 Pricing 页一致。

#### `meshy-openapi-v1/pricing-table` · pricing · constructed

- 端点：`GET /text-to-image/{id}`、`GET /image-to-image/{id}`、`GET /image-to-3d/{id}`、`GET /multi-image-to-3d/{id}`、`GET /remesh/{id}`、`GET /convert/{id}`、`GET /retexture/{id}`、`GET /rigging/{id}`、`GET /animations/{id}`、`GET /uv-unwrap/{id}`、`GET /resize/{id}`、`GET /print/analyze/{id}`、`GET /print/multi-color/{id}`、`GET /text-to-motion/{id}`
- 行为：其余参数组合的 consumed_credits 按官方 Pricing 页随请求计算（core.Credits），失败任务为 0（#542）。
- 依据：https://docs.meshy.ai/en/api/pricing（Pricing）
- 核对日期：2026-11-25
- 没有真实样本的原因：只有上一条所列组合被真实扣费过
- 备注：2026-11-25 复核积分表与 Pricing 页一致。

#### `meshy-openapi-v1/print-analyze-pricing` · pricing · constructed

- 端点：`POST /print/analyze`、`GET /print/analyze/{id}`
- 行为：print/analyze 不计费，fake 的 consumed_credits 为 0（core.Credits，credits_542_test.go）；Catalog 的 meshy/processing/analyze-printability 自 #626 起声明 native_pricing（meshy.credit，base_amount 0，无附加项），公开报价是明确的 0。
- 依据：https://docs.meshy.ai/en/api/pricing（Pricing：3D Printing 表 Analyze Printability Free，2026-11-30 复核（#626））
- 核对日期：2026-11-30
- 没有真实样本的原因：入库样本 meshy-openapi-v1-print-analyze.candidate.json 的 consumed_credits 为 0，与免费一致，但没有账户余额前后对比，不作为真实扣费证据

#### `meshy-openapi-v1/fault-scenarios` · error-code-and-text · constructed

- 端点：`POST /text-to-image`、`POST /image-to-image`、`POST /image-to-3d`、`POST /multi-image-to-3d`、`POST /remesh`、`POST /convert`、`POST /retexture`、`POST /rigging`、`POST /animations`、`POST /uv-unwrap`、`POST /resize`、`POST /print/analyze`、`POST /print/multi-color`、`POST /text-to-motion`
- 行为：403 forbidden（{message}）、余额不足（非 Key 额度）、429、5xx、超时与丢响应；402 API key credit limit reached 沿用 #73 的观测。rigging 与 animations 的 403 用页面文案 "This model type does not support this operation"（#579），其余路由沿用 Errors 页的通用文案。
- 依据：https://docs.meshy.ai/en/api/errors（Errors）
- 依据：#73 的 402 Key 额度观测（未入库）
- 依据：https://docs.meshy.ai/en/api/rigging（403）
- 依据：https://docs.meshy.ai/en/api/animation（403）
- 核对日期：2026-11-25
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本
- 备注：2026-11-25 核对：Errors 页没有给 402 与 429 的示例文案（429 文案的句号沿用 Rate limits 页），文档无法确认，保持不动。

#### `meshy-openapi-v1/rate-limit` · rate-limit-concurrency · constructed

- 端点：`POST /text-to-image`、`POST /image-to-image`、`POST /image-to-3d`、`POST /multi-image-to-3d`、`POST /remesh`、`POST /convert`、`POST /retexture`、`POST /rigging`、`POST /animations`、`POST /uv-unwrap`、`POST /resize`、`POST /print/analyze`、`POST /print/multi-color`、`POST /text-to-motion`
- 行为：rate-limit 场景答 429 与 Retry-After；非终态轮询带 Retry-After: 5。
- 依据：https://docs.meshy.ai/en/api/rate-limits（Rate limits）
- 核对日期：2026-11-25
- 没有真实样本的原因：429 没有在官方 API 上触发；Retry-After: 5 在轮询中已观测，但未单独断言为样本
- 备注：2026-11-25 核对：429 头与 Rate limits 页一致；并发 429 只建模 NoMorePendingTasks，NoMoreConcurrentTasks 未建模。

#### `meshy-openapi-v1/partial-formats` · other · constructed

- 端点：`GET /retexture/{id}`
- 行为：partial-formats 场景：完成的 retexture 不给 STL 与 3MF（D 类补齐恢复的起点）。
- 依据：Catalog：retexture 的 STL、3MF 为可选产物
- 核对日期：2026-11-08
- 没有真实样本的原因：官方 API 从未被观测到少给格式；这是构造的故障

#### `meshy-openapi-v1/webhook-sender` · other · constructed

- 端点：`POST /text-to-image`、`POST /image-to-image`、`POST /image-to-3d`、`POST /multi-image-to-3d`、`POST /remesh`、`POST /convert`、`POST /retexture`、`POST /rigging`、`POST /animations`、`POST /uv-unwrap`、`POST /resize`、`POST /print/analyze`、`POST /print/multi-color`、`POST /text-to-motion`
- 行为：按账号登记的 webhook 收到全部 API 任务的状态更新（webhook.go，#542）。投递体的版本属于 webhook（Webhook.Version，缺省 v1），与创建任务的路由版本无关（#942）：v1 webhook 投递任务所在端点的 v1 任务对象，v2 webhook 投递 v2 任务对象，头 Meshy-Webhook-Version 写明每次投递的形态；因此 v1 路由任务会以 v2 对象到达 v2 webhook，v2 路由任务会以 v1 体（结果在顶层、无 input 与 output）到达 v1 webhook。v1 路由任务的 v2 对象里 output 取其 v1 轮询体的结果键，v2 路由任务的 v1 体由 v2 对象去掉 input、output 构造，官方页面都没有样本。该构造与 2026-11-20 真实 GET 样本（/openapi/v2/text-to-3d 分端点任务体，顶层结果与 input、output 并存）对不上；真实 v1 webhook 投递体的形态没有样本（gap，本条保持 constructed，未与真实对齐）。线上两种形态都安全：真实体若带 output，声明 task_endpoint 的 Offering 读 output.* 由 webhook 完成（TestPerEndpointShapedV1BodyStillCompletesAV2Offering942）；若不带 output，被守卫丢弃，由轮询完成。Creative Lab 在 v2 webhook 上仍投递 v1 体，fake 没有 Creative Lab 类型。
- 依据：https://docs.meshy.ai/en/api/webhooks（Webhooks）
- 依据：https://docs.meshy.ai/api/v2/webhooks（Payload versions、Meshy-Webhook-Version（2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：真实投递需要公网 https 地址并会影响账号下其他应用，未做真实验证
- 备注：2026-11-25 核对：文档要求 webhook 地址为 https，fake 放行 http（webhook.go 自述，供本地测试）；重试间隔文档未给，文档无法确认。

#### `meshy-openapi-v1/t25-image-to-3d` · response-shape · real

- 端点：`GET /image-to-3d/{id}`
- 行为：meshy-t2.5 图生 3D（2k 贴图）的轮询体：IN_PROGRESS → SUCCEEDED，2k 贴图不回显 texture_resolution 与 hd_texture，consumed_credits 15。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-real-round-2026-11-24.candidate.json`（2026-11-24，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：样本只留了这个任务的轮询，创建请求没有入库，模型名来自 #568 的运行记录（轮询体本身不带 ai_model）。该轮询也没有 geometry_resolution，fake 对没给几何的请求沿用模板（#497），这里一致是因为这份样本就是模板，见 meshy-openapi-v1/resolution-echo-unsampled。wire coverage 按 Provider 声明的模型字段（Meshy 为 ai_model）判定 Offering 行（#575），这份样本没有 meta.offering，只进 (scenario) 单元，不计入 meshy-t2.5/image-to-3d。

#### `meshy-openapi-v1/t25-image-to-3d-create` · request-validation · constructed

- 端点：`POST /image-to-3d`
- 行为：ai_model 为 meshy-t2.5 的图生 3D 创建请求被受理，按 meshy-7.1 样本的创建信封答复。
- 依据：smoke-l5-meshy-endpoints.py 经 Plinth 的真实一轮运行记录（运行时录制 462 条，只入库最小集）（#568，2026-11-24）
- 依据：https://docs.meshy.ai/en/api/image-to-3d（Image to 3D）
- 核对日期：2026-11-24
- 没有真实样本的原因：#568 的最小样本没有保留 t2.5 图生 3D 的创建交换
- 纠正 wire coverage：单元 `meshy.v2|image-to-3d|POST /openapi/v1/image-to-3d` 下的 `meshy/meshy-t2.5/image-to-3d`。单元的 real 来自 ai_model 为 meshy-7.1 的样本；矩阵按 ai_model 比较后（#575），meshy-t2.5 的 Offering 行在该单元只取 ai_model 为 meshy-t2.5 的 derived 样本，整行为 partial。入库样本里仍没有 ai_model 为 meshy-t2.5 的真实图生 3D 创建请求。

#### `meshy-openapi-v1/resolution-echo` · response-shape · real

- 端点：`GET /multi-image-to-3d/{id}`、`GET /retexture/{id}`、`POST /retexture`
- 行为：任务对象按请求回显分辨率键：8k 贴图回显 texture_resolution 并置 hd_texture，2k 几何回显 geometry_resolution 并置 ultra_mode（多图）；2k 贴图（retexture）不回显 texture_resolution 与 hd_texture（core 的 shapeResolution）。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-real-round-2026-11-24.candidate.json`（2026-11-24，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/resolution-echo-unsampled` · response-shape · constructed

- 端点：`GET /image-to-3d/{id}`、`GET /multi-image-to-3d/{id}`、`GET /retexture/{id}`
- 行为：4k 贴图同样回显 texture_resolution 并置 hd_texture；请求没给几何时仍按最新模板回显（#497）。
- 依据：https://docs.meshy.ai/en/api/image-to-3d（Image to 3D：texture_resolution 别名）
- 依据：smoke-l5-meshy-endpoints.py 经 Plinth 的真实一轮运行记录（运行时录制 462 条，只入库最小集）（#568，2026-11-24）
- 核对日期：2026-11-24
- 没有真实样本的原因：4k 贴图从未真实请求过，按别名文档构造；未给几何时的默认回显只来自旧模板，#568 没有按此规则核对

#### `meshy-openapi-v1/pricing-568` · pricing · real

- 端点：`GET /image-to-3d/{id}`、`GET /multi-image-to-3d/{id}`、`GET /retexture/{id}`
- 行为：2026-11-24 的真实价格：t2.5 图生 3D（2k 贴图）15、7.1 多图（2k 几何、8k 贴图）40（8k 被受理）、retexture（meshy-7、2k、PBR）10；价格从第一次轮询起就带上。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-real-round-2026-11-24.candidate.json`（2026-11-24，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/pricing-568-unrecorded` · pricing · constructed

- 端点：`GET /text-to-image/{id}`、`GET /image-to-image/{id}`、`GET /remesh/{id}`、`GET /convert/{id}`、`GET /rigging/{id}`、`GET /animations/{id}`、`GET /uv-unwrap/{id}`、`GET /resize/{id}`、`GET /print/analyze/{id}`、`GET /print/multi-color/{id}`、`GET /text-to-motion/{id}`
- 行为：#568 一轮里其余功能的价格与 fake 一致：nano-banana-2 带 pose_mode 的文生图与图生图 6、remesh 5、convert 1、rigging 5、动画 3、uv-unwrap 5、resize 1、print analyze 0、multi-color 10、prime text-to-motion 10。
- 依据：smoke-l5-meshy-endpoints.py 经 Plinth 的真实一轮运行记录（运行时录制 462 条，只入库最小集）（#568，2026-11-24）
- 依据：https://docs.meshy.ai/en/api/pricing（Pricing）
- 核对日期：2026-11-24
- 没有真实样本的原因：这些价格只在运行记录与报告里，最小样本没有保留对应的轮询，登记表不能按 real 计

#### `meshy-openapi-v1/native-quote-626` · pricing · constructed

- 端点：`POST /image-to-3d`、`GET /image-to-3d/{id}`
- 行为：Catalog 自 #626 起为 meshy/meshy-7.1/image-to-3d（#1391 起由同价的 meshy/meshy-7.5/image-to-3d 接替）与 meshy/meshy-t2.5/image-to-3d 声明 native_pricing（meshy.credit）：7.1 与 7.5 基础 20、纹理 +10、开纹理时 8K +5、Ultra 几何（geometry_resolution 不为 standard）+5，同意上限 20；t2.5 基础 5、纹理 +10、开纹理时 8K +5，同意上限 15。附加项都要隐藏参数 authorize_extra_credits 同意；fake 的 consumed_credits 与这份报价同表（core.Credits）。
- 依据：https://docs.meshy.ai/en/api/pricing（Pricing：Text to 3D preview 20、refine 2K/4K 10、8K 15，Ultra 几何 +5（只 latest）；Image to 3D latest 无纹理 20、2K/4K 30、8K 35，t2.5 无纹理 5、2K/4K 15、8K 20，2026-11-30 复核（#626））
- 核对日期：2026-11-30
- 没有真实样本的原因：真实扣费只覆盖 7.1 的 4K 几何配 2K 贴图（35，pricing-observed）与 t2.5 的 2K 贴图（15，pricing-568）；8K 贴图、无纹理、standard 几何的组合没有真实扣费样本

#### `meshy-openapi-v1/native-quote-626-fixed` · pricing · constructed

- 端点：`POST /text-to-image`、`POST /image-to-image`、`POST /remesh`、`POST /rigging`、`POST /animations`、`POST /uv-unwrap`、`POST /resize`、`POST /print/multi-color`、`POST /text-to-motion`
- 行为：Catalog 自 #626（2026-12-02 批）起为 11 个 Meshy 固定价 Offering 声明 native_pricing（meshy.credit，只有基础价，无附加项、无同意参数）：nano-banana-pro 文生图与图生图 9、nano-banana-2 文生图与图生图 6、remesh 5、rigging 5、animation 3（每次一个动作）、uv-unwrap 5、resize 1、multi-color-print 10、prime text-to-motion 10；revision 2026-12-02.626.1。提交时冻结的原生报价即这一个基础价；fake 的 consumed_credits 与之同表（core.Credits）。meshy/processing/convert（1）自 #1081（2026-12-23）起同样声明 native_pricing（meshy.credit，基础 1），自动补齐的上限改按该单位封顶。nano-banana-pro 与 nano-banana-2 的四个 Offering 自 #1471 起删除，换成 nano-banana-3 文生图与图生图各 4（revision 2026-12-30.1471.1），这组固定价 Offering 因此少两个。
- 依据：https://docs.meshy.ai/en/api/pricing（Pricing：Nano Banana Pro 9、Nano Banana 2 6（文生图与图生图）、Remesh 5、Auto-Rigging 5、Animation 3、UV Unwrap 5、Resize 1、Multi-Color Print 10、Text to Motion 10，2026-12-02 复核（#626））
- 依据：https://docs.meshy.ai/en/api/pricing（Pricing：Nano Banana 3 文生图与图生图 4（2026-12-30 读取，#1471））
- 核对日期：2026-12-30
- 没有真实样本的原因：这批没有发起真实调用。单项价格在 pricing-observed（nano-banana-pro 9、remesh 5、rigging 5、动画 3、resize 1，real）与 pricing-568-unrecorded（其余，constructed）里出现过，但都早于原生报价冻结；没有一次提交时冻结的 meshy.credit 报价与上游 consumed_credits 对账的真实样本

#### `meshy-openapi-v1/asset-file-names` · artifact-shape · constructed

- 端点：`GET /assets/{task_id}/{name}`
- 行为：fake 按字段路径给产物命名（model.glb、texture_0.png 等）；真实文件名不同（如 Character_output.glb、Animation_Running_withSkin.glb、clip.fbx）。
- 依据：smoke-l5-meshy-endpoints.py 经 Plinth 的真实一轮运行记录（运行时录制 462 条，只入库最小集）（#568，2026-11-24）
- 核对日期：2026-11-24
- 没有真实样本的原因：真实文件名只在运行记录里，样本的 URL 已脱敏；Adapter 按字段取 URL，不依赖文件名，所以 fake 未改

#### `meshy-openapi-v1/image-task-picture` · artifact-shape · constructed

- 端点：`GET /text-to-image/{id}`、`GET /image-to-image/{id}`、`GET /assets/{task_id}/{name}`
- 行为：text-to-image 与 image-to-image 的 image_urls 取回的是 PNG 样图，不是 64×64 的六色贴图图集（那是模型任务的纹理夹具，仍用于 texture_urls 与模型包）。图像按请求内容确定性绘制（`fakeupstream.Picture`：subject.go、subject_shapes.go、reference.go，纯 Go 标准库，同一请求同字节）：按固定词表从提示词读主体、颜色、背景色与视角，画成约 50 种简单立体图形之一（帽子、靴子、剑、披风、头发、角色、大象、木箱等）；「角色的帽子」「只画披风，不要身体」画部件，「拿剑的骑士」画角色；提示词没有词表里的主体时，按提示词摘要取抽象立体与颜色，提示词有拉丁字母词且没禁止文字时在图上写一个短词。图生图取第一张参考图（data URI 或上传的 PNG、JPEG）：默认去掉纯色底后保留它的主体轮廓与颜色重画，提示词要单独一个部件时改画该部件、颜色取参考图上对应高度的主色（参考图是扁平色块画时改为直接取该部件在原图里的像素，保持原配色与比例；按部件名、颜色词、左右位置在色块里认不准该部件时，画参考图配色的单色扁平剪影，不带光影与细节；左右两侧一起取时画面上有两块，#1316，parts.go）；视角图正面、左侧、背面、右侧像素各不相同（侧面收窄，背面每个高度最多留四种主要颜色，右侧与背面为镜像），且通过三视图与四视图的一致性检查；参考图没有纯色底时，视角图以画面中央的椭圆区域为主体。背景缺省是柔和的竖向渐变，提示词写了背景色就用该色；主体单一连通、不贴边，1:1、16:9、9:16 都通过 3d_input 清单；变体（第几张）只调深浅、不换轮廓。没有提示词与参考图时仍是 #979 早先的中立实心球。响应键集、状态序列、尺寸规则与格式不变，只换图像字节。这是用来区分请求的草图，不是真实模型的输出；不理解词表以外的内容，也不执行「改成红色」这类编辑；参考图是远程地址或解不开的格式（WebP、HEIC）时只按提示词画；真实对话模型是否不再重画尚未在 dev-test mixed 形态采样确认，见 #979、#1202。尺寸构造为短边 1024、长边按 aspect_ratio（缺省 1:1，如 16:9 为 1820x1024）；image_urls_N 的序号 N 为变体；v2 的 input_task_id 以来源任务的第一张图为参考图，generate_multi_view 的三张是正面、左侧、背面；标记取整个请求体，不同请求不同字节。
- 依据：#965 重采（2026-12-08，dev-test mixed，对话模型 qwen3.8-flash）：fake 2D 返回一整块深灰矩形或 64×64 色块，真实对话模型用 inspect_image 看后判为空白或生成失败并重画，抬高「一次出多张」（#970）
- 依据：#1202 拆件采样：每个部件的 fake 图都是同一个灰褐色椭圆，真实对话模型看出不对就换模型或重画，采样后段测不准；#979 重采：中立实心球（E27）仍被判为无关并重画，第一回复恰好 1 个 2D 任务仍是 0 次。据此改为按请求内容画图，改后尚无采样，不算已对齐（#979、#1202）
- 依据：#1202 与 #1314 的 v1.9.18 拆件重采（2026-12-22，dev-test mixed）：原图是扁平色块画，fake 按词表画立体部件，真实对话模型判为「模型把色块画成了立体物件」而重画、裁原图或换模型，采样后段测不准。据此改为取原图内容或画同色扁平剪影，改后尚无采样，不算已对齐（#1316）
- 依据：inspect_image 的 delivery 清单与默认 2D 用途 concept_art（最小短边 1024，internal/catalog/default_catalog.json 的 application.chat.image_review 与 image2d_usage）：生成图须有主体、非单色、尺寸合规、无水印文字
- 依据：官方 Text to Image 与 Image to Image 页面没有写输出图的尺寸，入库样本的图片 URL 已脱敏、没有尺寸（docs.meshy.ai/en/api/text-to-image 与 image-to-image，2026-11-24 复读）（output）
- 核对日期：2026-12-23
- 没有真实样本的原因：真实输出图的尺寸与字节没有入库；1024 短边是取自 Catalog 各 2D 用途的最小短边的构造值，真实一轮跑过后按实测尺寸改

#### `meshy-openapi-v1/remesh-request` · request-validation · constructed

- 端点：`POST /remesh`
- 行为：target_formats 取七种（含 blend），topology 只收 quad、triangle，target_polycount 100–300000，resize_height、resize_longest_side、auto_size true 至多一个，convert_format_only true 时 target_formats 为空或 null 答 400（core.RemeshRequestError，#579）。
- 依据：https://docs.meshy.ai/en/api/remesh（Remesh：参数与 400 failure modes）
- 核对日期：2026-11-25
- 没有真实样本的原因：拒绝从未向真实 API 请求过，拒绝文案为构造
- 备注：auto_size 只在为 true 时计入互斥（页面没说显式 false 如何处理）；真实 remesh 样本（300000 quad、5800/10000 triangle、六种格式）都被放行。

#### `meshy-openapi-v1/list-and-stream` · response-shape · real

- 端点：`GET /image-to-3d`、`GET /rigging`、`GET /image-to-3d/{id}/stream`
- 行为：列表端点答裸 JSON 数组，每项与 GET /{id} 当前状态的任务对象同键（列表不算轮询），越过末页答 []；page_num 1–255（0 或缺省为 1，256 答 400 “page_num must be an integer between 1 and 255”），page_size 0 或缺省为 10、负数或非数字答 400 “page_size must be an integer between 1 and 100”、101 被接受；sort_by 首字符为方向、其余为列名，非 created_at 答 400 invalid column（“created” 得 “reated”）；无 key 答 401 “Missing API key”。流端点答 200 text/event-stream，每个任务状态一个 event:message 块（data 为 GET 任务对象），终态块后关闭，已结束任务只有一个块；不存在的 id 答 event:error {message:"Task not found",status_code:404}，格式错误的 id 答 {message:"Invalid ID",status_code:400}（后者 Content-Type 带 charset），HTTP 状态都是 200；块里冒号后无空格。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-list-stream-2026-11-25.candidate.json`（2026-11-25，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/list-and-stream-other-kinds` · response-shape · constructed

- 端点：`GET /text-to-image`、`GET /image-to-image`、`GET /multi-image-to-3d`、`GET /remesh`、`GET /convert`、`GET /retexture`、`GET /animations`、`GET /uv-unwrap`、`GET /resize`、`GET /print/analyze`、`GET /print/multi-color`、`GET /text-to-motion`、`GET /text-to-image/{id}/stream`、`GET /image-to-image/{id}/stream`、`GET /multi-image-to-3d/{id}/stream`、`GET /remesh/{id}/stream`、`GET /convert/{id}/stream`、`GET /retexture/{id}/stream`、`GET /rigging/{id}/stream`、`GET /animations/{id}/stream`、`GET /uv-unwrap/{id}/stream`、`GET /resize/{id}/stream`、`GET /print/analyze/{id}/stream`、`GET /print/multi-color/{id}/stream`、`GET /text-to-motion/{id}/stream`
- 行为：其余任务族的列表与流端点与 image-to-3d / rigging 共用同一实现（core list.go），分页、排序、错误文案与 SSE 事件格式同上；运行中任务的流按 fake 每次轮询会答的状态各发一个 message 块（文档示例为 PENDING 后 SUCCEEDED）；page_size 超过 100 截到 100、负数 page_num 用 page_num 的观测文案拒绝。
- 依据：https://docs.meshy.ai/en/api/image-to-3d（List Image to 3D Tasks；Stream an Image to 3D Task）
- 依据：#608 真实一轮（meshy-openapi-v1-list-stream-2026-11-25.candidate.json）观测的 image-to-3d 与 rigging 列表、image-to-3d 流
- 核对日期：2026-11-25
- 没有真实样本的原因：本轮只对 image-to-3d 与 rigging 列表、image-to-3d 流各取一次免费真实样本；其余任务族文档写同一路由形态，未逐族请求。运行中任务的流需要正在运行的付费任务，本轮没有。

#### `meshy-openapi-v1/image-to-3d-pbr-without-texture` · request-validation · real

- 端点：`POST /image-to-3d`
- 行为：单图 image-to-3d 收到 enable_pbr true 配 should_texture false 答 400，message 为真实答复原文 enable_pbr is only supported when should_texture is true（core.ImageTo3DRequestError）；enable_pbr false 或不带时受理。多图页没写这条，fake 照收。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-image-to-3d-untextured-pbr-2026-11-25.candidate.json`（2026-11-25，derived，app_revision `unknown`，catalog_revision `unknown`）
- 核对日期：2026-11-25
- 备注：#581 的一次真实探针（2026-11-25，经 Plinth 的 meshy-t2.5 图生 3D，显式 should_texture false 加 enable_pbr true）：上游答 400、未扣积分。录制器因内联图片超限没留请求体，样本里的请求是当天 Catalog 为该输入构造的请求体（image_url 为占位），provenance 记为 derived；响应状态与正文是真实原文。Catalog 自 #581 起在 should_texture 为 false 时把 enable_pbr 规范为 false 并不上线，平台不再发这对组合；此前这条由 #579 登记为 gap。

#### `meshy-openapi-v1/animation-rig-type` · request-validation · real

- 端点：`POST /animations`
- 行为：fake 持有 2026-11-25 官方动作库（GET /animations/library）的 rig_type 表（678 个 biped、127 个 quadruped）；action_id 或 action_ids 中有动作的 rig_type 与骨骼（rigging 请求的 animation_type，缺省 biped）不符时答 400，点名第一个不符的动作。quadruped 动作用在 biped 骨骼上的文案为真实观测：“Animation 1055 is a quadruped animal animation and cannot be applied to this character. Pick an animation made for this character's rig.”（单个 action_id 与 action_ids [0, 1055] 同文）。biped 动作用在 quadruped 骨骼上的文案按同一格式构造，未观测；动作库未列出的 id 不拒绝（未建模）。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v1/testdata/meshy-openapi-v1-animation-rig-type-2026-11-25.candidate.json`（2026-11-25，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v1/image-to-3d-texture-off-glb` · artifact-shape · constructed

- 端点：`POST /image-to-3d`、`POST /multi-image-to-3d`
- 行为：image-to-3d、multi-image-to-3d 请求 should_texture=false 时，生成任务交付的 GLB 是无贴图夹具：0 个 texture、0 个 image、1 个 material（core/untextured.go）；should_texture 为 true 或缺省时仍交付原有带贴图 GLB。multi-image-to-3d（含 enable_pbr=true）按单图推定；无贴图任务的 FBX/USDZ/3MF 以及对它的 remesh、convert、绑骨与 retexture 仍是带贴图夹具。
- 依据：v1.9.6 发布后正式测试环境真实回归的 Plinth 侧观测（meshy/meshy-7.1/image-to-3d，界面保存的会话参数 should_texture=false、enable_pbr=false，交付 GLB 计数 textures 0 / images 0 / materials 1）（#704，2026-11-28，revision f5bc5e10，https://github.com/LeXwDeX/Plinth/issues/2#issuecomment-7233999783；计数入库为 internal/testutil/fakeupstream/meshy/openapi-v1/testdata/observation-704-texture-off.json）
- 核对日期：2026-11-28
- 没有真实样本的原因：只有 Plinth 侧观测（冻结输入与交付 GLB 的 texture/image/material 计数）入库；原始 HTTP 请求与响应未作为脱敏 wire 样本录制，GLB 字节未入库，无法按登记表规则引用 candidate 样本标 real；multi-image-to-3d 与 Meshy 默认开纹理的对照未观测

### `meshy/openapi-v2`

#### `meshy-openapi-v2/text-to-3d-shape` · response-shape · real

- 端点：`POST /text-to-3d`、`GET /text-to-3d/{id}`
- 行为：preview 与 refine 共用一个路由，任务类型随 mode；IN_PROGRESS 与 SUCCEEDED 轮询体两种类型均为真实，2026-11-20 的对象另有 input、expires_at、分辨率回显与 output。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v2/testdata/meshy-openapi-v2.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v2/testdata/meshy-openapi-v2-text-to-3d-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v2/testdata/meshy-openapi-v2-text-to-3d-2026-11-22.candidate.json`（2026-11-22，captured，app_revision `unknown`，catalog_revision `2026-11-22.456-460.1`）
- 样本：`internal/providers/meshy/testdata/meshy-text-to-3d.candidate.json`（2026-10-26，captured，app_revision `unknown`，catalog_revision `2026-10-26.issue363-validator-and-issue358-input-reasons.1`）
- 样本：`internal/providers/meshy/testdata/meshy-text-to-3d-2026-11-22.candidate.json`（2026-11-22，captured，app_revision `unknown`，catalog_revision `2026-11-22.456-460.1`）

#### `meshy-openapi-v2/errors` · error-code-and-text · real

- 端点：`POST /text-to-3d`、`GET /text-to-3d/{id}`
- 行为：缺 Key 401、未知任务 404 与非法创建 400，错误体为 {message}。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v2/testdata/meshy-openapi-v2.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v2/delete` · response-shape · real

- 端点：`DELETE /text-to-3d/{id}`
- 行为：删除任务的应答。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v2/testdata/meshy-openapi-v2.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v2/poll-pending-failed-canceled` · state-machine · constructed

- 端点：`GET /text-to-3d/{id}`
- 行为：PENDING（started_at/finished_at 为 0、排队时带 preceding_tasks）、FAILED（task_error 与 expires_at null）与 CANCELED 的轮询体。
- 依据：https://docs.meshy.ai/en/api/text-to-3d（Text to 3D：任务对象）
- 核对日期：2026-11-25
- 没有真实样本的原因：真实轮询只观测到 IN_PROGRESS 与 SUCCEEDED
- 备注：2026-11-25 核对：PENDING 时间戳形状同 v1 条目，文档自相矛盾，保持不动。

#### `meshy-openapi-v2/task-failed-charged` · state-machine · constructed

- 端点：`GET /text-to-3d/{id}`、`GET /tasks/{id}`
- 行为：task-failed-charged 场景（全部任务创建端点，用 X-Fake-Scenario 或 fake- 开头的密钥选择）：任务以 FAILED 结束，失败轮询的 consumed_credits 是该任务的价格，而不是 0；task_error 默认是 server_error，可用 X-Fake-Task-Error 换成其他类型。排队与运行中的轮询同样带价格，那是报价。用来验证上游自报已扣费的失败（#1357）：系统不自动重提，同类步骤等人批准。
- 依据：https://docs.meshy.ai/en/api/errors（Errors：FAILED 任务退回积分）
- 依据：https://docs.meshy.ai/api/v2/tasks（Tasks：consumed_credits 是退款后的实扣积分，失败任务为 0，读不到时为 null；运行中的示例已带价格；没有说明取消任务的取值）
- 核对日期：2026-12-23
- 没有真实样本的原因：没有观测到自报已扣费的失败任务；与官方通则相反，只用来验证防护
- 备注：字段名与价格沿用成功任务的样本；没有标价的任务类型保留样本值。

#### `meshy-openapi-v2/task-timeout-unreported` · state-machine · constructed

- 端点：`GET /text-to-3d/{id}`、`GET /tasks/{id}`
- 行为：task-timeout-unreported 场景（全部任务创建端点，用 X-Fake-Scenario 或 fake- 开头的密钥选择）：任务以 FAILED 结束，失败轮询的 consumed_credits 是 null；task_error 默认是 timeout，可用 X-Fake-Task-Error 换成其他类型。排队与运行中的轮询带价格，那是报价。用来验证没有说明是否扣费的超时失败（#1360）：系统不自动重提，同类步骤等人批准，用户一步可重试。
- 依据：https://docs.meshy.ai/en/api/errors（Errors：FAILED 任务退回积分）
- 依据：https://docs.meshy.ai/api/v2/tasks（Tasks：consumed_credits 是退款后的实扣积分，失败任务为 0，读不到时为 null；运行中的示例已带价格；没有说明取消任务的取值）
- 核对日期：2026-12-23
- 没有真实样本的原因：没有观测到 consumed_credits 为 null 的失败任务；只用来验证防护
- 备注：null 的含义取自 Tasks 页；其余字段沿用同一状态的失败任务。

#### `meshy-openapi-v2/text-to-3d-request` · request-validation · constructed

- 端点：`POST /text-to-3d`
- 行为：带 mode 的两步请求（2027-03-15 停用，#835）：preview 需要不超过 800 字符的 prompt，refine 需要指向本账号已成功 preview 的 preview_task_id（否则 400），2k/4k 几何与模型的组合，模型、mode、格式枚举（#542）；refine 的任意已知模型名都接受。refine 显式带 ai_model 时按页面答 400（#579）：4k/8k 贴图（或 hd_texture true）须 meshy-6、meshy-7、latest（meshy-7.1 按实测放行）；meshy-n1 不配 enable_pbr true、texture_prompt、remove_lighting true；meshy-6-lite 不配 remove_lighting。不带 ai_model 的 refine 不判断。
- 依据：https://docs.meshy.ai/en/api/text-to-3d（Text to 3D）
- 核对日期：2026-11-25
- 没有真实样本的原因：拒绝文案为构造，参数层面的拒绝没有真实请求过
- 备注：refine 带 meshy-7.1 被接受是 2026-11-20 的真实观测。 2026-11-25 核对：ai_model 枚举不收紧，meshy-7.1 在 4k/8k 下的真实行为未知，fake 放行。

#### `meshy-openapi-v2/pricing-observed` · pricing · real

- 端点：`GET /text-to-3d/{id}`
- 行为：2026-11-20 与 22 的真实价格作为断言：7.1 preview 4k 几何 25、refine 2k 10、8k 15。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v2/testdata/meshy-openapi-v2-text-to-3d-2026-11-20.candidate.json`（2026-11-20，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v2/testdata/meshy-openapi-v2-text-to-3d-2026-11-22.candidate.json`（2026-11-22，captured，app_revision `unknown`，catalog_revision `2026-11-22.456-460.1`）
- 备注：2026-11-25 文档复核：价格与 Pricing 页一致。

#### `meshy-openapi-v2/pricing-table` · pricing · constructed

- 端点：`GET /text-to-3d/{id}`
- 行为：其余组合按 Pricing 页计价：preview 20 或 5，2k/4k 几何加 5；refine 10，8k 为 15。
- 依据：https://docs.meshy.ai/en/api/pricing（Pricing）
- 核对日期：2026-11-25
- 没有真实样本的原因：只有上一条的组合被真实扣费过
- 备注：2026-11-25 复核积分表与 Pricing 页一致。

#### `meshy-openapi-v2/assets-route` · artifact-shape · constructed

- 端点：`GET /assets/{task_id}/{name}`
- 行为：提供 model_urls 与 thumbnail_url 指向的固定文件；六种 Catalog 格式的 content type 沿用 v1 对齐的 CDN 观测。
- 依据：https://docs.meshy.ai/en/api/text-to-3d（Text to 3D：model_urls）
- 核对日期：2026-10-29
- 没有真实样本的原因：v2 对齐只请求了 glb；产物主机不在 API 样本里

#### `meshy-openapi-v2/t25-text-to-3d` · response-shape · real

- 端点：`POST /text-to-3d`、`GET /text-to-3d/{id}`
- 行为：meshy-t2.5 文生 3D：preview（target_polycount 15000）与 refine（2k 贴图、PBR）的创建对象（202，PENDING，已带价格）与 IN_PROGRESS → SUCCEEDED 轮询，input 回显请求（preview 带 ai_model meshy-t2.5）。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v2/testdata/meshy-openapi-v2-real-round-2026-11-24.candidate.json`（2026-11-24，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：wire coverage 按 Provider 声明的模型字段（Meshy 为 ai_model）判定 Offering 行（#575），但这份样本没有 meta.offering，只进 (scenario) 单元，矩阵不把它记给 meshy-t2.5/text-to-3d：该 Offering 在 POST /openapi/v2/text-to-3d 单元上没有自己模型的样本（missing），整行为 partial。

#### `meshy-openapi-v2/resolution-echo` · response-shape · real

- 端点：`POST /text-to-3d`、`GET /text-to-3d/{id}`
- 行为：refine 请求 2k 贴图时，任务对象顶层不回显 texture_resolution 与 hd_texture（input 里仍有 texture_resolution 2k）。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v2/testdata/meshy-openapi-v2-real-round-2026-11-24.candidate.json`（2026-11-24，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v2/pricing-568` · pricing · real

- 端点：`POST /text-to-3d`、`GET /text-to-3d/{id}`
- 行为：2026-11-24 的真实价格：t2.5 preview（15000 面）5、其 2k PBR refine 10；价格在创建应答与每次轮询里都有。
- 样本：`internal/testutil/fakeupstream/meshy/openapi-v2/testdata/meshy-openapi-v2-real-round-2026-11-24.candidate.json`（2026-11-24，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `meshy-openapi-v2/native-quote-626` · pricing · constructed

- 端点：`POST /text-to-3d`、`GET /text-to-3d/{id}`
- 行为：Catalog 自 #626 起为 meshy/meshy-7.1/text-to-3d（#1391 起由同价的 meshy/meshy-7.5/text-to-3d 接替）声明 native_pricing（meshy.credit）：基础 30（网格 20 + 2K 贴图 10），贴图 8K +5、Ultra 几何（geometry_resolution 不为 standard）+5，同意上限 10，附加项要隐藏参数 authorize_extra_credits 同意；#835 改为 v2 一次调用后，fake 一个 text-to-3d 任务的 consumed_credits 为网格价加贴图价，与这份报价同表（两步请求仍按 preview、refine 分别计价）。
- 依据：https://docs.meshy.ai/en/api/pricing（Pricing：Text to 3D preview 20、refine 2K/4K 10、8K 15，Ultra 几何 +5（只 latest）；Image to 3D latest 无纹理 20、2K/4K 30、8K 35，t2.5 无纹理 5、2K/4K 15、8K 20，2026-11-30 复核（#626））
- 核对日期：2026-11-30
- 没有真实样本的原因：真实扣费只覆盖 4K 几何 preview 25 与 refine 2K 10、8K 15（pricing-observed）；standard 几何与 2K Ultra 几何没有真实扣费样本

#### `meshy-openapi-v2/delete-running-409` · error-code-and-text · constructed

- 端点：`DELETE /text-to-3d/{id}`
- 行为：删除运行中（IN_PROGRESS）任务答 409，文案为页面原文 "Task is IN_PROGRESS and cannot be deleted."（#579）。
- 依据：https://docs.meshy.ai/en/api/text-to-3d（Delete：409）
- 核对日期：2026-11-25
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `meshy-openapi-v2/one-call-text-to-3d-request` · request-validation · constructed

- 端点：`POST /text-to-3d`
- 行为：不带 mode 的请求是一次调用（type text-to-3d，#835）：prompt 必填且不超过 800 字符；should_texture 默认 true，贴图任务必须带 texture_model（meshy-7、meshy-n1、meshy-6-lite，否则 400 parameter_missing）；ai_model 取官方 v2 列表（2026-12-24 复核时含 meshy-7.5，#1391），meshy-7 答 400；页面没有定义的顶层参数（ultra_mode、symmetry_mode 等 v1 参数）答 400 parameter_unknown；texture_prompt 与 texture_image_url 同时给答 400 parameters_conflict；meshy-6-lite 不配 4k、8k，meshy-n1 不配 texture_prompt、enable_pbr true、4k、8k，meshy-n1 配 meshy-6 或 meshy-6-lite 时须带 texture_image_url；2k、4k 几何与模型的组合、remesh 选项、目标面数范围、thumbnail_resolution、格式枚举沿用两步请求的规则。should_texture false 为只出网格。带 mode 的请求忽略这些一次调用字段，仍按两步规则判断。
- 依据：https://docs.meshy.ai/api/v2/text-to-3d（Text to 3D：请求体 TextTo3DRequest（OpenAPI v2，2026-12-04 读取））
- 核对日期：2026-12-04
- 没有真实样本的原因：没有真实的一次调用请求，拒绝文案为构造；8K 纹理配未重拓扑的四边面答 400 的规则没有建模（页面没说明何种网格算“四边面”）

#### `meshy-openapi-v2/one-call-create-response` · response-shape · constructed

- 端点：`POST /text-to-3d`
- 行为：v2 创建应答 202 为统一任务对象（status PENDING，input 为请求原样（以 data URI 发出的模型或图片按 TaskBase.input 缩写为 data:…;base64,[omitted ~N]，#946），output null，preceding_tasks、consumed_credits 已带），另保留 result（任务 ID，写给 v2 之前的客户端）；Location 为 /openapi/v2/text-to-3d/{id}，Retry-After 为轮询等待秒数。创建应答里已有的 name 沿用 2026-11-24 的真实应答（null）。请求头 X-Fake-Create-Answer 取 id-only 时去掉 result（任务页写的 {id, status} 形态），取 no-id 时连 id 也去掉（不带任务 ID 的 202），供客户端读任务 ID 的取舍测试用；这两种应答都是按任务页构造的，没有真实样本。
- 依据：https://docs.meshy.ai/api/v2/text-to-3d（POST /v2/text-to-3d：202（OpenAPI v2，2026-12-04 读取））
- 核对日期：2026-12-04
- 没有真实样本的原因：2026-11-20 与 11-24 的真实创建应答已是这个形状（带 mode 的请求），但不带 mode 的一次调用没有真实请求过

#### `meshy-openapi-v2/tasks-route` · response-shape · constructed

- 端点：`GET /tasks/{id}`、`DELETE /tasks/{id}`
- 行为：统一任务路由（#835）：任务对象恒带 id、type、status、progress、created_at、started_at、finished_at、expires_at、preceding_tasks、consumed_credits、task_error、input、output 十三个键，不存在的值为 null；output 在成功前为 null，成功后是 model_urls、thumbnail_url、alpha_thumbnail_url、texture_urls（每项六张图，没有的为 null）、seed；Text to 3D 三种类型的 expires_at 恒为 null；失败任务的 task_error 四个键齐全（没有公开错误码时 code、doc_url 为 null）；排队时 preceding_tasks 为队列位置，其后为 0；删除答空 200，运行中答 409 task_in_progress，删除后各读取路由答 404 task_not_found。一次调用任务与两步任务（preview、refine）都能在此读取；Image to 3D 与 Multi Image to 3D 的任务（type image-to-3d、multi-image-to-3d，#943）也只在此读取，其 output 只含 model_urls、thumbnail_url、thumbnail_urls、texture_urls，成功后 expires_at 为时间戳（不是 null）；v1 路由创建的任务答 404，反之 v2 的图生 3D 任务在 v1 的 /image-to-3d/{id} 上答 404。webhook 投递哪种版本的体由 webhook 自己的版本决定（见 meshy-openapi-v1/webhook-sender，#942）。请求头 X-Fake-Preceding-Tasks 在 PENDING 的应答里改排队数（null、非数字 many 或指定整数），供客户端容错测试用，这些应答是构造的，没有真实样本。
- 依据：https://docs.meshy.ai/api/v2/text-to-3d（GET、DELETE /v2/tasks/{id} 与 Task、TaskBase、TextTo3DOutput（OpenAPI v2，2026-12-04 读取））
- 依据：https://docs.meshy.ai/api/v2/image-to-3d（GET /v2/tasks/{id} 与 ImageTo3DOutput（OpenAPI v2，2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 统一任务路由没有被真实调用过；真实轮询只观测过旧的 /v2/text-to-3d/{id}（含 output 的混合对象）

#### `meshy-openapi-v2/v2-error-body` · error-code-and-text · gap

- 端点：`POST /text-to-3d`、`POST /image-to-3d`、`POST /multi-image-to-3d`、`GET /tasks/{id}`、`DELETE /tasks/{id}`、`POST /remesh`、`POST /resize`、`POST /convert`、`POST /retexture`、`POST /uv-unwrap`、`POST /text-to-image`、`POST /image-to-image`、`POST /rigging`、`POST /animations`、`POST /text-to-motion`、`POST /print/analyze`、`POST /print/repair`、`POST /print/multi-color`
- 行为：v2 错误体为 {type, code, message, doc_url}。fake 在统一任务路由与一次调用的 400 上按此回答；带 mode 的请求与创建路由的 401、402、429 仍用旧的 {message}。v2 图生与多图 3D 的创建（#943）相同：参数与来源任务的拒绝用 v2 体，401 与注入的 402、429、403、5xx 仍用 {message}。页面说 Text to 3D 在读取 API Key 之前拒绝的请求只返回 {message}，读取 Key 之后的拒绝是否带 type、code 没有真实样本。 v2 处理路由（#944）与可打印性三路由（#946）相同：参数与来源任务的拒绝用 v2 体，401 与注入的 402、429、403、5xx 仍用 {message}。OpenAPI 原件对除 Text to 3D 外的创建端点把 401、402、429 写成带 type、code 的 v2 体，fake 尚未按此回答（没有真实样本，待 #835 的真实调用声明）。 v2 图片路由（#947）相同：参数与来源任务的拒绝用 v2 体，401 与注入的 402、429、403、5xx 仍用 {message}。 v2 绑骨、动画、文生动作路由（#945）相同：参数与来源任务的拒绝用 v2 体，401 与注入的 402、429、403、5xx 仍用 {message}。
- 依据：https://docs.meshy.ai/api/v2/text-to-3d（Error（OpenAPI v2，2026-12-04 读取））
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（各创建端点的 401、402、429 与 400、404 的错误体（OpenAPI v2 原件，2026-12-09 读取，#944））
- 核对日期：2026-12-09
- 计划：创建路由在 Key 之后的拒绝与 401、402、429 的真实信封需要真实样本才能判断；3D 只在 Issue 声明允许走真实、一个 API 只走一次的前提下补，先在 #835 的真实调用小节登记缺口并取得声明，再回灌 fake 与登记表。
- Issue：#835、#943、#944、#945、#946、#947

#### `meshy-openapi-v2/image-to-3d-request` · request-validation · constructed

- 端点：`POST /image-to-3d`
- 行为：v2 图生 3D（#943）：image_url 或 input_task_id 二选一（都没有答 400 parameter_missing，图片尺寸与大小沿用 v1 的内联图判断）；页面没有定义的顶层参数答 400 parameter_unknown，model_type 已移除（改用 ai_model），should_texture false 时 v2 忽略贴图选项，不再像 v1 那样答 400；贴图任务必须带 texture_model（meshy-7、meshy-n1、meshy-6-lite，否则 400 parameter_missing），texture_prompt 与 texture_image_url 至多给一个，meshy-n1 不配 enable_pbr true 与 texture_prompt，4k、8k 贴图须 meshy-7，should_texture false 时一律不判断贴图选项；ai_model 取 latest、meshy-7.5、meshy-7.1、meshy-6、meshy-6-lite、meshy-standard-latest 与 Smart Topology 的 meshy-t2.5、meshy-t2、meshy-t3-preview，meshy-7 不是几何模型答 400；2k 几何须 meshy-7.5、meshy-7.1 或 latest，4k 同；Smart Topology 不配 quad、4 档以外的 decimation_mode，auto_polycount 与 target_polycount 同给答 parameters_conflict，面数范围按模型（t2.5 不超过 30000，t3-preview 四边形 15000、三角形 30000，其余 100 至 300000 且须 should_remesh）。低模（add_low_poly）只判断请求，不产出 low_poly，也不计价。
- 依据：https://docs.meshy.ai/api/v2/image-to-3d（POST /v2/image-to-3d：请求体 ImageTo3DRequest（OpenAPI v2，2026-12-09 由小模型摘要读取；2026-12-24 复核页面原文，#1391））
- 核对日期：2026-12-24
- 没有真实样本的原因：v2 的 Image to 3D、Multi Image to 3D 没有真实请求过（3D 只走 fake，#943）；拒绝文案与各组合的真实判断均为按页面构造

#### `meshy-openapi-v2/multi-image-to-3d-request` · request-validation · constructed

- 端点：`POST /multi-image-to-3d`
- 行为：v2 多图 3D（#943）：image_urls 1 至 4 张或 input_task_id 二选一，texture_image_urls 1 至 4 张；texture_prompt、texture_image_url、texture_image_urls 至多给一个，其余与图生 3D 相同：未知参数、model_type、texture_model、贴图选项与 should_texture false 的规则，但纹理模型只收 meshy-7 与 meshy-n1，ai_model 不收 Smart Topology 模型，4k 几何只收 latest 与 meshy-7.5（meshy-7.1 配 4k 答 400 parameters_conflict），2k 几何同单图；用 meshy-7.5 或 latest 时图片可以含顶部、底部视角（第一张正面，其余最多三张取自左、背、右、顶、底），没有新参数，超过 4 张仍答 400，fake 看不出每张是哪个视角，不另作判断；texture_image_urls 与 should_texture false 同给不再是 400（v2 忽略，Plinth 的 Schema 仍拒绝这种组合）。不产出多视角缩略图。
- 依据：https://docs.meshy.ai/api/v2/multi-image-to-3d（POST /v2/multi-image-to-3d：请求体 MultiImageTo3DRequest（OpenAPI v2，2026-12-09 由小模型摘要读取；2026-12-24 复核页面原文，#1391））
- 核对日期：2026-12-24
- 没有真实样本的原因：v2 的 Image to 3D、Multi Image to 3D 没有真实请求过（3D 只走 fake，#943）

#### `meshy-openapi-v2/image-to-3d-create-response` · response-shape · constructed

- 端点：`POST /image-to-3d`、`POST /multi-image-to-3d`
- 行为：创建应答 202 为统一任务对象（status PENDING，input 为请求原样（以 data URI 发出的模型或图片按 TaskBase.input 缩写为 data:…;base64,[omitted ~N]，#946），preceding_tasks、consumed_credits 已带），Location 为 /openapi/v2/tasks/{id}，Retry-After 为轮询等待秒数；不带 v1 的 result 兼容别名。input_task_id 指向本账号已成功的文生图、图生图任务，未成功答 400，不存在答 404 input_task_not_found（#1075，见 meshy-openapi-v2/source-task-refusal-codes），类型不符答 404 task_not_found（页面只写 “Unknown or non-matching ID” 返回 404，类型不符的错误码没有依据，记在该条）。任务的 output 沿用同 Offering 的 v1 真实捕获的 model_urls、thumbnail_url、texture_urls，另加 thumbnail_urls（空）；Smart Topology 的 output 带 target_polycount。
- 依据：https://docs.meshy.ai/api/v2/image-to-3d（POST /v2/image-to-3d：202（OpenAPI v2，2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/multi-image-to-3d（POST /v2/multi-image-to-3d：202（OpenAPI v2，2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 的 Image to 3D、Multi Image to 3D 没有真实请求过（3D 只走 fake，#943）；轮询体的内容取自 v1 的真实捕获（meshy-openapi-v1 条目），v2 外壳为构造

#### `meshy-openapi-v2/image-to-3d-pricing` · pricing · constructed

- 端点：`POST /image-to-3d`、`POST /multi-image-to-3d`
- 行为：沿用 v1 的积分表（#943 迁移时没有重读 Pricing 页，#1006 于 2026-12-09 重读）：7.1 无贴图 20、2K/4K 贴图 30、8K 35，t2.5 无贴图 5、2K/4K 15、8K 20，meshy-smart-topology-latest 按 5 计。2026-12-24 重读 Pricing 页（#1391）：meshy-7.5（latest）与 7.1 同价，文生、图生、多图三个端点同表，2k 与 4k 几何都加 5，fake 与此一致；页面另写低模（add_low_poly）加 10、meshy-t3-preview 无贴图 10，fake 仍不加低模价、t3-preview 按 20 计，Plinth 没有 Offering 发送这两项。关纹理（should_texture false）时 fake 按网格价计，不含任何纹理价，与 Catalog 报价同口径（#1006：多图 Offering 的 8K 纹理加价补上 should_texture 为 true 的条件，2026-12-09 重读 Pricing 页：7.1 无贴图 20、2K/4K 30、8K 35，多图同表，与 fake 一致；catalog 测试 TestMeshyNativeQuoteMatchesFakeConsumedCredits1006 逐组合对账报价与 core.Credits）。
- 依据：https://docs.meshy.ai/en/api/pricing（Pricing：Image to 3D（2026-11-30 复核，#626；2026-12-09 复核，#1006；2026-12-24 复核，#1391））
- 核对日期：2026-12-24
- 没有真实样本的原因：v2 路由没有真实扣费过；v1 同 Offering 的价格有真实样本，v2 的新增组合没有

#### `meshy-openapi-v2/image-to-3d-v1-processing-source` · other · gap

- 端点：`POST /image-to-3d`、`POST /multi-image-to-3d`、`POST /retexture`、`POST /remesh`、`POST /resize`、`POST /convert`、`POST /uv-unwrap`
- 行为：页面没有说明两个方向：v2 创建的图生 3D 任务 ID 能否作为 v1 的 rigging、animations、print 等端点的 input_task_id（rigging、animations 在 #945 已迁到 v2，两个方向见 motion-v1-source；print 端点在 #946 迁移），以及 v1 创建的任务 ID 能否作为 v2 处理端点（retexture、remesh、resize、convert、uv-unwrap）的 input_task_id。官方页面只写明 v2 处理端点接受 Image to 3D、Text to 3D 等任务的 ID，Tasks 页写明 v1 创建的任务可在 /v2/tasks/{id} 按同一 ID 读取；#944 因此把 v2 来源任务用 v2 处理端点处理标为构造，两个方向的跨版本行为仍是缺口。fake 的任务库在版本间共享，接受这些任务，但这是 fake 的实现，不是官方行为。
- 依据：https://docs.meshy.ai/api/v2/image-to-3d（任务对象与 v1 处理端点的衔接（2026-12-09 读取，页面未说明））
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（各处理端点的 input_task_id 说明（OpenAPI v2，2026-12-09 读取，#944））
- 核对日期：2026-12-09
- 计划：v1 的 rigging、animations、print 端点迁到 v2 时（#945、#946）一并核对；在途的 v1 任务不重提交，Plinth 按任务冻结的 v1 路由读取。需要真实样本时按 Issue 声明走一次最低价请求，先登记缺口并取得声明，再回灌 fake。
- Issue：#835、#943、#944、#945

#### `meshy-openapi-v2/retexture-request` · request-validation · constructed

- 端点：`POST /retexture`
- 行为：v2 贴图（#944）：input_task_id 与 model_url 二选一；texture_model（meshy-7、meshy-n1、meshy-6-lite）必填，取代 v1 的 ai_model；texture_prompt、texture_image_url、multiview_image_urls（1 至 4 张）恰好给一个（v1 的 text_style_prompt、image_style_url 改名为前两者）；uv_mode（auto、preserve、regenerate）取代 enable_original_uv，hd_texture 已移除（texture_resolution 4k 表达同一件事）；v1 的字段答 400 parameter_unknown 并提示改用的字段；target_formats 取 glb、obj、fbx、stl、usdz、3mf（不含 blend，默认 glb）；meshy-n1 不收 texture_prompt、enable_pbr true、4k、8k，meshy-6-lite 不收 4k、8k 与多视角图；model_url 的 data URI 按官方写法 data:model/gltf-binary;base64,…；texture_image_url 的 data URI 须为图片类型（data:image/…），标成模型等其他类型答 400 parameter_invalid_value（构造）。不判断文件大小、面数上限与 uv_mode preserve 的 model_insufficient_uv 任务失败。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（RetextureRequest（OpenAPI v2，2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/retexture（POST /v2/retexture（页面由小模型摘要，字段以 OpenAPI 原件为准，2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 的 Retexture、Remesh、Resize、Convert、UV Unwrap 没有真实请求过（3D 只走 fake，#944）；拒绝文案与各组合的判断均为按 OpenAPI 原件构造

#### `meshy-openapi-v2/remesh-request` · request-validation · constructed

- 端点：`POST /remesh`
- 行为：v2 重拓扑（#944）：input_task_id 与 model_url 二选一；topology 默认 triangle，target_polycount 100 至 300000，decimation_mode 1 至 4，target_formats 含 blend 共七种；resize_height、resize_longest_side、origin_at、auto_size、convert_format_only 已移除，哪怕给 null 或 false 也答 400 parameter_unknown，并提示改用 /v2/convert 与 /v2/resize；v1 的 ai_model 等页面没有的字段同样答 parameter_unknown。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（RemeshRequest（OpenAPI v2，2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/remesh（POST /v2/remesh（2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 的 Retexture、Remesh、Resize、Convert、UV Unwrap 没有真实请求过（3D 只走 fake，#944）；拒绝文案与各组合的判断均为按 OpenAPI 原件构造

#### `meshy-openapi-v2/resize-convert-uv-unwrap-request` · request-validation · constructed

- 端点：`POST /resize`、`POST /convert`、`POST /uv-unwrap`
- 行为：v2 缩放：resize_height、resize_longest_side、auto_size 至多给一个（auto_size false 等于没给），或只给 origin_at（bottom、center）；一个也没有答 400 parameter_missing。v2 格式转换：target_formats 必填且至少一项，七种含 blend。v2 UV 展开：只收 GLB（路径以 .glb 结尾的 URL 或 GLB 的 data URI，其他格式须先 Convert 成 GLB），无其他参数。三者同样 input_task_id 与 model_url 二选一，页面没有的字段答 400 parameter_unknown。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（ResizeRequest、ConvertRequest、UVUnwrapRequest（OpenAPI v2，2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/resize（POST /v2/resize（2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/convert（POST /v2/convert（2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/uv-unwrap（POST /v2/uv-unwrap（2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 的 Retexture、Remesh、Resize、Convert、UV Unwrap 没有真实请求过（3D 只走 fake，#944）；拒绝文案与各组合的判断均为按 OpenAPI 原件构造

#### `meshy-openapi-v2/processing-create-response` · response-shape · constructed

- 端点：`POST /retexture`、`POST /remesh`、`POST /resize`、`POST /convert`、`POST /uv-unwrap`
- 行为：创建应答 202 为统一任务对象（PENDING，input 为请求原样（以 data URI 发出的模型或图片按 TaskBase.input 缩写为 data:…;base64,[omitted ~N]，#946），consumed_credits 已带，无 result 别名），Location 为 /openapi/v2/tasks/{id}，任务只在 /tasks/{id} 读取与删除，没有按类型的读取路由。output 按页面的输出结构：贴图与重拓扑为 model_urls、thumbnail_url、texture_urls；转换与缩放为 model_urls、texture_urls（无 thumbnail_url，model_url 来源的 texture_urls 为空数组）；UV 展开为 model_urls（glb）与 thumbnail_url（无 texture_urls）。轮询体的内容取自 v1 同类型的真实捕获，v2 外壳为构造；贴图任务未要求 enable_pbr 时只带 base_color。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（Model3DOutput、MeshOutput、ModelWithThumbnailOutput 与五个创建的 202（OpenAPI v2，2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 的五个处理路由没有真实请求过（3D 只走 fake，#944）；轮询体来自 v1 的真实捕获（meshy-openapi-v1 条目）

#### `meshy-openapi-v2/processing-pricing` · pricing · constructed

- 端点：`POST /retexture`、`POST /remesh`、`POST /resize`、`POST /convert`、`POST /uv-unwrap`
- 行为：沿用 v1 的积分表（#944 按 OpenAPI 原件逐端点核对）：贴图 10（8K 为 15）、重拓扑 5、UV 展开 5、转换 1、缩放 1；blend 导出与 meshy-n1 贴图的价格没有来源，fake 不另加价。Retexture 的 fake 价格（core.Credits：texture_resolution 为 8k 时 15，其余含省略时 10）#1025 于 2026-12-09 重读 Pricing 页（Retexture 2K/4K 10、8K 15）仍一致，未改 fake；Catalog 的 meshy/processing/retexture 自 #1025 起按同一价格声明 native_pricing（基础 10、8K 加 5，需额外积分同意），catalog 测试 TestMeshyRetextureQuoteMatchesFakeConsumedCredits1025 逐分辨率对账报价与 core.Credits。
- 依据：https://docs.meshy.ai/en/api/pricing（Pricing：Retexture、Remesh、UV Unwrap、Convert、Resize（2026-11-30 复核，#626；#944 对照 OpenAPI 原件未发现不同；Retexture 2026-12-09 复核，#1025））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 路由没有真实扣费过；v1 同 Offering 的价格有真实样本

#### `meshy-openapi-v2/processing-source-task-rules` · request-validation · constructed

- 端点：`POST /retexture`、`POST /remesh`、`POST /uv-unwrap`
- 行为：来源任务的拒绝（#944，#1017 改为只按官方原文判断直接来源）：Remesh 的 input_task_id 是 Meshy T3 Preview 生成的任务（图生、文生的 preview、refine、一次完成），或保留了四边形的贴图任务，答 400 input_task_unsupported；UV 展开的 input_task_id 是 T3 Preview 的四边形网格答 400 input_task_unsupported（页面原文：UV 展开会把四边形三角化）；贴图的 input_task_id 是 T3 Preview 的四边形网格时 meshy-n1 答 400 input_task_unsupported；Convert 与 Resize 的 input_task_id 页面没有来源拒绝，不拦。保留四边形的口径：重拓扑为 quad，或一次生成按 should_remesh 且 topology 为 quad 重拓扑出的四边形；贴图、精确尺寸、格式转换保持其来源的四边形；用 model_url 做的贴图不算保留四边形（data URI 只能是 GLB 或 glTF，只有三角面；公网链接指向的 OBJ、FBX 贴图后是否保留四边形页面没写，fake 不读文件，按不保留构造；Plinth 对这种来源的重拓扑在提交前保守拒绝，不会发到这一步）。只看直接来源，不再沿整条链找远处的拓扑（旧版把重拓扑之上更早的四边形也拦了，比原文宽）。UV 展开的输入超过 40000 面（四边形按 2 面计）答 400，页面只说明限制与先重拓扑，错误码为构造。T3 Preview 在本平台没有 Offering，T3 相关的拒绝只在 fake 上由直接请求触发。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（RemeshRequest、UVUnwrapRequest、RetextureRequest 的 input_task_id 说明（OpenAPI v2，2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/uv-unwrap（面数上限与先重拓扑的说明（2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（ConvertRequest、ResizeRequest 的 input_task_id 说明：只写四边形任务按原样保留，没有来源拒绝（2026-12-09 读取，#1017））
- 核对日期：2026-12-09
- 没有真实样本的原因：没有真实请求过这些来源；错误码与文案为构造（页面只说明会返回 400 input_task_unsupported，没有给出确切的错误文案），面数为 fake 的估算，“保留了四边形的贴图任务”的边界（贴图一个标准四边形重拓扑结果算不算保留）页面没有展开，按保守口径算保留

#### `meshy-openapi-v2/source-task-refusal-codes` · request-validation · constructed

- 端点：`POST /image-to-3d`、`POST /multi-image-to-3d`、`POST /retexture`、`POST /remesh`、`POST /resize`、`POST /convert`、`POST /uv-unwrap`、`POST /print/analyze`、`POST /print/repair`、`POST /print/multi-color`
- 行为：来源任务的拒绝码（#1075，共享 v2 引擎对所有带 input_task_id 的路由一致）：input_task_id 指向不存在或不属于账号的任务答 404 input_task_not_found，指向未成功的任务答 400 input_task_not_ready；绑骨与动画各按自己页面的状态码与错误码（见 meshy-openapi-v2/rigging-source-task-rules），图生图按自己页面（见 meshy-openapi-v2/image-to-image-request）。此前这些路由答 task_not_found 与 parameter_invalid_value，状态码本来就对，只有错误码文案偏离原件（#946 第 1 轮审查发现，#944 起）。来源任务类型不符时的错误码没有依据，仍答 task_not_found（Analyze 的 “没有 Meshy 模型” 404 与 Image to 3D 的非匹配任务 404）。错误体 type 随状态码取 not_found（404）或 invalid_input（400），原件的 type 说明只写 “随 code 而定”，没有逐码列出，为构造。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（Error.code 的已记录错误码列表（input_task_not_found、input_task_not_ready）；PrintAnalyzeRequest、PrintRepairRequest、PrintMultiColorRequest 的 input_task_id 说明（OpenAPI v2，2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：没有真实请求过这些来源；原件只在 Analyze、Repair、Multi-Color、绑骨、动画与图生图的 input_task_id 说明里写出两个码，其余路由（Retexture 与 Image to 3D 两条只写 404 而没写码，Remesh、Resize、Convert、UV 展开没有写来源不存在或未成功的拒绝），按 Error.code 的已记录码列表与同类路由类推为构造

#### `meshy-openapi-v2/processing-model-data-uri` · request-validation · gap

- 端点：`POST /retexture`、`POST /remesh`、`POST /resize`、`POST /convert`、`POST /uv-unwrap`、`POST /rigging`
- 行为：model_url 的 data URI 官方写法是 data:model/gltf-binary;base64,…，v1 时 Plinth 发 application/octet-stream。文档没有说明 v2 是否仍接受旧写法，也没有说明是否判断媒体类型；Plinth 迁移后改发官方写法，fake 接受 model/gltf-binary、model/gltf+json 与 application/octet-stream，拒绝其他类型，这是 fake 的取舍，不是官方行为。#1049 起 Plinth 按资产实际类型标注：GLB 发 model/gltf-binary，glTF 发 model/gltf+json（官方只有 Analyze Printability 页明写 GLB 与 glTF 两种写法、其他 data URI 答 400；Remesh、Convert、Retexture、Resize 页只写“必须是 GLB 或 glTF（data:model/gltf-binary;base64,…）”，没有给 glTF 的单独写法）。官方页没有说明带外部文件引用（外部 .bin 或贴图）的 glTF 作为 data URI 会怎样，fake 不判断 data URI 的内容与媒体类型是否相符、也不判断 glTF 的外部引用（没有依据，不编造）；Plinth 的资产库不接收引用外部文件的独立 glTF（带外部文件的 glTF 文件包是 application/zip，不在来源格式内，提交前拒绝），所以这种内联不会由 Plinth 发出。 #945 起绑骨也走 v2：官方 RiggingRequest 只写“a data URI of a GLB file”，没有给媒体类型示例，Plinth 与同批加工端点一样发 data:model/gltf-binary，fake 对绑骨的 data URI 只判 base64 形式、不判媒体类型（没有依据，不编造）。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（model_url 说明（OpenAPI v2，2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（RemeshRequest、ConvertRequest、RetextureRequest、ResizeRequest 的 model_url：“A data URI must hold a GLB or glTF file (data:model/gltf-binary;base64,...)”，没有说明外部引用（2026-12-09 读取，#1049））
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（Analyze Printability 请求的 model_url：data:model/gltf-binary 或 data:model/gltf+json，其他 data URI 答 400；Repair 页只写 gltf-binary（2026-12-09 读取，#1049））
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（RiggingRequest.model_url：路径以 .glb 结尾的 URL 或 GLB 的 data URI，没有写媒体类型（OpenAPI v2，2026-12-09 读取，#945））
- 核对日期：2026-12-09
- 计划：需要真实样本时按 Issue 声明走一次最低价请求（Convert 或 Resize，1 积分），先在 #944 的真实调用小节登记缺口并取得声明，再回灌 fake；#1049 的 glTF 写法（model/gltf+json）与外部引用的结果也只能由那次真实样本确认，本 Issue 不允许真实调用。
- Issue：#835、#944、#945、#1049

#### `meshy-openapi-v2/rigging-request` · request-validation · constructed

- 端点：`POST /rigging`
- 行为：v2 绑骨创建（#945）：input_task_id 与 model_url 二选一（都给答 400 parameters_conflict，都不给答 400 parameter_missing）；model_url 是路径以 .glb 结尾的 URL 或 GLB 的 data URI（只判形式，不判媒体类型）；animation_type 为 biped（默认）或 quadruped，四足带 skeleton_template 或 include_fingers true 答 400 parameters_conflict；height_meters 不为负；skeleton_template 九种取值（v2 默认 mixamo，v1 默认 meshyrig；v2 的 mixamo 与 meshyrig 不带手指时 28 根骨骼、单位为米，v1 默认为 24 根、厘米，官方迁移页）；include_fingers 为布尔；texture_image_url 在 v2 已无对应字段，答 400 parameter_unknown（官方迁移页：无替代，不发，Meshy 用 model_url 或来源任务自带的贴图）；其他未定义字段同样答 400 parameter_unknown。人形检查在任务运行时：没有人形或无法自动绑骨的模型任务以 task_error 码 model_not_riggable 失败并退积分（rig-non-humanoid 场景，v1 是创建时的 422）。拒绝文案为构造。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（RiggingRequest 与 createRiggingTask（OpenAPI v2，2026-12-09 读取，#945））
- 依据：https://docs.meshy.ai/api/v2/rigging.md（Rigging API 的参数、错误与任务失败说明（2026-12-09 读取，#945）（各端点页面由小模型摘要，只作对照，字段以 OpenAPI 原件为准））
- 依据：https://docs.meshy.ai/api/migrate-to-v2（Rigging：默认骨架、骨骼数量与单位、texture_image_url 移除（2026-12-09 读取，#945））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 绑骨没有真实请求过（3D 只走 fake，#945）；文档只给出 400 的原因、没有给出确切的错误文案，拒绝文案为构造；v2 默认骨架 mixamo 与骨骼数量、单位只来自官方迁移页的文字，没有真实文件核对

#### `meshy-openapi-v2/animation-request` · request-validation · constructed

- 端点：`POST /animations`
- 行为：v2 动画创建（#945）：rig_task_id 必填；action_id（0 到 32767）、action_ids（1 到 10 个、不重复）、motion_task_id 恰好给一个，给多个答 400 parameters_conflict，一个也不给答 400 parameter_missing、文案为官方的 action_id is required；post_process.operation_type 为 change_fps（fps 取 24、25、30、60，默认 30）、fbx2usdz、extract_armature，对应的 processed_* 输出字段才有文件、其余为 null；v1 的字段以外的未定义字段答 400 parameter_unknown；动作的 rig_type 与骨骼不符答 400（用 v1 动画库 2026-11-25 的 id 区间判断，库里没有的 id 不拒绝；错误码为构造，页面没有给出）；motion_task_id 配四足骨骼答 400（错误码为构造）。库内个别动作对部分双足骨骼不可用（400 This animation is no longer available）没有建模。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（AnimationRequest 与 createAnimationTask（OpenAPI v2，2026-12-09 读取，#945））
- 依据：https://docs.meshy.ai/api/v2/animation.md（Animation API：动作来源、后处理与输出（2026-12-09 读取，#945）（各端点页面由小模型摘要，只作对照，字段以 OpenAPI 原件为准））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 动画没有真实请求过（3D 只走 fake，#945）；文档没有给出确切的错误文案与部分错误码，拒绝文案与这些码为构造；动画库用的是 v1 库的 id 区间，v2 库（GET /v2/animations/library）没有读取过

#### `meshy-openapi-v2/text-to-motion-request` · request-validation · constructed

- 端点：`POST /text-to-motion`
- 行为：v2 文生动作创建（#945）：请求与 v1 相同（官方 Text to Motion 页写明“The request is the same”）。prompt 必填、最多 400 字符、只含空格答 400 prompt must not be empty；duration 必填、2 到 10 秒、0.5 秒步进，其他值答 400，文案为官方的 duration must be between 2 and 10 seconds in 0.5 second steps；mode 为 prime（默认，FBX，10 积分）或 swift（BVH，3 积分）；未定义字段答 400 parameter_unknown。提示词的内容审核 403 没有建模。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（TextToMotionRequest 与 createTextToMotionTask（OpenAPI v2，2026-12-09 读取，#945））
- 依据：https://docs.meshy.ai/api/v2/text-to-motion.md（Text to Motion API：参数、失败说明与输出（2026-12-09 读取，#945）（各端点页面由小模型摘要，只作对照，字段以 OpenAPI 原件为准））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 文生动作没有真实请求过（3D 只走 fake，#945）；官方只给了 prompt 为空与 duration 的两条文案，其余拒绝文案与错误码为构造

#### `meshy-openapi-v2/motion-create-response` · response-shape · constructed

- 端点：`POST /rigging`、`POST /animations`、`POST /text-to-motion`
- 行为：创建应答 202 为统一任务对象（PENDING，type 为 rig、animate、text-to-motion，input 为请求原样，consumed_credits 已带，无 result 别名），Location 为 /openapi/v2/tasks/{id}，任务只在 /tasks/{id} 读取与删除。output 按页面结构：绑骨为 rigged_character_glb_url、rigged_character_fbx_url 与 basic_animations（walking 与 running 各三个文件）；动画为 animation_glb_url、animation_fbx_url 与三个 processed_*（未做的为 null，不是空串）；文生动作为 motion_url、motion_format（fbx 或 bvh）、duration_ms（请求的时长）与 mode。轮询体的内容取自 v1 同类型的真实捕获，v2 外壳为构造；swift 的 BVH 片段与动画的 post_process 文件为构造。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（RigOutput、AnimateOutput、TextToMotionOutput 与三个创建的 202（OpenAPI v2，2026-12-09 读取，#945））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 的三个路由没有真实请求过（3D 只走 fake，#945）；轮询体来自 v1 的真实捕获（meshy-openapi-v1 条目）

#### `meshy-openapi-v2/motion-pricing` · pricing · constructed

- 端点：`POST /rigging`、`POST /animations`、`POST /text-to-motion`
- 行为：沿用 v1 的积分表（#945 按官方 Pricing 页逐项核对，价格数值不变）：绑骨 5（四足同价，手指骨骼不加价）；动画每个动作 3，action_ids 按个数乘（10 个动作 30），motion_task_id 按一个动作计（页面没有给出 motion_task_id 与 post_process 的单独价格，构造）；文生动作 prime 为 10、swift 为 3。Catalog 的 native_pricing 与此一致（rigging 5、animation 3、text-to-motion 10）。
- 依据：https://docs.meshy.ai/api/pricing.md（Pricing：Rigging 5、Animation 每个动作 3（至多 10 个）、Text to Motion prime 10 与 swift 3（2026-12-09 读取，#945））
- 依据：https://docs.meshy.ai/api/v2/rigging.md（示例任务 consumed_credits 为 5，四足同价、手指骨骼不加价（2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 路由没有真实扣费过；v1 同 Offering 的价格有真实样本（meshy-openapi-v1 条目）

#### `meshy-openapi-v2/rigging-source-task-rules` · request-validation · constructed

- 端点：`POST /rigging`、`POST /animations`
- 行为：来源任务的拒绝（#945）：绑骨的 input_task_id 不存在或不属于账号答 400 input_task_not_found，未完成答 400 input_task_not_ready，没有预览图的任务（Convert，或没有 auto_size 的 Resize）答 404 input_task_unsupported，来源超过 380000 三角形答 400（页面只在文字里写限制，错误码 input_task_unsupported 为构造；v1 实测是受理后任务失败），include_fingers 配四边形来源答 400 input_task_unsupported（官方码，文案沿用 v1 的真实文案）；动画的 rig_task_id 不存在答 404 input_task_not_found，未完成答 400 input_task_not_ready，不是绑骨任务答 400 input_task_unsupported；motion_task_id 页面没有给出码，按同一口径构造。其他类型的来源（例如图片任务）页面没有写拒绝，不拦。motion_task_id 的片段 3 天后删除（404）没有建模。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（RiggingRequest.input_task_id、AnimationRequest.rig_task_id 与 motion_task_id 的说明（OpenAPI v2，2026-12-09 读取，#945））
- 依据：https://docs.meshy.ai/api/v2/rigging.md（Rigging API 的 400、404 错误说明（2026-12-09 读取，#945）（各端点页面由小模型摘要，只作对照，字段以 OpenAPI 原件为准））
- 核对日期：2026-12-09
- 没有真实样本的原因：没有真实请求过这些来源；错误码与文案多为构造（页面只列出码与原因），面数为 fake 的估算
- 备注：绑骨来源面数上限 2026-12-09（#1063）按 OpenAPI v2 原件复核：RiggingRequest.input_task_id 与 model_url 都写 at most 380,000 triangles（a quad counts as 2），model_url 超过答 400；v2 Rigging 页（llms-full 的参数说明与 Failure modes）对 input_task_id 也写超过答 400，但没有给出错误码；fake 的 380000 与之一致，只对 input_task_id 来源按估算面数判（quad 来源 190000 面恰为 380000 三角形放行、190001 面起拒绝），model_url 的模型字节不解析、不判面数。

#### `meshy-openapi-v2/motion-v1-source` · other · gap

- 端点：`POST /rigging`、`POST /animations`
- 行为：页面没有说明跨版本的来源：v1 创建的绑骨任务（迁移前已完成、仍在 48 小时可用窗口内的任务）能否作为 v2 动画的 rig_task_id，以及 v1 创建的生成、加工任务能否作为 v2 绑骨的 input_task_id。官方 Tasks 页写明 v1 创建的任务可在 /v2/tasks/{id} 按同一 ID 读取，OpenAPI 写“A SUCCEEDED Rigging task of yours”，没有区分版本。fake 的任务库在版本间共享，接受这些任务，但这是 fake 的实现，不是官方行为。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（AnimationRequest.rig_task_id、RiggingRequest.input_task_id 的说明：没有区分创建任务的 API 版本（OpenAPI v2，2026-12-09 读取，#945））
- 依据：https://docs.meshy.ai/api/migrate-to-v2（Task reads：v1 创建的任务可在 /v2/tasks/{id} 读取（2026-12-09 读取））
- 核对日期：2026-12-09
- 计划：在途的 v1 任务不重提交，Plinth 按任务冻结的 v1 路由读取；发布后用户拿迁移前的绑骨任务继续做动画，是这一缺口的唯一真实路径（48 小时窗口）。需要真实样本时按 Issue 声明走一次最低价请求（动画 3 积分），先在 #945 的真实调用小节登记缺口并取得声明，再回灌 fake。
- Issue：#835、#945

#### `meshy-openapi-v2/text-to-image-request` · request-validation · constructed

- 端点：`POST /text-to-image`
- 行为：v2 文生图（#947）：ai_model（nano-banana、nano-banana-2、nano-banana-2-lite、nano-banana-2-1、nano-banana-3（#1471）、nano-banana-pro 与五个 GPT Image 名，区分大小写）与 prompt 必填（缺失答 400 parameter_missing，全空白或不在枚举内答 400 parameter_invalid_value）；v1 的 remove_background 已移除，哪怕给 false 也答 400 parameter_unknown 并提示改用 background；页面没有定义的字段答 parameter_unknown；background 取 transparent（默认）或 opaque；aspect_ratio 取七种，3:2 与 2:3 只收 GPT Image 系（nano-banana 答 400）；generate_multi_view 为 true 时不得带 aspect_ratio（页面原文 aspect_ratio cannot be set when generate_multi_view is true）也不得带 background opaque（页面原文 background cannot be opaque when generate_multi_view is true），都答 400 parameters_conflict；pose_mode 取 a-pose 或 t-pose。拒绝码里页面只写了状态与文案的，码是构造的（parameters_conflict、parameter_invalid_value 取自 Errors 页的码表）。
- 依据：https://docs.meshy.ai/api/v2/text-to-image（POST /openapi/v2/text-to-image：参数与 Failure modes（2026-12-09 读取，#947））
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（TextToImageRequest（OpenAPI v2 原件，2026-12-09 读取，#947））
- 依据：https://docs.meshy.ai/api/v2/errors.md（Request error codes（2026-12-09 读取，#947））
- 依据：https://docs.meshy.ai/en/api/changelog（2026-12-17：nano-banana-3 可用于 v1 与 v2，参数同 nano-banana-2-1，每次 4 积分，不需要 Pro 套餐，带 pose_mode 时保留所选模型（2026-12-30 读取，#1471））
- 核对日期：2026-12-30
- 没有真实样本的原因：v2 文生图没有真实请求过；v1 同端点只有创建与轮询的真实样本，没有这些拒绝的真实文案
- 备注：nano-banana-pro 与带 pose_mode 的 nano-banana 在低于 Pro 的套餐上答 402，fake 以注入场景 plan-too-low 模拟（见 meshy-openapi-v2/plan-upgrade-402）；nano-banana-3 不要求 Pro 套餐（Changelog 2026-12-17）；ai_model 取值、aspect_ratio 枚举、3:2 的限制与两条互斥文案均出自页面。

#### `meshy-openapi-v2/image-to-image-request` · request-validation · constructed

- 端点：`POST /image-to-image`
- 行为：v2 图生图（#947）：文生图的全部规则，另有 reference_image_urls（1 至 5 张，空数组或超过五张答 400 parameter_out_of_range，内联图片的像素范围问题答 400 input_file_invalid，规则沿用 v1 的内联图判断）与 input_task_id 二选一（reference_image_urls 不是数组、input_task_id 不是字符串答 400 parameter_invalid_type，不当作可用来源；都没有答 400 parameter_missing，页面原文 Either reference_image_urls or input_task_id must be provided；都给时 input_task_id 优先，参考图不读取）；input_task_id 指向本账号已成功的文生图或图生图任务，任务不存在答 404 input_task_not_found，类型不符答 400 input_task_unsupported，未成功答 400 input_task_not_ready（状态出自页面，码取自 Errors 页码表）；pose_mode 不是图生图的字段，答 400 parameter_unknown。
- 依据：https://docs.meshy.ai/api/v2/image-to-image（POST /openapi/v2/image-to-image：参数与 Failure modes（2026-12-09 读取，#947））
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（ImageToImageRequest（OpenAPI v2 原件，2026-12-09 读取，#947））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 图生图没有真实请求过
- 备注：input_task_expired（超过保留期的来源任务）fake 不模拟；Plinth 的 Schema 只发 reference_image_urls，不发 input_task_id。

#### `meshy-openapi-v2/image-create-response` · response-shape · constructed

- 端点：`POST /text-to-image`、`POST /image-to-image`
- 行为：创建应答 202 为统一任务对象（PENDING，type 为 text-to-image 或 image-to-image，input 为请求原样，consumed_credits 已带，无 result 别名），Location 为 /openapi/v2/tasks/{id}，任务只在 /tasks/{id} 读取与删除，没有按类型的读取路由；成功后 output 只有 image_urls（签名 URL 数组，成功时 expires_at 非空）。background 默认 transparent：fake 对没有 background 或为 transparent 的请求画透明底 PNG（有 alpha 通道），opaque 则画不透明底；generate_multi_view 为 true 时交付三张图（页面写“通常三张”）且恒为透明底；nano-banana 系带 pose_mode 时图恒为 3:4，不论 aspect_ratio（页面原文），GPT Image 系保持 aspect_ratio。轮询体的内容取自 v1 同类型的真实捕获，v2 外壳为构造；v1 路由创建的任务在 v1 路由读取不变（在途旧任务排空）。
- 依据：https://docs.meshy.ai/api/v2/text-to-image（Returns 与 Text to Image output（2026-12-09 读取，#947））
- 依据：https://docs.meshy.ai/api/v2/image-to-image（Returns 与 Image to Image output（2026-12-09 读取，#947））
- 依据：https://docs.meshy.ai/api/v2/tasks.md（The task object（2026-12-09 读取，#947））
- 依据：https://docs.meshy.ai/en/api/changelog（2026-12-17：nano-banana-3 可用于 v1 与 v2，参数同 nano-banana-2-1，每次 4 积分，不需要 Pro 套餐，带 pose_mode 时保留所选模型（2026-12-30 读取，#1471））
- 核对日期：2026-12-30
- 没有真实样本的原因：v2 图片任务没有真实请求过；真实 v1 样本只有 nano-banana-pro 与 nano-banana-2 的 1:1 单图
- 备注：fake 的透明底是按页面“Meshy 移除背景、返回透明 PNG”画的；真实输出是否带 alpha、抠图质量没有样本（页面还写移除失败时任务仍成功并返回原图，fake 不模拟失败）。

#### `meshy-openapi-v2/image-pricing` · pricing · constructed

- 端点：`POST /text-to-image`、`POST /image-to-image`
- 行为：按 Pricing 页（2026-12-09 读取）计价：文生图 nano-banana 3、nano-banana-2 6、nano-banana-2-lite 3、nano-banana-2-1 4、nano-banana-3 4（2026-12-30 读取，#1471）、nano-banana-pro 9、GPT Image 系 9；图生图同价，GPT Image 系为 12。与 v1 同端点的真实价格（nano-banana-pro 9、nano-banana-2 6）一致，迁移页写明“Credits don't change”；Catalog 自 #1471 起只有 nano-banana-3，native_pricing 基础价 4。
- 依据：https://docs.meshy.ai/api/pricing.md（Image generation（2026-12-09 读取，#947））
- 依据：https://docs.meshy.ai/api/migrate-to-v2/reference（Text to Image and Image to Image：Credits don't change（2026-12-09 读取，#947））
- 依据：https://docs.meshy.ai/en/api/changelog（2026-12-17：nano-banana-3 可用于 v1 与 v2，参数同 nano-banana-2-1，每次 4 积分，不需要 Pro 套餐，带 pose_mode 时保留所选模型（2026-12-30 读取，#1471））
- 核对日期：2026-12-30
- 没有真实样本的原因：v2 路由没有真实扣费过；v1 同 Offering 的价格有真实样本（nano-banana-pro 9、nano-banana-2 6），nano-banana-3 没有真实样本

#### `meshy-openapi-v2/plan-upgrade-402` · error-code-and-text · constructed

- 端点：`POST /text-to-image`、`POST /image-to-image`
- 行为：注入场景 plan-too-low（账号低于 Pro）时，页面写明需要 Pro 的请求答 402，错误体为 {type: permission_denied, code: plan_upgrade_required, message, doc_url: null}：nano-banana-pro（文生图带不带 pose_mode 都是，图生图同样），以及带 pose_mode 的 nano-banana；其余请求照常受理，nano-banana-3 带不带 pose_mode 都受理（#1471）。不注入时账号视为 Pro。页面没有写带 pose_mode 的 nano-banana-2 等模型需要什么套餐，fake 不拒绝；免费套餐拒绝大多数创建请求的行为没有模拟。
- 依据：https://docs.meshy.ai/api/v2/errors.md（402 Payment Required：plan_upgrade_required 的 type 与 code（2026-12-22 读取，#1194））
- 依据：https://docs.meshy.ai/api/v2/text-to-image（pose_mode 与 Failure modes：402 的套餐条件（2026-12-22 读取，#1194））
- 依据：https://docs.meshy.ai/en/api/changelog（2026-12-17：nano-banana-3 可用于 v1 与 v2，参数同 nano-banana-2-1，每次 4 积分，不需要 Pro 套餐，带 pose_mode 时保留所选模型（2026-12-30 读取，#1471））
- 核对日期：2026-12-30
- 没有真实样本的原因：没有用低于 Pro 的套餐真实请求过；页面只给出状态、type 与 code，message 是构造的
- 备注：普通余额不足（insufficient-balance）与 Key 额度（key-quota）场景不变。

#### `meshy-openapi-v2/image-plan-and-moderation` · error-code-and-text · gap

- 端点：`POST /text-to-image`、`POST /image-to-image`
- 行为：模型方的安全检查拒绝提示词时任务以 task_error 类型 invalid_input、码 provider_content_refused 失败，fake 没有这类失败的真实文案（可用 X-Fake-Task-Error 得到同形状的应答，文案是构造的）；套餐不足的 402 已按文档构造（见 meshy-openapi-v2/plan-upgrade-402），其 message 的真实文案仍缺。
- 依据：https://docs.meshy.ai/api/v2/text-to-image（Failure modes：402；Text to Image output：provider_content_refused（2026-12-09 读取，#947））
- 依据：https://docs.meshy.ai/api/v2/errors.md（Request error codes：plan_upgrade_required（2026-12-09 读取，#947））
- 核对日期：2026-12-09
- 计划：2D 属 dev-test 真实调用不限量的例外，但本迁移不发真实调用；需要真实文案时按 dev-test 的 2D 例外选最便宜的规格单次请求（nano-banana，3 积分，注意套餐），并在回复里写明目的与用量，再回灌 fake 与登记表。
- Issue：#835、#947

#### `meshy-openapi-v2/print-request` · request-validation · constructed

- 端点：`POST /print/analyze`、`POST /print/repair`、`POST /print/multi-color`
- 行为：v2 可打印性三端点（#946）。Analyze 与 Repair：input_task_id 与 model_url 二选一（同给答 400 parameters_conflict，都没有答 parameter_missing）；model_url 的 URL 路径以 .glb、.stl、.obj、.fbx 或 .gltf 结尾，data URI 在 Analyze 只收 data:model/gltf-binary 与 data:model/gltf+json（其他 data URI 答 400，页面原文），在 Repair 与其他处理端点同口径（fake 接受 model/gltf-binary、model/gltf+json、application/octet-stream）；printer_type 为 fdm（默认，最薄壁 1.0 mm）、sla（0.8）、full_color（2.0），其他值答 400；intended_print_height_mm 与 intended_print_longest_side_mm 为 1 到 1000 的数或 null，两个都给答 400 parameters_conflict，高度只收 GLB（input_task_id、.glb 的 URL 或 GLB 的 data URI）；Repair 另有 thumbnail_resolution（512 或 1024）；Repair 的 input_task_id 须带 GLB 模型（原件与页面：没有 GLB 的任务答 400；Analyze 任务只在分析的是任务或 .glb、.obj 文件时可用），fake 对 Multi-Color Print 任务（只有 3MF）与分析其他格式文件的 Analyze 任务答 400 input_task_unsupported（错误码为构造，页面只写 400）。Multi-Color：model_url 的路径以 .glb 或 .fbx 结尾，data URI 只收 GLB（OpenAPI 原件写 data:model/gltf-binary，fake 对 model/gltf+json 答 400，octet-stream 同其他处理端点）；max_colors 1 到 16（页面写“省略即默认 4，不要传 0”，fake 把 0 按 OpenAPI 的 minimum 1 答 400），style 为 realistic 或 cartoon，max_depth 为 3 到 6（0 等于省略），printer_brand 为九个品牌之一，没有 printer_type 与尺寸字段。三者对页面没有的字段答 400 parameter_unknown。拒绝文案与错误码取页面写明的码（parameter_missing、parameters_conflict），其余为构造。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（PrintAnalyzeRequest、PrintRepairRequest、PrintMultiColorRequest（OpenAPI v2，2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/analyze-printability.md（请求参数、默认打印尺寸、400 列表（2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/repair-printability.md（请求参数、默认打印尺寸、400 列表（2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/multi-color-print.md（请求参数、模型要求、400 列表（2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 的三个 print 端点没有真实请求过（3D 只走 fake，#946）；v1 的 print/analyze 与 print/multi-color 有真实样本（meshy-openapi-v1 条目），但请求规则与响应位置都改了；拒绝文案与各组合的判断为按 OpenAPI 原件与页面构造

#### `meshy-openapi-v2/print-create-response` · response-shape · constructed

- 端点：`POST /print/analyze`、`POST /print/repair`、`POST /print/multi-color`
- 行为：创建应答 202 为统一任务对象（PENDING，input 为请求原样，consumed_credits 已带，无 result 别名），Location 为 /openapi/v2/tasks/{id}，任务只在 /tasks/{id} 读取与删除，没有按类型的读取路由。output 按页面的输出结构：Analyze 为 { printability }（没有文件链接，也没有 v1 顶层体里的 _version 键）；Repair 为 model_urls（glb）、thumbnail_url 与 print_repair_report，任务对象顶层另有 intended_print（从创建应答起、每个状态都有，模型量过之前 longest_side_mm 与 dimensions_mm 为 null）；Multi-Color 为 { model_urls }，只含 3mf，没有 thumbnail_url。Analyze 的判定、metrics 与 thin_walls 取自 v1 真实样本（模板），intended_print 按请求的打印机与尺寸构造（默认 FDM、150 mm 高；wall_thickness_mm 随打印机；GLB 的 dimensions_mm 用样本的比例缩放）；Multi-Color 的轮询体取自 v1 真实捕获；Repair 在任何版本都没有真实捕获，轮询体取 UV 展开的模型与缩略图，print_repair_report 恒为 topology 路线（两项比例取 v1 分析样本的 0.1 %，低于触发壁厚重建的 5 %）。 任务对象 input 里以 data URI 发出的模型或图片按 TaskBase.input 的说明缩写为 data:…;base64,[omitted ~N]（N 取解码后的大小；页面说回显为一条短期链接，或没有副本时缩写；fake 不留副本，恒缩写，对所有 v2 任务生效），否则几十 MiB 的内联模型会被整个回显，而真实服务不会。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（PrintAnalyzeOutput、PrintAnalyzeOutputPrintability、PrintIntendedPrint、PrintRepairOutput、PrintRepairOutputReport、ModelOnlyOutput、PrintMultiColorTask、PrintRepairTask、PrintAnalyzeTask 与三个创建的 202（OpenAPI v2，2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/analyze-printability.md（Response、Output（printability）：页面写明 v2 没有 _version 字段（2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/multi-color-print.md（Response shape：output.model_urls.3mf，没有 thumbnail_url（2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（TaskBase.input：以 data URI 发出的图片或模型回显为短期链接，或缩写为 data:...;base64,[omitted ~N]（OpenAPI v2，2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 的三个 print 路由没有真实请求过（3D 只走 fake，#946）；Analyze 与 Multi-Color 的轮询体来自 v1 的真实捕获（meshy-openapi-v1/print-analyze-shape、print-multi-color-shape），v2 外壳与 intended_print 的随请求变化为构造；Repair 没有任何真实样本

#### `meshy-openapi-v2/print-pricing` · pricing · constructed

- 端点：`POST /print/analyze`、`POST /print/repair`、`POST /print/multi-color`
- 行为：Analyze 免费（consumed_credits 为 0，任何套餐都不返回 402）；Repair 10 积分；Multi-Color 10 积分（core.Credits）。三者与 v1 一致，价格数值不变；Catalog 的 meshy/processing/analyze-printability 与 multi-color-print 的 native_pricing（meshy.credit，基础 0 与 10）不动，repair-printability 保持 estimated_credits 10 与停用。
- 依据：https://docs.meshy.ai/api/pricing.md（Pricing：3D Printing 表 Analyze Printability Free、Repair Printability 10、Multi-Color Print 10（2026-12-09 复核，#946））
- 依据：https://docs.meshy.ai/api/v2/analyze-printability.md（Pricing：免费，consumed_credits 为 0（2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：v2 路由没有真实扣费过；v1 的 Analyze（0）与 Multi-Color（10）有真实样本的 consumed_credits，但没有账户余额前后对比；Repair 的 10 只来自 Pricing 页与页面示例

#### `meshy-openapi-v2/print-analyze-source-task-rules` · request-validation · constructed

- 端点：`POST /print/analyze`
- 行为：Analyze 的 input_task_id 须是本账号已成功的文生 3D（preview、refine 与一次完成三种类型）、图生 3D、多图生 3D、Retexture、它们的 Remesh，或 Repair Printability 任务；没有 Meshy 模型的任务（Convert、Resize、Multi-Color Print）答 404（页面原文 “Printability not available for this model”）。未成功的任务答 400 input_task_not_ready，不存在的任务答 404 input_task_not_found（#1075 起与 OpenAPI 原件一致）。状态码按 OpenAPI 原件与页面；fake 的文案为构造；页面没有列的类型（UV 展开、绑骨等）fake 的回答没有依据，记在 print-gaps 第 6 项。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（PrintAnalyzeRequest.input_task_id（OpenAPI v2，2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/analyze-printability.md（input_task_id 与 404 说明（2026-12-09 读取））
- 核对日期：2026-12-09
- 没有真实样本的原因：没有真实请求过这些来源；页面写了 404 与 “Printability not available for this model”，没有写这条 404 的错误码；OpenAPI 原件给不存在的任务写 input_task_not_found（404）、未成功的任务写 input_task_not_ready（400），fake 同码（#1075，见 meshy-openapi-v2/source-task-refusal-codes）；“没有 Meshy 模型” 的 404 页面没有写错误码，fake 答 task_not_found（fake 的取舍，记在 print-gaps 第 7 项）；类型清单之外的来源（UV 展开等）与 “上传文件的 Remesh” 页面没有展开，前者记为缺口，后者不判断

#### `meshy-openapi-v2/print-gaps` · other · gap

- 端点：`POST /print/analyze`、`POST /print/repair`、`POST /print/multi-color`
- 行为：v2 可打印性三端点有七处没有依据或没有建模：（1）Analyze 的来源模型要求，页面写 Meshy 6 或更新，OpenAPI 写 Meshy 5.3 或更新，两处互相冲突，fake 不判断来源的模型版本；（2）命中缓存的 Analyze 创建即答 SUCCEEDED、带 output、没有 Retry-After 头，fake 总是先答 PENDING（Plinth 的 Adapter 只读创建应答里的任务 id，之后一律轮询，不受影响）；（3）Multi-Color 的颜色检查（缺基础色贴图时创建答 400，或运行中以 model_missing_texture 失败）fake 不读模型文件，不会触发；（4）Repair 的 thin_wall 路线（faces_before、faces_after、applied）与非 GLB 来源时 model_urls 的键（输入文件的格式）fake 不建模，恒答 topology 路线与 glb；（5）v1 创建的任务 ID 能否作为 v2 print 端点的 input_task_id、v2 任务能否作为 v1 端点的来源页面没有说明（与 meshy-openapi-v2/image-to-3d-v1-processing-source 同类），fake 的任务库在版本间共享，接受这些任务，但这是 fake 的实现，不是官方行为；（6）Analyze 的 input_task_id 指向页面与原件都没有列出的类型（UV 展开、绑骨等）时官方如何回答没有依据，fake 按“没有 Meshy 模型”答 404，这是 fake 的取舍；（7）来源任务类型不符时的错误码：Analyze 的 “没有 Meshy 模型” 404（页面原文 Printability not available for this model）与 Image to 3D 的 “Unknown or non-matching ID” 404，页面与原件都没有写错误码，fake 的共享 v2 引擎答 task_not_found，这是 fake 的取舍；来源任务不存在与未成功的错误码已在 #1075 改为原件的 input_task_not_found 与 input_task_not_ready（见 meshy-openapi-v2/source-task-refusal-codes），Plinth 的 Adapter 不读这两个码。
- 依据：https://docs.meshy.ai/api/v2/openapi.yaml（PrintAnalyzeRequest、PrintMultiColorRequest、PrintRepairOutputReport（OpenAPI v2，2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/analyze-printability.md（input_task_id 的 Meshy 6 要求、Cached Results（2026-12-09 读取））
- 依据：https://docs.meshy.ai/api/v2/multi-color-print.md（Model requirements 与 Task failure（2026-12-09 读取））
- 核对日期：2026-12-09
- 计划：3D 不做真实调用，不为此申请真实请求；需要真实样本时，在 #946 的真实调用小节声明允许走真实、取得当次同意，并只用最低规格（Analyze 免费，一次探测可同时核对 _version 是否存在与缓存应答）取回，再按「真实结果回灌 fake」补进 fake，并把本条与上面的 constructed 条目改为 real。第 7 项不需要真实调用：在共享 v2 引擎里按原件改码（同时影响 #944 的加工端点），另开改动处理。
- Issue：#835、#946

### `hyper3d/api-v2`

#### `hyper3d-api-v2/check-balance` · response-shape · real

- 端点：`GET /check_balance`
- 行为：余额查询结构与缺 Key 的 401 UNAUTHORIZED。
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-text-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `hyper3d-api-v2/check-balance-usage` · response-shape · constructed

- 端点：`GET /check_balance`
- 行为：usage_page（从 1 起，每页至多 20 条，新的在前）返回 usage 列表；非法页码答 400 信封（#537）。
- 依据：https://docs.hyper3d.ai/en/api-specification/check-balance（Check balance）
- 依据：https://docs.hyper3d.ai/en/api-specification/check-balance（Check balance：usage_page，2026-11-25 复核（#579））
- 核对日期：2026-11-25
- 没有真实样本的原因：带 usage_page 的真实请求待真实一轮；#568 的一轮没有请求 usage_page
- 备注：2026-11-25 复核（#579）：usage 每页 20 条文档无法确认，文档取不到 schema，保持。

#### `hyper3d-api-v2/status-states` · state-machine · real

- 端点：`POST /status`
- 行为：子作业 Waiting → Generating → Done / Failed；400 校验信封；Waiting 的 queue_length 只出现在下一个排队的作业上（值 0）。
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-bang.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-texture-failed.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-text-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/providers/hyper3d/testdata/rodin-text-to-3d.candidate.json`（2026-10-26，captured，app_revision `unknown`，catalog_revision `2026-10-26.issue363-validator-and-issue358-input-reasons.1`）

#### `hyper3d-api-v2/status-queue-countdown` · state-machine · constructed

- 端点：`POST /status`
- 行为：排队期间第一个作业的 queue_length 逐次递减到 0。
- 依据：https://docs.hyper3d.ai/en/api-specification/check-status（Check status）
- 依据：https://docs.hyper3d.ai/en/api-specification/check-status（Check status：queue_length，2026-11-25 复核（#579））
- 核对日期：2026-11-25
- 没有真实样本的原因：真实排队中的取值未观测到
- 备注：2026-11-25 复核（#579）：queue_length 的数值模型（逐次递减）文档无法确认，文档取不到 schema，保持。

#### `hyper3d-api-v2/no-such-task` · error-code-and-text · constructed

- 端点：`POST /status`、`POST /download`
- 行为：未知 subscription_key 或 task_uuid 答 HTTP 201 {"error":"NO_SUCH_TASK"}；两种 ID 不能混用：/status 只认生成响应的 jobs.subscription_key，/download 只认顶层 uuid，把 uuid 或 jobs.uuids 里的作业 uuid 交给 /status、把 subscription_key 或作业 uuid 交给 /download 都答同一个 NO_SUCH_TASK（#837）。
- 依据：真实观测（charge_evidence_test.go）（2026-10-21）
- 依据：https://docs.hyper3d.ai/en/api-specification/errors（Errors：status 与 download 的 NO_SUCH_TASK，写明“两个标识符互换得 NO_SUCH_TASK”，2026-12-04 复核（#837））
- 依据：https://docs.hyper3d.ai/en/api-specification/check-status（Check status：Identifier 一节，2026-12-04 复核（#837））
- 依据：https://docs.hyper3d.ai/en/api-specification/download-results（Download results：Identifier 一节，2026-12-04 复核（#837））
- 核对日期：2026-12-04
- 没有真实样本的原因：未知 ID 的 NO_SUCH_TASK 是真实观测，但原始请求与响应没有作为脱敏样本入库；ID 互换的答复只有官方页面的文字，没有真实请求

#### `hyper3d-api-v2/download` · response-shape · real

- 端点：`POST /download`
- 行为：下载列表（name、url）；400 校验信封；作业未完成时为空列表。
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-text-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-bang.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-texture.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/providers/hyper3d/testdata/rodin-image-to-3d.candidate.json`（2026-10-28，captured，app_revision `b29265603b4fbb7efc25ba967a537b161153e023`，catalog_revision `2026-10-29.issue92-93-reference-key-quota.2`）

#### `hyper3d-api-v2/files-route` · artifact-shape · constructed

- 端点：`GET /files/{task_uuid}/{name}`
- 行为：文件主机不属于 API；提供下载列表指向的固定夹具（content type 按观测），Gen-2.5 的 PBR 包随请求（三角面数、贴图边长，#303）。
- 依据：https://docs.hyper3d.ai/en/api-specification/download-results（Download results）
- 依据：https://docs.hyper3d.ai/en/api-specification/rodin-gen2-5（Gen-2.5）
- 核对日期：2026-11-16
- 没有真实样本的原因：文件主机不在 API 样本里；PBR 包的面数与贴图边长按页面表与少数观测构造
- 备注：真实文件的体量与形状不复现：200 万面的展示请求交付的是 121,032 三角面上限的夹具，贴图是平涂。Quad 面换算三角面的系数 fake 与 Catalog 仍用 2.18（2026-11-13）；#568 的第二个样本 10000 面得 21002 三角面（约 2.10），只有两个观测点，系数未改，属构造。

#### `hyper3d-api-v2/rodin-shape` · response-shape · real

- 端点：`POST /rodin`
- 行为：multipart 提交，受理与拒绝都是 HTTP 201；文生、图生与 image_label 的回执结构。
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-text-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-image-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/evidence-376-rodin-labeled.candidate.json`（2026-11-19，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/providers/hyper3d/testdata/rodin-text-to-3d.candidate.json`（2026-10-26，captured，app_revision `unknown`，catalog_revision `2026-10-26.issue363-validator-and-issue358-input-reasons.1`）
- 样本：`internal/providers/hyper3d/testdata/rodin-image-to-3d.candidate.json`（2026-10-28，captured，app_revision `b29265603b4fbb7efc25ba967a537b161153e023`，catalog_revision `2026-10-29.issue92-93-reference-key-quota.2`）
- 备注：internal/providers/hyper3d 的两个样本里，图生的提交请求按 recipe 替换参考图（wire coverage 记为 derived）。

#### `hyper3d-api-v2/rodin-errors` · error-code-and-text · real

- 端点：`POST /rodin`
- 行为：201 加 error 的拒绝：INVALID_REQUEST、IMAGE_LABEL_LENGTH_TOO_LONG；缺 Key 401 UNAUTHORIZED。
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-text-to-3d.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/evidence-376-rodin-label-overflow.candidate.json`（2026-11-19，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `hyper3d-api-v2/submit-error-codes` · error-code-and-text · constructed

- 端点：`POST /rodin`、`POST /bang`、`POST /rodin_texture_only`
- 行为：API_NO_ACTIVE_SUBSCRIPTION（2026-11-12 观测到被拒，正文未保留）与文档列出的 API_PARALLELISM_LIMIT_REACHED、PERMISSION_DENIED、API_SUBSCRIPTION_PLAN_TOO_LOW、API_OBJECT_NOT_FOUND_ON_IMAGE、IMAGE_CONTENT_VIOLATION、API_UNKNOWN、NO_SUCH_TASK。
- 依据：https://docs.hyper3d.ai/en/api-specification/errors（Errors）
- 依据：#294 的真实提交被拒观测（2026-11-12）
- 依据：https://docs.hyper3d.ai/en/api-specification/errors（Errors：错误码集合与 fake 一致，2026-11-25 复核（#579））
- 核对日期：2026-11-25
- 没有真实样本的原因：这些码没有入库样本；API_NO_ACTIVE_SUBSCRIPTION 的真实正文未保留

#### `hyper3d-api-v2/rodin-gen25-values` · request-validation · constructed

- 端点：`POST /rodin`
- 行为：Gen-2.5 表单的取值规则（seed、mesh_mode、quality、texture_mode、quality_override 及 Quad 与档位上限、TAPose、quad_normal、image_label、参考图 1–5 张），越界答 INVALID_REQUEST。
- 依据：https://docs.hyper3d.ai/en/api-specification/rodin-gen2-5（Gen-2.5）
- 依据：https://docs.hyper3d.ai/en/api-specification/rodin-gen2-5（Gen-2.5：texture_mode、取值范围与档位，2026-11-25 复核（#579））
- 依据：https://docs.hyper3d.ai/en/api-specification/rodin-gen2-5（Gen-2.5：取值范围、texture_mode 含 legacy、Fast 模式条件与纹理分辨率表，2026-12-04 通读（#837））
- 核对日期：2026-12-04
- 没有真实样本的原因：拒绝值没有真实请求过；真实服务也可能答 HTTP 400 校验信封
- 备注：2026-12-04 复核（#837）：Gen-2.5 页现已把 legacy 列入 texture_mode（此前登记的“当前页不含 legacy”已过期），fake 收 legacy，与页面一致；seed 0–65535、quality_override 500–2000000（High 与 Extreme-High 到 2000000，其余档位到 1000000，Quad 另限 200000）、quality 预设表、reference_scale 下限等范围页面给出，fake 照此校验。页面把 texture_mode 的纹理分辨率表（2K/4K/6K/8K/12K）与 legacy 分开：表里没有 legacy 一行，fake 把 legacy 当 2K（构造）。Fast 模式（非 Extreme-High 档、glb/fbx/usdz、Raw、quality_override 不超过 20000）与低档 geometry_instruct_mode=creative 的限制未建模，见 hyper3d-api-v2/gen25-fast-and-plans。

#### `hyper3d-api-v2/gen25-enum-rules` · request-validation · constructed

- 端点：`POST /rodin`
- 行为：生成表单把页面列出的枚举与范围按页面取值校验，越界答 HTTP 201 INVALID_REQUEST（文案为 fake 自拟）：tier（Gen-2.5 五档、Gen-2、Sketch、Regular、Detail、Smooth；省略为 Regular）、geometry_file_format（glb、usdz、fbx、obj、stl）、material（PBR、Shaded、All、Hybrid、None）、geometry_instruct_mode（creative、faithful）、is_symmetric（symmetric、balanced、asymmetric、unknown）、detail_level（1–3 整数）、bbox_condition（恰好三个 1–2048 整数）、addons（只有 HighPack）。此前这些字段 fake 全部放行（#837）。
- 依据：https://docs.hyper3d.ai/en/api-specification/rodin-gen2-5（Gen-2.5：请求参数表，2026-12-04 通读（#837））
- 依据：https://docs.hyper3d.ai/en/api-specification/rodin-gen2（Gen-2：tier=Gen-2，2026-12-04 通读（#837））
- 依据：https://docs.hyper3d.ai/en/api-specification/rodin-gen1-1-5（Gen-1/1.5：tier=Sketch、Regular、Detail、Smooth，2026-12-04 通读（#837））
- 依据：https://docs.hyper3d.ai/en/api-specification/bbox-control（BBOX Control：三个 1–2048 整数，按 X 宽、Y 高、Z 长的顺序，2026-12-04 通读（#837））
- 核对日期：2026-12-04
- 没有真实样本的原因：拒绝值没有真实请求过，真实服务也可能答 HTTP 400 校验信封；页面没有写 bbox_condition 与 addons 在 multipart 里怎么编码，fake 同时读重复字段、name[] 与一个 JSON 数组字符串；Gen-2.5 页自己写“tier 默认 Regular”而 schema 只列五个 Gen-2.5 值，两者并存
- 备注：Plinth 不发送 bbox_condition、geometry_instruct_mode、is_symmetric、detail_level 与 soft，这些规则只防止 fake 放行官方会拒的值。

#### `hyper3d-api-v2/gen25-fast-and-plans` · request-validation · gap

- 端点：`POST /rodin`
- 行为：三处官方文字没有可观测的行为或拒绝，fake 未建模：（1）Fast 模式：tier 不是 Gen-2.5-Extreme-High、geometry_file_format 为 glb/fbx/usdz、mesh_mode 为 Raw、quality_override 不超过 20000 同时满足时触发，页面只写生成更快、preview_render 被忽略，fake 始终按样本列出预览文件；（2）geometry_instruct_mode=creative：2026-06 更新日志限制为 Gen-2.5-Medium 及以上，Gen-2.5 页写“可用性取决于 tier”，没有写低档显式传 creative 的结果；（3）Quick Start 的 Basic 与 Full 两档 API 权限（Basic 只允许 Gen-2.5-Extreme-Low、Gen-2.5-Low 与 Rigging，默认档需 Full；官网定价页另写 API 仅 Business/Enterprise，未复核），fake 没有账户档位，用权限类注入场景代替拒绝。Plinth 尚未接入的 /polygen、/images、/rodin_agentic、GET /rigging_animations 不铺 fake 路由。
- 依据：https://docs.hyper3d.ai/en/api-specification/rodin-gen2-5（Gen-2.5：Fast mode 与 geometry_instruct_mode，2026-12-04 通读（#837））
- 依据：https://docs.hyper3d.ai/en/get-started/quick-start（Quick Start：Basic 与 Full API access，2026-12-04 通读（#837））
- 依据：https://docs.hyper3d.ai/en/get-started/changelog（Changelog：2026-06 与 2026-07 的 geometry_instruct_mode 条目，2026-12-04 通读（#837））
- 核对日期：2026-12-04
- 计划：没有真实样本也没有官方拒绝文字，不凭猜测加行为。需要时由 Issue 声明单个 API 的真实调用（最便宜规格、当次同意）取得 Fast 模式的产物差异与低档 creative 的答复，回灌后改为 real；Plinth 接入 /polygen、/images 或动画列表时再铺对应路由。
- Issue：#837

#### `hyper3d-api-v2/rodin-pricing` · pricing · constructed

- 端点：`POST /rodin`
- 行为：回执的 consumed 按官方页价格表计（generationCharge）；Extreme-High 档多列额外网格。
- 依据：https://docs.hyper3d.ai/en/api-specification/rodin-gen2-5（Gen-2.5：价格表）
- 依据：游戏角色真实付费运行（扣 1 credit）（#294 后续，2026-11-13）
- 依据：https://docs.hyper3d.ai/en/api-specification/rodin-gen2-5（Gen-2.5：价格表与 fake 一致，2026-11-25 复核（#579））
- 核对日期：2026-11-25
- 没有真实样本的原因：2026-11-13 的运行没有录原始请求与响应

#### `hyper3d-api-v2/bang-shape` · response-shape · real

- 端点：`POST /bang`
- 行为：Bang 的提交回执与子作业流转（Generating > Waiting > Generating > Done）。
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-bang.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `hyper3d-api-v2/bang-input-modes` · request-validation · constructed

- 端点：`POST /bang`
- 行为：asset_id 与 model 恰好一个；asset_id 带 model/image/prompt 答 HTTP 400；model 缺 image 且 material 不是 None 答 INVALID_REQUEST；asset_id 指向 Bang 或 Texture 结果答 ASSET_NOT_AVAILABLE（#537）。 带 instruction（去掉空白后非空）的 model 模式同样要求 image，即使 material 为 None，缺图答 INVALID_REQUEST（#837）。
- 依据：https://docs.hyper3d.ai/en/api-specification/bang（Bang）
- 依据：https://docs.hyper3d.ai/en/api-specification/bang（Bang：asset_id 与 model 二选一，2026-11-25 复核（#579））
- 依据：https://docs.hyper3d.ai/en/api-specification/bang（Bang：image 在“使用 model 且 material 不是 None”与“使用 model 且使用 instruction”两种情况必填，2026-12-04 复核（#837））
- 核对日期：2026-12-04
- 没有真实样本的原因：冲突与缺图的拒绝状态没有真实请求过；来源未完成的 ASSET_NOT_AVAILABLE 为已观测
- 备注：2026-11-25 复核（#579），行为不动：asset_id 与 model 两者都没有时 fake 答 HTTP 201 INVALID_REQUEST，页面只写「both or neither is rejected」，没有给状态码与正文，当前页面正文与 fake 不一致，OpenAPI schema 取不到，待核对。 2026-12-04 复核（#837）：asset_id 模式的可选参数页面不含 instruction，fake 对它不做限制（未证实）；model 文件格式（obj、glb、stl、fbx、usd、usda、usdz、usdc）与大小未建模。

#### `hyper3d-api-v2/processing-output-formats` · request-validation · constructed

- 端点：`POST /bang`、`POST /rodin_texture_only`
- 行为：Bang 与 Texture 的 geometry_file_format 只收 glb、usdz、fbx、obj、stl 五种输出格式；usd、usda、usdc 是 Bang 的模型输入格式，不是输出格式，此前 fake 把它们当输出格式收下（#837）。
- 依据：https://docs.hyper3d.ai/en/api-specification/bang（Bang：geometry_file_format 取值，model 支持的输入格式，2026-12-04 复核（#837））
- 依据：https://docs.hyper3d.ai/en/api-specification/generate-texture（Generate texture：geometry_file_format 取值，2026-12-04 复核（#837））
- 核对日期：2026-12-04
- 没有真实样本的原因：拒绝值没有真实请求过，拒绝码与文案取自 fake 对其他取值的统一做法（HTTP 201 INVALID_REQUEST）

#### `hyper3d-api-v2/bang-pack-name-by-material` · artifact-shape · real

- 端点：`POST /download`
- 行为：Bang 完成后下载列表里模型文件的名字随材质：材质 None 的列表只有 base.glb（2026-10-29 样本，请求 material=None、Basic）；材质 PBR 且 High 的列表是一个 base_high_pbr.glb（2026-11-24 真实一轮，#568，文件名在样本的下载请求路径里）。fake 照此命名，Basic 的 PBR 为 base_basic_pbr.glb；Plinth 的下载规则按所选材质匹配（#834）。
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-bang.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/evidence-568-processing-high.candidate.json`（2026-11-24，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：只覆盖 None 与 PBR 两种材质；Shaded、All、Hybrid 见 hyper3d-api-v2/bang-pack-name-other-materials。None 配 High 的文件名同样没有样本，按 None 样本的 base.glb 构造；PBR 配 Basic 的 base_basic_pbr.glb 也没有样本，按 High 的命名构造。

#### `hyper3d-api-v2/bang-pack-name-other-materials` · artifact-shape · gap

- 端点：`POST /download`
- 行为：Bang 选 Shaded、All、Hybrid 时下载列表里模型文件的名字：官方没有文档化，也没有真实样本。fake 沿用 PBR 的名字 base_<分辨率>_pbr.glb（构造）；Plinth 的下载规则对这三种材质与 PBR 一样只认以 _pbr.glb 结尾的文件，上游若用别的名字，任务在上游完成并计费后按「上游未返回声明的模型文件」失败（有界，10 次轮询后，不可重试）。
- 依据：https://docs.hyper3d.ai/en/api-specification/bang（Bang：material 取值 PBR / Shaded / All / Hybrid / None，核对 2026-12-04（#834）；页面没有下载文件名）
- 核对日期：2026-12-04
- 计划：不收窄材质选项（#700 少限制用户）。需要这三种材质的真实文件名时，先在 Issue 的「真实调用」小节声明允许、列出 API 与预计费用，再按「一个 API 只走一次」各取一次最便宜的 Bang 样本，回灌 fake 后把本条改为 real；在那之前不凭猜测改 Plinth 的匹配规则。
- Issue：#834

#### `hyper3d-api-v2/texture-shape` · response-shape · real

- 端点：`POST /rodin_texture_only`
- 行为：Texture 的提交回执与完成后的下载列表。
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-texture.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `hyper3d-api-v2/texture-failed-tiny-model` · state-machine · real

- 端点：`POST /rodin_texture_only`
- 行为：模型是 400 字节单三角形 GLB 时官方受理（201），第一次轮询全部子作业 Failed，顶层 message 为 Invalid input.，下载为空列表。
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/hyper3d-api-v2-texture-failed.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `hyper3d-api-v2/texture-request` · request-validation · constructed

- 端点：`POST /rodin_texture_only`
- 行为：参考图字段 images 与单数 image 都收，合计恰好 1 张（取页面正文的较窄一侧，页面 schema 写 1–5 张，见 hyper3d-api-v2/texture-doc-conflicts）；material 只收 PBR、Shaded、All（取正文较窄一侧，schema 另有 Hybrid）；image_label 与超过 1024 字符的 prompt 按 Gen-2.5 规则拒绝（#537、#837）。
- 依据：https://docs.hyper3d.ai/en/api-specification/generate-texture（Generate texture）
- 依据：https://docs.hyper3d.ai/en/api-specification/generate-texture（Generate texture：material 与参考图数量，2026-11-25 复核（#579））
- 依据：https://docs.hyper3d.ai/en/api-specification/generate-texture（Generate texture：images 与 material 的 schema 与正文不一致，2026-12-04 复核（#837））
- 核对日期：2026-12-04
- 没有真实样本的原因：单数 image 是否仍被容忍待真实一轮
- 备注：#568 经 Plinth 的 Texture 请求（Catalog 用单数 image）被受理并完成，说明 2026-11-24 单数字段仍被容忍；但创建请求没有入库，fake 两个名字都收的规则没有真实样本，保持 constructed。 2026-12-04（#837）起 fake 对页面自相矛盾的 images 数量与 material 取较窄的正文一侧（此前取 schema 的较宽一侧），两处原文并列记在 hyper3d-api-v2/texture-doc-conflicts。

#### `hyper3d-api-v2/texture-doc-conflicts` · request-validation · gap

- 端点：`POST /rodin_texture_only`
- 行为：Generate Texture 页自相矛盾，fake 取较窄的正文一侧，不替官方裁决。（1）参考图数量：schema 写 images 为 1 <= items <= 5，正文写“Upload exactly one reference image and exactly one 3D model”，fake 收恰好 1 张（images 与单数 image 合计）；（2）material：schema 的取值含 Hybrid，正文写“material accepts PBR, Shaded, or All and defaults to PBR”，fake 收 PBR、Shaded、All，拒绝 Hybrid。Bang 页的 material 取值含 None 与 Hybrid，没有矛盾，fake 照收。此前 fake 取 schema 的较宽一侧（1–5 张、含 Hybrid）。
- 依据：https://docs.hyper3d.ai/en/api-specification/generate-texture（Generate texture：images 的 schema（Items 1 <= items <= 5）与 Input 一节正文“exactly one reference image”；material 的 schema（Value in PBR Shaded All Hybrid）与 Input 一节正文“PBR, Shaded, or All”，2026-12-04 通读（#837））
- 核对日期：2026-12-04
- 计划：需要裁决时由 Issue 声明 Texture 的单个真实调用（最便宜规格、当次同意）：一次 2 张参考图、一次 Hybrid，各取答复后回灌 fake 并改为 real；在此之前 Plinth 只发送 1 张参考图与 PBR，不依赖较宽一侧。
- Issue：#837

#### `hyper3d-api-v2/texture-pricing` · pricing · constructed

- 端点：`POST /rodin_texture_only`
- 行为：extreme-high 回执 consumed 为 2，其余模式为基础 0.5。
- 依据：https://docs.hyper3d.ai/en/api-specification/generate-texture（Generate texture）
- 依据：#187 的真实扣费观测（Basic 与 High 分辨率各扣 2）
- 依据：https://docs.hyper3d.ai/en/api-specification/generate-texture（Generate texture：价格与 fake 一致，2026-11-25 复核（#579））
- 核对日期：2026-11-25
- 没有真实样本的原因：扣费只在观测中出现，没有入库样本

#### `hyper3d-api-v2/rigging-submit` · response-shape · constructed

- 端点：`POST /rigging`
- 行为：提交回执是 {message: "Submitted.", uuid, jobs{uuids, subscription_key}, consumed: 0.5}，HTTP 201；子作业数沿用 Bang 样本的 4 个，状态与下载走共享的 /status、/download。
- 依据：https://docs.hyper3d.ai/en/api-specification/rigging（Rigging：Response fields，2026-12-04 通读（#838））
- 核对日期：2026-12-04
- 没有真实样本的原因：没有对 /rigging 发过真实请求（Issue #838 声明不允许走真实）；回执字段取自官方页的示例，真实子作业数未知

#### `hyper3d-api-v2/rigging-request` · request-validation · constructed

- 端点：`POST /rigging`
- 行为：asset_id 与 model 恰好一个；bone_template 区分大小写（auto/human/quadruped/bird/dragon/kaiju/custom），预设不得带 hierarchy 或 skeleton_description，custom 恰好带其一；geometry_file_format 为 glb/fbx/usdz；export_skeleton_type 非 rodin 须 asset_id 加 fbx；animation_preset 与 animation_files 互斥，in_place 不与 animation_files 并用；skinning_method 只收 shell、core。
- 依据：https://docs.hyper3d.ai/en/api-specification/rigging（Rigging：Request parameters 与 Export skeleton constraints，2026-12-04 通读（#838））
- 核对日期：2026-12-04
- 没有真实样本的原因：没有真实请求；拒绝时的错误码官方页没有给出，fake 统一答 HTTP 201 INVALID_REQUEST；skinning_method 官方页只在示例里出现（core、shell），未定义取值与默认值，fake 的拒绝是构造，Plinth 因此始终发送该字段（含默认 shell）、不依赖上游默认；不支持的上传格式、动画目录与动画 id、引擎骨架不兼容时的取消都没有建模
- 备注：官方页之间矛盾：Rigging 页把 conflicting input modes 列在 HTTP 201 加 error 的业务失败里，Bang 页写 HTTP 400 覆盖 conflicting input modes；fake 的 Rigging 按 Rigging 页答 HTTP 201 INVALID_REQUEST，Bang 保持原样（见 hyper3d-api-v2/bang-input-modes）。官方页另写「只有 uuid 非空且 error 缺失或为空的 HTTP 201 才算成功」，适配器按此检查 error。

#### `hyper3d-api-v2/rigging-errors` · error-code-and-text · constructed

- 端点：`POST /rigging`
- 行为：asset_id 不存在答 HTTP 201 NO_SUCH_TASK；来源未完成、是 Generate Texture、Bang 或 Rigging 的结果、或上传模型做的绑骨任务 uuid，答 HTTP 201 ASSET_NOT_AVAILABLE。
- 依据：https://docs.hyper3d.ai/en/api-specification/rigging（Rigging：asset_id constraints 与 Error handling，2026-12-04 通读（#838））
- 依据：https://docs.hyper3d.ai/en/api-specification/errors（Errors：NO_SUCH_TASK、ASSET_NOT_AVAILABLE）
- 核对日期：2026-12-04
- 没有真实样本的原因：没有真实请求；Rigging 页写明 Texture 产物不支持、上传模型任务 uuid 不能作 asset_id，但没有给错误码，ASSET_NOT_AVAILABLE 取自 errors 页对该码的描述（Bang 同一来源状态答该码为已观测，见 hyper3d-api-v2/bang-input-modes），Rigging 与 Bang 结果作来源的拒绝为推定
- 备注：官方页另写「模型须已确认」，fake 没有确认概念，完成的 Gen-2.5 任务即视为已确认。

#### `hyper3d-api-v2/rigging-pricing` · pricing · constructed

- 端点：`POST /rigging`
- 行为：每次提交 0.5 credits：提交时预留（回执 consumed 为 0.5，check_balance 的余额扣掉 0.5），全部子作业 Done 后扣除（出现 usage 记录），任务失败后释放（余额恢复、没有 usage 记录）。
- 依据：https://docs.hyper3d.ai/en/api-specification/rigging（Rigging：Pricing，2026-12-04 通读（#838））
- 核对日期：2026-12-04
- 没有真实样本的原因：没有真实扣费观测；usage 的 item 名 api_rigging_rodin 为构造，真实名称未见

#### `hyper3d-api-v2/rigging-download-file-name` · artifact-shape · gap

- 端点：`POST /download`
- 行为：官方 Rigging 页没有写输出文件名（仅动画目录预览有 <animation_id>.mp4 约定）。fake 的下载列表只有一个占位文件 rigged_model.glb，真实列表里有几个文件、叫什么、是否带动画或预览图都未知。适配器按下载列表里的 GLB 选取：下载条目没有可用地址的不作候选；唯一的 GLB 直接取；有多个时只取名字里有 rig、rigged 或 rigging 这个词（不分大小写，RIGModel 这类全大写接驼峰也认；original 这类词中间的 rig、right 这类以 rig 起头的其他词都不算；前面紧挨 un、non、not、no、without 的否定名如 UnRigged、not_rigged、no_rig 也不算）的那个，仍无法唯一确定则失败并说明原因；.glb 后缀不分大小写；没有 GLB 时在轮询上限后失败并说明原因（#848）。
- 依据：https://docs.hyper3d.ai/en/api-specification/rigging（Rigging：Polling and download，页面明确「does not specify output file names」，2026-12-04 通读（#838））
- 核对日期：2026-12-04
- 没有真实样本的原因：没有对 /rigging 发过真实请求，也没有已入库的下载列表样本
- 计划：首次真实交付可能因找不到必需产物而失败，带着这个缺口发布，风险写入发布说明。需要真实样本时另开 Issue，按 AGENTS.md「fake 不全」一条声明单个 API（上传模式、最小 fixture GLB、不带动画、0.5 credits）、取得当次同意后回灌，并把本条改为 real。
- Issue：#838、#848
- 备注：端点归属 2026-12-06 由 POST /rigging 改为 POST /download：文件名与产物形态是下载列表的行为，提交回执与参数校验由 rigging-submit、rigging-request 等条目覆盖（#848）。

#### `hyper3d-api-v2/rigging-artifact-form` · artifact-shape · gap

- 端点：`POST /download`
- 行为：fake 对 /rigging 交付的是固定的带单关节蒙皮的 fixture GLB（足够通过 fidelity skeleton 的检查），不是 Rodin 做出的骨架；真实交付的骨骼结构（骨骼数、命名、与所选 bone_template 的对应）、贴图是否复用、几何是否保持、单位与朝向都未验证，也没有真实的蒙皮 GLB 可对照。
- 依据：https://docs.hyper3d.ai/en/api-specification/rigging（Rigging：asset_id constraints（源资产不被修改，已确认贴图作为 PBR 复用），2026-12-04 通读（#838））
- 核对日期：2026-12-04
- 没有真实样本的原因：没有真实交付字节，fixture 的单关节蒙皮与 Rodin 的真实骨架不同
- 计划：随下载文件名那一项的真实样本一并核对；之前，Rodin 绑骨产物是否真带骨骼只有平台的 fidelity skeleton 检查把关，fake 不复现真实骨架。
- Issue：#838、#848
- 备注：端点归属 2026-12-06 由 POST /rigging 改为 POST /download：文件名与产物形态是下载列表的行为，提交回执与参数校验由 rigging-submit、rigging-request 等条目覆盖（#848）。

#### `hyper3d-api-v2/rigging-download-list-header` · artifact-shape · constructed

- 端点：`POST /rigging`、`POST /download`
- 行为：测试可控的绑骨下载列表（#848）：提交 POST /rigging 时带请求头 X-Fake-Download-List（JSON 数组，每项 name、可选 url、可选 fix_after_reads），该任务完成后的下载列表就是它：没有 url 的项指向 fake 自己的文件路由，给出的 url（含空串、空格、相对地址）原样列出，fix_after_reads 为 n 时前 n 次读取列原样 url、之后列 fake 的文件路由（地址随轮询恢复）；空数组即完成但列表为空；头不合法答 400。不带头时列表仍是单个占位文件 rigged_model.glb，默认行为不变；其他路由不读这个头。文件路由对 .glb 扩展名不分大小写。用来让 Adapter 的绑骨选取规则（同名先无效后有效、多个 GLB、rig 名与普通 GLB 并存、地址无效、地址恢复、否定词）经 fake 回归，不再手写 httptest。
- 依据：https://docs.hyper3d.ai/en/api-specification/rigging（Rigging：Polling and download，页面明确「does not specify output file names」，2026-12-04 通读（#838））
- 依据：https://docs.hyper3d.ai/en/api-specification/download-results（Download results：列表项为 name 与 url）
- 核对日期：2026-12-06
- 没有真实样本的原因：官方没有给绑骨输出文件名，也没有真实列表样本；这些列表形态是为检验 Plinth 的选取规则构造的，不是 Rodin 的观察
- 备注：#848：绑骨选取规则的回归经此注入，不再手写 httptest。

#### `hyper3d-api-v2/rate-limit-faults` · rate-limit-concurrency · constructed

- 端点：`POST /rodin`、`POST /bang`、`POST /rodin_texture_only`、`POST /rigging`
- 行为：rate-limit、5xx、超时与丢响应场景；并行上限 API_PARALLELISM_LIMIT_REACHED。
- 依据：https://docs.hyper3d.ai/en/api-specification/errors（Errors）
- 核对日期：2026-11-08
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `hyper3d-api-v2/real-round-568` · artifact-shape · real

- 端点：`POST /status`、`POST /download`
- 行为：Catalog 的处理表单（extreme-high、High、hd_texture）：子作业全部 Done 后下载列表给出一个 PBR 包，交付路径为 pack/glb/base_high_pbr.glb、model/gltf-binary；fake 的 Texture 包随之按分辨率命名（Basic 仍是 base_basic_pbr.glb）。
- 样本：`internal/testutil/fakeupstream/hyper3d/api-v2/testdata/evidence-568-processing-high.candidate.json`（2026-11-24，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：文件名在样本的下载请求路径里（下载列表的 name 已脱敏）；该样本是对照证据，不进 fake 模板。

#### `hyper3d-api-v2/texture-12288` · artifact-shape · constructed

- 端点：`GET /files/{task_uuid}/{name}`
- 行为：TextureModel 按表单给贴图边长，依 Generate Texture 页的分辨率表：texture_mode 低于 extreme-high 时 Basic 为 2K、High 为 4K，uhd_texture 只把基础色再抬一档（4K、8K）；extreme-high 时 Basic 为 6K、High 为 12288，uhd_texture 无影响；resolution=High 视同生成端的 HighPack；hd_texture 与最终分辨率无关（页面原文），不再被当作 uhd_texture（#837）。
- 依据：smoke-l5-hyper3d.py 经 Plinth 的真实一轮运行记录（5 个请求，只入库处理步骤的对照证据）（#568，2026-11-24）
- 依据：https://docs.hyper3d.ai/en/api-specification/generate-texture（Generate texture）
- 依据：https://docs.hyper3d.ai/en/api-specification/generate-texture（Generate texture：贴图分辨率表与 fake 一致，2026-11-25 复核（#579））
- 依据：https://docs.hyper3d.ai/en/api-specification/generate-texture（Generate texture：分辨率表与 hd_texture“独立于最终包分辨率”，2026-12-04 复核（#837））
- 核对日期：2026-12-04
- 没有真实样本的原因：12288 来自 #568 的私有媒体证据（该次请求带 hd_texture=true，按页面表无论 hd_texture 如何都是 12288），录制器不保存媒体字节；其他组合的边长按页面表推定；表里没有 legacy 一行

#### `hyper3d-api-v2/subjob-counts` · state-machine · constructed

- 端点：`POST /status`
- 行为：fake 的 Bang 任务固定 4 个子作业、Texture 3 个。
- 依据：smoke-l5-hyper3d.py 经 Plinth 的真实一轮运行记录（5 个请求，只入库处理步骤的对照证据）（#568，2026-11-24）
- 核对日期：2026-11-24
- 没有真实样本的原因：真实子作业数只有 3 个观测点（High PBR 来源任务的 Bang 6、上传模型带图的 Bang 8、Texture 4），不足以定规则；Adapter 只等全部 Done，不依赖数量
- 备注：evidence-568-processing-high 里能看到 6 个与 4 个子作业的状态；fake 未改。

### `openai/images-v1`

#### `openai-images-v1/generations-shape` · response-shape · real

- 端点：`POST /images/generations`
- 行为：JSON 请求，成功体为内嵌 base64 的 data[0].b64_json 加 usage（1024x1024 PNG）。
- 样本：`internal/testutil/fakeupstream/openai/images-v1/testdata/openai-images-v1-text-to-image.candidate.json`（2026-11-09，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `openai-images-v1/generations-errors` · error-code-and-text · real

- 端点：`POST /images/generations`
- 行为：缺 prompt 的 400 empty_string 与 text/plain 的 401。
- 样本：`internal/testutil/fakeupstream/openai/images-v1/testdata/openai-images-v1-text-to-image.candidate.json`（2026-11-09，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `openai-images-v1/size-format-background` · artifact-shape · constructed

- 端点：`POST /images/generations`、`POST /images/edits`
- 行为：按 size（auto 为 1024x1024）与 output_format 出图并回显实际尺寸、格式与 background，transparent 给带 alpha 的 PNG（#543）。
- 依据：https://platform.openai.com/docs/api-reference/images/（Images create）
- 核对日期：2026-11-24
- 没有真实样本的原因：已提交样本只请求过 1024x1024 png

#### `openai-images-v1/parameter-contract` · request-validation · constructed

- 端点：`POST /images/generations`、`POST /images/edits`
- 行为：size（16 的倍数、最长边 3840、比例 3:1、65.5 万至 829.4 万像素）、quality、output_format、background、moderation、n（1–10，不截断）、output_compression（0–100 对所有格式检查）、prompt 至多 32000 字符，非法值答沿用真实信封的 400（#543）。output_compression 与 png 或未写 output_format 同时出现时忽略、不再答 400：文档只写它用于 jpeg/webp，未写 png 会拒绝，也没有真实样本（2026-11-25 改）。
- 依据：https://platform.openai.com/docs/api-reference/images/（Images create）
- 核对日期：2026-11-25
- 没有真实样本的原因：这些拒绝没有真实请求过
- 备注：#816（2026-12-09 复核，只读文档，没有真实调用，仍为 constructed）：官方文档（OpenAI 与 Azure OpenAI how-to 2026-11-24）：2.5 系列接受 quality xhigh/max，size 两边 16 的倍数、任一边 ≤3840、总像素 655,360–8,294,400，高于 2560x1440 为实验性；平台 2.6-sunburst 与 Azure 2.5-sunburst 的对应关系文档未写明。Catalog 的 GPT Image 默认尺寸改为 1:1 的 Schema 最高规格 2880x2880（在该约束内，实验性档位），fake 照此约束接受并按该尺寸出图。

#### `openai-images-v1/fault-scenarios` · error-code-and-text · constructed

- 端点：`POST /images/generations`、`POST /images/edits`
- 行为：403、429、503 故障与内容审核拒绝。余额耗尽与 key 配额答 429（官方 error-codes 指南没有 402）：insufficient-balance 为 credit_balance_exhausted，key-quota 为 project_spend_limit_exceeded（OpenAI 没有按 key 的消费上限，取最接近的项目上限），type 均为 insufficient_quota，文案转述指南的原因（2026-11-25 由 402 改）。这些构造应答与内容审核拒绝的 param 为 null（官方 Error 的 param 可为 null；已提交样本里没有空串 param，2026-11-25 由空串改）。403 eca_access_denied 是网关形态，不是官方 code。
- 依据：https://developers.openai.com/api/docs/guides/error-codes（Error codes（2026-11-25 复核））
- 依据：https://github.com/openai/openai-openapi/blob/master/openapi.yaml（Error schema（param nullable））
- 核对日期：2026-11-25
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `openai-images-v1/no-picture-2xx-shapes` · response-shape · constructed

- 端点：`POST /images/generations`、`POST /images/edits`
- 行为：no-picture 场景（X-Fake-Scenario: no-picture，或测试 Key fake-no-picture[-<形态>]，形态也可由 X-Fake-No-Picture-Shape 指定，缺省 data-empty；Key 后缀不是已知形态时按自由后缀取缺省形态，请求头里的未知形态答 400）在请求通过校验后答不带图片的 2xx：data-absent（无 data 成员）、data-null、data-empty（data 为空列表）、data-not-list（data 是对象）、image-field-missing（一条无 b64_json、带 revised_prompt 与另一图片字段）、b64-empty（b64_json 为空串）、refused（data 为空列表并带 moderation_blocked 的 error 对象，message 复述提示词）、no-content（HTTP 204 无正文，X-Request-Id 回显请求带来的值）；其余形态都带固定的 X-Request-Id。形态取自 Plinth #802 取证记录的字段结构（schemaimages 的 data_absent、data_empty、data_not_list、image_field_missing、upstream_refused），供 no_picture_evidence_test 经 Adapter 走 fake，不再手写 HTTP 桩。
- 依据：https://github.com/openai/openai-openapi/blob/master/openapi.yaml（ImagesResponse 只要求 created，data 不在 required 里；Image 没有 required 成员，b64_json 可缺席（2026-12-06 核对））
- 依据：https://developers.openai.com/api/docs/guides/error-codes（Error codes：moderation_blocked 等错误 code 的词汇（官方只把它们写成 4xx 错误，2xx 正文里的 error 对象为构造））
- 核对日期：2026-12-06
- 没有真实样本的原因：官方 API 与网关都没有记录过这类 2xx 无图应答，没有已提交的样本；形态只来自官方 schema 允许缺席的成员与 Plinth 线上日志的字段结构，不是真实应答的拷贝。

#### `openai-images-v1/no-picture-2xx-trigger` · response-shape · gap

- 端点：`POST /images/generations`、`POST /images/edits`
- 行为：未知：真实网关在什么条件下对 gpt-image-2 答 2xx 无图、各形态的出现频率、2xx 正文里 error 对象的真实措辞、是否带自己的 X-Request-Id、204 是否真有；fake 的 no-picture 只按请求里的场景与形态触发，不随提示词、尺寸或质量变化。
- 依据：#802 线上 gpt-image-2 的“上游完成但未返回图片”事件（日志只留了字段结构，没有留脱敏的原始应答）
- 核对日期：2026-12-06
- 计划：再出现该事件时按 #804 的取证日志取脱敏样本（只留字段结构与状态、请求 ID），按“真实结果回灌 fake”流程替换构造的形态并改为 real；不为此发起新的真实调用。
- Issue：#802、#804、#811

#### `openai-images-v1/quality-max` · request-validation · real

- 端点：`POST /images/generations`
- 行为：quality=max 被接受：2026-11-25 网关对 gpt-image-2.6-sunburst 的 1024x1024、quality=max 文生图答 200，响应回显 quality max，usage 为 14 个输入文本 token、7024 个输出图像 token（按官方 30 美元/百万输出 token 约 0.21 美元），响应结构与 low 的样本相同。官方图像生成指南（2026-11-25）也写明 2.6 与 2.5 的 Sunburst、Flare 支持 xhigh 与 max，此前“两页冲突”的说法不再成立。xhigh 未实发，按同一读法接受；edits 见下一条。
- 样本：`internal/testutil/fakeupstream/openai/images-v1/testdata/openai-images-v1-quality-max-2026-11-25.candidate.json`（2026-11-25，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `openai-images-v1/quality-max-edits` · request-validation · constructed

- 端点：`POST /images/edits`
- 行为：图像编辑同样接受 quality=max 与 xhigh（与 generations 同一参数校验）。
- 依据：https://developers.openai.com/api/docs/guides/image-generation.md（quality（2026-11-25：2.6 与 2.5 的 Sunburst、Flare 支持 xhigh 与 max））
- 依据：#608 generations 的真实观测（openai-images-v1-quality-max-2026-11-25.candidate.json）
- 核对日期：2026-11-25
- 没有真实样本的原因：本轮只实发了一次 generations（用户同意的范围）；edits 的 quality=max 没有真实样本。

#### `openai-images-v1/edits-shape` · response-shape · real

- 端点：`POST /images/edits`
- 行为：multipart 编辑（参考图在 image 分片，Plinth 写 image[]，fake 两种都收），成功体与生成相同；缺参数 400 missing_required_parameter。
- 样本：`internal/testutil/fakeupstream/openai/images-v1/testdata/openai-images-v1-image-to-image.candidate.json`（2026-11-09，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `openai-images-v1/edits-mask-and-count` · request-validation · constructed

- 端点：`POST /images/edits`
- 行为：至多 16 张图（array_above_max_length）；mask 须为带 alpha、与首图同尺寸同格式的 PNG，否则 400 invalid_image（param mask）：同格式按字节嗅探比较（PNG/JPEG/WebP/GIF 的文件头），不看 Content-Type 或文件名，JPEG/WebP 首图配 PNG mask 即拒绝（#582，2026-11-25 起强制）；每张图与 mask 都须小于 50MB，否则 400 image_file_too_large；带 mask 只改透明像素，输出按请求的 size（为 auto 或缺省时取首图尺寸；与首图不同时按最近邻重画，构造）（「透明 = 编辑」的极性已由 #687 的真实探针印证，样本未入库，见 openai-images-v1/edits-mask-follow）；model 可省略（默认 gpt-image-2.6-sunburst）。既非 multipart 也非 JSON 的编辑请求答 400 Invalid Content-Type（code、param 为 null）。拒绝文案（含同格式那条）均为构造。Plinth 一侧：MCP generate_image 在提交前按字节嗅探第一张参考图，不是 PNG 即答 mask_format_mismatch，不会把不同格式的组合发到上游。
- 依据：https://developers.openai.com/api/reference/resources/images/methods/edit（Create image edit）
- 依据：https://developers.openai.com/api/docs/guides/image-generation（Edit images（mask 要求：同格式同尺寸、小于 50MB、带 alpha 通道））
- 核对日期：2026-11-25
- 没有真实样本的原因：mask 规则与 50MB 限制出自 image-generation guide（编辑参考本身没有），网关对这些拒绝（含同格式）的状态码与措辞未记录；需真实否定探测确认

#### `openai-images-v1/edits-mask-follow` · artifact-shape · constructed

- 端点：`POST /images/edits`
- 行为：带 mask 的编辑只在 background 显式为 opaque 或 transparent、且 prompt 含「masked area」时按蒙版编辑（只改透明像素；输出尺寸等于首图时其余像素不变，size 要求别的尺寸时整图按该尺寸重画，#1107）；选区内含纯白像素（调用方把透明图铺白后）时只在选区中部作画，中间留一块被包住的纯白，四周都改成底色，原来有内容的地方也一样（#1349）：底色与白色相差至多 2，紧挨新画面的两像素相差 10；选区外的内容每通道改动 7；全图不透明（数值取自下列真实观察，位置为构造）；background 为 auto 或缺省、或 prompt 没有指向蒙版区域时，答真实网关出现过的失真形态：蒙版透明处被擦成 alpha 0 的空洞，其余像素整体改色（fake 取 RGB 反相）。真实网关并不确定（GPT Image 的 mask 只是引导），fake 把规则固定下来，测试检查的是请求形态。Plinth 一侧：gpt-image-2 图生图带 mask 时 background 经 forced_when 固定为 opaque，prompt 经 provider_options.prompt_wraps 包成「Edit only the masked area: …」。
- 依据：#687 真实探针观察（2026-11-27，gpt-image-2.6-sunburst，quality=low，1024x1024 合成图，约 60 次，样本保存在工作树外、未入库）（铺白 + opaque + 指向 masked area 的提示词 12/12 按蒙版编辑；background=auto 0/12；不指向 masked area 的短提示词 0–1/3；带 alpha + transparent + 英文明确提示词约 3/4）
- 依据：#1107 声明的一次真实局部重绘（2026-12-23，gpt-image-2.6-sunburst，1024x1024，quality=low，background=opaque，透明底部件铺白加 1 张蒙版，用量 1900 token，只发一次；120x120 裁片在 internal/providers/imagewire/testdata/lantern-*.png）（返回 1024x1024 RGB，与请求尺寸一致；原透明区离纯白的最大通道偏差 p50=1、p99=2、p99.9=9，新轮廓外侧约 3 像素处有一圈偏差 9 到 11 的光晕；被换掉的东西露出的地方是同样的白底；选区外也被改画（通道差 p50=7、p90=20），新画面略微画出选区）
- 依据：https://developers.openai.com/api/docs/guides/image-generation（Edit images（GPT Image 的 mask 是 prompt 驱动的引导，可能不严格遵循形状））
- 核对日期：2026-12-23
- 没有真实样本的原因：#687 探针与 #1107 的整张结果都未作为 wirefixture 候选入库（只有 #1107 的裁片入库，不含 HTTP 交换），所以不能标 real；transparent 路径在真实网关上成败参半，fake 一律按蒙版编辑，属于构造；失真的具体像素（空洞内 RGB、改色方式）是近似，不是逐像素复现。
- 备注：来源 #687；结果后处理已在 #1107 做（按蒙版合成回原图）；白底偏差、返回尺寸与选区外改动已按 #1107 的真实结果回灌（#1349）；失真像素仍待真实样本核对。

#### `openai-images-v1/edits-json-body` · request-validation · constructed

- 端点：`POST /images/edits`
- 行为：application/json 编辑请求：images 为 1–16 个 {image_url | file_id}、mask 为 {image_url | file_id}（恰好其一），与 multipart 共用同一套校验（model 默认、n 须为 JSON 整数、size、枚举、16 张上限报在 images、50MB、mask 规则），同样输入的结果与 multipart 逐字节相同。image_url 接受 base64 data URL 与 fake 可取回的 http(s) 地址（取不到答 400 invalid_value）；fake 没有 Files API，任何 file_id 答 400 invalid_value「No such File object」。缺 images 答 missing_required_parameter，非数组 invalid_type，空数组 empty_array，条目非对象 invalid_type、两者皆无 missing_required_parameter；mask 两者都给或都不给答 400；JSON 解析失败答 could not parse（code、param 为 null）。Plinth 仍发 multipart，本分支只由 fake 测试与 fake 栈冒烟（直连 fake）覆盖。
- 依据：https://developers.openai.com/api/reference/resources/images/methods/edit（Create image edit（application/json：images[]、mask、image_url、file_id））
- 核对日期：2026-11-25
- 没有真实样本的原因：没有 JSON 编辑的真实样本；参考页只给结构，未给 file_id 未找到、URL 取不到等拒绝的状态码与措辞，均为构造

#### `openai-images-v1/generated-picture-byte-weight` · artifact-shape · constructed

- 端点：`POST /images/generations`、`POST /images/edits`
- 行为：生图与编辑的图可按测试要求做到真实大图的字节量级（b64_json 内的 PNG/JPEG），生成图作三视图正面或参考图时能超过图生图 Offering 的 max_bytes、走到冻结前压缩。体积选择共用 fakeupstream 的 weight.go：请求头 X-Fake-Response-Bytes（X-Fake-Response-Filler: noise 换不可压缩填充）、测试键 fake-response-bytes-<n>[-noise]、提示词标记 [[fake:picture-bytes:<n>[:noise]]]（部署的 fake 栈只能经对话改提示词），以及 fake 控制面 PUT /fake/control/picture-weight 的全栈体积（{bytes, min_pixels, filler}，DELETE 复位；能覆盖三视图正面这种提示词由 Plinth 自己写的图）。填充是解码器跳过的块（PNG 的 tEXt 或私有 faKe 块、JPEG 的 COM 段），像素、尺寸、格式不变；文本填充可压缩、噪声填充为确定性 xorshift 字节不可压缩；上限 64 MiB，填充结果有界缓存。默认不填充，fake 图仍是几百 KB。回归：fakeupstream 与本版本的 weight 单测；fake 栈 smoke-fake-stack.py three-view 场景的「three-view heavy front」先经 Plinth 提示词带标记生成一张 20,000,000 字节的 Gemini 图，再用全栈体积让 Gemini 正面图 20,000,000 字节，点左侧、背面「继续生成」答 200 不 409，两视角冻结同一份压缩副本（撤掉 #629 修复时该场景答 409）。
- 依据：2026-11-26 PROD 抽样（d68d1020）：Gemini 生成的三视图正面图 3072x5504 超过 Gemini 图生图 reference_assets 的 max_bytes 14,625,000 字节，点「继续生成」触发冻结前压缩（#276 的 Fit），约 51 秒（#629）
- 核对日期：2026-11-26
- 没有真实样本的原因：没有真实大图的字节样本：PROD 抽样只给出 Gemini 4K 图超过 14,625,000 字节这一量级，具体字节数由测试按需指定（fake 栈场景用 20,000,000），不是对真实上游体积的复刻；OpenAI 与即梦没有观测到的字节量级，按同一量级构造

#### `openai-images-v1/request-distinct-picture-bytes` · artifact-shape · constructed

- 端点：`POST /images/generations`、`POST /images/edits`
- 行为：不同请求的图字节不同，同一请求（含重放）字节相同：标记取 model、prompt、按顺序的每张参考图字节摘要与 mask 字节，与 wire 形式无关，同一编辑经 multipart 或 JSON 发送得到相同字节；带 mask 的合成图同样加标记；n>1 的各候选仍按序号再区分。由请求内容派生的确定性标记（RequestMark，SHA-256 前 16 位十六进制）写进解码器跳过的一个附属块（PNG 的 tEXt「fake-request」、JPEG 的 COM 段），尺寸、格式、MIME、状态序列不变；标记不进绘制缓存的键，缓存按字节数有界。像素本身自 #979 起也随请求内容变化（见 openai-images-v1/generated-picture-subject）。
- 依据：v1.9.7 发布门禁：fake 三视图的三张视角图 sha256 相同，3D 任务的血缘来源只能记为 unknown，测试也分不出哪张图是哪个视角（#720）
- 依据：真实上游对不同请求返回不同的图（各 Provider 的已入库真实样本都是逐次生成的新图；图片字节按 recipe 替换，不入库）
- 核对日期：2026-12-23
- 没有真实样本的原因：真实图片字节不入库（样本里的媒体是占位），fake 只模拟「不同请求不同字节、同一请求相同字节」这一性质，不复刻真实像素或真实上游的随机性（真实上游同一请求重发通常也会出不同的图）
- 备注：词表解析结果相同的请求（如措辞不同、都画帽子）解码后的像素仍相同，只有标记不同：下游若解码再编码，这类请求的字节会重新相同；WebP 答案（固定 1x1 夹具）不加标记。

#### `openai-images-v1/generated-picture-subject` · artifact-shape · constructed

- 端点：`POST /images/generations`、`POST /images/edits`
- 行为：生成图与无 mask 的编辑图：图像按请求内容确定性绘制（`fakeupstream.Picture`：subject.go、subject_shapes.go、reference.go，纯 Go 标准库，同一请求同字节）：按固定词表从提示词读主体、颜色、背景色与视角，画成约 50 种简单立体图形之一（帽子、靴子、剑、披风、头发、角色、大象、木箱等）；「角色的帽子」「只画披风，不要身体」画部件，「拿剑的骑士」画角色；提示词没有词表里的主体时，按提示词摘要取抽象立体与颜色，提示词有拉丁字母词且没禁止文字时在图上写一个短词。图生图取第一张参考图（data URI 或上传的 PNG、JPEG）：默认去掉纯色底后保留它的主体轮廓与颜色重画，提示词要单独一个部件时改画该部件、颜色取参考图上对应高度的主色（参考图是扁平色块画时改为直接取该部件在原图里的像素，保持原配色与比例；按部件名、颜色词、左右位置在色块里认不准该部件时，画参考图配色的单色扁平剪影，不带光影与细节；左右两侧一起取时画面上有两块，#1316，parts.go）；视角图正面、左侧、背面、右侧像素各不相同（侧面收窄，背面每个高度最多留四种主要颜色，右侧与背面为镜像），且通过三视图与四视图的一致性检查；参考图没有纯色底时，视角图以画面中央的椭圆区域为主体。背景缺省是柔和的竖向渐变，提示词写了背景色就用该色；主体单一连通、不贴边，1:1、16:9、9:16 都通过 3d_input 清单；变体（第几张）只调深浅、不换轮廓。没有提示词与参考图时仍是 #979 早先的中立实心球。响应键集、状态序列、尺寸规则与格式不变，只换图像字节。这是用来区分请求的草图，不是真实模型的输出；不理解词表以外的内容，也不执行「改成红色」这类编辑；参考图是远程地址或解不开的格式（WebP、HEIC）时只按提示词画；真实对话模型是否不再重画尚未在 dev-test mixed 形态采样确认，见 #979、#1202。
- 依据：#965 重采（2026-12-08，dev-test mixed，对话模型 qwen3.8-flash）：fake 2D 返回一整块深灰矩形或 64×64 色块，真实对话模型用 inspect_image 看后判为空白或生成失败并重画，抬高「一次出多张」（#970）
- 依据：#1202 拆件采样：每个部件的 fake 图都是同一个灰褐色椭圆，真实对话模型看出不对就换模型或重画，采样后段测不准；#979 重采：中立实心球（E27）仍被判为无关并重画，第一回复恰好 1 个 2D 任务仍是 0 次。据此改为按请求内容画图，改后尚无采样，不算已对齐（#979、#1202）
- 依据：#1202 与 #1314 的 v1.9.18 拆件重采（2026-12-22，dev-test mixed）：原图是扁平色块画，fake 按词表画立体部件，真实对话模型判为「模型把色块画成了立体物件」而重画、裁原图或换模型，采样后段测不准。据此改为取原图内容或画同色扁平剪影，改后尚无采样，不算已对齐（#1316）
- 依据：inspect_image 的 delivery 清单与默认 2D 用途 concept_art（最小短边 1024，internal/catalog/default_catalog.json 的 application.chat.image_review 与 image2d_usage）：生成图须有主体、非单色、尺寸合规、无水印文字
- 核对日期：2026-12-23
- 没有真实样本的原因：真实图片字节不入库（样本里的媒体是占位），fake 只保证图能通过 inspect_image 的确定性检查并让对话模型认得出是一张完整的图，不复刻真实像素；是否被真实对话模型认可只能在 dev-test 用 scripts/regression/prompt-behavior-live.py 采样确认
- 备注：带 mask 的编辑仍把蒙版内区域合成到首图上，输出与首图同尺寸；no-picture 场景里夹带的 64x64 夹具图（ImageFile）不变，它只用来证明「图放错了位置」。

#### `openai-images-v1/generated-picture-pixel-entropy` · artifact-shape · gap

- 端点：`POST /images/generations`、`POST /images/edits`
- 行为：fake 图（OpenAI、Gemini、即梦、Meshy 共用）的像素是平滑渐变的简单立体图形（#979，随请求内容变化），仍然低熵，体积靠解码器跳过的填充撑大；Plinth 压缩时解码后的像素很简单，无损 PNG 一步就压到几 KB，耗时可忽略。真实 4K 图像素熵高，PROD 上同一条 Fit 同步压缩约 51 秒（#629），fake 模拟不了这段耗时，也走不到 JPEG 降质或压不下去的分支。
- 依据：2026-11-26 PROD 抽样（d68d1020）：Gemini 生成的三视图正面图 3072x5504 超过 Gemini 图生图 reference_assets 的 max_bytes 14,625,000 字节，点「继续生成」触发冻结前压缩（#276 的 Fit），约 51 秒（#629）
- 核对日期：2026-11-26
- 计划：压缩耗时只在 Go 单测里用可注入的仓库钩子模拟（internal/assets/input/fit_cancel_test.go 在重编码开始时取消请求、internal/adapters/sqlite/three_view_fitted_source_test.go 在压缩中断开），产品代码不加 sleep；若要在 fake 栈复现耗时或 JPEG 分支，需要一张真实 4K 图的脱敏像素统计（或经同意采集样本）后，再给 fake 加按尺寸生成的高熵像素模式。2026-11-26 复核（#636）：「刷新落在压缩窗口内」要的压缩耗时同样在 Plinth 侧，fake 无法用确定性延迟替代；仍缺真实 4K 图的脱敏像素统计（压缩前后字节数、是否走到 JPEG 降质、各阶段耗时），有了再加高熵像素模式，fake 栈的浏览器回归才能复现该窗口。
- Issue：#629、#636

### `gemini/images-v1`

#### `gemini-images-v1/chat-image-shape` · response-shape · real

- 端点：`POST /chat/completions`
- 行为：modalities [text,image] 的补全，图片是 choices[0].message.content[].image_url.url 的 data URI；文生图 JPEG、图生图 PNG，图生图多出 service_tier 与图片 token。
- 样本：`internal/testutil/fakeupstream/gemini/images-v1/testdata/gemini-images-v1-text-to-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/images-v1/testdata/gemini-images-v1-image-to-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：自 #1124 起（Gemini 3 Pro Image 下线）没有 Catalog Offering 使用 chat/completions 出图格式，这个版本只作该格式的契约夹具保留（读它的测试在自己声明的连接与 Offering 上运行，catalogtest.LoadDefaultWithGeminiChatImages）；登记状态与样本不变。

#### `gemini-images-v1/errors` · error-code-and-text · real

- 端点：`POST /chat/completions`
- 行为：缺 Key 401 与 400 invalid_text_request。
- 样本：`internal/testutil/fakeupstream/gemini/images-v1/testdata/gemini-images-v1-text-to-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/images-v1/testdata/gemini-images-v1-image-to-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：自 #1124 起（Gemini 3 Pro Image 下线）没有 Catalog Offering 使用 chat/completions 出图格式，这个版本只作该格式的契约夹具保留（读它的测试在自己声明的连接与 Offering 上运行，catalogtest.LoadDefaultWithGeminiChatImages）；登记状态与样本不变。

#### `gemini-images-v1/size-table` · artifact-shape · constructed

- 端点：`POST /chat/completions`
- 行为：按 eca_image_config 的十种 aspect_ratio 与 1K/2K/4K 出图（默认 1:1 的 1K），像素表（pictureSizes）已于 2026-11-25 对照官方表核对一致（官方表标注为 Nano Banana 2.1，页面称 3.1 Flash Image 与 3 Pro Image 尺寸相同），对网关仍是构造值。
- 依据：https://doc.model-store.ai/ai-gateway/model/api-detail?code=api-chat-completions1（Chat completions（网关））
- 依据：https://aistudio.google.com/docs/image-generation（Image generation：宽高比与分辨率表）
- 核对日期：2026-11-25
- 没有真实样本的原因：样本只请求过 1K 1:1
- 备注：自 #1124 起（Gemini 3 Pro Image 下线）没有 Catalog Offering 使用 chat/completions 出图格式，这个版本只作该格式的契约夹具保留（读它的测试在自己声明的连接与 Offering 上运行，catalogtest.LoadDefaultWithGeminiChatImages）；登记状态与样本不变。

#### `gemini-images-v1/out-of-set-400` · request-validation · constructed

- 端点：`POST /chat/completions`
- 行为：比例或尺寸不在集合内、小写 1k、非字符串值答 400 invalid_request；超过 14 张参考图答 416 out_of_range（#579 按官方错误码表改，原为官方词表没有的 invalid_argument）。
- 依据：https://aistudio.google.com/docs/api-errors（Standard API error codes：invalid_request 400、out_of_range 416）
- 核对日期：2026-11-25
- 没有真实样本的原因：真实网关是拒绝还是静默忽略没有记录；免费探针待做
- 备注：自 #1124 起（Gemini 3 Pro Image 下线）没有 Catalog Offering 使用 chat/completions 出图格式，这个版本只作该格式的契约夹具保留（读它的测试在自己声明的连接与 Offering 上运行，catalogtest.LoadDefaultWithGeminiChatImages）；登记状态与样本不变。

#### `gemini-images-v1/fault-scenarios` · error-code-and-text · constructed

- 端点：`POST /chat/completions`
- 行为：forbidden 与 permission-denied 场景都答 403 permission_denied（官方没有 forbidden）；内容审核拒绝答 400 prohibited_content（官方拦截码，原为 OpenAI 词汇 content_policy_violation，官方页不给拦截码 HTTP 状态，400 是 fake 自定）；内容过滤沿用成功信封改 finish_reason=content_filter，文档无法确认，保持；402/404/429/5xx；X-Fake-Error-Code 通道可答官方 too_many_requests、unimplemented 501、cancelled 499 等码。
- 依据：https://aistudio.google.com/docs/api-errors（Standard API error codes 与 Generation blocked codes）
- 核对日期：2026-11-25
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本
- 备注：自 #1124 起（Gemini 3 Pro Image 下线）没有 Catalog Offering 使用 chat/completions 出图格式，这个版本只作该格式的契约夹具保留（读它的测试在自己声明的连接与 Offering 上运行，catalogtest.LoadDefaultWithGeminiChatImages）；登记状态与样本不变。

#### `gemini-images-v1/generated-picture-byte-weight` · artifact-shape · constructed

- 端点：`POST /chat/completions`
- 行为：data URI 里的图可按测试要求做到真实 4K 图的字节量级（文生图 JPEG、图生图 PNG），原有请求头与测试键之外，加了消息文本里的提示词标记与全栈体积。体积选择共用 fakeupstream 的 weight.go：请求头 X-Fake-Response-Bytes（X-Fake-Response-Filler: noise 换不可压缩填充）、测试键 fake-response-bytes-<n>[-noise]、提示词标记 [[fake:picture-bytes:<n>[:noise]]]（部署的 fake 栈只能经对话改提示词），以及 fake 控制面 PUT /fake/control/picture-weight 的全栈体积（{bytes, min_pixels, filler}，DELETE 复位；能覆盖三视图正面这种提示词由 Plinth 自己写的图）。填充是解码器跳过的块（PNG 的 tEXt 或私有 faKe 块、JPEG 的 COM 段），像素、尺寸、格式不变；文本填充可压缩、噪声填充为确定性 xorshift 字节不可压缩；上限 64 MiB，填充结果有界缓存。默认不填充，fake 图仍是几百 KB。
- 依据：2026-11-26 PROD 抽样（d68d1020）：Gemini 生成的三视图正面图 3072x5504 超过 Gemini 图生图 reference_assets 的 max_bytes 14,625,000 字节，点「继续生成」触发冻结前压缩（#276 的 Fit），约 51 秒（#629）
- 核对日期：2026-11-26
- 没有真实样本的原因：没有真实大图的字节样本：PROD 抽样只给出 Gemini 4K 图超过 14,625,000 字节这一量级，具体字节数由测试按需指定（fake 栈场景用 20,000,000），不是对真实上游体积的复刻；OpenAI 与即梦没有观测到的字节量级，按同一量级构造
- 备注：自 #1124 起（Gemini 3 Pro Image 下线）没有 Catalog Offering 使用 chat/completions 出图格式，这个版本只作该格式的契约夹具保留（读它的测试在自己声明的连接与 Offering 上运行，catalogtest.LoadDefaultWithGeminiChatImages）；登记状态与样本不变。

#### `gemini-images-v1/transparent-prompt-checkerboard` · artifact-shape · gap

- 端点：`POST /chat/completions`
- 行为：提示词要求透明背景时，真实网关的图像模型不输出 alpha 通道：PNG 是 RGB（IHDR 颜色类型 2），画面里是模型画出来的灰白棋盘格，边缘有碎块。fake 对同样的提示词仍答平铺的白底 RGB 图（同样没有 alpha，但不画棋盘格），所以依赖像素内容的检查（棋盘格识别）在 fake 上看不到真实形态；依赖 alpha 通道有无的检查（inspect_image 的 alpha、简报 image_transparent）在 fake 与真实上结论一致。
- 依据：2026-11-30 线上一次会话的只读取证：同一会话对 Gemini 图生图两次写了 transparent background，产物为 3712x4608 的 RGB PNG（IHDR 颜色类型 2），缩略图是灰白棋盘格；同会话 GPT Image 的 background=transparent 产物为 RGBA，约 70%–85% 像素 alpha=0；去背景产物为 RGBA（样本只在工作树外，未入库）（#775）
- 核对日期：2026-11-30
- 计划：无 Catalog Offering 使用 chat/completions 出图格式（#1124：Gemini 3 Pro Image 下线），不再计划；日后若又有 Offering 使用该格式再重新评估。（原计划：目前没有行为依赖棋盘格的具体像素；若要给 Plinth 加棋盘格识别，先把脱敏的小尺寸样本入库，再让 fake 在提示词含透明背景时画出同样的棋盘格。）
- Issue：#775、#1124
- 备注：自 #1124 起（Gemini 3 Pro Image 下线）没有 Catalog Offering 使用 chat/completions 出图格式，这个版本只作该格式的契约夹具保留（读它的测试在自己声明的连接与 Offering 上运行，catalogtest.LoadDefaultWithGeminiChatImages）；登记状态与样本不变。

#### `gemini-images-v1/request-distinct-picture-bytes` · artifact-shape · constructed

- 端点：`POST /chat/completions`
- 行为：不同请求的图字节不同，同一请求（含重放）字节相同：标记取 model 与压缩后的 messages（提示词与参考图 data URI）；eca_image_config 的比例与尺寸本身已改变所画的图。由请求内容派生的确定性标记（RequestMark，SHA-256 前 16 位十六进制）写进解码器跳过的一个附属块（PNG 的 tEXt「fake-request」、JPEG 的 COM 段），尺寸、格式、MIME、状态序列不变；标记不进绘制缓存的键，缓存按字节数有界。像素本身自 #979 起也随请求内容变化（见 gemini-images-v1/generated-picture-subject）。
- 依据：v1.9.7 发布门禁：fake 三视图的三张视角图 sha256 相同，3D 任务的血缘来源只能记为 unknown，测试也分不出哪张图是哪个视角（#720）
- 依据：真实上游对不同请求返回不同的图（各 Provider 的已入库真实样本都是逐次生成的新图；图片字节按 recipe 替换，不入库）
- 核对日期：2026-12-23
- 没有真实样本的原因：真实图片字节不入库（样本里的媒体是占位），fake 只模拟「不同请求不同字节、同一请求相同字节」这一性质，不复刻真实像素或真实上游的随机性（真实上游同一请求重发通常也会出不同的图）
- 备注：词表解析结果相同的请求（如措辞不同、都画帽子）解码后的像素仍相同，只有标记不同：下游若解码再编码，这类请求的字节会重新相同；WebP 答案（固定 1x1 夹具）不加标记。 自 #1124 起（Gemini 3 Pro Image 下线）没有 Catalog Offering 使用 chat/completions 出图格式，这个版本只作该格式的契约夹具保留（读它的测试在自己声明的连接与 Offering 上运行，catalogtest.LoadDefaultWithGeminiChatImages）；登记状态与样本不变。

#### `gemini-images-v1/generated-picture-subject` · artifact-shape · constructed

- 端点：`POST /chat/completions`
- 行为：生成图（文生图 JPEG、图生图 PNG，尺寸仍按 eca_image_config）：图像按请求内容确定性绘制（`fakeupstream.Picture`：subject.go、subject_shapes.go、reference.go，纯 Go 标准库，同一请求同字节）：按固定词表从提示词读主体、颜色、背景色与视角，画成约 50 种简单立体图形之一（帽子、靴子、剑、披风、头发、角色、大象、木箱等）；「角色的帽子」「只画披风，不要身体」画部件，「拿剑的骑士」画角色；提示词没有词表里的主体时，按提示词摘要取抽象立体与颜色，提示词有拉丁字母词且没禁止文字时在图上写一个短词。图生图取第一张参考图（data URI 或上传的 PNG、JPEG）：默认去掉纯色底后保留它的主体轮廓与颜色重画，提示词要单独一个部件时改画该部件、颜色取参考图上对应高度的主色（参考图是扁平色块画时改为直接取该部件在原图里的像素，保持原配色与比例；按部件名、颜色词、左右位置在色块里认不准该部件时，画参考图配色的单色扁平剪影，不带光影与细节；左右两侧一起取时画面上有两块，#1316，parts.go）；视角图正面、左侧、背面、右侧像素各不相同（侧面收窄，背面每个高度最多留四种主要颜色，右侧与背面为镜像），且通过三视图与四视图的一致性检查；参考图没有纯色底时，视角图以画面中央的椭圆区域为主体。背景缺省是柔和的竖向渐变，提示词写了背景色就用该色；主体单一连通、不贴边，1:1、16:9、9:16 都通过 3d_input 清单；变体（第几张）只调深浅、不换轮廓。没有提示词与参考图时仍是 #979 早先的中立实心球。响应键集、状态序列、尺寸规则与格式不变，只换图像字节。这是用来区分请求的草图，不是真实模型的输出；不理解词表以外的内容，也不执行「改成红色」这类编辑；参考图是远程地址或解不开的格式（WebP、HEIC）时只按提示词画；真实对话模型是否不再重画尚未在 dev-test mixed 形态采样确认，见 #979、#1202。
- 依据：#965 重采（2026-12-08，dev-test mixed，对话模型 qwen3.8-flash）：fake 2D 返回一整块深灰矩形或 64×64 色块，真实对话模型用 inspect_image 看后判为空白或生成失败并重画，抬高「一次出多张」（#970）
- 依据：#1202 拆件采样：每个部件的 fake 图都是同一个灰褐色椭圆，真实对话模型看出不对就换模型或重画，采样后段测不准；#979 重采：中立实心球（E27）仍被判为无关并重画，第一回复恰好 1 个 2D 任务仍是 0 次。据此改为按请求内容画图，改后尚无采样，不算已对齐（#979、#1202）
- 依据：#1202 与 #1314 的 v1.9.18 拆件重采（2026-12-22，dev-test mixed）：原图是扁平色块画，fake 按词表画立体部件，真实对话模型判为「模型把色块画成了立体物件」而重画、裁原图或换模型，采样后段测不准。据此改为取原图内容或画同色扁平剪影，改后尚无采样，不算已对齐（#1316）
- 依据：inspect_image 的 delivery 清单与默认 2D 用途 concept_art（最小短边 1024，internal/catalog/default_catalog.json 的 application.chat.image_review 与 image2d_usage）：生成图须有主体、非单色、尺寸合规、无水印文字
- 核对日期：2026-12-23
- 没有真实样本的原因：真实图片字节不入库（样本里的媒体是占位），fake 只保证图能通过 inspect_image 的确定性检查并让对话模型认得出是一张完整的图，不复刻真实像素；是否被真实对话模型认可只能在 dev-test 用 scripts/regression/prompt-behavior-live.py 采样确认
- 备注：自 #1124 起（Gemini 3 Pro Image 下线）没有 Catalog Offering 使用 chat/completions 出图格式，这个版本只作该格式的契约夹具保留（读它的测试在自己声明的连接与 Offering 上运行，catalogtest.LoadDefaultWithGeminiChatImages）；登记状态与样本不变。

#### `gemini-images-v1/three-view-consistency-late-reject` · state-machine · gap

- 端点：`POST /chat/completions`
- 行为：#636：PROD 观察到三视图卡片先显示「必需视图都已完成」，约 2 分钟后才被一致性检查改判不一致（rejected）。这段时序不在上游：一致性检查是 Plinth 自己在视角 SUCCEEDED 之后对视角图做的检查（internal/imageinspect、internal/threeview），fake 只供图。fake 图的主体在每个视角都相同，一致性检查总是通过，也没有办法让检查晚到。
- 依据：2026-11-26 formal-test 真实运行观察（脱敏结构）（#636 的 fake 缺口）
- 核对日期：2026-11-26
- 计划：无 Catalog Offering 使用 chat/completions 出图格式（#1124：Gemini 3 Pro Image 下线），不再计划；日后若又有 Offering 使用该格式再重新评估。（原计划：缺两样：一是 PROD 那次检查记录里触发改判的具体指标与数值（哪一项一致性阈值不过、两视角图的尺寸与主体占比），有了才能给 fake 图加按视角变化主体的确定性变体，让检查在 fake 栈上改判；二是改判晚 2 分钟的原因，按现有证据在 Plinth 侧（检查排在视角物化、缩略图或大图压缩之后），要先在 Plinth 侧定位并用 Go 单测的可注入钩子复现，不应在 fake 里加等待去模拟。）
- Issue：#636、#1124
- 备注：自 #1124 起（Gemini 3 Pro Image 下线）没有 Catalog Offering 使用 chat/completions 出图格式，这个版本只作该格式的契约夹具保留（读它的测试在自己声明的连接与 Offering 上运行，catalogtest.LoadDefaultWithGeminiChatImages）；登记状态与样本不变。

#### `gemini-images-v1/image-to-image-4k-wire` · artifact-shape · gap

- 端点：`POST /chat/completions`
- 行为：本轮 formal-test 真实调用了 Gemini 3 Pro 图生图（9:16、4K、3072×5504、约 16 MB PNG），没有做 wire 采集；gemini/images-v1 最近一次入库真实样本仍是 2026-10-29。fake 对 4K 图生图的请求与应答结构沿用旧样本与 size-table，体积靠 generated-picture-byte-weight 的填充按需撑大，像素与真实不同。
- 依据：2026-11-26 formal-test 真实运行观察（脱敏结构）（#636 的 fake 缺口：Gemini 3 Pro 图生图 9:16 4K）
- 核对日期：2026-11-26
- 计划：无 Catalog Offering 使用 chat/completions 出图格式（#1124：Gemini 3 Pro Image 下线），不再计划；日后若又有 Offering 使用该格式再重新评估。（原计划：需经当次同意做一次 4K 图生图的 wire 采集（单次、小额）：请求体里参考图的传法与尺寸/比例字段、应答里 b64 data URI 的实际字节数与 MIME、usage 与耗时；采到后入库脱敏 candidate，把 size-table 与 chat-image-shape 的 4K 行改为 real，并核对 reference_assets 的 max_bytes 14,625,000 与真实 4K 输出体积的关系。没有样本前不编造 4K 应答。）
- Issue：#636、#1124
- 备注：自 #1124 起（Gemini 3 Pro Image 下线）没有 Catalog Offering 使用 chat/completions 出图格式，这个版本只作该格式的契约夹具保留（读它的测试在自己声明的连接与 Offering 上运行，catalogtest.LoadDefaultWithGeminiChatImages）；登记状态与样本不变。

### `gemini/generate-content-v1beta`

#### `gemini-generate-content-v1beta/response-shape` · response-shape · real

- 端点：`POST /models/{model}`
- 行为：POST /v1beta/models/gemini-nano-banana-3:generateContent 的成功应答：candidates[0].content.parts[] 里的 inlineData（mimeType image/jpeg、data 为 base64）、finishReason STOP、usageMetadata（含 promptTokensDetails、candidatesTokensDetails、thoughtsTokenCount）、modelVersion；1K 的文生图与图生图（参考图是请求 contents 的 inlineData 部件）各一份真实样本，另有 2K 3:4 与 4K 1:1、4K 16:9、4K 3:4 的文生图各一份和 4K 1:1 的图生图一份（2026-12-10 补采，见 image-size-observed-hi-res），fake 应答与 1K 样本的键集与类型一致（漂移测试逐项比对），与五份高分辨率样本逐格比对见 TestFakeAnswersTheRealHiResCellsLikeTheGateway。
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-text-to-image.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-image-to-image.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-text-to-image-2k-3x4.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-text-to-image-4k-1x1.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-text-to-image-4k-16x9.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-text-to-image-4k-3x4.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-image-to-image-4k-1x1.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 备注：样本里不含 thoughtSignature（净化器视含 signature 的键为敏感键）、createTime、responseId 与图片字节；fake 自己补上定长的 thoughtSignature 占位、固定的 createTime 与 responseId。请求侧：x-goog-api-key 头、contents[0].parts 的 text 与 inlineData、generationConfig.responseModalities 与 imageConfig 的传法由同一次真实探测确认。

#### `gemini-generate-content-v1beta/image-size-table` · artifact-shape · constructed

- 端点：`POST /models/{model}`
- 行为：图是 JPEG，尺寸取官方 Nano Banana 3 像素表（14 种比例，1K、2K、4K；缺省 1:1 的 1K）。网关真实解码过的格有七个：1:1 的 1K（1024x1024）、16:9 的 1K 图生图（1344x756）、3:4 的 2K（1752x2336）、1:1 的 4K（4096x4096）、16:9 的 4K（5440x3060）、3:4 的 4K（3504x4672）、1:1 的 4K 图生图（4096x4096），除 1K 两格外都有入库的高分辨率样本，见 image-size-observed-hi-res；其余格按官方表构造；8K 在官方表里有，但超过 fake 的图片尺寸上限，fake 以仅限 fake 的 400 明示不画（见 8k-not-drawn）。
- 依据：https://aistudio.google.com/docs/image-generation?generate-content=true（Nano Banana 3 的 aspect ratio 与 image size 像素表（2026-12-10 核对））
- 核对日期：2026-12-10
- 没有真实样本的原因：真实图片字节不入库，样本里没有尺寸（已解码的尺寸记在高分辨率样本的 meta 与 image-size-observed-hi-res）；其余比例格（含各比例的 2K、4K，其中 Plinth 首推用到的 16:9·4K 与 3:4·4K 已采）没有单独采集（付费，且 fake 只需按官方像素表出图），网关是否对这些格出同样尺寸未验证；已采的 2K、4K 各格与官方表一致，没有降级的迹象，但这几格不足以推及其余比例

#### `gemini-generate-content-v1beta/generated-picture-subject` · artifact-shape · constructed

- 端点：`POST /models/{model}`
- 行为：生成图（JPEG，尺寸仍按 imageConfig）：图像按请求内容确定性绘制（`fakeupstream.Picture`：subject.go、subject_shapes.go、reference.go，纯 Go 标准库，同一请求同字节）：按固定词表从提示词读主体、颜色、背景色与视角，画成约 50 种简单立体图形之一（帽子、靴子、剑、披风、头发、角色、大象、木箱等）；「角色的帽子」「只画披风，不要身体」画部件，「拿剑的骑士」画角色；提示词没有词表里的主体时，按提示词摘要取抽象立体与颜色，提示词有拉丁字母词且没禁止文字时在图上写一个短词。图生图取第一张参考图（inlineData 的 PNG、JPEG）：默认去掉纯色底后保留它的主体轮廓与颜色重画，提示词要单独一个部件时改画该部件、颜色取参考图上对应高度的主色（参考图是扁平色块画时改为直接取该部件在原图里的像素，保持原配色与比例；按部件名、颜色词、左右位置在色块里认不准该部件时，画参考图配色的单色扁平剪影，不带光影与细节；左右两侧一起取时画面上有两块，#1316，parts.go）；视角图正面、左侧、背面、右侧像素各不相同（侧面收窄，背面每个高度最多留四种主要颜色，右侧与背面为镜像），且通过三视图与四视图的一致性检查；参考图没有纯色底时，视角图以画面中央的椭圆区域为主体。背景缺省是柔和的竖向渐变，提示词写了背景色就用该色；主体单一连通、不贴边，1:1、16:9、9:16 都通过 3d_input 清单；变体（第几张）只调深浅、不换轮廓。没有提示词与参考图时仍是 #979 早先的中立实心球。响应键集、状态序列、尺寸规则与格式不变，只换图像字节。这是用来区分请求的草图，不是真实模型的输出；不理解词表以外的内容，也不执行「改成红色」这类编辑；参考图是远程地址或解不开的格式（WebP、HEIC）时只按提示词画；真实对话模型是否不再重画尚未在 dev-test mixed 形态采样确认，见 #979、#1202。
- 依据：#965 重采（2026-12-08，dev-test mixed，对话模型 qwen3.8-flash）：fake 2D 返回一整块深灰矩形或 64×64 色块，真实对话模型用 inspect_image 看后判为空白或生成失败并重画，抬高「一次出多张」（#970）
- 依据：#1202 拆件采样：每个部件的 fake 图都是同一个灰褐色椭圆，真实对话模型看出不对就换模型或重画，采样后段测不准；#979 重采：中立实心球（E27）仍被判为无关并重画，第一回复恰好 1 个 2D 任务仍是 0 次。据此改为按请求内容画图，改后尚无采样，不算已对齐（#979、#1202）
- 依据：#1202 与 #1314 的 v1.9.18 拆件重采（2026-12-22，dev-test mixed）：原图是扁平色块画，fake 按词表画立体部件，真实对话模型判为「模型把色块画成了立体物件」而重画、裁原图或换模型，采样后段测不准。据此改为取原图内容或画同色扁平剪影，改后尚无采样，不算已对齐（#1316）
- 依据：inspect_image 的 delivery 清单与默认 2D 用途 concept_art（最小短边 1024，internal/catalog/default_catalog.json 的 application.chat.image_review 与 image2d_usage）：生成图须有主体、非单色、尺寸合规、无水印文字
- 核对日期：2026-12-23
- 没有真实样本的原因：真实图片字节不入库（样本里的媒体是占位），fake 只保证图能通过 inspect_image 的确定性检查并让对话模型认得出是一张完整的图，不复刻真实像素；是否被真实对话模型认可只能在 dev-test 用 scripts/regression/prompt-behavior-live.py 采样确认

#### `gemini-generate-content-v1beta/image-size-observed-hi-res` · artifact-shape · real

- 端点：`POST /models/{model}`
- 行为：网关对 gemini-nano-banana-3 按档位真实产出，已真实观测的格共 7 份响应（含 1K 两份）：1:1·1K 文生图、16:9·1K 图生图、3:4·2K 文生图、1:1·4K 文生图、16:9·4K 文生图、3:4·4K 文生图、1:1·4K 图生图。每份都是 HTTP 200，单个 candidate、单个 inlineData part（无 thought part、无文本 part），finishReason STOP，JPEG 解码尺寸与官方像素表一致：1:1·4K 4096x4096（图片字节约 2.3 MB，响应约 3.6 MB），16:9·4K 5440x3060（约 2.32 MB，响应约 3.68 MB），3:4·4K 3504x4672（约 2.33 MB），1:1·4K 图生图 4096x4096（1 张参考图，约 2.49 MB），3:4·2K 1752x2336（约 0.74 MB）；usageMetadata.candidatesTokensDetails 的 IMAGE token 与官方价格表一致（4K 3780、2K 1680、1K 1120），图生图的 promptTokensDetails 含参考图的 IMAGE 输入（1120）。fake 的像素表与 token 表对应格与之相同，由 TestFakeAnswersTheRealHiResCellsLikeTheGateway 用样本自己的请求逐格比对（图生图格把占位参考图换成合法 base64 再回放）。
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-text-to-image-2k-3x4.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-text-to-image-4k-1x1.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-text-to-image-4k-16x9.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-text-to-image-4k-3x4.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/gemini-generate-content-v1beta-image-to-image-4k-1x1.candidate.json`（2026-12-10，captured，app_revision `a58a283a3ba54aaa63e47aa2a6f520bf75666c04`，catalog_revision `unknown`）
- 备注：尺寸读自 JPEG 头，图片字节不入库，样本里 inlineData.data 与 thoughtSignature（约 28 万至 91 万字符）、createTime、responseId、提示词与参考图都是占位或不存；入库的高分辨率样本共 5 份（2K 3:4、4K 1:1、4K 16:9、4K 3:4 文生图，4K 1:1 图生图），1K 两份见 response-shape；thoughtsTokenCount 随请求变化（2K 为 453，4K 为 561、563、769、775），fake 固定值取自 1K 样本（见 usage-token-counts）。其余比例的 2K、4K 仍按官方表构造（image-size-table），8K 见 8k-not-drawn。

#### `gemini-generate-content-v1beta/usage-token-counts` · pricing · constructed

- 端点：`POST /models/{model}`
- 行为：usageMetadata 的 candidatesTokenCount 按尺寸取官方价格表的单图 token（1K 1120、2K 1680、4K 3780），提示词文本 token 按每四个字符一个估算，每张参考图计 1120（与两份真实图生图样本一致），thoughtsTokenCount 沿用 1K 样本；其中 2K 1680 与 4K 3780 已由真实采集核对（image-size-observed-hi-res）。
- 依据：https://aistudio.google.com/docs/image-generation?generate-content=true（Nano Banana 3 价格表（每图 token 数，2026-12-10 核对））
- 核对日期：2026-12-10
- 没有真实样本的原因：真实样本的 usage 有 1K 的两次、2K 3:4 一次与 4K 的四次（1:1、16:9、3:4 文生图与 1:1 图生图，IMAGE token 与表一致），多张参考图的 token 没有采集，文本 token 的估算也不是真实分词，thoughtsTokenCount 真实值随请求变化（观察到 453、561、563、730、769、775、1098），fake 取固定值

#### `gemini-generate-content-v1beta/request-validation` · request-validation · constructed

- 端点：`POST /models/{model}`
- 行为：超出官方集合的 aspectRatio、imageSize（含小写 1k）、非字符串值、超过 14 张参考图、缺 mimeType 或 data、mimeType 不在 image/png、image/jpeg、image/webp、image/heic、image/heif 之内（如 image/gif）、非 base64、responseModalities 不含 IMAGE 一律 400 invalid_request；非本模型的路径 404 model_not_found，本模型的非 generateContent 方法 404 not_found。
- 依据：https://aistudio.google.com/docs/image-generation?generate-content=true（请求参数、参考图上限 14 张与 imageSize 取值（大写 K））
- 依据：https://aistudio.google.com/docs/image-understanding（Supported image formats（内联图 MIME 类型 image/png、image/jpeg、image/webp、image/heic、image/heif；图片生成页的图生图一节指向此页））
- 依据：https://aistudio.google.com/docs/api-errors（invalid_request、not_found、model_not_found）
- 核对日期：2026-12-10
- 没有真实样本的原因：没有对网关做过会被拒绝的否定探测（被拒不计费，但本轮未发起）；网关实际是拒绝还是忽略这些值未验证

#### `gemini-generate-content-v1beta/transparent-background` · artifact-shape · constructed

- 端点：`POST /models/{model}`
- 行为：imageConfig.background=TRANSPARENT（可带 responseFormat.image.mimeType=IMAGE_PNG）时，文生图与带参考图的图生图都直接返回背景近乎全透明、主体不透明、边缘半透明的 RGBA PNG，尺寸仍按像素表；背景绝大多数像素 alpha 为 0，全图约 0.1%–0.2% 的像素 alpha 为 1 到 5，四角 1K 为 0 到 5、4K 为 0 到 1（#1369），同一请求同字节；AUTO、OPAQUE、BACKGROUND_UNSPECIFIED 与缺省为不透明图，缺省 JPEG，指定 IMAGE_PNG 时为不透明 PNG。
- 依据：Issue #1150 的两次真实调用记录（2026-12-11，文生图与带参考图的图生图各一次，1:1、1K）（字节验证：1024x1024、颜色类型 6、四角 alpha 为 0、网关透传）
- 依据：Issue #1314 的真实透明图记录（2026-12-23，图生图，1K 7 张、4K 1 张 4096x4096），alpha 统计见 Issue #1369（四角 alpha：1K 为 0 到 5，4K 为 0 到 1；alpha 1 到 5 的像素占比：1K 0.11%–1.42%（7 张中 6 张不超过 0.36%），4K 0.05%）
- 依据：https://aistudio.google.com/docs/image-generation?generate-content=true（ImageConfig.background 枚举与 TRANSPARENT 只配 PNG（Discovery v1beta revision 20261210））
- 核对日期：2026-12-23
- 没有真实样本的原因：真实样本在工作树之外，没有脱敏入库；1K 与 4K 的图生图透明已有真实观测，2K（四角按 1K 取值）、4K 文生图、其余比例、AUTO 与 OPAQUE、只设 TRANSPARENT 不设 mimeType 都没有；近零 alpha 像素的位置与四角各自的取值是构造；真实图还有少量 alpha 6 到 15 的像素、透明像素底层的 RGB 不是黑色、PNG 带 caBX 块，fake 不模拟

#### `gemini-generate-content-v1beta/transparent-background-refusals` · request-validation · constructed

- 端点：`POST /models/{model}`
- 行为：TRANSPARENT 配 IMAGE_JPEG 应答 400，文案为网关真实返回的 Transparent image generation requires output MIME type 'image/png' when output MIME type is set.；background 不在四个枚举值内应答 400 并指向 generation_config.image_config.background；mimeType 不是 IMAGE_PNG 或 IMAGE_JPEG 应答 400。
- 依据：Issue #1150 的两次免费否定探测记录（2026-12-11）（background:"BOGUS" 与 TRANSPARENT 配 IMAGE_JPEG，均为 400、不计费）
- 依据：https://aistudio.google.com/docs/image-generation?generate-content=true（ImageConfig.background 枚举与 TRANSPARENT 只配 PNG（Discovery v1beta revision 20261210））
- 核对日期：2026-12-11
- 没有真实样本的原因：探测应答没有脱敏入库：错误码沿用本 fake 构造的 invalid_request 信封，真实信封另有 requestid 字段，fake 没有加；BOGUS 只记录了指向的字段，完整文案与非法 mimeType 的应答是构造的

#### `gemini-generate-content-v1beta/picture-less-answers` · response-shape · constructed

- 端点：`POST /models/{model}`
- 行为：content-filtered 场景应答 200 且候选只有 finishReason IMAGE_SAFETY、没有 content；task-failed 场景应答 200 且只有 promptFeedback.blockReason PROHIBITED_CONTENT、没有 candidates。
- 依据：https://aistudio.google.com/api-reference/generate-content（Candidate.finishReason 与 PromptFeedback.blockReason 的取值（2026-12-10 核对））
- 核对日期：2026-12-10
- 没有真实样本的原因：没有真实的被拦截样本，网关对这两类拦截是否原样透传官方字段未验证

#### `gemini-generate-content-v1beta/fault-scenarios` · error-code-and-text · constructed

- 端点：`POST /models/{model}`
- 行为：故障场景与错误选择器（X-Fake-Error-Code、fake-error-<状态>-<码> 键）按官方错误页的码与状态应答：{error:{code,message}} 信封，invalid_request、permission_denied、not_found、model_not_found（model-not-found 场景）、quota_exceeded、rate_limit_exceeded（带 Retry-After）、api_error、service_unavailable、deadline_exceeded，以及网关余额用尽的 402 payment_required 与 insufficient_quota。
- 依据：https://aistudio.google.com/docs/api-errors（错误码、HTTP 状态与信封（2026-12-10 核对））
- 核对日期：2026-12-10
- 没有真实样本的原因：没有在网关的原生路径上观察到任何错误应答；码与状态取自官方页，402 的两个码沿用同一网关 chat/completions 路径的既有构造

#### `gemini-generate-content-v1beta/request-distinct-picture-bytes` · artifact-shape · constructed

- 端点：`POST /models/{model}`
- 行为：不同请求的图字节不同，同一请求字节相同：标记取模型与压缩后的 contents（提示词与参考图）；X-Fake-Response-Bytes、fake-response-bytes-<n> 键与全栈体积选择把图补到真实重量。
- 依据：gemini-images-v1/request-distinct-picture-bytes 与 generated-picture-byte-weight 登记的同一性质（#720、#629）
- 核对日期：2026-12-10
- 没有真实样本的原因：真实图片字节不入库，fake 只模拟这一性质，不复刻真实像素或真实上游的随机性

#### `gemini-generate-content-v1beta/missing-key-401` · error-code-and-text · gap

- 端点：`POST /models/{model}`
- 行为：缺 x-goog-api-key 时 fake 应答 401 text/plain「unauthorized」，沿用同一网关 chat/completions 路径已观察到的应答；原生路径上的缺 key 应答、错误信封（官方的 error.status 字符串还是网关的 error.code）与文案没有观察过。fake 仅在没有 x-goog-api-key 时拒绝，Authorization 头不算 key（与 Offering 声明的 auth_header 对齐）。
- 依据：https://aistudio.google.com/docs/api-errors（错误信封（官方为 error.code 数字或 snake_case 字符串，网关未验证））
- 核对日期：2026-12-10
- 计划：按 Issue「真实调用」小节的声明，对原生路径做一次免费否定探测（缺 key、非法参数、不存在的模型，被拒不计费），用真实文案替换构造的错误信封，把本条与 fault-scenarios、request-validation 改为 real。
- Issue：#1119

#### `gemini-generate-content-v1beta/thought-images` · response-shape · gap

- 端点：`POST /models/{model}`
- 行为：官方指南称模型可能先返回至多两张中间思考图（part.thought 为 true），最后一张才是终图。fake 只返回一个图片部件，不返回思考图；网关对 gemini-nano-banana-3 是否开启、返回几张思考图，以及 Plinth 的 images_path 取第一张还是终图，没有验证。2026-12-10 的 1K、2K、4K 共 7 份真实响应（1K 文生图与图生图、2K 3:4、4K 的 1:1、16:9、3:4 文生图与 1:1 图生图）均只有一个 inlineData part，没有 thought part；这只说明网关默认没有返回思考图，不能推翻官方说的“可能返回”。
- 依据：https://aistudio.google.com/docs/image-generation?generate-content=true（思考与 thought 部件（2026-12-10 核对））
- 核对日期：2026-12-10
- 计划：七份真实响应都只有一个图片部件（thinking 默认未返回思考图）。若线上出现多图部件，按当次同意补一次采集，fake 增加 thought 部件，并核对 Plinth 取图规则；在此之前不假设网关会返回思考图。
- Issue：#1119

#### `gemini-generate-content-v1beta/8k-not-drawn` · artifact-shape · gap

- 端点：`POST /models/{model}`
- 行为：官方像素表有 8K（14 种比例，约 8192x8192 起、IMAGE token 11340），fake 不画 8K：超过 fake 的图片尺寸上限，以仅限 fake 的 400 invalid_request 明示；网关对 8K 的实际行为（是否接受、尺寸、体积、token）没有验证。平台不开放 8K，Offering 不声明 8K 档位。2K、4K 的其余比例格见 image-size-table（constructed），已采的格见 image-size-observed-hi-res。
- 依据：https://aistudio.google.com/docs/image-generation?generate-content=true（Nano Banana 3 的 imageSize 与价格表中的 8K（2026-12-10 核对））
- 核对日期：2026-12-10
- 计划：平台不开放 8K，图体积也超出 fake 的上限，不为它发起真实调用。若日后 Offering 开放 8K，先在 Issue「真实调用」小节声明缺口，经当次同意做一次最小请求的真实采集（付费，一个 API 只走一次），解码尺寸并核对计费，再决定 fake 是否放宽上限。
- Issue：#1119

### `jimeng/api-v3`

#### `jimeng-api-v3/generations-shape` · response-shape · constructed

- 端点：`POST /images/generations`
- 行为：response_format b64_json 答内嵌图片、url 答签名 TOS URL；图生图（b64_json）结构相同。fake 服务的模型只有 Seedream 4.0 与 5.5（#933）：5.5 的 200 见 jimeng-api-v3/seedream-5-5-generations-png；4.0 沿用 2026-10-29 对已停服 Seedream 4.5 取得的真实响应结构（键集、usage、data[].size 回显），漂移测试用 4.0 请求对照这份结构。
- 依据：2026-10-29 对已停服 Seedream 4.5 的真实响应样本（internal/testutil/fakeupstream/jimeng/api-v3/testdata/jimeng-api-v3-text-to-image.candidate.json 与 jimeng-api-v3-image-to-image.candidate.json，fake 的响应模板与漂移对照，不再作为本条的 real 样本）（200 响应：response_format 为 b64_json 与 url 的键集、usage、data[].size）
- 核对日期：2026-12-07
- 没有真实样本的原因：样本的请求模型是已停服的 Seedream 4.5，fake 不再对它作答（#930、#933）；Seedream 4.0 从未取过真实样本，这份结构用于 4.0 是借用而不是对照；4.5 已停服，以后也无法再对它取样

#### `jimeng-api-v3/errors` · error-code-and-text · real

- 端点：`POST /images/generations`
- 行为：401 AuthenticationError 与模型无关，fake 对缺失或无效密钥的请求答 2026-10-29 样本的原文；400 MissingParameter（缺 prompt）对 Seedream 4.0 沿用同一份样本的形态（param 与 type 为空），4.0 自己的 400 没有样本（构造），5.5 的 400 见 jimeng-api-v3/seedream-5-5-errors。
- 样本：`internal/testutil/fakeupstream/jimeng/api-v3/testdata/jimeng-api-v3-text-to-image.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：样本的请求模型是已停服的 Seedream 4.5，fake 不再对 4.5 作答（#933）：这份样本只证明 401 的响应体与 4.5 的 400 形态，4.0 上的 400 是借用。

#### `jimeng-api-v3/closed-endpoint` · error-code-and-text · real

- 端点：`POST /images/generations`
- 行为：请求头 X-Fake-Upstream-Code: InvalidEndpoint.ClosedEndpoint 时，文生图与图生图都答真实的 HTTP 400 {"error":{"code":"InvalidEndpoint.ClosedEndpoint","message":"The request targeted an endpoint that is currently closed or temporarily unavailable. Request id: [redacted]","param":"","type":"Bad Request"}}（type 带空格，与官方错误码表里其他码的 BadRequest 写法不同；该码不在官方错误码表里）；不带该请求头时行为不变。真实样本的模型是 doubao-seedream-4-5；该请求头对任何模型（含 Seedream 4.0 与 5.5）都答同一份记录的响应体，但这两个模型没有该码的真实样本，其下的答案是构造（真实服务是否对它们也答此码未知）。
- 样本：`internal/testutil/fakeupstream/jimeng/api-v3/testdata/jimeng-api-v3-closed-endpoint-text-to-image-2026-11-29.candidate.json`（2026-11-29，derived，app_revision `61293298d8cd7f392983e7a557a6d164779a3ced`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/jimeng/api-v3/testdata/jimeng-api-v3-closed-endpoint-image-to-image-2026-11-29.candidate.json`（2026-11-29，derived，app_revision `61293298d8cd7f392983e7a557a6d164779a3ced`，catalog_revision `unknown`）
- 备注：2026-11-29 dev-test 真实形态 2D 直连回归观测到；原始 wire capture 未保存，样本按回归记录转写：响应状态与响应体为真实，Request id 换成 [redacted]，请求体按 Adapter 的请求形态重建（固定提示词、参考图占位、不含媒体字节），时刻为占位，故 provenance 记 derived。该错误在什么条件下出现（账号、地域、模型开通）未知。Plinth 侧的归类见 #750：Catalog 的 upstream_code_map 归 upstream_unavailable、retryable 为假（此前落通用 400 兜底的 invalid_input）；本条的 fake 行为不变。

#### `jimeng-api-v3/size-and-contract` · request-validation · constructed

- 端点：`POST /images/generations`
- 行为：Seedream 4.0（doubao-seedream-4-0-*）：size 为 WxH 总像素 921600–16777216 或 1K/2K/4K，比例至多 16；response_format、sequential_image_generation、max_images 1–15、参考图至多 14 张与逐张尺寸（30MB、36M 像素），非法值答 400 InvalidParameter（param 指明字段；错误体 param 与措辞文档无法确认）（#543、#579）。Seedream 5.5 的规则见 jimeng-api-v3/seedream-5-5；其他模型（含已停服的 4.5）不在 fake 服务范围内，答 404（见 jimeng-api-v3/unsupported-model-not-found，#933）。随 4.5 删除的是它独有的规则：总像素 3686400–16777216 与 2K/4K 档位（仅二手来源、官方页已不含 4.5）。
- 依据：https://docs.volcengine.com/docs/82379/1541523（Seedream 图片生成 API：size 与 image 参数（Seedream 4.0））
- 核对日期：2026-11-25
- 没有真实样本的原因：样本只请求过 2048x2048（对已停服的 4.5）；4.0 没有真实样本，真实措辞未记录，免费探针待做；4.0 的规则按官方页（Seedream 4.0）构造

#### `jimeng-api-v3/seedream-5-5-generations-png` · response-shape · real

- 端点：`POST /images/generations`
- 行为：Seedream 5.5（doubao-seedream-5-5-261028）文生图 1024x1024、response_format b64_json、output_format png、watermark false 的 200 响应：顶层键 model、created（epoch 秒）、data、usage；data[0] 键 b64_json、size（等于请求 size）、output_format（png）、background（opaque）；usage 为 input_images 0、generated_images 1、output_tokens 与 total_tokens 均为 4096（宽x高除以 256）；图是 8 位 RGB 非隔行 PNG。fake 对该请求给出同样的键集与值（usage 数值与响应 size 逐项对照，created 取秒级占位而不是 4.5 样本的毫秒级占位）。只覆盖这一种形态：图生图与参考图、其他尺寸与档位词（1K、1.5K、2K 下响应 size 是否仍等于 fake 画的正方形）、jpeg、transparent 背景、response_format url、safety_identifier 回显、input_images 非 0 仍是构造（见 jimeng-api-v3/seedream-5-5）。
- 样本：`internal/testutil/fakeupstream/jimeng/api-v3/testdata/jimeng-api-v3-seedream-5-5-text-to-image-2026-12-07.candidate.json`（2026-12-07，derived，app_revision `d7bf6b0f7cef79bc38842ef4a35d1e3624643e9e`，catalog_revision `unknown`）
- 备注：2026-12-07 本机直连方舟的一次探测（用户当次同意，约 10 秒，未记录密钥），没有经过平台的任务链（Adapter、Task/Attempt、资产交付），所以不证明平台侧交付；原始抓包未保存，样本按探测记录转写：响应体为真实，created 与图片字节换成占位（b64_json 记为 ok，不存图字节），请求体按 Adapter 的请求形态重建（固定提示词），时刻为占位，故 provenance 记 derived。

#### `jimeng-api-v3/seedream-5-5-errors` · error-code-and-text · real

- 端点：`POST /images/generations`
- 行为：Seedream 5.5 请求缺 prompt：HTTP 400 {error:{code:MissingParameter, param:"prompt", type:"BadRequest", message:"The request failed because it is missing one or multiple required parameters. Request id: [redacted]"}}，fake 对 5.5 模型答记录下来的这份响应体（Seedream 4.0 答 2026-10-29 样本：param 与 type 为空）；真实探测里 watermark 取 true 或 false 都不改变校验顺序（先查 prompt；该观察只记在本条，没有单独入库）。不被服务的模型（含已停服的 doubao-seedream-4-5）的 404 拆到 jimeng-api-v3/unsupported-model-not-found（real）与 jimeng-api-v3/unsupported-model-not-found-extended（constructed）。
- 样本：`internal/testutil/fakeupstream/jimeng/api-v3/testdata/jimeng-api-v3-seedream-5-5-text-to-image-2026-12-07.candidate.json`（2026-12-07，derived，app_revision `d7bf6b0f7cef79bc38842ef4a35d1e3624643e9e`，catalog_revision `unknown`）
- 备注：同 jimeng-api-v3/seedream-5-5-generations-png 的样本与采集方式（直连探测、未经平台任务链、derived）。两个免费探测不计费；其他 5.5 参数违规（尺寸、参考图、组图字段、output_format 与 background）的 code 与文案、限流与审核错误仍是构造。 同一样本文件的第三个交换（已停服 4.5 的 404）由 jimeng-api-v3/unsupported-model-not-found 引用。

#### `jimeng-api-v3/unsupported-model-not-found` · error-code-and-text · real

- 端点：`POST /images/generations`
- 行为：fake 不服务的模型（只服务 Seedream 4.0 与 5.5，#933）答真实的 404。真实探测（2026-12-07）请求的是已停服的 Seedream 4.5（doubao-seedream-4-5-251128），只带 model、没有 prompt，答 HTTP 404 {error:{code:InvalidEndpointOrModel.NotFound, param:"", type:"Not Found"（带空格，与错误码表的 NotFound 不同）, message:"The model or endpoint doubao-seedream-4-5-251128 does not exist or you do not have access to it. Request id: [redacted]"}}。fake 对同一请求答逐字相同的响应体，并且先于 prompt 校验给出 404（真实探测没有 prompt 仍是 404 而不是 400 MissingParameter）；消息里的模型名取请求里的 model。样本只证明这一个请求形态：文生图形态、只有 model 字段、模型 doubao-seedream-4-5-251128；其余推广见 jimeng-api-v3/unsupported-model-not-found-extended（constructed）。
- 样本：`internal/testutil/fakeupstream/jimeng/api-v3/testdata/jimeng-api-v3-seedream-5-5-text-to-image-2026-12-07.candidate.json`（2026-12-07，derived，app_revision `d7bf6b0f7cef79bc38842ef4a35d1e3624643e9e`，catalog_revision `unknown`）
- 备注：同 jimeng-api-v3/seedream-5-5-generations-png 的样本与采集方式（直连探测、未经平台任务链、derived）；探测免费、不计费。样本里的请求体是按 Adapter 的请求形态重建的最小请求（只有 model）。fake 不再保留 4.5 的出图基线（#933 删除了 VersionWithLegacySeedream45 与离线对齐的 4.5 旧基线开关）。

#### `jimeng-api-v3/unsupported-model-not-found-extended` · error-code-and-text · constructed

- 端点：`POST /images/generations`
- 行为：把 jimeng-api-v3/unsupported-model-not-found 的真实 404 推广到没有样本的形态：（1）图生图（带参考图）、4.5 的其他构建号（doubao-seedream-4-5-<其他日期>）、带组图字段或非法 size 的 4.5 请求，以及任何不是 4.0 或 5.5 的模型名（含读不到 model、请求体不是 JSON），都先于参数校验答同一份 404，消息回显请求里的 model，读不到 model 时回显固定占位模型名 unknown-model（真实探测只证明了文生图形态与 251128 这个构建号，真实服务对其他形态与模型名的文案没有样本）；（2）错误码通道（X-Fake-Upstream-Code: InvalidEndpointOrModel.NotFound）与 model-not-found 场景答同一份记录的信封，消息回显请求里的 model，对 4.0、5.5 等受服务的模型也一样套用这句措辞（真实服务对其他模型名的文案没有样本）；（3）显式失败请求优先于 404，但范围不同：错误码通道的任何码，以及在请求体校验之前就应答的场景（invalid-key、rate-limit、server-error、timeout、insufficient-balance、key-quota），对任何不被服务的模型都按所请求的答；拒绝类场景（forbidden、model-not-found、service-unavailable、quota-exceeded、task-failed、lost-response）只对通过参数校验的请求按所请求的答，不被服务的模型带这些场景时答 404；（4）其他 404 类的码（ModelNotOpen、InvalidEndpointOrModel.ModelIDAccessDisabled、UnsupportedModel）仍是构造的通用文案与表里的 type，没有真实样本；（5）不模拟方舟推理接入点 ID：以 ep- 开头的 model 真实服务接受（按接入点出图），fake 当作不被服务的模型答同一份 404，这是有意差异，因为平台只发 Model ID、不发接入点 ID（#819 严格审计结论）。
- 依据：2026-12-07 直连探测（已入库，见 jimeng-api-v3/unsupported-model-not-found）（已停服 4.5 的 404：状态、code、type、param、message 形态）
- 依据：https://docs.volcengine.com/docs/82379/1299023（错误码：InvalidEndpointOrModel.NotFound 与同类 404 码（2026-12-03 读取））
- 核对日期：2026-12-07
- 没有真实样本的原因：真实探测只有一个请求：文生图形态、只有 model 字段、模型 doubao-seedream-4-5-251128。图生图的 404、其他模型名与构建号的消息、读不到 model 时的消息、404 与其他校验及显式失败的先后顺序（除“先于缺 prompt 的 400”外）都没有真实样本；4.5 已停服，以后也无法再对它取样，其他模型名的 404 文案要等有真实的不存在模型再核对

#### `jimeng-api-v3/seedream-5-5` · request-validation · constructed

- 端点：`POST /images/generations`
- 行为：Seedream 5.5（doubao-seedream-5-5-*，#819）按官方当前页：size 档位词 1K、1.5K、2K（正方形，无 4K），WxH 总像素 921600–8294400（2880x2880，16:9 为 3840x2160）、比例至多 16；参考图至多 10 张（无“参考图加生成图合计 15”）；不支持组图（sequential_image_generation=auto 答 400 InvalidParameter，真实服务是拒绝还是忽略未记录）；output_format 为 png（默认）或 jpeg、background 为 auto、transparent 或 opaque，transparent 配 jpeg 答 400；默认答 PNG，transparent 画 RGBA PNG，data[].output_format 与 data[].background 回显（background 回显实际取值 opaque 或 transparent）。响应 usage 按页面给 input_images、generated_images、output_tokens（宽x高之和除以 256 取整）与相同的 total_tokens，请求带 safety_identifier 时原样回显（#819 严格审计）；base64 参考图须是小写的 jpeg、png、webp、bmp、tiff、gif、heic、heif，否则答 400 InvalidImageURL.InvalidFormat / “Invalid base64 image url”（data: 前缀大写、缺 ;base64,、数据为空或 base64 解码失败同样答此码）（错误码表对格式不支持的描述，是否用于大写、未列格式与空数据为构造）；错误码 ModelAccountIpmRateLimitExceeded（429）答表中的英文原文。fake 不模拟：stream（页面写 5.5 不支持，真实行为未写）、layer_decomposition 与 optimize_prompt_options 校验、watermark 对画面的影响、以 ep- 接入点为 model（不被服务，答 404）、IPM 50 的计数。1024x1024 PNG 文生图的响应键集与 usage 数值、缺 prompt 的 400 已由 2026-12-07 的真实样本对照，拆到 jimeng-api-v3/seedream-5-5-generations-png 与 jimeng-api-v3/seedream-5-5-errors（real）；本条其余行为仍是构造。其他模型的规则不变。
- 依据：https://docs.volcengine.com/docs/ark/seedream-5-5?lang=zh（Doubao Seedream 5.5 教程（页面标注更新于 2026.12.03））
- 依据：https://docs.volcengine.com/docs/ark/image-generation-api?lang=zh（图片生成 API：size、image、output_format、background、sequential_image_generation、响应字段）
- 依据：https://docs.volcengine.com/docs/82379/1299023（错误码：InvalidImageURL.InvalidFormat 与 ModelAccountIpmRateLimitExceeded 的说明与英文原文（2026-12-03 读取））
- 依据：https://docs.volcengine.com/docs/82379/1544106（模型价格：Seedream 5.5 按输出图总像素分档（≤2.61M 0.13 元、≤4.63M 0.23 元、≤8.30M 0.52 元），输入图 0.05 元/张；fake 不模拟计费）
- 核对日期：2026-12-03
- 没有真实样本的原因：2026-12-07 之前没有对 Seedream 5.5 发起过真实调用（Issue #819 声明不允许走真实）；此后只有一次本机直连的真实样本（1024x1024 PNG 文生图、缺 prompt 的 400、已停服 4.5 的 404，后者归 jimeng-api-v3/unsupported-model-not-found；没有经平台任务链），它只对照了上面两条拆出的行为。本条其余仍是构造且没有真实样本：图生图与参考图（数量上限、base64 格式与尺寸校验）、其他尺寸与档位词（1K、1.5K、2K 下真实 size 及比例）、jpeg 与 transparent 背景、response_format url、safety_identifier 回显、各参数违规的 code 与文案、sequential_image_generation 对 5.5 是拒绝还是忽略、限流与审核错误的真实文案与 Retry-After、stream；官方页抓取经摘要且部分内容被截断

#### `jimeng-api-v3/documented-codes` · error-code-and-text · constructed

- 端点：`POST /images/generations`
- 行为：内容安全、风险检测、ContentSecurityDetectionError、模型访问码（官方全名 InvalidEndpointOrModel.ModelIDAccessDisabled，#579 前误为无前缀）、OperationDenied.ServiceOverdue（403 欠费）与 RequestBurstTooFast；欠费与限流。429 类带 Retry-After，文档无法确认；usage.generated_images 的取值文档无法确认。经错误码通道（X-Fake-Upstream-Code）时，InputTextSensitiveContentDetected、OutputImageSensitiveContentDetected 与 ModelAccountIpmRateLimitExceeded 答错误码表的英文原文（2026-12-03 读取；InputText 原文末尾的 Request ID 占位未带），其余码的 message 为构造的通用文案；task-failed 场景仍答构造文案（各模型共用，未改）。InvalidEndpointOrModel.NotFound 答真实 404 的信封：error.type 为 "Not Found"（错误码表给的是 NotFound）、message 为真实文案并回显请求里的 model（2026-12-07，见 jimeng-api-v3/unsupported-model-not-found 与 jimeng-api-v3/unsupported-model-not-found-extended）；表里其他 NotFound 类的码（ModelNotOpen、InvalidEndpointOrModel.ModelIDAccessDisabled、UnsupportedModel）的 type 仍按表，没有真实样本。
- 依据：https://docs.volcengine.com/docs/82379/1299023（错误码）
- 依据：https://docs.volcengine.com/docs/82379/1541523（Seedream 图片生成 API：组图字段）
- 核对日期：2026-12-03
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `jimeng-api-v3/files-route` · artifact-shape · constructed

- 端点：`GET /files/{name}`
- 行为：签名图片主机不属于 API；提供 response_format=url 指向的固定 JPEG。文件主机行为文档无法确认。
- 依据：https://docs.volcengine.com/docs/82379/1541523（Seedream 图片生成 API）
- 核对日期：2026-11-25
- 没有真实样本的原因：文件主机不在 API 样本里，媒体字节按 recipe 替换

#### `jimeng-api-v3/files-expired` · error-code-and-text · constructed

- 端点：`GET /files/{name}`
- 行为：过期 URL 答 TOS 的 403 application/json（Code AccessDenied、Message Request has expired）。
- 依据：官方 TOS 主机观测：把 X-Tos-Date 改到过去后请求（2026-10-29）
- 核对日期：2026-11-25
- 没有真实样本的原因：真实调用观测到了，但原始请求与响应没有作为脱敏样本入库；不是自然过期
- 备注：文档无法确认：官方文档不描述签名 URL 过期后的响应（2026-11-25 核对），行为保持观测结果。

#### `jimeng-api-v3/generated-picture-byte-weight` · artifact-shape · constructed

- 端点：`POST /images/generations`、`GET /files/{name}`
- 行为：b64_json 与签名 URL 取回的 JPEG 可按测试要求做到真实大图的字节量级（URL 记下生成时的体积，取回时同样填充）。体积选择共用 fakeupstream 的 weight.go：请求头 X-Fake-Response-Bytes（X-Fake-Response-Filler: noise 换不可压缩填充）、测试键 fake-response-bytes-<n>[-noise]、提示词标记 [[fake:picture-bytes:<n>[:noise]]]（部署的 fake 栈只能经对话改提示词），以及 fake 控制面 PUT /fake/control/picture-weight 的全栈体积（{bytes, min_pixels, filler}，DELETE 复位；能覆盖三视图正面这种提示词由 Plinth 自己写的图）。填充是解码器跳过的块（PNG 的 tEXt 或私有 faKe 块、JPEG 的 COM 段），像素、尺寸、格式不变；文本填充可压缩、噪声填充为确定性 xorshift 字节不可压缩；上限 64 MiB，填充结果有界缓存。默认不填充，fake 图仍是几百 KB。
- 依据：2026-11-26 PROD 抽样（d68d1020）：Gemini 生成的三视图正面图 3072x5504 超过 Gemini 图生图 reference_assets 的 max_bytes 14,625,000 字节，点「继续生成」触发冻结前压缩（#276 的 Fit），约 51 秒（#629）
- 核对日期：2026-11-26
- 没有真实样本的原因：没有真实大图的字节样本：PROD 抽样只给出 Gemini 4K 图超过 14,625,000 字节这一量级，具体字节数由测试按需指定（fake 栈场景用 20,000,000），不是对真实上游体积的复刻；OpenAI 与即梦没有观测到的字节量级，按同一量级构造

#### `jimeng-api-v3/request-distinct-picture-bytes` · artifact-shape · constructed

- 端点：`POST /images/generations`、`GET /files/{name}`
- 行为：不同请求的图字节不同，同一请求（含重放）字节相同：标记取 model、prompt 与压缩后的 image 字段（参考图），与键顺序、空白和 response_format 无关，签名 URL 取回的字节与同一请求的内嵌字节相同；组图各张仍按序号再区分；Seedream 5.5 的 PNG（含 transparent 的 RGBA PNG）与 JPEG 答案同样加标记（output_format、background 不进标记，它们本身已改变格式与像素）。由请求内容派生的确定性标记（RequestMark，SHA-256 前 16 位十六进制）写进解码器跳过的一个附属块（PNG 的 tEXt「fake-request」、JPEG 的 COM 段），尺寸、格式、MIME、状态序列不变；标记不进绘制缓存的键，缓存按字节数有界。像素本身自 #979 起也随请求内容变化（见 jimeng-api-v3/generated-picture-subject）。
- 依据：v1.9.7 发布门禁：fake 三视图的三张视角图 sha256 相同，3D 任务的血缘来源只能记为 unknown，测试也分不出哪张图是哪个视角（#720）
- 依据：真实上游对不同请求返回不同的图（各 Provider 的已入库真实样本都是逐次生成的新图；图片字节按 recipe 替换，不入库）
- 核对日期：2026-12-23
- 没有真实样本的原因：真实图片字节不入库（样本里的媒体是占位），fake 只模拟「不同请求不同字节、同一请求相同字节」这一性质，不复刻真实像素或真实上游的随机性（真实上游同一请求重发通常也会出不同的图）
- 备注：词表解析结果相同的请求（如措辞不同、都画帽子）解码后的像素仍相同，只有标记不同：下游若解码再编码，这类请求的字节会重新相同；WebP 答案（固定 1x1 夹具）不加标记。

#### `jimeng-api-v3/generated-picture-subject` · artifact-shape · constructed

- 端点：`POST /images/generations`、`GET /files/{name}`
- 行为：生成图（JPEG、Seedream 5.5 的 PNG 与 transparent 的 RGBA PNG，尺寸仍按 size）：图像按请求内容确定性绘制（`fakeupstream.Picture`：subject.go、subject_shapes.go、reference.go，纯 Go 标准库，同一请求同字节）：按固定词表从提示词读主体、颜色、背景色与视角，画成约 50 种简单立体图形之一（帽子、靴子、剑、披风、头发、角色、大象、木箱等）；「角色的帽子」「只画披风，不要身体」画部件，「拿剑的骑士」画角色；提示词没有词表里的主体时，按提示词摘要取抽象立体与颜色，提示词有拉丁字母词且没禁止文字时在图上写一个短词。图生图取第一张参考图（data URI 或上传的 PNG、JPEG）：默认去掉纯色底后保留它的主体轮廓与颜色重画，提示词要单独一个部件时改画该部件、颜色取参考图上对应高度的主色（参考图是扁平色块画时改为直接取该部件在原图里的像素，保持原配色与比例；按部件名、颜色词、左右位置在色块里认不准该部件时，画参考图配色的单色扁平剪影，不带光影与细节；左右两侧一起取时画面上有两块，#1316，parts.go）；视角图正面、左侧、背面、右侧像素各不相同（侧面收窄，背面每个高度最多留四种主要颜色，右侧与背面为镜像），且通过三视图与四视图的一致性检查；参考图没有纯色底时，视角图以画面中央的椭圆区域为主体。背景缺省是柔和的竖向渐变，提示词写了背景色就用该色；主体单一连通、不贴边，1:1、16:9、9:16 都通过 3d_input 清单；变体（第几张）只调深浅、不换轮廓。没有提示词与参考图时仍是 #979 早先的中立实心球。响应键集、状态序列、尺寸规则与格式不变，只换图像字节。这是用来区分请求的草图，不是真实模型的输出；不理解词表以外的内容，也不执行「改成红色」这类编辑；参考图是远程地址或解不开的格式（WebP、HEIC）时只按提示词画；真实对话模型是否不再重画尚未在 dev-test mixed 形态采样确认，见 #979、#1202。transparent 时背景全透明，主体边缘按覆盖率带半透明像素、颜色取主体自身颜色，不带浅色毛边。
- 依据：#965 重采（2026-12-08，dev-test mixed，对话模型 qwen3.8-flash）：fake 2D 返回一整块深灰矩形或 64×64 色块，真实对话模型用 inspect_image 看后判为空白或生成失败并重画，抬高「一次出多张」（#970）
- 依据：#1202 拆件采样：每个部件的 fake 图都是同一个灰褐色椭圆，真实对话模型看出不对就换模型或重画，采样后段测不准；#979 重采：中立实心球（E27）仍被判为无关并重画，第一回复恰好 1 个 2D 任务仍是 0 次。据此改为按请求内容画图，改后尚无采样，不算已对齐（#979、#1202）
- 依据：#1202 与 #1314 的 v1.9.18 拆件重采（2026-12-22，dev-test mixed）：原图是扁平色块画，fake 按词表画立体部件，真实对话模型判为「模型把色块画成了立体物件」而重画、裁原图或换模型，采样后段测不准。据此改为取原图内容或画同色扁平剪影，改后尚无采样，不算已对齐（#1316）
- 依据：inspect_image 的 delivery 清单与默认 2D 用途 concept_art（最小短边 1024，internal/catalog/default_catalog.json 的 application.chat.image_review 与 image2d_usage）：生成图须有主体、非单色、尺寸合规、无水印文字
- 核对日期：2026-12-23
- 没有真实样本的原因：真实图片字节不入库（样本里的媒体是占位），fake 只保证图能通过 inspect_image 的确定性检查并让对话模型认得出是一张完整的图，不复刻真实像素；是否被真实对话模型认可只能在 dev-test 用 scripts/regression/prompt-behavior-live.py 采样确认

### `matting/api-v1`

#### `matting-api-v1/jobs-shape` · response-shape · real

- 端点：`POST /jobs`
- 行为：multipart 提交（files + pipeline_params_json），READY 批次信封；401 {detail} 与 422 校验列表。
- 样本：`internal/testutil/fakeupstream/matting/api-v1/testdata/matting-api-v1.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/matting/api-v1/testdata/matting-api-v1-batch-2026-11-23.candidate.json`（2026-11-23，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `matting-api-v1/jobs-multi-file` · response-shape · constructed

- 端点：`POST /jobs`
- 行为：每个 files 分片一个任务，REJECTED 任务与 PARTIAL_SUCCESS / 全部拒绝的批次。
- 依据：运营方抠图服务的 FastAPI /docs（SubmitBatchResponse、TaskStatusItem、BatchStatus 枚举）
- 核对日期：2026-11-08
- 没有真实样本的原因：样本每批只有一个被受理的文件

#### `matting-api-v1/jobs-process-res-422` · request-validation · constructed

- 端点：`POST /jobs`
- 行为：处理分辨率越界答 422（birefnet_process_res 512..4096、sdmatte_process_res 512..2048），正文为 pydantic 校验列表加 ctx。
- 依据：抠图服务源码 PipelineParams（取值范围）
- 核对日期：2026-11-12
- 没有真实样本的原因：越界值没有真实请求过，loc 前缀未观测

#### `matting-api-v1/batches-states` · state-machine · real

- 端点：`GET /batches/{batch_id}`
- 行为：READY → RUNNING → SUCCESS 轮询体、downloadable 随批次翻转、download_path 为 /api/v1/tasks/<task>/download；未知批次 404 {detail}。
- 样本：`internal/testutil/fakeupstream/matting/api-v1/testdata/matting-api-v1.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/matting/api-v1/testdata/matting-api-v1-batch-2026-11-20.candidate.json`（2026-11-21，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/matting/api-v1/testdata/matting-api-v1-batch-2026-11-23.candidate.json`（2026-11-23，captured，app_revision `unknown`，catalog_revision `unknown`）
- 备注：matting-api-v1-batch-2026-11-20 的 meta 记 captured_at_utc 为 2026-11-21（窗口跨过 UTC 零点），按 meta 登记。

#### `matting-api-v1/batches-failure-states` · state-machine · constructed

- 端点：`GET /batches/{batch_id}`
- 行为：FAILED 批次（任务 FAILED 带 error_message）、PARTIAL_SUCCESS、全部 REJECTED/FAILED 无产物的完成批次与 CANCELED 批次。
- 依据：运营方抠图服务的 FastAPI /docs（BatchStatus、TaskStatus 枚举）
- 核对日期：2026-11-08
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `matting-api-v1/download` · artifact-shape · real

- 端点：`GET /tasks/{task_id}/download`
- 行为：鉴权下载 PNG 结果（image/png），没有 Key 时 401 {detail}；服务没有签名 URL。
- 样本：`internal/testutil/fakeupstream/matting/api-v1/testdata/matting-api-v1.candidate.json`（2026-10-29，captured，app_revision `unknown`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/matting/api-v1/testdata/matting-api-v1-batch-2026-11-23.candidate.json`（2026-11-23，captured，app_revision `unknown`，catalog_revision `unknown`）

#### `matting-api-v1/download-rgba-and-keys` · artifact-shape · constructed

- 端点：`GET /tasks/{task_id}/download`
- 行为：下载是源图像素尺寸（长边缩到 4096）的 RGBA PNG，背景透明、主体不透明；PNG、JPEG 源图从上传的图本身抠出（#979）：从边缘起漫水去掉与边框同色的纯色底，主体保留原色、边缘半透明且不带底色毛边，被主体围住的同色区域保留；底色不纯的图只留中间椭圆，解不开的图（WebP 等）仍给同尺寸的灰块；读不出头的文件给 64x64；服务不认识的 Key 答 401 Invalid authentication credentials 带 WWW-Authenticate: Bearer（#538）。
- 依据：运营方抠图服务的 FastAPI /docs
- 核对日期：2026-12-23
- 没有真实样本的原因：像素与 Key 规则待真实一轮定稿

#### `matting-api-v1/download-404` · error-code-and-text · constructed

- 端点：`GET /tasks/{task_id}/download`
- 行为：REJECTED 任务或文件级故障的任务没有产物，下载答 404。
- 依据：运营方抠图服务的 FastAPI /docs（TaskStatus 枚举）
- 核对日期：2026-11-08
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `matting-api-v1/fault-scenarios` · rate-limit-concurrency · constructed

- 端点：`POST /jobs`、`GET /batches/{batch_id}`、`GET /tasks/{task_id}/download`
- 行为：请求级 429、500 与超时故障在各路由上相同。
- 依据：运营方抠图服务的 FastAPI /docs
- 核对日期：2026-11-08
- 没有真实样本的原因：官方 API 上没有触发过这种情况，没有已提交的样本

#### `matting-api-v1/create-repeat` · state-machine · constructed

- 端点：`POST /jobs`
- 行为：每次被受理的 POST /jobs 都是一个新批次，请求体与 X-Request-ID 相同也不去重；lost-response 场景先建批次再断开连接，accepted-502 场景先建批次再答 502（text/plain）。
- 依据：抠图适配器契约与已提交样本（创建响应只有 batch_id；项目所持资料里没有幂等键或去重的依据，按保守一侧构造（#1213））
- 核对日期：2026-12-23
- 没有真实样本的原因：服务源码不在本仓库，没有重复提交过同一请求，也没有观察到服务或其网关的 5xx

### `bailian/compatible-mode-v1`

#### `bailian-compatible-mode-v1/generations-shape` · response-shape · real

- 端点：`POST /images/generations`
- 行为：qwen-image-3.5 文生图与图生图共用 /images/generations。两个真实 200（文生图 2048x2048 且 force_rgba=true；图生图 2688x1512、1 张 1024x1024 不透明参考图、consistent_edit=true；都是 b64_json、n=1、prompt_extend 与 watermark 为 false）：顶层键 created（epoch 秒）、data、usage；data[0] 只有 b64_json（无 data: 前缀）；usage 为 output_width、output_height、input_image_count（0 与 1）、input_image_type、output_image_count（1）、output_image_type，两次都是 qima_input_2k 与 qima_output_2k：没有参考图也有 input_image_type，1024x1024 的参考图也记 2k，说明输入档位跟输出面积走，不看参考图尺寸。响应体没有 request_id，请求标识在响应头 x-request-id，为 32 位十六进制（无横线）。图的像素尺寸等于请求 size；force_rgba=false 时是 8 位 RGB 非隔行 PNG。fake 对这两个请求给出同样的键集与值（created 与图片字节除外）。其他形态见 bailian-compatible-mode-v1/generations-shape-extended。
- 样本：`internal/testutil/fakeupstream/bailian/compatible-mode-v1/testdata/bailian-compatible-mode-v1-text-to-image-2026-12-31.candidate.json`（2026-12-31，derived，app_revision `f8683df489084f6d59727421e10440784499c0b5`，catalog_revision `unknown`）
- 样本：`internal/testutil/fakeupstream/bailian/compatible-mode-v1/testdata/bailian-compatible-mode-v1-image-to-image-2026-12-31.candidate.json`（2026-12-31，derived，app_revision `f8683df489084f6d59727421e10440784499c0b5`，catalog_revision `unknown`）
- 备注：2026-12-31 经模型网关（提供同一 OpenAI 兼容图片接口，上游为百炼）的一次性探测，没有直连百炼官方地址，也没有经过平台任务链；原始抓包未保存，样本按探测记录转写：created 与图片字节换成占位，host 为别名，参考图换成占位，故 provenance 记 derived。x-request-id 可能由网关改写，官方直连时的格式未确认。真实 PNG 在 IHDR 后各带一个约 630 字节的 iTXt 块（XMP 的 AIGC 标识），fake 不写这个块。两次耗时 12.1 秒与 26.2 秒，fake 不模拟。

#### `bailian-compatible-mode-v1/generations-shape-extended` · response-shape · constructed

- 端点：`POST /images/generations`
- 行为：真实样本之外的 200 响应：输出面积不超过 2250000 像素时 input_image_type 与 output_image_type 都记 1k，更大记 2k；多张参考图时 input_image_count 为张数；response_format=url 时 data[] 只有 url；n 大于 1 时 data[] 有 n 项；size 省略或为 auto 时画 1024x1024（官方由模型决定，构造）。
- 依据：https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference（OpenAI 兼容：响应参数与 Qwen-Image 3.5 成功响应示例）
- 依据：2026-12-31 经模型网关的真实图生图观测（#1480），没有保留响应 JSON，未入库
- 核对日期：2026-12-31
- 没有真实样本的原因：1k 与多张参考图只有一次未入库的观测，2250000 像素的分界、url 结果、n 大于 1 与 auto 没有真实请求
- 备注：观测：1024x1536 输出、2 张 1024x1536 参考图时，input_image_type 与 output_image_type 都是 1k，input_image_count 为 2，与 fake 一致。平台固定 b64_json、n=1 与明确尺寸，用不到 url、n 大于 1 与 auto。

#### `bailian-compatible-mode-v1/exclusive-options-refusal` · error-code-and-text · real

- 端点：`POST /images/generations`
- 行为：force_rgba 与 consistent_edit 同为 true（带 1 张参考图、1024x1024）：HTTP 400 {error:{message:"consistent_edit must be boolean and is incompatible with RGBA editing.", type:"invalid_request_error", param:null, code:"InvalidParameter"}}，param 是 null，不指明字段。fake 对同一请求答逐字相同的响应体。
- 样本：`internal/testutil/fakeupstream/bailian/compatible-mode-v1/testdata/bailian-compatible-mode-v1-image-to-image-2026-12-31.candidate.json`（2026-12-31，derived，app_revision `f8683df489084f6d59727421e10440784499c0b5`，catalog_revision `unknown`）
- 备注：2026-12-31 经模型网关（提供同一 OpenAI 兼容图片接口，上游为百炼）的一次性探测，没有直连百炼官方地址，也没有经过平台任务链；原始抓包未保存，样本按探测记录转写：created 与图片字节换成占位，host 为别名，参考图换成占位，故 provenance 记 derived。consistent_edit 不是布尔时 fake 也答这条文案（按文案前半句推断），见 bailian-compatible-mode-v1/request-contract。

#### `bailian-compatible-mode-v1/request-contract` · request-validation · constructed

- 端点：`POST /images/generations`
- 行为：按官方页校验并答 400 InvalidParameter（param 指明字段）：prompt 必填非空；image 为 null 或空数组、超过 10 张、单张超过 10 MB（按 10000000 字节）、单边超过 8000 像素、长短边比超过 10:1、格式不在 JPG/PNG/BMP/TIFF/WEBP/GIF；size 总像素 262144 至 4194304、比例不超过 8:1；n 须为整数 1 至 6，b64_json 时只能为 1；seed 0 至 2147483647；force_rgba、consistent_edit 等只收布尔（consistent_edit 不是布尔时答互斥那条真实文案，param 为 null，由文案推断）；consistent_edit 须有参考图。官方明写会答 400 的是 image 为 null 或空数组、字符串 n、边长超过 8000；其余只写了限制，答 400 与全部措辞是构造。真实互斥错误的 param 是 null，所以这里的 param 指明字段也可能与真实不同。negative_prompt（官方仅限 3.0 系列）、stream（官方没有这个参数）答 400，真实服务是拒绝还是忽略未知。
- 依据：https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference（OpenAI 兼容：请求体）
- 核对日期：2026-12-31
- 没有真实样本的原因：这些违规请求没有真实样本；已有样本的互斥拒绝拆到 bailian-compatible-mode-v1/exclusive-options-refusal

#### `bailian-compatible-mode-v1/mask-ignored` · request-validation · constructed

- 端点：`POST /images/generations`
- 行为：请求带 mask 时不报错、不生效：与不带 mask 时答同样的图与 usage，也不校验 mask 的内容。官方页没有 mask 参数。
- 依据：2026-12-31 经模型网关的一次真实图生图观测（#1480），没有保留响应 JSON，未入库
- 依据：https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference（OpenAI 兼容：请求体（没有 mask 参数））
- 核对日期：2026-12-31
- 没有真实样本的原因：只有一次观测且没有留下可入库的样本
- 备注：观测：mask 为 data URI、透明处为重绘区，答 200，圈内没有变化，改动落在别处。请求经模型网关，不排除网关先去掉了该字段，所以不能断定百炼直连时也忽略。平台不发 mask 字段，蒙版改作第二张参考图发送，见 bailian-compatible-mode-v1/mask-as-reference。同日对网关的 /images/edits（multipart）得到的 400 是网关自己的路由拒绝，不是百炼的回复，不作依据。

#### `bailian-compatible-mode-v1/mask-as-reference` · artifact-shape · constructed

- 端点：`POST /images/generations`
- 行为：第二张参考图是第一张的蒙版时按蒙版改图：它不透明、只有黑白两色且两色都有、与第一张同尺寸，并且提示词含「蒙版」或 mask。结果按请求 size 画第一张图，只在白色区域画渐变，其余位置每通道偏离 1 至 2，用来检验平台合成。带 alpha、尺寸不同、含其他颜色或提示词没有提到蒙版时不报错，按普通多参考图出图，照常计量。蒙版计入 input_image_count。
- 依据：2026-12-31 经模型网关的一次真实图生图观测（#1483），没有保留响应 JSON，未入库
- 依据：https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference（OpenAI 兼容：image（多张参考图，提示词里按顺序指代；没有蒙版说明））
- 核对日期：2026-12-31
- 没有真实样本的原因：只有一次观测且没有留下可入库的样本；圈内画什么、圈外偏离多少由模型决定
- 备注：观测：1024x1536、原图在前蒙版在后、consistent_edit=true、force_rgba=false 时，改动落在白色区域内。不合规的蒙版真实服务怎样理解没有试过，只知道它不校验；平台在提交前保证发出的蒙版合规。

#### `bailian-compatible-mode-v1/consistent-edit-rgb` · request-validation · constructed

- 端点：`POST /images/generations`
- 行为：consistent_edit=true 时，带透明像素的参考图答 400。官方只写「请使用 RGB 参考图」，没有写传入 RGBA 会怎样；fake 选择拒绝，使平台漏掉铺白底时测试会失败。
- 依据：https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference（OpenAI 兼容：consistent_edit）
- 核对日期：2026-12-31
- 没有真实样本的原因：没有把 RGBA 参考图直接发给真实服务，官方也没有说明结果
- 备注：不透明 RGB 参考图加 consistent_edit=true 有真实 200（bailian-compatible-mode-v1/generations-shape）。平台适配代码另经网关真实跑通一次（1024x1024，透明参考图铺白底后发出），未入库。

#### `bailian-compatible-mode-v1/force-rgba-picture` · artifact-shape · real

- 端点：`POST /images/generations`
- 行为：force_rgba=true 的真实图（2048x2048 文生图，提示词写明背景透明）是 8 位 RGBA 非隔行 PNG：主体不透明，透明背景的 alpha 是 0 或 1 而不是严格 0（全图 28% 像素为 0、44% 为 1，四角为 1、0、0、2），并且这些像素里仍有彩色 RGB，约九成是紫色 165,57,209。直接丢掉 alpha 的下游会露出紫色。fake 按同样的颜色、比例与四角取值绘制。
- 样本：`internal/testutil/fakeupstream/bailian/compatible-mode-v1/testdata/bailian-compatible-mode-v1-text-to-image-2026-12-31.candidate.json`（2026-12-31，derived，app_revision `f8683df489084f6d59727421e10440784499c0b5`，catalog_revision `unknown`）
- 备注：2026-12-31 经模型网关（提供同一 OpenAI 兼容图片接口，上游为百炼）的一次性探测，没有直连百炼官方地址，也没有经过平台任务链；原始抓包未保存，样本按探测记录转写：created 与图片字节换成占位，host 为别名，参考图换成占位，故 provenance 记 derived。图片字节不入库，像素统计记在样本 meta 的 transformation。只有这一张图；颜色随图而变，还是每次相同，没有验证。

#### `bailian-compatible-mode-v1/force-rgba-picture-extended` · artifact-shape · constructed

- 端点：`POST /images/generations`、`GET /files/{name}`
- 行为：真实那张图之外的透明图：fake 不因尺寸、提示词是否说明透明区域、有无参考图或 url 结果而改变底色与 alpha 的分布（官方要求在提示词里说明透明区域）；alpha 为 1 的像素按 16 像素方格分布，部分透明只在主体边缘。prompt_extend、prompt_extend_mode、enable_thinking 只校验类型与取值，不改变图像。
- 依据：https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference（OpenAI 兼容：force_rgba 与常见问题「如何生成带透明通道的图片」）
- 核对日期：2026-12-31
- 没有真实样本的原因：图生图的透明输出、其他尺寸与 url 结果没有真实样本；真实图的透明度由模型与提示词决定

#### `bailian-compatible-mode-v1/documented-errors` · error-code-and-text · constructed

- 端点：`POST /images/generations`
- 行为：错误信封 {error:{message,type,param,code}}。请求头 X-Fake-Upstream-Code 或故障场景可答官方错误码页的码与英文原文：401 InvalidApiKey/invalid_api_key；400 Arrearage、DataInspectionFailed/data_inspection_failed、IPInfringementSuspect；403 AccessDenied、AccessDenied.Unpurchased、AllocationQuota.FreeTierOnly；404 ModelNotFound/model_not_found；429 的限流码、Throttling.AllocationQuota/insufficient_quota（同一码有两种含义：TPS/TPM 限流，或 Free allocated quota exceeded 免费额度用尽，后者用键 free-quota-exhausted）、PrepaidBillOverdue、PostpaidBillOverdue、BudgetLimitExceeded、CommodityNotPurchased；500 InternalError、503 ServiceUnavailable。其他模型名答 404 model_not_found 并回显模型名。各码 error.type 除 invalid_request_error 外官方大多没写，为构造；429 的 Retry-After、503 的文案为构造。
- 依据：https://help.aliyun.com/zh/model-studio/error-code（错误码（页面更新于 2026-12-29））
- 核对日期：2026-12-31
- 没有真实样本的原因：这些错误没有真实样本：2026-12-31 的探测只取得互斥参数的 400（bailian-compatible-mode-v1/exclusive-options-refusal）

#### `bailian-compatible-mode-v1/signed-files` · artifact-shape · constructed

- 端点：`GET /files/{name}`
- 行为：response_format=url 的结果地址：fake 自己的地址，带 Expires（当前时间加 24 小时）与 fake 签名，取回的字节与同一请求的内嵌图相同。Plinth 的 Offering 固定 b64_json，不会用到。过期地址答 403 application/xml（AccessDenied、Request has expired.），正文按 OSS 错误的形态构造。
- 依据：https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference（OpenAI 兼容：data[].url，链接有效期 24 小时）
- 核对日期：2026-12-31
- 没有真实样本的原因：没有真实样本：探测都用 b64_json；官方没有给出过期后的响应
