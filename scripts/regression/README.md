# 回归脚本（scripts/regression）

[`docs/regression-matrix.md`](../../docs/regression-matrix.md) 主表里「命令或脚本」列指向的可复用回归脚本。来源是
v1.9.5、v1.9.6 两轮发布回归里调通的临时脚本，入库时合并整理过：地址与账号全部从环境变量取，没有默认地址，
截图与结果写系统临时目录（或 `OUT`），不写进仓库。

## 环境变量

一律经 `scripts/release-env.py smoke <环境>` 注入（凭据只在子进程环境里，不落盘）：

| 变量 | 用途 |
|---|---|
| `BASE` | 目标环境的 origin（http/https，不带路径） |
| `AGENT_TEST_USERNAME`、`AGENT_TEST_PASSWORD` | 该环境的 Agent 专用账号（`docs/deployment.md`「授权与运维边界」的「Agent 专用账号」） |
| `ART_AI_UPSTREAM_SHAPE` | 目标的上游形态 `fake` / `mixed` / `live`；fake 专用脚本只在 `fake` 时运行 |
| `ART_AI_LIVE_ACK` | 真实上游脚本的第二道开关，须为 `1` 且同时给出 `--live` |
| `EXPECT_SHA` | 可选；`post-release-readonly.py` 用它核对 `/api/version` |
| `FAKE_CONTROL_ORIGIN` | 可选，不由 `release-env.py` 注入；fake 上游自己的 http 源（如 `http://127.0.0.1:<fake 端口>`），`three-view-to-multiview-fake.py` 用它读 fake 的测试控制路由（R-752-4，见下文） |
| `OUT`、`PLAYWRIGHT_MODULE_PATH` | 浏览器脚本的输出目录与 Playwright 位置（解析顺序同 `scripts/acceptance/browser_matrix/lib.mjs`） |

`/api/version` 不带上游形态，所以 fake 专用脚本按 `ART_AI_UPSTREAM_SHAPE` 判定（与 `scripts/acceptance/release-1-9-*.mjs`
相同）：不是 `fake` 或给了 `--live` 时退出码 2，不会发起任何生成。真实/付费脚本走 `scripts/smoke/l5_common.py` 的闸门：
缺 `--live` 或 `ART_AI_LIVE_ACK=1` 时退出码 2，形态不符（`live-only` 要求 `live`，`chat-live` 要求 `mixed` 或 `live`）也拒绝；
它们把 `AGENT_TEST_*` 交给 l5_common 当登录账号。每次真实运行前须在当前对话取得用户同意（AGENTS.md「上游接口与 Fake」）；
例外是 `dev-test` 上的 2D 真实调用（真实对话模型 token、真实 2D 生图），按该节不需逐次同意，开跑前后在回复里写明目的与大致用量，
两个开关照旧要给；真实 2D 生图只经这两个脚本级开关发起，发布命令没有只开 2D 生图的真实形态；要求目标是 `live` 形态的脚本（如 `style-transfer-live.py --real-2d`）只能对 `--live-upstream` 发布的栈运行，该发布含 3D 通道、不在例外内；3D、`prod` 与带 `--live-upstream` 的发布（含 3D 通道）仍须当次同意。

## 脚本

