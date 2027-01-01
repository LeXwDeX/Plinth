# 图片生成 API 参数与 Schema 接入

核对日期：2026-09-27。范围为 catalog 已登记的图片模型：2026-09-27 核对时是五个模型共十个 Offering；2026-12-10 起 Nano Banana 3（#1119，见「Nano Banana 3（原生 generateContent）」一节）取代已下线的 Gemini 3 Pro Image（#1124），2026-12-30 起 Meshy 的 Nano Banana 3 取代 Meshy Nano Banana Pro 与 2（#1471），现为 Meshy Nano Banana 3、GPT Image 2.6 Sunburst、Nano Banana 3、Seedream 5.5，Offering 以 Catalog 为准。新增模型仍需配置模型身份、接线及可用性，不能由通用协议执行器推断。

质量参数（产品设计宗旨「最新 API、最高质量」，见 `provider-schema-architecture.md`）由后端固定（`fixed`），用户与 Agent 不能选择（即梦与百炼的 `size` 除外，见本段后文）。GPT 固定 `quality=max`、`output_format=png`；Nano Banana 3 的 `image_size` 默认 4K；Seedream 5.5 `size` 只列每个比例的最高档（默认 2880x2880）；已删除的 4.5 曾用 `forced_when` 把低档升到同比例最高档（#840、#933）；Meshy `nano-banana-3` 没有质量或分辨率参数，官方也没有给出像素尺寸。下文 2026-09-27 及更早的探针记录是历史证据，其中的默认值（如 Gemini 1K、GPT WebP、Seedream 2K）不是现行配置。

当前启用身份（OpenAI 与 Google 在两类能力上各只有一个活跃模型；Meshy 两类能力仍各有两个活跃身份）：

- OpenAI：`gpt-image-2.6-sunburst`（2026-11-09 上游网关由 2.5 升级为 2.6，2.5 已不可用，#224；`gpt-image-2`、`gpt-image-2.5-sunburst` 仅保留在历史任务快照与展示映射中，会话中保存的 2.5 选择经 `retired_generation_models` 自动改用 2.6）。
- Google：只有 `gemini-nano-banana-3`（Nano Banana 3，原生 `generateContent`，#1119，见下文「Nano Banana 3（原生 generateContent）」）。`gemini-3-pro-image`（Pro）上游网关已下线，自 #1124 起从 Catalog 删除（连同它的 OpenAI 兼容 chat/completions 连接 `gemini-images`），经 `retired_generation_models` 把会话里按模型名保存的选择迁到 Nano Banana 3；历史任务仍按冻结的 Offering 快照读取和下载。`gemini-3.1-flash-image` 不在目录中：内网 llms 网关对该模型名返回 `model not supported by any target`（2026-09-27 用 gemini 密钥逐名实测），不保留禁用占位。
- 即梦：`doubao-seedream-5-5-261028`（#819）。Seedream 4.5（`doubao-seedream-4-5-251128`）2026-11-24 已由方舟下线，2026-11-29 的回归里全部返回 `InvalidEndpoint.ClosedEndpoint`，已停用并经 `retired_generation_models` 把旧选择迁到 5.5（#840）；两个 4.5 Offering 已从 Catalog 删除（#933，推翻“仍留在 Catalog”），历史任务靠任务冻结的 Offering 快照继续可读。
- 阿里云百炼：`qwen-image-3.5`（#1480），只供手动选择，不进用途推荐（例外：没有指定模型、要求透明背景，而可用的 2D 供应商只有 Meshy 与百炼时会自动选它），见下文「Qwen-Image 3.5（阿里云百炼）」。
- Offering ID 保持不变（如 `openai/gpt-image-2/image-to-image`），是历史任务与既有客户端提交的稳定路由键；模型身份来自 `model_id`。

## 参数覆盖

| 系列 | 当前协议 | 尺寸 / 比例 | 其他生成参数 |
| --- | --- | --- | --- |
| Meshy Nano Banana 3（`nano-banana-3`，4 Meshy credits，#1471） | OpenAPI v2 text-to-image / image-to-image | 1:1、4:3、3:4、16:9、9:16；多视图时省略比例；文生图带姿态时官方恒出 3:4，也省略比例 | 多视图、去背景、文生图姿态、最多 5 张参考图 |
| GPT Image 2.6 Sunburst | 文生图 JSON `images/generations`；图生图 multipart `images/edits` | auto、预设与自定义 WxH；边长为 16 倍数、最长 3840、比例至 3:1、总像素 655360–8294400 | quality（含 xhigh / max）、n、PNG/JPEG/WebP、压缩、背景、moderation、16 张参考图、PNG 蒙版 |
| Nano Banana 3 | Google 原生 `generateContent`（`v1beta/models/gemini-nano-banana-3:generateContent`，`x-goog-api-key`） | 10 种比例（1:1、2:3、3:2、3:4、4:3、4:5、5:4、9:16、16:9、21:9）；1K / 2K / 4K（官方表另有 1:4、4:1、1:8、8:1 与 8K，平台不开放） | `contents[0].parts` 放提示词与参考图 `inlineData`；`generationConfig.imageConfig` 放 `aspectRatio` 与 `imageSize`；最多 14 张参考图；真实探测覆盖 1K 文生图与图生图、2K 3:4 文生图，以及 4K 的 1:1、16:9、3:4 文生图与 1:1 图生图（#1119、#1124） |
| Seedream 5.5 | Ark v3 images/generations | 只发明确 WxH，默认 2880x2880；总像素 921600–8294400，没有 4K 档 | 固定 PNG 与无水印、`background` 可选透明、无组图、最多 10 张参考图（#819；按官方文档构造，未做真实调用） |
| Qwen-Image 3.5 | 百炼 OpenAI 兼容 `images/generations`（JSON，文生图与图生图同一端点） | 只发明确 WxH，默认 2048x2048；总像素 262144–4194304，比例至 8:1，最高 2K | 固定 1 张、PNG、无水印；`background`（透明时发 `force_rgba: true`）、`prompt_extend`（默认显式发 `false`）、图生图 `consistent_edit`；最多 10 张参考图，局部重绘的蒙版占一张（#1480、#1483；透明底文生图与持续编辑各有一次经模型网关的真实样本，其余按官方文档构造） |
| Seedream 4.5（已停服并从 Catalog 删除，#840、#933） | Ark v3 images/generations | 2K / 4K 与自定义 WxH；总像素 3686400–16777216 | 连续组图、max_images、水印、URL/base64 响应、standard 提示优化、14 张参考图；参考图与输出图合计不超过 15。仅作历史记录，fake 与 Catalog 都不再提供 |

尺寸范围与选项以 `internal/catalog/default_catalog.json` 为执行真源。GPT Image 2.5 超过 2560×1440 的输出属于实验尺寸（catalog `max_pixels` 仍按官方上限 8294400 声明，超过 3686400 视为实验）。PNG 下省略压缩参数；JPEG 与透明背景的组合在服务端拒绝。Meshy 不发送文档未声明的 negative_prompt。Seedream 不声明旧模型 seed 或新版其他模型才有的格式选项。

## 数据路径