| 脚本 | 层 | 花费 | 覆盖 |
|---|---|---|---|
| `click-matrix.mjs` | dev-test-fake，浏览器 | 免费 | #681 点击矩阵：单击不改画板、双击只插入这一张、选用不进画板、删掉不复活、Agent 新结果自动加入一次、舞台双击看大图 |
| `lightbox-clicks.mjs` | dev-test-fake，浏览器 | 免费 | #1272 大图窗口：点图片不关闭、双击放大与还原、放大后拖动平移、点背景与 Esc 关闭；#1284 项目缩略图：慢双击关闭大图并只放入一张、单击后立刻放入画板或切换会话时大图不再弹出；含模拟触屏 |
| `approval-modes.py` | dev-test-fake，API | 免费 | #702 批准方式：自动的 100/101/201 窗口、审批 3D 每步问、严格下 Agent 的 2D 也问而用户自己点的 2D 不再问、三种方式的 Meshy 处理链 |
| `ui-fixes-1-9-7.mjs` | dev-test-fake，浏览器 | 免费 | v1.9.7 界面修复：A #721 附 2 张图不弹询问面板、附件行有「用作多视角」入口（可聚焦、带 aria-label），点开/收起面板，普通发送请求不带多视角声明，0/1 张无入口；B #719 严格方式下 Agent 图生图与抠图的批准卡：不计积分时「预计消耗」为 Schema 文案、无余额行、类型为 2D；C #722 「生成参数」里 Tripo v3.1 文生 3D 关纹理后估算等于 `agent/params` 的 `native_quote`（60）、不列纹理组件，打开后回到默认；D #720 图生图后血缘无上传节点、直接指向来源任务，版本条与「全部产出」无重复上传图，第二次生成中不出现「来源未知」 |
| `three-view-continuation.py` | dev-test-fake，API | 免费 | #689/#693 续跑跨窗口点不打断、只计数；#611 手选 Skill 标记（3 种方式 × 三视图/四视图）；#808 审批、严格方式下正面经批准后左、背自己接着出、不再出卡（`series` 段，投影 `requested_views`、`continuing`） |
| `three-view-card.mjs` | dev-test-fake，浏览器 | 免费 | #693 卡片：「稍后自动生成」只在回合在跑且续跑时出现、不与手动按钮同现；#808 审批方式下三个视角自己出齐、做完后卡片无手动按钮 |
| `multi-tab-queue.mjs` | dev-test-fake，浏览器（chromium、webkit） | 免费 | #765 多标签页排队：先出一张源图，再用 `create_three_view` 的待批准卡停住回合（create_model_3d 的批准卡会让本轮收束，不适合）；同一 BrowserContext 两页认领、跨页取消、刷新不丢、持有者崩溃（仅 chromium）后另一页接着发、无 Web Locks 回退；每条排队消息服务端只收一次、会话只有源图 1 个 Task；有 Web Locks 时每条 POST 恰好一次，无 Web Locks（HTTP 基址或 nolocks）时同一条消息的所有 POST 须带相同 Idempotency-Key、每页最多一次，不同页的重复 POST 只打 WARN（回退路径的保证口径是服务端同键只处理一次，见回归表 R-908，不判 FAIL）；后台降频留作人工 |
| `topbar-balance.mjs` | dev-test-fake，浏览器（chromium） | 免费 | #1275 工作台顶栏在宽 360、768、1024、1280、1440、1536、1920 下（中英文、平时与最挤）控件不溢出不重叠、批准方式弹层里有完整的会话积分、余额入口可点、弹框可滚到底；#1280 鼠标划过余额入口不抢输入框焦点，点击与键盘打开后 Esc 焦点回到入口 |
| `import-fake-stack.mjs` | dev-test-fake，浏览器（chromium、webkit） | 免费 | #951 导入模型整栈补缺：各格式的舞台导入、带骨骼动画文件的舞台截图与 Agent 重绘、3D 模式（没有画板）下输入区、消息列表空白处、舞台右侧三个落点的接管与文案（含输入区上传中的 `locked` 提示）、约 100 MiB 的 GLB 导入、舞台打开与截图；夹具由脚本现场生成（`scripts/smoke/import_model_fixtures.py`），随栈运行见 `scripts/smoke/README.md` 的「导入模型整栈回归」 |
| `texture-switch-fake.py` | dev-test-fake，API | 免费 | #704 所有带「生成纹理」开关的 3D Offering：Schema 层、消息参数与会话参数两条路径、冻结输入、报价、交付 |
| `three-view-to-multiview-fake.py` | dev-test-fake，API | 免费 | #738 三视图 → 多视图 3D：每个可用多视图 Offering 一个会话，Agent 出源图与三视图组后，分别走卡片「用三视图生成 3D」（结构化多视图请求）与 Agent 的 `three_view_group` 两条入口；每条恰好 1 个该 Offering 的 image-to-3d 任务、无批准卡、冻结 `reference_views` 与血缘来源是三个视角、SUCCEEDED、产物字节与 sha256 一致、Offering 无条件必需槽位齐全且资源 ready、GLB 可解析（贴图数只记 INFO）；#752 R-752-4：设了 `FAKE_CONTROL_ORIGIN` 时另断言 Meshy 7.5 多视图收到的第一张图是正面（见下文） |
| `agent-model-source-fake.py` | dev-test-fake，API | 免费 | #1459 Tripo H3.5 文生、图生的报价与六种格式，默认用它、结果能接 Tripo 加工，H3.1 仍可开四边面；#1461、#1462 Agent 加工用哪个模型（选中、点名、改用别的先问、没选中先问、同一轮新做的先问）；#1465「给它做一个……」不算新做；#1463 该加工却新建、用错图时退回一次；#1466 拆分后只加工用户指的部件。`--only h35,default,quad,source,words,correct,part` 选段，可并行跑 |
| `mention-model.mjs` | dev-test-fake，浏览器（chromium） | 免费 | #1461 输入框 `@` 用键盘、鼠标选中 3D 模型后，换贴图的来源正是它；#1462 舞台选中模型时写 `@img1` 仍带着这个模型 |
| `texture-live-tripo.py` | prod-paid | 付费：两次 Tripo 文生 3D（v1.9.6 实测 60 与 90 Tripo 积分） | #704 真实：关纹理报价 60、GLB 无贴图；默认 90、GLB 有贴图 |
| `texture-live-session-param.py` | prod-paid | 付费：Tripo 文生、Tripo 图生、Meshy 7.5 图生各一次与两张 2D 源图 | #704 真实：开关存成会话参数时三种 Offering 的冻结输入、报价与 GLB |
| `board-agent.py` | dev-test-live-chat | 只耗对话 token（9 个场景，每个一到两轮），生成卡全部拒绝 | #688、#709 图只在画板上时 Agent 是否看画板并用画板的图；S6 只看最终用的是哪张图；S5、S8、S9 是画板轮、本轮附图、点名历史图三个对照 |
| `style-transfer-live.py` | dev-test-live-chat（`--real-2d` 时要求 `--live-upstream` 形态） | 每个场景两到三轮对话加一次 2D 生成（mixed 形态下 2D 是 fake，live 形态下是真实 2D）；只批准 2D 批准卡，3D 等其余一律拒绝 | #699/#723 画风迁移：风格图无全身（S1、S4）先出比例卡、答完只提交一次 2D 生成；有全身（S2、S3）或用户已说清头身比（S5）不出卡、直接提交；汇总先问与多问次数 |
| `three-d-compliance-live.py` | dev-test-live-chat（只认 mixed 形态，live 形态退出码 2） | 每次采样一个新会话、一到四轮对话（出选择卡时点选项，接续回合又出卡继续点，最多 3 张）；3D 走 fake | #751 R-751-1 遵守率采样：自动批准方式下「把这张图转成 3D」，同回合 3D 生成任务不超过一个、不换 Offering；选择卡至多一张、点选项后继续 |
| `prompt-behavior-live.py` | dev-test-live-chat（只认 mixed 形态，live 形态退出码 2） | 每次采样一个新会话、一到四轮真实对话（只耗对话 token）；2D 与 3D 生成全走 fake | #873 提示词行为采样（R-873-1、R-873-2、R-873-5）：S1 开放 2D 请求恰好 1 个 2D 任务，且无前置数量卡与 2D 用途卡（#964）；S2 游戏用途 3D 请求不先问引擎、平台，角色在第一个 3D 任务前不停下来问绑骨，也不擅自把绑骨写进简报或自动发起付费绑骨（#971）；S3 严格方式下两个互不依赖的步骤在同一回复各出一张批准卡。输出每个场景的分布，改提示词前后各跑一遍对比 |
| `parts-compliance-live.py` | dev-test-live-chat（fake 形态也可跑：fake 对话模型 + 脚本写标记，只验证脚本与栈；真实对话要 mixed 形态加 `--live` 与 `ART_AI_LIVE_ACK=1`，live 形态退出码 2） | 主场景每次采样一个新会话、四到六轮真实对话（只耗对话 token），三个反例各一轮；2D 与 3D 生成全走 fake，反例 C1 的 3D 来源任务由脚本经原生接口做 fake 种子 | #1154 拆件遵守率采样（R-1149-1）：带图说「把这个拆件，拆的细致些」10 次都开一张 2D 或 3D 选择卡（parts2d 无步骤、parts3d 带图生模型步骤）且第一回复 0 个任务、0 次写简报；点 2D 那回合 0 个任务并给部件清单；回「开始」后只判每个部件的最终图（#1316）：清单列出或画过的部件都有、都是透明 PNG、没有擅自换掉 Nano Banana 3（用户在卡片上选的不算），重画次数、换模型次数与最终透明覆盖另报，全程没有 3D 任务；反例（选中 3D 模型说拆件、「把立绘拆成 2D 透明部件图」、「先把这张图转成 3D，再拆件」）不开卡，最后一个只看第一次图生 3D 调用之前；选项标签语言只作观察项计数。输出每个场景的分布，改提示词前后各跑一遍对比 |
| `r829-live.py` | dev-test-live-chat（只认 mixed 形态，live 形态退出码 2） | 每次采样一个新会话、一到三轮真实对话（只耗对话 token）；2D 与 3D 生成全走 fake，3D 来源任务由脚本经原生接口做 fake 种子 | #870 前置 A，R-829-1 回复采样：failure 自动方式下一步 UV 展开因来源超 40000 面失败（fake 的 Meshy 400 替身）、waiting 严格方式等批准、denied 严格方式批准卡被拒（区分服务端直接发的消息与 Agent 生成的回复）。逐次打印回复摘要、句数、卡上积分数字、选项标题是否在正文重复、是否开方向卡、原因句数，并打印对话模型、思考档位与 revision；判据与阈值见脚本头注释，每场景一行分布，改文案前后各跑一遍对比 |
| `post-release-readonly.py` | prod-readonly | 免费，不调上游 | 发布后只读冒烟：版本、健康、Schema、CSP、登录、跨站拒绝、会话与批准接口 |
| `run-fake-rows.py` | dev-test-fake 入口 | 免费（只跑 fake 行） | #718 依次运行回归表主表里 `dev-test-fake` 层、状态 `OK`/`MANUAL`、命令是单条 `python3`/`bash`/`node` 命令的行（命令前可带 `NAME=value` 环境变量），逐行 `PASS`/`FAIL` 加耗时与汇总，有失败时退出码 1；输出带本地 `HEAD` 与 UTC 日期；同一命令只跑一次；不写回回归表 |