1. Offering 参数声明类型、选项、默认值、数字/图片大小约束与条件禁用。
2. `/api/providers?projection=extended` 投影展示和校验元数据；旧投影保留既有兼容规则。
3. `SchemaParameters` 根据参数类型生成控件，页面提交声明的参数，保留数字和布尔类型。自定义尺寸不被预设枚举强制替换。
4. generation 统一校验。补充资产字段（如 mask）通过兼容入口持久化，再走统一资产所有权解析。
5. `imagewire` 消费 `request_template`、`wire_name`、`wire_template`、`wire_values`、`omit_when`。`request_encoding: "multipart"` 时改为扁平表单编码：标量参数按 `wire_name` 写为字段，资产参数写为文件分片（GPT 图生图为 `image[]` 与 `mask`），本地资产读取与大小限制在连接上游前完成；默认（空或 `json`）沿用嵌套 JSON 构造。
6. `schemaimages` 使用配置的端点、认证和响应路径提取图片；编码方式只来自 Schema 声明，不按模型或能力分支。Meshy 保留异步任务生命周期，复用请求投影。
7. Chat 面板把 Offering 声明的参数（旧版固定控件之外）渲染为通用参数面板，提交 `parameters` 映射；后端按声明过滤后进入统一提交校验，Data URI 资产参数经归属解析后再写入任务输入。

添加现有协议的新标量/选项/图片参数时只改 Schema，不增加 Handler、页面或 Adapter 的模型判断。新增不同的传输协议仍需实现协议解析。

## 声明与实测边界

2026-09-27 完成的 `gpt-image-2.5-sunburst` 全声明参数付费探针（7 次请求全部 200，直打 llms 网关的 `/v1`，key 为 dev-test 的 `OPENAI_API_KEY`；除 quality 档位探针外均为最小成本组合 `size=1024x640` + `quality=low`）：

- G1 文生图 JSON：`size=1024x640`（自定义非预设值）+ `quality=low` + 注入默认值（`n=1`/`output_format=png`/`background=auto`/`moderation=auto`）→ 200，20.2s。
- G2：`output_format=webp` + `output_compression=80` + `background=transparent` → 200（透明+webp 组合合法）。
- G3：`output_format=jpeg` + `background=opaque` + `moderation=low` + `n=2` → 200，**返回 2 张图**（n 生效）。
- G4：`quality=xhigh` → 200，71.6s，output_tokens 1700。
- G5：`quality=max` → 200，127.0s，output_tokens 3824。token 阶梯 low(107) < xhigh(1700) < max(3824)，与质量档位单调一致。
- E1 图生图 multipart + `mask`（与首图同尺寸 64×64 PNG，半透明区域为编辑区）→ 200。
- E2 图生图 multipart + **16 张参考图** → 200（声明上限 16 张被代理接受）。

App 端到端抽查（dev-test 生产同构测试环境，镜像 `a5e941e`）：原生 `POST /api/v1/tasks` 提交 `{size:1024x640, quality:low, output_format:webp, background:transparent}` → SUCCEEDED（12.3s），产物 VP8L WebP 实际解码 1024×640 与请求一致（任务 `task_b0909958e9da1209299bd224ebf82610`）。探针脚本与结果位于 dev-test `/tmp/probe2d/`（未入库；driver 不落盘密钥）。

2026-11-09 `gpt-image-2.6-sunburst` 实测（#224，用户当次同意，dev-test `OPENAI_API_KEY`，5 次请求全部 200）：`quality=max`、`quality=xhigh`（1024×1024）、`3840x2160`（quality=low）、`background=transparent`（png）、`images/edits` 带 `image[]` 与 `mask`。响应 `data[]` 为 `b64_json` 与新增的 `generation_id`，仍无 `mime_type`；顶层返回 `size`、`quality`、`background`、`output_format`、`usage`。结论：2.6 接受 2.5 的全部声明参数取值，Catalog 只切换模型 ID 与显示名；官方新增的 `complexity`、`markup`、GIF/SVG 输出未接入（SVG 见 #222）。同日经用户同意用 `fake-upstream-align official` 采集（5 个请求，其中付费 2 次）：`images/generations` 成功响应入库为新的文生图样本，`data[]` 含 `generation_id`、顶层新增 `safety_identifier`，缺 prompt 时网关返回 400 `empty_string`；fake 的文生图响应随样本更新。`images/edits` 的付费请求网关返回 503、缺图请求返回 500 `convert_request_failed`（同日手工以 `image[]`+`mask` 直测为 200），图生图样本当时暂保留 2.5 版本。网关修复后同日经用户同意重采（#227，`edits-invalid` 不计费、`edits` 付费 1 次）：缺图请求返回 400 `missing_required_parameter`（`param=image`，message 带网关 request id 后缀），带参考图请求 200，`data[]` 同样含 `generation_id`、顶层含 `safety_identifier`；图生图样本已替换为 2.6 版本，fake 的图生图响应随样本更新，对照结构差异为 0。

2026-11-25 `gpt-image-2.6-sunburst` 复核（#608，用户当次同意，1 次付费请求）：1024×1024、`quality=max`、n=1 的文生图返回 200，响应回显 `quality: max`，usage 为 14 个输入文本 token、7024 个输出图像 token（按官方 30 美元/百万输出 token 约 0.21 美元），结构与 low 的样本相同；脱敏样本 `openai-images-v1-quality-max-2026-11-25` 已入库，fake 继续接受 `max`。同日官方图像生成指南写明 2.6 与 2.5 的 Sunburst、Flare 均支持 `xhigh` 与 `max`，此前“官方只给 2.5”的冲突说法不再成立。

结论（GPT Image 2.5 Sunburst 全声明参数）：

- mask、n（=2）、size（自定义值）、quality（low/xhigh/max，medium/high 同枚举族未单测）、output_format（png/webp/jpeg）、output_compression（=80）、background（auto/opaque/transparent）、moderation（auto/low）、16 张参考图上限**均已实测被代理接受**。
- `normalizeInput` 注入的默认值组合已随 G1 及 App 端到端任务经过线上验证。
- 仍未实测：单图 50MB 上限、n=10 上限、`quality=medium/high` 单项、自定义尺寸的 max_pixels/max_edge 拒绝边界（属于本地校验层职责）；输出尺寸规则不变——自动输出可以不是 1024 类预设，不能用实测输出反推输入约束。
- GPT 响应不回显模型身份的既有边界说明继续有效。

历史探针存档：2026-09-17 的 S1/S2/S3/S4 最小契约探针（S1 文生图 JSON `model+prompt`、S2 图生图 multipart `model+prompt+image[]`、S3/S4 Gemini）仍有效，产物位于 `.opencode/workflow-reports/provider-live-parameters/selection-20260917/`。

边界说明：

- 官方文档声明 ≠ 代理实测：截至 2026-09-27，GPT Image 2.5 Sunburst 的全部公开声明参数已完成最小组合实测（见上），但单参数上限边界（50MB、n=10、medium/high）仍以本地校验层为准，未经代理拒绝路径验证。
- GPT 响应不回显模型身份，只能证明目标路由返回了图片，不能独立证明上游模型身份；Gemini 响应回显 `model`（`modelVersion`）。
- Gemini（Nano Banana 3）走 Google 原生 `generateContent` 契约；streaming、Responses API 与 Interactions 不在当前支持范围。已下线的 Gemini 3 Pro Image 曾走代理渠道的 `eca_image_config` 契约，见「接线与验证边界」的历史段落。
- 图生图编码以 S2 的 multipart 契约为准；旧站点记录的 JSON `images[].image_url` 未复现。

## 接线与验证边界

**（历史记录，#1124 已移除）** Gemini 3 Pro Image 曾按已验证的网宿渠道配置（Catalog 里已没有这个连接与 Offering，只剩契约测试夹具 `gemini/images-v1`，不被任何 Offering 使用）：Base URL 含 `/v1/`，相对端点为 `chat/completions`，Bearer 认证。提示词位于 `messages.0.content.0.text`，参考图追加到同一 content 数组，使用 `image_url.url` data URI；返回图片从 `choices.*.message.content.*.image_url.url` 解码。请求与响应路径均由 Schema 声明，通用适配器无需按模型分支。HTTP 200 只返回文字仍判定为协议失败，不会标记任务成功。