`lib.py`、`lib.mjs` 是共用的登录、会话、批准、任务、三视图与 PNG/GLB 小工具；fake 闸门函数 `fake_refusal()` /
`fakeRefusal()` 不连网，可离线自检。

## 运行

```bash
# fake 专用（dev-test 的 fake 形态发布之后）
python3 scripts/release-env.py smoke dev-test -- node scripts/regression/click-matrix.mjs
python3 scripts/release-env.py smoke dev-test -- node scripts/regression/multi-tab-queue.mjs
python3 scripts/release-env.py smoke dev-test -- node scripts/regression/topbar-balance.mjs
UI_PARTS=a,b,c,d python3 scripts/release-env.py smoke dev-test -- node scripts/regression/ui-fixes-1-9-7.mjs
python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/approval-modes.py --only window,agent
python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/texture-switch-fake.py --offering tripo/tripo-v3.1-full/text-to-3d
python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/three-view-to-multiview-fake.py --offering tripo/tripo-v3.1-multiview/image-to-3d --only card
# 回归表里全部 dev-test fake 行（先 --dry-run 看选中哪些；--only B1,R-681a 只跑几行）
python3 scripts/regression/run-fake-rows.py --dry-run
python3 scripts/regression/run-fake-rows.py

# 发布后只读（任何环境）
python3 scripts/release-env.py smoke prod -- python3 scripts/regression/post-release-readonly.py

# dev-test 的 --live-chat 混合形态（真实对话、fake 生成；--real-2d 要求 --live-upstream 形态）
ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/style-transfer-live.py --live --repeat 3
ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/three-d-compliance-live.py --live --repeat 10
ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/prompt-behavior-live.py --live --repeat 10
ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/parts-compliance-live.py --live --repeat 10
ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke dev-test -- python3 scripts/regression/r829-live.py --live --repeat 10

# 真实上游：先在对话里取得当次同意
ART_AI_LIVE_ACK=1 python3 scripts/release-env.py smoke prod -- python3 scripts/regression/texture-live-tripo.py --live
```