这不是 Google 原生 Interactions 契约。网宿当前的 Interactions 路径返回 404，Images 路径返回 `model_unsupported`；管理台的 OpenAI 类型测试走聊天接口，不能证明 Images 路径可用。平台固定非流式响应，不做自动协议回退。Interactions 专用的搜索 grounding 和 JPEG 格式开关不在该渠道声明为可用参数。

尺寸映射按网宿渠道文档（2026-09-09 核对）：`eca_image_config.aspect_ratio` 和 `eca_image_config.image_size`。文档参数表字段为 `aspect_ratio`，示例中的尾随空格是排版错误，不应发送。真实请求 9:16 / 2K 返回 1536×2752 PNG（5,241,208 字节），符合模型像素对齐后的竖向 2K 输出。比例控件和分辨率控件继续由 Schema 自动投影、传参。档位不代表固定宽高，边长随比例及模型像素对齐变化。

`image_config`、`generationConfig`、`generation_config`、`extra_body.google.image_config` 和顶层 `size` 探针均未生效，原因是没有采用网宿约定的 `eca_image_config`，不能据此断言上游不支持尺寸。该渠道文档只声明 10 种比例及 1K/2K/4K，因此不在当前 Gemini Schema 暴露未声明的超宽比例和 512 档位；Flash 保持禁用，未冒充已完成该模型实测。

按上述网关文档手工验证文生图（2026-09-17）：`model=gemini-3-pro-image`、`stream=false`、`modalities=["text","image"]`、`eca_image_config={"aspect_ratio":"16:9","image_size":"2K"}`，单次请求返回 200，47.234 秒，PNG 实际解码为 2752×1536。响应图片位于 `choices[0].message.content[0].image_url.url`。输出按模型像素对齐，不因比例存在小幅偏差而判失败；此记录不代表所有选项均已逐项实测，也不解释图生图未提取到图片的情形。

**（历史记录，#1124 已移除）** Gemini 3 Pro Image 曾与 Nano Banana 3 一样用十种比例与 1K/2K/4K 档位，默认 1:1/4K（官方默认是 1K，平台按“最新 API、最高质量”默认 4K，2026-11-23 核对 https://aistudio.google.com/docs/image-generation），`image_size` 带 `adjustment_policy: advised`，由 `imagewire` 写入 `eca_image_config`。现在这十种比例与三档由 Nano Banana 3 的 Offering 声明，工作台经 `useProviders` 读取 extended 投影，由 `SchemaParameters` 展示；Chat/Canvas 共用 `ChatInput` 与浏览器客户端，同名选项经工具的 Schema override 映射进入 generation，UI 不直接提交上游私有信封。

GPT Image 2 文生图和图生图、Seedream 4.5、Meshy Nano Banana Pro/2（已由 Nano Banana 3 取代，后者没有真实样本）已各完成两次真实生成并校验落盘哈希。GPT 实际为 1536×1024 WebP / 1024×1536 PNG；Seedream 为 2560×1440 / 2048×2048。探针与部署后站点任务验收分别记录，不将直接请求网关的成功冒充为站点任务成功。dev-test 脱敏结果位于 `production/reports/live-images-20260909/`。2026-09-17 的 2.5 Sunburst / Gemini Pro（已移除）最小探针见上节「声明与实测边界」。旧站点（2026-09-09 记录）的 GPT 图生图走 JSON `images[].image_url`，与线上契约（multipart）不一致；以 S2 实测的 multipart 为准，不把历史记录当作现行协议依据。

回归测试覆盖 Chat 请求路径/认证、1/3/14 张参考图、文字与图片混合返回、data URI 解码、文字响应不得成为图片成功，以及拒绝请求不自动回退。Schema 驱动的参数回归还覆盖：新增声明参数无需改 Handler/Adapter 即进入上游请求体、GPT 图生图 multipart 的 `image[]` 与 `mask` 分片、质量 xhigh / max 校验、声明资产大小限制、历史任务快照模型身份读取，以及 Chat `parameters` 映射的解析与拒绝。OpenAI 和 Seedream 的现有协议保持各自 Schema 声明。

## Nano Banana 3（原生 generateContent）

2026-12-10（#1119）起，`gemini-nano-banana-3` 经同一网关的原生路径接入：`POST <网关根>/v1beta/models/gemini-nano-banana-3:generateContent`，key 在 `x-goog-api-key` 头，不用 Bearer。接入没有新 Go 代码，全部由 Catalog 声明：

- 连接 `gemini-native`（`gemini-generate-content.v1beta`，`image-sync` 协议），地址变量 `GEMINI_NATIVE_BASE_URL` 填网关根地址（不带 `/v1`，Plinth 自己追加 `v1beta/models/<模型>:generateContent`），使用 `GEMINI_API_KEY`。它是 Gemini 唯一的地址变量（#1124 起 `GEMINI_BASE_URL` 不再被 Catalog 声明，残留无害）。没设时该连接不注册，Nano Banana 3 显示为不可用。
- 请求：`contents[0].parts[0].text` 是提示词，参考图以 `{"inlineData":{"mimeType","data"}}` 追加到同一 `parts`（Offering 只收 PNG、JPEG、WebP：官方内联图只认 PNG、JPEG、WebP、HEIC、HEIF，平台铺底解不了 HEIC/HEIF；GIF 由输入适配转成 PNG（必要时 JPEG）后再发出，解码不了的在提交前拒绝）；`generationConfig.responseModalities` 固定 `["TEXT","IMAGE"]`，`generationConfig.imageConfig` 放 `aspectRatio` 与 `imageSize`（大写 K）。应答图在 `candidates.*.content.parts.*.inlineData`（`data` 为 base64，`mimeType` 为 `image/jpeg`）；`finishReason`（如 `IMAGE_SAFETY`）与 `promptFeedback.blockReason` 读成内容拒绝，其余错误走连接声明的 `error_mapping`。
- 已验证（2026-12-10，1K 文生图与图生图各一次，另补采 2K 3:4 文生图一次、4K 的 1:1、16:9、3:4 文生图与 1:1 图生图各一次，共 7 份真实响应，脱敏样本在 `internal/testutil/fakeupstream/gemini/generate-content-v1beta/testdata/`）：请求形态与应答键集；1:1 的 1K 出 1024×1024、16:9 的 1K（图生图）出 1344×756、3:4 的 2K 出 1752×2336、1:1 的 4K 出 4096×4096（文生图与图生图）、16:9 的 4K 出 5440×3060、3:4 的 4K 出 3504×4672 的 JPEG（均为单个图片部件，IMAGE token 1K 1120、2K 1680、4K 3780，与官方价格表一致）。其余比例格的 2K、4K 是否按档产出（平台首推用到的 16:9·4K 与 3:4·4K 已验证）、8K、缺 key 与错误请求的原生应答、是否返回思考图（官方指南称可能先返回至多两张 `part.thought` 中间图；七份真实响应都没有思考图，只能说网关默认没返回）都没有验证，fake 按官方文档构造并在登记表标 `constructed` 或 `gap`。
- 官方文档（2026-12-10 核对）：像素表含 14 种比例与 1K/2K/4K/8K；参考图上限 14 张；建议超时不少于 300 秒（Offering 沿用 1800 秒）；8K 平台不开放。
- 透明底（#1150）：文生图与图生图都有 `background`（`auto` 缺省、`transparent`），与 GPT Image 同名同义，`alpha_output` 为 `native`。
  选 `transparent` 时发 `imageConfig.background=TRANSPARENT` 与 `responseFormat.image.mimeType=IMAGE_PNG`（隐藏参数 `output_format`，由 `forced_when` 带出）；
  `auto` 两个字段都不发，请求与以前相同。官方的 `OPAQUE` 不开放：缺省就是不透明；从别的模型带来的 `opaque` 由 `legacy_values` 读成 `auto`，不拒绝。参考图仍按 `alpha_flatten` 铺白后发送，真实验证过的正是不透明参考图。
  上游没给透明图时任务照常成功，由 `inspect_image` 的 `alpha` 检查指出，再走去背景。
  依据是 2026-12-11 的两次真实调用（1:1、1K，文生图与带参考图的图生图各一次，记录在 #1150，样本未入库）；2K、4K（PNG 粗估约 30 MB，`max_bytes` 为 50 MB）与发丝、玻璃等复杂部件没有验证。