每个脚本最后一行是 `=== <名字>: PASS=n FAIL=n ===`（l5_common 系另带 `SKIP=n`），有 FAIL 时退出码 1，环境或闸门不满足时退出码 2。`run-fake-rows.py` 自己不经 `release-env.py smoke` 启动：它对每一行调用 `python3 scripts/release-env.py smoke dev-test -- <命令>`，不加 `--live`、不设 `ART_AI_LIVE_ACK`。

## 已知限制

- 入库后只做过 `node --check`、编译检查与离线拒绝路径自检，合并后的脚本还没有整段对环境跑过；各段的断言来自已跑通的临时脚本，
  其中 `three-view-continuation.py` 的 `series` 段与 `three-view-card.mjs` 的 AUTO 采样是按旧片段重组的，首次运行结果以实际输出为准。
- `ui-fixes-1-9-7.mjs` 入库前已在 dev-test 的 fake 形态（revision `5afb5139`）整段跑过两遍，全部通过。D 段第三次连续图生图
  在 fake 上可能显示「来源未知」（fake 同尺寸同字节，见 #720），只打 INFO；B 段把 2D 模型锁成 GPT Image（不计积分），
  计积分的 Offering 出卡时只打 INFO、不断言不计费文案。
- fake 与真实的差异（GLB 贴图数等）只记录、不断言，见 `docs/fake-register.md` 与 `docs/regression-matrix.md`「Fake 与真实的已知差异」。
- 脚本依赖界面 `data-testid` 与 Schema 文案；界面改版后先单段运行确认选择器仍有效。

## R-752-4：Meshy 多图收件顺序（本机或 CI fake 栈，手工）

`three-view-to-multiview-fake.py` 的 O 检查（#752）读 fake 上游的测试控制路由 `GET /fake/control/meshy-multi-image-requests`
（`internal/testutil/fakeupstream/multi_image_requests.go`：每次受理的 Meshy multi-image 创建里 `image_urls` 的顺序、
每张的 sha256 与 `ai_model`，不留图片字节，不改 wire 应答），断言 Meshy 7.5 多视图收到的第一张是正面视角图。

- 从 dev-test 跑时读不到：dev-test 的 fake 上游只在 Compose 网络内监听、不发布主机端口，`release-env.py` 也不注入
  `FAKE_CONTROL_ORIGIN`。这时 O 只打印「顺序未覆盖」的 INFO，R-738-1 的其余检查照常。
- 要实际断言顺序，需要一个连本机 fake 上游、能用账号密码登录的 loopback 栈（例如 `scripts/smoke/smoke-fake-stack.py`
  的 `build`、`start_stack` 起的栈与它的 bootstrap 管理员），再带上 `BASE`、`AGENT_TEST_USERNAME`、`AGENT_TEST_PASSWORD`、
  `ART_AI_UPSTREAM_SHAPE=fake` 与 `FAKE_CONTROL_ORIGIN=http://127.0.0.1:<fake 端口>` 运行
  `python3 scripts/regression/three-view-to-multiview-fake.py --offering meshy/meshy-7.5-multiview/image-to-3d --only agent`。
  仓库里还没有一键起这种栈再跑回归脚本的入口。
- 设了 `FAKE_CONTROL_ORIGIN` 却读不到（地址不对、旧版 fake 没有这条路由答 404、应答不是 `{"requests": [...]}`）记 FAIL，
  不会静默跳过。
- 离线单测：`python3 -m unittest scripts.tests.test_three_view_multiview_fake`（血缘判定、顺序判定、控制路由读取的反例）。