## Qwen-Image 3.5（阿里云百炼）

依据：[API 参考](https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference)、[模型页](https://help.aliyun.com/zh/model-studio/qwen-image-3-5)、[错误码](https://help.aliyun.com/zh/model-studio/error-code)，均 2026-12-31 读取。fake 为 `bailian/compatible-mode-v1`。真实证据只有 2026-12-31 经模型网关（提供同一 OpenAI 兼容图片接口，上游为百炼）的几次调用，没有直连百炼官方地址；已入库的样本是透明底文生图、持续编辑图生图与两者同开的拒绝，哪些行为仍按文档构造见 [登记表](fake-register.md) `bailian-compatible-mode-v1/*`。

- **连接**：`bailian-images`，地址与 key 是 `DASHSCOPE_BASE_URL`、`DASHSCOPE_API_KEY`，缺任一项两个 Offering 不可用（见 [Provider 配置](provider-configuration.md)）。
- **尺寸**：平台只发明确宽x高，不用 `auto`（#267）。预设是各比例接近上限的尺寸：`2048x2048`、`2688x1512`、`1512x2688`、`2304x1728`、`1728x2304`、`2496x1664`、`1664x2496`。
- **透明背景**：`background=transparent` 发 `force_rgba: true`，自动发 `false`。官方要求提示词里同时写明哪些区域透明。真实的透明图（2048x2048，一张）背景 alpha 是 0 到 2 而不是严格 0，透明像素里还留着紫色 RGB，所以转 JPEG、铺底或做预览时必须按 alpha 合成，不能直接丢掉 alpha。
- **提示词改写**：官方 `prompt_extend` 默认 `true`，会再改写一次 Agent 写好的提示词，所以平台默认显式发 `false`，用户可以打开。改写方式与思考沿用官方默认，不给控件。
- **持续编辑**：图生图的 `consistent_edit` 默认 `false`。它与透明背景互斥（官方规定）：界面上开了一个就锁住另一个，服务端按 `input_rules` 在建 Task 前拒绝，不静默改值。真实服务对两者同开答 400 `InvalidParameter`，`param` 为 null。
- **参考图**：1–10 张，每张不超过 10 MB，宽高 1–8000，长短边比不超过 10:1；JPEG、PNG、WebP、GIF（官方另收 BMP、TIFF，平台不接收这两种上传）。以 data URI 数组发送。官方要求持续编辑用 RGB 参考图，所以只在开启时把透明处铺成白底，其他时候原样发送。
- **固定与不支持**：`n=1`、`response_format=b64_json`、`watermark=false`；没有反向提示词参数；`seed` 不开放。提示词官方只建议不超过 4500 Token，平台不设硬上限。
- **局部重绘（#1483）**：官方没有蒙版参数，经模型网关多带 `mask` 的一次真实请求答 200 却没有按蒙版改，所以平台不发 `mask`，把蒙版作为第二张参考图发送（Schema `provider_options.mask_reference`）。
  - 顺序固定为原图、蒙版、其余参考图。蒙版转成与原图同尺寸、不透明的黑白 RGB PNG：白色重绘，黑色保留。说明每张图用途的文字由 `prompt_wraps` 声明；另有参考图时再加一段编号对照，因为用户提示词里的“图2”“image 2”在上游是第 3 张。用户原话不改写。
  - 蒙版占一张参考图，官方按一张计费，所以用户最多 9 张，超出在建任务前拒绝。`consistent_edit` 固定为 `true`，原图透明处铺白后发送；同时选透明背景会被拒绝。
  - 尺寸取原图尺寸，低于下限时取覆盖它的最小合法尺寸，超过 4194304 像素时取同比例的最大合法尺寸：原图与蒙版缩小后发送，结果放大回原图再合成，圈外仍是原图像素。原图超过 20000000 像素或长短边比超过 8:1 时提交前拒绝。
  - 原图文件可以超过 10 MB（上限 52428800 字节）：发送的那份重新编码到 10 MB 以内，合成仍用存储的原图。
  - 真实证据只有 2026-12-31 经网关的一次：1024x1536，两张图（原图、蒙版），改动落在白色区域内。带第三张参考图、缩小发送、透明原图都没有真实样本。
- **计价缺口**：官方按张收人民币（北京）：输出面积不超过 2,250,000 像素每张 0.08 元，更大每张 0.16 元；每张参考图另收 0.05 元，蒙版也算一张。`native_pricing` 不能按参考图数组的张数计数，也不能按输出面积分档，所以没有声明，提交前不显示人民币报价；`estimated_credits` 沿用同类 2D 的固定估值 6，官方标价写在模型说明里。

## 旧模型名兼容

`gpt-image-2` → `gpt-image-2.5-sunburst` **不做别名映射，以新模型名为准**：

- **Offering ID 不含模型名变更**：`openai/gpt-image-2/text-to-image` / `image-to-image` 是历史沿用的供给项 ID（非模型名），升级前后保持不变；以 offering_id 提交的调用方不受影响。
- **`ai_model` 提交旧名的实际行为（dev-test 实测）**：chat 消息带 `ai_model=gpt-image-2` 返回 202；agent 解析不到该模型时**不报错、不静默换模型**，而是回退到「未选模型」引导路径——`list_offerings` 列出有效模型并请用户选择，同时正常进入积分同意流程。生图不会被旧模型名触发。
- **历史任务展示不受影响**：任务快照保留创建时的模型身份，旧任务仍显示原名（`legacy_task_snapshot_compat_test` 覆盖）。
- **provider 发现**：legacy 投影与 extended 投影均只声明当前模型（2026-11-09 起为 `gpt-image-2.6-sunburst`，#224）。
- **对外说明**：如有第三方脚本以 `ai_model=gpt-image-2` 提交，需改为 `gpt-image-2.5-sunburst`；不改则只会得到模型选择引导而不会生成。若未来收到真实集成方的兼容诉求，再评估是否在 `legacy_models` 加带兼容规则的别名，当前不做。

## 接口依据

- [网宿 Chat Completions 与 eca_image_config](http://doc.model-store.ai/ai-gateway/model/api-detail?code=api-chat-completions1)（Gemini 3 Pro Image 的历史依据）
- [Meshy 文生图](https://docs.meshy.ai/en/api/text-to-image)、[图生图](https://docs.meshy.ai/en/api/image-to-image)
- [OpenAI 图片生成指南](https://platform.openai.com/docs/guides/image-generation)、[Images 创建](https://developers.openai.com/api/reference/resources/images/methods/generate)、[编辑](https://developers.openai.com/api/reference/resources/images/methods/edit)
- [Gemini 3 Pro Image（企业代理平台）](https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/gemini/3-pro-image)、[Gemini 3.1 Flash Image](https://docs.cloud.google.com/gemini-enterprise-agent-platform/models/gemini/3-1-flash-image)
- [Gemini 图片生成](https://ai.google.dev/gemini-api/docs/image-generation)、[Interactions API](https://ai.google.dev/api/interactions-api-v1)
- [千问图像生成与编辑 API](https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference)、[Qwen-Image 3.5 模型页](https://help.aliyun.com/zh/model-studio/qwen-image-3-5)
- [Seedream 图片生成 API](https://docs.byteplus.com/api/docs/ModelArk/1824121)
